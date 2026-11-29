# 插件级授权子系统（per-agent 虚拟插件管理器）

> 本文件不进 git（`.gitignore` `/plan.md`）。
> 建立于 2026-11-27。所有现状结论来自 codegraph / 实测，不来自文档或注释。

---

## 〇、要解决的问题（一句话）

**内核现在只能按工具粒度授权，没有插件粒度授权。** 插件注册的一切内容（工具 / stage 回调 / 通道 / 提示词段 / skill / API）目前是**全局可见**的；想让某个 agent 实例"只能看到某些插件的全部内容"，现在做不到。

而"能否使用某插件"必须**优先于**"能否使用某工具"：插件不被允许，它注册的一切都不该在那个实例生效，哪怕工具名单独声明了允许。

---

## 一、现状基线（逐条查证）

### 1.1 授权表达：两组各有几档

| 承载点 | allow | deny | **add** |
|---|---|---|---|
| `model.AgentFacts`（`AllowedTools`/`DenyTools`） | ✅ | ✅ | ❌ |
| `agent.Agent`（`toolAllowSet`/`toolDenySet`） | ✅ | ✅ | ❌ |
| `security.Policy`（`ToolAllow`/`ToolDeny`） | ✅ | ✅ | ❌ |
| **插件维度（全部承载点）** | ❌ | ❌ | ❌ |

**结论**：工具侧只有 allow/deny，缺 `add`；插件侧三个全缺。

### 1.2 现有判定语义 vs 目标语义

现有（`security/policy.go:74` + `agent/toolfilter.go:42`，两处逐字一致）：

```
deny 命中          ⇒ 拒绝
allow 非空且未命中  ⇒ 拒绝（allow 是**封闭白名单**）
两者都空           ⇒ 允许
```

**这是判定链，不是表运算。** 与目标的差异在一个具体场景：

```
allow = {A}, add = {B}
  现有：allow 非空 ⇒ 只认 A ⇒ B 被拒（add 无处安放）
  目标：(全量 ∩ {A}) ∪ {B} = {A,B} ⇒ 都允许
```

⇒ **现有的 `allow` 语义（封闭白名单）接不住 `add`**，必须改成表运算。

### 1.3 插件归属：各注册面能不能回答"这属于哪个插件"

| 注册面 | 归属 | 位置 |
|---|---|---|
| 内核族工具 | ✅ `Owner` | `registry/tools.go:87` `ToolOwner(name)` |
| 插件工具 | ✅ `plugins map[string]string` | `kit/toolreg.go:55`，`ToolPlugin(name) :197` |
| 提示词段 | ✅ `Owner` | `kernelapi/model/model.go` `PromptSection.Owner` |
| **skill** | ❌ | `skillmgr/plugin.go:51` `SkillEntry{sk,path,enabled}` |
| **stage 回调** | ❌ | `regStage sdk.StageRegistrar` = `func(stage, handler)` |
| **output/input channel** | 待查（wiring 时确认） | `pluginChannels map[string]*pluginChannelSet`（按插件记，✅ 可用） |

**两处 owner 查询口不统一**（这是真缺口）：

```
内核族工具  → registry.ToolOwner(name)        （只查 registry 表）
插件工具    → ToolRegistry.ToolPlugin(name)   （只查插件表）
resident/primitives.go:196 ResolveToolPlugin → registry.ToolOwner  ← 只走前者
```

⇒ 插件级判定必须先把两个来源合并成一个查询口。

### 1.4 插件与 skill 的联动：断在哪

```
① 插件安装
   pluginmgr/skill_handout.go：扫 <plugin.dir>/<name>/skill/
   发 skill_detected，载荷 = {path, from_plugin}      ← ★ from_plugin 已经有了
② skillmgr 订阅
   skillmgr/plugin.go:99  path, _ := evt.Payload["path"]
                          ↑ from_plugin 被**丢弃**
③ SkillEntry 不存归属
   {sk, path, enabled}                                 ← ★ 无 owner
④ 索引段是**一整段**
   skillSectionName = "skillmgr.skills", Order=100      ← 不是按插件分段
⑤ 重启会丢
   pluginmgr/reHandOutAllPluginSkills 靠"重新扫一遍"补救
   （注释自述：实测发现 skill 静默丢失）
```

**结论**：所谓"联动"只在安装那一刻单向移交；**归属信息在交接处就丢了**。插件级禁用对 skill 生效需要补 ②③④ 三处。

### 1.5 现有 per-agent 授权的唯一先例（形态参照）

`security/outputs.go`：

```
DeclareOutputs(agentID, []string)          写
CheckOutput(agentID, channel) Decision     读
空集合 = 完整授权（fail-open 存量契约）
```

这就是目标子系统该有的形态——按 agentID 存、按 agentID 查、空=全允许。

### 1.6 建子时插件管理器是 nil（真实缺陷）

```
resident/resident.go:281   child.MountSurface(..., nil, "", ...)
rtchild/rtchild.go:652     carrier.MountSurface(..., nil, "", ...)
worker/instance.go:61      a.MountSurface(..., nil, "", ...)
kernelmod/agenttype/construct.go:83  a.MountSurface(..., nil, "", ...)
                                                        ↑ pluginReg 位置全是 nil
```

⇒ 子 agent 的 `PluginHost()` 恒为 nil。改成"每实例一个虚拟管理器"后此缺陷自然消失。

### 1.7 安全模块现有四层链（B 方案只搬一层）

```
checkToolWithProfile (security/runtime.go:296)
  ① r.policy.CheckTool          ← 部署级全局底线      **留**
  ② profilePolicyByName         ← 插件自述档位        **留**
  ③ r.scopes.Active()           ← 插件作用域声明      **留**
  ④ per-agent facts             ← 父为子的授予        **搬进 plghost**
```

### 1.8 plghost 的真实位置

```
kernelapi.PluginHost          接口（List/IsBuiltinPlugin/AutoRestartEnabled/
                              Reload/ReloadOne/ListLoadedPlugins/
                              LoadOneDir/LoadSkipping/SetLoadAllowlist）
internal/plugin.Registry      唯一实现（has sync.RWMutex + plugins/instances/...）
internal/kernelmod/pluginhost 内核模块：只提供 FacPluginCatalog（元数据缓存）
                              + FacPluginScheduler + FacPluginHostReady
                              ★ 不是授权载体
```

⇒ 「虚拟管理器」实现在 `internal/plugin` 包内（贴近真实状态），由 `kernelmod/pluginhost`
暴露取得口。**底层唯一事实 = 那一个 `Registry`**。

---

## 二、终态设计

### 2.1 唯一事实 + 每实例视图

```
                   ┌──────────────────────────────┐
                   │  真实 plghost（唯一物理事实）  │
                   │  = internal/plugin.Registry   │
                   │  一把 RWMutex（单写多读）      │
                   │  ├ 全量插件表                 │
                   │  └ 授权声明表 agentID → 三档    │
                   └──────────────┬───────────────┘
                                  │ VirtualPlugins(agentID)
                                  │ 返回**同接口**的虚拟管理器
                   ┌──────────────┴───────────────┐
                   │  虚拟插件管理器（每实例一个）    │
                   │  接口与 kernelapi.PluginHost   │
                   │  一致；所有查询先过授权过滤     │
                   └──────────────┬───────────────┘
                                  │
        ┌─────────────────────────┼────────────────────────┐
        ↓                         ↓                        ↓
   agent 基座               渲染面（工具/段/通道）      安全审查（④层）
   a.pluginReg = 自己的虚拟管理器
```

**为什么只需要一把读写锁**：只有被选为主 agent 的实例会调 `admin_child`
（`registry.Meta.MayOffload` 只给 mainagent）⇒ **写者唯一**，其余只读自己那张视图。

### 2.2 集合运算（表运算，不是判定链）

两组独立，次序固定：

```
表_插件 = (全量插件 ∩ allowed_plugins) ∪ add_plugins − deny_plugins
表_工具 = (全量工具 ∩ allowed_tools)   ∪ add_tools   − deny_tools
```

