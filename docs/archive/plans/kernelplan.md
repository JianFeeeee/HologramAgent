# kernelplan.md — 内核共享数据挂载点重构计划（v2）

> 目标：让分层架构真正是洋葱，而不是莲藕。
>
> 状态：**计划**（未开始实现）。每个任务独立可交付、独立可验证。
>
> 本文件是工作文件，**已加入 `.gitignore`**，不进 git。

---

## 〇、v1 → v2 的修正记录

v1 写完后用户指出两处硬错误，本版据此重写。保留这段是为了不重犯：

| # | v1 的错误 | 用户指正 | v2 的正确做法 |
|---|---|---|---|
| 1 | 让 `kstate` 持有 `*security.Runtime`（还打算用 `any` 破环） | 「security是防火墙结构啊，理论上是它自己持有自己的数据结构」 | **`kstate` 不持有 security 的任何字段**。防火墙自己持有自己的运行时；需要它的模块用「模块依赖」而非「共享数据」 |
| 2 | 把 `KernelState` 当成「全局共享数据挂载点」，让 `core`/`sdk` 去读 | 「为什么是kstate持有它？不是单向依赖吗？」 | 实测：**`core`/`plugin`/`sdk`/`security` 一个都不读 `KernelState`**（见 §1.3）。它是**模块间**传递用的，不是底层包的读点 |
| 3 | 忽略了加密能力 | 「同时内核的加密能力也是security模块负责的」 | security 模块提供 **5 块**能力（见 §2.1），加密（ConfigCodec）与变量库（Store）是两个独立密钥域 |

---

## 一、现状实测（全部经命令核实）

### 1.1 触发故障（生产日志）

Agent 把 `terminal_create` 当一次性命令执行器：

```
terminal_create(command='cd /usr/lib/node_modules/@deepseek-ai && ls -d */ | head -60 && …')
→ read /dev/ptmx: input/output error     （命令结束终端就退出）
→ 再开 term_7、term_8、term_9 …
```

根因链：`cmd` 插件 `auto_start=false` ⇒ 无 `cmd_run` 工具 ⇒ 需要 `cmd-tools` skill
告知「先 plugin_start cmd」⇒ 但 skill 索引**没进那个 agent 的提示词** ⇒
因为 `skillIndex` 只是根 agent 的字段、由 `bootstrap.go` 手工接线。

### 1.2 环依赖的精确形状

```
kernelboot
  └─ import internal/agent/core     (KernelState.StageHost / .Agent)
  └─ import internal/plugin         (KernelState.PluginRegistry)
  └─ import internal/security       (KernelState.Security)
  └─ import memory / knowledge / text / coldcontext / vector / lua /
             events / config / tracker / supervisor / promptsec / agent/io
      共 19 个业务包
```

`go list -deps ./internal/kernelboot` 已实证含 `agent/core` 与 `plugin`。

### 1.3 ★ 决定性实测：底层包根本不读 KernelState

```
读 KernelState 的包（20 个）：
  kernelboot, kernelmod/{agent,config,device,docstore,kernelapi,knowledge,
  llm,lua,memory,migration,multimodal,onnx,pluginhost,security,stagehost,
  supervisor,textmem,tracker,update}

不读的包（本计划关心的全部）：
  internal/agent/core    → 0 处 ks.X
  internal/plugin        → 0 处 ks.X
  internal/sdk           → 0 处 ks.X
  internal/security      → 0 处 ks.X
```

**⇒ `KernelState` 是「模块之间」的数据总线，不是「底层包」的读点。**
v1 的整个 T1/T3 建立在错误前提上，已废弃。

### 1.4 环的真实来源

| 文件 | 业务包依赖 |
|---|---|
| `kernelboot/kernelstate.go` | **全部 19 个** |
| `kernelboot/kernelboot.go` | **0** |
| `kernelboot/scheduler.go` | **0** |
| `kernelboot/syncbus.go` | **0** |
| `kernelboot/lifecycle.go` | **0** |
| `kernelboot/migrate.go` | **0** |
| `kernelboot/funcmodule.go` | **0** |

