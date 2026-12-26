[English](../en/ARCHITECTURE.md) | **中文**

# HologramAgent 架构

> 本文是**随内核分发**的架构说明，描述当前代码（内核 1.4.0 / SDK 1.4.0）。
> 开发视角的固证实测与取数命令见仓库根 `ARCHITECTURE.md`；设计意图与历史决策见仓库
> `docs/zh/`（其中的代码路径引用多为当时的样子）。

## 一、内核装配：19 个模块 / 9 层

内核不是「从上到下 init 一遍」的单体启动序列，而是**声明式依赖图**：

```text
internal/kernelmod/          模块注册表（core.go） + 设施名（facilities.go）
  agent/ bootstrapargs/ config/ configsnapshot/ device/ kernelbus/ llm/
  logging/ lua/ migration/ multimodal/ onnx/ pluginhost/ security/ skill/ sudo/
  supervisor/ tracker/ update/   ← 每个模块一个独立目录
internal/kernelmod/all/      唯一的空白 import 清单（加模块 = 加一行）
```

模块只声明 `Requires()`（我需要哪些设施已就绪）与 `Provides()`（我产出哪些设施），
顺序由编译期依赖图推导。**当前真实分层**（`go run ./cmd/homed-depgraph -print`）：

```text
第 0 层  bootstrap-args · kernel-bus
第 1 层  config
第 2 层  logging · security · skill · sudo · update
第 3 层  config-snapshot
第 4 层  lua · migration · multimodal · onnx-parser · supervisor · tracker
第 5 层  llm
第 6 层  plugin-host        ← plghost 的创建者（插件/授权/工具/阶段/提示词段）
第 7 层  device             ← 工具数据面唯一内化层（IOManager 的主人）
第 8 层  agent              ← 基座 + 五种类型 + 实例记录表
```

- `homed-depgraph` 在**编译期**算分层，产出 `depgraph.bin` 并把 digest 通过
  `-ldflags -X ...EmbeddedGraphHash` 注入二进制；运行期先比对摘要再按图装配，
  图损坏或摘要不符拒绝启动。
- 声明 `Provides` 而未实际 `ks.Provide` 会在编译期被 AST 对账拦下；公开 SDK 声明的
  `Facility*` 必须在内核侧有同名设施（CI 门禁对账）。
- 设施名（`config` / `kernel-io` / `memory.embedder` / `llm` / `onnx` / `stagehost` /
  `tool.reg` / `promptsec` / `plugin.registry` / `agent` / `security` / `device` / `skill` / `sudo` …）
  是插件 `requires_facilities` 契约，拼错会导致插件永不启动，因此放进 SDK 常量。

## 二、真实事实与虚拟化

**真实事实只有一份，各归其主**：

| 事实 | 所有者 | 落盘 |
| --- | --- | --- |
| 插件表 / 工具表 / 阶段管道 / 提示词段 / 插件授权 | `plugin.Registry`（plghost） | `plugins/grants.json` |
| 设备表 / 入站通道登记表 / 执行链 / 输出与工具授权表 / IOManager | `kernelmod/device` | `channels/registry.json` |
| skill 事实表 + 全部文件写入 | `kernelmod/skill`（`internal/skill`） | `<data_dir>/skills/`、`skill_state.json` |
| sudo 触发项/每实例 sudo 栈/请求与票据/审计 | `kernelmod/sudo`（`internal/sudo`） | 进程内状态 + 日志审计（模式/启用项/超时在配置库） |
| agent 实例记录（身份/父/Arg/WorkDir） | `agent` 模块记录表 | `agents/instances.json` |
| 安全基线 / 档位 / 主体策略 / 每实例 scope | `security.Runtime` | `variables.json`、配置库 |

**每个 agent 实例看到的是按它的 agentID 算定的虚拟视图**：

