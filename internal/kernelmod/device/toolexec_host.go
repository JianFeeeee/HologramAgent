package device

// toolexec_host.go —— 执行链需要的**能力面**（全部由内核设施提供）。
//
// # 为什么不再是「宿主」
//
// 现在按**能力**拆成四组窄接口，由装配期注入。执行时只多一个「我是谁」。
//
// # 只保留三项 agent 状态
//
// 身份（agentID / isChild）、取消登记、工具阶段需要填的身份字段 ——
// 这三样是**实例自己的运行态**，不属任何设施。

import (
	"context"

	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
)

// SecurityAccess 是安全闸门（工具授权 / 路径 / 网络 / 产出物 / 内容审查）。
type SecurityAccess interface {
	// SecurityGate 返回闸门（未启用时是 Disabled 实现，不是 nil）。
	SecurityGate() kernelapi.SecurityGate
}

// ToolAccess 是插件工具表（含声明里的 ParallelSafe / Serial）。
type ToolAccess interface {
	ToolRegistry() *kit.ToolRegistry
}

// CancelRegistry 是按实例的工具取消登记（运行态，非设施）。
type CancelRegistry interface {
	Register(agentID string, cancel context.CancelFunc) uint64
	Unregister(agentID string, id uint64)
	// CancelAll 取消某实例的全部在跑工具（停机时）。
	CancelAll(agentID string)
}

// ── SecurityAccess / ToolAccess 的具体实现 ──

type securityAccess struct{ g kernelapi.SecurityGate }

func (a securityAccess) SecurityGate() kernelapi.SecurityGate { return a.g }

type toolAccess struct{ r *kit.ToolRegistry }

func (a toolAccess) ToolRegistry() *kit.ToolRegistry { return a.r }
