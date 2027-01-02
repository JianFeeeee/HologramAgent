package pluginhost

import (
	"fmt"
	agentProvider "github.com/JianFeeeee/HologramAgent/internal/agent/provider"
	"github.com/JianFeeeee/HologramAgent/internal/config"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
	luapkg "github.com/JianFeeeee/HologramAgent/internal/lua"
	"github.com/JianFeeeee/HologramAgent/internal/plugin"
	"github.com/JianFeeeee/HologramAgent/internal/plugins"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
	"github.com/JianFeeeee/HologramAgent/internal/security"
	"github.com/JianFeeeee/HologramAgent/internal/tracker"
	"github.com/JianFeeeee/HologramAgent/pkg/types"
	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/JianFeeeee/HologramAgent/internal/events"
	"github.com/JianFeeeee/HologramAgent/internal/kernelboot"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
	"github.com/JianFeeeee/HologramAgent/internal/supervisor"
)

// FacPlugins 是本模块提供的设施名。
// 意义：**"谁是最后一批被拉起的插件"** —— 声明 `plugins` 的插件要等所有
// 自动启动的插件都起完才起（如"插件总览"类插件）。
const FacPlugins = "plugins"

// Module 是插件宿主：扫元数据、按形态分流、按依赖时机拉起。
type Module struct{}

func (Module) Name() string { return "plugin-host" }

// Requires：插件**加载**所需的全部前置 —— **刻意不含 agent**。
// 而插件真正需要的只是 plghost（Registry + StageHost + ToolRegistry）与几个底层设施。
// agent 相关的 StatusProvider 改为**后补注入**（见
// agent 模块），插件在 Start 阶段不用它们（唯一的 healthcheck 是 nil-guarded）。
func (Module) Requires() []string {
	// ★ 工具表 / 阶段管道现在由 plghost **内建**（本模块提供 FacToolReg /
	//   FacStageHost），不再 Require —— 列进去就是自依赖。
	//   IOManager 归 device（第 7 层），本模块也不碰 kernel-io。
	return []string{
		kernelmod.FacConfig,
		// ★ FacCfgReg / FacDataDir：本模块有 5 处裸读 ks.CfgReg /ks.DataDir（SetKernelConfig 的 webui 覆盖、scanCatalog 的禁用判定、SetConfigRegistry / SetDataDir 注入）。
		kernelmod.FacCfgReg,
		kernelmod.FacDataDir,
		kernelmod.FacLLM,
		kernelmod.FacLua, kernelmod.FacSupervisor, kernelmod.FacTracker,
		// ★ FacSkills：skill 事实模块（plugin-host 往插件 SDK 注入 skill 服务面）。
		kernelmod.FacSkills,
		// ★ FacSudo：sudo 模块（插件 SDK 的 sudo 注册/验证面）。
		kernelmod.FacSudo,
		// ★ FacAsk：ask 模块（插件 SDK 的 ask 回答面）。
		kernelmod.FacAsk,
	}
}

// Provides 声明本模块产出的设施。
func (Module) Provides() []string {
	return []string{
		FacPlugins,
		kernelapi.FacPluginRegistry,
		// ★ 插件注册进来的三样事实都由 plghost 内建并对外提供设施名：
		//   工具表 + 阶段管道（本模块内建），IOManager 由 device 造后注入。
		//   对外只暴露虚拟插件管理器对象，device 面向它裁表。
		kernelapi.FacToolReg,
		kernelapi.FacStageHost,
		kernelapi.FacPromptSections,
	}
}