```text
真实事实（唯一）
 ├ plghost   → VirtualPlugins(agentID,writable) → 虚拟插件管理器（可见性 / 写门禁）
 ├ device    → VirtualDevice(agentID,isChild)   → DeviceFace（基座唯一持有的面）
 │   ├ IOManager → VirtualIO(agentID,seeAll)    → IOView（设备/通道/入站过滤 + 执行前授权闸）
 │   ├ StageHost → VirtualStageHost(agentID)    → 阶段 handler 按实例插件表过滤
 │   └ skill 事实 + 授权表 → SkillViewFor(agentID) → DeviceFace.SkillView() / Agent.SkillView()
 │       （可见性 + 写门禁；提示词技能索引经基座 SkillView 生成）
 └ security  → ForAgent(agentID,isChild)        → AgentScope（轮次档位/主体判定）
```

三条纪律：① real 是唯一事实，视图只持指针；② 视图可算定的表在实例化时算一次，
判定类查询实时查表；③ 事实层一行不改。

**装配与失效**：

- 所有实例（根、resident、rtchild、worker、插件类型）都在 `MountSurface` 一处挂面并订阅
  `EventDevicesChanged`；订阅后立刻重拉一次，补订阅前的间隙；`Stop` 时退订。
- plghost 事实变化 → `EventPluginsChanged` → device 先 `SyncChannels()`（经虚拟插件管理器拉
  通道声明，建/摘 IOManager 投影）再按受影响 `agent_id` 逐条发 `EventDevicesChanged` →
  基座只处理自己的 `agent_id`，重挂 `a.deviceFace` 并重算三张表。
- 通道归属变化由 `ChannelRegistry.SetOnChange` 钩子**先落盘、后通知**（启动期恢复完成前
  拒绝落盘，防覆盖上一进程数据）；`DeclareOutputs/DeclareToolGrant/DeclareSkillGrant`
  写表后补发定向通知。
- 写面门禁：通道划分/注销/恢复要求目标是自己或自己的子（按 `AgentIndex.ParentOf`）；
  插件写面要求 `writable` + `visible`；skill 写面要求根实例且目标在本实例可见范围内。

## 三、Agent 运行时

五种内置类型（只经 `registry.Register` 登记类型，不注册进模块图）：

| 类型 | 定位 | 上下文管理 |
| --- | --- | --- |
| `mainagent` | 主 agent（可替换 `core.agent.main_type`） | `ctx/` 相关性裁剪 + 冷上下文 + 图记忆 |
| `resident` | 驻留子（长期并行执行体） | `resident/ctx/`（整窗不裁，撞窗上报父处理） |
| `rtchild` | 实时子（通话场景） | rt 窗口 |
| `worker` | 一次性工作式子 | `ContextNone` + `MemoryNone`（类型固有禁用：admin_child/plgreload/output_send__*/skillmgr 写工具；结果用 `admin_child(type="worker", action="result")` 查询，完成后自动退役） |
| `safemode` | 安全模式受限根实例（主 agent 连续崩溃超限后拉起） | 受限最小面 |

**九个阶段钩子**（四层）：

| 层 | 阶段 | 时机 | 插件可做 |
| --- | --- | --- | --- |
| Input | `on_input` | 消息到达 | 黑名单/限流/短路回复 |
| LLM | `pre_action` | 上下文就绪，调 LLM 前 | 注入外部数据 |
| LLM | `post_action` | LLM 返回文本与工具调用 | 敏感词过滤/强制改向 |
| LLM | `on_llm_call` | LLM 请求发出前 | 改请求、审计 |
| Tool | `on_toolcall` | 工具调用受理 | 拦断、改参 |
| Tool | `before_toolcall` | 单个工具执行前 | 审计、拒绝、改参 |
| Tool | `after_toolcall` | 单个工具执行完 | 脱敏、排序 |
| Output | `before_output` | 最终文本就绪 | 格式适配 |
| Output | `after_output` | 已发送 | 统计 |

内循环：`post_action → [before_toolcall → 执行 → after_toolcall] → post_action`；
退出条件：模型不再调工具、全部被拒、或达到上限。Tool 层阶段由内核执行链驱动（
`RunKernelDrivenStage`），类型/agentloop 不得自行触发。

