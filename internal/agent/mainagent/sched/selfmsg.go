package sched

// selfmsg.go —— 内核自循环消息的**本地**值类型。

// SelfInputMsg 是一条内核自循环消息（记忆整理 / 子任务通知等）。
type SelfInputMsg struct {
	Text    string
	Channel string
	// Kind 是**注入方声明的标签**（与 L1..L4 同性质）：调度器只搬运，不解释。
	Kind string
}
