package test

// skill_ownership_contract_test.go —— **skill 归属与按实例裁剪**（§7.2）。
//
// # 它钉什么
//
// ARCHITECTURE §7.2 记的缺口是：发布方一直带 `from_plugin`，而订阅方
// **只读 path、把归属丢了**。于是"禁用插件 P ⇒ 它的 skill 不可见"缺
// 数据基础 —— 只能全量展示。
//
// 本判据全部走**真实生产路径**，不为测试造任何口子：
//
//	真实 skillmgr.Start(PluginSDK)      ← 生产装配
//	真实 kit.ToolRegistry 注册的工具    ← 生产注册面
//	真实 ExecuteToolCtx(..., callerAgent)  ← 生产执行链（含调用方身份旁路）
//	真实 PromptSections 注册表          ← 生产声明面
//
// # 三档语义
//
//	skill 无归属（用户直接放的）  ⇒ 永远可见
//	skill 有归属且源插件可见      ⇒ 可见
//	skill 有归属且源插件不可见    ⇒ **不可见**
//
// # 最重要的一条
//
// 判定必须在**内核侧**，插件只问不判。判据注入一个记录“被问过谁”的
// 询问口 —— 它既验证结果，也验证“插件确实问了内核”。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	"github.com/JianFeeeee/HologramAgent/internal/events"
	"github.com/JianFeeeee/HologramAgent/internal/plugins/skillmgr"
	"github.com/JianFeeeee/HologramAgent/internal/promptsec"
	sdkpkg "github.com/JianFeeeee/HologramAgent/internal/sdk"
)

// visProbe 是**内核判定**的替身：记录被问过谁，并按预设返回**插件表**。
//
// ★ 2026-11-28（用户纠正）：接口从 "P 可见吗" 改成 "给本实例的插件表"。
//
//	判据因此能钉住"插件确实拿到了整张表"，而不只是“问对了一个名字”。
type visProbe struct {
	mu     sync.Mutex
	hidden map[string]bool
	all    []string // 全量插件名（表运算的起点）
	asked  []string // 被问过的 agentID
}

func newVisProbe(hidden ...string) *visProbe {
	p := &visProbe{hidden: map[string]bool{}, all: []string{"cli", "seq", "skillmgr"}}
	for _, h := range hidden {
		p.hidden[h] = true
	}
	return p
}

// PluginsAt 返回该实例可见的插件表（按 hidden 裁）。
func (p *visProbe) PluginsAt(agentID string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, agentID)
	out := make([]string, 0, len(p.all))
	for _, n := range p.all {
		if !p.hidden[n] {
			out = append(out, n)
		}
	}
	return out
}

// PluginMgrFor 满足 SourceVisibility 的第二半：本轮不验实例级写门禁
// （那条由 plugin/test 的 engine 判据钉），返回 nil 即"本判据不用管理面"。
func (p *visProbe) PluginMgrFor(agentID string, writable bool) sdkpkg.PluginManager {
	return nil
}

func (p *visProbe) wasAsked(agentID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, a := range p.asked {
		if a == agentID {
			return true
		}
	}
	return false
}

// skillDir 在 dir 下建 skill 目录，返回其路径。
func skillDir(t *testing.T, dir, name, desc string) string {
	t.Helper()
	d := filepath.Join(dir, name)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "# " + name + "\n\n" + desc + "\n"
	if err := os.WriteFile(filepath.Join(d, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return d
}

// harness 是一套**生产形态**的 skillmgr（真 SDK + 真工具表 + 真注册表 + 真总线）。
type harness struct {
	p     *skillmgr.Plugin
	tools *kit.ToolRegistry
	reg   *promptsec.Registry
	probe *visProbe
	bus   *events.Bus
}

func newHarness(t *testing.T, dir string, probe *visProbe) *harness {
	t.Helper()
	tools := kit.NewToolRegistry()
	reg := promptsec.NewRegistry()
	bus := events.NewBus()
	p := skillmgr.New("skillmgr-under-test", dir)
	s := sdkpkg.New("skillmgr-under-test", sdkpkg.SDKConfig{
		RegTool:        tools.RegisterTool,
		PromptSections: reg,
		EventBus:       bus,
		SourceVis:      probe,
	})
	if err := p.Start(s); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = p.Stop() })
	return &harness{p: p, tools: tools, reg: reg, probe: probe, bus: bus}
}

