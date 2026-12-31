package webui

// sudo.go —— WebUI 作为 sudo 授权请求途径（provider）的承接面。
//
// 流程：
//
//	agent auth 模式命中 sudo_require → 模型调 sudo_request_webui
//	→ 本 provider handler 从 s.Sudo().Requests(args) 读取内核下发的请求批次
//	→ 存进 pending 表并经 SSE 推 `sudo_request` 给浏览器
//	→ handler 立即返回 pending（不阻塞）
//	→ 用户在页面点批准/拒绝（POST /api/v1/sudo/resolve）或外部客户端经 API 提交
//	→ 内核 Resolve → 唤醒 WaitFrames → 自动重跑原调用
//
// 断线重连/刷新：SSE 事件进 sseEvents 环（按 Last-Event-ID 可补发），
// 另提供 GET /api/v1/sudo/pending 供页面首次加载时恢复未处理弹窗。

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
)

// sudoPending 是 webui 已向浏览器展示、尚未 resolve 的请求。
// 键是 request_id（内核生成，唯一）。
func (h *Handler) addSudoRequests(reqs []sdk.SudoRequest) []string {
	if h == nil || len(reqs) == 0 {
		return nil
	}
	h.sudoMu.Lock()
	if h.sudoPending == nil {
		h.sudoPending = map[string]sdk.SudoRequest{}
	}
	ids := make([]string, 0, len(reqs))
	copied := make([]sdk.SudoRequest, 0, len(reqs))
	for _, r := range reqs {
		ids = append(ids, r.ID)
		h.sudoPending[r.ID] = r
		copied = append(copied, r)
	}
	h.sudoMu.Unlock()

	for _, r := range copied {
		h.pushSudoRequest(r)
	}
	return ids
}

func (h *Handler) listSudoRequests() []sdk.SudoRequest {
	if h == nil {
		return nil
	}
	h.sudoMu.Lock()
	defer h.sudoMu.Unlock()
	out := make([]sdk.SudoRequest, 0, len(h.sudoPending))
	for _, r := range h.sudoPending {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (h *Handler) removeSudoRequest(id string) {
	if h == nil {
		return
	}
	h.sudoMu.Lock()
	delete(h.sudoPending, id)
	h.sudoMu.Unlock()
}

// sudoRequestPayload 把一条待授权请求压成前端可读的帧（SSE 与 pending API 同形）。
func sudoRequestPayload(r sdk.SudoRequest) map[string]interface{} {
	return map[string]interface{}{
		"type":       "sudo_request",
		"agent_id":   r.AgentID,
		"request_id": r.ID,
		"batch_id":   r.BatchID,
		"frame_id":   r.FrameID,
		"plugin":     r.Plugin,
		"item":       r.Item,
		"target":     r.Target,
		"tool":       r.Tool,
		"reason":     r.Reason,
		"timeout":    r.Timeout,
		"arguments":  r.Arguments,
	}
}

func (h *Handler) pushSudoRequest(r sdk.SudoRequest) {
	if h == nil {
		return
	}
	data, err := json.Marshal(sudoRequestPayload(r))
	if err != nil {
		return
	}
	id := deltaID()
	if h.sseEvents != nil {
		h.sseEvents.Append(id, "sudo_request", data)
	}
	h.sendToStreams("sudo_request", id, string(data))
}

func (h *Handler) pushSudoResolved(requestID string, approved bool) {
	if h == nil {
		return
	}
	data, _ := json.Marshal(map[string]interface{}{
		"type":       "sudo_resolved",
		"request_id": requestID,
		"approved":   approved,
	})
	id := deltaID()
	if h.sseEvents != nil {
		h.sseEvents.Append(id, "sudo_resolved", data)
	}
	h.sendToStreams("sudo_resolved", id, string(data))
}

// registerSudoProvider 在插件启动时注册 webui 的 sudo 授权途径工具。
// 默认工具名 sudo_request_webui；它在 sudo 栈活跃时才出现在父 agent 的工具表。
func (h *Handler) registerSudoProvider(s *sdk.PluginSDK) error {
	if s == nil {
		return nil
	}
	return s.RegisterSudoProvider("webui", sdk.SudoProviderDef{
		Description: "在 Web 控制台向用户弹出 sudo 授权确认（SSE 推送 sudo_request；用户经页面或 POST /api/v1/sudo/resolve 提交结果）",
	}, func(args map[string]interface{}) (interface{}, error) {
		reqs := s.Sudo().Requests(args)
		ids := h.addSudoRequests(reqs)
		if ids == nil {
			ids = []string{}
		}
		return map[string]interface{}{
			"status":      "pending",
			"request_ids": ids,
		}, nil
	})
}

func (h *Handler) handleSudoPending(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	reqs := h.listSudoRequests()
	out := make([]map[string]interface{}, 0, len(reqs))
	for _, req := range reqs {
		out = append(out, sudoRequestPayload(req))
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"requests": out})
}

func (h *Handler) handleSudoResolve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		RequestID string `json:"request_id"`
		Approved  bool   `json:"approved"`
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
	api := h.sudoAPI()
	if api == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "sudo API unavailable"})
		return
	}
	if err := api.Resolve(id, sdk.SudoDecision{Approved: body.Approved, Reason: body.Reason}); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	h.removeSudoRequest(id)
	h.pushSudoResolved(id, body.Approved)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":         true,
		"request_id": id,
		"approved":   body.Approved,
	})
}

func (h *Handler) sudoAPI() sdk.SudoAPI {
	if h == nil || h.sdk == nil {
		return nil
	}
	return h.sdk.Sudo()
}