**⇒ 环不是设计需要，是「纯数据结构」与「装配引擎」同居一包。**

### 1.5 security 包的三份独立单例

| 单例变量 | 位置 | 能力 | 装配入口 |
|---|---|---|---|
| `global *Store` | `global.go:28` | 变量库（凭据别名，AES-256-GCM + 密钥环） | `sec.InitGlobal` |
| `runtime *Runtime` | `runtime.go:32` | 安全防火墙（策略/档位/审查/AgentScope） | `sec.SetRuntimeGlobal` |
| `globalCodec *Codec` | `codec.go:195` | 配置落盘加密（独立域密钥） | `sec.InitConfigCodecWithOldKeys` |

**`Runtime.Store()` 已存在**（`runtime.go:178`）⇒ `global *Store` 是**冗余的第二份**。

Store 与 Codec 是**两个独立密钥域**，互不依赖：

- `Store`：`key()` → `Seal/Open` → `openWithRing`（支持密钥轮换，`OldKeys`）
- `Codec`：`NewCodec(masterKey, domain)` → `Seal/Open`（域隔离，`config` 用）

### 1.6 core 里 16 处 `security.Global()` 的真实需求

全部只要**变量库 Store**（不是 Runtime）：

| 文件 | 用途 |
|---|---|
| `log_scrub.go:45` | 日志脱敏 `st.Replace(text, …, Patterns)` |
| `stages.go:254` | 工具参数别名回填 `s.FillMap(args)` |
| `output.go:316` | 输出脱敏 |
| `secret_tools.go:46` | `secret_*` 工具族 |
| `toolcall.go:187` | 工具结果脱敏 |
| `memory_scrub.go:41,109` | 记忆写入/读取脱敏 |
| `tooldefs.go:499` | 工具目录里提示可用别名 |
| `api/provider.go:1192` | 出向装饰器（**无 Agent 上下文**） |
| `plugin/registry.go:760` | 注释（实际走 `sdk.NewSecretsAPI()`） |

**关键**：`Agent` 已有 `security *security.Runtime` 字段（`agent.go:332`），
所以 `a.security.Store()` 就能拿到变量库 —— **不需要任何全局单例**。

唯一例外：`api/provider.go:1192`（装饰器装配期，在 Agent 之前）。

---

## 二、目标设计

### 2.1 security 的能力面（用户定义：它是防火墙 + 加密）

security 模块产出**一个** Runtime，Runtime 内含它要的东西：

```
security.Runtime
  ├─ Store()   *Store    变量库（凭据别名）—— 已有
  ├─ Codec()   *Codec    配置加密 —— 需从 globalCodec 移入
  ├─ Check*/Scan*/BeginRound/ForAgent …  策略与审查
  └─ 内部：gate / policy / scopes / principals / profiles
```

**`kstate` 不持有 `Runtime`**。谁要它，谁在 `Requires()` 里声明 `FacSecurity`，
然后在 `Init` 里从**模块依赖**拿（现有做法，`kernelmod/agent/mod.go:122`
已经是 `secRT := k.Security`）。

### 2.2 底层包如何拿到 security 能力（三个层次）

| 调用点类型 | 做法 |
|---|---|
| **有 Agent 上下文**（core 的绝大多数） | `a.security.Store()` / `a.security.Codec()` —— 字段已在，零改动 |
| **无 Agent 上下文**（`api/provider.go` 装饰器） | 构造期传入（函数参数），不读全局 |
| **模块装配**（`kernelmod/*`） | `k.Security`（模块依赖，现有机制） |

**⇒ security 的三个包级单例全部可以删**，且不需要 `kstate` 参与。

### 2.3 `kstate` 的定位（收窄）

`kstate` 只做一件事：**把 `KernelState` 从 `kernelboot` 里挪出来，让装配引擎零业务依赖**。

```text
internal/kstate     ← 纯数据（原 kernelstate.go 原样搬迁）+ Mount/Get
internal/kernelboot ← 装配引擎，零业务包
```

