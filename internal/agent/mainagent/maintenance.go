package mainagent

// maintenance.go —— 主 agent 的**后台维护任务注册**。
//
// ## 为什么不再是 `RegisterMaintenanceTasks` 一个批量入口
//
// 「凡是"基座里写死一批 N 个条目、每个条目代表某种能力/任务"的形态，
//   都要改成**类型注册、基座按需取**」。
//
// 现在：每个任务**独立注册**（`RegisterPeriodic`），注册权属于类型。

import (
	"github.com/JianFeeeee/HologramAgent/internal/agent/agent"
)

// registerMaintenance 逐个注册主 agent的后台任务（每个任务一条 statement）。
//
// ★ 为什么逐个写而不是循环：循环需要一个"任务清单"，而清单就是
//
//	"基座写死一批"的形态本身。逐个注册让"这个类型声明了哪些任务"
//	在代码里可数、可 grep、可逐条删。
func registerMaintenance(a *agent.Agent) {
	mm := Wrap(a)
	var names []string
	reg := func(t agent.PeriodicTask) {
		if t.Name != "" && a.RegisterPeriodic(t) {
			names = append(names, t.Name)
		}
	}
	// ① 上下文裁剪（L1→L2）+ 插件自动重载
	reg(mm.DistillTask())
	// ② 冷文档归档（L2→L3）
	reg(mm.ArchiveTask())
	// ③ 实体合并检测 + 场景去重
	reg(mm.MergeTask())
	// ④ 关系复审
	reg(mm.ReviewTask())
	// ⑤ 积压任务转投（未启用时返回零值，注册被拒）
	reg(offloadTask(a))
	a.Logf("registered %d periodic task(s): %v", len(names), names)
}
