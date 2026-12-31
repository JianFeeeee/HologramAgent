package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/JianFeeeee/HologramAgent/internal/devicebridge/client"
	safeclose "github.com/JianFeeeee/HologramAgent/internal/safeclose"
)

// Daemon 模式：后台驻留，持续维持到后端的连接 + 设备桥。
// 工作原理：
//   - 远程模式：daemon 持有到 webui 的持久 SSE 连接（raw remoteConn），
//     只转发原始 SSE 事件帧；TUI / 一次性 -chat 通过 Unix socket 接入，
//     在自己进程里完成聊天语义与 history 映射；
//   - 本地模式：daemon 保持一个到 homed 的持久连接；
//   - daemon 为每个客户端分配独立响应（chat 请求串行配对），
//     DoAPI 走带 id 的 RPC 信封，可与聊天流并发执行。

const daemonSocketName = "waiter.sock"

func isTerminalFrame(line string) bool {
	var f struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal([]byte(line), &f); err == nil && f.Type != "" {
		switch f.Type {
		case "response", "error", "ui_agents", "ui_history":
			return true
		}
		return false
	}
	return strings.Contains(line, `"type":"response"`) ||
		strings.Contains(line, `"type":"error"`) ||
		strings.Contains(line, `"type":"ui_agents"`) ||
		strings.Contains(line, `"type":"ui_history"`)
}

type daemonClient struct {
	conn    net.Conn
	writeMu sync.Mutex
}

func (dc *daemonClient) writeLine(line string) error {
	dc.writeMu.Lock()
	defer dc.writeMu.Unlock()
	_, err := fmt.Fprintf(dc.conn, "%s\n", line)
	return err
}

func (dc *daemonClient) writeJSON(v interface{}) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return dc.writeLine(string(b))
}

func writeErrorFrame(dc *daemonClient, msg string) error {
	return dc.writeJSON(map[string]interface{}{"type": "error", "error": msg})
}

type daemonHandler struct {
	stopOnce sync.Once

	// 本地 homed 连接
	homeMu   sync.Mutex
	homeConn net.Conn
	homeR    *bufio.Reader
	homeCfg  *Config

	// 聊天请求串行化（保证请求-响应配对，不阻塞 API RPC）
	chatMu sync.Mutex

	// 远程后端（持续 SSE 连接）
	remote *daemonRemoteBackend

	// 生命周期
	stopCh chan struct{}
}

func newDaemonHandler() *daemonHandler {
	return &daemonHandler{stopCh: make(chan struct{})}
}

// ===== 本地 homed 连接 =====

func (h *daemonHandler) connectHome(cfg *Config) error {
	h.homeCfg = cfg
	if cfg.Remote != "" {
		return fmt.Errorf("daemon: remote mode uses remote backend")
	}
	if cfg.Socket == "" {
		cfg.Socket = discoverSocket("")
	}
	c, err := net.DialTimeout("unix", cfg.Socket, 5*time.Second)
	if err != nil {
		return fmt.Errorf("daemon: connect home: %w", err)
	}
	h.homeConn = c
	h.homeR = bufio.NewReader(c)
	if key := strings.TrimSpace(cfg.APIKey); key != "" {
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if _, err := fmt.Fprintf(c, "/auth %s\n", key); err != nil {
			c.Close()
			h.homeConn = nil
			return fmt.Errorf("daemon: auth send: %w", err)
		}
		line, err := h.homeR.ReadString('\n')
		if err != nil {
			c.Close()
			h.homeConn = nil
			return fmt.Errorf("daemon: auth read: %w", err)
		}
		if strings.Contains(line, "unauthorized") {
			c.Close()
			h.homeConn = nil
			return fmt.Errorf("daemon: auth rejected")
		}
		_ = c.SetReadDeadline(time.Time{})
	}
	log.Printf("[daemon] connected to home %s", cfg.Socket)
	return nil
}

func (h *daemonHandler) closeHome() {
	if h.homeConn != nil {
		h.homeConn.Close()
		h.homeConn = nil
	}
}

