package device

// virtualstage.go —— **按实例裁剪的虚拟 stagehost**（用户裁定 2026-11-27）。
//
// # 为什么 stagehost 也要虚拟化
//
// 用户原话：「stagehost 也要像 plghost 一样进行虚拟化改造，并由 device 内部持有
// 虚拟 stagehost（agentid 索引）」。
//
// 理由与插件/工具完全同构：阶段处理器是**插件注册进来的**，而"某实例能不能用
// 插件 P"已经由 Grant 表算出来了。若阶段管道跑全量条目，就会出现：
//
//	该实例 deny_plugins=["cli"]
//	但 cli 注册的 on_input / before_toolcall 依然在每个阶段被调起
//	⇒ 用户禁用了一个插件，它的钩子还在改这个实例的行为
//
// 这正是"插件级禁用 = 该插件注册的**一切**内容不生效"（plan 决策 7）缺的那一块。
//
// # 与 plghost 的同构点
//
//	plugin.VirtualPlugins(agentID)   → 每个实例一个虚拟插件管理器
//	device.VirtualStageHost(agentID)  → 每个实例一个虚拟 stagehost（本文件）
//
// 三条纪律也一样：
//
//	① real 是唯一事实 —— 视图不持条目，只持 real 指针 + 该实例的插件表
//	② 每条查询转给 real，再按该实例的表过滤
//	③ 事实层一行不改
//
// # 过滤的三档语义（plan-new §二）
//
//	条目 plugin = ""     ⇒ 内核自身注册，**不受任何实例授权收窄**，恒跑
//	条目 plugin = P      ⇒ P ∈ 该实例插件表 才跑
//	条目 plugin = P      ⇒ P ∉ 该实例插件表 ⇒ **不跑**（这就是"禁用插件后钩子不触发"）

import (
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
)

// VirtualStageHost 是一个实例视角的阶段管道。
//
// ★ 它**不缓存条目**：条目随插件加载/卸载变化（且 real 已经用锁保护），
// 缓存会让"插件刚注册的 handler 在下次重建前不可见"。
// 与 DeviceView 的"表算定"不同 —— 阶段条目是**插件生命周期**的产物，
// 不是"该实例被授权了什么"的派生量，后者的确定性来自 Grant，前者不能。
type VirtualStageHost struct {
	real    *kit.StageHostType
	agentID string
	allowed func(plugin string) bool
}

// VirtualStageHost 返回某实例视角的阶段管道（未装配 / 无 allow ⇒ nil）。
//
// allowed 由调用方给（device 从虚拟插件管理器取 PluginVisible 的闭包），
// 而不是这里 import plugin 包 —— device 只认 `kernelapi.PluginHost`。
func (d *Device) VirtualStageHost(agentID string,
	allowed func(plugin string) bool) *VirtualStageHost {
	if d == nil || d.stages == nil {
		return nil
	}
	return &VirtualStageHost{real: d.stages, agentID: agentID, allowed: allowed}
}

// RunStage 跑该实例可见的阶段处理器。
//
// 被禁插件的条目在 `real.RunStageFiltered` 的**同一把锁内**被筛掉 ——
// 不是在视图里先筛一遍再交给 real（那样两次加锁之间条目可能变化）。
func (v *VirtualStageHost) RunStage(stage sdk.Stage, ctx *sdk.StageContext) {
	if v == nil || v.real == nil {
		return
	}
	v.real.RunStageFiltered(stage, ctx, v.allowed)
}

// PluginsAt 返回某阶段涉及的插件名（诊断面用，已按本实例过滤）。
func (v *VirtualStageHost) PluginsAt(stage sdk.Stage) []string {
	if v == nil || v.real == nil {
		return nil
	}
	all := v.real.PluginsAt(stage)
	if v.allowed == nil {
		return all
	}
	out := make([]string, 0, len(all))
	for _, p := range all {
		if v.allowed(p) {
			out = append(out, p)
		}
	}
	return out
}
