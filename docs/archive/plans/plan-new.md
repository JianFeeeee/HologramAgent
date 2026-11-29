# device 归位与授权子系统（plan-new）

> **本文取代 `plan.md`。** 老的 `plan.md` 有 9 轮自我订正，其中至少 6 条结论
> 后来被实测推翻（§三·八 的"零依赖"、§14 的表归属、"通道两个来源"等）。
> 读者必须在一篇 1000 行的文档里分辨哪些话还成立 —— 那是文档的失职，不是读者的。
>
> **本文只写两类句子：**
>
> 1. **实测事实**（附取数命令，重跑可验）
> 2. **用户裁定**（附日期与原话，不许我自己转述成"设计意图"）
>
> 没有第三类。凡是"我认为应该"的，都写在 §六 的待办里，并且在被裁定前不进施工。

---

## 〇、一句话目标

**device 是唯一面向基座的抽象**：它把插件权限、工具权限、阶段钩子、技能可见性、
通道归属、插件崩溃处理全部内化，向**每个 agent 实例**呈现一个**确定性**的虚拟设备
管理器，并在底层事实变化时**通知**该实例换掉这一个面。

基座不知道下面有什么。类型不知道下面有什么。

---

## 一、四个模块合并：agent / agent-type / agent-registry → `agent`（基座模块）

### 用户裁定（2026-11-27）

> 「agent，agent-type，agent-registry 应该合入一个 agent 模块即 agent 基座模块」

### 合并前的真实边界（实测）

| 模块 | Name() | Provides | Requires |
| --- | --- | --- | --- |
| `kernelmod/agent` | `agent` | `FacAgent` | `FacLLM` `FacTracker` `FacDevice` `FacStageHost` `FacSecurity` `FacToolReg` |
| `kernelmod/agenttype` | `agent-type` | `FacAgentTypeHost` | `FacAgent` |
| `kernelmod/agentreg` | `agent-registry` | `FacAgentRegistry` `FacAgentIndex` | **无** |

```text
取数：for m in internal/kernelmod/*/; do grep 'return "' $m/mod.go; done
     go run ./cmd/homed-depgraph -print
```

### 合并的真实障碍（必须先解决，不能硬并）

**`agent-registry` 当前是第 0 层（零依赖），而 `agent` 是第 6 层。**

而**`security` 是第 1 层，它读 `FacAgentIndex`**：

```text
internal/security/agentscope.go:294  r.agentIndex = idx
internal/security/principals_facts.go:92  if f, ok := r.agentFacts(p.ID); ok
internal/security/outputs.go:76      allowed := r.factsFor(agentID).AllowedOutputs
```

若把 registry 并进第 6 层，**security → agent 成环**（security 必须在 llm 之前装配，
它要读 `core.llm.*`）。

⇒ **合并的前提是把"事实"与"执行体"分开**：

```text
① 事实（AgentRecord / AgentFacts）
   一张纯数据表，零依赖，第 0 层
   security 读它判工具/输出档位 —— 这是**它现在就在做的事**

② 执行体（实例管理 / 类型构造 / admin_child）
   第 6 层的 agent 模块
   InstanceManager、construct、typeevents 搬进来
```

**但 `AgentFacts` 里的三样正在被 security 读**：

| 字段 | 消费点 | 合并后归属 |
| --- | --- | --- |
| `AllowedOutputs` | `security/outputs.go:76` | ⚠️ 输出授权 —— 与 `allowed_outputs` 现在**不在本次范围**（见 §六） |
| `AllowedTools` / `DenyTools` | `security/principals_facts.go:34` | ⚠️ 这是 §二 要搬进 device 的那层 |
| `LongtimeProfile` | `security/agentscope.go:231` | 安全档位，留在 security |

⇒ **顺序被这个依赖钉死了**：§二（把工具授权搬进 device）必须**先于** §一（合并模块）。
否则合并会同时搬"执行体"和"security 正在读的事实"，一处动两件事，出问题无法定位。

### 合并的终态（判据）

