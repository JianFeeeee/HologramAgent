package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/JianFeeeee/HologramAgent/internal/devicebridge/client"
	"github.com/JianFeeeee/HologramAgent/internal/meta"
)

// maxOverlayBytes 防止超长内容在 TUI 中占用过多内存。
const maxOverlayBytes = 1 << 20

// ===== 网关发现 / 地址规范化（与 waiter/GUI 保持一致）=====

const gatewayDiscoveryPath = "/api/v1/device/gateway"

type gatewayDiscoveryResponse struct {
	Available bool   `json:"available"`
	URL       string `json:"url"`
	URLPortal string `json:"url_portal"`
	Reason    string `json:"reason"`
}

func normalizeGateway(addr string) string {
	g := strings.TrimSpace(addr)
	if g == "" {
		return ""
	}
	if strings.HasPrefix(g, "ws://") || strings.HasPrefix(g, "wss://") {
		if strings.Contains(g, "/api/v1/device/ws") {
			return g
		}
		return strings.TrimRight(g, "/") + "/api/v1/device/ws"
	}
	if strings.HasPrefix(g, "https://") {
		g = "wss://" + strings.TrimPrefix(g, "https://")
	} else if strings.HasPrefix(g, "http://") {
		g = "ws://" + strings.TrimPrefix(g, "http://")
	} else {
		g = "ws://" + g
	}
	if strings.Contains(g, "/api/v1/device/ws") {
		return g
	}
	return strings.TrimRight(g, "/") + "/api/v1/device/ws"
}

// discoverGatewayURL 向门户查询设备网关的权威地址（与 waiter 相同契约）。
func discoverGatewayURL(portalURL, token string, timeout time.Duration) (string, error) {
	base := strings.TrimSpace(portalURL)
	if base == "" {
		return "", fmt.Errorf("门户地址为空")
	}
	switch {
	case strings.HasPrefix(base, "wss://"):
		base = "https://" + strings.TrimPrefix(base, "wss://")
	case strings.HasPrefix(base, "ws://"):
		base = "http://" + strings.TrimPrefix(base, "ws://")
	case !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://"):
		base = "http://" + base
	}
	if i := strings.Index(base, "/api/v1/"); i >= 0 {
		base = base[:i]
	}
	base = strings.TrimRight(base, "/")
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	hc := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodGet, base+gatewayDiscoveryPath, nil)
	if err != nil {
		return "", err
	}
	if token != "" {
		req.Header.Set("X-API-Key", token)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("发现端点返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var d gatewayDiscoveryResponse
	if err := json.Unmarshal(body, &d); err != nil {
		return "", fmt.Errorf("发现响应无法解析: %w", err)
	}
	if !d.Available {
		msg := d.Reason
		if msg == "" {
			msg = "服务端报告设备网关不可用"
		}
		return "", fmt.Errorf("%s", msg)
	}
	if p := strings.TrimSpace(d.URLPortal); p != "" {
		return p, nil
	}
	if p := strings.TrimSpace(d.URL); p != "" {
		return p, nil
	}
	return "", fmt.Errorf("服务端未给出可用网关地址")
}

func (d *Daemon) resolveGateway() (string, error) {
	if strings.TrimSpace(d.cfg.DeviceGateway) != "" {
		return normalizeGateway(d.cfg.DeviceGateway), nil
	}
	gw, err := discoverGatewayURL(d.cfg.ServerURL, d.cfg.APIKey, 4*time.Second)
	if err == nil && strings.TrimSpace(gw) != "" {
		return normalizeGateway(gw), nil
	}
	fallback := normalizeGateway(d.cfg.ServerURL)
	if err == nil {
		err = fmt.Errorf("发现端点未返回地址")
	}
	return fallback, fmt.Errorf("网关自动发现失败，回退 %s: %w", fallback, err)
}

// ===== Daemon =====

type Daemon struct {
	cfg     *Config
	log     *log.Logger
	hub     *Hub
	clip    *ClipboardStore
	sampler *TelemetrySampler
	ctx     context.Context
}

func runDaemon(ctx context.Context, cfg *Config, logger *log.Logger) error {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return fmt.Errorf("创建数据目录失败: %w", err)
	}
	sockDir := filepath.Dir(cfg.SocketPath)
	if err := os.MkdirAll(sockDir, 0o700); err != nil {
		return fmt.Errorf("创建 socket 目录失败: %w", err)
	}
	// 已有 daemon 在监听则直接退出（避免重复实例抢 socket）
	if _, err := os.Stat(cfg.SocketPath); err == nil {
		if conn, derr := net.DialTimeout("unix", cfg.SocketPath, 400*time.Millisecond); derr == nil {
			_ = conn.Close()
			return fmt.Errorf("已有 daemon 在监听 %s", cfg.SocketPath)
		}
		_ = os.Remove(cfg.SocketPath)
	}
	ln, err := net.Listen("unix", cfg.SocketPath)
	if err != nil {
		return fmt.Errorf("监听 unix socket 失败: %w", err)
	}
	if err := os.Chmod(cfg.SocketPath, 0o600); err != nil {
		logger.Printf("[daemon] chmod socket: %v", err)
	}
	defer func() {
		_ = ln.Close()
		_ = os.Remove(cfg.SocketPath)
	}()

	clip := NewClipboardStore(cfg.DataDir, cfg.ClipboardMaxBytes)
	clip.Load()
	hub := NewHub(cfg, logger, clip)
	d := &Daemon{
		cfg:     cfg,
		log:     logger,
		hub:     hub,
		clip:    clip,
		sampler: NewTelemetrySampler(),
		ctx:     ctx,
	}

	logger.Printf("[daemon] 启动: config=%s server=%s device_id=%s bridge=%v data=%s socket=%s",
		configPathForLog(), cfg.ServerURL, cfg.DeviceID,
		cfg.DeviceEnabled && cfg.DeviceToken != "", cfg.DataDir, cfg.SocketPath)

	// TUI 连接接入
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				select {
				case <-ctx.Done():
					return
				default:
				}
				if ne, ok := err.(net.Error); ok && ne.Temporary() {
					time.Sleep(100 * time.Millisecond)
					continue
				}
				logger.Printf("[daemon] accept 退出: %v", err)
				return
			}
			go hub.ServeConn(conn)
		}
	}()
	go d.telemetryLoop(ctx)
	go d.overlayLoop(ctx)
	go d.bridgeLoop(ctx)

	<-ctx.Done()
	logger.Printf("[daemon] 收到退出信号，停止服务")
	return nil
}