- 某组三档**全空** ⇒ 该组不裁剪（全量）
- `allowed_*` = 重设筛选基准（交）
- `add_*` = 往当前结果并
- `deny_*` = 从当前结果减 ⇒ **天然能撤销 allow 的，也能撤销 add 的**（同一操作，不区分来源）
- 对空集的运算定义：`全量 ∩ ∅ = ∅`，`∅ ∪ add = add`，`X − ∅ = X`

### 2.3 组合判定（插件优先）

```
工具 T 的 owner 是插件 P：
  ① P ∉ 表_插件(agent)  ⇒ 拒绝（不看工具档）
  ② T ∉ 表_工具(agent)  ⇒ 拒绝
  ③ 都 ∈               ⇒ 允许
```

### 2.4 插件级禁用 = 该插件注册的一切内容不生效

`P ∉ 表_插件` 时，这些全部失效：

| 内容 | 落点 |
|---|---|
| 内核族工具 / 插件工具 | 工具表渲染 + 执行闸 |
| stage 回调 | `RunStage` 前按 owner 过滤 |
| output / input channel | `List`/设备查找 |
| 提示词段 | `PromptSections()` 过滤（按 `PromptSection.Owner`） |
| **skill** | 索引段 + `skill_info/skill_load` |
| API / proxy | 待查 |

### 2.5 运行期可变（三档都能二次调用）

```
再调 allowed_*  ⇒ 重设基准（替换）
再调 add_*      ⇒ 结果 ∪
再调 deny_*     ⇒ 结果 −
```

「管理代表撤销授权」= 管理动作里传 `deny_*`（撤某项）或 `add_*`（补某项）。
**同一份声明必须落盘**（`AgentRecord.Arg` + `Facts`），否则软重启后授权回滚。

### 2.6 `admin_child` 参数分层

**顶层 3 参数面向基座，`meta` 面向子 agent 注册的 handle**（已是现状，不改）：

```
type / action / arg      ← 基座解释
meta                     ← 透传给类型的 Admin，内核不解释
```

`arg` 内新增授权键（**键名已确认**）：

```
allowed_plugins / add_plugins / deny_plugins
allowed_tools   / add_tools   / deny_tools
```

现有 `allowed_tools`/`deny_tools` 保留，新增 `add_tools`。
`allowed_outputs` 不动（那是输出通道维度，不属本次范围）。

---

---

## 二·五、基座统一「退回」接口（本轮新增范围，用户裁定 2026-11-27）

### 问题：退回能力散在各类型里，主 agent 完全没有

| 位置 | 能力 |
|---|---|
| `resident/resident.go` | `TakeResidual` / `ApplyResidual` / `FinishResident` / `applyResidualEvents` |
| `rtchild/rtchild.go` | 自己一套 |
| **`mainagent`** | **没有**（只有一句 timeout 日志） |
| `child.Registry.Dispose()` | 签名刻意不含残余策略（注释：处置走另一条路径） |
| `DestroyChild(id, residual)` | 基座只把 `residual` **透传给类型的 Admin**，自己不处置 |

**方向也不统一**：

```
转投：mainagent/offload.go  父→子推（RouteInputTo 原事件）
退回：resident              子→父退（ResidualStash 逐条归位）
```

这是**同一个动作的两个方向**，却一处私有在 mainagent、一处私有在 resident ⇒ 必然漂移。

### 一个接口解掉的四件事

1. **主 agent 也能退**（它现在没有这条路；被替换/停掉时队列任务无人接手）
2. **转投与退回同一原语**（消除 offload / residual 两套实现）
3. **`ResponseCh` 必须保留**（仓库实测过的坑：重建事件 ⇒ 同步调用方永久挂起）
4. **`Dispose()` 保持不含残余策略**（处置走统一路径，而不是塞进销毁流程）

### 形状

```go
// 基座统一退回口：取走本实例队列里**未处理**的事件，按目标处置。
func (a *Agent) ReturnPending(t ReturnTarget) (moved int, summary string, err error)

type ReturnTarget struct {
    Kind    ReturnKind  // Channel | Agent | Drop
    Channel string      // Channel 用；空 = 逐条按任务自身 OutputChannel 归位
    AgentID string      // Agent 用（转投）
}
```

**关键语义**：

- 取走 = 从队列**移除**（不是复制）
- `Channel` 空 ⇒ **逐条按自身 `OutputChannel` 归位**
  （`resident` 注释已写明理由：一个子可能同时收 qq 和 webui 的消息，
    混存会导致接回 qq 的人拿到本该给 webui 的活）
- 带 `ResponseCh` 的每条都要给终态（否则 cli/a2a 这类无超时同步调用方永久挂起）
- `Drop` 必须逐条留痕（不可追溯的丢弃不允许）
- 退回走**原事件**，不重建

### 与现有实现的替换关系

| 现有 | 去留 |
|---|---|
| `resident.TakeResidual` / `ApplyResidual` / `applyResidualEvents` | 删除，改走基座接口 |
| `resident.FinishResident`（停止调度+取+处置+销毁） | 保留"原子一步"语义，但处置部分改调基座接口 |
| `rtchild` 的对应实现 | 同上 |
| `offload.forwardInputToResident` | 改走基座接口（方向一致：父经 `ReturnTarget{Agent}` 推给子） |
| `DestroyChild(id, residual)` 的 `residual` 字符串 | 改为 `ReturnTarget`（不再是字符串，能表达"退到哪个通道/哪个 agent"） |

### 判据（黑盒）

- 队列里有 N 条未处理任务 ⇒ `ReturnPending` 返回 N，且**再次查询队列为空**
- 退向 agent：目标实例收到同样 N 条，且 `RequestID` 不变（原事件）
- 退向 channel（空通道）：逐条回到各自 `OutputChannel`
- `Drop`：每条都有记录（可通过 observability 面验证，不读日志文本）
- **主 agent 走同一条路径**（不因它是根而拒绝）

---

## 三、施工批次

> 纪律：先结构化，再修编译错误。每批结束 run `build`/`vet`/`gofmt`。
> 判据只许黑盒（公开接口行为 / `go list -deps` / `reflect`），不许读源码与日志。

### 批次 1：数据形态（不接线，先立类型）

- `kernelapi/model`：`AgentFacts` 加
  `AllowedPlugins` / `AddPlugins` / `DenyPlugins` / `AddTools`
- 新建 `internal/plugin/grant.go`：
  ```go
  type Grant struct {
      AllowPlugins, AddPlugins, DenyPlugins []string
      AllowTools,   AddTools,   DenyTools   []string
  }
  func (g Grant) PluginTable(all []string) []string   // 表运算
  func (g Grant) ToolTable(all []string) []string
  func (g Grant) PluginVisible(name string) bool
  func (g Grant) ToolVisible(name string) bool
  ```
- 纯函数，单测覆盖集合运算（含 allow∩add、allow−deny、add−deny、全空）

**判据**：表运算四场景的行为（黑盒，调公开函数看返回集合）。

### 批次 2：真实 plghost 持有授权表

- `plugin.Registry`（真实 plghost）加：
  ```go
  grants map[string]*Grant        // agentID → 授权（同一把 mu 保护）
  func (r *Registry) SetGrant(agentID string, g Grant) error   // 写（唯一写者=主 agent）
  func (r *Registry) GrantOf(agentID string) (Grant, bool)      // 读
  func (r *Registry) VirtualPlugins(agentID string) kernelapi.PluginHost  // 取得虚拟管理器
  ```
- 落盘：`SetGrant` 同时写 `AgentRecord.Arg` 与 `Facts`（软重启不丢）
- **`SetLoadAllowlist` 保留**（failback 受限启动，语义不同：它管"加载"不是"授权"）

**判据**：`SetGrant` 后 `GrantOf` 读回一致；落盘后重建能读回（黑盒，走公开接口）。

### 批次 3：虚拟插件管理器

