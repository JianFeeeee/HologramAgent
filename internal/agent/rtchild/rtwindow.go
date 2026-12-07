package rtchild

// rtwindow.go —— rt 的 **OverflowHandler 装配**（§7.7 补六）。
//
// # 为什么 rt 也需要钩子（它不是"不处置"）
//
// rt 的策略是滑窗：视图按组丢最旧、`history` 永不裁。但滑窗有两个入口：
//
//	普通路径（拼上下文时）       buildRTContext → rtTrimToWindow
//	超页钩子（上游 context_full / 空中断 / 恢复）
//
// 第二个入口此前**没有接线**：rt 把裁剪写在 `buildRTContext` 里直调纯函数，
// 于是读钩子表的人以为 rt 没有超页策略。而 rt 明明有 —— 只是没挂在钩子上，
// 那正是本仓"机制存在、接线没生效"的形态。
//
// 现在两处共用 `rtWindowPlan`（判定只写一次），钩子也有了。

import (
	"github.com/JianFeeeee/HologramAgent/internal/agent/agent"
	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
)

// rtFrame 是 rt 交给 OverflowHandler 的**帧**（基座不认识它）。
//
// ★ 为什么用帧而不是让基座传消息：帧是类型内部的数据结构（docs §0.3）。
// rt 的"历史"是这通电话累积的那份，只有它自己知道该在哪裁。
type rtFrame struct {
	history []agentAPI.Message
	input   string
	window  int
}

// rtEntryOf 取本实例的 rt 载体（非 rt 实例 ⇒ nil）。
//
// ★ rt 实例本身就是载体（`*rtChild` 里的 A 指回同一个 agent），
//
//	所以按 agentID 在子表里查即可 —— 没有第二条索引。
func (m *M) rtEntryOf(a *agent.Agent) *rtChild {
	if m == nil || a == nil {
		return nil
	}
	return m.RTChildOf(string(a.ID()))
}

// snapshotHistory 复制一份历史（裁剪在副本上做，原历史永不改）。
//
// ★ 为什么必须复制：裁 history 本身会让"本轮裁掉的工具结果"永久消失，
//
//	而下一轮可能需要它（模型会追问刚才那次调用的细节）。
func (m *M) snapshotHistory(a *agent.Agent) []agentAPI.Message {
	rc := m.rtEntryOf(a)
	if rc == nil {
		return nil
	}
	rc.mu.Lock()
	defer rc.mu.Unlock()
	out := make([]agentAPI.Message, len(rc.history))
	copy(out, rc.history)
	return out
}

// evaluateWindow 是 rt 的超页判定 + 执行（滑窗，滑无可滑则上报父）。
//
// handled=false 的语义是**明确的**：没有可裁的东西（历史太短 / 窗口未知）
// ⇒ 交给调用方按原样走。这不是"失败"，是"本策略无事可做"。
func (m *M) evaluateWindow(a *agent.Agent, f *rtFrame) (bool, int) {
	if m == nil || a == nil || f == nil || len(f.history) == 0 {
		return false, 0
	}
	msgs := make([]agentAPI.Message, 0, len(f.history)+2)
	msgs = append(msgs, agentAPI.Message{Role: "system", Content: a.SystemPromptWithSections()})
	msgs = append(msgs, f.history...)
	msgs = append(msgs, agentAPI.Message{Role: "user", Content: f.input})

	window := f.window
	if window <= 0 {
		window = a.ContextWindow()
	}
	_, drop, _, unsat := rtWindowPlan(msgs, window)
	if unsat {
		// 滑无可滑 ⇒ 上报父（L2 contextfull），由父决定缩短/丢弃/回收。
		if rc := m.rtEntryOf(a); rc != nil {
			m.rtReportContextFull(rc, len(msgs))
		}
		return true, 0
	}
	if drop == 0 {
		return false, 0
	}
	// 把裁后的历史写回帧（普通路径的 rtTrimToWindow 仍是独立入口，
	// 两处共用 rtWindowPlan ⇒ 边界一致）。
	plan, _, _, _ := rtWindowPlan(msgs, window)
	if len(plan) >= 3 {
		f.history = append([]agentAPI.Message(nil), plan[1:len(plan)-1]...)
	}
	return true, drop
}

// installRTOverflow 把 rt 的超页钩子挂上来（Initialize 调一次）。
func installRTOverflow(a *agent.Agent) {
	if a == nil {
		return
	}
	m := Wrap(a)
	h := a.Hooks()
	h.ContextBudget = func(_ *agent.Agent, b kit.TokenBudget) int { return b.MaxContext }
	h.OverflowHandler = func(ag *agent.Agent, frame any, req agent.OverflowRequest) (bool, int) {
		f, ok := frame.(*rtFrame)
		if !ok || f == nil {
			// 没有帧 ⇒ 用本实例的历史现造一个（普通超页路径不带帧）。
			hist := m.snapshotHistory(ag)
			if len(hist) == 0 {
				return false, 0
			}
			f = &rtFrame{history: hist}
		}
		return m.evaluateWindow(ag, f)
	}
	a.SetHooks(h)
}
