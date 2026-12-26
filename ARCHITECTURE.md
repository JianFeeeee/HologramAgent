# HologramAgent 当前架构（固化版）

> **本文只写实测事实。** 每条断言都给了取数命令，重跑即可复核。
> 与 `docs/zh/*.md` 冲突时以本文为准 —— 那批文档混着"设计意图"与"当时实测"，
> 外观完全相同（`docs/zh/README.md` 自己承认了这个坑）。
>
> 建立于 2026-11-27。取代 `plan.md`（9 轮自我订正，其中 6 条结论被实测推翻）与
> 与其并列的 `plan-new.md`（施工记录，使命已完成）。

---

## 〇、环境

```text
仓库   /home/program/HologramAgent
模块   github.com/JianFeeeee/HologramAgent
分支   main

export GOPATH=/var/tmp/gop GOCACHE=/var/tmp/goc ONNXRUNTIME_DIR=/opt/onnxruntime
```

`ONNXRUNTIME_DIR` 必需（ONNX 解析器与多模态模型加载要用）。

---

## 一、装配：19 个模块 / 9 层

```text
第 0 层（2，可并行）  bootstrap-args · kernel-bus
第 1 层（1）          config
第 2 层（4，可并行）  logging · security · skill · update
第 3 层（1）          config-snapshot
第 4 层（6，可并行）  lua · migration · multimodal · onnx-parser · supervisor · tracker
第 5 层（1）          llm
第 6 层（1）          plugin-host        ← plghost 的创建者（插件表/授权/工具表/阶段管道/提示词段 + SDK + proc）
第 7 层（1）          device             ← 内化层（本文第三节）；IOManager 的主人
第 8 层（1）          agent              ← 基座 + 类型构造 + 记录表
```

**取数**：

```bash
go run ./cmd/homed-depgraph -print
# → 19 个模块，9 层（2026-12-27 实测；sudo 模块加入）
```

**与真内核一致**（启动日志实测）：

```text
[homed] kernel assembly complete: 9 layers / 19 modules (peak concurrency 4, previously 17 serial steps)
```


### 一·补二、工具表与阶段管道合入 plghost（2026-12-03 用户裁定）

`tool-reg` 与 `stage-host` **两个模块已删除**。理由是归属而不是省事：

> 「plghost 是面向插件服务端，负责 sdk、proc 等脏活累活，为双方提供干净的面；
> 它对 device 提供的是**虚拟插件管理器对象**，device 内部的 IOManager 是面向这个
> 虚拟对象工作的。」

所以**插件注册进来的一切事实**（插件表 / 授权表 / 工具表 / 阶段管道 / 提示词段表）都由 plghost
内建并持有，对外只暴露**虚拟插件管理器对象**（`VirtualPlugins(agentID)`，含插件、
工具、阶段三维可见性）。device 持有该对象 + IOManager，面向它裁表，对外只暴露
**虚拟 device 对象**（`DeviceView`，每实例一份）—— 基座只持这一个字段，
于是每个实例都觉得自己独占一个 device。

**IOManager 归 device**（设计 §"device 接管 IOManager"）：device 创建它、provide
`kernel-io`/`FacIO`，Init 时注入 plghost 供 SDK 的 `regOutput`/`regInput` 晚绑定
（插件在 `KernelComplete` 之后才加载，晚绑定成立，故 device↔pluginhost 无环）。

### 各模块的设施

| 模块 | Name() | Provides（`Provides()` 声明） | 备注 |
| --- | --- | --- | --- |
| `kernelmod/bootstrapargs` | `bootstrap-args` | `FacBootArg` | 启动参数挂载点 |
| `kernelmod/kernelbus` | `kernel-bus` | `FacEventBusRaw` | 只做裸总线（§7.5 拆分后的另一半） |
| `kernelmod/config` | `config` | `FacCfgReg` / `FacDataDir` | 配置中心（SQLite + 加密 codec）；**不 Provide FacConfig** |
| `kernelmod/configsnapshot` | `config-snapshot` | `FacCfg` / `FacConfig` | 配置快照（`*types.Config`） |
| `kernelmod/logging` | `logging` | `FacLogDir` | 日志目录 |
| `kernelmod/security` | `security` | `FacSecurity` / **`FacEventBus`** / `FacEventDispatch` | 闸门 + 劫持裸总线后注册**代理面** |
| `kernelmod/skill` | `skill` | `FacSkills` | skill 真实事实（kernel/plugin/global 三类）+ 全部文件写入（create/install/export/删除/落盘/状态持久化）；插件经 SDK 直注册，卸载点由 plghost 调 RemoveOwner |
| `kernelmod/sudo` | `sudo` | `FacSudo` | sudo_require 触发项注册、每 agent sudo 栈、授权请求幂等/超时/批量验证/票据/审计；插件经 SDK 注册触发项与授权请求途径工具 |
| `kernelmod/update` | `update` | `FacUpdate` / `FacUpdateCapabilities` | 内核/插件升级 |
| `kernelmod/lua` | `lua` | `FacLua` | Lua VM |
| `kernelmod/migration` | `migration` | `FacMigrationPreflight` | 启动期数据迁移 |
| `kernelmod/multimodal` | `multimodal` | `FacMultimodal` / `FacEmbedder`（Init 另 Provide `FacMultimodalStatus`） | 稠密空间 + 稀疏词向量 |
| `kernelmod/onnx` | `onnx-parser` | `FacONNX` | 依存句法分析器 |
| `kernelmod/supervisor` | `supervisor` | `FacSupervisor` | 进程守护 |
| `kernelmod/tracker` | `tracker` | `FacTracker` | 变更追踪 + 写前归档 |
| `kernelmod/llm` | `llm` | `FacLLM`（Init 另 Provide `FacLLMClient` / `FacLLMDefault` / `FacBaseAPIKey`） | 重试/回退/活动源 |
| `kernelmod/pluginhost` | `plugin-host` | `FacPlugins` / `FacPluginRegistry` / **`FacToolReg`** / **`FacStageHost`** / **`FacPromptSections`**（Init 另 Provide `FacPluginCatalog` / `FacPluginScheduler` / `FacPluginHostReady`） | **plghost 在此创建**；插件表/授权/工具表/阶段管道/提示词段由它内建并 provide |
| `kernelmod/device` | `device` | `FacDevice` / **`FacKernelIO`** / **`FacIO`** | 全文重点；**IOManager 的主人** |
| `kernelmod/agent` | `agent` | `FacAgent` / `FacAgentTypeHost`（Init 另 Provide `FacAgentRegistry` / `FacAgentIndex`） | 三合一（见 §一·补） |

