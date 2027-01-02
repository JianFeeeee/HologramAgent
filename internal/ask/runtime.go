package ask

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// runtime.go —— ask 栈运行时：每 agent 挂起提问帧、provider 请求、等待/回答、
// 超时与清理。实现 kernelapi.AskService。
//
// 与 sudo 栈刻意分开：ask 回答是数据，不产生权限凭据，也不参与工具表闸门。

const defaultTimeout = 5 * time.Minute

// ConfigReader 是 ask 运行时读取配置的最小面（config.ConfigRegistry 满足）。
type ConfigReader interface {
	GetString(key, defaultVal string) string
}

type frameState struct {
	frame         kernelapi.AskFrame
	state         kernelapi.AskFrameState
	answer        kernelapi.AskAnswer
	winningReqID  string
	winningPlugin string
	winningTool   string
	reason        string
}

type requestState struct {
	req          pubsdk.AskRequest
	agentID      string
	providerID   string
	provider     string
	providerTool string
	state        string // pending | answered | canceled
}

type agentState struct {
	frames   []*frameState
	requests map[string]*requestState
	changed  chan struct{}
}

func newAgentState() *agentState {
	return &agentState{requests: map[string]*requestState{}, changed: make(chan struct{})}
}

func (st *agentState) broadcastLocked() {
	close(st.changed)
	st.changed = make(chan struct{})
}

// Runtime 是 ask 模块实现。
type Runtime struct {
	cfg ConfigReader

	mu     sync.Mutex
	seq    uint64
	agents map[string]*agentState
	reqIdx map[string]string // requestID -> agentID
}

// New 构造 ask 运行时。
func New(cfg ConfigReader) *Runtime {
	return &Runtime{
		cfg:    cfg,
		agents: map[string]*agentState{},
		reqIdx: map[string]string{},
	}
}

var _ kernelapi.AskService = (*Runtime)(nil)

func (r *Runtime) agentLocked(agentID string) *agentState {
	st := r.agents[agentID]
	if st == nil {
		st = newAgentState()
		r.agents[agentID] = st
	}
	return st
}

// Timeout 返回 core.ask.timeout（未配置/非法时用默认 5m）。
func (r *Runtime) Timeout() time.Duration {
	if r == nil || r.cfg == nil {
		return defaultTimeout
	}
	raw := strings.TrimSpace(r.cfg.GetString("core.ask.timeout", "5m"))
	if raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
			return parsed
		}
	}
	return defaultTimeout
}

func cloneFrame(f kernelapi.AskFrame) kernelapi.AskFrame { return f }

func (r *Runtime) StackLen(agentID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if st := r.agents[agentID]; st != nil {
		return len(st.frames)
	}
	return 0
}

func (r *Runtime) PendingFrames(agentID string) []kernelapi.AskFrame {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.agents[agentID]
	if st == nil {
		return nil
	}
	out := make([]kernelapi.AskFrame, 0, len(st.frames))
	for _, fs := range st.frames {
		if fs.state == kernelapi.AskFramePending {
			out = append(out, cloneFrame(fs.frame))
		}
	}
	return out
}

func (r *Runtime) PushFrame(agentID string, frame kernelapi.AskFrame) (kernelapi.AskFrame, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return kernelapi.AskFrame{}, fmt.Errorf("ask: push frame requires agent id")
	}
	frame.AgentID = agentID
	frame.Question = strings.TrimSpace(frame.Question)
	if frame.Question == "" {
		return kernelapi.AskFrame{}, fmt.Errorf("ask: question must not be empty")
	}
	if strings.TrimSpace(frame.Kind) == "" {
		frame.Kind = pubsdk.AskKindUser
	}
	if strings.TrimSpace(frame.Target) == "" {
		frame.Target = frame.Kind
	}
	if strings.TrimSpace(frame.RequesterID) == "" {
		frame.RequesterID = agentID
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	frame.ID = fmt.Sprintf("af_%d", r.seq)
	frame.CreatedAt = time.Now()
	if frame.Timeout <= 0 {
		frame.Timeout = r.Timeout()
	}
	st := r.agentLocked(agentID)
	st.frames = append(st.frames, &frameState{frame: cloneFrame(frame), state: kernelapi.AskFramePending})
	st.broadcastLocked()
	return cloneFrame(frame), nil
}

