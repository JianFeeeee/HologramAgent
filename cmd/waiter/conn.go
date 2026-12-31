package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	haconn "github.com/JianFeeeee/HologramAgent/internal/devicebridge/client"
)

var daemonRPCSeq uint64

type Conn interface {
	Send(line string) error
	ReadLine() (string, error)
	Close() error
}

func dial(cfg *Config) (Conn, error) {
	// 优先接入运行中的 waiter daemon（它持续维持后端连接与设备桥）。
	// 需要确认 daemon 的后端模式与本次配置一致：远程配置接远程 daemon，
	// 本地配置接本地 daemon；不一致再直连兜底。
	if daemonIsRunning() {
		if c, err := dialDaemon(); err == nil {
			if dc, ok := c.(*daemonConn); ok && ((cfg.Remote != "") == dc.remoteMode) {
				if cfg.Remote != "" {
					return newRemoteClientConn(dc), nil
				}
				return dc, nil
			}
			c.Close()
		}
	}
	if cfg.Remote != "" {
		return dialRemote(cfg.Remote, cfg.APIKey)
	}
	return dialLocal(cfg.Socket, cfg.APIKey)
}

func dialLocal(socket, apiKey string) (Conn, error) {
	if socket == "" {
		socket = discoverSocket("")
	}
	c, err := net.DialTimeout("unix", socket, 5*time.Second)
	if err != nil {
		return nil, fmt.Errorf("unix %s: %w", socket, err)
	}
	lc := &localConn{conn: c, r: bufio.NewReader(c)}
	if apiKey != "" {
		if err := lc.Send("/auth " + apiKey); err != nil {
			c.Close()
			return nil, fmt.Errorf("auth send: %w", err)
		}
		line, err := lc.ReadLine()
		if err != nil {
			c.Close()
			return nil, fmt.Errorf("auth read: %w", err)
		}
		if strings.Contains(line, "unauthorized") {
			c.Close()
			return nil, fmt.Errorf("auth rejected: %s", line)
		}
	}
	return lc, nil
}

const (
	daemonHelloKind   = "__waiter_daemon_hello"
	daemonRPCRespKind = "__waiter_rpc_resp"
)

type daemonRPCRequest struct {
	ID     string `json:"id"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Body   string `json:"body"`
}

type daemonRPCEnvelope struct {
	RPC *daemonRPCRequest `json:"__waiter_rpc"`
}

type daemonRPCResponse struct {
	Kind  string                 `json:"kind"`
	ID    string                 `json:"id"`
	OK    bool                   `json:"ok"`
	Data  map[string]interface{} `json:"data,omitempty"`
	Error string                 `json:"error,omitempty"`
}

// daemonConn 是连接到运行中 waiter daemon 的封装。
// 普通行帧（聊天/SSE 转换后的 JSON 行）走帧队列；
// DoAPI 请求封装成带 id 的 RPC 信封，由独立 reader goroutine 解复用，
// 因而 TUI 在流式读聊天帧的同时可以并发调用中断/侧边栏等 HTTP API。
type daemonConn struct {
	conn       net.Conn
	remoteMode bool

	writeMu sync.Mutex

	frameMu   sync.Mutex
	frameCond *sync.Cond
	frames    []string
	frameErr  error

	pendingMu sync.Mutex
	pending   map[string]chan daemonRPCResponse

	closeOnce sync.Once
	closed    chan struct{}
}

func newDaemonConn(c net.Conn, r *bufio.Reader, remoteMode bool) *daemonConn {
	dc := &daemonConn{
		conn:       c,
		remoteMode: remoteMode,
		pending:    make(map[string]chan daemonRPCResponse),
		closed:     make(chan struct{}),
	}
	dc.frameCond = sync.NewCond(&dc.frameMu)
	go dc.readLoop(r)
	return dc
}

func dialDaemon() (Conn, error) {
	sock := daemonSocketPath()
	c, err := net.DialTimeout("unix", sock, 3*time.Second)
	if err != nil {
		return nil, fmt.Errorf("daemon %s: %w", sock, err)
	}
	r := bufio.NewReader(c)
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	line, err := r.ReadString('\n')
	_ = c.SetReadDeadline(time.Time{})
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("daemon handshake: %w", err)
	}
	var hello struct {
		Kind   string `json:"kind"`
		Remote bool   `json:"remote"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &hello); err != nil || hello.Kind != daemonHelloKind {
		c.Close()
		return nil, fmt.Errorf("daemon protocol mismatch")
	}
	return newDaemonConn(c, r, hello.Remote), nil
}

