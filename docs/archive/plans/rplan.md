# rplan.md —— 工具面解耦收尾

> 依据：2026-11-25 用户逐条指出的问题。每条都对应一个**可验收的终态**，
> 不是"改到能编译"。
>
> 施工顺序不可换：P0 是其他一切的前提（现状本身是错的，后面都在它之上）。

---

## P0 · 主 agent 工具表里删掉不该属于它的东西

**问题**：`mainagent/tooldefs.go` 的 `buildToolDefs` 仍在渲染本不该由类型产出的内容。

**终态**：

- 公有面（内核族 / IO 设备工具 / 插件工具 / registry / `output_send__*`）**只有一个来源**：基座 `PublicToolDefs()`。类型一行都不拼。
- 私有面（`stablemem_*` / `coldcontext_*` / `person_*` / `persona_set` / `toolresult_read`）留在类型，因为数据与执行体都在它手里。
- 末尾**不再有** `FilterToolDefsForRender`（基座出口已过滤；类型不需要再判一遍）。

**验收**：

- `mainagent/tooldefs.go` 里不再出现 `m.a.IO()` / `stageHostNow()` / `KernelToolDefs` / `RegistryToolDefs` / `ChannelInfo`。
- `go build ./...` / `go test ./... -race` 全绿。

**已完成**：公有拼装替换 + `output_send__*` 搬基座 + 末尾过滤删除。
**状态：✅ 完成**（验收达标：`mainagent/tooldefs.go` 里已无那五类符号）

**剩余**：确认 `toolDefsFace`（`api.ToolHost` 契约）也走同一份事实，不留第二套。（已确认：走 `BuildToolDefs` 同一份事实）

---

## P1 · 槽工具：只给子 agent，且按父划定的范围

**问题**：

1. 我一度把整个 `ToolsFor(SideAny)` 拼进渲染面 ⇒ 重名 ⇒ `Tool names must be unique`。
2. §6.2 规则 3「父在创建子 agent 时划定暴露哪些槽内工具」**完全没实现**。

**终态**：

- 槽工具注册进 registry 表后，由**基座**渲染（与公有面同一条链），类型不拼。
- **主 agent 不渲染槽工具**（它有自己的私有族 `stablemem_*`，直接读库）。
- 子 agent 只渲染**父为它划定的那部分**；未划定 ⇒ 一个都不给。
- 暴露范围落进**实例声明事实**（随创建参数进实例），不是类型代码分支。

**验收**：

- 造两个子实例，父给 A 划 `graph_recall`、给 B 划两个 ⇒ 两个实例渲染结果不同，且 `resident` 包一行不改。
- 主 agent 的工具表里 `graph_recall` 出现次数 = 0。
- 整张表无重名（在**基座出口**验，不在注册表内部验）。

**产出判据**：黑盒 —— `TestExtSlotToolsObeyChildAllowDeny`（走 `ToolDefinitions()` 公开契约，含
"注册者自己看不见"一段）。
**状态：✅ 完成**

---

## P2 · 主/子同构：不许按角色分支

**问题**：我改过 `graphSlotTools` 的 `Side: SideAny → SideChild`，理由是"主 agent 不该看到它"——
那是按角色写死。

**终态**：

- 差异只来自**声明**（`AgentConfig.AgentCap`、`AllowedTools`/`DenyTools`、槽暴露范围）。
- 基座里不许出现"你是主 agent 所以…"、"你是 rt 所以…"这类判定。

**验收**：

- 新增一种类型时，基座与既有类型的包**一行不改**（新增类型只声明自己的能力位与私有族）。
- `AgentCapabilities()` 的注释与用法一致（基座**按它**区分呈现）。

---

## P3 · rt 不用主动输出门工具 —— 这条是错的，已删

**问题**：`rtStripOutputTools` 把 `output_send__*` 从 rt 的工具表里剔掉，理由是"rt 输出走流式管线，两套语义会分叉"。

**用户裁定**：「rt 类型的特点是**异步**，什么时候说过 rt 不主动调用了？」

**终态**：rt 与其余类型拿**同一张公有面**，不剥任何工具。

**已完成**：删 `rtStripOutputTools` 与调用点。

**状态：✅ 完成**
**状态：✅ 完成**

---

## P4 · rt 输出通道归内核 device 抽象

**问题**：`outputch(rt)` 的实体（`rc.output` / `pump` / `GetDevice().Execute()`）长在 `rtchild` 里。
按用户口径：rt 说的话**自动经 rt 通道发出**，这条通路由内核 device 抽象管理；一个 rtchild **最多被划一对** rt 通道。

**终态**：

- 类型只把文本交给基座（一个 syscall："说出这段"），不知道通道是谁。
- 基座把文本转给该 agent 被划到的 rt 输出设备。
- "最多一对 rt 通道"由内核在划拨时校验（`AssignWithCapability` 已有能力位对称比较，补数量约束）。

**验收**：

- `rtchild` 里不再出现 `GetDevice(` / `pump` / `device.Execute`。
- 划第二条 rt 输出通道被拒，错误可执行（说明已有一条）。

**状态：✅ 完成** —— 新建 `internal/agent/agent/rtoutput.go`
（`SetRTOutputChannel` / `EmitRTText` / `CloseRTOutput` / `RTOutputChannel`）；
`rtchild` 的 `pump` 字段删除，`rtEmit` 只交文本，`Dispose` 改调 `CloseRTOutput`。

---

## P5 · tool 独立成内核模块（stagehost 不再兼职工具登记）

**问题**：`StageHostType` 同时是

- 阶段管道（`RegisterStage` / `RunStage`）
- 工具登记簿（`RegisterTool` / `ExecuteTool` / `GetToolDefs` / `ToolDef` / `ToolDefCleaner`）
- `sdk.ToolSource` 实现

`kernelmod/stagehost` 的 `Init` 里 `pluginReg.SetToolRegistrar(... stageHost.RegisterTool ...)` 是这条耦合的接线点。

**终态**：

```
kernelmod/tool       FacToolReg    工具登记簿（name → def + handler）
kernelmod/stagehost  FacStageHost  只剩阶段管道
kernelmod/toolexec   FacToolExec   执行（经 kstate 取 FacToolReg）
kernelmod/device     FacDevice     设备/通道工具（保持独立）
```

四者在内核经 `kstate` 协作，谁也不持有谁。**tool 与 device 的耦合可以留**
（插件被抽象为设备管理），**tool 与 stagehost 的耦合必须断**。

**验收**：

- `kit.StageHostType` 上没有工具相关方法。
- `kernelmod/stagehost` 不再 import 工具登记相关的类型。
- 依赖图（`homed-depgraph`）里 `tool` 是新模块，`stagehost` 的 Provides 只有 `FacStageHost`/`FacPromptSections`。