- 新建 `internal/plugin/virtual.go`：
  ```go
  type virtualHost struct {
      real  *Registry
      agentID string
      grant Grant
  }
  func (v *virtualHost) List() []string                  // 过滤
  func (v *virtualHost) ListLoadedPlugins() []string      // 过滤
  func (v *virtualHost) IsBuiltinPlugin(name) bool        // 不在表内 ⇒ false
  func (v *virtualHost) AutoRestartEnabled(name) bool     // 同上
  func (v *virtualHost) Reload/ReloadOne/LoadOneDir/LoadSkipping
        → **写操作**：只有主 agent 的虚拟管理器透传给 real，其余返回明确拒绝
  func (v *virtualHost) SetLoadAllowlist(nil)             // 虚拟管理器不透传（防越权改全局）
  ```
- 编译期断言 `var _ kernelapi.PluginHost = (*virtualHost)(nil)`

**判据**：`virtualHost` 的方法集与 `kernelapi.PluginHost` 一致（`reflect` 比对方法名集合）；
被 deny 的插件不出现在 `List()`/`ListLoadedPlugins()` 里（黑盒行为）。

### 批次 4：建子接线（修 1.6 的真缺陷）

四处 `MountSurface(..., nil, "", ...)` 的 `nil` 换成
`parent.PluginHost().VirtualPluginsOf(childID)`（占位名，随批次 3 定稿）。

**判据**：子 agent 的 `PluginHost()` 非 nil；且它 `List()` 出的插件是父授权的子集。

### 批次 5：工具表渲染接入插件维度

- `agent/toolfilter.go`：`toolAllowedForRender` 前加插件维度判定
  ```
  ① owner := 统一查询口(tool)      // 合并 registry.ToolOwner + ToolRegistry.ToolPlugin
  ② owner 非空 && !pluginAllowed(owner) ⇒ 不渲染
  ③ 再过现有工具 deny/allow（改为表运算）
  ```
- 新增**统一 owner 查询口**（消除 1.3 的双来源）：
  `agent.ResolveToolOwner(name)` → 先查 registry，再查 ToolRegistry

**判据**：被 deny 插件的工具不出现在 `PublicToolDefs()`（黑盒）；`RunToolBatch` 执行它返回拒绝。

### 批次 6：安全审查接入（B 方案）

- `security` 的第 ④ 层（per-agent facts）改为从 plghost 取表
  ⇒ `DeclareChildPolicy(childID, allow, deny)` 改为走 `plghost.SetGrant`
- `security.Policy`（①部署级）、`profilePolicy`（②档位）、`scopes`（③插件自述）**不动**
- 插件维度判定**在 security 之前**（在 agent 渲染/执行入口），security 只判工具

**判据**：`CheckTool` 对 per-agent 的 allow/deny/add 三档语义正确（黑盒）。

### 批次 7：admin_child 参数

- `arg` 解析：新增 7 个键（3 插件 + 4 工具，含 `add_tools`）
- 传进 `Construct` 的 `AgentConfig`，落到 `AgentFacts`
- 管理动作（`action` 二次调用）用同一批键做增量
- `admin_child_help` 的正文（各类型 `HelpText`）补这 7 个键的说明

**判据**：`admin_child` 的声明里 7 个键都存在（黑盒，读 `ChildAdminToolDefs()` 的 Properties）。

### 批次 8：skill 联动补齐（修 1.4）

- `SkillEntry` 加 `plugin string`
- `skillmgr` 订阅处读 `from_plugin`（现在丢掉的那个字段）
- 索引段改为**按插件分段**：`skillmgr.skills.<plugin>`，`Owner: <plugin>`
  ⇒ 插件被禁 ⇒ 该段自然不渲染
- `skill_list/skill_info/skill_load` 执行时按调用方实例的插件表过滤

**判据**：禁掉某插件后，它的 skill 名不出现在 `skill_list` 结果里（黑盒）。

### 批次 9：收尾

- `go build`/`vet`/`gofmt`/`staticcheck`/`go test -race` 全绿
- clean worktree 复验
- 真内核端到端：主 agent 建子时声明 `deny_plugins:["skillmgr"]` ⇒ 子的工具表无私 skill 工具、
  提示词无 skill 索引段、`skill_list` 拒绝
- 提交（信息里写清"新子系统"与旧四层链的边界）

---

---

## 三·五、待用户详细说明的问题（先记录，勿自行改）

### 收尾顺序：收割记忆 / 销毁 / 通道处置三者耦合

位置：`internal/agent/resident/resident.go` `FinishResidentWithTarget`（约 504–534 行）

```go
// ④ 收割记忆（必须在 Destroy 之前 —— Destroy 会关掉 temp）。
if onDestroy != nil {
    if herr := onDestroy(rc); herr != nil { return n, msg, herr }
}
// ⑤ 销毁（内部会 Stop 子、关 temp、按 disp 处置通道）。
// ⚠️ 必须用 DestroyResidentWith：走 DestroyResident 会丢掉 disp，
//    通道被无条件释放 —— 而 stash 的暂存任务正挂在那条通道上。
return n, msg, m.DestroyResidentWithTarget(id, disp, handoverTarget)
```

**已知疑点（用户指出"这部分也有问题"）**：

1. **"收割记忆必须在 Destroy 之前，因为 Destroy 关 temp"** ——
   这把"记忆落盘时机"绑在了"temp 目录存活期"上。两个本应独立的资源
   被写成了一条顺序依赖：一旦 temp 的处置规则变化（现在已有
   `persistTemp` 两种语义），收割时机就得跟着变。归属疑点：
   temp 是**实例资源**，记忆收割是**类型语义**，前者不该决定后者。
2. **"走 DestroyResident 会丢掉 disp"** —— 说明 `disp`（通道去向）是
   **调用方的参数**而不是实例自身的属性，于是"销毁"和"通道处置"被拆成
   两个函数、靠调用方记得传对的那个。这正是"正确结果依赖调用方记性"
   的形态；且 stash 的暂存任务挂在通道上 ⇒ 通道处置必须在退任务**之前**
   决定，而现在的顺序是「先退任务（③）→ 再销毁并处置通道（⑤）」，
   两者对通道的依赖方向相反。
3. **③ 退任务 / ⑤ 处置通道 的次序与残余策略的匹配**未验证：
   `ResidualStash` 把任务 Stash 到通道，紧接着 ⑤ 若 `disp=ChannelOrphan`
   就让通道悬空、若 `ChannelHandover` 就 Assign 并把 stash 交出 ——
   三种 disp × 三种 policy 的行为矩阵没有一处集中定义。

**等用户详细说明后再动，不许按自己的推断改。**

---

---

## 三·六、虚拟 IO / 虚拟 device（用户裁定 2026-11-27，待实现）

### 与虚拟插件管理器同构

```
内核真实事实（唯一）
  ├ plghost   = plugin.Registry          → 虚拟插件管理器（已实现）
  └ device/通道 = agentIO.IOManager      → **虚拟 IO 视图**（待实现）
        ↓ 按 agentID 取
每个基座实例
  └ 一份"在它看来独立"的 IO 视图
```

### 现状：子实例共享父的登记表（与"每实例独立"相反）

```
resident/resident.go:197   childIO.SetChannelRegistry(reg)   ← 共享父的登记表
rtchild/rtchild.go:605     childIO.SetChannelRegistry(reg)
worker/instance.go:37      childIO.SetChannelRegistry(reg)
                         + childIO.SetParentIO(父)           ← 父回退，看得见父的全部设备
```

`SetChannelRegistry` 的注释原话：「注入一份**共享的**登记表（根 agent 与驻留子共用同一份）」。

**后果**：
1. 子看得见**所有**入站通道，不只它被划入的那几条
2. 子的 `ListChannels()` 并入父的全部设备（`SetParentIO` 回退）
3. 「Owner/归属」这套隔离机制形同虚设 —— 登记表全共享

### 要做的

1. **`agentIO` 提供按 agentID 的视图**（与 `VirtualPlugins` 同形）：
   ```go
   // 真实登记表 = 唯一事实；视图按 agentID 过滤
   func (m *IOManager) VirtualIO(agentID string, writable bool) *VirtualIO
   ```
   过滤维度：
   - 入站通道：`Owner == agentID`（它被划入的）+ 悬空但未分配的？⇒ 按现策略定
   - 出站设备：按该实例的 `AllowedOutputs`（**已有**，`IsOutputAllowed`）