var currentConfigPath string

func configPathForLog() string {
	if currentConfigPath != "" {
		return currentConfigPath
	}
	return "(default)"
}

func (d *Daemon) telemetryLoop(ctx context.Context) {
	collect := func() {
		t := d.sampler.Collect()
		d.hub.SetTelemetry(t)
	}
	collect()
	interval := time.Duration(d.cfg.TelemetryIntervalSec) * time.Second
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			collect()
		}
	}
}

func (d *Daemon) overlayLoop(ctx context.Context) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.hub.ExpireOverlays()
		}
	}
}

func nextBackoff(cur time.Duration) time.Duration {
	if cur <= 0 {
		return 2 * time.Second
	}
	next := cur * 2
	if next > 30*time.Second {
		next = 30 * time.Second
	}
	return next
}

func sleepWithCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func piCaps() []string {
	// 只声明本客户端真实支持的能力：纯终端无摄像头/屏幕抓取/键鼠注入。
	// （服务端对含 cmdrun 的设备按全能力兼容处理，未实现能力会收到明确错误提示。）
	return []string{
		"status", "cmdrun", "deviceinfo", "cmdresult",
		"clipboardsee", "clipboardsue", "screensue",
	}
}

func piInfo() map[string]interface{} {
	host, _ := os.Hostname()
	info := map[string]interface{}{
		"hostname": host,
		"platform": runtime.GOOS,
		"arch":     runtime.GOARCH,
		"cpus":     runtime.NumCPU(),
		"version":  meta.Version,
		"ui":       "pi-tui",
		"role":     "raspberry-pi-terminal",
	}
	if m := readTrimmed("/proc/device-tree/model", 128); m != "" {
		info["model"] = m
	}
	if k := readTrimmed("/proc/sys/kernel/osrelease", 64); k != "" {
		info["kernel"] = k
	}
	return info
}