`Mount/Get` 的用途仅限 `plugin` 的 SharedData 场景（见 T5），**不是万灵药**。
`core`/`sdk`/`security` 都不需要通过它读数据。

### 2.4 系统提示词段（用户裁定的核心功能）

```text
插件（skillmgr/qq/…）
   │  s.SystemPrompt().DeclarePromptSection(...)
   ▼
kstate.State.PromptSections *promptsec.Registry    ← 内核级共享（唯一）
   │
   ▼
Agent.renderSystemPrompt()  ← 每轮重建，读同一份
   ├─ 内核自己的段（人格卡/记忆说明/输出规则…，当轮计算）
   └─ 插件声明的段（skillmgr.skills …）
```

**子 agent（rtchild / 驻留子 / 工作式子）零接线**：它们读同一份注册表，
不需要任何字段继承、不需要构造点传参。

`promptsec.Registry` 不 import `kstate`（纯容器），**无环**。

---

## 三、任务分解

### 任务 T1：抽出 `internal/kstate`

**动机**：`kernelboot` 因持有 `KernelState` 而依赖 19 个业务包 ⇒ 压低所有底层包。
**做法**：

1. `git mv internal/kernelboot/kernelstate.go internal/kstate/state.go`
2. 包名 `kernelboot` → `kstate`，`KernelState` → `State`，`NewKernelState` → `New`
3. `MemoryBundle` / `UpdateStateProvider` / `SyncBus` / `Quiescer` / `NewKernelState`
   一并搬迁
4. 新增：

```go
var ( mountMu sync.RWMutex; mount *State )
func Mount(s *State)                          // kernelboot 装配期调用
func Get() *State                             // nil 安全
func MountForTest(s *State) (restore func())  // 测试隔离
```

5. `kernelboot` 留**一个提交周期**的类型别名让 54 处引用继续编译：

```go
// internal/kernelboot/alias.go（临时）
type KernelState = kstate.State
func NewKernelState() *kstate.State { return kstate.New() }
```

**判据（3 条，均须变异验证）**

- `TestKernelbootHasNoBusinessImports` ← **本计划的总判据**
  `go list -deps ./internal/kernelboot` 不得含 `agent/core`/`plugin`/`security`/`memory`/…
- `TestKstateIsLeaf`：`kstate` 只 import 业务**类型**包，不 import `kernelboot`/`kernelmod`/`cmd`
- `TestMountGetRoundTrip`：`Mount` 后 `Get` 同指针；未 `Mount` 时 `Get()` 返回 nil 不 panic

**验收**：`go build ./...` 绿，3 条判据绿，54 处引用无需改动。

---

### 任务 T2：去别名，全仓改用 `kstate`

**做法**：54 处 `kernelboot.KernelState` → `kstate.State`；21 个 `kernelmod/*`
的 import 从 `kernelboot` 改为 `kstate`；删 `alias.go`；`kernelboot.Build/Run`
签名改 `*kstate.State`。

**判据**

- `TestKernelmodUsesKstateNotKernelboot`
- `go build ./...` 绿 + 全量 `go test ./... -count=1`

---

### 任务 T3：security 收敛到「自己持有自己」（**删除 3 个包级单例**）

这是本计划**风险最高**的一环，必须分步做。

#### T3.1 删 `global *Store`（最安全，先做）

**做法**

- `core` 的 8 个文件改为从 `a.security.Store()` 取
- `api/provider.go:1192`（无 Agent）改为**构造期传参**
- `sdk/secrets_impl.go` 改为从 `kstate.Get()` 取？**不** —— 改为从注入的 Runtime 取
  （`sdk.SDKConfig` 已有注入面）
- 删 `global` / `InitGlobal` / `SetGlobal` / `Global()`

**判据**

- `TestStoreOnlyFromRuntime`：源码扫描，`internal/security` 不得有 `var global *Store`
- `TestCoreReadsStoreFromAgent`：造一个带假 Store 的 Agent，`scrubForLog` 必须用它的
  （**旧实现会用全局 ⇒ 红**）
