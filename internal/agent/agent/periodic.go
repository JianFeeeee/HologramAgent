package agent

// periodic.go —— **定时器设施**（基座提供刻度，类型注册任务体）。
//
// 基座自己**不注册任何任务** —— 它不知道有谁会用它。

import "time"

// PeriodicTask 是一个**由类型注册**的定时任务。
type PeriodicTask struct {
	// Name 是任务名（日志与诊断用；也用于去重）。
	Name string
	// Interval 是触发间隔（<=0 视为无效，注册时拒绝）。
	Interval time.Duration
	// Run 是任务体。它会在**自己的 goroutine** 里按 Interval 反复执行，
	// 基座负责 panic 隔离与重启（见 startPeriodic）。
	//
	// ★ 参数是 *Agent：任务体通常需要读本 agent 的上下文/记忆/调度器。
	// 这就是"基座提供基础设施、类型提供行为"的分工。
	Run func(a *Agent)
}

// RegisterPeriodic 注册一个定时任务（**装配期**调用）。
func (a *Agent) RegisterPeriodic(t PeriodicTask) bool {
	if a == nil || t.Name == "" || t.Interval <= 0 || t.Run == nil {
		return false
	}
	for _, existing := range a.periodic {
		if existing.Name == t.Name {
			a.Logf("periodic task %q already registered — ignoring duplicate", t.Name)
			return false
		}
	}
	a.periodic = append(a.periodic, t)
	return true
}

// PeriodicTasks 返回已注册的定时任务快照（诊断/判定标准用）。
func (a *Agent) PeriodicTasks() []PeriodicTask {
	if a == nil {
		return nil
	}
	return append([]PeriodicTask(nil), a.periodic...)
}

// PeriodicForLoop 返回**交给内核事件循环**的定时任务清单。
//
// 为什么保留 RegisterPeriodic（而非直接删）：
// 它是类型模块的**声明面**（各类型在装配点登记自己的任务）；真正的刻度者
// 换成了事件循环。两者分工与"槽位"一致：类型声明，内核推动。
func (a *Agent) PeriodicForLoop() []PeriodicTask {
	if a == nil {
		return nil
	}
	return append([]PeriodicTask(nil), a.periodic...)
}

// startPeriodic 拉起全部已注册的定时任务（Start 内部调用一次）。
//
// 每个任务一个 goroutine、自己的 ticker，互相独立：
//
//	· 一个任务 panic 不影响其他任务（各自 recover + 重启）
//	· a.ctx 结束即全部退出（不发散）
//	· 间隔取注册值，基座不做任何"业务上该多久跑一次"的判断
//
// startPeriodic 已**不再启动任何 goroutine**。
//
// 保留函数是为了让 Start 的调用点保持形状；真正的刻度由内核事件循环承担（见 PeriodicForLoop 的注释）。
func (a *Agent) StartPeriodic() {}

// ───────────────────────── 内置定时任务（由装配点注册，基座不认识它们） ─────────────────────────
