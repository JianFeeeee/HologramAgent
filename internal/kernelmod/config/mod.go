// Package config 是 config 模块：提供配置快照（ks.Cfg）。
//
// ## ★ 它解决了"cfg 是无主模块"的问题
//
// 原先 `cfg := cfgReg.ToConfig()` 之后，cfg 是**游离的局部变量**，
// 被手工传给 11 个 init* —— 谁需要它就靠人肉排在那一行之后。
// 现在它住在 `ks.Cfg`，任何模块直接读即可。
//
// ## 2026-12-04：它现在**真的 Provide FacConfig**
//
// 改造前它只 `Provides() = [FacConfig]` 却从不 Provide —— 8 条
// `Requires{FacConfig}` 边一条数据都没传，纯排序标记（诚实性缺陷）。
// 现在 Init 里真的把 `*types.Config` 塞进设施容器，消费者用
// `kernelmod.MustValue[*types.Config](ks, FacConfig)` 取。
//
// 数据**内容**（`cfgReg.ToConfig()`）仍在 Group 0 由 main 产出并暂存到
// `ks.Cfg`（Group 0 里的配置库/安全块/ToConfig 是 main 顺序段，见 §3 改造）。
// 本模块的 Init 把它转成**设施**，让"谁能读配置"由"你声明了 Requires(FacConfig)
// 吗"来保证，而不是靠注释。
package config

import (
	"fmt"

	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
)

// Module 提供配置快照。
type Module struct{}

func (Module) Name() string       { return "config" }
func (Module) Requires() []string { return nil } // 前提由 Group 0 保证
func (Module) Provides() []string { return []string{kernelmod.FacConfig} }

func (Module) Init(ks *kstate.State) error {
	// ★ 检查而不是假设：ks.Cfg 为 nil 说明 Group 0 段没跑或顺序错了。
	// 响亮报错远好于让后续模块拿到 nil —— 那会在很远的地方变成
	// "模型没有配置"之类的模糊症状。
	if ks.Cfg == nil {
		return fmt.Errorf("config 模块：ks.Cfg 为 nil —— Group 0 必须先完成 " +
			"`cfg := cfgReg.ToConfig()`（且必须在安全块之后，否则密文解不开 ⇒ 全 provider 401）")
	}
	// ★ 真正 Provide 设施（2026-12-04）：此前只有 Provides() 声明、无 Provide，
	//   8 条 Requires{FacConfig} 边纯排序标记、零数据。现在填实。
	ks.Provide(kernelmod.FacConfig, ks.Cfg)
	return nil
}

func init() { kernelmod.Register(Module{}) }
