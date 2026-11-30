package api

// Device 数据面的**公共契约**（低层包，避免 import 环）。
//
// ## 为什么这些类型必须住在这里
//
// 依赖图上有两个方向的需求：
//
//	internal/kernelmod/device → kernelboot → internal/agent/agent
//	internal/agent/agent       → 需要满足 device 的 ToolHost 接口
//
// 如果接口定义在 kernelmod/device，agent/core 就得 import 它 ⇒ **循环**。
// 所以契约下沉到 agent/api（core 早已依赖它，而它不依赖任何内核模块）。

// ToolDefinition 是工具定义的数据面投影（与具体 schema 表示解耦）。
type ToolDefinition struct {
	Name        string
	Description string
	// ParallelSafe 声明该工具可与同批其他工具并发执行。
	ParallelSafe bool
	// Timeout 是声明的超时（空 = 用内核默认）。
	Timeout string
}

// ToolHost 是 device 需要 agent 提供的那部分能力。
//
// ★ 用接口而不是具体类型：第 2 步把工具实现迁进 device 时，agent 只需
// 继续满足这个接口，双方都不必互相 import。
type ToolHost interface {
	// ToolDefinitions 返回当前 agent 可见的工具定义（含运行期门控）。
	ToolDefinitions() []ToolDefinition
	// ExecuteTool 执行一个工具调用（已含参数校验、授权闸、超时、脱敏）。
	ExecuteTool(name string, args map[string]interface{}) (string, error)
}
