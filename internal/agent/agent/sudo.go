package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// sudo.go —— 基座的 sudo 执行链接入：每 agent 栈、触发检测、provider 请求与自动重跑。

func (a *Agent) mountSudoFromKernel() {
	if a == nil {
		return
	}
	ks := kstate.Get()
	if ks == nil {
		return
	}
	impl, ok := ks.Require(kernelapi.FacSudo)
	if !ok || impl == nil {
		return
	}
	svc, _ := impl.(kernelapi.SudoService)
	if svc == nil {
		return
	}
	a.sudoMu.Lock()
	a.sudo = svc
	a.sudoMu.Unlock()
}

func (a *Agent) sudoService() kernelapi.SudoService {
	if a == nil {
		return nil
	}
	a.sudoMu.RLock()
	svc := a.sudo
	a.sudoMu.RUnlock()
	if svc != nil {
		return svc
	}
	if ks := kstate.Get(); ks != nil {
		if impl, ok := ks.Require(kernelapi.FacSudo); ok && impl != nil {
			if s, _ := impl.(kernelapi.SudoService); s != nil {
				a.sudoMu.Lock()
				a.sudo = s
				a.sudoMu.Unlock()
				return s
			}
		}
	}
	return nil
}

// SudoMode 返回本实例当前 sudo 模式（未装配 sudo 模块时为 full）。
func (a *Agent) SudoMode() kernelapi.SudoMode {
	if svc := a.sudoService(); svc != nil && a != nil {
		return svc.Mode(string(a.id))
	}
	return kernelapi.SudoModeFull
}

// ClearSudoStack 丢弃本实例整个 sudo 栈（LLM 源错误等终止路径）。
func (a *Agent) ClearSudoStack() {
	if a == nil {
		return
	}
	if svc := a.sudoService(); svc != nil {
		svc.ClearStack(string(a.id), "cleared")
	}
}

// BeginSudoBatch 由类型在开始执行一次 LLM 回复里的工具批次前调用，
// 以便同一原始批次内多个工具调用都能触发并按压栈顺序记录 sudo_require。
func (a *Agent) BeginSudoBatch() {
	if a == nil {
		return
	}
	a.sudoBatchMu.Lock()
	a.sudoBatchOpen = true
	a.sudoBatchHadStack = a.SudoStackActive()
	a.sudoBatchMu.Unlock()
}

func (a *Agent) sudoBatchAllowsNormal() bool {
	if a == nil {
		return false
	}
	a.sudoBatchMu.Lock()
	defer a.sudoBatchMu.Unlock()
	return a.sudoBatchOpen && !a.sudoBatchHadStack
}

// BeginSudoDeferred 标记并行批次进入首次执行阶段：此阶段只执行原工具，
// 不压 sudo 栈；执行完成后由 ApplyDeferredSudo 按调用顺序处理 require。
func (a *Agent) BeginSudoDeferred() {
	if a == nil {
		return
	}
	a.sudoBatchMu.Lock()
	a.sudoDeferral = true
	a.sudoBatchMu.Unlock()
}

func (a *Agent) EndSudoDeferred() {
	if a == nil {
		return
	}
	a.sudoBatchMu.Lock()
	a.sudoDeferral = false
	a.sudoBatchMu.Unlock()
}

func (a *Agent) sudoDeferredActive() bool {
	if a == nil {
		return false
	}
	a.sudoBatchMu.Lock()
	defer a.sudoBatchMu.Unlock()
	return a.sudoDeferral
}

