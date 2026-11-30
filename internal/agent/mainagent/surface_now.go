package mainagent

// surface_now.go —— 基座的面**现读**（不存快照）。
//
// ## 为什么不缓存
//
// `IO` / `StageHost` / `PluginDir` 都经 `MountSurface` 挂到基座，
// （`PluginHost` 已改为按 agentID 从 kstate 现取，不再是挂载的字段。）
//
// 挂载发生在 `Construct` 之后（装配点在 `New` 返回后调 MountSurface，
// 类型自己的 `Initialize` 又早于那次挂载 —— 实测顺序）。
// 缓存它们会在装配期留下 nil 快照，症状是"工具清单为空、插件面全死"，
// 且只在某些装配顺序下发生。
//
// ★ 每读一次都是一次 `semanticMu.RLock` + 字段取值（纳秒级），
// 不值得为它引入"快照 + 失效"这套东西。

import (
	"github.com/JianFeeeee/HologramAgent/internal/agent/agent"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
)

// hasPluginSurface 报告**本实例有没有插件面**（阶段/工具/插件都从它来）。
//
// ★ 这里曾经是 `stageHostNow() *kit.StageHostType` —— 它直接返回**全量**
//
//	阶段管道，于是 10 处调用点各自 `if m.stageHostNow() != nil { … }`，
//	把"按实例裁"这条纪律漏在了每一个调用点上。
//
// 现在只有一个判定：面在不在。**真正的阶段执行**由基座 `RunStage`
// 统一走面（`DeviceView.RunStage`）—— 调用点不再碰管道本体。
func (m *Module) hasPluginSurface() bool {
	if m == nil || m.a == nil {
		return false
	}
	return m.a.DeviceFaceOf() != nil
}

// toolRegNow 返回**注册事实**（工具表，全量）。
//
// ★ 它与"本实例可见的工具"是两件事（2026-11-30 澄清）：
//
//	可见性（渲染 / 执行 / 并发判定）  → 走**面**（`PluginToolDef` 等）
//	注册事实（归属 / 清洗器 / NoMemory / 注销）→ 走本函数
//
// 为什么"注册事实"仍读全量表：那些问题的答案与"谁能用"无关 ——
// 归属是"谁登记了它"、清洗器是"声明了什么养护逻辑"。插件未加载时
// 表里也查不到，所以不存在"泄露被禁插件"的问题（被禁 ≠ 未注册，
// 而调用方在这条路上都不做可见性判断）。
//
// ⚠️ 不许用它做"这个工具能不能用"的判断 —— 那是面的活。
func (m *Module) toolRegNow() *kit.ToolRegistry {
	if m == nil || m.a == nil {
		return nil
	}
	return agent.ToolRegistryOf()
}

// pluginRegNow 返回插件注册表读面（未挂载 ⇒ nil）。
func (m *Module) pluginRegNow() kernelapi.PluginHost {
	if m == nil || m.a == nil {
		return nil
	}
	return m.a.PluginHost()
}

// pluginDirNow 返回插件目录（未挂载 ⇒ ""）。
func (m *Module) pluginDirNow() string {
	if m == nil || m.a == nil {
		return ""
	}
	return m.a.PluginDirPath()
}