```text
kernelmod/agent   Name() = "agent"   层位 ≥ 6（保持）
   Provides: FacAgent
   Requires: FacLLM FacTracker FacDevice FacSecurity FacToolReg
   内部包含：实例管理 / 类型构造 / admin_child 三件套 / 类型事件订阅
   ❌ 不再有独立的 kernelmod/{agenttype,agentreg}
```

判据（黑盒）：

- `go run ./cmd/homed-depgraph -print` 输出 **16 个模块**（现 18 − 2）
- `Registered()` 的名字集合里不含 `agent-type` / `agent-registry`
- 事实表仍是**第 0 层设施**（`FacAgentIndex` 在 security 之前就绪）

---

## 二、stagehost 虚拟化：与 plghost 同构，由 device 持有实例视图

### 用户裁定（2026-11-27）

> 「stagehost 也要像 plghost 一样进行虚拟化改造，并由 device 内部持有虚拟 stagehost（agentid 索引）」

### 现状实测

**已经有一半了**：`kit.StageHostType` 的条目**已带插件归属**。

```text
internal/agent/kit/stagehost.go:47  type stageEntry struct{ plugin string; fn sdk.StageHandler }
internal/agent/kit/stagehost.go:85  RegisterStageFor(plugin, stage, handler)
internal/agent/kit/stagehost.go:100 UnregisterPluginStages(pluginName) int
```

**缺的那一半**：

```text
① RunStage 不按实例过滤
   kit/stagehost.go:118  RunStage(stage, ctx) → 把该 stage 的**全部**条目并行跑
   唯一入口：agent/agent/stagekernel.go:107  runPluginStages → host.RunStage(stage, ctx)
   → 没有任何 agentID 参与

② StageContext 里有 AgentID，但它是**基座填的描述字段**，不是过滤键
   agent/agent/stagekernel.go:170  stampStageIdentity 填 AgentID/AgentType/IsChild

③ 没有"按插件授权裁"这一步
   stageEntry 有 plugin 名，但 RunStage 不看该实例的插件表
```

### 终态

```text
真实 stagehost（唯一事实，第 3 层不变）
   stages map[Stage][]stageEntry{plugin, fn}
        │ VirtualStageHost(agentID)  ← 与 plugin.VirtualPlugins 同形
        ↓
虚拟 stagehost（每实例一个，由 device 持有）
   RunStage 只跑：plugin ∈ 该实例插件表 且（plugin 为空 或 内置）的条目
        │ device 暴露
        ↓
基座：RunStage 走 DeviceFace().Stages()（不再是 kit.StageHostOf()）
```

**关键语义（三档）**：

| 条目 plugin | 该实例插件表 | 跑不跑 |
| --- | --- | --- |
| `""`（内核自身注册） | 任意 | ✅ 跑（内核不受实例授权收窄） |
| `P` | P ∈ 表 | ✅ 跑 |
| `P` | P ∉ 表 | ❌ 不跑（**这就是"agent 类型禁用插件后钩子不触发"**） |

判据（黑盒）：

- 某实例 `deny_plugins:["cli"]` ⇒ 该实例上跑 `on_input` 时，cli 注册的 handler 调用次数 = 0
- 同一次 `on_input`，`cli` 未被禁的另一个实例 ⇒ 它被调用
- 内核自身注册的 handler（plugin="") 在两个实例上都被调用

---

## 三、tool-reg 是逃逸：工具表必须收进 device

### 用户裁定（2026-11-27）

> 「toolreg 更是一处 device 模块的逃逸」

### 现状实测（这是最硬的一条）

```text
kernelmod/tool  Provides FacToolReg（一个空的 kit.ToolRegistry 容器）
        ↓ 基座自己 Require 它并挂到字段
kernelmod/agent/mod.go:243   agent.MountToolRegistry(MustValue[*kit.ToolRegistry](k, FacToolReg))
kernelmod/agenttype/construct.go:84  a.MountToolRegistry(root.ToolRegistry())
resident/resident.go:284     child.MountToolRegistry(m.A.ToolRegistry())
rtchild/rtchild.go:653       carrier.MountToolRegistry(m.A.ToolRegistry())
worker/instance.go:62        a.MountToolRegistry(parent.ToolRegistry())
```

