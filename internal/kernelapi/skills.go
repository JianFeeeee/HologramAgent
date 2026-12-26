package kernelapi

// skills.go —— 内核模块间的 skill 接口（设施 FacSkills）。
//
// ★ SDK 契约在公开 SDK（third_party/hologramagentsdk/sdk/skills.go）：
//   这里只做**类型别名**（与 ToolDef/PromptSection 同形），因此
//   kernelapi、internal/sdk、公开 SDK 三方用的是同一批类型，不是平行抽象。
//   本文件剩下的只有内核侧设施接口（SkillRegistry / SkillHost / ...）。

import (
	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// FacSkills 定义在 kernelapi.go 的设施常量区（CI 门禁对账要求声明点集中在那里）；
// 这里仅做 usage 说明：skill 真实事实模块的设施名（kernelmod/skill 提供）。

// 公开 SDK 类型别名（单一事实源在 third_party/hologramagentsdk/sdk/skills.go）。
type (
	SkillKind          = pubsdk.SkillKind
	SkillToolInfo      = pubsdk.SkillToolInfo
	SkillInfo          = pubsdk.SkillInfo
	SkillDoc           = pubsdk.SkillDoc
	SkillDecl          = pubsdk.SkillDecl
	SkillCreateReq     = pubsdk.SkillCreateReq
	SkillCreateResult  = pubsdk.SkillCreateResult
	SkillInstallResult = pubsdk.SkillInstallResult
	SkillExportResult  = pubsdk.SkillExportResult
	SkillAPI           = pubsdk.SkillAPI
)

const (
	SkillKindKernel = pubsdk.SkillKindKernel
	SkillKindPlugin = pubsdk.SkillKindPlugin
	SkillKindGlobal = pubsdk.SkillKindGlobal
)

// SkillIndexHeader 是技能索引段的固定头（每实例视图 / 独立兜底共用同一份文案）。
const SkillIndexHeader = "[Skills] Usage manuals for plugins. Before calling a plugin's tool " +
	"(or when it fails), read the same-named skill with skill_info(\"skill-name\") " +
	"and follow it. Never guess from the name."

// SkillRegistry 是 skill **真实事实模块**的面（FacSkills 提供）。
// 它不判权限 —— 调用方（kernelmod 插件生命周期 / device 的 SkillHost）先过门禁。
type SkillRegistry interface {
	// RegisterPluginSkill 登记某插件自带的 skill（owner 由内核/SDK 填，插件不能冒名）。
	RegisterPluginSkill(owner string, decl SkillDecl) error
	// RemoveOwner 摘除某插件登记的全部 skill（插件卸载/停用/崩溃清理点调）。
	RemoveOwner(owner string)
	// UnregisterPluginSkill 摘除某插件的一条 skill（插件主动撤销）。
	UnregisterPluginSkill(owner, name string) error
	// ScanGlobal 重扫 <data>/skills/ 全局可用池（内核内置条目按 kernel 类登记）。
	ScanGlobal() (int, error)
	// ReloadGlobal 重新读取/登记一条全局 skill（热加载 / 新建 / 安装后生效）。
	ReloadGlobal(name string) (SkillInfo, error)
	// Unregister 卸载一条 global skill；deleteFiles 时同步删磁盘（kernel/plugin 类拒绝）。
	Unregister(name string, deleteFiles bool) (SkillInfo, error)
	// SetEnabled 启停一条 skill（持久化 disabled 名单）。
	SetEnabled(name string, enabled bool) error
	// ListAll 返回全部事实条目（元信息，按名字排序；不按实例裁剪）。
	ListAll() []SkillInfo
	// Get 取一条完整文档（不按实例裁剪）。
	Get(name string) (SkillDoc, bool)
	// SkillsDir 返回全局 skills 目录（<data>/skills）。
	SkillsDir() string
	// Create 创建 skill 骨架/正文并落盘登记（文件写入归内核）。
	Create(req SkillCreateReq) (SkillCreateResult, error)
	// Install 安装 .skm 包或 local:<dir> 到 skills 目录并登记（文件写入归内核）。
	Install(source string, overwrite bool) (SkillInstallResult, error)
	// Export 把一条 skill 打包为 .skm（文件写入归内核）。
	Export(name, outPath string) (SkillExportResult, error)
}

// SkillHost 是**某实例视角**的 skill 面：读按可见性裁剪，写过身份门禁。
// device 侧派生（SkillViewFor(agentID)）。
type SkillHost interface {
	// List 返回本实例可见的 skill 元信息（含禁用条目，供列表展示状态）。
	List() []SkillInfo
	// Get 取本实例可见的一条 skill 完整文档。
	Get(name string) (SkillDoc, bool)
	// IndexText 返回本实例技能索引段正文（只含启用且可见的条目）。
	IndexText() string
	// Reload 热加载/登记一条 skill（需写权限）。
	Reload(name string) (SkillInfo, error)
	// Unload 卸载一条 global skill（需写权限；kernel/plugin 类拒绝）。
	Unload(name string, deleteFiles bool) (SkillInfo, error)
	// SetEnabled 启停一条 skill（需写权限）。
	SetEnabled(name string, enabled bool) error
	// Create 创建一条 skill（需写权限；文件写入由内核执行）。
	Create(req SkillCreateReq) (SkillCreateResult, error)
	// Install 安装 skill 包/目录（需写权限；文件写入由内核执行）。
	Install(source string, overwrite bool) (SkillInstallResult, error)
	// Export 导出 skill 包（需写权限；文件写入由内核执行）。
	Export(name, outPath string) (SkillExportResult, error)
	// SkillsDir 返回全局 skills 目录。
	SkillsDir() string
}

// SkillViewDeriver 是"按 agentID 派生虚拟 skill 视图"的窄契约（device 实现）。
type SkillViewDeriver interface {
	SkillViewFor(agentID string) SkillHost
}

// SkillGrantWriter 是"把实例 skill 三档授权交给 device"的窄契约（装配期收口用）。
type SkillGrantWriter interface {
	DeclareSkillGrant(agentID string, allow, add, deny []string)
}
