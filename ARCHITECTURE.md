# TrueAgent 当前架构（固化版）

> **本文只写实测事实。** 每条断言都给了取数命令，重跑即可复核。
> 与 `docs/zh/*.md` 冲突时以本文为准 —— 那批文档混着"设计意图"与"当时实测"，
> 外观完全相同（`docs/zh/README.md` 自己承认了这个坑）。
>
> 建立于 2026-11-27。取代 `plan.md`（9 轮自我订正，其中 6 条结论被实测推翻）与
> 与其并列的 `plan-new.md`（施工记录，使命已完成）。

---

## 〇、环境

```text
仓库   /home/program/TrueAgent
模块   github.com/JianFeeeee/HologramAgent
分支   refactor/kernel-decoupling-agent-modules

export GOPATH=/var/tmp/gop GOCACHE=/var/tmp/goc ONNXRUNTIME_DIR=/opt/onnxruntime
```

`ONNXRUNTIME_DIR` 必需（ONNX 解析器与多模态模型加载要用）。

---

## 一、装配：14 个模块 / 6 层

```text
第 0 层（3，可并行）  config · kernel-bus · update
第 1 层（7，可并行）  lua · migration · multimodal · onnx-parser · security · supervisor · tracker
第 2 层（1）          llm
第 3 层（1）          plugin-host        ← plghost 的创建者（工具表 + 阶段管道 + SDK + proc）
第 4 层（1）          device             ← 内化层（本文第三节）；IOManager 的主人
第 5 层（1）          agent              ← 基座 + 类型构造 + 记录表
```

**取数**：

```bash
go run ./cmd/homed-depgraph -print
# → 14 个模块，6 层
```

**与真内核一致**（启动日志实测）：

```text
[homed] kernel assembly complete: 6 layers / 14 modules (peak concurrency 4, previously 17 serial steps)
```

### 一·补二、工具表与阶段管道合入 plghost（2026-12-03 用户裁定）

`tool-reg` 与 `stage-host` **两个模块已删除**。理由是归属而不是省事：

> 「plghost 是面向插件服务端，负责 sdk、proc 等脏活累活，为双方提供干净的面；
> 它对 device 提供的是**虚拟插件管理器对象**，device 内部的 IOManager 是面向这个
> 虚拟对象工作的。」

所以**插件注册进来的一切事实**（插件表 / 授权表 / 工具表 / 阶段管道）都由 plghost
内建并持有，对外只暴露**虚拟插件管理器对象**（`VirtualPlugins(agentID)`，含插件、
工具、阶段三维可见性）。device 持有该对象 + IOManager，面向它裁表，对外只暴露
**虚拟 device 对象**（`DeviceView`，每实例一份）—— 基座只持这一个字段，
于是每个实例都觉得自己独占一个 device。

**IOManager 归 device**（设计 §"device 接管 IOManager"）：device 创建它、provide
`kernel-io`/`FacIO`，Init 时注入 plghost 供 SDK 的 `regOutput`/`regInput` 晚绑定
（插件在 `KernelComplete` 之后才加载，晚绑定成立，故 device↔pluginhost 无环）。

### 各模块的设施

| 模块 | Name() | Provides | 备注 |
| --- | --- | --- | --- |
| `kernelmod/config` | `config` | `FacConfig` | 配置中心（SQLite + 加密 codec） |
| `kernelmod/kernelbus` | `kernel-bus` | `FacEventBusRaw` | 只做裸总线（§7.5 拆分后的另一半） |
| `kernelmod/update` | `update` | `FacUpdate` 等 | 内核/插件升级 |
| `kernelmod/lua` | `lua` | `FacLua` | Lua VM |
| `kernelmod/migration` | `migration` | `FacMigrationPreflight` | 启动期数据迁移 |
| `kernelmod/multimodal` | `multimodal` | `FacMultimodal` / `FacEmbedder` / `FacMultimodalStatus` | 稠密空间 + 稀疏词向量 |
| `kernelmod/onnx` | `onnx-parser` | `FacONNX` | 依存句法分析器 |
| `kernelmod/security` | `security` | `FacSecurity` / **`FacEventBus`** / `FacEventDispatch` | 闸门 + 劫持裸总线后注册**代理面** |
| `kernelmod/supervisor` | `supervisor` | `FacSupervisor` | 进程守护 |
| `kernelmod/tracker` | `tracker` | `FacTracker` | 变更追踪 + 写前归档 |
| `kernelmod/llm` | `llm` | `FacLLM` / `FacLLMClient` | 重试/回退/活动源 |
| `kernelmod/pluginhost` | `plugin-host` | `FacPluginRegistry` / `FacPluginCatalog` / `FacPluginScheduler` / `FacPluginHostReady` / **`FacToolReg`** / **`FacStageHost`** / `FacPromptSections` | **plghost 在此创建**；工具表 + 阶段管道由它内建并 provide |
| `kernelmod/device` | `device` | `FacDevice` / **`FacKernelIO`** / **`FacIO`** | 全文重点；**IOManager 的主人** |
| `kernelmod/agent` | `agent` | `FacAgent` / `FacAgentTypeHost` / `FacAgentRegistry` / `FacAgentIndex` | 三合一（见 §一·补） |

> `kernelmod/all` **不是模块**，它只 import 各模块触发 `init()` 注册。

### 一·补、三个模块的合并（2026-11-27）

用户裁定：「agent / agent-type / agent-registry 应该合入一个 agent 模块即 agent 基座模块」。

```text
18 模块 8 层  →  16 模块 7 层
```

| 原模块 | 现在 | 做法 |
| --- | --- | --- |
| `agent-type` | `kernelmod/agent/agenttype/`（子包） | 文件整体迁入；`Init` 里的两件事（造组装器 + 订阅类型事件）搬进 `agent.Init` |
| `agent-registry` | 并入 `agent.Init` | 记录表在本模块创建，**推注**给 security |

**为什么记录表能搬进第 6 层**（这是唯一的硬障碍）：

```text
security（第 1 层）读 AgentFacts 判工具/输出档位
```

若记录表随模块搬到第 6 层，security 装配时它还不在 ⇒ 全部 fail-open（比改前更差）。

解法是**方向反转**：security 在装配期只需要**持有**这张表（判定发生在运行期），
所以 `agent.Init` 里：

```go
store := agentregimpl.New()
k.Provide(kernelapi.FacAgentRegistry, store)
k.Provide(kernelapi.FacAgentIndex, kernelapi.AgentIndex(store))
if rt, ok := k.Require(kernelapi.FacSecurity); ok {
    rt.(interface{ SetAgentRegistry(kernelapi.AgentRegistry) }).SetAgentRegistry(store)
}
```

层序允许这个方向（6 → 1 只能高层推低层）。实测日志：
`[agent] agent registry merged into this module; pushed to security runtime`。

---

## 二、依赖方向：三条硬边界

```text
① device 的依赖闭包   不含 internal/agent/agent
② 基座的依赖闭包     不含 kernelmod/device
③ internal/agent/api  不含任何本仓 internal/**（它是叶子）
```

**取数**：

```bash
go list -deps ./internal/kernelmod/device | grep -x '...\/internal/agent/agent'   # 应为空
go list -deps ./internal/agent/agent    | grep 'kernelmod/device'                # 应为空
go list -deps ./internal/agent/api      | grep 'HologramAgent/internal/' | grep -v 'agent/api$'  # 应为空
```

**判据**（`internal/architecture/test/device_base_independence_test.go`，全部做过变异验证）：

| 判据 | 断言 |
| --- | --- |
| `TestDeviceDoesNotDependOnAgentBase` | ① |
| `TestAgentBaseDoesNotDependOnDeviceModule` | ② |
| `TestExecContractLivesInLeafPackage` | ③ |

### 执行契约住哪（这是 ①② 成立的原因）

`internal/agent/api/toolexec.go`：

```go
type BatchResult struct{ CallID, Name, Text string; Raw any; Denied bool; Tool pubsdk.ToolDef }
type AgentHandle interface {
    AgentID() string; IsChild() bool
    RegisterToolCancel(context.CancelFunc) uint64; UnregisterToolCancel(id uint64)
    RunToolStage(pubsdk.Stage, ToolCall, *pubsdk.ToolResult) (bool, *pubsdk.StageContext)
    ArchiveBeforeWrite(path string) (bool, error)
}
type ToolExecutor interface { Execute(ctx, AgentHandle, []ToolCall) []BatchResult }
```

**为什么能放叶子包**：`internal/sdk` 的 `Stage`/`ToolResult`/`ToolDef` 全是 pubsdk 的**别名**
（`internal/sdk/plugin.go:65,79,82,84`），而 pubsdk 零本仓依赖
（`cd third_party/hologramagentsdk && go list -deps ./sdk | grep -c HologramAgent` → 0）。

⇒ 在叶子包里写 pubsdk 类型与写在 `internal/sdk` 里是**同一批类型**，不是平行抽象。

**基座 / device 双向别名**（保证只有一份定义）：

```text
agent/agent/toolexec.go          type ToolExecutor    = agentAPI.ToolExecutor
                                 type AgentHandleFace = agentAPI.AgentHandle
agent/agent/toolexec_values.go   type BatchResult      = agentAPI.BatchResult
kernelmod/device/toolexec_exec.go type AgentHandle     = agentAPI.AgentHandle
```

---

## 三、device 是唯一内化层

### 3.1 它持有什么（真实事实，唯一）

```text
agentIO.IOManager   设备表 + 通道登记表      ← device **创建并持有**（它才是主人）
Executor            工具执行链（路由 / 安全闸 / 超时 / 取消 / 清洗）
kernelapi.SecurityGate  输出授权判定点（唯一实现）
```

**device 向下持有 io / plugins / tools / stages / exe / gate 六样**
（`NewDevice(io, plugins, tools, stages, exe, gate)`）。

★ `plugins` / `tools` / `stages` 三样**不是 device 创建**的：它们由 plghost
内建并持有（插件注册进来的事实），device 拿到的是 plghost 的**虚拟插件管理器
对象**与它产出的工具表/阶段管道，面向它们裁出每实例视角。

#### 3.1.1 基座**不持有**任何全量句柄（2026-11-30）

| 曾经存在 | 后果 | 现在 |
| --- | --- | --- |
| `Agent.MountToolRegistry(parent.ToolRegistry())` | 子握父的全量表 ⇒ 三处旁路（渲染 / schema 校验 / 并发判定）静默绕过实例授权 | **删**（含 `ToolRegistry()` / `MountToolRegistry()` / `a.toolReg` 字段） |
| `MountSurface(childIO, parent.StageHost(), …)` | 同上，阶段钩子对禁插件实例照样触发 | **删**（含 `StageHost()` / `a.stageHost` 字段 / `mainagent.st.stageHost`） |
| `Agent.ToolHost()` 接口 | 零消费者（执行链收的是 `agentAPI.AgentHandle`） | **删** |
| `device.Runtime` + `api.ToolHost` | "内核把数据面推给 agent"的方向残留，`ToolDefinitions()` 是**全量** | **删** |

三条纪律：

1. **可见性只经面**：`pluginToolDefs()` / `pluginToolDef()` /
   `pluginToolParallelSafe()` / `pluginOwnerOf()` 全走 `DeviceFace`。
2. **无面兜底也不问父**：`StageHostOf()` / `ToolRegistryOf()` 直接取内核
   设施（`Func` 形式，不带任何 agent 参数）；`ks == nil` 才是"独立使用"。
3. **"注册事实"与"可见性"分开**：归属 / 清洗器 / NoMemory / 注销 读全量表
   （`toolRegNow()`），但那条路上**不做**可见性判断 —— 谁把这些答案当
   "能不能用"，谁就又开了一条旁路。