func (Module) Init(ks *kstate.State) error {
	// 从设施取 config 产物（Requires 已声明；不再裸读 ks.CfgReg/ks.DataDir）。
	cfgReg := kernelmod.MustValueAny(ks, kernelmod.FacCfgReg).(*config.ConfigRegistry)
	dataDir := kernelmod.MustValue[string](ks, kernelmod.FacDataDir)

	// ── plghost 由**本模块创建**──
	// 现在：本模块是 plghost 的**唯一创建者**；依赖它的模块（device / agent）
	// 只从设施取，不创建。
	pluginReg := plugin.NewRegistry()

	// ★ skill 真实事实面（skill 模块早于本层装配）；注入 plghost，供插件 SDK 使用。
	//   虚拟视图按调用方 agentID 晚绑定 device（此处不 import device，避免层间倒挂）。
	skillImpl, ok := ks.Require(kernelapi.FacSkills)
	if !ok || skillImpl == nil {
		return fmt.Errorf("plugin-host：FacSkills 未提供 —— skill 模块必须先完成")
	}
	skillReg, _ := skillImpl.(kernelapi.SkillRegistry)
	if skillReg == nil {
		return fmt.Errorf("plugin-host：FacSkills 未实现 kernelapi.SkillRegistry")
	}
	pluginReg.SetSkillRegistry(skillReg)
	pluginReg.SetSkillViews(func(agentID string) kernelapi.SkillHost {
		k := kstate.Get()
		if k == nil {
			return nil
		}
		impl, ok := k.Require(kernelapi.FacDevice)
		if !ok || impl == nil {
			return nil
		}
		der, ok := impl.(kernelapi.SkillViewDeriver)
		if !ok {
			return nil
		}
		return der.SkillViewFor(agentID)
	})

	// ★ 内核级启动配置注入（§7.6）。
	// 代价：stagehost（内核模块）必须 import 两个具体插件 ⇒ 分层倒挂；
	// 且多实例下包级全局必然串味。现在由**专管插件的本模块**注入，
	// 插件从自己的 factory cfg 读（见 plugin.Registry.readConfig 的合并）。
	pluginReg.SetKernelConfig(map[string]string{
		plugin.KernelCfgCLISocket: ks.CLISocket,
		plugin.KernelCfgWebUIAddr: resolveWebUIOverride(cfgReg, ks.HTTPAddr),
	})

	if err := wirePluginRegistry(ks, pluginReg); err != nil {
		return err
	}
	ks.Provide(kernelapi.FacPluginRegistry, pluginReg)
	// ★ 工具表 + 阶段管道由 plghost 内建（插件注册进来的事实），对外提供设施名。
	//   device（第 7 层）从这些设施取，用虚拟插件管理器裁出每实例的视角。
	ks.Provide(kernelapi.FacToolReg, pluginReg.ToolRegistry())
	ks.Provide(kernelapi.FacStageHost, pluginReg.StageHost())
	// ★ 提示词段表同样由 plghost 内建并持有（与工具表/阶段管道同属"插件注册进来的事实"）。
	ks.Provide(kernelapi.FacPromptSections, pluginReg.PromptSections())

	// ★ IOManager 归 device（第 7 层）：device 造它、provide kernel-io，
	//   并在 Init 期注入 plghost 供 SDK 的 regOutput/regInput 晚绑定。
	//   插件在 KernelComplete 后才加载，那时 IO 已就位。

	// ★ 配置从设施取（本模块已声明 Requires{FacConfig}）。
	cfg := kernelmod.MustValue[*types.Config](ks, kernelmod.FacConfig)
	if cfg == nil {
		return fmt.Errorf("plugin-host：FacConfig 未提供 —— config 模块必须先完成")
	}
	if cfgReg == nil || dataDir == "" {
		return fmt.Errorf("plugin-host：FacCfgReg/FacDataDir 为 nil/空 —— config 模块必须先完成")
	}

	// ── ① 注入插件 SDK 的**底层依赖**（不含 agent 相关的两项）──
	injectBaseDeps(ks)

	// ── ② 扫一次目录 → 元数据缓存 ──
	dir := cfg.Plugin.Dir
	os.MkdirAll(dir, 0o755)
	catalog, noManifest := scanCatalog(dir, cfgReg.IsPluginDisabled)
	ks.Provide(kernelapi.FacPluginCatalog, catalog)
	// Pre-register plugin skills even when their plugins are manual-start/stopped,
	// so the skill index can tell the model to plugin_start the owner plugin.
	if n := pluginReg.RegisterInstalledPluginSkills(dir, cfgReg.IsPluginDisabled); n > 0 {
		log.Printf("[pluginhost] pre-registered %d plugin skill(s) from installed plugins", n)
	}
	// ★ 措辞必须准确：
	// 那些目录大多是**内置插件**（编译期工厂，本就没有 plugin.json，
	// 由下面的 LoadSkipping 从工厂表加载）。只有既无 manifest
	// 又无工厂的才是真的非插件目录。
	// 这条日志的价值在于：新增外部插件若忘写 plugin.json，会出现在这里
	// （那时"无 manifest ⇒ 只能走工厂 ⇒ 找不到 ⇒ 不加载"，可据此发现）。
	if len(noManifest) > 0 {
		log.Printf("[pluginhost] %d directories have no plugin.json (normal for built-in plugins, loaded by compile-time factories): %v",
			len(noManifest), noManifest)
	}
	log.Printf("[pluginhost] external plugin metadata cache ready: %d (dir %s)",
		catalog.Size(), dir)

	// ── ③ 按**三形态**分流──
	groups := classify(catalog)
	log.Printf("[pluginhost] form routing: auto-start %d / declared deps %d / "+
		"enabled-but-not-auto-start %d / persistently disabled %d",
		len(groups.autoStart), len(groups.declared),
		len(groups.manual), len(groups.disabled))

	// ── ④ 拉起：**全部自动启动的插件都交给 Scheduler** ──
	// 但**未声明依赖**的插件，`RequiresFacilities` 是空 ⇒ "本模块依赖覆盖空集"恒真 ⇒ 它们被归入 launchNow ⇒ **在内核装配完成前就被加载**。
	// 而 §2.6.5 的硬约束是：
	//     未声明 ⇒ 启动时机**逐字不变**（内核**完全**初始化完成后）
	// 这样声明的插件仍在依赖就绪时尽早启动（本步的核心收益不变），
	// 而未声明的**恢复原行为**（等内核完全初始化）。
	var bus kstate.SyncState
	var busConcrete *kstate.SyncBus // 保留具体类型以便订阅 OnUpdate
	if impl, ok := ks.Require(kernelapi.FacSyncBus); ok {
		busConcrete, _ = impl.(*kstate.SyncBus)
	}
	if busConcrete != nil {
		bus = busConcrete
	} else {
		// ★★ typed-nil 陷阱：`var nb *SyncBus; var i SyncState = nb`
		// ⇒ i **非 nil** ⇒ 方法里解引用空指针 panic。
		// 所以这里必须显式判 `!= nil` 再赋给接口变量。
		log.Printf("[pluginhost] warning: SyncBus is nil -- non-production assembly path, " +
			"falling back to immediate load (plugins with unmet deps handle it in Start)")
		fallback := kstate.NewSyncBus()
		fallback.MarkKernelComplete()
		bus = fallback
		busConcrete = fallback
	}

	sched := kernelboot.NewScheduler(bus, func(spec kernelboot.PluginSpec) error {
		return pluginReg.LoadOneDir(filepath.Join(dir, spec.Name), spec.Name)
	})
	sched.SetLaunchErrorHandler(func(spec kernelboot.PluginSpec, err error) {
		log.Printf("[pluginhost] warning: failed to start %s: %v", spec.Name, err)
	})
	ks.Provide(kernelapi.FacPluginScheduler, sched)

	specs := buildSpecs(catalog, groups)
	// Submit 返回"此刻就能拉起"的：
	//   · 声明了依赖且已全就绪  ⇒ 立即拉起（**本步的核心收益**）
	//   · 未声明的              ⇒ 不进返回列表（等 KernelComplete，§2.6.5）
	//   · !AutoStart            ⇒ 不进（§2.6.6）
	// 同时 Submit 会做拼错校验（声明的设施名内核从未注册 ⇒ 立即报错）。
	for _, n := range sched.Submit(specs) {
		log.Printf("[pluginhost] plugin started (dependencies ready, before assembly finished): %s", n)
	}

	// ── ⑤ 加载**内置插件**（编译期工厂，**没有 plugin.json**）──
	// 原因：上面的 catalog 是**扫目录读 plugin.json** 得来的，
	// 而内置插件是**编译期注册的工厂**（`plugin.RegisterFactory` 在 init() 里），
	// 目录里可能连 plugin.json 都没有 ⇒ 表里根本没有它们。
	// 走 `LoadSkipping(dir, skip)`：它内部既扫目录（外部插件）
	// 也遍历工厂（内置插件），是**唯一完整**的加载入口。
	// skip 集合 = 已由本模块调度处理的那些（按三形态分流的），
	// 避免重复加载。
	// ── ⑤ 其余插件（未声明的 + 内置）→ **等内核完全初始化**后加载 ──
	// ★ 为什么不能在这里直接 LoadSkipping：
	// plugin-host 在装配中途（当前第 6 层），而 agent 在其后（第 8 层）
	// ⇒ 此刻内核**尚未**完全初始化。直接加载同样违反 §2.6.5。
	// ⇒ 挂到 syncbus 的 `KernelComplete` 上（内核**推**状态，不轮询）。
	// skip = 已由 Scheduler 接管的（declared ∪ manual ∪ disabled）。
	// 不在 skip 里的：未声明的外部插件 + **内置插件**（编译期工厂，
	// 不在 catalog 里，只有 LoadSkipping 的工厂分支能加载它们）。
	skip := buildSkipSet(catalog, groups)
	var loadOnce sync.Once
	loadRest := func(st kstate.SyncState) {
		if !st.KernelComplete() {
			return
		}
		loadOnce.Do(func() {
			if err := pluginReg.LoadSkipping(dir, skip); err != nil {
				log.Printf("[pluginhost] warning: loading built-in/undeclared plugin: %v", err)
			}
			ks.Provide(kernelapi.FacPluginHostReady, true)
			log.Printf("[pluginhost] kernel fully initialized -> loaded remaining plugins (%d built-in)",
				len(noManifest))

			// ★ 内置插件清单对账：缺失**拒绝启动**。
			// `internal/plugins/all.go` 的空白 import 漏一行 ⇒ 该插件整体能力静默消失：go build 通过、日志只少一行 "loaded: xxx"。
			// ★ 为什么用 panic 而不是返回 error：loadRest 是 syncbus.OnUpdate的回调（返回 void），又是 `loadOnce.Do` 闭包，结构上无法把 error传回 Init。
			// ★ 覆盖范围：failback 按设计只装载子集，**不在这里对账** ——
			//   failback 漏插件不会被这道守卫发现（它有自己的 allowlist）。
			if ks.BootMode != "failback" {
				loaded := map[string]bool{}
				for _, n := range pluginReg.ListLoadedPlugins() {
					loaded[n] = true
				}
				var missing []string
				for _, want := range plugins.ExpectedBuiltins() {
					if !loaded[want] {
						missing = append(missing, want)
					}
				}
				if len(missing) > 0 {
					panic(fmt.Sprintf("[pluginhost] 内置插件清单不完整，缺失 %v —— "+
						"internal/plugins/all.go 漏了空白 import？这些插件能力会静默消失，拒绝启动", missing))
				}
			}

			// ★ 发布 tools_ready —— "工具已全部注册完毕"的唯一信号。
			// 语义只到"工具可调"，**不涉及 agent 是否在跑**：
			// 依赖完整内核做事的订阅者（seq 开机序列）此刻即可开始，
			// 返回值进队列、等 agent 起来后处理即可。
			// 位置即语义：放在 PluginsReady=true 之后、与内置插件加载同一次
			// once 里 —— 早了（如内核装配完成处）还有内置插件未加载，
			// 那时工具不全；晚了则订阅者错过这次进程唯一的就绪时刻。
			publishToolsReady(ks)
		})
	}
	// 订阅 + 立即评估一次（若 bus 已 complete，比如非生产路径的退化 bus）
	// ★ 订阅用**具体类型**的 SyncBus（SyncState 是**只读接口**，
	// 故意没有 OnUpdate —— 设计 §2.6.3 "插件管理器对 syncbus 只读"）。
	// 本模块是内核模块，本就持有具体类型，无需放宽接口。
	if busConcrete != nil {
		busConcrete.OnUpdate(loadRest)
	}
	loadRest(bus)

	log.Printf("[pluginhost] this stage: %d with declared deps handled by scheduler "+
		"(those already ready were started), %d undeclared + %d built-in wait for kernel full init",
		len(groups.declared), len(groups.autoStart)-len(groups.declared), len(noManifest))
	return nil
}

