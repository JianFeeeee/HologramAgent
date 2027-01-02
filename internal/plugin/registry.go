package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/JianFeeeee/HologramAgent/internal/promptsec"
	"github.com/JianFeeeee/HologramAgent/internal/security"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	agentProvider "github.com/JianFeeeee/HologramAgent/internal/agent/provider"
	internalConfig "github.com/JianFeeeee/HologramAgent/internal/config"
	"github.com/JianFeeeee/HologramAgent/internal/events"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi/model"
	luaVM "github.com/JianFeeeee/HologramAgent/internal/lua"
	"github.com/JianFeeeee/HologramAgent/internal/plugin/proc"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
	"github.com/JianFeeeee/HologramAgent/internal/tracker"
	"github.com/JianFeeeee/HologramAgent/pkg/types"
	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

type NativeFactory func(name string, config map[string]interface{}) (sdk.Plugin, error)

// PluginMeta 插件显示名称元数据，来源于 plg.json / RegisterPluginMeta。
// 与内置 SDK 中的 PluginMeta 保持一致，供 PluginManager 接口返回。
type PluginMeta = sdk.PluginMeta

var globalPluginMeta sync.Map // name -> PluginMeta

// RegisterPluginMeta 供插件包在 init() 中调用，注册显示名称。
func RegisterPluginMeta(name, nameZh, nameEn string) {
	globalPluginMeta.Store(name, sdk.PluginMeta{NameZh: nameZh, NameEn: nameEn})
}

// globalFactories 是插件通过 init() 自注册的全局工厂表。
// Registry.RegisterNative() 写入此表；Registry.Load() 从中查找。
var globalFactories sync.Map

// RegisterFactory 供插件包在 init() 中调用，实现自注册。
// plugin.RegisterFactory("timer", func(name string, cfg map[string]interface{}) (sdk.Plugin, error) { ... })
func RegisterFactory(name string, factory NativeFactory) {
	globalFactories.Store(name, factory)
}

// PluginToolCleaner 定义插件注销接口，由 StageHost 实现。
type PluginToolCleaner interface {
	UnregisterPluginTools(pluginName string)
}

// PluginStageCleaner 摘除插件注册的 stage handler，由 StageHost 实现。
// 与 PluginToolCleaner 分开是为了向后兼容：旧 toolCleaner 实现（测试替身）
// 只有 UnregisterPluginTools，经类型断言取 stage 能力，取不到则跳过。
type PluginStageCleaner interface {
	UnregisterPluginStages(pluginName string) int
}

// SudoBridge 是插件宿主持用的 sudo 注册/验证窄面（由 sudo.Runtime 实现）。
type SudoBridge interface {
	RegisterRequire(plugin, item string, def pubsdk.SudoRequireDef) error
	Resolve(plugin, requestID string, decision pubsdk.SudoDecision) error
	CancelProvider(plugin string)
	UnregisterPluginRequires(plugin string)
	// Password 返回 core.sudo.password（未配置时为空串）。
	Password() string
}

// AskBridge 是插件宿主持用的 ask 回答窄面（由 ask.Runtime 实现）。
type AskBridge interface {
	Resolve(plugin, requestID string, answer pubsdk.AskAnswer) error
	CancelProvider(plugin string)
}

type Registry struct {
	// kernelCtl 是内核重启/关机通道（装配时注入，可 nil）。
	// 只对声明了该能力的内置插件可见（目前是 WebUI）。
	kernelCtl sdk.KernelControlAPI

	// promptSections 是插件声明式系统提示词段的注册表（内核级共享）。
	// ★ 与 tools / stages 同属"插件注册进来的事实"，由 plghost **内建并持有**
	//   （见 NewRegistry）。plugin-host 模块只把它按设施名 Provide 出去
	//   （FacPromptSections），基座与 SDK 都从那里取 —— 不再由外部造表再注回。
	promptSections *promptsec.Registry

	// skillReg 是 skill 真实事实模块（FacSkills）的面；由 plugin-host 装配期注入。
	// plghost 只转达生命周期（插件加载扫描 / 卸载摘除），不持有 skill 事实表。
	skillReg kernelapi.SkillRegistry
	// skillViews 按调用方 agentID 取虚拟 skill 视图（晚绑定 device；plghost 不 import device）。
	skillViews func(agentID string) kernelapi.SkillHost

	// secretStore 是**变量库**（凭据别名），供 sdk.SecretsAPI 桥接。
	// 现在由 plugin-host模块从 ks.Security 取出来注入。
	// nil 合法：未启用安全模块时 SecretsAPI.Available() == false。
	secretStore *security.Store

	// securityRT 是安全运行时（sdk 的事件闸门 + 档位声明面需要）。
	// 与 secretStore 同源（都来自 kstate.State.Security），分两个字段是因为
	// 消费方要的东西不同：SecretsAPI 只要 Store，EventsAPI/DeclareProfile 要 Runtime。
	securityRT *security.Runtime
	sudoRT     SudoBridge
	askRT      AskBridge
	mu         sync.RWMutex
	plugins    map[string]sdk.Plugin
	instances  []sdk.Plugin
	factories  map[string]NativeFactory

	pluginAutoRestart map[string]bool
	sdkRefs           map[string]*sdk.PluginSDK

	// ★ plghost 是插件服务端：插件注册进来的**事实表**都由它内建并持有
	//   （IOManager / ToolRegistry / StageHost），对外只暴露虚拟管理器对象。
	//   device 持有那些虚拟对象、面向它们裁表；plghost 自己是唯一主人。
	iom     *agentIO.IOManager
	tools   *kit.ToolRegistry
	stages  *kit.StageHostType
	evBus   kernelapi.EventBus
	mgr     *agentProvider.ProviderManager
	cfgReg  *internalConfig.ConfigRegistry
	plgDir  string
	dataDir string // 守护进程数据目录（注入给插件 SettingsAPI.DataDir）
	lua     *luaVM.VM
	baseKey string

	regTool  sdk.ToolRegistrar
	regStage sdk.StageRegistrar
	regAPI   sdk.APIRegistrar

	toolCleaner PluginToolCleaner

	status     sdk.StatusAPI
	multimodal kernelapi.MultimodalSpace
	sup        sdk.SupervisorAPI
	trk        *tracker.Tracker
	cfg        *types.Config
	stageHost  sdk.ToolSource

	// deviceAuth 回答"设备 deviceID 是否已授权给当前 agent"（D4）。
	// 由 bootstrap 在 agent 建好之后注入（registry 本身早于 agent 构造，
	// 所以这里存的是**晚绑定**的闭包）。为 nil 时 ToolAPI.CanUse 对
	// 设备工具放行 —— 保持存量行为不变。
	deviceAuth func(deviceID string) bool

	// kernelCfg 是**内核装配期的配置注入**（§7.6：消除 stagehost 的包级全局）。
	// cli socket 路径、webui 监听地址这类"内核知道、插件要用"的值，
	// 之前经 `cli.DefaultSocket = ...` / `webui.SetListenOverride(...)`
	// 写进插件的包级变量 —— 那条路让内核模块必须 import 每个插件（分层倒挂），
	// 而且多实例下必然串味。改成装配期注入 + 插件从 factory 的 cfg 读。
	kernelCfg map[string]string

	// knownDisabled 记住"本次进程里因缺依赖/不兼容被跳过的插件"。
	// 与持久化的 disabled_plugins 配置是两件事（那个跨重启）。
	knownDisabled map[string]bool
	allowlist     map[string]bool

	// grants 是 per-agent 授权声明（agentID → 插件/工具三档）。
	// 由 SetGrant / ClearGrant 写（**唯一写者 = 主 agent 的 admin_child**），
	// 由 VirtualPlugins 返回的虚拟管理器读。与插件表共用 r.mu。
	grants map[string]*Grant

	// runtimeStopped 是**运行态**关闭门（设计 §2.6.7.3）。
	// ## 与 knownDisabled / disabled_plugins 的区别（关键）
	//   disabled_plugins（配置）  = 持久禁用："是否**允许**加载"，跨重启保留
	//   runtimeStopped（本字段）  = 运行态关闭："这一次不想让它跑"，**不**持久
	// ## 为什么必须是两个门而不是一个
	// 所以需要一条**只改运行态**的路径。清除条件也不同：
	//   · 持久禁用由"启用"清除（用户级决定）
	//   · 运行态关闭由"启动"清除（会话级决定，重启自然复位）
	// ★ 不持久是本设计的**有意选择**：运行态关闭 = "这一次不跑"，
	// 不是"以后都不跑"。若它持久，agent 关掉一个插件后就再也没法让它
	// 随内核起来 —— 那正是要修的毛病。
	runtimeStopped map[string]bool

	// pluginHashes 记录各插件二进制(plugin.so/plugin.bin/main.lua)的 SHA256，
	// 供增量重载(Reload)对比：仅重载有变更的插件，避免全量 StopAll+Load 导致重复加载。
	pluginHashes map[string]string

	// procHost 是**全部子进程插件共享的那一块** StageContext 段（§3.3/§3.4）。
	// 懒创建（首个 .bin 插件加载时），随内核存活。
	procHostMu sync.Mutex
	procHost   *proc.Host

	// pluginChannels 记录每个插件注册过哪些 IO 通道（输出 device + 输入通道）。
	// 不记的后果：子进程插件崩溃后它的 output device 仍在 IOManager 里，
	// 模型依旧看到 output_send__<ch> 并调用，只能拿到 ErrProcessExited；
	// 重启时 RegisterDevice 又因同名已存在而报 already registered，
	// 插件回来了但通道永久指向旧进程的死闭包。
	channelsMu     sync.Mutex
	pluginChannels map[string]*pluginChannelSet

	// procCrashes 记录子进程插件的崩溃频次，防止崩溃循环无休止重启。
	// 与 agent 侧 plugin_health 并存而非重复：后者只能看到工具调用路径上的
	// panic，进程级退出（signal: killed / OOM / 自身 exit）根本不经那里。
	crashMu     sync.Mutex
	procCrashes map[string]*procCrashRecord

	// shuttingDown 在 StopAll 起始置位，用于冻结自动重启。
	shuttingDown atomic.Bool
}

// 子进程插件自动重启策略。
const (
	// procMaxRestarts 是窗口内允许的自动重启次数上限。
	// 超过则停手：再重启也只是重复同一个崩溃，得让人看日志。
	procMaxRestarts = 3
	// procCrashWindow 内无新崩溃则计数归零。
	procCrashWindow = 5 * time.Minute
	// procRestartBackoff 是线性退避步长（第 n 次重启前等 n × 此值）。
	procRestartBackoff = time.Second
)

// procCrashRecord 是单插件的崩溃计数。
type procCrashRecord struct {
	count int
	last  time.Time
}

// pluginChannelSet 是单个插件注册过的通道**声明**。
// ★ 它不再只是"名字集合"：设备/通道的**事实**由 plghost 持有（插件注册
//
//	进来的东西归它），device 经虚拟插件管理器**拉取**这些声明后自己去建
//	IOManager 的表。plghost 不再直接 `iom.RegisterDevice` —— 那是越权操作
//	别人持有的表。
type pluginChannelSet struct {
	outputs map[string]ChannelDecl
	inputs  map[string]ChannelDecl
}

// ChannelDecl 是通道声明的别名（类型住在 kernelapi 叶子契约：
// plugin 包与 device 都要用它，而两边不能互相 import）。
type ChannelDecl = kernelapi.ChannelDecl

func NewRegistry() *Registry {
	return &Registry{
		// ★ 工具表 + 阶段管道由 plghost **内建**（插件注册进来 ⇒ 它是主人）。
		//   IOManager 归 device，由 device Init 时注入（晚绑定：插件 KernelComplete
		//   之后才加载，那时 device 已就位）。
		tools:             kit.NewToolRegistry(),
		stages:            kit.NewStageHost(),
		promptSections:    promptsec.NewRegistry(),
		plugins:           make(map[string]sdk.Plugin),
		factories:         make(map[string]NativeFactory),
		pluginAutoRestart: make(map[string]bool),
		sdkRefs:           make(map[string]*sdk.PluginSDK),
		knownDisabled:     make(map[string]bool),
		kernelCfg:         map[string]string{},
		runtimeStopped:    make(map[string]bool),
		pluginHashes:      make(map[string]string),
		pluginChannels:    make(map[string]*pluginChannelSet),
	}
}

// SetIOManager 注入设备与通道管理器 —— **只在自身还没有时**生效。
// # 为什么是"只补不换"（§7.5）
// IOManager 归 device 创建（第 7 层），Init 时注入 plghost 供 SDK 晚绑定（见 device/mod.go）。
func (r *Registry) SetIOManager(iom *agentIO.IOManager) {
	if r == nil || iom == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.iom != nil {
		// 已有主人：不换。
		return
	}
	r.iom = iom
}

func (r *Registry) SetEventBus(evBus kernelapi.EventBus) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.evBus = evBus
}

// SetMultimodal 注入统一多模态向量空间（插件经 s.Multimodal() 取用）。
func (r *Registry) SetMultimodal(space kernelapi.MultimodalSpace) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.multimodal = space
}

