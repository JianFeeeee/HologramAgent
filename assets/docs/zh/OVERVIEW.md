[English](../en/OVERVIEW.md) | **中文**

# HologramAgent — 项目概览

## 这是什么

HologramAgent 是一个自托管的持续运行 Agent 内核。一个长期运行的守
护进程 `homed` 负责 LLM 编排、上下文与记忆、检索、调度、安全闸门与插件生命周期；
HTTP/QQ/命令行/文件/设备/浏览器等外围能力由**独立进程插件**接入（内置插件编译进内核）。

内核不是「从上到下 init 一遍」的单体：它由 **19 个模块 / 9 层**在编译期依赖图上并行装配
（`go run ./cmd/homed-depgraph -print` 可复核），启动顺序是构建产物（`depgraph.bin` +
`EmbeddedGraphHash`），不是运行期猜出来的。

### 设计要点

- **内核域与插件域分离**：内核不定义业务对象（终端会话、QQ 群、设备状态都属于插件）；
  插件向内核注册工具、阶段钩子、通道、事件订阅、安全档位与 skill。
- **真实事实一份，每实例一份虚拟视图**：插件/工具/通道/阶段/skill 的真值各归其模块
  （plghost、device、skill 等），每个 agent 实例看到的是**按它的 agentID 算定**的虚拟视图
  （`DeviceFace` / `IOView` / `VirtualStageHost` / 虚拟插件管理器 / 虚拟 skill 视图）。
  授权、可见性、写门禁都在虚拟视图里，父子之间不传任何全量句柄。
- **三层记忆（L1 上下文 / L2 冷上下文 / L3 稳定记忆）是同一批记忆块的三层持有关系**：
  块是唯一载体（文本正文与媒体字节都在块里），层之间的移动是**迁移**而非复制；
  被裁掉的低相关事件下沉 L2，L2 再蒸馏为三元组进入 L3 图数据库。
  向量检索以统一多模态空间为主（`FacEmbedder`：chineseclip / qwen3vl / 外接 provider，
  文本与图片同空间同指纹），TF-IDF 为文本回退；媒体是内容寻址的一等记忆块。
- **技能（skill）**是给模型的操作说明书（`SKILL.md`，渐进披露：提示词常驻紧凑索引，
  按需 `skill_info` 读全文或按章节读）。内核 `skill` 模块持有唯一事实表并执行全部文件写入
  （create / install / export / 卸载 / 落盘 / 启停持久化）；来源分 kernel（内嵌 6 条恒激活）/
  plugin（随包 `skill/` 目录或 SDK 注册，owner 绑定插件名，卸载自动摘除）/ global（用户池）。
- **安全由内核统一判定**：全局工具黑白名单与路径/网络沙箱、每实例插件/工具/skill 授权、
  插件声明的命名安全档位（session > longtime，仅收窄）、凭据防火墙（`@{sec_xxx}` 别名）、
  事件总线授权、输出通道授权、外部插件 capabilities 能力组，以及 `safemode` 受限根实例。
- **五种内置 agent 类型**：主 agent（main）/ 驻留子（resident）/ 实时子（rtchild）/
  工作式子（worker）/ 安全模式（safemode），各自实现自己的上下文管理方法与调度。

## 它实际做了什么

- **Agent 运行时**（`internal/agent/`）
  - 基座 `internal/agent/agent`：提示词拼装、阶段调度、工具批次路由、虚拟面挂载；
  - `mainagent`：主 agent（`ctx/` 上下文裁剪、`coldcontext` 冷上下文、`memory/` 图记忆、
    `sched/` 调度器、`distill`/`overflow`/`scene` 等）；
  - `resident` / `rtchild` / `worker` / `safemode`：其余四种类型；
  - 九个阶段钩子（Input / LLM / Tool / Output 四层），内循环
    `post_action → [before_toolcall → 执行 → after_toolcall] → post_action`；
  - `internal/agent/io`：IOManager（入站队列/中断/设备表/通道登记）；
  - `internal/agent/registry`：实例创建唯一入口、授权参数唯一解析点（`grantarg.go`）。
- **内核模块**（`internal/kernelmod/`，共 19 个）
  - `config` / `configsnapshot` / `logging` / `security` / `update` / `skill` /
    `config` 依赖链，再向上是 `lua` / `migration` / `multimodal` / `onnx` / `supervisor` /
    `tracker` → `llm` → `pluginhost` → `device` → `agent`；
  - `internal/kernelmod/device` 是工具数据面的唯一内化层：IOManager、执行链（路由/安全闸/
    路径与网络闸/超时/取消/脱敏/内容审查）、输出与工具授权表、虚拟视图派生。
- **技能**（`internal/kernelmod/skill` + `internal/skill`）
  - 6 条 kernel skill 内嵌并落盘 `<data_dir>/skills/`；plugin skill 由内核在插件加载时拉取
    （`SkillDeclProvider`）或扫描 `<pluginDir>/skill/`，卸载/停用由 plghost 统一摘除；
  - 插件通过公开 SDK `PluginSDK.Skills()`（`SkillAPI`）注册与按调用方使用；
    `grantarg` 的 `allowed_skills` / `add_skills` / `deny_skills` 选择全局 skill；
  - 技能索引段 `kernel.skills`（Order 100）由本实例虚拟视图生成。
