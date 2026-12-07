package device

// virtual.go —— **按实例裁剪的虚拟设备管理器**（用户裁定 2026-11-27）。
//
// # device 是什么
//
// device = **tool + ch 的抽象**：
//
//	IOManager.devices     → 出站设备表（tool 面）
//	IOManager.channelReg  → 入站通道表（ch 面）
//	plghost               → 插件注册的一切（工具 / stage / 段 / skill / API）
//
// 所以 device 是这三者的**统一管理者**，也是它们的**执行者**（工具执行链）。
//
// # 虚拟化语义
//
// 内核真实事实只有一份；每个 agent 实例看到的是**按自己裁剪的视图**：
//
//	真实（唯一）                   视图（每实例一个）
//	├ plghost            →  插件可见性（Grant 表运算）
//	├ IOManager.devices  →  设备可见性（输出授权）
//	└ IOManager.channel  →  通道归属（Owner）
//
// 三条纪律（与 plugin.virtualHost 同构）：
//
//	① real 是唯一事实 —— 视图不复制数据，只持指针
//	② 每条查询转给 real，再按该实例的归属/授权过滤
//	③ 事实层一行不改 —— 视图是另一个对象
//
// # 谁拉
//
// **agent 模块拉，device 不推**。此前 device 依赖 FacAgent 把数据面
// 推给 agent（`host.MountDevice`），而那个数据面全仓零消费 —— 倒挂且无效。
//
//	agent → Require(FacDevice) → VirtualDevice(agentID) → 自己的视图

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	"github.com/JianFeeeee/HologramAgent/internal/agent/registry"
	sdk "github.com/JianFeeeee/hologramagentsdk/sdk"

	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
)

// DeviceView 是一个实例视角的设备管理器（tool + ch + 插件三面合一）。
//
// 它是**同接口对象**：调用方原本怎么用，仍然怎么用，只是每条查询已过滤。
type DeviceView struct {
	// ── 算定表（实例化时算一次，查询走查表）──
	//
	// ★ 为什么算定：每次查询都向下遍历 real 会让"渲染"与"执行"读到
	//   不同时刻的表。算定之后面是**快照**，要新数据必须由通知驱动重建。
	pluginTools     []agentIO.ToolDef
	pluginToolIndex map[string]int
	channels        []agentIO.ChannelInfo
	channelIndex    map[string]int
	inputs          []agentIO.InputChannel

	// ── 真实指针（执行/写操作用，不复制事实）──
	io      *agentIO.IOView
	plugins kernelapi.PluginHost
	stages  *VirtualStageHost
	exe     *Executor
	agentID string
	owner   *Device

	// kernelTools / slotTools 同样是算定表（内核族工具与槽内工具）。
	kernelTools []kernelapi.KernelToolDef
	slotTools   []registry.Tool

	isChild bool

	// sourceTools 是算定期用的真实工具表（只被 re-compute 用，不对外）。
	sourceTools *kit.ToolRegistry
	// gate 是安全闸门（输出授权判定点，见 Device.gate 的注释）。
	gate kernelapi.SecurityGate

	// outputs 是输出授权表（真实指针，不复制 —— 与 io/plugins 同纪律）。
	outputs *outputGrantTable

	// toolGrants 是**工具/插件六档授权表**（与 outputs 并列，2026-12-07）。
	toolGrants *toolGrantTable
}

// VirtualDevice 返回某实例视角的虚拟设备管理器。
//
// 每次调用返回新对象（只几个指针，无快照）⇒ 设备/通道/插件变化**立刻**反映。
// ★ 返回类型是 `kernelapi.DeviceFace`（接口）**不是** `*DeviceView`：
//
//	  Go 的接口方法签名要求返回类型逐字一致 —— 返回具体类型时
//	  `*Device` 结构上**不满足** `VirtualDeviceDeriver`，而装配点拿到它做
//	  窄契约断言就失败。实测症状（真内核）：
//
//		mount device face: agent: 设备面实现不满足 kernelapi.VirtualDeviceDeriver
//
//	  ⇒ 每个实例的设备面恒 nil ⇒ 渲染退回全局表、插件门禁恒放行。
//	  判定标准发现不了它（判定标准自己直接用 `*device.Device`，不经接口断言）。
func (d *Device) VirtualDevice(agentID string, isChild bool) kernelapi.DeviceFace {
	if d == nil {
		return nil
	}
	// 根实例看得见全部通道（它是"未分配通道"的兜底持有者）；
	// 插件视图的写权限只给主 agent（它是唯一调 admin_child 的实例）。
	var iov *agentIO.IOView
	if d.io != nil {
		// ★ 授权表是 device 自己的（outputGrantTable）。视图的 allowedFn
		//   直接查它 —— 不再回调 security（那会让 security 反过来持有
		//   device，形成双向耦合）。根实例未声明=完整授权、子实例未声明=无。
		iov = d.io.VirtualIO(agentID, !isChild)
		if agentID != "" {
			dd := d
			iov.SetAllowedFunc(func(ch string) bool {
				if allowed, known := dd.outputs.allowed(agentID, ch); known {
					return allowed
				}
				return true // 未声明 ⇒ fail-open
			})
		}
	}
	v := &DeviceView{
		io:          iov,
		plugins:     d.virtualPlugins(agentID),
		agentID:     agentID,
		owner:       d,
		isChild:     isChild,
		sourceTools: d.tools,
		gate:        d.gate,
		outputs:     d.outputs,
		toolGrants:  d.toolGrants,
	}
	// 阶段管道视图：按本实例的插件表过滤条目（与工具/通道同一把尺）。
	if pv := v.plugins; pv != nil {
		if gate, ok := pv.(kernelapi.PluginVisibleGate); ok {
			v.stages = d.VirtualStageHost(agentID, gate.Visible)
		} else {
			v.stages = d.VirtualStageHost(agentID, nil)
		}
	} else {
		v.stages = d.VirtualStageHost(agentID, nil)
	}
	v.exe = d.exe

	// 登记"这台内核有这个实例"（通知要定向到它）。
	d.registerSub(agentID)

	// ★ 表在**实例化时**一次算定（确定性要求，见 ARCHITECTURE §3.3）。
	v.computePluginTools()
	v.computeChannels()
	v.computeInputs(isChild)
	return v
}

