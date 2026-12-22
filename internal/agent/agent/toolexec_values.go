package agent

// toolexec_values.go —— **基座 ↔ 内核工具执行设施**之间的契约值（§3.2.3）。
//
// ## 为什么与 `ToolExecutor` 同住基座包
//
// 这三个类型只服务一件事：类型把批请求交给基座，基座 call 内核设施，
// 内核执行完把结果（**带工具声明**）返回来。
//
// 所以它们与 `ToolExecutor` 是同一份契约的两面，声明点必须在一起：
//
//	类型 ──▶ 基座（ToolExecutor + 这三个值） ◀── kernelmod/device

import agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"

// OverflowKind 是超页处置的**触发形态**。
//
// ★ 为什么它归基座：它是 `Hooks.OverflowHandler` 的入参之一，而那个钩子
//
//	是基座与类型之间的契约（「overflow 是预定义钩子，各类型注册自己的行为」）。
type OverflowKind int

const (
	// OverflowLocal 是常规入口（发请求前的水位判定 / 上游报错）。
	OverflowLocal OverflowKind = iota
	// OverflowResume 是任务恢复后的重新装配入口。
	OverflowResume
	// OverflowAir 是**类型自己投给自己的空中断**被调度时的入口。
	//
	// 与上面两者同一格钩子：主 agent 超页时投一条无正文自输入，
	// 该任务被调度时回到这里 —— 于是"抢占"与"裁剪"仍是同一条策略的两步，
	// 而不是基座替它发中断。
	OverflowAir
)

// OverflowRequest 是一次超页处置请求（钩子的入参）。
type OverflowRequest struct {
	// Kind 说明这是哪个时机触发的。
	Kind OverflowKind
	// Query 是相关性基准。**由类型推导、类型决定是否采信**。
	Query string
	// Force 表示上游已**明确**报过 context_full（判定已被外部短路）。
	Force bool
}

// ToolCall 是一次工具调用（与 agent/api 的模型同源）。
type ToolCall = agentAPI.ToolCall

// 现在执行链的入参只有 `(ctx, 实例句柄, calls)`。

// BatchResult 是单条工具的执行结果 —— 别名到叶子契约（只有一份定义）。
//
// 它带**工具声明**（`Tool sdk.ToolDef`）的理由见 `internal/agent/api/toolexec.go`
// 的同名字段注释：类型侧要按声明里的标记做后处理，而声明只在注册处存在。
type BatchResult = agentAPI.BatchResult
