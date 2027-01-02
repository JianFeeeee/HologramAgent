package sdk

import (
	"context"
	"fmt"
	"github.com/JianFeeeee/HologramAgent/internal/promptsec"
	"github.com/JianFeeeee/HologramAgent/internal/security"
	"log"
	"sync"

	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	"github.com/JianFeeeee/HologramAgent/internal/events"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// SDKVersion 是对外 SDK 版本号，与核心 meta.Version 保持一致。
var SDKVersion = pubsdk.SDKVersion

type Plugin interface {
	Name() string
	Start(sdk *PluginSDK) error
	Stop() error
}

// ── 子 agent 类型注册（内置插件专用）──
// ★ 全部转发到公开 SDK 的中立契约：内置插件只需要认识 `sdk.AgentTypeDef`
//
//	这一套**抽象接口**（回调 + 声明），不认识内核的 `*agent.Agent`。
//	组装在内核侧做（`kernelmod/agenttype`）。
type AgentTypeDef = pubsdk.AgentTypeDef
type AgentTypeAction = pubsdk.AgentTypeAction
type AgentTypeSpec = pubsdk.AgentTypeSpec
type AgentTypeAPI = pubsdk.AgentTypeAPI
type AgentTypeRegistrar = pubsdk.AgentTypeRegistrar
type AgentTypeUnregistrar = pubsdk.AgentTypeUnregistrar
type AgentRuntime = pubsdk.AgentRuntime
type AgentFrame = pubsdk.AgentFrame
type AgentLoopFunc = pubsdk.AgentLoopFunc
type AgentAdminFunc = pubsdk.AgentAdminFunc
type AgentHelpFunc = pubsdk.AgentHelpFunc
type AgentOutcome = pubsdk.AgentOutcome

const (
	SchedulerNone     = pubsdk.SchedulerNone
	SchedulerStandard = pubsdk.SchedulerStandard

	ContextNone      = pubsdk.ContextNone
	ContextWindow    = pubsdk.ContextWindow
	ContextRelevance = pubsdk.ContextRelevance

	MemoryNone  = pubsdk.MemoryNone
	MemoryLight = pubsdk.MemoryLight
	MemoryFull  = pubsdk.MemoryFull

	AgentOutcomeDone      = pubsdk.AgentOutcomeDone
	AgentOutcomeContinue  = pubsdk.AgentOutcomeContinue
	AgentOutcomeSuspended = pubsdk.AgentOutcomeSuspended
	AgentOutcomeFailed    = pubsdk.AgentOutcomeFailed
)

type ToolHandler = pubsdk.ToolHandler
type StageHandler = pubsdk.StageHandler

type Stage = pubsdk.Stage

const (
	StageOnInput        = pubsdk.StageOnInput
	StagePreAction      = pubsdk.StagePreAction
	StagePostAction     = pubsdk.StagePostAction
	StageOnLLMCall      = pubsdk.StageOnLLMCall
	StageOnToolcall     = pubsdk.StageOnToolcall
	StageBeforeToolcall = pubsdk.StageBeforeToolcall
	StageAfterToolcall  = pubsdk.StageAfterToolcall
	StageBeforeOutput   = pubsdk.StageBeforeOutput
	StageAfterOutput    = pubsdk.StageAfterOutput
)

type StageContext = pubsdk.StageContext
type MemItem = pubsdk.MemItem
type ToolCall = pubsdk.ToolCall
type ToolResult = pubsdk.ToolResult
type ToolError = pubsdk.ToolError
type ToolDef = pubsdk.ToolDef

// PromptSection 是插件声明式系统提示词段（见 pubsdk.SystemPromptAPI）。
// 与 ToolDef / Stage 同型：用别名 re-export，避免每个内置插件都去 import
// 对外的 SDK 包（它们已经 import 本包了）。
type PromptSection = pubsdk.PromptSection
type IOInjector = pubsdk.IOInjector
type ToolRegistrar = pubsdk.ToolRegistrar
type StageRegistrar = pubsdk.StageRegistrar
type StageScope = pubsdk.StageScope

const (
	StageScopeGlobal   = pubsdk.StageScopeGlobal
	StageScopeOwnTools = pubsdk.StageScopeOwnTools
)

type APIRegistrar = pubsdk.APIRegistrar
type SudoRequireDef = pubsdk.SudoRequireDef
type SudoProviderDef = pubsdk.SudoProviderDef
type SudoRequest = pubsdk.SudoRequest
type SudoDecision = pubsdk.SudoDecision
type SudoAPI = pubsdk.SudoAPI

// SudoGrant / SudoRequestBatch 是内核签发的 Go 类型凭据（见 pubsdk.sudo.go）。
type SudoGrant = pubsdk.SudoGrant
type SudoRequestBatch = pubsdk.SudoRequestBatch
type SudoRequireRegistrar = pubsdk.SudoRequireRegistrar
type SudoResolveFunc = pubsdk.SudoResolveFunc

// Ask 契约别名（公开 SDK → 内部 SDK）。
type AskProviderDef = pubsdk.AskProviderDef
type AskRequest = pubsdk.AskRequest
type AskAnswer = pubsdk.AskAnswer
type AskRequestBatch = pubsdk.AskRequestBatch
type AskAPI = pubsdk.AskAPI
type AskResolveFunc = pubsdk.AskResolveFunc
type OutputChannelRegistrar = pubsdk.OutputChannelRegistrar
type OutputChannelUnregistrar = pubsdk.OutputChannelUnregistrar
type InputChannelRegistrar = pubsdk.InputChannelRegistrar

// ChannelRegistrar / ChannelUnregistrar 是**完整设备声明**的注册面
// （替代 SDK 直接 iom.RegisterDevice —— 那会绕过 plghost 的记账）。
type ChannelRegistrar func(name string, dev agentIO.Device) error
type ChannelUnregistrar func(name string)
type ChannelDef = pubsdk.ChannelDef

// 中断优先级的取值再导出：内置插件用 sdk.PriorityL4 声明“立即打断”，
// 外部插件同名常量会被内核夹到 L3（见 core.interruptLevel / proc 桥）。
const (
	PriorityL1 = pubsdk.PriorityL1
	PriorityL2 = pubsdk.PriorityL2
	PriorityL3 = pubsdk.PriorityL3
	PriorityL4 = pubsdk.PriorityL4
)

type InjectOptions = pubsdk.InjectOptions

const (
	ContextPolicyNone  = pubsdk.ContextPolicyNone
	ContextPolicyPrune = pubsdk.ContextPolicyPrune
)

// 召回策略取值：与 ContextPolicy 正交（裁剪 vs 召回）。
const (
	RecallPolicyNone = pubsdk.RecallPolicyNone
	RecallPolicyAuto = pubsdk.RecallPolicyAuto
)

type DisabledPluginInfo struct {
	Name       string `json:"name"`
	DisabledAt string `json:"disabled_at"`
	DisabledBy string `json:"disabled_by"`
	// Reason 是禁用原因（可空）。
	// 人工禁用通常为空；**内核自动禁用**必须填（如与内核版本不兼容），
	// 让用户在界面上直接看到"为什么没了"，而不是去翻日志。
	Reason string `json:"reason,omitempty"`
}

// PluginMeta is the display-name metadata for a plugin (from plg.json / RegisterPluginMeta).
type PluginMeta struct {
	NameZh string `json:"name_zh"`
	NameEn string `json:"name_en"`
}

// PluginRuntimeInfo 是插件的**运行期**状态，与 plugin.json 里的静态元数据相对。
// 为何需要：子进程插件的进程可能已经死了而注册表里还有条目（或反过来，崩溃摘除后注册表已无条目但目录还在）。
type PluginRuntimeInfo struct {
	Name string `json:"name"`
	// Loaded 表示注册表中存在该插件实例。
	Loaded bool `json:"loaded"`
	// Disabled 表示插件被显式禁用（不该运行）。
	Disabled bool `json:"disabled"`
	// Builtin 表示编译期内置插件（无独立进程）。
	Builtin bool `json:"builtin"`
	// Channel 是加载通道：proc（子进程）/ lua / builtin。
	Channel string `json:"channel"`
	// PID 是子进程插件的进程号；非子进程或已退出为 0。
	PID int `json:"pid"`
	// Alive 表示子进程仍存活；非子进程插件与 Loaded 同值。
	Alive bool `json:"alive"`
	// CrashCount 是最近窗口内的崩溃次数（0 表示健康）。
	CrashCount int `json:"crash_count"`
	// AutoRestart 表示崩溃后内核是否会自动拉起。
	AutoRestart bool `json:"auto_restart"`
	// AutoStart 声明该插件是否随内核启动（plugin.json 的 auto_start，缺省 true）。
	// 为什么必须暴露：`Loaded=false` 有三种完全不同的含义，只看 loaded 无法区分：
	//   · auto_start=false 且未运行 → **按需插件正常待命**
	//   · auto_start=true  且未运行 → 启动失败/被运行态 stop（需要关注）
	//   · disabled=true              → 用户显式禁用（有意如此）
	// 前端把三者都显示成「未加载」，用户会误以为按需插件坏了。
	AutoStart bool `json:"auto_start"`
	// RuntimeStopped 表示插件被 plugin_stop **运行态**停掉（不写持久禁用清单），
	// 与 Disabled 的持久禁用区分：重启后它会照常按 auto_start 决定是否拉起。
	RuntimeStopped bool `json:"runtime_stopped"`
	// Tools 是该插件当前注册在内核里的工具名。
	Tools []string `json:"tools,omitempty"`
}

// SourceVisibility 是插件向内核**提问**的唯一窄口（§7.2）。
// # 为什么插件需要它
// 插件自己的内容常常混着多个来源插件：skillmgr 的索引里每条 skill 都可能
// 属于 cli / seq / 任意插件。而"某插件在这个实例下可见吗"是**内核事实**
// （plghost 的实例插件表）—— 插件既看不到别的实例，也无权代内核判。
// 所以只开两个询问口：
//
//	PluginsAt(agentID)                  这个实例看得见哪些插件
//	PluginMgrFor(agentID, writable)     这个实例的插件管理面（写要过门禁）
//
// 判定的**唯一实现**仍在 plghost（`Grant.PluginVisible`）。插件只问不判 ——
// "被约束者不自己判"是本仓的纪律（自己判等于把约束交给被约束方）。
type SourceVisibility interface {
	PluginsAt(agentID string) []string
	PluginMgrFor(agentID string, writable bool) PluginManager
}

// PluginManagerDeriver 是**装配侧**的派生口（plghost 实现，注入给 SDK）。
// ★ 与 SourceVisibility 的区别：这个是"造能力的那个对象"，那个是"插件
//
//	手里拿到的询问口"。分成两个接口是因为实现方（*plugin.Registry）
//	必须能自称其一，而插件只该看到后者。
type PluginManagerDeriver = SourceVisibility

type PluginManager interface {
	ListLoadedPlugins() []string
	ListDisabledPlugins() []DisabledPluginInfo
	IsPluginDisabled(name string) bool
	// IsBuiltinPlugin 判断插件是否为内置插件（编译期工厂，init() 自注册）。
	// 内置插件只能禁用/启用，不能卸载。
	IsBuiltinPlugin(name string) bool
	DisablePlugin(name, by string) error
	EnablePlugin(name string) error
	// StopPlugin/StartPlugin 是**运行态**启停（设计 §2.6.7.3/2.6.7.4）：
	// 只改运行状态，不写 disabled_plugins。与 Disable/Enable（持久态）分开。
	StopPlugin(name string) error
	StartPlugin(name string) error
	IsPluginRuntimeStopped(name string) bool
	// RemovePlugin 卸载插件：先停止（stop handlers + Stop），再执行插件注册的
	// onRemove 回调（RegisterOnRemoveHandler），最后从注册表移除并清理配置表。
	// 目录删除由调用方负责。
	RemovePlugin(name string) error
	// StopAndUnload 停止并从注册表移除插件但保留配置表，供更新/升级流程使用：
	// 换产物不动配置，重装后配置原样生效。不触发 onRemove 回调。
	StopAndUnload(name string) error
	ReloadPlugins() (string, error)
	// ReloadOne 重载单个插件（停止后重新加载，处理 dlclose/dynamic 句柄）。
	ReloadOne(name string) error
	PluginMetas() map[string]PluginMeta
	PluginDir() string
	// PluginRuntime 返回单个插件的运行期状态（进程存活 / PID / 崩溃计数）。
	// 未安装的插件返回零值 + false。
	PluginRuntime(name string) (PluginRuntimeInfo, bool)
	// ListPluginRuntimes 返回全部已加载插件的运行期状态。
	ListPluginRuntimes() []PluginRuntimeInfo

	// ---- 插件自更新（设计 plan.md「插件自更新」）----
	//
	// ★ 职责边界：更新是**插件自己的事**。内核只提供调用通道，
	// 不替插件编译/拉取/安装 —— 也不假设「GitHub 仓库 + hmapdev」这一种形态。
	//
	// 插件没实现自更新时返回错误，调用方（pluginmgr）必须回落到老路径，
	// 而不是把它当成"无更新可用"。

	// UpdateCheck 调用插件的 check 操作（只读，无副作用）。
	UpdateCheck(ctx context.Context, name string) (UpdateInfo, error)
	// UpdateDryRun 调用插件的 dryrun 操作（只预览，不执行变更）。
	UpdateDryRun(ctx context.Context, name string) (UpdatePlan, error)
	// UpdateApply 调用插件的 apply 操作（唯一允许变更的方法）。
	//
	// grant 由调用方在 sudo 授权通过后构造；插件侧必须校验
	// grant.PlanHash 与自己 dryrun 时产出的一致。
	UpdateApply(ctx context.Context, name string, grant UpdateGrant) (UpdateResult, error)
}

type PluginSDK struct {
	*pubsdk.PluginSDK

	// name 是本插件的名字（同时是事件发布者身份）。
	// ★ 为何必须存下来：总线闸门要判断“这个插件能不能发这个事件”，
	// 而之前三条路径（Publish / Subscribe / EventBus）都不带身份 ——
	// 不带身份会被当成内核内部而一律放行，等于给所有插件开了伪造后门。
	name       string
	settings   SettingsAPI
	know       KnowledgeAPI
	multimodal kernelapi.MultimodalSpace
	llm        LLMAPI

	iom       *agentIO.IOManager
	eventBus  kernelapi.EventBus
	events    pubsdk.EventsAPI
	logger    *log.Logger
	pluginMgr PluginManager

	// sourceVis 是查询"某实例看得见哪些插件"的窄口（nil ⇒ 不裁剪）。
	sourceVis SourceVisibility

	status     StatusAPI
	supervisor SupervisorAPI
	adapter    AdapterAPI
	tracker    TrackerAPI
	config     ConfigAPI
	tool       ToolAPI

	// regChannel / regChannelUnreg 是**完整设备声明**的注册回调（声明式）。
	regChannel      ChannelRegistrar
	regChannelUnreg ChannelUnregistrar

	selftestMu sync.Mutex
	selftest   *VirtualInstance
}

func (s *PluginSDK) PluginMgr() PluginManager { return s.pluginMgr }

// Skills 返回内核 skill 服务面（实现来自公开 SDK 的 SkillAPI）。
// nil ⇒ skill 设施未装配（独立/裁剪版），调用方应响亮报错而不是静默降级。
func (s *PluginSDK) Skills() SkillAPI {
	if s == nil || s.PluginSDK == nil {
		return nil
	}
	return s.PluginSDK.Skills()
}

// PluginsAt 返回某实例可见的插件名（nil sourceVis ⇒ 不裁剪，存量行为）。
// ★ 空 agentID 同样不裁剪：那是"非实例路径"（内部直调 / 单测），
//
//	与 `internal/sdk/caller.go` 里 `CallerAgent` 的空串语义一致。
func (s *PluginSDK) PluginsAt(agentID string) []string {
	if s == nil || s.sourceVis == nil || agentID == "" {
		if s == nil || s.pluginMgr == nil {
			return nil
		}
		return s.pluginMgr.ListLoadedPlugins()
	}
	return s.sourceVis.PluginsAt(agentID)
}

// PluginMgrFor 返回某实例的插件管理面（写操作过门禁）。
// ★ 与 PluginMgr() 的分工：
//
//	PluginMgr()              进程级：这个内核装了什么（只读）
//	PluginMgrFor(agentID, w) 实例级：启停/重载要过 writable + visible 门禁
func (s *PluginSDK) PluginMgrFor(agentID string, writable bool) PluginManager {
	if s == nil || s.sourceVis == nil {
		return nil
	}
	return s.sourceVis.PluginMgrFor(agentID, writable)
}

// PluginVisibleAt 回答"某插件在某实例下可见吗"（空身份 / 未装配 ⇒ true）。
// 这是插件**唯一**该用的判定入口：它把问题转给内核，插件不自己算。
func (s *PluginSDK) PluginVisibleAt(agentID, plugin string) bool {
	if s == nil || s.sourceVis == nil || agentID == "" || plugin == "" {
		return true
	}
	for _, n := range s.sourceVis.PluginsAt(agentID) {
		if n == plugin {
			return true
		}
	}
	return false
}

// 以下访问器遮蔽公共 SDK 的同名方法，返回内置插件可用的全量接口。

func (s *PluginSDK) Settings() SettingsAPI { return s.settings }

// Events 返回**受限**事件总线（可 nil：未接总线时）。
// 与直接拿 *events.Bus 的区别：只能发布白名单类型或自己的命名空间
// （`plugin.<name>.*`），载荷出向经 security 过闸，订阅只开只读事件。
func (s *PluginSDK) Events() pubsdk.EventsAPI { return s.events }

// Knowledge 返回知识库能力。
// ★ 知识库是**内部插件**，内核不持有它的句柄。
//
//	provider 由插件在 Start 时发布（见 internal/sdk/knowledge_provider.go）；
//	插件没加载时这里返回 nil —— 那是对的，能力确实不存在。
//
// Multimodal 返回统一多模态向量空间（未启用时为 nil）。
func (s *PluginSDK) Multimodal() kernelapi.MultimodalSpace { return s.multimodal }

func (s *PluginSDK) Knowledge() KnowledgeAPI {
	if s.know != nil {
		return s.know
	}
	return KnowledgeProvider()
}

// LLM 返回大模型源。
func (s *PluginSDK) LLM() LLMAPI { return s.llm }

// promptSectionAdapter 把内核的 promptsec.Registry 适配成公共 SDK 的
// SystemPromptAPI。
// ★ 为什么需要适配层：SDK 是对外契约（外部插件照它编译），不能 import
// 内核内部包；而 Registry 要能被内核其它部分直接读。两边共享的只有
// "段"这个数据形状。
type promptSectionAdapter struct{ reg *promptsec.Registry }

func (a promptSectionAdapter) DeclarePromptSection(s pubsdk.PromptSection) error {
	if a.reg == nil {
		// 未装配时**报错而不是静默丢弃**：静默丢的后果是"插件以为声明
		// 成功了，模型却看不到"，与不声明无法区分。
		return fmt.Errorf("system prompt registry 未装配")
	}
	return a.reg.Declare(promptsec.Section{
		Section:       s.Section,
		Owner:         s.Owner,
		Order:         s.Order,
		SourcePlugins: s.SourcePlugins,
		Content:       s.Content,
		Volatile:      s.Volatile,
	})
}

func (a promptSectionAdapter) RemovePromptSection(section string) error {
	if a.reg == nil {
		return fmt.Errorf("system prompt registry 未装配")
	}
	a.reg.Remove(section)
	return nil
}

// ioAdapter 桥接 IOManager 到公共 SDK 的 IOInjector 接口，
// 确保外部插件通过 s.InjectText() 等方法的调用能被路由到内核 IO 层。
type ioAdapter struct{ iom *agentIO.IOManager }

func (a ioAdapter) InjectInterruptText(source, channel, text string) {
	a.InjectInterruptTextOpts(source, channel, text, pubsdk.InjectOptions{})
}

// InjectInterruptTextOpts 注入可抢占当前处理的中断文本，并声明记忆/裁剪行为。
func (a ioAdapter) InjectInterruptTextOpts(source, channel, text string, opts pubsdk.InjectOptions) {
	if a.iom != nil {
		a.iom.InjectInterruptTextOpts(source, channel, text, opts)
	}
}

// InjectInputSync 同步注入输入并等待回复（阻塞直至 agent 处理完成），返回回复文本。
func (a ioAdapter) InjectInputSync(source, channel, text string) string {
	return a.InjectInputSyncOpts(source, channel, text, pubsdk.InjectOptions{})
}

// InjectInputSyncOpts 同步注入输入并声明记忆/裁剪行为。
func (a ioAdapter) InjectInputSyncOpts(source, channel, text string, opts pubsdk.InjectOptions) string {
	if a.iom == nil {
		return ""
	}
	out := a.iom.InjectInputSyncToOpts(source, channel, "text", map[string]interface{}{
		"content": text,
	}, opts)
	if out == nil {
		return ""
	}
	reply, _ := out.Payload["content"].(string)
	return reply
}

func (a ioAdapter) InjectText(source, channel, text string) {
	a.InjectTextOpts(source, channel, text, pubsdk.InjectOptions{})
}

// InjectTextOpts 注入排队文本，并声明记忆/裁剪行为。
func (a ioAdapter) InjectTextOpts(source, channel, text string, opts pubsdk.InjectOptions) {
	if a.iom != nil {
		a.iom.InjectTextOpts(source, channel, text, opts)
	}
}

func (a ioAdapter) InjectTextNoMemory(source, channel, text string) {
	a.InjectTextOpts(source, channel, text, pubsdk.InjectOptions{NoMemory: true})
}

// InjectInputMedia 注入带媒体内容块的输入。
// blocks 放在 payload 的 media_blocks 里，由 eventloop 取出转进
// stageCtx.Extra——与用户直接发图走的是同一条通道，因此自动获得
// CAS 落盘与媒体记忆绑定。与 SetToolBlocks 的区别：后者只能在工具
// 调用内部用，且媒体要等到下一条 tool message 才到模型手上。
func (a ioAdapter) InjectInputMedia(source, channel, text string, blocks []pubsdk.ContentBlock) {
	a.InjectInputMediaOpts(source, channel, text, blocks, pubsdk.InjectOptions{})
}

// InjectInputMediaOpts 注入带媒体块的输入，并声明记忆/裁剪行为。
func (a ioAdapter) InjectInputMediaOpts(source, channel, text string, blocks []pubsdk.ContentBlock, opts pubsdk.InjectOptions) {
	if a.iom != nil {
		a.iom.InjectInputMediaOpts(source, channel, text, blocks, opts)
	}
}

// InjectInputMediaSync 注入带媒体内容块的输入并同步等待回复。
func (a ioAdapter) InjectInputMediaSync(source, channel, text string, blocks []pubsdk.ContentBlock) string {
	return a.InjectInputMediaSyncOpts(source, channel, text, blocks, pubsdk.InjectOptions{})
}

// InjectInputMediaSyncOpts 注入带媒体块的输入并同步等待回复，同时声明记忆/裁剪行为。
func (a ioAdapter) InjectInputMediaSyncOpts(source, channel, text string, blocks []pubsdk.ContentBlock, opts pubsdk.InjectOptions) string {
	if a.iom == nil {
		return ""
	}
	out := a.iom.InjectInputMediaSyncOpts(source, channel, text, blocks, opts)
	if out == nil {
		return ""
	}
	reply, _ := out.Payload["content"].(string)
	return reply
}

// InjectInterruptMedia 注入带媒体内容块的中断，可抢占当前 LLM 处理。
func (a ioAdapter) InjectInterruptMedia(source, channel, text string, blocks []pubsdk.ContentBlock) {
	a.InjectInterruptMediaOpts(source, channel, text, blocks, pubsdk.InjectOptions{})
}

// InjectInterruptMediaOpts 注入带媒体块的中断，并声明记忆/裁剪行为。
func (a ioAdapter) InjectInterruptMediaOpts(source, channel, text string, blocks []pubsdk.ContentBlock, opts pubsdk.InjectOptions) {
	if a.iom != nil {
		a.iom.InjectInterruptMediaOpts(source, channel, text, blocks, opts)
	}
}

// ContentBlock / ImageURL / AudioURL 是多模态内容块在插件边界上的类型。
// 别名到公共 SDK 而非另建一套：内置插件（webui/multimodal 等）与外部插件必须
// 用同一套结构，否则 resolveInput 的类型分支要认第三种类型，而漏认的后果是
// 媒体被静默丢弃。
type ContentBlock = pubsdk.ContentBlock
type ImageURL = pubsdk.ImageURL
type AudioURL = pubsdk.AudioURL

// SDKConfig holds all dependencies for creating a PluginSDK.
type SDKConfig struct {
	IOManager *agentIO.IOManager
	// EventBus 是**安全模块注册的代理面**（第⑥次裁定：代理是唯一选择）。
	// sdk 不需要裸总线：它只需要 PublishAs / SubscribeAs 两个动作。
	EventBus kernelapi.EventBus
	// SecurityRuntime 是安全运行时（插件事件闸门 + 档位声明需要它）。
	// ★ 注入而不是让 sdk 读 security.RuntimeGlobal() 包级单例：
	// 单例绕开了内核统一挂载点（kstate.State.Security），且 sdk 不能
	// import kstate（kstate 依赖 sdk，会成环）。
	SecurityRuntime *security.Runtime
	// PromptSections 是插件声明式系统提示词段的注册表（内核级共享）。
	// sdk 不能 import kstate（kstate 依赖 plugin → 依赖 sdk，成环），
	// 所以由 plugin.Registry 从 ks.PromptSections 取出来传进来。
	PromptSections *promptsec.Registry
	// Multimodal 是统一多模态向量空间（memory 与 knowledge 共用同一份）。
	// ★ 为什么经 SDK 给：向量空间是**共享基础设施**，插件要用它不该知道
	//   内核怎么装配（onnx 模块 / 配置键 / 关闭时机都在内核侧）。
	Multimodal kernelapi.MultimodalSpace
	Knowledge  KnowledgeAPI
	LLM        LLMAPI
	Settings   SettingsAPI
	Secrets    pubsdk.SecretsAPI
	// Security 是**策略声明面**（插件声明安全档位；判定由内核执行）。
	// ★ 只声明、不判定：本接口没有 CheckTool 之类的方法 —— 那属于内核。
	Security pubsdk.SecurityAPI
	RawFiles pubsdk.RawFilesAPI
	RegTool  ToolRegistrar
	RegStage StageRegistrar
	// RegAgentType / RegAgentTypeUnreg 是**子 agent 类型注册面**（内置插件专用）。
	// 装配侧注入；nil ⇒ 插件的 AgentTypes().Register 响亮失败
	// （外部插件结构上无法注册类型：载荷要携带 Go 函数值）。
	RegAgentType      AgentTypeRegistrar
	RegAgentTypeUnreg AgentTypeUnregistrar
	RegAPI            APIRegistrar
	RegOutput         OutputChannelRegistrar
	RegOutputUnreg    OutputChannelUnregistrar
	Sudo              pubsdk.SudoAPI
	RegSudoRequire    pubsdk.SudoRequireRegistrar
	Ask               pubsdk.AskAPI
	// RegChannel 登记一条**完整设备声明**（替代直接 iom.RegisterDevice）。
	RegChannel ChannelRegistrar
	// RegChannelUnreg 撤销一条完整设备声明。
	RegChannelUnreg ChannelUnregistrar
	RegInput        InputChannelRegistrar
	PluginMgr       PluginManager
	SourceVis       SourceVisibility
	// KernelControl 是内核重启/关机通道（WebUI 用）。nil = 未接该能力。
	KernelControl KernelControlAPI

	Status     StatusAPI
	Supervisor SupervisorAPI
	Adapter    AdapterAPI
	Tracker    TrackerAPI
	Config     ConfigAPI
	Tool       ToolAPI
	// SkillRegistry/SkillViews 是内核 skill 服务的注入面（真实事实 + 虚拟视图派生）。
	SkillRegistry kernelapi.SkillRegistry
	SkillViews    func(agentID string) kernelapi.SkillHost
}

func New(name string, cfg SDKConfig) *PluginSDK {
	base := pubsdk.New(name, cfg.Settings, cfg.RegTool, cfg.RegStage, cfg.RegAPI, cfg.RegOutput)
	// ★ skill 服务面：实现公开 SDK 的 SkillAPI（单一契约），内置插件经别名复用。
	if api := newSkillAPI(name, cfg.SkillRegistry, cfg.SkillViews); api != nil {
		base.SetSkillsAPI(api)
	}
	if cfg.Secrets != nil {
		base.SetSecretsAPI(cfg.Secrets)
	}
	if cfg.Security != nil {
		base.SetSecurityAPI(cfg.Security)
	}
	// ★ 系统提示词声明面。
	if cfg.PromptSections != nil {
		base.SetSystemPromptAPI(promptSectionAdapter{reg: cfg.PromptSections})
	}
	if cfg.RawFiles != nil {
		base.SetRawFilesAPI(cfg.RawFiles)
	}
	// ★ 子 agent 类型注册面（内置插件专用）。注入即启用。
	base.SetAgentTypeRegistrar(cfg.RegAgentType, cfg.RegAgentTypeUnreg)
	// 反代声明收集：内置插件（无 plugin.json）在 Start 里用 RegisterProxy
	// 声明自己的服务，落到本包的登记表；外部插件走 plugin.json 自动发现。
	base.SetProxyRegistrar(func(svc string, d pubsdk.ProxyDef) { RegisterBuiltinProxy(name, svc, d) })
	// 告警钩子：内置插件路径不会用到它；它真正的用处在插件进程侧
	// （外部插件的 RegisterProxy 没有回调可落，声明会静默消失）。
	// 这里也注入一份，使**任何**走到本 SDK 实例却无处落地的声明都留痕。
	base.SetProxyRegistrarMissing(func(svc string, d pubsdk.ProxyDef) {
		log.Printf("[sdk] %s: RegisterProxy(%q) did not take effect: no registrar callback registered. "+
			"External plugins must declare proxies in plugin.json (host=%q target=%q)",
			name, svc, d.Host, d.Target)
	})
	if cfg.IOManager != nil {
		base.SetIOInjector(ioAdapter{iom: cfg.IOManager})
	}
	if cfg.RegInput != nil {
		base.SetInputChannelRegistrar(cfg.RegInput)
	}
	if cfg.RegOutputUnreg != nil {
		base.SetOutputChannelUnregistrar(cfg.RegOutputUnreg)
	}
	if cfg.Sudo != nil {
		base.SetSudoAPI(cfg.Sudo)
	}
	if cfg.RegSudoRequire != nil {
		base.SetSudoRequireRegistrar(cfg.RegSudoRequire)
	}
	if cfg.Ask != nil {
		base.SetAskAPI(cfg.Ask)
	}
	// ★ 自更新注册面：落到本包的能力目录（internal/sdk/update.go），
	// pluginmgr 按插件名取用。外部插件由内核在 loadOne 时注入同名 registrar。
	base.SetUpdateRegistrar(UpdateRegistrarFor(name))
	base.SetKnowledgeAPI(cfg.Knowledge)
	base.SetLLMAPI(cfg.LLM)
	if cfg.KernelControl != nil {
		base.SetKernelControlAPI(cfg.KernelControl)
	}
	return &PluginSDK{
		PluginSDK:  base,
		name:       name,
		settings:   cfg.Settings,
		know:       cfg.Knowledge,
		multimodal: cfg.Multimodal,
		llm:        cfg.LLM,

		iom:       cfg.IOManager,
		eventBus:  cfg.EventBus,
		events:    newEventsAPI(name, cfg.EventBus, cfg.SecurityRuntime),
		logger:    log.Default(),
		pluginMgr: cfg.PluginMgr,
		sourceVis: cfg.SourceVis,

		regChannel:      cfg.RegChannel,
		regChannelUnreg: cfg.RegChannelUnreg,

		status:     cfg.Status,
		supervisor: cfg.Supervisor,
		adapter:    cfg.Adapter,
		tracker:    cfg.Tracker,
		config:     cfg.Config,
		tool:       cfg.Tool,
	}
}

// Selftest 返回一个隔离的虚拟自检实例（healthcheck 等内置插件用），
// 完全独立于生产存储，不产生任何污染。首次调用创建，复用已存在实例；
// 每轮自检前调用 SelftestReset 重建以清空上轮测试数据。
func (s *PluginSDK) Selftest(scope string) (*VirtualInstance, error) {
	s.selftestMu.Lock()
	defer s.selftestMu.Unlock()
	if s.selftest == nil {
		vi, err := NewVirtualInstance(scope)
		if err != nil {
			return nil, err
		}
		s.selftest = vi
	}
	return s.selftest, nil
}

// SelftestReset 清理并重建隔离自检实例，用于每轮健康检查前重置状态。
func (s *PluginSDK) SelftestReset(scope string) error {
	s.selftestMu.Lock()
	defer s.selftestMu.Unlock()
	if s.selftest == nil {
		vi, err := NewVirtualInstance(scope)
		if err != nil {
			return err
		}
		s.selftest = vi
		return nil
	}
	vi, err := s.selftest.Reset(scope)
	if err != nil {
		return err
	}
	s.selftest = vi
	return nil
}

func (s *PluginSDK) Status() StatusAPI         { return s.status }
func (s *PluginSDK) Supervisor() SupervisorAPI { return s.supervisor }
func (s *PluginSDK) Adapter() AdapterAPI       { return s.adapter }
func (s *PluginSDK) Tracker() TrackerAPI       { return s.tracker }
func (s *PluginSDK) Config() ConfigAPI         { return s.config }
func (s *PluginSDK) Tool() ToolAPI             { return s.tool }

func (s *PluginSDK) InjectInput(source, channel, eventType string, payload map[string]interface{}) {
	if s.iom != nil {
		s.iom.InjectInputTo(source, channel, eventType, payload)
	}
}

func (s *PluginSDK) InjectInputSync(source, channel, eventType string, payload map[string]interface{}) *agentIO.OutputEvent {
	if s.iom != nil {
		return s.iom.InjectInputSyncTo(source, channel, eventType, payload)
	}
	return nil
}

func (s *PluginSDK) InjectInterrupt(source, channel, eventType string, payload map[string]interface{}) {
	if s.iom != nil {
		if payload == nil {
			payload = map[string]interface{}{}
		}
		payload["type"] = eventType
		s.iom.InjectInterrupt(source, channel, payload)
	}
}

func (s *PluginSDK) InjectTextSync(source, channel, text string) *agentIO.OutputEvent {
	return s.InjectInputSync(source, channel, "text", map[string]interface{}{"content": text})
}

func (s *PluginSDK) InjectTextSyncNoMemory(source, channel, text string) *agentIO.OutputEvent {
	return s.InjectInputSync(source, channel, "text", map[string]interface{}{"content": text, "no_memory": true})
}

func (s *PluginSDK) OutputChan() <-chan *agentIO.OutputEvent {
	if s.iom != nil {
		return s.iom.OutputChan()
	}
	return nil
}

func (s *PluginSDK) RegisterChannel(name string, dev agentIO.Device) error {
	// ★ 走**声明**而不是直接 iom.RegisterDevice：
	//   直接写表会绕过 plghost 的记账 ⇒ 插件禁用时那条通道不会被摘除。
	if s.regChannel != nil {
		return s.regChannel(name, dev)
	}
	return nil
}

func (s *PluginSDK) UnregisterChannel(name string) {
	if s.regChannelUnreg != nil {
		s.regChannelUnreg(name)
	}
}

func (s *PluginSDK) ListChannels() []agentIO.ChannelInfo {
	if s.iom != nil {
		return s.iom.ListChannels()
	}
	return nil
}

// Publish 以**本插件身份**发布事件。
// ★ 必须带身份（pluginName）：总线的闸门要判断“这个插件能不能发这个
// 事件”。不带身份会被当成内核内部而一律放行 —— 那等于给所有插件
// 开了伪造系统事件的后门。
func (s *PluginSDK) Publish(evt *events.Event) {
	if s.eventBus == nil {
		return
	}
	if err := s.eventBus.PublishAs(events.Publisher{Name: s.name}, evt); err != nil {
		// 被拒时不能静默：插件否则以为“发了、没反应”
		log.Printf("[sdk] %s publish %q denied: %v", s.name, evt.Type, err)
	}
}

// EventBus 返回内核事件总线（nil 表示该部署未接总线）。
// ## ★ 为什么它仍然返回裸总线（但不再是一个漏洞）
// 有些能力要**把总线本身传下去**（例如升级闭环在替换二进制期间持续
// 发进度事件）。但裸总线本身不再能绕过策略：
//
//	闸门挂在 Bus.Publish / Bus.Subscribe 上（见 internal/events/bus.go）。
//	拿到 *Bus 的调用方直接 Publish，仍然会被当作**内核身份**吗？
//	不会——因为他们拿到的是同一个 *Bus，而 Bus.Publish 用空身份。
//
// ★★ 所以这里返回的是一个**带身份的视图**：订阅/发布都绑定本插件名。
//
//	之前返回 *events.Bus 的后果是任何插件都能调 bus.Publish(伪造事件)
//	而不经任何授权 —— 那正是“安全监控可被绕过”的根源。
type BusHandle struct {
	// bus 是**安全模块的代理面**（第⑥次裁定：代理是唯一选择）。
	bus  kernelapi.EventBus
	name string
}

// Publish 以插件身份发布。
func (h BusHandle) Publish(evt *events.Event) error {
	if h.bus == nil {
		return nil
	}
	return h.bus.PublishAs(events.Publisher{Name: h.name}, evt)
}

// Subscribe 以插件身份订阅（被拒时返回 error）。
func (h BusHandle) Subscribe(eventType events.EventType, handler events.Handler) (func(), error) {
	if h.bus == nil {
		return func() {}, nil
	}
	return h.bus.SubscribeAs(events.Publisher{Name: h.name}, eventType, handler)
}

// EventBus 返回**带本插件身份**的总线视图。
// 拿到它也不能绕过闸门：Publish/Subscribe 都会带上插件名去过策略。
func (s *PluginSDK) EventBus() BusHandle { return BusHandle{bus: s.eventBus, name: s.name} }

// Subscribe 以**本插件身份**订阅事件。
// 现在走 SubscribeAs，被拒时会记日志（不能用 error：旧调用点习惯只拿一个 unsub 函数，改签名会波及几十处）。
func (s *PluginSDK) Subscribe(eventType events.EventType, handler events.Handler) func() {
	if s.eventBus == nil {
		return func() {}
	}
	unsub, err := s.eventBus.SubscribeAs(events.Publisher{Name: s.name}, eventType, handler)
	if err != nil {
		log.Printf("[sdk] %s subscribe %q denied: %v", s.name, eventType, err)
		return func() {}
	}
	return unsub
}

// SetToolBlocks 桥接到 IOManager：插件工具注入多模态块，process.go 消费。
func (a ioAdapter) SetToolBlocks(blocks []pubsdk.ContentBlock) {
	if a.iom == nil {
		return
	}
	ifaces := make([]interface{}, len(blocks))
	for i, b := range blocks {
		ifaces[i] = b
	}
	a.iom.SetToolBlocks(ifaces)
}

// SetToolBlocks 注入多模态内容块（图片/音频），内核在下一条 tool message
// 的 content 数组里带上这些块，让模型在后续轮次看到图/听到音频。
func (s *PluginSDK) SetToolBlocks(blocks []pubsdk.ContentBlock) {
	if s.iom != nil {
		ifaces := make([]interface{}, len(blocks))
		for i, b := range blocks {
			ifaces[i] = b
		}
		s.iom.SetToolBlocks(ifaces)
	}
}
