// Package sudo 是内核 sudo 模块：提供 FacSudo 设施（触发项/栈/请求/票据/审计）。
package sudo

import (
	"fmt"

	"github.com/JianFeeeee/HologramAgent/internal/config"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
	isudo "github.com/JianFeeeee/HologramAgent/internal/sudo"
)

// Module 提供 sudo 授权运行时。
type Module struct{}

func (Module) Name() string { return "sudo" }

func (Module) Requires() []string {
	return []string{kernelmod.FacCfgReg}
}

func (Module) Provides() []string {
	return []string{kernelmod.FacSudo}
}

func (Module) Init(ks *kstate.State) error {
	cfgReg := kernelmod.MustValueAny(ks, kernelmod.FacCfgReg).(*config.ConfigRegistry)
	if cfgReg == nil {
		return fmt.Errorf("sudo module: facility %q is not provided", kernelmod.FacCfgReg)
	}
	rt := isudo.New(cfgReg)
	ks.Provide(kernelmod.FacSudo, rt)
	return nil
}

var _ kernelapi.SudoService = (*isudo.Runtime)(nil)

func init() { kernelmod.Register(Module{}) }