// ───────────────────────── tool 面 ─────────────────────────

// Tools 返回本实例可见的设备工具（已按输出授权与通道归属过滤）。
func (v *DeviceView) Tools() []agentIO.ToolDef {
	if v == nil || v.io == nil {
		return nil
	}
	return v.io.GetAllTools()
}

// ToolRegistry 返回**算定期用的真实工具表**（内部接口，不暴露给外部）。
//
// ★ 刻意不作为 `DeviceFace` 的方法：那正是 plan-new §三 的"逃逸" ——
//
//	基座拿到全量指针就能绕过面自己渲染。外部只能看 `PluginTools()`。
func (v *DeviceView) ToolRegistry() *kit.ToolRegistry {
	if v == nil {
		return nil
	}
	return v.sourceTools
}

// Execute 执行一批工具调用（走完整内核执行链）。
//
// ★ 参数与返回都是**纯数据类型**（`agentPkg.ToolCall` / `BatchResult`），
//
//	由 `internal/agent/agent` 定义。该包**零 kernelmod 依赖**，所以 device
//	import 它是单向的、不成环；而且只是用它的 struct，不碰实现。
func (v *DeviceView) Execute(ctx context.Context, h agentAPI.AgentHandle, calls []agentAPI.ToolCall) []agentAPI.BatchResult {
	if v == nil || v.exe == nil {
		return nil
	}
	return v.exe.Execute(ctx, h, v.execScope(), calls)
}

// execScope 派生本实例的执行作用域（io + stages + gate + 身份）。
//
// ★ 这是"执行面与渲染面同一把尺"的落点：三样都是本视图自己的字段
//
//	（io 已注闸门闭包、stages 已按实例插件表过滤、gate 是同一道闸）。
func (v *DeviceView) execScope() ExecScope {
	if v == nil {
		return ExecScope{}
	}
	return ExecScope{
		IO:              v.io,
		Stages:          v.stages,
		Gate:            v.gate,
		AgentID:         v.agentID,
		IsChild:         v.isChild,
		OutputAllowedFn: v.OutputAllowed,
		ToolVisibleFn:   v.ToolVisible,
	}
}

// ───────────────────────── ch 面 ─────────────────────────

// Channels 返回本实例可见的出站设备清单。
func (v *DeviceView) Channels() []agentIO.ChannelInfo {
	if v == nil || v.io == nil {
		return nil
	}
	all := v.io.ListChannels()
	if v.agentID == "" || v.outputs == nil {
		return all
	}
	// ★ 按 device 自己的授权表过滤（唯一判定点）。
	//   `IOView.ListChannels` 也会按 allowedFn 筛一次（同一个判定）。
	out := make([]agentIO.ChannelInfo, 0, len(all))
	for _, ch := range all {
		if v.outputGrant(ch.Name) {
			out = append(out, ch)
		}
	}
	return out
}

// InputChannels 返回本实例可见的入站通道清单（按 Owner 过滤）。
func (v *DeviceView) InputChannels() []agentIO.InputChannel {
	if v == nil || v.io == nil {
		return nil
	}
	all := v.io.InputChannels()
	// ★ 填 `Plugin` 归属（2026-12-03）：IOManager 只存通道本身，"谁注册的"
	//   是 plghost 的事实。device 握着虚拟插件管理器对象，**在这里补一次**——
	//   于是上层（基座/类型/状态面）只读字段，不必穿过 device 去够 plghost。
	if v.plugins == nil {
		return all
	}
	for i := range all {
		all[i].Plugin = v.plugins.PluginOfChannel(all[i].Name)
	}
	return all
}

// GetDevice 取本实例可见的设备（未授权 ⇒ nil）。
func (v *DeviceView) GetDevice(name string) agentIO.Device {
	if v == nil || v.io == nil || name == "" {
		return nil
	}
	// ★ 过授权表（唯一判定点）。
	if v.agentID != "" && !v.outputGrant(name) {
		return nil
	}
	return v.io.GetDevice(name)
}

// OutputAllowed 报告本实例能否向该通道输出（查 device 的授权表）。
func (v *DeviceView) OutputAllowed(channel string) bool {
	if v == nil {
		return false
	}
	return v.outputGrant(channel)
}

// outputGrant 是授权判定的**唯一实现**（视图侧）。
//
// 语义（见 outputGrantTable.allowed）：
//
//	已声明+命中      ⇒ true
//	已声明+空集合+根 ⇒ true（兜底持有者）
//	已声明+空集合+子 ⇒ false（没划就是没有）
//	从未声明        ⇒ 退回"完整授权"（fail-open，兼容裸实例/单测）
func (v *DeviceView) outputGrant(channel string) bool {
	if v == nil {
		return false
	}
	if v.outputs != nil {
		if allowed, known := v.outputs.allowed(v.agentID, channel); known {
			return allowed
		}
	}
	// 从未声明（无表 / 该 agent 没登记）⇒ fail-open（存量契约）。
	return true
}

// ───────────────────────── 插件面 ─────────────────────────

// Plugins 返回本实例视角的插件管理器（可见性已按授权裁剪）。
func (v *DeviceView) Plugins() kernelapi.PluginHost {
	if v == nil {
		return nil
	}
	return v.plugins
}

// ───────────────────────── 管理器本体 ─────────────────────────