2. **子不再共享登记表**：建子时给 `VirtualIO(childID)`，父只作为**上级设备来源**的回退保留必要部分（或取消回退）
3. **`ListChannels` / `lookupDevice` / `ExecuteToolCtx` 全部走视图**，不再有"自己的表 + 父回退"两套来源
4. 通道归属操作（`Assign`/`Register`/`Unregister`/`Orphan`/`Stash`）**只由基座执行**
   （`Host.AssignChannels` / `RegisterInbound` / `UnregisterInbound` 已加接口，实现已落地）

### 判据（黑盒）

- 子实例 `ListChannels()` 只列出它被划入的通道 + 它被授权的出站设备
- 未划入的通道在子侧 `output_list_channels` 里不出现
- 父的通道变化不影响子的视图（除非重划）

---

---

## 三·六·补：模块职责与依赖方向必须纠正（用户裁定 2026-11-27）

### 已纠正：plghost 的创建者

| 项 | 错 | 对 |
|---|---|---|
| plghost 创建者 | `stagehost`（顺手创建 + 注入 11 个依赖） | **`pluginhost`**（专管插件的模块） |
| `FacPluginRegistry` 提供者 | `stagehost` | **`pluginhost`** |
| `stagehost` 的职责 | 阶段管道 + plghost + CLI/webui 配置 | **只做阶段管道** |
| `pluginhost.Requires` | 缺 `FacLLM` / `FacToolReg`（接线要用） | 已补 |
| `stagehost.Requires` | 声明 `FacKernelIO`（只为了给 plghost 接线） | 已删（它不需要） |

接线收进 `pluginhost.wirePluginRegistry`（唯一接线口）。

### 待纠正：device 的依赖方向（推 → 拉）

现状：`device.Requires = [FacAgent, FacSecurity]`，`Init` 里 `host.MountDevice(rt)` **推**给 agent。
`FacDevice` 目前**零消费方**（只有 facilities.go 的别名定义）。

用户裁定：**agent 模块去拉，不由 device 推**。

```
错：  device → FacAgent        → host.MountDevice(rt)    （device 依赖 agent，倒挂）
对：  agent  → FacDevice       → a.DeviceManager() 按 a.id 拉
```

### 待纠正：device 接管 IOManager

用户裁定：**device = tool + ch 的抽象**。

```
IOManager.devices     = 出站设备表（tool 面）
IOManager.channelReg  = 入站通道表（ch 面）
```

⇒ `IOManager` **属于 device**，不是"第 0 层无依赖设施"。现状它由 `iobus` 创建并 `Provide(FacIO)`。

### 待纠正：虚拟设备管理器是一个整体

用户裁定：虚拟插件管理器与虚拟通道管理器**合成一个整体的虚拟设备管理器**。

```
内核真实事实（唯一）
  ├ plghost（插件表 + 授权表）
  └ IOManager（device 表 + 通道登记表）
        │ agent 按 agentID **拉**
        ▼
虚拟设备管理器（每实例一个，一个面）
  ├ 插件可见性（Grant 表运算）
  ├ 通道归属（Owner）+ 输出授权（AllowedOutputs）
  └ 设备可见性（同输出授权）
```

device 模块**对接 plghost 取得虚拟插件管理器**，再统一对外提供虚拟设备管理器。

**已实现的部分**（本轮，可复用）：
- `plugin.Grant` 表运算 + `virtualHost`（同接口，按 agentID 过滤）
- `io.IOView`（同思路，按 Owner + AllowedOutputs 过滤）
- 两者都遵守「real 是唯一事实 / 查询转 real 再过滤 / 事实层一行不改」

---

## 三·七、待拆：iobus 模块承担了互不相关的两个职责

位置：`internal/kernelmod/iobus/mod.go`

现状：一个模块同时创建并提供

```
kernelmod.FacKernelIO      → *agentIO.IOManager
kernelapi.FacEventBusRaw   → *events.Bus（裸总线，只给 security 劫持）
```

**放在一起的理由是"两者都不依赖任何模块"**（模块头注释原话：「真无依赖……
与 config 并列第 0 层」），**不是语义相关**。后果：

1. 读者以为 io 与总线有关（本轮我就据此错给 io 加了发布面）
2. 依赖图里一条边同时代表"提供 IO"和"提供总线"两件事

**消费方完全分开**（已核）：

| 设施 | 消费方 |
|---|---|
| `FacIO` | `kernelmod/agent`（装配基座）、基座 `IOView()` |
| `FacEventBusRaw` | **只有** `kernelmod/security`（劫持后注册代理面 `FacEventBus`） |

应拆成两个模块（如 `kernelio` + `kernelbus`），二者仍可都无依赖。
等主线收尾后处理，**不与本轮改动混做**。

---

---

## 三·八、已完成：device 归位（用户裁定 2026-11-27）

### 一、删掉臆造的平行实现

| 删 | 内容 |
|---|---|
| `internal/kernelmod/toolexec/` 整包（709 行） | 我上一轮为统一执行而新建的**平行执行链**，与 device 的职责重叠 |
| `Agent.MountDevice` / `Agent.Device()` | 推式路径，`a.Device()` 全仓 **0 处调用** |
| `api.DeviceMounter` 的消费点 | 同上 |
| `BatchOpts` 整块 | 7 个字段里 4 个死/逃逸（见下） |
| `mainagent/toolbatch_primitive.go` | 只是补 `Ctx`/`Host` 再转手的转发层 |

### 二、`BatchOpts` 的逐字段判决（实测证据）

| 字段 | 执行链读取 | 判决 |
|---|---|---|
| `Host` | ✅ | 改为**装配期注入设施** + 只传实例句柄 |
| `Ctx` | **0 次**（`ctx` 走函数参数） | 重复，删 |
| `Channel` | 转递到 `ToolCtx.Channel`，而后者**零消费方**（`spawn_child` 已删） | 死字段，删 |
| `Scenes` | 转递到 `ToolCtx.TurnScenes`；场景是**主 agent 私有** | 隶属错位，删 |
| `NoBatch` | ✅ | 与工具声明 `ParallelSafe` **重复**（worker 的工具本就没标），删 |
| `ToolFilter` | ✅ | 与 worker 的 render 侧禁令**重复**（同一份 `runnerForbidden`），删 |
| `StageCtx` | **0 次** | 死字段，删 |

### 三、执行链的参数从 7 个字段收敛为 `(ctx, 实例句柄, calls)`

`AgentHandleFace`（定义在 `internal/agent/agent/toolexec.go`，device 复用同一份）：

```go
AgentID() string
IsChild() bool
RegisterToolCancel(cancel context.CancelFunc) uint64
UnregisterToolCancel(id uint64)
RunToolStage(stage, tc, result) (bool, *sdk.StageContext)
ArchiveBeforeWrite(path) (bool, error)
```

**只有这 6 样是执行链替代不了的**（实例身份 / 运行态 / 阶段填充身份 / dataDir 归档）。
安全闸、io、插件工具表、工具声明**全部由 device 从设施自取**。

### 四、分层路由：逐层过滤，合并交回

```
① 类型私有   类型 agentloop 自己执行（不进 RunToolBatch）
② 基座       ownsTool（registry 里有 Handle）→ a.runOwnTool（含三阶段）
③ device     其余整批 → exec.Execute(ctx, a, rest)
```

合并按 ID 回填原位（device 并发会打乱时间顺序，而"同序返回"是契约）。

**★ 为什么是分层而不是一路下派**：改造前 device 的执行链里做 `registry.DispatchTool`
——那是基座层职责，于是 device 必须回调基座方法（`DialTool`），回调一出现
device 就反向依赖 agent。现在每层只碰自己的，device 不认识基座工具。