验收口径（都可失败）：`grep -c 'MountToolRegistry\|StageHost()'` 在子实例
构造里为 0；禁用插件后 `PublicToolDefs()` 里不含它的工具（走真 `Initialize`
的行为判据，不是 grep）。

### 3.2 它对外只暴露一个面

`kernelapi.DeviceFace`（26 个方法，实测 `go doc ./internal/kernelapi DeviceFace`）：

```go
AgentID() string
PluginVisible(name) bool                               // ★ 插件可见性（不交出管理器本体）
Tools() []agentIO.ToolDef                              // 设备工具（算定）
Channels() []agentIO.ChannelInfo                       // 出站通道（算定，按闸门裁）
GetDevice(name) agentIO.Device
OutputAllowed(channel) bool                            // 问安全闸门（唯一判定点）
InputChannels() []agentIO.InputChannel                 // 入站通道（算定；Plugin 归属已填）
AssignChannel / AssignChannelWithCapability / OrphanChannel   // 通道划分（§7.7）
RestoreChannel(name, owner, capacity) error            // ★ 回滚专用（恢复原归属）
RegisterInbound(ch) error / UnregisterInbound(name) error   // ★ 入站登记唯一写入口
InputChannelDef(name) (ChannelDef, bool)               // 通道策略
InputChannel(name) (InputChannel, bool)                // 单条可见通道
GetChannelCapabilities(channel) OutputCapability
ReturnEvents(events, channel) (moved, failed int)      // 退回通道
PluginTools() []agentIO.ToolDef                        // 插件工具（算定）
ToolDefOf(name) *agentIO.ToolDef                       // O(1)
ToolOwnerOf(name) string                               // 归属（不在表里 ⇒ ""）
PluginToolParallelSafe(name) (safe, found bool)
KernelToolDefs() []sdk.ToolDef                         // 内核族工具（算定，按 side）
RegisterExtSlot(owner string, tools []registry.Tool) error // 槽内工具唯一写入口
SlotTools() []registry.Tool                            // 按 side 裁，不按 owner
RunStage(stage pubsdk.Stage, ctx *pubsdk.StageContext)  // 按实例插件表过滤
Execute(ctx, agentAPI.AgentHandle, view *agentIO.IOView, []agentAPI.ToolCall) []agentAPI.BatchResult
```

★ `Execute` 的 `view` 参数（2026-12-04）是**本实例的 IO 视图**，由 `DeviceView`
传自己的 `v.io`。执行链的第③步（设备工具）拿它执行，不再用全局 `IOManager`：
全局表意味着"渲染面裁掉了、模型点名调照样成功"。视图由调用方给，执行链不
自派生（自派生会漏 `SetAllowedFunc` 接线，静默退回"完整授权"）。

**★ `Plugins() PluginHost` 已删**（2026-12-03，用户裁定「为什么 agent 会直接持有插件
管理器本体？」）：把管理器本体交出去，上层就能拿它做任何事；面只回答它该回答的问题
（`PluginVisible`、通道的 `Plugin` 字段）。agent 包现在**零处**碰 `Plugins()`。

**派生口**（窄契约，实现方无需显式声明）：

```go
type VirtualDeviceDeriver interface { VirtualDevice(agentID string, isChild bool, allowedOutputs []string) DeviceFace }
type VirtualPluginDeriver interface { VirtualPlugins(agentID string, writable bool) PluginHost }
type PluginVisibleGate    interface { Visible(name string) bool }
```

编译期钉住（改接口即红）：

```go
var _ kernelapi.DeviceFace           = (*DeviceView)(nil)   // device/virtual.go
var _ kernelapi.VirtualDeviceDeriver  = (*Device)(nil)       // device/virtual.go
```

### 3.3 "确定性" = 实例化时算定三张表

```text
DeviceView{
    pluginTools / pluginToolIndex   ← 按 ToolPlugin 归属 ∩ 实例插件表，算一次
    channels    / channelIndex      ← 按 allowedOutputs，算一次
    inputs                          ← 按 Owner，算一次
}
```

查询 = 读字段（O(1)），**不再每次转 real 遍历**。

**为什么必须这样**（不是性能优化）：

- 渲染与执行各算一次 ⇒ 两次判定之间底层可能已变，两处结果不一致
- `EventDevicesChanged` 没有可失效的对象 ⇒ 通知机制空转

### 3.4 三档语义（插件优先于工具）

| 条目 | 该实例插件表 | 结果 |
| --- | --- | --- |
| 阶段 handler 的 `plugin == ""` | 任意 | **跑**（内核自身注册，不受实例授权收窄） |
| 阶段 handler 的 `plugin == P` | `P ∈ 表` | 跑 |
| 阶段 handler 的 `plugin == P` | `P ∉ 表` | **不跑** ← "禁用插件后钩子不触发" |
| 工具（`ToolPlugin` 归属 P） | `P ∉ 表` | 不进 `PluginTools()` |

### 3.5 装配点（面在哪挂）

| 位置 | 实例 |
| --- | --- |
| `kernelmod/agent/mod.go` | 根实例 |
| `kernelmod/agent/agenttype/construct.go` | 插件类型 |
| `resident/resident.go` | 驻留子 |
| `rtchild/rtchild.go` | rt 子 |
| `worker/instance.go` | 工作式子 |

★ 五个点各自派生**自己那份**面（`VirtualDevice(childID, isChild, allowedOutputs)`），
父子之间**不传**任何面/句柄（§3.1.1）。

两条路径：

```go
MountDeviceFace(deriver any) error        // 装配侧给设施实现
MountDeviceFaceFromKernel() error         // 子实例：基座自己去 kstate 取
```

**失败语义**（区分两种"没有面"）：

```text
ks == nil          ⇒ 独立使用（单测/独立工具）：静默 nil，取用点有存量兜底
ks != nil 缺设施   ⇒ 装配缺陷：**响亮报错**
```

---

## 四、变更通知：两层

```text
plghost 事实变化
  SetGrant / ClearGrant / 插件加载 / 卸载 / 崩溃（detachPlugin）/ 重载
      ↓ events.EventPluginsChanged     （发布口：plugin/registry.go publishPluginsChanged）
device.onPluginsChanged
  算"哪些实例的表里含插件 P"（无插件名 ⇒ 全部已登记实例；已指名 agent_id ⇒ 只它）
      ↓ events.EventDevicesChanged × N    （payload.agent_id **必填**，一条只服务一个实例）
基座.SubscribeDeviceFace
  只处理 agent_id == 自己 ⇒ MountDeviceFaceFromKernel() 重挂字段
```

**发布口共三处**（2026-12-04 补齐第三处）：

| 触发 | 位置 | reason |
| --- | --- | --- |
| 插件注册一条通道/工具声明 | `noteDecl` | `channel-decl` |
| 授权变更（SetGrant/ClearGrant） | 各处 grant 写入 | `grant` |
| **插件卸载/禁用/崩溃（声明被摘）** | **`detachPlugin` → `releasePluginChannels`** | **`channel-release`** |

★ 第三处原先缺失（真内核实测）：禁用 `remotedevice` 后声明已从 plghost 删掉，
但**没有发通知** ⇒ device 的 `SyncChannels` 再也不跑 ⇒ `devicectl` 通道永远留在
表里，模型看得见、调一次失败一次。机制（`SyncChannels` 的"多的摘"）是对的，
缺的是**触发它的那条通知**。

**为什么必须两层**：一个底层变化波及多个实例，而基座只关心自己那一个。
由 device 做"底层变化 → 受影响实例"的换算，基座只按 id 过滤。
若跳过中间层让基座直订 `EventPluginsChanged`，N 个实例各算一次全量影响面 = O(N²)。

**判据**：

| 判据 | 断言 |
| --- | --- |
| `TestPluginsChangedGroupsByAgentID` | 3 实例、2 个表含 cli ⇒ **2 条**事件；不含的实例**不**收 |
| `TestPluginsChangedRespectsExplicitTarget` | plghost 已指名 ⇒ 只发 1 条 |
| `TestPluginsChangedWithoutBusIsNoop` | 未装配总线 ⇒ 不发、不 panic |
| `TestEventDevicesChangedCarriesAgentID` | 常量值稳定 + 与 `EventPluginsChanged` **不同值** |

---

## 五、持久化：三张表三个所有者

| 表 | 所有者 | 路径 |
| --- | --- | --- |
| 创建参数 | `agent` 模块 | `<data>/agents/instances.json` |
| 授权（六档） | plghost | `<data>/plugins/grants.json` |
| 通道归属（Owner/Orphaned/Capacity） | device | `<data>/channels/registry.json` |
| 类型自己的状态 | 类型 | `context.json` / `graph.db` |

**范式**（照抄 `agent/registry/persist.go`，已用 3 年）：
`MkdirAll 0700` → `MarshalIndent` → 写 `.tmp` → `os.Rename`（原子）
`dataDir == ""` ⇒ 静默不落盘（单测路径）

**次序：先落盘、后通知。**

### 5.1 通道归属的落盘钩子（不依赖调用方记性）

通道变更点有 6 处。让每处各调一次 `SaveChannels` 就是"正确结果依赖调用方记性"。
所以钩子挂在登记表上：

```go
reg.SetOnChange(func(){ ... })
// Register / Unregister / AssignAndDrainStash / Orphan 内部在**锁外**触发
```

### 5.2 一个真实时序缺陷（务必记住）

**现象**：重启后通道归属恒为 `restored=0 skipped=0`，且稳定读到 38 字节的半截表。

**根因**：插件注册通道时触发 `SetOnChange` 钩子，而那一刻

- 落盘归属还没恢复（恢复要等 `tools_ready`）
- 登记表里只有刚注册的通道，`Owner` 全空

⇒ 钩子把**空归属写盘**，覆盖上一进程的正确数据，而这次启动的读取就在其后。

**修法**：`restoreDone atomic.Bool` 闸门 —— **恢复完成前只允许读、不允许写**。

**判据** `TestNoSaveBeforeRestore`（去掉闸门 ⇒ 红，已验证：`before` 正确、`after` 变 null）。

### 5.3 恢复时机

```text
device.Init 期只登记（SetPendingRestore），**不读**
EventToolsReady（"插件与通道已全部就位"的唯一信号）
  → agent 模块的 ready 钩子依次调：
      ① RestoreChannelsOnReady()   通道归属
      ② restoreChildren()          子实例
```

⚠️ 在 `device.Init` 里恢复会得到 `restored=0, skipped=2`（实测）——那时插件还没注册通道。

---

## 五·补、IO 通道：声明归 plghost，表归 device（2026-12-03）

用户裁定：

> 「把 iomanager 持有的插件相关逻辑还给 plghost，iomanager 只是面向 plghost 的
> 虚拟插件管理器的部分高层抽象（由 device 负责）」
>
> 「device 不是持有虚拟 plghost 吗？直接操作对象不就好了？还要什么拉取？
> 拉取场景只出现在更新虚拟管理器的场景」

### 终态

```text
插件 → SDK（RegisterOutputChannel / RegisterInputChannel）
        ↓
plghost  只记**声明** ChannelDecl{Plugin, Name, Output, Caps, Desc, Def, Handler}
         └ 不碰 IOManager（此前 regOutput 直接 iom.RegisterDevice 是越权）
        ↓ 内容变化时发一条 EventPluginsChanged（reason=channel-decl）
device   onPluginsChanged → SyncChannels()
         └ 经**虚拟插件管理器** ChannelDecls() 读声明，自己建/摘 IOManager 的表
IOManager 只存数据：设备表 / 通道登记表 / 队列 —— **不知道"插件"这个概念**
```

