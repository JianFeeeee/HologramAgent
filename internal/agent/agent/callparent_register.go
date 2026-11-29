package agent

// callparent_register.go —— `callparent` 系列工具**在基座登记**（子 → 父上行）。
//
// # 契约（与 admin_child 同时定的，docs §5「父子交互：只有两条协议」）
//
//	父 → 子   admin_child(type, action, meta, arg)      ← childadmin_register.go
//	子 → 父   CallParent(level, kind, text, meta)       ← 本文件
//
// 两条都**由基座呈现**，不由任何类型注册 —— 用户裁定：
//
//	「admin 系列和 callparent 系列都是基座主动追加到对应 agent 的工具表，
//	  同时基座提供接口。而不是硬编码 —— 硬编码会导致 agent 类型间耦合。」
//
// # 为什么拆成多个语义化工具，而不是一个 `callparent`
//
// `CallParent(level, kind, …)` 的 level/kind 是**内核语义**（决定父侧怎么分流、
// 用什么优先级注入）。让模型填这两个字段有两个问题：
//
//	① 模型要为"内核内部的分类"做决定，而它没有任何依据（它不知道 L1/L3
//	   在父那边意味着什么）
//	② 填错不会报错 —— 一条本该 L3 打断的提问写成 L1 就沉在队列里，
//	   子以为问了、父根本没被唤起（本仓最怕的"失败伪装成成功"）
//
// 所以每个工具**固定** level+kind，模型只写正文。这与 `output_send__*` 同一
// 形态：通道能力由内核定，模型只说发什么。
//
// # 哪些**不**注册成工具（刻意）
//
//	contextfull  上下文撞窗 —— 由**内核**在撞窗时自动上报（resident 的
//	             handleChildContextFull / rt 的 rtRunOnce）。它是上下文处理的
//	             一环，不是模型可决定的动作：模型既不知道还剩多少窗口，
//	             也不该能"假装撞窗"去诱发父的回收。
//	handover     回收时的上下文交接 —— 由**内核**在 CloseRTChild 时发。
//	             子说"把我交出去"没有意义（它已经要被停了）。
//
// 这两条留在内核自发路径里（`CallParent` 的三个内部调用点不动）。

import (
	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	"github.com/JianFeeeee/HologramAgent/internal/agent/registry"
)

func init() {
	registerCallParentTools()
}

// callParentTool 是一条上行工具的登记项（名字 + 固定的 level/kind + 说明）。
type callParentTool struct {
	name string
	desc string
	// level 与 kind 是**固定**的（不经模型）：见文件头「为什么拆成多个」。
	level CallLevel
	kind  CallKind
}

func registerCallParentTools() {
	for _, t := range callParentTools() {
		level, kind := t.level, t.kind
		if err := registry.RegisterTool(registry.Tool{
			Name:        t.name,
			Description: t.desc,
			// ★ SideChild：只有子 agent 看得到。
			//
			//   父没有上级，给它一个"向父上报"的工具会让模型困惑
			//   （它可能试着调它、然后拿到"你没有上级"）。这与
			//   `admin_child` 的 SideParent 是对称的：两侧各有一套，
			//   互不可见。
			Side:  registry.SideChild,
			Owner: "", // 空 ⇒ "core"
			Properties: map[string]interface{}{
				"text": map[string]interface{}{
					"type":        "string",
					"description": "给父 agent 看的正文（人类可读，直接进它的上下文）",
				},
			},
			Required: []string{"text"},
			Handle: func(c registry.ToolCtx, tc agentAPI.ToolCall) string {
				a, _ := c.Host.(*Agent)
				if a == nil {
					return t.name + ": 执行宿主不是 agent（装配错误）"
				}
				text, _ := tc.Arguments["text"].(string)
				return a.ExecuteCallParent(level, kind, text)
			},
		}); err != nil {
			// 装配期失败是计划错误（两个包声称同一工具）：panic 是刻意的
			// （与 kernelFamilyTools 同一处理）。
			panic("agent/callparent: " + err.Error())
		}
	}
}

// callParentTools 返回**全部上行工具**的唯一清单。
//
// ★ 只列模型可决定的两种。`contextfull` / `handover` 不在其中 —— 见文件头。
func callParentTools() []callParentTool {
	return []callParentTool{
		{
			name: "askparent",
			desc: "向你的父 agent 提问并**要求它答复**（L3 交互级：它会尽快看到）。" +
				"用于：需要它的决定才能继续（用哪个源、要不要删、这条规则怎么理解）；" +
				"或你发现了必须它处理的情况。正文写清楚你要它回答什么 —— " +
				"它看到的是你写的字，不是你的上下文。",
			// L3：子等父答复 ⇒ 父必须尽快看到，否则子卡在那里、而父在忙别的。
			level: CallLevelInteractive,
			kind:  CallKindAsk,
		},
		{
			name: "reportparent",
			desc: "向你的父 agent 汇报进展或结果（L1 后台级：不打断它正在做的事，" +
				"它排空队列时才看到）。用于：长任务的阶段进展、你已经做完的事、" +
				"你发现的但不紧急的情况。**不需要它回应**时用它；需要回应用 askparent。",
			// L1：纯通知 ⇒ 不该打断父正在跑的轮次。
			level: CallLevelBackground,
			kind:  CallKindNotify,
		},
	}
}
