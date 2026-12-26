package sdk

// caller.go —— 读取「本次工具调用的发起实例」的公开入口（外部插件与内置插件同形）。
//
// 内核执行链在调用插件工具前，把发起实例 ID 放进 args 的一个旁路键（私有键）；
// 插件用 CallerAgent(args) 取出它，再传给 Skills() 等按调用方裁剪的 API。
// 空串的语义是明确定义的：未装配 / 非实例路径（内部直调、离线运行）⇒ 不裁剪。
//
// ⚠️ 必须与内核侧 `internal/sdk/caller.go` 和 `internal/agent/kit/toolreg.go`
// 的旁路键逐字一致（三处同一约定）。

const callerAgentArgKey = "\x00kernel.caller_agent\x00"

// CallerAgent 取出本次调用的发起实例 ID（没有 ⇒ 空串）。
func CallerAgent(args map[string]interface{}) string {
	if args == nil {
		return ""
	}
	s, _ := args[callerAgentArgKey].(string)
	return s
}
