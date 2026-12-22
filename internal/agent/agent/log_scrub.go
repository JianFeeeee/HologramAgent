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
// ## 具体泄漏点
//
//	task.go  log.Printf("[agent] tool %s result: %s", ...)
//	         ← 工具输出可能含服务端回显的凭据（enc_shell 跑 curl 拿 200）
//	task.go  log.Printf("[agent] tool %s raw_arguments: %s", ...)
//	         ← 模型给的原始参数。正常是别名，但插件工具可能被直接传明文
//
// 两处都**原样打印**，没有经过 security.Replace。
//
// ## 实现
//
// scrubForLog 是唯一入口，所有"把工具内容写进日志"的地方都走它。
// 空安全：security.Global() 未初始化时原样返回（不 panic、不阻塞）。
// 幂等：已是别名（sec_xxx）的文本再扫一次不会被改动。

// scrubForLog 清洗要写进日志的文本 —— **委托给安全模块**（唯一入口）。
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
