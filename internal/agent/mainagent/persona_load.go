package mainagent

// persona_load.go —— 人格从**配置读面**载入（内核能力，类型共用同一条路径）。
//
// ## 归属（2026-12-05 用户裁定）
//
// 「人格部分应该是基座提供各个类型使用」+「你好好看看基座是怎么向 agent
// 暴露接口和配置项的？agentconfig 被你吃了？」
//
// 基座向 agent 暴露配置项的唯一形态就是 `AgentConfig.Cfg`
// （`kernelapi.ConfigStore`：GetString / GetInt / GetBool / Set）。
// 人格就是配置项 `core.agent.personal_prompt` —— 于是它不需要任何专属通道，
// 也不需要装配点替它生产，类型自己读即可。这与 DistillInterval /
// MaxContextSize / InputProcessing 等所有配置项完全同一形态。
//
// 人格**文件** `<DataDir>/personal/personal.md` 优先于配置项：
// 现场改文件立刻生效，不必进配置文件改一行再重启（运维实际用法）。
//
// ## 与旧实现的区别
//
// 旧：`kernelmod/agent` 的 `loadPersonality(cfg, cfgReg)` 生产，
// 塞进 `rootArg["personality"]`，mainagent 的 construct 转发
// `MountMainValues`，installState 再从 `MainValues()` 取出。
// 那条链让**基座知道"主 agent 私有值"是什么** —— 是 mainagent 专属耦合。
//
// 新：类型自己 `a.Cfg().GetString(...)` ⇒ 基座不认识人格，也没有
// personality / personaStore 字段。

import (
	"log"
	"path/filepath"
	"strings"

	"github.com/JianFeeeee/HologramAgent/internal/agent"
	"github.com/JianFeeeee/HologramAgent/internal/config"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
)

// loadPersonality 载入人格：文件优先，其次配置项，都没有 ⇒ nil。
func loadPersonality(cfg kernelapi.ConfigStore, dataDir string) *agent.Personality {
	personalPath := filepath.Join(dataDir, "personal", "personal.md")
	personality, err := agent.LoadPersonality(personalPath)
	if err != nil {
		log.Printf("[main] warning: load personality: %v", err)
	}
	if personality != nil && personality.Content != "" {
		log.Printf("[main] persona source=file %s (takes precedence over config), %d bytes",
			personalPath, len(personality.Content))
		if hints := agent.PersonaStaleHints(personality.Content); len(hints) > 0 {
			log.Printf("[main] warning: persona file contains content that will rot %v -- migrate to config entry "+
				"core.agent.personal_prompt (the default template has no version number; when asked for the version, "+
				"use the runtime snapshot)", hints)
		}
		return personality
	}
	if cfg != nil {
		if pv := cfg.GetString("core.agent.personal_prompt", config.DefaultPersonaPrompt); strings.TrimSpace(pv) != "" {
			log.Printf("[main] persona source=config entry core.agent.personal_prompt, %d bytes", len(pv))
			return &agent.Personality{Content: pv, Path: "(core.agent.personal_prompt)"}
		}
	}
	log.Printf("[main] persona source=none (config entry empty and no persona file)")
	return nil
}

// personaStoreOf 给出人格**写回**面（persona_set 工具与首启门禁用）。
//
// ★ 它要求底层是 `*config.ConfigRegistry`（RegistryPersonaStore 的实现前提）：
// 首启标记与人格落库共用 internal/config 的那套实现，不另写一份。
func personaStoreOf(cfg kernelapi.ConfigStore) PersonaStore {
	reg, ok := cfg.(*config.ConfigRegistry)
	if !ok || reg == nil {
		return nil
	}
	return config.RegistryPersonaStore{Reg: reg}
}