func init() { kernelmod.Register(Module{}) }

// buildSpecs 把"自动启动"的插件元数据转成调度器声明。
// ## ★ 为什么**未声明**的插件也要进来
// ⇒ 全部自动启动的插件都交给调度器；调度器对空声明返回
// `KernelComplete()`（§2.6.5），正是原行为。
func buildSpecs(c *PluginCatalog, g formGroups) []kernelboot.PluginSpec {
	var out []kernelboot.PluginSpec
	for _, n := range g.autoStart {
		m, ok := c.Get(n)
		if !ok {
			continue
		}
		out = append(out, kernelboot.PluginSpec{
			Name:               m.Name,
			RequiresFacilities: m.RequiresFacilities,
			AutoStart:          m.AutoStart,
		})
	}
	return out
}

// buildSkipSet 计算"不能让全量 LoadSkipping 碰"的插件名集合。
func buildSkipSet(c *PluginCatalog, g formGroups) map[string]bool {
	skip := map[string]bool{}
	// ★★ 原则：**catalog 里登记过的插件，一律不交给 LoadSkipping**。
	// ## 为什么不是"只跳过 declared/manual/disabled"
	// 那会让**未声明的外部插件**同时被两条路加载：
	//   · 调度器（它管未声明的，等 KernelComplete 后拉起）
	//   · LoadSkipping（未声明的**不在** skip 里 ⇒ 也加载）
	// ⇒ 改成**按构造**消除：catalog 里的全部（三形态之一）都由本模块/调度器
	// 负责；LoadSkipping 只处理 catalog **之外**的，也就是那些
	// **没有 plugin.json 的内置插件**（编译期工厂，只有它能加载）。
	// 这样两条路**按定义**不相交。
	for _, n := range c.Names() {
		skip[n] = true
	}
	// 保底：三形态里若有 catalog 未收录的（理论上不会），也别漏
	for _, n := range g.autoStart {
		skip[n] = true
	}
	for _, n := range g.manual {
		skip[n] = true
	}
	for _, n := range g.disabled {
		skip[n] = true
	}
	return skip
}

