package agent

// stagekernel.go —— **阶段执行原语**（基座侧）。
//
// ★ 为什么在基座：阶段执行是"发事件 + 转给插件面"，两条都是内核设施
//   （EventBus 与 StageHost 挂在 kstate 上）。基座不需要认识任何类型：
//   谁的阶段处理器注册在 StageHost 里，就由 StageHost 调它。
//
// ★ 为什么不是方法：它不读 agent 的私有字段（通道从 StageContext 取），
//   做成包级函数，任何类型都能用、基座也不持有 stageHost 句柄。

import (
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	"log"
	"runtime/debug"

	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
)

// RunStage 执行一个阶段（返回阶段是否产生了响应）。
//
// ## 分层调度（用户裁定 2026-11-19）
//
// SDK 的 7 个 stage 分属 4 个层（见 stagehooks.go 的 stageLayers）：
//
//	LayerInput    on_input                    整条输入一次
//	LayerLLM      pre_action / post_action    一轮一次
//	LayerTool     before/after_toolcall       **内核驱动**，每个工具一次
//	                                          （不在 agentloop 里跑，见 StageLayerOf）
//	LayerOutput   before/after_output         整条输出一次
//
// 层决定"基座一次跑几个 ctx"；**层内**按 Order 依次跑（后跑的看到前面的结果）。
//
// ## 执行顺序（基座只按层驱动，不解释业务）
//
//	① 本类型的**阶段钩子**（按 Order 依次）
//	② 插件面的阶段处理器（`stageHost`，外部能力）
//	③ 发 `EventStage` 进度事件（订阅方是 cli / webui）
//
// 类型在先：类型持有上下文哲学（裁剪/记忆/渲染），它决定了插件看到的现场；
// 插件是观察者与外部能力，不该反向决定类型的上下文。
//
// ★ 任何 stage 都被**拦下**（ctx.Response 非空）⇒ 不再进插件、不再往下走。
func (a *Agent) RunStage(stage sdk.Stage, ctx *sdk.StageContext) bool {
	if a == nil || ctx == nil {
		return false
	}
	// ★ 分层调度：先判**这个 stage 属于哪一层**，再决定能不能由 agentloop 发起
	//   （2026-11-26 补齐 —— 此前只判了"是不是工具层"，"4 层"是注释里的
	//   承诺而实现里没有落点：未登记的 stage 会被静默当成 agentloop 阶段跑掉）。
	layer, known := a.stageLayerOf(stage)
	if !known {
		// 未登记的 stage ⇒ 不是 SDK 定义的 7 个之一。响亮记下并拒绝：
		// 静默放行会让"写错 stage 名"表现为"钩子永远不被调用"，
		// 而两边都不报错。
		a.Logf("stage %q is not a declared stage (SDK has 7); refusing to run it", stage)
		return false
	}
	if layer == LayerTool {
		// ★ 工具类阶段由**内核工具执行链**驱动，不由 agentloop 发起。
		//
		//   agentloop 提交批请求（`RunToolBatch`），内核在每个工具前后各驱动
		//   一次 before/after_toolcall —— 那样工具阶段与授权闸、设备授权、
		//   结果清洗在同一条链上，不会出现"agentloop 也驱一遍"的双重触发。
		a.Logf("stage %q is kernel-driven (tool layer); agentloop must not run it", stage)
		return false
	}
	ctx.Phase = stage
	a.stampStageIdentity(ctx)

	// ① 类型钩子（快照出锁后依次执行）。
	runStageHooks(a.stageHooksFor(stage), ctx)
	if ctx.Response != nil {
		// 类型拦下了这个阶段（例如 must-not-proceed），插件不再介入。
		return true
	}

	// ② 插件面（外部能力）。
	a.runPluginStages(stage, ctx)

	// ③ 进度事件。
	return ctx.Response != nil
}