**调度与中断**：调度器在 `mainagent/sched` / `resident/sched`；四级中断
（L1 排队 / L2 协作 / L3 交互 / L4 立即打断），外部插件声明 L4 会被夹到 L3；支持抢占、
挂起/恢复与停止；中断栈有结构上界。

**工具执行链**（`kernelmod/device/toolexec_*`）：参数可用性 → 工具授权闸（六档 + 类型固有
禁用）→ 工具安全闸（security）→ 路径/网络闸（按 `PathArgs`/`NetworkArgs` 声明）→ 超时与
取消 → 路由（内核注册表 → 插件工具 → IO/设备）→ 脱敏与内容审查。

## 四、上下文与三层记忆

三层是同一批**记忆块**的三层持有关系：块是唯一载体（文本正文、媒体字节都在块里），
层间移动是**迁移**（块 ID/向量不变，只换持有层），不复制、无引用计数。

- **L1 Context**：事件进入窗口时算两套向量（稠密向量 + 媒体/冷上下文共用同一空间；
  词向量 TF-IDF 作退路）。裁剪时按当前输入给历史事件打分，保留 topK，最近 N 条不参与打分
  直接保留；N 默认 10，并受预算约束 `min(配置值, ContextTokens / 单条平均 token)`。
- **L2 Cold Context**：与 L1 同构（事件 + 块），被裁事件连同其媒体块下沉；取回
  `coldcontext_query` 先 `Peek` 确认再 `Remove` 源副本，按原始时间戳插回 L1 时序；
  冷化条件 `≤2 次访问且 72h 未读`，随后蒸馏。
- **L3 Stable Memory**：SQLite 图（三元组；节点即块），BFS 遍历召回，蒸馏管道从 L2/对话
  提取三元组写入；块在任一层只有一个持有者。
- **向量空间**：主路径统一多模态空间 `FacEmbedder`（`providers/chineseclip` 默认，
  可选 `qwen3vl` / 外部 provider，经 `pkg/embedding` SPI 注册）；文本与图片同空间、
  同指纹，跨指纹不混算；TF-IDF 为文本回退（`internal/tfidf`）。
- **媒体**：内容寻址（digest 寻址，元数据 SQLite + blob 分桶磁盘），块自带多模态向量，
  一等记忆节点。
- **场面**：五特征（通道 1.0 / 对话对象 1.0 / 工具 0.8 / 话题 0.4 / 时段 0.2），
  同指纹出现两次才建场面（`minSceneEvidence=2`），归属阈值 0.5、唤起阈值 0.35；
  重现强度 +1，久不重现按半衰期衰减。入口两个：插件在注入点声明（如
  `chan:qq/peer:group_1`，只从键解析特征）或指纹自行聚类。
- **其他**：`internal/colddoc`（冷文档）、`internal/agent/mainagent/textmem`（原始文本日志）、
  `internal/agent/mainagent/memory/graph.go`（图记忆）、`scene_emerge.go`。

## 五、技能（skill）系统

内核 `skill` 模块（第 2 层，`FacSkills`）持有唯一事实表并执行**全部文件写入**；
`skillmgr` 是 9 个 `skill_*` 工具的薄壳（只读章节解析 + 调内核 `SkillAPI`），
同时**承担 skill 操作授权载体**：实例能否 load/unload/create/install/export 由该实例的
插件/工具授权决定；子实例（worker/resident/rt/plugin agent type）默认不渲染 skillmgr 写工具，
只保留 `skill_list` / `skill_info` 只读子集。

