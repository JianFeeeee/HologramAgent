// Package bootstrapargs 是**依赖图的第一层**：承接命令行启动参数。
//
// ## 为什么它是模块
//
// 用户裁定：「Group0 为什么不能进图？声明对了依赖本身就可以表达时序」。
// 启动参数（-data / -webui / -socket / -role / -boot）是**产出数据给他**的
// 形态 —— 下游 config 模块开 config.db 需要 cliDataDir，那是数据依赖，不是
// "副作用顺序"。所以它进图，成为第 0 层（Requires=nil）。
//
// ## 谁填数据
//
// flag 解析必须在装配之前（--version 要能直接退出），所以由 cmd/homed 调
// parseFlags 后 `Mount(opts)` 塞进来；本模块 Init 只把它转成**设施**
// （`FacBootArg`），下游 `Requires{FacBootArg}` 即可取到。这样"命令行说了
// 什么"有唯一事实来源，且谁能不能读到由 Requires 决定。
package bootstrapargs

import (
	"fmt"

	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
)

// Args 是启动参数的**唯一载体**（cmd/homed 填，模块转成设施）。
type Args struct {
	DataDir   string
	HTTPAddr  string
	CLISocket string
	Role      string
	Boot      string
}

var mounted *Args

// Mount 由 cmd/homed 在 parseFlags 之后调用（装配前）。幂等：后写覆盖。
func Mount(a Args) { mounted = &a }

// Module 提供启动参数设施。
type Module struct{}

func (Module) Name() string       { return "bootstrap-args" }
func (Module) Requires() []string { return nil } // 第 0 层：不依赖任何人
func (Module) Provides() []string { return []string{kernelmod.FacBootArg} }

func (Module) Init(ks *kstate.State) error {
	if mounted == nil {
		return fmt.Errorf("bootstrap-args: Mount 未调用 —— cmd/homed 必须在装配前 parseFlags 并 Mount")
	}
	ks.Provide(kernelmod.FacBootArg, mounted)
	return nil
}

func init() { kernelmod.Register(Module{}) }
