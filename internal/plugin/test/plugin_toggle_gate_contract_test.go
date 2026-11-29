package test

// plugin_toggle_gate_contract_test.go —— **启停必须经虚拟插件管理器**（§7.2）。
//
// # 它钉什么
//
// 改造前的实测形态：
//
//	sdk.PluginMgr() 返回**裸 plghost** ⇒ plugin_start/stop/disable/enable
//	四个工具直连全局状态 ⇒ **子实例也能停掉全局插件**，没有任何门禁。
//
// 而虚拟插件管理器对**重载**是有门禁的（`writable` + `visible`），
// 对启停却一道都没有 —— 因为它压根不在 `PluginHost` 接口里。
//
// # 两条道路（用户裁定 2026-11-28「保留两条道路」）
//
//	PluginMgr()            进程级：这个内核装了什么（只读：List/Dir/Metas）
//	PluginMgrFor(agentID)  实例级：**谁能改什么**（启停 ⇒ 过门禁）
//
// 本判据只钉**实例级那条路**的门禁语义。
//
// # 为什么必须能红
//
// 若门禁写错成"总是放行"，判据第三条会红；若写操作退回裸对象，
// 第一条（子实例被拒）会红。

import (
	"strings"
	"testing"

	"github.com/JianFeeeee/HologramAgent/internal/plugin"
	sdkpkg "github.com/JianFeeeee/HologramAgent/internal/sdk"
)

// TestToggleRequiresWritableView：**只读视图**（子实例）的启停必须被拒。
//
// ★ 为什么这是最重要的那条：改造前子实例能停掉全局插件，
// 父和别的实例一起受影响，而调用者以为只是"停了自己那份"。
func TestToggleRequiresWritableView(t *testing.T) {
	r := plugin.NewRegistry()

	// writable=false ⇒ 子实例视角
	readonly := r.VirtualPlugins("child-1", false)
	if readonly == nil {
		t.Fatal("VirtualPlugins 返回 nil")
	}

	for _, tc := range []struct {
		name string
		call func() error
	}{
		{"StopPlugin", func() error { return readonly.StopPlugin("cli") }},
		{"StartPlugin", func() error { return readonly.StartPlugin("cli") }},
		{"DisablePlugin", func() error { return readonly.DisablePlugin("cli", "agent") }},
		{"EnablePlugin", func() error { return readonly.EnablePlugin("cli") }},
	} {
		err := tc.call()
		if err == nil {
			t.Fatalf("★ 只读视图（子实例）的 %s 被放行了 —— "+
				"子能停掉全局插件，而父无从知道（§7.2 的越权缺口）", tc.name)
		}
		if !strings.Contains(err.Error(), "主 agent") {
			t.Fatalf("%s 的拒绝文案不可执行（应说明需要主 agent 权限）: %v", tc.name, err)
		}
	}
}

// TestToggleRejectsInvisiblePlugin：可写视图也不能动**不可见**的插件。
//
// 语义：父给子收窄了插件表，子连"这个插件存在"都不该知道，
// 更不该能停它。拒绝文案同样不能泄露它的存在性。
func TestToggleRejectsInvisiblePlugin(t *testing.T) {
	r := plugin.NewRegistry()
	// 给 agent-x 声明：只允许 seq（cli 不在表里）。
	r.SetGrant("agent-x", plugin.Grant{AllowPlugins: []string{"seq"}})

	writable := r.VirtualPlugins("agent-x", true)
	if writable == nil {
		t.Fatal("VirtualPlugins 返回 nil")
	}

	if err := writable.StopPlugin("cli"); err == nil {
		t.Fatal("★ 不可见的插件被允许启停 —— 收窄没有生效")
	} else if !strings.Contains(err.Error(), "可见范围") {
		t.Fatalf("拒绝文案不对（应说明不在可见范围）: %v", err)
	}

	// 对照：可见的插件**通过门禁**（至于底层是否真的在跑，不是本判据的职责）。
	if err := writable.StopPlugin("seq"); err != nil && strings.Contains(err.Error(), "可见范围") {
		t.Fatalf("可见插件被可见性门禁误拒: %v", err)
	}
}

// TestToggleDoesNotLeakExistence：读查询也不能泄露不可见插件的存在性。
//
// ★ 与 `PluginVisibleGate.Visible` 的同一约定：不可见 ⇒ 报"未处于关闭状态"，
// 与"不存在"不可区分。
func TestToggleDoesNotLeakExistence(t *testing.T) {
	r := plugin.NewRegistry()
	r.SetGrant("agent-x", plugin.Grant{AllowPlugins: []string{"seq"}})
	v := r.VirtualPlugins("agent-x", true)

	if v.IsPluginRuntimeStopped("cli") {
		t.Fatal("★ 不可见插件被报告为\"运行态关闭\" —— 泄露了它的存在")
	}
	if v.IsPluginDisabled("cli") {
		t.Fatal("★ 不可见插件被报告为\"持久禁用\" —— 泄露了它的存在")
	}
}

// TestInstanceLevelDeriverReturnsVirtualView：实例级入口必须给出**虚拟视图**。
//
// ★ 这条钉的是接线而不是语义：`PluginMgrFor` 若返回裸 plghost，
// 上面三条判据全都会静默通过（因为裸对象根本没有门禁）。
func TestInstanceLevelDeriverReturnsVirtualView(t *testing.T) {
	r := plugin.NewRegistry()
	r.SetGrant("agent-x", plugin.Grant{AllowPlugins: []string{"seq"}})

	pm := r.PluginMgrFor("agent-x", true)
	if pm == nil {
		t.Fatal("PluginMgrFor 返回 nil")
	}
	// ★ 必须用**错误文案**判定，不能只看 err == nil：
	//   裸 plghost 在空注册表上也会报"未在运行"，那是 error 但**不是门禁**。
	//   本判据最初就是这么写的 —— 变异验证时它没红（假判据）。
	err := pm.StopPlugin("cli")
	if err == nil {
		t.Fatal("★ 不可见插件的 StopPlugin 被放行 —— 返回的不是虚拟插件管理器")
	}
	if !strings.Contains(err.Error(), "可见范围") {
		t.Fatalf("★ PluginMgrFor 返回的对象没有可见性门禁（错误是 %q）—— "+
			"它很可能是裸 plghost，而不是虚拟插件管理器", err.Error())
	}
}

// 编译期钉住：plghost 必须满足 SDK 的实例级派生口。
var _ sdkpkg.PluginManagerDeriver = (*plugin.Registry)(nil)