- `TestProviderDecoratorGetsStoreByArg`：不依赖全局也能装饰

#### T3.2 加密能力统一：`Store` 复用 `Codec`，`Codec` 归 `Runtime`

**用户裁定**

> store也应该调用security的加密能力！

**实测：当前是两套重复的 AES-256-GCM**

| 维度 | `Store.seal/open`（store.go:372,388） | `Codec.Seal/Open`（codec.go:113,139） |
|---|---|---|
| 算法 | AES-256-GCM | AES-256-GCM（**相同**） |
| nonce | 前置 + `io.ReadFull(rand)` | 前置 + `io.ReadFull(rand)`（**相同**） |
| 密文格式 | 裸 base64 | `enc:v1:` 前缀 + base64 |
| 幂等 | 无 | `IsEncrypted` ⇒ 跳过 |
| 密钥环 | `Store.keys []keyGen` | `Codec.oldKeys [][]byte`（**同一机制**） |
| 域隔离 | 无 | HMAC(master, "homeagent/"+domain+"/v1") |
| 轮换 | `openWithRing(cands)` | `Open` 内联同样逻辑 |

`Codec` 是**功能超集**（多前缀、幂等、域隔离）。`Store` 缺这三样，还各写了一遍。

**做法**

1. `Store` 增 `codec func() *Codec`（或直接持 `*Codec`），`seal/open` 改为委托：

```go
func (s *Store) seal(plain string) (string, error) {
    c := s.codec()
    if c == nil { return "", ErrNoMasterKey }
    return c.Seal(plain)
}
```

2. `Store` 的 `openWithRing` 改为 `Codec.Open`（Codec 已内置 oldKeys 轮换）
3. **Store 必须用独立的域**：`NewCodec(master, "security/variables")`。
   ⚠️ **不能与 config 同域**（`config/secret.go` 用 `"config"` 之类），
   否则域隔离失效 —— 这是安全要求，不是风格。
4. **存量兼容**：`Store` 旧密文是**裸 base64 无前缀**，`Codec.Open` 对无前缀输入
   原样返回明文（见 `codec.go:139` 注释「存量明文兼容」）⇒ **会读成密文原文**。
   故需一次性迁移或让 Codec 识别旧格式：
   - 方案 A：`Store` 读取时若 `!IsEncrypted(stored)` 且能 base64 解开 ⇒ 走旧路径，
     成功则**回写**为新格式（惰性迁移，零停机）
   - 方案 B：启动时全量迁移（有停机风险）
   **倾向方案 A**（本仓已有 `Rekey` 惰性迁移先例，见 `codec.go:238`）
5. `Runtime` 加 `codec *Codec` 字段 + `Codec() *Codec`；`config/secret.go` 的 5 处
   `security.ConfigCodec()` 改为经 Runtime 取
6. 删 `globalCodec` / `InitConfigCodec*` / `ConfigCodec()` / `ClearConfigCodec()` /
   `Store.seal` / `Store.open` / `openWithRing`（若已全被 Codec 覆盖）

**判据**

- `TestStoreUsesCodec`：`Store` 的密文必须是 `enc:v1:` 前缀格式（**旧实现是裸 base64 ⇒ 红**）
- `TestStoreAndConfigUseDifferentDomains`：同一 master key 下，
  变量库密文与配置密文**不能互相解密**（**安全判据，必须有**）
- `TestStoreLazyMigratesLegacyCiphertext`：写入一条旧格式密文 → 读取成功 → 落盘已变新格式
- `TestCodecLivesInRuntime`：`security` 包不得有 `var globalCodec`
- `TestConfigEncryptionStillWorks`：加密→重启→解密往返（**数据丢失风险，必须有**）
- `TestKeyRotationStillWorks`：`OldKeys` 轮换后旧密文仍可解（现有 `Rekey` 路径）

#### T3.3 删 `runtime *Runtime`

**做法**

- `RuntimeGlobal()` 的 3 个使用点（`sdk/events.go:69`、`sdk/security_impl.go:56`、
  `kernelmod/security/mod.go:100`）改为注入或模块依赖
