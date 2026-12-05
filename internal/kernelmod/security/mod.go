// Package security 是 security 模块：**安全防火墙**（Secret Firewall + 边界闸门）。
//
// ## 它是什么（用户裁定 2026-10-26）
//
// > 安全模块不是独立的模块吗？core 发出的请求和 device 返回的请求都会
// > 经过安全模块审查，通过才能进行下一步，否则会被拦截 —— 相当于安全模块
// > 就是横在其他所有模块与 core 之间的一堵墙。
//
// 所以本模块不是"某项能力"，而是**数据面边界**：
//
//	Core ──出向审查──▶ 外部（device / plugin / channel）
//	Core ◀─入向审查── 外部
//
// 落地形态是**显式代理**（用户确认的说法只是方便解耦）：把 KernelState 上
// 的公共挂载点换成本模块产出的安全对象，业务模块继续认为自己直接对端交互。
//
// ## 依赖与分层位置
//
//	config → security → memory / knowledge / agent / device / pluginhost
//
// 只依赖 config：它需要 `core.security.enabled` 与 `ks.DataDir`。
// ★ 刻意**不依赖 agent**：agent 之后要用 `ks.Security`，反之成环。
//
// ## 与 Group 0 的关系（重要）
//
// 密钥与变量库必须在**任何读 core.llm.* 的操作之前**就绪（config 模块的
// 注释记录了 401 invalid api key 的实测故障）。而读 `core.llm.*` 发生在
// `cfgReg.ToConfig()`（Group 0）里，**早于**本调度器。
//
// ⇒ 本模块把密钥与 Store 的装配放进 Init，但**同时**提供
// `Prepare()` 供 Group 0 在 ToConfig 之前调用（幂等）。
// 这正是原先 cmd/homed 里那段"必须前移"的代码的归宿。
package security

import (
	"fmt"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"log"
	"path/filepath"
	"sync"

	"github.com/JianFeeeee/HologramAgent/internal/config"
	"github.com/JianFeeeee/HologramAgent/internal/events"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
	sec "github.com/JianFeeeee/HologramAgent/internal/security"
)

// 出参槽：Prepare 的幂等缓存（**装配器私有**，不对外暴露）。
//
// ★ 与已删除的 security.RuntimeGlobal() 的区别：
//
//	· 那个是**公开访问器**，任何包都能取 ⇒ 成了绕过 kstate 的第二条通道
//	· 这个是**本模块私有**，只用于"Prepare 只跑一次"，产物同时挂到
//	  ks.Security —— 外部一律从 ks 取，没有第二条通道
var (
	preparedMu sync.RWMutex
	prepared   *sec.Runtime
)

func preparedRuntime() *sec.Runtime {
	preparedMu.RLock()
	defer preparedMu.RUnlock()
	return prepared
}

func setPreparedRuntime(rt *sec.Runtime) {
	preparedMu.Lock()
	prepared = rt
	preparedMu.Unlock()
}

// Module 提供安全防火墙设施。
type Module struct{}

func (Module) Name() string { return "security" }
func (Module) Requires() []string {
	// ★ 需要裸总线（FacEventBusRaw）才能劫持它、并把代理面注册到 FacEventBus。
	// 这是**装配期的依赖**（新增一条边，属于装配语义的正常变化：安全模块
	// 确实需要总线才装得上闸门）。分层会把它排到 kernel-api 之后。
	return []string{kernelmod.FacCfgReg, kernelmod.FacDataDir, kernelapi.FacEventBusRaw}
}
func (Module) Provides() []string {
	return []string{kernelmod.FacSecurity, kernelapi.FacEventBus, kernelapi.FacEventDispatch}
}