### 三处"去插件化"

| 之前 | 现在 |
| --- | --- |
| `InputChannel.Plugin` 字段（IOManager 记插件归属） | **删**；`DeviceView.InputChannels()` 返回时由 device 从虚拟管理器填 |
| `IOManager.RegisterInputChannelFrom(plugin, ...)` | **删**；`RegisterInputChannel(name, def)` 不带插件概念 |
| `DeviceFace.Plugins() PluginHost` | **删** → `PluginVisible(name) bool`（agent 包零处碰管理器本体） |

### 为什么"直接操作对象"而不是常态拉取

device 持有虚拟插件管理器对象 —— 平时要通道表就**直接读那个对象**。
只有对象内容变了（插件注册/卸载/授权变更）才由通知触发重建投影。
在装配期额外同步一次是错的：那时对象还没有任何声明，同步是空转。

### 判据（真内核）

`scripts/kernel-stress/e2e-io.py`（13 条断言）：出站通道建表、入站通道建表、
插件归属已填、`output_send__cli` 真发出、插件工具面仍通、`plugin_list` 走实例视图。

---

## 五·补二、日志：脱敏归 security，全量记录（2026-12-04）

用户裁定：

> 「不应该安全模块负责日志脱敏吗？」
> 「为什么不记录全量日志？」

### 两条

| 项 | 内容 |
| --- | --- |
| 脱敏入口 | `security.Runtime.ScrubLog(text, where)` —— **唯一实现**；`SecurityGate.ScrubLog` 是面。`Agent.scrubForLog` 只是委托 |
| 记录体积 | 工具结果 / 原始参数**脱敏后全量**记录，不再 `TruncateStr(…, 100/300)` |

### 为什么

- 脱敏此前在 agent 包（自己拼 `Store.Replace` + 自己打"拦截了一笔"），于是
  「哪些内容不能落盘」有**两个实现者**，漂移不会被安全审计看到。
- 截断本是**防泄密**手段，而防泄密由 `ScrubLog` 负责 —— 两件事混在一起的后果是
  日志降级成"只能看前 100 字符"，**不能作为排查/判据证据**（e2e 判据被迫只匹配
  前缀片段，非常脆弱）。体积由日志轮转控制。

---

## 六、类型侧与插件侧

### 六个内置类型（用户空间，不 Register 进依赖图）

```text
internal/agent/mainagent    主 agent（可替换，core.agent.main_type）
internal/agent/resident     驻留子
internal/agent/rtchild      rt 子
internal/agent/worker       工作式子
```

它们只经 `init() → registry.Register(Descriptor)` 登记进类型表。

### 叶子 / 契约 / 数据面

```text
internal/agent/api        执行契约（零内部依赖）
internal/agent/io         IO 抽象 + ChannelRegistry（零内部依赖）
internal/agent/kit        阶段管道 / 工具登记簿 / 安全值 / 渲染
internal/agent/registry   工具注册表 + 类型注册表 + Host 接口
internal/agent/provider   ProviderManager
internal/agent/agentreg   agent 记录表实现（纯数据）
```

### 12 个内置插件（同进程）

`agentcli cfgmgr cli healthcheck knowledge multimodal pluginmgr remotedevice seemedia seq skillmgr webui`

---

## 七、**未完成**（诚实清单，每条给取数）

### 7.1 工具维度的授权三档 —— **已接通**（2026-11-28，2026-11-29 重建复核）

改造前的实测缺口（三处断点）：

```text
Grant.ToolVisible   → 生产调用方 0 处
Facts.AddTools      → 生产写入 0 处
SetGrant            → 生产调用方 0 处（grants map 的生产写入方是零）
security 的 per-agent 判定读 AllowedTools/DenyTools（无 Add）
```

⇒ "给子 declare `add_tools:["cmd_*"]`" 当时**无效**：记录表里没有、判定里没有、
表运算里也没有（plghost 读的是自己那张无人写的 map）。

**现在的接线**（四个环节，缺一即失效）：

```text
① arg 七键 → registry.ParseGrantArg     internal/agent/registry/grantarg.go（唯一解析点）
② AgentConfig.Allowed/Add/DenyTools
   + Allowed/Add/DenyPlugins             基座构造时传入
③ AgentRecord.Facts                     agent.New 登记（七档全写，含插件三档）
④ 两个消费方读同一份：
     plghost  GrantOf = Facts ∪ 运行期叠加层   → PluginTable / ToolTable
     security factsPolicy 带 AddTools          → authz.Visible 判定
```

表运算**只有一份实现**：`internal/authz`（叶子包）。
`plugin.Grant.ToolTable` / `security` 的 per-agent 判定 / 基座渲染过滤
全部调它 —— "两处各算一次必然漂移"在结构上不可能。

**取数**：

```bash
rg -n "AddTools" internal/ --glob '!*_test.go'   # 解析/写入/判定三处都在
rg -n "authz.Visible|authz.Table" internal/       # 三方共用一份实现
```

**诚实补充（不要让本文读成“ToolVisible 已有调用方”）**：

`Grant.ToolVisible` 仍**没有生产调用方**（仍是 0 处），但它的**返回值语义**
已被三方实际使用：

```text
plghost  Grant.ToolTable(all)      → 表运算（调 authz.Table）
security per-agent 判定           → authz.Visible（同一个函数）
基座渲染 toolAllowedForRender     → authz.Visible
```

⇒ 工具三档**已生效**，但生效路径不是"某人调 ToolVisible"，而是三方共调 `authz`。
`ToolVisible` 现在是 `authz.Visible` 的一层名字（留作窄判定的单一入口），
可以删，但删它不是本轮目的 —— 诚实地把它留在“零调用方”状态。

**判据**（`internal/security/test/grant_wiring_contract_test.go`，全部变异验证过）：

| 判据 | 断言 |
| --- | --- |
| `TestAddToolsReachesBothConsumers` | `add_tools` 同时被 security 与 plghost 看到，且两者的**表结果一致** |
| `TestDenyRemovesFromAllowedSet` | deny 撤掉 allow 里的项（两个消费方都消失） |
| `TestGrantArgNeverDropsATier` | 七档往返不丢档（回写/落盘路径） |
| `TestGrantArgRejectsMidWildcard` | 中间 `*` 被拒（规则必须一眼可判） |

**变异证据**：从 `factsPolicy` 删掉 `AddTools` ⇒ 判据红（`add_tools` 里的工具被拒）；
让 `GrantOf` 忽略 `AgentFacts` ⇒ plghost 的表与 security 判定分岔，判据红。

### 7.2 skill 归属与按实例裁剪 —— **已接通**（2026-11-28，2026-11-29 重建复核）

改造前：`SkillEntry` 无 `plugin` 字段，订阅处只读 `path`、**丢弃** `from_plugin`。

**现在**（分工与纪律是关键）：

```text
发布方（pluginmgr / builtin_skill）  → EventSkillDetected{path, from_plugin}
skillmgr 订阅                      → 只读并**记住**归属（SkillEntry.plugin）
                                   → 自己不判定（被约束者不自己判）
索引声明                            → **按来源分段**，每段报 SourcePlugins
渲染方（mainagent）                 → 按本实例 PluginVisibleGate 逐段剔除
工具执行                           → callerAgent 从执行链下传，
                                     skillmgr 用 sdk.PluginVisibleAt 问内核
```

判定的**唯一实现**在 plghost：`Registry.PluginVisibleAt` → `Grant.PluginVisible`。
SDK 只开一个窄询问口（`SourceVisibility` 接口 + `PluginVisibleAt`），插件只问不判。

**为什么索引要按来源分段**：一整段只能整体保留/整体剔除，表达不了
"禁了 cli 但 seq 还在"。而内核**不解析**技能索引的文本格式 ——
那会让插件的内容格式变成内核契约。分段让"段级剔除"等于"条目级剔除"，
同时内核只认识"段属于哪些来源"。

**为什么需要调用方身份**：`skill_list` 是无参数的扫描工具，它必须知道
"哪个实例在调我"才能问可见性。该事实内核本来就有（device 的 `h.AgentID()`），
之前只是没往下传 —— 现在经 `kit` 的 args 旁路键下传（与既有 `execute_ctx` 同形，
剥除后下发）。

**取数**：

```bash
rg -n "SourcePlugins" internal/ third_party/hologramagentsdk/sdk/systemprompt.go
rg -n "PluginVisibleAt" internal/            # 判定实现 + 窄询问口
```

**判据**（全部变异验证过）：

| 判据 | 文件 | 断言 |
| --- | --- | --- |
| `TestOwnedSkillHiddenWhenSourcePluginInvisible` | `skillmgr/test/` | 禁 cli ⇒ `skill_list` 里没有它的 skill，且**确实问过内核** |
| `TestOwnedSkillVisibleWhenSourcePluginVisible` | 同上 | 对照组：可见来源不裁 |
| `TestSkillIndexSplitsBySourcePlugin` | 同上 | 索引按来源分段并报 `SourcePlugins` |
| `TestSectionHiddenWhenSourcePluginInvisible` | `mainagent/` | 渲染面剔除不可见来源的段 |
| `TestSectionWithoutSourcesAlwaysRendered` | 同上 | 无来源段（内核/用户的）不受裁 |
| `TestSectionHiddenWhenAnySourceInvisible` | 同上 | 混合来源段：任一不可见即剔除 |
| `TestSectionDroppedWhenGateMissing` | 同上 | 视图不回答可见性 ⇒ 保守剔除 |

**变异证据**：

- 订阅处丢弃 `from_plugin` ⇒ 三条 skillmgr 判据全红
- 让 `skill_list` 先过滤但不问内核（自己判）⇒ 判据报"没有询问内核"
- 索引不分段（全塞一段）⇒ 分段判据红
- 删掉渲染侧的 `mergePluginSections` 裁剪 ⇒ 渲染判据红（**这条最初写成假判据**：
  判据只调纯判定函数，删掉生产路径的调用它仍是绿的 —— 已改为生产与判据共用
  `mergePluginSections` 这一入口）

### 7.2 补：插件启停必须经虚拟插件管理器（2026-11-28）

改造前的实测缺口：

```text
PluginHost 接口      没有 StopPlugin/StartPlugin/DisablePlugin/EnablePlugin
virtualHost          所以实现不了 ⇒ 启停无门禁
sdk.PluginMgr()      注入**裸 Registry** ⇒ plugin_start/stop/disable/enable
                     四个工具直连全局状态 ⇒ **子实例也能停掉全局插件**
```

而虚拟插件管理器对**重载**是有门禁的（`writable` + `visible`），
对启停却一道都没有 —— 因为它压根不在接口里。

**现在的两条道路**（用户裁定「保留两条道路」）：

```text
PluginMgr()            进程级：这个内核装了什么（只读：List/Dir/Metas）
PluginMgrFor(agentID)  实例级：**谁能改什么**（启停 ⇒ 过门禁）
```

实现在**虚拟插件管理器**（`virtualHost`），与 `ReloadOne` 逐字同构：

```go
// 只读视图（子实例）⇒ 一律拒绝写，**报错而不是静默**
if !v.writable { return fmt.Errorf("插件%s需要主 agent 权限（本实例是只读视图）", action) }
if !v.visible(name) { return fmt.Errorf("插件 %q 不在本实例的可见范围内", name) }
return v.real.StopPlugin(name)      // ← 执行仍委托 plghost
```

`virtualHost` 现在实现完整 `sdk.PluginManager`（17 个方法），编译期钉住：
`var _ sdk.PluginManager = (*virtualHost)(nil)`。

**取数**：

