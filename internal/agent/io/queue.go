package io

// queue.go —— IOManager 的**纯队列面**。
//
// ## 为什么需要它
//
// Agent 手里的 `io` 是**实例自己的队列**：输入入口（inputCh / Inject*）、
// 输出分发（Emit*）、优先级夹取、路由接线、工具块消费。它**不是**资源登记表 ——
// 设备表（devices）与通道登记表（channelReg）是内核事实，由 device 持有。
//
// 此前 `Agent.io` 的类型是 `*IOManager`，于是基座能顺手 `a.io.GetDevice` /
// `a.io.ListChannels` / `a.io.ChannelRegistry()` 直连资源表 —— 这正是
// `output_send__<ch>` "声明在基座、执行在 device" 分家的根因。
//
// 把字段类型收窄到 Queue 后，**编译期**就杜绝了基座从 a.io 读资源表：
// 要设备/通道就走 DeviceFace（虚拟 device 对象），要登记表就走显式的
// kernelIO()/channelReg()（内核事实取用，与"实例队列"是两回事）。
//
// ★ 这是 type-level 的约束，不靠 review。IOManager 自动满足本接口。
type Queue interface {
	// 输入队列。
	InputChan() <-chan *InputEvent
	InjectInputTo(source, outputChannel, eventType string, payload map[string]interface{})
	InjectInterruptTextOpts(source, channel, text string, opts InjectOptions)
	InjectInterruptOpts(source, channel string, payload map[string]interface{}, opts InjectOptions)
	DeliverRouted(evt *InputEvent)
	PendingInputs() int

	// 输出分发。
	EmitOutputTo(target, outputChannel, outputType string, payload map[string]interface{})

	// 工具/阶段产生的多模态块（本实例上一批工具调用）。
	ConsumeToolBlocks() []interface{}

	// 接线（装配期一次）。
	SetInputRouter(r InputRouter)
	SetPriorityClamp(fn func(declared, source string) string)
}
