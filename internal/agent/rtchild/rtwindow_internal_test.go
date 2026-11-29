package rtchild

import (
	"strings"
	"testing"

	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
)

// rt 滑窗的**边界**判据。
//
// 只测"策略声明存在"是不够的 —— 那些边界才是真正会出故障的地方：
// 切成半个工具组（上游 400）、system 被裁掉、本轮输入被裁掉、
// 滑无可滑时静默发超窗请求。
func TestRTWindowPlanBoundaries(t *testing.T) {
	long := strings.Repeat("x", 4000) // ≈1000 token

	// 造一段历史：system + N 组 (assistant(tool_calls) + tool) + 本轮 user
	build := func(groups int, content string) []agentAPI.Message {
		msgs := []agentAPI.Message{{Role: "system", Content: "sys"}}
		for i := 0; i < groups; i++ {
			msgs = append(msgs,
				agentAPI.Message{
					Role: "assistant", Content: content,
					ToolCalls: []agentAPI.ToolCall{{Name: "t"}},
				},
				agentAPI.Message{Role: "tool", Content: content},
			)
		}
		return append(msgs, agentAPI.Message{Role: "user", Content: "q"})
	}

	t.Run("太短不裁", func(t *testing.T) {
		msgs := []agentAPI.Message{{Role: "system"}, {Role: "user"}}
		_, drop, _, unsat := rtWindowPlan(msgs, 10)
		if drop != 0 || unsat {
			t.Fatalf("两条消息不该裁：drop=%d unsat=%v", drop, unsat)
		}
	})

	t.Run("窗口为0不裁", func(t *testing.T) {
		msgs := build(5, long)
		_, drop, _, unsat := rtWindowPlan(msgs, 0)
		if drop != 0 || unsat {
			t.Fatalf("window<=0 不该裁：drop=%d unsat=%v", drop, unsat)
		}
	})

	t.Run("装得下不裁", func(t *testing.T) {
		msgs := build(2, "short")
		_, drop, _, unsat := rtWindowPlan(msgs, 100000)
		if drop != 0 || unsat {
			t.Fatalf("装得下不该裁：drop=%d unsat=%v", drop, unsat)
		}
	})

	// ★ 最关键的一条：**组不可拆**。
	//
	// assistant(tool_calls) 与紧随的 tool 结果必须同进同出。切开会让上游
	// 直接 400（"tool message without preceding tool_calls"）。
	// 这里断言 drop 永远是**整组**的粒度：丢 1 组 = 丢 2 条消息。
	t.Run("整组丢弃不拆配对", func(t *testing.T) {
		msgs := build(6, long)
		_, drop, kept, _ := rtWindowPlan(msgs, 3000)
		if drop == 0 {
			t.Fatal("窗口明显不够却没裁")
		}
		// 每条组消息约 1000+ token，丢掉 drop 组应丢 2*drop 条
		if kept != len(msgs)-2*drop {
			t.Fatalf("★ 丢弃粒度不是整组：drop=%d 组，却丢了 %d 条（应 %d 条）",
				drop, len(msgs)-kept, 2*drop)
		}
	})

	// ★ system 与**本轮输入**永不裁。
	t.Run("首尾永不裁", func(t *testing.T) {
		msgs := build(8, long)
		out, _ := rtTrimToWindow(msgs, 1500)
		if len(out) < 2 {
			t.Fatalf("裁完只剩 %d 条 —— system 或本轮输入被丢了", len(out))
		}
		if out[0].Role != "system" {
			t.Fatalf("首条不是 system（是 %q）—— system 被裁了", out[0].Role)
		}
		if out[len(out)-1].Role != "user" {
			t.Fatalf("末条不是 user（是 %q）—— 本轮输入被裁了", out[len(out)-1].Role)
		}
	})

	// ★ 滑无可滑：所有历史组丢完仍超窗 ⇒ 必须**报告**（unsatisfiable）。
	//
	// 这是策略失效，不是"暂时超一点"。若这里返回 false，调用方会把超窗
	// 请求原样发给上游、拿 400 回来，而父完全不知道发生了什么。
	t.Run("滑无可滑必须报告", func(t *testing.T) {
		// ★ 构造要点：窗口必须小到**连 system + 本轮输入都装不下**。
		//
		//   第一版把窗口设成 10 —— 那反而装得下（system="sys"+user="q"
		//   只有 ~3 token），于是 unsat=false 是**正确**行为，判据假红。
		//   真正的滑无可滑是"全丢完仍超"，所以窗口要小于首尾之和。
		msgs := build(3, long)
		_, drop, _, unsat := rtWindowPlan(msgs, 1)
		if drop != 3 {
			t.Fatalf("drop=%d，应把 3 组全丢", drop)
		}
		if !unsat {
			t.Fatal("★ 全丢完仍超窗，却没有报告 unsatisfiable —— " +
				"调用方会把超窗请求发给上游并拿 400，父无感知")
		}
	})

	// 边界对照：全丢完**刚好**装得下 ⇒ 不是滑无可滑。
	t.Run("刚好装下不算滑无可滑", func(t *testing.T) {
		msgs := build(2, long)
		// system+本轮 ≈ 少量 token；窗口给足以容纳它们
		_, _, _, unsat := rtWindowPlan(msgs, kit.EstimateTokens("sys")+
			kit.EstimateTokens("q")+50)
		if unsat {
			t.Fatal("刚好装得下却报了 unsatisfiable —— 会白白惊动父")
		}
	})
}
