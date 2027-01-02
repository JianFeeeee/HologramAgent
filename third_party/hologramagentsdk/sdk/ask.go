package sdk

import (
	"fmt"
	"strings"
)

// ask.go —— ask 栈的公开 SDK 契约。
//
// ask 栈用于把外部回答（用户 / 父 agent）交回挂起的调用；
// 回答是数据，不是权限凭据，不能替代 sudo 授权。
// provider 插件通过 RegisterAskProvider 注册承接面，内核把
// *AskRequestBatch 以 Go 类型注入 provider 工具参数，插件用 Ask().Requests
// 读取并最终用 Ask().Resolve 提交回答。

const (
	// AskRequestArgKey 是内核在 ask provider 工具参数中注入 *AskRequestBatch 的旁路键。
	AskRequestArgKey = "\x00kernel.ask_request\x00"

	// AskKindUser / AskKindParent 是提问目标类别。
	AskKindUser   = "user"
	AskKindParent = "parent"
)

// AskRequest 是一条待回答的提问（内核下发给 provider）。
type AskRequest struct {
	ID          string `json:"id"`
	BatchID     string `json:"batch_id,omitempty"`
	FrameID     string `json:"frame_id,omitempty"`
	AgentID     string `json:"agent_id,omitempty"`
	RequesterID string `json:"requester_id,omitempty"`
	ParentID    string `json:"parent_id,omitempty"`
	Kind        string `json:"kind,omitempty"`
	Question    string `json:"question"`
	Timeout     string `json:"timeout,omitempty"`
	Tool        string `json:"tool,omitempty"`
	CallID      string `json:"call_id,omitempty"`
}

// AskAnswer 是 provider 提交的回答。
type AskAnswer struct {
	Text     string `json:"text,omitempty"`
	Canceled bool   `json:"canceled,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Source   string `json:"source,omitempty"`
}

// AskRequestBatch 是内核在单次 provider 调用参数里下发的待回答提问批次。
// 只由内核构造；模型 JSON 无法构造这个 Go 类型。
type AskRequestBatch struct {
	Requests []AskRequest
}

// AskProviderDef 描述一个插件注册的 ask 回答途径。
type AskProviderDef struct {
	Description string                 `json:"description,omitempty"`
	ToolName    string                 `json:"tool_name,omitempty"`
	Parameters  map[string]interface{} `json:"parameters,omitempty"`
}

// AskResolveFunc 由宿主注入，用于把回答提交给内核。
type AskResolveFunc func(requestID string, answer AskAnswer) error

// AskAPI 是插件侧 ask 运行时面。
type AskAPI interface {
	// Requests 读取内核下发给本 provider 工具调用的待回答提问批次。
	Requests(args map[string]interface{}) []AskRequest
	// Resolve 提交某条提问的回答；仅请求所属 provider 插件可调用。
	Resolve(requestID string, answer AskAnswer) error
}

type askAPI struct {
	plugin  string
	resolve AskResolveFunc
}

// NewAskAPI 构造插件侧 AskAPI。
func NewAskAPI(pluginName string, resolve AskResolveFunc) AskAPI {
	return &askAPI{plugin: pluginName, resolve: resolve}
}

func (a *askAPI) Requests(args map[string]interface{}) []AskRequest {
	if args == nil {
		return nil
	}
	b, ok := args[AskRequestArgKey].(*AskRequestBatch)
	if !ok || b == nil {
		return nil
	}
	return append([]AskRequest(nil), b.Requests...)
}

func (a *askAPI) Resolve(requestID string, answer AskAnswer) error {
	if a.resolve == nil {
		return fmt.Errorf("ask: resolve channel is not available")
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return fmt.Errorf("ask: request id is required")
	}
	if !answer.Canceled && strings.TrimSpace(answer.Text) == "" {
		return fmt.Errorf("ask: answer text is required (or set canceled=true)")
	}
	return a.resolve(requestID, answer)
}