```bash
rg -n "PluginMgrFor" internal/              # 接口 + 实现 + 注入点
rg -n "pluginMgrFor\(args\)" internal/plugins/pluginmgr/  # 4 处写操作走实例级
rg -n "gateWrite" internal/plugin/virtual.go # 门禁的唯一实现
```

**判据**（`internal/plugin/test/plugin_toggle_gate_contract_test.go`）：

| 判据 | 断言 |
| --- | --- |
| `TestToggleRequiresWritableView` | 只读视图（子实例）四项启停**全部被拒**且文案可执行 |
| `TestToggleRejectsInvisiblePlugin` | 可写视图也不能动**不可见**的插件 |
| `TestToggleDoesNotLeakExistence` | 读查询不泄露不可见插件的存在性 |
| `TestInstanceLevelDeriverReturnsVirtualView` | 实例级入口给的是**虚拟视图**（不是裸 plghost） |

**变异证据**：

- 去掉 `gateWrite` 的 `writable` 检查 ⇒ `TestToggleRequiresWritableView` 红
- `PluginMgrFor` 退回裸 `Registry` ⇒ `TestInstanceLevelDeriverReturnsVirtualView` 红

★ 最后这条最初是**假判据**：它只断言 `err == nil`，而裸 plghost 在空注册表上
也报“未在运行”（也是 error）⇒ 变异时不会红。已改为断言**错误文案**含“可见范围”。

**未动**：`PluginMgr()`（进程级）仍返回裸 plghost —— 这是“两条道路”的第一条，
它只提供只读状态面（`ListLoadedPlugins` / `PluginDir` / `PluginMetas`），
启停不在其中。

### 7.2 补二：通道划分入口归 device（2026-11-28，§7.7）

改造前：`Assign` / `Orphan` / `AssignAndDrainStash` 散在 rtchild(6) /
resident(4) / 基座(8) 里直连 `ChannelRegistry`。

```text
· 划分改的是**全局状态（Owner）**，却没有一个实例门禁
· 任何实例都能把**别人的**通道打成悬空 ⇒ 对方仍在收输入、
  却突然发现 Owner 没了（症状：消息时有时无）
```

**现在**：入口在 `DeviceFace`（通道的正式管理者）。

```go
AssignChannel(name, agentID string, capacity int) (drained []*agentIO.InputEvent, err error)
AssignChannelWithCapability(name, agentID string, capacity int, wantCap, agentCap agentIO.OutputCapability) error
OrphanChannel(name string) error
```

**落盘与通知不需要调用方做**：登记表的 `SetOnChange` 钩子已经做了
“先落盘、后 `publishChannelsChanged()`”（`device/mod.go`），所以划分走
这里就自动获得：归属落盘 → `EventDevicesChanged` 按 agentID 分组 →
各实例 `SubscribeDeviceFace` 重挂 → `VirtualDevice(...)` **重算算定表**。

这正是 §3.3 的“确定性”要求：划分后视图必须失效重建，
否则渲染与执行会读到不一致的旧快照。

**门禁（两条同时成立）**：

```text
① 目标身份被承认：本人 / 该通道当前已属它（幂等）/ 它是本实例的**子**
② 该通道在本实例的**算定输入表**里（本实例管辖的通道）
```

①的子判定用**记录表**（`AgentIndex.ParentOf`，本轮新增），不靠猜、
也不让调用方声明 —— 用户裁定 A：「把“谁是子”这个事实留在内核唯一来源」。

**能力位仍由调用方给**（`AssignChannelWithCapability`）：device 不持有
agent 能力面（那是基座的事实）。让 device 去查会多开一个“谁有什么能力”
的答案，而本仓禁止这种形态。

**取数**：

```bash
rg -n "AssignChannel|OrphanChannel" internal/ --glob '!*_test.go'
rg -n "ParentOf" internal/                    # 记录表的子关系读口
```

**判据**（`internal/kernelmod/device/channel_assign_contract_test.go`）：

| 判据 | 断言 |
| --- | --- |
| `TestAssignChannelRejectsForeignTarget` | 不能划给**陌生实例** |
| `TestAssignChannelAllowsOwnChild` | 父划给子**必须允许**（否则 resident/rtchild 全挂） |
| `TestOrphanChannelRejectsForeignOwner` | 不能残别人持有的通道 |
| `TestAssignChannelDrainsStash` | 悬空期积压的事件必须**交出** |
| `TestAssignChannelWithCapabilityRejectsWrongCap` | 能力校验没丢 |

**变异证据**：

- 去掉 `ParentOf` 判断 ⇒ `TestAssignChannelAllowsOwnChild` 红
- 门禁退化为“只看通道在不在表里” ⇒ `TestAssignChannelRejectsForeignTarget` 红

★ 第一版门禁就是后者（只检查通道、不检查目标）—— 判据当场抓到。

### 7.3 内置插件 panic —— **不适用**（用户裁定 2026-12-04）

> 「内置插件永远不崩溃，崩溃就说明没有达到上线标准」

这条原先是"待实现"：说内置插件 panic 后注册面留在表里，该像 proc 插件一样
走 `detachPlugin`。裁定之后它不再是缺口 —— **兜底本身才是问题**：
catch 一个 panic 等于让插件带着损坏的内部状态继续服务，比崩溃更危险。

已删除 6 处插件回调路径的 `recover()`（commit 见下）：

| 位置 | 原来 catch 的是什么 |
| --- | --- |
| `kit/toolreg.go:ExecuteToolCtx` | 插件工具 handler panic → 转成 `err` 返回 |
| `kit/stagehost.go:runEntries` | stage handler panic → 只留日志，其余 handler 继续 |
| `plugin/registry.go:Shutdown` | 插件 `Stop()` panic → 只留日志，继续停别的 |
| `io/channel.go:ExecuteToolCtx` | 设备 `Execute` panic → 转成 `err` 返回 |
| `agenttype/callbacks.go:startLoop` | 插件类型 `Loop` panic → 只留日志 |
| `device/toolexec_single.go:executeWithBounds` | 执行链总兜底 → 转成 `ToolError` |

★ 第 6 条最关键：前 5 条拆掉后，只要它还在，panic 就会被转成一条
"看起来正常的工具失败结果"，兜底等于复活。删除它之后 panic 才真正穿到进程边界。

**判据**：删掉 ``TestRunStagePanicDoesNotKillRun``（断言的是已废弃的隔离语义）。
**变异验证**：注册一个 panic 的 stage handler ⇒ 进程崩（实测栈穿到 `runEntries`）。

### 7.4 崩溃路径零判据

```text
grep -rn "onProcCrash|crashplugin|Crash" --include=*_test.go internal/plugin/
→ 只有一条注释："onCrash 传 nil：崩溃判定不属于这些判据的职责"
```

补它的两个障碍（已实测）：

1. `proc.Plugin` 不导出 `Call`；`tool.invoke` 是内核→插件方向，外部触发不了。
   `crashplugin.go` 当前**不注册任何工具** ⇒ 也无法经 `core.tool(name)` 触发。
2. e2e 环境 12 个插件全是内置 ⇒ 造不出真实进程崩溃。

### 7.5 `iobus` 一个模块两职责 —— **已拆完**（2026-11-28，2026-11-29 重建复核）

改造前：`kernelmod/iobus` 同时提供

```text
FacKernelIO / FacIO   IO 抽象层     ← 消费方：stagehost / device / pluginhost / agent
FacEventBusRaw        裸事件总线     ← 消费方：只有 security
```

共同点只是"都不依赖任何模块"，而模块名（`kernel-api`）读不出它提供什么 ——
而模块名就是本仓的装配协议。

**拆完后的形态**（2026-12-03 订正归属）：

| 谁 | 提供 | 为什么 |
| --- | --- | --- |
| `kernelmod/kernelbus`（第 0 层） | `FacEventBusRaw` | 只做裸总线；security 劫持后注册代理面 |
| **device**（第 4 层） | `FacKernelIO` / `FacIO` | **IOManager 归 device**（设计 §"device 接管 IOManager"：devices=出站设备表、channelReg=入站通道表，两者都在 IOManager 上）。device 创建它并提供设施名，Init 时注入 plghost 供 SDK 晚绑定。 |

⇒ plghost 对外提供**虚拟插件管理器对象**（插件/工具/阶段三维），device 持有它 +
IOManager，对外提供**虚拟 device 对象**。`kernelio` 这个模块**不再存在**。

⚠️ 2026-12-03 之前本文写"IOManager 造主应当是 plghost"——那是错的，与设计
（device 接管 IOManager）矛盾。已按 `device_facts` 订正。

**拆的过程中清掉三处历史残留依赖**（都只出现在 `Requires` 里、代码零使用）：

```text
kernelmod/stagehost   FacKernelIO  ← 注释自陈"只为了 pluginReg.SetIOManager"，那已归 pluginhost
kernelmod/migration   "kernel-io"   ← 字符串声明，代码零处使用 IOManager
kernelmod/pluginhost  FacKernelIO   ← 它现在**自己提供**该设施 ⇒ 自依赖环
```

不删这三处，依赖图直接报**循环依赖**（实测：`plugin-host → kernel-io(自己提供) → plugin-host`）。

**取数**：

```bash
go run ./cmd/homed-depgraph -print     # → 16 个模块 7 层（第 0 层含 kernel-bus）
ls internal/kernelmod/ | grep -E "iobus|kernelio"   # 应为空
grep -n "func (r \*Registry) IOManager" internal/plugin/registry.go
```

**真内核实测**（不是只编译过）：

```text
[homed] kernel bus ready: raw EventBus (security will hijack it)
[device] ready: tool+ch manager (tools=0, secured=true)
[pluginhost] tools_ready published (12 plugins)
[homed] kernel assembly complete: 7 layers / 16 modules
```

### 7.6 `stagehost` 改插件的包级全局 —— **已消除**（2026-11-28，2026-11-29 重建复核）

改造前（`stagehost` 的 `Init` 里）：

```go
cli.DefaultSocket = ks.CLISocket
webui.SetListenOverride(resolveWebUIOverride(ks.CfgReg, ks.HTTPAddr))
```

两个症状叠加：

```text
① 内核设施改另一个设施（插件）的**包级变量** —— 没有唯一写入者，谁都能改
② 为了让这两行编译，内核模块（第 3 层）必须 import internal/plugins/* 
   ⇒ **层序倒置**：内核不该知道任何具体插件
```

**改法：走 config 注入，不新增通道**（工厂入参 `config map[string]interface{}` 本就存在）

```text
plugin.KernelCfgCLISocket   "kernel.cli_socket"    → cfg 键
plugin.KernelCfgWebUIAddr   "kernel.webui_addr"    → cfg 键

pluginhost（既有 CfgReg + 持有 plghost）
    → pluginReg.SetKernelConfig(...)        注入
    → readConfig 合并进工厂 cfg             传递
    → cli / webui 工厂自己读                消费
```

**包级全局已删除**：

| 删掉的符号 | 现在在哪 |
| --- | --- |
| `cli.DefaultSocket`（`var`） | 工厂从 `cfg[KernelCfgCLISocket]` 读 |
| `webui.SetListenOverride()` + `var listenOverride` | `Plugin.listenOverride` **实例字段**，工厂从 `cfg[KernelCfgWebUIAddr]` 填 |
| `resolveWebUIOverride()` | 从 stagehost **迁到** pluginhost（它既有 CfgReg 又持有 plghost） |

**取数**：

```bash
grep -rn "internal/plugins/" --include='*.go' internal/kernelmod/ | grep -v '//'   # 应为空
grep -rn "^var DefaultSocket\|^func SetListenOverride\|^var listenOverride" --include='*.go' internal/plugins/  # 应为空
grep -n "func (r \*Registry) SetKernelConfig\|KernelCfgCLISocket" internal/plugin/registry.go
```