| 类别 | 来源 / 归属 | 加载与卸载 | 可见性 |
| --- | --- | --- | --- |
| kernel（6 条） | `internal/skill/builtin/` 内嵌 | 启动落盘 `<data_dir>/skills/`（`.builtin-sha256` stamp 保留用户修改）；恒激活、不可卸载 | 恒可见 |
| plugin | owner=插件名 | 内置插件实现 `SkillDeclProvider`（`BuiltinSkills()`），由内核在 `loadOne`/`LoadSkipping` 后**主动拉取**；磁盘插件包由内核扫 `<pluginDir>/skill/*`；卸载/停用由 plghost 统一 `RemoveOwner` | 来源插件在本实例插件表可见（device 统一授权表）且未被 `deny_skills` 命中 |
| global | `<data_dir>/skills/` 无归属条目 | 启动扫描进可用池；`skill_load` 重读；create/install/export/unload 由内核写文件 | `allowed_skills` / `add_skills` / `deny_skills` 三档选择（未声明=不裁剪） |

- 插件注册：公开 SDK `PluginSDK.Skills()`（`SkillAPI`）；`Register/RegisterPath/Unregister`
  的 owner 由内核绑定插件名；调用面（List/Get/Reload/Unload/SetEnabled/Create/Install/Export）
  以 `callerAgent` 身份走实例虚拟视图。外部 proc 插件在工具回调里用 `sdk.CallerAgent(args)`
  取调用方；内核校验其必须来自当前活动的工具调用（防伪造）；Lua 插件同样校验。
- 索引：基座 `Agent.PromptSections()` 从本实例虚拟 skill 视图合成 `kernel.skills` 段
  （Order 100）；不再由插件分段声明 `SourcePlugins`。
- 解析复用 `internal/plugin.LoadSKILL` / `ParseSKILLContent`；状态持久化
  `<data_dir>/skill_state.json`（disabled 名单）。

## 五（补）、sudo 授权

内核 `sudo` 模块（`kernelmod/sudo` + `internal/sudo`，`FacSudo`，第 2 层）统一管理
需要额外授权的高危操作，插件不自行发放权限：

- **配置**：`core.sudo.mode`（`full` 完整 / `observe` 观察只记录 / `auth` 授权模式，默认 `full`）；
  `core.sudo.enabled_items` 按 `<plugin>.<item>`（尾部 `*`）单项启用，默认空不启用；
  `core.sudo.timeout` 默认 `10s`。
- **插件注册**：能力插件用 `RegisterSudoRequire` 注册触发项，并在工具执行体调用
  `Sudo().Require` 返回 `sudo_require` 标记；任意插件可像 outputch 一样用
  `RegisterSudoProvider` 注册授权请求途径工具（`ToolDef.SudoProvider` 标记），
  通过 `Sudo().Requests(args)` 读取本批请求并用 `Sudo().Resolve` 提交验证结果。
- **执行链**：`auth` 模式下 `sudo_require` 压入该 agent 实例持有的 sudo 栈并挂起原调用，
  当前只向模型暴露授权途径工具；多途径并发/重复请求幂等、首过生效，支持 10s 超时后保留栈
  重新选择、多帧按 FrameID 配对与一次验证 n 个请求的批量合并（不保证压栈顺序等于模型书写顺序）；通过后弹栈并**自动重跑原调用**。
  `observe` 记录命中不拦截；`full` 直接放行。执行中 LLM 源错误会清空 sudo 栈。
- **安全**：sudo 不绕过静态 security profile / grant / deny；provider 只能 resolve 自己发起的
  请求且不能签发票据；插件卸载/禁用/重载取消其在途请求并移除触发项；栈不跨 agent、不继承给子代理。

## 六、安全与权限模型

- **全局基线** `security.Policy`（`core.security.*` 启动期快照）：`tool_deny`（优先）/
  `tool_allow` / `sandbox.enabled` + `read_roots`/`write_roots`/`allow_network`。
- **实例授权**：`registry/grantarg.go` 唯一解析 `admin_child` arg 的十档键
  （`allowed_/add_/deny_` × plugins/tools/skills + `allowed_outputs`）；
  `registry.Instantiate` 在类型 `Initialize` / 启动之前把所有授权写入 device 并重挂设备面；
  表运算唯一实现 `internal/authz`：`(全量 ∩ allow) ∪ add − deny`，deny 优先于 allow/add。
  各类型持久化（resident/rt）与软重启统一回写完整授权键。