func (d *Daemon) bridgeLoop(ctx context.Context) {
	disabled := func(reason string) {
		d.hub.SetBridge(BridgeStatus{Enabled: false, Status: "disabled", DeviceID: d.cfg.DeviceID, LastError: reason})
	}
	if !d.cfg.DeviceEnabled {
		disabled("device_enabled=false")
		return
	}
	if strings.TrimSpace(d.cfg.DeviceToken) == "" {
		disabled("未配置 device_token")
		return
	}

	backoff := 2 * time.Second
	for ctx.Err() == nil {
		gateway, gerr := d.resolveGateway()
		if gerr != nil {
			d.log.Printf("[bridge] %v", gerr)
		}
		if gateway == "" {
			d.hub.SetBridge(BridgeStatus{Enabled: true, Status: "disconnected", DeviceID: d.cfg.DeviceID, LastError: "网关地址为空"})
			if !sleepWithCtx(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff)
			continue
		}
		d.hub.SetBridge(BridgeStatus{Enabled: true, Status: "connecting", DeviceID: d.cfg.DeviceID})
		d.log.Printf("[bridge] 连接 %s", gateway)

		br := client.New(gateway, d.cfg.DeviceToken, d.cfg.DeviceID, d.cfg.DeviceName, piCaps(), piInfo())
		br.SetAuthorized(d.cfg.DeviceAuthorized)
		br.SetPingInterval(30 * time.Second)
		boundCh := make(chan struct{}, 1)
		rejectCh := make(chan string, 1)
		br.OnBoundState(func(bound bool, reason string) {
			if bound {
				select {
				case boundCh <- struct{}{}:
				default:
				}
			} else {
				select {
				case rejectCh <- reason:
				default:
				}
			}
		})
		ctrl := &DeviceController{d: d, br: br}
		br.OnCmd(func(reqID, command, cmdType string) {
			go ctrl.Handle(reqID, command, cmdType)
		})
		br.OnPush(func(reqID, typ, payload, meta string) {
			go d.handlePushText(reqID, typ, payload, meta)
		})
		br.OnData(func(reqID, kind, mimeType string, data []byte) {
			cp := append([]byte(nil), data...)
			go d.handlePushBinary(reqID, kind, mimeType, cp)
		})

		if err := br.Start(); err != nil {
			d.log.Printf("[bridge] 连接失败: %v", err)
			d.hub.SetBridge(BridgeStatus{Enabled: true, Status: "disconnected", DeviceID: d.cfg.DeviceID, LastError: err.Error()})
			if !sleepWithCtx(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff)
			continue
		}
		d.hub.SetBridge(BridgeStatus{Enabled: true, Status: "connected", Connected: true, DeviceID: d.cfg.DeviceID})

		doneCh := make(chan struct{})
		go func() {
			br.Wait()
			close(doneCh)
		}()
		bindTimer := time.NewTimer(15 * time.Second)
		bindTimeout := bindTimer.C
		wasBound := false
		reason := ""
		stop := false
	waitLoop:
		for {
			select {
			case <-ctx.Done():
				stop = true
				break waitLoop
			case <-boundCh:
				wasBound = true
				backoff = 2 * time.Second
				if !bindTimer.Stop() && bindTimeout != nil {
					select {
					case <-bindTimer.C:
					default:
					}
				}
				bindTimeout = nil
				d.hub.SetBridge(BridgeStatus{Enabled: true, Status: "bound", Connected: true, Bound: true, DeviceID: d.cfg.DeviceID})
			case r := <-rejectCh:
				reason = r
				d.hub.SetBridge(BridgeStatus{Enabled: true, Status: "bind_rejected", Connected: true, Bound: false, DeviceID: d.cfg.DeviceID, LastError: r})
				if r == "" {
					reason = "bind rejected"
				}
				break waitLoop
			case <-bindTimeout:
				if br.Bound() {
					bindTimeout = nil
					continue
				}
				if br.BindError() != "" {
					reason = br.BindError()
					d.hub.SetBridge(BridgeStatus{Enabled: true, Status: "bind_rejected", Connected: true, Bound: false, DeviceID: d.cfg.DeviceID, LastError: reason})
				} else {
					reason = "bind 确认超时"
					d.hub.SetBridge(BridgeStatus{Enabled: true, Status: "disconnected", Connected: false, DeviceID: d.cfg.DeviceID, LastError: reason})
				}
				break waitLoop
			case <-doneCh:
				if reason == "" {
					if be := br.BindError(); be != "" && !wasBound {
						reason = be
						d.hub.SetBridge(BridgeStatus{Enabled: true, Status: "bind_rejected", Connected: false, Bound: false, DeviceID: d.cfg.DeviceID, LastError: be})
					} else {
						reason = "连接断开"
						d.hub.SetBridge(BridgeStatus{Enabled: true, Status: "disconnected", Connected: false, Bound: false, DeviceID: d.cfg.DeviceID, LastError: reason})
					}
				}
				break waitLoop
			}
		}
		bindTimer.Stop()
		br.Stop()
		if stop {
			select {
			case <-doneCh:
			case <-time.After(2 * time.Second):
			}
			return
		}
		// 等待底层读循环真正退出，避免旧连接回调/发送干扰下一轮
		select {
		case <-doneCh:
		case <-time.After(2 * time.Second):
		}
		if reason != "" {
			d.log.Printf("[bridge] %s", reason)
		}
		wait := backoff
		if wasBound && reason == "连接断开" {
			wait = 2 * time.Second
			backoff = 2 * time.Second
		} else {
			backoff = nextBackoff(backoff)
		}
		if !sleepWithCtx(ctx, wait) {
			return
		}
	}
}