**真内核实测**（`-webui` 与 `-socket` 都经 cfg 抵达插件）：

```text
[webui] HTTP server listening on 127.0.0.1:18202
[cli] unix socket listening on /var/tmp/bt3/custom.sock
```

**判据**：

| 判据 | 断言 |
| --- | --- |
| `TestListenAddrPrecedence`（webui） | 覆盖值 > 插件设置 > 内置默认（5 个子例） |
| `TestListenOverrideIsPerInstance`（webui） | override 是**实例字段**（两实例不互相污染） |
| `TestKernelConfigReachesFactoryConfig`（plugin） | 注入链最后一米；**覆盖顺序**（启动参数 > 磁盘 skill.json）；磁盘其它键不被冲掉 |
| `TestReadConfigToleratesNullSkillJSON`（plugin） | `skill.json` == `null` 时不 panic |

**变异证据**：

- 忽略 override（退回"死配置"）⇒ `TestListenAddrPrecedence` 红
- override 退回包级全局 ⇒ `TestListenOverrideIsPerInstance` 红
- `readConfig` 忘记合并内核配置 ⇒ `TestKernelConfigReachesFactoryConfig` 红
- 去掉 `meta != nil` 检查 ⇒ `TestReadConfigToleratesNullSkillJSON` **真 panic**
  （`assignment to entry in nil map`）

★ 第二条最初是**假判据**：它只比较两个实例的字段值，删掉生产路径的
`p.resolveAddr()` 它仍是绿的（实测确认）。已改为让判据与生产**共用**
`(*Plugin).resolveAddr` 这个入口。

★ `meta != nil` 那条是写判据时**顺手发现的真缺陷**：`json.Unmarshal`
对 `null` 不报错但 map 仍是 nil，而本次改动要往 cfg 里写内核配置 ⇒
`skill.json` 内容是 `null` 的插件会让内核 panic。

### 7.7 补四：`callparent` 组工具**从未注册**（2026-11-28）

★ 这是"机制存在 ≠ 接线生效"最完整的一例：机制齐全、三个内部调用点也接上了，
但**模型没有入口去用它**。

#### 缺口

用户裁定原文（`callparent.go` 引用）：

> 「内核统一向子 agent 暴露一个 callparent 接口（各个子 agent 借助这个接口
> 实现如 **askparent**、contextfull 等，该接口可设置 l1-l3 的中断）」

而实测：

```text
grep -rn "askparent"          → 4 处，**全是注释**
基座内核族 9 个工具            → 全部 SideAny
childadmin 3 个               → 全部 SideParent
SideChild                     → **0 个**
CallParent 的调用方           → 3 个，**全是内核自发**（SpawnResident 完成汇报 /
                                SpawnRTChild / CloseRTChild）
CallKindAsk                   → 生产里**零发出者**
```

⇒ 子 agent 的模型无法主动问父、无法主动汇报。`askparent` 只活在注释里。

#### 契约（与 `admin_child` 同时定的，docs §5）

```text
父 → 子   admin_child(type, action, meta, arg)     ← childadmin_register.go
子 → 父   CallParent(level, kind, text, meta)      ← callparent_register.go
```

用户裁定：「admin 系列和 callparent 系列**都是基座主动追加到对应 agent 的
工具表**，同时基座提供接口。而不是硬编码 —— 硬编码会导致 agent 类型间耦合。」

#### 落地：拆成语义化工具（level+kind 由工具固定，不由模型选）

| 工具 | Side | level | kind | 为什么固定 |
| --- | --- | --- | --- | --- |
| `askparent` | `SideChild` | L3 | `ask` | level/kind 是**内核语义**，模型没有依据去选；选错还不报错（该 L3 的提问写成 L1 就沉在队列里） |
| `reportparent` | `SideChild` | L1 | `notify` | 同上 |

**刻意不注册**（留在内核自发路径）：

```text
contextfull   上下文撞窗 —— resident 的 handleChildContextFull / rt 的 rtRunOnce 自动触发。
              它是**上下文处理链的一环**，不是模型可决定的动作：模型既不知道剩余窗口，
              也不该能"假装撞窗"去诱发父的回收。
handover      回收时的上下文交接 —— CloseRTChild 时发。子说"把我交出去"没有意义。
```

#### 同时删掉两个死字段

```text
resident/state.go  notifyParent func(text string)   ← 只被赋值，**零调用方**
rtchild/state.go   notifyParent func(text string)   ← 同上
resident/manager.go mkResident(…, notifyParent, …)  ← 形参跟着删
```

它们是旧协议残留。留着不只是死代码 —— 它诱导后来者以为"类型还有个上行口"，
于是在类型里接线，而那正是用户裁定要消灭的形态。

#### 取数

```bash
grep -n "func registerCallParentTools" internal/agent/agent/callparent_register.go
grep -rn "^\s*notifyParent " --include='*.go' internal/    # 应为空
go test ./internal/kernelmod/device/ -run TestKernelToolDefsSplitByInstanceSide
```

#### 判据（唯一一条，覆盖两端）

`internal/kernelmod/device/callparent_tools_contract_test.go`
`TestKernelToolDefsSplitByInstanceSide`

| 断言 | 为什么必须 |
| --- | --- |
| 子侧有 `askparent` / `reportparent` | 本次补的核心 |
| 父侧**没有**这两个 | 父无上级，给它会让模型困惑 |
| 父侧有 `admin_child` 三件套，子侧没有 | 对称性（子无下级） |
| `SideAny` 工具两侧都有 | 「父子对内核唯一区别是父被默认拉起」 |
| 同实例两次派生清单相同 | 算定的确定性要求 |

**变异证据**：

- 上行工具改成 `SideAny` ⇒ 父侧也看到 `askparent` ⇒ **红**
- 删掉注册 ⇒ 子侧看不到 ⇒ **红**

#### 真内核实测（不只单测）

```text
[resident:ask-probe-1] executing tool: askparent (plugin=core, id=call_mock_ask)
[resident:ask-probe-1] tool askparent result: 已上报（L3 交互级）：父会尽快处理
[agent] text from ask-probe-1 → response (127ms, tools=[])
```

第三行是**父侧收件证据**：父收到了子 `askparent` 投递的那条正文并处理了。

工具数对照（同一内核）：父 108 / 子 94。

### 7.7 补五：槽内工具写入口收进 device（plan-new §三 第②步，2026-11-28）

#### 改造前（"逃逸"）

```text
kernelmod/tool  Provides FacToolReg（一个空的 kit.ToolRegistry 容器）
        ↓ 基座自己 Require 它并挂到字段
kernelmod/agent/mod.go:337   agent.MountToolRegistry(MustValue[*kit.ToolRegistry](k, FacToolReg))
        ↓ 且基座把它传给每个子实例
resident/rtchild/worker/agenttype 4 处 child.MountToolRegistry(parent.ToolRegistry())

⇒ 基座与 device 持有**同一个指针**，各自都能写
⇒ "工具面归 device"只是名义上的（两个写入口）
```

槽工具的写入口尤其明显：`(*Agent).RegisterExtSlot` 直接调
`registry.RegisterToolReplace` 写**全局**表，绕过 device。

#### 改造后

```text
DeviceFace.RegisterExtSlot(ownerAgentID string, tools []registry.Tool) error
DeviceFace.SlotTools() []registry.Tool
```

| 谁 | 做什么 | 为什么 |
| --- | --- | --- |
| device | 写**真实**表（它持有 `tools *kit.ToolRegistry`） | 唯一写入口 |
| 基座 | 只**转达**（`df.RegisterExtSlot(string(a.id), tools)`） | 它不再持有写口 |
| 渲染 | 合并 `KernelToolDefs()` + `SlotTools()` | 同一张表、同一条去重/顺序 |

**归属由调用方给**（`ownerAgentID`）：device 不持有"谁是主 agent"的层级事实
（与 `AssignChannelWithCapability` 不收 `agentCap` 同一纪律）。

**槽工具按 owner 可见性裁**（`pluginAllowed(t.Owner)`）：槽工具的归属是
"交出它的那个 agent"，而"这个 agent 的能力能不能给我用"正是插件表表达的东西。

**创建参数划定暴露范围**（docs §6.2 规则 3）仍落在**渲染出口**的
`FilterToolDefsForRender` —— 那是已有的唯一三档裁剪点，不在这里再造一份。

#### 取数

```bash
grep -n "func (d \*Device) RegisterExtSlot\|func (v \*DeviceView) SlotTools" internal/kernelmod/device/virtual.go
grep -n "df.RegisterExtSlot" internal/agent/agent/extslot.go
```

#### 判据

| 判据 | 断言 |
| --- | --- |
| `TestSlotToolsOwnedAndScopedByDevice` | 注册后 owner 归属正确、`Slot` 标记在、面能取回、**不混内核族工具** |
| `TestSlotToolsFilteredByOwnerVisibility` | 按 owner 可见性裁（用**真实** plugin.Registry 设 grant） |

**变异证据**：

- `RegisterExtSlot` 不写 `Slot` 标记 ⇒ `TestSlotToolsOwnedAndScopedByDevice` **红**
- `SlotTools` 不按 owner 裁 ⇒ `TestSlotToolsFilteredByOwnerVisibility` **红**

★ 第二条判据是**补出来的**：第一版在 `plugins == nil` 时跑，而
`pluginAllowed` 对未装配插件视图返回 true ⇒ "不裁"与"裁"行为相同，
变异**不会红**。补上真实 `plugin.Registry` + `SetGrant` 之后才有区分度。

★ 判据桩也曾踩坑：探针面嵌入 `nil` 的 `DeviceFace`，新增 `SlotTools()`
后立刻 nil 解引用 panic —— 这正好证明"接口新增方法必须同步所有实现"。

### 7.7 补七：删掉基座工具表字段（plan-new §三 第②步收尾，2026-11-28）

#### 判据（plan-new 原文）

> 「判据：基座字段类型里不再有 `*kit.ToolRegistry`」

#### 改造前

```text
kernelmod/agent/mod.go:337   agent.MountToolRegistry(FacToolReg)   ← 基座拿到指针
        ↓ 再传给每个子实例
resident / rtchild / worker / agenttype  4 处 child.MountToolRegistry(parent.ToolRegistry())

⇒ 基座与 device 持有**同一个** *kit.ToolRegistry 指针 ⇒ 两个写入口
⇒ "工具面归 device"只是名义上的
```

#### 改造后

```text
基座 struct：无 toolReg 字段
基座方法：  无 ToolRegistry() / MountToolRegistry()
工具面只从两处来：
  DeviceFace.PluginTools / KernelToolDefs / SlotTools   ← 已按实例算定
  ToolRegistryOf()（包级，从 FacToolReg 现取）           ← 未装配设备面时的兜底
```

`ToolRegistryOf()` 是**明确定义的状态**（单测 / 独立工具 / 裁剪版内核），
不是降级路径 —— 与 `pluginToolDefs` 的同款兜底同一理由。

#### 取数

```bash
awk '/^type Agent struct/,/^}/' internal/agent/agent/agent.go | grep -c 'kit.ToolRegistry'   # 应为 0
grep -rn "MountToolRegistry" --include='*.go' internal/ | grep -v '//'                       # 应为空
grep -rn "func (a \*Agent) ToolRegistry" --include='*.go' internal/                          # 应为空
```

#### 判据侧的连带修正

`mount_wiring_test.go` 整条测的是已删的 `MountToolRegistry` 机制 ⇒ **删除**
（不改造：它测的东西不存在了）。