// Device 是 device 模块产出的**唯一管理者**（真实事实的持有者）。
//
// 它不持有任何 per-agent 状态：视图按 agentID 现算，所以一个实例服务全部 agent
// 而不会让"主 agent 的设置泄漏给子"。
type Device struct {
	io      *agentIO.IOManager
	plugins kernelapi.PluginHost
	tools   *kit.ToolRegistry
	stages  *kit.StageHostType
	exe     *Executor

	// bus 是**代理总线**（变更通知出口）。
	//
	// nil = 未装配（单测 / 裸实例）⇒ 不发事件，这是**明确定义的状态**
	//（与 `DeviceFaceOf() == nil` 同一形态），不是降级。
	bus kernelapi.EventBus

	// subs 是已登记实例（见 notify.go 的 `subs` 注释）。
	//
	// 通知必须**定向**到"需要重算的实例"，而"这台内核有哪些实例"只有这里知道
	//（device 不持有实例对象）。登记发生在 `VirtualDevice` 构造时。
	subs   *subs
	subsMu sync.RWMutex

	// pending 是"等 ready 再恢复通道归属"的登记（见 persist.go）。
	pendingRestoreMu sync.Mutex
	pending          *pendingRestore

	// agentIndex 是 agent 记录表的只读面（判"目标是不是我的子"用）。
	//
	// ★ 为什么需要它：通道划分只能划给自己的子，而"谁是子"的事实只有
	//   记录表有（`AgentRecord.ParentID`）。device 在第 5 层、agent 在第 6 层
	//   ⇒ 由 agent 模块**推注**。
	//
	// nil = 未装配（单测/裁剪版）⇒ 身份门禁退化为"只认本人与幂等重划"。
	agentIndex kernelapi.AgentIndex

	// gate 是安全闸门（输出授权的**唯一判定点**，2026-12-03 搬进 device）。
	//
	// ★ 为什么在这里：`allowed_outputs` 原先有两个判定实现 ——
	//   `security.CheckOutput`（读 AgentFacts）与 `IOView.OutputAllowed`
	//   （比自己的 `allowed` 字段）。两份实现必然漂移，而"哪一份说了算"
	//   讲不清。现在 device 的算定表**问闸门**，闸门是唯一答案。
	//
	// nil = 未装配（单测/裁剪版）⇒ 退化为"完整授权"（与 fail-open 契约一致）。
	gate kernelapi.SecurityGate

	// outputs 是**输出通道授权表**（归 device，2026-12-07 从 agent 记录表搬来）。
	//
	// ★ 为什么在 device：授权回答"这个 agentID 能向哪些通道发"，而"有哪些
	//   通道"本来就是 device 的事实（设备表 + 通道登记表都由它持有）。
	//   放在别处会让判定每次跨模块取两份数据再对齐。
	//   与 inputch 归属表（ChannelRegistry）**同构**。
	outputs *outputGrantTable

	// toolGrants 是**工具/插件六档授权表**（与 outputs 并列，2026-12-07）。
	toolGrants *toolGrantTable

	// restoreDone 标记"落盘归属已恢复完毕"。
	//
	// ★ 在它变 true 之前，`SetOnChange` 钩子**拒绝落盘**（见 mod.go 的注释）：
	//   早写会用"Owner 全空"的当前状态覆盖掉上一进程的正确数据。
	restoreDone atomic.Bool
}

// NewDevice 构造 device 管理者（装配期一次）。
// NewDevice 构造管理者本体（**装配与判定标准共用**）。
//
// ★ `stages` 必须给（2026-11-30 修）：device 向下持有三样东西，并按 agentID
//
//	派生虚拟视图 —— 插件管理器 / **阶段管道** / 设备与工具。
//	漏传 stages 的后果不是编译错，而是 `VirtualStageHost` 恒 nil ⇒
//	`DeviceView.RunStage` **静默空转** ⇒ 所有插件阶段钩子全不触发
//	（实测：`on_input` / `before_toolcall` 一条都不跑，而没有任何报错）。
//
//	这与 `NewExecutor` 漏传 deps 是同一类错误：设施缺了不是"降级"，是
//	"静默什么都不做"—— 所以签名里必须有它，装配点漏传就编译不过。
func NewDevice(io *agentIO.IOManager, plugins kernelapi.PluginHost,
	tools *kit.ToolRegistry, stages *kit.StageHostType, exe *Executor,
	gate kernelapi.SecurityGate) *Device {
	return &Device{
		io: io, plugins: plugins, tools: tools, stages: stages, exe: exe, gate: gate,
		outputs:    newOutputGrantTable(),
		toolGrants: newToolGrantTable(),
	}
}

// Tools 返回**全量**设备工具（管理面/状态用；实例视角请走 VirtualDevice）。
func (d *Device) Tools() []agentIO.ToolDef {
	if d == nil || d.io == nil {
		return nil
	}
	return d.io.GetAllTools()
}

// Executor 返回工具执行设施（基座转发用）。
func (d *Device) Executor() *Executor {
	if d == nil {
		return nil
	}
	return d.exe
}

// ───────────────────────── 算定表（实例化时一次） ─────────────────────────

// AgentID 实现 kernelapi.DeviceFace：本视图所属的实例。
func (v *DeviceView) AgentID() string {
	if v == nil {
		return ""
	}
	return v.agentID
}

// computePluginTools 算定本实例可见的插件工具。
//
// 判定标准：工具归属的插件对本实例**可见**（`pluginAllowed`）。
// 插件级禁用的后果是它注册的一切不生效 —— 工具面是其中一块。
func (v *DeviceView) computePluginTools() {
	if v == nil || v.sourceTools == nil {
		v.pluginTools = nil
		v.pluginToolIndex = map[string]int{}
		return
	}
	all := v.sourceTools.GetToolDefs()
	out := make([]agentIO.ToolDef, 0, len(all))
	idx := make(map[string]int, len(all))
	for _, td := range all {
		if !v.pluginAllowed(v.sourceTools.ToolPlugin(td.Name)) {
			continue
		}
		// 工具级授权：问虚拟 plghost（它按 Grant.ToolVisible 裁）。
		if !v.toolVisible(td.Name) {
			continue
		}
		idx[td.Name] = len(out)
		out = append(out, agentIO.ToolDef{
			Name: td.Name, Description: td.Description,
			Parameters: td.Parameters, ParallelSafe: td.ParallelSafe,
		})
	}
	v.pluginTools = out
	v.pluginToolIndex = idx
}

