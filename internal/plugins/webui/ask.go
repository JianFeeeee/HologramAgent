package webui

// ask.go —— WebUI 作为 ask 回答途径（provider）的承接面。
//
// 流程：
//
//	agent 调 askuser → ask 栈压帧 → 内核内部调用 ask_reply_webui provider
//	→ 本 handler 从 s.Ask().Requests(args) 读取待回答提问批次
//	→ 存进 pending 表并经 SSE 推 ask_request 给浏览器
//	→ handler 立即返回 pending（不阻塞）
//	→ 用户在页面提交回答（POST /api/v1/ask/resolve）或外部客户端经 API 提交
//	→ 内核 Resolve → 唤醒 WaitFrame → askuser 工具把答案返回给模型

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
)

func (h *Handler) addAskRequests(reqs []sdk.AskRequest) []string {
	if h == nil || len(reqs) == 0 {
		return nil
	}
	h.askMu.Lock()
	if h.askPending == nil {
		h.askPending = map[string]sdk.AskRequest{}
	}
	ids := make([]string, 0, len(reqs))
	copied := make([]sdk.AskRequest, 0, len(reqs))
	for _, r := range reqs {
		ids = append(ids, r.ID)
		h.askPending[r.ID] = r
		copied = append(copied, r)
	}
	h.askMu.Unlock()

	for _, r := range copied {
		h.pushAskRequest(r)
	}
	return ids
}

func (h *Handler) listAskRequests() []sdk.AskRequest {
	if h == nil {
		return nil
	}
	h.askMu.Lock()
	defer h.askMu.Unlock()
	out := make([]sdk.AskRequest, 0, len(h.askPending))
	for _, r := range h.askPending {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (h *Handler) removeAskRequest(id string) {
	if h == nil {
		return
	}
	h.askMu.Lock()
	delete(h.askPending, id)
	h.askMu.Unlock()
}

func askRequestPayload(r sdk.AskRequest) map[string]interface{} {
	return map[string]interface{}{
		"type":         "ask_request",
		"agent_id":     r.AgentID,
		"request_id":   r.ID,
		"batch_id":     r.BatchID,
		"frame_id":     r.FrameID,
		"requester_id": r.RequesterID,
		"parent_id":    r.ParentID,
		"kind":         r.Kind,
		"question":     r.Question,
		"timeout":      r.Timeout,
		"tool":         r.Tool,
	}
}

func (h *Handler) pushAskRequest(r sdk.AskRequest) {
	if h == nil {
		return
	}
	data, err := json.Marshal(askRequestPayload(r))
	if err != nil {
		return
	}
	id := deltaID()
	if h.sseEvents != nil {
		h.sseEvents.Append(id, "ask_request", data)
	}
	h.sendToStreams("ask_request", id, string(data))
}

func (h *Handler) pushAskResolved(requestID string, canceled bool) {
	if h == nil {
		return
	}
	data, _ := json.Marshal(map[string]interface{}{
		"type":       "ask_resolved",
		"request_id": requestID,
		"canceled":   canceled,
	})
	id := deltaID()
	if h.sseEvents != nil {
		h.sseEvents.Append(id, "ask_resolved", data)
	}
	h.sendToStreams("ask_resolved", id, string(data))
}

func (h *Handler) registerAskProvider(s *sdk.PluginSDK) error {
	if s == nil {
		return nil
	}
	return s.RegisterAskProvider("webui", sdk.AskProviderDef{
		Description: "在 Web 控制台向用户展示提问并等待回答（SSE 推送 ask_request；用户经页面或 POST /api/v1/ask/resolve 提交）",
	}, func(args map[string]interface{}) (interface{}, error) {
		reqs := s.Ask().Requests(args)
		ids := h.addAskRequests(reqs)
		if ids == nil {
			ids = []string{}
		}
		return map[string]interface{}{
			"status":      "pending",
			"request_ids": ids,
		}, nil
	})
}

func (h *Handler) handleAskPending(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	reqs := h.listAskRequests()
	out := make([]map[string]interface{}, 0, len(reqs))
	for _, req := range reqs {
		out = append(out, askRequestPayload(req))
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"requests": out})
}

func (h *Handler) handleAskResolve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		RequestID string `json:"request_id"`
		Answer    string `json:"answer"`
		Canceled  bool   `json:"canceled"`
		Reason    string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json: " + err.Error()})
		return
	}
	id := strings.TrimSpace(body.RequestID)
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "request_id is required"})
		return
	}
	api := h.askAPI()
	if api == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask API unavailable"})
		return
	}
	if err := api.Resolve(id, sdk.AskAnswer{
		Text:     body.Answer,
		Canceled: body.Canceled,
		Reason:   body.Reason,
		Source:   "webui",
	}); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	h.removeAskRequest(id)
	h.pushAskResolved(id, body.Canceled)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":         true,
		"request_id": id,
		"canceled":   body.Canceled,
	})
}

func (h *Handler) askAPI() sdk.AskAPI {
	if h == nil || h.sdk == nil {
		return nil
	}
	return h.sdk.Ask()
}