func (r *Registry) SetProviderManager(mgr *agentProvider.ProviderManager) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.mgr = mgr
}
func (r *Registry) SetConfigRegistry(cfgReg *internalConfig.ConfigRegistry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfgReg = cfgReg
}
func (r *Registry) SetPluginDir(dir string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.plgDir = dir
}
func (r *Registry) SetDataDir(dir string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dataDir = dir
}
func (r *Registry) SetLuaVM(vm *luaVM.VM) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lua = vm
}
func (r *Registry) SetBaseAPIKey(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.baseKey = key
}

// kernelControlAllowed 决定某个内置插件能否拿到内核重启/关机通道。
// ★ 为什么必须白名单，而不是"有就给"：
//
//	这条通道能让**整个服务停下来**（关机后不会自己回来）。
//	内置插件是编译进内核的，但它们的代码同样可能被改坏或有 bug；
//	把这种能力发给每一个内置插件，等于整个攻击面 = 全部内置插件。
//
// 目前只给 WebUI：它是有登录鉴权的管理界面，用户已经决定信任它。
// 将来要开放给别的插件，必须逐个评估（它有没有鉴权、会不会误触发）。
var kernelControlAllowed = map[string]bool{
	"webui": true,
}

// kernelRestartAllowed 是**仅重启**授权（不含关机）。
// ## 为什么必须把这两件事分开
// 完整通道的两个动作危险程度差一个量级：
//
//	RequestKernelRestart   guard 用磁盘上的二进制重拉 ⇒ 几秒后自己回来，**可恢复**
//	RequestKernelShutdown  压制 Restart=always ⇒ 服务停住，**不会自己回来**
//
// 而 kernel_update 的收尾只需要"重拉"：新二进制已经换好了，不重启等于升级
// 永远不生效 —— 更糟的是 pending 标记会在下次启动时被判"未确认"并**回滚**。
// ⇒ 给 pluginmgr 一个**去掉关机**的通道。攻击面因此限于"能让服务重启"，
//
//	而不是"能让服务消失"。
var kernelRestartAllowed = map[string]bool{
	"pluginmgr": true,
}

// restartOnly 是去掉关机能力的控制通道包装。
type restartOnly struct{ full sdk.KernelControlAPI }

func (r restartOnly) RequestKernelRestart(reason string) error {
	return r.full.RequestKernelRestart(reason)
}

func (r restartOnly) RequestKernelShutdown(reason string) error {
	return fmt.Errorf("该插件只被授予\"重启\"能力，未被授予关机能力（kernelRestartAllowed）")
}

// SetKernelControl 注入内核重启/关机通道（由 cmd/homed 装配时调用）。
// ★ 为何用 setter 而不是构造参数：internal/plugin 不能 import cmd/homed
//
//	（那是反向依赖，且 cmd 包不可被 import）。用接口 + setter 打破方向。
//
// codecOf 从 Runtime 取配置加密器（Runtime 可 nil）。
func codecOf(rt *security.Runtime) *security.Codec {
	if rt == nil {
		return nil
	}
	return rt.Codec()
}

// SetSecurityRuntime 注入安全运行时（plugin-host 模块装配时调用）。
func (r *Registry) SetSecurityRuntime(rt *security.Runtime) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.securityRT = rt
}

// SetSudoRuntime 注入 sudo 运行时（plugin-host 装配期调用）。
func (r *Registry) SetSudoRuntime(rt SudoBridge) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sudoRT = rt
}

// SetAskRuntime 注入 ask 运行时（plugin-host 装配期调用）。
func (r *Registry) SetAskRuntime(rt AskBridge) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.askRT = rt
}

// SetSecretStore 注入变量库（plugin-host 模块装配时调用）。
func (r *Registry) SetSecretStore(s *security.Store) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.secretStore = s
}

func (r *Registry) SetKernelControl(k sdk.KernelControlAPI) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.kernelCtl = k
}

// SetSkillRegistry 注入 skill 真实事实面（plugin-host 装配期调）。
func (r *Registry) SetSkillRegistry(reg kernelapi.SkillRegistry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.skillReg = reg
}

// SetSkillViews 注入按 agentID 派生虚拟 skill 视图的解析器（晚绑定 device）。
func (r *Registry) SetSkillViews(fn func(agentID string) kernelapi.SkillHost) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.skillViews = fn
}

// skillRegistryNow 取 skill 事实面的当前快照（未注入 ⇒ nil）。
func (r *Registry) skillRegistryNow() kernelapi.SkillRegistry {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.skillReg
}

// kernelControlFor 按插件名决定是否授予内核控制通道。
// 未在白名单里的插件拿到 nil —— SDK 侧 KernelControl() 返回 nil，
// 调用方（插件自己）必须判 nil 并如实告知用户"当前环境不支持"。
func (r *Registry) kernelControlFor(name string) sdk.KernelControlAPI {
	r.mu.RLock()
	ctl := r.kernelCtl
	r.mu.RUnlock()
	return kernelControlForCtl(ctl, name)
}

// kernelControlForCtl 是 kernelControlFor 的**无锁内核**：给定已快照的 ctl 决定授权。
// 拆出来的原因：buildSDK 要在**一次** RLock 里取走整组依赖（见 snapshotDeps），
// 不能再回头单独取锁 —— RWMutex 不可重入，持锁再 RLock 在写者排队时会自锁。
// lazyKernelControl 是**晚绑定**的内核控制通道。
// 它不持有具体实现，只持有 registry：每次调用时按授权表重新解析。
// 这样"插件先启动、通道后注入"不会丢能力，而授权仍由
// kernelControlAllowed / kernelRestartAllowed 决定（不因晚绑定放宽）。
type lazyKernelControl struct {
	r    *Registry
	name string
}

func (l lazyKernelControl) resolve() sdk.KernelControlAPI {
	return kernelControlForCtl(l.r.currentKernelControl(), l.name)
}

func (l lazyKernelControl) RequestKernelRestart(reason string) error {
	if c := l.resolve(); c != nil {
		return c.RequestKernelRestart(reason)
	}
	return errKernelControlUnavailable
}

func (l lazyKernelControl) RequestKernelShutdown(reason string) error {
	if c := l.resolve(); c != nil {
		return c.RequestKernelShutdown(reason)
	}
	return errKernelControlUnavailable
}

// errKernelControlUnavailable 表示通道尚未注入（装配期）或本插件未获授权。
var errKernelControlUnavailable = errors.New(
	"内核控制通道不可用：未注入（装配未完成）或本插件未获授权")

// currentKernelControl 线程安全地取当前通道。
func (r *Registry) currentKernelControl() sdk.KernelControlAPI {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.kernelCtl
}

// kernelControlFor 给插件返回**晚绑定**控制通道。
// 返回非 nil 即表示"该插件按授权表**可能**有这个能力"——真正的授权仍在
// 每次调用时按 kernelControlForCtl 复核（所以晚绑定不放宽任何权限）。
func kernelControlFor(name string, r *Registry) sdk.KernelControlAPI {
	if !kernelControlAllowed[name] && !kernelRestartAllowed[name] {
		return nil
	}
	return lazyKernelControl{r: r, name: name}
}

func kernelControlForCtl(ctl sdk.KernelControlAPI, name string) sdk.KernelControlAPI {
	if ctl == nil {
		return nil
	}
	if kernelControlAllowed[name] {
		return ctl
	}
	if kernelRestartAllowed[name] {
		return restartOnly{full: ctl}
	}
	return nil
}

// 现在路径只剩一条，没有第二个注入点能忘。

// agentTypeRegistrarFor 给某个插件返回类型注册面（**只有内置插件能拿到**）。
// 返回 nil ⇒ 插件的 `s.AgentTypes().Register(...)` 会响亮失败
// （`errAgentTypeUnavailable`），而不是静默成功。
func (r *Registry) agentTypeRegistrarFor(pluginName string) (sdk.AgentTypeRegistrar, sdk.AgentTypeUnregistrar) {
	r.mu.RLock()
	evBus := r.evBus
	r.mu.RUnlock()
	// 没有总线 ⇒ 无法把声明推到内核（事件是内核模块之间唯一的通道，docs §9.4）。
	// 不加"退回直连"的旁路：那会在装配出错时让插件自认注册成功。
	if evBus == nil {
		return nil, nil
	}
	// ★ 运行期事实：只有内置插件（线程化、同地址空间）能携带 Go 函数值。
	if !r.IsBuiltinPlugin(pluginName) {
		return nil, nil
	}
	// ★ 闭包化身份 + **经 eventbus 推送**：
	//	「插件只是把对应的回调与每个事件对应的处理函数注册进去作为一个
	//	  参数结构体传给 sdk 接口，**由 plghost 通过 eventbus 推到内核**，
	//	  内核再按照契约组装，而不是直接引用 agent 包」
	// 所以这里**不直接调组装器**：组装归内核模块（kernelmod/agenttype），
	// 本注册表只负责"以插件身份把声明发出去"。插件名在这里绑定
	// （插件不能冒充别的插件）。
	// plghost 把调用打包成事件推出去。
	send := func(def sdk.AgentTypeDef) error {
		return evBus.PublishAs(model.Publisher{Name: pluginName}, &model.Event{
			Type:   "agent.type.register",
			Source: "plugin/" + pluginName,
			Payload: map[string]interface{}{
				// 键名与 `registry.EventPayloadKey`（"descriptor"）一致；
				// 本包不能 import agent/registry（那边已依赖本包，会成环）。
				"plugin":     pluginName,
				"descriptor": def,
			},
		})
	}
	// 撤销同样发事件（存活实例由内核查，本包不持实例表）。
	revoke := func(typeName string) error {
		return evBus.PublishAs(model.Publisher{Name: pluginName}, &model.Event{
			Type:   "agent.type.unregister",
			Source: "plugin/" + pluginName,
			Payload: map[string]interface{}{
				"plugin": pluginName,
				"type":   typeName,
			},
		})
	}
	return send, revoke
}

func (r *Registry) SetToolRegistrar(fn sdk.ToolRegistrar) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.regTool = fn
}
func (r *Registry) SetStageRegistrar(fn sdk.StageRegistrar) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.regStage = fn
}
func (r *Registry) SetAPIRegistrar(fn sdk.APIRegistrar) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.regAPI = fn
}
func (r *Registry) SetToolCleaner(tc PluginToolCleaner) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.toolCleaner = tc
}
func (r *Registry) SetStatusProvider(sp sdk.StatusAPI) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.status = sp
}
func (r *Registry) SetSupervisor(sup sdk.SupervisorAPI) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sup = sup
}
func (r *Registry) SetTracker(trk *tracker.Tracker) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.trk = trk
}
func (r *Registry) SetConfig(cfg *types.Config) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg = cfg
}
func (r *Registry) SetStageHost(sh sdk.ToolSource) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stageHost = sh
}

// SetDeviceAuthQuery 注入"设备是否已授权"的查询（D4）。
// 由 bootstrap 在 agent 构造完成后调用。
func (r *Registry) SetDeviceAuthQuery(fn func(deviceID string) bool) {
	r.mu.Lock()
	r.deviceAuth = fn
	r.mu.Unlock()
	sdk.SetDeviceAuthQuery(fn)
}

// SetLoadAllowlist 限制 Load 仅装载指定插件名（failback 受限启动用）。
// 空/未设置 = 装载全部。违反白名单的插件（含已注册工厂）一律跳过。
func (r *Registry) SetLoadAllowlist(names []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.allowlist = nil
	if len(names) == 0 {
		return
	}
	r.allowlist = make(map[string]bool, len(names))
	for _, n := range names {
		r.allowlist[strings.TrimSpace(n)] = true
	}
}

func (r *Registry) allowlistAllows(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.allowlist == nil {
		return true
	}
	return r.allowlist[name]
}

// ─────────────────── per-agent 授权表（插件级 / 工具级三档） ───────────────────
// ## 为什么在**真实 plghost** 里
// 授权是「某个插件对某个实例可不可用」的事实，而"有哪些插件"的事实只在
// 这里。拆到另一个模块就要维护两份插件清单，两份迟早不一致。
// ## 为什么一把锁够
// 只有**被选为主 agent 的实例**会调 admin_child（`registry.Meta.MayOffload`
// 只给了 mainagent），所以写者唯一；其余全是读者。`r.mu` 已存在，授权表
// 与插件表共用它即可。
// ## 与 SetLoadAllowlist 的区别（不要混）
//	SetLoadAllowlist  = "允许**加载**哪些插件"（failback 受限启动，全局、持久）
//	SetGrant          = "某个**实例**能用哪些插件/工具"（运行期、per-agent）
// 两者方向不同：前者决定进程里有没有这个插件，后者决定实例看不看得见它。

// SetGrant 写入（或替换）某实例的授权声明。
// 空 Grant（三档全空）合法 = 不裁剪。实例销毁时应调 ClearGrant 清掉，
// 否则表里会积累已消失实例的记录。
func (r *Registry) SetGrant(agentID string, g Grant) {
	if r == nil || agentID == "" {
		return
	}
	r.mu.Lock()
	if r.grants == nil {
		r.grants = map[string]*Grant{}
	}
	gc := g
	r.grants[agentID] = &gc
	r.mu.Unlock()
	logIfErr("保存授权表", r.saveGrants())
	r.publishGrantUpdate(agentID)
}