// call 走**生产执行链**调一个 skill 工具，带调用方身份。
func (h *harness) call(t *testing.T, callerAgent, tool string, args map[string]interface{}) string {
	t.Helper()
	out, err := h.tools.ExecuteToolCtx(t.Context(), tool, args, callerAgent)
	if err != nil {
		// 工具用 error 表达"不存在/失败"（skill_info 不可见即此形态）。
		return err.Error()
	}
	if s, ok := out.(string); ok {
		return s
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// moveSkill 用**真实移交事件**把一条 skill 登记进 skillmgr。
//
// 发布方在生产里是 pluginmgr / builtin_skill，它们都带 `from_plugin`。
// 这里直接调用插件对外的 Publish 面（生产同一套总线，不是测试钩子）。
func (h *harness) moveSkill(t *testing.T, path, fromPlugin string) {
	t.Helper()
	h.bus.Publish(&events.Event{
		Type:   events.EventSkillDetected,
		Source: "pluginmgr",
		Payload: map[string]interface{}{
			"path":        path,
			"from_plugin": fromPlugin,
		},
	})
}

// TestOwnedSkillHiddenWhenSourcePluginInvisible：§7.2 的主验收。
func TestOwnedSkillHiddenWhenSourcePluginInvisible(t *testing.T) {
	dir := t.TempDir()
	cliPath := skillDir(t, dir, "cli-tools", "cli 的用法。")
	skillDir(t, dir, "my-own", "我自己的流程。")

	h := newHarness(t, dir, newVisProbe("cli")) // cli 不可见
	h.moveSkill(t, cliPath, "cli")

	out := h.call(t, "agent-x", "skill_list", nil)
	if strings.Contains(out, "cli-tools") {
		t.Fatalf("★ 禁了 cli，它的 skill 仍在 skill_list 结果里:\n%s\n（§7.2 的缺口又回来了）", out)
	}
	if !strings.Contains(out, "my-own") {
		t.Fatalf("★ 无归属的 skill 被误裁掉:\n%s", out)
	}
	// 插件必须**问过内核**（不许自己判）。
	if !h.probe.wasAsked("agent-x") {
		t.Fatal("★ 插件没有向内核要插件表 —— 它在自己判（两份判定必然漂移）")
	}

	// 索引：cli 那段不能把 cli-tools 带给模型。
	for _, sec := range h.reg.Snapshot() {
		if strings.Contains(sec.Content, "cli-tools") && len(sec.SourcePlugins) > 0 {
			// 有归属的段：内核渲染时会按实例裁，段本身报对来源即可。
			if sec.SourcePlugins[0] != "cli" {
				t.Fatalf("段 %q 的来源报错了: %v", sec.Section, sec.SourcePlugins)
			}
		}
	}
}

// TestOwnedSkillVisibleWhenSourcePluginVisible：对照组（源插件可见 ⇒ 不裁）。
func TestOwnedSkillVisibleWhenSourcePluginVisible(t *testing.T) {
	dir := t.TempDir()
	seqPath := skillDir(t, dir, "seq-tools", "seq 的用法。")

	h := newHarness(t, dir, newVisProbe())
	h.moveSkill(t, seqPath, "seq")

	out := h.call(t, "agent-x", "skill_list", nil)
	if !strings.Contains(out, "seq-tools") {
		t.Fatalf("★ 源插件可见，它的 skill 却被裁掉了:\n%s", out)
	}
	if !h.probe.wasAsked("agent-x") {
		t.Fatal("★ 没有向内核要插件表 —— 归属可能根本没记下来")
	}
}

// TestSkillIndexSplitsBySourcePlugin：索引必须**按来源分段**并报 SourcePlugins。
//
// ★ 为何必须分段：一整段只能整体保留/整体剔除，表达不了"禁了 cli
// 但 seq 还在"。内核不解析技能索引的文本格式 —— 那会让插件的内容格式
// 变成内核契约。
func TestSkillIndexSplitsBySourcePlugin(t *testing.T) {
	dir := t.TempDir()
	cliPath := skillDir(t, dir, "cli-tools", "cli 的用法。")
	seqPath := skillDir(t, dir, "seq-tools", "seq 的用法。")

	h := newHarness(t, dir, newVisProbe())
	h.moveSkill(t, cliPath, "cli")
	h.moveSkill(t, seqPath, "seq")

	bySource := map[string]string{}
	for _, sec := range h.reg.Snapshot() {
		switch {
		case len(sec.SourcePlugins) == 1 && sec.SourcePlugins[0] == "cli":
			bySource["cli"] = sec.Section
		case len(sec.SourcePlugins) == 1 && sec.SourcePlugins[0] == "seq":
			bySource["seq"] = sec.Section
		}
	}
	if bySource["cli"] == "" || bySource["seq"] == "" {
		var all []string
		for _, sec := range h.reg.Snapshot() {
			all = append(all, fmt.Sprintf("%s(=%v)", sec.Section, sec.SourcePlugins))
		}
		t.Fatalf("★ 索引没有按来源分段（cli=%q seq=%q）——\n  已声明: %v\n"+
			"  整段声明时内核只能整段取舍：禁一个插件会连带别的插件的 skill 一起消失",
			bySource["cli"], bySource["seq"], all)
	}
}