其余 11 条（并发位 / 路径守卫 / 网络守卫）测的是**真实行为**，必须保留。
它们的辅助 `faces.mount` 改为把工具表**装进 kstate 的 `FacToolReg`**
（生产装配的形态），让包级 `ToolRegistryOf()` 取到。

★ 这里踩了一个坑：`kstate` 是进程级单例，而 `Provide` 对同名设施**拒绝覆盖**
（第二次提供打警告并保留第一次的）。于是同一个包里的多条判据互相污染 ——
表现为"某个工具莫名消失 / 别的插件的工具被删了"，两条判据当场红。

修法：`mount` 每次挂一个**全新**的 `kstate.State`。生产里一个进程一个内核，
单例是对的；判据里每条要独立。

### 7.7 补六：四类型上下文策略 + 删掉臆造的 `Validate()`（2026-11-28）

#### 用户裁定（hooks.go 引用）

> 「overflow 里不应该有具体逻辑，它应该是一个预定义的钩子，
>   各个子 agent 注册这个钩子来定义各自的 overflow 行为」

#### 改造前：四个类型只两个声明了策略

| 类型 | ContextBudget | OverflowHandler | 实际策略 |
| --- | --- | --- | --- |
| mainagent | ✓ | ✓ | 策略裁剪型（阈值 1.25 / 恢复预算 2 / 水页判定 / 记账） |
| resident | ✓ | ✓ | 整窗不裁，撞窗上报父决策 |
| **rtchild** | ✓ | **✗** | 滑窗 —— 但裁剪写在 `buildRTContext` 里**直调**纯函数，绕开钩子 |
| **worker** | **✗** | **✗** | 对上下文**零处理**（它跑最多 30 轮工具循环，最该防撞窗） |

后果不是"这两个类型没有策略"，而是**读钩子表的人以为它们没有策略**。

#### 修正

**① rt：滑窗进钩子**

抽出 `rtWindowPlan`（纯判定）+ `rtWindowVerdict`（结论），
`OverflowHandler` 与 `rtTrimToWindow` **共用同一份判定** —— 各算一次必然
出现"钩子说该裁 3 组、装配裁了 5 组"那种没法解释的偏差。

**② worker：折叠中段（不丢弃）**

```text
rt     滑窗整组丢弃 —— 通话现场，"刚才说什么"不重要
worker 折叠中段     —— 任务执行体，中段是"我已经做过什么"，丢掉会重复劳动
```

`compressWorkerContext` 保留 system + 最近若干组 + 本轮输入，中段折叠成
一条带条数的摘要占位。边界永远落在**组**边界（assistant(tool_calls) 与
紧随的 tool 结果不可拆，切开上游 400）。

#### 同时删掉 `Hooks.Validate()` —— 一个臆造的检查

它声称 `ContextBudget` 是**必填**，但与基座自己的行为**自相矛盾**：

```text
Hooks.Validate        说 ContextBudget 缺了要报错
ContextTokenBudget    有 nil 兜底：返回 b.ContextTokens（策略裁剪型预算）
```

即"缺了它"并不会产生错误行为 —— 兜底给的就是正确值。那"必填"这个断言
就是臆造的。

它还有两个实际害处：

```text
① 阶段倒置：Validate 被 mainagent 在 New()（Construct，第一阶段）调用，
   而钩子按设计在 Initialize（第二阶段）装配。第一阶段校验第二阶段的产物
   ⇒ 任何"把钩子放进 Initialize"的正确写法都会被拦下，
   逼着人往 Construct 里塞装配代码（我本轮就被它逼着来回搬了两次）。
② 只在一个类型上生效：四个内置类型里只有 mainagent 调它，
   resident / rtchild / worker 从不调 —— 它没有统一四类，反而制造特例。
```

槽位缺失的真实后果本来就够响亮：`Runtime` 缺 ⇒ `Start` 时立刻炸；
`ContextBudget` 缺 ⇒ 走正确兜底；`OverflowHandler` 缺 ⇒ 明确的策略（不处置）。

删掉之后，四个类型统一「**Initialize 里装钩子**」，读钩子表就能看出每个
类型的策略。

#### 判据

`internal/agent/agent/test/context_strategy_contract_test.go`
`TestEveryTypeDeclaresContextStrategy`

| 断言 | 为什么 |
| --- | --- |
| 四个类型都声明 `ContextBudget` | 缺了拼装时间线没有预算依据 |
| 四个类型都声明 `OverflowHandler` | 用户裁定要求各类型注册钩子定义自己的行为 |
| `ContextBudget` 返回正数 | 声明了却恒返回 0 等于没声明 |
| **一条装配路径**（都跑 `Initialize`） | 不为 main 开特例 —— 开了就等于承认它有两条路径 |

★ 判据必须喂**完整**的 `TokenBudget`：不同策略读不同字段 ——
整窗型读 `MaxContext`，策略裁剪型（main）读 `ContextTokens`。
只填 `MaxContext` 会让 main 返回 0，看起来像"它没给预算"，
实际是判据传参不全（第一版就是这么误报的）。

**变异证据**：

- rt 退回零注册 ⇒ `TestEveryTypeDeclaresContextStrategy/rt` **红**
- worker 退回零声明 ⇒ `.../worker` **红**

### 7.7 补三：真内核 e2e 抓到的四处接线缺陷（2026-11-28）

★ 这三条**都不是推演出来的**，是 `scripts/kernel-stress/e2e-round7.py`
在真实内核上跑出来的。共同点：单测全绿，生产不可用。

#### 缺陷 1：`AgentConfig.Agents` 字段**不存在**（只有注释）

```text
注释写着「Agents 必须进 AgentConfig」
实际：struct 里没有这个字段 ⇒ 构造点无处可传
```

后果（两条同时发生）：

```text
① `agent.New` 内部登记 Facts 时 a.agents == nil，Gate().Registry() 也是 nil
   （Gate 由 MountSurface 挂，晚于 New）⇒ **登记被静默跳过**
② 于是 device 的 `ParentOf(子)` 永远 ok=false
   ⇒ 父划通道给子被拒 ⇒ resident/rtchild 创建**全部**失败
⑥ 且 security 的 per-agent 档位读不到子的 allow/add/deny
```

修法：补字段 + 五个构造点全部传（root / resident / rtchild / worker / agenttype）。

#### 缺陷 2：视图**拷贝**了推注晚到的表

```go
agentIndex: d.agentIndex    // ← 视图派生时拷贝
```

推注（`SetAgentIndex`）由 agent 模块在 Init 后期完成，而 root 的视图在
`buildAgent` 里就派生了 ⇒ **拷贝拿到 nil**。

修法：判定时经 `v.owner.agentIndex` **现取**，不拷贝。

★ 判据也因此改过：它原来写 `view.agentIndex = reg`（视图字段），
字段删掉后必须改成 `view.owner.SetAgentIndex(reg)` —— 走**生产路径**。

#### 缺陷 3：订阅前的通知黑洞

```text
插件加载（cli 注册 inputch）→ publishChannelsChanged
                              → 只发给**已订阅**的实例（registeredIDs）
agent.Start（挂订阅）        ← 晚于插件加载 ⇒ 那次通知永远收不到
⇒ 本实例的算定输入表（v.inputs）停在空表
```

第 1 条修好后仍被拒，症状变精确：`identityOK=true` 但 `inScope=false`。

修法：`SubscribeDeviceFace` 建立订阅后**立刻**重算一次
（订阅 = "我现在需要最新"，补的是**订阅前的间隙**，不是消费方记性）。

#### 缺陷 4：子实例没有 DataDir ⇒ 子建不了下级

```text
子调 admin_child(create) → WorkDirOf(type,id) → host.DataDir() → 空
⇒ 「resident: 内核未分配工作目录（装配错误）」
```

`EnsureInstanceManager` 以 **agent 自己**为 host，而子构造时没传 `DataDir`。

修法：五处构造点继承父的数据根（数据根是**内核的**一份，子只是使用者）。

#### 判据（`internal/agent/agent/test/facts_construction_contract_test.go`）

| 判据 | 断言 |
| --- | --- |
| `TestFactsRecordedAtConstruction` | 构造期就登记（`ParentOf` 可查）+ 七档全部落表 |
| `TestNoRecordWithoutAgentsInConfig` | 不传表时不登记（nil 语义，对照用） |

**变异证据**：`New` 里不接 `cfg.Agents` ⇒ `ParentOf = ("",false)` ⇒ 红。

**e2e 实测**（真内核 + mock LLM，12 条判据）：

```text
ALL PASS —— 本轮五条判定在真实内核上均生效
```

### 重建记录（2026-11-29）

`git checkout -- internal/` 误操作把 2026-11-27 18:25 之后对**已跟踪文件**的
全部修改抹掉（未跟踪的新文件与判据幸存）。恢复过程不用记忆，用**编译产物**
反推：`/var/tmp/e2e/homed-e2e`（崩溃前二进制，带 DWARF）给出结构体字段的
**字节偏移**与函数签名，`/var/tmp/goc` 缓存的包对象给出每个包的方法集。

据此修正了记忆版的三处偏差：

| 项 | 记忆版 | 事实（DWARF） |
| --- | --- | --- |
| `DeviceView.stages` | 无此字段 | `*VirtualStageHost`（偏移 112） |
| `DeviceView.Real()` | 无此方法 | 返回 `*agentIO.IOManager` |
| `Device` 字段序 | `bus`/`subs` 位置含糊 | `io→plugins→tools→stages→exe→bus→subs→subsMu→…` |

同时补回 e2e 抓到的两处真实缺陷（不是重建遗漏，是原本就没接线）：

- `worker` 的 `Construct/Admin` 用 `Of(hostRoot(host))` 取载体，而根主 agent
  的载体从未创建 ⇒ 建 worker 恒报"宿主不是实例管理器"。改用 `ensure`。
- `pluginhost` 把 `FacKernelIO` 列在 `Requires` 里，而它自己就是 IOManager 的
  产出者 ⇒ 自依赖，装配期报"循环依赖"。已改为 `Provides`。

验收：四项绿（build / vet / gofmt / test -race）+ 干净 worktree 复验 +
真内核三套 e2e（`e2e-structure` 13 条 / `e2e-round7` 12 条 / `e2e-extreme` 20 子并发）全 PASS。

### 7.7 待裁定（不许自己定）

1. ~~**`allowed_outputs` 是否搬进 device**~~ —— **已裁定（用户 2026-12-03）：
   事实搬进 device，判定留 security 一处**（commit `29a32bf4`）。
   `AgentFacts.AllowedOutputs` 是唯一事实；`security.CheckOutput` 是唯一判定。
   `DeviceView.OutputAllowed` / `Channels` / `GetDevice` 全部问闸门；
   `IOView` 用 `SetAllowedFunc` 注入闸门闭包，不再持有授权副本。
2. ~~**`FacToolExec` 与 `FacDevice` 是否合并去名**~~ —— **已裁定（用户）：删 `FacToolExec`**
   （commit `cd2bb587`）。执行链只留 `DeviceFace.Execute` 一条路。
   历史描述（保留）：device 同时 Provides 两个；`DeviceFace.Execute` 已存在 ⇒ `FacToolExec` 可能可去名，
   但判据与独立工具在用。
3. ~~**内置插件 panic 是否纳入**~~ —— **已裁定（用户 2026-12-04）：
   不适用**。内置插件零崩溃是上线标准；兜底（`recover()`）已从 6 处插件
   回调路径删除，panic 直接穿到进程边界。详见 §7.3。

---

## 八、判据总表（**历史快照**，截至 a3b23088）

