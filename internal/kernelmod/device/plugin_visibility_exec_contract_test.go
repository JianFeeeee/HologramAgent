package device

// plugin_visibility_exec_contract_test.go —— **执行面与渲染面同一把尺**（§7.2）。
//
// # 它钉什么
//
// 这是 device 虚拟化的**最后一米**，也是本轮抓到的最严重的反向形态：
//
//	渲染  computePluginTools → pluginAllowed(归属)  ⇒ 不可见插件的工具**看不见**
//	执行  dispatch           → 全局工具表           ⇒ 直接点名**调得了**
//
// 后果：`deny_plugins:["cli"]` 的实例 —— 模型在工具表里找不到 cli 的工具，
// 但如果它（从历史、从 skill 说明、或纯粹猜名字）点名调一次，执行链照跑。
// 授权在渲染面生效、在执行面失效。
//
// # 为什么判据必须"直接点名"而不是"看工具表"
//
// 只断言"工具表里没有它"是**假判据**：那条在渲染侧早就绿了，
// 而缺陷恰恰是"表里没有但它还能跑"。所以这里绕过工具表，直接给执行链
// 一个明确的名字。

import (
	"strings"
	"testing"

	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	sdkpkg "github.com/JianFeeeee/HologramAgent/internal/sdk"
)

// visHandle 是最小实例句柄：只回答身份与插件可见性。
//
// ★ 嵌入真实接口的零值意味着一片 nil 方法 —— 本判据只走 dispatch 的
// 插件分支（在那之前不需要阶段/取消/归档），所以够用。
type visHandle struct {
	agentAPI.AgentHandle
	id     string
	hidden map[string]bool
}

func (h *visHandle) AgentID() string { return h.id }
func (h *visHandle) IsChild() bool   { return false }
func (h *visHandle) PluginVisible(p string) bool {
	return !h.hidden[p]
}

// TestInvisiblePluginToolIsDeniedAtExecution：不可见插件的工具**点名也调不了**。
func TestInvisiblePluginToolIsDeniedAtExecution(t *testing.T) {
	tr := kit.NewToolRegistry()
	called := false
	if err := tr.RegisterTool("cmd_run", sdkpkg.ToolDef{
		Name: "cmd_run", Plugin: "cli",
	}, func(args map[string]interface{}) (interface{}, error) {
		called = true
		return "should not run", nil
	}); err != nil {
		t.Fatalf("RegisterTool: %v", err)
	}

	deps := &ExecDeps{Tools: toolAccess{tr}}
	h := &visHandle{id: "agent-x", hidden: map[string]bool{"cli": true}}

	out := dispatch(t.Context(), deps, h, nil, agentAPI.ToolCall{Name: "cmd_run"})
	if called {
		t.Fatal("★ 不可见插件的工具被执行了 —— 渲染面裁了、执行面没裁" +
			"（deny_plugins 形同虚设：看不见但调得了）")
	}
	if !out.Denied {
		t.Fatalf("★ 未标记 Denied（调用方无法区分「被授权拒」与「执行失败」）: %q", out.Text)
	}
	if !strings.Contains(out.Text, "not available to this agent") {
		t.Fatalf("拒绝理由不指向实例授权: %q", out.Text)
	}
}

// TestVisiblePluginToolStillRuns：对照组。
//
// ★ 必须有一条：否则"所有插件工具都拒绝"也能让上面那条绿 ——
// 那是把门禁写成死闸（插件工具全废），判据看不出差别。
func TestVisiblePluginToolStillRuns(t *testing.T) {
	tr := kit.NewToolRegistry()
	if err := tr.RegisterTool("cmd_run", sdkpkg.ToolDef{
		Name: "cmd_run", Plugin: "cli",
	}, func(args map[string]interface{}) (interface{}, error) {
		return "ran", nil
	}); err != nil {
		t.Fatalf("RegisterTool: %v", err)
	}

	deps := &ExecDeps{Tools: toolAccess{tr}}
	h := &visHandle{id: "agent-x"} // 无 hidden ⇒ 全可见

	out := dispatch(t.Context(), deps, h, nil, agentAPI.ToolCall{Name: "cmd_run"})
	if out.Denied {
		t.Fatalf("★ 可见插件的工具被拒了 —— 门禁写成了死闸（插件工具全废）: %q", out.Text)
	}
}

// TestOwnerlessToolAlwaysRuns：无归属（内核自身注册）的工具恒可见。
//
// ★ 归属为空不是"未知"，是**内核自己的**（见 registry.Tool.Owner 的注释）。
// 若把它也按插件裁，内核族工具会整块消失。
func TestOwnerlessToolAlwaysRuns(t *testing.T) {
	tr := kit.NewToolRegistry()
	if err := tr.RegisterTool("kernel_tool", sdkpkg.ToolDef{
		Name: "kernel_tool", // Owner 空
	}, func(args map[string]interface{}) (interface{}, error) {
		return "ran", nil
	}); err != nil {
		t.Fatalf("RegisterTool: %v", err)
	}

	deps := &ExecDeps{Tools: toolAccess{tr}}
	h := &visHandle{id: "agent-x", hidden: map[string]bool{"cli": true}}

	out := dispatch(t.Context(), deps, h, nil, agentAPI.ToolCall{Name: "kernel_tool"})
	if out.Denied {
		t.Fatalf("★ 无归属工具被当成插件工具裁掉了（内核族会整块消失）: %q", out.Text)
	}
}