func (Module) Init(ks *kstate.State) error {
	// ★ 从设施取（2026-12-04，Group 0 进图）：本模块 Requires FacCfgReg +
	//   FacDataDir，config 模块已 Provide。不再读 ks.CfgReg/ks.DataDir 裸字段。
	cfgReg, _ := kernelmod.MustValueAny(ks, kernelmod.FacCfgReg).(*config.ConfigRegistry)
	if cfgReg == nil {
		return fmt.Errorf("security 模块：FacCfgReg 未提供 —— config 模块必须先完成")
	}
	dataDir := kernelmod.MustValue[string](ks, kernelmod.FacDataDir)
	if dataDir == "" {
		return fmt.Errorf("security 模块：FacDataDir 未提供 —— config 模块必须先完成")
	}
	rt, err := Prepare(dataDir, cfgReg)
	if err != nil {
		return err
	}
	// ★ 记录表是**可选读面**：没有它时判定退化为 fail-open（存量契约）。
	//   装它不需要改 Requires —— 缺了不致命，而多声明一条会让"裸 security
	//   单测"被迫构造整张表。
	if impl, ok := ks.Require(kernelapi.FacAgentRegistry); ok {
		if reg, _ := impl.(kernelapi.AgentRegistry); reg != nil {
			rt.SetAgentRegistry(reg)
		}
	}
	ks.Provide(kernelapi.FacSecurity, rt)

	// ★ 把安全策略注入**总线本体**（用户 2026-10-28 指正：「eventbus 上所有
	// 事件都要接受安全模块的监控」）。
	//
	// 为何必须在总线上而不是只在 internal/sdk/events.go：
	// 后者只盖住了 s.Events() 那**一条**路径，而插件还有 s.Publish /
	// s.Subscribe / s.EventBus() 三条能拿裸总线的路。不装在这里，
	// “安全监控”就只对合规者生效。
	//
	// ★ rt 为 nil 或未 enable 时**仍然装**：enable=false 关掉的是凭据替换，
	// “插件不许发 raw_input”这类授权与密钥无关（见 EventPolicy 头注释）。
	// 不装就等于默认放行全部事件，方向错误。
	// ★ 事件总线从挂载点取（kstate 不持有模块类型）。
	// 必须装在这里而不是只在 SDK 层：插件有四条路径能拿裸总线，
	// 不装在总线上"安全监控"就只对合规者生效。
	// ★ 取的是 **Raw**（裸总线）：装配侧只有两个地方能碰到它 —— 创建它的
	//   kernel-api，和这里（劫持它 + 把它挡在消费方可达面之外）。
	rawBus, _ := kernelmod.MustValueAny(ks, kernelapi.FacEventBusRaw).(*events.Bus)
	if rawBus == nil {
		return fmt.Errorf("security: facility %q is not provided - the kernel-api module "+
			"must create the raw event bus first", kernelapi.FacEventBusRaw)
	}
	// ① 劫持原始接口：授权 + 出入向脱敏都在总线内部生效（已有能力）。
	if g := sec.AsEventGuard(rt); g != nil {
		rawBus.SetGuard(g)
	}
	// ② 注册代理面：此后消费方 `Require(FacEventBus)` 拿到的只有它。
	proxy := sec.AsEventBus(rawBus, "")
	if proxy == nil {
		return fmt.Errorf("security: failed to register the event bus proxy")
	}
	ks.Provide(kernelapi.FacEventBus, proxy)
	// ③ 提供**投递驱动者的注入点**：运行期事件循环经它把自己的 Dispatcher
	//    挂到裸总线上（裸总线本身不出 security 的手）。
	if sink := sec.AsEventDispatchSink(rawBus); sink != nil {
		ks.Provide(kernelapi.FacEventDispatch, sink)
	}
	if rt.Enabled() {
		rawBus.Publish(secReadyEvent(rt))
	}
	return nil
}

func init() { kernelmod.Register(Module{}) }