**⚠️ 订正（2026-11-27 实测）**：上面这句当时**不成立**。分层的两侧都已就位，
但 `device/toolexec_single.go` 的 `dispatch` 第一步仍是 `h.DialTool(ctx, tc)`，
而 `AgentHandleFace.DialTool` 就在基座包 ⇒ 依赖边没剪掉。它是**死路径**
（`RunToolBatch` 已把基座工具全部挑走），已于本轮删除；删后 device 对基座
的全部需求只剩 `AgentHandle`（身份/取消/阶段/归档），那四样与"工具在哪执行"无关。

### 五、依赖方向反转（推 → 拉）

```
错：  device → FacAgent      → host.MountDevice(rt)        倒挂且零消费
对：  agent  → FacDevice     → VirtualDevice(agentID)      按 a.id 拉
```

`device.Requires` 现在是 `[FacKernelIO, FacSecurity, FacPluginRegistry, FacToolReg]`。

**⚠️ 订正（2026-11-27 实测）**：`Requires` 声明是零 agent 依赖，但**依赖闭包**不是 ——
本轮开工前实测：

```
go list -deps ./internal/kernelmod/device | grep internal/agent/agent
  → github.com/.../internal/agent/agent        ❌ 在闭包里
```

原因不是"迁移没做完"，而是**契约位子空着**：
`ToolCall` / `BatchResult` / `AgentHandleFace` / `ToolExecutor` 四个值类型与接口
都声明在基座主包（`agent/agent`），device 要收付它们就只能 import 基座。

⇒ 真正的修法是**契约下沉**，不是继续搬实现。已落地见 §三·九。

### 六、虚拟设备管理器（tool + ch + 插件三面合一）

```
真实（唯一）                    视图（每实例一个）
├ plghost            →  插件可见性（Grant 表运算）
├ IOManager.devices  →  设备可见性（输出授权）
└ IOManager.channel  →  通道归属（Owner）
```

`Device.VirtualDevice(agentID, isChild, allowedOutputs) → *DeviceView`，
实现三条纪律：real 是唯一事实 / 查询转 real 再过滤 / 事实层一行不改。

### 七、验证

`build` / `vet` / `gofmt` 干净，`go test -race` 全绿，CI 门禁自检通过。

---

---

## 三·九、已完成：虚拟 device / 虚拟插件管理器**契约与持有关系**（2026-11-27 本轮）

> 本节只写**已用命令验证过**的事实。取数命令都给出，重跑即可复核。

### 一、契约下沉（这是 dependency 反转的前置，不是可选项）

新增 **`internal/agent/api/toolexec.go`**：

```go
type BatchResult struct{ ...; Tool pubsdk.ToolDef }
type AgentHandle interface {
    AgentID() string
    IsChild() bool
    RegisterToolCancel(context.CancelFunc) uint64
    UnregisterToolCancel(id uint64)
    RunToolStage(pubsdk.Stage, ToolCall, *pubsdk.ToolResult) (bool, *pubsdk.StageContext)
    ArchiveBeforeWrite(path string) (bool, error)
}
type ToolExecutor interface { Execute(ctx, AgentHandle, []ToolCall) []BatchResult }
```

**为什么能放这里**（关键取舍，重跑可验）：

```
go list -deps ./internal/agent/api | grep HologramAgent/internal
  → 只有它自己                                  ✅ 仍是叶子
cd third_party/hologramagentsdk && go list -deps ./sdk | grep -c HologramAgent
  → 0                                           ✅ 公开 SDK 零主仓依赖
```

`internal/sdk` 的 `Stage`/`ToolResult`/`ToolDef` **全是 pubsdk 的别名**
（`internal/sdk/plugin.go:65,79,82,84`）⇒ 在叶子包里写 pubsdk 类型与写在
`internal/sdk` 里是**同一批类型**，不形成第二套阶段枚举。

基座与 device 双向改别名（保证只有一份定义）：

| 位置 | 内容 |
|---|---|
| `agent/agent/toolexec.go` | `type ToolExecutor = agentAPI.ToolExecutor` / `type AgentHandleFace = agentAPI.AgentHandle` |
| `agent/agent/toolexec_values.go` | `type BatchResult = agentAPI.BatchResult` |
| `kernelmod/device/toolexec_exec.go` | `type AgentHandle = agentAPI.AgentHandle` |

### 二、删掉 `DialTool`（死路径 + 反向依赖口子）

`device/toolexec_single.go` 的 `dispatch` 原本第一步是 `h.DialTool(ctx, tc)`。
删除理由（两条都要成立才敢删）：

1. **它是死路径**：`RunToolBatch` 的分层路由已把基座工具全部挑走
   （`agent/toolbatch.go` 里 `a.ownsTool` 分支），进到 device 的 `calls` 不可能有基座工具。
2. **它维持反向依赖**：`DialTool` 在 `AgentHandleFace` 上 ⇒ device 的契约必须认识
   基座执行体。

删除后 `dispatch` 只剩两处：插件工具（`ToolRegistry`）、io/设备工具。

### 三、`kernelapi` 补三个契约（`FacDevice` 此前是空设施）

改之前的真实状态：`FacDevice` 有常量、有 provider（`device/mod.go:107`）、
Agent 的 `Requires` 也声明了它，**但 kernelapi 里没有接口**。取用方只能
`.(*device.Device)` 断言 ⇒ 基座必须 import device。

新增：

```go
type DeviceFace interface {          // 一个实例视角的虚拟 device
    AgentID() string
    Plugins() PluginHost             // ★ 插件面是它的**成员**，不是并列第二个面
    Tools() []agentIO.ToolDef
    Channels() []agentIO.ChannelInfo
    GetDevice(string) agentIO.Device
    OutputAllowed(string) bool
    InputChannels() []agentIO.InputChannel
    Execute(ctx, agentAPI.AgentHandle, []agentAPI.ToolCall) []agentAPI.BatchResult
}
type VirtualDeviceDeriver interface {  // 窄派生口（实现方无需显式声明）
    VirtualDevice(agentID string, isChild bool, allowedOutputs []string) DeviceFace
}
type VirtualPluginDeriver interface {
    VirtualPlugins(agentID string, writable bool) PluginHost
}
```

编译期钉住（两条，改接口就红）：

```go
var _ kernelapi.DeviceFace            = (*DeviceView)(nil)   // device/virtual.go:62
var _ kernelapi.VirtualDeviceDeriver  = (*Device)(nil)       // device/virtual.go:230
```

### 四、基座三个直取口收敛成一个（plan §12 的判据）

| 文件 | 改前 | 改后 |
|---|---|---|
| `agent/pluginvirtual.go:71` | `Require(FacPluginRegistry)` + 断言派生口 | 经 `DeviceFace().Plugins()` |
| `agent/ioview.go:63` | `Require(FacIO)` + 断言 `*IOManager` | 经 `DeviceFace()` 的 `Real()` 可选能力 |
| `agent/security_profile.go:441` | `Lookup(FacPluginRegistry)` | 经 `DeviceFace().Plugins()` |

新增 `agent/agent/deviceface.go`：`DeviceFace()` / `deviceFaceFor(agentID, isChild, allowedOutputs)`，
**只断言窄契约**，不 import device。

取数：

```
grep -rn "Require(kernelapi.FacPluginRegistry)\ |Require(kernelapi.FacIO)" internal/agent/agent/
  → 0 处                                        ✅ plan §12 判据
```

> ★ `DeviceView.Real()` 刻意**不放进** `DeviceFace`：设备面是"实例视角"，
> 真实 io 是唯一事实。放进契约等于鼓励绕过视图直接读写登记表。它只作为
> **可选能力**（类型断言）存在，唯一合法消费方是基座的 `IOView()`（造过滤读面需要 real 指针）。

### 五、判据（三条，全部做过变异验证）

`internal/architecture/test/device_base_independence_test.go`

| 判据 | 断言 | 变异验证 |
|---|---|---|
| `TestDeviceDoesNotDependOnAgentBase` | device 依赖闭包不含 `agent/agent` | 加一行 `_ import agent/agent` ⇒ **红**（已实测） |
| `TestAgentBaseDoesNotDependOnDeviceModule` | 基座依赖闭包不含 `kernelmod/device` | 加一行 `_ import device` ⇒ **红**（已实测） |
| `TestExecContractLivesInLeafPackage` | `agent/api` 闭包不含任何本仓 `internal/**` | 加一行 `_ import agent/io` ⇒ **红**（已实测） |