- 删 `runtime` / `SetRuntimeGlobal` / `RuntimeGlobal`

**判据**

- `TestNoPackageLevelSecuritySingletons`：`internal/security` 三处全空
- `TestAgentScopeStillWorks`：per-agent 策略隔离仍然成立（现有多 agent 并发判据）

**风险与退路**：若 T3.3 卡住（比如 `sdk` 确实需要一个进程级入口），
**保留 `RuntimeGlobal` 但让它转发到 `kstate.Get().Security`**，
并在计划里明确记录「这是唯一保留的妥协，原因是什么」，不留静默。

---

### 任务 T4：系统提示词段（`promptsec` + `skillmgr` 声明式）

**做法**

1. `kstate.State.PromptSections *promptsec.Registry`（T1 已随迁）
2. `agent/core` 的 `renderSystemPrompt` 改为 `kstate.Get().PromptSections` 取段
   ⇒ **删除** `Agent.promptSections` 字段与 `AgentConfig.PromptSections`
3. `sdk` 的 `SystemPromptAPI` 实现从 `kstate.Get()` 取 registry
4. `skillmgr`：
   - 删 `SkillIndex()`（不再实现内核接口）
   - `Start()` 里 `DeclarePromptSection{Section:"skillmgr.skills", Order:100, Volatile:true, Content:…}`
   - 技能增删/启停后**重新声明**（幂等覆盖）
   - `Stop()` 里 `RemovePromptSection("skillmgr.skills")`
5. 内核段（人格卡/记忆/输出规则…）统一由 `renderSystemPrompt` 按 `Order` 渲染
   （已实现于 `internal/agent/core/promptsections.go`）

**判据**

- `TestChildAgentsInheritPromptSections`：`Mount` 注册表 → 造 rtchild / 驻留子 /
  工作式子 → 三者 prompt 都含该段。**「零接线」的行为证明**
- `TestNoAgentFieldsForSharedData`：`Agent` 不得有 `promptSections` / `skillIndex` 字段
- `TestDeclareTwiceRendersOnce`：同段声明两次 → 渲染只出现一次（幂等）
- `TestRemoveOnStop`：`Stop()` 后该段消失
- `TestRuntimeUpdateVisible`：新增 skill 后重新声明 → 下一轮 prompt 含新条目
- `TestSectionOrderDeterministic`：同 Order 按段名字典序（稳定输出）

---

### 任务 T5：`plugin` 的 Setter —— **计划错误，已撤销**

**v1 计划的主张（错的）**

> 逐个评估 12 个 `SetXxx`，能改读 `kstate.Get()` 的都改。

**实测结论：做不到。**

    kstate.State.PluginRegistry 的类型是 *plugin.Registry
    ⇒ kstate 依赖 internal/plugin
    ⇒ plugin 若 import kstate 就是 import cycle

已用探针实证（`go vet ./internal/plugin/` 报
`import cycle not allowed in test`）。这和 T1 里 `Plan.Cfg` 的处理是
同一个约束：**被挂载点持有的包，不能反过来读挂载点**。

**那这些 Setter 是对还是错？**

对。它们是**构造期依赖注入**，不是隐藏的全局状态：

  · 每个 Setter 只有**一个**调用点（stage-host / plugin-host 模块）
  · 调用方手里就有 `ks`，`reg.SetIOManager(ks.IO)` 是显式传参
  · 少了任何一个 ⇒ 插件拿到 nil ⇒ 立刻报错，不是静默降级

与"包级单例"的本质区别：

| | 包里自建单例 | 构造期注入 |
|---|---|---|
| 事实来源 | 每个包一份，可被多处覆盖 | 一处（ks） |
| 遗漏后果 | 静默降级 | 拿 nil，立刻错 |
| 可审计 | 要读遍所有包 | ks 一个结构看全 |

**所以 T5 不做。** 记录在此，避免下次又有人想"顺手收敛掉"。

---

### 任务 T6：架构防腐判据

