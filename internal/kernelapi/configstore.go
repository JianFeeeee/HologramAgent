package kernelapi

import "time"

// configstore.go —— **配置管理器**的契约（基座注入，各 agent 经它读写配置）。
//
// ## 它解决什么
//
// 现在：基座注入配置管理器，**用到时才读**。配置是**内核持有的事实**，
// 不是 agent 的私有状态。
//
// ## 为什么是窄接口而不是 *config.ConfigRegistry
//
// `internal/config` import 了 `security`，而基座**不许** import security
// （§10 不变量）。所以只在这一层声明基座真正用到的那几个方法。

// ConfigStore 是配置管理器给基座/agent 的只读 + 可写面。
type ConfigStore interface {
	GetString(key, def string) string
	GetInt(key string, def int) int
	GetBool(key string, def bool) bool
	GetDuration(key string, def time.Duration) time.Duration
	// Set 写入配置（agent 通过它改自己的运行参数，如 offload 开关）。
	Set(key string, value interface{}) error
}
