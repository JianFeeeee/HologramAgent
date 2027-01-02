package agent

// toolbatch.go —— 工具调用的**分层路由**。
// # 三层，逐层过滤
//	① 类型私有   类型自己的 agentloop 执行（`stablemem_*` / `social_*` /
//	             `coldcontext_*` / `persona_set` …）。它们读类型私有状态，
//	             永远不进这里。
//	② 基座       本文件：`registry` 里 Handle 指向**基座方法**的那批
//	             （`admin_child` 族 / 内核族 `llm_*` / `secret_*` / `output_*` /
//	             `plgreload` / `get_plugin_tools` / `input_channels`）。
//	             它们要读写**本实例**字段 ⇒ 只有基座自己能执行。
//	③ device     剩下的全归 device：插件工具 + io/设备工具。
//	             device 是 tool + ch 的抽象，执行链也在它那儿。
// # 为什么是"逐层过滤"而不是"一路下派"
// 现在每层只碰自己的：基座把能执行的挑走，**剩下的**才交给 device。
// device 不需要认识基座工具，也就不需要回调。

import (
	"context"
	"fmt"

	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	"github.com/JianFeeeee/HologramAgent/internal/agent/registry"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// RunToolBatch 执行一批**非类型私有**的工具调用，返回与入参同序的结果。
// # 分层与合并
// 两层各自只碰自己负责的工具，然后**一起合并**回原位：
//
//	基座层挑走的  → 就地执行，结果放进 out[i]
//	其余的整批    → 交给 device 执行链，结果按 ID 回填 out[i]
//
// ★ 为什么按 ID 回填而不是按下标：device 的并发执行会打乱时间顺序，
//
//	而"同序返回"是调用方的契约（类型的 agentloop 按 idx 对结果）。
func (a *Agent) RunToolBatch(ctx context.Context, calls []ToolCall) []BatchResult {
	if a == nil || len(calls) == 0 {
		return nil
	}
	if ctx == nil {
		ctx = a.ctx
	}
	svc := a.sudoService()
	if svc != nil && a.SudoStackActive() {
		_, _, isProvider := a.sudoProviderOf(calls[0].Name)
		if isProvider || !a.sudoBatchAllowsNormal() {
			return a.runSudoStackBatch(ctx, calls, svc)
		}
	}
	grant := (*pubsdk.SudoGrant)(nil)
	if svc != nil && svc.Mode(string(a.id)) == kernelapi.SudoModeFull {
		grant = &pubsdk.SudoGrant{Plugin: "*", Item: "*"}
	}
	out := a.runCallsRaw(ctx, calls, grant)
	if svc == nil {
		return out
	}
	for i := range out {
		plugin, item, reason, ok := sudoRequireMarker(out[i].Raw)
		if !ok {
			continue
		}
		mode := svc.Mode(string(a.id))
		out[i] = a.handleSudoRequireResult(ctx, calls[i], out[i], plugin, item, reason, mode, svc)
	}
	return out
}

// runCallsRaw 执行一批非类型私有工具调用（分层：基座层 + 设备面），不做 sudo 后处理。
// grant 非 nil 时把内核签发的 *pubsdk.SudoGrant（Go 类型，模型 JSON 无法构造）
// 放进每条调用的参数副本。
func (a *Agent) runCallsRaw(ctx context.Context, calls []ToolCall, grant *pubsdk.SudoGrant) []BatchResult {
	if a == nil || len(calls) == 0 {
		return nil
	}
	out := make([]BatchResult, len(calls))
	restToOut := make([]int, 0, len(calls))
	rest := make([]ToolCall, 0, len(calls))
	for i, c := range calls {
		call := c
		if a.ownsTool(c.Name) {
			if denied, text := a.toolSideDenied(call.Name, call.Arguments); denied {
				out[i] = BatchResult{CallID: call.ID, Name: call.Name, Denied: true, Text: text}
				continue
			}
			out[i] = a.runOwnTool(ctx, call)
			continue
		}
		if _, _, isProv := a.sudoProviderOf(c.Name); isProv {
			// 只认内核构造的 *pubsdk.SudoRequestBatch（Go 类型）；模型 JSON
			// 不可能构造它，也不能用字符串伪造待验证请求。
			if b, ok := call.Arguments[pubsdk.SudoRequestArgKey].(*pubsdk.SudoRequestBatch); !ok || b == nil || len(b.Requests) == 0 {
				msg := fmt.Sprintf("工具 %s 是 sudo 授权请求途径工具，但当前没有内核下发的待授权请求（sudo 栈未激活）", c.Name)
				out[i] = BatchResult{CallID: call.ID, Name: call.Name, Text: msg, Raw: msg, Denied: true}
				continue
			}
		}
		if _, _, isAskProv := a.askProviderOf(c.Name); isAskProv {
			// ask 回答途径工具只由内核内部调用；只认内核构造的 *pubsdk.AskRequestBatch。
			if b, ok := call.Arguments[pubsdk.AskRequestArgKey].(*pubsdk.AskRequestBatch); !ok || b == nil || len(b.Requests) == 0 {
				msg := fmt.Sprintf("工具 %s 是 ask 回答途径工具，但当前没有内核下发的待回答提问", c.Name)
				out[i] = BatchResult{CallID: call.ID, Name: call.Name, Text: msg, Raw: msg, Denied: true}
				continue
			}
		}
		if grant != nil {
			call.Arguments = withArg(c.Arguments, pubsdk.SudoGrantArgKey, grant)
		}
		restToOut = append(restToOut, i)
		rest = append(rest, call)
	}
	if len(rest) == 0 {
		return out
	}
	face := a.DeviceFaceOf()
	if face == nil {
		for _, i := range restToOut {
			out[i] = BatchResult{
				CallID: calls[i].ID, Name: calls[i].Name, Denied: true,
				Text: "本实例没有设备面（DeviceFace），工具执行链不可用：本次调用未执行。" +
					"装配点必须走 MountSurface（它负责挂面）；独立工具请显式提供的面。",
			}
		}
		return out
	}
	res := face.Execute(ctx, a, rest)
	for k, idx := range restToOut {
		if k < len(res) {
			out[idx] = res[k]
		}
	}
	return out
}

// ownsTool 报告某工具是否由**基座层**执行。
// 判定标准是 `registry` 里这条工具有没有 Handle —— 有就是有人登记了执行体。
// 类型私有工具不在这张表里（它们由类型自己执行，不进 RunToolBatch）。
func (a *Agent) ownsTool(name string) bool {
	t, ok := registry.LookupTool(name)
	return ok && t.Handle != nil
}

// runOwnTool 执行一条基座登记的工具（含工具阶段的完整链路）。
// 与 device 执行链的阶段顺序一致（on_toolcall → before → 执行 → after），
// 这样插件在不同层看到的工具调用行为是同一个语义。
func (a *Agent) runOwnTool(ctx context.Context, c ToolCall) BatchResult {
	res := BatchResult{CallID: c.ID, Name: c.Name, Tool: a.toolDefOf(c.Name)}

	denied, sctx := a.RunToolStage(sdk.StageOnToolcall, c, nil)
	if denied {
		res.Text = stageDeniedText(sctx, c.Name)
		res.Denied = true
		return res
	}
	if sctx != nil && len(sctx.ToolCalls) > 0 {
		c.Arguments = sctx.ToolCalls[0].Arguments
	}

	denied, bctx := a.RunToolStage(sdk.StageBeforeToolcall, c, nil)
	if denied {
		res.Text = stageDeniedText(bctx, c.Name)
		res.Denied = true
		return res
	}
	if bctx != nil && len(bctx.ToolCalls) > 0 {
		c.Arguments = bctx.ToolCalls[0].Arguments
	}

	text, handled := registry.DispatchTool(registry.ToolCtx{Host: a, Ctx: ctx}, agentAPI.ToolCall{
		ID: c.ID, Name: c.Name, Arguments: c.Arguments,
	})
	if !handled {
		// ownsTool 说归本层、DispatchTool 却说不认识：登记表在两处之间变过
		// （插件热卸载）。响亮报错，不静默当成"工具不存在"。
		res.Text = "工具 " + c.Name + " 的登记项在本次调用中被撤销（插件已卸载？）：本次调用未执行"
		res.Denied = true
		return res
	}
	res.Text = text
	res.Raw = text

	pres := sdk.ToolResult{CallID: c.ID, Name: c.Name, Success: true, Result: text}
	if denied, actx := a.RunToolStage(sdk.StageAfterToolcall, c, &pres); denied {
		res.Text = stageDeniedText(actx, c.Name)
		return res
	} else if actx != nil && len(actx.ToolResults) > 0 {
		if s, ok := actx.ToolResults[0].Result.(string); ok && s != "" {
			res.Text = s
			res.Raw = s
		}
	}
	return res
}

// toolDefOf 取工具声明的完整副本（标记随结果返回给类型的 agentloop）。
func (a *Agent) toolDefOf(name string) sdk.ToolDef {
	if a == nil {
		return sdk.ToolDef{}
	}
	// ① 插件工具：经面（不可见的工具不返回声明 —— 那等于确认它存在）。
	if d := a.pluginToolDef(name); d != nil {
		return sdk.ToolDef{
			Name: d.Name, Description: d.Description, Parameters: d.Parameters,
			ParallelSafe: d.ParallelSafe, Plugin: a.pluginOwnerOf(name),
		}
	}
	if t, ok := registry.LookupTool(name); ok {
		return sdk.ToolDef{
			Name: t.Name, Description: t.Description, Plugin: t.Owner,
		}
	}
	return sdk.ToolDef{}
}

// stageDeniedText 取阶段拦断时的正文。
func stageDeniedText(ctx *sdk.StageContext, tool string) string {
	if ctx == nil {
		return "工具 " + tool + " 被阶段钩子拦下"
	}
	ctx.RLock()
	defer ctx.RUnlock()
	if ctx.Response != nil && *ctx.Response != "" {
		return *ctx.Response
	}
	if len(ctx.Errors) > 0 {
		return "工具 " + tool + " 被阶段钩子拦下：" + ctx.Errors[0]
	}
	return "工具 " + tool + " 被阶段钩子拦下"
}

// toolSideDenied 判"这条基座工具能不能给本实例调用"（按 Side 声明）。
// 返回 (true, 理由) ⇒ 拒绝。Side 未声明 / SideAny ⇒ 放行。
func (a *Agent) toolSideDenied(name string, args map[string]interface{}) (bool, string) {
	t, ok := registry.LookupTool(name)
	if !ok || t.Side == registry.SideAny {
		return false, ""
	}
	side := registry.SideParent
	if a.IsChildAgent() {
		side = registry.SideChild
	}
	if t.Side == side {
		return false, ""
	}
	if a.IsChildAgent() && t.Side == registry.SideParent && name == "admin_child" {
		if act, _ := args["action"].(string); act == registry.ActionList || act == registry.ActionInspect {
			return false, ""
		}
	}
	where := "父"
	if side == registry.SideChild {
		where = "子"
	}
	return true, fmt.Sprintf("工具 %s 不在本实例（%s侧）的可见范围内：它是另一侧的内核工具，不执行。", name, where)
}
