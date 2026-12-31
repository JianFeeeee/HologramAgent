package main

import (
	"bufio"
	"encoding/json"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ===== 守护进程状态模型 =====

type BridgeStatus struct {
	Enabled   bool   `json:"enabled"`
	Status    string `json:"status"` // disabled | connecting | connected | bound | disconnected | bind_rejected
	Connected bool   `json:"connected"`
	Bound     bool   `json:"bound"`
	DeviceID  string `json:"device_id,omitempty"`
	LastError string `json:"last_error,omitempty"`
}

type ChatActivity struct {
	Stage string `json:"stage"`
	Agent string `json:"agent,omitempty"`
	Busy  bool   `json:"busy"`
}

type OverlayState struct {
	ID          string `json:"id"`
	Content     string `json:"content"`
	HTML        bool   `json:"html,omitempty"`
	DurationSec int    `json:"duration_sec"`
	CreatedAt   int64  `json:"created_at"`
	ExpiresAt   int64  `json:"expires_at,omitempty"`
	Source      string `json:"source,omitempty"`
}

// OverlayMeta 是状态快照里的覆盖层元数据（不含大文本）。
// 正文通过一次性的 "overlay" 事件下发：否则 2 秒一次的遥测状态广播会反复
// 重发几十 KB 的 HTML，在树莓派上白白消耗 CPU 与流量。
type OverlayMeta struct {
	ID          string `json:"id"`
	HTML        bool   `json:"html,omitempty"`
	DurationSec int    `json:"duration_sec"`
	CreatedAt   int64  `json:"created_at"`
	ExpiresAt   int64  `json:"expires_at,omitempty"`
	Source      string `json:"source,omitempty"`
}

type HubState struct {
	Time         int64        `json:"time"`
	Telemetry    *Telemetry   `json:"telemetry,omitempty"`
	Bridge       BridgeStatus `json:"bridge"`
	Chat         ChatActivity `json:"chat"`
	ClipboardLen int          `json:"clipboard_len"`
	Overlay      *OverlayMeta `json:"overlay,omitempty"`
	DaemonUptime float64      `json:"daemon_uptime"`
}

type stateEvent struct {
	Type string `json:"type"`
	HubState
}

// ===== 共享剪贴板（落盘持久化，跨 TUI 重连保留）=====

type ClipboardStore struct {
	mu       sync.RWMutex
	path     string
	maxBytes int
	text     string
}

func NewClipboardStore(dataDir string, maxBytes int) *ClipboardStore {
	if maxBytes <= 0 {
		maxBytes = 2 << 20
	}
	return &ClipboardStore{
		path:     filepath.Join(dataDir, "clipboard.txt"),
		maxBytes: maxBytes,
	}
}

// Load 读取上次保存的剪贴板；不存在或失败视为空。
func (c *ClipboardStore) Load() {
	raw, err := os.ReadFile(c.path)
	if err != nil {
		return
	}
	if len(raw) > c.maxBytes {
		raw = raw[:c.maxBytes]
	}
	c.mu.Lock()
	c.text = string(raw)
	c.mu.Unlock()
}

func (c *ClipboardStore) Get() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.text
}

func (c *ClipboardStore) Len() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.text)
}