**基座持有整张插件工具表**，并把它**传给子实例**。而 device 也从同一个设施取它：

```text
kernelmod/device/mod.go:101  tools := MustValueAny(ks, FacToolReg).(*kit.ToolRegistry)
```

⇒ **同一个 `*kit.ToolRegistry` 指针，基座与 device 各持一份**。这就是"逃逸"：
`DeviceFace` 想把工具面收进来，但基座手里那张表是**全量的、未按实例裁的**，
所以：

```text
基座 ToolRegistry() 的 6 个消费点（全部是生产代码）：
  agent/toolbatch.go:161   toolDefOf      —— 取工具声明
  agent/publictooldefs.go:84 工具清单渲染 —— **全量未裁**
  agent/toolhost.go:98     ToolHost 面
  agent/kernel_tools.go:175 get_plugin_tools
  mainagent/argvalidate.go:234,267  参数校验
```

**而 device 侧的 `DeviceView.ToolRegistry()` 直接把同一个指针原样返回**：

```text
kernelmod/device/virtual.go:113  return v.tools   ← 无过滤
```

⇒ device 名义上持有工具面，实际上只是**转发了一个基座也在持有的全量指针**。

### 终态

```text
device（持有 ToolRegistry 真实事实）
   │ 按实例裁：该实例插件表 ∩ 全量工具
   ↓ DeviceFace().工具面
基座：**不再持有 ToolRegistry 字段**
   · 渲染问 DeviceFace（已裁）
   · 执行问 DeviceFace（已裁）
   · toolDefOf 问 DeviceFace（已裁）
```

判据（黑盒）：

- 基座的依赖闭包里**不含** `internal/agent/kit.ToolRegistry` 作为字段持有（用 `reflect` 查字段类型）
- 子实例的工具清单 ⊂ 父实例的工具清单（当父声明了 deny/allow 时严格真包含）
- `MountToolRegistry` 方法**不存在**（4 处调用点全部删除）

---

## 四、虚拟设备管理器：确定性 + 通知驱动

### 用户裁定（2026-11-27）

> 「相当于 device 就是一个面向基座的抽象，把底层的插件，调用，禁用启用等复杂管理逻辑
> 内敛暴露一个确定性的虚拟设备管理器接口（每个 agent 实例一份，对于每个 agent 与基座的
> 视角看他们是独占了一个"设备管理器）」

### "确定性"的精确含义

**表在实例化时算定，之后查询走查表（O(1)），不在每次查询时重算。**

老 `plan.md` 把这条说了四次（"表是状态不是函式"），而**实现一直是函式形态**：

```text
kernelmod/device/virtual.go:135  DeviceView.Tools()      → v.io.GetAllTools()        每次向下遍历全部通道
kernelmod/device/virtual.go:166  DeviceView.Channels()   → v.io.ListChannels()        每次重算
kernelmod/device/virtual.go:174  DeviceView.InputChannels() → v.io.InputChannels()   每次重算
plugin/virtual.go:68             grantOf()                → v.real.GrantOf(agentID)    每次加锁读表
```

### 终态：三层，各负其责

```text
① 真实事实（唯一）
   plugin.Registry     插件清单 + grants（插件表/工具表由它算）
   kit.ToolRegistry    工具名 + schema + handler
   kit.StageHostType   阶段条目（含 plugin 归属）
   agentIO.IOManager   设备表 + 通道登记表

② 虚拟设备管理器（每 agent 实例一份，**实例化时算定表**）
   DeviceView{
       agentID
       pluginTable []string          ← Grant.PluginTable(全量插件)     算一次
       toolTable   []string          ← Grant.ToolTable(全量工具)        算一次
       stageHost   *VirtualStageHost  ← 按 plugin 归属 + pluginTable 过滤
       channels    []ChannelInfo     ← IOManager 按 allowedOutputs 裁
       inputs      []InputChannel    ← IOManager 按 Owner 裁
   }
   查询 = 读上面这些字段（O(1)）
   **注意**：device 不算插件表/工具表的**集合运算** —— 那是 plghost 的
   `Grant.PluginTable/ToolTable`（老 plan §14 的裁定）。device 只**调用一次并持有结果**。

③ 通知（底层变了 ⇒ 该实例换面）
   EventPluginsChanged  → device 找出表里含该插件的 agent → 按 agentID 分组
                          → 发 EventDevicesChanged（N 条，payload.agent_id）
   EventDevicesChanged  → 基座只处理 agent_id == 自己 ⇒ 重建 DeviceView 并换字段
   先落盘后通知（见 §五）
```