// runPluginStages 把阶段转给**本实例的虚拟阶段管道**（外部能力）。
//
// ★ 两条调用路径共用它：`RunStage`（类型驱动）与 `RunKernelDrivenStage`
//
//	（内核工具链驱动）。插件面不该因为有两条入口就各写一份 —— 那会让
//	"插件在工具阶段收不到事件"只在其中一条路上发生。
//
// # 为什么必须走面（2026-11-30）
//
// device 向下持有三样东西，并按 agentID 派生虚拟视图：
//
//	plugins  → VirtualPlugins(agentID, writable)  → virtualHost
//	stages   → VirtualStageHost(agentID, allowed) → 按插件表裁的阶段
//	io/tools → VirtualDevice(agentID, …)          → DeviceView
//
// 而基座此前直接调 `a.stageHost.RunStage`（**全量**）—— `VirtualStageHost`
// 零调用方。后果与插件工具那条旁路完全同型：
//
//	禁了 cli ⇒ 它的工具看不见了（渲染面裁了）
//	         ⇒ 但它的 on_input / before_toolcall 钩子**照样跑**（阶段面没裁）
//
// 现在：有面走面（`DeviceView.RunStage` → `VirtualStageHost.RunStageFiltered`，
// 过滤发生在 real 的同一把锁内）；无面（独立使用 / 裁剪版内核）才退回全量。
func (a *Agent) runPluginStages(stage sdk.Stage, ctx *sdk.StageContext) {
	// ★ panic 隔离覆盖两条路径：插件 handler 崩了不该带走本实例的循环。
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[agent] stage %q plugin panic: %v\n%s", stage, r, debug.Stack())
		}
	}()

	if df := a.DeviceFaceOf(); df != nil {
		df.RunStage(stage, ctx)
		return
	}
	// 兜底：无面 = 独立使用（单测 / 独立工具 / 裁剪版内核）。
	// 这是**明确定义的状态**，不是降级（与 pluginToolDefs 的同一条兜底同义）。
	//
	// ★ 兜底也**不问父**：经 `StageHostOf()` 直接取内核设施。
	//   基座不再持有 stageHost 字段 —— 那个字段是"父子传全量句柄"的载体，
	//   而它一旦存在就必然有人从旁路用它（本轮实测三次）。
	if host := StageHostOf(); host != nil {
		host.RunStage(stage, ctx)
	}
}

// RunKernelDrivenStage 是**内核工具执行链**驱动工具阶段的入口。
//
// ## 为什么需要独立入口（而不是让 RunStage 放行）
//
// `RunStage` 是**类型/agentloop 发起**的入口：工具阶段在那里必须被拒绝
// （agentloop 不该自己跑工具阶段，否则与内核执行链双重触发）。
//
// 而工具阶段的真实触发点在内核链里 —— 内核在真正执行每个工具的前后，
// 手里握着"正在执行的是哪个工具、参数是什么、结果是什么"，那一刻把事实
// 推给注册方（类型钩子 + 插件面）。这条路径只能由**内核**调，所以是独立
// 入口：调用者身份不同，语义就不同。
//
// 返回阶段是否被拦下（`ctx.Response` 非空）。
func (a *Agent) RunKernelDrivenStage(stage sdk.Stage, ctx *sdk.StageContext) bool {
	if a == nil || ctx == nil {
		return false
	}
	// ★ 与 `RunStage` 同一套分层判断，方向相反：这里只接受 **LayerTool**。
	//
	// 用层（而不是 `DriverOfStage`）作判定标准的理由：层是**声明**，driver 是
	// 从层推出来的派生结论。判层不会出现"两者不一致时信谁"的问题；
	// 而未登记的 stage 会在这里被明确拒绝，而不是被当作"非 tool 层"放过去。
	layer, known := a.stageLayerOf(stage)
	if !known {
		a.Logf("stage %q is not a declared stage (SDK has 7); kernel-driven entry refuses it", stage)
		return false
	}
	if layer != LayerTool {
		// 只有工具层阶段由内核链驱动。其余阶段由调用方经 `RunStage` 发起 ——
		// 走错入口是装配/接线错误，响亮记下而不是静默跑。
		a.Logf("stage %q is layer %q (not tool); RunKernelDrivenStage must only be used for the tool layer", stage, layer)
		return false
	}
	ctx.Phase = stage
	a.stampStageIdentity(ctx)
	runStageHooks(a.stageHooksFor(stage), ctx)
	if ctx.Response != nil {
		return true
	}
	a.runPluginStages(stage, ctx)
	return ctx.Response != nil
}

