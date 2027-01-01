package proc

import (
	"encoding/json"
	"fmt"

	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// handleRegister 处理注册面：工具 / stage / 输出通道 / 插件 API / 入站通道。
// 本函数体是 corehandler.go 里 Handle 那一个大 switch 的**整块平移**：
// case 标签与 case 体逐字保留，只换了宿主函数（§3.2 的平移原则）。
func (h *coreHandler) handleRegister(method string, params json.RawMessage) (interface{}, error) {
	switch method {
	// ---- 注册面（原 case 1/2/3/4/46）----
	case MethodToolRegister:
		return h.toolRegister(params)
	case MethodStageRegister:
		return h.stageRegister(params)
	case MethodOutputRegister:
		return h.outputRegister(params)
	case MethodAPIRegister:
		var p struct {
			Name string `json:"name"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		return nil, h.sdk.RegisterPluginAPI(p.Name)
	case MethodInputRegister:
		var p struct {
			Name       string            `json:"name"`
			Def        pubsdk.ChannelDef `json:"def"`
			HasCleaner bool              `json:"has_cleaner"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		if p.Name == "" {
			return nil, fmt.Errorf("input.register: 缺少 name")
		}
		cleaner, err := h.cleanerProxy(CleanerScopeInput, p.Name, p.HasCleaner)
		if err != nil {
			return nil, fmt.Errorf("input.register: %w", err)
		}
		if err := validateContextPolicy("input.register", p.Def.ContextPolicy); err != nil {
			return nil, err
		}
		if err := validateRecallPolicy("input.register", p.Def.RecallPolicy); err != nil {
			return nil, err
		}
		def := p.Def
		def.Cleaner = cleaner
		return nil, h.sdk.RegisterInputChannel(p.Name, def)

	case MethodSudoRegisterRequire:
		var p struct {
			Item string                `json:"item"`
			Def  pubsdk.SudoRequireDef `json:"def"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		return nil, h.sdk.RegisterSudoRequire(p.Item, p.Def)

	case MethodSudoResolve:
		var p struct {
			RequestID string              `json:"request_id"`
			Decision  pubsdk.SudoDecision `json:"decision"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		return nil, h.sdk.ResolveSudoRequest(p.RequestID, p.Decision)

	case MethodSudoPassword:
		var p struct {
			Item string                 `json:"item"`
			Args map[string]interface{} `json:"args,omitempty"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		// 授权判定回到内核：只看本插件当前在途工具调用的内核签发 grant
		// （activeGrants），不认 RPC 里的 args。通过后把内核签发的类型化
		// grant 写回 args 再走 SDK 的 Password（SDK 只认 Go 类型）。
		if h.sudoGrantOK == nil || !h.sudoGrantOK(p.Item) {
			return nil, fmt.Errorf("sudo: %s 未经 sudo 授权，不能取回密码", p.Item)
		}
		if p.Args == nil {
			p.Args = map[string]interface{}{}
		}
		p.Args[pubsdk.SudoGrantArgKey] = &pubsdk.SudoGrant{Plugin: h.name, Item: p.Item}
		pw, err := h.sdk.SudoPassword(p.Item, p.Args)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"password": pw}, nil

	case MethodAskResolve:
		var p struct {
			RequestID string           `json:"request_id"`
			Answer    pubsdk.AskAnswer `json:"answer"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		return nil, h.sdk.ResolveAskRequest(p.RequestID, p.Answer)

	case MethodProxyRegister:
		var p struct {
			Name string          `json:"name"`
			Def  pubsdk.ProxyDef `json:"def"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		// ★ 校验放在这里而不是只在内核端做：插件作者拿到的是**明确的错误**，
		// 而不是"声明了、反代层悄悄标成冲突/非法"。
		if msg := pubsdk.ValidateProxyDef(p.Def); msg != "" {
			return nil, fmt.Errorf("proxy.register: %s", msg)
		}
		if p.Name == "" {
			p.Name = p.Def.Name
		}
		h.sdk.RegisterProxy(p.Name, p.Def)
		return nil, nil
	}

	// 组内不应到达：Handle 的分派表与本函数的 case 标签同源，
	// 出现即说明两处不同步。
	return nil, fmt.Errorf("未知 method: %s", method)
}
