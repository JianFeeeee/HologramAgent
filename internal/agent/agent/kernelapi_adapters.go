package agent

// kernelapi_adapters.go —— 把 agent 依赖的实现面适配成 `kernelapi` 的接口。
//
// 唯一剩下的适配是 `vector.Vector`（`map[string]float64` 的**命名类型**）：
// 接口包与本包都不 import vector 实现包 ⇒ 用 Map 形态的方法名。

import (
	"github.com/JianFeeeee/HologramAgent/internal/vector"
)

var _ = vector.Vector{}
