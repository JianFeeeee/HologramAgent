package main

import (
	"context"
	agentCore "github.com/JianFeeeee/HologramAgent/internal/agent/agent"
	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	agentProvider "github.com/JianFeeeee/HologramAgent/internal/agent/provider"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod/bootstrapargs"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
	luapkg "github.com/JianFeeeee/HologramAgent/internal/lua"
	"github.com/JianFeeeee/HologramAgent/internal/plugin"
	"github.com/JianFeeeee/HologramAgent/internal/supervisor"
	"github.com/JianFeeeee/HologramAgent/internal/tracker"
	"log"
	"path/filepath"
	"sync"

	mainmem "github.com/JianFeeeee/HologramAgent/internal/agent/mainagent/memory"
	internalConfig "github.com/JianFeeeee/HologramAgent/internal/config"
	"github.com/JianFeeeee/HologramAgent/internal/kernelboot"
	"github.com/JianFeeeee/HologramAgent/internal/kernelloop"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod/pluginhost"
	"github.com/JianFeeeee/HologramAgent/internal/meta"
	// ★ 内置插件统一走 internal/plugins 的清单（all.go），**不要**在这里
	// 单独导入某个插件：
	//   · 重复导入虽无害（同一包只 init 一次），但会让 all.go 不再是唯一清单
	//     —— 按它盘点的工具/文档会漏项（kbtree 曾因此长期游离在清单之外）；
	//   · 想增删内置插件请改 all.go。
	_ "github.com/JianFeeeee/HologramAgent/internal/plugins"
	"github.com/JianFeeeee/HologramAgent/internal/systemd"
	updatepkg "github.com/JianFeeeee/HologramAgent/internal/update"

	// 空白导入内置 provider：它们各自在 init 里注册到 pkg/embedding。
	// 想把核心换成自己的模型，只需替换这一行（或另建一个发行版 main）。
	_ "github.com/JianFeeeee/HologramAgent/providers/chineseclip"
	_ "github.com/JianFeeeee/HologramAgent/providers/qwen3vl"
	// 生成侧 provider（蒸馏拆三元组）。与上面两个向量 provider 各自独立注册：
	// 核心只依赖 pkg/generation 的接口，按配置 Open("ollama")。
	_ "github.com/JianFeeeee/HologramAgent/providers/ollama"
)