**状态：✅ 完成**（2026-11-25）

拆分结果：

| 句柄 | 文件 | 职责 |
|---|---|---|
| `kit.ToolRegistry` | `kit/toolreg.go` | 登记 / schema / 并发声明 / 凭证回填 / 执行 |
| `kit.StageHostType` | `kit/stagehost.go` | 只剩 `RegisterStage` / `RegisterStageFor` / `UnregisterPluginStages` / `RunStage` |
| `kernelmod/tool` | `kernelmod/tool/mod.go` | 新模块，Provides `FacToolReg`，第 0 层（无依赖） |

`Agent` 因此持有两个独立句柄：`stageHost` / `toolReg`，各有访问器与挂载入口。
调用点按语义分流：工具方法走 `toolReg`，阶段方法走 `stageHost`。

### P5 真内核验证抓到的两个连带缺陷（判据全绿时一个都没抓到）

1. **装配点没调 `MountToolRegistry`**（`kernelmod/agent/mod.go`）。
   登记簿本身是好的 —— 60 个插件工具全部经 `SetToolRegistrar` 注册成功 ——
   但 `a.toolReg` 恒为 nil ⇒ `PublicToolDefs()` 少了整个插件来源 ⇒
   **工具表 104 → 44**，零报错零日志。这是"新增挂载入口却没接进装配点"的
   第二次（第一次是 `IOManager.StartOutputDispatch`）。

2. **`agent` 模块的 `Requires()` 没声明 `FacToolReg`**。
   `kernelmod.MustValue` 取不到就返零值，而 `MountToolRegistry(nil)` 是个
   合法调用 ⇒ 补了第 1 条之后**仍然** 44。这是同一教训的第三次
   （前两次：`FacSecurity` 漏声明、`Mount*` 漏接线）。

共性：**缺了不报错，只是"少了东西"**。所以必须靠 ①`Requires` 声明（图先验）
②真内核端到端计数，两者缺一不可。另补 `kernelmod.FacToolReg` 别名。

### P5 最终实测

```
内核装配:  6 层 / 19 模块 / 0 panic（tool-reg 第 0 层，stage-host 第 3 层取它接线）
插件工具:  60 个经 SetToolRegistrar 全部注册成功
工具总数:  104（与拆分前一致）
工具执行:  plugin_list / skill_list 均经新登记簿跑通
```

---

## P6 · 判据重写（黑盒 / 面向接口）

**问题**：现有判据多处白盒 —— `TestChildAdminToolsAreRenderedNotInitRegistered` 直接
`os.ReadFile` + `strings.Contains`；`TestNoDuplicateToolNamesInRenderedTable` 查注册表内部。

**终态**：

- 判据只观测**外部可见事实**：`go list -deps` 的依赖闭包、公开接口行为、基座发出的 `CompletionRequest`。
- 不许读源码正则、不许查文件存在性。

**验收**：§13 判据表逐条通过，且每条都能指出它观测的**外部事实**是什么。

**状态：⏳ 大部分完成**（2026-11-25）

已从"读源码文本"改成"读编译期事实"（`reflect`）或"读装配产物"：

| 判据 | 原来 | 现在 |
|---|---|---|
| `TestHooksHasExactlyFourSlots` | 读 `hooks.go` 手切结构体字面量 | `reflect` 读字段集（并且修了它自己"注释说 4、代码写 3"的矛盾） |
| `TestRuntimeHooksSlotSet`（新增） | — | `reflect` 读 7 个槽位（文档写 4 个，过期三个月没人发现） |
| `TestSurfaceHasFiveAccessors` | 数 `surface.go` 里的 `func (a *Agent)` | `reflect` 查方法集存在性 + 禁名清单 |
| `TestBuiltinHandlersAreInstalled` | 正则钉 `mm.installBuiltinHandlers()` 那一行 | 装配后 `BuiltinTools()` 非 nil |
| `TestBuiltinHandlersCoverTheInterface` | 读源码比对 11 个方法名 | **删除**（它自己写着"少一个就编译不过"—— 编译期保证不需要测试） |
| `TestStatusProviderIsInjected` | 正则钉 `reg.SetStatusProvider(` | 装配后 `GetKernelStatus()` 有 AgentID/StartTime |
| `TestBaseDoesNotKnowAnyConcreteCapability` | 读 `agent.go` 找 `IsRealtime`/`agentIO.CapRT` | `reflect` 查 `AgentConfig` 字段 + 方法集 |

**保留的 3 处（没有黑盒等价物，已在代码里写明原因）**：

| 判据 | 为什么保留 |
|---|---|
| `TestSharedPackagesDoNotInterpretInterruptMarks` ② | 断言"基座没有 `Payload["priority"]` 字符串索引"。map 键访问在编译期不留痕迹，`reflect`/`go list -deps` 都看不见。① 的函数名检查已覆盖常见回退形态，② 只剩最隐蔽的一种。 |
| `TestSingleAgentRecordTable` | 断言"旧表字段不存在"。被检查的是不该存在的**私有字段**，只能读文本确认它真的没了。 |
| `TestAgentMainTypeIsConfigurable` | 断言装配点读了 `core.agent.main_type`。典型回退形态正是"注释写了一行"，① 只能用真实调用行区分。 |

**判据自我修正**（我写错的两条）：

1. `TestAssembledAgentHasEveryMountedHandle` —— 用 `newTypedAgent`（判据辅助，各测试按需挂面）当"真装配"，必然失败但失败不代表生产有问题。**删掉**，教训写进文件。
2. `TestSurfaceHasFiveAccessors` 最初把 `Provider`/`ProviderManager`/`InterruptPending`/`RoundsExecuted` 列进禁名 —— 前两个是装配点要用的、后两个是 `RuntimeHooks` 的正当槽位。判据不该固化过期文档。

---

## P7 · 文档与代码对齐

**问题**：`docs/zh/target-architecture.md` 多处过期（§3.2 方法清单、§4.2 文件布局、§5.4 仍写 `graph_open`、§13 缺新判据）。

**终态**：从代码导出重写，不凭记忆。§13 补本轮新增判据（工具表唯一出口 / 槽暴露范围 / rt 通道数量约束）。

**状态：✅ 完成**（2026-11-25）

| 节 | 原来 | 现在 |
|---|---|---|
| §3.2 方法清单 | 手写，列了**已删**的 `Scheduler`/`GraphDB`/`GraphMem`/`Publish`…，又漏了一半新方法 | **181 个导出方法**按调用方分四类（类型可见 / 装配点 / 内核执行体 / 判据探针），从 `go doc` 导出 |
| §3.3 槽位 | 写 `RuntimeHooks` 4 个 | **7 个**（补 `DrainTerminal`/`InterruptPending`/`RoundsExecuted`），并说明 `Hooks` 是 3 个 |
| §4.2 文件布局 | 手写，`mainagent/` 只列 15 项 | 实际 **59 个 .go + 6 个子包**，逐文件列出；补"不再存在的包"清单 |
| §13 判据 | 全部 `grep -c`，把注释与测试文件都算进去 | 统一 `chk()` 辅助（排除 `_test.go` 与行内注释），**逐条实跑验证 = 0** |