func (c *daemonConn) writeLine(line string) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err := fmt.Fprintf(c.conn, "%s\n", line)
	return err
}

func (c *daemonConn) Send(line string) error {
	return c.writeLine(line)
}

func (c *daemonConn) readLoop(r *bufio.Reader) {
	for {
		s, err := r.ReadString('\n')
		if err != nil {
			c.fail(err)
			return
		}
		line := strings.TrimSuffix(s, "\n")
		if line == "" {
			continue
		}
		var head struct {
			Kind string `json:"kind"`
		}
		if json.Unmarshal([]byte(line), &head) == nil && head.Kind == daemonRPCRespKind {
			var resp daemonRPCResponse
			if json.Unmarshal([]byte(line), &resp) == nil && resp.ID != "" {
				c.pendingMu.Lock()
				ch := c.pending[resp.ID]
				delete(c.pending, resp.ID)
				c.pendingMu.Unlock()
				if ch != nil {
					ch <- resp
				}
			}
			continue
		}
		c.frameMu.Lock()
		if c.frameErr == nil {
			c.frames = append(c.frames, line)
			c.frameCond.Signal()
		}
		c.frameMu.Unlock()
	}
}

func (c *daemonConn) fail(err error) {
	c.frameMu.Lock()
	if c.frameErr == nil {
		c.frameErr = err
	}
	c.frameCond.Broadcast()
	c.frameMu.Unlock()

	c.pendingMu.Lock()
	for id, ch := range c.pending {
		select {
		case ch <- daemonRPCResponse{Kind: daemonRPCRespKind, ID: id, Error: "daemon connection closed"}:
		default:
		}
		delete(c.pending, id)
	}
	c.pendingMu.Unlock()
	_ = c.Close()
}

func (c *daemonConn) ReadLine() (string, error) {
	c.frameMu.Lock()
	defer c.frameMu.Unlock()
	for len(c.frames) == 0 && c.frameErr == nil {
		c.frameCond.Wait()
	}
	if len(c.frames) > 0 {
		line := c.frames[0]
		c.frames = c.frames[1:]
		return line, nil
	}
	if c.frameErr != nil {
		return "", c.frameErr
	}
	return "", io.EOF
}

func (c *daemonConn) DoAPI(method, path, body string) (map[string]interface{}, error) {
	if !c.remoteMode {
		return nil, fmt.Errorf("daemon is not connected to remote backend")
	}
	id := fmt.Sprintf("rpc-%d", atomic.AddUint64(&daemonRPCSeq, 1))
	ch := make(chan daemonRPCResponse, 1)
	c.pendingMu.Lock()
	c.pending[id] = ch
	c.pendingMu.Unlock()

	env := daemonRPCEnvelope{RPC: &daemonRPCRequest{ID: id, Method: method, Path: path, Body: body}}
	payload, err := json.Marshal(env)
	if err != nil {
		c.removePending(id)
		return nil, err
	}
	if err := c.writeLine(string(payload)); err != nil {
		c.removePending(id)
		return nil, err
	}
	timer := time.NewTimer(25 * time.Second)
	defer timer.Stop()
	select {
	case resp := <-ch:
		if !resp.OK {
			if resp.Error == "" {
				resp.Error = "daemon API failed"
			}
			return nil, fmt.Errorf("%s", resp.Error)
		}
		return resp.Data, nil
	case <-timer.C:
		c.removePending(id)
		return nil, fmt.Errorf("daemon API timeout")
	}
}

func (c *daemonConn) removePending(id string) {
	c.pendingMu.Lock()
	delete(c.pending, id)
	c.pendingMu.Unlock()
}

func (c *daemonConn) Close() error {
	c.closeOnce.Do(func() {
		close(c.closed)
		c.frameMu.Lock()
		if c.frameErr == nil {
			c.frameErr = io.EOF
		}
		c.frameCond.Broadcast()
		c.frameMu.Unlock()
		c.pendingMu.Lock()
		for id, ch := range c.pending {
			select {
			case ch <- daemonRPCResponse{Kind: daemonRPCRespKind, ID: id, Error: "daemon connection closed"}:
			default:
			}
			delete(c.pending, id)
		}
		c.pendingMu.Unlock()
		_ = c.conn.Close()
	})
	return nil
}