// stampStageIdentity 把**本次阶段属于哪个 agent**写进 ctx。
//
// ★ 为什么由基座填，而不是让调用点/类型各自填（用户裁定 2026-11-27）：
//
//	同一个内核里**多个 agent 并发跑**（主 agent、驻留子、rt 子、工作式子）。
//	插件收到一次阶段调用时，靠 ctx 里现有的字段（LLMText / ToolCalls /
//	Response）分不出"这是哪个 agent 的现场" —— 而那个现场是该 agent 私有的。
//
// 具体后果：cli / webui 只能把**所有 agent 的文本与 toolcall 混成一条流**，
// 无从分开显示；排查时也无法回答"这个工具是主 agent 调的还是驻留子调的"。
//
// 这与 `child.LogIdentity` 是同一类问题（把身份收进基座，别让各处自己拼），
// 只是日志落在类型侧、而 stage 是所有类型共用的入口。
//
// 只在**两个入口**里调（`RunStage` / `RunKernelDrivenStage`）：即使调用方
// 自己建了 ctx、或类型往 Extra 里塞了同名的键，真实身份都会以这里为准。
func (a *Agent) stampStageIdentity(ctx *sdk.StageContext) {
	if a == nil || ctx == nil {
		return
	}
	ctx.AgentID = string(a.id)
	ctx.AgentType = a.TypeName()
	ctx.IsChild = a.IsChildAgent()
}

// ToolRegistryOf 取内核的**插件工具登记簿**（装配期用；未装配 ⇒ nil）。
func ToolRegistryOf() *kit.ToolRegistry {
	if ks := kstate.Get(); ks != nil {
		if impl, ok := ks.Require(kernelapi.FacToolReg); ok {
			if tr, _ := impl.(*kit.ToolRegistry); tr != nil {
				return tr
			}
		}
	}
	return nil
}

// StageHostOf 取内核的**阶段管道**（装配期用；未装配 ⇒ nil）。
func StageHostOf() *kit.StageHostType {
	if ks := kstate.Get(); ks != nil {
		if impl, ok := ks.Require(kernelapi.FacStageHost); ok {
			if host, _ := impl.(*kit.StageHostType); host != nil {
				return host
			}
		}
	}
	return nil
}

// ★ `ToolRegistry()` / `MountToolRegistry()` / `a.toolReg` 已删（2026-11-30）。
//
// 它们是"父子之间传全量工具表"的那条路：子握着父的全量表 ⇒ 任何一处
// 顺手用它，实例授权就静默失效（本轮实测三次：工具表 / 阶段 / 并发判定）。
//
// 现在基座只有一个来源 —— **虚拟设备面**（`DeviceFace.PluginTools()` 等）。
// 无面时的兜底是 `ToolRegistryOf()`（直接问内核设施，**不经父**）。

// ToolDefCleanerOf 取某工具声明的**结果清洗器**（全量表；无 ⇒ nil）。
//
// ★ 它与"能不能用"无关：本函数只回答"注册时声明了什么养护逻辑"。
//
//	可见性由执行链在执行前判 —— 能走到"处理结果"这一步，说明已经被允许。
//
// 为什么需要这个导出：子实例不再持有工具表句柄（父子之间不传全量句柄），
// 但它们的**结果清洗**仍要问注册事实。走内核设施取是唯一不引入旁路的方式。
func ToolDefCleanerOf(name string) func(string) string {
	if name == "" {
		return nil
	}
	tr := ToolRegistryOf()
	if tr == nil {
		return nil
	}
	return tr.ToolDefCleaner(name)
}