- **声明式档位** `Profile`（名字 `owner.<档位>`，防跨插件覆盖）：轮次 `security_profile`
  由 security 解析，优先级 **session > longtime**；档位只收窄（追加 deny、敏感词、
  注入迹象、禁网、沙箱），不能绕过全局黑名单。`AgentScope` 是每 agent 独立视图，
  多 agent 并发不串档；TTL 兜底。
- **主体策略** `PrincipalPolicy`：`AllowTools/AddTools/DenyTools/HardPrivateTools`；
  主体类别由 security 自己根据事实推断（内部/子执行体/用户/群），不信调用方声明。
- **凭据防火墙** `security.Store/Gate`：出向明文换 `@{sec_xxx}` 别名、入向擦除、
  执行前 `FillForExecution` 回填；日志脱敏 `ScrubLog`；配置项 at-rest 加密
  （`security.key` 派生独立域子密钥 `Codec`）。
- **事件总线授权** `EventPolicy`：可发布/可订阅白名单 + 按主体 `PublisherAllow`
  （如 `update_request` 只允许 webui/pluginmgr/cli）+ 插件自身命名空间
  `plugin.<name>.*` + 载荷键数上限。
- **中断优先级夹取**：非特权来源的 L4 夹到 L3。
- **外部插件能力组**（proc 桥 `capability.go`）：`core` / `io` / `memory` /
  `doc_memory` / `knowledge` / `text_memory` / `llm` / `social` / `events` /
  `plugin_mgr` / `settings_cross` / `skills`；`kernel_control` 已登记但通道未实现，
  `KnownCapabilities` 不对外宣传；`withheldCapabilities` 列出刻意不提供给外部插件的
  内核内部机制（Selftest/Supervisor/Tracker/Status/Adapter/Config/Tool/Indexer/
  OutputChanRaw/EventPublish）。manifest 未声明 capabilities 时按不受限兼容存量。
- **输出授权与设备闸**：根实例未声明输出授权=全量、子实例未声明=无；`IOView.ExecuteToolCtx`
  执行前按工具所属通道判 `OutputAllowed`；设备工具再按 `device/<id>` 查同一道闸。
- **私有工具**在执行链分岔前补问 `SecurityDecisionFor`，使档位 `Allow/DenyTools`
  对私有工具也生效。
- **安全模式** `safemode` 作为第五种内置 agent 类型。

## 七、插件系统

| 维度 | 内置插件 | 外部插件 |
| --- | --- | --- |
| 注册 | `init()` → `plugin.RegisterFactory` | `plugin.bin`（proc）或 `main.lua`（Lua） |
| 编译 | 编进 `homed` | `hmapdev build` → `.hmap`（含多平台 bin） |
| 元数据 | `RegisterPluginMeta` | `plugin.json` / `plg.json` manifest（含 `capabilities` 等） |
| 目录 | 无独立目录 | `<pluginDir>/<name>/` |
| SDK 面 | `internal/sdk` 全量 | `procCore` 收窄 + RPC 能力组校验；Lua 桥按 `sdk.lua` |
| 生命周期 | 随内核启停 | 独立进程；支持热重载、运行态启停、持久禁用与崩溃退避重启 |

- **12 个内置插件**：`agentcli` `cfgmgr` `cli` `healthcheck` `knowledge` `multimodal`
  `pluginmgr` `remotedevice` `seemedia` `seq` `skillmgr` `webui`。
- **三种插件形态**：内置 Go、Lua（`main.lua`，gopher-lua 解释器，加载期暂存注册、Start 替换
  真实 SDK 后重放）、Go 子进程（`plugin.bin`，stdio JSON-RPC 控制面 + 统一共享内存区数据面
  - 事件环通知面）。C ABI `.so` 已退场，遇到时明确报错提示重编。