### §13 修掉的两条错误判据

1. **`grep "ToolsFor(registry.SideAny)" internal/agent/mainagent/ = 1`** ——
   这条要求**存在**一行代码，而那行代码正是重名的来源（槽工具已在 registry 表里，
   `RegistryToolDefs()` 渲染过，再拼一次 ⇒ `Tool names must be unique`）。
   新内核连「你好」都答不出来就是它。改成 `= 0` + 行为判据。

2. **`grep -c` 直接数注释** —— 基座大量注释在解释"为什么不要 X"，
   全部被算进去，5 条判据全是假报警。必须 `grep -v "_test.go:"` +
   `grep -vE ":[0-9]+:[[:space:]]*//"`（**不能加 `-h`**，否则丢掉文件名、
   测试文件那一步失效）。另记：`xargs grep -h` 那种两步写法会把筛掉的行捞回来。

### 一处同名不同物

`internal/sdk/memory.go` 的 `type DocMemoryAPI = pubsdk.DocMemoryAPI` 是**值类型别名**
（与 `Doc` 同源，表示一篇文档），不是被删掉的"插件记忆面接口"。判据查
`MemoryAPI|TextMemoryAPI` 不会命中它；已在代码里加注释防后人误改。

---

## P8 · 新旧内核行为对照（必须做，这是内部重构的验收标准）

**问题**：本轮所有改动**从未**做过新旧对照。只跑了自己的判据。

**终态**：同一份数据快照、同一份配置，分别跑：

- 旧内核：生产二进制（`-tags onnxruntime` 构建，88MB）
- 新内核：本轮构建（同 tag，89MB，自带 `depgraph.bin`）

对同一组输入，比对：

1. 空目录启动 ⇒ 自建 `config.db` 且写入默认值（行数一致）
2. 单轮对话（无工具）⇒ 回复文本
3. 单轮对话（有工具调用）⇒ 工具名清单、调用顺序、结果
4. **完整链路**：中断 → 拉消息 → 创建子 agent → 等子 agent 反馈 → 汇总回复
5. 重启恢复：实例表、上下文、子 agent 是否恢复

**验收**：逐项对比记录，任何差异都要能解释成"设计变更"而不是"回归"。

### P8 实测结果（2026-11-25）

对比基座：旧内核 = `/usr/local/bin/homed`（生产二进制的副本，`-tags onnxruntime`，88MB）；
新内核 = 本轮构建（同 tag，89MB，自带 `depgraph.bin`）。同一份数据快照 + 同一份模型源配置。

| 项 | 旧内核 | 新内核 | 判定 |
|---|---|---|---|
| 空目录启动 | 0 panic，11 张表，config 75 行 | 0 panic，11 张表，config 75 行 | ✅ 一致 |
| 唯一目录差异 | — | 多 `agents/`（主 agent 工作目录，内核派生） | ✅ 设计变更 |
| 单轮对话（无工具） | 「你好」 | 「你好」 | ✅ 一致 |
| 工具总数 | 107 | 105 | ✅ 可解释（实测 diff，见下） |
| 分类计数（output_ / stablemem_ / get_plugin） | 6 / 8 / 1 | 6 / 8 / 1 | ✅ 一致 |
| 子 agent 创建 | 成功 | 成功 | ✅ 一致 |
| 子 agent 产出回复 | 未产出 | 未产出 | ✅ **两边同形**（非本轮引入） |

**工具数 107 → 104 的完整解释**：管理子 agent 的原语收敛。

| | 工具 |
|---|---|
| 旧（5 个，实测消失） | `spawn_child` `child_result` `rt_children` `rt_transcript` `resident_agents` |
| 新（3 个，实测新增） | `admin_child` `admin_child_help` `admin_child_list` |

**107 − 5 + 3 = 105**（2026-11-26 用 mock `-dump-tools` 实测两边完整工具名清单，
逐名 diff 得出，不是估算）。

★ 更正：早先记的"104 / 消失 6 个含 `input_channels`"是错的 ——
`input_channels` 两边都在（主 agent 能查输入通道，`view=all/mine/unassigned/by_agent/detail` 五视图）。
差 1 的根因是把仍在的工具算进了消失集。

判据：`-dump-tools` 记录内核**真实发给 LLM 的 tools 数组**（模型实际能看到的集合），
比读代码统计工具注册更可信 —— 它顺带证明"注册了但没进 LLM 的"不存在。

**对照抓到、判据全部漏掉的两个真缺陷**（已修）：

1. **`output_send__*` 的 JSON Schema 非法**。从 `mainagent` 搬到基座时丢掉了 `toolDef` 的包装层，参数 map 被直接当成 `parameters` ⇒ 顶层只有 `oneOf`、没有 `type`/`properties` ⇒ 上游报
   `Invalid schema for function 'output_send__cli'` 并**拒绝整轮请求**（新内核连「你好」都答不出来，旧内核正常）。
   全部 50 个包的判据都是绿的 —— 这条只有真内核对照能抓到。

2. **新建驻留子的 `m.ctx` 恒为 nil**。我本轮把 `Restore` 从"启动流程的一部分"改成"内核对所有实例的独立回调"，于是新建实例不再经过那条顺带建 ctx 的路径（`RestoreContext` 只在 `context.json` **已存在**时才 `OpenContext()`）。后果：`prepareInputTask` 空指针 panic，被 recover 吞掉，子 `state=running` 但 `rounds` 永远 0。
   修法：ctx 装配归 `Initialize`（与主 agent 同一路口）——上下文是"跑起来就需要"，不是"恢复时才需要"。

**另有两条对照过程中被误判为回归、查实后是配置或环境问题**（记下来防重犯）：

- 两次「上下文超限」都是**我的数据副本缺 `core.llm.sources.<name>.context_window`**（回落到 32768，而工具表本身就撑爆），补上 600000 后两边一致。生产配的是 1048576。
- 「创建子 agent 失败 / 实例已存在」是**两个内核实例抢同一个数据目录**（`cli.sock` 冲突 + `instances.json` 复用）。
- 驻留子回复未产出这条，在**旧内核上同样成立**，不是本轮回归；旧内核日志反暴露它自己的问题：`inputch child/o1 owner main has no matching agent`（靠 fallback 兜住）。

**P8 未覆盖**：中断 → 拉消息 → 等待子反馈 → 汇总回复这条完整链路，只验到"子 agent 创建后能正常调度、不 panic、不丢输出"。子 agent 的实际回复产出两边都缺，属独立问题，需单开。

