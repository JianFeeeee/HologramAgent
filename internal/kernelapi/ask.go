package kernelapi

import (
	"context"
	"time"

	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// ask.go —— 内核 ask 栈对消费方的窄接口（基座/类型只经此访问）。
// 实现位于 internal/ask；模块装配在 kernelmod/ask。
//
// ask 栈和 sudo 栈是两套独立状态机：sudo 是权限闸门（批准后签 grant 重跑），
// ask 是信息回填（把外部答案交回挂起的调用）。ask 的回答永远不能转成授权。

// AskFrame 是压入 agent 实例 ask 栈的一层挂起提问。
type AskFrame struct {
	ID          string        `json:"id"`
	AgentID     string        `json:"agent_id"`
	RequesterID string        `json:"requester_id,omitempty"`
	ParentID    string        `json:"parent_id,omitempty"`
	Kind        string        `json:"kind"`   // user | parent
	Target      string        `json:"target"` // user | parent
	CallID      string        `json:"call_id,omitempty"`
	Tool        string        `json:"tool,omitempty"`
	Question    string        `json:"question"`
	Timeout     time.Duration `json:"timeout,omitempty"`
	CreatedAt   time.Time     `json:"created_at,omitempty"`
}

// AskFrameState 是栈帧在等待回答期间的状态。
type AskFrameState string

const (
	AskFramePending  AskFrameState = "pending"
	AskFrameAnswered AskFrameState = "answered"
	AskFrameCanceled AskFrameState = "canceled"
)

// AskAnswer 是外部对一条提问的回答（数据，不是权限凭据）。
type AskAnswer struct {
	Text     string `json:"text,omitempty"`
	Canceled bool   `json:"canceled,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Source   string `json:"source,omitempty"`
}

// AskFrameResult 是一次等待后某栈帧的结果。
type AskFrameResult struct {
	Frame          AskFrame      `json:"frame"`
	State          AskFrameState `json:"state"`
	Answer         AskAnswer     `json:"answer,omitempty"`
	RequestID      string        `json:"request_id,omitempty"`
	ProviderPlugin string        `json:"provider_plugin,omitempty"`
	ProviderTool   string        `json:"provider_tool,omitempty"`
	Reason         string        `json:"reason,omitempty"`
	TimedOut       bool          `json:"timed_out,omitempty"`
}

// AskService 是内核 ask 模块的消费接口（基座使用）。
type AskService interface {
	Timeout() time.Duration

	StackLen(agentID string) int
	PendingFrames(agentID string) []AskFrame
	PushFrame(agentID string, frame AskFrame) (AskFrame, error)
	EnsureRequests(agentID, providerPlugin, providerID, toolName string, frames []AskFrame) ([]pubsdk.AskRequest, bool, error)
	CancelRequests(agentID string, requestIDs []string)
	CancelFrame(agentID, frameID string) bool
	WaitFrame(ctx context.Context, agentID, frameID string, timeout time.Duration) AskFrameResult
	PopFrame(agentID, frameID string) (AskFrame, bool)

	Resolve(plugin, requestID string, answer pubsdk.AskAnswer) error
	ResolveParent(parentID, frameID string, answer AskAnswer) error

	ClearStack(agentID, reason string)
	ReleaseAgent(agentID string)
	CancelProvider(plugin string)
	Status(agentID string) map[string]interface{}
}