### 六、端到端（真实内核 + mock LLM）

用 `scripts/kernel-stress/{mockllm.py,launch.md}` 在**独立 netns** 上跑真二进制
（不碰生产 :8080/:9876/:9890）。本轮新增 5 个 mock 标记与一个脚本：

```
scripts/kernel-stress/mockllm.py       !admin / !mkchild / !listchild / !chlist / !plugtool
scripts/kernel-stress/e2e-structure.py 跑上述 5 条并断言（退出码 0/1）
```

实跑结果（5/5 全过）：

| 输入 | 验的是 | 实测 |
|---|---|---|
| `!admin` | 基座工具经分层路由执行 | `admin_child` 返回真实结果 |
| `!chlist` | `input_channels` 走新的 `IOView()→DeviceFace()` | 返回 4 个 inputch + 归属 |
| `!plugtool` | 插件工具经 device 执行链 | `knowledge_list` 三阶段齐全 |
| `!mkchild` | 跨实例视图（建子并开工） | 子 `is_child:true` 自己跑 `graph_recall` |
| `!listchild` | 通道归属生效（输入转到子） | 执行者是子，不是主 agent |

> **e2e 抓到而单测抓不到的一类**：把 `Require(FacDevice)` 断言成 `*device.Device`
> 时，编译绿、三条判据也绿（判据查闭包不查断言），但运行时返回 nil ⇒ 工具少一批。
> 只有真内核能暴露。这是补 e2e 的理由。

### 七、本轮验证命令（全绿）

```
go build ./...                 0
go vet ./...                   0
gofmt -l internal/             干净
go test ./... -count=1         全绿
go test ./... -count=1 -race   全绿
```

---

## 三·十、**未完成**：临界情况（下一轮的唯一目标）

> 本节是「已知缺口」，不是设计意图。每条都给了取数与后果。

### A. `EventPluginsChanged` **零订阅方**（最严重的结构缺口）

```
发布  plugin/registry.go:678（唯一发布口 publishPluginsChanged，只有 SetGrant/ClearGrant 触发）
订阅  grep -rn "EventPluginsChanged" --include=*.go internal/ | grep -v "bus.go\ |sdk/events.go\ |// "
      → 只有发布处自身，0 个订阅者
```

后果：插件崩溃/卸载/授权变更**没有任何消费者**。基座的 `DeviceFace` 每次现算
所以不会读到脏数据，但"该重拉"这件事没人告诉它 —— plan §8 要的三段
（device 订 plghost → 按 agentID 分组发 → 基座按 `agent_id` 过滤）**一段都没接**。

`EventDevicesChanged` 这个事件类型**还不存在**（`events/bus.go` 无此常量）。

### B. `detachPlugin` 不清 grants、不发事件

```
plugin/registry.go:1398 detachPlugin(name):
    ✅ UnregisterPluginTools
    ✅ UnregisterPluginStages
    ✅ releasePluginChannels
    ✅ ClearBuiltinProxyDefs
    ✗ 不清 grants（Grant 里存的是插件名）
    ✗ 不发 EventPluginsChanged
```

现状**碰巧正确**：`Grant.PluginTable(全量)` 的"全量"取自 `List()`（从 `r.plugins`，
崩溃时已删），所以插件名残留不影响表运算结果。

但这是巧合，不是设计：一旦按 §14 改成"落盘的表"，残留名单立刻变成真 bug。

### C. 崩溃路径**零判据**

```
grep -rn "onProcCrash\ |crashplugin\ |Crash" --include=*_test.go internal/plugin/
  → 只有一条注释："onCrash 传 nil：崩溃判定不属于这些判据的职责"
```

`internal/plugin/proc/testdata/crashplugin.go` 存在但**没有任何测试引用**它。
`internal/plugin` **没有包内测试**（`detachPlugin` 未导出，外部测不到）。

⇒ 「崩溃 → 状态干净」这条链今天完全没有判据，回归了也不会红。
这正是 `docs/zh/README.md` 反复警告的形态（"判据要能红"）。

**补判据的两个障碍（已实测，别重复踩）**：

1. `proc.Plugin` **不导出 `Call`**（`plugin.go` 只有 `Name/PID/Alive/Start/Stop/Close`）。
   `tool.invoke` 是**内核 → 插件**方向，外部无法触发。
   而 `crashplugin` 当前**不注册任何工具**，所以也无法经 `core.tool(name)` 触发。
2. e2e 环境的 12 个插件**全是内置**（同进程），造不出真实进程崩溃。

⇒ 补 A 需要先改 `crashplugin.go`：**注册一个工具，调用即 panic**。

### D. 内置插件 panic **不走** detachPlugin（既有缺口，与本次改造无关）

```
registry.go:1494  recover() 只在 Stop 的 goroutine 里
```

内置插件运行期 panic 只炸它自己的 goroutine，**它的工具/通道/stage 留在表里**
—— 正是 `onProcCrash` 注释记录的那个形态，只是换成同进程。
崩溃隔离对内置插件**根本不适用**。

### E. plan §14/§15 完全没动

| 项 | 状态 |
|---|---|
| 插件表 / 工具表归 plghost | ✅ 代码已实现（`Grant`），但**生产零调用方** |
| 出入通道表归 device | ✗ 未实现 |
| 通道归属（Owner）落盘 | ✗ `ChannelRegistry` 零 Save/Load（`inputch.go` 只有 json tag） |
| `Grant` 落盘 | ✗ `SetGrant` 只写内存 |
| 先落盘后通知 | ✗ 无落盘、无通知 |

**落盘范式可照抄**（`agent/registry/persist.go:71`）：`MkdirAll 0700` → `MarshalIndent`
→ 写 `.tmp` → `os.Rename` 原子提交；`dataDir == ""` ⇒ 静默不落盘（单测路径）。

### F. 下一轮建议次序（每步独立可验）

```
A. 崩溃判据先行（先让它有红的可能）
   - 改 crashplugin.go：注册工具 + 调用即 panic
   - 在 internal/plugin 包内加 _test.go（detachPlugin 未导出，只能包内测）
B. detachPlugin 补 ClearGrant + 发 EventPluginsChanged
C. device 订阅 EventPluginsChanged，按 agentID 分组发 EventDevicesChanged
   （需先在 events/bus.go 新增该 EventType）
D. 基座订阅 EventDevicesChanged，按 payload.agent_id 过滤重拉
E. 通道表 + Owner 落盘（§15）；Grant 落盘（§14）
```

**必须由用户裁定的两个前提**：

1. `detachPlugin` 是否一并加 `ClearPluginFromAllGrants(name)`？
   （现在碰巧正确，落盘后就成真 bug —— 但清理时机涉及"插件崩溃后授权该不该保留"。）
2. 内置插件 panic 是否纳入本轮（D 项）？
   （牵涉"panic 在哪个 goroutine、能否安全摘别人的注册面"，不是加个 recover 完事。）

---

## 四、已确认的决策（不再讨论）

| # | 决策 |
|---|---|
| 1 | 底层唯一事实 = 一个真实 plghost（`internal/plugin.Registry`），一把 RWMutex |
| 2 | `VirtualPlugins(agentID)` 返回**接口一致**的虚拟插件管理器，复杂度内敛在模块内 |
| 3 | 每实例持一个虚拟管理器 ⇒ 建子不再传 nil |
| 4 | 键名：`allowed_plugins`/`add_plugins`/`deny_plugins`、`allowed_tools`/`add_tools`/`deny_tools` |
| 5 | 集合运算次序：`(全量 ∩ allow) ∪ add − deny` |
| 6 | 插件优先于工具（插件不许 ⇒ 不看工具） |
| 7 | 插件级禁用 = 该插件注册的一切内容在该实例不生效 |
| 8 | 三档均可运行期二次修改（allow 重设基准 / add 并 / deny 差） |
| 9 | 安全模块 **B 方案**：只搬 per-agent 那层；全局底线、档位、插件 scope 留在 security |
| 10 | `admin_child` 顶层 3 参数面向基座，`meta` 面向类型 handle |