> `kernelmod/all` **不是模块**，它只 import 各模块触发 `init()` 注册。

### 一·补、三个模块的合并（2026-11-27）

用户裁定：「agent / agent-type / agent-registry 应该合入一个 agent 模块即 agent 基座模块」。

```text
历史：18 模块 8 层  →  16 模块 7 层（2026-11-27）
此后又有拆出/新增（bootstrap-args / logging / config-snapshot 等），当前为 17 模块 9 层
（以上表与 `homed-depgraph -print` 的取数为准）。
```

| 原模块 | 现在 | 做法 |
| --- | --- | --- |
| `agent-type` | `kernelmod/agent/agenttype/`（子包） | 文件整体迁入；`Init` 里的两件事（造组装器 + 订阅类型事件）搬进 `agent.Init` |
| `agent-registry` | 并入 `agent.Init` | 记录表在本模块创建，**推注**给 security |

**为什么记录表能搬进最高层（agent 模块）**（这是唯一的硬障碍）：

```text
security（当前第 2 层）判工具策略；输出/工具授权已归 device（2026-12-07，当前第 7 层）
```

若记录表随模块搬到最高层，security 装配时它还不在 ⇒ 全部 fail-open（比改前更差）。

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

**守护现状**：**无自动守护，靠 review** —— 这三条是包级 import 边，
不属于模块图（`Requires/Provides` 管不到包层），CI 也没有对应静态门。
push 前手动跑上面三条取数命令；CI 判据门只保证"没有 `_test.go`"，不保证这三条边。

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

验收口径（手动）：`grep -c 'MountToolRegistry\|StageHost()'` 在子实例
构造里为 0；禁用插件后 `PublicToolDefs()` 里不含它的工具（无自动守护，靠 review
+ e2e-io 的插件工具面断言）。

### 3.2 它对外只暴露一个面