// ClearGrant 删除某实例的授权（实例销毁时调用）。
func (r *Registry) ClearGrant(agentID string) {
	defer func() { logIfErr("保存授权表", r.saveGrants()) }()
	if r == nil || agentID == "" {
		return
	}
	r.mu.Lock()
	delete(r.grants, agentID)
	r.mu.Unlock()
	r.publishGrantUpdate(agentID)
}

// publishGrantUpdate 发布"某实例的可见面变了"（订阅者据此重拉虚拟管理器）。
// ★ 为什么走总线而不是直接调各实例：plghost 不认识 agent 类型、也不该认识。
//
//	事件是既有职责链（与 skill_detected / tools_ready 同一套），
//	基座订阅、自己重算 —— 归属清晰，加新类型零接线。
//
// agentID 为空表示"全部实例都要重算"（插件加载/卸载这类全局变化）。
func (r *Registry) publishGrantUpdate(agentID string) {
	r.publishPluginsChanged(agentID, "grant", "")
}

// publishPluginsChanged 是插件可见面变化的**唯一发布口**。
// 插件生命周期（加载/卸载/重载/崩溃/启停）与授权变更都从这里走：
// 对实例而言后果一致 —— 它看到的表要重算。
func (r *Registry) publishPluginsChanged(agentID, reason, pluginName string) {
	if r == nil {
		return
	}
	r.mu.RLock()
	bus := r.evBus
	r.mu.RUnlock()
	if bus == nil {
		return // 未装配总线（单测/裸装配）：不发布，不是错误
	}
	payload := map[string]interface{}{"reason": reason}
	if agentID != "" {
		payload["agent_id"] = agentID
	}
	if pluginName != "" {
		payload["plugin"] = pluginName
	}
	bus.Publish(&model.Event{
		Type:      events.EventPluginsChanged,
		Payload:   payload,
		Timestamp: time.Now().Unix(),
	})
}

// GrantOf 返回某实例的授权声明（不存在 ⇒ 零值 + false）。
// 唯一事实源是 `r.grants`（由 `SetGrant` / `ClearGrant` 写，创建期由`registry.Instantiate` 经窄接口转交六档授权）。
func (r *Registry) GrantOf(agentID string) (Grant, bool) {
	if r == nil || agentID == "" {
		return Grant{}, false
	}
	r.mu.RLock()
	g, ok := r.grants[agentID]
	var rt Grant
	if ok && g != nil {
		rt = *g
	}
	r.mu.RUnlock()

	return rt, ok
}

func (r *Registry) RegisterNative(name string, factory NativeFactory) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.factories[name] = factory
	globalFactories.Store(name, factory)
}

type channelDevice struct {
	name    string
	desc    string
	caps    agentIO.OutputCapability
	handler sdk.ToolHandler
	chDef   agentIO.ChannelDef
}

func (d *channelDevice) Name() string                                 { return d.name }
func (d *channelDevice) Type() agentIO.DeviceType                     { return agentIO.DeviceOutput }
func (d *channelDevice) Description() string                          { return d.desc }
func (d *channelDevice) Start() error                                 { return nil }
func (d *channelDevice) Stop() error                                  { return nil }
func (d *channelDevice) OutputCapabilities() agentIO.OutputCapability { return d.caps }
func (d *channelDevice) Tools() []agentIO.ToolDef                     { return nil }
func (d *channelDevice) Execute(tool string, args map[string]interface{}) (interface{}, error) {
	return d.handler(args)
}
func (d *channelDevice) ChannelDef() agentIO.ChannelDef { return d.chDef }

// sdkDeps 是 buildSDK 所需依赖的**一致性快照**（KERNEL-REGISTRY-SETLOCK）。
type sdkDeps struct {
	plgDir         string
	dataDir        string
	cfgReg         *internalConfig.ConfigRegistry
	iom            *agentIO.IOManager
	evBus          kernelapi.EventBus
	mgr            *agentProvider.ProviderManager
	lua            *luaVM.VM
	baseKey        string
	regTool        sdk.ToolRegistrar
	regStage       sdk.StageRegistrar
	regAPI         sdk.APIRegistrar
	status         sdk.StatusAPI
	multimodal     kernelapi.MultimodalSpace
	sup            sdk.SupervisorAPI
	trk            *tracker.Tracker
	cfg            *types.Config
	stageHost      sdk.ToolSource
	kernelCtl      sdk.KernelControlAPI
	secretStore    *security.Store
	securityRT     *security.Runtime
	sudoRT         SudoBridge
	askRT          AskBridge
	promptSections *promptsec.Registry
	skillReg       kernelapi.SkillRegistry
	skillViews     func(agentID string) kernelapi.SkillHost
}

// snapshotDeps 在一次 RLock 内取走 buildSDK 需要的全部依赖。
func (r *Registry) snapshotDeps() sdkDeps {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return sdkDeps{
		plgDir:         r.plgDir,
		dataDir:        r.dataDir,
		cfgReg:         r.cfgReg,
		iom:            r.iom,
		evBus:          r.evBus,
		mgr:            r.mgr,
		lua:            r.lua,
		baseKey:        r.baseKey,
		regTool:        r.toolRegistrar(),
		regStage:       r.stageRegistrar(),
		regAPI:         r.regAPI,
		status:         r.status,
		multimodal:     r.multimodal,
		sup:            r.sup,
		trk:            r.trk,
		cfg:            r.cfg,
		stageHost:      r.stageSource(),
		kernelCtl:      r.kernelCtl,
		secretStore:    r.secretStore,
		securityRT:     r.securityRT,
		sudoRT:         r.sudoRT,
		askRT:          r.askRT,
		promptSections: r.promptSections,
		skillReg:       r.skillReg,
		skillViews:     r.skillViews,
	}
}

// ioManagerOrNil 返回当前 IOManager 快照（无则 nil）。
func (r *Registry) toolRegistrar() sdk.ToolRegistrar {
	if r == nil || r.tools == nil {
		return nil
	}
	return r.tools.RegisterTool
}

// stageRegistrar 返回本 plghost 的阶段注册函数（阶段管道归 plghost 内建）。
func (r *Registry) stageRegistrar() sdk.StageRegistrar {
	if r == nil || r.stages == nil {
		return nil
	}
	return r.stages.RegisterStage
}

// stageSource 返回 SDK 的 ToolSource —— 那是**工具表**（名字/schema/handler），
// 不是阶段管道。历史上 SDK 把"工具查询/执行"叫 stageHost，名字沿用。
func (r *Registry) stageSource() sdk.ToolSource {
	if r == nil {
		return nil
	}
	return r.tools
}

// ToolRegistry 返回本 plghost 内建的工具表（device 从中取工具面裁表）。
func (r *Registry) ToolRegistry() *kit.ToolRegistry {
	if r == nil {
		return nil
	}
	return r.tools
}

// StageHost 返回本 plghost 内建的阶段管道（device 派生虚拟 stagehost）。
func (r *Registry) StageHost() *kit.StageHostType {
	if r == nil {
		return nil
	}
	return r.stages
}

// PromptSections 返回本 plghost 内建的插件声明式提示词段注册表
// （plugin-host 按 FacPromptSections 提供；基座与 SDK 都从设施取）。
func (r *Registry) PromptSections() *promptsec.Registry {
	if r == nil {
		return nil
	}
	return r.promptSections
}

func (r *Registry) ioManagerOrNil() *agentIO.IOManager {
	r.mu.RLock()
	iom := r.iom
	r.mu.RUnlock()
	return iom
}

// pluginDirOrEmpty / cfgRegistryOrNil / toolCleanerOrNil / stageHostOrNil
// 是其余读点的同款访问器。集中在这里，避免各处自己拼锁走样。
func (r *Registry) pluginDirOrEmpty() string {
	r.mu.RLock()
	dir := r.plgDir
	r.mu.RUnlock()
	return dir
}

func (r *Registry) cfgRegistryOrNil() *internalConfig.ConfigRegistry {
	r.mu.RLock()
	cfgReg := r.cfgReg
	r.mu.RUnlock()
	return cfgReg
}

func (r *Registry) toolCleanerOrNil() PluginToolCleaner {
	r.mu.RLock()
	tc := r.toolCleaner
	r.mu.RUnlock()
	if tc != nil {
		return tc
	}
	// 默认：工具表本身实现 PluginToolCleaner（NoMemory/Cleaner 声明）。
	if r != nil {
		if cl, ok := any(r.tools).(PluginToolCleaner); ok {
			return cl
		}
	}
	return tc
}

func (r *Registry) eventBusOrNil() kernelapi.EventBus {
	r.mu.RLock()
	bus := r.evBus
	r.mu.RUnlock()
	return bus
}

func (r *Registry) stageHostOrNil() sdk.ToolSource {
	r.mu.RLock()
	sh := r.stageHost
	r.mu.RUnlock()
	return sh
}

func sudoProviderAPI(name string, rt SudoBridge) pubsdk.SudoAPI {
	if rt == nil {
		return nil
	}
	return pubsdk.NewSudoAPIWithPassword(name, func(requestID string, decision pubsdk.SudoDecision) error {
		return rt.Resolve(name, requestID, decision)
	}, func(args map[string]interface{}, item string) (string, error) {
		if pw := rt.Password(); pw != "" {
			return pw, nil
		}
		return "", fmt.Errorf("core.sudo.password is not configured")
	})
}

func sudoRequireRegistrar(name string, rt SudoBridge) sdk.SudoRequireRegistrar {
	if rt == nil {
		return nil
	}
	return func(item string, def pubsdk.SudoRequireDef) error {
		return rt.RegisterRequire(name, item, def)
	}
}

func askProviderAPI(name string, rt AskBridge) pubsdk.AskAPI {
	if rt == nil {
		return nil
	}
	return pubsdk.NewAskAPI(name, func(requestID string, answer pubsdk.AskAnswer) error {
		return rt.Resolve(name, requestID, answer)
	})
}