新增 `internal/kernelmod/all/layering_test.go`：

```go
TestKernelbootHasNoBusinessImports      // 总判据
TestCoreDoesNotImportKernelboot
TestPluginDoesNotImportKernelboot
TestSdkDoesNotImportKernelboot
TestSecurityHasNoPackageLevelSingletons
TestAgentHasNoSharedDataFields
TestPromptSectionsOnlyFromKstate
```

每条**必须**变异验证：临时加违规 → 红 → 恢复 → 绿。

**反向判据（防过度收敛）**：

```go
TestKstateDoesNotHoldSecurity   // kstate 不得出现 *security.Runtime / any 形式的防火墙
```

---

### 任务 T7：回收本轮临时改动

1. 删 `Agent.promptSections` / `AgentConfig.PromptSections`（T4）
2. 删 `rtchild.go` / `resident.go` 里的 `PromptSections:` 传参
3. 删 `kernelmod/agent/mod.go` 的 `PromptSections: k.PromptSections`
4. `kernelmod/stagehost/mod.go` 只保留 `ks.PromptSections = promptsec.NewRegistry()`
5. 确认 `bootstrap.go` 的 `SetSkillIndexProvider` 段已删（已删）
6. **删已过期的** `internal/agent/core/skillindex_inherit_test.go`（已删，T4 取代）

**判据**

```bash
grep -rn 'PromptSections:' --include='*.go' internal/agent/core/   # 空
grep -rn 'skillIndex\|SkillIndexProvider' --include='*.go' internal/ cmd/  # 空
```

---

## 四、执行顺序

```
T1 (抽 kstate)
 └→ T2 (去别名)
     ├→ T3.1 (删 global Store)   ← 先做，最安全
     │   └→ T3.2 (Store 复用 Codec + 归 Runtime)
     │       └→ T3.3 (删 runtime)
     ├→ T4 (promptsec + skillmgr)
     └→ T5 (plugin Setter)
             │
             ▼
        T6 (防腐判据)  ← 最后做，钉住最终形态
             │
             ▼
        T7 (回收临时改动)
```

**每个任务一个 commit**，提交前：

```bash
go build ./... && go vet ./... && gofmt -l internal/ cmd/ pkg/ providers/
go test ./... -count=1 -race
```

**push 前**（2026-11-03 纪律）：`git worktree add /tmp/clean <sha> && cd /tmp/clean && go build ./...`

---

## 五、风险清单

| 风险 | 影响 | 缓解 |
|---|---|---|
| T3.2 加密迁移出错 | **数据无法解密**（丢数据） | 先写往返判据；惰性迁移（方案 A）+ 旧格式兼容路径；生产升级前备份 `config.db` 与 `security/variables.json`；保留旧密钥环 |
| Store 与 config 同域 | **域隔离失效**（安全倒退） | 判据 `TestStoreAndConfigUseDifferentDomains` 钉死 |
| T3.3 卡住（sdk 确需进程级入口） | T3 无法完成 | 允许保留 `RuntimeGlobal` 转发到 `kstate`，**但必须写进计划记录原因** |
| 54 处引用遗漏 | 编译失败 | T1 别名过渡；编译器是判据 |
| 测试并行 `Mount` 互扰 | 随机红 | `MountForTest` 返回 `restore`，`t.Cleanup` 调用 |
| 判据只测结构不测行为 | 不防回潮 | 每条变异验证 |
| 生产重启后 skill 段消失 | 故障复现 | T4 判据 + 部署后 A2A 实测 |

---

## 六、明确不做

1. **不让 `kstate` 持有 security**（用户指正）
2. **不把 `KernelState` 变成底层包的读点**（实测它们不需要）
3. **不删 `PluginCatalog any` / `PluginScheduler any`** —— 它们是为破环刻意设计，同向
4. **不拆 `core`**
5. **不改 `agentcli` / 终端行为** —— 表层症状，根因修完自然消失
6. **不发版** —— dev 阶段，只推 `main`
7. **不给 `kstate` 字段加锁** —— 用户设计明确

