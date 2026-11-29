package test

import (
	"testing"

	"github.com/JianFeeeee/HologramAgent/internal/agent/agent"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	"github.com/JianFeeeee/HologramAgent/internal/agent/registry"
	"github.com/JianFeeeee/HologramAgent/pkg/types"

	// 四个内置类型：import 即触发各自的 init（登记类型 + 在 Initialize 里装钩子）。
	_ "github.com/JianFeeeee/HologramAgent/internal/agent/mainagent"
	_ "github.com/JianFeeeee/HologramAgent/internal/agent/resident"
	_ "github.com/JianFeeeee/HologramAgent/internal/agent/rtchild"
	_ "github.com/JianFeeeee/HologramAgent/internal/agent/worker"
)

// 四类型的**上下文策略必须各自声明**（用户裁定 2026-11-18 / 2026-11-28）。
//
// # 用户裁定原文
//
//	「overflow 里不应该有具体逻辑，它应该是一个预定义的钩子，
//	  各个子 agent 注册这个钩子来定义各自的 overflow 行为」
//
// # 这条拦的真实缺口
//
// 改造前四个类型里只有两个声明了 `OverflowHandler`：
//
//	mainagent  ✓  自己裁（有 OverflowLedger）
//	resident   ✓  自己算水位 → CallParent 上报父（不急裁）
//	rtchild    ✗  裁剪写在 buildRTContext 里**直调**纯函数（绕开钩子）
//	worker     ✗  对上下文**零处理**（连 ContextBudget 都没有）
//
// 后果不是"这两个类型没有策略"，而是**读钩子表的人以为它们没有策略** ——
// 而 rt 明明有滑窗、worker 明明最该防撞窗（它跑最多 30 轮工具循环）。
//
// # 判据形态
//
// 不查源码文本（那是在测"怎么写代码"），而是**跑各自的 Initialize**，
// 再读装好的钩子表 —— 这正是运行期真实生效的那份。
func TestEveryTypeDeclaresContextStrategy(t *testing.T) {
	cases := []struct {
		typ        string
		wantBudget bool
		// why 记录该类型的策略语义，失败时直接告诉读者"它该是什么"。
		why string
	}{
		{"main", true, "策略裁剪型：动态上下文算出的 ContextTokens"},
		{"resident", true, "整窗型：整个模型窗口，撞窗上报父决策"},
		{"rt", true, "整窗型：滑窗裁剪，滑无可滑上报父"},
		{"worker", true, "整窗型：折叠中段（不丢弃，避免重复劳动）"},
	}

	for _, c := range cases {
		t.Run(c.typ, func(t *testing.T) {
			d, ok := registry.Lookup(c.typ)
			if !ok {
				t.Fatalf("类型 %q 未注册（import 没触发 init？）", c.typ)
			}
			if d.Initialize == nil {
				t.Fatalf("类型 %q 没有 Initialize —— 钩子无处装配", c.typ)
			}
			// ★ **一条**装配路径：四个类型都在 `Initialize` 里装钩子。
			//
			// 这里不为主 agent 开特例 —— 开了就等于承认"它有两条路径"，
			// 而那正是这条判据要消灭的形态（改造前 `main` 的钩子在 `New()` 里，
			// 只跑 `Initialize` 的装配点读到的策略全是 nil）。
			a := agent.New(agent.AgentConfig{ID: types.AgentID("probe-" + c.typ), TypeName: c.typ})
			if a == nil {
				t.Fatal("agent.New 返回 nil")
			}
			if err := d.Initialize(a); err != nil {
				t.Fatalf("Initialize(%s): %v", c.typ, err)
			}
			h := a.Hooks()

			if c.wantBudget && h.ContextBudget == nil {
				t.Fatalf("★ %s 没有声明 ContextBudget —— 它的策略是「%s」，"+
					"缺了它拼装时间线时就没有预算依据", c.typ, c.why)
			}
			if h.OverflowHandler == nil {
				t.Fatalf("★ %s 没有声明 OverflowHandler —— 它的策略是「%s」。"+
					"用户裁定要求各类型注册钩子定义自己的 overflow 行为；"+
					"缺了它，读钩子表的人会以为这个类型没有超页策略", c.typ, c.why)
			}

			// 预算必须**真的返回一个正数**：声明了却恒返回 0 等于没声明。
			//
			// ★ 必须喂**完整**的 TokenBudget：不同策略读不同字段 ——
			//   整窗型（resident/rt/worker）读 `MaxContext`，
			//   策略裁剪型（main）读 `ContextTokens`。
			//   只填 MaxContext 会让 main 返回 0，看起来像"它没给预算"，
			//   实际是判据传参不全（第一版就是这么误报的）。
			if h.ContextBudget != nil {
				budget := kit.TokenBudget{
					MaxContext:    32768,
					TargetUsage:   26214,
					ContextTokens: 17476,
					MemoryTokens:  8738,
				}
				if got := h.ContextBudget(a, budget); got <= 0 {
					t.Fatalf("★ %s 的 ContextBudget 返回 %d —— 声明了但不给预算（策略：%s）",
						c.typ, got, c.why)
				}
			}
		})
	}
}
