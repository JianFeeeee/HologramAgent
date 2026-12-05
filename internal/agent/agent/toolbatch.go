package agent

// toolbatch.go —— 工具调用的**分层路由**（用户裁定 2026-11-27）。
//
// # 三层，逐层过滤
//
//	① 类型私有   类型自己的 agentloop 执行（`stablemem_*` / `social_*` /
//	             `coldcontext_*` / `persona_set` …）。它们读类型私有状态，
//	             永远不进这里。
//	② 基座       本文件：`registry` 里 Handle 指向**基座方法**的那批
//	             （`admin_child` 族 / 内核族 `llm_*` / `secret_*` / `output_*` /
//	             `plgreload` / `get_plugin_tools` / `input_channels`）。
//	             它们要读写**本实例**字段 ⇒ 只有基座自己能执行。
//	③ device     剩下的全归 device：插件工具 + io/设备工具。
//	             device 是 tool + ch 的抽象，执行链也在它那儿。
//
// # 为什么是"逐层过滤"而不是"一路下派"
//
// 改造前 device 的执行链里做了 `registry.DispatchTool` —— 那是**基座层**的
// 职责，于是 device 必须回调基座的实例方法（`DialTool`）。回调一出现，
// device 就反向依赖 agent，而"谁执行了什么"又变成一处说不清的地方。
//
// 现在每层只碰自己的：基座把能执行的挑走，**剩下的**才交给 device。
// device 不需要认识基座工具，也就不需要回调。

import (
	"context"
	"fmt"

	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	"github.com/JianFeeeee/HologramAgent/internal/agent/registry"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
)

// RunToolBatch 执行一批**非类型私有**的工具调用，返回与入参同序的结果。
//
// # 分层与合并
//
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

	out := make([]BatchResult, len(calls))

	// ── 分层：基座层负责哪些、device 负责哪些 ──
	restToOut := make([]int, 0, len(calls)) // rest 的下标 → out 的下标
	rest := make([]ToolCall, 0, len(calls))
	for i, c := range calls {
		if a.ownsTool(c.Name) {
			// ★ 基座**转交前**的 side 授权（用户裁定：拦截点是基座转交，不是
			//   工具实现自己管自己）。
			//
			//   基座登记的工具带 `Side` 声明（`SideParent` = 只有父侧可调）。
			//   此前这道判定只在渲染面（`computeKernelTools`）做过，执行面
			//   照跑 ⇒ 子能点名调 `admin_child` 建孙（真内核 e2e 抓到）。
			//
			//   放在这里而不是 `ExecuteAdminChild` 里：基座握着实例身份
			//   （`IsChildAgent`），转交点才是唯一的**结构**收口；放进工具
			//   实现就是"被约束者自己判"。
			if denied, text := a.toolSideDenied(c.Name, c.Arguments); denied {
				out[i] = BatchResult{CallID: c.ID, Name: c.Name, Denied: true, Text: text}
				continue
			}
			out[i] = a.runOwnTool(ctx, c)
			continue
		}
		restToOut = append(restToOut, i)
		rest = append(rest, c)
	}
	if len(rest) == 0 {
		return out
	}

	// ── device 层：剩下的整批交给**本实例的面** ──
	//
	// ★ 入口是 `DeviceFace.Execute`，不是独立的"执行设施"（2026-11-30 去名）。
	//
	// 为什么要经面而不是拿一个全局执行链：
	//
	//	面是按 agentID 算定的（插件表 / 通道归属 / 内核族工具都在它那儿）
	//	执行链要判"这个插件在本实例可见吗" ⇒ 必须在实例语境里跑
	//
	// 拿全局执行链的后果是"渲染面裁了、执行面没裁"（本轮实测的缺陷形态），
	// 而且那个设施名会让人以为存在两条并立的执行路径。
	face := a.DeviceFaceOf()
	if face == nil {
		// 无面 = 装配缺陷（MountSurface 里会挂）或独立使用（无内核）。
		// 两种都响亮失败：**不静默返回空结果**（那会让调用方以为工具跑了）。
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
//
// 判定标准是 `registry` 里这条工具有没有 Handle —— 有就是有人登记了执行体。
// 类型私有工具不在这张表里（它们由类型自己执行，不进 RunToolBatch）。
func (a *Agent) ownsTool(name string) bool {
	t, ok := registry.LookupTool(name)
	return ok && t.Handle != nil
}

// runOwnTool 执行一条基座登记的工具（含工具阶段的完整链路）。
//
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

	text, handled := registry.DispatchTool(registry.ToolCtx{Host: a}, agentAPI.ToolCall{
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
//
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
	// ★ 子对 `admin_child` 的**只读动作**仍然合法：列/查自己的下级（恒为空）
	//   是"视图正确"的证据，e2e 正是用它确认执行者是子（`!listchild`）。
	//   真该禁的是**管理动作**（create / destroy / restart）——
	//   那才是"子建孙"那条越权路径。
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