// ===== 设备命令执行 =====

type DeviceController struct {
	d  *Daemon
	br *client.Bridge
}

func (c *DeviceController) send(reqID, status, output, errMsg string) {
	output = strings.ToValidUTF8(output, "?")
	if len(output) > 256<<10 {
		output = output[:200<<10] + "\n…[输出过长，已截断]…\n" + output[len(output)-32<<10:]
	}
	c.br.SendResult(reqID, status, output, errMsg)
}

func (c *DeviceController) Handle(reqID, command, cmdType string) {
	defer func() {
		if r := recover(); r != nil {
			c.d.log.Printf("[cmd] panic req=%s: %v", reqID, r)
			c.send(reqID, "error", "", fmt.Sprintf("设备端执行异常: %v", r))
		}
	}()
	cmdType = strings.ToLower(strings.TrimSpace(cmdType))
	trimmed := strings.TrimSpace(command)
	if cmdType == "homeagent" || strings.HasPrefix(trimmed, "homeagent-") {
		c.handleHomeagent(reqID, command)
		return
	}
	out, err := c.d.runShell(c.d.ctx, command)
	if err != nil {
		c.send(reqID, "error", out, err.Error())
		return
	}
	c.send(reqID, "ok", out, "")
}

func (c *DeviceController) handleHomeagent(reqID, command string) {
	capability, args := client.ParseHomeagentCmd(command)
	switch capability {
	case "status":
		c.execStatus(reqID)
	case "deviceinfo":
		c.execDeviceInfo(reqID)
	case "screensue":
		c.execScreensue(reqID, args)
	case "clipboardsee":
		c.send(reqID, "ok", c.d.clip.Get(), "")
	case "clipboardsue":
		if args == "" {
			c.send(reqID, "error", "", "clipboardsue 需要文字参数")
			return
		}
		if err := c.d.clip.Set(args); err != nil {
			c.send(reqID, "error", "", err.Error())
			return
		}
		c.d.hub.SetClipboardMeta(len(args))
		c.send(reqID, "ok", fmt.Sprintf("clipboard updated (%d chars)", len(args)), "")
	case "screensee":
		c.send(reqID, "error", "", "此设备是纯终端 Pi 客户端（无图形屏幕），不支持 screensee 截图；请使用 screensue 展示文字或 status/deviceinfo 读取状态")
	case "computeruse", "camerasue", "speakeruse":
		c.send(reqID, "error", "", fmt.Sprintf("此设备是纯终端 Pi 客户端，不支持 %s；可用能力: %s", capability, strings.Join(piCaps(), ", ")))
	default:
		c.send(reqID, "error", "", "unknown capability: "+capability)
	}
}

func looksLikeHTML(s string) bool {
	low := strings.ToLower(s)
	if !strings.Contains(low, "<") || !strings.Contains(low, ">") {
		return false
	}
	for _, tag := range []string{"<html", "<body", "<div", "<p>", "<p ", "<br", "<h1", "<h2", "<table", "<span", "<style", "<ul", "<ol", "<pre", "<!doctype"} {
		if strings.Contains(low, tag) {
			return true
		}
	}
	return false
}