func (r *Registry) buildSDK(name string) *sdk.PluginSDK {
	// ★ 依赖快照。
	// 为什么必须**一次取齐**而不是用 r.xxx 逐个裸读：
	// 这批字段由 Set* 在装配期注入，而 buildSDK 在插件加载时同理并发执行；
	// 每个 r.xxx 各自裸读 = 每个都是一处数据竞争。
	// 为什么不在整个 buildSDK 外面套一把 RLock：下面的闭包（regOutput 等）
	// 只在**插件 Start 期间**才被调用，而 Start 本身可能在持锁区外跑很久；
	// 持着 registry 读锁跨用户代码要冒死锁风险（插件回调进内核注册面）。
	// 所以取到快照就立刻放锁，闭包里再用访问器晚绑定。
	deps := r.snapshotDeps()

	// 插件自己的安装目录：rawfile 资源与可写工作目录都挂在它下面。
	pluginDir := filepath.Join(deps.plgDir, name)

	sett := sdk.NewSettings(name, deps.cfgReg)
	if sd, ok := sett.(interface{ SetDataDir(string) }); ok {
		// 插件专属数据目录：<data>/plugin_data/<name>，保证存在
		dir := filepath.Join(deps.dataDir, "plugin_data", name)
		os.MkdirAll(dir, 0755)
		sd.SetDataDir(dir)
	}

	regTool := deps.regTool
	if regTool == nil {
		regTool = func(toolName string, def sdk.ToolDef, handler sdk.ToolHandler) error {
			return nil
		}
	}
	regStage := deps.regStage
	if regStage == nil {
		regStage = func(stage sdk.Stage, handler sdk.StageHandler) {}
	}
	// stage handler 注册时带上归属插件名，使卸载/崩溃时能成组摘除。
	// StageHost 实现了 RegisterStageFor；其他实现（测试替身）退回无归属注册。
	if h, ok := stageRegistrarForSource(deps.stageHost); ok {
		regStage = func(stage sdk.Stage, handler sdk.StageHandler) {
			h(name, stage, handler)
		}
	}
	regAPI := deps.regAPI
	if regAPI == nil {
		regAPI = func(name string) error { return nil }
	}

	// 子 agent 类型注册面：按**插件名**决定给不给（只有内置插件能携带 Go 函数值）。
	agentTypeReg, agentTypeUnreg := r.agentTypeRegistrarFor(name)

	// ★ 下面三个注册回调**只记录声明**，不动 IOManager：
	//   「把 iomanager 持有的插件相关逻辑还给 plghost，iomanager 只是面向
	//     plghost 的虚拟插件管理器的部分高层抽象（由 device 负责）」
	// 所以 plghost 记"插件注册了什么"（ChannelDecl），device 经**虚拟插件管理器对象**拉这份声明，自己往 IOManager 建表。
	regOutput := func(chName string, caps int, desc string, def sdk.ChannelDef, handler sdk.ToolHandler) error {
		// ★ Def.Realtime ⇒ 补上 CapRT 位（SDK 声明 → 内核能力位）。
		outCaps := agentIO.OutputCapability(caps)
		if def.Realtime {
			outCaps |= agentIO.CapRT
		}
		r.noteDecl(ChannelDecl{
			Plugin: name, Name: chName, Output: true,
			Caps: outCaps, Desc: desc,
			Def: agentIO.ChannelDef(def), Handler: handler,
		})
		// **兼容网**：插件常只用 RegisterOutputChannel 声明（却用同名注入输入，
		// 例 cli）。补一条同名入站声明 —— 否则"把 inputch 划给驻留子"会失败
		r.noteDeclIfAbsent(ChannelDecl{
			Plugin: name, Name: chName, Output: false,
			Def: agentIO.ChannelDef(def),
		})
		return nil
	}

	regOutputUnreg := func(chName string) error {
		r.forgetChannel(name, chName)
		return nil
	}

	// regChannel：**完整设备声明**（替代 SDK 直接 iom.RegisterDevice）。
	// ★ 只记声明，不碰 IOManager —— 与 regOutput/regInput 同一条纪律。
	regChannel := func(chName string, dev agentIO.Device) error {
		if dev == nil {
			return fmt.Errorf("regchannel: nil device")
		}
		r.noteDecl(ChannelDecl{
			Plugin: name, Name: chName, Output: true,
			Caps: dev.OutputCapabilities(), Desc: dev.Description(),
			Def: dev.ChannelDef(), Dev: dev,
		})
		return nil
	}
	regChannelUnreg := func(chName string) {
		r.forgetChannel(name, chName)
	}

	regInput := func(chName string, def sdk.ChannelDef) error {
		r.noteDecl(ChannelDecl{
			Plugin: name, Name: chName, Output: false,
			Def: agentIO.ChannelDef(def),
		})
		return nil
	}

	return sdk.New(name, sdk.SDKConfig{
		IOManager: deps.iom,
		EventBus:  deps.evBus,
		// 块自带负载（媒体字节在块的 Data），不再需要独立的媒体存储句柄。
		// 插件名仅用于日志溯源（哪个插件写的块）。
		Multimodal: deps.multimodal,
		// ★ 记忆面无（docs §12.1）：插件要么走 agent 的 graph_* 工具，
		//   要么按公开路径规则自己开 SQLite 只读。
		LLM:      sdk.NewLLM(deps.mgr, deps.cfgReg, deps.lua, deps.baseKey),
		Settings: sett,
		// ★ 变量库：桥接到**注入的** Store（不另建存储）。
		// 内核未启用安全模块时为 nil ⇒ Available()==false（不是 nil API）。
		Secrets:         sdk.NewSecretsAPI(deps.secretStore, codecOf(deps.securityRT)),
		SecurityRuntime: deps.securityRT,
		PromptSections:  deps.promptSections,
		// ★ 策略声明面：插件**声明**档位（qq.owner / qq.guest…），
		// 判定仍在内核 security.Runtime。Owner 由内核用真实插件名填，
		// 插件无法伪造身份（见 internal/sdk/security_impl.go）。
		Security: sdk.NewSecurityAPI(name, deps.securityRT),
		// ★ 随包资源：读 <插件目录>/rawfile/，可写目录 <插件目录>/work/。
		// 内置插件（无独立目录）拿到的路径不存在，Read 会明确报错 ——
		// 那是对的：它们本来就没有随包资源。
		RawFiles: sdk.NewRawFilesAPI(pluginDir),
		RegTool:  regTool,
		RegStage: regStage,
		// ★ 子 agent 类型注册面：**只有内置插件**拿得到非 nil
		//   （IsBuiltinPlugin 是运行期事实，静态策略表表达不了）。
		RegAgentType:      agentTypeReg,
		RegAgentTypeUnreg: agentTypeUnreg,
		RegAPI:            regAPI,
		RegChannel:        regChannel,
		RegChannelUnreg:   regChannelUnreg,
		RegOutput:         regOutput,
		RegOutputUnreg:    regOutputUnreg,
		RegInput:          regInput,
		PluginMgr:         r,
		// ★ SourceVis 是**实例级**询问口（§7.2）：插件按调用方身份问
		//   "那个实例看得见哪些插件"，自己不判。
		SourceVis: r,
		// ★ 晚绑定。
		// 依赖图保证不了"main 里某一行先于插件启动"，所以不能靠调整顺序，
		// 只能让插件拿到**解析器**：调用那一刻再取真实通道。
		KernelControl: kernelControlFor(name, r),

		Status:     deps.status,
		Supervisor: deps.sup,
		Adapter:    sdk.NewAdapter(deps.lua),
		Tracker:    deps.trk,
		Config:     sdk.NewConfig(deps.cfg),
		Tool:       sdk.NewTool(deps.stageHost, deps.iom),
		// ★ skill 服务：真实事实面 + 按调用方派生虚拟视图（晚绑定 device）。
		SkillRegistry:  deps.skillReg,
		SkillViews:     deps.skillViews,
		Sudo:           sudoProviderAPI(name, deps.sudoRT),
		RegSudoRequire: sudoRequireRegistrar(name, deps.sudoRT),
		Ask:            askProviderAPI(name, deps.askRT),
	})
}

func (r *Registry) Load(dir string) error {
	if dir == "" {
		dir = r.pluginDirOrEmpty()
	}
	os.MkdirAll(dir, 0755)

	// 1) 扫描已有目录
	loaded := map[string]bool{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			os.MkdirAll(dir, 0755)
			return nil
		}
		return err
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !r.allowlistAllows(name) {
			continue
		}
		plgDir := filepath.Join(dir, name)
		if r.loadOne(plgDir, name) {
			loaded[name] = true
		}
	}

	// 2) 对已注册但尚无目录的工厂，创建目录并加载
	r.mu.RLock()
	allFactories := make(map[string]NativeFactory)
	for name, f := range r.factories {
		allFactories[name] = f
	}
	r.mu.RUnlock()

	globalFactories.Range(func(key, val interface{}) bool {
		name := key.(string)
		if _, ok := allFactories[name]; !ok {
			allFactories[name] = val.(NativeFactory)
		}
		return true
	})

	for name, factory := range allFactories {
		if loaded[name] {
			continue
		}
		if !r.allowlistAllows(name) {
			continue
		}
		if r.isDisabled(name) {
			log.Printf("[plugin] %s is disabled, skipping", name)
			r.mu.Lock()
			r.knownDisabled[name] = true
			r.mu.Unlock()
			continue
		}
		plgDir := filepath.Join(dir, name)
		os.MkdirAll(plgDir, 0755)

		cfg := r.readConfig(plgDir)
		p, err := factory(name, cfg)
		if err != nil {
			log.Printf("[plugin] factory %s: %v", name, err)
			continue
		}
		if p == nil {
			continue
		}

		plgSDK := r.buildSDK(name)
		if err := p.Start(plgSDK); err != nil {
			log.Printf("[plugin] start %s: %v", name, err)
			continue
		}

		r.mu.Lock()
		r.plugins[name] = p
		r.pluginAutoRestart[name] = plgSDK.AutoRestart()
		r.instances = append(r.instances, p)
		r.mu.Unlock()
		r.warnOutputOnlyChannels(name)
		log.Printf("[plugin] loaded: %s", name)
		r.registerPluginSkills(name, plgDir, p)
	}

	return nil
}

func (r *Registry) isDisabled(name string) bool {
	cfgReg := r.cfgRegistryOrNil()
	if cfgReg == nil {
		return false
	}
	return cfgReg.IsPluginDisabled(name)
}

// pluginEntryHash 计算插件入口文件的 SHA256，用于增量重载对比。
// 无入口文件（内置纯工厂插件）返回空字符串（始终视为已加载）。
// plugin.bin 排在最前：与 detectEntryKind 保持一致的优先级，迁移期间同目录
// 两种产物共存时以子进程产物为准。
func pluginEntryHash(plgDir string) string {
	for _, candidate := range []string{binEntry, luaEntry, skillEntry} {
		path := filepath.Join(plgDir, candidate)
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
			sum := sha256.Sum256(data)
			return hex.EncodeToString(sum[:])
		}
	}
	return ""
}

// maybeAutoDisableIncompatible 在内核/插件版本不兼容时**持久禁用**该插件。
// ## 为什么需要它（OTA 场景）
// 内核升级只换二进制（不重编插件）。换完之后，用旧 SDK 编的插件会在握手
// 时被判主版本不匹配而启动失败。若只是 `log.Printf` 后返回 false：
//
//	· 每次重启都重试一遍、失败一遍，日志反复刷；
//	· 用户在界面上只看到"插件不见了"，必须翻日志才知道为什么；
//	· 没有任何地方告诉用户"该重编还是该卸载"。
//
// 所以这里把它**持久禁用**并**写下原因**，让展示层能直接说清楚。
// ## 为什么只认"版本不兼容"这一类
// 其它启动失败（端口被占、配置缺失、插件崩溃）都是**可能自愈**的临时或环境问题。
// 返回 true 表示已写入持久禁用。
func (r *Registry) maybeAutoDisableIncompatible(name string, err error) bool {
	if err == nil || !isVersionIncompatibleErr(err) {
		return false
	}
	cfgReg := r.cfgRegistryOrNil()
	if cfgReg == nil {
		return false
	}
	reason := formatIncompatibleReason(err)
	if e := cfgReg.AddDisabledPluginWithReason(name, "kernel", reason); e != nil {
		log.Printf("[plugin] auto-disable %s failed: %v", name, e)
		return false
	}
	r.mu.Lock()
	r.knownDisabled[name] = true
	r.mu.Unlock()
	// 用 Info 而不是 Printf：这是**状态变更**，不是过程日志。
	log.Printf("[plugin] AUTO-DISABLED %s: %s (written to disabled config, persisted across restarts; recompile plugin or enable manually to recover)",
		name, reason)
	return true
}

// isVersionIncompatibleErr 判定错误是否为"主版本不匹配"。
// 判定标准用错误文案里的稳定片段，而不是新引入错误类型：握手错误从
// proc 包穿过多层包装传上来，改成类型化错误要动 process.go 的返回契约，
// 而那些错误同时被别的调用方消费。这里只做**窄**判定——认不出就不自动禁用，
// 保持"反复重试但可自愈"的既有行为。
func isVersionIncompatibleErr(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "主版本不匹配")
}

// formatIncompatibleReason 把握手错误压成一句可展示的原因。
func formatIncompatibleReason(err error) string {
	return "与内核版本不兼容：" + strings.TrimSpace(err.Error())
}

func (r *Registry) loadOne(plgDir, name string) bool {
	if r.isDisabled(name) {
		log.Printf("[plugin] %s is disabled, skipping", name)
		r.mu.Lock()
		r.knownDisabled[name] = true
		r.mu.Unlock()
		return false
	}
	// ② 运行态关闭门（设计 §2.6.7.3）。
	// 与上面的持久禁用门**分开**：持久禁用由"启用"清除，运行态关闭由
	// "启动"清除。复用一个门就会让"临时关一下"变成"以后都不自启"。
	// 注意这一条也挡住 loadPlugins 的启动扫描 —— 若插件在启动前就被
	// 运行态关闭（理论上不会，但保持语义一致），它不该被拉起。
	if r.isRuntimeStopped(name) {
		log.Printf("[plugin] %s is runtime-stopped, skipping load", name)
		return false
	}

	// 1) 查找工厂（init 自注册或 RegisterNative）
	r.mu.RLock()
	factory, hasFactory := r.factories[name]
	r.mu.RUnlock()
	if !hasFactory {
		v, ok := globalFactories.Load(name)
		if ok {
			factory = v.(NativeFactory)
			hasFactory = true
		}
	}

	var plg sdk.Plugin

	// 读取 plugin.json 以获取插件显示名称元数据（主要用于外部插件）
	if mft := readManifest(plgDir); mft != nil {
		if mft.NameZh != "" || mft.NameEn != "" {
			RegisterPluginMeta(name, mft.NameZh, mft.NameEn)
		}
	}

	if hasFactory {
		cfg := r.readConfig(plgDir)
		p, err := factory(name, cfg)
		if err != nil {
			log.Printf("[plugin] factory %s: %v", name, err)
			return false
		}
		if p == nil {
			return false
		}
		plg = p
	} else {
		// 2) 无工厂，尝试动态加载 .so / .lua
		dynCfg := r.readConfig(plgDir)
		p, err := r.tryDynamic(plgDir, name, dynCfg)
		if err != nil {
			log.Printf("[plugin] dynamic %s: %v", name, err)
		}
		if p == nil {
			return false
		}
		plg = p
	}

	plgSDK := r.buildSDK(name)
	if err := plg.Start(plgSDK); err != nil {
		log.Printf("[plugin] start %s: %v", name, err)
		r.maybeAutoDisableIncompatible(name, err)
		return false
	}

	r.mu.Lock()
	r.plugins[name] = plg
	r.pluginAutoRestart[name] = plgSDK.AutoRestart()
	r.sdkRefs[name] = plgSDK
	r.instances = append(r.instances, plg)
	r.warnOutputOnlyChannels(name)
	if h := pluginEntryHash(plgDir); h != "" {
		r.pluginHashes[name] = h
	} else {
		delete(r.pluginHashes, name)
	}
	r.mu.Unlock()
	log.Printf("[plugin] loaded: %s", name)

	// 随包 SKILL 与插件同生：加载成功才登记到内核 skill 模块。
	// 内核主动拉取内置插件声明（SkillDeclProvider）+ 扫描 <plgDir>/skill/*。
	r.registerPluginSkills(name, plgDir, plg)
	return true
}

// SkillDeclProvider 是内置插件的可选接口：编译进二进制的插件没有磁盘包目录（
// 其 plgDir 为空），skill 正文 embed 在插件里。实现本接口即可，内核在 loadOne
// 成功后**主动拉取**并登记给 skill 模块（无需插件在 Start 里推，也不经 skillmgr）。
type SkillDeclProvider interface {
	// BuiltinSkills 返回 skill 名 → SKILL.md 全文。
	BuiltinSkills() map[string]string
}