### ★ P8 收官：完整链路打通（2026-11-25 晚）

**子 agent 真的产出回复了**，证据（`s1/context.json`）：

```
input= '只回复两个字：收到'   response= '收到'
input= '用 admin_child 的 table 动作查 s1 的处理表…'  response= '我没有名为 admin_child 的工具…'
```

第二条证明它**持续在跑**（不是跑一轮就死）。

#### 修掉的 5 个真缺陷

| # | 缺陷 | 现场证据 |
|---|---|---|
| 1 | **恢复早于插件加载** | `划入 inputch cli: inputch 未注册` × 6，而 `[cli] unix socket listening` 在其后 |
| 2 | **恢复计数说谎** | 同一次循环里同时有 `restored 6` 和 6 条 `跳过` |
| 3 | **恢复后没起运行期** | `registry.Restore` 只做 construct+Initialize，漏 `StartInstance` ⇒ 实例 `state=running` 但循环从未启动 |
| 4 | **`data_dir` 空不响亮失败** | `core.daemon.data_dir` 空 ⇒ `WorkDirOf` 空 ⇒ resident 报「内核未分配工作目录」。且它**覆盖 `-data` 参数**（我几次"干净目录"测试其实都在用旧目录，日志里有一行 `data dir: 以数据库为准 → /tmp/kcmp/cmp-new`） |
| 5 | **resident 策略与驱动自相矛盾** | `task.go` 抄了主 agent 的让位分支（`PreemptGrantedFor() && CanSuspend()` → `outcomeSuspended`），而 `driver.go` 明写「本类型不挂起」、遇 `NextSuspended` 直接 `sched.Done(t)` **丢弃任务** ⇒ 有中断拿到抢占授权时回复被丢掉 |

第 5 条是最后一环，也是最隐蔽的：LLM 调用成功、StagePostAction 完成，
然后任务凭空消失（连日志都没有 —— `Done(t)` 不打日志）。

#### 修法

1. 恢复挂到 `events.EventToolsReady`（插件全部注册完毕的**唯一**信号），
   不再用 `KernelComplete`（那是"模块装配完成"，之后还有插件加载阶段）。
2. 计数互斥：`restore: N ok, M skipped`，且**一个事实只报一次**（原先是
   `instances.go` 与装配点各报一行，看起来像恢复了 12 个）。
3. 恢复路径补 `StartInstance`（与 `ActionCreate` 同一条：construct →
   Initialize → 面挂好 → Start）。
4. 记录"`data_dir` 会覆盖 `-data`"这件事（配置纪律，非代码缺陷）。
5. 删掉 resident 的让位分支；`RunTaskSteps`/`RunInputTask` 里若再出现
   suspended，改为**响亮失败**而不是静默丢任务。

#### 新增判据（防这 5 条回退）

| 判据 | 位置 | 观测什么 |
|---|---|---|
| `TestResidentNeverSuspends` | `resident/`（包内） | AST 扫 `RunTaskSteps`/`RunInputTask` 里**有没有返回** `outcomeSuspended`。本类型声明不挂起，一条都不许有 |
| `TestRestoreWaitsForPluginsReady` | `architecture/test/` | 装配点订阅 `Subscribe`、且**不用** `KernelComplete` |
| `TestRestoreIsNotStartedFromRuntimeStart` | 同上 | `StartMainRuntime` 里不许再调 `RestoreChildren`（那跑在插件加载前） |

★ 这三条都是**结构事实**判据（AST 扫符号），不是"跑一次抢占"的时序判据 ——
后者在 CI 上必然不稳，而它要防的东西（"本类型有一条丢任务的路径"）是结构性的。

#### 一个观测方法上的教训

被判据和真内核各抓到一次的缺陷，性质不同：
- 判据抓的是**结构**（符号在不在、依赖闭包、字段集）；
- 真内核抓的是**时序与装配**（谁先谁后、句柄挂没挂上）。

本轮的 5 条**全部**只有真内核能抓到。所以 P8 不是"补充验收"，它是唯一的
装配期验收手段。

### 子 agent「不产出回复」的追查结论（2026-11-25）

**新内核**：`q1` 每轮都能进 `stepPrepare`（`m.ctx.Len()` 1→3→5 稳定递增，
证明 ctx 修复生效、调度正常），但 `tool call loop start` 之后**再无任何日志**
—— 既无 LLM 响应、无错误、无 panic。

**卡点定位**：`main agent started, model=AUTO base=http://127.0.0.1:8081/v1 sources=1`。
即实际模型源是本机 `llmsproxy`（`core.llm.model=AUTO` 走 modulerouter 链），
而我对 `sources.deepseek` 注入的密钥**根本没被使用**。`llmsproxy` 需要认证
（`curl :8081/v1/models` 返回 401），于是子 agent 的 LLM 调用挂在那里。

⇒ **这条是数据副本的模型源配置问题，不是内核缺陷**。要在子 agent 上验证
LLM 往返，必须让副本走一条**认证可用**的源（把 `core.llm.model` 从 `AUTO`
改成显式 `deepseek` + 有效 api_key，或给 llmsproxy 配好凭证）。

**旧内核**：`o1` 连 `tool call loop start` 都没有，只有一个路由错误
（`inputch child/o1 owner main has no matching agent, input handled by fallback o1`）。
即旧内核的驻留子在**路由阶段**就断了，比新内核还早一步。

**顺带发现的一个真实风险（未修，需单独评估）**：
`cli/plugin.go:238` 的 `w.conn.Write(data)` **无超时、无错误处理**，而
`broadcast` 在 stage 路径上**同步**调用它。一个不读取的对端连接会卡死
整个 agentloop（`RunStage(StagePreAction)` 是同步调用的）。
这正是"类型的执行流被插件表现层阻塞"的形态 —— 与 `tool`/`stagehost` 耦合同源。

---

### ★ P6 收口：判据全仓零源码检查（2026-11-25 夜）

**结论**：`grep -rn "os.ReadFile|filepath.Walk" --include=*_test.go` 里
读 `.go` 源码做断言的**已经一条不剩**。剩下的 `os.ReadFile` 全部是
"读被测产物"（配置文件、落盘结果、媒体文件、delta 输出、SDK vendor 对照）。

#### 改写的判据（都变强了，不是变弱）