// computeChannels 算定本实例可见的出站设备（已按输出授权裁）。
func (v *DeviceView) computeChannels() {
	if v == nil {
		return
	}
	// 算定表 = 本实例可见的通道（已按闸门裁，见 Channels）。
	v.channels = v.Channels()
}

// computeInputs 算定本实例可见的入站通道（已按 Owner 裁）。
func (v *DeviceView) computeInputs(isChild bool) {
	if v == nil || v.io == nil {
		return
	}
	// IOView 已按 Owner/seeAll 过滤（根实例看得见未分配通道，子只看自己的）。
	v.inputs = v.io.InputChannels()
}

// Visible 实现 kernelapi.PluginVisibleGate（与 PluginVisible 同一判定）。
func (v *DeviceView) Visible(name string) bool { return v.PluginVisible(name) }

// PluginVisible 报告某插件是否在本实例的授权范围内（唯一判定点）。
//
// ★ 这是 `Plugins()` 删除后（2026-12-03）面的对应方法：面只回答
//
//	"可见吗"，不交出管理器本体。
func (v *DeviceView) PluginVisible(name string) bool {
	if v == nil {
		return true
	}
	if v.plugins == nil {
		return true // 未装配插件视图 ⇒ 不裁（与 fail-open 契约一致）
	}
	gate, ok := v.plugins.(kernelapi.PluginVisibleGate)
	if !ok {
		return true
	}
	return gate.Visible(name)
}

// PluginTools 返回本实例可见的插件工具声明（算定切片，调用方不得修改）。
func (v *DeviceView) PluginTools() []agentIO.ToolDef {
	if v == nil {
		return nil
	}
	return v.pluginTools
}

// ToolDefOf 取某个**本实例可见**的插件工具声明（不可见 / 不存在 ⇒ nil）。
func (v *DeviceView) ToolDefOf(name string) *agentIO.ToolDef {
	if v == nil || name == "" {
		return nil
	}
	i, ok := v.pluginToolIndex[name]
	if !ok || i >= len(v.pluginTools) {
		return nil
	}
	td := v.pluginTools[i]
	return &td
}

// ToolOwnerOf 取某个**本实例可见**工具的归属插件名（不可见 / 无归属 ⇒ 空）。
//
// ★ 先查算定索引（可见性），再问真实表的归属 —— 顺序不能反：
//
//	直接问表会把被禁插件的归属答出来（等于确认它存在）。
//
// ★ 槽内工具（SlotTools）的"归属"是交出它的 **agent id**，不是插件名，
//
//	所以它们同样走这条路径返回空（它们是内核族，不算插件工具）。
func (v *DeviceView) ToolOwnerOf(name string) string {
	if v == nil || name == "" || v.sourceTools == nil {
		return ""
	}
	if _, ok := v.pluginToolIndex[name]; !ok {
		return ""
	}
	return v.sourceTools.ToolPlugin(name)
}

// PluginToolParallelSafe 报告某插件工具能否并发执行（不可见 ⇒ false）。
func (v *DeviceView) PluginToolParallelSafe(name string) (safe, found bool) {
	if v == nil || v.sourceTools == nil {
		return false, false
	}
	if _, ok := v.pluginToolIndex[name]; !ok {
		return false, false
	}
	return v.sourceTools.ConcurrencySafeOf(name)
}

// pluginAllowed 判"某插件对本实例是否可见"。
//
// ★ owner 为空 ⇒ 内核自身注册的，恒可见（它不属于任何插件）。
// ★ 插件视图未装配 ⇒ 恒可见（单测/裸实例的存量行为）。
// ★ 视图存在但不回答"可见吗" ⇒ **保守拒绝**：放行会让插件级禁用失效。
func (v *DeviceView) pluginAllowed(owner string) bool {
	if owner == "" {
		return true
	}
	if v.toolGrants != nil {
		return v.toolGrants.pluginVisible(v.agentID, owner)
	}
	if v.plugins == nil {
		return true
	}
	gate, ok := v.plugins.(kernelapi.PluginVisibleGate)
	if !ok {
		return false
	}
	return gate.Visible(owner)
}

// toolVisible 问**虚拟 plghost** 某工具在本实例的工具级授权表里可见吗。
//
// ★ device 不自己持有工具授权表 —— 它是虚拟 plghost 的下游消费者，
//
//	授权事实唯一在 plghost 的 Grant。无虚拟 plghost / 未实现 ⇒ 不裁（fail-open）。
func (v *DeviceView) toolVisible(name string) bool {
	if v == nil || name == "" || v.toolGrants == nil {
		return true
	}
	return v.toolGrants.toolVisible(v.agentID, name)
}

// ToolVisible 实现 kernelapi.ToolVisibleGate：供基座渲染时问**虚拟 device**
// 某工具在本实例工具级授权范围内吗。
//
// ★ 直接问虚拟 plghost 的 Grant.ToolVisible —— 白/黑名单按**工具名**裁，
//
//	与工具来源（插件/内核族/设备/类型私有）无关，与 security 判定同一套
//	`Grant` 表运算。基座渲染只问本方法，不自持副本。
func (v *DeviceView) ToolVisible(name string) bool {
	if v == nil || name == "" {
		return false
	}
	return v.toolVisible(name)
}

// ───────────────────────── 内核族工具面（算定） ─────────────────────────