// registerPluginSkills 在插件加载成功后登记其自带 skill。
// 两条路径均**由内核发起**（插件不自推）：
//   - ① 内置插件实现 SkillDeclProvider ⇒ 内核主动拉取内嵌正文；
//   - ② 磁盘插件包 ⇒ 内核扫描 <plgDir>/skill/*。
//
// 生命周期：detachPlugin 统一 RemoveOwner，不再依赖事件与延迟重扫。
func (r *Registry) registerPluginSkills(name, plgDir string, plg sdk.Plugin) {
	reg := r.skillRegistryNow()
	if reg == nil {
		return
	}
	// ① 内置插件内嵌 skill（内核拉取）。
	if prov, ok := plg.(SkillDeclProvider); ok {
		skills := prov.BuiltinSkills()
		names := make([]string, 0, len(skills))
		for sn := range skills {
			names = append(names, sn)
		}
		sort.Strings(names)
		for _, sn := range names {
			body := skills[sn]
			if strings.TrimSpace(body) == "" {
				log.Printf("[plugin] %s: builtin skill %q has empty body, skipping", name, sn)
				continue
			}
			if err := reg.RegisterPluginSkill(name, kernelapi.SkillDecl{Name: sn, Content: body}); err != nil {
				log.Printf("[plugin] %s: register builtin skill %q failed: %v", name, sn, err)
			}
		}
	}
	if strings.TrimSpace(plgDir) == "" {
		return
	}
	// ② 磁盘插件包 skill/ 目录。
	root := filepath.Join(plgDir, "skill")
	entries, err := os.ReadDir(root)
	if err != nil {
		return // 没有 skill/ 目录是常态
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || !e.IsDir() {
			continue
		}
		path := filepath.Join(root, e.Name())
		if !dirLooksLikeSkill(path) {
			log.Printf("[plugin] %s: %s missing SKILL.md or skill.json, skipping skill registration", name, path)
			continue
		}
		if err := reg.RegisterPluginSkill(name, kernelapi.SkillDecl{Path: path}); err != nil {
			log.Printf("[plugin] %s: register skill %s failed: %v", name, path, err)
		}
	}
}