func (r *Runtime) EnsureRequests(agentID, providerPlugin, providerID, toolName string, frames []kernelapi.AskFrame) ([]pubsdk.AskRequest, bool, error) {
	providerPlugin = strings.TrimSpace(providerPlugin)
	providerID = strings.TrimSpace(providerID)
	toolName = strings.TrimSpace(toolName)
	if providerPlugin == "" || providerID == "" || toolName == "" {
		return nil, false, fmt.Errorf("ask: provider identity is incomplete")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.agents[agentID]
	if st == nil {
		return nil, false, fmt.Errorf("ask: no ask stack for agent %s", agentID)
	}
	r.seq++
	batchID := fmt.Sprintf("ab_%d", r.seq)
	created := false
	out := make([]pubsdk.AskRequest, 0, len(frames))
	for _, f := range frames {
		var fst *frameState
		for _, cand := range st.frames {
			if cand.frame.ID == f.ID {
				fst = cand
				break
			}
		}
		if fst == nil || fst.state != kernelapi.AskFramePending {
			continue
		}
		var existing *requestState
		for _, rs := range st.requests {
			if rs.state == "pending" && rs.req.FrameID == f.ID &&
				rs.provider == providerPlugin && rs.providerID == providerID && rs.providerTool == toolName {
				existing = rs
				break
			}
		}
		if existing != nil {
			out = append(out, existing.req)
			continue
		}
		r.seq++
		req := pubsdk.AskRequest{
			ID:          fmt.Sprintf("ar_%d", r.seq),
			BatchID:     batchID,
			FrameID:     f.ID,
			AgentID:     agentID,
			RequesterID: f.RequesterID,
			ParentID:    f.ParentID,
			Kind:        f.Kind,
			Question:    f.Question,
			Timeout:     f.Timeout.String(),
			Tool:        f.Tool,
			CallID:      f.CallID,
		}
		rs := &requestState{
			req:          req,
			agentID:      agentID,
			providerID:   providerID,
			provider:     providerPlugin,
			providerTool: toolName,
			state:        "pending",
		}
		st.requests[req.ID] = rs
		r.reqIdx[req.ID] = agentID
		out = append(out, req)
		created = true
	}
	if len(out) == 0 {
		return nil, false, fmt.Errorf("ask: no pending frame to answer")
	}
	if created {
		st.broadcastLocked()
	}
	return out, created, nil
}

func (r *Runtime) CancelRequests(agentID string, requestIDs []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.agents[agentID]
	if st == nil {
		return
	}
	changed := false
	for _, id := range requestIDs {
		if rs := st.requests[id]; rs != nil && rs.state == "pending" {
			rs.state = "canceled"
			changed = true
		}
	}
	if changed {
		st.broadcastLocked()
	}
}

func (r *Runtime) CancelFrame(agentID, frameID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.agents[agentID]
	if st == nil {
		return false
	}
	idx := -1
	for i, fs := range st.frames {
		if fs.frame.ID == frameID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	for id, rs := range st.requests {
		if rs.req.FrameID == frameID {
			if rs.state == "pending" {
				rs.state = "canceled"
			}
			delete(st.requests, id)
			delete(r.reqIdx, id)
		}
	}
	st.frames = append(st.frames[:idx], st.frames[idx+1:]...)
	st.broadcastLocked()
	return true
}

func (r *Runtime) Resolve(plugin, requestID string, answer pubsdk.AskAnswer) error {
	plugin = strings.TrimSpace(plugin)
	r.mu.Lock()
	defer r.mu.Unlock()
	agentID := r.reqIdx[requestID]
	if agentID == "" {
		return fmt.Errorf("ask: request %s not found", requestID)
	}
	st := r.agents[agentID]
	if st == nil {
		return fmt.Errorf("ask: request %s has no agent state", requestID)
	}
	rs := st.requests[requestID]
	if rs == nil {
		return fmt.Errorf("ask: request %s not found", requestID)
	}
	if rs.provider != plugin {
		return fmt.Errorf("ask: request %s belongs to provider plugin %q, not %q", requestID, rs.provider, plugin)
	}
	if rs.state != "pending" {
		return nil
	}
	var fst *frameState
	for _, cand := range st.frames {
		if cand.frame.ID == rs.req.FrameID {
			fst = cand
			break
		}
	}
	if fst == nil || fst.state != kernelapi.AskFramePending {
		rs.state = "canceled"
		return nil
	}
	ka := kernelapi.AskAnswer{
		Text:     strings.TrimSpace(answer.Text),
		Canceled: answer.Canceled,
		Reason:   answer.Reason,
		Source:   answer.Source,
	}
	if ka.Source == "" {
		ka.Source = plugin
	}
	if ka.Canceled {
		fst.state = kernelapi.AskFrameCanceled
		fst.reason = ka.Reason
	} else {
		fst.state = kernelapi.AskFrameAnswered
	}
	fst.answer = ka
	fst.winningReqID = rs.req.ID
	fst.winningPlugin = rs.provider
	fst.winningTool = rs.providerTool
	rs.state = "answered"
	for id, other := range st.requests {
		if id != rs.req.ID && other.req.FrameID == fst.frame.ID && other.state == "pending" {
			other.state = "canceled"
		}
	}
	st.broadcastLocked()
	return nil
}

// ResolveParent 由父 agent 回答子 agent 的 askparent 提问。
// 只允许帧声明的 ParentID 回答，且目标必须是 parent。
func (r *Runtime) ResolveParent(parentID, frameID string, answer kernelapi.AskAnswer) error {
	parentID = strings.TrimSpace(parentID)
	frameID = strings.TrimSpace(frameID)
	if parentID == "" || frameID == "" {
		return fmt.Errorf("ask: parent id and ask id are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var st *agentState
	var fst *frameState
	for _, cand := range r.agents {
		for _, fs := range cand.frames {
			if fs.frame.ID == frameID {
				st = cand
				fst = fs
				break
			}
		}
		if fst != nil {
			break
		}
	}
	if fst == nil || st == nil {
		return fmt.Errorf("ask: ask %s not found", frameID)
	}
	if fst.frame.Target != pubsdk.AskKindParent || fst.frame.ParentID != parentID {
		return fmt.Errorf("ask: ask %s does not belong to parent %s", frameID, parentID)
	}
	if fst.state != kernelapi.AskFramePending {
		return nil
	}
	ka := kernelapi.AskAnswer{
		Text:     strings.TrimSpace(answer.Text),
		Canceled: answer.Canceled,
		Reason:   answer.Reason,
		Source:   "parent",
	}
	if ka.Canceled {
		fst.state = kernelapi.AskFrameCanceled
		fst.reason = ka.Reason
	} else {
		fst.state = kernelapi.AskFrameAnswered
	}
	fst.answer = ka
	fst.winningPlugin = "parent"
	for id, rs := range st.requests {
		if rs.req.FrameID == frameID {
			if rs.state == "pending" {
				rs.state = "canceled"
			}
			delete(st.requests, id)
			delete(r.reqIdx, id)
		}
	}
	st.broadcastLocked()
	return nil
}

func (r *Runtime) frameResultLocked(fs *frameState) kernelapi.AskFrameResult {
	res := kernelapi.AskFrameResult{
		Frame:  cloneFrame(fs.frame),
		State:  fs.state,
		Answer: fs.answer,
		Reason: fs.reason,
	}
	if fs.winningReqID != "" {
		res.RequestID = fs.winningReqID
		res.ProviderPlugin = fs.winningPlugin
		res.ProviderTool = fs.winningTool
	}
	return res
}

func (r *Runtime) WaitFrame(ctx context.Context, agentID, frameID string, timeout time.Duration) kernelapi.AskFrameResult {
	if timeout <= 0 {
		timeout = r.Timeout()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	deadline := time.Now().Add(timeout)
	for {
		r.mu.Lock()
		st := r.agents[agentID]
		if st == nil {
			r.mu.Unlock()
			return kernelapi.AskFrameResult{Frame: kernelapi.AskFrame{ID: frameID, AgentID: agentID}, State: kernelapi.AskFrameCanceled, Reason: "ask: no ask stack"}
		}
		var fs *frameState
		for _, cand := range st.frames {
			if cand.frame.ID == frameID {
				fs = cand
				break
			}
		}
		if fs == nil {
			r.mu.Unlock()
			return kernelapi.AskFrameResult{Frame: kernelapi.AskFrame{ID: frameID, AgentID: agentID}, State: kernelapi.AskFrameCanceled, Reason: "ask: frame not found"}
		}
		if fs.state != kernelapi.AskFramePending {
			res := r.frameResultLocked(fs)
			r.mu.Unlock()
			return res
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			for _, rs := range st.requests {
				if rs.req.FrameID == frameID && rs.state == "pending" {
					rs.state = "canceled"
				}
			}
			res := r.frameResultLocked(fs)
			res.TimedOut = true
			st.broadcastLocked()
			r.mu.Unlock()
			return res
		}
		ch := st.changed
		r.mu.Unlock()
		timer := time.NewTimer(remaining)
		select {
		case <-ch:
			timer.Stop()
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			r.mu.Lock()
			res := r.frameResultLocked(fs)
			res.Reason = ctx.Err().Error()
			r.mu.Unlock()
			return res
		}
	}
}

func (r *Runtime) PopFrame(agentID, frameID string) (kernelapi.AskFrame, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.agents[agentID]
	if st == nil {
		return kernelapi.AskFrame{}, false
	}
	idx := -1
	var out kernelapi.AskFrame
	for i, fs := range st.frames {
		if fs.frame.ID == frameID {
			if fs.state == kernelapi.AskFramePending {
				return kernelapi.AskFrame{}, false
			}
			idx = i
			out = cloneFrame(fs.frame)
			break
		}
	}
	if idx < 0 {
		return kernelapi.AskFrame{}, false
	}
	st.frames = append(st.frames[:idx], st.frames[idx+1:]...)
	for id, rs := range st.requests {
		if rs.req.FrameID == frameID {
			delete(st.requests, id)
			delete(r.reqIdx, id)
		}
	}
	st.broadcastLocked()
	return out, true
}

func (r *Runtime) clearStackLocked(st *agentState) {
	for id, rs := range st.requests {
		if rs.state == "pending" {
			rs.state = "canceled"
		}
		delete(st.requests, id)
		delete(r.reqIdx, id)
	}
	st.frames = nil
	st.broadcastLocked()
}

func (r *Runtime) ClearStack(agentID, reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if st := r.agents[agentID]; st != nil {
		r.clearStackLocked(st)
	}
}

func (r *Runtime) ReleaseAgent(agentID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.agents[agentID]
	if st == nil {
		return
	}
	for id, rs := range st.requests {
		delete(r.reqIdx, id)
		_ = rs
	}
	delete(r.agents, agentID)
}

func (r *Runtime) CancelProvider(plugin string) {
	if r == nil || plugin == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, st := range r.agents {
		changed := false
		for _, rs := range st.requests {
			if rs.state == "pending" && rs.provider == plugin {
				rs.state = "canceled"
				changed = true
			}
		}
		if changed {
			st.broadcastLocked()
		}
	}
}

func (r *Runtime) Status(agentID string) map[string]interface{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.agents[agentID]
	frames := make([]map[string]interface{}, 0)
	pending := 0
	if st != nil {
		for _, fs := range st.frames {
			if fs.state == kernelapi.AskFramePending {
				pending++
			}
			frames = append(frames, map[string]interface{}{
				"id":           fs.frame.ID,
				"kind":         fs.frame.Kind,
				"target":       fs.frame.Target,
				"requester_id": fs.frame.RequesterID,
				"parent_id":    fs.frame.ParentID,
				"question":     fs.frame.Question,
				"state":        string(fs.state),
				"created_at":   fs.frame.CreatedAt,
			})
		}
	}
	return map[string]interface{}{
		"stack_len":        len(frames),
		"pending_requests": pending,
		"frames":           frames,
		"timeout":          r.Timeout().String(),
	}
}