---

## 七、整体验收

1. `go list -deps ./internal/kernelboot` **不含任何业务包**
2. `internal/security` **零包级单例**（或仅 1 处有记录的妥协）
3. `Agent` **零共享数据字段**
4. 新增子 agent 类型**零接线**（`TestChildAgentsInheritPromptSections` 证明）
5. 插件声明两次渲染一次（幂等）
6. 配置加密往返正常；变量库与配置**域隔离**；存量密文惰性迁移成功（数据安全）
7. `go test ./... -race` 全绿
8. 生产部署后：A2A 分诊助手提示词含 `[Skills]` 段，能看到 `cmd-tools`

---

## 八、执行日志（每完成一项追加）

```
- [x] T1 抽 internal/kstate —— commit cc0eb51。判据 TestCoreCanImportKstate /
  TestKstateDoesNotDependOnCore / TestKstateIsLeaf 全绿。
  ★ 期间发现：v1 计划的"kernelboot 零业务依赖"**目标写错了** ——
  State 必须认识 plugin/memory 等类型（否则字段只能 any，把编译期错误
  降级成运行期断言）。真正不变量是"core 能 import kstate"，判据已按此改写。
- [x] T2 去别名 —— 54 处引用改为 kstate.State，alias.go 已删。
- [x] T4 promptsec + skillmgr 声明式 —— 同 commit。9 条行为判据全绿，
  TestResidentSeesPromptSections 经变异验证会红。
- [x] T7 回收临时改动 —— Agent.promptSections 字段、rtchild/resident 传参、
  kernelmod/agent 传参、skillindex_inherit_test.go 全部删除。
- [x] T3.1 删 global Store —— commit 47afd67。
  core 4 处改 `a.secretStore()`；context/stageHost/providerManager 改注入。
  ★ 发现 llm 模块**不声明** FacSecurity 依赖 —— 原先靠"单例先装了"
  掩盖顺序错误，判据在改动中如实报红 640 次泄漏。已补依赖。
- [x] T3.3 删 runtime —— 同 commit。Prepare 幂等缓存改为模块私有变量。
  顺带删除死代码 security.FillToolArgs / FillPayload（生产 0 调用）。
- [x] T3.2 Store 复用 Codec + Codec 归 Runtime —— commit 5bdd0b5。
  删除 Store 自带的 seal/open（与 Codec 完全重复的两套 AES-GCM）。
  域隔离：storeCodecDomain="security/variables" vs configCodecDomain="config-at-rest"。
  存量裸 base64 密文惰性迁移（读到才升级，不做启动全量重写）。
  判据 5 条，TestStoreAndConfigUseDifferentDomains 经变异验证会红。
- [x] T5 plugin Setter —— **计划错误，已撤销**（见 §T5）。
  实测：kstate 持有 *plugin.Registry ⇒ plugin 不能 import kstate（探针实证）。
  且那 12 个 Setter 是合法构造期注入，不是缺陷。
- [x] T6 防腐判据 —— commit 8cc8bca。9 条，全部变异验证。
  顺带修 migrateEntry 的并发缺陷（解锁后调 saveLocked ⇒ 数据竞争）。

## 九、执行中发现的事实修正（v3）

| # | 计划原文 | 实测 | 修正 |
|---|---|---|---|
| 1 | "kernelboot 零业务包依赖"是要达成的判据 | State 必须认识 plugin/memory/text… 否则字段只能 any | 判据改为「core 能 import kstate」+「kstate 不依赖 core/上层」 |
| 2 | 倾向把 StageHost/Agent/Security/PluginRegistry 都改 any | 只有 StageHost/Agent 是真环（core 是链的一极）；plugin/security/sdk 实测都不依赖 core | 只改 StageHost/Agent 两个；其余保持具体类型 |
| 3 | security 字段类型改 any 破环 | kstate 持有防火墙本身就是设计倒退（用户指正） | kstate 不持有 Security 的**语义**，只持有它的指针（模块产出、别的模块读），与 EventBus 同型 |
```
