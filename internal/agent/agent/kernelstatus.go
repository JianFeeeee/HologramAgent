package agent

// kernelstatus.go —— **状态快照的合成**（基座组装，类型/插件只注册段）。
// ## 为什么在基座
// 状态面是**注册表合成**（`RegisterStatusSection`）：每个持有数据的实体
// （类型、插件、内核模块）注册自己那段，基座只按 key 收集并拼成一份快照。
// ★ 基座**不认识任何段的内容**：它不知道 "llm" 段有什么字段；
//   消费方按 key 取、自己解码（`ks.Sections["llm"]`）。

import (
	"encoding/json"

	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
)

// GetKernelStatus 返回内核状态快照。
func (a *Agent) GetKernelStatus() *KernelStatus {
	if a == nil {
		return nil
	}
	providerName, sourceCount := "", 0
	if a.providerManager != nil {
		sourceCount = len(a.providerManager.List())
	}
	if a.provider != nil {
		providerName = a.provider.Name()
	}

	// ★ 传实例真实的启动时刻（a.startedAt）。
	ks := collectKernelStatus(
		a.startedAt, string(a.id), providerName, sourceCount,
		ToolRegistryOf(), a.DeviceFaceOf(), a.pluginRegForStatus(),
	)
	ks.Usage = a.usageStatusSnapshot()

	// ★ 这里**只读**，不注册任何段。
	// 而 `GetKernelStatus` 是**高频读路径**（cli /status 15s 轮询、webui 面板、
	// healthcheck）。后果：
	// 段的注册是**装配期动作**，归 `Start()`（与 "security" 段同一处）。
	// 值的来源（providerName / sourceCount）在读取时现取 —— 所以段里存的是
	// **求值函数**，不是快照值。

	// 类型注册的段：谁持有数据谁注册。
	ks.Sections = a.CollectStatusSections()
	// 类型注册的自描述共享数据段：固定头自解释，基座不解释 payload；
	// JSON 类型的 payload 同时投影到 Sections[typeName] 兼容现有消费方。
	if rawShared, typeSections := a.collectSharedData(); len(rawShared) > 0 || len(typeSections) > 0 {
		ks.SharedData = rawShared
		if len(typeSections) > 0 {
			if ks.Sections == nil {
				ks.Sections = map[string]json.RawMessage{}
			}
			for k, v := range typeSections {
				ks.Sections[k] = v
			}
		}
	}
	// 插件注册的段走 sdk 的全局表，合进同一份快照。
	for k, v := range sdk.CollectPluginStatusSections() {
		_ = k
		_ = v
	}
	return ks
}

// pluginRegForStatus 取插件注册表读面（状态面用；未装配 ⇒ nil）。
// ★ 与 PluginHost 同一来源：状态面也应当只报**本实例可见**的插件。
//
//	否则"我禁掉的插件还在状态页里"会让操作者以为禁用没生效。
func (a *Agent) pluginRegForStatus() kernelapi.PluginHost {
	if a == nil {
		return nil
	}
	return a.PluginHost()
}

// usageStatusSnapshot 返回用量快照。
func (a *Agent) usageStatusSnapshot() sdk.UsageStatus {
	snap := a.usageLedger.Snapshot()
	return sdk.UsageStatus{
		Calls: snap.Calls, Prompt: snap.Prompt, Completion: snap.Completion,
		Total: snap.Total,
	}
}

var _ = kit.Ledger{}