// Set 写入剪贴板并落盘。超限返回错误（不截断，避免静默丢数据）。
func (c *ClipboardStore) Set(text string) error {
	if len(text) > c.maxBytes {
		return &apiError{Status: 413, Body: "剪贴板内容超过上限 " + formatBytes(uint64(c.maxBytes))}
	}
	c.mu.Lock()
	c.text = text
	c.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, c.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ===== Unix socket 客户端管理 =====

type hubClient struct {
	conn      net.Conn
	out       chan []byte
	done      chan struct{}
	closeOnce sync.Once
}

func newHubClient(conn net.Conn) *hubClient {
	return &hubClient{
		conn: conn,
		out:  make(chan []byte, 256),
		done: make(chan struct{}),
	}
}

func (c *hubClient) close() {
	c.closeOnce.Do(func() {
		close(c.done)
		_ = c.conn.Close()
	})
}

func (c *hubClient) trySend(msg []byte) bool {
	select {
	case <-c.done:
		return false
	default:
	}
	select {
	case c.out <- msg:
		return true
	case <-c.done:
		return false
	default:
		return false // 慢客户端：丢弃会导致积压，直接断开让其重连补状态
	}
}

func (c *hubClient) writeLoop() {
	for {
		select {
		case <-c.done:
			return
		case msg := <-c.out:
			_ = c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if _, err := c.conn.Write(append(msg, '\n')); err != nil {
				c.close()
				return
			}
		}
	}
}

// Hub 是 daemon 与 TUI 之间的状态广播中心。
type Hub struct {
	cfg       *Config
	log       *log.Logger
	clip      *ClipboardStore
	startedAt time.Time

	mu      sync.Mutex
	clients map[*hubClient]struct{}
	state   HubState
	overlay *OverlayState
}

func NewHub(cfg *Config, logger *log.Logger, clip *ClipboardStore) *Hub {
	h := &Hub{
		cfg:       cfg,
		log:       logger,
		clip:      clip,
		startedAt: time.Now(),
		clients:   make(map[*hubClient]struct{}),
	}
	h.state = HubState{
		Time:         time.Now().UnixMilli(),
		Bridge:       BridgeStatus{Enabled: false, Status: "disabled"},
		Chat:         ChatActivity{Stage: "idle"},
		ClipboardLen: clip.Len(),
	}
	return h
}

func (h *Hub) ServeConn(conn net.Conn) {
	c := newHubClient(conn)
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	go c.writeLoop()
	h.sendStateTo(c)
	h.sendOverlayTo(c)

	defer func() {
		h.removeClient(c)
		c.close()
	}()
	// TUI 请求可能包含剪贴板大文本；单行上限 4MB。
	reader := bufio.NewReaderSize(conn, 64*1024)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := strings.TrimSpace(string(line))
			if trimmed != "" {
				h.handleRequest(c, trimmed)
			}
		}
		if err != nil {
			return
		}
	}
}

func (h *Hub) removeClient(c *hubClient) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
}

func (h *Hub) marshalStateLocked() []byte {
	h.state.Time = time.Now().UnixMilli()
	h.state.DaemonUptime = time.Since(h.startedAt).Seconds()
	raw, err := json.Marshal(stateEvent{Type: "state", HubState: h.state})
	if err != nil {
		return nil
	}
	return raw
}

func (h *Hub) broadcastRawLocked(raw []byte) {
	if len(raw) == 0 {
		return
	}
	var stale []*hubClient
	for c := range h.clients {
		if !c.trySend(raw) {
			stale = append(stale, c)
		}
	}
	for _, c := range stale {
		delete(h.clients, c)
		c.close()
	}
}

func (h *Hub) sendStateTo(c *hubClient) {
	h.mu.Lock()
	raw := h.marshalStateLocked()
	h.mu.Unlock()
	if !c.trySend(raw) {
		c.close()
	}
}

func (h *Hub) sendOverlayTo(c *hubClient) {
	h.mu.Lock()
	if h.overlay == nil {
		h.mu.Unlock()
		return
	}
	ov := *h.overlay
	h.mu.Unlock()
	h.sendClientEvent(c, map[string]interface{}{"type": "overlay", "overlay": ov})
}

func (h *Hub) broadcastStateLocked() {
	h.broadcastRawLocked(h.marshalStateLocked())
}

func (h *Hub) broadcastEventLocked(ev map[string]interface{}) {
	raw, err := json.Marshal(ev)
	if err != nil {
		return
	}
	h.broadcastRawLocked(raw)
}

func (h *Hub) sendClientEvent(c *hubClient, ev map[string]interface{}) {
	raw, err := json.Marshal(ev)
	if err != nil {
		return
	}
	if !c.trySend(raw) {
		c.close()
	}
}

// SetTelemetry 更新遥测并广播（即使值未变也刷新时间戳，让 TUI 知道数据新鲜）。
func (h *Hub) SetTelemetry(t Telemetry) {
	h.mu.Lock()
	h.state.Telemetry = &t
	h.broadcastStateLocked()
	h.mu.Unlock()
}

func (h *Hub) SetBridge(b BridgeStatus) {
	h.mu.Lock()
	if h.state.Bridge == b {
		h.mu.Unlock()
		return
	}
	h.state.Bridge = b
	h.broadcastStateLocked()
	h.mu.Unlock()
}

func (h *Hub) SetChat(a ChatActivity) {
	h.mu.Lock()
	if h.state.Chat == a {
		h.mu.Unlock()
		return
	}
	h.state.Chat = a
	h.broadcastStateLocked()
	h.mu.Unlock()
}