| 原判据 | 原做法 | 现在 |
|---|---|---|
| `TestChildAdminToolsAreRenderedNotInitRegistered` | 读 `tools_register.go` 找 `ChildAdminTools()` | 注册探针类型 ⇒ `admin_child` 的 `type` enum **立刻**含它（真跑过） |
| `TestSingleAgentRecordTable` | 扫 security 源码找 `outputsByAgent` / `principals.byID` | **两条行为判据**：删记录 ⇒ 收窄授权消失（`qq` 从拒变允）、子策略消失 |
| `TestMainAgentTypeIsConfigurable` | 读 `mod.go` 钉 `GetString("core.agent.main_type")` | 经 `registry` 查"同一张表能造不同 `TypeName`"，主 agent 无特例 |
| `TestSharedPackagesDoNotInterpretInterruptMarks` | 扫源码找 `func InterruptLevel(` + `Payload["priority"]` | `reflect` 查基座方法集无 `InterruptLevel`/`LevelOf`/`ParseInterruptLevel` |
| `TestMarkContractLivesInIO` | 扫 io 源码找 `"priority"` 字面量 | 只留行为：`IsReservedPayloadKey` |
| `TestGetKernelStatusDoesNotRegisterSections` | 读 `kernelstatus.go` 正则抓函数体 | 连读 5 次，段表 key 集合不变（真跑过） |
| `TestBaseSectionsRegisteredOnce` | 读 `agent.go` 找 `StatusSection{Key: "security"` | `Start()` 后读状态，三段都在 |
| `TestTypesDoNotReachKernelSourceTable` | `filepath.Walk` 四个类型目录找 `ProviderManager` 字面量 | `reflect` 查基座**无** `Provider`/`ProviderManager`/`SetProvider`（后门在基座，不在类型目录） |
| `TestTypeLoopsDoNotBorrowMainAgent` | 正则找 `func (m *M) SchedulerLoop\(\)` | `reflect` 查 `*resident.M`/`*rtchild.M` 方法集 |

#### 顺带修掉的真实缺陷

**基座暴露了三个裸 provider 句柄**（零生产调用，但类型随时能绕）：

```
Provider()          → 拿裸单源句柄 ⇒ 绕过候选链/回退/分类
ProviderManager()   → 拿内核源表 ⇒ 自己排源、自己判能力
SetProvider()       → 与 MountProviders 重复
```

全部删除。正当入口各留一处：装配用 `MountProviders` / `SetProviderSecretStore`，
运行期只用 `CompleteLLM` / `CompleteLLMNoRetry` / `StreamLLM`。

★ 原判据在**类型目录里找字符串**，而后门在**基座方法集**上 —— 这正是
"用文本当语义"会错过的形态：后门不需要类型 import 任何东西。

#### 死代码清理

- `readPkg` / `grepFiles` / `itoa`（唯一调用者被删后归零）

#### 方法论一条

黑盒改写**不是**"把断言换掉"，是把断言指向**真实的失败模式**。
本轮改写时抓到两次自己的理解错误：

1. 我以为"记录删除后 `cli` 应被拒"——实际语义是**空集合 = 未声明 = 完整授权**。
   可观测形态是**收窄消失**（`qq` 从拒变允），不是"全拒"。
2. 我以为 `readFile` 是死代码——它有调用方。

推断语义容易错，跑起来才知道。这也是"不许用文本替代结构事实"的另一个理由。

### ★ SDK 同步（v1.4.0）

`third_party/hologramagentsdk` 是独立仓（GitHub + gitcode 双远端），
本轮把两个目标特性的契约落了进去：

| 新增 | 内容 |
|---|---|
| `s.AgentTypes().Register(def)` | 内置插件登记**新 agent 类型**（含特化 agentloop） |
| `s.AgentTypes().Unregister(tn)` | 撤销（存活实例仍在 ⇒ 拒并列出 id） |
| `AgentTypeDef` | 中立契约：全是中立类型 + Go 回调（Construct/Admin/Help） |

两道闸：① `EventPolicy.Publishable`（静态表）② `IsBuiltinPlugin(publisher)`
（运行期事实 —— 载荷携带真 Go 函数值，跨进程插件结构上送不进）。

设施表同步收敛：删 `memory` / `textmem` / `docmem` / `knowledge`
（已迁出基座，是主 agent 的东西）。

提交 `be2e881`，tag `v1.4.0`，双远端已推送；主仓 `go.mod` 引用已升到 v1.4.0。

## ★ 类型注册：改回 eventbus 通道（2026-11-25 夜，已修）

### 我错在哪

我在 SDK 里把类型注册做成了**同步回调**（`be2e881`：`AgentTypes() →
SetAgentTypeRegistrar → 直接调内核组装器`），并且主仓那个注入点**零调用**——
于是插件的 `s.AgentTypes().Register` 永远拿到 `errAgentTypeUnavailable`。

更根本的错误：我改的是**架构形态**。用户 11-19 的裁定写在
`internal/kernelmod/agenttype/mod.go` 包头里，我读代码时看漏了：

> 「sdk 暴露出去的是抽象接口即插件只是把对应的回调与每个事件对应的处理函数
>   注册进去作为一个参数结构体传给 sdk 接口，**由 plghost 通过 eventbus 推到
>   内核，内核再按照契约组装**，而不是直接引用 agent 包」

### 正确形态（已实现）

```
插件   s.AgentTypes().Register(def)          ← def 是中立声明（全是回调 + 声明）
  ↓    registry.agentTypeRegistrarFor(name)  ← 绑定插件名（插件不能冒充别人）
plghost
  ↓    evBus.PublishAs({plugin, descriptor: def})
  ↓    EventBus "agent.type.register"
内核   agenttype.SubscribeTypeEvents         ← 内核模块自己订阅
  ↓    HandleRegisterEvent（isBuiltin 运行期校验 + 拒绝 map 载荷）
  ↓    Host.Assemble(pluginName, def) → registry.Register
表     唯一那张类型表
```

### 改动

| 位置 | 改动 |
|---|---|
| `internal/plugin/registry.go` | `agentTypeRegistrarFor` 闭包化插件名，返回**发事件**的两个闭包；删掉 `regAgentType`/`unregAgentType` 字段与 `SetAgentTypeRegistrar` |
| 同上 | 没有 `evBus` ⇒ 返回 nil（插件响亮失败）。**不留"退回直连"的旁路**——那会让装配出错时插件自认注册成功 |

### 为什么删掉那个 setter 是对的

它原本是"plghost 把组装器塞进注册表"的第二个注入点，而它**从来没被调用**。
改成"有 evBus 就能发"之后，**没有第二个能被忘掉的注入点** —— `SetEventBus`
本来就在 `kernelmod/stagehost` 装配，且早于插件加载。

★ 这是"凡有 `Set*` 必须有一行调用"那条教训的另一面：
**能砍掉的注入点比记得住的注入点更可靠**。

### 外部插件为什么结构上拿不到

`internal/plugin/proc_core.go` 的 `procCore` 实现 `proc.CoreSDK`，
而 `CoreSDK` 的方法集注释写明「**刻意只包含外部插件应得的能力**」——
里面没有 `AgentTypes`。载荷要携带真 Go 函数值，跨进程递不进。
两档 SDK，没有第三档。

