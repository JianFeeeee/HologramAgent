package worker

import (
	"strings"
	"testing"

	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
)

// worker 上下文压缩的**边界**判据。
//
// worker 与 rt 的策略刻意不同：rt 丢最旧（通话现场），worker **折叠中段**
// （任务执行体，中段是"我已经做过什么"，丢掉会重复劳动）。所以这里的边界
// 判据也不同于 rt：重点在"折叠不丢信息""配对不被拆开""折不动的极端情况"。
func TestCompressWorkerContextBoundaries(t *testing.T) {
	long := strings.Repeat("x", 4000) // ≈1000 token

	build := func(groups int, content string) []agentAPI.Message {
		msgs := []agentAPI.Message{{Role: "system", Content: "sys"}}
		for i := 0; i < groups; i++ {
			msgs = append(msgs,
				agentAPI.Message{
					Role: "assistant", Content: content,
					ToolCalls: []agentAPI.ToolCall{{Name: "t"}},
				},
				agentAPI.Message{Role: "tool", Content: content})
		}
		return append(msgs, agentAPI.Message{Role: "user", Content: "q"})
	}

	t.Run("太短不压", func(t *testing.T) {
		msgs := []agentAPI.Message{{Role: "system"}, {Role: "user"}}
		out := compressWorkerContext(msgs, 1)
		if len(out) != len(msgs) {
			t.Fatalf("两条消息不该压：%d → %d", len(msgs), len(out))
		}
	})

	t.Run("窗口为0不压", func(t *testing.T) {
		msgs := build(5, long)
		out := compressWorkerContext(msgs, 0)
		if len(out) != len(msgs) {
			t.Fatalf("window<=0 不该压：%d → %d", len(msgs), len(out))
		}
	})

	t.Run("装得下不压", func(t *testing.T) {
		msgs := build(2, "short")
		out := compressWorkerContext(msgs, 100000)
		if len(out) != len(msgs) {
			t.Fatalf("装得下不该压：%d → %d", len(msgs), len(out))
		}
	})

	// ★ 首尾永不丢：system 是身份与规则，末条是本轮要回答的东西。
	t.Run("首尾保留", func(t *testing.T) {
		msgs := build(8, long)
		out := compressWorkerContext(msgs, 2000)
		if len(out) >= len(msgs) {
			t.Fatal("明显超窗却没压")
		}
		if out[0].Role != "system" {
			t.Fatalf("首条不是 system（是 %q）", out[0].Role)
		}
		if out[len(out)-1].Role != "user" {
			t.Fatalf("末条不是 user（是 %q）—— 本轮输入被丢了", out[len(out)-1].Role)
		}
	})

	// ★ 折叠后必须**留下可读的说明**（不是静默丢）。
	//
	// worker 的模型需要知道"中间被折叠了、里面是我做过的工具调用"，
	// 否则它会以为历史本来就短，从而重复劳动或断言错误。
	t.Run("折叠留下说明", func(t *testing.T) {
		msgs := build(8, long)
		out := compressWorkerContext(msgs, 2000)
		found := false
		for _, m := range out {
			if strings.Contains(m.Content, "已折叠") && strings.Contains(m.Content, "工具调用") {
				found = true
				break
			}
		}
		if !found {
			t.Fatal("★ 折叠了中段却没有任何说明 —— 模型会以为历史本来就短，从而重复劳动")
		}
	})

	// ★ 配对不可拆：折叠边界不能落在 assistant(tool_calls) 与它的 tool 之间。
	//
	// 切开会让上游直接 400（"tool message without preceding tool_calls"）。
	t.Run("配对不被拆开", func(t *testing.T) {
		msgs := build(8, long)
		out := compressWorkerContext(msgs, 2000)
		// 折叠说明之后的第一条不能是 tool（那说明它的 assistant 被折掉了）。
		for i, m := range out {
			if m.Role == "tool" && i > 0 {
				prev := out[i-1]
				if prev.Role != "assistant" && !strings.Contains(prev.Content, "已折叠") {
					t.Fatalf("★ 第 %d 条是 tool，但前一条是 %q —— 配对被拆开，上游会 400",
						i, prev.Role)
				}
				if strings.Contains(prev.Content, "已折叠") {
					t.Fatalf("★ 折叠说明后面紧跟 tool 结果 —— 它的 assistant 被折掉了，上游会 400")
				}
			}
		}
	})

	// ★ 折不动时**保持原样**：单条自己就超窗时，任何折叠都救不了，
	//   应当让上游如实报超页，而不是伪造一个"已压缩"的假象。
	t.Run("折不动保持原样", func(t *testing.T) {
		msgs := []agentAPI.Message{
			{Role: "system", Content: long},
			{Role: "assistant", Content: long},
			{Role: "tool", Content: long},
			{Role: "user", Content: long},
		}
		out := compressWorkerContext(msgs, 10)
		if len(out) != len(msgs) {
			t.Fatalf("折不动却改了长度：%d → %d（应当原样交给上游报超页）",
				len(msgs), len(out))
		}
	})

	// 压缩后**总 token 必须真的降下来**（否则等于没压，还多了一条说明）。
	t.Run("压缩后确实变小", func(t *testing.T) {
		msgs := build(10, long)
		before := 0
		for _, m := range msgs {
			before += kit.EstimateTokens(m.Content)
		}
		out := compressWorkerContext(msgs, 3000)
		after := 0
		for _, m := range out {
			after += kit.EstimateTokens(m.Content)
		}
		if after >= before {
			t.Fatalf("压缩后没有变小：%d → %d token", before, after)
		}
	})
}