- **加载**：`Registry.Load()` / `LoadSkipping()` 先查工厂表（内置），否则按 manifest entry
  分派 proc / lua / skill；`loadOne` 是单插件加载路径。
- **清理**：`detachPlugin` 在卸载/停用/崩溃/重载路径统一摘除工具、阶段 handler、IO 通道、
  反代声明与 skill（`RemoveOwner`）。
- **SDK 分层**：内部 SDK（`internal/sdk`，内置插件用）与公开 SDK
  （`third_party/hologramagentsdk`，外部插件用）；公开 SDK 定义 `ToolDef` / `Skills` /
  `Security` / `Secrets` / `RawFiles` / `Settings.RegisterConfigWarning` / `PluginMgrAPI`
  等契约，`internal/sdk` 以类型别名复用并注入内核适配器。
- **proc bridge**：`internal/plugin/proc`（protocol.go / corehandler*.go）。反向调用
  （内核 → 插件）：`tool.invoke` / `stage.invoke` / `output.invoke` / `cleaner.invoke` /
  `settings.warn`；正向方法按能力组校验。
- **Lua 桥**：`internal/lua/sdk/sdk.lua`（与公开 SDK 与 hmapdev 资产三份一致）；
  `internal/plugin/lua_plugin.go` 在 Start 替换真实 SDK 并绑定 `sdk.skills.*` 等。
- **配置警告**：插件 `Settings().RegisterConfigWarning` 声明 handler，内核调用前传入
  键/当前值/前值/同作用域快照，返回 OK/WARN/ERROR；WebUI/CLI 展示提示，ERROR 默认拦截保存
  （`--force`/显式确认可继续）。

## 八、IO 通道与输出

- `internal/agent/io`：`IOManager`（共享设备表 + 通道登记表）、每实例本地队列
  （inputCh/outputCh/pending/tool blocks 不进虚拟面，由基座窄动作访问）、`IOView`。
- 输出通道：插件注册声明（`RegisterOutputChannel` / `RegisterChannel`）→ plghost 记声明 →
  device `SyncChannels` 投影为 `declDevice`，工具投影 `output_send__<ch>` 与 `_help`；
  `IOView.ExecuteToolCtx` 先按通道输出授权过滤再执行。
- 入站通道：声明同样由 plghost 持有、device 建表；`Owner` 决定路由；`AssignChannel` /
  `OrphanChannel` / `RestoreChannel` / `ReturnEvents` 均带回身份门禁；悬空通道挂 `agent0`。
- 设备：`remotedevice` 插件提供设备网关（默认 `127.0.0.1:9890`），设备上线登记输出通道
  `device/<id>`；`devicedetect` 等设备工具同样经过设备授权闸。

## 九、LLM Provider 与适配器

- `internal/agent/provider/provider.go`：多源管理、回退、活动源、按源记账；适配器把请求/响应
  变换委托给 Lua（`transform_request` / `transform_response` / `transform_stream_chunk`）。
- 内置适配器位于 `internal/lua/adapters/`（嵌入二进制）：openai / deepseek / anthropic /
  gemini / mistral / groq / github / kimicode / ollama / server（网关脚本）；
  用户自定义放 `<data_dir>/adapters/<name>.lua`，同名覆盖内置。详见 [ADAPTER.md](ADAPTER.md)。
- 探活（`internal/network/monitor.go`）使用 HEAD；失败进入 degraded/rollback 逻辑。

## 十、提示词分层

| 内容 | 归属 | 理由 |
| --- | --- | --- |
| 身份/称呼/语气/形象 | 人格（`personal.md` 或 `core.agent.personal_prompt`） | 与人设同生共死 |
| 单工具用法/参数/坑 | 工具 `description` | 跟着工具走，未装/未启动就不出现 |
| 多步流程/领域知识 | skill（`SKILL.md`） | 渐进披露：索引常驻，`skill_info` 按需读 |
| 投递规则/并行语义/时序 | 内核运行时块 | 按真实执行语义生成，避免与实现漂移 |

