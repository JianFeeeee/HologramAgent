//go:build cgo

package client

// transport.go —— waiter/CLI 的设备桥 WebSocket 传输层。
//
// 协议实现不在 Go 里重写：WebSocket 握手、掩码、分片重组、控制帧、心跳调度
// 以及 SSE 分帧/事件解析全部走 csrc/ 的 C 连接核（与 GUI、鸿蒙共用同一份
// 源码，经包内符号链接进入本包，构建缓存能正确跟踪且无副本漂移）。本文件只负责宿主职责：
// TCP/TLS 建连、把字节喂给 C 核、把 C 核出站队列写回套接字、把事件
// 转成 Bridge 期望的 readFrame 形态。
//
// C 核本身不加锁（见 ha_conn.h 线程模型），因此这里用 mu 串行化所有
// C 调用，用 writeMu 串行化出站写入，保证同一实例同一时刻只有一个调用者。
// waiter daemon 的远程 HTTP/SSE 宿主也复用本包 SSEStream，不另写解析器。

/*
#cgo CFLAGS: -std=c99 -I${SRCDIR} -I${SRCDIR}/../../../csrc/include -I${SRCDIR}/../../../csrc/src
#include "ha_conn.h"
#include <stdlib.h>

static uint32_t ha_ev_type(const ha_conn_event *e) { return e->type; }

static int ha_cgo_ws_begin(void *c, uint64_t now_ms, const char *host, const char *path) {
	return ha_conn_ws_begin_client(c, now_ms, host, path, NULL);
}
*/
import "C"