// injectBaseDeps 注入插件 SDK 的底层依赖（原 wirePluginSDK 的 7 项）。
// ★ 这里**刻意不做** SetStatusProvider —— 它依赖 agent，
// 由 agent 模块**后补注入**（见其注释）。这不是遗漏，是有意的分层：
// 让插件加载不必等 agent 那 35 秒。
func injectBaseDeps(ks *kstate.State) {
	reg, _ := kernelmod.MustValueAny(ks, kernelapi.FacPluginRegistry).(*plugin.Registry)
	if reg == nil {
		return
	}
	if impl, ok := ks.Require(kernelapi.FacLua); ok {
		if vm, _ := impl.(*luapkg.VM); vm != nil {
			reg.SetLuaVM(vm)
		}
	}
	if key, ok := ks.Require(kernelapi.FacBaseAPIKey); ok {
		if s, _ := key.(string); s != "" {
			reg.SetBaseAPIKey(s)
		}
	}
	if impl, ok := ks.Require(kernelapi.FacSupervisor); ok {
		if sup, _ := impl.(*supervisor.Daemon); sup != nil {
			reg.SetSupervisor(supervisor.NewSDKAdapter(sup))
		}
	}
	if impl, ok := ks.Require(kernelapi.FacTracker); ok {
		if trk, _ := impl.(*tracker.Tracker); trk != nil {
			reg.SetTracker(trk)
		}
	}
	// ★ 配置从设施取（injectBaseDeps 在模块 Init 里被调，FacConfig 已就绪）。
	if c, ok := ks.Require(kernelmod.FacConfig); ok {
		if tc, _ := c.(*types.Config); tc != nil {
			reg.SetConfig(tc)
		}
	}
	// 变量库注入：sdk.SecretsAPI 桥接到它（不再读包级单例）。
	// ks.Security 可能为 nil（未启用安全模块），那正是"不可用"语义。
	if impl, ok := ks.Require(kernelapi.FacSecurity); ok {
		if secRT, _ := impl.(*security.Runtime); secRT != nil {
			reg.SetSecretStore(secRT.Store())
			// 同一个 Runtime 也供插件的事件闸门与档位声明面使用
			reg.SetSecurityRuntime(secRT)
		}
	}
	// sudo 运行时注入：插件 SDK 的 RegisterSudoRequire / Sudo().Resolve 面。
	if impl, ok := ks.Require(kernelapi.FacSudo); ok {
		if srt, _ := impl.(interface {
			RegisterRequire(plugin, item string, def pubsdk.SudoRequireDef) error
			Resolve(plugin, requestID string, decision pubsdk.SudoDecision) error
			CancelProvider(plugin string)
			UnregisterPluginRequires(plugin string)
			Password() string
		}); srt != nil {
			reg.SetSudoRuntime(srt)
		}
	}
	// ask 运行时注入：插件 SDK 的 Ask().Resolve 面。
	if impl, ok := ks.Require(kernelapi.FacAsk); ok {
		if art, _ := impl.(interface {
			Resolve(plugin, requestID string, answer pubsdk.AskAnswer) error
			CancelProvider(plugin string)
		}); art != nil {
			reg.SetAskRuntime(art)
		}
	}
}