func (h *daemonHandler) reconnectHome() {
	cfg := h.homeCfg
	if cfg == nil {
		cfg = discoverConfig("")
	}
	if cfg.Socket == "" && cfg.Remote == "" {
		cfg.Socket = discoverSocket("")
	}
	for i := 0; i < 30; i++ {
		select {
		case <-h.stopCh:
			return
		default:
		}
		h.closeHome()
		time.Sleep(2 * time.Second)
		if err := h.connectHome(cfg); err != nil {
			log.Printf("[daemon] reconnect home (%d/30): %v", i+1, err)
			continue
		}
		log.Printf("[daemon] reconnected to home")
		return
	}
	log.Printf("[daemon] gave up reconnecting to home")
}

// ===== 客户端接入 =====

func (h *daemonHandler) handleClient(c net.Conn) {
	dc := &daemonClient{conn: c}
	cid := fmt.Sprintf("%s", c.RemoteAddr())
	log.Printf("[daemon] client %s connected", cid)
	defer func() {
		c.Close()
		log.Printf("[daemon] client %s disconnected", cid)
	}()

	// 握手：告知客户端本 daemon 是远程后端模式还是本地模式，
	// 客户端据此决定是否把 DoAPI 等远程能力路由过来。
	if err := dc.writeJSON(map[string]interface{}{
		"kind":   daemonHelloKind,
		"remote": h.remote != nil,
	}); err != nil {
		return
	}

	reader := bufio.NewReader(c)
	for {
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Minute))
		s, err := reader.ReadString('\n')
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			return
		}
		line := strings.TrimSuffix(s, "\n")
		if line == "" {
			continue
		}

		// 控制信封：并发 API 代理
		var env daemonRPCEnvelope
		if json.Unmarshal([]byte(line), &env) == nil && env.RPC != nil {
			req := *env.RPC
			go h.handleRPC(dc, req)
			continue
		}

		// 聊天/命令行：单独 goroutine，保证同一连接的 RPC 不被流式聊天阻塞
		go h.handleChatLine(dc, line)
	}
}

func (h *daemonHandler) handleRPC(dc *daemonClient, req daemonRPCRequest) {
	if req.ID == "" {
		return
	}
	resp := daemonRPCResponse{Kind: daemonRPCRespKind, ID: req.ID}
	if h.remote == nil {
		resp.Error = "daemon is not connected to remote backend"
	} else {
		data, err := h.remote.doAPI(req.Method, req.Path, req.Body)
		if err != nil {
			resp.Error = err.Error()
		} else {
			resp.OK = true
			resp.Data = data
		}
	}
	_ = dc.writeJSON(resp)
}

func (h *daemonHandler) handleChatLine(dc *daemonClient, line string) {
	h.chatMu.Lock()
	defer h.chatMu.Unlock()
	if h.remote != nil {
		h.remoteChat(dc, line)
		return
	}
	h.localChat(dc, line)
}

// ===== 本地 homed 聊天代理 =====

func (h *daemonHandler) localChat(dc *daemonClient, line string) {
	h.homeMu.Lock()
	if h.homeConn == nil {
		h.homeMu.Unlock()
		_ = writeErrorFrame(dc, "not connected to home")
		return
	}
	if _, err := fmt.Fprintf(h.homeConn, "%s\n", line); err != nil {
		h.homeMu.Unlock()
		_ = writeErrorFrame(dc, "send failed")
		return
	}
	for {
		_ = h.homeConn.SetReadDeadline(time.Now().Add(60 * time.Second))
		respLine, readErr := h.homeR.ReadString('\n')
		if readErr != nil {
			h.homeMu.Unlock()
			log.Printf("[daemon] home read error: %v", readErr)
			_ = writeErrorFrame(dc, "home disconnected")
			h.reconnectHome()
			return
		}
		respLine = strings.TrimSuffix(respLine, "\n")
		if respLine == "" {
			continue
		}
		if err := dc.writeLine(respLine); err != nil {
			h.homeMu.Unlock()
			return
		}
		if isTerminalFrame(respLine) {
			h.homeMu.Unlock()
			return
		}
	}
}

// ===== 远程后端（持久 SSE） =====