// remoteClientConn 是按需运行的 waiter 客户端对远程 daemon 的封装：
// daemon 只转发原始 SSE 帧，content/stage/history 映射都在本进程完成。
type remoteClientConn struct {
	dc     *daemonConn
	mapper *remoteEventMapper
	frames []string
}

func newRemoteClientConn(dc *daemonConn) *remoteClientConn {
	w := &remoteClientConn{dc: dc}
	w.mapper = newRemoteEventMapper(w.emit, w.fetchHistory)
	return w
}

func (w *remoteClientConn) emit(frame map[string]interface{}) {
	data, err := json.Marshal(frame)
	if err != nil {
		return
	}
	w.frames = append(w.frames, string(data))
}

func (w *remoteClientConn) fetchHistory(after int64, limit int) (remoteHistoryResponse, error) {
	data, err := w.dc.DoAPI("GET", remoteHistoryPath(after, limit), "")
	if err != nil {
		return remoteHistoryResponse{}, err
	}
	return historyFromAPIData(data)
}

func (w *remoteClientConn) Send(line string) error {
	// 发送前同步基准 seq，保证本轮 after_output 只取本轮的最终回复。
	_ = w.mapper.ensureBaseline()
	return w.dc.Send(line)
}

func (w *remoteClientConn) ReadLine() (string, error) {
	for {
		if len(w.frames) > 0 {
			line := w.frames[0]
			w.frames = w.frames[1:]
			return line, nil
		}
		line, err := w.dc.ReadLine()
		if err != nil {
			return "", err
		}
		if raw, ok := parseRawSSEFrame(line); ok {
			w.mapper.handle(raw.Event, raw.Data)
			continue
		}
		return line, nil
	}
}

func (w *remoteClientConn) DoAPI(method, path, body string) (map[string]interface{}, error) {
	return w.dc.DoAPI(method, path, body)
}

func (w *remoteClientConn) Close() error {
	return w.dc.Close()
}

type localConn struct {
	conn net.Conn
	r    *bufio.Reader
}

func (c *localConn) Send(line string) error {
	_, err := fmt.Fprintf(c.conn, "%s\n", line)
	return err
}

func (c *localConn) ReadLine() (string, error) {
	s, err := c.r.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(s, "\n"), nil
}

func (c *localConn) Close() error {
	return c.conn.Close()
}

func dialRemote(baseURL, apiKey string) (Conn, error) {
	return newRemoteConn(baseURL, apiKey, false), nil
}

// dialRemoteRaw 给常驻 daemon 使用：只维持 SSE/HTTP 连接并转发原始事件帧，
// 不持有聊天语义映射与 history 状态。
func dialRemoteRaw(baseURL, apiKey string) (*remoteConn, error) {
	return newRemoteConn(baseURL, apiKey, true), nil
}

func newRemoteConn(baseURL, apiKey string, rawEvents bool) *remoteConn {
	baseURL = strings.TrimRight(baseURL, "/")
	ctx, cancel := context.WithCancel(context.Background())
	c := &remoteConn{
		baseURL:   baseURL,
		apiKey:    apiKey,
		rawEvents: rawEvents,
		ready:     make(chan struct{}),
		ctx:       ctx,
		cancel:    cancel,
		seenIDs:   make(map[string]struct{}),
	}
	c.cond = sync.NewCond(&c.mu)
	c.apiClient = &http.Client{Timeout: 15 * time.Second}
	c.streamClient = &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second,
			IdleConnTimeout:       90 * time.Second,
		},
	}
	if !rawEvents {
		c.mapper = newRemoteEventMapper(c.queueFrame, c.fetchHistoryDirect)
	}
	return c
}

