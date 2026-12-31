package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// rawRemoteSSEFrame 是 daemon 常驻层向按需客户端转发的原始 SSE 事件帧。
// 常驻层只负责维持连接与转发行，不解释聊天语义（content/stage/history 等）。
const rawRemoteSSEType = "__remote_sse"

type rawRemoteSSEFrame struct {
	Type  string `json:"type"`
	ID    string `json:"id,omitempty"`
	Event string `json:"event,omitempty"`
	Data  string `json:"data,omitempty"`
}

func parseRawSSEFrame(line string) (rawRemoteSSEFrame, bool) {
	var f rawRemoteSSEFrame
	if err := json.Unmarshal([]byte(line), &f); err != nil || f.Type != rawRemoteSSEType {
		return rawRemoteSSEFrame{}, false
	}
	return f, true
}

// isRemoteTurnDoneFrame 仅供 daemon 在转发原始 SSE 帧时判断本轮何时结束，
// 以便释放聊天锁与 active sink；具体响应文本/工具帧由客户端事件映射器生成。
func isRemoteTurnDoneFrame(line string) bool {
	f, ok := parseRawSSEFrame(line)
	if !ok {
		return false
	}
	var ev struct {
		Type  string `json:"type"`
		Phase string `json:"phase"`
	}
	_ = json.Unmarshal([]byte(f.Data), &ev)
	event := f.Event
	if event == "" || event == "message" {
		event = ev.Type
	}
	if event == "error" {
		return true
	}
	return event == "stage" && ev.Phase == "after_output"
}

type remoteSSEEvent struct {
	Type      string          `json:"type"`
	Channel   string          `json:"channel"`
	Kind      string          `json:"kind"`
	Content   json.RawMessage `json:"content"`
	AgentID   string          `json:"agent_id,omitempty"`
	AgentType string          `json:"agent_type,omitempty"`
	IsChild   bool            `json:"is_child,omitempty"`
	Phase     string          `json:"phase,omitempty"`
	Tool      string          `json:"tool,omitempty"`
	Message   string          `json:"message,omitempty"`
	OutputTyp string          `json:"output_type,omitempty"`
	Msg       string          `json:"msg,omitempty"`
}

func (e remoteSSEEvent) contentString() string {
	if len(e.Content) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(e.Content, &s); err == nil {
		return s
	}
	return ""
}

func agentKey(id string) string {
	if id == "" {
		return "main"
	}
	return id
}

type remoteHistoryMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	AgentID string `json:"agent_id,omitempty"`
}

type remoteHistoryResponse struct {
	Messages []remoteHistoryMsg `json:"messages"`
	LastSeq  int64              `json:"last_seq"`
}

// remoteEventMapper 把原始 SSE 事件映射成 waiter 行协议帧。
// 按需运行的客户端（直连 remoteConn 或接入远程 daemon 的 wrapper）持有它；
// daemon 常驻层只转发 rawRemoteSSEFrame，不持有本映射器的业务状态。
type remoteEventMapper struct {
	emit         func(frame map[string]interface{})
	fetchHistory func(after int64, limit int) (remoteHistoryResponse, error)
	lastSeq      int64
	seqKnown     bool
	contentAccum map[string]string
}

func newRemoteEventMapper(emit func(map[string]interface{}),
	fetchHistory func(int64, int) (remoteHistoryResponse, error)) *remoteEventMapper {
	return &remoteEventMapper{
		emit:         emit,
		fetchHistory: fetchHistory,
		contentAccum: make(map[string]string),
	}
}

func (m *remoteEventMapper) ensureBaseline() error {
	if m.seqKnown {
		return nil
	}
	hr, err := m.fetchHistory(0, 1)
	if err != nil {
		return err
	}
	if hr.LastSeq > m.lastSeq {
		m.lastSeq = hr.LastSeq
	}
	m.seqKnown = true
	return nil
}