// RegisterInstalledPluginSkills pre-registers skill/ directories of installed
// (non-disabled) plugin packages, independent of whether the plugin is loaded.
// Skill text itself can tell the model to call plugin_start first.
func (r *Registry) RegisterInstalledPluginSkills(dir string, isDisabled func(string) bool) int {
	if r == nil || strings.TrimSpace(dir) == "" {
		return 0
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	before := 0
	if sk := r.skillRegistryNow(); sk != nil {
		before = len(sk.ListAll())
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		name := e.Name()
		if isDisabled != nil && isDisabled(name) {
			continue
		}
		r.registerPluginSkills(name, filepath.Join(dir, name), nil)
	}
	after := 0
	if sk := r.skillRegistryNow(); sk != nil {
		after = len(sk.ListAll())
	}
	return after - before
}

// removePluginSkills removes skills owned by a permanently disabled/uninstalled plugin.
func (r *Registry) removePluginSkills(name string) {
	if r == nil || name == "" {
		return
	}
	if sk := r.skillRegistryNow(); sk != nil {
		sk.RemoveOwner(name)
	}
}

// dirLooksLikeSkill 粗判目录是否含 SKILL.md / skill.json（与 skill 模块口径一致，
// 但不复制它的排除逻辑：sidecar / OC plugin 由 skill 模块的判定器精判）。
func dirLooksLikeSkill(dir string) bool {
	for _, f := range []string{"SKILL.md", "skill.json"} {
		if st, err := os.Stat(filepath.Join(dir, f)); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// runStopHandlers 执行插件注册的停止清理回调（SDK 层），须在调用插件 Stop() 之前执行。
func (r *Registry) runStopHandlers(name string) {
	if sdk, ok := r.sdkRefs[name]; ok {
		sdk.RunStopHandlers()
	}
}

// stageRegistrarFor 取带归属的 stage 注册入口。
// r.regStage 是 cmd/homed 注入的闭包（无插件名参数），而 stageHost 本体同时
// 以 sdk.ToolSource 存在 r.stageHost 上。能取到 RegisterStageFor 时就直接用它，
// 否则退回无归属注册（测试替身、旧集成方）。
func (r *Registry) stageRegistrarFor() (func(plugin string, stage sdk.Stage, handler sdk.StageHandler), bool) {
	r.mu.RLock()
	sh := r.stageHost
	r.mu.RUnlock()
	return stageRegistrarForSource(sh)
}

// stageRegistrarForSource 是 stageRegistrarFor 的无锁内核（同样为了快照后复用）。
func stageRegistrarForSource(sh sdk.ToolSource) (func(plugin string, stage sdk.Stage, handler sdk.StageHandler), bool) {
	if sh == nil {
		return nil, false
	}
	if h, ok := sh.(interface {
		RegisterStageFor(plugin string, stage sdk.Stage, handler sdk.StageHandler)
	}); ok {
		return h.RegisterStageFor, true
	}
	return nil, false
}

// warnOutputOnlyChannels 在插件 Start 结束后，报告"只声明了出站、没有入站声明"的通道。
// 为什么放在 Start 之后：声明顺序自由（先出站后入站很常见），注册时刻的状态
// 判不出意图。这里看的是**插件最终声明了什么**，因此不会误报 qq 这种写法。
// 注：这类通道内核已兜底登记 inputch（功能可用），告警只是提醒插件作者把意图写明。
func (r *Registry) warnOutputOnlyChannels(plugin string) {
	r.channelsMu.Lock()
	set := r.pluginChannels[plugin]
	var only []string
	if set != nil {
		for ch := range set.outputs {
			if _, ok := set.inputs[ch]; !ok {
				only = append(only, ch)
			}
		}
	}
	r.channelsMu.Unlock()
	sort.Strings(only)
	for _, ch := range only {
		log.Printf("[plugin] %s declared only outbound channel %q (no RegisterInputChannel); "+
			"kernel registered inputch as fallback, ignore if intentional", plugin, ch)
	}
}

// noteChannel 记住插件注册了哪个通道，供卸载/崩溃时摘除。
// forgetChannel 把某个通道从"本插件注册过哪些通道"的记账里摘掉（注销通道时用）。
// 不摘的话 status 的 channels 列表与 input_channels 视图会一直列着已死通道，
// 模型会以为它还在（远程设备掉线后尤其明显）。
// PluginOfChannel 返回注册某通道的插件名（未登记 ⇒ ""）。
// ★ 这是"IOManager 去插件化"的配套：
//
//	`InputChannel` 不再带 `Plugin` 字段 —— "谁注册的"是 plghost 的事实。
//	渲染/状态面要显示插件名时问这里（经虚拟插件管理器对象）。
func (r *Registry) PluginOfChannel(channel string) string {
	if r == nil || channel == "" {
		return ""
	}
	r.channelsMu.Lock()
	defer r.channelsMu.Unlock()
	for name, set := range r.pluginChannels {
		if _, ok := set.outputs[channel]; ok {
			return name
		}
		if _, ok := set.inputs[channel]; ok {
			return name
		}
	}
	return ""
}

// noteDeclIfAbsent 只在"该插件的同名入站声明还不存在"时记录（兼容网用）。
func (r *Registry) noteDeclIfAbsent(d ChannelDecl) {
	if r == nil || d.Plugin == "" || d.Name == "" {
		return
	}
	r.channelsMu.Lock()
	set := r.pluginChannels[d.Plugin]
	_, exists := ChannelDecl{}, false
	if set != nil {
		_, exists = set.inputs[d.Name]
	}
	r.channelsMu.Unlock()
	if exists {
		return
	}
	r.noteDecl(d)
}

// ChannelDecls 返回**全部通道声明**（device 经虚拟插件管理器拉取用）。
// ★ 这是 plghost → device 的**单向**数据流：plghost 只交出"插件注册了什么"，
//
//	device 拿到后自己建 IOManager 的表。plghost 不碰 IOManager。
func (r *Registry) ChannelDecls() []ChannelDecl {
	if r == nil {
		return nil
	}
	r.channelsMu.Lock()
	defer r.channelsMu.Unlock()
	out := make([]ChannelDecl, 0, 16)
	for _, set := range r.pluginChannels {
		for _, d := range set.outputs {
			out = append(out, d)
		}
		for _, d := range set.inputs {
			out = append(out, d)
		}
	}
	return out
}

// ChannelDeclsOf 返回**某个插件**注册的通道声明。
func (r *Registry) ChannelDeclsOf(plugin string) []ChannelDecl {
	if r == nil || plugin == "" {
		return nil
	}
	r.channelsMu.Lock()
	defer r.channelsMu.Unlock()
	set := r.pluginChannels[plugin]
	if set == nil {
		return nil
	}
	out := make([]ChannelDecl, 0, len(set.outputs)+len(set.inputs))
	for _, d := range set.outputs {
		out = append(out, d)
	}
	for _, d := range set.inputs {
		out = append(out, d)
	}
	return out
}

func (r *Registry) forgetChannel(plugin, channel string) {
	if plugin == "" || channel == "" {
		return
	}
	r.channelsMu.Lock()
	defer r.channelsMu.Unlock()
	set := r.pluginChannels[plugin]
	if set == nil {
		return
	}
	delete(set.outputs, channel)
	delete(set.inputs, channel)
}

func (r *Registry) noteDecl(d ChannelDecl) {
	if r == nil || d.Plugin == "" || d.Name == "" {
		return
	}
	func() {
		r.channelsMu.Lock()
		defer r.channelsMu.Unlock()
		set := r.pluginChannels[d.Plugin]
		if set == nil {
			set = &pluginChannelSet{outputs: map[string]ChannelDecl{}, inputs: map[string]ChannelDecl{}}
			r.pluginChannels[d.Plugin] = set
		}
		if d.Output {
			set.outputs[d.Name] = d
		} else {
			set.inputs[d.Name] = d
		}
	}()
	// ★ 声明变了 ⇒ 通知 device 重建 IO 表：
	//   plghost 只记声明，表由 device 拉取后自己建。
	//   锁外发（订阅方会回调 plghost 读表，锁内发会自死锁）。
	r.publishPluginsChanged("", "channel-decl", d.Plugin)
}

// releasePluginChannels 摘除插件注册过的全部 IO 通道，返回摘除的通道名。
// 必须做：不摘除则 ① 模型仍看得到 output_send__<ch> 却永远失败；
// ② 插件重启时 RegisterDevice 报 already registered，新进程的通道注不上，
// 通道永久指向已死进程的闭包。
func (r *Registry) releasePluginChannels(plugin string) []string {
	if plugin == "" {
		return nil
	}
	r.channelsMu.Lock()
	set := r.pluginChannels[plugin]
	delete(r.pluginChannels, plugin)
	r.channelsMu.Unlock()
	if set == nil {
		return nil
	}
	// ★ plghost 不再动 IOManager：只交出"这个插件注册了哪些
	//   通道"，由 device 经虚拟插件管理器拉取后自己摘表。
	var released []string
	for ch := range set.outputs {
		released = append(released, ch)
	}
	for ch := range set.inputs {
		if _, ok := set.outputs[ch]; !ok {
			released = append(released, ch)
		}
	}
	sort.Strings(released)
	return released
}

// detachPlugin 把插件在内核侧的全部注册面摸干净：工具 + stage handler + IO 通道。
// 这是「卸载一个插件」的完整含义。之前各路径（Disable/Reload/Remove/
// StopAndUnload）只调 UnregisterPluginTools，漏了 stage 与通道两项，
// 子进程崩溃路径更是三项都没做。
func (r *Registry) detachPlugin(name string) {
	if tc := r.toolCleanerOrNil(); tc != nil {
		tc.UnregisterPluginTools(name)
		if sc, ok := tc.(PluginStageCleaner); ok {
			if n := sc.UnregisterPluginStages(name); n > 0 {
				log.Printf("[plugin] %s: removed %d stage handler(s)", name, n)
			}
		}
	}
	if chans := r.releasePluginChannels(name); len(chans) > 0 {
		log.Printf("[plugin] %s: removed IO channels %v", name, chans)
		// ★ 声明摘除后必须通知 device 重建 IO 表（和 noteDecl 对称）。
		r.publishPluginsChanged("", "channel-release", name)
	}
	// 释放**反代声明**。
	// 更糟的是重载：新版插件换个 Host，旧声明不消失 ⇒ 两条都留在表里，
	// 旧 Host 那条永远 502。这类残留**没有任何退出路径**（表按插件名删，
	// 只有 Clear 能删）。
	// 与 tool/stage/channel 的摘除放同一处：它们都是"插件注册面"的一部分，
	// 漏一处就是一类静默残留。
	if n := sdk.ClearBuiltinProxyDefs(name); n > 0 {
		log.Printf("[plugin] %s: removed %d reverse-proxy declaration(s)", name, n)
	}
	// sudo 注册面清理：在途 provider 请求取消，本插件 require 触发项移除。
	r.mu.RLock()
	sudoRT := r.sudoRT
	r.mu.RUnlock()
	if sudoRT != nil {
		sudoRT.CancelProvider(name)
		sudoRT.UnregisterPluginRequires(name)
	}
	// ask 回答面清理：取消本插件 provider 的在途提问请求。
	r.mu.RLock()
	askRT := r.askRT
	r.mu.RUnlock()
	if askRT != nil {
		askRT.CancelProvider(name)
	}
	// Skills stay registered while the plugin is merely stopped/unloaded so the
	// skill index can tell the model to plugin_start it. Disable/remove paths call
	// removePluginSkills explicitly.
}

// runOnRemoveHandlers 执行插件注册的删除清理回调（SDK 层），插件 Stop() 之后、从注册表移除前执行。
func (r *Registry) runOnRemoveHandlers(name string) {
	if sdk, ok := r.sdkRefs[name]; ok {
		sdk.RunOnRemoveHandlers()
	}
}

// stopTarget 是 StopAll 并行化时的一个停止单元：插件本体 + 它的 SDK 句柄。
type stopTarget struct {
	plugin sdk.Plugin
	sdkRef *sdk.PluginSDK
}

func (r *Registry) StopAll() {
	// 关停开始即冻结自动重启：否则「Stop 触发退出 → 崩溃判定 → 重新 spawn」
	// 会在内核正在关停时把子进程又拉起来，段已拆而进程还在，直接 SIGBUS。
	r.shuttingDown.Store(true)

	// 取插件快照后**立即释放 registry 锁**，再并行停。
	// 为何必须并行：串行时最坏耗时 = Σ(每个插件) = 5s(plugin.stop 调用)+ 5s(等退出) + 2s(收割) = 12s；线上有 23 个子进程插件，即 276s，而 systemd 只给 90s ⇒ 关停必然 timed out 然后 SIGKILL。
	// 为何先释放锁：p.Stop() 会触发 markExited → onExit → ReclaimOwner，
	// 那条链要读共享内存段。持着 registry 锁并行跑，若某插件的 onExit
	// 回调需要拿 registry 锁（如摘通道），就是自死锁。
	r.mu.Lock()
	snapshot := make([]sdk.Plugin, len(r.instances))
	copy(snapshot, r.instances)
	// stop handler 挂在 PluginSDK 上（r.sdkRefs），必须**在清空 sdkRefs 之前**
	// 把 handler 跑掉 —— 否则下面并行 goroutine 里就找不到它了。
	// runStopHandlers 自己不加锁（调用方持锁），这里正是持锁状态。
	stoppers := make([]stopTarget, 0, len(snapshot))
	for _, p := range snapshot {
		if p == nil {
			continue
		}
		stoppers = append(stoppers, stopTarget{plugin: p, sdkRef: r.sdkRefs[p.Name()]})
	}
	r.plugins = make(map[string]sdk.Plugin)
	r.instances = nil
	r.pluginAutoRestart = make(map[string]bool)
	r.sdkRefs = make(map[string]*sdk.PluginSDK)
	r.mu.Unlock()

	// 并行停：每个插件一个 goroutine，等全部完成。
	// ★ 不 catch Stop 的 panic：「内置插件永远不崩溃，崩溃就说明没有达到上线标准」。
	var wg sync.WaitGroup
	for _, t := range stoppers {
		wg.Add(1)
		go func(tg stopTarget) {
			defer wg.Done()
			// stop handler（解绑通道等）必须先于 Stop：见 runStopHandlers 注释。
			if tg.sdkRef != nil {
				tg.sdkRef.RunStopHandlers()
			}
			if err := tg.plugin.Stop(); err != nil {
				log.Printf("[plugin] stop %s: %v", tg.plugin.Name(), err)
			}
		}(t)
	}
	wg.Wait()

	// 共享段在全部子进程退出后再释放：插件还持有映射时拆段，
	// 它们下一次访问就是 SIGBUS。在锁外调用：Close 不需 registry 锁，
	// 而持锁调它会与 onProcCrash 路径（子进程退出回调）产生锁序风险。
	r.closeProcHost()
}

func (r *Registry) Reload(dir string) (string, error) {
	if dir == "" {
		dir = r.pluginDirOrEmpty()
	}
	// 增量重载：扫描插件目录，对比入口文件 hash，仅 Stop+重载有变更的插件。
	// 未变更插件保持运行，避免 plgreload 触发全量 StopAll+Load 导致所有插件重复加载
	// 及内置插件(如 healthcheck)状态机错乱。
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	changed := 0
	remaining := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !r.allowlistAllows(name) {
			continue
		}
		plgDir := filepath.Join(dir, name)
		h := pluginEntryHash(plgDir)
		r.mu.RLock()
		old := r.pluginHashes[name]
		loaded := r.plugins[name] != nil
		r.mu.RUnlock()
		// 无入口文件（纯内置工厂插件）始终视为已加载；
		// 有变更或首次出现且未加载 → 需要重载。
		if !loaded {
			if r.loadOne(plgDir, name) {
				changed++
			}
			continue
		}
		if h == "" {
			remaining++
			continue
		}
		if old != h {
			if err := r.ReloadOne(name); err != nil {
				log.Printf("[plugin] reload %s: %v", name, err)
			} else {
				changed++
			}
		} else {
			remaining++
		}
	}
	return fmt.Sprintf("reloaded %d plugins, %d unchanged", changed, remaining), nil
}

// LoadOneDir 加载**单个**插件目录（供按 syncbus 分阶段启动的调度器使用）。
// 与 Load(dir) 的区别：Load 扫描整个目录并加载所有插件；
// 本方法只加载指定的那一个，让调用方（调度器）能控制**时机**。
// 复用 loadOne 的全部语义（禁用门、运行态门、工厂查找、握手超时……），
// **不绕过**任何既有机制 —— 分阶段启动不该是本设计的特权路径。
func (r *Registry) LoadOneDir(plgDir, name string) error {
	if !r.allowlistAllows(name) {
		return fmt.Errorf("plugin %s 不在本启动模式的允许清单内", name)
	}
	if r.loadOne(plgDir, name) {
		return nil
	}
	return fmt.Errorf("加载插件 %s 失败（见内核日志）", name)
}

// LoadSkipping 加载目录下**除 skip 之外**的全部插件（供分阶段启动的"兜底"路径）。
// 语义与 Load(dir) 一致，只是把交给调度器的插件排除掉（它们由调度器按
// 依赖就绪情况拉起），避免"调度器还没轮到、Load 先把它们全拉了"。
// ★ 这个排除是分阶段启动能生效的关键：若不做，Load 的全量扫描会把
// 所有插件（含声明了依赖的）立刻加载，调度器就无事可做了。
func (r *Registry) LoadSkipping(dir string, skip map[string]bool) error {
	if dir == "" {
		dir = r.pluginDirOrEmpty()
	}
	os.MkdirAll(dir, 0755)

	loaded := map[string]bool{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			os.MkdirAll(dir, 0755)
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if skip[name] {
			continue // 交给调度器按依赖就绪情况拉起
		}
		if !r.allowlistAllows(name) {
			continue
		}
		if r.loadOne(filepath.Join(dir, name), name) {
			loaded[name] = true
		}
	}

	// 内置工厂（编译期注册、可能尚无目录）同样排除 skip 的那些
	r.mu.RLock()
	allFactories := make(map[string]NativeFactory, len(r.factories))
	for name, f := range r.factories {
		allFactories[name] = f
	}
	r.mu.RUnlock()
	globalFactories.Range(func(key, val interface{}) bool {
		name := key.(string)
		if _, ok := allFactories[name]; !ok {
			allFactories[name] = val.(NativeFactory)
		}
		return true
	})

	for name, factory := range allFactories {
		if loaded[name] || skip[name] || !r.allowlistAllows(name) {
			continue
		}
		if r.isDisabled(name) {
			log.Printf("[plugin] %s is disabled, skipping", name)
			r.mu.Lock()
			r.knownDisabled[name] = true
			r.mu.Unlock()
			continue
		}
		plgDir := filepath.Join(dir, name)
		os.MkdirAll(plgDir, 0755)
		cfg := r.readConfig(plgDir)
		p, err := factory(name, cfg)
		if err != nil {
			log.Printf("[plugin] factory %s: %v", name, err)
			continue
		}
		if p == nil {
			continue
		}
		plgSDK := r.buildSDK(name)
		if err := p.Start(plgSDK); err != nil {
			log.Printf("[plugin] start %s: %v", name, err)
			continue
		}
		r.mu.Lock()
		r.plugins[name] = p
		r.pluginAutoRestart[name] = plgSDK.AutoRestart()
		r.instances = append(r.instances, p)
		r.mu.Unlock()
		r.warnOutputOnlyChannels(name)
		log.Printf("[plugin] loaded: %s", name)
		r.registerPluginSkills(name, plgDir, p)
		loaded[name] = true
	}
	return nil
}

func (r *Registry) ReloadOne(name string) error {
	plgDir := filepath.Join(r.pluginDirOrEmpty(), name)

	r.mu.Lock()
	var removed sdk.Plugin
	if p, ok := r.plugins[name]; ok {
		r.runStopHandlers(name)
		if err := p.Stop(); err != nil {
			log.Printf("[plugin] stop %s for reload: %v", name, err)
		}
		delete(r.plugins, name)
		delete(r.sdkRefs, name)
		for i, inst := range r.instances {
			if inst.Name() == name {
				r.instances = append(r.instances[:i], r.instances[i+1:]...)
				break
			}
		}
		removed = p
	}
	r.mu.Unlock()

	// 重载前必须把旧注册面摸干净。不做的后果：loadOne 重新 Start 时
	// RegisterTool 碰上同名旧工具直接报 already registered，新实例的工具一个都注不上；
	// stage handler 与 output device 同理——旧闭包指向已死进程，永不退场。
	r.detachPlugin(name)
	r.closeDynamic(removed)

	ok := r.loadOne(plgDir, name)
	if !ok {
		return fmt.Errorf("reload plugin %s failed", name)
	}
	log.Printf("[plugin] reloaded: %s", name)
	return nil
}

// closeDynamic 释放动态加载插件的共享库句柄（dlclose）。
func (r *Registry) closeDynamic(p sdk.Plugin) {
	if p == nil {
		return
	}
	if c, ok := p.(interface{ Close() error }); ok {
		if err := c.Close(); err != nil {
			log.Printf("[plugin] close dynamic %s: %v", p.Name(), err)
		}
	}
}

func (r *Registry) List() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	list := make([]string, 0, len(r.plugins))
	for name := range r.plugins {
		list = append(list, name)
	}
	sort.Strings(list)
	return list
}

func (r *Registry) Get(name string) sdk.Plugin {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.plugins[name]
}

func (r *Registry) AutoRestartEnabled(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	enabled, ok := r.pluginAutoRestart[name]
	if !ok {
		return true
	}
	return enabled
}

func (r *Registry) IsDisabled(name string) bool {
	return r.isDisabled(name)
}

func (r *Registry) Enable(name string) error {
	if cfgReg := r.cfgRegistryOrNil(); cfgReg != nil {
		cfgReg.RemoveDisabledPlugin(name)
	}
	r.mu.Lock()
	delete(r.knownDisabled, name)
	r.mu.Unlock()
	plgDir := filepath.Join(r.pluginDirOrEmpty(), name)
	if r.loadOne(plgDir, name) {
		log.Printf("[plugin] enabled: %s", name)
		return nil
	}
	return fmt.Errorf("enable plugin %s failed", name)
}

func (r *Registry) Disable(name string) error {
	r.mu.Lock()
	p, ok := r.plugins[name]
	if ok {
		r.runStopHandlers(name)
		if err := p.Stop(); err != nil {
			log.Printf("[plugin] stop %s for disable: %v", name, err)
		}
		delete(r.plugins, name)
		delete(r.sdkRefs, name)
		for i, inst := range r.instances {
			if inst.Name() == name {
				r.instances = append(r.instances[:i], r.instances[i+1:]...)
				break
			}
		}
	}
	r.knownDisabled[name] = true
	r.mu.Unlock()

	r.detachPlugin(name)
	r.removePluginSkills(name)

	if cfgReg := r.cfgRegistryOrNil(); cfgReg != nil {
		cfgReg.AddDisabledPlugin(name, "system")
	}
	log.Printf("[plugin] disabled: %s", name)
	return nil
}

// ---- PluginManager interface ----

// PluginManager interface

// IsBuiltinPlugin 判断插件是否为内置插件（有编译期工厂,由 init() 注册）。
// 内置插件只能禁用/启用，不能卸载。
func (r *Registry) IsBuiltinPlugin(name string) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	_, ok := r.factories[name]
	r.mu.RUnlock()
	if ok {
		return true
	}
	_, ok = globalFactories.Load(name)
	return ok
}

// pluginInstalled 判断插件是否已安装（可用于禁用/启用等操作前的存在性校验）。
// 命中任一即视为已安装：
//  1. 已加载（plugins map 中）
//  2. 已注册工厂（内置插件，通过 init() 自注册，无需物理目录）
//  3. 插件目录 plgDir/<name> 存在（外部插件的安装目录）
func (r *Registry) pluginInstalled(name string) bool {
	if r == nil || name == "" {
		return false
	}
	r.mu.RLock()
	_, loaded := r.plugins[name]
	_, isFactory := r.factories[name]
	r.mu.RUnlock()
	if loaded || isFactory {
		return true
	}
	if _, ok := globalFactories.Load(name); ok {
		return true
	}
	if dir := r.pluginDirOrEmpty(); dir != "" {
		if fi, err := os.Stat(filepath.Join(dir, name)); err == nil && fi.IsDir() {
			return true
		}
	}
	return false
}