import (
	"bytes"
	"crypto/tls"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

const (
	wsPingInterval = 30 * time.Second
	wsReadBuffer   = 8192
)

type wsEvent struct {
	typ     uint32
	opcode  uint32
	payload []byte
	err     error
}

// wsConn 封装一条 WebSocket 连接（客户端视角）。协议状态由 C 连接核持有，
// 这里只保存传输层套接字、事件队列与线程同步对象。
type wsConn struct {
	conn net.Conn
	c    unsafe.Pointer // *ha_conn（C 侧不透明句柄）

	mu      sync.Mutex // 串行化 C 核调用
	writeMu sync.Mutex // 串行化出站字节写入套接字

	evMu   sync.Mutex
	evCond *sync.Cond
	events []wsEvent

	closed    atomic.Bool
	stopCh    chan struct{}
	closeOnce sync.Once
	wg        sync.WaitGroup
}

func (w *wsConn) isClosed() bool { return w.closed.Load() }
func (w *wsConn) markClosed()    { w.closed.Store(true) }

func nowMS() C.uint64_t {
	return C.uint64_t(time.Now().UnixMilli())
}

// newConnCore 创建 WS 模式的 C 连接核。自动重连由 Bridge 外层生命周期管理，
// 因此这里关闭 C 核的自行重连，避免两个重连状态机互相打架。
func newConnCore() (unsafe.Pointer, error) {
	var cfg C.ha_conn_config
	C.ha_conn_config_init(&cfg, C.uint32_t(C.HA_CONN_MODE_WS))
	cfg.ping_interval_ms = C.uint32_t(wsPingInterval / time.Millisecond)
	// 心跳与 pong 超时都由 C 核调度，Bridge 不再靠 socket 读超时判断存活。
	cfg.pong_timeout_ms = C.uint32_t(wsPingInterval / time.Millisecond)
	cfg.handshake_timeout_ms = 10000
	cfg.reconnect_enabled = 0
	c := C.ha_conn_create(&cfg)
	if c == nil {
		return nil, fmt.Errorf("devicebridge: ha_conn_create failed")
	}
	C.ha_conn_set_reconnect_wanted(c, 0)
	return c, nil
}

func (w *wsConn) enqueueEvents(evs []wsEvent) {
	if len(evs) == 0 {
		return
	}
	w.evMu.Lock()
	w.events = append(w.events, evs...)
	w.evCond.Broadcast()
	w.evMu.Unlock()
}

// drainEventsLocked 在持有 mu 时拉空 C 事件队列，并转换为 Go 事件。
func (w *wsConn) drainEventsLocked() []wsEvent {
	var out []wsEvent
	for {
		var ev C.ha_conn_event
		var plen C.size_t
		rc := C.ha_conn_next_event(w.c, &ev, nil, 0, &plen)
		if rc == C.HA_CONN_POLL_NONE {
			break
		}
		if rc == C.HA_CONN_POLL_MORE {
			var payload []byte
			if plen > 0 {
				payload = make([]byte, int(plen))
				rc = C.ha_conn_next_event(w.c, &ev, unsafe.Pointer(&payload[0]), plen, &plen)
			}
			if rc != C.HA_CONN_POLL_EVENT {
				if rc == C.HA_CONN_POLL_BAD || rc == C.HA_CONN_POLL_NONE {
					break
				}
			}
			out = append(out, convertEvent(ev, payload))
			continue
		}
		if rc != C.HA_CONN_POLL_EVENT {
			break
		}
		out = append(out, convertEvent(ev, nil))
	}
	return out
}

func convertEvent(ev C.ha_conn_event, payload []byte) wsEvent {
	t := uint32(C.ha_ev_type(&ev))
	e := wsEvent{typ: t, opcode: uint32(ev.opcode), payload: payload}
	if t == uint32(C.HA_CONN_EV_ERROR) {
		e.err = fmt.Errorf("ha_conn error %d", uint64(ev.value))
	}
	return e
}

// flushOutLockedWrite 在持有 writeMu 时把 C 出站队列全部写给套接字。
func (w *wsConn) flushOutLockedWrite() error {
	for {
		w.mu.Lock()
		if w.c == nil {
			w.mu.Unlock()
			return fmt.Errorf("devicebridge: connection closed")
		}
		n := int(C.ha_conn_out_size(w.c))
		var buf []byte
		if n > 0 {
			buf = make([]byte, n)
			n = int(C.ha_conn_out_read(w.c, unsafe.Pointer(&buf[0]), C.size_t(len(buf))))
			buf = buf[:n]
		}
		w.mu.Unlock()
		if n == 0 {
			return nil
		}
		if _, err := w.conn.Write(buf); err != nil {
			return err
		}
	}
}

func (w *wsConn) flushOut() error {
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	return w.flushOutLockedWrite()
}

// feed 把原始字节喂给 C 核（持 mu），随后冲刷出站帧并拉事件入队。
func (w *wsConn) feed(data []byte) int {
	w.mu.Lock()
	var ptr unsafe.Pointer
	if len(data) > 0 {
		ptr = unsafe.Pointer(&data[0])
	}
	rc := int(C.ha_conn_feed(w.c, nowMS(), ptr, C.size_t(len(data))))
	evs := w.drainEventsLocked()
	w.mu.Unlock()
	if rc != 0 {
		hasClose := false
		for _, ev := range evs {
			if ev.typ == uint32(C.HA_CONN_EV_CLOSE) || ev.typ == uint32(C.HA_CONN_EV_ERROR) {
				hasClose = true
				break
			}
		}
		if !hasClose {
			evs = append(evs, wsEvent{
				typ: uint32(C.HA_CONN_EV_CLOSE),
				err: fmt.Errorf("devicebridge: feed failed (%d)", rc),
			})
		}
	}
	w.enqueueEvents(evs)
	if err := w.flushOut(); err != nil && !w.isClosed() {
		w.enqueueEvents([]wsEvent{{typ: uint32(C.HA_CONN_EV_CLOSE), err: err}})
	}
	return rc
}

// dialWS 发起 WS 客户端握手升级。支持 ws:// 与 wss://（按系统根证书校验）。
func dialWS(rawURL, token string, timeout time.Duration) (*wsConn, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("devicebridge: invalid ws url %q: %w", rawURL, err)
	}
	host := u.Host
	if u.Port() == "" {
		if u.Scheme == "wss" {
			host = host + ":443"
		} else {
			host = host + ":80"
		}
	}
	path := u.Path
	if u.RawQuery != "" {
		path = path + "?" + u.RawQuery
	}
	if path == "" {
		path = "/"
	}
	if token != "" && !strings.Contains(path, "token=") {
		if strings.ContainsRune(path, '?') {
			path = path + "&token=" + urlEscape(token)
		} else {
			path = path + "?token=" + urlEscape(token)
		}
	}

	dialer := net.Dialer{Timeout: timeout}
	var conn net.Conn
	if u.Scheme == "wss" || u.Scheme == "https" {
		conn, err = tls.DialWithDialer(&dialer, "tcp", host, &tls.Config{ServerName: u.Hostname()})
	} else {
		conn, err = dialer.Dial("tcp", host)
	}
	if err != nil {
		return nil, fmt.Errorf("devicebridge: dial %s: %w", host, err)
	}

	core, err := newConnCore()
	if err != nil {
		conn.Close()
		return nil, err
	}
	w := &wsConn{conn: conn, c: core, stopCh: make(chan struct{})}
	w.evCond = sync.NewCond(&w.evMu)

	cHost := C.CString(host)
	cPath := C.CString(path)
	w.mu.Lock()
	rc := int(C.ha_cgo_ws_begin(w.c, nowMS(), cHost, cPath))
	w.mu.Unlock()
	C.free(unsafe.Pointer(cHost))
	C.free(unsafe.Pointer(cPath))
	if rc != 0 {
		C.ha_conn_destroy(core)
		conn.Close()
		return nil, fmt.Errorf("devicebridge: ws_begin_client failed (%d)", rc)
	}

	deadline := time.Now().Add(timeout)
	var pending []wsEvent
	open := false
	buf := make([]byte, wsReadBuffer)
	for !open {
		if time.Now().After(deadline) {
			C.ha_conn_destroy(core)
			conn.Close()
			return nil, fmt.Errorf("devicebridge: handshake timeout")
		}
		if err := w.flushOut(); err != nil {
			C.ha_conn_destroy(core)
			conn.Close()
			return nil, fmt.Errorf("devicebridge: write upgrade: %w", err)
		}
		_ = conn.SetReadDeadline(deadline)
		n, readErr := conn.Read(buf)
		if n > 0 {
			w.mu.Lock()
			w.clockTickLocked()
			rc := int(C.ha_conn_feed(w.c, nowMS(), unsafe.Pointer(&buf[0]), C.size_t(n)))
			evs := w.drainEventsLocked()
			w.mu.Unlock()
			for _, ev := range evs {
				switch ev.typ {
				case uint32(C.HA_CONN_EV_OPEN):
					open = true
				case uint32(C.HA_CONN_EV_TEXT), uint32(C.HA_CONN_EV_BINARY):
					pending = append(pending, ev)
				case uint32(C.HA_CONN_EV_ERROR):
					C.ha_conn_destroy(core)
					conn.Close()
					return nil, fmt.Errorf("devicebridge: upgrade failed: %v", ev.err)
				case uint32(C.HA_CONN_EV_CLOSE):
					if !open {
						C.ha_conn_destroy(core)
						conn.Close()
						return nil, fmt.Errorf("devicebridge: upgrade closed before open")
					}
				default:
				}
			}
			if rc != 0 && !open {
				C.ha_conn_destroy(core)
				conn.Close()
				return nil, fmt.Errorf("devicebridge: upgrade feed failed (%d)", rc)
			}
			if open {
				break
			}
		}
		if readErr != nil {
			if ne, ok := readErr.(net.Error); ok && ne.Timeout() {
				readErr = fmt.Errorf("handshake timeout")
			}
			C.ha_conn_destroy(core)
			conn.Close()
			return nil, fmt.Errorf("devicebridge: read upgrade resp: %w", readErr)
		}
	}
	_ = conn.SetReadDeadline(time.Time{})
	_ = conn.SetWriteDeadline(time.Time{})

	w.enqueueEvents(pending)
	w.wg.Add(2)
	go w.readLoop()
	go w.timerLoop()
	return w, nil
}

