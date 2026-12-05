package agent

// toolhost.go —— 基座对**工具执行设施**暴露的三个窄能力。
//
// 它们不是"接口的形状"，而是基座**实现**的具体方法（`AgentHandle` 契约
// 里的成员就在 `toolexec.go`/`toolstages.go`/`archive.go`）。
//
//	toolParallelSafe   工具能否并发（读声明，不猜）
//	CheckPath          路径闸（受保护目录的读写判定标准）
//	CheckNetwork       网络闸
//
// ★ 这里曾经声明过一个 `ToolHost` 接口 + `ToolHost()` 访问器，零消费者：
//   执行链现在收的是 `agentAPI.AgentHandle`（叶子契约，方法集显式）。
//   留一个没人用的接口只会让人以为"某处还按它调用"。已删（2026-11-30）。

import (
	"github.com/JianFeeeee/HologramAgent/internal/agent/registry"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi/model"
)

// ★ 基座的 `ToolHost` 接口与 `ToolHost()` 访问器已删（2026-11-30）。
//
// 它们曾经是"执行设施向基座索取能力"的形状（`Execute` 收 `any` 再断言）。
// 现在执行链收的是 `agentAPI.AgentHandle`（叶子契约，显式方法集），
// 而 device 从不问宿主"你的阶段管道/IO 是什么"—— 那些它自己持有。
//
// 留着一个零消费者的接口，只会让人以为"某处还按它调用"。

// ToolParallelSafe 报告工具是否可并发执行。
//
// 判定标准只读**声明**（`ParallelSafe && !Serial`），三处按序问：
//
//	toolReg    插件工具（ConcurrencySafeOf，不拷贝结构体）
//	io         设备/通道工具
//	registry   内核侧登记的工具（含类型私有族的归属声明）
//
// 都查不到 ⇒ 保守串行（false）。"没声明"不等于"安全"。
func (a *Agent) ToolParallelSafe(name string) bool {
	if a == nil {
		return false
	}
	// ① 插件工具（经面：不可见的工具不回答"能不能并发"——它根本不该被调）。
	if safe, found := a.pluginToolParallelSafe(name); found {
		return safe
	}
	if df := a.DeviceFaceOf(); df != nil {
		for _, def := range df.Tools() {
			if def.Name == name {
				return def.ParallelSafe && !def.Serial
			}
		}
	}
	if def, ok := registry.LookupTool(name); ok {
		return def.Parallel
	}
	return false
}

// ── 宿主契约的基座实现（薄转发到安全模块与 io，不含任何判定逻辑）──

// CheckPath 判沙箱路径（转安全模块；未装配 ⇒ 放行，与 CheckTool 同语义）。
func (a *Agent) CheckPath(direction, path string) model.Decision {
	if g := a.Gate(); g != nil {
		return g.CheckPath(direction, path)
	}
	return model.Decision{Allowed: true}
}

// CheckNetwork 判网络闸（转安全模块；未装配 ⇒ 放行）。
func (a *Agent) CheckNetwork() model.Decision {
	if g := a.Gate(); g != nil {
		return g.CheckNetwork()
	}
	return model.Decision{Allowed: true}
}