// KernelToolDefs 返回本实例可见的**内核族工具**（含 childadmin 三件套）。
//
// 算定依据（都是面已持有的**实例事实**，不新增数据源）：
//
//	① side      父/子 —— 由派生方给（device 不持有层级事实）
//	② 槽工具**不在这里**（它们由 SlotTools 单独交出，判定标准不同）
//
// 返回**算定切片**（调用方不得修改）。
func (v *DeviceView) KernelToolDefs() []kernelapi.KernelToolDef {
	if v == nil {
		return nil
	}
	if v.kernelTools == nil {
		v.computeKernelTools()
	}
	return v.kernelTools
}

// computeKernelTools 算定本实例的内核族工具（一次）。
//
// ★ 只按 **side** 算，不判"能力是否已装配" —— 与
//
//	`AssignChannelWithCapability` 不收 agentCap 同一条纪律：
//	device 不持有 agent 层级的设施事实（没有 llm 句柄、没有变量库）。
//
//	分工：device 按 side 算"有哪些"，基座按设施算"这一条能不能用"。
//
// IsOutputGateTool 实现 kernelapi.DeviceFace：查 device 的算定工具表判输出门。
//
// ★ 输出门有两类：① 动态合成的 output_send__<ch>（通道投影，前缀即判据，
//
//	这是全仓唯一允许的前缀判定，见 registrytooldefs.go 的说明）；② 内核族
//	静态登记的 OutputGate 工具（如 output_list_channels）。两者都由 device
//	一处回答，不再让基座查 registry 表。
func (v *DeviceView) IsOutputGateTool(name string) bool {
	if v == nil || name == "" {
		return false
	}
	if strings.HasPrefix(name, "output_send__") {
		return true
	}
	for _, t := range v.kernelTools {
		if t.Name == name {
			return t.OutputGate
		}
	}
	return false
}

func (v *DeviceView) computeKernelTools() {
	side := registry.SideParent
	if v.isChild {
		side = registry.SideChild
	}
	// admin_child 三件套的 schema 是**每轮现算**的（枚举来自类型注册表）。
	fresh := map[string]registry.ToolDef{}
	if side == registry.SideParent {
		for _, d := range registry.ChildAdminTools() {
			fresh[d.Name] = d
		}
	}
	tools := registry.ToolsFor(side)
	out := make([]kernelapi.KernelToolDef, 0, len(tools))
	for _, t := range tools {
		// 槽工具由 SlotTools 单独交出（判定标准是 owner 可见性，不是 side）。
		if t.Slot {
			continue
		}
		d := kernelapi.KernelToolDef{
			Name: t.Name, Description: t.Description,
			Properties: t.Properties, Required: t.Required,
			OutputGate: t.OutputGate,
		}
		if fd, ok := fresh[t.Name]; ok {
			d.Description, d.Properties, d.Required = fd.Description, fd.Properties, fd.Required
		}
		out = append(out, d)
	}
	v.kernelTools = out
}

// ───────────────────────── 槽内工具面 ─────────────────────────

// RegisterExtSlot 把槽内工具交给内核（**唯一写入口**，在 device）。
//
// 归属（Owner）由调用方给 —— device 不持有"谁是主 agent"的层级事实。
// 同名槽工具**覆盖**：多个主 agent 实例交的是同一能力，"后注册者赢"。
func (d *Device) RegisterExtSlot(ownerAgentID string, tools []registry.Tool) error {
	if d == nil {
		return fmt.Errorf("device: RegisterExtSlot 在未装配的 device 上调用")
	}
	if d.tools == nil {
		return fmt.Errorf("device: 工具表未装配（FacToolReg 缺失）")
	}
	for _, t := range tools {
		if strings.TrimSpace(t.Name) == "" {
			return fmt.Errorf("槽内工具缺名字（owner=%q）", ownerAgentID)
		}
		if t.Handle == nil {
			return fmt.Errorf("槽内工具 %q 缺处理钩子（注册时必须交出逻辑）", t.Name)
		}
		t.Owner = ownerAgentID
		t.Slot = true
		if err := registry.RegisterToolReplace(t); err != nil {
			return fmt.Errorf("注册槽内工具 %q 失败: %w", t.Name, err)
		}
	}
	// 工具表变了 ⇒ 受影响实例换面。
	if len(tools) > 0 {
		d.publishChannelsChanged()
	}
	return nil
}

// RegisterExtSlot 在**视图**上的形态：转给管理者本体。
//
// ★ 注册是**全局写**（改真实工具表），不是"改我这个实例的看法" ——
//
//	所以只能转到 owner。视图上直接写会造出"每实例一张表"的错觉。
func (v *DeviceView) RegisterExtSlot(ownerAgentID string, tools []registry.Tool) error {
	if v == nil || v.owner == nil {
		return fmt.Errorf("device: 视图没有 owner（装配缺陷）")
	}
	return v.owner.RegisterExtSlot(ownerAgentID, tools)
}

// SlotTools 返回**本实例可见的槽内工具**（算定切片）。
//
// ★ **不按 owner 裁**：槽工具的 Owner 是**交出口的 agent id**，不是插件名。
//
//	拿 agent id 去查插件表必然查不到 ⇒ 槽工具全部消失（实测过）。
//	细筛在渲染出口（`FilterToolDefsForRender` 的三档），那才是
//	「创建参数划定暴露范围」的落点。
func (v *DeviceView) SlotTools() []registry.Tool {
	if v == nil {
		return nil
	}
	if v.slotTools == nil {
		v.computeSlotTools()
	}
	return v.slotTools
}