// formGroups 是三形态分流结果。
// 外加 `declared`：自动启动**且声明了依赖**的子集（决定"何时"拉）。
type formGroups struct {
	autoStart []string // ① 自动启动的全部（含 declared）
	declared  []string // ① 中声明了 requires_facilities 的
	manual    []string // ② 不自动启动
	disabled  []string // ③ 持久禁用
}

func classify(c *PluginCatalog) formGroups {
	var g formGroups
	for _, m := range c.All() {
		switch {
		case m.Disabled:
			// ③ 禁用：最高优先级（不加载）
			g.disabled = append(g.disabled, m.Name)
		case !m.AutoStart:
			// ② 启用但不自动启动：**不自动加载**，等 agent 显式启用
			g.manual = append(g.manual, m.Name)
		default:
			// ① 自动启动
			g.autoStart = append(g.autoStart, m.Name)
			if len(m.RequiresFacilities) > 0 {
				g.declared = append(g.declared, m.Name)
			}
		}
	}
	return g
}

// loadOne 加载单个插件（走既有 LoadOneDir 路径，不绕过任何机制）。
func loadOne(ks *kstate.State, dir, name string) (bool, error) {
	reg, _ := kernelmod.MustValueAny(ks, kernelapi.FacPluginRegistry).(*plugin.Registry)
	if reg == nil {
		return false, fmt.Errorf("facility %q is not provided", kernelapi.FacPluginRegistry)
	}
	if err := reg.LoadOneDir(filepath.Join(dir, name), name); err != nil {
		return false, err
	}
	return true, nil
}

