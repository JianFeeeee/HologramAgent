// Package kernelbus 是 **kernel-bus 模块**：只做裸事件总线。
//
// # 从 iobus 拆出来的（2026-11-28，§7.5）
//
// 拆分理由见 `kernelio` 的包注释。这里只说本模块的边界：
//
//	本模块 = **创建者**（new 一条裸总线并挂到 FacEventBusRaw）
//	security = **劫持者**（取裸总线、包一层闸门、把代理面注册到 FacEventBus）
//
// 装配侧只有这两个地方能碰到裸总线；其余消费方一律取 `FacEventBus`（代理面）。
//
// # 依赖：真无依赖（第 0 层，与 kernelio / config 并列）
package kernelbus

import (
	"log"

	"github.com/JianFeeeee/HologramAgent/internal/events"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
)

// Module 提供裸事件总线。
type Module struct{}

func (Module) Name() string       { return "kernel-bus" }
func (Module) Requires() []string { return nil }
func (Module) Provides() []string {
	// 裸总线只挂在 **Raw** 名下（2026-11-17 第⑥次裁定）：
	// `FacEventBus` 留给安全模块注册的**代理面**，消费方只能取到代理。
	return []string{kernelapi.FacEventBusRaw}
}

func (Module) Init(ks *kstate.State) error {
	evBus := events.NewBus()
	ks.Provide(kernelapi.FacEventBusRaw, evBus)
	log.Printf("[homed] kernel bus ready: raw EventBus (security will hijack it)")
	return nil
}

func init() { kernelmod.Register(Module{}) }