### 现状

能力已就绪、**尚无内置插件使用**（`grep "AgentTypes()" internal/plugins/` = 0）。
这是"能用还没人用"，不是缺陷。

## ★ 工具层三个阶段接通内核执行链（2026-11-26，已修）

### 修之前的状态（实测）

| 阶段 | 之前 |
|---|---|
| `before_toolcall` | **零触发点**。SDK 常量在、插件注册了 handler、但全仓没有一处 `RunStage(StageBeforeToolcall)` |
| `after_toolcall` | 同上 |
| `on_toolcall` | 不存在 |

`stagekernel.go` 还有一段把 `LayerTool` 直接 `return false`（"内核驱动 ⇒ 基座拒绝"），
把"触发点在内核"误读成"其他层不参与"。

### 修后的形态

```
类型 agentloop ──RunToolBatch(批请求)──▶ 基座（转发）──▶ 内核执行链 toolexec
                                                          ├─ on_toolcall
                                                          ├─ before_toolcall
                                                          ├─ 执行（路由/授权/并发/超时/清洗）
                                                          └─ after_toolcall
类型 agentloop ◀──同序结果── 基座
```

| 阶段 | 契约 | 触发点 |
|---|---|---|
| `on_toolcall`（新增） | 传「正在执行的工具 + **最终参数**」；可设 `Response` 拦下、可改参 | `runOne` 执行前 |
| `before_toolcall` | 执行前最后一道（历史契约，插件依赖） | 同上，on_toolcall 之后 |
| `after_toolcall` | 脱敏/改写 `ToolResults[0].Result` | 执行后，结果成形再交出 |

### 一条被我搞错、必须记住的语义

**stage 是处理接口，不是事件。**

它的返回值决定后续走向：

	ctx.Response 非空          ⇒ 拦下（不执行 / 替换结果）
	ctx.ToolCalls[0].Arguments ⇒ 已改写，用新参数执行
	ctx.ToolResults[0].Result  ⇒ 已改写，用新结果

我第一版写成 `PushToolStage(...)`（发一次、不看返回值）——那是**事件总线**语义，
把这些全丢了。正确形态是 `RunToolStage(...) (bool, *StageContext)`。

### 并发路径

`runBatch` 的串行与并发两条路共用 `runOne`，三个阶段都在 `runOne` 里，
每次调用新建一份 `StageContext` ⇒ 并发批里每个工具各有一份，不串。
（与既有 `ToolCalls[i]` 每工具一份的设计同。）

### 顺带修掉的真缺陷：pluginhost 断线

	[plugin-host] WARNING: facility "stagehost" 未实现 sdk.ToolSource
	              —— 插件工具将不可见

这不是偶发告警，是 stagehost 拆分（阶段管道 / 工具登记簿）后**漏改的接线**：
`FacStageHost` 现在只剩 `kit.StageHostType`（RegisterStage/RunStage），
不再有 `GetToolDefs/ToolDef/ExecuteTool`。插件工具表因此恒空。
已改接 `FacToolReg`（`kit.ToolRegistry`，它满足 `sdk.ToolSource`）。

### 清理

`EventToolCall` 常量删除 —— 它**零发布者**（全仓 grep 只有订阅方），
订阅者收的永远是空。cli / webui 改走 `StageOnToolcall`。
webui 的 `subTypes` 去掉 `"tool_call"`。

### 验证

真内核（`-tags onnxruntime`，89MB）实测：

	[toolexec] stage on_toolcall done for input_channels (denied=false)

cli 侧收到并广播；`eventbus` 那条老路径已断。`go build`/`vet`/`gofmt`/`go test ./...` 全绿 51 包。

## ★ 工具阶段对照实验（2026-11-26，新旧内核）

同一份配置快照、同一句话（"call the input_channels tool with view=all"），
抓客户端收到的**帧序列**。

### 结果

| 阶段 | 旧内核（生产二进制 11-16） | 新内核 | 判定 |
|---|---|---|---|
| `on_input` | ✅ | ✅ | 一致 |
| `pre_action` | ✅ | ✅ | 一致 |
| `post_action` | ✅ ×2 | ✅ ×2 | 一致 |
| `before_toolcall` | ✅ | ✅ | 一致 |
| `after_toolcall` | ✅ | ✅ | 一致 |
| `on_toolcall` | — | ✅ | **新增**（预期） |
| `before_output` | ✅ | ✅ | 一致 |
| `after_output` | ✅ | ✅ | 一致 |

**8 个阶段序列逐项一致**，新内核多一个 `on_toolcall`。

### tool_call 帧的载荷差异（设计变更，不是回归）

	旧： {"type":"tool_call", "result":"<执行完的结果>"}
	新： {"type":"tool_call", "phase":"on_toolcall", "tool":"input_channels", "args":{"view":"all"}}

旧的是**执行后**的回执（且只在 EventToolCall 事件有人发布时才有）；
新的是**执行前**的宣告（工具名 + 最终参数）。后者让"正在执行什么"可观测，
参数也可见 —— 与 `on_toolcall` 的契约一致。

### 对照过程中抓到的真回归（已修）

**cli 少收四个阶段**：`on_input` / `post_action` / `after_toolcall` / `after_output`。

根因不是内核没触发（内核侧 `RunStage` 六处都在调），而是 **cli 的迁移不完整**：

	旧：cli 订阅总线 `EventStage` ⇒ 天然拿到**全部**阶段
	新：`EventStage` 已删（阶段由各插件在自己的 handler 里推）
	    cli 只注册了 pre_action / before_toolcall / before_output 三个

补成七个后与旧内核逐项一致。★ 教训：删一条"统一广播"的老路径时，
要数清每个订阅方**原本拿到几项**，逐项补齐 —— 否则少掉的那几项是静默的。

（webui 不受影响：它在旧内核里本来就只注册三个阶段，覆盖面相同。）

## ★ mock LLM + 压力/并发/多 agent 全流程验证（2026-11-26）

### 为什么要 mock LLM

真模型不能做压力/竞态测试：不确定、慢、外部依赖、花钱。而工具执行链、
多 agent 并发、中断抢占这些路径**必须**在可控输入下反复打。

`cmd/mockllm` 是**按请求内容应答**的 OpenAI 兼容源（直接替换 LLM 源，
内核完全不知道对面是假的）。它在**不发生任何真实 LLM 调用**的前提下
驱动整条内核链路。

### ★ 写 mock 判据最关键的发现：内核真实的对话结构