- **插件系统**（`internal/plugin/` + `internal/plugins/`）
  - 12 个内置插件（编译进 `homed`）：`agentcli`、`cfgmgr`、`cli`、`healthcheck`、
    `knowledge`、`multimodal`、`pluginmgr`、`remotedevice`、`seemedia`、`seq`、
    `skillmgr`、`webui`；
  - 外部插件：Go 子进程（`plugin.bin`，stdio JSON-RPC + 共享内存段 + 事件环）与 Lua 插件
    （`main.lua`）；经 `hmapdev` 打包为 `.hmap`；manifest 声明 `capabilities` 能力组；
  - 插件注册的事实（工具表 / 阶段管道 / 提示词段 / 通道声明 / skill）由 plghost 持有；
    device 派生每实例视图；SDK 分内部 SDK（`internal/sdk`）与公开 SDK
    （`third_party/hologramagentsdk`，外部插件使用，含 `ToolDef` / `Skills` / `Security` /
    `Secrets` / `RawFiles` / `Settings.RegisterConfigWarning` 等契约）。
- **记忆与向量**（`internal/agent/mainagent/memory`、`coldcontext`、`internal/colddoc`、
  `internal/kernelmod/multimodal`、`providers/{chineseclip,qwen3vl,ollama}`、`internal/tfidf`）
  - L1 Context 按相关性裁剪（仅保留 topK + 最近 N 条，N 受 token 预算约束）；
  - L2 Cold Context 与 L1 同构，`coldcontext_query` 先 Peek 再 Remove；
  - L3 图记忆为 SQLite 三元组/块；蒸馏把稳定事实从 L2 写入图；
  - 场面（scene）由通道/对话对象/工具/话题/时段五个特征聚类，重现时增强、久不出现衰减。
- **安全**（`internal/security` + `internal/authz` + `internal/kernelmod/security`）
  - 全局策略（`core.security.*` 工具名单 + 沙箱路径/网络）、声明式档位、主体策略
    （`HardPrivateTools` 等）、凭据防火墙与日志脱敏、事件总线授权、中断优先级夹取；
  - 授权表运算唯一实现 `internal/authz`（`(全量 ∩ allow) ∪ add − deny`）；
  - 私有工具与外部插件 RPC 边界都在执行前过安全闸；外部插件 skill 调用的 caller 身份
    必须来自当前活动工具调用（防伪造）。
- **LLM 源与适配器**
  - `internal/agent/provider` 做多源回退与活动源管理；协议变换由 Lua 适配器完成
    （内置 `internal/lua/adapters/`，用户自定义放 `<data_dir>/adapters/` 同名覆盖），
    内置适配器：openai / deepseek / anthropic / gemini / mistral / groq / github / kimicode /
    ollama / server。
- **通道与设备**（`internal/agent/io` + `internal/kernelmod/device`）
  - 通道：WebUI、命令行（`cmd/waiter`）、QQ、A2A、IDE ACP、设备网关；
  - 输出 `output_send__<channel>` 由 device 统一投影；入站通道按 Owner 划归实例，
    支持划拨/悬空/恢复与落盘；媒体通过内容寻址块在通道间传递。
- **配置**（`internal/config`）
  - SQLite 配置库（`config` 表 + 每插件独立表），敏感项加密落盘（`security.key` 派生主密钥，
    子密钥域隔离）；
  - 插件声明 `ConfigDef` 与配置警告 handler（`RegisterConfigWarning`，WARN/ERROR 展示并在
    ERROR 时默认拦截保存）。

## 项目状态

核心可运行，插件系统与 SDK 已就绪，可独立开发外部插件。

- **12 个内置插件**：见上（判定标准：只有必须使用内部 SDK 能力面的插件才内置，其余外置）；
- **外部插件**：一插件一仓（GitHub 组织 `HologramAgent`），示例保留在 SDK 仓
  `example/`（`feiyu_voice`、`rtvoice`）；
- **打包分发**：`.hmap` 插件包，经 WebUI / pluginmgr / `hmapdev` 安装；内核发布包
  full / server / client 三种变体；
- **语言与平台**：Go 1.27+、CGO（sqlite3 / gojieba / onnxruntime）、仅 Linux（Windows 需 WSL2）；
- **许可**：AGPL-3.0-only（随包第三方组件保持各自许可）。

进一步阅读：

- 架构细节：[ARCHITECTURE.md](ARCHITECTURE.md)
- 插件开发：[PLUGIN_DEV.md](PLUGIN_DEV.md)
- LLM 适配器：[ADAPTER.md](ADAPTER.md)
- 插件 SDK 文档站：[jianfeeeee.github.io/hologramagentsdk](https://jianfeeeee.github.io/hologramagentsdk/)
- 仓库根 `ARCHITECTURE.md`：开发视角的固化架构与取数命令（随源码仓库分发）。
