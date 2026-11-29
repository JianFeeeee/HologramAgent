package test

import (
	"testing"

	"github.com/JianFeeeee/HologramAgent/internal/agent/agent"
	"github.com/JianFeeeee/HologramAgent/internal/agent/registry"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
)

// kernelProbeFace 是**真实面 + 记账**的组合。
//
// ★ 为什么嵌入真实实现而不是手写 20 个方法：`DeviceFace` 有 20+ 个方法，
//
//	手写的探针必然写成"面替代品"，判据就从"验生产接线"退化成"验桩"。
//	嵌入之后，只有 `KernelToolDefs` 被覆盖（记账 + 交出自定义清单），
//	其余全走真实实现 —— 判据测的仍是生产链路。
type kernelProbeFace struct {
	kernelapi.DeviceFace // 真实实现（由 device.VirtualDevice 派生）

	calls int
	defs  []kernelapi.KernelToolDef
}

func (f *kernelProbeFace) KernelToolDefs() []kernelapi.KernelToolDef {
	f.calls++
	return f.defs
}

// SlotTools 显式返回空：嵌入的是 nil 接口，不覆盖就会解引用 panic。
//
// ★ 本判据只验“内核族工具经面取”，槽工具是另一条算定路径（`SlotTools`），
//
//	由 `TestSlotToolsComeFromDeviceFace` 单独钉。
func (f *kernelProbeFace) SlotTools() []registry.Tool { return nil }

// VirtualDevice 让探针同时满足 `kernelapi.VirtualDeviceDeriver`
// （`MountDeviceFace` 的装配契约要求它 —— 面必须能按 agentID 派生）。
func (f *kernelProbeFace) VirtualDevice(agentID string, isChild bool, allowed []string) kernelapi.DeviceFace {
	return f
}

// §三 收口判据：**内核族工具必须经虚拟设备面取**。
//
// ★ 这条拦的是一处真实残留（2026-11-28 用户指出）：
//
//	基座 `RegistryToolDefs` 直接调全局 `registry.ToolsFor(side)`，
//	只按“我是父还是子”一个维度过滤 —— 完全绕过虚拟设备管理器。
//	于是内核族工具成了 plan-new §三 说的“逃逸”：
//	表是静态全局的、“本实例该不该看到它”由基座临时判。
//
// 判据形态：面被调用过（`calls > 0`）**且**渲染结果等于面给的清单。
// 只断言“能渲染出来”是不够的 —— 静态路径同样能渲染。
func TestKernelToolDefsComeFromDeviceFace(t *testing.T) {
	a := agent.New(agent.AgentConfig{ID: "face-probe", DataDir: t.TempDir()})
	if a == nil {
		t.Fatal("agent.New 返回 nil")
	}
	if a.DeviceFaceOf() != nil {
		t.Skip("本判据要求初始无面（裸实例），已装配则跳过")
	}

	// 先钉住：**没有面**时走兜底静态表（那是明确状态，不是缺陷）。
	static := a.RegistryToolDefs()
	if len(static) == 0 {
		t.Fatal("裸实例的内核族工具为空 —— 兜底路径也没了")
	}

	// 再钉住：**有面**时，渲染结果必须来自面（而不是静态表）。
	probe := &kernelProbeFace{defs: []kernelapi.KernelToolDef{
		{Name: "ONLY_FROM_FACE", Description: "这条只可能来自虚拟面"},
	}}
	if err := a.MountDeviceFace(probe); err != nil {
		t.Fatalf("MountDeviceFace: %v", err)
	}

	got := a.RegistryToolDefs()
	if probe.calls == 0 {
		t.Fatal("★ 基座渲染时没有问虚拟设备面 —— 内核族工具仍在走全局静态表")
	}
	names := map[string]bool{}
	for _, item := range got {
		m, _ := item.(map[string]interface{})
		fn, _ := m["function"].(map[string]interface{})
		if n, ok := fn["name"].(string); ok {
			names[n] = true
		}
	}
	if !names["ONLY_FROM_FACE"] {
		t.Fatalf("★ 面给了 ONLY_FROM_FACE，但渲染结果里没有：%v\n"+
			"   ⇒ 基座没采用面的清单（仍然自己查静态表）", names)
	}
	// 对照：面之外的工具不该出现 —— 否则等于“面 + 静态表”两份拼起来。
	if names["admin_child"] {
		t.Fatal("★ 面没给 admin_child，但渲染结果里有它 —— 说明仍然混了静态表")
	}
}
