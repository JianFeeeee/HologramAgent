// Package safemode 是**安全模式 agent 类型**（`safemode`）。
//
// ## 它为什么是一个"类型"，而不是 failback.go 里的一段过程式分支
//
// 这与 `main` / `resident` / `rtchild` / `worker` 完全同构（一张类型表、
// 一个入口）。安全模式不再是"另一条启动路径"，而是"另一种根类型"。
//
// ## 它做什么 / 不做什么
//
// 系统提示词来自配置 `core.agent.safemode.trigger_prompt`（回退到
// `core.agent.safemode.system_prompt`，再回退到内置文案）：安全模式 agent
// 若日后接上 LLM 循环（恢复推理），身份已就位。
package safemode

import (
	"fmt"

	"github.com/JianFeeeee/HologramAgent/internal/agent/agent"
	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	"github.com/JianFeeeee/HologramAgent/internal/agent/registry"
)

// TypeName 是本类型的注册名（`core.agent.main_type` 取它即选中安全模式根实例）。
const TypeName = "safemode"

// 配置键：安全模式 agent 的系统提示词 / 触发提示词。
const (
	cfgKeyTriggerPrompt   = "core.agent.safemode.trigger_prompt"
	cfgKeySystemPrompt    = "core.agent.safemode.system_prompt"
	defaultSafeModePrompt = "你是 HologramAgent 的安全模式守护实例。" +
		"主 agent 连续崩溃后内核进入受限启动，唯一职责是维持最小可用面、" +
		"配合恢复流程，并等待用户选择『继续尝试恢复』或『重启内核』。"
)

func init() {
	// 与其余内置类型同一张表、同一个入口。注册失败 = 计划错误（panic）。
	if err := registry.Register(descriptor()); err != nil {
		panic("agent/safemode: " + err.Error())
	}
}

func descriptor() registry.Descriptor {
	return registry.Descriptor{
		Meta: registry.Meta{
			Type:        TypeName,
			Description: "安全模式根实例：主 agent 崩溃超限后由内核按配置拉起，最小可用、常驻直到恢复或用户重启",
			AgentCap:    agentIO.CapText,
			// 安全模式不 offload、不接 inputch（它是根，不是子；不作为被派生子类型）。
		},
		// Construct：造**根实例**并交回 RootHost（与 main 对称）。
		Construct: func(host registry.Host, arg map[string]interface{}) (string, error) {
			cfg, ok := arg["cfg"].(agent.AgentConfig)
			if !ok {
				return "", fmt.Errorf("safemode: 缺少装配料（arg[cfg] 必须是 agent.AgentConfig）")
			}
			cfg.TypeName = TypeName
			cfg.AgentCap = agentIO.CapText

			a := agent.New(cfg)

			// 系统提示词素材来自配置（安全模式自己的键；回退链见常量）。
			if a.Cfg() != nil {
				p := a.Cfg().GetString(cfgKeyTriggerPrompt, "")
				if p == "" {
					p = a.Cfg().GetString(cfgKeySystemPrompt, defaultSafeModePrompt)
				}
				if p != "" {
					a.SetSystemPrompt(p)
				}
			}

			// 交回**根实例**：只有 RootHost 接受（安全模式只作为根被拉起）。
			if rh, ok := host.(*agent.RootHost); ok {
				if err := rh.SetRoot(a); err != nil {
					a.Stop()
					return "", err
				}
				return "safemode 已装配", nil
			}
			a.Stop()
			return "", fmt.Errorf("safemode: 宿主不接受根实例（%T）—— 安全模式只能作为根类型启动", host)
		},
		// Initialize：装配本类型的运行时钩子（极简）。
		Initialize: func(instance any) error {
			a, _ := instance.(*agent.Agent)
			if a == nil {
				return fmt.Errorf("safemode: 实例不是 *agent.Agent（装配错误）")
			}
			h := a.Hooks()

			// 安全模式**不恢复子 agent**（没有子实例；恢复归主 agent）。
			h.Runtime.Restore = func(_ *agent.Agent, _ string) error { return nil }
			// 起停在基座 Start() 里已完成通用登记；安全模式没有额外循环要起/停。
			h.Runtime.Start = func(_ *agent.Agent) {}
			h.Runtime.Stop = func(_ *agent.Agent) {}

			// 上下文策略：整窗型（不裁），安全模式不跑记忆管线。
			if h.ContextBudget == nil {
				h.ContextBudget = func(_ *agent.Agent, b kit.TokenBudget) int { return b.MaxContext }
			}
			// 不做超页处置（整窗型策略：撞窗口即上报/停止，而非裁剪）。
			h.OverflowHandler = nil

			a.SetHooks(h)
			return nil
		},
		Help: func(host registry.Host) string {
			return "安全模式根实例：主 agent 崩溃超限后由内核按 core.agent.main_type=safemode 拉起，" +
				"常驻以维持 webui 等最小面，等待恢复完成或用户重启。"
		},
	}
}
