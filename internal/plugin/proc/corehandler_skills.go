package proc

// corehandler_skills.go —— skill 服务（FacSkills）的 proc 桥实现。
//
// 权限：所有 skill.* method 归 CapSkills（外部插件需在 plugin.json 的
// capabilities 里声明 "skills"；未声明 capabilities 的存量插件不受限）。
//
// 身份：
//   - 注册面（register/registerPath/unregister）：owner 由内核侧
//     internal/sdk 绑定的插件名决定，插件不能冒名；
//   - 调用面（list/get/reload/unload/setEnabled/create/install/export）：
//     callerAgent 必须来自**当前正在本插件上进行的工具调用**（由 proc.Plugin
//     维护 activeCallers 集合并通过 skillCallerOK 校验）—— 防止子进程伪造
//     "main" 身份读写全局 skill。
//   - skills dir 是只读路径查询，不需要调用方身份。

import (
	"encoding/json"
	"fmt"
	"strings"

	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// requireSkillCaller 校验 callerAgent 确实是对本插件发起工具调用的实例。
func (h *coreHandler) requireSkillCaller(caller string) error {
	caller = strings.TrimSpace(caller)
	if caller == "" {
		return fmt.Errorf("skill 操作缺少调用方身份（caller agent）")
	}
	if h.skillCallerOK == nil || !h.skillCallerOK(caller) {
		return fmt.Errorf("skill 操作的调用方 %q 不在本插件的活动工具调用中"+
			"（外部插件只能在处理工具调用时、以该调用方身份访问 skill）", caller)
	}
	return nil
}

func (h *coreHandler) handleSkill(method string, params json.RawMessage) (interface{}, error) {
	sk := h.sdk.Skills()
	if sk == nil {
		return nil, errUnavailable("skills")
	}
	switch method {
	case MethodSkillRegister:
		var p struct {
			Name    string `json:"name"`
			Content string `json:"content"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		return nil, sk.Register(p.Name, p.Content)

	case MethodSkillRegisterPath:
		var p struct {
			Name string `json:"name"`
			Path string `json:"path"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		return nil, sk.RegisterPath(p.Name, p.Path)

	case MethodSkillUnregister:
		var p struct {
			Name string `json:"name"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		return nil, sk.Unregister(p.Name)

	case MethodSkillList:
		var p struct {
			Caller string `json:"caller"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		if err := h.requireSkillCaller(p.Caller); err != nil {
			return nil, err
		}
		items := sk.List(p.Caller)
		if items == nil {
			items = []pubsdk.SkillInfo{}
		}
		return map[string]interface{}{"skills": items}, nil

	case MethodSkillGet:
		var p struct {
			Caller string `json:"caller"`
			Name   string `json:"name"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		if err := h.requireSkillCaller(p.Caller); err != nil {
			return nil, err
		}
		doc, ok := sk.Get(p.Caller, p.Name)
		return map[string]interface{}{"found": ok, "doc": doc}, nil

	case MethodSkillReload:
		var p struct {
			Caller string `json:"caller"`
			Name   string `json:"name"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		if err := h.requireSkillCaller(p.Caller); err != nil {
			return nil, err
		}
		info, err := sk.Reload(p.Caller, p.Name)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"info": info}, nil

	case MethodSkillUnload:
		var p struct {
			Caller      string `json:"caller"`
			Name        string `json:"name"`
			DeleteFiles bool   `json:"delete_files"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		if err := h.requireSkillCaller(p.Caller); err != nil {
			return nil, err
		}
		info, err := sk.Unload(p.Caller, p.Name, p.DeleteFiles)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"info": info}, nil

	case MethodSkillSetEnabled:
		var p struct {
			Caller  string `json:"caller"`
			Name    string `json:"name"`
			Enabled bool   `json:"enabled"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		if err := h.requireSkillCaller(p.Caller); err != nil {
			return nil, err
		}
		return nil, sk.SetEnabled(p.Caller, p.Name, p.Enabled)

	case MethodSkillCreate:
		var p struct {
			Caller string                `json:"caller"`
			Req    pubsdk.SkillCreateReq `json:"req"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		if err := h.requireSkillCaller(p.Caller); err != nil {
			return nil, err
		}
		res, err := sk.Create(p.Caller, p.Req)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"result": res}, nil

	case MethodSkillInstall:
		var p struct {
			Caller    string `json:"caller"`
			Source    string `json:"source"`
			Overwrite bool   `json:"overwrite"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		if err := h.requireSkillCaller(p.Caller); err != nil {
			return nil, err
		}
		res, err := sk.Install(p.Caller, p.Source, p.Overwrite)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"result": res}, nil

	case MethodSkillExport:
		var p struct {
			Caller string `json:"caller"`
			Name   string `json:"name"`
			Output string `json:"output"`
		}
		if err := unmarshal(params, &p); err != nil {
			return nil, err
		}
		if err := h.requireSkillCaller(p.Caller); err != nil {
			return nil, err
		}
		res, err := sk.Export(p.Caller, p.Name, p.Output)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"result": res}, nil

	case MethodSkillDir:
		return map[string]interface{}{"dir": sk.SkillsDir()}, nil
	}
	return nil, fmt.Errorf("未知 skill method: %s", method)
}
