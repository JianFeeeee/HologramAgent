package sdk

// skills_impl.go —— 插件侧的 skill 接口（内核 skill 模块的 SDK 门面）。
//
// 分层：
//   - 注册面（Register/RegisterPath/Unregister）直连 FacSkills（owner 自动绑定当前插件名，
//     插件不能冒名注册别人的 skill）；
//   - 使用面（List/Get/Create/...）按调用方身份走内核虚拟视图（device 的 SkillView），
//     可见性与写门禁在 device（与工具/插件授权同一张表），不由插件自己判；
//   - 文件写入在内核 skill 模块（create/install/export/unload 删除），本文件只转发。

import (
	"fmt"
	"sort"
	"strings"

	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// SkillAPI 等类型是公开 SDK 契约的**别名**（单一事实源在
// third_party/hologramagentsdk/sdk/skills.go）：内置插件与外部插件用同一套
// 类型与接口，不另起一套内部契约（与 ToolDef/PromptSection/SecretsAPI 同形）。
type (
	SkillAPI           = pubsdk.SkillAPI
	SkillKind          = pubsdk.SkillKind
	SkillToolInfo      = pubsdk.SkillToolInfo
	SkillInfo          = pubsdk.SkillInfo
	SkillDoc           = pubsdk.SkillDoc
	SkillDecl          = pubsdk.SkillDecl
	SkillCreateReq     = pubsdk.SkillCreateReq
	SkillCreateResult  = pubsdk.SkillCreateResult
	SkillInstallResult = pubsdk.SkillInstallResult
	SkillExportResult  = pubsdk.SkillExportResult
)

const (
	SkillKindKernel = pubsdk.SkillKindKernel
	SkillKindPlugin = pubsdk.SkillKindPlugin
	SkillKindGlobal = pubsdk.SkillKindGlobal
)

type skillAPI struct {
	owner   string
	reg     kernelapi.SkillRegistry
	viewFor func(agentID string) kernelapi.SkillHost
}

var _ SkillAPI = (*skillAPI)(nil)

func newSkillAPI(owner string, reg kernelapi.SkillRegistry, viewFor func(agentID string) kernelapi.SkillHost) SkillAPI {
	if reg == nil && viewFor == nil {
		return nil
	}
	return &skillAPI{owner: owner, reg: reg, viewFor: viewFor}
}

func (a *skillAPI) Register(name, content string) error {
	if a.reg == nil {
		return fmt.Errorf("skill service is not available")
	}
	return a.reg.RegisterPluginSkill(a.owner, kernelapi.SkillDecl{Name: name, Content: content})
}

func (a *skillAPI) RegisterPath(name, path string) error {
	if a.reg == nil {
		return fmt.Errorf("skill service is not available")
	}
	return a.reg.RegisterPluginSkill(a.owner, kernelapi.SkillDecl{Name: name, Path: path})
}

func (a *skillAPI) Unregister(name string) error {
	if a.reg == nil {
		return fmt.Errorf("skill service is not available")
	}
	return a.reg.UnregisterPluginSkill(a.owner, name)
}

func (a *skillAPI) view(callerAgent string) kernelapi.SkillHost {
	if a.viewFor != nil {
		if v := a.viewFor(callerAgent); v != nil {
			return v
		}
	}
	if a.reg != nil {
		return &directSkillView{reg: a.reg}
	}
	return nil
}

func (a *skillAPI) List(callerAgent string) []kernelapi.SkillInfo {
	v := a.view(callerAgent)
	if v == nil {
		return nil
	}
	return v.List()
}

func (a *skillAPI) Get(callerAgent, name string) (kernelapi.SkillDoc, bool) {
	v := a.view(callerAgent)
	if v == nil {
		return kernelapi.SkillDoc{}, false
	}
	return v.Get(name)
}

func (a *skillAPI) Reload(callerAgent, name string) (kernelapi.SkillInfo, error) {
	v := a.view(callerAgent)
	if v == nil {
		return kernelapi.SkillInfo{}, fmt.Errorf("skill service is not available")
	}
	return v.Reload(name)
}

func (a *skillAPI) Unload(callerAgent, name string, deleteFiles bool) (kernelapi.SkillInfo, error) {
	v := a.view(callerAgent)
	if v == nil {
		return kernelapi.SkillInfo{}, fmt.Errorf("skill service is not available")
	}
	return v.Unload(name, deleteFiles)
}

func (a *skillAPI) SetEnabled(callerAgent, name string, enabled bool) error {
	v := a.view(callerAgent)
	if v == nil {
		return fmt.Errorf("skill service is not available")
	}
	return v.SetEnabled(name, enabled)
}

func (a *skillAPI) Create(callerAgent string, req kernelapi.SkillCreateReq) (kernelapi.SkillCreateResult, error) {
	v := a.view(callerAgent)
	if v == nil {
		return kernelapi.SkillCreateResult{}, fmt.Errorf("skill service is not available")
	}
	return v.Create(req)
}

func (a *skillAPI) Install(callerAgent, source string, overwrite bool) (kernelapi.SkillInstallResult, error) {
	v := a.view(callerAgent)
	if v == nil {
		return kernelapi.SkillInstallResult{}, fmt.Errorf("skill service is not available")
	}
	return v.Install(source, overwrite)
}

func (a *skillAPI) Export(callerAgent, name, outPath string) (kernelapi.SkillExportResult, error) {
	v := a.view(callerAgent)
	if v == nil {
		return kernelapi.SkillExportResult{}, fmt.Errorf("skill service is not available")
	}
	return v.Export(name, outPath)
}

func (a *skillAPI) SkillsDir() string {
	if a.reg == nil {
		return ""
	}
	return a.reg.SkillsDir()
}

// directSkillView 是独立/未装配内核时的兜底视图（不裁剪可见性、不设写门禁）。
// 只在 device 视图派生不可用时走到（单测 / 独立工具），生产路径始终有面。
type directSkillView struct {
	reg kernelapi.SkillRegistry
}

var _ kernelapi.SkillHost = (*directSkillView)(nil)

func (d *directSkillView) List() []kernelapi.SkillInfo { return d.reg.ListAll() }

func (d *directSkillView) Get(name string) (kernelapi.SkillDoc, bool) { return d.reg.Get(name) }

func (d *directSkillView) IndexText() string {
	return buildSkillIndexText(d.reg.ListAll())
}

func (d *directSkillView) Reload(name string) (kernelapi.SkillInfo, error) {
	return d.reg.ReloadGlobal(name)
}

func (d *directSkillView) Unload(name string, deleteFiles bool) (kernelapi.SkillInfo, error) {
	return d.reg.Unregister(name, deleteFiles)
}

func (d *directSkillView) SetEnabled(name string, enabled bool) error {
	return d.reg.SetEnabled(name, enabled)
}

func (d *directSkillView) Create(req kernelapi.SkillCreateReq) (kernelapi.SkillCreateResult, error) {
	return d.reg.Create(req)
}

func (d *directSkillView) Install(source string, overwrite bool) (kernelapi.SkillInstallResult, error) {
	return d.reg.Install(source, overwrite)
}

func (d *directSkillView) Export(name, outPath string) (kernelapi.SkillExportResult, error) {
	return d.reg.Export(name, outPath)
}

func (d *directSkillView) SkillsDir() string { return d.reg.SkillsDir() }

// buildSkillIndexText 生成技能索引段正文（设备视图与独立兜底共用语义）。
func buildSkillIndexText(infos []kernelapi.SkillInfo) string {
	names := make([]string, 0, len(infos))
	byName := make(map[string]kernelapi.SkillInfo, len(infos))
	for _, it := range infos {
		if !it.Enabled {
			continue
		}
		names = append(names, it.Name)
		byName[it.Name] = it
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString(kernelapi.SkillIndexHeader)
	b.WriteString("\n\n")
	for _, n := range names {
		it := byName[n]
		desc := it.Description
		if desc == "" || desc == "---" {
			desc = "(no description)"
		}
		if len([]rune(desc)) > 200 {
			desc = string([]rune(desc)[:200]) + "..."
		}
		fmt.Fprintf(&b, "%s v%s - %s\n", it.Name, it.Version, desc)
	}
	return strings.TrimRight(b.String(), "\n")
}