// ApplyDeferredSudo 在首次执行阶段结束后，按调用顺序处理一条工具结果里的
// sudo_require 标记（压栈/观察记录/未启用放行）。返回更新后的结果与是否命中 require。
func (a *Agent) ApplyDeferredSudo(ctx context.Context, call agentAPI.ToolCall, text string, raw interface{}, denied bool) (string, interface{}, bool, bool) {
	if a == nil {
		return text, raw, denied, false
	}
	svc := a.sudoService()
	if svc == nil {
		return text, raw, denied, false
	}
	plugin, item, reason, ok := sudoRequireMarker(raw)
	if !ok {
		return text, raw, denied, false
	}
	mode := svc.Mode(string(a.id))
	res := agentAPI.BatchResult{CallID: call.ID, Name: call.Name, Text: text, Raw: raw, Denied: denied}
	res = a.handleSudoRequireResult(ctx, call, res, plugin, item, reason, mode, svc)
	return res.Text, res.Raw, res.Denied, true
}

// SudoStackActive 报告本实例当前是否有挂起的 sudo 栈帧。
func (a *Agent) SudoStackActive() bool {
	if a == nil {
		return false
	}
	svc := a.sudoService()
	return svc != nil && svc.StackLen(string(a.id)) > 0
}

func (a *Agent) sudoProviderOf(tool string) (providerID, plugin string, ok bool) {
	td := a.pluginToolDef(tool)
	if td == nil || td.SudoProvider == "" {
		return "", "", false
	}
	return td.SudoProvider, a.pluginOwnerOf(tool), true
}

// IsSudoProviderTool 报告某工具是否为已注册的 sudo 授权请求途径工具。
func (a *Agent) IsSudoProviderTool(name string) bool {
	_, _, ok := a.sudoProviderOf(name)
	return ok
}

// SudoProviderToolDefs 返回本实例当前可见的全部 sudo 授权请求途径工具声明。
func (a *Agent) SudoProviderToolDefs() []interface{} {
	if a == nil {
		return nil
	}
	var tools []interface{}
	for _, td := range a.pluginToolDefs() {
		if td.SudoProvider == "" {
			continue
		}
		tools = append(tools, llmToolSchema(td.Name, td.Description, cleanParamsOf(td.Parameters)))
	}
	return tools
}

func (a *Agent) sudoProviderToolNames() []string {
	if a == nil {
		return nil
	}
	var names []string
	for _, td := range a.pluginToolDefs() {
		if td.SudoProvider != "" {
			names = append(names, td.Name)
		}
	}
	return names
}

func cloneArgsMap(args map[string]interface{}) map[string]interface{} {
	if args == nil {
		return map[string]interface{}{}
	}
	out := make(map[string]interface{}, len(args)+1)
	for k, v := range args {
		out[k] = v
	}
	return out
}

func withArg(args map[string]interface{}, key string, val interface{}) map[string]interface{} {
	out := cloneArgsMap(args)
	out[key] = val
	return out
}

func sudoGrantJSON(plugin, item string) string {
	b, _ := json.Marshal(map[string]string{"plugin": plugin, "item": item})
	return string(b)
}

func sudoRequireMarker(raw interface{}) (plugin, item, reason string, ok bool) {
	m, isMap := raw.(map[string]interface{})
	if !isMap {
		if s, isStr := raw.(string); isStr && strings.HasPrefix(strings.TrimSpace(s), "{") {
			_ = json.Unmarshal([]byte(s), &m)
		}
	}
	if m == nil {
		return "", "", "", false
	}
	marker, ok := m[pubsdk.SudoRequireMarkerKey]
	if !ok {
		return "", "", "", false
	}
	switch v := marker.(type) {
	case map[string]interface{}:
		plugin, _ = v["plugin"].(string)
		item, _ = v["item"].(string)
		reason, _ = v["reason"].(string)
	default:
		b, _ := json.Marshal(v)
		var mm map[string]interface{}
		if json.Unmarshal(b, &mm) == nil {
			plugin, _ = mm["plugin"].(string)
			item, _ = mm["item"].(string)
			reason, _ = mm["reason"].(string)
		}
	}
	if strings.TrimSpace(plugin) == "" || strings.TrimSpace(item) == "" {
		return "", "", "", false
	}
	return plugin, item, reason, true
}

