package api

// toolexec.go —— **工具执行链的公共契约**（叶子包，零内部依赖）。
//
// # 为什么这些类型必须住在这里
//
// 依赖图上有三方要用同一份契约：
//
//	内核执行设施（kernelmod/device）   —— 执行者
//	基座（internal/agent/agent）      —— 转发者，且实现「实例句柄」
//	各类型（main/resident/rt/worker）   —— 结果消费者
//
// 如果它们住在 `internal/agent/agent`，device 就必须 import 基座主包
// ⇒ device 依赖 agent 类型 ⇒「agent 拉 FacDevice，device 不推」在物理上
// 做不到（取设施后断言类型时要 import 基座包）。
//
// 所以契约下沉到本包。它的依赖只有 stdlib + 公开 SDK（pubsdk）：
//
//	go list -deps ./internal/agent/api  →  无任何 Host 仓 internal/**
//
// 公开 SDK 本身零 Host 仓依赖（只 stdlib + 它的 meta），所以不成环；
// 而 `internal/sdk` 的 `Stage`/`ToolResult`/`ToolDef` 全是 pubsdk 的**别名**，
// 因此这里写 pubsdk 的写法与写在 internal/sdk 里**是同一批类型**，不产生
// "两套阶段枚举"的平行抽象。

import (
	"context"

	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// ToolCall 是一次工具调用（模型侧的 tool_call 结构，本包 provider.go 声明）。

// BatchResult 是单条工具的执行结果（与入参**同序**返回）。
//
// ★ 与 `internal/agent/agent.BatchResult` 是同一个类型（那边是别名）。
type BatchResult struct {
	CallID string
	Name   string
	Text   string
	Raw    interface{}
	Denied bool

	// Tool 是这条结果对应工具的**完整声明**。
	//
	// ## 为什么结果必须带声明（用户裁定 2026-11-19）
	//
	// 流向：类型 agentloop 过滤出**自己定义的工具**自己执行，其余丢给基座
	// → 基座 call 内核 → 内核执行 → **把结果 + 声明返给 agentloop**，
	// agentloop 按结果与声明里的标记处理（NoMemory / ContextPolicy …）。
	//
	// 执行链只负责"哪里取、怎么带回来"，不解释这些标记（解释归类型）。
	Tool pubsdk.ToolDef
}

// AgentHandle 是执行链需要的**实例句柄**（由基座实现）。
//
// # 只有执行链替代不了的才在这里
//
//	身份（AgentID / IsChild）      —— 设施不知道"这次是谁"
//	取消登记                        —— 运行态，属实例
//	工具阶段                        —— StageContext 的身份字段要基座填
//	写前归档                        —— 归档目录是实例的 dataDir
//
// 安全闸 / io / 插件工具表 / 工具声明**全部由 device 从设施自取**，
// 不经这个句柄 —— 那正是"device 不依赖基座能力"的含义。
//
// # 为什么没有 DialTool
//
// # 为什么没有 DialTool（2026-11-27 删除）
//
// 它曾让 device 回调基座执行"基座登记的工具"。但分层路由之后
// （`RunToolBatch`：基座挑走自己那批，剩下整批给 device），
// 进到 device 的**永远不可能是**基座工具 ⇒ 那条回调是死路径。
// 留着它等于保留一条"device 反向依赖基座执行体"的口子。
type AgentHandle interface {
	// AgentID 是本实例标识（安全判定与日志）。
	AgentID() string
	// IsChild 报告是否为子实例（安全主体分类要用）。
	IsChild() bool
	// RegisterToolCancel 登记一个取消函数，返回句柄 id（供停机时逐个取消）。
	RegisterToolCancel(cancel context.CancelFunc) uint64
	// UnregisterToolCancel 注销登记（工具正常结束时）。
	UnregisterToolCancel(id uint64)
	// RunToolStage 跑一个工具阶段，返回 (是否被拦断, 阶段上下文)。
	RunToolStage(stage pubsdk.Stage, tc ToolCall, result *pubsdk.ToolResult) (bool, *pubsdk.StageContext)
	// ArchiveBeforeWrite 在写操作前归档文件（受保护路径的可回滚基线）。
	//
	// ★ 为什么归实例而不是设施：归档目录是**本实例的 dataDir**
	//   （`<data>/agents/<type>/<id>/file_baseline/`），设施不知道它是谁。
	ArchiveBeforeWrite(path string) (bool, error)

	// PluginVisible 报告某插件**对本实例**是否可见（§7.2 执行面的那把尺）。
	//
	// # 为什么执行链必须问它
	//
	// 渲染侧已经把不可见插件的工具剔掉了，但模型可以**直接点名**调一个
	// 它没见过的工具。没有这道判定，`deny_plugins:["cli"]` 的实例就是
	// "看不见、调得了"—— 授权在渲染面生效、在执行面失效。
	//
	// 判定实现在 plghost（`Grant.PluginVisible`），实例侧只转述。
	// ★ 未装配插件面（单测 / 独立工具）⇒ 返回 true（存量 fail-open 契约）。
	PluginVisible(plugin string) bool
}

// ToolExecutor 是**工具执行设施**的契约（内核实现，基座转发）。
//
// ★ 为什么声明在这里而不是基座：基座与 device 都要它，而 device import
//
//	基座会成环。放叶子包后，实现方（device 的 `Executor`）与使用方（基座）
//	都只依赖这一份声明。
type ToolExecutor interface {
	// Execute 执行一批工具调用，返回与入参**同序**的结果。
	//
	// 只有三个参数（2026-11-27 收敛）：`ctx` 取消域、`h` 实例句柄、
	// `calls` 要执行什么。此前的 `BatchOpts` 7 个字段里 4 个是死字段或逃逸。
	Execute(ctx context.Context, h AgentHandle, calls []ToolCall) []BatchResult
}
