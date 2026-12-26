package sdk

import (
	"encoding/json"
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
	// SudoGrantArgKey 是内核在工具参数中注入的已授权旁路键（JSON 字符串）。
	SudoGrantArgKey = "\x00kernel.sudo_grant\x00"
	// SudoRequestArgKey 是内核在授权请求工具参数中注入的待处理请求旁路键。
	SudoRequestArgKey = "\x00kernel.sudo_request\x00"
)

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
}

// SudoRequireRegistrar 是 sudo_require 触发项注册回调（宿主注入）。
type SudoRequireRegistrar func(item string, def SudoRequireDef) error

type sudoAPI struct {
	plugin  string
	resolve SudoResolveFunc
}

// NewSudoAPI 构造插件侧 SudoAPI（内置与外部 proc 插件共用）。
func NewSudoAPI(pluginName string, resolve SudoResolveFunc) SudoAPI {
	return &sudoAPI{plugin: pluginName, resolve: resolve}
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
	raw, ok := args[SudoRequestArgKey].(string)
	if !ok || raw == "" {
		// 兼容进程内直传 map/slice。
		return requestsFromValue(args[SudoRequestArgKey])
	}
	var out []SudoRequest
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func requestsFromValue(v interface{}) []SudoRequest {
	switch x := v.(type) {
	case []SudoRequest:
		return append([]SudoRequest(nil), x...)
	case []interface{}:
		var out []SudoRequest
		for _, it := range x {
			b, err := json.Marshal(it)
			if err != nil {
				continue
			}
			var r SudoRequest
			if json.Unmarshal(b, &r) == nil {
				out = append(out, r)
			}
		}
		return out
	case map[string]interface{}:
		b, err := json.Marshal(x)
		if err != nil {
			return nil
		}
		var r SudoRequest
		if json.Unmarshal(b, &r) == nil {
			return []SudoRequest{r}
		}
	}
	return nil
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

func sudoGranted(args map[string]interface{}, plugin, item string) bool {
	if args == nil {
		return false
	}
	raw, ok := args[SudoGrantArgKey]
	if !ok || raw == nil {
		return false
	}
	var grant struct {
		Plugin string `json:"plugin"`
		Item   string `json:"item"`
	}
	switch v := raw.(type) {
	case string:
		if v == "" || json.Unmarshal([]byte(v), &grant) != nil {
			return false
		}
	case map[string]interface{}:
		b, err := json.Marshal(v)
		if err != nil || json.Unmarshal(b, &grant) != nil {
			return false
		}
	default:
		return false
	}
	pluginOK := grant.Plugin == "*" || grant.Plugin == plugin
	itemOK := grant.Item == "*" || grant.Item == item
	return pluginOK && itemOK
}