func sudoRequireText(frame kernelapi.SudoFrame, providers []string) string {
	list := "（当前没有可用授权途径工具）"
	if len(providers) > 0 {
		list = strings.Join(providers, ", ")
	}
	reason := strings.TrimSpace(frame.Reason)
	if reason != "" {
		reason = " reason=" + reason
	}
	return fmt.Sprintf("sudo_require: item=%s.%s target=%s%s\n请选择授权请求途径工具发起请求：%s",
		frame.Plugin, frame.Item, frame.Target, reason, list)
}

func (a *Agent) handleSudoRequireResult(ctx context.Context, call agentAPI.ToolCall, res agentAPI.BatchResult,
	plugin, item, reason string, mode kernelapi.SudoMode, svc kernelapi.SudoService) agentAPI.BatchResult {
	if !svc.HasRequire(plugin, item) {
		msg := fmt.Sprintf("工具 %s 返回了未注册的 sudo_require 项 %s.%s：本次调用未执行", call.Name, plugin, item)
		res.Text = msg
		res.Raw = msg
		res.Denied = true
		return res
	}
	switch mode {
	case kernelapi.SudoModeObserve:
		if !svc.ItemEnabled(plugin, item) {
			return a.rerunWithGrant(ctx, call, res, plugin, item, false, mode, svc)
		}
		svc.RecordObserve(string(a.id), plugin, item, call.Name, reason, call.Arguments)
		return a.rerunWithGrant(ctx, call, res, plugin, item, false, mode, svc)
	case kernelapi.SudoModeAuth:
		if !svc.ItemEnabled(plugin, item) {
			return a.rerunWithGrant(ctx, call, res, plugin, item, false, mode, svc)
		}
		frame := kernelapi.SudoFrame{
			Plugin:       plugin,
			Item:         item,
			Target:       plugin + "." + item,
			CallID:       call.ID,
			Tool:         call.Name,
			Reason:       reason,
			Arguments:    cloneArgsMap(call.Arguments),
			RawArguments: call.RawArguments,
			Timeout:      svc.TimeoutFor(plugin, item),
		}
		pushed, err := svc.PushFrame(string(a.id), frame)
		if err != nil {
			msg := fmt.Sprintf("sudo_require 压栈失败：%v", err)
			res.Text = msg
			res.Raw = msg
			res.Denied = true
			return res
		}
		msg := sudoRequireText(pushed, a.sudoProviderToolNames())
		res.Text = msg
		res.Raw = msg
		res.Denied = false
		return res
	default:
		// full 模式理论上已注入通配授权旁路；兜底重跑放行。
		return a.rerunWithGrant(ctx, call, res, plugin, item, false, mode, svc)
	}
}

func (a *Agent) rerunWithGrant(ctx context.Context, call agentAPI.ToolCall, base agentAPI.BatchResult,
	plugin, item string, allowNested bool, mode kernelapi.SudoMode, svc kernelapi.SudoService) agentAPI.BatchResult {
	out := a.runCallsRaw(ctx, []agentAPI.ToolCall{call}, sudoGrantJSON(plugin, item))
	if len(out) == 0 {
		return base
	}
	r := out[0]
	if p2, i2, r2, ok := sudoRequireMarker(r.Raw); ok {
		if allowNested {
			return a.handleSudoRequireResult(ctx, call, r, p2, i2, r2, mode, svc)
		}
		msg := fmt.Sprintf("sudo_require 在已授权重跑后再次触发（item=%s.%s）：拒绝循环执行", p2, i2)
		r.Text = msg
		r.Raw = msg
		r.Denied = true
	}
	return r
}

