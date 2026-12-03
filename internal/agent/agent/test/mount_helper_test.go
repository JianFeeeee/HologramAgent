package test

// mount_helper_test.go —— 判据用的**面挂载**辅助（不是生产路径）。
//
// ## 为什么判据需要它
//
// `AgentConfig` 已收敛到 12 个字段（docs §2：身份 + 父声明 + `Cfg`）。
// 面与设施句柄（IO / 阶段管道 / 安全闸 / 记录表 / 插件表 / LLM / 工具执行 /
// 渲染面 / 上下文统计）一律在构造**之后**挂载 ——
// 与 `MountDevice` / `SetBuiltinTools` 同形。
//
// 判据原先直接把这些塞进 cfg，那是被删的形态。本文件让判据只改**构造方式**，
// 不改它钉住的**语义**（断言一行不动）。
//
// ★ 生产路径**不用**它：装配点（`kernelmod/agent`）自己按需挂载。

import (
	"github.com/JianFeeeee/HologramAgent/internal/agent/agent"
	"github.com/JianFeeeee/HologramAgent/internal/agent/agentreg"
	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	"github.com/JianFeeeee/HologramAgent/internal/agent/provider"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
	"time"
)

// faces 是判据要挂到基座上的面与设施（零值字段 = 不挂）。
type faces struct {
	IO        *agentIO.IOManager
	StageHost *kit.StageHostType
	// ToolReg 是**插件工具登记簿**：装进 kstate 的 FacToolReg。
	// 基座的兜底经 `ToolRegistryOf()` 取它 —— 父子之间**不再传句柄**。
	ToolReg     *kit.ToolRegistry
	Security    kernelapi.SecurityGate
	Agents      kernelapi.AgentRegistry
	PluginReg   kernelapi.PluginHost
	PluginDir   string
	LLM         kernelapi.LLMClient
	Provider    any
	ProviderMgr *provider.ProviderManager
	// DeviceDeriver 是虚拟设备面的**派生口**（`*device.Device`）：
	// `MountDeviceFace` 断言 `VirtualDeviceDeriver`，面本身不是派生口。
	DeviceDeriver any
	ToolDefs      agent.ToolDefsFace
	ContextStats  agent.ContextStats
	DepParser     func() (bool, string)
	FusionCfg     any
	Personality   any
	PersonaStore  any
}

// mount 把 faces 挂到已构造的实例上。
func (f faces) mount(a *agent.Agent) *agent.Agent {
	if a == nil {
		return nil
	}
	agents := f.Agents
	if agents == nil {
		agents = agentreg.New() // 生产必有记录表；判据没给时补一张（身份门禁要 ParentOf）
	}
	a.MountSurface(f.IO, f.Security, agents, f.PluginDir, f.LLM)
	if f.ToolReg != nil {
		installFacToolReg(f.ToolReg)
	}
	deriver := f.DeviceDeriver
	if deriver == nil && f.IO != nil {
		// 生产里 MountSurface 必挂面；判据只给 IO 时补一个同形面，
		// 否则基座走"无面"分支，与生产行为不同形。
		deriver = deviceFaceOverIO(nil, f.IO, f.ToolReg, f.Security, agents, string(a.ID()))
	}
	if deriver != nil {
		if err := a.MountDeviceFace(deriver); err != nil {
			panic("mount device face: " + err.Error())
		}
	}
	if f.ToolDefs != nil || f.ContextStats != nil || f.DepParser != nil {
		a.MountTypeFaces(f.ToolDefs, f.ContextStats, f.DepParser)
	}
	if f.FusionCfg != nil || f.Personality != nil || f.PersonaStore != nil {
		a.MountMainValues(f.FusionCfg, f.Personality, f.PersonaStore)
	}
	return a
}

// testCfg 是最小配置管理器：只提供判据关心的键，其余走默认值。
type testCfg struct{ distill time.Duration }

func (c *testCfg) GetString(key, def string) string        { return def }
func (c *testCfg) GetInt(key string, def int) int          { return def }
func (c *testCfg) GetBool(key string, def bool) bool       { return def }
func (c *testCfg) Set(key string, value interface{}) error { return nil }

func (c *testCfg) GetDuration(key string, def time.Duration) time.Duration {
	if key == agent.CfgKeyDistillInterval {
		return c.distill
	}
	return def
}

// installFacToolReg 把工具表装进 kstate（基座的无面兜底从那里取）。
//
// ★ 为什么不是 `a.MountToolRegistry(...)`：那个入口已删（2026-11-30）——
//
//	"父子之间传全量句柄"是授权静默失效的根源。基座需要工具表时自己去
//	设施取（`ToolRegistryOf()`），与"谁是父"无关。
func installFacToolReg(tr *kit.ToolRegistry) {
	ks := kstate.Get()
	if ks == nil {
		ks = kstate.New()
	}
	if _, ok := ks.Require(kernelapi.FacToolReg); ok {
		return // 已装（Provide 拒绝覆盖：同一进程内保持同一份）
	}
	ks.Provide(kernelapi.FacToolReg, tr)
}