// clockTickLocked 在持有 mu 时推进 C 核定时器并拉事件。
func (w *wsConn) clockTickLocked() []wsEvent {
	C.ha_conn_tick(w.c, nowMS())
	return w.drainEventsLocked()
}

// readLoop 宿主读循环：只做套接字读与喂字节，协议解析交给 C 核。
func (w *wsConn) readLoop() {
	defer w.wg.Done()
	buf := make([]byte, wsReadBuffer)
	for {
		n, err := w.conn.Read(buf)
		if n > 0 {
			if rc := w.feed(buf[:n]); rc != 0 {
				return // C 核已排出 ERROR/CLOSE 事件
			}
		}
		if err != nil {
			if w.isClosed() {
				return
			}
			w.mu.Lock()
			evs := make([]wsEvent, 0)
			if w.c != nil {
				C.ha_conn_mark_closed(w.c, nowMS(), 0)
				evs = w.drainEventsLocked()
			}
			w.mu.Unlock()
			w.enqueueEvents(evs)
			w.enqueueEvents([]wsEvent{{typ: uint32(C.HA_CONN_EV_CLOSE), err: err}})
			return
		}
	}
}

// timerLoop 驱动 C 核心跳/超时调度，把 ping 等控制帧写出去。
func (w *wsConn) timerLoop() {
	defer w.wg.Done()
	for {
		w.mu.Lock()
		var delayMS uint64
		if w.c != nil {
			delayMS = uint64(C.ha_conn_next_deadline(w.c, nowMS()))
		}
		w.mu.Unlock()
		if delayMS == 0 {
			delayMS = 1000
		}
		if delayMS > 1000 {
			delayMS = 1000 // 最多每秒醒一次，保证新状态也能及时调度
		}
		timer := time.NewTimer(time.Duration(delayMS) * time.Millisecond)
		select {
		case <-w.stopCh:
			timer.Stop()
			return
		case <-timer.C:
		}
		if w.isClosed() {
			return
		}
		w.mu.Lock()
		if w.c == nil {
			w.mu.Unlock()
			return
		}
		evs := w.clockTickLocked()
		w.mu.Unlock()
		if err := w.flushOut(); err != nil && !w.isClosed() {
			evs = append(evs, wsEvent{typ: uint32(C.HA_CONN_EV_CLOSE), err: err})
		}
		w.enqueueEvents(evs)
	}
}