// computeSlotTools 算定本实例可见的槽内工具（一次）。
func (v *DeviceView) computeSlotTools() {
	// ★ 必须按**本实例的 side** 裁（父看 SideAny+SideParent，子看 SideAny+SideChild）。
	//   此前三档全扫 ⇒ 声明 SideChild 的槽工具（"交给子用的能力"）在
	//   注册者自己（父）的工具表里也出现 —— 同一能力两套名字。
	//   真缺陷。
	side := registry.SideParent
	if v.isChild {
		side = registry.SideChild
	}
	all := registry.ToolsFor(side)
	seen := map[string]bool{}
	out := make([]registry.Tool, 0, len(all))
	for _, t := range all {
		if !t.Slot || seen[t.Name] {
			continue
		}
		seen[t.Name] = true
		out = append(out, t)
	}
	v.slotTools = out
}

// ───────────────────────── ch 面：划分（§7.7 补二）─────────────────────────

// Real 返回**底层管理器**（落盘/诊断用；不暴露写通道归属的能力之外的东西）。
//
// ★ 它是窄口：`*agentIO.IOManager` 但**不被外部当成通道管理者用** ——
//
//	划归属只走 `AssignChannel*` / `OrphanChannel`（带实例门禁）。
func (v *DeviceView) Real() *agentIO.IOManager {
	if v == nil || v.io == nil {
		return nil
	}
	return v.io.Real()
}

// channelAssignable 判"本实例能否把通道 name 划给 agentID"。
//
// 两条同时成立（缺一即拒）：
//
//	① 身份：目标是我自己 / 已归我（幂等重划）/ **是我的子**
//	② 通道：该通道在本实例的算定输入表里（没授权看不见就谈不上划）
//
// ★ ①的"我的子"必须问记录表（`owner.ParentOf`），不让调用方声明、
//
//	也不由 device 猜 —— "谁是子"这个事实只有内核唯一来源有。
func (v *DeviceView) channelAssignable(name, agentID string) bool {
	if v == nil || name == "" || agentID == "" {
		return false
	}
	// ② 通道必须在算定表里。
	inTable := false
	for _, ch := range v.inputs {
		if ch.Name == name {
			inTable = true
			break
		}
	}
	if !inTable {
		return false
	}
	// ① 身份。
	if agentID == v.agentID {
		return true
	}
	// 幂等：该通道当前已归目标（重划不改变事实）。
	if ch, ok := v.io.LookupInputChannel(name); ok && ch.Owner == agentID {
		return true
	}
	// 我的子。
	if v.owner != nil {
		if _, ok := v.owner.ParentOf(agentID); ok {
			return true
		}
	}
	return false
}

// AssignChannel 把通道划给某实例，返回悬空期间积压的事件（调用方负责重投）。
//
// 语义与插件启停同构：**入口在 device，状态仍在 ChannelRegistry**。
// 落盘与通知由登记表的 `SetOnChange` 钩子完成，不由调用方做。
func (v *DeviceView) AssignChannel(name, agentID string, capacity int) ([]*agentIO.InputEvent, error) {
	if v == nil || v.io == nil {
		return nil, fmt.Errorf("device: 视图未装配（io 缺失）")
	}
	if agentID == "" {
		return nil, fmt.Errorf("通道 %q 的接收方不能为空", name)
	}
	if !v.channelAssignable(name, agentID) {
		return nil, fmt.Errorf("通道 %q 不能由本实例划给 %q（不在授权范围）", name, agentID)
	}
	reg := v.io.Real().ChannelRegistry()
	drained, err := reg.AssignAndDrainStash(name, agentID, capacity)
	if err != nil {
		return nil, err
	}
	v.computeInputs(v.isChild)
	return drained, nil
}

// AssignChannelWithCapability 与 AssignChannel 相同，但要求通道具备 wantCap，
// 且接收方也要具备 agentCap（能力位由**调用方**给 —— device 不持有 agent 能力面）。
func (v *DeviceView) AssignChannelWithCapability(name, agentID string, capacity int,
	wantCap, agentCap agentIO.OutputCapability) error {
	if v == nil || v.io == nil {
		return fmt.Errorf("device: 视图未装配（io 缺失）")
	}
	if agentID == "" {
		return fmt.Errorf("通道 %q 的接收方不能为空", name)
	}
	if wantCap != 0 && agentCap&wantCap != wantCap {
		return fmt.Errorf("接收方 %q 缺少通道 %q 需要的能力位", agentID, name)
	}
	if !v.channelAssignable(name, agentID) {
		return fmt.Errorf("通道 %q 不能由本实例划给 %q（不在授权范围）", name, agentID)
	}
	reg := v.io.Real().ChannelRegistry()
	if err := reg.AssignWithCapability(name, agentID, capacity, wantCap, agentCap); err != nil {
		return err
	}
	v.computeInputs(v.isChild)
	return nil
}

// OrphanChannel 把通道打成悬空（Owner 清空，输入转 stash 不丢）。
//
// ★ 只能释放**自己持有**的通道：把别人仍在使用的通道打成悬空，
//
//	症状是"对方还在收输入却突然失去归属"（消息时有时无）。
func (v *DeviceView) OrphanChannel(name string) error {
	if v == nil || v.io == nil {
		return fmt.Errorf("device: 视图未装配（io 缺失）")
	}
	ch, ok := v.io.LookupInputChannel(name)
	if !ok {
		return fmt.Errorf("通道 %q 不在本实例可见范围内", name)
	}
	if ch.Owner != "" && ch.Owner != v.agentID {
		return fmt.Errorf("通道 %q 当前由 %q 持有，不能由本实例释放", name, ch.Owner)
	}
	reg := v.io.Real().ChannelRegistry()
	if err := reg.Orphan(name); err != nil {
		return err
	}
	v.computeInputs(v.isChild)
	return nil
}

// ParentOf 在管理者本体上问"某实例的父是谁"（记录表只读面）。
func (d *Device) ParentOf(agentID string) (string, bool) {
	if d == nil || d.agentIndex == nil || agentID == "" {
		return "", false
	}
	pid, ok := d.agentIndex.ParentOf(agentID)
	if !ok || pid == "" {
		return "", false
	}
	return pid, true
}