// remoteConn 是远程 webui API 的客户端连接。
//
// 关键协议（与旧同步版不同）：
//   - POST /api/v1/chat 使用 async:true，投递即返回 202，不阻塞终端 UI；
//   - 回复通过 GET /api/v1/chat/events 的 SSE 流实时消费：
//     content_delta / reasoning_delta / stage(before_toolcall/after_toolcall/after_output)；
//   - after_output 时从 /api/v1/chat/history?after=<seq> 取本次最终文本，
//     转成本地 waiter 行协议的 response 帧；取不到则用流式增量兜底；
//   - 断线重连携带 Last-Event-ID，聚合事件可重放（delta 不重放，最终以 history 为准）。
type remoteConn struct {
	baseURL string
	apiKey  string

	apiClient    *http.Client
	streamClient *http.Client

	mu       sync.Mutex
	cond     *sync.Cond
	buf      []string
	closed   bool
	fatalErr error

	ctx    context.Context
	cancel context.CancelFunc

	startOnce     sync.Once
	readyOnce     sync.Once
	ready         chan struct{}
	startErr      error
	everConnected bool

	lastEventID string
	seenIDs     map[string]struct{}
	seenOrder   []string

	rawEvents bool
	mapper    *remoteEventMapper
}

func (c *remoteConn) setAuth(req *http.Request) {
	if c.apiKey == "" {
		return
	}
	req.Header.Set("X-API-Key", c.apiKey)
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
}

// ensureSSE 启动（或等待）SSE 连接。必须在 POST chat 前完成，避免快速回复
// 的事件在订阅建立前发出而漏掉。
func (c *remoteConn) ensureSSE() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return io.EOF
	}
	c.mu.Unlock()
	c.startOnce.Do(func() { go c.runSSE() })
	<-c.ready
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return io.EOF
	}
	if c.startErr != nil {
		return c.startErr
	}
	return nil
}

func (c *remoteConn) markReady(err error) {
	c.readyOnce.Do(func() {
		if err != nil {
			c.mu.Lock()
			c.startErr = err
			c.mu.Unlock()
		}
		close(c.ready)
	})
}

func (c *remoteConn) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func (c *remoteConn) runSSE() {
	if c.mapper != nil {
		_ = c.mapper.ensureBaseline()
	}
	connected, err := c.streamOnce()
	if !connected {
		c.markReady(err)
		return
	}
	attempts := 0
	for {
		if c.isClosed() {
			return
		}
		attempts++
		if attempts > 5 {
			c.failStream(fmt.Errorf("remote event stream disconnected: %v", err))
			return
		}
		wait := time.Duration(attempts) * time.Second
		if wait > 5*time.Second {
			wait = 5 * time.Second
		}
		select {
		case <-c.ctx.Done():
			return
		case <-time.After(wait):
		}
		connected, err = c.streamOnce()
		if connected {
			attempts = 0
		}
	}
}

func (c *remoteConn) failStream(err error) {
	c.mu.Lock()
	if !c.closed && c.fatalErr == nil {
		c.fatalErr = err
	}
	c.cond.Broadcast()
	c.mu.Unlock()
}

func (c *remoteConn) streamOnce() (bool, error) {
	req, err := http.NewRequestWithContext(c.ctx, "GET", c.baseURL+"/api/v1/chat/events", nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Accept", "text/event-stream")
	c.setAuth(req)
	c.mu.Lock()
	if c.lastEventID != "" {
		req.Header.Set("Last-Event-ID", c.lastEventID)
	}
	c.mu.Unlock()

	resp, err := c.streamClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		msg := strings.TrimSpace(string(body))
		if msg == "" {
			msg = resp.Status
		}
		return false, fmt.Errorf("remote events HTTP %d: %s", resp.StatusCode, msg)
	}

	// SSE 帧解析交给共享 C 连接核（与 GUI / 鸿蒙 / 设备桥同一份协议实现），
	// 常驻层只保留 HTTP 传输与事件分发。
	parser, err := haconn.NewSSEStream()
	if err != nil {
		return false, err
	}
	defer parser.Close()
	if err := parser.Begin(); err != nil {
		return false, err
	}

	c.mu.Lock()
	c.everConnected = true
	c.mu.Unlock()
	c.markReady(nil)

	buf := make([]byte, 32*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			events, feedErr := parser.Feed(buf[:n])
			for _, item := range events {
				c.dispatchSSE(item.ID, item.Event, item.Data)
			}
			if feedErr != nil {
				return true, feedErr
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				return true, io.EOF
			}
			return true, readErr
		}
	}
}

