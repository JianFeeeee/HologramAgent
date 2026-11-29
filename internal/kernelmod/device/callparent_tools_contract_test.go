package device

import (
	"testing"

	// ★ 空白 import 只是为了**跑注册的 init()**：`askparent` / `reportparent`
	//   由**基座**（agent 包）在 init 里登记进工具表，而 device 本身不依赖
	//   agent 包（层序：device 在 5 层、agent 在 6 层）。
	//
	//   判据要观察的正是“基座登记之后，虚拟面能不能按实例分出两侧”，
	//   所以必须把登记点拉进来。生产装配里 agent 模块本来就会跑它的 init。
	_ "github.com/JianFeeeee/HologramAgent/internal/agent/agent"

	"github.com/JianFeeeee/HologramAgent/internal/agent/api"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	"github.com/JianFeeeee/HologramAgent/internal/agent/registry"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/plugin"
)

// 上行工具（askparent / reportparent）与子侧工具的**算定**判据。
//
// ★ 这条钉两个真实缺口（2026-11-28）：
//
//	① 基座公共工具表只有 SideAny（内核族 9 个）与 SideParent（admin_child 三件套），
//	   **SideChild 侧一个都没有** —— 子 agent 模型完全无法主动向父上报。
//	   用户原话要求「暴露 callparent 接口，实现如 askparent」，而模型可见层零落地。
//	② 内核族工具的渲染曾**不走虚拟设备面**（直接查全局 registry.ToolsFor），
//	   只按父子两类粗筛，绕过了“每个实例独占一个管理器”的设计。
//
// 判据形态：**同一个 Device，派生父/子两个视图**，断言两侧拿到的工具集合不同，
// 且上行工具只出现在子侧。手写静态表无法满足这一点（它没有 agentID 概念）。
func TestKernelToolDefsSplitByInstanceSide(t *testing.T) {
	d := &Device{}

	parent := d.VirtualDevice("parent-agent", false, nil)
	child := d.VirtualDevice("child-agent", true, nil)

	names := func(f kernelapi.DeviceFace) map[string]bool {
		out := map[string]bool{}
		for _, td := range f.KernelToolDefs() {
			out[td.Name] = true
		}
		return out
	}
	p, c := names(parent), names(child)

	// ① 上行工具只在子侧（父没有上级，给它这个工具会让模型困惑）。
	for _, up := range []string{"askparent", "reportparent"} {
		if !c[up] {
			t.Fatalf("★ 子侧看不到 %q —— 子 agent 无法主动向父上报（callparent 组没注册）", up)
		}
		if p[up] {
			t.Fatalf("★ 父侧看到了 %q —— 上行工具应当只在 SideChild", up)
		}
	}

	// ② admin_child 只在父侧（父管理子，子没有下级可管）。
	for _, admin := range []string{"admin_child", "admin_child_help", "admin_child_list"} {
		if !p[admin] {
			t.Fatalf("父侧看不到 %q —— 管理面丢了", admin)
		}
		if c[admin] {
			t.Fatalf("★ 子侧看到了 %q —— 管理面不该对子可见", admin)
		}
	}

	// ③ 内核通用工具（SideAny）两侧都要有 —— 否则“父子对内核唯一区别是
	//    父被默认拉起”这条设计被破坏。
	for _, any := range []string{"llm_list_sources", "secret_list", "input_channels"} {
		if !p[any] || !c[any] {
			t.Fatalf("内核通用工具 %q 不是两侧都可见（父=%v 子=%v）", any, p[any], c[any])
		}
	}

	// ④ 算定切片必须**稳定**（确定性要求）：同实例多次取到相同清单。
	again := names(d.VirtualDevice("child-agent", true, nil))
	if len(again) != len(c) {
		t.Fatalf("同一实例两次派生的工具数不同（%d vs %d）—— 算定不稳定", len(again), len(c))
	}
}

