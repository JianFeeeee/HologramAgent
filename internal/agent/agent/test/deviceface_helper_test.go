package test

// deviceface_helper_test.go —— 判据侧造**真实**的虚拟设备面。
//
// ★ 为什么必须用真实 `device.VirtualDevice` 而不能手搓一个实现：
// `DeviceFace` 有 20+ 个方法，手搓的探针必然变成"面的替代品"，
// 判据从"验生产接线"退化成"验桩"。这里走生产派生口。
//
// ★ 为什么判据要设备面：执行入口现在**只有** `DeviceFace.Execute`
// （2026-11-30 去掉了 `FacToolExec`）。判据要跑执行链，就得有面 ——
// 与生产同一条路。

import (
	"testing"

	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod/device"
	"github.com/JianFeeeee/HologramAgent/internal/plugin"
)

// deviceFaceFor 造一个**真实**的实例视野（工具表 + 安全闸 + 空插件面）。
//
// 插件面用空 Registry：判据不关心插件裁剪，只关心"执行链能跑通且
// 走的是同一条生产路径"（插件裁剪由 device 包的判据单独钉）。
// 返回的是**派生口**（`*device.Device`）：`MountDeviceFace` 断言的就是
// `kernelapi.VirtualDeviceDeriver` —— 面本身不是派生口，传面会被拒。
func deviceFaceFor(t *testing.T, tr *kit.ToolRegistry, gate kernelapi.SecurityGate) *device.Device {
	t.Helper()
	iom := agentIO.NewIOManager()
	plg := plugin.NewRegistry()
	dev := device.NewDevice(iom, plg, tr, kit.NewStageHost(), device.NewExecutor(iom, gate, tr), gate)
	if v := dev.VirtualDevice("contract-agent", false, nil); v == nil {
		t.Fatal("VirtualDevice 返回 nil")
	}
	return dev
}

// deviceFaceOverIO 在**给定**的 IOManager 上造一个真实派生口。
//
// ★ 判据已经造好 io 与通道时用它：device 与 io 必须是**同一份**事实，
//
//	否则"判据里登记的通道"与"面看见的通道"是两个世界。
//
// idx 传给插件面与 device（ParentOf），让身份门禁走真记录表。
// t 可为 nil（被 faces.mount 自动调用时）。
func deviceFaceOverIO(t *testing.T, iom *agentIO.IOManager, tr *kit.ToolRegistry,
	gate kernelapi.SecurityGate, idx kernelapi.AgentIndex, agentID string) *device.Device {
	if t != nil {
		t.Helper()
	}
	if tr == nil {
		tr = kit.NewToolRegistry()
	}
	plg := plugin.NewRegistry()
	if idx != nil {
		plg.SetAgentIndex(idx)
	}
	dev := device.NewDevice(iom, plg, tr, kit.NewStageHost(), device.NewExecutor(iom, gate, tr), gate)
	if idx != nil {
		dev.SetAgentIndex(idx)
	}
	if v := dev.VirtualDevice(agentID, false, nil); v == nil && t != nil {
		t.Fatal("VirtualDevice 返回 nil")
	}
	return dev
}
