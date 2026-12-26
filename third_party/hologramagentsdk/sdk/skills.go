package sdk

// skills.go —— skill 服务契约（公开 SDK 的一部分）。
//
// 外部插件与内置插件共用同一份接口：
//   - 内置插件（internal/sdk）经类型别名复用本文件，并注入内核适配器；
//   - 外部 Go 插件（proc 桥）可经 base.SetSkillsAPI 拿到同一接口
//     （若桥未注入则 Skills() 为 nil，插件应判空响亮失败）。
//
// 三类来源：
//   - kernel：内核内嵌（恒激活，不随插件卸载）
//   - plugin：随插件注册/卸载（owner = 插件名，SDK 自动绑定）
//   - global：<data>/skills/ 下的用户全局条目（可用池，按实例授权选择）
//
// 写动作（Reload/Unload/SetEnabled/Create/Install/Export）由内核判写权限；
// 文件写入全部在内核 skill 模块，插件不直接写 skills 目录。

// SkillKind 是 skill 的来源类别。
type SkillKind string

const (
	// SkillKindKernel 是内核内嵌 skill（系统提示词引用，恒激活）。
	SkillKindKernel SkillKind = "kernel"
	// SkillKindPlugin 是插件自带 skill（随插件加载/卸载）。
	SkillKindPlugin SkillKind = "plugin"
	// SkillKindGlobal 是用户/全局 skill（<data>/skills/ 下无归属条目）。
	SkillKindGlobal SkillKind = "global"
)

// SkillToolInfo 是 SKILL.md 里声明的操作步骤摘要（渲染给模型看）。
type SkillToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// SkillInfo 是 skill 的元信息（不含正文）。
type SkillInfo struct {
	Name        string    `json:"name"`
	Version     string    `json:"version,omitempty"`
	Description string    `json:"description,omitempty"`
	Author      string    `json:"author,omitempty"`
	Kind        SkillKind `json:"kind"`
	Owner       string    `json:"owner,omitempty"`
	Path        string    `json:"path,omitempty"`
	Enabled     bool      `json:"enabled"`
}

// SkillDoc 是 skill 的完整文档（元信息 + 正文 + 操作步骤）。
type SkillDoc struct {
	SkillInfo
	Raw   string          `json:"raw"`
	Tools []SkillToolInfo `json:"tools,omitempty"`
}

// SkillDecl 是一条 skill 声明（插件注册用）。
// Content 与 Path 二选一：内嵌正文给 Content，磁盘目录/文件给 Path。
type SkillDecl struct {
	Name    string
	Content string
	Path    string
}

// SkillCreateReq 是创建 skill 的请求（文件写入由内核执行）。
type SkillCreateReq struct {
	Name        string
	Description string
	Content     string
	Scripts     bool
}

// SkillCreateResult 是创建结果。
type SkillCreateResult struct {
	Template bool
	Path     string
	Info     SkillInfo
}

// SkillInstallResult 是安装结果。
type SkillInstallResult struct {
	Info        SkillInfo
	Files       int
	Overwritten bool
}

// SkillExportResult 是导出结果。
type SkillExportResult struct {
	Files int
	Path  string
}

// SkillAPI 是插件侧的 skill 服务面（注册 + 按调用方身份使用）。
type SkillAPI interface {
	// Register 注册当前插件自带的 skill（正文内嵌；owner 由内核自动绑定插件名）。
	Register(name, content string) error
	// RegisterPath 注册当前插件自带的 skill（磁盘目录/文件）。
	RegisterPath(name, path string) error
	// Unregister 撤销当前插件注册的一条 skill。
	Unregister(name string) error

	// List 返回某调用实例可见的 skill（元信息，含禁用条目供列表展示状态）。
	List(callerAgent string) []SkillInfo
	// Get 取某调用实例可见的一条 skill 文档。
	Get(callerAgent, name string) (SkillDoc, bool)
	// Reload 重新从全局 skills 目录读取/登记一条 skill（需写权限）。
	Reload(callerAgent, name string) (SkillInfo, error)
	// Unload 卸载一条 global skill（需写权限；deleteFiles 同时删磁盘）。
	Unload(callerAgent, name string, deleteFiles bool) (SkillInfo, error)
	// SetEnabled 启停一条 skill（需写权限；持久化）。
	SetEnabled(callerAgent, name string, enabled bool) error
	// Create 创建 skill 骨架/正文（需写权限；文件写入由内核执行）。
	Create(callerAgent string, req SkillCreateReq) (SkillCreateResult, error)
	// Install 安装 .skm 包或 local:<dir>（需写权限；文件写入由内核执行）。
	Install(callerAgent, source string, overwrite bool) (SkillInstallResult, error)
	// Export 把一条 skill 导出为 .skm（需写权限；文件写入由内核执行）。
	Export(callerAgent, name, outPath string) (SkillExportResult, error)
	// SkillsDir 返回全局 skills 目录。
	SkillsDir() string
}