// planCatalog 取元数据缓存（类型断言集中一处，便于排查"缓存没建起来"）。
func planCatalog(ks *kstate.State) *PluginCatalog {
	c, _ := kernelmod.MustValueAny(ks, kernelapi.FacPluginCatalog).(*PluginCatalog)
	return c
}

// publishToolsReady 广播 tools_ready（全部插件加载完成、工具已注册）。
// 失败只记日志、不阻断：系统本身仍可正常接受输入，只是依赖本事件的
// 订阅者（如 seq 的开机序列）不会自动执行。**必须可见** ——
// 静默失败会让"为什么开机序列没跑"完全无从查起。
func publishToolsReady(ks *kstate.State) {
	bus, _ := kernelmod.MustValueAny(ks, kernelapi.FacEventBus).(kernelapi.EventBus)
	if ks == nil || bus == nil {
		log.Printf("[pluginhost] tools_ready NOT published: EventBus is not provided " +
			"(subscribers such as seq boot sequences will not run)")
		return
	}
	var loaded []string
	if reg, _ := kernelmod.MustValueAny(ks, kernelapi.FacPluginRegistry).(*plugin.Registry); reg != nil {
		loaded = reg.ListLoadedPlugins()
	}
	bus.Publish(&events.Event{
		Type:   events.EventToolsReady,
		Source: "plugin-host",
		Payload: map[string]interface{}{
			"plugins":      loaded,
			"plugin_count": len(loaded),
		},
	})
	log.Printf("[pluginhost] tools_ready published (%d plugins)", len(loaded))
}

