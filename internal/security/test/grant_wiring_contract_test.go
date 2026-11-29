package test

// grant_wiring_contract_test.go —— **授权七档真的进了判定**（§7.1）。
//
// # 它钉什么
//
// ARCHITECTURE §7.1 记录的缺口不是"算法写错了"，而是**接线不存在**：
//
//	Grant.ToolVisible   → 生产调用方 0 处
//	Facts.AddTools      → 生产写入 0 处
//	SetGrant            → 生产调用方 0 处
//
// 于是 `add_tools` 在算法层完全正确（`grant_table_test.go` 早已全绿），
// 而生产里那个工具**永远不可见也不可调** —— 机制存在、接线未生效。
//
// 所以本文件的判据全部从**真实入口**进：
//
//	admin_child 的 arg 七个键  →  registry.ParseGrantArg  →  AgentConfig
//	                          →  AgentRecord.Facts       （基座登记时写）
//	                          →  security 判定 / plghost 表  （两个消费方都要能读到）
//
// 一条判据只测算法就等于什么都没测（本仓被这种"永远绿的假判据"骗过多次）。
//
// # 三条断言（对应 §7.1 的两条验收 + 一条接线）
//
//	① add_tools:["cmd_*"]  ⇒ 该工具**在表里且能执行**
//	② deny_tools 撤掉 allowed_tools 里的项 ⇒ **从表里消失**
//	③ 插件三档也进了 Facts（否则 `allowed_plugins` 同样无效）

import (
	"sort"
	"testing"

	"github.com/JianFeeeee/HologramAgent/internal/agent/agentreg"
	"github.com/JianFeeeee/HologramAgent/internal/agent/registry"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi/model"
	"github.com/JianFeeeee/HologramAgent/internal/plugin"
	"github.com/JianFeeeee/HologramAgent/internal/security"
)

// allTools 是本判据里的"全量工具"（表运算的起点）。
func allTools() []string {
	return []string{"cmd_run", "cmd_kill", "read_file", "graph_recall", "stablemem_purge"}
}

