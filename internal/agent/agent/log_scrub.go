package agent

// 日志脱敏：写进日志的文本必须先清洗明文凭据。
//
// ## 为什么这条比"拦住模型"更紧迫
//
// 模型上下文是**短期**的：一轮对话结束就不再发送。
// 而日志是**长期**的：
//
//	/home/newqqagent/log/homed_*.log  每天一个文件，从不自动清理
//	systemd journal                    另存一份
//	用户/技术支持/issue 排查时会把日志贴出来
//
// 一次泄漏进日志 = 永久泄漏。凭据被轮换前，任何拿到日志的人都能用。
//
// ## 具体泄漏点（2026-10-18 审计）
//
//	task.go  log.Printf("[agent] tool %s result: %s", ...)
//	         ← 工具输出可能含服务端回显的凭据（enc_shell 跑 curl 拿 200）
//	task.go  log.Printf("[agent] tool %s raw_arguments: %s", ...)
//	         ← 模型给的原始参数。正常是别名，但插件工具可能被直接传明文
//
// 两处都**原样打印**，没有经过 security.Replace。
//
// ★ 2026-12-04：这两处**不再截断**（原先 `TruncateStr(result, 100)`）。
//
//	截断的目的是"防泄密"，而防泄密由本函数（脱敏）负责 —— 两件事混在一起
//	的结果是日志降级成"只能看前 100 字符"，**不能作为排查/判定标准的证据**
//	（e2e 判定标准被迫只匹配前缀片段，非常脆弱）。
//
//	现在：**脱敏后全量记录**。体积由日志轮转控制，不靠截断。
//
// ## 实现
//
// scrubForLog 是唯一入口，所有"把工具内容写进日志"的地方都走它。
// 空安全：security.Global() 未初始化时原样返回（不 panic、不阻塞）。
// 幂等：已是别名（sec_xxx）的文本再扫一次不会被改动。

// scrubForLog 清洗要写进日志的文本 —— **委托给安全模块**（唯一入口）。
//
// ★ 2026-12-04（用户裁定「不应该安全模块负责日志脱敏吗？」）：
//
//	脱敏是安全职责。此前这里自己拼 `Store.Replace` + 自己打"拦截了一笔"
//	的日志，于是"哪些内容不能落盘"这条策略有两个实现者。
//	现在只有 `security.Runtime.ScrubLog` 一处，本方法只是 nil 安全的转发。
func (a *Agent) scrubForLog(text, where string) string {
	if a == nil || text == "" {
		return text
	}
	g := a.Gate()
	if g == nil {
		return text
	}
	scrubber, ok := g.(interface {
		ScrubLog(text, where string) string
	})
	if !ok {
		return text
	}
	return scrubber.ScrubLog(text, where)
}