// SetAgentIndex 由 agent 模块**推注**记录表只读面（第 6 层 → 第 5 层）。
func (d *Device) SetAgentIndex(idx kernelapi.AgentIndex) {
	if d == nil {
		return
	}
	d.agentIndex = idx
}

// ───────────────────────── 阶段面（虚拟 stagehost）─────────────────────────

// RunStage 跑本实例可见的阶段处理器。
//
// ★ 这是"插件级禁用 ⇒ 该插件注册的一切不生效"的**阶段这一块**：
//
//	被禁插件的 handler 不参与该实例的任何阶段（内核自身注册的恒跑，
//	因为 `plugin == ""`）。
//
// ★ 过滤发生在 real 的**同一把锁内**（`RunStageFiltered`），不是这里先筛
//
//	一遍再交过去 —— 两次加锁之间条目会变（插件正在加载/卸载）。
func (v *DeviceView) RunStage(stage sdk.Stage, ctx *sdk.StageContext) {
	if v == nil || v.stages == nil {
		return
	}
	v.stages.RunStage(stage, ctx)
}

// ───────────────────────── 通道归属恢复（落盘侧）─────────────────────────

// RestoreChannelsOnReady 触发"落盘归属恢复"（就绪后一次）。
//
// 视图上也能调：它转给 owner（恢复是**全局**动作，不是"改我这个实例的看法"）。
func (v *DeviceView) RestoreChannelsOnReady() (int, int) {
	if v == nil || v.owner == nil {
		return 0, 0
	}
	return v.owner.RestoreChannelsOnReady()
}

// ───────────────────────── 输出授权表（写面）─────────────────────────

// DeclareOutputs 登记某 agent 被授权的输出通道（**基座/registry 收口处调用**）。
//
// ★ 这是"授权转交"的唯一落点：`registry.Instantiate` 在 construct 之前
//
//	把 admin_child 的 `allowed_outputs` 直接交给这里 —— 五个 agent 类型
//	**一个都不参与**。此前每个类型各自把它抄进 AgentConfig.AllowedOutputs，
//	worker 漏抄 ⇒ 静默拿到全部通道（真实事故）。
func (d *Device) DeclareOutputs(agentID string, channels []string, isChild bool) {
	if d == nil || d.outputs == nil || agentID == "" {
		return
	}
	d.outputs.declare(agentID, channels, isChild)
}

// ReleaseOutputs 撤销某 agent 的授权（实例销毁时调）。
func (d *Device) ReleaseOutputs(agentID string) {
	if d == nil || d.outputs == nil {
		return
	}
	d.outputs.release(agentID)
}

// DeclareToolGrant 登记某 agent 的工具/插件六档授权（**registry.Instantiate 收口处调用**）。
//
// ★ 与 DeclareOutputs 同一收口点：五个 agent 类型都不参与授权搬运。
func (d *Device) DeclareToolGrant(agentID, typeName string,
	allowPlugins, addPlugins, denyPlugins, allowTools, addTools, denyTools []string,
	typeDeny []string) {
	if d == nil || d.toolGrants == nil || agentID == "" {
		return
	}
	// 类型固有禁用并入 denyTools（**两者都是"这个实例不许用"**，合并后
	// 表运算一次完成；不需要两张表分别判）。
	merged := make([]string, 0, len(denyTools)+len(typeDeny))
	merged = append(merged, denyTools...)
	merged = append(merged, typeDeny...)
	d.toolGrants.declare(agentID, toolGrant{
		typeName:     typeName,
		allowPlugins: allowPlugins, addPlugins: addPlugins, denyPlugins: denyPlugins,
		allowTools: allowTools, addTools: addTools, denyTools: merged,
	})
}

// DeclareTypeDeny 登记某类型的**固有禁用**工具（类型注册时声明一次）。
//
// ★ 与父的六档授权是两个来源：这是"这个类型天生不许用什么"（如 worker
//
//	禁 output_send__），父的授权是"这个实例被授予什么"。device 创建实例时
//	两者合并（类型固有禁用优先）。
func (d *Device) DeclareTypeDeny(typeName string, deny []string) {
	if d == nil || d.toolGrants == nil {
		return
	}
	d.toolGrants.declareTypeDeny(typeName, deny)
}

// ReleaseToolGrant 撤销某 agent 的工具授权（实例销毁时调）。
func (d *Device) ReleaseToolGrant(agentID string) {
	if d == nil || d.toolGrants == nil {
		return
	}
	d.toolGrants.release(agentID)
}

// ToolGrants 返回六档全表副本（审计/诊断用）。
func (d *Device) ToolGrants() map[string]toolGrant {
	if d == nil || d.toolGrants == nil {
		return nil
	}
	return d.toolGrants.snapshot()
}

// OutputGrants 返回全表副本（审计/诊断用）。
func (d *Device) OutputGrants() map[string][]string {
	if d == nil || d.outputs == nil {
		return nil
	}
	return d.outputs.snapshot()
}

// 编译期钉住派生口（改签名即红）。
var (
	_ kernelapi.VirtualDeviceDeriver = (*Device)(nil)
	_ kernelapi.DeviceFace           = (*DeviceView)(nil)
)

// ── 入站通道登记（写入口只在 device）──
//
// ★ 为什么基座/类型不许直连 `ChannelRegistry()`：
//
//	登记表是 device 持有的那张事实表的写面。任何一处直连都能绕开
//	① 归属门禁（谁的通道）② 落盘钩子 ③ 变更通知。三条里漏一条就是
//	"通道莫名消失 / 输入悄悄落到别人手里而日志一切正常"。
//
// 所以写动作全部经面，面里判身份、判归属，然后才动登记表。

