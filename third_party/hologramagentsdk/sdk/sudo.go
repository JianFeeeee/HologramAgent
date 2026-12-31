package sdk

import (
	"fmt"
	"strings"
)

// sudo.go —— sudo 授权机制的公开 SDK 契约。
//
// 插件通过 PluginSDK 注册自己的 sudo_require 触发项与 sudo 授权请求途径，
// 并在工具/授权处理中使用 SudoAPI 返回要求、读取请求、提交验证结果。
// 内核控制栈、超时、幂等、票据与自动重跑；插件不直接签发权限。

const (
	// SudoRequireMarkerKey 是工具 handler 返回的 sudo_require 标记键。
	SudoRequireMarkerKey = "__hologram_sudo_require__"
	// SudoGrantArgKey 是内核在工具参数中注入 *SudoGrant 的旁路键。
	// 值必须是内核构造的 *SudoGrant（Go 类型），模型的 JSON 参数无法构造它。
	SudoGrantArgKey = "\x00kernel.sudo_grant\x00"
	// SudoRequestArgKey 是内核在授权请求工具参数中注入 *SudoRequestBatch 的旁路键。
	// 同样只认内核构造的 Go 值，不从 JSON 字符串解析。
	SudoRequestArgKey = "\x00kernel.sudo_request\x00"
	// SudoPasswordPlaceholder 是插件代码/参数里的 sudo 密码占位符。
	//
	// 语义：它就是密码的位置。经 sudo 授权通过后，内核把占位符替换成
	// core.sudo.password 的值；未通过则不替换并报错。
	// 固定名（不 HMAC 派生）是刻意的——它不含密码信息，任何插件都能写它，
	// 因此 sudo 授权（sudorequire 校验）是唯一保护。
	SudoPasswordPlaceholder = "{PASSWORDREQUIRE}"
)

// SudoGrant 是内核对**单次工具调用**下发的已授权凭据。
// 只由内核构造：内置插件由内核直接写入参数；外部 proc 插件由桥的独立 RPC
// 字段下发，模板重建。模型参数只能是 JSON 值，永远构造不出这个 Go 类型。
type SudoGrant struct {
	Plugin string `json:"plugin,omitempty"`
	Item   string `json:"item,omitempty"`
}

// SudoRequestBatch 是内核在单次 provider 调用参数里下发的待验证请求批次。
// 与 SudoGrant 同理：Go 类型，模型 JSON 无法构造。
type SudoRequestBatch struct {
	Requests []SudoRequest
}

// SudoRequireDef 描述一个插件注册的 sudo_require 触发项。
type SudoRequireDef struct {
	Description string `json:"description,omitempty"`
	// Timeout 是授权超时（duration 字符串如 "10s"）；留空使用默认 10s。
	Timeout string `json:"timeout,omitempty"`
}

// SudoProviderDef 描述一个插件注册的 sudo 请求途径。
type SudoProviderDef struct {
	Description string `json:"description,omitempty"`
	// ToolName 是暴露给模型的请求工具名；留空默认 sudo_request_<name>。
	ToolName string `json:"tool_name,omitempty"`
	// Parameters 是请求工具的 JSON Schema 参数；留空为无参数对象。
	Parameters map[string]interface{} `json:"parameters,omitempty"`
}

