package test

import (
	"testing"

	"github.com/JianFeeeee/HologramAgent/internal/agent/agent"
	"github.com/JianFeeeee/HologramAgent/internal/agent/agentreg"
)

// §7.1 接线判据：**Facts 必须在构造期落进记录表**。
//
// ★ 这条拦的是一个真实缺陷（2026-11-28 真内核 e2e 抓到，不是推演）：
//
//	`AgentConfig.Agents` 字段**根本不存在**（只有一段"必须进 AgentConfig"的注释），
//	于是 `agent.New` 内部的登记调用拿到的是 `a.agents == nil` 与
//	`Gate().Registry() == nil`（Gate 在 MountSurface 之后才挂）⇒ **登记被静默跳过**。
//
// 后果（两条，都是生产级）：
//
//	· device 判"目标是不是我的子"读 `ParentOf` ⇒ 查不到 ⇒ **父划给子被拒**，
//	  resident/rtchild 创建全部失败；
//	· security 的 per-agent 授权档位读不到子的 allow/add/deny ⇒ 子不受限。
//
// 为什么以前的判据没拦住：它们手动 `SetAgentsRegistry(reg)` 之后再断言，
// 而生产构造点（resident / rtchild / worker / agenttype / root）**没人传**。
// 判据必须在**构造期**观测，不能事后补挂。
func TestFactsRecordedAtConstruction(t *testing.T) {
	reg := agentreg.New()

	a := agent.New(agent.AgentConfig{
		ID:             "constructor-probe",
		ParentID:       "parent-x",
		DataDir:        t.TempDir(),
		Agents:         reg, // ★ 就是这一行：构造期传入
		AllowedTools:   []string{"tool_a"},
		AddTools:       []string{"tool_b"},
		DenyTools:      []string{"tool_c"},
		AllowedPlugins: []string{"plug_a"},
		AddPlugins:     []string{"plug_b"},
		DenyPlugins:    []string{"plug_c"},
		AllowedOutputs: []string{"out_a"},
	})
	if a == nil {
		t.Fatal("agent.New 返回 nil")
	}

	// ① 记录必须存在，且父关系正确（device 的通道门禁靠它）。
	parent, ok := reg.ParentOf("constructor-probe")
	if !ok || parent != "parent-x" {
		t.Fatalf("★ 构造期没有登记记录：ParentOf = (%q,%v)，要 (\"parent-x\",true)\n"+
			"   ⇒ device 无法判\"目标是不是我的子\" ⇒ 父划给子会被拒",
			parent, ok)
	}

	facts, ok := reg.Facts("constructor-probe")
	if !ok {
		t.Fatal("★ 有记录但读不出 Facts")
	}

	// ② 七个授权档位必须**全部**落表（少任何一档 = 那一档在生产上无效）。
	check := func(name string, got, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("★ Facts.%s = %v，要 %v —— 这一档没接线", name, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("★ Facts.%s = %v，要 %v", name, got, want)
			}
		}
	}
	check("AllowedTools", facts.AllowedTools, []string{"tool_a"})
	check("AddTools", facts.AddTools, []string{"tool_b"})
	check("DenyTools", facts.DenyTools, []string{"tool_c"})
	check("AllowedPlugins", facts.AllowedPlugins, []string{"plug_a"})
	check("AddPlugins", facts.AddPlugins, []string{"plug_b"})
	check("DenyPlugins", facts.DenyPlugins, []string{"plug_c"})
	check("AllowedOutputs", facts.AllowedOutputs, []string{"out_a"})
}
