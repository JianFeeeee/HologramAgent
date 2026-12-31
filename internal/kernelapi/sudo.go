package kernelapi

import (
	"time"

	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// sudo.go —— 内核 sudo 模块对消费方的窄接口（基座/类型只经此访问）。
// 实现位于 internal/sudo；模块装配在 kernelmod/sudo。

// SudoPasswordPlaceholder 是插件代码/参数里的 sudo 密码占位符（转发公开 SDK）。
const SudoPasswordPlaceholder = pubsdk.SudoPasswordPlaceholder

// SudoMode 是 agent 实例的三档 sudo 状态。
type SudoMode string

const (
	// SudoModeFull：完整模式，不需要授权，不拦截。
	SudoModeFull SudoMode = "full"
	// SudoModeObserve：观察模式，记录命中但不拦截。
	SudoModeObserve SudoMode = "observe"
	// SudoModeAuth：授权模式，走 sudo 栈与请求验证流程。
	SudoModeAuth SudoMode = "auth"
)

// SudoFrame 是压入 agent 实例 sudo 栈的一层挂起调用。
type SudoFrame struct {
	ID           string                 `json:"id"`
	AgentID      string                 `json:"agent_id"`
	Plugin       string                 `json:"plugin"`
	Item         string                 `json:"item"`
	Target       string                 `json:"target"`
	CallID       string                 `json:"call_id,omitempty"`
	Tool         string                 `json:"tool,omitempty"`
	Reason       string                 `json:"reason,omitempty"`
	Arguments    map[string]interface{} `json:"arguments,omitempty"`
	RawArguments string                 `json:"raw_arguments,omitempty"`
	Timeout      time.Duration          `json:"timeout,omitempty"`
	CreatedAt    time.Time              `json:"created_at,omitempty"`
}

// SudoFrameState 是栈帧在等待验证中的状态。
type SudoFrameState string

const (
	SudoFramePending  SudoFrameState = "pending"
	SudoFrameApproved SudoFrameState = "approved"
	SudoFrameDenied   SudoFrameState = "denied"
	// SudoFrameHandled 表示该帧已被其他并发途径处理并从栈中弹出。
	SudoFrameHandled SudoFrameState = "handled"
)

// SudoFrameResult 是一次等待后某栈帧的验证结果。
type SudoFrameResult struct {
	Frame          SudoFrame      `json:"frame"`
	State          SudoFrameState `json:"state"`
	RequestID      string         `json:"request_id,omitempty"`
	ProviderPlugin string         `json:"provider_plugin,omitempty"`
	ProviderTool   string         `json:"provider_tool,omitempty"`
	Reason         string         `json:"reason,omitempty"`
}

// SudoWaitResult 汇总一次 provider 请求批次等待后的结果。
type SudoWaitResult struct {
	Results  []SudoFrameResult `json:"results"`
	TimedOut bool              `json:"timed_out"`
}

// SudoService 是内核 sudo 模块的消费接口（基座使用）。
type SudoService interface {
	Mode(agentID string) SudoMode
	SetAgentMode(agentID string, mode SudoMode) error

	RegisterRequire(plugin, item string, def pubsdk.SudoRequireDef) error
	HasRequire(plugin, item string) bool
	ItemEnabled(plugin, item string) bool
	TimeoutFor(plugin, item string) time.Duration

	// Password 返回 core.sudo.password（未配置时为空串）。
	//
	// 用于替换 {PASSWORDREQUIRE} 占位符：只有经 sudo 授权通过后才回填；
	// 未通过则占位符不替换并报错。
	Password() string
	// VerifyPassword 常数时间比对候选值与 core.sudo.password（供 WebUI/provider 验证输入）。
	VerifyPassword(input string) bool

	Resolve(plugin, requestID string, decision pubsdk.SudoDecision) error

	StackLen(agentID string) int
	PendingFrames(agentID string) []SudoFrame
	PushFrame(agentID string, frame SudoFrame) (SudoFrame, error)
	EnsureRequests(agentID, providerPlugin, providerID, toolName string, frames []SudoFrame) ([]pubsdk.SudoRequest, bool, error)
	CancelRequests(agentID string, requestIDs []string)
	CancelFrame(agentID, frameID string) bool
	WaitFrames(agentID string, frameIDs []string, timeout time.Duration) SudoWaitResult
	PopFrame(agentID, frameID string) (SudoFrame, bool)

	ClearStack(agentID, reason string)
	ReleaseAgent(agentID string)
	RecordObserve(agentID, plugin, item, tool, reason string, args map[string]interface{})
	Status(agentID string) map[string]interface{}
}
