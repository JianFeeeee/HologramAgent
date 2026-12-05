// Package supervisor 是 supervisor 模块：代理生命周期守护。
//
// 依赖 config：`initSupervisor(cfg)` 收 cfg。
//
// ★ 全仓唯一有 `log.Fatalf` 的 init*（其余都是记日志不中断）⇒ 它**必须成功**。
package supervisor

import (
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"log"

	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
	"github.com/JianFeeeee/HologramAgent/internal/supervisor"
	"github.com/JianFeeeee/HologramAgent/pkg/types"
)

// Module 提供代理生命周期守护。
type Module struct{}

func (Module) Name() string       { return "supervisor" }
func (Module) Requires() []string { return []string{kernelmod.FacConfig} }
func (Module) Provides() []string { return []string{kernelmod.FacSupervisor} }

func (Module) Init(ks *kstate.State) error {
	// ★ 配置从设施取（本模块已声明 Requires{FacConfig}）。
	cfg := kernelmod.MustValue[*types.Config](ks, kernelmod.FacConfig)
	sup := supervisor.New(cfg)
	if err := sup.Start(); err != nil {
		log.Fatalf("start supervisor: %v", err)
	}
	ks.Provide(kernelapi.FacSupervisor, sup)
	return nil
}

func init() { kernelmod.Register(Module{}) }
