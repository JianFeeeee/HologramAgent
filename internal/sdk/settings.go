package sdk

import (
	internalConfig "github.com/JianFeeeee/HologramAgent/internal/config"
	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// SettingsAPI 是内置插件使用的全量配置接口。
type SettingsAPI interface {
	pubsdk.SettingsAPI
	// DefsCore 返回核心配置表中匹配前缀的配置定义。
	DefsCore(prefix string) []*ConfigDef
	// DefsPlugin 返回另一个插件的配置定义。
	DefsPlugin(plugin, prefix string) []*ConfigDef
	// Remove 删除本插件配置中的单个键（插件删除时清理自身配置用）。
	Remove(key string) error
	// RemoveCore 删除核心配置表中的单个键。
	RemoveCore(key string) error
	// RemovePlugin 删除另一个插件配置表中的单个键。
	RemovePlugin(plugin, key string) error
	// IsSecret 报告某个（全局或 "plugin.<name>." 前缀的）键是否敏感。
	// 用途：需要在**展示**环节屏蔽明文的地方（如 WebUI 设置面）。
	// 它与落盘加密共用同一套判定，避免“已加密但界面照旧显示”的漏洞。
	IsSecret(key string) bool
	// ConfigWarnings 评估匹配 prefix 的配置警告，只返回 WARN/ERROR。
	ConfigWarnings(prefix string) []ConfigWarningReport
	// EvaluateConfigWarning 以拟保存值评估单条配置警告（全限定键）。
	// 返回 nil 表示该键未注册警告 handler；handler 返回 OK 也会返回报告。
	EvaluateConfigWarning(key, value, previous string, changed bool) *ConfigWarningReport
}

type ConfigDef = pubsdk.ConfigDef
type ConfigWarningLevel = pubsdk.ConfigWarningLevel
type ConfigWarningRequest = pubsdk.ConfigWarningRequest
type ConfigWarning = pubsdk.ConfigWarning
type ConfigWarningHandler = pubsdk.ConfigWarningHandler
type ConfigWarningReport = internalConfig.ConfigWarningReport

const (
	ConfigWarningOK    = pubsdk.ConfigWarningOK
	ConfigWarningWarn  = pubsdk.ConfigWarningWarn
	ConfigWarningError = pubsdk.ConfigWarningError
)