// writeText 发送 WS 文本帧（由 C 核编码与掩码）。
func (w *wsConn) writeText(payload []byte) error {
	return w.writeFrame(0x1, payload)
}

// writeBinary 发送 WS 二进制帧。
func (w *wsConn) writeBinary(payload []byte) error {
	return w.writeFrame(0x2, payload)
}

// writeFrame 发送一个 WS 帧。编码与掩码全部交给 C 核。
func (w *wsConn) writeFrame(opcode byte, payload []byte) error {
	if w.isClosed() {
		return fmt.Errorf("devicebridge: connection closed")
	}
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	w.mu.Lock()
	if w.c == nil {
		w.mu.Unlock()
		return fmt.Errorf("devicebridge: connection closed")
	}
	var ptr unsafe.Pointer
	if len(payload) > 0 {
		ptr = unsafe.Pointer(&payload[0])
	}
	var rc int
	switch opcode {
	case 0x1:
		rc = int(C.ha_conn_ws_send_text(w.c, ptr, C.size_t(len(payload))))
	case 0x2:
		rc = int(C.ha_conn_ws_send_binary(w.c, ptr, C.size_t(len(payload))))
	case 0x8:
		rc = int(C.ha_conn_ws_send_close(w.c, 1000, nil))
	case 0x9:
		rc = int(C.ha_conn_ws_send_ping(w.c, ptr, C.size_t(len(payload))))
	case 0xa:
		rc = int(C.ha_conn_ws_send_pong(w.c, ptr, C.size_t(len(payload))))
	default:
		rc = int(-C.HA_CONN_ERR_INVALID_ARG)
	}
	w.mu.Unlock()
	if rc != 0 {
		return fmt.Errorf("devicebridge: ws send failed (%d)", rc)
	}
	return w.flushOutLockedWrite()
}

// readFrame 读取一个 WS 帧。返回 (payload, isClose, opcode, error)。
// 控制帧（ping/pong）已由 C 核自动处理，不暴露给上层。
func (w *wsConn) readFrame() ([]byte, bool, byte, error) {
	for {
		w.evMu.Lock()
		for len(w.events) == 0 && !w.closed.Load() {
			w.evCond.Wait()
		}
		if len(w.events) == 0 && w.closed.Load() {
			w.evMu.Unlock()
			return nil, true, 0, fmt.Errorf("devicebridge: connection closed")
		}
		ev := w.events[0]
		w.events = w.events[1:]
		w.evMu.Unlock()

		switch ev.typ {
		case uint32(C.HA_CONN_EV_TEXT), uint32(C.HA_CONN_EV_BINARY):
			op := byte(ev.opcode)
			if op == 0 {
				if ev.typ == uint32(C.HA_CONN_EV_BINARY) {
					op = 0x2
				} else {
					op = 0x1
				}
			}
			return ev.payload, false, op, nil
		case uint32(C.HA_CONN_EV_CLOSE):
			return nil, true, 0x8, ev.err
		case uint32(C.HA_CONN_EV_ERROR):
			return nil, true, 0, ev.err
		case uint32(C.HA_CONN_EV_OPEN), uint32(C.HA_CONN_EV_PING), uint32(C.HA_CONN_EV_PONG),
			uint32(C.HA_CONN_EV_STATE), uint32(C.HA_CONN_EV_RECONNECT_DUE), uint32(C.HA_CONN_EV_NONE):
			continue
		default:
			continue
		}
	}
}

