package sdk

import (
	"context"
	"fmt"
)

// update.go —— 插件自更新机制的公开 SDK 契约。
//
// 插件通过 RegisterUpdate 注册自己的更新实现，内核（pluginmgr）只负责调用、
// 记录授权与转发结果；更新动作本身在插件自己的进程里完成。
//
// 三个方法的授权语义不同，实现方必须遵守：
//
//	CheckUpdate   只读，可任意调用，不得有任何副作用（不落盘、不联网写、不重启）。
//	UpdateDryRun  只产出计划，不得执行任何变更。计划是审批界面的展示材料。
//	Update        唯一允许变更的方法；必须在获得 sudo 授权后才执行。
//
// 内置插件不参与本机制：它们编译进 homed 二进制、没有独立 plugin.bin，
// 只能随内核 OTA 升级（见 UpdateSourceBuiltin）。

// UpdateSource 声明插件的更新来源。
//
// 该声明解决「内核只认 GitHub 仓库 + hmapdev 编译」导致的一刀切问题：
// 不符合该形态的插件过去一律被归入 builtIn 桶而失去更新能力。
type UpdateSource string

const (
	// UpdateSourceRepo 从 repository 字段声明的 Git 仓库拉源码、hmapdev 现场编译。
	UpdateSourceRepo UpdateSource = "repo"
	// UpdateSourceLocal 源码在本机开发目录（如 plugindev），本地编译，无需上游仓库。
	UpdateSourceLocal UpdateSource = "local"
	// UpdateSourceBinary 从服务端拉取预编译二进制。
	// 执行的是未经审查的外部替换代码，必须经 sudo 授权。
	UpdateSourceBinary UpdateSource = "binary"
	// UpdateSourceBuiltin 内置插件，随内核 OTA 升级。本机制不处理。
	UpdateSourceBuiltin UpdateSource = "builtin"
	// UpdateSourceNone 无上游来源，永久手工更新。
	UpdateSourceNone UpdateSource = "none"
)

// SudoItemUpdateDryRun 是 UpdateDryRun 的 sudo 触发项名。
const SudoItemUpdateDryRun = "update_dryrun"

// SudoItemUpdateApply 是 Update 的 sudo 触发项名。
//
// 与 dryrun 是两个独立 item：用户可以批准预览而不批准执行。
const SudoItemUpdateApply = "update_apply"

// UpdateInfo 是 CheckUpdate 的返回值。
type UpdateInfo struct {
	// CurrentVersion 是插件当前版本。
	CurrentVersion string `json:"current_version"`
	// LatestVersion 是可获得的最新版本；无更新时与 CurrentVersion 相同。
	LatestVersion string `json:"latest_version"`
	// HasUpdate 表示是否存在可用的更新。
	HasUpdate bool `json:"has_update"`
	// Source 是更新来源。
	Source UpdateSource `json:"source,omitempty"`
	// ReleaseNotes 是更新说明，可为空。
	ReleaseNotes string `json:"release_notes,omitempty"`
	// Err 是检查失败的原因（如私有仓库无凭证、网络不可达）。
	// 检查失败不等于「无更新」，调用方必须区分二者。
	Err string `json:"err,omitempty"`
}

// UpdatePlan 是 UpdateDryRun 的返回值，描述「如果执行更新会发生什么」。
//
// 该结构是审批界面的展示材料：pluginmgr 会把它填进 SudoRequest.Arguments。
// 实现方应当尽量填全，尤其是 FetchURL / SHA256 / TargetPath 这三项——
// 它们决定了用户能否判断「要替换的是什么东西」。
type UpdatePlan struct {
	// Source 是更新来源。
	Source UpdateSource `json:"source"`
	// From 是当前版本。
	From string `json:"from"`
	// To 是目标版本。
	To string `json:"to"`
	// FetchURL 是将要拉取资源的地址（repo / binary 来源）。
	FetchURL string `json:"fetch_url,omitempty"`
	// SHA256 是拉取产物的校验和；binary 来源强烈建议填写。
	SHA256 string `json:"sha256,omitempty"`
	// TargetPath 是将被替换的部署产物路径。
	TargetPath string `json:"target_path,omitempty"`
	// SizeBytes 是拉取产物的大小。
	SizeBytes int64 `json:"size_bytes,omitempty"`
	// ConfigMigration 描述配置迁移的影响；无迁移时留空。
	ConfigMigration string `json:"config_migration,omitempty"`
	// ABIRequired 是新产物要求的最低 SDK ABI 版本；不兼容时填此项供审批判断。
	ABIRequired string `json:"abi_required,omitempty"`
	// Warnings 是需要提示用户的风险点。
	Warnings []string `json:"warnings,omitempty"`
	// PlanHash 是本计划的摘要，由内核计算并校验，防止 dryrun 与 update 之间被篡改。
	PlanHash string `json:"plan_hash,omitempty"`
}