- 插件声明式提示词段（`promptsec.Registry`）按 `<owner>.<名字>` 命名，`Order` 排序；
  带 `SourcePlugins` 的段由基座 `Agent.PromptSections()` 按本实例插件可见性剔除
  （无来源段恒渲染；有来源但无面保守剔除）。
- 内核框架段与插件段统一排序合并；技能索引 `kernel.skills` 为 Order 100。

## 十一、配置系统

- SQLite 配置库：`config` 表 + `config_<plugin>` 独立表；`core.*` / `plugin.<name>.*` 命名空间。
- 敏感项加密（`Codec` 域隔离）；`RegisterDefault` 写默认键；WebUI 设置页 `/api/v1/settings`
  读写；CLI/WebUI 展示配置警告。
- 配置策略类（`core.security.*` 等）为启动期快照，不热重载。

## 十二、代码结构（当前）

```text
cmd/
  homed/            主守护进程          waiter/           CLI 客户端
  gui/              Electron 桌面 GUI    ohos/             鸿蒙侧
  homed-depgraph/   模块依赖图生成器      homed-{upgrade,key-rotate,kb-migrate,...}/ 维护工具
  initconfig/ memgc/ mockllm/ mock-server/
internal/
  agent/{agent,mainagent,resident,rtchild,worker,safemode,registry,io,kit,api,provider,agentreg}
  kernelmod/{agent,bootstrapargs,config,configsnapshot,device,kernelbus,llm,logging,
             lua,migration,multimodal,onnx,pluginhost,security,skill,supervisor,tracker,update}
  plugin/            plghost（plugin.go/registry.go/grant.go/virtual.go/lua_plugin.go/dynamic*.go/proc/）
  plugins/           12 个内置插件（all.go 是内置清单唯一权威）
  skill/             skill 事实表 + 文件写入 + 内置 skill（builtin/）
  security/          Policy/Gate/Store/Profile/Principal/EventPolicy/logscrub/…
  authz/             授权三档表运算唯一实现
  sdk/               内部 SDK（公开 SDK 模板 + 内核设施适配器）
  config/ lua/ pluginview/ promptsec/ events/ kstate/ kernelapi/ kernelboot/ kernelloop/
  nlp/ tfidf/ vector/ multimodal 相关设施、network/ tracker/ update/ supervisor/ recovery/
  colddoc/ devicebridge/ artifacts/ meta/ log/ systemd/ ipc/ safeclose/ jiebalib/
pkg/{embedding,generation,types}
providers/{chineseclip,ollama,qwen3vl,qwen3vlgen}
adapters/            LLM Lua 适配器脚本（内置副本同时嵌入 internal/lua/adapters/）
scripts/kernel-stress/ 真内核 + mock LLM 黑盒 e2e（唯一行为验证手段）
third_party/hologramagentsdk/  公开 SDK（独立仓，go.mod replace 到本地）
```

## 十三、验证与纪律

- 仓内**零进程内判据**（无 `_test.go`，CI 判据门硬拦；公开 SDK 独立仓有自己的判据）。
- 编译期门：`homed-depgraph`（模块分层 / 设施对账 / SDK 设施名对账）、`check-ci-gates.py`、
  `go build ./...`、`go vet ./...`、`gofmt`、staticcheck。
- 运行期验证：`scripts/kernel-stress/` 五套 mock LLM 黑箱 e2e（structure / round7 / extreme /
  io / mechanism，各自独立数据目录）；已知无自动覆盖项见仓库根 `ARCHITECTURE.md` §九。
- 版本：内核 `internal/meta.Version` 是唯一事实源，客户端（GUI/鸿蒙/waiter）由
  `make check-client-versions` 校验一致；SDK 版本跟随内核中版本。

---

*想了解项目全貌？[OVERVIEW.md](OVERVIEW.md) · 插件开发：[PLUGIN_DEV.md](PLUGIN_DEV.md) · LLM 适配器：[ADAPTER.md](ADAPTER.md)*
