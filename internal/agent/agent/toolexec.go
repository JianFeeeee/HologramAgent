package agent

// toolexec.go —— **工具执行设施**的契约面（内核实现，基座转发）。
//
// ★ 分层（用户裁定）：
//
//	类型 agentloop   提交批请求（何时、哪些工具、什么约束）
//	基座             一次转发（不认识工具语义）
//	内核执行设施     路由 → 安全闸 → device 授权 → 并发判据 → 返回值清洗
//
// 工具执行链归内核，是因为它需要跨 agent 的通道/设备授权与统一清洗，
// SDK 做不到（§1.2 的判据）。

import (
	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
)

// ToolExecutor 是内核工具执行链的入口 —— **直接别名到叶子契约**。
//
// # 为什么是别名而不是自己的声明（2026-11-29 收敛）
//
// 改造前这里声明了一份 `ToolExecutor` + `AgentHandleFace`，而
// `internal/agent/api` 里也有一份同形的 `ToolExecutor` + `AgentHandle`。
// 两个同形接口的后果：
//
//	① `*Agent` 实现了其中一个、不实现另一个 ⇒ 装配期报"值类型不匹配"
//	② device 只能断言成基座的接口 ⇒ `FacToolExec` 有名字没契约
//
// 现在契约只在叶子（`internal/agent/api`），基座与 device 各自别名到它。
// 层层别名保证**只有一份定义**，`go build` 直接钉住形状一致。
type ToolExecutor = agentAPI.ToolExecutor

// AgentHandle 是执行链需要的实例句柄 —— 同样别名到叶子契约。
type AgentHandle = agentAPI.AgentHandle

// ToolExecOf 向内核取**工具执行设施**（未装配 ⇒ nil）。
// ToolExecOf 向内核取**工具执行设施**（未装配 ⇒ nil）。
//
// 与 `ToolRegistryOf` / `StageHostOf` 同一形态：基座按**具名设施**取内核组件。
//
// ★ 为什么必须是"取"而不是"装配点塞"（2026-11-26 压测实测）：
//
//	装配点只给根实例调了一次 `SetToolExec`，而子实例由实例管理器造、
//	没有那一次调用 ⇒ 子 agent 的工具执行设施恒 nil ⇒ 一调工具就报
//	「工具执行设施未装配」。压测现场：三个驻留子被派活后 9 次工具调用
//	全部未执行，而主 agent 一切正常。
//
//	设施在内核里是**一份**（无状态纯逻辑，实例句柄随调用传入），
//	所以"每个实例按名取"与"只有一个实例"不矛盾。
func ToolExecOf() ToolExecutor {
	ks := kstate.Get()
	if ks == nil {
		return nil
	}
	if impl, ok := ks.Require(kernelapi.FacToolExec); ok {
		if te, _ := impl.(ToolExecutor); te != nil {
			return te
		}
	}
	return nil
}
