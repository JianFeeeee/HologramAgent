package sdk

import (
	"sync"

	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// update.go —— 插件自更新能力的**发布/订阅点**。
//
// ## 为什么在 SDK 里
//
// update 的消费方是 pluginmgr（内置插件），实现方是各个插件。
// 与 knowledge_provider.go 同构：插件在 Start 时发布、Stop 时撤回，
// 消费者按名取，内核不持有句柄。
//
// ## 契约类型为什么转发公开 SDK
//
// 实现自更新的主要是**外部插件**（它们才有独立 plugin.bin 可替换；内置插件
// 编译进 homed、只能随内核 OTA）。所以契约定义在公开 SDK，内部只做别名 ——
// 与 SudoRequireDef / ToolDef / ContentBlock 同一处理：两套 SDK 各写一份
// 契约必然漂移，而漏认第三种类型的后果是媒体被静默丢弃（见 plugin.go 注释）。
//
// ## 契约
//
//   - 一个插件一个实现。重复发布 = 装配错误，响亮报错。
//   - 未发布/未实现时 pluginmgr 回落到内核原有路径（repository + hmapdev 现场编译），
//     而不是把它当成"无更新可用"。
//   - 三个方法的授权语义不同，实现方必须遵守：
//     CheckUpdate 只读无副作用；UpdateDryRun 只产出计划不执行变更；
//     Update 是唯一允许变更的方法，必须在拿到 sudo 授权后才执行。

// UpdateSource 声明插件的更新来源。
type UpdateSource = pubsdk.UpdateSource

// 更新来源取值。
const (
	UpdateSourceRepo    = pubsdk.UpdateSourceRepo
	UpdateSourceLocal   = pubsdk.UpdateSourceLocal
	UpdateSourceBinary  = pubsdk.UpdateSourceBinary
	UpdateSourceBuiltin = pubsdk.UpdateSourceBuiltin
	UpdateSourceNone    = pubsdk.UpdateSourceNone
)

// update 相关的 sudo 触发项名。
//
// dryrun 与 apply 是两个独立 item：用户可以批准预览而不批准执行。
const (
	SudoItemUpdateDryRun = pubsdk.SudoItemUpdateDryRun
	SudoItemUpdateApply  = pubsdk.SudoItemUpdateApply
)

// UpdateInfo 是 CheckUpdate 的返回值。
type UpdateInfo = pubsdk.UpdateInfo

// UpdatePlan 是 UpdateDryRun 的返回值，同时是审批界面的展示材料。
type UpdatePlan = pubsdk.UpdatePlan

// UpdateGrant 是内核在授权通过后交给插件的执行凭据。
type UpdateGrant = pubsdk.UpdateGrant

// UpdateResult 是 Update 的返回值。
type UpdateResult = pubsdk.UpdateResult

// UpdateProvider 是插件实现的更新接口。
type UpdateProvider = pubsdk.UpdateProvider

// UpdateRegistrar 是内核注入给插件的更新注册入口。
type UpdateRegistrar = pubsdk.UpdateRegistrar

// UpdateRegistrarFunc 把函数适配成 UpdateRegistrar。
type UpdateRegistrarFunc = pubsdk.UpdateRegistrarFunc

// ★ 与 knowledge_provider.go 的差异：knowledge 只有一个实现者，用裸包级变量
// 即可；update 有多个实现者（按插件名索引），且发布/撤回发生在插件 Start/Stop、
// 读取发生在 pluginmgr 的 toolcall —— 并发读写 map 会直接 fatal
// （"concurrent map read and map write"），所以这里必须上锁。
var (
	updateMu        sync.RWMutex
	updateProviders = map[string]UpdateProvider{}
)

// RegisterUpdateProvider 发布插件的自更新实现（由插件在 Start 时调用）。
//
// 重复发布同一插件名 = 装配错误，直接 panic 暴露。
func RegisterUpdateProvider(name string, p UpdateProvider) {
	if name == "" {
		panic("sdk: RegisterUpdateProvider with empty plugin name")
	}
	if p == nil {
		panic("sdk: RegisterUpdateProvider with nil UpdateProvider for " + name)
	}
	updateMu.Lock()
	defer updateMu.Unlock()
	if _, dup := updateProviders[name]; dup {
		panic("sdk: duplicate RegisterUpdateProvider for " + name)
	}
	updateProviders[name] = p
}

// UpdateRegistrarFor 返回把注册调用落到本目录的 UpdateRegistrar。
//
// 内核装配外部插件时注入给 *pubsdk.PluginSDK —— 外部插件经 C ABI 调
// RegisterUpdate，落到这里的目录，pluginmgr 才能按名取到。
func UpdateRegistrarFor(name string) UpdateRegistrar {
	return UpdateRegistrarFunc(func(p UpdateProvider) {
		RegisterUpdateProvider(name, p)
	})
}