### 装配点（面在哪挂）

**每个 agent 实例化时**（这就是"每个实例独占一份"的落点）：

```text
kernelmod/agent/mod.go:232        根实例            → agent.MountSurface(...) 之后挂
kernelmod/agenttype/construct.go:83 类型构造         → 同一处
resident/resident.go:281          驻留子
rtchild/rtchild.go:652            rt 子
worker/instance.go:61             工作式子
```

⇒ 新增 `MountDeviceFace(deriver)`，由**装配侧**（不是基座自己）调，
基座只持字段。基座**不再** `Require(FacDevice)`。

判据（黑盒）：

- 基座的依赖闭包不含 `kernelmod/device`（已有判据 `TestAgentBaseDoesNotDependOnDeviceModule`）
- 实例化后 `DeviceFaceOf() != nil`（5 个装配点各有一条判据）
- 未装配时 `DeviceFaceOf() == nil` 且**取用它时响亮报错**（不静默降级）
- 视图的 `Tools()` 返回的是**算定的切片**（invoke 两次返回同一底层数组/内容，且不触发 real 的遍历）
  —— 用"调用前后 real 的访问计数不变"实现黑盒断言

---

## 五、落盘：谁负责哪张表

老 `plan.md` §14/§15 把这条写对了，实现是零。摘录并固定：

| 表 | 所有者 | 落盘内容 |
| --- | --- | --- |
| 插件表 / 工具表 | **plghost**（`plugin.Registry.grants`） | `agentID → Grant` |
| 出入通道表 + Owner | **device** | `通道名 → {Owner, Orphaned, Capacity}` |
| 类型自己的状态 | 类型 | `context.json` / `graph.db` |

**次序：先落盘、后通知**（否则订阅方拉到的可能是半成品）。

落盘范式**照抄现成的**（`agent/registry/persist.go:71` 已经用了 3 年）：

```text
MkdirAll 0700 → json.MarshalIndent → 写 .tmp → os.Rename（原子）
dataDir == "" ⇒ 静默不落盘（单测/独立工具路径）
```

判据：

- 重启后 `Owner` 与停机前一致
- `SetGrant` 后立刻崩溃进程 ⇒ 重启读回同一份 Grant

---

## 六、待办与**未被裁定**的事（不许自己定）

以下四项**我不动**，等用户明确：

1. **`allowed_outputs` 是否也搬进 device**
   现在它落在 `AgentFacts.AllowedOutputs`，security 的 `CheckOutput` 读它。
   而 device 的 `DeviceView.channels` 也用 `allowedOutputs` 裁 —— **两个来源**。
   要么把判定收进 device（security 不再读），要么承认两个消费面。**未定。**

2. **`AgentFacts.LongtimeProfile` 的归属**
   它纯粹是安全档位（security 的 `AgentScope`），与 device 无关。合并模块时要留在 security。
   但合并后 `AgentFacts` 如果整条记录搬进第 6 层，security 读不到。**需要定：事实表放哪层。**

3. **内置插件 panic 是否纳入**
   现状：`registry.go:1494` 的 `recover()` 只在 `Stop` 的 goroutine 里。
   运行期 panic 只炸它自己那条 goroutine，**工具/通道/stage 留在表里**。
   proc 插件崩了有 `detachPlugin`，内置插件没有。补它牵涉"能否安全摘别人的注册面"。**未定。**