func (a *Agent) executeApprovedFrame(ctx context.Context, call agentAPI.ToolCall, frame kernelapi.SudoFrame, mode kernelapi.SudoMode, svc kernelapi.SudoService) agentAPI.BatchResult {
	out := a.runCallsRaw(ctx, []agentAPI.ToolCall{call}, sudoGrantJSON(frame.Plugin, frame.Item))
	if len(out) == 0 {
		msg := fmt.Sprintf("sudo 授权后原调用 %s 未能执行（执行链不可用）", frame.Tool)
		return agentAPI.BatchResult{CallID: call.ID, Name: call.Name, Text: msg, Raw: msg, Denied: true}
	}
	r := out[0]
	if p2, i2, r2, ok := sudoRequireMarker(r.Raw); ok {
		return a.handleSudoRequireResult(ctx, call, r, p2, i2, r2, mode, svc)
	}
	return r
}

type sudoProviderCall struct {
	idx            int
	toolName       string
	providerID     string
	providerPlugin string
	requests       []pubsdk.SudoRequest
	startResult    agentAPI.BatchResult
	toolDef        pubsdk.ToolDef
	failed         bool
}

func (pc *sudoProviderCall) hasRequest(id string) bool {
	if pc == nil || id == "" {
		return false
	}
	for _, r := range pc.requests {
		if r.ID == id {
			return true
		}
	}
	return false
}