---

## 五、风险与注意

1. **`allow` 语义变更的兼容性**：现有 `allow` 是封闭白名单，改表运算后
   `allow 非空 + 全量 ∩` 结果等价；但**若允许表里含不存在的名字**，现在静默变空、
   不报错 ⇒ 需要"响亮回退"，否则拼错配置无从发现。
2. **`AgentFacts` 加 4 个字段**会让 security 模块背上插件知识？
   ⇒ 缓解：字段只是**数据载体**，判定逻辑在 `plugin.Grant` 与虚拟管理器里，
   security 不 import plugin 包（按 agentID 取已算好的结果）。
3. **热重载期间**：插件被 reload 时，各虚拟管理器持有的 grant 是快照还是活引用？
   ⇒ 定为**活引用**（每次查询现算），避免 reload 后表过期。
4. **`Reload` 类写操作**经虚拟管理器：只允许主 agent 透传，其余明确拒绝并记日志（不许静默成功）。
5. **skill 分段**会让提示词段数量随插件数增长（现在 1 段）——这是可接受的结构代价，
   因为不分段就无法按插件裁剪。

---

## 六、不算在本次范围

- `allowed_outputs`（输出通道维度）
- `security.scopes` / `profilePolicy` 的重构
- `SetLoadAllowlist` 的语义（它是 failback 加载门，不是授权门）
- 工具白名单在**类型内部**的渲染差异（那是类型私有语义）# 用户纠正（2026-11-27，必须固化）

## 1. 虚拟 device 的归属（最重要）
- **错**：把 `DeviceManager` / `DeviceViewFace` 接口定义在 `internal/agent/agent/deviceview.go`（基座）
- **对**：**device 模块注册在 kstate 一套虚拟 device 接口**；基座只是**取用方**（Require 后断言）
- 判据：基座文件里不该有 DeviceManager/DeviceViewFace 的 `type ... interface` 定义

## 2. 表语义（反复强调，我两次写成函式）
- 表是**状态**不是函式
- **device 在初次实例化时算出表**，后续 allow/add/deny **全是表操作**
- 渲染与执行**查表**（O(1)），不做逐项判定
- **表落盘**
- 表是 device 通过总线通知基座更新的基础
- **错**：`toolAllowedForRender(name)` / `pluginAllowedForRender(name)` 逐项推规则 = 函式

## 3. ioch（IO 通道）迁移（未做）
- `resident/resident.go` 仍有 **4 处** `m.A.IO().ChannelRegistry()` 直连
- 通道操作必须由基座/device 执行，类型不碰登记表
- 需迁移：182(Assign) / 197(SetChannelRegistry) / 341(Unregister) / 411(Register inbound)

## 4. 通道策略
- 基座预定义几套策略，类型销毁时**只声明用哪个**，不声明走悬空
- keep = 退回通道（通道接回主 agent）；stash = 退回通道（通道悬空）
- 对子而言 keep/stash 都是退回通道，差别只在通道去向
- drop 由类型自己留痕，基座不提供 drop 原语

## 5. device = tool + ch 的抽象
- IOManager.devices = tool 面；IOManager.channelReg = ch 面
- 工具执行链也在 device（已迁）
- 方向：agent **拉** FacDevice，device **不推**

## 6. 分层路由
- ① 类型私有 → agentloop 自己执行
- ② 基座（registry 有 Handle）→ 就地执行
- ③ 其余 → device
- 合并按 call ID 回填原位

---

## 🔴 用户纠正（2026-11-27 下午，最重要，下次开工先读）

### 1. 虚拟 device 接口的归属
- **错（我做的）**：`type DeviceManager interface` / `type DeviceViewFace interface` 写在 `internal/agent/agent/deviceview.go`（基座定义接口）
- **对**：**device 模块注册在 kstate 一套虚拟 device 接口**；基座只是**取用方**（`ks.Require(FacVirtualDevice)` 后断言）
- 判据：基座文件里不该有这两个接口的 `type ... interface` 定义

### 2. device 内部持有虚拟插件管理器
- **错（我做的）**：在 device 里重写一遍表运算（`device/table.go` 的 `TableDecl` + `computeSet`），与 `plugin/grant.go` 的 `Grant` + `tableOf` 重复
- **对**：**device 内部持有虚拟插件管理器**（即 `plugin.Registry.VirtualPlugins()` 的产物），device 封装它、不再实现一遍
- 判据：device 里不该有第二份 `(全量∩allow)∪add−deny` 实现
- **也不要直接 import 实现包**（`internal/plugin`）—— 那会把实现绑死在 device 上。走设施/接口

### 3. 表语义（已强调三次，我写成函式两次）
- 表是**状态**，不是函式
- device 在**实例化时算出表**，之后 allow/add/deny **全是表操作**
- 渲染与执行**查表**（O(1)）
- **表落盘**
- 表是 device 经总线通知基座更新的基础

### 4. ioch 迁移（一直没做）
`internal/agent/resident/resident.go` 仍有 4 处 `m.A.IO().ChannelRegistry()` 直连：
- 182 `Assign`（划入 inputch）
- 197 `SetChannelRegistry`（子 io 共享父表）
- 341 `Unregister`（create 回滚）
- 411 `Register`（子→父上行通道）
类型不碰通道登记表；通道操作由基座/device 执行。

### 5. 通道策略
基座预定义几套策略，类型销毁时**只声明用哪个**，不声明走悬空。
keep = 退回通道（通道接回主 agent）；stash = 退回通道（通道悬空）。
对子而言 keep/stash 都是退回通道，差别只在通道去向。

### 6. 依赖方向
`agent` 拉 `FacDevice`；device **不推**（`MountDevice` 已删）、**不依赖 agent**。

### 7. 分层路由（已实现）
① 类型私有 → ② 基座（registry 有 Handle）→ ③ device；按 call ID 回填原位。

### 8. 变更事件机制（用户 2026-11-27 最后纠正，务必按此实现）

**触发源有两类，不是我之前以为的一类**：

```
① device 自己的表操作（allow/add/deny/load/forget）
② plghost 发布的变更事件（插件装载/卸载/重载/崩溃/启停）
```

**device 是 plghost 事件的消费者**：订阅 `EventPluginsChanged`，收到后
重算**受波及的**表，再发布自己的 `EventDevicesChanged`。

**发布粒度：按波及的 agentID 成组**（不是一条全局广播）：

```
plghost 变了插件 P
  → device 找出哪些 agent 的表里含 P（受波及）
  → 按 agentID 分组发布 EventDevicesChanged（每组一条，payload.agent_id）
```

**基座侧**：订阅 `EventDevicesChanged`，**若 payload.agent_id 是自己负责的
实例就拉取更新**；不是自己则忽略（这才是成组发布的意义：避免全员重拉）。

**为什么表要落盘**：总线通知是"表变了，来重拉"，而重拉要能拿到**确定的表**。
落声明则重启后全量还没加载完，重算会静默降权；落表则身份明确。

判据方向：
- device 订阅了 `EventPluginsChanged`（不是只在自己改表时发）
- 发布按 agentID 分组（N 个受影响实例 ⇒ N 条事件，不是 1 条广播）
- 基座按 agent_id 过滤（不是收到就重拉）

### 9. 表内必须含 ioch（用户 2026-11-27 最后追问）

**表有三类成员，不是两类**：

```
表 = 插件表 + 工具表 + 入站通道表(ioch)
```

我之前只做了插件与工具两维，**入站通道没收到表里** —— 那是漏项。

含义：
- 实例化时，表的入站通道部分 = 该实例被划入的通道（`Owner == agentID`）
- `deny_plugins` 禁掉插件 P ⇒ P 注册的**入站通道**也从表里去掉（不只是工具）
- 渲染（`input_channels` 工具、提示词）与路由都**查表**，不查全局登记表
- 通道划入/悬空/注销是**表操作**，与 allow/add/deny 同一层