func (r *Registry) ListLoadedPlugins() []string { return r.List() }

func (r *Registry) ListDisabledPlugins() []sdk.DisabledPluginInfo {
	cfgReg := r.cfgRegistryOrNil()
	if cfgReg == nil {
		return nil
	}
	list, err := cfgReg.ListDisabledPlugins()
	if err != nil {
		return nil
	}
	result := make([]sdk.DisabledPluginInfo, len(list))
	for i, v := range list {
		result[i] = sdk.DisabledPluginInfo(v)
	}
	return result
}

func (r *Registry) IsPluginDisabled(name string) bool { return r.isDisabled(name) }

func (r *Registry) DisablePlugin(name, by string) error {
	// ★ 自锁守卫（与 StopPlugin 同一类，设计 §2.6.7.4）。
	// 持久禁用 pluginmgr 比运行态关闭更糟：agent 从此**永远**失去插件管理能力
	// （重启也不恢复）。虽然 CLI/webui 可人工解禁，但 agent 侧是死锁。
	if err := r.refuseSelfLock(name, "禁用"); err != nil {
		return err
	}
	// 插件不存在（未安装）：拒绝并返回错误，避免把不存在的插件写进 disabled_plugins。
	// 判断标准：已加载 / 已注册工厂（内置）/ 插件目录存在，任一命中视为已安装。
	if !r.pluginInstalled(name) {
		return fmt.Errorf("plugin %s not installed", name)
	}
	// Check not disabling self if running
	if cfgReg := r.cfgRegistryOrNil(); cfgReg != nil {
		// If already disabled, no-op
		if cfgReg.IsPluginDisabled(name) {
			return fmt.Errorf("plugin %s already disabled", name)
		}
	}

	r.mu.Lock()
	p, ok := r.plugins[name]
	if ok {
		r.runStopHandlers(name)
		if err := p.Stop(); err != nil {
			log.Printf("[plugin] stop %s for disable: %v", name, err)
		}
		delete(r.plugins, name)
		delete(r.sdkRefs, name)
		for i, inst := range r.instances {
			if inst.Name() == name {
				r.instances = append(r.instances[:i], r.instances[i+1:]...)
				break
			}
		}
	}
	r.knownDisabled[name] = true
	r.mu.Unlock()

	r.detachPlugin(name)
	r.removePluginSkills(name)

	if cfgReg := r.cfgRegistryOrNil(); cfgReg != nil {
		cfgReg.AddDisabledPlugin(name, by)
	}
	log.Printf("[plugin] disabled: %s (by %s)", name, by)
	return nil
}

func (r *Registry) EnablePlugin(name string) error { return r.Enable(name) }

// isRuntimeStopped 报告插件是否处于**运行态关闭**（设计 §2.6.7.3）。
func (r *Registry) isRuntimeStopped(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.runtimeStopped[name]
}

// IsRuntimeStopped 是 isRuntimeStopped 的公开形式（工具层与判定标准用）。
func (r *Registry) IsRuntimeStopped(name string) bool { return r.isRuntimeStopped(name) }

// IsPluginRuntimeStopped 实现 sdk.PluginManager（命名与该接口其他方法一致）。
func (r *Registry) IsPluginRuntimeStopped(name string) bool { return r.isRuntimeStopped(name) }

// ---- 插件自更新（设计 plan.md「插件自更新」）----
//
// ★ 职责边界：更新是**插件自己的事**。内核只提供调用通道，
// 不替插件编译/拉取/安装 —— 也不假设「GitHub 仓库 + hmapdev」这一种形态。
//
// 外部插件（子进程）的 UpdateProvider 过不了 ABI，因此经 proc 桥
// update.invoke 反向调用插件侧 handler；插件没注册 handler 时返回
// errUpdateNotImplemented，调用方（pluginmgr）必须回落到老路径，
// 而不是把它当成"无更新可用"。

// errUpdateNotImplemented 表示该插件没有实现自更新。
//
// 与"检查后发现无更新"是两件事，调用方必须区分：
// 前者要回落到内核老路径，后者是正常的"已是最新"。
var errUpdateNotImplemented = fmt.Errorf("plugin does not implement self-update")

// procPluginForUpdate 取该插件的 proc 实例（外部插件才有）。
//
// registry 持有的是 sdk.Plugin 接口，具体实例是 procPluginAdapter
// （内嵌 *proc.Plugin）。内置插件编译进 homed、没有 proc 子进程，
// 它们的更新随内核 OTA —— 这里明确区分，不静默返回零值。
func (r *Registry) procPluginForUpdate(name string) (*proc.Plugin, error) {
	r.mu.RLock()
	p, ok := r.plugins[name]
	r.mu.RUnlock()
	if !ok || p == nil {
		return nil, fmt.Errorf("插件 %s 未加载", name)
	}
	adapter, ok := p.(*procPluginAdapter)
	if !ok {
		// loadProc 返回的是**值** procPluginAdapter（非指针），两种都认。
		if v, ok2 := p.(procPluginAdapter); ok2 {
			adapter, ok = &v, true
		}
	}
	if !ok || adapter.Plugin == nil {
		return nil, fmt.Errorf("%w: %s 没有独立进程（内置插件随内核升级）", errUpdateNotImplemented, name)
	}
	return adapter.Plugin, nil
}

// UpdateCheck 调用插件的 check 操作（只读，无副作用）。
func (r *Registry) UpdateCheck(ctx context.Context, name string) (sdk.UpdateInfo, error) {
	p, err := r.procPluginForUpdate(name)
	if err != nil {
		return sdk.UpdateInfo{}, err
	}
	return p.InvokeUpdateCheck(ctx)
}

// UpdateDryRun 调用插件的 dryrun 操作（只预览，不执行变更）。
func (r *Registry) UpdateDryRun(ctx context.Context, name string) (sdk.UpdatePlan, error) {
	p, err := r.procPluginForUpdate(name)
	if err != nil {
		return sdk.UpdatePlan{}, err
	}
	return p.InvokeUpdateDryRun(ctx)
}

// UpdateApply 调用插件的 apply 操作（唯一允许变更的方法）。
//
// grant 由 pluginmgr 在 sudo 授权通过后构造；插件侧必须校验
// grant.PlanHash 与自己 dryrun 时产出的一致，不一致则拒绝执行。
func (r *Registry) UpdateApply(ctx context.Context, name string, grant sdk.UpdateGrant) (sdk.UpdateResult, error) {
	p, err := r.procPluginForUpdate(name)
	if err != nil {
		return sdk.UpdateResult{}, err
	}
	return p.InvokeUpdateApply(ctx, grant)
}

// StopPlugin 是**运行态**关闭：现在停掉，但**不改任何持久状态**（设计 §2.6.7.4）。
// ## 与 DisablePlugin 的区别（这是本方法存在的全部理由）
//
//	DisablePlugin  ⇒ 停掉 + 写 disabled_plugins（**持久**）
//	StopPlugin     ⇒ 停掉，**不写任何配置**（运行态，重启自然复位）
//
// 用户场景："我只是想临时关掉它看现象" —— 用 DisablePlugin 会顺带把
// 开机自启也关掉，用户下次开机会发现"怎么不启动了"。
// ## 为何拒绝关闭"插件管理自身"
// pluginmgr 被关掉后，agent 就**失去了插件管理能力**，而重新启动它
// **只能靠插件管理工具** —— 鸡生蛋，自锁且无解。
// 所以这条必须在**内核层面**拦死，不能靠 agent 自觉（agent 可以犯错）。
// 同理拒绝 webui：它是人机界面，关掉后人就看不见了（可被外部手段恢复，
// 但仍是坏体验，故一并拦）。
func (r *Registry) StopPlugin(name string) error {
	if err := r.refuseSelfLock(name, "关闭"); err != nil {
		return err
	}
	r.mu.Lock()
	p, ok := r.plugins[name]
	if !ok {
		r.mu.Unlock()
		// 不在运行：标记运行态关闭（幂等），使后续启动不会拉起它
		r.mu.Lock()
		r.runtimeStopped[name] = true
		r.mu.Unlock()
		return fmt.Errorf("plugin %s 未在运行（已标记为运行态关闭）", name)
	}
	r.runStopHandlers(name)
	stopErr := p.Stop()
	delete(r.plugins, name)
	delete(r.sdkRefs, name)
	for i, inst := range r.instances {
		if inst.Name() == name {
			r.instances = append(r.instances[:i], r.instances[i+1:]...)
			break
		}
	}
	r.runtimeStopped[name] = true
	r.mu.Unlock()

	// 摸掉注册面：否则旧闭包（工具/stage/通道）指向已死实例，
	// 模型仍能看到并调用它们，只能拿到 ErrProcessExited。
	// 与 ReloadOne/Disable 同一处置（那里不摸的后果见 ReloadOne 注释）。
	r.detachPlugin(name)

	if stopErr != nil {
		log.Printf("[plugin] runtime stop %s (Stop returned error): %v", name, stopErr)
	}
	log.Printf("[plugin] runtime stopped: %s (persistent state unchanged)", name)
	return nil
}

// StartPlugin 是**运行态**启动：现在拉起，**不改持久状态**（设计 §2.6.7.4）。
// ## 为何不清除 disabled_plugins
// 与 EnablePlugin 的区别：EnablePlugin 会调 RemoveDisabledPlugin
// ⇒ 若插件本来被持久禁用，这个动作把它**解禁**了。
// StartPlugin 只清运行态门，持久禁用仍然生效：
//
//	· 被持久禁用的插件 ⇒ StartPlugin **拒绝**（提示先启用）
//	  理由：持久禁用是用户的明确决定，绕过它加载等于违背用户意图
//	· 只是运行态关闭的插件 ⇒ StartPlugin 正常拉起
//
// ## 重启后的语义
// runtimeStopped **不持久** ⇒ 重启后插件按 auto_start + disabled_plugins
// 正常决定。这正是"关闭 ≠ 以后都不启动"的落点。
func (r *Registry) StartPlugin(name string) error {
	// 持久禁用优先：用户的明确决定不能被运行态操作绕过
	if r.isDisabled(name) {
		return fmt.Errorf("plugin %s 已被**持久禁用**，请先用 plugin_enable 启用（运行态启动不会解除持久禁用）", name)
	}
	// 清运行态门（必须在 loadOne 之前，否则会被门挡住）
	r.mu.Lock()
	wasStopped := r.runtimeStopped[name]
	delete(r.runtimeStopped, name)
	r.mu.Unlock()

	// 已在运行 ⇒ 幂等成功（不重复加载）。
	// ★ 判定标准必须看 **r.plugins**（真的加载了），不能看 PluginRuntime：后者在"工厂已注册但插件并未加载"时也返回 ok=true（它答的是"这个插件**已安装**吗"，不是"**正在运行**吗"）。
	r.mu.RLock()
	_, running := r.plugins[name]
	r.mu.RUnlock()
	if running {
		return nil
	}

	plgDir := filepath.Join(r.pluginDirOrEmpty(), name)
	if r.loadOne(plgDir, name) {
		if wasStopped {
			log.Printf("[plugin] runtime started: %s (runtime-stop flag cleared)", name)
		} else {
			log.Printf("[plugin] runtime started: %s", name)
		}
		return nil
	}
	// 加载失败 ⇒ 恢复运行态门，避免"启动失败但门被清了"导致状态不一致
	r.mu.Lock()
	if wasStopped {
		r.runtimeStopped[name] = true
	}
	r.mu.Unlock()
	// 这里列目录里的真实插件名（最多 12 个）并指出最接近的那个。
	avail := r.installedPluginNames()
	hint := ""
	if near := nearestName(name, avail); near != "" {
		hint = fmt.Sprintf("；你要找的是不是 %q？", near)
	}
	return fmt.Errorf("启动插件 %s 失败（%s）%s 已安装: %v",
		name, r.loadFailureReason(name), hint, avail)
}

// refuseSelfLock 拦住会自锁的关闭/禁用操作（设计 §2.6.7.4）。
// 为何在内核层面拦而不是靠工具层校验：agent 可以犯错，
// 而这几个操作一旦执行就**无法从 agent 侧恢复**（自锁）。
// 内核拒绝是唯一可靠的位置。
func (r *Registry) refuseSelfLock(name, action string) error {
	switch name {
	case "pluginmgr":
		return fmt.Errorf("拒绝%s pluginmgr：它是 agent 的插件管理能力本身，"+
			"%s后 agent 再也无法启动任何插件（只能靠外部手段恢复）", action, action)
	case "webui":
		return fmt.Errorf("拒绝%s webui：它是人机界面，%s后用户看不到系统状态"+
			"（如需临时停用请用 plugin_disable，或从外部恢复）", action, action)
	}
	return nil
}

