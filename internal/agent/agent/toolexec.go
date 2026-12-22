package agent

// toolexec.go —— **工具执行设施**的契约面（内核实现，基座转发）。
//
// ★ 分层：
//
//	类型 agentloop   提交批请求（何时、哪些工具、什么约束）
//	基座             一次转发（不认识工具语义）
//	内核执行设施     路由 → 安全闸 → device 授权 → 并发判定标准 → 返回值清洗
//
// 工具执行链归内核，是因为它需要跨 agent 的通道/设备授权与统一清洗，
// SDK 做不到（§1.2 的判定标准）。

import (
	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
)

// ToolExecutor 是内核工具执行链的入口 —— **直接别名到叶子契约**。
//
// # 为什么是别名而不是自己的声明
//
// 现在契约只在叶子（`internal/agent/api`），基座与 device 各自别名到它。
// 层层别名保证**只有一份定义**，`go build` 直接钉住形状一致。
type ToolExecutor = agentAPI.ToolExecutor

// AgentHandle 是执行链需要的实例句柄 —— 同样别名到叶子契约。
type AgentHandle = agentAPI.AgentHandle