4. **`FacToolExec` 与 `FacDevice` 是否合并**
   现在 device 同时 `Provides FacDevice` 和 `FacToolExec`。若基座只认一个面，
   执行设施是否也该在面里（`DeviceFace.Execute` 已存在）⇒ `FacToolExec` 可以去名。
   **需要定：去名还是保留（判据/独立工具在用）。**

---

## 七、施工次序（每一步都受依赖约束，不许换序）

```text
① stagehost 虚拟化（独立，无前置）
   真实 stages 已有 plugin 字段 ⇒ 只加 VirtualStageHost + 按表过滤
   不搬模块、不动依赖图

② 工具表收进 device（依赖 ① 完成，因为两者都在 DeviceFace 上）
   先加 DeviceFace 的工具面，再删基座的 MountToolRegistry 与 5 处调用
   判据：基座字段类型里不再有 *kit.ToolRegistry

③ 设备面变"确定性"
   DeviceView 从"每次转 real"改成"实例化时算定字段"
   判据：查询不触发 real 遍历

④ 装配点接线（5 处）
   每处挂完必须有判据：该实例 DeviceFaceOf() != nil

⑤ 通知闭环
   detachPlugin / SetGrant / 卸载 / 重载 → EventPluginsChanged（补齐发布点）
   新增 EventDevicesChanged 常量
   device 订阅 → 按 agentID 分组发
   基座订阅 → agent_id == 自己 ⇒ 换字段

⑥ 落盘（§五）

⑦ 模块合并（§一）—— **必须最后做**
   因为它要动 security 与 agent 的层位关系
   前置是：工具授权已搬进 device（③④⑤ 完成）
```

---

## 八、判据总表（每条都能红）

| # | 判据 | 断言 | 归属 |
| --- | --- | --- | --- |
| 1 | `TestDeviceDoesNotDependOnAgentBase` | device 闭包不含 `agent/agent` | 已存在 |
| 2 | `TestAgentBaseDoesNotDependOnDeviceModule` | 基座闭包不含 `kernelmod/device` | 已存在 |
| 3 | `TestExecContractLivesInLeafPackage` | `agent/api` 闭包无本仓内部包 | 已存在 |
| 4 | `TestStageRunsOnlyAllowedPlugins` | 被禁插件的 handler 调用次数=0 | §二 |
| 5 | `TestKernelOwnedStageAlwaysRuns` | plugin="" 的 handler 在两个实例都跑 | §二 |
| 6 | `TestBaseHasNoToolRegistryField` | `reflect` 查字段，无 `*kit.ToolRegistry` | §三 |
| 7 | `TestDeviceFaceIsDeterministic` | 两次查询不触发 real 遍历（访问计数不变） | §四 |
| 8 | `TestEveryMountPointSetsDeviceFace` | 5 个装配点各一条，`DeviceFaceOf() != nil` | §四 |
| 9 | `TestDeviceFaceNilFailsLoudly` | 未装配时取用 ⇒ 错误，不是静默 nil | §四 |
| 10 | `TestDeviceChangedGroupedByAgent` | N 个受影响实例 ⇒ N 条事件 | §四 |
| 11 | `TestBaseIgnoresForeignAgentEvent` | `agent_id != 自己` ⇒ 不换面 | §四 |
| 12 | `TestChannelOwnerSurvivesRestart` | 重启后 Owner 一致 | §五 |
| 13 | `TestGrantSurvivesCrash` | `SetGrant` 后崩溃 ⇒ 重启读回 | §五 |
| 14 | `TestModuleCountIs16` | depgraph 输出 16 模块 | §一 |

**每条都必须做过变异验证**（故意改坏 ⇒ 红 ⇒ 改回 ⇒ 绿）。
本仓被"永远绿的假判据"骗过多次（`docs/zh/README.md` 记录了两次）。

---

## 九、本文与老 `plan.md` 的差异（为什么重写）