func (m *remoteEventMapper) handle(event, data string) {
	var ev remoteSSEEvent
	if err := json.Unmarshal([]byte(data), &ev); err != nil {
		return
	}
	if event == "" || event == "message" {
		if ev.Type != "" {
			event = ev.Type
		} else {
			event = "message"
		}
	}
	switch event {
	case "content_delta":
		content := ev.contentString()
		if content == "" {
			return
		}
		key := agentKey(ev.AgentID)
		m.contentAccum[key] += content
		frame := map[string]interface{}{"type": "content_delta", "content": content}
		if ev.AgentID != "" {
			frame["agent_id"] = ev.AgentID
		}
		m.emit(frame)

	case "reasoning_delta":
		content := ev.contentString()
		if content == "" {
			return
		}
		frame := map[string]interface{}{"type": "reasoning_delta", "content": content}
		if ev.AgentID != "" {
			frame["agent_id"] = ev.AgentID
		}
		m.emit(frame)

	case "stage":
		m.handleStage(ev)

	case "agent_output":
		// 输出通道的完整文本（output_send__webui 等）。作为本轮最终文本的兜底缓存；
		// 普通回复的权威最终文本仍由 after_output 时的 history 获取。
		if ev.Kind == "channel_output" && ev.OutputTyp == "" {
			if content := ev.contentString(); content != "" {
				key := agentKey(ev.AgentID)
				m.contentAccum[key] = content
			}
		}

	case "error":
		msg := ev.Msg
		if msg == "" {
			msg = strings.TrimSpace(data)
		}
		m.emit(map[string]interface{}{"type": "error", "error": "remote: " + msg})
	}
}

func (m *remoteEventMapper) handleStage(ev remoteSSEEvent) {
	switch ev.Phase {
	case "before_toolcall":
		delete(m.contentAccum, agentKey(ev.AgentID))
		frame := map[string]interface{}{
			"type":   "tool_call",
			"phase":  ev.Phase,
			"tool":   ev.Tool,
			"status": "running",
		}
		if ev.AgentID != "" {
			frame["agent_id"] = ev.AgentID
		}
		m.emit(frame)
	case "after_toolcall":
		frame := map[string]interface{}{
			"type":   "tool_call",
			"phase":  ev.Phase,
			"tool":   ev.Tool,
			"status": "ok",
		}
		if ev.AgentID != "" {
			frame["agent_id"] = ev.AgentID
		}
		m.emit(frame)
	case "after_output":
		m.finishTurn(ev.AgentID)
	}
}

func (m *remoteEventMapper) finishTurn(agentID string) {
	key := agentKey(agentID)
	content, aid, ok := m.fetchLatestAssistant(agentID)
	if !ok {
		content = m.contentAccum[key]
		if content == "" && key != "main" {
			content = m.contentAccum["main"]
		}
		delete(m.contentAccum, key)
		aid = agentID
	} else {
		delete(m.contentAccum, key)
	}
	frame := map[string]interface{}{"type": "response", "content": content}
	if aid != "" {
		frame["agent_id"] = aid
	}
	m.emit(frame)
}

func (m *remoteEventMapper) fetchLatestAssistant(agentID string) (string, string, bool) {
	hr, err := m.fetchHistory(m.lastSeq, 200)
	if err != nil {
		return "", "", false
	}
	if hr.LastSeq > m.lastSeq {
		m.lastSeq = hr.LastSeq
	}
	var lastContent, lastAid string
	var matchContent, matchAid string
	var hasLast, hasMatch bool
	want := agentKey(agentID)
	for _, msg := range hr.Messages {
		if msg.Role != "assistant" || strings.TrimSpace(msg.Content) == "" {
			continue
		}
		lastContent, lastAid, hasLast = msg.Content, msg.AgentID, true
		if agentID == "" {
			if msg.AgentID == "" || msg.AgentID == "main" {
				matchContent, matchAid, hasMatch = msg.Content, msg.AgentID, true
			}
		} else if msg.AgentID == want || msg.AgentID == agentID {
			matchContent, matchAid, hasMatch = msg.Content, msg.AgentID, true
		}
	}
	if hasMatch {
		return matchContent, matchAid, true
	}
	if hasLast {
		return lastContent, lastAid, true
	}
	return "", "", false
}

func historyFromAPIData(data map[string]interface{}) (remoteHistoryResponse, error) {
	b, err := json.Marshal(data)
	if err != nil {
		return remoteHistoryResponse{}, err
	}
	var hr remoteHistoryResponse
	if err := json.Unmarshal(b, &hr); err != nil {
		return remoteHistoryResponse{}, err
	}
	return hr, nil
}

func remoteHistoryPath(after int64, limit int) string {
	if after > 0 {
		return fmt.Sprintf("/api/v1/chat/history?after=%d&limit=%d", after, limit)
	}
	return fmt.Sprintf("/api/v1/chat/history?limit=%d", limit)
}