我在这里连错四版判据，根因是**猜 role 顺序**。`-dump` 抓到真相：

	[00] system    (人格/提示词)
	[01] user      (用户输入)
	[02] user      (同一条，内核另加一份)
	[03] system    "Current input source: cli; default output channel: cli."
	[04] assistant tool_calls=input_channels  ← 我们（mock）刚返回的
	[05] tool      (工具结果)
	[06] user      "请根据以上工具结果继续。"   ← **内核自己加的**

两个致命细节：

1. **`[06]` 是内核追加的续跑提示**。"最后一条是 user ⇒ 新一轮"的判据必错 ——
   它会把"工具回来了"误判成"新指令"，于是重复调工具。
2. **新一轮请求里，上一轮的 tool 结果仍在历史中**。所以"有 tool 消息
   ⇒ 工具已返回"也错 —— 那是**上一轮**的。

最终判据（三次踩坑后的定论）：

	toolReturned := 最后一条 tool 存在
	              && 最后一条**真用户输入**（跳过内核 nudge）在它之前

反例要能区分：上一轮结果在前、新一轮输入在后 ⇒ 是新的一轮，必须重新调。

### 全流程实测（真内核 + 真插件 + mock 源）

| 轮次 | 输入 | mock 决策 | 内核行为 | 结果 |
|---|---|---|---|---|
| 1 | 查一下通道 | 调 `input_channels` | 工具执行 → 结果回传 | ✅ 收尾「做完了。」 |
| 2 | 建子 | 调 `admin_child` | 创建驻留子 | ✅ `agents/resident/r1` 出现 |
| 3 | 派活 | `admin_child` send | 注入 r1 | ✅ r1 产出「收到。」 |

### 压力 / 并发实测

	mock 延迟 800ms，10 个客户端并发（内容各异）

| 指标 | 实测 | 说明 |
|---|---|---|
| 客户端成功率 | 10/10 | 全部拿到 response |
| mock 收到请求 | 20 | 10 × 2 轮（调工具 + 收尾），无丢失 |
| mock 并发峰值 | 2 | 与 `preemptPromotionCap = 2` 一致 |
| 响应时长 | 成对出现（1615/1616/1617ms 各 ×2） | **真并行**，不是串行叠加 |
| 输入去重丢弃 | 0 | 内容各异时不误杀 |

### ★ 压测抓到的真缺陷（已修）

**子 agent 的工具执行设施恒为 nil**：

	[resident:r3] tool admin_child result:
	  工具执行设施未装配（kernelapi.FacToolExec 缺失）：本次调用未执行

装配点只给**根实例**调了一次 `SetToolExec`，而子实例由实例管理器造、
没有那一次调用。压测现场：三个驻留子被派活后 **9 次工具调用全部未执行**，
而主 agent 一切正常 —— 症状是"子 agent 看起来在工作、实际什么工具都调不动"。

修法：`toolExecutor()` 未注入时向**内核按具名设施取**（`FacToolExec`），
与 `ToolRegistryOf` / `StageHostOf` 同一形态。设施在内核里是**一份**
（无状态纯逻辑，宿主随 BatchOpts 传入），各实例按名取不矛盾。

修复后复测：同样流程 **0 次未装配告警**，r1 正常起 tool call loop、产出回复。

### mock 的能力（`cmd/mockllm`）

	-script <rules.json>   按关键词规则决定调什么工具
	-dump <file>           把内核真实发出的对话结构落盘（写判据必备）
	-delay <dur>           固定延迟（测超时/取消/并发重叠）
	-fail-rate <0~1>       按比例 500（测重试/回退/错误分类）
	/stats                 total / active / max_concurrent

## ★★ 真缺陷：`agent.Start()` 被装配层与运行期各调一次（2026-11-26 抓到并修）

### 怎么发现的

新旧内核冷启动日志对照时，新内核多出**旧内核没有的**三条告警：

	[agent] status section "security" re-registered (old payload type func() interface {})
	[agent] status section "runtime"  re-registered (...)
	[agent] status section "llm"      re-registered (...)

`statussection.go` 的注释本就写着"同名不同来源意味着装配点写错了" ——
这不是噪声，是装配错误的自我举报。

### 定位（codegraph）

	RegisterStatusSection ← Start(agent.go:626)
	Start                 ← registry.StartInstance(registry.go:292)
	StartInstance         ← buildAgent(kernelmod/agent/mod.go:132)
	                      ← startRuntime → agentStarter()（cmd/homed/main.go:322）

**两个装配点都在启动同一个实例**：`buildAgent`（装配层，layer 4）与
`startRuntime`（运行期起点）各调一次。

### 三处真实损害（真内核日志实测）

	[main:main] main started          ← 装配层，此时 kernelloop 还没建
	[kernelloop] started
	[main:main] main started          ← 运行期，这次才登记输入投递口

1. **类型运行期跑两遍** —— `StartMainRuntime` 里 `go m.SchedulerLoop()`
   **没有幂等守卫** ⇒ 同一主 agent **两个调度循环并发**。
2. 第一次的 `RegisterInputSink` **静默失效**（`kernelloop.Current()` 还是 nil）——
   `Start()` 里那句 `if l := ...; l != nil` 让"没起来"与"不需要"长得一样。
3. 三个内核状态段被注册两遍。

### 为什么"压测并发峰值 2"当时被我误读

上一轮压测测到 `mock max_concurrent=2`、响应时长成对（1615/1616/1617ms 各 ×2），
我把它解释成"`preemptPromotionCap = 2` 的抢占晋升"。

**那个解释是错的**：并发来源是双调度循环，与抢占无关。

### 修法（根因 + 防守，两层）

**根因**：删掉装配层的 `agentRegistry.StartInstance(agent)` ——
`runtime.go` 的注释本就写明「装配期只 Instantiate（造实例），不启动」，
是装配层违背了这条。

**防守**：`Agent.Start()` 自身加 `sync.Once`。理由是类型侧的
`hooks.Runtime.Start` 里普遍写 `go ...Loop()` 且**没有幂等守卫** ——
要求每个类型各自记得写一遍，正是本仓反复栽的"改一处漏一处"。
基座提供"只生效一次"的语义，类型就不必知道起两次会怎样。

★ 为什么两层都要：只删装配点，下次谁再"顺手加一行启动"就复发；
只加守卫，装配层的错误调用被静默吞掉（`main started` 日志仍打两次，
排障时看不出"有人调早了"）。

### 修复后实测

| 指标 | 修复前 | 修复后 |
|---|---|---|
| `main started` | 2 次 | **1 次** |
| `re-registered` 告警 | 3 条 | **0 条** |
| mock 并发峰值 | 2 | **1** |
| 10 客户端并发成功率 | 10/10 | **10/10** |
| mock 收到请求 | 20 | **20**（零丢失） |
| 工具集 | 105 | **105**（不变） |

功能不退化，而"同一 agent 两个调度循环"这个隐患消失。

### 判据（`internal/architecture/test/start_idempotent_test.go`）

