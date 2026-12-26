// Package skill 是内核模块：持有 skill 真实事实并执行全部文件写入。
// 插件经 SDK 直接注册 skill；每实例裁剪由 device 的虚拟面负责。
package skill

import (
	"fmt"

	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
	iskill "github.com/JianFeeeee/HologramAgent/internal/skill"
)

// Module 提供 skill 真实事实设施（FacSkills）。
type Module struct{}

func (Module) Name() string { return "skill" }

// Requires：只依赖数据目录与配置中心（不依赖 pluginhost/device，避免环）。
func (Module) Requires() []string {
	return []string{kernelmod.FacCfgReg, kernelmod.FacDataDir}
}

func (Module) Provides() []string {
	return []string{kernelmod.FacSkills}
}

func (Module) Init(ks *kstate.State) error {
	dataDir := kernelmod.MustValue[string](ks, kernelmod.FacDataDir)
	if dataDir == "" {
		return fmt.Errorf("skill module: facility %q is not provided — config module must complete first", kernelmod.FacDataDir)
	}
	reg, err := iskill.New(dataDir)
	if err != nil {
		return fmt.Errorf("skill module: init failed: %w", err)
	}
	ks.Provide(kernelmod.FacSkills, reg)
	return nil
}

var _ kernelapi.SkillRegistry = (*iskill.Registry)(nil)

func init() { kernelmod.Register(Module{}) }
