package sdk

// caller.go —— 插件侧读取"本次调用来自哪个 agent 实例"的入口（§7.2）。
//
// # 为什么需要它
//
// 插件自己的内容常常**混着多个来源插件**：skillmgr 的索引里，每一条 skill
// 都可能属于 cli / seq / 任意插件。而"某插件在这个实例下可见吗"是**内核事实**
// （plghost 的实例插件表），插件既看不到别的实例，也无权代内核判。
//
// 所以需要两半：
//
//	① 这次调用是**哪个实例**发的   ← 本文件（从 args 旁路键读）
//	② 那个插件在该实例下可见吗     ← `PluginVisibleAt`（转给内核判定）
//
// 插件自己**不判**，只问。判定的唯一实现仍在 plghost。

// callerAgentArgKey 是「本次调用的发起实例」的旁路键。
//
// ⚠️ 必须与 `internal/agent/kit` 的 `callerAgentArgKey` **逐字一致**：
// 那里是**写入方**（内核执行链，`ExecuteToolCtx` 把它放进 args），
// 这里是**读取方**。两侧不一致的症状是"过滤静默失效"——
// 插件永远读到空串 ⇒ 按不裁剪处理 ⇒ 看起来一切正常。
//
// ★ 为什么不从 kit 导入：`kit` 依赖本包（它要 `sdk.ToolHandler`），
// 反向导入会成环。复制一个私有约定常量是既有的做法
// （`internal/plugin/proc/execctx.go` 与 `internal/agent/io/channel.go`
// 对 `execute_ctx` 键也是这么处理的）。
const callerAgentArgKey = "\x00kernel.caller_agent\x00"

// CallerAgent 取出本次调用的发起实例 ID（没有 ⇒ 空串）。
//
// 空串的语义是**明确定义的**：未装配 / 非实例路径（内部直调、单测）⇒
// 调用方应按**不裁剪**处理（存量 fail-open 契约）。
//
// 典型用法（skillmgr）：
//
//	entries := p.snapshotForCaller(sdk.CallerAgent(args))
func CallerAgent(args map[string]interface{}) string {
	if args == nil {
		return ""
	}
	s, _ := args[callerAgentArgKey].(string)
	return s
}