// runSudoStackBatch 处理 sudo 栈活跃时的一批工具调用：只允许 provider 请求工具，
// 发起请求（可多途径并发，幂等复用）、等待验证/超时、批量通过后自动重跑原调用。
func (a *Agent) runSudoStackBatch(ctx context.Context, calls []agentAPI.ToolCall, svc kernelapi.SudoService) []agentAPI.BatchResult {
	results := make([]agentAPI.BatchResult, len(calls))
	providers := a.sudoProviderToolNames()
	guide := "sudo 授权栈活跃中：只能调用授权请求途径工具：" + strings.Join(providers, ", ")
	if len(providers) == 0 {
		guide = "sudo 授权栈活跃中，但当前没有可用的授权请求途径工具"
	}
	frames := svc.PendingFrames(string(a.id))
	if len(frames) == 0 {
		msg := "没有待授权的 sudo 请求（可能已被处理）；请稍后重试原操作"
		for i, c := range calls {
			results[i] = agentAPI.BatchResult{CallID: c.ID, Name: c.Name, Text: msg, Raw: msg, Denied: true}
		}
		return results
	}

	var pcs []*sudoProviderCall
	for i, c := range calls {
		results[i] = agentAPI.BatchResult{CallID: c.ID, Name: c.Name}
		providerID, providerPlugin, ok := a.sudoProviderOf(c.Name)
		if !ok {
			results[i].Text = guide
			results[i].Raw = guide
			results[i].Denied = true
			continue
		}
		results[i].Tool = a.toolDefOf(c.Name)
		reqs, created, err := svc.EnsureRequests(string(a.id), providerPlugin, providerID, c.Name, frames)
		if err != nil {
			msg := fmt.Sprintf("sudo 授权请求创建失败：%v", err)
			results[i].Text = msg
			results[i].Raw = msg
			results[i].Denied = true
			continue
		}
		pc := &sudoProviderCall{
			idx:            i,
			toolName:       c.Name,
			providerID:     providerID,
			providerPlugin: providerPlugin,
			requests:       reqs,
			toolDef:        results[i].Tool,
		}
		if created {
			rb, _ := json.Marshal(reqs)
			args := withArg(c.Arguments, pubsdk.SudoRequestArgKey, string(rb))
			cc := c
			cc.Arguments = args
			startRes := a.runCallsRaw(ctx, []agentAPI.ToolCall{cc}, "")[0]
			if startRes.Denied {
				var ids []string
				for _, r := range reqs {
					ids = append(ids, r.ID)
				}
				svc.CancelRequests(string(a.id), ids)
				pc.failed = true
				pc.startResult = startRes
				results[i] = startRes
				continue
			}
			pc.startResult = startRes
		}
		pcs = append(pcs, pc)
	}

	var active []*sudoProviderCall
	for _, pc := range pcs {
		if !pc.failed {
			active = append(active, pc)
		}
	}
	if len(active) == 0 {
		return results
	}

	frameIDs := make([]string, 0, len(frames))
	timeout := time.Duration(0)
	for _, f := range frames {
		frameIDs = append(frameIDs, f.ID)
		if f.Timeout > 0 && (timeout == 0 || f.Timeout < timeout) {
			timeout = f.Timeout
		}
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	waitRes := svc.WaitFrames(string(a.id), frameIDs, timeout)

	mode := svc.Mode(string(a.id))
	rerunByFrame := map[string]agentAPI.BatchResult{}
	approvedIDs := map[string]bool{}
	var pendingIDs []string
	anyApproved := false
	anyHandled := false
	for _, fr := range waitRes.Results {
		if fr.State == kernelapi.SudoFrameHandled {
			anyHandled = true
			continue
		}
		if fr.State == kernelapi.SudoFrameApproved {
			owned := false
			for _, pc := range active {
				if pc.hasRequest(fr.RequestID) {
					owned = true
					break
				}
			}
			if !owned {
				anyHandled = true
				continue
			}
			frame, ok := svc.PopFrame(string(a.id), fr.Frame.ID)
			if !ok {
				anyHandled = true
				continue
			}
			approvedIDs[frame.ID] = true
			anyApproved = true
			orig := agentAPI.ToolCall{
				ID:           frame.CallID,
				Name:         frame.Tool,
				Arguments:    cloneArgsMap(frame.Arguments),
				RawArguments: frame.RawArguments,
			}
			if orig.ID == "" {
				orig.ID = frame.ID
			}
			rerunByFrame[frame.ID] = a.executeApprovedFrame(ctx, orig, frame, mode, svc)
		} else {
			pendingIDs = append(pendingIDs, fr.Frame.ID)
		}
	}

	namesJoined := strings.Join(providers, ", ")
	timeoutText := fmt.Sprintf("sudo 授权超时（%s），请重新选择授权请求途径工具：%s", timeout, namesJoined)
	denyText := "sudo 授权未通过或途径不可用，请重新选择授权请求途径工具：" + namesJoined
	if !waitRes.TimedOut {
		for _, fr := range waitRes.Results {
			if r := strings.TrimSpace(fr.Reason); r != "" && fr.State != kernelapi.SudoFrameApproved {
				denyText = "sudo 授权未通过（" + r + "），请重新选择授权请求途径工具：" + namesJoined
				break
			}
		}
	}
	for _, pc := range active {
		var wins []string
		for _, fr := range waitRes.Results {
			if fr.State != kernelapi.SudoFrameApproved || !approvedIDs[fr.Frame.ID] {
				continue
			}
			if pc.hasRequest(fr.RequestID) {
				rr := rerunByFrame[fr.Frame.ID]
				wins = append(wins, rr.Text)
			}
		}
		var text string
		switch {
		case len(wins) > 0:
			text = strings.Join(wins, "\n")
			if len(pendingIDs) > 0 {
				text += "\n仍有未完成的 sudo 授权请求，请重新选择授权请求途径工具：" + namesJoined
			}
		case anyApproved || anyHandled:
			text = "该 sudo 授权请求已由其他授权途径通过（幂等忽略）"
			if len(pendingIDs) > 0 {
				text += "\n仍有未完成的 sudo 授权请求，请重新选择授权请求途径工具：" + namesJoined
			}
		case waitRes.TimedOut:
			text = timeoutText
		default:
			text = denyText
		}
		results[pc.idx] = agentAPI.BatchResult{
			CallID: calls[pc.idx].ID,
			Name:   pc.toolName,
			Text:   text,
			Raw:    text,
			Denied: false,
			Tool:   pc.toolDef,
		}
	}
	return results
}

// toolDefForSudoProvider returns the provider ID for a tool if it is a sudo route.
func toolDefForSudoProvider(td *agentIO.ToolDef) string {
	if td == nil {
		return ""
	}
	return td.SudoProvider
}