// StopAndUnload 停止并从注册表移除插件，但保留其配置表（config_<name>）。
// 供插件更新/升级流程使用：换 so/文件不动配置，重装后配置原样生效。
// 不执行 onRemove 回调（那是删除专用语义）。目录由调用方管理。
func (r *Registry) StopAndUnload(name string) error {
	r.mu.Lock()
	var unloaded sdk.Plugin
	p, ok := r.plugins[name]
	if ok {
		r.runStopHandlers(name)
		if err := p.Stop(); err != nil {
			log.Printf("[plugin] stop %s for unload: %v", name, err)
		}
		delete(r.plugins, name)
		delete(r.sdkRefs, name)
		for i, inst := range r.instances {
			if inst.Name() == name {
				r.instances = append(r.instances[:i], r.instances[i+1:]...)
				break
			}
		}
		unloaded = p
	}
	r.mu.Unlock()

	r.detachPlugin(name)
	r.closeDynamic(unloaded)
	log.Printf("[plugin] unloaded (config kept): %s", name)
	return nil
}

// RemovePlugin 卸载插件：先停止（stop handlers + Stop），再执行插件注册的 onRemove
// 回调（删除专用，重载不触发），最后从注册表移除并清理禁用/工具注册/配置。
// 插件目录的物理删除由调用方（pluginmgr）负责。更新场景请用 StopAndUnload。
func (r *Registry) RemovePlugin(name string) error {
	r.mu.Lock()
	var removed sdk.Plugin
	p, ok := r.plugins[name]
	if ok {
		r.runStopHandlers(name)
		if err := p.Stop(); err != nil {
			log.Printf("[plugin] stop %s for remove: %v", name, err)
		}
		delete(r.plugins, name)
		delete(r.sdkRefs, name)
		for i, inst := range r.instances {
			if inst.Name() == name {
				r.instances = append(r.instances[:i], r.instances[i+1:]...)
				break
			}
		}
		removed = p
	}
	r.runOnRemoveHandlers(name)
	r.mu.Unlock()

	r.detachPlugin(name)
	r.removePluginSkills(name)
	if cfgReg := r.cfgRegistryOrNil(); cfgReg != nil {
		cfgReg.RemoveDisabledPlugin(name)
		cfgReg.RemovePlugin(name)
	}
	r.closeDynamic(removed)
	log.Printf("[plugin] removed: %s", name)
	return nil
}

func (r *Registry) ReloadPlugins() (string, error) { return r.Reload(r.pluginDirOrEmpty()) }

// PluginRuntime 返回单个插件的运行期状态。
// 这是「插件管理器能看到真实死活」的数据源。
func (r *Registry) PluginRuntime(name string) (sdk.PluginRuntimeInfo, bool) {
	if name == "" {
		return sdk.PluginRuntimeInfo{}, false
	}

	r.mu.RLock()
	plg, loaded := r.plugins[name]
	_, hasFactory := r.factories[name]
	r.mu.RUnlock()
	if !hasFactory {
		_, hasFactory = globalFactories.Load(name)
	}

	installed := loaded || hasFactory
	var dirExists bool
	if dir := r.pluginDirOrEmpty(); dir != "" {
		if st, err := os.Stat(filepath.Join(dir, name)); err == nil && st.IsDir() {
			dirExists = true
			installed = true
		}
	}
	if !installed {
		return sdk.PluginRuntimeInfo{}, false
	}

	info := sdk.PluginRuntimeInfo{
		Name:           name,
		Loaded:         loaded,
		Disabled:       r.isDisabled(name),
		Builtin:        hasFactory,
		AutoRestart:    r.AutoRestartEnabled(name),
		AutoStart:      true, // 缺省 true；下面按清单覆盖
		RuntimeStopped: r.IsPluginRuntimeStopped(name),
		CrashCount:     r.crashCount(name),
	}
	// auto_start 以清单为准（plugin.json 显式 false 才是按需）。
	// 目录不存在（纯内置）时保持缺省 true —— 内置插件本就随内核加载。
	if dirExists {
		if m, err := ReadManifest(filepath.Join(r.pluginDirOrEmpty(), name)); err == nil {
			info.AutoStart = m.ShouldAutoStart()
		}
	}

	switch {
	case hasFactory:
		info.Channel = "builtin"
	case dirExists:
		info.Channel = detectEntryKind(filepath.Join(r.pluginDirOrEmpty(), name)).String()
	}

	// 子进程插件报真实 PID 与存活；其余形态与 Loaded 同值（无独立进程）。
	type procStatus interface {
		PID() int
		Alive() bool
	}
	if ps, ok := plg.(procStatus); ok && loaded {
		info.PID = ps.PID()
		info.Alive = ps.Alive()
	} else {
		info.Alive = loaded
	}

	if sh := r.stageHostOrNil(); sh != nil {
		for _, def := range sh.GetToolDefs() {
			if def.Plugin == name {
				info.Tools = append(info.Tools, def.Name)
			}
		}
		sort.Strings(info.Tools)
	}
	return info, true
}

// ListPluginRuntimes 返回全部已知插件的运行期状态（含已安装未加载者）。
func (r *Registry) ListPluginRuntimes() []sdk.PluginRuntimeInfo {
	names := r.ListKnown()
	out := make([]sdk.PluginRuntimeInfo, 0, len(names))
	for _, name := range names {
		if info, ok := r.PluginRuntime(name); ok {
			out = append(out, info)
		}
	}
	return out
}

// crashCount 读取窗口内的崩溃计数（过期视为 0）。
func (r *Registry) crashCount(name string) int {
	r.crashMu.Lock()
	defer r.crashMu.Unlock()
	rec := r.procCrashes[name]
	if rec == nil || time.Since(rec.last) > procCrashWindow {
		return 0
	}
	return rec.count
}

// ListKnown 返回所有已知插件（已加载 + 已禁用 + 已安装但未加载）。
func (r *Registry) ListKnown() []string {
	r.mu.RLock()
	known := make(map[string]bool)
	for name := range r.plugins {
		known[name] = true
	}
	for name := range r.knownDisabled {
		known[name] = true
	}
	r.mu.RUnlock()

	if dir := r.pluginDirOrEmpty(); dir != "" {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.IsDir() {
				known[e.Name()] = true
			}
		}
	}

	r.mu.RLock()
	for name := range r.factories {
		known[name] = true
	}
	r.mu.RUnlock()

	globalFactories.Range(func(key, val interface{}) bool {
		known[key.(string)] = true
		return true
	})

	list := make([]string, 0, len(known))
	for name := range known {
		list = append(list, name)
	}
	sort.Strings(list)
	return list
}

func (r *Registry) PluginMetas() map[string]sdk.PluginMeta {
	metas := make(map[string]sdk.PluginMeta)
	globalPluginMeta.Range(func(key, val interface{}) bool {
		metas[key.(string)] = val.(sdk.PluginMeta)
		return true
	})
	return metas
}

func (r *Registry) PluginDir() string {
	return r.pluginDirOrEmpty()
}

func (r *Registry) tryDynamic(plgDir, name string, config map[string]interface{}) (sdk.Plugin, error) {
	// 按 manifest entry 分派加载通道。
	// C ABI 通道（.so/.dll/.dylib）已整体删除：外部插件统一走子进程，
	// 三套独立 ABI 实现收敛为单一 RPC 实现（§9.2）。
	if detectEntryKind(plgDir) == entryProc {
		plg, err := r.loadProc(plgDir, name, config)
		if err != nil {
			return nil, err
		}
		if plg != nil {
			log.Printf("[plugin] %s: loaded via proc channel (child process)", name)
			return plg, nil
		}
		return nil, fmt.Errorf("plugin %s: entry 声明 %s 但未找到可用二进制", name, binEntry)
	}

	// 旧 .so/.dll 插件给明确错误，不静默跳过。
	// 静默跳过会让「插件目录在但没加载」看起来像配置问题，
	// 而实际原因是需要用新 hmapdev 重编。
	if hasLegacyCABIEntry(plgDir) {
		return nil, fmt.Errorf(
			"plugin %s: 检测到旧 C ABI 产物（plugin.so/.dll/.dylib）。"+
				"外部插件已改为子进程模式，请用新版 hmapdev 重编产出 %s"+
				"（业务代码无需修改）", name, binEntry)
	}

	// Lua 插件仍走解释器
	return tryLoadLua(plgDir, name, config)
}

// readConfig 读插件目录里的 skill.json，并**合并内核装配期注入**（§7.6）。
// 合并顺序：磁盘值先、内核注入后 ⇒ **启动参数覆盖磁盘配置**（运维显式
// 指定优先）。反过来的后果是"--webui 127.0.0.1:18202"这类调试参数被
// 配置文件里上一次的值静默顶掉。
func (r *Registry) readConfig(plgDir string) map[string]interface{} {
	cfg := map[string]interface{}{}
	if data, err := os.ReadFile(filepath.Join(plgDir, "skill.json")); err == nil {
		var meta map[string]interface{}
		if err := json.Unmarshal(data, &meta); err == nil && meta != nil {
			cfg = meta
		}
	}

	r.mu.RLock()
	injected := make(map[string]string, len(r.kernelCfg))
	for k, v := range r.kernelCfg {
		injected[k] = v
	}
	r.mu.RUnlock()

	if cfg == nil {
		cfg = map[string]interface{}{}
	}
	for k, v := range injected {
		if v != "" {
			cfg[k] = v
		}
	}
	return cfg
}

// installedPluginNames 返回 plugins 目录下真实存在的插件名（排序，最多 12 个）。
func (r *Registry) installedPluginNames() []string {
	dir := r.pluginDirOrEmpty()
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		out = append(out, e.Name())
	}
	sort.Strings(out)
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}

// loadFailureReason 说明"为什么没加载起来"：目录不存在 / 没清单 / 加载报错。
// 区分三者是必要的：目录不存在（名字错）与清单损坏（插件坏了）对模型
// 意味着完全不同的下一步动作。
func (r *Registry) loadFailureReason(name string) string {
	dir := filepath.Join(r.pluginDirOrEmpty(), name)
	if _, err := os.Stat(dir); err != nil {
		return "该名字没有对应目录，可能拼错了"
	}
	hasManifest := false
	for _, n := range []string{"plugin.json", "plg.json"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
			hasManifest = true
			break
		}
	}
	if !hasManifest {
		return "目录存在但没有 plugin.json/plg.json 清单"
	}
	return "插件自身加载失败，原因见内核日志"
}

// nearestName 在一个候选集合里找与 name 最接近的（差一个字符以内视为接近）。
func nearestName(name string, candidates []string) string {
	best, bestD := "", 3
	for _, c := range candidates {
		if d := editDistance(strings.ToLower(name), strings.ToLower(c)); d < bestD {
			best, bestD = c, d
		}
	}
	if bestD <= 2 {
		return best
	}
	return ""
}

// editDistance 是经典 Levenshtein 距离（只用于给"拼错"提建议，规模极小）。
func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			m := prev[j] + 1
			if cur[j-1]+1 < m {
				m = cur[j-1] + 1
			}
			if prev[j-1]+cost < m {
				m = prev[j-1] + cost
			}
			cur[j] = m
		}
		prev = cur
	}
	return prev[len(rb)]
}

// ───────────────────────── §7.6 配置注入（替代包级全局）─────────────────────────

// 内核装配期可注入的配置键（插件从 factory 的 cfg 读，不再读包级变量）。
const (
	// KernelCfgCLISocket 是 cli 插件的 unix socket 路径。
	KernelCfgCLISocket = "kernel.cli_socket"
	// KernelCfgWebUIAddr 是 webui 插件的监听地址（覆盖配置项）。
	KernelCfgWebUIAddr = "kernel.webui_addr"
)

// SetKernelConfig 注入装配期配置（启动参数覆盖磁盘配置，见 readConfig）。
func (r *Registry) SetKernelConfig(cfg map[string]string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.kernelCfg == nil {
		r.kernelCfg = map[string]string{}
	}
	for k, v := range cfg {
		if v != "" {
			r.kernelCfg[k] = v
		}
	}
}

// kernelCfgLocked 读注入值（调用方持锁）。
func (r *Registry) kernelCfgLocked(key string) string {
	if r == nil || r.kernelCfg == nil {
		return ""
	}
	return r.kernelCfg[key]
}

// PluginsAt 回答"某实例可见的插件名"（skillmgr 一类插件问它，自己不判）。
func (r *Registry) PluginsAt(agentID string) []string {
	if r == nil {
		return nil
	}
	if agentID == "" {
		return r.List()
	}
	g, ok := r.GrantOf(agentID)
	if !ok {
		return r.List()
	}
	all := r.List()
	out := make([]string, 0, len(all))
	for _, n := range all {
		if g.PluginVisible(n) {
			out = append(out, n)
		}
	}
	return out
}

// PluginMgrFor 返回某实例视角的插件管理器（**实例级**：谁能改什么）。
// 与 `PluginMgr()` 的分工：
//
//	PluginMgr()              进程级：这个内核装了什么（只读）
//	PluginMgrFor(agentID, w) 实例级：启停/重载要过门禁
//
// 返回类型是 sdk.PluginManager（插件侧看到的那张面），
// 而 kernelapi.PluginHost 是内核侧的面 —— virtualHost 同时实现两者。
func (r *Registry) PluginMgrFor(agentID string, writable bool) sdk.PluginManager {
	if r == nil {
		return nil
	}
	return r.VirtualPlugins(agentID, writable).(sdk.PluginManager)
}

// IOManager 返回本 plghost 持有的设备与通道管理器（§7.5 拆分后的归属）。
func (r *Registry) IOManager() *agentIO.IOManager {
	if r == nil {
		return nil
	}
	return r.iom
}
