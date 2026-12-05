// Package config 是 config 模块：**打开配置库**并把它的产物提供成设施。
//
// ## 2026-12-04：Group 0 进图（config 段）
//
// 用户裁定：「Group0 为什么不能进图？声明对了依赖本身就可以表达时序」。
// 原先 config.db 的打开/播种/读权威 data_dir 全在 main 里顺序执行 —— 都是
// "产出数据给他"的形态，不是副作用顺序。现在它们进模块：
//
//	bootstrap-args（第 0 层）→ config（第 1 层，本模块）
//	  Requires FacBootArg（拿 cliDataDir）
//	  Init：打开 <cliDataDir>/config.db → SeedDefaults → 读 core.daemon.data_dir
//	        确权威 dataDir（覆盖 -data）→ 回填 ks.DataDir
//	  Provides：FacConfig（"配置库就绪"阶段标记）+ FacCfgReg（库句柄）+ FacDataDir（权威目录）
//
// ## ★ 它不再 Provide "配置快照"（FacCfg）
//
// 配置快照（`cfgReg.ToConfig()`）读 core.llm.* 的**密文**，必须在 security
// 装好密钥**之后** —— 那是 config-snapshot 模块的职责（Requires FacSecurity）。
// 本模块只到"库打开了、权威目录定了"这一层，不碰解密。
package config

import (
	"fmt"
	"log"
	"path/filepath"
	"strings"

	internalConfig "github.com/JianFeeeee/HologramAgent/internal/config"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod/bootstrapargs"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
)

// Module 打开配置库并定权威数据目录。
type Module struct{}

func (Module) Name() string       { return "config" }
func (Module) Requires() []string { return []string{kernelmod.FacBootArg} }
func (Module) Provides() []string {
	// ★ 不 Provide FacConfig（那是 `*types.Config` 快照，归 config-snapshot）。
	//   本模块只到"库打开了、权威目录定了"这一层，不碰解密。
	return []string{kernelmod.FacCfgReg, kernelmod.FacDataDir}
}

func (Module) Init(ks *kstate.State) error {
	args := kernelmod.MustValue[*bootstrapargs.Args](ks, kernelmod.FacBootArg)
	if args == nil {
		return fmt.Errorf("config 模块：FacBootArg 未提供 —— bootstrap-args 必须先完成")
	}
	cliDataDir := args.DataDir
	if cliDataDir == "" {
		return fmt.Errorf("config 模块：启动参数里的 dataDir 为空")
	}

	// ① 打开配置库（唯一配置源）。
	cfgReg := internalConfig.NewConfigRegistry(filepath.Join(cliDataDir, "config.db"))
	cfgReg.SeedDefaults(cliDataDir)
	ks.CfgReg = cfgReg
	ks.Provide(kernelmod.FacCfgReg, cfgReg)

	// ② 数据目录**权威源**：数据库优先，命令行次之（用户 2026-10-28 裁定）。
	//    只在 cfgReg 之后读一次 —— 库只开一次，键只读一次（避免自我引用链）。
	dataDir := cliDataDir
	if dbDir := strings.TrimSpace(cfgReg.GetString("core.daemon.data_dir", "")); dbDir != "" {
		if clean := filepath.Clean(dbDir); clean != filepath.Clean(cliDataDir) {
			log.Printf("[homed] data dir: 以数据库 core.daemon.data_dir 为准 → %s（原 -data %s）", clean, cliDataDir)
		}
		dataDir = filepath.Clean(dbDir)
	}
	ks.DataDir = dataDir
	ks.Provide(kernelmod.FacDataDir, dataDir)

	return nil
}

func init() { kernelmod.Register(Module{}) }
