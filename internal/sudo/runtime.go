package sudo

import (
	"crypto/subtle"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// runtime.go —— sudo 授权运行时：触发项注册、每 agent 栈/请求状态机、
// 幂等/首过生效/超时、清栈与观察记录。实现 kernelapi.SudoService。

const (
	defaultTimeout  = 10 * time.Second
	observeAuditMax = 500
)

// ConfigReader 是 sudo 运行时读取配置的最小面（config.ConfigRegistry 满足）。
type ConfigReader interface {
	GetString(key, defaultVal string) string
}

type requireItem struct {
	plugin  string
	item    string
	def     pubsdk.SudoRequireDef
	timeout time.Duration
}

type frameState struct {
	frame         kernelapi.SudoFrame
	state         kernelapi.SudoFrameState
	failRounds    int
	winningReqID  string
	winningPlugin string
	winningTool   string
	winningReason string
	denyReason    string
}

type requestState struct {
	req          pubsdk.SudoRequest
	agentID      string
	providerID   string
	provider     string
	providerTool string
	state        string // pending | approved | denied | canceled
	reason       string
}

type agentState struct {
	modeOverride kernelapi.SudoMode
	frames       []*frameState
	requests     map[string]*requestState
	changed      chan struct{}
}

func newAgentState() *agentState {
	return &agentState{requests: map[string]*requestState{}, changed: make(chan struct{})}
}

func (st *agentState) broadcastLocked() {
	close(st.changed)
	st.changed = make(chan struct{})
}

type AuditEntry struct {
	Time     time.Time `json:"time"`
	AgentID  string    `json:"agent_id"`
	Plugin   string    `json:"plugin"`
	Item     string    `json:"item"`
	Tool     string    `json:"tool,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	Kind     string    `json:"kind"` // observe | require | approve | deny | timeout | clear
	Request  string    `json:"request_id,omitempty"`
	Provider string    `json:"provider_plugin,omitempty"`
}

// Runtime 是 sudo 模块实现。
type Runtime struct {
	cfg ConfigReader

	mu      sync.Mutex
	seq     uint64
	items   map[string]*requireItem // key plugin.item
	agents  map[string]*agentState
	reqIdx  map[string]string // requestID -> agentID
	audits  []AuditEntry
	observe map[string]int // agentID -> observe count
}

// New 构造 sudo 运行时。
func New(cfg ConfigReader) *Runtime {
	return &Runtime{
		cfg:     cfg,
		items:   map[string]*requireItem{},
		agents:  map[string]*agentState{},
		reqIdx:  map[string]string{},
		observe: map[string]int{},
	}
}

var _ kernelapi.SudoService = (*Runtime)(nil)

func itemKey(plugin, item string) string { return plugin + "." + item }

func normalizeMode(s string) (kernelapi.SudoMode, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "full", "complete", "完整", "完整模式":
		return kernelapi.SudoModeFull, true
	case "observe", "observation", "观察", "观察模式":
		return kernelapi.SudoModeObserve, true
	case "auth", "authorization", "authorize", "授权", "授权模式":
		return kernelapi.SudoModeAuth, true
	}
	return "", false
}

func (r *Runtime) agentLocked(agentID string) *agentState {
	st := r.agents[agentID]
	if st == nil {
		st = newAgentState()
		r.agents[agentID] = st
	}
	return st
}

func (r *Runtime) Mode(agentID string) kernelapi.SudoMode {
	if r == nil {
		return kernelapi.SudoModeFull
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.modeLocked(agentID)
}

// modeLocked 必须在持有 r.mu 时调用。
func (r *Runtime) modeLocked(agentID string) kernelapi.SudoMode {
	if r == nil {
		return kernelapi.SudoModeFull
	}
	if st := r.agents[agentID]; st != nil && st.modeOverride != "" {
		return st.modeOverride
	}
	raw := "full"
	if r.cfg != nil {
		raw = r.cfg.GetString("core.sudo.mode", "full")
	}
	if m, ok := normalizeMode(raw); ok {
		return m
	}
	return kernelapi.SudoModeFull
}

func (r *Runtime) SetAgentMode(agentID string, mode kernelapi.SudoMode) error {
	m, ok := normalizeMode(string(mode))
	if !ok {
		return fmt.Errorf("sudo: invalid mode %q (want full / observe / auth)", mode)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.agentLocked(agentID)
	st.modeOverride = m
	if m != kernelapi.SudoModeAuth {
		r.clearStackLocked(st, agentID, "mode="+string(m))
	}
	return nil
}

func (r *Runtime) RegisterRequire(plugin, item string, def pubsdk.SudoRequireDef) error {
	plugin = strings.TrimSpace(plugin)
	item = strings.TrimSpace(item)
	if plugin == "" || item == "" {
		return fmt.Errorf("sudo: require registration needs non-empty plugin and item")
	}
	var timeout time.Duration
	if strings.TrimSpace(def.Timeout) != "" {
		t, err := time.ParseDuration(strings.TrimSpace(def.Timeout))
		if err != nil || t <= 0 {
			return fmt.Errorf("sudo: require item %s.%s has invalid timeout %q", plugin, item, def.Timeout)
		}
		timeout = t
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	key := itemKey(plugin, item)
	r.items[key] = &requireItem{plugin: plugin, item: item, def: def, timeout: timeout}
	return nil
}

func (r *Runtime) itemLocked(plugin, item string) *requireItem {
	if r == nil || r.items == nil {
		return nil
	}
	return r.items[itemKey(plugin, item)]
}

func (r *Runtime) HasRequire(plugin, item string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.itemLocked(plugin, item) != nil
}

func matchPattern(pattern, name string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return false
	}
	if strings.HasSuffix(pattern, "*") {
		return strings.HasPrefix(name, strings.TrimSuffix(pattern, "*"))
	}
	return pattern == name
}

func (r *Runtime) ItemEnabled(plugin, item string) bool {
	if r == nil || r.cfg == nil {
		return false
	}
	raw := r.cfg.GetString("core.sudo.enabled_items", "")
	if strings.TrimSpace(raw) == "" {
		return false
	}
	full := itemKey(plugin, item)
	for _, part := range strings.Split(raw, ",") {
		if matchPattern(part, full) {
			return true
		}
	}
	return false
}

func (r *Runtime) TimeoutFor(plugin, item string) time.Duration {
	r.mu.Lock()
	it := r.itemLocked(plugin, item)
	var t time.Duration
	if it != nil {
		t = it.timeout
	}
	r.mu.Unlock()
	if t > 0 {
		return t
	}
	if r.cfg != nil {
		raw := strings.TrimSpace(r.cfg.GetString("core.sudo.timeout", "10s"))
		if raw != "" {
			if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
				return parsed
			}
		}
	}
	return defaultTimeout
}

// Password 返回 core.sudo.password（未配置时为空串）。
//
// 用于替换 {PASSWORDREQUIRE} 占位符：只有经 sudo 授权通过后才回填；
// 未通过则占位符不替换并报错。空串表示未配置 ⇒ 占位符永远不替换。
func (r *Runtime) Password() string {
	if r == nil || r.cfg == nil {
		return ""
	}
	return r.cfg.GetString("core.sudo.password", "")
}

// MaxFailRounds 返回单帧允许的失败轮次上限；<=0 表示不限。
func (r *Runtime) MaxFailRounds() int {
	if r == nil || r.cfg == nil {
		return 3
	}
	raw := strings.TrimSpace(r.cfg.GetString("core.sudo.max_fail_rounds", "3"))
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 3
	}
	return n
}

// bumpFailRoundLocked 给未终结的帧记一次失败轮次；达到上限时把帧置为
// SudoFrameDenied 并写 abort 审计。调用方必须持有 r.mu。
func (r *Runtime) bumpFailRoundLocked(st *agentState, agentID string, fst *frameState, reason string) bool {
	if fst == nil || fst.state != kernelapi.SudoFramePending {
		return false
	}
	fst.failRounds++
	limit := r.MaxFailRounds()
	if limit <= 0 || fst.failRounds < limit {
		return false
	}
	fst.state = kernelapi.SudoFrameDenied
	if strings.TrimSpace(reason) != "" {
		fst.denyReason = reason
	}
	for id, rs := range st.requests {
		if rs.req.FrameID == fst.frame.ID {
			if rs.state == "pending" {
				rs.state = "canceled"
			}
			delete(st.requests, id)
			delete(r.reqIdx, id)
		}
	}
	r.appendAuditLocked(AuditEntry{AgentID: agentID, Plugin: fst.frame.Plugin, Item: fst.frame.Item,
		Tool: fst.frame.Tool, Reason: reason, Kind: "abort"})
	return true
}

// VerifyPassword 常数时间比对输入与 core.sudo.password。
// 未配置密码时恒为 false（fail-closed）。
func (r *Runtime) VerifyPassword(input string) bool {
	pw := r.Password()
	if pw == "" || input == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(pw), []byte(input)) == 1
}

func (r *Runtime) appendAuditLocked(e AuditEntry) {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	r.audits = append(r.audits, e)
	if len(r.audits) > observeAuditMax {
		r.audits = r.audits[len(r.audits)-observeAuditMax:]
	}
}

func (r *Runtime) StackLen(agentID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if st := r.agents[agentID]; st != nil {
		return len(st.frames)
	}
	return 0
}

func cloneFrame(f kernelapi.SudoFrame) kernelapi.SudoFrame {
	out := f
	if f.Arguments != nil {
		out.Arguments = make(map[string]interface{}, len(f.Arguments))
		for k, v := range f.Arguments {
			out.Arguments[k] = v
		}
	}
	return out
}

func (r *Runtime) PendingFrames(agentID string) []kernelapi.SudoFrame {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.agents[agentID]
	if st == nil {
		return nil
	}
	out := make([]kernelapi.SudoFrame, 0, len(st.frames))
	for _, fs := range st.frames {
		if fs.state == kernelapi.SudoFramePending {
			out = append(out, cloneFrame(fs.frame))
		}
	}
	return out
}

func (r *Runtime) PushFrame(agentID string, frame kernelapi.SudoFrame) (kernelapi.SudoFrame, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return kernelapi.SudoFrame{}, fmt.Errorf("sudo: push frame requires agent id")
	}
	frame.AgentID = agentID
	frame.Plugin = strings.TrimSpace(frame.Plugin)
	frame.Item = strings.TrimSpace(frame.Item)
	if frame.Target == "" && frame.Plugin != "" && frame.Item != "" {
		frame.Target = itemKey(frame.Plugin, frame.Item)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.itemLocked(frame.Plugin, frame.Item) == nil {
		return kernelapi.SudoFrame{}, fmt.Errorf("sudo: require item %s.%s is not registered", frame.Plugin, frame.Item)
	}
	r.seq++
	frame.ID = fmt.Sprintf("sf_%d", r.seq)
	frame.CreatedAt = time.Now()
	if frame.Timeout <= 0 {
		if it := r.itemLocked(frame.Plugin, frame.Item); it != nil && it.timeout > 0 {
			frame.Timeout = it.timeout
		} else if r.cfg != nil {
			if t, err := time.ParseDuration(strings.TrimSpace(r.cfg.GetString("core.sudo.timeout", "10s"))); err == nil && t > 0 {
				frame.Timeout = t
			}
		}
		if frame.Timeout <= 0 {
			frame.Timeout = defaultTimeout
		}
	}
	st := r.agentLocked(agentID)
	st.frames = append(st.frames, &frameState{frame: cloneFrame(frame), state: kernelapi.SudoFramePending})
	r.appendAuditLocked(AuditEntry{AgentID: agentID, Plugin: frame.Plugin, Item: frame.Item, Tool: frame.Tool, Reason: frame.Reason, Kind: "require"})
	st.broadcastLocked()
	return cloneFrame(frame), nil
}

func (r *Runtime) EnsureRequests(agentID, providerPlugin, providerID, toolName string, frames []kernelapi.SudoFrame) ([]pubsdk.SudoRequest, bool, error) {
	providerPlugin = strings.TrimSpace(providerPlugin)
	providerID = strings.TrimSpace(providerID)
	toolName = strings.TrimSpace(toolName)
	if providerPlugin == "" || providerID == "" || toolName == "" {
		return nil, false, fmt.Errorf("sudo: provider identity is incomplete")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.agents[agentID]
	if st == nil {
		return nil, false, fmt.Errorf("sudo: no sudo stack for agent %s", agentID)
	}
	r.seq++
	batchID := fmt.Sprintf("sb_%d", r.seq)
	created := false
	out := make([]pubsdk.SudoRequest, 0, len(frames))
	for _, f := range frames {
		var fst *frameState
		for _, cand := range st.frames {
			if cand.frame.ID == f.ID {
				fst = cand
				break
			}
		}
		if fst == nil || fst.state != kernelapi.SudoFramePending {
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
		req := pubsdk.SudoRequest{
			ID:        fmt.Sprintf("sr_%d", r.seq),
			BatchID:   batchID,
			FrameID:   f.ID,
			AgentID:   agentID,
			Plugin:    f.Plugin,
			Item:      f.Item,
			Target:    f.Target,
			Tool:      f.Tool,
			Reason:    f.Reason,
			Timeout:   f.Timeout.String(),
			Arguments: f.Arguments,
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
		return nil, false, fmt.Errorf("sudo: no pending frame to authorize")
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

// CancelFrame 移除一个尚未批准的栈帧及其请求（用于子 agent 向父申请时
// 子端取消、或被父 agent 拒绝后终结）。已批准的帧不走这里（由 PopFrame 弹出）。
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

func (r *Runtime) Resolve(plugin, requestID string, decision pubsdk.SudoDecision) error {
	plugin = strings.TrimSpace(plugin)
	r.mu.Lock()
	defer r.mu.Unlock()
	agentID := r.reqIdx[requestID]
	if agentID == "" {
		return fmt.Errorf("sudo: request %s not found", requestID)
	}
	st := r.agents[agentID]
	if st == nil {
		return fmt.Errorf("sudo: request %s has no agent state", requestID)
	}
	rs := st.requests[requestID]
	if rs == nil {
		return fmt.Errorf("sudo: request %s not found", requestID)
	}
	if rs.provider != plugin {
		return fmt.Errorf("sudo: request %s belongs to provider plugin %q, not %q", requestID, rs.provider, plugin)
	}
	if rs.state != "pending" {
		// 幂等：重复提交同一结果、以及晚到结果（已被其他途径/超时/清栈处理）都忽略。
		return nil
	}
	var fst *frameState
	for _, cand := range st.frames {
		if cand.frame.ID == rs.req.FrameID {
			fst = cand
			break
		}
	}
	if fst == nil {
		rs.state = "canceled"
		return nil
	}
	if decision.Approved {
		rs.state = "approved"
		rs.reason = decision.Reason
		if fst.state == kernelapi.SudoFramePending {
			fst.state = kernelapi.SudoFrameApproved
			fst.winningReqID = rs.req.ID
			fst.winningPlugin = rs.provider
			fst.winningTool = rs.providerTool
			fst.winningReason = decision.Reason
		}
		for id, other := range st.requests {
			if id != rs.req.ID && other.req.FrameID == fst.frame.ID && other.state == "pending" {
				other.state = "canceled"
			}
		}
		r.appendAuditLocked(AuditEntry{AgentID: agentID, Plugin: rs.provider, Item: rs.providerTool,
			Tool: fst.frame.Tool, Reason: decision.Reason, Kind: "approve", Request: rs.req.ID, Provider: rs.provider})
	} else {
		rs.state = "denied"
		rs.reason = decision.Reason
		hasPending := false
		for _, other := range st.requests {
			if other.req.FrameID == fst.frame.ID && other.state == "pending" {
				hasPending = true
				break
			}
		}
		if !hasPending && fst.state == kernelapi.SudoFramePending {
			// 拒绝不终结栈帧：保留 pending 让 agent 重新选择其他授权途径；
			// 但每拒绝一轮记一次失败，达到 core.sudo.max_fail_rounds 后终结。
			fst.denyReason = decision.Reason
			r.bumpFailRoundLocked(st, agentID, fst, decision.Reason)
		}
		r.appendAuditLocked(AuditEntry{AgentID: agentID, Plugin: rs.provider, Item: rs.providerTool,
			Tool: fst.frame.Tool, Reason: decision.Reason, Kind: "deny", Request: rs.req.ID, Provider: rs.provider})
	}
	st.broadcastLocked()
	return nil
}

func (r *Runtime) frameResultLocked(fs *frameState) kernelapi.SudoFrameResult {
	res := kernelapi.SudoFrameResult{
		Frame:  cloneFrame(fs.frame),
		State:  fs.state,
		Reason: fs.winningReason,
	}
	if res.Reason == "" {
		res.Reason = fs.denyReason
	}
	if fs.winningReqID != "" {
		res.RequestID = fs.winningReqID
		res.ProviderPlugin = fs.winningPlugin
		res.ProviderTool = fs.winningTool
	}
	return res
}

func (r *Runtime) WaitFrames(agentID string, frameIDs []string, timeout time.Duration) kernelapi.SudoWaitResult {
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	deadline := time.Now().Add(timeout)
	for {
		r.mu.Lock()
		st := r.agents[agentID]
		if st == nil {
			r.mu.Unlock()
			out := kernelapi.SudoWaitResult{Results: make([]kernelapi.SudoFrameResult, 0, len(frameIDs))}
			for _, id := range frameIDs {
				out.Results = append(out.Results, kernelapi.SudoFrameResult{Frame: kernelapi.SudoFrame{ID: id}, State: kernelapi.SudoFrameDenied})
			}
			return out
		}
		results := make([]kernelapi.SudoFrameResult, 0, len(frameIDs))
		allDone := true
		for _, id := range frameIDs {
			var fs *frameState
			for _, cand := range st.frames {
				if cand.frame.ID == id {
					fs = cand
					break
				}
			}
			if fs == nil {
				results = append(results, kernelapi.SudoFrameResult{Frame: kernelapi.SudoFrame{ID: id, AgentID: agentID}, State: kernelapi.SudoFrameHandled})
				continue
			}
			results = append(results, r.frameResultLocked(fs))
			if fs.state == kernelapi.SudoFramePending {
				hasPending := false
				for _, rs := range st.requests {
					if rs.req.FrameID == id && rs.state == "pending" {
						hasPending = true
						break
					}
				}
				if hasPending {
					allDone = false
				}
			}
		}
		remaining := time.Until(deadline)
		if allDone || remaining <= 0 {
			timedOut := false
			if !allDone {
				timedOut = true
				now := time.Now()
				hadPending := map[string]bool{}
				for _, rs := range st.requests {
					if rs.state == "pending" {
						for _, id := range frameIDs {
							if rs.req.FrameID == id {
								rs.state = "canceled"
								hadPending[id] = true
								r.appendAuditLocked(AuditEntry{AgentID: agentID, Plugin: rs.provider, Item: rs.providerTool,
									Kind: "timeout", Request: rs.req.ID, Provider: rs.provider, Time: now})
								break
							}
						}
					}
				}
				// 超时也计一轮失败；达到上限的帧置为 Denied（由基座弹出并终结）。
				for _, id := range frameIDs {
					if !hadPending[id] {
						continue
					}
					for _, fs := range st.frames {
						if fs.frame.ID == id {
							r.bumpFailRoundLocked(st, agentID, fs, "timeout")
							break
						}
					}
				}
				// refresh results after cancel/abort
				results = results[:0]
				for _, id := range frameIDs {
					var fs *frameState
					for _, cand := range st.frames {
						if cand.frame.ID == id {
							fs = cand
							break
						}
					}
					if fs != nil {
						results = append(results, r.frameResultLocked(fs))
					}
				}
				st.broadcastLocked()
			}
			r.mu.Unlock()
			return kernelapi.SudoWaitResult{Results: results, TimedOut: timedOut}
		}
		ch := st.changed
		r.mu.Unlock()
		timer := time.NewTimer(remaining)
		select {
		case <-ch:
			timer.Stop()
		case <-timer.C:
		}
	}
}

func (r *Runtime) PopFrame(agentID, frameID string) (kernelapi.SudoFrame, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.agents[agentID]
	if st == nil {
		return kernelapi.SudoFrame{}, false
	}
	idx := -1
	var out kernelapi.SudoFrame
	for i, fs := range st.frames {
		if fs.frame.ID == frameID {
			if fs.state != kernelapi.SudoFrameApproved && fs.state != kernelapi.SudoFrameDenied {
				return kernelapi.SudoFrame{}, false
			}
			idx = i
			out = cloneFrame(fs.frame)
			break
		}
	}
	if idx < 0 {
		return kernelapi.SudoFrame{}, false
	}
	st.frames = append(st.frames[:idx], st.frames[idx+1:]...)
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
	return out, true
}

func (r *Runtime) clearStackLocked(st *agentState, agentID, reason string) {
	for id, rs := range st.requests {
		if rs.state == "pending" {
			rs.state = "canceled"
		}
		delete(st.requests, id)
		delete(r.reqIdx, id)
	}
	if len(st.frames) > 0 {
		r.appendAuditLocked(AuditEntry{AgentID: agentID, Kind: "clear", Reason: reason})
	}
	st.frames = nil
	st.broadcastLocked()
}

func (r *Runtime) ClearStack(agentID, reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if st := r.agents[agentID]; st != nil {
		r.clearStackLocked(st, agentID, reason)
	}
}

// CancelProvider 取消某插件 provider 的全部在途请求（插件禁用/卸载/重载时调用）。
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

// UnregisterPluginRequires 移除某插件注册的全部 require 触发项。
func (r *Runtime) UnregisterPluginRequires(plugin string) {
	if r == nil || plugin == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	prefix := plugin + "."
	for k := range r.items {
		if strings.HasPrefix(k, prefix) {
			delete(r.items, k)
		}
	}
}

func (r *Runtime) ReleaseAgent(agentID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.agents[agentID]
	if st == nil {
		return
	}
	for id := range st.requests {
		delete(r.reqIdx, id)
	}
	delete(r.agents, agentID)
	delete(r.observe, agentID)
}

func (r *Runtime) RecordObserve(agentID, plugin, item, tool, reason string, args map[string]interface{}) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.observe[agentID]++
	r.appendAuditLocked(AuditEntry{AgentID: agentID, Plugin: plugin, Item: item, Tool: tool, Reason: reason, Kind: "observe"})
	r.mu.Unlock()
	log.Printf("[sudo] observe agent=%s item=%s tool=%s reason=%q", agentID, itemKey(plugin, item), tool, reason)
}

func (r *Runtime) Status(agentID string) map[string]interface{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.agents[agentID]
	out := map[string]interface{}{
		"mode":            string(r.modeLocked(agentID)),
		"max_fail_rounds": r.MaxFailRounds(),
	}
	if st == nil {
		out["stack_len"] = 0
		out["stack"] = []map[string]interface{}{}
		out["pending_requests"] = 0
		out["observe_hits"] = r.observe[agentID]
		return out
	}
	frames := make([]map[string]interface{}, 0, len(st.frames))
	for _, fs := range st.frames {
		frames = append(frames, map[string]interface{}{
			"id":          fs.frame.ID,
			"item":        itemKey(fs.frame.Plugin, fs.frame.Item),
			"tool":        fs.frame.Tool,
			"reason":      fs.frame.Reason,
			"state":       string(fs.state),
			"fail_rounds": fs.failRounds,
		})
	}
	pending := 0
	for _, rs := range st.requests {
		if rs.state == "pending" {
			pending++
		}
	}
	out["stack_len"] = len(st.frames)
	out["stack"] = frames
	out["pending_requests"] = pending
	out["observe_hits"] = r.observe[agentID]
	return out
}

// AuditEntries 返回最近审计条目快照（诊断/状态面）。
func (r *Runtime) AuditEntries() []AuditEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]AuditEntry, len(r.audits))
	copy(out, r.audits)
	return out
}

// RequireItems 返回已注册触发项列表（诊断用）。
func (r *Runtime) RequireItems() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.items))
	for k := range r.items {
		out = append(out, k)
	}
	return out
}