`kernelapi.DeviceFace`（28 个方法，实测 `go doc ./internal/kernelapi DeviceFace`）：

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
ToolVisible(name) bool                                 // 工具级授权（渲染过滤用）
ToolDefOf(name) *agentIO.ToolDef                       // O(1)
ToolOwnerOf(name) string                               // 归属（不在表里 ⇒ ""）
PluginToolParallelSafe(name) (safe, found bool)
KernelToolDefs() []KernelToolDef                       // 内核族工具（算定，按 side）
IsOutputGateTool(name) bool                            // 输出门工具判定（唯一实现）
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
type VirtualDeviceDeriver interface { VirtualDevice(agentID string, isChild bool) DeviceFace }
type VirtualPluginDeriver interface { VirtualPlugins(agentID string, writable bool) PluginHost }
type PluginVisibleGate    interface { Visible(name string) bool }
type ToolVisibleGate      interface { ToolVisible(name string) bool }
type OutputGrantWriter    interface { DeclareOutputs(agentID string, channels []string, isChild bool); ReleaseOutputs(agentID string) }
type ToolGrantWriter      interface { DeclareToolGrant(agentID, typeName string, ...六档 []string, typeDeny []string) }
```

编译期钉住（改接口即红）：

```go
var _ kernelapi.DeviceFace           = (*DeviceView)(nil)   // device/virtual.go
var _ kernelapi.VirtualDeviceDeriver  = (*Device)(nil)       // device/virtual.go
```

### 3.3 "确定性" = 实例化时算定三张表

```text
DeviceView{
    pluginTools / pluginToolIndex   ← 按 ToolPlugin 归属 ∩ 实例插件表 ∩ 工具授权表，算一次
    channels    / channelIndex      ← 按 device 的输出授权表（outputGrantTable），算一次
    inputs                          ← 按 Owner，算一次
    kernelTools / slotTools         ← 按 side 懒算定一次（首次取用时）
}
```

`PluginTools` / `ToolDefOf` / `KernelToolDefs` / `SlotTools` 读算定切片（O(1)）。
`Channels` / `InputChannels` 每次按当前 `IOView` + 授权表重算；`OutputAllowed` /
`PluginVisible` / `ToolVisible` 是实时判定（查 `outputGrantTable` / `toolGrantTable` /
虚拟 plghost 的 `Grant`），不是快照字段 —— 底层变化经 `EventDevicesChanged` 触发
基座重挂视图、重新算定上述三张表。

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

★ 五个点各自派生**自己那份**面（`VirtualDevice(childID, isChild)`；授权由 device 自己的表回答），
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

**守护现状**：分组通知逻辑**无自动守护，靠 review**；可观测验证走 e2e
（e2e-mechanism 第 7 条"通知定向"：插件变化只通知受波及实例，非全量广播）。

---

## 五、持久化：四张表四个所有者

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

**守护现状**：**无自动守护，靠 review**。闸门的正确性由注释 + 代码路径可读性
承担；e2e 未覆盖"启动期写盘时序"（见 §九 的明确无覆盖清单）。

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
| `InputChannel.Plugin` 字段（IOManager 记插件归属） | IOManager 不再记录；字段保留在数据结构上，`DeviceView.InputChannels()` 返回时由 device 从虚拟管理器填 |
| `IOManager.RegisterInputChannelFrom(plugin, ...)` | **删**；`RegisterInputChannel(name, def)` 不带插件概念 |
| `DeviceFace.Plugins() PluginHost` | **删** → `PluginVisible(name) bool`（agent 包零处碰管理器本体） |

### 为什么"直接操作对象"而不是常态拉取

device 持有虚拟插件管理器对象 —— 平时要通道表就**直接读那个对象**。
只有对象内容变了（插件注册/卸载/授权变更）才由通知触发重建投影。
在装配期额外同步一次是错的：那时对象还没有任何声明，同步是空转。

### 守护：e2e-io（真内核）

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
| 记录体积 | 工具结果 / 原始参数**脱敏后全量**记录（部分诊断摘要预览仍使用 `TruncateStr`） |

### 为什么

- 脱敏此前在 agent 包（自己拼 `Store.Replace` + 自己打"拦截了一笔"），于是
  「哪些内容不能落盘」有**两个实现者**，漂移不会被安全审计看到。
- 截断本是**防泄密**手段，而防泄密由 `ScrubLog` 负责 —— 两件事混在一起的后果是
  日志降级成"只能看前 100 字符"，**不能作为排查证据**（e2e 断言被迫只匹配
  前缀片段，非常脆弱）。体积由日志轮转控制。

---

## 六、类型侧与插件侧

### 五个内置类型（用户空间，不 Register 进依赖图）

```text
internal/agent/mainagent    主 agent（可替换，core.agent.main_type）
internal/agent/resident     驻留子
internal/agent/rtchild      rt 子
internal/agent/worker       工作式子
internal/agent/safemode     安全模式（safemode）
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
③ AgentRecord（ID/Type/ParentID/Arg/WorkDir/Lifecycle/Created）  agent.New 登记实例身份
   ★ AgentFacts 已删（2026-12-07）：六档授权表归 device，LongtimeProfile 归 AgentScope
④ 两个消费方读同一份：
     device   toolGrantTable（六档，DeclareToolGrant 写入）→ PluginVisible / ToolVisible
     security PrincipalPolicy 带 AddTools                  → authz.Visible 判定
```

表运算**只有一份实现**：`internal/authz`（叶子包）。
`plugin.Grant.ToolTable` / `security` 的 per-agent 判定 / 基座渲染过滤
全部调它 —— "两处各算一次必然漂移"在结构上不可能。

**取数**：

```bash
rg -n "AddTools" internal/ --glob '!*_test.go'   # 解析/写入/判定三处都在
rg -n "authz.Visible|authz.Table" internal/       # 三方共用一份实现
```

**生产调用方现状**（2026-12-08 复核）：

```text
plghost  Grant.ToolTable(all)        → 表运算（调 authz.Table）
virtualHost.ToolVisible(name)        → v.grantOf().ToolVisible(name)
DeviceView.ToolVisible(name)         → toolGrantTable.toolVisible（虚拟面）
基座渲染 toolAllowedForRender        → DeviceFace.ToolVisible(name)
security per-agent 判定              → authz.Visible（同一个函数）
```

⇒ `Grant.ToolVisible` 已有生产调用方（虚拟 plghost），`DeviceFace.ToolVisible`
被基座渲染过滤调用；判定与表运算仍共用 `internal/authz` 一份实现。

**守护现状**：授权三档的**双消费方一致性**（`add_tools` 同时被 security 与
plghost 看到、两表结果一致）**无自动守护，靠 review**；e2e 明确无覆盖
（见 §九 无覆盖清单的"授权双消费方一致性"）。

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

**守护现状**：skill 按来源裁剪的三条路径（订阅处保留 `from_plugin` /
`skill_list` 问内核 / 索引按来源分段 / 渲染面剔除不可见段）**无自动守护，靠 review**；
e2e-round7 部分覆盖（授权三档 / skill 归属 / 插件门禁会触发到，但不是逐条断言）。

### 7.2 补三：skill 内核模块化（2026-12-26，取代上面的 skillmgr 全权模型）

**现状归属**（skill 从「skillmgr 插件全权管理」降级为「内核模块持有事实与文件写入，插件经 SDK 使用」）：

```text
kernelmod/skill（19 个模块之一，第 2 层）   FacSkills
   ├─ 真实事实：kernel（内嵌 6 条恒激活）/ plugin（owner=插件名）/ global（<data>/skills 可用池）
   └─ 文件写入：create/install/export/unload 删除/内置落盘/status 持久化（skillmgr 不再写盘）

internal/sdk（公开 SDK 契约在 third_party/hologramagentsdk/sdk/skills.go）
   PluginSDK.Skills() SkillAPI
     · Register/RegisterPath/Unregister：owner 自动绑定插件名，直注册内核（不再经 skill_detected 转交）
     · List/Get/Reload/Unload/SetEnabled/Create/Install/Export：按 callerAgent 走虚拟视图