// RegisterInbound 登记一条归本实例所有的入站通道。
func (v *DeviceView) RegisterInbound(ch agentIO.InputChannel) error {
	if v == nil || v.io == nil {
		return fmt.Errorf("device: 视图未装配（io 缺失）")
	}
	if ch.Name == "" {
		return fmt.Errorf("device: 入站通道名不能为空")
	}
	// 归属只能是本实例（登记别人的通道不属于"登记"，那是划分）。
	if ch.Owner != "" && ch.Owner != v.agentID {
		return fmt.Errorf("通道 %q 不能登记给 %q（本实例是 %q）", ch.Name, ch.Owner, v.agentID)
	}
	ch.Owner = v.agentID
	if err := v.io.Real().ChannelRegistry().Register(ch); err != nil {
		return err
	}
	v.computeInputs(v.isChild)
	return nil
}

// UnregisterInbound 注销一条入站通道（只允许注销本实例持有的）。
func (v *DeviceView) UnregisterInbound(name string) error {
	if v == nil || v.io == nil {
		return fmt.Errorf("device: 视图未装配（io 缺失）")
	}
	if name == "" {
		return fmt.Errorf("device: 入站通道名不能为空")
	}
	ch, ok := v.io.LookupInputChannel(name)
	if !ok {
		return fmt.Errorf("通道 %q 不在本实例可见范围内", name)
	}
	if ch.Owner != "" && ch.Owner != v.agentID {
		return fmt.Errorf("通道 %q 当前由 %q 持有，不能由本实例注销", name, ch.Owner)
	}
	v.io.Real().ChannelRegistry().Unregister(name)
	v.computeInputs(v.isChild)
	return nil
}

// InputChannelDef 取某条可见入站通道的策略。
func (v *DeviceView) InputChannelDef(name string) (agentIO.ChannelDef, bool) {
	if v == nil || v.io == nil {
		return agentIO.ChannelDef{}, false
	}
	return v.io.GetInputChannelDef(name)
}

// ── ★ 为什么这里**没有** InputChan / PendingInputs / InjectInputTo / ConsumeToolBlocks ──
//
// 那五样是**实例本地的队列**（每个 agent 一个 `NewIOManager()`：自己的 inputCh、
// 自己的 outputCh），而 device 持有的是**共享**登记表与设备表。
// 把队列塞进面会让子的 `InputChan()` 读到**内核**那条队列 ——
// 子就读到父的输入了。它们属于基座对 `a.io` 的取用，不属于面。

// GetChannelCapabilities 返回某输出通道的能力位（不可见 ⇒ 0）。
func (v *DeviceView) GetChannelCapabilities(channel string) agentIO.OutputCapability {
	if v == nil {
		return 0
	}
	dev := v.GetDevice(channel)
	if dev == nil {
		return 0
	}
	return v.io.GetChannelCapabilities(channel)
}

// ReturnEvents 把事件**退回**到它们自己的输入通道（空 channel ⇒ 逐条按 Source）。
//
// ★ 这是"任务没人接"的唯一收口。原先调用方直连 `IO().ChannelRegistry()`
// 自己做，于是"通道已不存在"的留痕与终态分散在几个类型里各写一遍。
func (v *DeviceView) ReturnEvents(events []*agentIO.InputEvent, channel string) (int, int) {
	if v == nil || v.io == nil {
		return 0, len(events)
	}
	reg := v.io.Real().ChannelRegistry()
	if reg == nil {
		return 0, len(events)
	}
	moved, failed := 0, 0
	for _, evt := range events {
		if evt == nil {
			continue
		}
		target := channel
		if target == "" && evt != nil {
			target = evt.Source
		}
		if !v.visibleInput(target) {
			failed++
			continue
		}
		if err := reg.Stash(target, []*agentIO.InputEvent{evt}); err != nil {
			failed++
			continue
		}
		moved++
	}
	return moved, failed
}

// visibleInput 报告某入站通道是否在本实例的算定输入表里。
func (v *DeviceView) visibleInput(name string) bool {
	if name == "" {
		return false
	}
	for _, ch := range v.inputs {
		if ch.Name == name {
			return true
		}
	}
	return false
}

// InputChannel 取单条可见入站通道（不可见 ⇒ ok=false）。
func (v *DeviceView) InputChannel(name string) (agentIO.InputChannel, bool) {
	if v == nil || v.io == nil {
		return agentIO.InputChannel{}, false
	}
	return v.io.LookupInputChannel(name)
}

// RestoreChannel 回滚专用：把通道恢复到"我改之前的样子"。
//
// 门禁：只有当前归属是**我的子**（或我自己）才允许 —— 即"我刚划出去，现在撤销"。
// owner=="" ⇒ 置悬空；否则按原归属重划。
func (v *DeviceView) RestoreChannel(name, owner string, capacity int) error {
	if v == nil || v.io == nil {
		return fmt.Errorf("device: 视图未装配（io 缺失）")
	}
	ch, ok := v.io.LookupInputChannel(name)
	if !ok {
		return fmt.Errorf("通道 %q 不在本实例可见范围内", name)
	}
	// 只能撤销"我自己划出去的"：当前归属是本人或我的子。
	if ch.Owner != v.agentID {
		if v.owner == nil || ch.Owner == "" {
			return fmt.Errorf("通道 %q 当前不归本实例管辖，不能恢复", name)
		}
		if _, ok := v.owner.ParentOf(ch.Owner); !ok {
			return fmt.Errorf("通道 %q 当前由 %q 持有（不是本实例的子），不能恢复", name, ch.Owner)
		}
	}
	reg := v.io.Real().ChannelRegistry()
	if owner == "" {
		if err := reg.Orphan(name); err != nil {
			return err
		}
	} else {
		if err := reg.Assign(name, owner, capacity); err != nil {
			return err
		}
	}
	v.computeInputs(v.isChild)
	return nil
}