func (h *Hub) SetClipboardMeta(n int) {
	h.mu.Lock()
	h.state.ClipboardLen = n
	h.broadcastEventLocked(map[string]interface{}{"type": "clipboard_meta", "length": n})
	h.mu.Unlock()
}

func (h *Hub) SetOverlay(id, content string, html bool, durationSec int, source string) OverlayState {
	now := time.Now()
	ov := OverlayState{
		ID:          id,
		Content:     content,
		HTML:        html,
		DurationSec: durationSec,
		CreatedAt:   now.UnixMilli(),
		Source:      source,
	}
	if durationSec > 0 {
		ov.ExpiresAt = now.Add(time.Duration(durationSec) * time.Second).UnixMilli()
	}
	h.mu.Lock()
	h.overlay = &ov
	h.state.Overlay = &OverlayMeta{
		ID:          ov.ID,
		HTML:        ov.HTML,
		DurationSec: ov.DurationSec,
		CreatedAt:   ov.CreatedAt,
		ExpiresAt:   ov.ExpiresAt,
		Source:      ov.Source,
	}
	h.broadcastStateLocked()
	h.broadcastEventLocked(map[string]interface{}{"type": "overlay", "overlay": ov})
	h.mu.Unlock()
	return ov
}

func (h *Hub) DismissOverlay(id string) {
	h.mu.Lock()
	if h.overlay != nil && (id == "" || h.overlay.ID == id) {
		h.overlay = nil
		h.state.Overlay = nil
		h.broadcastStateLocked()
	}
	h.mu.Unlock()
}

// ExpireOverlays 清除到期的 screensue 覆盖层。
func (h *Hub) ExpireOverlays() {
	now := time.Now().UnixMilli()
	h.mu.Lock()
	if h.overlay != nil && h.overlay.ExpiresAt > 0 && now >= h.overlay.ExpiresAt {
		h.overlay = nil
		h.state.Overlay = nil
		h.broadcastStateLocked()
	}
	h.mu.Unlock()
}

// Snapshot 返回当前状态快照（深拷贝大指针，供设备能力查询使用）。
func (h *Hub) Snapshot() HubState {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.state
	if h.state.Telemetry != nil {
		t := *h.state.Telemetry
		st.Telemetry = &t
	}
	if h.state.Overlay != nil {
		o := *h.state.Overlay
		st.Overlay = &o
	}
	return st
}

func (h *Hub) Overlay() *OverlayState {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.overlay == nil {
		return nil
	}
	cp := *h.overlay
	return &cp
}

// PushText 广播 agent 主动投递的文本/结构化内容。
func (h *Hub) PushText(reqID, typ, payload, meta string) {
	h.mu.Lock()
	h.broadcastEventLocked(map[string]interface{}{
		"type":    "push_text",
		"req_id":  reqID,
		"typ":     typ,
		"payload": payload,
		"meta":    meta,
		"time":    time.Now().UnixMilli(),
	})
	h.mu.Unlock()
}

// PushFile 广播落盘后的二进制投递/文件事件。
func (h *Hub) PushFile(ev map[string]interface{}) {
	ev["type"] = "push_file"
	ev["time"] = time.Now().UnixMilli()
	h.mu.Lock()
	h.broadcastEventLocked(ev)
	h.mu.Unlock()
}

func (h *Hub) handleRequest(c *hubClient, line string) {
	var req map[string]interface{}
	if err := json.Unmarshal([]byte(line), &req); err != nil {
		return
	}
	op, _ := req["op"].(string)
	switch op {
	case "activity":
		stage, _ := req["stage"].(string)
		agent, _ := req["agent"].(string)
		busy, _ := req["busy"].(bool)
		if stage == "" {
			stage = "idle"
		}
		if stage == "idle" {
			busy = false
		}
		h.SetChat(ChatActivity{Stage: stage, Agent: agent, Busy: busy})
	case "clipboard_set":
		text, _ := req["text"].(string)
		if err := h.clip.Set(text); err != nil {
			h.sendClientEvent(c, map[string]interface{}{"type": "error", "message": err.Error()})
			return
		}
		h.SetClipboardMeta(len(text))
	case "clipboard_get":
		h.sendClientEvent(c, map[string]interface{}{"type": "clipboard", "text": h.clip.Get()})
	case "overlay_dismiss":
		id, _ := req["id"].(string)
		h.DismissOverlay(id)
	case "refresh":
		h.sendStateTo(c)
	default:
		h.sendClientEvent(c, map[string]interface{}{"type": "error", "message": "unknown request: " + op})
	}
}