type daemonRemoteSink struct {
	frames chan string
	done   chan struct{}
	err    error
	once   sync.Once
}

func newDaemonRemoteSink() *daemonRemoteSink {
	return &daemonRemoteSink{
		frames: make(chan string, 1024),
		done:   make(chan struct{}),
	}
}

func (s *daemonRemoteSink) close() {
	s.once.Do(func() { close(s.done) })
}

func (s *daemonRemoteSink) fail(err error) {
	s.once.Do(func() {
		s.err = err
		close(s.done)
	})
}

type daemonRemoteBackend struct {
	remoteURL string
	apiKey    string

	mu     sync.Mutex
	rc     *remoteConn
	lost   chan struct{}
	active *daemonRemoteSink
}

func newDaemonRemoteBackend(cfg *Config) *daemonRemoteBackend {
	return &daemonRemoteBackend{remoteURL: cfg.Remote, apiKey: cfg.APIKey}
}

func (b *daemonRemoteBackend) ensure() (*remoteConn, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.rc != nil {
		return b.rc, nil
	}
	rc, err := dialRemoteRaw(b.remoteURL, b.apiKey)
	if err != nil {
		return nil, err
	}
	if err := rc.ensureSSE(); err != nil {
		rc.Close()
		return nil, fmt.Errorf("SSE connect: %w", err)
	}
	lost := make(chan struct{})
	b.rc = rc
	b.lost = lost
	log.Printf("[daemon] connected to remote backend %s", b.remoteURL)
	go b.drainLoop(rc, lost)
	return rc, nil
}

func (b *daemonRemoteBackend) drainLoop(rc *remoteConn, lost chan struct{}) {
	for {
		line, err := rc.ReadLine()
		if err != nil {
			b.mu.Lock()
			if b.rc == rc {
				b.rc = nil
				if b.active != nil {
					b.active.fail(fmt.Errorf("remote backend stream: %w", err))
				}
				close(lost)
			}
			b.mu.Unlock()
			_ = rc.Close()
			return
		}
		b.mu.Lock()
		sink := b.active
		b.mu.Unlock()
		if sink != nil {
			select {
			case sink.frames <- line:
			case <-sink.done:
			}
		}
	}
}

func (b *daemonRemoteBackend) setActive(rc *remoteConn, sink *daemonRemoteSink) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.rc != rc {
		return false
	}
	b.active = sink
	return true
}

func (b *daemonRemoteBackend) clearActive(sink *daemonRemoteSink) {
	b.mu.Lock()
	if b.active == sink {
		b.active = nil
	}
	b.mu.Unlock()
}