// 槽内工具的**写入口在 device**（plan-new §三 第②步）。
//
// ★ 这条钉的是"逃逸"本身：改造前 `(*Agent).RegisterExtSlot` 直接写
//
//	**全局** `registry.toolTable`，而基座与 device 持有同一个
//	`*kit.ToolRegistry` 指针 ⇒ "工具面归 device"只是名义上的（两个写入口）。
//
// 判据形态：**只经 device 注册**，然后从面的 `SlotTools()` 取回。
// 若写入口退回基座直写全局表，`SlotTools()` 仍然能读到（因为读的是同一张表）
// —— 所以这里必须额外钉"面自己记账"这一条：注册后 owner 归属正确、
// 且非槽工具不会被混进来。
func TestSlotToolsOwnedAndScopedByDevice(t *testing.T) {
	d := &Device{tools: kit.NewToolRegistry()}

	err := d.RegisterExtSlot("main", []registry.Tool{{
		Name:        "probe_slot_tool",
		Description: "槽工具探针",
		Side:        registry.SideChild,
		Handle:      func(registry.ToolCtx, api.ToolCall) string { return "ok" },
	}})
	if err != nil {
		t.Fatalf("RegisterExtSlot: %v", err)
	}

	// ① 归属由调用方给（device 不知道谁是主 agent）。
	all := registry.ToolsFor(registry.SideChild)
	var got *registry.Tool
	for i := range all {
		if all[i].Name == "probe_slot_tool" {
			got = &all[i]
			break
		}
	}
	if got == nil {
		t.Fatal("★ 注册后全局表里没有该工具 —— 写入口没落到真实表")
	}
	if got.Owner != "main" {
		t.Fatalf("★ 归属 = %q，要 main（device 必须按调用方给的 owner 记账）", got.Owner)
	}
	if !got.Slot {
		t.Fatal("★ 没有标记 Slot —— 它会被当成内核族/插件工具混进别的算定路径")
	}

	// ② 面的算定清单必须含它，且**只含槽工具**。
	child := d.VirtualDevice("kid", true, nil)
	found := false
	for _, st := range child.SlotTools() {
		if !st.Slot {
			t.Fatalf("★ SlotTools() 混进了非槽工具 %q", st.Name)
		}
		if st.Name == "probe_slot_tool" {
			found = true
		}
	}
	if !found {
		t.Fatal("★ 子实例的 SlotTools() 里没有该槽工具 —— 面没把它算进来")
	}

	// ③ 内核族工具**不**出现在槽工具清单里（两条判据不能混）。
	for _, st := range child.SlotTools() {
		if st.Name == "admin_child" || st.Name == "input_channels" {
			t.Fatalf("★ 槽工具清单里出现了内核族工具 %q", st.Name)
		}
	}
}

// 槽工具**不按 owner 裁**（owner 是 agent id，不是插件名）。
//
// ★ 这条拦的是我自己写错的一版：最初用 `pluginAllowed(t.Owner)` 判可见性，
//
//	而槽工具的 Owner 是**交出它的 agent id**（如 "main"），不是插件名 ——
//	拿 agent id 去查插件表永远查不到 ⇒ **槽工具全部消失**。
//
//	实测形态：`graph_recall` 在子侧渲染清单里彻底不见了。
//	真机日志：`registered 2 extension slot tool(s) (no device face)`。
//
// 正确分工：
//
//	device     按 **side** 粗筛（槽工具是 SideAny/SideChild，两侧都可能）
//	渲染出口   `FilterToolDefsForRender` 按**本实例三档**细筛
//	           —— 那才是「创建参数划定暴露范围」（docs §6.2 规则 3）的落点
//
// 所以本判据钉：**给了 owner=某 agent id 的槽工具，子实例照样能拿到**。
func TestSlotToolsNotFilteredByOwner(t *testing.T) {
	d := &Device{tools: kit.NewToolRegistry()}

	if err := d.RegisterExtSlot("main", []registry.Tool{{
		Name:        "slot_owned_by_main",
		Description: "归属 main（agent id，不是插件名）的槽工具",
		Side:        registry.SideChild,
		Handle:      func(registry.ToolCtx, api.ToolCall) string { return "ok" },
	}}); err != nil {
		t.Fatalf("RegisterExtSlot: %v", err)
	}

	// 生产形态：子实例有真实插件视图，且插件表里**没有** "main" 这个插件。
	plg := plugin.NewRegistry()
	plg.SetGrant("kid", plugin.Grant{AllowPlugins: []string{"knowledge"}})
	view := &DeviceView{
		agentID: "kid",
		isChild: true,
		owner:   d,
		plugins: plg.VirtualPlugins("kid", false),
	}

	found := false
	for _, st := range view.SlotTools() {
		if st.Name == "slot_owned_by_main" {
			found = true
		}
	}
	if !found {
		t.Fatal("★ 槽工具被 owner 裁掉了 —— owner 是 agent id，不是插件名，" +
			"用它查插件表必然查不到（实测：graph_recall 从子侧消失）")
	}
}