| 老 plan.md 的写法 | 问题 | 本文的处理 |
| --- | --- | --- |
| §三·八 五「device 零 agent 依赖」 | **当时是假的**（闭包里有 `agent/agent`） | §八 #1 改成可执行判据 |
| §14「表归属三分工」 | 写对了，但 9 节之后自己"作废第 9/10/11/12 节" —— 读者不知道哪句还算 | §五 只保留结论，不给过程 |
| §8「变更事件机制」写成三段设计 | 三段全未实现，读起来像已完成 | §四 明确写"现状缺什么" |
| 批次 1–9（功能顺序） | 不可执行：批次 5 依赖的表运算根本没接进消费点 | §七 改成**受依赖约束**的次序 |
| 多处「用户纠正」小节 | 同样是裁定，散落在 700–1000 行 | 本文把裁定集中在各节头部，附日期 |
| 大量"我认为/我之前写错了" | 自述性内容占一半篇幅 | 本文只留②实测与①裁定 |

**保留的老 plan 内容**（仍然成立的，不重复抄写，引用即可）：

- §1.1–1.8 的现状基线（已抽查，基本准确）
- §2.2 的集合运算定义 `(全量 ∩ allow) ∪ add − deny` —— 已实现于 `plugin/grant.go`
- §2.6 `admin_child` 参数分层（顶层 type/action/arg，meta 透传）
- §四 已确认的决策 1–10
- §五 风险与注意 1–5

---

## 十、当前基线（写本文时的实测）

```text
HEAD  5da2b021 + 未提交工作区改动
构建  go build ./... = 0    go vet = 0    gofmt 干净    go test -race 全绿

已落地（本轮）
  · 执行契约下沉 internal/agent/api（叶子：只依赖 stdlib + pubsdk）
  · device 依赖闭包不含 agent/agent        ← 判据 1
  · 基座依赖闭包不含 kernelmod/device      ← 判据 2
  · kernelapi 新增 DeviceFace / VirtualDeviceDeriver / VirtualPluginDeriver
  · 基座 3 个直取口收敛为 1 个
  · e2e 5/5（真内核 + mock LLM，含子实例开工与通道归属）

②–⑦ 已于本轮落地（实测）：
  · stagehost 虚拟化（RunStageFiltered + VirtualStageHost + 按实例插件表过滤）
  · 工具表收进 device（DeviceFace.PluginTools/ToolDefOf/PluginToolParallelSafe，
    基座 7 个消费点全部改走面）
  · 设备面确定性（pluginTools/channels/inputs 实例化时算定）
  · 装配点接线（5 处：根/插件类型/驻留子/rt/worker）
  · 通知闭环（detachPlugin 补发布点；新增 EventDevicesChanged；
    device 按 agentID 分组发；基座按 agent_id 过滤重建）
  · 落盘（通道归属 + Grant，均先落盘后通知）
  · 模块合并：18 模块 8 层 → **16 模块 7 层**（agent-type/agent-registry 并入 agent）

实测产出（真内核 netns）：
  kernel assembly complete: 7 layers / 16 modules
  channel ownership restored: 1, skipped (not registered): 1   ← 跨重启保住归属
```

### 本轮修掉的一个真实时序缺陷（值得记住）

通道归属**永远恢复不了**（`restored=0 skipped=0`，且稳定读到 38 字节的半截表）。

根因：插件注册通道时触发 `SetOnChange` 钩子，而那一刻
- 落盘归属还没恢复（`RestoreChannelsOnReady` 要等 `tools_ready`）
- 登记表里只有刚注册的通道，`Owner` 全空

⇒ 钩子把**空归属写盘**，覆盖上一进程的正确数据，而这次启动的读取就在其后。

修法：加 `restoreDone atomic.Bool` 闸门 —— **恢复完成前只允许读、不允许写**。
判据 `TestNoSaveBeforeRestore` 钉住（去掉闸门 ⇒ 红，已验证）。

> ✅ **装配点已全部接上**（§七 的 ④）：根实例、插件类型、驻留子、rt 子、
> 工作式子共 5 处。未装配的只剩**独立使用**路径（`ks == nil`，单测/独立工具），
> 那是明确定义的状态，取用点有存量兜底。