device（虚拟机制第五个面：SkillViewFor(agentID) → kernelapi.SkillHost）
   · kernel 恒可见；plugin 看来源插件在 device 统一授权表里是否可见 + deny_skills；
   · global 按 grantarg 三档（allowed_skills/add_skills/deny_skills）选择（未声明=不裁剪）；
   · 写动作 spec：根/主 agent 可写（!isChild），目标须在本实例可见范围内；
   · 提示词技能索引由基座 PromptSections() 从本实例视图合成（kernel.skills，Order 100），
     不再由 skillmgr 分段声明 SourcePlugins。

plghost 生命周期：loadOne 成功后扫描 <pluginDir>/skill/* 直接 RegisterPluginSkill；
detachPlugin / StopPlugin / DisablePlugin / StopAll 统一 RemoveOwner（与工具/阶段/通道同一清理点）。
内置插件（agentcli/seq）实现 `plugin.SkillDeclProvider`（`BuiltinSkills()`），由内核在
`loadOne` / `LoadSkipping` 成功后**主动拉取**并注册；SDK `Skills().Register(...)` 保留给
运行时动态注册/撤销。

**外部 SDK 接线（2026-12-26）**：
- 公开 SDK：`sdk/skills.go` + `sdk/caller.go`（`CallerAgent(args)`）；`PluginSDK.Skills()` / `SetSkillsAPI()`。
- proc 桥：12 个 `skill.*` method（能力组 `CapSkills="skills"`）；注册面 owner=插件名；
  调用面的 callerAgent 须来自当前活动工具调用（`proc.Plugin.activeCallers` 校验，防伪造 main）。
- hmapdev `proc_main.go.tmpl`：`base.SetSkillsAPI(procSkills{})`；
- Lua：`sdk.lua` 新增 `sdk.skills.*` / `sdk.caller_agent(args)`（三份副本一致），
  `lua_plugin.go` 的 `registerSkills` 绑定内核 SkillAPI，并重放加载期暂存声明。

skillmgr 插件：只剩 9 个 skill_* 工具（薄壳）+ sections.go（skill_info 章节只读格式化）；
所有 handler 调 sdk.Skills()。旧 skill_handout / builtin_skill.go / builtin 落盘 / pack 已迁出或删除。
```

**取数**：

```bash
go run ./cmd/homed-depgraph -print | grep -E "skill|sudo"     # 第 2 层含 skill/sudo（19 模块 / 9 层）
rg -n "FacSkills" internal/ third_party/hologramagentsdk/sdk/facilities.go
```

**接续修复的虚拟化一致性**：`DeviceView.PluginVisible` 与阶段过滤现统一走 device 授权表
（`pluginAllowed`），不再读 plghost 的 `GrantOf` 快照（此前两表不一致导致执行面插件门禁失效；
本轮 e2e-round7 [5] 修复复核通过）；`DeclareToolGrant/DeclareOutputs/DeclareSkillGrant`
写表后补发 `EventDevicesChanged{agent_id}`，修复面算定晚于授权写入的失效窗口。

### 7.2 补四：sudo 授权模块（2026-12-27）

**归属**：

```text
kernelmod/sudo（第 19 个模块，第 2 层）  FacSudo → internal/sudo.Runtime
  ├─ 触发项注册：RegisterRequire(plugin,item,def)；完整键 <plugin>.<item>；Timeout 缺省用 core.sudo.timeout=10s
  ├─ 配置：core.sudo.mode=full/observe/auth（默认 full）、core.sudo.enabled_items（逗号+尾部*，默认空不启用）
  ├─ 每 agent state：模式覆盖、sudo 栈（Frame）、请求表（pending/approved/denied/canceled）、changed 通知
  └─ 状态/审计：sections.sudo（mode/stack_len/stack/pending_requests/observe_hits）+ 审计环（log.Printf [sudo]）

公开 SDK（third_party/hologramagentsdk/sdk/sudo.go）
  PluginSDK.RegisterSudoRequire(item, def)          # 插件注册触发项
  PluginSDK.RegisterSudoProvider(name, def, handler) # 生成 sudo_request_<name> 普通工具，ToolDef.SudoProvider=name
  PluginSDK.Sudo()：Require(args,item,reason) / Requests(args) / Resolve(reqID, decision)
  旁路键：SudoGrantArgKey（full/重跑放行）、SudoRequestArgKey（本批待验证请求）
  proc 桥：sudo.registerRequire / sudo.resolve（CapCore）；模板 + mocksdk 已对齐

基座（agent/sudo.go / agent/toolbatch.go）
  RunToolBatch：
    full   注入通配 grant 旁路，插件 Require 直接放行
    observe 命中已启用项 → RecordObserve → 带 grant 重跑原调用（不压栈）
    auth   命中已启用项 → PushFrame（记录原 ToolCall/args/reason/超时）→ 返回 sudo_require 文本+可用 provider
            未启用项/未注册项处理：未启用直接带 grant 重跑；未注册明确报错
  栈活跃：工具表只保留 SudoProvider 工具（PublicToolDefs + mainagent 早返回；provider 空栈时隐藏）
          普通工具被拒；provider 工具 EnsureRequests（幂等复用同 provider/frame 请求）
          多 provider 并发请求：首个 Resolve(approved) 置帧 approved、取消同帧其他 pending；迟到结果忽略
          多帧按 FrameID 配对（不保证模型调用顺序）；provider handler 用 Requests(args) 取整批请求，可一次验证 n 条
          WaitFrames 超时（默认 10s）→ 取消在途请求、返回超时错误、帧保留重新选择
          approved 帧 PopFrame → 带 grant 旁路自动重跑原工具调用 → 结果回填 provider 工具结果
          嵌套重跑再触发 require → 继续压栈；LLM 源错误（base complete/stream + mainagent/resident）ClearStack
  工具面追踪：mountSudoFromKernel 在 MountSurface；tools_ready 也重挂设备面（无通道插件加载后工具才进面）
  生命周期：Stop ReleaseAgent；插件 detachPlugin 调 CancelProvider + UnregisterPluginRequires
  同批并行：工具按声明并行执行；并发返回的 require 直接由 Runtime 互斥压栈（不保证模型顺序，按 FrameID 配对）
           首次执行阶段结束后才进入 provider 配对阶段；BeginSudoBatch 允许原批次后续普通工具执行
           provider 全批并发发请求；后续 LLM 轮工具表切为授权途径工具
```

**取数**：

```bash
go run ./cmd/homed-depgraph -print | grep -E "sudo|plugin-host|device"  # sudo 第 2 层；19 模块 / 9 层
rg -n "RegisterSudoRequire|RegisterSudoProvider|SudoAPI" internal/sdk third_party/hologramagentsdk/sdk/sudo.go
rg -n "RunToolBatch|runSudoStackBatch|handleSudoRequireResult" internal/agent/agent/
```

**测试现状**：真内核自定义 mock 验证 full/observe/auth、未启用项、多帧批量、多 provider 并发首过幂等、
10s 超时重选、LLM 错误清栈、自动重跑；正式 e2e 全量回归按 scripts/kernel-stress 套件另行跑。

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

`virtualHost` 实现完整 `sdk.PluginManager`（17 个方法）；编译期钉住的是
`var _ kernelapi.PluginHost = (*virtualHost)(nil)`（`internal/plugin/virtual.go:62`）。

**取数**：

```bash
rg -n "PluginMgrFor" internal/              # 接口 + 实现 + 注入点
rg -n "pluginMgrFor\(args\)" internal/plugins/pluginmgr/  # 4 处写操作走实例级
rg -n "gateWrite" internal/plugin/virtual.go # 门禁的唯一实现
```

**守护现状**：启停门禁（只读视图拒绝写 / 不可见插件拒绝 / 读查询不泄露存在性）
**无自动守护，靠 review**。★ 曾经的坑：早期版本只断言 `err == nil`，而裸 plghost
在空注册表上也返回 error（"未在运行"）⇒ 那种断言永远不会红；该断言已随全仓删除，
若将来重加，必须断言**错误文案**含"可见范围"，而不是 `err != nil`。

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

**守护现状**：通道划分门禁（不能划给陌生实例 / 父划给子必须允许 / 悬空期
积压事件必须交出）**无自动守护，靠 review**。★ 历史教训：第一版门禁只检查
"通道在不在表里"、不检查目标 —— 那是一个真实的门禁退化，当时的断言当场抓到；
进程内判据删除后这个形态不会再被机器发现。e2e-structure 的 `!listchild` 触及
通道归属，但不是逐条断言。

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

**验证**：注册一个 panic 的 stage handler ⇒ 进程崩（实测栈穿到 `runEntries`）。
无自动守护（全仓零 `_test.go`）—— 这条靠代码审查保证"不 catch"。

### 7.4 崩溃路径：无守护（proc 外部插件）

proc 外部插件崩溃有完整链（摘注册面 + 健康计数 + 退避重启），但**无自动守护，
且 e2e 也造不出**：

1. `proc.Plugin` 不导出 `Call`；`tool.invoke` 是内核→插件方向，外部触发不了。
2. e2e 环境 12 个插件全是内置 ⇒ 造不出真实进程崩溃。

★ 内置插件按裁定"零崩溃是上线标准"，不设兜底（见 §7.3），所以这条只管 proc 外部插件。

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
| **device**（第 7 层） | `FacKernelIO` / `FacIO` | **IOManager 归 device**（设计 §"device 接管 IOManager"：devices=出站设备表、channelReg=入站通道表，两者都在 IOManager 上）。device 创建它并提供设施名，Init 时注入 plghost 供 SDK 晚绑定。 |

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
go run ./cmd/homed-depgraph -print     # → 19 个模块 9 层（第 0 层含 kernel-bus）
ls internal/kernelmod/ | grep -E "iobus|kernelio"   # 应为空
grep -n "func (r \*Registry) IOManager" internal/plugin/registry.go
```

**真内核实测**（不是只编译过）：

```text
[homed] kernel bus ready: raw EventBus (security will hijack it)
[device] ready: tool+ch manager (tools=0, secured=true)
[pluginhost] tools_ready published (12 plugins)
[homed] kernel assembly complete: 9 layers / 19 modules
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
② 为了让这两行编译，内核模块（当时第 3 层的 stagehost）必须 import internal/plugins/* 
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

**守护现状**：监听地址覆盖顺序（覆盖值 > 插件设置 > 内置默认）、override 是
实例字段（不互相污染）、内核配置到达工厂、`skill.json == null` 不 panic ——
**全部无自动守护，靠 review**。上面"真内核实测"那两行日志是唯一可观测证据
（起内核看 `[webui] HTTP server listening on ...` / `[cli] unix socket listening on ...`）。
★ 历史教训：`skill.json == null` 曾让内核真 panic（`json.Unmarshal` 对 null 不报错
但 map 仍是 nil，写 cfg 时炸）—— 改配置合并逻辑时要记得先判 `meta != nil`。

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
```

#### 守护现状

**无自动守护，靠 review**。要守的五条不变量（子侧有 askparent/reportparent、
父侧没有、父有 admin_child 子没有、SideAny 两侧都有、同实例两次派生相同）由
`KernelToolDefs()` 的按 side 裁表逻辑保证；e2e-mechanism 第 3 条（子不能建孙）
从侧面触及 side 门禁。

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

#### 守护现状

**无自动守护，靠 review**。两条不变量：注册后 owner 归属正确、`Slot` 标记在、
面能取回且不混内核族工具；`SlotTools` 按 owner 可见性裁。
★ 历史坑：`plugins == nil`（未装配插件视图）时 `pluginAllowed` 恒 true，
"不裁"与"裁"行为相同 —— 改这段逻辑时要确认走的是真实 `plugin.Registry` + grant。
★ 接口新增方法（如 `SlotTools()`）必须同步所有 `DeviceFace` 实现，否则探针/桩 nil 解引用。

### 7.7 补七：删掉基座工具表字段（plan-new §三 第②步收尾，2026-11-28）

#### 目标（plan-new 原文）

> 「基座字段类型里不再有 `*kit.ToolRegistry`」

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

#### 守护现状

**无自动守护，靠 review**。上面三条 `grep`/`awk` 取数是唯一检查手段
（push 前手动跑，都应为空/0）。`ToolRegistryOf()` 包级兜底从 `FacToolReg` 现取。

★ 供参考的历史坑：`kstate` 是进程级单例，`Provide` 对同名设施**拒绝覆盖**
（第二次提供打警告并保留第一次的）—— 若将来写任何隔离测试，必须每次挂全新
`kstate.State`，否则同包多条互相污染（表现为"某个工具莫名消失"）。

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

#### 守护现状

**无自动守护，靠 review**。四条不变量：四个类型都声明 `ContextBudget` 与
`OverflowHandler`、`ContextBudget` 返回正数、**都走同一条 `Initialize` 装配路径**
（不为 main 开特例）。
★ 自查要点：`TokenBudget` 要喂完整 —— 整窗型读 `MaxContext`，策略裁剪型（main）
读 `ContextTokens`；只填前者会让 main 返回 0，看起来像"没给预算"。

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

★ 这段也因此改过：它原来写 `view.agentIndex = reg`（视图字段），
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

#### 守护现状

**无自动守护，靠 review**：构造期登记 Facts（`ParentOf` 可查）+ 七档全部落表；
不传表时不登记（nil 语义）。

**e2e 实测**（真内核 + mock LLM）：

```text
ALL PASS —— 本轮五条判定在真实内核上均生效
```

### 重建记录（2026-11-29）

`git checkout -- internal/` 误操作把 2026-11-27 18:25 之后对**已跟踪文件**的
全部修改抹掉（未跟踪的新文件与测试文件幸存）。恢复过程不用记忆，用**编译产物**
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

验收（2026-11-29 当时，删测试前）：四项绿（build / vet / gofmt / test -race）+ 干净 worktree 复验 +
真内核三套 e2e（`e2e-structure` 13 条 / `e2e-round7` 12 条 / `e2e-extreme` 20 子并发）全 PASS。

### 7.7 已裁定（历史记录，三项均已关闭）

1. ~~**`allowed_outputs` 是否搬进 device**~~ —— **已裁定（用户 2026-12-03）：
   事实搬进 device，判定留 security 一处**（commit `29a32bf4`）。
   输出授权表（device 的 `outputGrantTable`）是唯一事实；判定也在 device 的虚拟面。
   ★ 2026-12-07 起 AgentFacts / security.CheckOutput 均已删除。
   `DeviceView.OutputAllowed` / `Channels` / `GetDevice` 全部问闸门；
   `IOView` 用 `SetAllowedFunc` 注入闸门闭包，不再持有授权副本。
2. ~~**`FacToolExec` 与 `FacDevice` 是否合并去名**~~ —— **已裁定（用户）：删 `FacToolExec`**
   （commit `cd2bb587`）。执行链只留 `DeviceFace.Execute` 一条路。
   历史描述（保留）：device 同时 Provides 两个；`DeviceFace.Execute` 已存在 ⇒ `FacToolExec` 可能可去名，
   但独立工具在用。
3. ~~**内置插件 panic 是否纳入**~~ —— **已裁定（用户 2026-12-04）：
   不适用**。内置插件零崩溃是上线标准；兜底（`recover()`）已从 6 处插件
   回调路径删除，panic 直接穿到进程边界。详见 §7.3。

---

## 八、自动守护（进程内判据已全部删除，2026-12-04）

本仓**零进程内判据**（`_test.go` = 0，CI「判据门」硬拦）。历史判据总表已移入
`docs/archive/ARCHITECTURE-八-判据总表-a3b23088.md`（仅存档，不作为现状依据）。

现在守约束的是三样东西，**各自边界如下**：

| 约束类型 | 由什么守 | 怎么验 |
| --- | --- | --- |
| 模块依赖方向 / 环 / 设施缺失 | `Module.Requires/Provides` + 编译期 `depgraph.bin`（双重 hash，改了 Requires 不重生成图 ⇒ 拒绝启动） | `go run ./cmd/homed-depgraph -print` |
| 格式 / 静态缺陷 | CI：gofmt 门、staticcheck、go vet | push 前 `gofmt -l` + `go vet ./...` |
| 运行期行为 | **唯一**：`scripts/kernel-stress/` 的 mock LLM 黑箱 e2e（5 套，脚本 `check()` 调用共 72 处） | 每套独立 DATA 目录，见 §九 |
| 内置插件清单完整性 | pluginhost 启动时对账，缺失 ⇒ **panic 拒绝启动**（见 §五·补三） | 变异验证：删一个空白 import ⇒ 进程 panic、不进 provider |
| 其余内部约定（命名 / 结构 / 注释里的约定） | **无自动守护，靠 review** | 人工 |

最后一条是诚实声明：进程内判据删除后，凡不属于上面四类的约束都没有机器守护。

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

**e2e-structure（5 类路径 / 12 个 `check()`）**：

| 输入 | 验的是 |
| --- | --- |
| `!admin` | 基座登记的工具经**分层路由**执行（不落 device） |
| `!chlist` | `input_channels` 走 `DeviceFace` 的算定视图 |
| `!plugtool` | 插件工具经 device 执行链 |
| `!mkchild <id>` | 跨实例视图：子建成并开工（`is_child:true`） |
| `!listchild` | 通道归属生效（输入转到子侧） |

**e2e-io 13 条**（§五·补 的守护）：出站通道建表 / 入站通道建表 /
插件归属已填 / `output_send__cli` 真发出 / 插件工具面仍通 / `plugin_list` 走实例视图。

**e2e-mechanism（8 类机制 / 20 个 `check()`，2026-12-04）**——每条都钉"机制真的接线生效"，
不是"代码里有个 if"：

| # | 输入 | 验的是 | 变异证据 |
| --- | --- | --- | --- |
| 1 | `!disable remotedevice` | 声明摘除 ⇒ device 摘掉 `devicectl` 投影（`removed (declaration gone)`）+ `channel-release` 通知真的发了 | 去掉 `detachPlugin` 里的 publish ⇒ 通道永远留存 |
| 2 | `!enable remotedevice` | 摘了能回来（表由声明重建） | — |
| 3 | `!subchild` | 子建孙被拒，且理由是「另一侧的内核工具」（不是「工具不存在」） | 去掉 `toolSideDenied` ⇒ 孙被建出来 |
| 4 | `!narrowout` | `allowed_outputs` 收窄到 `webui` ⇒ 子的 `output_send__cli` 被拒（**渲染面裁掉该工具**） | — |
| 5 | `!devprobe` | 未授权子点名调 `devicedetect`（属 `devicectl`）在**执行面**被拒 | 执行链退回全局 `IOManager`（旧实现）⇒ 子执行成功（实测 `{"devices":[]}`） |
| 6 | `!slotchild` | `SideChild` 槽工具父侧看不见（按 side 裁） | — |
| 7 | 插件变更 | 通知是**定向**的（每次只通知受波及实例，不是全量广播） | — |
| 8 | 任意 | 通道归属落盘 `<DATA>/channels/registry.json` 含 owner | — |

★ 第 1 条的断言**读摘除日志**而不是再问一次表：同一 cli 会话里第二次
`!outch` 会被 mock 的"已有工具结果"分支吃掉（它只在首轮生成工具调用），
于是又读到摘除前那条结果 —— 这是实测踩过的假红形态。

### e2e 覆盖面清单（纪律 3 的配套）

进程内判据全删后，e2e 是唯一验证手段。改代码前先看自己改的东西有没有被覆盖：

| 套 | 条数 | 覆盖 |
| --- | --- | --- |
| e2e-structure | 12（5 类路径） | 执行路径通不通（基座工具 / input_channels / 插件工具 / 建子 / 通道归属） |
| e2e-round7 | 17 | 授权三档 / skill 归属 / 插件门禁 / 通道划分（2026-12-26 复核通过） |
| e2e-extreme | 10 | 并发与队列（N 子并发上行 / 抢占 / 混批） |
| e2e-io | 13 | IO 声明链路（建表 / 归属 / 真发出） |
| e2e-mechanism | 20（8 类机制） | 插件禁启 / 子不能建孙 / 通道摘除与回滚 / 通知定向 / 落盘 |

**明确无覆盖**（承认比假装好）：

- 归档蒸馏（memory distill）
- 通道 stash 清理语义（`OrphanChannel` 后的积压事件生命周期）
- 启动期写盘时序（`restoreDone` 闸门"恢复前不落盘"）
- 授权双消费方一致性（`add_tools` 同时被 security 与 plghost 看到、两表结果一致）
- 包级 import 方向（security 不 import agent/agent 等三条硬边界）

上面五项只有代码审查。改到它们时，**手动跑 §二 的取数命令 + 读实现**。

### 已知坑

- 数据目录**跨重启持久化** ⇒ 固定子 id 会被判重跳过（看起来像"子没开工"）。用唯一 id。
- `input_chs` 会把通道 Owner **改成子** ⇒ 后续 cli 输入由子处理（正确行为，非缺陷）。
- mock 的"本轮有没有工具结果"判断要用「最后一条 user 之后有没有 tool」，
  不能用 `has_tool_msg`（扫全部历史）。
- 探活必须 **HEAD**（`internal/network/monitor.go`）；mock 不实现 `do_HEAD` ⇒ 501 ⇒ degraded ⇒ rollback。

---

## 十、纪律（违反过的事故见 MEMORY.md）

1. **架构探查只用 codegraph**（`codegraph_explore` / `node` / `callers` / `impact`）。
   grep 只用于**验证出现次数**、看编译器输出。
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
   - **为什么**：任何内部重构都不许牵扯测试修改。断言一旦钉住实现形状，
     重构就变成"改代码 + 改测试"，而 CI 红只说明测试过时、不说明代码坏。
4. **变异验证**（只对 e2e 用）：新加一条 e2e 断言时，先改坏实现确认它变红，
   再改回确认变绿。**不能变红的断言等于不存在。**（对编译期门同理：删掉被守的
   接线 ⇒ `homed-depgraph` 必须非零退出。）
5. **`plan.md` / `plan-new.md` / `todo.md` / `rplan.md` 永不提交**（`.gitignore` 已排除）。
6. **凡有 `Mount*` 的方法，装配点必须有一行对应调用** —— 历史教训
   （`StartOutputDispatch`、`MountDeviceFace` 曾漏接；`FacToolReg` 曾漏声明）。
   漏掉的表现都是"编译过、运行期静默少一块"。
   **推论（2026-11-30）**：`Mount*` 越多、越容易漏；所以"父子之间传全量句柄"
   这类 `Mount*` 一律删掉 —— 不留可选入口，就不会漏接。
   ★ **机制已删的部分**：`MountToolRegistry` / `StageHost()` / `ToolHost` 三条
   全量句柄传递已随 2026-11-30 改造删除（见 §三），本条纪律作为**原则**保留，
   举例中的现存项是 `MountSurface` / `MountDeviceFace` / `MountProviders`。
   ★ 现在多了一层编译期兜底：模块声明 `Provides` 而不 `ks.Provide` ⇒
   `homed-depgraph` 对账失败（§八），不再只靠"记得写那一行"。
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
internal/plugin/persist_grant.go                       授权落盘
scripts/kernel-stress/e2e-structure.py                 结构 e2e
```

2026-11-28 新增（§7.1 / §7.2）：

```text
internal/authz/algebra.go                             授权三档的**唯一**表运算实现（叶子）
internal/agent/registry/grantarg.go                   arg 七档的唯一解析/回写点
internal/sdk/caller.go                               插件侧读"本次调用的发起实例"（旁路键）
```

2026-11-28 修改的关键处（不是新文件，但改变了事实）：

```text
internal/plugin/grant.go            tableOf/visibleIn 改为调 authz（删掉第二份实现）
internal/plugin/registry.go         GrantOf = 本实例 grant 快照（virtualHost 实例化时取一次）；+
                                   PluginVisibleAt / PromptSections
internal/security/principal.go      PrincipalPolicy 加 AddTools（+IsZero）；
                                   per-agent 判定改读 authz.Visible
internal/security/principals_facts.go factsPolicy 带上 AddTools
internal/agent/agent/agent.go       AgentConfig 加 Add/插件三档；Facts 七档全写
internal/agent/agent/toolfilter.go  渲染过滤改读 authz.Visible（含 add）
internal/agent/kit/toolreg.go       ExecuteToolCtx 增 callerAgent 参数（旁路下传）
internal/agent/agent/promptsec_surface.go  Agent.PromptSections() 按实例裁段（所有类型共用）
internal/kernelmod/device/toolexec_single.go dispatch 把 h.AgentID() 传给插件工具
internal/plugins/skillmgr/plugin.go  （2026-11-28 曾：SkillEntry.plugin / 按来源分段 / 询问内核；2026-12-26 已迁出，见 §7.2 补三）
```

2026-12-26 新增（skill 内核模块化与外部 SDK 接线）：

```text
internal/kernelmod/skill/mod.go            内核第 18 个模块（FacSkills，第 2 层）
internal/kernelmod/sudo/mod.go             内核第 19 个模块（FacSudo，第 2 层）
internal/skill/*                           skill 事实表 + 全部文件写入（builtin/pack/registry/state）
internal/kernelmod/device/skillview.go     第五个虚拟面 SkillViewFor(agentID) / SkillHost
internal/kernelapi/skills.go               内核侧接口（DTO 为公开 SDK 别名）
internal/sdk/skills_impl.go                SDK 适配器（类型别名 + 注入）
internal/plugins/skillmgr/{plugin,tools}.go skillmgr 降级为 9 个薄工具；builtin/pack 迁出
internal/plugin/proc/{corehandler_skills.go,protocol.go,capability.go}  proc bridge skill.* + CapSkills + caller 校验
internal/plugin/lua_plugin.go              Lua 桥 sdk.skills.* + 加载期暂存重放
internal/lua/sdk/sdk.lua                   sdk.skills.* / sdk.caller_agent（与 SDK 副本一致）
third_party/hologramagentsdk/sdk/{skills.go,caller.go,plugin.go,facilities.go,lua/sdk.lua}
                                          公开 SDK 契约 + CallerAgent + FacilitySkills
third_party/hologramagentsdk/tools/hmapdev/templates/proc_main.go.tmpl  procSkills 实现
```

迁入（模块合并）：

```text
internal/kernelmod/agenttype/*        → internal/kernelmod/agent/agenttype/*
internal/kernelmod/agentreg/mod.go    → internal/kernelmod/agent/agentreg/mod.go（不再注册模块）
```

`scripts/kernel-stress/mockllm.py` 新增 5 个标记：
`!admin` / `!mkchild` / `!listchild` / `!chlist` / `!plugtool`。
