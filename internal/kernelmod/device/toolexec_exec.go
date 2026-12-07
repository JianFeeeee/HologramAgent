package device

// toolexec_exec.go —— 工具执行设施的**实现载体**。
//
// # 它持有设施，不持有宿主
//
// 改造前它是个空结构，靠调用方每次传 `BatchOpts.Host`（就是个 `any`，
// 实际装的是 `*Agent`），再回调 15 个方法 —— 那是**反向依赖**：
// 内核设施向基座索取自己的能力。
//
// 现在：需要的设施在装配期注入，执行时只收「我是谁」（agentID）。
//
//	security   → 工具授权 / 路径 / 网络 / 产出物审查
//	stageHost  → 工具阶段（on_toolcall / before / after）
//	toolReg    → 插件工具表（含 ParallelSafe 声明）
//	（设备工具不在这里注入：由调用方传实例视图，见 Execute 的 view 参数）
//	tracker    → 写前归档
//
// # per-agent 状态仍然没有
//
// Executor 服务全部实例：任何 per-agent 字段都会让"主 agent 的设置泄漏给子"
// （本仓在安全档位上踩过这个形态）。取消登记按 agentID 分桶，见 cancel.go。

import (
	"context"

	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
)

// Executor 是工具执行设施（持有内核设施，按 agentID 区分消费者）。
type Executor struct {
	deps *ExecDeps
}

// ExecDeps 是执行链需要的内核设施（装配期注入）。
//
// ★ 没有 IO：设备工具走**调用方传入的实例视图**（`Execute` 的 view 参数），
// 执行链不持有全局设备表 —— 那正是"渲染面裁了、执行面没裁"的来源。
type ExecDeps struct {
	Security SecurityAccess
	Tools    ToolAccess
}

// AgentHandle 是**实例句柄**——直接别名到叶子契约，不另立一份。
//
// ★ 为什么别名到 `internal/agent/api`：两个同形接口会让 `*Agent` 实现
//
//	其中一个、不实现另一个，装配期表现为"值类型不匹配"的难查错误。
//	而 `internal/agent/agent`（基座）不能被 device 依赖 —— 那是倒挂，
//	由 `architecture/test/（无自动守护，靠 review）` 钉住。
type AgentHandle = agentAPI.AgentHandle

// ExecScope 是**实例作用域**：执行一条工具时需要的实例事实。
//
// ★ 为什么不塞进 ExecDeps：ExecDeps 是进程级设施（装配期注入一次），
//
//	Stages 却是**每实例一份**的过滤视图（按 agentID 裁插件表），Gate 也按
//	agentID 判输出授权。混进 ExecDeps 就是"执行面裁了、渲染面没裁"那类形态。
//
// ★ IO 用 *IOView 而不是全局表：视图已注 OutputAllowed 闸门闭包，
//
//	"看得见"与"调得到"是同一判定的两次使用。
//
// ★ agentID / isChild 为什么也在这里：device 跑 before/after_output 阶段时
//
//	要往 StageContext 填身份（插件据此分辨"这一步是谁执行的"）。
//	基座的 RunStage 会 stamp，但 device 不能回调基座（那是倒挂）⇒ 身份由
//	VirtualDevice(agentID, isChild, …) 派生时一并带下来。
type ExecScope struct {
	IO      *agentIO.IOView        // 已注闸门闭包的实例视图
	Stages  *VirtualStageHost      // 已按实例插件表过滤
	Gate    kernelapi.SecurityGate // 仅用于 Store() 密钥回填（授权判定不靠它）
	AgentID string
	IsChild bool

	// OutputAllowedFn 是**输出授权判定的唯一入口**（由 DeviceView 注入，
	// 查 device 自己的授权表）。device/<id> 形态也走它。
	OutputAllowedFn func(channel string) bool

	// ToolVisibleFn 是**工具授权判定的唯一入口**（查 device 的六档 + 类型固有禁用）。
	// 执行链在路由前判它 —— 模型点名调一个渲染面看不到的工具必须被拒。
	ToolVisibleFn func(name string) bool
}

// gateStore 取密钥库（未装配闸门 ⇒ nil，与"安全未启用 ⇒ 恒放行"同口径）。
func (s ExecScope) gateStore() kernelapi.SecretStore {
	if s.Gate == nil {
		return nil
	}
	return s.Gate.Store()
}

// Execute 执行一批工具调用，返回与入参**同序**的结果。
//
// scope 是**调用方实例的作用域**（由 `DeviceView.Execute` 传自己的 v.io/v.stages/v.gate）。
//
// ★ 为什么 scope 由调用方给、而不是执行链自己派生：
//
//	面即边界。执行链是**进程级**设施，它不知道该实例的授权事实该怎么裁；
//	自派生一份视图的后果实测过 —— `VirtualIO(agentID, !isChild, nil)` 少了
//	`SetAllowedFunc`，视图退回"空副本 = 完整授权"，于是"未授权"与"未限制"
//	同形，门禁静默失效（子实例点名调 devicedetect 照样执行成功）。
//	传进来的视图已经过 device 的闸门接线，能执行什么与看得见什么是同一件事。
//
// scope 为 nil（无内核的判定标准/独立工具）⇒ 不做设备工具裁剪，与改造前一致。
func (x *Executor) Execute(ctx context.Context, h AgentHandle,
	scope ExecScope, calls []agentAPI.ToolCall) []agentAPI.BatchResult {
	if x == nil || x.deps == nil {
		return failAll(calls, "工具执行设施未注入依赖（装配错误）：本次调用未执行")
	}
	if h == nil {
		return failAll(calls, "工具执行缺少实例句柄（装配错误）：本次调用未执行")
	}
	return runBatch(ctx, x.deps, h, scope, calls)
}

// failAll 给每条调用一个**响亮**的失败结果（不静默返回空）。
func failAll(calls []agentAPI.ToolCall, msg string) []agentAPI.BatchResult {
	out := make([]agentAPI.BatchResult, len(calls))
	for i, c := range calls {
		out[i] = agentAPI.BatchResult{CallID: c.ID, Name: c.Name, Text: msg, Denied: true}
	}
	return out
}

// NewExecutor 构造执行器（**装配与判定标准共用**）。
//
// 三个参数就是执行链需要的全部设施 —— 没有"宿主"，因为它不再是执行链的
// 依赖（见本文件头的说明）。生产装配由 `Module.Init` 从 kstate 取这三个；
// 判定标准自己当装配侧时直接传受控实现。
func NewExecutor(gate kernelapi.SecurityGate, tools *kit.ToolRegistry) *Executor {
	d := &ExecDeps{}
	if gate != nil {
		d.Security = securityAccess{gate}
	}
	if tools != nil {
		d.Tools = toolAccess{tools}
	}
	return &Executor{deps: d}
}
