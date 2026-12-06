// Package device 是 device 模块：**工具数据面的统一入口**。
//
// ## 定位（用户裁定 2026-10-26）
//
// > toolcall 部分作为一个完整的 device 子模块，管理全部的 tool、inputch 和
// > outputch。
//
// 第一阶段（本文件）先建立**正式模块 + 数据面对象 + KernelState 挂载点**，
// 工具执行仍委托 agent —— 行为零变化，但边界成立、安全检查有唯一落点。
// 第二阶段再把 tooldefs/toolcall 的实现迁进来（阶段划分见
// docs/zh/kernel-modularization-design.md）。
//
// 为什么不一锅端：搬 2000+ 行工具实现的同时还有 1000+ 判定标准在跑，
// 任何一处不一致都无从定位。先把**边界与闸门**立起来，再搬实现。
//
// ## 分层位置
//
//	config → security → memory/knowledge → stagehost → agent → device → pluginhost
//
// ## 安全纪律
//
// device 不实现安全逻辑，也不持有 raw security.Store：
// 只通过 ks.Security 的 Runtime 过境。任何"顺手直接调 store"的写法都是
// 绕过闸门（（无自动守护，靠 review）。
package device

import (
	"fmt"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"log"

	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	"github.com/JianFeeeee/HologramAgent/internal/events"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
	"github.com/JianFeeeee/HologramAgent/internal/plugin"
	"github.com/JianFeeeee/HologramAgent/internal/security"
)

// Module 提供设备/工具数据面。
type Module struct{}

func (Module) Name() string { return "device" }

// Requires 声明能开工的前置。
//
// ★ **不再依赖 `FacAgent`**（用户裁定 2026-11-27）。此前它依赖 agent 只为了
// `host.MountDevice(rt)` —— 把数据面**推**给 agent。那条路径的消费方为零
// （`a.Device()` 全仓 0 处调用），却让 device 倒挂到基座之上，而 `FacDevice`
// 反过来也没人取。
//
// 现在方向是**拉**：agent 从 `FacDevice` 取自己的虚拟设备管理器。
func (Module) Requires() []string {
	return []string{
		kernelmod.FacSecurity,       // 安全闸（工具授权 / 路径 / 网络 / 审查）
		kernelapi.FacPluginRegistry, // plghost（插件可见性）
		kernelmod.FacToolReg,        // 插件工具表
		// ★ FacDataDir（本轮补）：SetPendingRestore / SaveChannels 要写通道归属
		//   落盘文件。此前没声明，只靠"device 在 config 之后"的偶然层序拿
		//   ks.DataDir；一旦有人调整层序就静默拿空目录 ⇒ 归属丢失。
		kernelmod.FacDataDir,
		// ★ FacStageHost（2026-11-30 补）：device 是"tool + ch + **stage** + plugin"
		//   四合一的内化层，虚拟阶段管道也由它派生。
		//   不声明就会读到 nil（运行期报"未提供"，而不是图把它排后面）。
		kernelmod.FacStageHost,
	}
}

// Provides 声明本模块产出的设施。
//
// ★ 执行链**没有独立设施名**（2026-11-30 去名）：
//
//	执行链是 device 的**能力**，不是并立的第二个设施。它的入口是
//	`DeviceFace.Execute`（每实例一份视图）—— 消费方本来就持有面，
//	不需要另一个设施名去拿同一个东西。
//
//
//	「device 就应该是那个执行工具的模块」
//
// 此前它由一个独立的 `kernelmod/toolexec` 平行提供 —— 那让"工具由谁执行"
// 有两个答案，而 device 反而退化成一个把数据面推给 agent、却**无人使用**的空壳。
// 工具执行链（路由三步 / 超时 / 并发 / panic 恢复 / 脱敏 / 安全闸）本来就是
// device 的职责（它是 tool + ch 的抽象），现在归位。
func (Module) Provides() []string {
	return []string{
		kernelmod.FacDevice,
		// ★ IOManager 归 device：本模块造它并提供 SDK 契约的 kernel-io。
		//   pluginhost 不再提供；插件 KernelComplete 后才加载，晚绑定拿到它。
		kernelapi.FacKernelIO,
		kernelapi.FacIO,
	}
}