> ⚠️ **本节是历史文档，不是现状。**
>
> 本仓在 `a3b23088` 删除了**全部** 518 条进程内判据（零 `_test.go`），
> 唯一验证手段改为 `scripts/kernel-stress/` 的 mock LLM 黑箱 e2e。
> 下面写的判据名**几乎都已不存在**，保留它们只为记录"曾经守过什么"。
>
> 现状判定请用：`go build/vet/gofmt` + `scripts/kernel-stress/e2e-*.py` + 真内核日志。
> 当前测试纪律见 §十 第 3 条。

### 结构约束：由**编译期图制品**守，不用测试守（2026-12-04 裁定）

模块依赖图的**唯一权威**是 `Module.Requires()/Provides()`：

```
cmd/homed-depgraph  编译期 kernelboot.Build ⇒ BFS 分层 ⇒ depgraph.bin
                    图内含每模块 Layer（层号编译期定死）+ 双重 hash：
                      ① 图内自校验        防文件损坏
                      ② 内嵌 hash 绑定二进制  防"改了 Requires 但图没重生成" ⇒ 拒绝启动
cmd/homed           运行期 PlanFromGraph 读回，不重算
```

`Build` 自己验**环**与**设施缺失**（`UnresolvableError{Missing, Cycle}`，
实测造环得 `循环依赖或等待环上的模块: [a b]`）。所以以下原先写在
`architecture/test/` 的判据**已删**（用户裁定：用 `go list` 手写第二张图既
重复又更弱 —— `.Imports` 只取直接 import，实测漏包）：

- `invariants_test.go`（8）：`TestKernelloopKnowsNoAgent` / `TestSecurityDoesNotImportAgent` /
  `TestAgentHasNoImplementationImports` / `TestKnownUnfinishedImportsAreListed` /
  `TestHooksHasExactlyFourSlots` / `TestRuntimeHooksSlotSet` /
  `TestSurfaceHasFiveAccessors` / `TestBlockIDsAgree`
- `device_base_independence_test.go`（3）、`agentloop_independence_test.go`（3）、
  `agent_base_independence_test.go`（2）、`agent_types_registered_test.go`（3）

同理删除**反射钉接口长相**的判据（加个字段/方法就要改判据，纯属过度约束）：
`agent_capability_test.go`（4）、`device_tool_surface_test.go`（3）、
`interrupt_marks_test.go` 的 `TestSharedPackagesDoNotInterpretInterruptMarks`、
`virtual_host_surface_contract_test.go`（4）、`facade_boundary_test.go`（1）。

CI 里那道 `go list -deps` 扫 8 对"禁止反向依赖"的 shell 门也删了。

**诚实记录**：其中 4 对约束在编译期抓不到（反向不成环 —— 实测）：

```
agent/agent → kernelboot     plugin → kernelboot
sdk → kernelboot             kstate → cmd
```

`kernelboot` 是装配器（不是模块），模块图管不到它。用户裁定：**不设门**，
靠代码评审遵守。`kernelmod` / `pluginhost` / `update` 合法 import kernelboot
（它们实现 `Module` / 用 `Scheduler`），所以"禁止任何人 import kernelboot"
本身也是错的规则。

### 行为层

| 判据 | 文件 | 断言 |
| --- | --- | --- |
| `TestStageRunsOnlyAllowedPlugins` | `agent/kit/test/` | 三档语义 + 摘除后彻底消失 |
| `TestUnregisteredPluginToolsLeaveNoTrace` | `agent/agent/test/` | 插件摘除后工具从**对外清单**消失，且不误删别家 |
| `TestSerialOverridesParallelSafeInToolDefinitions` | `agent/agent/test/` | `Serial` 优先于 `ParallelSafe`（对外投影上） |
| `TestInvisiblePluginToolIsDeniedAtExecution` | `agent/agent/test/` | 禁插件实例点名调工具 ⇒ `Denied`（执行面门禁） |
| `TestStagePluginsAtReportsOwners` | 同上 | 归属去重、不含空 plugin |
| `TestPluginsChangedGroupsByAgentID` | `device/` | N 受波及 ⇒ N 条 |
| `TestPluginsChangedRespectsExplicitTarget` | 同上 | 指名 ⇒ 1 条 |
| `TestChannelOwnershipRoundTrips` | `device/` | 三字段回读一致；未分配不落盘 |
| `TestRestoreChannelsOnlyTouchesRegistered` | 同上 | 不凭空造通道 |
| `TestLoadChannelsFailsLoudlyOnCorruption` | 同上 | 坏表报错不静默 |
| `TestNoSaveBeforeRestore` | 同上 | **恢复前不落盘** |
| `TestGrantRoundTripsAllSixSlices` | `plugin/` | 六档全字段（含 `AddTools`） |
| `TestClearGrantIsPersisted` | 同上 | 撤销也落盘 |
| `TestRestoreGrantsFailsLoudlyOnCorruption` | 同上 | 坏表报错 |
| `TestAddToolsReachesBothConsumers` | `security/test/` | `add_tools` 同时被 security 与 plghost 看到，**两表结果一致** |
| `TestDenyRemovesFromAllowedSet` | 同上 | deny 撤掉 allow（两个消费方都消失） |
| `TestGrantArgNeverDropsATier` | 同上 | 授权七档往返不丢档 |
| `TestGrantArgRejectsMidWildcard` | 同上 | 中间 `*` 被拒（规则一眼可判） |
| `TestOwnedSkillHiddenWhenSourcePluginInvisible` | `skillmgr/test/` | 禁 cli ⇒ 它的 skill 不在 `skill_list`，且**确实问了内核** |
| `TestOwnedSkillVisibleWhenSourcePluginVisible` | 同上 | 对照组：可见来源不裁 |
| `TestSkillIndexSplitsBySourcePlugin` | 同上 | 索引按来源分段并报 `SourcePlugins` |
| `TestSectionHiddenWhenSourcePluginInvisible` | `mainagent/` | 渲染面剔除不可见来源的段 |
| `TestSectionWithoutSourcesAlwaysRendered` | 同上 | 无来源段不受裁 |
| `TestSectionHiddenWhenAnySourceInvisible` | 同上 | 混合来源：任一不可见即剔除 |
| `TestSectionDroppedWhenGateMissing` | 同上 | 视图不回答可见性 ⇒ 保守剔除 |
| `TestToggleRequiresWritableView` | `plugin/test/` | 只读视图（子实例）四项启停**全拒** |
| `TestToggleRejectsInvisiblePlugin` | 同上 | 可写视图也不能动**不可见**插件 |
| `TestToggleDoesNotLeakExistence` | 同上 | 读查询不泄露不可见插件存在性 |
| `TestInstanceLevelDeriverReturnsVirtualView` | 同上 | 实例级入口给的是**虚拟视图** |
| `TestAssignChannelRejectsForeignTarget` | `device/` | 不能划给陌生实例 |
| `TestAssignChannelAllowsOwnChild` | 同上 | 父划给子**必须允许** |
| `TestOrphanChannelRejectsForeignOwner` | 同上 | 不能残别人持有的通道 |
| `TestAssignChannelDrainsStash` | 同上 | 悬空期积压事件必须交出 |
| `TestAssignChannelWithCapabilityRejectsWrongCap` | 同上 | 能力校验没丢 |
| `TestListenAddrPrecedence` | `plugins/webui/` | 覆盖值 > 插件设置 > 默认 |
| `TestListenOverrideIsPerInstance` | 同上 | override 是实例字段（不互相污染） |
| `TestKernelConfigReachesFactoryConfig` | `plugin/` | 内核启动参数到达工厂 + 覆盖顺序 |
| `TestReadConfigToleratesNullSkillJSON` | 同上 | `skill.json`==`null` 不 panic |
| `TestFactsRecordedAtConstruction` | `agent/test/` | 构造期登记 Facts（七档全落表） |
| `TestKernelToolDefsComeFromDeviceFace` | `agent/test/` | 内核族工具经**虚拟面**取（非全局静态表） |
| `TestKernelToolDefsSplitByInstanceSide` | `device/` | 上行工具只在子侧、admin 只在父侧、SideAny 两侧都有 |
| `TestSlotToolsOwnedAndScopedByDevice` | `device/` | 槽工具写入口在 device（owner/标记/面能取回） |
| `TestSlotToolsNotFilteredByOwner` | `device/` | 槽工具**不**按 owner 裁（owner 是 agent id 非插件名） |
| `TestEveryTypeDeclaresContextStrategy` | `agent/test/` | 四类型都声明 ContextBudget + OverflowHandler，且走同一条 Initialize |
| `TestNoRecordWithoutAgentsInConfig` | 同上 | 不传记录表时不登记（对照） |

**全部做过变异验证**（改坏实现 ⇒ 红 ⇒ 改回 ⇒ 绿）。本仓被“永远绿的假判据”骗过多次。

### 执行面与渲染面必须同一把尺（2026-12-04）

| 面 | 判定点 | 失效后果（实测） |
| --- | --- | --- |
| 插件工具 | `dispatch` 第②步 → `h.PluginVisible(owner)` | `deny_plugins:["cli"]` 的实例"看不见、调得了" |
| **设备工具** | `dispatch` 第③步 → **调用方传入的 `IOView`**（`Execute(view)`） | 渲染面裁掉 `devicedetect`，模型点名调照样在全局表命中并执行（`{"devices":[]}`） |
| 内核族工具 side | 基座**转交前** `toolBatch` 的 `toolSideDenied` | 子能调 `admin_child` 建孙 |

★ 第③步的视图**必须由调用方给**（`DeviceView.Execute` 传自己的 `v.io`），
不能在执行链里自派生：自派生时 `VirtualIO(agentID, !isChild, nil)` 少了
`SetAllowedFunc` 接线，视图退回"空副本 = 完整授权"，**未授权与未限制同形**，
门禁静默失效（本轮第一版改造就踩了这个，e2e 第 5 条红）。

### 本轮新增判据的变异证据（详细）

| 改坏什么 | 哪条判据变红 |
| --- | --- |
| `factsPolicy` 去掉 `AddTools` | `TestAddToolsReachesBothConsumers`（`add_tools` 的工具被拒） |
| `GrantOf` 忽略 `AgentFacts` | 同上 + `TestDenyRemovesFromAllowedSet`（两消费方分岔） |
| 订阅处丢弃 `from_plugin` | 三条 skillmgr 判据全红 |
| `skill_list` 不问内核、自己判 | `TestOwnedSkillHidden…`（“没有询问内核”） |
| 索引不分段（全塞一段） | `TestSkillIndexSplitsBySourcePlugin` |
| `mergePluginSections` 不再裁剪 | 三条渲染判据全红 |
| `gateWrite` 去掉 `writable` 检查 | `TestToggleRequiresWritableView` |
| `PluginMgrFor` 退回裸 `Registry` | `TestInstanceLevelDeriverReturnsVirtualView` |
| 去掉 `ParentOf` 判断 | `TestAssignChannelAllowsOwnChild`（父划给子被拒） |
| 门禁只看通道不看目标 | `TestAssignChannelRejectsForeignTarget` |
| 忽略 webui 监听 override | `TestListenAddrPrecedence` |
| override 退回包级全局 | `TestListenOverrideIsPerInstance` |
| `readConfig` 忘记合并内核配置 | `TestKernelConfigReachesFactoryConfig` |
| 去掉 `meta != nil` 检查 | `TestReadConfigToleratesNullSkillJSON`（真 panic） |
| `New` 里不接 `cfg.Agents` | `TestFactsRecordedAtConstruction`（`ParentOf=("",false)`） |
| 内核族工具退回静态表 | `TestKernelToolDefsComeFromDeviceFace` |
| 上行工具改 `SideAny` | `TestKernelToolDefsSplitByInstanceSide` |
| 槽工具不写 `Slot` 标记 | `TestSlotToolsOwnedAndScopedByDevice` |
| 槽工具误按 owner 裁 | `TestSlotToolsNotFilteredByOwner`（graph_recall 会消失） |
| rt 退回零注册 | `TestEveryTypeDeclaresContextStrategy/rt` |
| worker 退回零声明 | `TestEveryTypeDeclaresContextStrategy/worker` |

