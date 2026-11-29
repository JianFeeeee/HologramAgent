package test

// facts_at_mount_contract_test.go —— **记录表晚到也必须落事实**（§7.1）。
//
// # 它钉什么
//
// 授权事实的登记有两个时机，缺一即失效：
//
//	`New`            表已在 AgentConfig 里（根实例：装配点直接传）
//	`MountSurface`   表**此刻**才到手（子实例：父在构造收尾才挂上来）
//
// 只在 `New` 里登记 ⇒ 子实例一条记录都没有 ⇒
//
//	security  判档位读不到 Facts（fail-open）
//	plghost   `GrantOf = Facts ∪ 运行期` 读到空档 ⇒ 七档全无效
//	device    `ParentOf` 查不到 ⇒ 父划通道给子被拒
//
// 而创建动作**返回成功** —— 本轮实测就是这个形态：
// `allowed_plugins: "skillmgr"` 落到 AgentConfig 了，但表里是空，
// 于是执行面门禁 `visible` 恒 true（放行）。
//
// # 为什么判据要"先 New 后 MountSurface"
//
// 那正是子实例的真实路径（resident / rtchild / worker 都是这么造的）。
// 一次性给全（New 时就带表）只能验到根实例那条路。

import (
	"testing"

	"github.com/JianFeeeee/HologramAgent/internal/agent/agent"
	"github.com/JianFeeeee/HologramAgent/internal/agent/agentreg"
)

// TestFactsRecordedWhenRegistryArrivesAfterNew：表晚到 ⇒ MountSurface 补登记。
func TestFactsRecordedWhenRegistryArrivesAfterNew(t *testing.T) {
	// ① 构造期**没有**表（子实例的真实形态）。
	a := agent.New(agent.AgentConfig{
		ID:             "late-probe",
		ParentID:       "parent-x",
		DataDir:        t.TempDir(),
		AllowedPlugins: []string{"skillmgr"},
		AddTools:       []string{"cmd_*"},
		DenyTools:      []string{"write_file"},
	})
	if a == nil {
		t.Fatal("agent.New 返回 nil")
	}

	// ② 表在构造之后才到（父把它挂上来）。
	reg := agentreg.New()
	a.MountSurface(nil, nil, nil, reg, "", nil)

	// ③ 七档必须已在表里。
	facts, ok := reg.Facts("late-probe")
	if !ok {
		t.Fatal("★ MountSurface 之后表里仍没有记录 —— 子实例的授权事实一条都没落" +
			"（§7.1 的第一环断：security / plghost / device 全部读空档）")
	}
	if len(facts.AllowedPlugins) != 1 || facts.AllowedPlugins[0] != "skillmgr" {
		t.Fatalf("★ AllowedPlugins 没落表: %v（父声明了、判定看不见）", facts.AllowedPlugins)
	}
	if len(facts.AddTools) != 1 || facts.AddTools[0] != "cmd_*" {
		t.Fatalf("★ AddTools 没落表: %v", facts.AddTools)
	}
	if len(facts.DenyTools) != 1 || facts.DenyTools[0] != "write_file" {
		t.Fatalf("★ DenyTools 没落表: %v", facts.DenyTools)
	}

	// ④ 父关系也要在（device 的"划给子"门禁靠它）。
	if pid, ok := reg.ParentOf("late-probe"); !ok || pid != "parent-x" {
		t.Fatalf("★ ParentOf = (%q,%v)，要 (\"parent-x\",true)", pid, ok)
	}
}

// TestFactsRecordedAtNewWhenRegistryProvided：表在构造期给 ⇒ 构造时即落。
//
// ★ 对照必需：否则"只在 MountSurface 登记"也能让上一条绿，
// 而根实例在 New→MountSurface 之间的窗口里没有事实（判据/独立工具就在那窗口跑）。
func TestFactsRecordedAtNewWhenRegistryProvided(t *testing.T) {
	reg := agentreg.New()
	agent.New(agent.AgentConfig{
		ID:      "early-probe",
		DataDir: t.TempDir(),
		Agents:  reg,
	})
	if _, ok := reg.Facts("early-probe"); !ok {
		t.Fatal("★ 构造期给了表却没登记 —— 根实例在 MountSurface 之前没有授权事实")
	}
}