// UpdateGrant 是内核在授权通过后交给插件的执行凭据。
type UpdateGrant struct {
	// PlanHash 是已获批准的 UpdatePlan 摘要。
	// 插件必须校验它与自己 dryrun 时产出的一致，不一致则拒绝执行。
	PlanHash string `json:"plan_hash"`
	// SudoGrant 是内核注入的已授权旁路值（对应 SudoGrantArgKey）。
	SudoGrant string `json:"sudo_grant,omitempty"`
}

// UpdateResult 是 Update 的返回值。
type UpdateResult struct {
	// Applied 表示是否已成功应用更新。
	Applied bool `json:"applied"`
	// From 是更新前的版本。
	From string `json:"from,omitempty"`
	// To 是更新后的版本。
	To string `json:"to,omitempty"`
	// RollbackPath 是回滚所需产物的路径；更新失败时插件应保证可回滚。
	RollbackPath string `json:"rollback_path,omitempty"`
	// Logs 是更新过程的日志摘要。
	Logs string `json:"logs,omitempty"`
	// Err 是失败原因。
	Err string `json:"err,omitempty"`
}

// UpdateProvider 是插件实现的更新接口。
//
// 插件通过 RegisterUpdate 注册实现；未注册的插件由 pluginmgr 回落到
// 内核原有的更新路径（repository + hmapdev），行为不变。
type UpdateProvider interface {
	// CheckUpdate 检查是否存在更新。只读，不得有副作用。
	CheckUpdate(ctx context.Context) (UpdateInfo, error)
	// UpdateDryRun 产出更新计划。只预览，不得执行任何变更。
	UpdateDryRun(ctx context.Context) (UpdatePlan, error)
	// Update 执行更新。必须在获得 sudo 授权、且 PlanHash 校验一致后才执行。
	Update(ctx context.Context, grant UpdateGrant) (UpdateResult, error)
}

// UpdateHandler 是单个 update 操作的回调签名。
//
// 外部插件跨进程运行时，Go 接口无法过 ABI，因此按操作拆成三个
// 「request → response」回调（与 ConfigWarningHandler / ToolHandler 同构）。
// 内置插件进程内可直接用 UpdateProvider。
type UpdateHandler func(ctx context.Context, req []byte) ([]byte, error)

// UpdateOp 是 update 的三个操作名（内核反向调用时的 method 后缀）。
const (
	UpdateOpCheck  = "check"
	UpdateOpDryRun = "dryrun"
	UpdateOpApply  = "apply"
)

// UpdateRegistrar 是内核注入给插件的更新注册入口。
type UpdateRegistrar interface {
	// RegisterUpdate 注册插件的更新实现。
	RegisterUpdate(provider UpdateProvider)
}

// UpdateHandlerRegistrar 是按操作注册回调的注册入口。
//
// 外部插件（子进程）走这条：Go 接口过不了 ABI，拆成三个 request→response
// 回调，内核经 proc 桥反向调用（与 tool.invoke / settings.warn 同构）。
type UpdateHandlerRegistrar interface {
	// RegisterUpdateHandler 注册单个操作的回调；handler 为 nil 表示注销。
	RegisterUpdateHandler(op string, handler UpdateHandler) error
}

// UpdateRegistrarFunc adapts a function to UpdateRegistrar.
type UpdateRegistrarFunc func(UpdateProvider)

// RegisterUpdate implements UpdateRegistrar.
func (f UpdateRegistrarFunc) RegisterUpdate(p UpdateProvider) { f(p) }

// RegisterUpdate registers the plugin's update implementation.
//
// 在插件入口（New(...) 之后）调用一次。多次调用以最后一次为准。
//
// 注册后 pluginmgr 的 plugin_update 会优先调用插件的实现；
// 未注册时回落到内核原有路径（repository + hmapdev 现场编译）。
func (s *PluginSDK) RegisterUpdate(provider UpdateProvider) {
	if s == nil {
		panic("sdk: RegisterUpdate on nil *PluginSDK")
	}
	if provider == nil {
		panic("sdk: RegisterUpdate with nil UpdateProvider")
	}
	s.registerUpdate(provider)
}

// ValidateSource 校验 UpdatePlan 声明的来源是否合法。
func (p UpdatePlan) ValidateSource() error {
	switch p.Source {
	case UpdateSourceRepo, UpdateSourceLocal, UpdateSourceBinary,
		UpdateSourceBuiltin, UpdateSourceNone:
		return nil
	case "":
		return fmt.Errorf("sdk: UpdatePlan.Source is empty")
	default:
		return fmt.Errorf("sdk: unknown UpdatePlan.Source %q", p.Source)
	}
}

// RequiresSudo 表示该计划是否需要 sudo 授权。
//
// binary 来源执行的是未经审查的外部替换代码，必须经用户授权；
// 其余来源由 pluginmgr 按统一策略决定。
func (p UpdatePlan) RequiresSudo() bool {
	return p.Source == UpdateSourceBinary
}