// SudoRequest 是一条待验证的 sudo 授权请求（内核在 provider 工具参数中下发）。
type SudoRequest struct {
	ID      string `json:"id"`
	BatchID string `json:"batch_id,omitempty"`
	FrameID string `json:"frame_id,omitempty"`
	AgentID string `json:"agent_id,omitempty"`
	Plugin  string `json:"plugin,omitempty"`
	Item    string `json:"item,omitempty"`
	Target  string `json:"target,omitempty"`
	Tool    string `json:"tool,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Timeout string `json:"timeout,omitempty"`
	// Arguments 是触发 sudo_require 的原工具参数（供审批展示）。
	Arguments map[string]interface{} `json:"arguments,omitempty"`
}

// SudoDecision 是 provider 对一条请求的验证结果。
type SudoDecision struct {
	Approved bool   `json:"approved"`
	Reason   string `json:"reason,omitempty"`
}

// SudoResolveFunc 由宿主注入，用于把验证结果提交给内核。
type SudoResolveFunc func(requestID string, decision SudoDecision) error

// SudoAPI 是插件工具/逻辑使用的 sudo 运行时面。
type SudoAPI interface {
	// Require 检查当前参数是否已有对应授权旁路；未授权时返回 sudo_require
	// 标记结果与 true，插件 handler 应直接返回该结果（不执行原操作）。
	Require(args map[string]interface{}, item, reason string) (interface{}, bool)
	// Requests 读取内核下发给本 provider 工具调用的待处理请求批次。
	Requests(args map[string]interface{}) []SudoRequest
	// Resolve 提交某条请求的验证结果；仅请求所属 provider 插件可调用。
	Resolve(requestID string, decision SudoDecision) error
	// Password 取回本次调用可用的 sudo 密码（B 通道）。
	//
	// args 是本次工具调用参数（需含 sudo 授权旁路）；item 是本次触发项。
	// 未授权或 core.sudo.password 未配置时返回错误——不返回空串。
	// 只取 {PASSWORDREQUIRE} 这一个固定密码，不是任意 secret。
	Password(args map[string]interface{}, item string) (string, error)
}

// SudoRequireRegistrar 是 sudo_require 触发项注册回调（宿主注入）。
type SudoRequireRegistrar func(item string, def SudoRequireDef) error

// SudoPasswordFunc 由宿主注入：返回 sudo 密码（未配置时 error）。
type SudoPasswordFunc func(args map[string]interface{}, item string) (string, error)

type sudoAPI struct {
	plugin   string
	resolve  SudoResolveFunc
	password SudoPasswordFunc
}

// NewSudoAPI 构造插件侧 SudoAPI（内置与外部 proc 插件共用）。
func NewSudoAPI(pluginName string, resolve SudoResolveFunc) SudoAPI {
	return &sudoAPI{plugin: pluginName, resolve: resolve}
}

// NewSudoAPIWithPassword 同 NewSudoAPI，但带 B 通道的密码提供者。
func NewSudoAPIWithPassword(pluginName string, resolve SudoResolveFunc, password SudoPasswordFunc) SudoAPI {
	return &sudoAPI{plugin: pluginName, resolve: resolve, password: password}
}

func (a *sudoAPI) Require(args map[string]interface{}, item, reason string) (interface{}, bool) {
	item = strings.TrimSpace(item)
	if item == "" {
		return map[string]interface{}{
			"error": "sudo_require: empty item",
		}, true
	}
	if sudoGranted(args, a.plugin, item) {
		return nil, false
	}
	return map[string]interface{}{
		SudoRequireMarkerKey: map[string]interface{}{
			"plugin": a.plugin,
			"item":   item,
			"reason": reason,
		},
	}, true
}

func (a *sudoAPI) Requests(args map[string]interface{}) []SudoRequest {
	if args == nil {
		return nil
	}
	// 只认内核构造的 *SudoRequestBatch（Go 类型），不从 args 里的 JSON
	// 字符串/数组解析 —— 那是模型可控的输入，可以伪造待验证请求。
	b, ok := args[SudoRequestArgKey].(*SudoRequestBatch)
	if !ok || b == nil {
		return nil
	}
	return append([]SudoRequest(nil), b.Requests...)
}

func (a *sudoAPI) Resolve(requestID string, decision SudoDecision) error {
	if a.resolve == nil {
		return fmt.Errorf("sudo: resolve channel is not available")
	}
	if strings.TrimSpace(requestID) == "" {
		return fmt.Errorf("sudo: request id is required")
	}
	return a.resolve(requestID, decision)
}

// Password 取回本次调用可用的 sudo 密码（B 通道）。
func (a *sudoAPI) Password(args map[string]interface{}, item string) (string, error) {
	item = strings.TrimSpace(item)
	if item == "" {
		return "", fmt.Errorf("sudo: password item must not be empty")
	}
	if !sudoGranted(args, a.plugin, item) {
		return "", fmt.Errorf("sudo: %s 未经 sudo 授权，不能取回密码", item)
	}
	if a.password == nil {
		return "", fmt.Errorf("sudo: password channel is not available")
	}
	return a.password(args, item)
}

func sudoGranted(args map[string]interface{}, plugin, item string) bool {
	if args == nil {
		return false
	}
	// 只认内核签发的 *SudoGrant（Go 类型）。不从 args 里的 JSON 解析：
	// 旧实现把授权写成字符串，模型在工具参数里写同名键就能伪造。
	// JSON 反序列化永远产不出 *SudoGrant。
	g, ok := args[SudoGrantArgKey].(*SudoGrant)
	if !ok || g == nil {
		return false
	}
	pluginOK := g.Plugin == "*" || g.Plugin == plugin
	itemOK := g.Item == "*" || g.Item == item
	return pluginOK && itemOK
}