func (w *wsConn) writePong() error { return w.writeFrame(0xa, nil) }

// close 发送关闭帧、关闭底层套接字并销毁 C 核。
func (w *wsConn) close() error {
	var closeErr error
	w.closeOnce.Do(func() {
		// 先置 closed，让读/定时循环尽快退出；关闭帧最多等 500ms，
		// 对端失联或写缓冲塞满时 Stop()/退出流程不能被无限阻塞。
		wasClosed := w.closed.Swap(true)
		if !wasClosed {
			w.writeMu.Lock()
			w.mu.Lock()
			if w.c != nil && uint32(C.ha_conn_state(w.c)) == uint32(C.HA_CONN_STATE_OPEN) {
				_ = C.ha_conn_ws_send_close(w.c, 1000, nil)
			}
			w.mu.Unlock()
			if w.conn != nil {
				_ = w.conn.SetWriteDeadline(time.Now().Add(500 * time.Millisecond))
			}
			_ = w.flushOutLockedWrite()
			w.writeMu.Unlock()
		}
		close(w.stopCh)
		if w.conn != nil {
			closeErr = w.conn.Close()
		}
		w.evMu.Lock()
		w.evCond.Broadcast()
		w.evMu.Unlock()
		w.wg.Wait()
		w.mu.Lock()
		if w.c != nil {
			C.ha_conn_destroy(w.c)
			w.c = nil
		}
		w.mu.Unlock()
	})
	return closeErr
}

var errPing = fmt.Errorf("ping")

func urlEscape(s string) string {
	var sb strings.Builder
	const hex = "0123456789ABCDEF"
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			sb.WriteByte(c)
		} else {
			sb.WriteByte('%')
			sb.WriteByte(hex[c>>4])
			sb.WriteByte(hex[c&0xf])
		}
	}
	return sb.String()
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}

// ensureTimeout 设置连接读写超时。
func (w *wsConn) setDeadline(t time.Time) {
	if w.conn != nil {
		_ = w.conn.SetDeadline(t)
	}
}

// LocalAddr 返回本地地址。
func (w *wsConn) LocalAddr() net.Addr {
	if w.conn != nil {
		return w.conn.LocalAddr()
	}
	return nil
}

// RemoteAddr 返回远程地址。
func (w *wsConn) RemoteAddr() net.Addr {
	if w.conn != nil {
		return w.conn.RemoteAddr()
	}
	return nil
}

// ===== 共享 C 连接核：SSE 模式 Go 绑定 =====
//
// 远程事件流的解析职责（BOM、CR/LF/CRLF、多行 data、event/id/retry 字段、
// 消息上限）同样在 csrc/ha_conn_sse.c 中；这里只做 cgo 适配，供 waiter
// daemon 的远程 SSE 连接复用，避免常驻层再写一份 Go 版 SSE 解析器。

// SSEEvent 是共享连接核解析出的一条完整 SSE 事件。
type SSEEvent struct {
	ID    string
	Event string
	Data  string
}

// SSEStream 持有一个 SSE 模式的 C 连接核实例。
// 与其余 C 绑定相同，同一时刻只能由一个 goroutine 使用。
type SSEStream struct {
	c      unsafe.Pointer
	closed bool
}