| 判据 | 盯的事实 |
|---|---|
| `TestStartIsIdempotent` | `Start()` 调 3 次 ⇒ 类型运行期 hook 只跑 **1** 次（用探针计次） |
| `TestStartStillRegistersBaseSectionsOnce` | once 守卫**不**削弱副作用：Start 后 security/runtime/llm 三段都在 |

两条都做了**变异验证**：去掉 `startOnce` ⇒ 第一条红（"启动 3 次"），
第二条仍绿 —— 证明它们各自只钉一件事。

★ 我最初写的那版判据（"装配后状态面不含基座三段"）**变异验证不过**：
把 `StartInstance` 加回去它照样绿。原因是它只调 `agent.New()`，
压根没走 `buildAgent` 那条真实装配路径 —— 属于"看着像判据、其实什么都没测"。
已删除。

### 教训

**告警日志不能当噪声读**。这条 `re-registered` 在旧内核里根本不存在，
新内核却每次启动都打三条 —— 我当时先按"无害重复注册"跳过，绕了一圈才回来查。
装配期的自我举报是**最便宜的真缺陷信号**，比压测更早、更准。

**我自己写的判据必须变异验证过**。前两版（靠 grep 装配源码、只调 `agent.New()`）
在变异下都是绿的，等于没测。变异验证是唯一能证明"判据真的在盯那件事"的手段 ——
本轮已对所有新判据逐条做过。

## ★★ 真缺陷：软重启**永远不可能成功**（2026-11-26 抓到并修）

### 怎么发现的

修完 `Start()` 双启动后，回头验"软重启仍正常"（`startOnce` 会不会挡住合法重启）。
结果撞上：

	admin_child 失败：instances: 实例 "r1" 没有创建参数快照（无法重建）

而 r1 明明**刚创建成功、且能正常干活**。

### 根因（两处叠加，各自"看起来都对"）

	registry.restartChild：
	  DestroyChild(id) → 末尾 m.Forget(id)   ← 创建参数快照被删（这一步本身正确）
	  RecreateChild(type, id) → 读快照      ← 已经不在了

`DestroyChild` 末尾 `Forget` 是**正确的**（被销毁的实例不该在重启后被恢复）；
`RecreateChild` 读记录表也是**正确的**。但两者按这个次序串起来，
**软重启永远不可能成功** —— 而它是"主 agent 跑飞时唯一的止血手段"。

报错指向"没有快照"，看起来像记录没写，实际是**记录刚被销毁路径删掉**。

### 修法：把软重启当成一个原子语义

- `restartChild` 不再自己拆成"先销毁再重建"，整个动作委托宿主 `RecreateChild`
- `InstanceManager.RecreateChild` 内部完成 **快照 → 销毁 → 用快照重建**
- 快照在销毁**之前**取出（销毁链的 Forget 属预期，不再影响重建）

"先备份再销毁"这种次序要求调用方记住 —— 那正是会忘的形态，所以收进管理器。

### 顺带修掉的第二处静默

`resident/type.go` 与 `rtchild/type.go` 创建后记录参数用的是
`m.A.Instances()`（**只读裸取**），而 `persist.go` 用的是
`EnsureInstanceManager()`（懒初始化）。两者差一个 nil：

- `Instances()` 在管理器尚未挂上时返回 nil
- 裸取 + `if im != nil` 让"没记住"与"不需要记"长得一样

实测症状：`instances.json` 里 `"instances": null`，子建成了但没记录。
改成 `EnsureInstanceManager()` 后记录正常写入（`Forget` 调用次数 0，
文件里有完整 `arg` 与 `work_dir`）。

### 修复后实测

| 步骤 | 结果 |
|---|---|
| 建子 | `已创建驻留子: r1`，`instances.json` 有完整记录 |
| 软重启 r1 | `已创建驻留子: r1`（重建，非报错） |
| 重建后派活 | ✅ r1 产出「收到。」 |
| `lifecycle` | `running` |

### 判据（`internal/kernelmod/agenttype/test/soft_restart_contract_test.go`）

`TestSoftRestartPreservesInstance`：建子 → `registry.Dispatch(action=restart)` →
两者都成功且实例仍在。用真实 `resident` 类型（`Construct` 是私有字段，
自造类型要绕过注册面，测的就不是生产路径了）。

**变异验证通过**：把 `restartChild` 改回"先销毁再重建"，
判据准确红在 `软重启失败: instances: 实例 "sr1" 没有创建参数快照（无法重建）`。

★ 写这条判据时我自己先被 Skip 骗了两次：第一次 `resident` 未注册（判据环境缺
匿名导入）、第二次 root 缺 `data_dir`（内核据此分配工作目录）。
两次都是 `t.Skip` —— **跳过的判据等于没测**。改成在这两个前置不成立时
直接 `t.Fatal`（"判据环境坏了，不是被测代码的问题"）。

### 教训

**两个各自正确的步骤串起来可能是错的**。`DestroyChild` 的 `Forget` 对、
`RecreateChild` 的读表也对，但组合语义是"永远失败"。
判据必须钉**组合行为**（"建子 → 软重启 → 还能干活"），
而不是分别钉两个函数。

## 未完成清单（按优先级）

| # | 内容 | 为什么不能省 |
|---|---|---|
| 1 | **旧内核同链路对照** | 新内核已通（`response='收到'`）。旧内核在该链路上更早就断：`inputch child/o1 owner main has no matching agent`（路由错误，靠 fallback 兜住）。若要判"新旧一致"，需重跑旧内核。 |
| 2 | **重启恢复完整验收** | 实例表 + 上下文 + 子 agent 三样都恢复。时序判据已在（`TestRestoreWaitsForPluginsReady`），但端到端只验到"6 子实例恢复且能回复"（`restore: N ok, M skipped`），未验"重启后仍在跑旧任务"。 |
| 3 | `cli/plugin.go:238` 的 `w.conn.Write` 无超时 | `broadcast` 在 stage 路径同步调 ⇒ 一个不读取的对端会卡死整个 agentloop。需单独评估。 |

---

## 施工顺序与理由

```
P0 → P1 → P2 → P3(已完成) → P4 → P6 → P8 → P5 → P7
```

- **P0 最先**：现状错着，后面都在错的地基上。
- **P1/P2 一起做**：槽暴露范围本身就是"差异来自声明"的落地。
- **P4 独立**：rt 输出通道，与工具表无关，可以先做也可以最后做。
- **P6 前提是 P0–P4 定形**：判据要钉终态，先改判据会反复返工。
- **P8 紧跟 P6**：判据全绿后立刻做新旧对照，否则判据可能"自证"。
- **P5 最后**：模块拆分面最大，且它不改变外部行为（P8 已锁定行为后做更安全）。
- **P7 收尾**：从最终代码导出。