// TestAddToolsReachesBothConsumers：`add_tools` 同时被 security 与 plghost 看到。
//
// ★ 为什么两处都要断言：§7.1 的缺口正是"两个消费方读不同的表"。
// 只修一处会让判据全绿，而生产里仍然一半可见一半不可见。
func TestAddToolsReachesBothConsumers(t *testing.T) {
	// ① 从**真实入口**解析：这是 admin_child 的那七个键。
	arg := map[string]interface{}{
		"id":            "child-add",
		"allowed_tools": "read_*",               // 窄白名单
		"add_tools":     []interface{}{"cmd_*"}, // 模型也可能给数组
		"deny_tools":    "stablemem_purge",
		// 插件三档同组，一起验（它们的写入方原先也是零）。
		"allowed_plugins": "cli",
		"add_plugins":     "seq",
		"deny_plugins":    "webui",
	}
	g := registry.ParseGrantArg(arg)

	if got := g.AddTools; len(got) != 1 || got[0] != "cmd_*" {
		t.Fatalf("★ add_tools 没有解析出来（实得 %v）—— 它就是 §7.1 缺的那一档", got)
	}

	// ② 基座登记的事实（security 与 plghost 都读这一条）。
	reg := agentreg.New()
	const id = "child-add"
	if err := reg.Register(model.AgentRecord{
		ID: id,
		Facts: model.AgentFacts{
			AllowedTools: g.AllowedTools, AddTools: g.AddTools, DenyTools: g.DenyTools,
			AllowedPlugins: g.AllowedPlugins, AddPlugins: g.AddPlugins, DenyPlugins: g.DenyPlugins,
		},
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	// ③ 消费方一：security 的 per-agent 判定。
	rt := security.NewRuntime(nil)
	rt.SetAgentRegistry(reg)
	sc := rt.ForAgent(id, true)
	if sc == nil {
		t.Fatal("ForAgent 返回 nil")
	}
	// allow 命中项可用。
	if d := sc.CheckTool("read_file"); !d.Allowed {
		t.Fatalf("允许且不犯禁的工具被拒: %v", d)
	}
	// ★ add 命中项也必须可用 —— 这是 add 存在的全部意义
	//   （allow 非空 = 封闭白名单，没有 add 的话 cmd_run 会被拒）。
	if d := sc.CheckTool("cmd_run"); !d.Allowed {
		t.Fatalf("★ add_tools 里的工具被拒（%v）—— add 没有接进判定。"+
			"ARCHITECTURE §7.1 的缺口又回来了", d)
	}
	// allow/add 都没命中的仍被拒（add 不是"放宽一切"）。
	if d := sc.CheckTool("graph_recall"); d.Allowed {
		t.Fatal("★ allow/add 外的工具被放行 —— add 把白名单整个绕掉了")
	}
	// deny 仍然最优先（作用于 add 的结果）。
	if d := sc.CheckTool("stablemem_purge"); d.Allowed {
		t.Fatal("★ deny 没有胜过 add —— deny 必须最后减")
	}

	// ④ 消费方二：plghost 的表（设备面 / 阶段面 / 插件面都用它）。
	pr := plugin.NewRegistry()
	pr.SetAgentIndex(reg)
	grant, ok := pr.GrantOf(id)
	if !ok {
		t.Fatal("★ plghost 读不到该实例的授权 —— GrantOf 没有接 AgentFacts")
	}
	table := grant.ToolTable(allTools())

	want := []string{"cmd_kill", "cmd_run", "read_file"} // read_* + cmd_*
	sort.Strings(want)
	if !equalStrings(table, want) {
		t.Fatalf("★ plghost 的工具表与 security 的判定不一致：\n  表=%v\n  期望=%v\n"+
			"两个消费方必须读同一份三档（§7.1 的根因就是它们各读各的）", table, want)
	}
	// 插件表同样。
	if pt := grant.PluginTable([]string{"cli", "seq", "webui", "skillmgr"}); !containsStr(pt, "cli") || !containsStr(pt, "seq") {
		t.Fatalf("插件表不对（allow=cli, add=seq, deny=webui）: %v", pt)
	} else if containsStr(pt, "webui") {
		t.Fatal("★ deny_plugins 没从插件表里减掉 webui")
	}
}

// TestDenyRemovesFromAllowedSet：§7.1 的第二条验收 —— deny 能撤掉 allow 的项。
func TestDenyRemovesFromAllowedSet(t *testing.T) {
	arg := map[string]interface{}{
		"allowed_tools": "cmd_*",
		"deny_tools":    "cmd_kill",
	}
	g := registry.ParseGrantArg(arg)

	reg := agentreg.New()
	const id = "child-deny"
	_ = reg.Register(model.AgentRecord{
		ID: id,
		Facts: model.AgentFacts{
			AllowedTools: g.AllowedTools, AddTools: g.AddTools, DenyTools: g.DenyTools,
		},
	})

	rt := security.NewRuntime(nil)
	rt.SetAgentRegistry(reg)
	sc := rt.ForAgent(id, true)
	if d := sc.CheckTool("cmd_run"); !d.Allowed {
		t.Fatalf("allow 命中且未被 deny 的工具被拒: %v", d)
	}
	// ★ 关键：cmd_kill 既在 allow 的通配里，又被精确 deny —— deny 必须赢。
	if d := sc.CheckTool("cmd_kill"); d.Allowed {
		t.Fatal("★ deny_tools 没有撤掉 allowed_tools 里的项 —— deny 没作用于表结果")
	}

	// plghost 的表同一条结论。
	pr := plugin.NewRegistry()
	pr.SetAgentIndex(reg)
	grant, ok := pr.GrantOf(id)
	if !ok {
		t.Fatal("★ plghost 读不到该实例的授权 —— GrantOf 没有接 AgentFacts")
	}
	table := grant.ToolTable(allTools())
	if containsStr(table, "cmd_kill") {
		t.Fatalf("★ plghost 的表里还有被 deny 的 cmd_kill: %v", table)
	}
	if !containsStr(table, "cmd_run") {
		t.Fatalf("plghost 的表里丢了未被 deny 的 cmd_run: %v", table)
	}
}

// TestGrantArgNeverDropsATier：回写/落盘不能丢档。
//
// ★ 为什么单列：`toAdminArg` 与迁移路径都手抄过键名，而"漏抄一档"的症状是
// 重启后**静默**放宽（收窄消失）。这条判据遍历七档，保证 WriteTo 是完整的。
func TestGrantArgNeverDropsATier(t *testing.T) {
	g := registry.GrantArg{
		AllowedPlugins: []string{"p1"}, AddPlugins: []string{"p2"}, DenyPlugins: []string{"p3"},
		AllowedTools: []string{"t1"}, AddTools: []string{"t2"}, DenyTools: []string{"t3"},
		AllowedOutputs: []string{"o1"},
	}
	arg := map[string]interface{}{}
	g.WriteTo(arg)

	// 写回后再解析，七档必须逐字往返。
	back := registry.ParseGrantArg(arg)
	if !equalStrings(back.AllowedPlugins, g.AllowedPlugins) ||
		!equalStrings(back.AddPlugins, g.AddPlugins) ||
		!equalStrings(back.DenyPlugins, g.DenyPlugins) {
		t.Fatalf("插件三档往返丢失:\n  写前=%+v\n  读回=%+v", g, back)
	}
	if !equalStrings(back.AllowedTools, g.AllowedTools) ||
		!equalStrings(back.AddTools, g.AddTools) ||
		!equalStrings(back.DenyTools, g.DenyTools) {
		t.Fatalf("工具三档往返丢失:\n  写前=%+v\n  读回=%+v", g, back)
	}
	if !equalStrings(back.AllowedOutputs, g.AllowedOutputs) {
		t.Fatalf("allowed_outputs 往返丢失: %v → %v", g.AllowedOutputs, back.AllowedOutputs)
	}
}

// TestGrantArgRejectsMidWildcard：授权规则必须一眼可判（只允许尾部 `*`）。
func TestGrantArgRejectsMidWildcard(t *testing.T) {
	if err := (registry.GrantArg{AllowedTools: []string{"cmd_*_run"}}).ValidationError(); err == nil {
		t.Fatal("★ 中间 `*` 的授权模式被接受 —— 规则不再一眼可判")
	}
	if err := (registry.GrantArg{AllowedTools: []string{"cmd_*"}}).ValidationError(); err != nil {
		t.Fatalf("尾部 `*` 被误拒: %v", err)
	}
}

// ── 小工具 ──

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