func (b *daemonRemoteBackend) warmLoop(stopCh <-chan struct{}) {
	for {
		select {
		case <-stopCh:
			return
		default:
		}
		if _, err := b.ensure(); err != nil {
			log.Printf("[daemon] remote backend connect failed: %v (retry 5s)", err)
			select {
			case <-stopCh:
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		b.mu.Lock()
		lost := b.lost
		b.mu.Unlock()
		select {
		case <-stopCh:
			return
		case <-lost:
			log.Printf("[daemon] remote backend SSE lost, reconnecting")
			select {
			case <-stopCh:
				return
			case <-time.After(1 * time.Second):
			}
		}
	}
}

func (b *daemonRemoteBackend) doAPI(method, path, body string) (map[string]interface{}, error) {
	rc, err := b.ensure()
	if err != nil {
		return nil, err
	}
	data, err := rc.DoAPI(method, path, body)
	if err == nil {
		return data, nil
	}
	b.mu.Lock()
	current := b.rc == rc
	b.mu.Unlock()
	if !current {
		if rc2, err2 := b.ensure(); err2 == nil {
			return rc2.DoAPI(method, path, body)
		}
	}
	return nil, err
}

func (b *daemonRemoteBackend) close() {
	b.mu.Lock()
	rc := b.rc
	b.rc = nil
	sink := b.active
	b.mu.Unlock()
	if sink != nil {
		sink.close()
	}
	if rc != nil {
		_ = rc.Close()
	}
}

func (h *daemonHandler) remoteChat(dc *daemonClient, line string) {
	b := h.remote
	if b == nil {
		_ = writeErrorFrame(dc, "remote backend unavailable")
		return
	}
	rc, err := b.ensure()
	if err != nil {
		_ = writeErrorFrame(dc, "remote backend: "+err.Error())
		return
	}
	sink := newDaemonRemoteSink()
	if !b.setActive(rc, sink) {
		sink.close()
		_ = writeErrorFrame(dc, "remote backend disconnected")
		return
	}
	defer func() {
		b.clearActive(sink)
		sink.close()
	}()

	if err := rc.Send(line); err != nil {
		_ = writeErrorFrame(dc, "remote: "+err.Error())
		return
	}
	for {
		select {
		case frame := <-sink.frames:
			if err := dc.writeLine(frame); err != nil {
				return
			}
			if isTerminalFrame(frame) || isRemoteTurnDoneFrame(frame) {
				return
			}
		case <-sink.done:
			for {
				select {
				case frame := <-sink.frames:
					if err := dc.writeLine(frame); err != nil {
						return
					}
					if isTerminalFrame(frame) || isRemoteTurnDoneFrame(frame) {
						return
					}
				default:
					if sink.err != nil {
						_ = writeErrorFrame(dc, "remote backend: "+sink.err.Error())
					}
					return
				}
			}
		}
	}
}

// ===== 启动入口 =====

func runDaemon(cfg *Config) {
	lock, lockErr := acquireDaemonLock()
	if lockErr != nil {
		log.Printf("[daemon] %v; exit", lockErr)
		return
	}
	if lock != nil {
		defer lock.Close()
	}
	if daemonIsRunning() {
		log.Printf("[daemon] already running; exit")
		return
	}

	dh := newDaemonHandler()

	// 远程模式：daemon 持有到 webui 的持久 SSE 连接，TUI/-chat 接入 daemon；
	// 本地模式：复用 daemon 到 homed 的持久连接。
	if cfg.Remote != "" {
		dh.remote = newDaemonRemoteBackend(cfg)
		log.Printf("[daemon] remote backend mode: %s", cfg.Remote)
		go dh.remote.warmLoop(dh.stopCh)
	} else if cfg.Socket != "" {
		if err := dh.connectHome(cfg); err != nil {
			log.Printf("[daemon] home connect failed: %v (continue with device bridge only)", err)
			dh.homeConn = nil
		}
	} else {
		log.Printf("[daemon] no home socket configured, running device bridge only")
	}
	defer dh.closeHome()
	if dh.remote != nil {
		defer dh.remote.close()
	}

	// 启动设备桥（设备网关场景下为核心职责）
	startDaemonDeviceBridge(cfg)

	// 监听 Unix socket
	sockPath := daemonSocketPath()
	os.Remove(sockPath)
	os.MkdirAll(filepath.Dir(sockPath), 0755)

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "daemon: listen %s: %v\n", sockPath, err)
		os.Exit(1)
	}
	defer func() {
		ln.Close()
		os.Remove(sockPath)
	}()

	log.Printf("[daemon] listening on %s", sockPath)
	fmt.Printf("waiter daemon started\n  socket: %s\n  press Ctrl+C to stop\n", sockPath)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		log.Printf("[daemon] shutting down")
		safeclose.Safe(&dh.stopOnce, dh.stopCh)
		dh.closeHome()
		if dh.remote != nil {
			dh.remote.close()
		}
		ln.Close()
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-dh.stopCh:
				log.Printf("[daemon] stopped")
				return
			default:
				log.Printf("[daemon] accept error: %v", err)
				continue
			}
		}
		go dh.handleClient(conn)
	}
}

// ===== Socket 工具 =====

func daemonSocketPath() string {
	home, _ := os.UserHomeDir()
	if home == "" {
		home = "/tmp"
	}
	return filepath.Join(home, ".homeagent", daemonSocketName)
}

