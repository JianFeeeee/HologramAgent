// Package configsnapshot 是**配置快照**模块：`cfgReg.ToConfig()` 的产物。
//
// ## ★ 关键边：Requires FacSecurity
//
// 这不是"约定安全块摆前面"，而是它**消费 security 的解密能力**：
// `ToConfig()` 读 `core.llm.*.api_key` 的**密文**，密钥没就绪 ⇒ 解不开 ⇒
// api_key 变空串 ⇒ 全部 provider 401 invalid api key（2026-10-16 真实事故）。
//
// 写成 `Requires{FacSecurity}` 后，这条边进了 depgraph.bin：
//
//	· BFS 保证 security 的层号 < 本模块的层号；
//	· 有人删掉这条 Requires ⇒ 图与二进制 hash 不匹配 ⇒ 拒绝启动。
//
// 事故从"靠人记得把安全块摆前面"变成"结构上不可能复发"。
//
// ## 与 config 模块的分工
//
//	config          打开 config.db（FacCfgReg）+ 定权威目录（FacDataDir）
//	config-snapshot ToConfig（读 core.llm.*，需解密）→ FacCfg
package configsnapshot

import (
	"fmt"

	internalConfig "github.com/JianFeeeee/HologramAgent/internal/config"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
)

type Module struct{}

func (Module) Name() string { return "config-snapshot" }

// ★ Requires 三个：配置库句柄 + 安全（解密能力）+ 数据目录。
//
//	FacSecurity 是最关键的那条（见包注释）。
func (Module) Requires() []string {
	return []string{kernelmod.FacCfgReg, kernelmod.FacSecurity, kernelmod.FacDataDir}
}

func (Module) Provides() []string {
	// ★ FacConfig 也由本模块 Provide：下游多模块 `Requires{FacConfig}` 并
	//   `MustValue[*types.Config]`（tracker/lua/supervisor/llm/pluginhost）。
	//   FacCfg 是同值的别名设施（新语义名）。二者同源。
	return []string{kernelmod.FacCfg, kernelmod.FacConfig}
}

func (Module) Init(ks *kstate.State) error {
	cfgReg, _ := kernelmod.MustValueAny(ks, kernelmod.FacCfgReg).(*internalConfig.ConfigRegistry)
	if cfgReg == nil {
		return fmt.Errorf("config-snapshot：FacCfgReg 未提供 —— config 模块必须先完成")
	}
	dataDir := kernelmod.MustValue[string](ks, kernelmod.FacDataDir)
	// 读 core.llm.* —— 此刻 FacSecurity 已就绪（Requires 保证），密文能解。
	cfgReg.SetLLMSnapshotFile(dataDir + "/llm_snapshot.json")
	cfg := cfgReg.ToConfig()
	ks.Cfg = cfg // 兼容残留的裸字段读点（main 的一致性检查等），逐步迁移
	ks.Provide(kernelmod.FacCfg, cfg)
	ks.Provide(kernelmod.FacConfig, cfg)
	return nil
}

func init() { kernelmod.Register(Module{}) }