// rememberEvent 记录已处理的聚合事件 id（delta 不进服务端环形缓冲，也不计入
// Last-Event-ID，避免重连时 last id 不在 ring 导致整段重放）。
func (c *remoteConn) rememberEvent(id, event string) bool {
	if id == "" || event == "content_delta" || event == "reasoning_delta" {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.seenIDs[id]; ok {
		return false
	}
	c.seenIDs[id] = struct{}{}
	c.seenOrder = append(c.seenOrder, id)
	if len(c.seenOrder) > 4096 {
		old := c.seenOrder[0]
		c.seenOrder = c.seenOrder[1:]
		delete(c.seenIDs, old)
	}
	c.lastEventID = id
	return true
}

func (c *remoteConn) dispatchSSE(id, event, data string) {
	if event == "" {
		event = "message"
	}
	if !c.rememberEvent(id, event) {
		return
	}
	if c.rawEvents {
		c.queueRawSSE(id, event, data)
		return
	}
	c.mapper.handle(event, data)
}

func (c *remoteConn) queueRawSSE(id, event, data string) {
	line, err := json.Marshal(rawRemoteSSEFrame{
		Type:  rawRemoteSSEType,
		ID:    id,
		Event: event,
		Data:  data,
	})
	if err != nil {
		return
	}
	c.queueLine(string(line))
}

func (c *remoteConn) queueFrame(frame map[string]interface{}) {
	data, err := json.Marshal(frame)
	if err != nil {
		return
	}
	c.queueLine(string(data))
}

func (c *remoteConn) queueLine(line string) {
	c.mu.Lock()
	if !c.closed {
		c.buf = append(c.buf, line)
		c.cond.Signal()
	}
	c.mu.Unlock()
}

func (c *remoteConn) fetchHistoryDirect(after int64, limit int) (remoteHistoryResponse, error) {
	ctx, cancel := context.WithTimeout(c.ctx, 8*time.Second)
	defer cancel()
	url := c.baseURL + remoteHistoryPath(after, limit)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return remoteHistoryResponse{}, err
	}
	c.setAuth(req)
	resp, err := c.apiClient.Do(req)
	if err != nil {
		return remoteHistoryResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return remoteHistoryResponse{}, fmt.Errorf("remote history HTTP %d", resp.StatusCode)
	}
	var hr remoteHistoryResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&hr); err != nil {
		return remoteHistoryResponse{}, err
	}
	return hr, nil
}

func (c *remoteConn) Send(line string) error {
	if err := c.ensureSSE(); err != nil {
		return err
	}
	body, err := json.Marshal(map[string]interface{}{
		"message":       line,
		"async":         true,
		"client_msg_id": fmt.Sprintf("waiter-%d", time.Now().UnixNano()),
		// 现存 /api/v1/chat 的客户端身份约定：不传 device_id 时后端把来源
		// 记为裸 webui，agent 会误以为消息来自网页端。waiter 是 CLI 客户端，
		// 复用同一字段声明身份（后端据此注入"来自设备 [CLI 客户端] (cli)"）。
		"device_id":   "cli",
		"device_name": "CLI 客户端",
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/api/v1/chat", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	c.setAuth(req)

	resp, err := c.apiClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	var result map[string]interface{}
	_ = json.Unmarshal(respBody, &result)
	msg, _ := result["error"].(string)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if msg != "" {
			return fmt.Errorf("remote HTTP %d: %s", resp.StatusCode, msg)
		}
		return fmt.Errorf("remote HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	// 兼容旧服务端（同步返回）：直接生成 response 帧。
	if content, ok := result["response"].(string); ok && content != "" {
		c.queueFrame(map[string]interface{}{"type": "response", "content": content})
	}
	return nil
}

func (c *remoteConn) DoAPI(method, path string, body string) (map[string]interface{}, error) {
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	c.setAuth(req)
	resp, err := c.apiClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	return result, nil
}

func (c *remoteConn) ReadLine() (string, error) {
	if err := c.ensureSSE(); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for len(c.buf) == 0 && !c.closed && c.fatalErr == nil {
		c.cond.Wait()
	}
	if len(c.buf) > 0 {
		s := c.buf[0]
		c.buf = c.buf[1:]
		return s, nil
	}
	if c.closed {
		return "", io.EOF
	}
	if c.fatalErr != nil {
		return "", c.fatalErr
	}
	return "", io.EOF
}

func (c *remoteConn) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.cond.Broadcast()
	c.mu.Unlock()
	if c.cancel != nil {
		c.cancel()
	}
	if c.streamClient != nil {
		c.streamClient.CloseIdleConnections()
	}
	if c.apiClient != nil {
		c.apiClient.CloseIdleConnections()
	}
	return nil
}