// agentTypeAssembler 是装配侧对"类型组装器"的最小要求。
// ★ 为什么用接口而不是 import `kernelmod/agenttype`：pluginhost 与 agenttype
//
//	是两个并列的内核模块，互相 import 会让依赖图出现横向边（本仓禁止：
//	模块间只经 kstate 的设施名交会）。
type agentTypeAssembler interface {
	Assemble(def sdk.AgentTypeDef) error
	Unregister(typeName string, alive []string) error
}

// wirePluginRegistry 是 plghost 的**唯一接线口**。
func wirePluginRegistry(ks *kstate.State, reg *plugin.Registry) error {
	if reg == nil {
		return fmt.Errorf("plugin-host：plghost 为 nil")
	}
	// ★ 不再从 ks 取 IO 塞给 reg（§7.5）：plghost 自己造 IO 并 provide，
	//   这里拿到的就是它自己那一份 —— 取回来再 Set 回去是绕圈，
	//   而 `SetIOManager` 现在是"只补不换"，所以这行本来就无事可做。
	if impl, ok := ks.Require(kernelapi.FacEventBus); ok {
		if bus, _ := impl.(kernelapi.EventBus); bus != nil {
			reg.SetEventBus(bus)
		}
	}
	if impl, ok := ks.Require(kernelapi.FacLLM); ok {
		if pm, _ := impl.(*agentProvider.ProviderManager); pm != nil {
			reg.SetProviderManager(pm)
		}
	}
	// ★ 工具注册器 / 阶段注册器 / ToolSource 现在由 plghost **内建**
	//   （见 plugin.Registry.snapshotDeps），不再从设施注入 —— 那两个设施
	//   只是 device 的取用名，插件自身不需要经过 kstate 中转。
	if impl, ok := ks.Require(kernelapi.FacMultimodal); ok {
		if mm, _ := impl.(kernelapi.MultimodalSpace); mm != nil {
			reg.SetMultimodal(mm)
		}
	}
	if c, ok := ks.Require(kernelmod.FacCfgReg); ok {
		if cr, _ := c.(*config.ConfigRegistry); cr != nil {
			reg.SetConfigRegistry(cr)
		}
	}
	// 目录也走设施（同上：本函数只有 ks 一个参数）。
	if c, ok := ks.Require(kernelmod.FacConfig); ok {
		if tc, _ := c.(*types.Config); tc != nil {
			reg.SetPluginDir(tc.Plugin.Dir)
		}
	}
	reg.SetDataDir(kernelmod.MustValue[string](ks, kernelmod.FacDataDir))
	reg.SetAPIRegistrar(func(name string) error { return nil })
	return nil
}

// resolveWebUIOverride 解析 webui 监听地址的覆盖值，空串表示不覆盖。
// 优先级：CLI --webui > 核心配置 webui.listen_addr（仅当被改成非内置默认值）。
// 两者都不给时由 webui 插件自己的 settings["addr"] 决定。
// 为什么不写成"内核在插件加载前 Set 插件 settings['addr']"：那时
// config_webui 表还没建（表只在插件注册 def 时创建），PluginSettings.Set 的
// INSERT 会失败而错误被忽略，随后插件 Start 里 RegisterDef 才建表并写入默认
// :8080 —— 于是 CLI --webui 与 webui.listen_addr **一直是死配置**。
func resolveWebUIOverride(cfgReg *config.ConfigRegistry, httpAddr string) string {
	if strings.TrimSpace(httpAddr) != "" {
		return strings.TrimSpace(httpAddr)
	}
	// webui.listen_addr 的播种默认值就是 ":8080"；与默认值相同视为"未配置"，
	// 否则会把用户在设置页里改过的插件 addr 顶掉。
	if v := strings.TrimSpace(cfgReg.GetString("webui.listen_addr", ":8080")); v != "" && v != ":8080" {
		return v
	}
	return ""
}