判据方向：
- 表结构里有通道集合（`Channels map[string]bool`）
- 插件级禁用连带删该插件的入站通道
- `resident` 的 4 处通道直连改为经 device 的表操作

### 10. device 持有的是**出入通道**，不是只有入站（用户 2026-11-27 最后纠正）

**更正第 9 节的说法**：我说的"入站通道表(ioch)"太窄。

```
device 持有的是**出入栈通道**：
  ├ 出站通道（output devices —— Device 接口，output_send__<通道> 的目标）
  └ 入站通道（input channels —— Owner 指向 agentID 的路由单位）
```

依据（已查证）：`IOManager.devices` 是出站设备表，`IOManager.channelReg` 是入站通道表
—— 两者都在 IOManager 上，而 IOManager 属于 device（tool + ch 的抽象）。

所以表的通道维**同时含出站与入站**：
- 出站：按该实例的输出授权（`allowedOutputs`）裁
- 入站：按 Owner（划给该实例的）裁
- `deny_plugins` 禁掉插件 P ⇒ P 注册的**出站与入站通道都出表**

判据方向：
- 表结构有通道集合，且**出/入两类都在**
- 插件级禁用连带删该插件的**两类**通道

### 11. 通道有**两个来源**（用户 2026-11-27 最后纠正，第 9/10 节的最终版）

我前面把通道理解成"只有 plghost 那条"或"只有 io 那条"，都错。**两个来源并存**：

```
device 的通道 = ① device 自己的 io 通道
                ② plghost 里记录的插件通道
```

依据（代码事实）：
- `IOManager.devices`（出站 Device）+ `IOManager.channelReg`（入站 ChannelRegistry）
  —— 这是 **io 自己的**通道，device 直接持有
- `plugin.Registry.pluginChannels map[string]*pluginChannelSet`
  —— 这是 **plghost 记录的**"每个插件注册过哪些通道"（出站 device + 入站 inputch）

两者不是重复：io 记的是**运行期资源**，plghost 记的是**归属**（插件崩了要知道该清哪些）。

所以：
- 表的通道维，全量 = io 的通道（device 自己的）
- 插件级禁用 ⇒ 用 plghost 的 `pluginChannels` 查出该插件注册的通道名，从表里删
- 这就是"device 内部持有虚拟插件管理器"的实际用途之一：**按插件反查它注册了什么**

判据方向：
- device 同时用 io 的通道表与 plghost 的 pluginChannels
- 只用一个来源 = 漏项

### 12. 【终极版】持有关系与暴露面（用户 2026-11-27 最终裁定）

**作废第 11 节**（那是我的臆造，说的与实际构筑无关）。

```
                        ┌──────────────────────────────┐
                        │  device 模块                  │
                        │  持有：plghost                │  ← ★ 代替基座持有
                        │  持有：IOManager              │     (devices + channelReg)
                        │  持有：ToolRegistry           │
                        │  执行：工具执行链              │
                        │  持有：每实例的设备表（落盘）    │
                        └──────────────┬───────────────┘
                                       │ 暴露**一个**虚拟 device
                                       ↓
                        ┌──────────────────────────────┐
                        │  基座（每个实例一个）           │
                        │  只认虚拟 device 一个面        │  ← ★ 不再直连 plghost/io
                        └──────────────────────────────┘
```

**核心：device 代替基座持有 plghost，并面向基座暴露一个虚拟 device。**

**所以基座里应当消失的直连**（现状仍在，必须改）：

| 文件 | 现状 | 应为 |
|---|---|---|
| `agent/pluginvirtual.go:71` | `ks.Require(FacPluginRegistry)` | 取虚拟 device |
| `agent/ioview.go:63` | `ks.Require(FacIO)` | 取虚拟 device |
| `agent/security_profile.go:441` | `Lookup(FacPluginRegistry)` | 取虚拟 device |

基座**只保留一个取用口**（虚拟 device），它背后的 plghost / io / 工具表 / 表都收在 device 内部。

**虚拟 device 契约定义在哪**：device 模块（或它注册在 kstate 的契约），**不在 agent 基座**。

判据方向：
- 基座文件里 `Require(FacPluginRegistry)` / `Require(FacIO)` 出现次数 = 0
- 基座只有一个 `VirtualDevice(agentID)` 类入口

### 13. 【订正第12节】device 持有的是**虚拟插件管理器**，不是 plghost 本身

用户原话：「plghost 不是暴露一个虚拟插件管理器吗…device 代替基座持有的是这个」

所以持有关系**精确**是：

```
plghost（真实事实）
   │ VirtualPlugins(agentID, writable)  ← 已实现，在 plugin/virtual.go
   ↓ 暴露虚拟插件管理器（同接口对象）
device
   │ 持有**虚拟插件管理器**（不是 plghost 本身）
   │ 持有 IOManager / ToolRegistry / 每实例表
   └ 向外暴露一个虚拟 device
基座
   └ 只认虚拟 device 一个面
```

关键区分：
- device **不持有 plghost 本体**，持有的是 `plghost.VirtualPlugins(...)` 的产物
- 即：**device 代替基座持有的，是"某个实例的虚拟插件管理器"**
- 这正好解释了"device 按 agentID 现算视图"——它就是按 agentID 取虚拟插件管理器

作废第 11 节；第 12 节的结构对，但"持有 plghost"这个说法要改成"持有虚拟插件管理器"。

### 14. 【订正第 13 节、作废第 9/10/11/12 节中的表归属】表的**归属分工**

用户原话：「插件表不是 plghost 负责吗？工具表现在虚拟插件管理器不也有吗？」

**表的归属分三个所有者，device 只负责第三类**：

| 表 | 所有者 | 依据 |
|---|---|---|
| **插件表** | **plghost**（`plugin.Registry` 的 grants） | `Grant.PluginTable(all)` 已实现 |
| **工具表** | **plghost 的虚拟插件管理器** | `Grant.ToolTable(all)` 已实现（虚拟插件管理器同时含插件与工具两维） |
| **出入通道表** | **device 自己**（IOManager 的 devices + channelReg） | device 的 io 通道管理能力 |

⇒ **device 不再自己算插件表与工具表**：它通过持有的虚拟插件管理器取（那是 plghost 的产物）。
device 只负责**出入通道**这一类的归属与裁剪。

所以"虚拟 device = ① plghost 能力 + ② device 的 io 通道管理"这个结构**是对的**，
但 ① 里的表（插件 + 工具）由 plghost/虚拟插件管理器产出，device **封装取用，不重算**。

**已知错误清单（不要再犯）**：
- 在 device 里写 `ComputeTable` / `computeSet` 重算插件表与工具表（第 2 条已记）
- 说"表落盘"而没说清**哪张表落盘**：plghost 的 grants 落盘（它自己管），
  device 的通道表落盘，两者各自负责自己的持久化

### 15. 通道划分的持久化由 **device** 负责（用户 2026-11-27）

**现状（已查证）**：无。
- `ChannelRegistry` 没有任何 save/persist/flush 方法
- `InputChannel.Owner` 只在内存里（`json:"owner"` 只是序列化字段，没人写盘）
- 重启后归属丢失，只能靠插件重新注册 + 重新划入

**应为**：通道划分（谁拥有哪条通道）由 **device 落盘**，因为：

| 谁 | 负责什么持久化 |
|---|---|
| plghost | grants（插件表 + 工具表） |
| **device** | **出入通道表 + 通道归属（Owner）** |
| 类型 | 自己的（context.json / graph.db） |

**理由**：通道归属是 device 的 io 通道管理能力的一部分（虚拟 device 的第②部分）。
类型不碰通道接口，所以持久化只能由持有登记表的 device 做。

**落盘时机**：每次通道表操作之后（划入/悬空/接回/注销），与表变更同一次事务，
然后经 eventbus 发变更通知 —— 先落盘再通知，订阅方拉取时读到的是**确定状态**。

判据方向：
- device 有通道归属的落盘与载回（重启后 Owner 与停机前一致）
- 落盘与通知的次序是 **先落盘、后通知**