func parseScreensueArgs(args string, defaultDuration int) (content string, duration int, err error) {
	trimmed := strings.TrimSpace(args)
	if trimmed == "" {
		return "", 0, fmt.Errorf("screensue 内容不能为空")
	}
	duration = defaultDuration
	tokens := strings.Fields(trimmed)
	if len(tokens) >= 2 && isAllDigits(tokens[0]) {
		n, e := strconv.Atoi(tokens[0])
		if e != nil || n < 0 || n > 3600 {
			return "", 0, fmt.Errorf("screensue 时长需在 0..3600 秒（0=常驻）")
		}
		duration = n
		idx := strings.Index(trimmed, tokens[0])
		if idx >= 0 {
			trimmed = strings.TrimSpace(trimmed[idx+len(tokens[0]):])
		} else {
			trimmed = strings.TrimSpace(strings.Join(tokens[1:], " "))
		}
		content = trimmed
	} else {
		content = trimmed
	}
	if content == "" {
		return "", 0, fmt.Errorf("screensue 内容不能为空")
	}
	if duration < 0 || duration > 3600 {
		return "", 0, fmt.Errorf("screensue 时长需在 0..3600 秒（0=常驻）")
	}
	if len(content) > maxOverlayBytes {
		return "", 0, fmt.Errorf("screensue 内容过大（%d 字节 > 上限 %d 字节）", len(content), maxOverlayBytes)
	}
	return content, duration, nil
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (c *DeviceController) execScreensue(reqID, args string) {
	content, duration, err := parseScreensueArgs(args, c.d.cfg.ScreensueDuration)
	if err != nil {
		c.send(reqID, "error", "", err.Error())
		return
	}
	id := fmt.Sprintf("screensue-%d", time.Now().UnixNano())
	html := looksLikeHTML(content)
	c.d.hub.SetOverlay(id, content, html, duration, "remotedevice")
	// 立即回执，不阻塞等待展示时长结束（服务端工具同步等回执）。
	durText := fmt.Sprintf("%ds", duration)
	if duration == 0 {
		durText = "常驻"
	}
	c.send(reqID, "ok", fmt.Sprintf("screensue displayed on TUI (%d chars, %s)", len(content), durText), "")
}

func (c *DeviceController) execStatus(reqID string) {
	t := c.d.sampler.Collect()
	snap := c.d.hub.Snapshot()
	usedMem := uint64(0)
	if t.MemTotal >= t.MemAvail {
		usedMem = t.MemTotal - t.MemAvail
	}
	usedDisk := t.DiskUsed
	payload := map[string]interface{}{
		"device":        "hologram-pi-client",
		"ui":            "tui",
		"hostname":      t.Hostname,
		"model":         t.Model,
		"platform":      runtime.GOOS,
		"arch":          runtime.GOARCH,
		"kernel":        t.Kernel,
		"version":       meta.Version,
		"cpus":          t.Cores,
		"uptime":        formatDuration(t.UptimeSec),
		"uptime_sec":    t.UptimeSec,
		"loadavg":       []float64{t.Load1, t.Load5, t.Load15},
		"cpu_percent":   t.CPUPercent,
		"temperature_c": t.TempC,
		"memory": map[string]interface{}{
			"total": t.MemTotal, "available": t.MemAvail, "used": usedMem,
		},
		"swap": map[string]interface{}{
			"total": t.SwapTotal, "free": t.SwapFree,
		},
		"disk": map[string]interface{}{
			"total": t.DiskTotal, "used": usedDisk,
		},
		"network": map[string]interface{}{
			"rx_bps": t.NetRxRate, "tx_bps": t.NetTxRate,
			"rx_total": t.NetRxTotal, "tx_total": t.NetTxTotal,
		},
		"capabilities":   piCaps(),
		"bridge":         snap.Bridge,
		"chat":           snap.Chat,
		"overlay_active": snap.Overlay != nil,
		"summary": fmt.Sprintf("host=%s cpu=%.1f%% mem=%s/%s temp=%.1fC load=%.2f disk=%s/%s",
			t.Hostname, t.CPUPercent, formatBytes(usedMem), formatBytes(t.MemTotal),
			t.TempC, t.Load1, formatBytes(usedDisk), formatBytes(t.DiskTotal)),
	}
	if t.NvmeTempC > 0 {
		payload["nvme_temp_c"] = t.NvmeTempC
	}
	if t.NvmeTotal > 0 {
		payload["nvme"] = map[string]interface{}{"total": t.NvmeTotal, "used": t.NvmeUsed}
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		c.send(reqID, "error", "", err.Error())
		return
	}
	c.send(reqID, "ok", string(raw), "")
}

func (c *DeviceController) execDeviceInfo(reqID string) {
	payload := map[string]interface{}{
		"device_id":   c.d.cfg.DeviceID,
		"device_name": c.d.cfg.DeviceName,
		"kind":        "terminal",
		"caps":        piCaps(),
		"authorized":  c.d.cfg.DeviceAuthorized,
		"info":        piInfo(),
		"server_url":  c.d.cfg.ServerURL,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		c.send(reqID, "error", "", err.Error())
		return
	}
	c.send(reqID, "ok", string(raw), "")
}

// ===== 远程只读命令白名单 =====

// defaultAllowCommands 是精确命令行白名单。故意保守：设备桥的 cmdrun 由
// agent 触发，默认只放行诊断类只读命令。用户可在配置 extra_allow_commands
// 中追加可信命令（追加项也按整行精确匹配）。
var defaultAllowCommands = []string{
	"uptime", "uname", "uname -a", "hostname", "date", "whoami",
	"free", "free -h", "free -m",
	"df", "df -h", "df -h /", "df -h /root", "df -h /tmp", "df -h /var", "df -h /boot",
	"ls", "ls -la", "ls -l",
	"ls -la /", "ls -la /root", "ls -la /tmp", "ls -la /home", "ls -la /var/log", "ls -la /boot",
	"ps", "ps aux", "ps w", "w", "who",
	"cat /etc/os-release",
	"cat /proc/uptime", "cat /proc/loadavg", "cat /proc/meminfo", "cat /proc/cpuinfo",
	"cat /proc/version", "cat /proc/sys/kernel/osrelease", "cat /proc/device-tree/model",
	"cat /sys/class/thermal/thermal_zone0/temp",
	"vcgencmd measure_temp", "vcgencmd measure_volts", "vcgencmd get_throttled", "vcgencmd version",
	"dmesg | tail -n 20", "dmesg | tail -n 50",
	"ip addr", "ip -br addr", "ip link", "ip route",
	"ss -tulpn", "ss -tlnp", "netstat -tulpn",
	"lsblk", "lsblk -f", "blkid",
}

func normalizeCmdline(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func (d *Daemon) allowedCommandSet() map[string]bool {
	set := make(map[string]bool, len(defaultAllowCommands)+len(d.cfg.ExtraAllowCommands))
	for _, c := range defaultAllowCommands {
		set[normalizeCmdline(c)] = true
	}
	for _, c := range d.cfg.ExtraAllowCommands {
		if n := normalizeCmdline(c); n != "" {
			set[n] = true
		}
	}
	return set
}

func (d *Daemon) runShell(ctx context.Context, command string) (string, error) {
	norm := normalizeCmdline(command)
	if norm == "" {
		return "", fmt.Errorf("命令为空")
	}
	if !d.allowedCommandSet()[norm] {
		return "", fmt.Errorf("命令不在只读白名单内，已拒绝: %s（可在配置 extra_allow_commands 添加，或使用 homeagent-status/deviceinfo/clipboardsue/screensue）", norm)
	}
	// 校验后的白名单行被拆成 argv 直接执行（不经过 shell），
	// 因此即使 extra_allow_commands 含特殊字符也不会被 shell 解释。
	segments := make([][]string, 0, 2)
	for _, part := range strings.Split(norm, "|") {
		fields := strings.Fields(part)
		if len(fields) == 0 {
			return "", fmt.Errorf("命令格式无效: %s", norm)
		}
		if _, err := exec.LookPath(fields[0]); err != nil {
			return "", fmt.Errorf("命令不存在: %s", fields[0])
		}
		segments = append(segments, fields)
	}
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	text, err := runAllowedPipeline(cctx, segments)
	if cctx.Err() == context.DeadlineExceeded {
		return text, fmt.Errorf("命令执行超时（8s）")
	}
	if err != nil {
		return text, fmt.Errorf("命令失败: %v", err)
	}
	return text, nil
}

func runAllowedPipeline(ctx context.Context, segments [][]string) (string, error) {
	env := []string{
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"LANG=C", "LC_ALL=C", "TERM=dumb", "HOME=/root",
	}
	cmds := make([]*exec.Cmd, len(segments))
	var lastBuf, errBuf bytes.Buffer
	for i, seg := range segments {
		// seg 已通过 exactMatchAllowed/管道白名单精确校验，逐 argv 直接执行，不经过 shell。
		// nosemgrep: dangerous-exec-command
		// #nosec G204 -- 白名单命令直接 exec，无 shell 拼接
		cmd := exec.CommandContext(ctx, seg[0], seg[1:]...)
		cmd.Env = env
		cmds[i] = cmd
	}
	for i, cmd := range cmds {
		switch {
		case len(cmds) == 1:
			cmd.Stdout = &lastBuf
			cmd.Stderr = &lastBuf
		case i == len(cmds)-1:
			cmd.Stdout = &lastBuf
			cmd.Stderr = &lastBuf
		default:
			pipe, err := cmd.StdoutPipe()
			if err != nil {
				return "", err
			}
			cmds[i+1].Stdin = pipe
		}
		if i > 0 && i < len(cmds)-1 {
			// 中间段 stderr 汇总，避免丢弃诊断
			cmd.Stderr = &errBuf
		}
		if i == 0 && len(cmds) > 2 {
			cmd.Stderr = &errBuf
		}
	}
	for _, cmd := range cmds {
		if err := cmd.Start(); err != nil {
			return "", err
		}
	}
	var firstErr error
	for _, cmd := range cmds {
		if err := cmd.Wait(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	out := lastBuf.String()
	if errBuf.Len() > 0 {
		out = errBuf.String() + out
	}
	if firstErr != nil {
		return strings.ToValidUTF8(out, "?"), firstErr
	}
	return strings.ToValidUTF8(out, "?"), nil
}

// ===== 设备主动投递处理 =====

func (d *Daemon) pushesDir() string {
	return filepath.Join(d.cfg.DataDir, "pushes")
}

func (d *Daemon) savePushFile(reqID, kind, mimeType string, data []byte) (path string, err error) {
	if err := os.MkdirAll(d.pushesDir(), 0o700); err != nil {
		return "", err
	}
	ext := ""
	if mimeType != "" {
		if exts, e := mime.ExtensionsByType(mimeType); e == nil && len(exts) > 0 {
			ext = exts[0]
		}
	}
	switch strings.ToLower(kind) {
	case "image", "audio":
		if ext == "" {
			switch {
			case strings.HasPrefix(mimeType, "image/"):
				ext = ".img"
			case strings.HasPrefix(mimeType, "audio/"):
				ext = ".audio"
			}
		}
	case "file":
		if ext == "" {
			ext = ".bin"
		}
	}
	if ext == "" {
		ext = ".bin"
	}
	base := fmt.Sprintf("push-%d-%s%s", time.Now().UnixMilli(), sanitizeFilename(reqID), ext)
	path = filepath.Join(d.pushesDir(), base)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func (d *Daemon) handlePushBinary(reqID, kind, mimeType string, data []byte) {
	path, err := d.savePushFile(reqID, kind, mimeType, data)
	if err != nil {
		d.log.Printf("[push] 保存二进制投递失败 req=%s: %v", reqID, err)
		return
	}
	if kind == "" {
		kind = "file"
	}
	d.hub.PushFile(map[string]interface{}{
		"req_id": reqID,
		"kind":   kind,
		"mime":   mimeType,
		"path":   path,
		"size":   len(data),
		"saved":  true,
	})
}

func (d *Daemon) handlePushText(reqID, typ, payload, meta string) {
	defer func() {
		if r := recover(); r != nil {
			d.log.Printf("[push] panic req=%s: %v", reqID, r)
		}
	}()
	if typ == "" {
		typ = "text"
	}
	// 小尺寸 data URL 形式的图片/文件兜底解码落盘
	if strings.HasPrefix(payload, "data:") && typ != "text" && typ != "structured" {
		rest := strings.TrimPrefix(payload, "data:")
		if comma := strings.Index(rest, ","); comma >= 0 {
			head, body := rest[:comma], rest[comma+1:]
			if strings.HasSuffix(head, ";base64") {
				mimeType := strings.TrimSuffix(head, ";base64")
				if data, err := base64.StdEncoding.DecodeString(body); err == nil {
					d.handlePushBinary(reqID, typ, mimeType, data)
					return
				}
			}
		}
	}
	// structured 类型做基本校验/格式化，TUI 侧再展示
	if typ == "structured" && payload != "" {
		var anyVal interface{}
		if json.Unmarshal([]byte(payload), &anyVal) == nil {
			if pretty, err := json.MarshalIndent(anyVal, "", "  "); err == nil {
				payload = string(pretty)
			}
		}
	}
	d.hub.PushText(reqID, typ, payload, meta)
}
