// Package logging 把**日志目录**提供成设施（Requires FacDataDir）。
//
// ## ★ 为什么文件日志的**初始化**不在本模块
//
// 日志必须在最早时刻就能落盘 —— 否则 bootstrap-args / config 阶段的错误
// （比如 config.db 打不开）只打到 stderr，重启后查不到。所以 cmd/homed 在
// 装配**之前**调 setupLogging（那是"对外部观察者的副作用"，与心跳首写同类，
// 按裁定不进图）。
//
// 本模块只做一件可进图的事：把已算好的 logDir 变成 `FacLogDir` 设施，
// 让下游（config-snapshot 等）能 `Requires{FacLogDir}` 表达"我需要日志目录
// 已就绪"。这是数据依赖，不是副作用顺序。
package logging

import (
	"fmt"
	"path/filepath"

	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
)

// Mount 由 cmd/homed 在 setupLogging 之后、装配之前调用。
var mountedDir string

func Mount(logDir string) { mountedDir = logDir }

type Module struct{}

func (Module) Name() string       { return "logging" }
func (Module) Requires() []string { return []string{kernelmod.FacDataDir} }
func (Module) Provides() []string { return []string{kernelmod.FacLogDir} }

func (Module) Init(ks *kstate.State) error {
	dir := mountedDir
	if dir == "" {
		// 未显式 Mount ⇒ 从权威 dataDir 推导（保证设施非空）。
		dataDir := kernelmod.MustValue[string](ks, kernelmod.FacDataDir)
		if dataDir == "" {
			return fmt.Errorf("logging：FacDataDir 未提供 —— config 模块必须先完成")
		}
		dir = filepath.Join(dataDir, "log")
	}
	ks.Provide(kernelmod.FacLogDir, dir)
	return nil
}

func init() { kernelmod.Register(Module{}) }