// Prepare 装配安全运行时（**幂等**）。
//
// 可在 Group 0（`cfgReg.ToConfig()` 之前）先调一次，也可以由模块 Init 调。
// 第二次调用直接返回已装好的实例 —— 因为 `InitGlobal` 会重读并重建变量库，
// 而那会在 ToConfig 已经解出密文之后把 Store 换掉，徒增风险。
//
// 返回的 Runtime 里带着 Store 与 Gate（边界闸门）。
func Prepare(dataDir string, cfgReg *config.ConfigRegistry) (*sec.Runtime, error) {
	// 幂等：Group 0 与模块 Init 都会调它，但只能装一次。
	//
	// ★ 为什么幂等状态放在**本模块**而不是 security 包（2026-11-04）：
	// 原先靠 `security.RuntimeGlobal()` 判断"装过没有"，那让 security 包
	// 持有一份进程级单例 —— 而单例绕开了内核统一挂载点
	// （kstate.State.Security），导致"哪一份才是权威"取决于装配顺序。
	//
	// 现在幂等状态是**装配器的私有状态**：它只保证 Prepare 只跑一次，
	// 产物交给内核挂到 ks.Security，其它模块一律从 ks 取。
	if rt := preparedRuntime(); rt != nil {
		return rt, nil
	}
	if cfgReg == nil {
		return nil, fmt.Errorf("security: cfgReg is nil")
	}
	if !cfgReg.GetBool("core.security.enabled", true) {
		// 显式关闭：装一个空 Runtime（所有闸门零成本透传），
		// 而不是留 nil 让调用点各自判断。
		rt := sec.NewDisabledRuntime()
		setPreparedRuntime(rt)
		log.Printf("[security] module disabled by config (core.security.enabled=false)")
		return rt, nil
	}

	// ★ 先收敛敏感文件权限，再读密钥。
	//
	// 顺序有意为之：内嵌主密钥把密钥放进了 0755 的二进制里，而 config.db
	// 出厂是 0644 ——「能读二进制就能解密数据库」。收紧到 0600/0750 是本机
	// 缓解手段，必须在服务开始读写之前生效。失败不致命（权限问题不该让服务
	// 不可用），但要逐条响亮记录。
	if hr := sec.HardenDataDir(dataDir); len(hr.Changed) > 0 {
		log.Printf("[security] hardened %d file permissions (necessary mitigation for embedded-key scenario): %v",
			len(hr.Changed), hr.Changed)
	}

	key, keySrc, err := sec.LoadOrCreateKey(dataDir)
	if err != nil {
		return nil, fmt.Errorf("security key init failed (refusing to start in degraded mode): %w", err)
	}
	oldKeys, err := sec.LoadKeyring(dataDir, key)
	if err != nil {
		return nil, fmt.Errorf("security keyring load failed (refusing to silently pick wrong key): %w", err)
	}
	// ★ 内嵌钥上台时，磁盘钥必须继续参与**解密**。
	// 否则用磁盘钥加密过的老机器升级后会全部解不开 ⇒ 服务起不来；
	// 用户此时若"重建库"，凭据一次性全丢 —— 恰好与内嵌的初衷相反。
	if extra := sec.AdditionalDecryptKeys(dataDir, key); len(extra) > 0 {
		oldKeys = append(oldKeys, extra...)
	}
	if len(oldKeys) > 0 {
		log.Printf("[security] loaded %d historical/extra key(s) (smooth rotation + embedded migration)", len(oldKeys))
	}

	// ★ 2026-11-04：改用 sec.New + Load，不再走 InitGlobal（包级单例已删）。
	//
	// 变量库的唯一事实来源是**模块产出的 Runtime**（挂在 ks.Security 上），
	// 各消费方从自己的注入面取（AgentConfig.Security / ProviderManager /
	// plugin.Registry）。这条路径取代了原先"单例 + 各处 Global()"的双轨。
	store, err := sec.MustStore(sec.Options{
		Path:    filepath.Join(dataDir, "security", "variables.json"),
		KeyFn:   func() ([]byte, error) { return key, nil },
		OldKeys: oldKeys,
		Enabled: true,
	})
	if err != nil {
		return nil, fmt.Errorf("security variable store load failed (will not silently rebuild): %w", err)
	}

	// 配置落盘用的子密钥（域隔离：与别名密钥不共用）。
	//
	// ★ 2026-11-04（T3.2）：不再装全局单例，构造后**注入 cfgReg**。
	// 注入必须早于下面的 EncryptExistingSecrets —— 它要靠 codec 加密存量明文。
	cfgCodec, err := sec.NewConfigCodec(key, oldKeys)
	if err != nil {
		return nil, fmt.Errorf("config-encryption subkey derivation failed: %w", err)
	}
	cfgReg.SetCodec(cfgCodec)
	// 把库里仍是明文的敏感项就地加密（幂等；升级路径必须跑）。
	if n, merr := cfgReg.EncryptExistingSecrets(); merr != nil {
		log.Printf("[security] existing sensitive config encryption incomplete (some entries still plaintext): %v", merr)
	} else if n > 0 {
		log.Printf("[security] encrypted %d existing sensitive config entries", n)
	}

	// E-2：备份跨机器恢复的诊断（症状极具误导性，一次性说清事实）。
	if okN, badN, aerr := cfgReg.AuditSecrets(); aerr == nil && badN > 0 {
		log.Printf("[security] WARNING: %d ciphertext entries cannot be decrypted with current master key (%d decryptable) — "+
			"likely a config.db restored from another machine without its master key", badN, okN)
	}

	rt := sec.NewRuntime(store)
	rt.SetCodec(cfgCodec)
	setPreparedRuntime(rt)

	// ★ 全局策略基线（部署方兵底，用户 2026-10-29 裁定选项 B）。
	//
	// 它必须在这里装（而不是等模块 Init）：`Prepare` 可能在 Group 0 被
	// 提前调一次，而工具可能在那之后任意时刻被执行 —— 策略若晚一步生效，
	// 就存在一个“工具已在跑、但黑名单还没上”的窗口。
	//
	// 注：配置里全空/全 false 时得到零值 Policy（不限制），
	// 与加配置前的行为逐字一致。
	ApplyPolicyFromConfig(rt, cfgReg)

	log.Printf("[security] module enabled (key source %s, %d variables, config-at-rest encryption on)",
		keySrc, store.Count())
	return rt, nil
}

// secReadyEvent 构造"安全防火墙已装配"事件。
//
// 为什么带 enabled 与 variables：状态面要能回答"审查是否真的在生效"，
// 而"配置开了但装配失败"与"配置显式关闭"是两件不同的事。
func secReadyEvent(rt *sec.Runtime) *events.Event {
	return &events.Event{
		Type:   events.EventSecurityReady,
		Source: "kernelmod/security",
		Payload: map[string]interface{}{
			"enabled":   rt.Enabled(),
			"variables": rt.Count(),
		},
	}
}
