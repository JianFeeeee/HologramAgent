package worker

// compress.go —— worker 的**上下文折叠**策略（§7.7 补六）。
//
// # 为什么 worker 与 rt 的策略不同（不是偷懒的复制）
//
//	rt     滑窗整组丢弃   —— 通话现场：最早的话已经说完，丢了不影响下一句
//	worker 折叠中段       —— 任务执行体：中段是"我已经做过什么"
//
// worker 的模型需要知道"哪些活已经干过"，否则会重复劳动（实测形态：
// 同一个文件被改两遍、同一个查询发了三次）。所以中段不能丢，要**折成一句
// 可读的说明**：告诉模型"这里原本有多少轮工具调用，被折叠了"。
//
// # 边界纪律（与 rt 共享的三条）
//
//	① 首尾永不裁：system 是身份与规则，末条是本轮要回答的东西
//	② 配对不可拆：assistant(tool_calls) 与它的 tool 结果必须同进同出
//	   （切开会让上游直接 400："tool message without preceding tool_calls"）
//	③ 折不动就原样交回：单条自己就超窗时任何折叠都救不了，让上游如实报超页
//	   比伪造一个"已压缩"的假象好

import (
	"fmt"

	"github.com/JianFeeeee/HologramAgent/internal/agent/agent"
	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
)

// compressNote 是折叠说明的正文（判定标准按它断言"折叠留下了可读痕迹"）。
const compressNote = "[已折叠 %d 轮工具调用（共 %d 条消息）—— 这些工作已经做完，不必重做]"

// compressWorkerContext 把中段折叠成一条说明，返回新切片（不改入参）。
//
// window 是可用 token 预算（<=0 ⇒ 不压，那是"预算未知"的明确定义状态）。
func compressWorkerContext(msgs []agentAPI.Message, window int) []agentAPI.Message {
	if window <= 0 || len(msgs) <= 3 {
		return msgs
	}
	if estimateAll(msgs) <= window {
		return msgs
	}

	// 先算首尾要留多少：首条 system 恒留，尾部按预算从后往前留。
	keepHead := 1
	tailBudget := window / 2
	tailTokens := 0
	keepFrom := len(msgs) - 1
	for i := len(msgs) - 1; i > keepHead; i-- {
		t := estimateAll(msgs[i : i+1])
		if tailTokens+t > tailBudget && i < len(msgs)-1 {
			keepFrom = i + 1
			break
		}
		tailTokens += t
		keepFrom = i
	}

	// ★ start = keepFrom-1：把边界前那一条一起留下。
	//   写成 `start := keepFrom` 会在 keepFrom 处反复得零成本 ⇒ 死循环（实测 600s 超时）。
	start := keepFrom - 1
	// 配对纪律：**注记后面不能紧跟 tool**（它的 assistant(tool_calls) 会被折掉，
	// 上游直接 400）。所以边界要一直回退到不是 tool 的位置。
	for start > keepHead && msgs[start].Role == "tool" {
		start--
	}
	if start <= keepHead {
		return msgs // 中段没有可折的东西
	}

	folded := start - keepHead
	var calls int
	for _, m := range msgs[keepHead:start] {
		if len(m.ToolCalls) > 0 {
			calls++
		}
	}

	out := make([]agentAPI.Message, 0, keepHead+1+len(msgs)-start)
	out = append(out, msgs[:keepHead]...)
	out = append(out, agentAPI.Message{
		Role:    "user",
		Content: fmt.Sprintf(compressNote, calls, folded),
	})
	out = append(out, msgs[start:]...)

	// 折完反而更大（说明比它替代的内容还长）⇒ 原样交回，别做负优化。
	if estimateAll(out) >= estimateAll(msgs) {
		return msgs
	}
	return out
}

// estimateAll 估算一段消息的 token（内容 + 工具调用的参数）。
func estimateAll(msgs []agentAPI.Message) int {
	n := 0
	for _, m := range msgs {
		n += kit.EstimateTokens(m.Content)
		for _, tc := range m.ToolCalls {
			n += kit.EstimateTokens(tc.Name)
			n += estimateArgs(tc.Arguments)
		}
	}
	return n
}

// estimateArgs 估一个参数表的 token（保守：按键值对的字面量算）。
func estimateArgs(args map[string]interface{}) int {
	if len(args) == 0 {
		return 0
	}
	n := 0
	for k, v := range args {
		n += kit.EstimateTokens(k)
		n += kit.EstimateTokens(fmt.Sprint(v))
	}
	return n
}

// workerFrame 是 worker 交给 OverflowHandler 的**帧**（基座不认识它）。
//
// ★ 为什么用帧而不是让基座传消息：帧是**类型内部的数据结构**
//
//	（用户裁定 docs §0.3）。worker 的"历史"就是循环里的那份 msgs，
//	只有它自己知道该在哪裁。
type workerFrame struct {
	msgs   []agentAPI.Message
	window int
}

// workerOverflow 是 worker 的超页处置（折叠中段）。
//
// ★ 与 rt 的差别：rt 滑窗整组丢弃（通话现场），worker 折叠中段
//
//	（任务执行体 —— "我做过什么"丢了会重复劳动，实测同一文件改两遍）。
//
// handled=false 是**明确的语义**：折不动（单条自己就超窗）⇒ 让上游如实
// 报超页，而不是伪造一个"已压缩"的假象。
func workerOverflow(a *agent.Agent, frame any, req agent.OverflowRequest) (bool, int) {
	f, ok := frame.(*workerFrame)
	if !ok || f == nil || len(f.msgs) == 0 {
		return false, 0
	}
	out := compressWorkerContext(f.msgs, f.window)
	if len(out) >= len(f.msgs) {
		return false, 0
	}
	n := len(f.msgs) - len(out)
	f.msgs = out
	return true, n
}
