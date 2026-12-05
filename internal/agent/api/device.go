package api

// Device 数据面的**公共契约**（低层包，避免 import 环）。
//
// ## 为什么这些类型必须住在这里
//
// 依赖图上有两个方向的需求：
//
//	internal/kernelmod/device → kernelboot → internal/agent/agent
//	internal/agent/agent       → 需要 shared 的工具定义投影类型
//
// 如果类型定义在 kernelmod/device，agent/core 就得 import 它 ⇒ **循环**。
// 所以投影类型下沉到 agent/api（core 早已依赖它，而它不依赖任何内核模块）。

// ToolDefinition 是工具定义的数据面投影（与具体 schema 表示解耦）。
type ToolDefinition struct {
	Name        string
	Description string
	// ParallelSafe 声明该工具可与同批其他工具并发执行。
	ParallelSafe bool
	// Timeout 是声明的超时（空 = 用内核默认）。
	Timeout string
}

// ★ `ToolHost` 接口已删（2026-11-30）。
//
// 它唯一的消费者是 `device.Runtime`（"内核把数据面推给 agent"那个方向的
// 产物），而那个类型本身已删 —— 于是这个接口变成"零消费者契约"。
//
// 基座的方法 **保留**（`ToolDefinitions` / `ExecuteTool` 是真实行为，
// 有自己的判定标准），只是不再以一个没人实现的接口形式存在。
