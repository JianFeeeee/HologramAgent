package test

// device_tool_surface_test.go —— **插件工具面经虚拟设备收口**（plan-new §三）。
//
// # 它钉什么
//
// 用户裁定 2026-11-27：「toolreg 更是一处 device 模块的逃逸」。
//
// 逃逸的事实：基座与 device 各持**同一个** `*kit.ToolRegistry` 指针，
// 且都是**全量未裁**的 —— 于是"device 持有工具面"名义成立、实质是转发。
//
// 本判据钉两件事：
//
//	① `kernelapi.DeviceFace` 必须提供插件工具面（算定的声明，不是全量表）
//	② 该面必须能回答"某个工具在本实例可见吗"（ToolDefOf），
//	   与"执行会不会被拒"用**同一个**判定
//
// # 为什么用 reflect 而不是行为
//
// 行为断言需要真插件 + 真 Grant（e2e 更适合，见 scripts/kernel-stress/e2e-structure.py）。
// 这里钉的是**结构约束**：面若不再提供工具面，这条判据立刻红，
// 而不是等到某天渲染面又悄悄改回读全量表。

import (
	"reflect"
	"testing"

	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
)

// TestDeviceFaceExposesPluginToolSurface 钉面的方法集。
func TestDeviceFaceExposesPluginToolSurface(t *testing.T) {
	iface := reflect.TypeOf((*kernelapi.DeviceFace)(nil)).Elem()
	want := []string{"PluginTools", "ToolDefOf", "PluginToolParallelSafe"}
	have := map[string]bool{}
	for i := 0; i < iface.NumMethod(); i++ {
		have[iface.Method(i).Name] = true
	}
	for _, m := range want {
		if !have[m] {
			t.Fatalf("★ kernelapi.DeviceFace 缺方法 %q —— 插件工具面没有收口，"+
				"基座只能回去读全量 ToolRegistry（plan-new §三 的逃逸会复活）", m)
		}
	}
	// 反例保护：面不该暴露"整张 ToolRegistry"（那等于把逃逸合法化）。
	for name := range have {
		if name == "ToolRegistry" {
			t.Fatal("★ DeviceFace 暴露了 ToolRegistry 整表 —— 那是全量未裁的指针，" +
				"把逃逸合法化了。面只该给**算定的声明切片**")
		}
	}
}

// TestDeviceFaceExposesStageFiltering 钉阶段面（plan-new §二）。
func TestDeviceFaceExposesStageFiltering(t *testing.T) {
	iface := reflect.TypeOf((*kernelapi.DeviceFace)(nil)).Elem()
	if _, ok := iface.MethodByName("RunStage"); !ok {
		t.Fatal("★ kernelapi.DeviceFace 缺 RunStage —— 阶段钩子没有收口，" +
			"被禁插件的 handler 会在该实例上照样跑（plan-new §二 的缺口）")
	}
}

// TestPluginVisibleGateIsNarrow 钉"插件可见性"是窄契约。
//
// ★ 为什么单独钉：device 要用**与 Grant 相同的判定**去筛阶段条目与工具面。
// 若它自己再实现一遍"插件在不在表里"，两处判据必然漂移
// （本仓反复踩的形态：渲染看得见、执行被拒）。
func TestPluginVisibleGateIsNarrow(t *testing.T) {
	iface := reflect.TypeOf((*kernelapi.PluginVisibleGate)(nil)).Elem()
	if iface.NumMethod() != 1 {
		t.Fatalf("PluginVisibleGate 应只有 1 个方法，实际 %d —— 方法越多越容易漂移",
			iface.NumMethod())
	}
	if _, ok := iface.MethodByName("Visible"); !ok {
		t.Fatal("PluginVisibleGate 缺 Visible —— 那它就不回答'可见吗'这件事")
	}
}