// NewSSEStream 创建 SSE 模式的共享连接核。自动重连由宿主负责（关闭 C 核重连），
// 避免宿主传输重连与 C 核状态机重复竞争。
func NewSSEStream() (*SSEStream, error) {
	var cfg C.ha_conn_config
	C.ha_conn_config_init(&cfg, C.uint32_t(C.HA_CONN_MODE_SSE))
	cfg.reconnect_enabled = 0
	c := C.ha_conn_create(&cfg)
	if c == nil {
		return nil, fmt.Errorf("ha_conn: SSE core create failed")
	}
	C.ha_conn_set_reconnect_wanted(c, 0)
	return &SSEStream{c: c}, nil
}

// Begin 请求（或重连开始）一条新的 SSE 流：清空行/事件缓冲，保留宿主的
// Last-Event-ID 逻辑。必须在 Feed 之前调用。
func (s *SSEStream) Begin() error {
	if s == nil || s.c == nil || s.closed {
		return fmt.Errorf("ha_conn: SSE stream closed")
	}
	rc := int(C.ha_conn_sse_begin(s.c, nowMS()))
	if rc != 0 {
		return fmt.Errorf("ha_conn: SSE begin failed (%d)", rc)
	}
	return nil
}

func parseSSEPayload(b []byte) (SSEEvent, bool) {
	if len(b) > 0 && b[len(b)-1] == 0 {
		b = b[:len(b)-1]
	}
	i := bytes.IndexByte(b, 0)
	if i < 0 {
		return SSEEvent{}, false
	}
	id := string(b[:i])
	b = b[i+1:]
	j := bytes.IndexByte(b, 0)
	if j < 0 {
		return SSEEvent{}, false
	}
	return SSEEvent{ID: id, Event: string(b[:j]), Data: string(b[j+1:])}, true
}

func (s *SSEStream) drainEvents() ([]SSEEvent, error) {
	var out []SSEEvent
	var firstErr error
	for {
		var ev C.ha_conn_event
		var plen C.size_t
		rc := int(C.ha_conn_next_event(s.c, &ev, nil, 0, &plen))
		if rc == int(C.HA_CONN_POLL_NONE) {
			break
		}
		if rc == int(C.HA_CONN_POLL_BAD) {
			if firstErr == nil {
				firstErr = fmt.Errorf("ha_conn: SSE event poll failed")
			}
			break
		}
		var payload []byte
		if plen > 0 {
			payload = make([]byte, int(plen))
			rc = int(C.ha_conn_next_event(s.c, &ev, unsafe.Pointer(&payload[0]), plen, &plen))
		} else if rc == int(C.HA_CONN_POLL_MORE) {
			rc = int(C.HA_CONN_POLL_EVENT)
		}
		if rc == int(C.HA_CONN_POLL_BAD) {
			if firstErr == nil {
				firstErr = fmt.Errorf("ha_conn: SSE event payload poll failed")
			}
			break
		}
		if rc != int(C.HA_CONN_POLL_EVENT) {
			break
		}
		switch uint32(C.ha_ev_type(&ev)) {
		case uint32(C.HA_CONN_EV_SSE):
			if item, ok := parseSSEPayload(payload); ok {
				out = append(out, item)
			}
		case uint32(C.HA_CONN_EV_ERROR):
			if firstErr == nil {
				firstErr = fmt.Errorf("ha_conn: SSE error event (%d)", uint64(ev.value))
			}
		}
	}
	return out, firstErr
}

// Feed 把从传输层读到的原始字节喂给 C 连接核，并返回已完成的 SSE 事件。
// 协议错误会同时返回事件与错误；调用方应丢弃该流并重建。
func (s *SSEStream) Feed(data []byte) ([]SSEEvent, error) {
	if s == nil || s.c == nil || s.closed {
		return nil, fmt.Errorf("ha_conn: SSE stream closed")
	}
	var ptr unsafe.Pointer
	if len(data) > 0 {
		ptr = unsafe.Pointer(&data[0])
	}
	rc := int(C.ha_conn_feed(s.c, nowMS(), ptr, C.size_t(len(data))))
	events, evErr := s.drainEvents()
	if rc != 0 {
		return events, fmt.Errorf("ha_conn: SSE feed failed (%d)", rc)
	}
	return events, evErr
}

// Close 销毁底层 C 连接核。
func (s *SSEStream) Close() {
	if s == nil || s.c == nil || s.closed {
		return
	}
	s.closed = true
	C.ha_conn_destroy(s.c)
	s.c = nil
}