★ 最后一条曾写成**假判据**：判据只调纯判定函数，删掉生产路径的调用它仍是绿的。
已改为生产与判据**共用** `mergePluginSections` 这一入口 —— 这才能钉住“接线”。

---

## 九、端到端（真内核 + mock LLM）

```bash
# 1) 编译
go build -o /var/tmp/e2e/homed ./cmd/homed

# 2) 独立 netns（不碰生产 :8080/:9876/:9890）
unshare -n bash -c "ip link set lo up;
  python3 scripts/kernel-stress/mockllm.py 9099 &
  sleep 2; /var/tmp/e2e/homed -data <DATA> -webui 127.0.0.1:18099"
```

mock LLM 配置写进 `<DATA>/config.db`：

```text
core.llm.provider=mock
core.llm.sources.mock.base_url=http://127.0.0.1:9099/v1
core.llm.sources.mock.{model,api_key}=mock  adapter=openai  adapter_path=adapters/openai.lua
core.llm.sources.mock.priority=100
core.defaults.llm_endpoints=http://127.0.0.1:9099/v1/models
core.defaults.rollback.max_retries=100000   auto_rollback=false
# 删掉 core.llm.sources.deepseek*（netns 内不可达 ⇒ degraded ⇒ rollback 循环）
```

认证 key（cli 回落用 webui 的，DB 里是加密的）——

```bash
# 解密：security.NewConfigCodec(<DATA>/security.key hex→32B, nil).Open(enc)
```

跑回归（**四套，各用独立数据目录**）：

```bash
export KCLI_KEY=$(sqlite3 <DATA>/config.db \
  "select value from config_webui where key='api_key';")
# ⚠️ api_key 是加密的，需 ConfigCodec 解开；或从插件侧 Settings().Get 取明文

python3 scripts/kernel-stress/e2e-structure.py <DATA>/cli.sock
python3 scripts/kernel-stress/e2e-round7.py   <DATA>/cli.sock "$KCLI_KEY" <DATA>/boot.log
python3 scripts/kernel-stress/e2e-extreme.py  <DATA>/cli.sock "$KCLI_KEY" <DATA>/boot.log
python3 scripts/kernel-stress/e2e-io.py       <DATA>/cli.sock "$KCLI_KEY" <DATA>/boot.log
python3 scripts/kernel-stress/e2e-mechanism.py <DATA>/cli.sock "$KCLI_KEY" <DATA>/boot.log <DATA>
```

★ **每套必须独立数据目录**：`e2e-structure` 会把 `cli` 通道划给子，后续套的输入
全被那个子抢走 ⇒ 假红（实测过）。

**e2e-structure 5 条**：

| 输入 | 验的是 |
| --- | --- |
| `!admin` | 基座登记的工具经**分层路由**执行（不落 device） |
| `!chlist` | `input_channels` 走 `DeviceFace` 的算定视图 |
| `!plugtool` | 插件工具经 device 执行链 |
| `!mkchild <id>` | 跨实例视图：子建成并开工（`is_child:true`） |
| `!listchild` | 通道归属生效（输入转到子侧） |

**e2e-io 13 条**（§五·补 的判据）：出站通道建表 / 入站通道建表 /
插件归属已填 / `output_send__cli` 真发出 / 插件工具面仍通 / `plugin_list` 走实例视图。

**e2e-mechanism 8 条**（机制边界，2026-12-04）——每条都钉"机制真的接线生效"，
不是"代码里有个 if"：

| # | 输⼊ | 验的是 | 变异证据 |
| --- | --- | --- | --- |
| 1 | `!disable remotedevice` | 声明摘除 ⇒ device 摘掉 `devicectl` 投影（`removed (declaration gone)`）+ `channel-release` 通知真的发了 | 去掉 `detachPlugin` 里的 publish ⇒ 通道永远留存 |
| 2 | `!enable remotedevice` | 摘了能回来（表由声明重建） | — |
| 3 | `!subchild` | 子建孙被拒，且理由是「另一侧的内核工具」（不是「工具不存在」） | 去掉 `toolSideDenied` ⇒ 孙被建出来 |
| 4 | `!narrowout` | `allowed_outputs` 收窄到 `webui` ⇒ 子的 `output_send__cli` 被拒（**渲染面裁掉该工具**） | — |
| 5 | `!devprobe` | 未授权子点名调 `devicedetect`（属 `devicectl`）在**执行面**被拒 | 执行链退回全局 `IOManager`（旧实现）⇒ 子执行成功（实测 `{"devices":[]}`） |
| 6 | `!slotchild` | `SideChild` 槽工具父侧看不见（按 side 裁） | — |
| 7 | 插件变更 | 通知是**定向**的（每次只通知受波及实例，不是全量广播） | — |
| 8 | 任意 | 通道归属落盘 `<DATA>/channels/registry.json` 含 owner | — |

★ 第 1 条的判据**读摘除日志**而不是再问一次表：同一 cli 会话里第二次
`!outch` 会被 mock 的"已有工具结果"分支吃掉（它只在首轮生成工具调用），
于是又读到摘除前那条结果 —— 这是实测踩过的假红形态。

### 已知坑

- 数据目录**跨重启持久化** ⇒ 固定子 id 会被判重跳过（看起来像"子没开工"）。用唯一 id。
- `input_chs` 会把通道 Owner **改成子** ⇒ 后续 cli 输入由子处理（正确行为，非缺陷）。
- mock 的"本轮有没有工具结果"判据要用「最后一条 user 之后有没有 tool」，
  不能用 `has_tool_msg`（扫全部历史）。
- 探活必须 **HEAD**（`internal/network/monitor.go`）；mock 不实现 `do_HEAD` ⇒ 501 ⇒ degraded ⇒ rollback。

---

## 十、纪律（违反过的事故见 MEMORY.md）

1. **架构探查只用 codegraph**（`codegraph_explore` / `node` / `callers` / `impact`）。
   grep 只用于**验证判据**（出现次数）、看编译器输出。
2. **提交前三绿 + 一个 e2e**：`go build ./...` = 0、`go vet ./...` = 0、
   `gofmt -l internal/` 干净，外加**真内核 + mock LLM 的 e2e 全 PASS**
   （`scripts/kernel-stress/`，每套独立数据目录）。再在干净 worktree 复验才能 push。
3. **本仓零进程内判据**（2026-12-04 用户裁定，**唯一的测试纪律**）：
   - 仓里**不许出现任何** `_test.go`（CI 有「判据门」硬拦）。
   - **白盒不行**：反射数方法/字段、`go list` 扫依赖图 —— 后者是编译期
     制品（`depgraph.bin` + 双重 hash）的职责，手写第二张图既重复又更弱。
   - **灰盒也不行**：测试自己造装配再断言返回值。它给出的是"装配由测试
     完成"的虚假安全感 —— 本仓四个真缺陷（`subscribeDeviceFace` 自死锁、
     `SetOnChange` 恢复期不通知、子实例没 `DataDir`、`computeSlotTools`
     未按 side 裁）**全部由 e2e 抓到，灰盒判据全绿**。
   - **唯一验证手段**：`scripts/kernel-stress/` 的 mock LLM 黑箱 e2e
     （真内核、真装配、从外部观察行为）。
   - **为什么**：任何内部重构都不许牵扯测试修改。判据一旦钉住实现形状，
     重构就变成"改代码 + 改测试"，而 CI 红只说明测试过时、不说明代码坏。
4. **变异验证**（只对 e2e 用）：新加一条 e2e 断言时，先改坏实现确认它变红，
   再改回确认变绿。**不能变红的断言等于不存在。**
5. **`plan.md` / `plan-new.md` / `todo.md` / `rplan.md` 永不提交**（`.gitignore` 已排除）。
6. **凡有 `Mount*` 的方法，装配点必须有一行对应调用** —— 本仓踩过四次
   （`StartOutputDispatch`、`MountToolRegistry`、`FacToolReg` 漏声明、`MountDeviceFace`）。
   漏掉的表现都是"编译过、判据绿、运行期静默少一块"。
   **推论（2026-11-30）**：`Mount*` 越多、越容易漏；所以"父子之间传全量句柄"
   这类 `Mount*` 一律删掉 —— 不留可选入口，就不会漏接。
7. **文档 ≠ 事实**。`docs/zh/*.md` 是设计意图，判定现状只能用 codegraph 与实测命令。

---

## 十一、文件清单（本轮产物）

新增：

```text
internal/agent/api/toolexec.go                        执行契约（叶子）
internal/agent/agent/deviceface.go                    基座持有面 + 装配/订阅/读面
internal/kernelmod/device/virtualstage.go             虚拟 stagehost
internal/kernelmod/device/notify.go                    变更通知（分组）
internal/kernelmod/device/persist.go                   通道归属落盘
internal/kernelmod/device/notify_internal_test.go
internal/kernelmod/device/persist_internal_test.go
internal/plugin/persist_grant.go                       授权落盘
internal/plugin/persist_grant_internal_test.go
internal/agent/kit/test/stage_filter_contract_test.go
internal/architecture/test/device_base_independence_test.go
internal/architecture/test/device_tool_surface_test.go
scripts/kernel-stress/e2e-structure.py                 结构 e2e
```

2026-11-28 新增（§7.1 / §7.2）：

```text
internal/authz/algebra.go                             授权三档的**唯一**表运算实现（叶子）
internal/agent/registry/grantarg.go                   arg 七档的唯一解析/回写点
internal/sdk/caller.go                               插件侧读"本次调用的发起实例"（旁路键）
internal/agent/mainagent/promptsection_visibility_test.go
internal/plugins/skillmgr/test/skill_ownership_contract_test.go
internal/security/test/grant_wiring_contract_test.go
```

2026-11-28 修改的关键处（不是新文件，但改变了事实）：

```text
internal/plugin/grant.go            tableOf/visibleIn 改为调 authz（删掉第二份实现）
internal/plugin/registry.go         GrantOf = AgentFacts ∪ 运行期叠加层；+
                                   PluginVisibleAt / SetAgentIndex
internal/security/principal.go      PrincipalPolicy 加 AddTools（+IsZero）；
                                   per-agent 判定改读 authz.Visible
internal/security/principals_facts.go factsPolicy 带上 AddTools
internal/agent/agent/agent.go       AgentConfig 加 Add/插件三档；Facts 七档全写
internal/agent/agent/toolfilter.go  渲染过滤改读 authz.Visible（含 add）
internal/agent/kit/toolreg.go       ExecuteToolCtx 增 callerAgent 参数（旁路下传）
internal/agent/mainagent/promptsections.go mergePluginSections 按实例裁段
internal/kernelmod/device/toolexec_single.go dispatch 把 h.AgentID() 传给插件工具
internal/plugins/skillmgr/plugin.go  SkillEntry.plugin；按来源分段；询问内核
```

迁入（模块合并）：

```text
internal/kernelmod/agenttype/*        → internal/kernelmod/agent/agenttype/*
internal/kernelmod/agentreg/mod.go    → internal/kernelmod/agent/agentreg/mod.go（不再注册模块）
```

`scripts/kernel-stress/mockllm.py` 新增 5 个标记：
`!admin` / `!mkchild` / `!listchild` / `!chlist` / `!plugtool`。