func daemonIsRunning() bool {
	sock := daemonSocketPath()
	c, err := net.DialTimeout("unix", sock, 500*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func startDaemonDeviceBridge(cfg *Config) {
	dg := cfg.DeviceGateway
	dt := cfg.DeviceToken
	if dg == "" && cfg.Remote != "" {
		if discovered, err := discoverGateway(cfg.Remote, cfg.APIKey, 5*time.Second); err == nil {
			dg = discovered
			log.Printf("[daemon] device gateway discovered: %s", discovered)
		} else {
			log.Printf("[daemon] device gateway discovery failed: %v", err)
		}
	}
	if dg == "" || dt == "" {
		log.Printf("[daemon] device bridge not configured (device_gateway/device_token empty)")
		return
	}
	// ★ 命令白名单必须在**这里**也赋值一次。
	// 原因：daemon 模式（waiter --daemon，生产两台都这么跑）走的是本函数，不经过 main.go 里那处赋值。
	// 赋值放在 goroutine 之前：白名单在收到第一帧命令时就要就绪。
	if len(cfg.DeviceCmdAllowlist) > 0 {
		deviceCmdAllowed = buildCmdMatcher(cfg.DeviceCmdAllowlist)
		printlnC(colorGreen, fmt.Sprintf("device cmd allowlist: %d 条（来自 waiter.yaml）",
			len(cfg.DeviceCmdAllowlist)))
	} else {
		printlnC(colorGreen, fmt.Sprintf("device cmd allowlist: 默认 %d 条（waiter.yaml 未配置 device_cmd_allowlist）",
			len(defaultCmdAllowlist)))
	}

	// 设备桥重连循环：WS 断开时自动重连，并保留配置中的本地授权状态。
	go runDeviceBridgeLoop(dg, dt, cfg.DeviceAuthorized)
}

// runDeviceBridgeLoop 无限重连循环：建立设备桥 → 等待断开 → 重连。
func runDeviceBridgeLoop(gateway, token string, authorized bool) {
	for {
		bridge, err := connectDeviceBridge(gateway, token, authorized)
		if err != nil {
			log.Printf("[daemon] device bridge connect failed: %v, retrying in 5s", err)
			time.Sleep(5 * time.Second)
			continue
		}
		log.Printf("[daemon] device bridge connected, waiting...")
		bridge.Wait() // 阻塞直到断开
		log.Printf("[daemon] device bridge disconnected, reconnecting in 3s")
		time.Sleep(3 * time.Second)
	}
}

// connectDeviceBridge 创建并启动一次设备桥，返回 bridge 实例供 Wait()。
func connectDeviceBridge(gateway, token string, authorized bool) (*client.Bridge, error) {
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "local"
	}
	deviceID := "waiter-" + sanitizeID(hostname)

	caps := []string{
		"status", "cmdrun", "deviceinfo", "cmdresult",
		"computeruse", "screensee", "clipboardsee", "clipboardsue",
		"camerasue", "speakeruse", "screensue",
	}

	info := map[string]interface{}{
		"hostname": hostname,
		"platform": runtime.GOOS,
		"arch":     runtime.GOARCH,
		"cpus":     runtime.NumCPU(),
	}

	// 确保 gateway URL 格式正确
	gw := gateway
	if !strings.HasPrefix(gw, "ws://") && !strings.HasPrefix(gw, "wss://") {
		gw = "ws://" + gw
	}
	if !strings.Contains(gw, "/api/v1/device/ws") {
		gw = gw + "/api/v1/device/ws"
	}

	bridge := client.New(gw, token, deviceID, hostname, caps, info)
	bridge.SetAuthorized(authorized)

	cr := client.NewCmdRouter()
	cr.Handle("homeagent-", handleHomeagentCmd)
	cr.HandleDefault(handleShellCmd)
	bridge.OnCmd(func(reqID, command, cmdType string) {
		if cmdType == "homeagent" {
			handleHomeagentCmd(reqID, command)
			return
		}
		cr.Dispatch(reqID, command)
	})

	if err := bridge.Start(); err != nil {
		return nil, err
	}

	// 设置全局变量供 sendBridgeResult 使用
	deviceBridge = bridge
	deviceBridgeID = deviceID

	return bridge, nil
}