// main 是 worker 进程的启动序列。
//
// 形状约定：本函数只保留「顺序编排 + 就地交接」——
//   - 每个阶段一行调用，参数即该阶段的全部依赖（依赖顺序即调用顺序）；
//   - 阶段实现体在同包 bootstrap.go，与这里的调用一一对应；
//   - 需要逆序释放的资源由阶段函数返回 cleanup，在**原位** defer 注册，
//     因此释放顺序与拆分前完全一致。
func main() {
	// 平台门放在最前面：比 flag 解析还早，因为原生 Windows 上根本不应进入任何
	// 初始化路径（会去建共享段、拉插件进程）。理由与 WSL 指引见
	// platform_windows.go。
	requireSupportedPlatform()

	opt := parseFlags()

	// 父守护模式：只负责拉起/守护 worker，不初始化 agent 内核
	if opt.role == "guard" {
		runGuard(resolveDataDir(opt.dataDir))
		return
	}

	log.Printf("[homed] role=agent boot=%s", opt.boot)

	if opt.dataDir == "" {
		opt.dataDir = resolveDataDir(opt.dataDir)
	}

	// ★ 启动参数交给 bootstrap-args 模块（依赖图第 0 层）。
	//   模块把它 Provide 成 FacBootArg，下游 config 模块 Requires 它拿 cliDataDir。
	//   这是"Group 0 数据生产段进图"的第一环（用户裁定）。
	bootstrapargs.Mount(bootstrapargs.Args{
		DataDir: opt.dataDir, HTTPAddr: opt.httpAddr,
		CLISocket: opt.cliSocket, Role: opt.role, Boot: opt.boot,
	})

	// ---- 心跳：dataDir 一确定就启动（★ 启动竞态的 worker 侧根修）----
	//
	// 心跳文件是 guard 判 worker 存活的唯一依据（mtime 新鲜度 + IPC PING）。
	// 必须在**任何重型初始化之前**首写同步落盘：停机 >heartbeatTimeout 后重启，
	// 文件 mtime 停在上一代 worker（已过期）；若等所有初始化完才首写（原位置在
	// main 尾部），guard 的 5s ticker 先到、拿旧 mtime 判 stale → 把还在加载
	// 多模态空间/知识库的 worker SIGKILL（2026-10-12 生产实测：6 连杀 +
	// failback 降级，详见 562ba6bd）。
	//
	// guard 侧另有启动宽限期兜底（shouldKillStaleHeartbeat），两层独立生效：
	// worker 侧让 mtime 尽快变新（治本），guard 侧容忍旧 mtime（防御）。
	//
	// ★ 心跳归**运行期事件循环**（用户裁定 2026-11-17「eventloop 维持健康心跳」）。
	//   装配阶段不启动它：装配是装配，事件循环是事件循环。
	//   心跳路径在这里算出来，由 startRuntime 登记为内核定时任务。
	heartbeatPath := filepath.Join(opt.dataDir, "heartbeat")

	if opt.cliSocket == "" {
		opt.cliSocket = filepath.Join(opt.dataDir, "cli.sock")
	}

	logDir := setupLogging(opt.dataDir)

	log.Printf("[homed] starting %s", meta.FullVersion())

	agentWorkDir := ensureDataDirs(opt.dataDir)

	// ★ 数据外置接线（第 4 项）：告诉分词器去哪里找外置词库。
	//
	// 词库 12MB + ONNX 模型 47MB 是**数据**而不是代码，却 //go:embed 进了
	// 二进制（88MB 里 59MB 是它们）。外置后：
	//   · 词库/模型可独立发版，不必重下整个二进制
	//   · 而 patch 版本之间这两个目录实际从未变过
	//
	// 必须在 GetJieba() 首次调用之前设：首次调用会初始化单例并固定目录。
	mainmem.SetJiebaDataDir(opt.dataDir)

	// ---- 配置中心：由 config 模块打开（Group 0 进图，2026-12-04）----
	//
	// 打开 config.db / SeedDefaults / 读 core.daemon.data_dir 定权威目录
	// 全在 config 模块的 Init 里（它 Requires FacBootArg 拿 cliDataDir）。
	// 这里不再 New —— 等 RunKernelModules 装配后从设施取回。
	// （cfgReg 变量在后面多处使用，所以装配后重新绑定，见下。）

	if opt.cliSocket == "" || !filepath.IsAbs(opt.cliSocket) {
		opt.cliSocket = filepath.Join(opt.dataDir, "cli.sock")
	}
	// LLM 配置写前留档（config_set 写 core.llm.* 前自动快照），guard 恢复用基线
	// ★ 锚点：本块必须在 SetLLMSnapshotFile / ToConfig 之前（两者都会读 core.llm.*）。
	// ========================================================================
	// ★ 安全模块装配已完全进图（2026-12-04）：security 模块 Requires
	//   FacCfgReg + FacDataDir，Init 里调 Prepare（幂等）。此前 main 在这里
	//   手动 Preapare 是"时序要求依赖图表达不了"的遗留 —— 现在 config 模块
	//   产出 FacCfgReg/FacDataDir、security 声明依赖它们，顺序由 BFS 保证。
	//   而 config-snapshot（读 core.llm.* 密文）Requires FacSecurity，确保
	//   解密能力就绪后才 ToConfig —— 2026-10-16 的 401 事故结构上不可能复发。

	// ========================================================================
	// ★ 内核装配：公共结构体 + 模块注册表。
	//
	// Group 0 的**数据生产段已全部进图**（2026-12-04）：bootstrap-args 产
	// FacBootArg → config 开 config.db 产 FacCfgReg/FacDataDir → logging 产
	// FacLogDir → security 产 FacSecurity → config-snapshot 产 FacCfg
	//（Requires FacSecurity，解密密文）。留在 main 的只有两件不进图的：
	// role==guard 分支（另一个程序）与心跳首写（对外部观察者的副作用）。
	//
	// 从 cfg 起全部为**模块自声明依赖 + 注册表 + BFS 分层**。
	ks := kstate.New()
	// ★ CfgReg / DataDir 由 config 模块 Init 填（不再 main 直接赋）。
	//   AgentWorkDir / CLISocket / HTTPAddr 仍是启动参数派生的裸字段，
	//   待 ③ 逐步转设施（本轮先保功能不变）。
	ks.AgentWorkDir = agentWorkDir
	ks.CLISocket = opt.cliSocket
	ks.HTTPAddr = opt.httpAddr
	// ★ BootMode 必须真正赋值（此前是「声明了但全仓无赋值」的死字段）。
	//   两个消费方依赖它：
	//     ① pluginhost 的内置插件对账（`ks.BootMode != "failback"` 才做全量对账；
	//        安全模式按 allowlist 装子集，不做对账，否则会因 ExpectedBuiltins 缺失而 panic）；
	//     ② 安全模式根 agent 的类型选择（failback ⇒ safemode 类型）。
	//   取值与 `--boot` 一致（normal | failback）。
	ks.BootMode = opt.boot
	ks.Ctx, ks.Stop = context.WithCancel(context.Background())

	// ★ 装配期心跳：必须在 RunKernelModules **之前**启动。
	//   RunKernelModules 里会加载 26 个外部插件 + 实例化 Python skill 子进程，
	//   冷启动实测 40s+；运行期事件循环要等它完全结束才起。若心跳等到那时，
	//   guard 会在装配中途把 worker 判卡死 SIGKILL（2026-12-06 部署实测：
	//   加载到第 6 个插件就被杀，循环重启）。心跳唯一职责是让 guard 看到 mtime 变新，
	//   与装配/事件循环无关，可以且必须早启；运行期循环起来后停掉它，避免双写。
	stopAssemblyHeartbeat := startHeartbeat(opt.dataDir, ks.Ctx)

	// 装配全部内核模块（缺依赖/环/重名 ⇒ 这里就报错，不必等运行期）。
	//
	// ★ 插件调度已**归位到内核模块**（`internal/kernelmod/pluginhost`，
	// 用户方案 A）：它负责扫元数据缓存、按三形态分流、按依赖时机拉起。
	// main 这里不再有插件调度逻辑 —— 只保留装配后的一点点收尾。
	// ★★ failback 的插件**白名单必须在装配之前**设置。
	//
	// 原因：插件拉起已归位到 plugin-host 模块，而它在**装配期**执行
	// ⇒ 白名单若在装配后才设，插件早已按全量拉起了（受限启动就失效了）。
	//
	// 这是把调度搬进模块后引入的**新时序要求** —— 原先调度在装配后，
	// 所以把 allowlist 放在装配后也无害。迁移时必须重新核对这类顺序。
	//
	// 注意：白名单要的是 plugin.Registry，而它是 stage-host 的产物
	// ⇒ 装配前拿不到。所以这里传 nil 的 registry 只算白名单名（logged），
	// 真正的 SetLoadAllowlist 由装配期的钩子在 registry 就绪后执行。
	// ★ failback 白名单在装配中算（config 模块跑完后 cfgReg 才可用）。
	//   只在 failback 模式下非空；非 failback 立即返回 nil。
	var pendingAllowlist []string
	var allowlistOnce sync.Once

	// 装配全部内核模块（缺依赖/环/重名 ⇒ 这里就报错，不必等运行期）。
	//
	// ★ 插件调度已**归位到内核模块**（`internal/kernelmod/pluginhost`，
	// 用户方案 A）：它负责扫元数据缓存、按三形态分流、按依赖时机拉起。
	// main 这里不再有插件调度逻辑 —— 只保留装配后的一点点收尾。
	if _, err := RunKernelModules(ks, kernelAssembleHooks{
		// 在 stage-host 就绪、插件真正拉起**之前**把白名单设上。
		OnLayerDone: func(_ int, _ []kernelboot.Module) {
			allowlistOnce.Do(func() {
				if cr, ok := kernelmod.MustValueAny(ks, kernelmod.FacCfgReg).(*internalConfig.ConfigRegistry); ok && cr != nil {
					pendingAllowlist = resolveFailbackAllowlist(cr, opt.boot, opt.dataDir)
					if pendingAllowlist != nil {
						if reg, ok := kernelmod.MustValueAny(ks, kernelapi.FacPluginRegistry).(*plugin.Registry); ok && reg != nil {
							reg.SetLoadAllowlist(pendingAllowlist)
						}
					}
				}
			})
		},
	}); err != nil {
		log.Fatalf("[homed] kernel assembly failed: %v", err)
	}
	defer ks.CloseAll()

	// ★ 装配后从设施取回 cfgReg（由 config 模块 Provide）。
	//   main 后续多处使用它（failback / compact / startAgentRuntime / shutdown）。
	cfgReg, _ := kernelmod.MustValueAny(ks, kernelmod.FacCfgReg).(*internalConfig.ConfigRegistry)
	if cfgReg == nil {
		log.Fatalf("[homed] config 模块未提供 FacCfgReg（装配缺陷）")
	}
	// LLM 配置写前留档（config_set 写 core.llm.* 前自动快照），guard 恢复用基线。
	cfgReg.SetLLMSnapshotFile(filepath.Join(opt.dataDir, "llm_snapshot.json"))

	// ★ 数据目录一致性检查（2026-10-18 接线）。
	//
	// 内核有**两处**数据目录来源，且不等价：
	//   -data <dir>              ← systemd 单元，决定 ks.DataDir
	//   core.daemon.data_dir     ← 数据库，决定 ks.Cfg.Daemon.DataDir
	//
	// 不一致时数据会**分裂**：图记忆（memory/graph.db）在 -data 那个目录，
	// 而文本/知识/文档在 DB 那个目录 ⇒ 检索跨目录、备份会漏。
	// 生产当前两者一致，所以从没暴露；但 WebUI 允许改 core.daemon.data_dir
	// 而**没有任何提示**，用户改完重启就会发现"数据丢了"。
	//
	// 这里只告警 + 给出可直接粘贴的修复命令，**不改任何东西**：
	// 静默改 systemd 单元比不提示更危险（改错了服务起不来，而用户不知道
	// 是谁改的）。修复由人执行 —— 命令里已内联 sed 替换。
	if cdir := ks.Cfg.Daemon.DataDir; cdir != "" && cdir != opt.dataDir {
		st := systemd.State{RuntimeDataDir: opt.dataDir, ConfigDataDir: cdir}
		log.Printf("[homed] WARNING: data directories mismatch (data will split):")
		log.Printf("[homed]    -data        = %s (graph memory, plugin Settings.DataDir)", opt.dataDir)
		log.Printf("[homed]    DB data_dir  = %s (text/knowledge/doc)", cdir)
		log.Printf("[homed]    fix command (do not hand-edit the unit; use a drop-in to override ExecStart in production):")
		log.Printf("[homed]    %s", st.SyncCommand(cdir))
	}

	// ★ 挂载内核侧升级执行器（第 3 项：执行权归内核）。
	//
	// 为何在这里而不是在 update 模块的 Init 里：update 模块必须在第 0 层
	// （回滚判定要早于一切模块），而事件总线由 kernelapi 层产出 ——
	// 第 0 层时它还不存在。所以分两段：Init 做回滚与探测，此处订阅
	// update_request 并接管“scope=kernel”的执行。
	//
	// 为何执行权必须在内核而不是插件：插件可以被 disable / auto_start:false，
	// 而升级内核这件事不能依赖一个可被禁用的部件。
	// ★ 注入事件总线（升级进度/结果都要发出去）。
	//
	// 注入的是**安全模块的代理面**（`FacEventBus`），不是裸总线 ——
	// 第⑥次裁定：「是让安全模块代理的接口成为唯一选择」。
	// 升级闭环只发不收，代理面已足够。
	// ★ 能力全部从挂载点按具名设施取（kstate 不持有模块类型）。
	rawBus, _ := kernelmod.MustValueAny(ks, kernelapi.FacEventBus).(kernelapi.EventBus)
	updatepkg.SetEventBus(rawBus)
	defer updatepkg.AttachExecutor(rawBus, ks.DataDir)()

	cfg := ks.Cfg
	ctx := ks.Ctx

	luaVM := kernelmod.MustValue[*luapkg.VM](ks, kernelapi.FacLua)
	sup := kernelmod.MustValue[*supervisor.Daemon](ks, kernelapi.FacSupervisor)
	trk := kernelmod.MustValue[*tracker.Tracker](ks, kernelapi.FacTracker)
	pluginReg := kernelmod.MustValue[*plugin.Registry](ks, kernelapi.FacPluginRegistry)
	agent, _ := kernelmod.MustValueAny(ks, kernelapi.FacAgent).(*agentCore.Agent)

	// 候选消费管线（memory_candidate → 文本记忆 + 蒸馏）：
	// ★ 它不再自己起 goroutine，而是**注册到内核事件循环**由循环推动
	//   （用户裁定「eventloop 也是协调各个模块的核心推动者」）。
	//   记忆候选的**消费**已在主 agent 自己的 `emitMemoryCandidate` 里完成
	//   （它直调自己的文本记忆与蒸馏器，不经输出通道）。
	//   装配侧不再需要任何转发壳 —— 内核循环也不认识 agent 类型。
	var memoryCandidate func(kernelloop.OutputEvent)
	_ = memoryCandidate

	// L1 failback（安全模式）：**不在这里同步跑恢复梯子**（旧实现跑到就 os.Exit，
	// worker 从不进入运行期 ⇒ webui 无机会常驻）。现在安全模式是**常驻**的：
	// 根 agent 是 safemode 类型（buildAgent 在 failback 下切过去），运行期 + webui
	// 正常起来；恢复由 worker 侧的轮次循环（runFailbackResident）推进，
	// 它在下面的运行期起点之后作为 goroutine 启动。

	// ---- 插件已完成调度（plugin-host 模块做的事）----
	//
	// 装配期 plugin-host 已：
	//   ① 扫目录建元数据缓存（ks.PluginCatalog）
	//   ② 按三形态分流（自动启动 / 不自动启动 / 禁用）
	//   ③ 拉起"声明设施已就绪"的插件；挂起"等更晚设施（如 agent）"的
	//      （挂起项经 syncbus 在 agent 就绪时自动拉起，见 pluginhost/waiter.go）
	if cat, ok := kernelmod.MustValueAny(ks, kernelapi.FacPluginCatalog).(*pluginhost.PluginCatalog); ok {
		log.Printf("[homed] plugin scheduling done: %d metadata cached, %d loaded",
			cat.Size(), len(pluginReg.ListLoadedPlugins()))
	} else {
		log.Printf("[homed] plugin scheduling done: %d loaded", len(pluginReg.ListLoadedPlugins()))
	}

	// 插件加载完成后再回收空闲页：大值（如老版聊天记录）可能在这一步被搬走/删除，
	// 而 SQLite 的 DELETE 不会缩小文件。
	compactConfigDB(cfgReg)

	// ★★ 装配到此**结束**。以下是**运行期**：由事件循环把已装好的东西推动起来。
	//
	// 用户裁定：「装配是装配，事件循环是事件循环，本来就是不相干的两件事」。
	// ⇒ agent.Start()（agentloop）、心跳、定时器、事件投递全部从这里开始，
	//   不再散落在装配点。
	stopAgent := startAgentRuntime(cfgReg, pluginReg, agent, logDir, ctx)
	// 装配期心跳已早在 RunKernelModules 之前启动；运行期循环一起就停掉它，
	// 由事件循环的定时任务接管（避免双写）。
	stopLoop, lerr := startRuntime(ks, logDir, ctx, heartbeatPath, agent.Start, periodicOf(agent),
		kernelmod.MustValue[*agentIO.IOManager](ks, kernelapi.FacIO), memoryCandidate)
	if lerr != nil {
		log.Printf("[homed] runtime loop failed to start: %v", lerr)
	}
	// 运行期循环已接管心跳（定时任务）：停掉装配期心跳，避免双写。
	if stopLoop != nil {
		stopAssemblyHeartbeat()
	}
	stopAll := func() {
		if stopLoop != nil {
			stopLoop()
		}
		stopAgent()
	}
	defer stopAll()

	_, closeIPC := startIPCServer(opt.dataDir, opt.boot, agent)
	defer closeIPC()

	restartCh := startSupervisorRuntime(sup, trk, agent)

	// 内核控制通道（WebUI 的重启/关机按钮走这里）。
	//
	// ★ 注入**时序无关**：plghost 用 lazyKernelControl 晚绑定
	//   （internal/plugin/registry.go:444），每次调用 resolve() 按当前注入值
	//   解析。旧注释声称"必须在插件加载前注入、晚了按钮永远不可用"——
	//   那描述的是一个**已被 lazyKernelControl 修掉的旧需求**，留着只会误导
	//   下一个人去调装配顺序。
	pluginReg.SetKernelControl(&kernelControlImpl{restartCh: restartCh})

	// ★ 安全模式常驻恢复：运行期（safemode agent + webui）已起之后，才起恢复循环。
	//   它在后台推进确定性梯子；成功则 os.Exit(exitRecovered) 交回 guard，
	//   预算耗尽则写 rounds.json（Exhausted）后常驻等用户选择（继续/重启）。
	if opt.boot == "failback" {
		go runFailbackResident(opt.dataDir, cfgReg, luaVM,
			kernelmod.MustValue[*agentProvider.ProviderManager](ks, kernelapi.FacLLM),
			kernelmod.MustValue[string](ks, kernelapi.FacBaseAPIKey))
	}

	log.Printf("[homed] main agent started, model=%s base=%s sources=%d adapters=%d",
		cfg.LLM.Model, cfg.LLM.BaseURL, len(cfg.LLM.Sources), len(luaVM.ListAdapters()))
	log.Printf("[homed] kernel ready, waiting for plugin IO...")

	// ---- 等待退出信号 ----
	//
	// 心跳已由**运行期事件循环**登记（见上面的 startRuntime），停止它 = 停循环。
	// stopKernelModules：热更新路径（os.Exit 跳过 defer）下也要跑模块关闭。
	// CloseAll 幂等（第二次 Closers 已空）⇒ 与 defer 并存是安全的。
	stopLoopFn := func() {
		if stopLoop != nil {
			stopLoop()
		}
	}
	waitForShutdown(ctx, opt.dataDir, restartCh, stopLoopFn, pluginReg, trk, cfgReg, sup,
		func() {
			if err := ks.CloseAll(); err != nil {
				log.Printf("[homed] module shutdown: %v", err)
			}
		})
}