func (Module) Init(ks *kstate.State) error {
	// 四件设施：缺任何一件都响亮失败（不静默降级 —— 那会变成
	// "看起来装好了但没有闸门/没有工具表"）。
	// ★ IOManager 由本模块创建并持有（归 device）；注入 plghost 供插件 SDK 晚绑定。
	iom := agentIO.NewIOManager()
	secImpl, ok := ks.Require(kernelapi.FacSecurity)
	if !ok || secImpl == nil {
		// 安全模块必须已装配（配置关闭时是 Disabled Runtime，**不是** nil）。
		return fmt.Errorf("device module: facility %q 未提供 —— security 必须先生成"+
			"（关闭时是 Disabled Runtime，不是 nil）", kernelapi.FacSecurity)
	}
	secRT, _ := secImpl.(*security.Runtime)

	regImpl, ok := ks.Require(kernelapi.FacPluginRegistry)
	if !ok || regImpl == nil {
		return fmt.Errorf("device module: facility %q 未提供 —— plugin-host 必须先生成", kernelapi.FacPluginRegistry)
	}
	pluginReg, _ := regImpl.(*plugin.Registry)
	// ★ 把 device 造的 IO 注入 plghost（SDK 的 regOutput/regInput 晚绑定读它）。
	pluginReg.SetIOManager(iom)
	ks.Provide(kernelapi.FacKernelIO, iom)
	ks.Provide(kernelapi.FacIO, iom)

	tools, ok := kernelmod.MustValueAny(ks, kernelapi.FacToolReg).(*kit.ToolRegistry)
	if !ok || tools == nil {
		return fmt.Errorf("device module: facility %q 未提供", kernelapi.FacToolReg)
	}

	// ★ 阶段管道也从设施取（第 3 层 stage-host 已 provide）。
	//   漏传的后果见 NewDevice 的注释：所有插件阶段钩子静默不触发。
	stages, ok := kernelmod.MustValueAny(ks, kernelapi.FacStageHost).(*kit.StageHostType)
	if !ok || stages == nil {
		return fmt.Errorf("device module: facility %q 未提供 —— 阶段管道是 device 的虚拟化对象之一", kernelapi.FacStageHost)
	}

	dev := NewDevice(iom, pluginReg, tools, stages, NewExecutor(secRT.AsGate(), tools), secRT.AsGate())
	ks.Provide(kernelapi.FacDevice, dev)

	// ★ 通知链接线（plan-new §四，2026-11-30 补）：机制写了但此前生产零调用 ——
	//   `SubscribeDeviceFace` 定义了没人调、插件变化没人订阅、通道变化没钩子。
	//   结果：面是**死快照**，底层变了永不更新（判定标准只能手动重挂掩盖它）。
	//
	//   三件事都在这里一次接好（device 是这些事实的主人）：
	//   ① 注入事件总线（发 EventDevicesChanged 用）
	//   ② 订阅 plghost 的 EventPluginsChanged（授权/插件变化 → 按 agentID 分组通知）
	//   ③ 通道登记表的 onChange：先落盘后通知（通道归属变化 → 全体实例重拉面）
	if busImpl, ok := ks.Require(kernelapi.FacEventBus); ok {
		if bus, _ := busImpl.(kernelapi.EventBus); bus != nil {
			dev.SetEventBus(bus)
			dev.SubscribePluginsChanged(bus)
		}
	}
	// dataDir 从设施取（Requires 已声明 FacDataDir），不再裸读 ks.DataDir。
	dataDir := kernelmod.MustValue[string](ks, kernelmod.FacDataDir)
	if reg := iom.ChannelRegistry(); reg != nil {
		// 登记"归属恢复"任务，等 tools_ready（插件把通道注册完）再执行。
		dev.SetPendingRestore(dataDir, reg)
		reg.SetOnChange(func() {
			// ★ 恢复完成前**不落盘**（启动期插件注册会触发 onChange，
			//   那会把"还没恢复归属的空表"写盘覆盖旧 Owner），
			//   但仍要**通知面重建** —— 插件注册的 cli/webui 通道正是此刻
			//   才出现，父的面若在这条通知里不重算，inputs 永远是空的
			//   （真内核 e2e: admin_child 划 inputch cli 报"不在授权范围"）。
			if dev.restoreDone.Load() {
				_ = SaveChannels(dataDir, reg)
			}
			dev.publishChannelsChanged()
		})
	}

	if busImpl, ok := ks.Require(kernelapi.FacEventBus); ok {
		if bus, _ := busImpl.(kernelapi.EventBus); bus != nil {
			bus.Publish(&events.Event{
				Type:   events.EventDeviceReady,
				Source: "kernelmod/device",
				Payload: map[string]interface{}{
					"tools":   len(dev.Tools()),
					"secured": secRT != nil && secRT.Enabled(),
				},
			})
		}
	}
	log.Printf("[device] ready: tool+ch manager (tools=%d, secured=%v)", len(dev.Tools()), secRT != nil && secRT.Enabled())
	return nil
}

func init() { kernelmod.Register(Module{}) }

// ★ `Runtime` / `New` 已删（2026-11-30）。
//
// 它们是"内核把数据面推给 agent"那个方向的产物：
//
//	Runtime.host api.ToolHost   ← device 反过来问基座"你的工具定义是什么"
//	Runtime.Execute             ← 再转回基座执行
//
// 那条路与现在的形态正好相反：device 持有真实表（工具/通道/插件/阶段），
// 基座从它**拉**虚拟视图。"推"的方向留着就是第二条执行路径 ——
// 而它绕过了实例裁剪（`ToolHost.ToolDefinitions()` 是全量）。
//
// 生产零调用、判定标准零调用。留着只会让人以为还有一条入口。
