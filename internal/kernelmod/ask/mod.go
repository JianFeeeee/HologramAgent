// Package ask 是内核 ask 模块：提供 FacAsk 设施（每 agent 挂起提问栈、回答请求、等待与清理）。
package ask

import (
	"fmt"

	iask "github.com/JianFeeeee/HologramAgent/internal/ask"
	"github.com/JianFeeeee/HologramAgent/internal/config"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
)

// Module 提供 ask 运行时。
type Module struct{}

func (Module) Name() string { return "ask" }

func (Module) Requires() []string {
	return []string{kernelmod.FacCfgReg}
}

func (Module) Provides() []string {
	return []string{kernelmod.FacAsk}
}

func (Module) Init(ks *kstate.State) error {
	cfgReg := kernelmod.MustValueAny(ks, kernelmod.FacCfgReg).(*config.ConfigRegistry)
	if cfgReg == nil {
		return fmt.Errorf("ask module: facility %q is not provided", kernelmod.FacCfgReg)
	}
	rt := iask.New(cfgReg)
	ks.Provide(kernelmod.FacAsk, rt)
	return nil
}

var _ kernelapi.AskService = (*iask.Runtime)(nil)

func init() { kernelmod.Register(Module{}) }
