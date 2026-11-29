# todo（施工勾选表）

> 详细计划见 `plan.md`；架构终态见 `docs/zh/target-architecture.md`。
> 本文件只勾选，不解释。

---

## 阶段 1 — 基座清到底（含事件面）

- [x] 删 `agent/agent_eventbus.go`（`publisher` / `EventBus()` / `Publish()`）
- [x] 删 `agent/agent_notify.go` / `agent_notify_translate.go`（`Notify` / `Progress`）
- [x] 删 `agent/stagekernel.go` 的 `publishStageEvent`
- [x] **语义计算面**（2026-11-25）：`kernelapi/semantic` 叶子包 + `FacEmbedder`（multimodal 提供）+ 基座 11 个 syscall（批量）+ `MountSemantic`/`MountSemanticOps`
- [x] **`AgentConfig` 47 → 12 字段**（2026-11-25）：面类走 `MountSurface`/`MountProviders`、语义类走 `MountSemantic`、快照类改现读、主私值走 `MountMainValues`、渲染面走 `MountTypeFaces`
- [x] **基座删 `GraphMem()`/`GraphDB()`/`MainGraph()`**：图记忆归主 agent 私有（`mainagent/graph_access.go`）
- [x] `Hooks.Runtime` 三钩子由 mainagent 注册（DrainTerminal / InterruptPending / RoundsExecuted）
- [x] 主 agent 流式循环改逐 chunk `EmitOutputTo(..., {"delta": true})`
- [x] cli 输出通道 handler 处理 `delta`/`reset`（webui 待做）
- [x] 插件侧删 `s.Publish(EventStage / EventAgentOutput)`（webui/cli 全改直推）
- [x] 删 events 六个事件类型
- [x] 删 `agent/childvalues_alias.go`
- [x] 删 `agent/aliases.go`
- [x] 删 `agent/agent_notify.go` + `agent/agent_notify_translate.go`
- [x] 删 `agent/agent_eventbus.go`
- [x] `publishStageEvent` 已无（阶段管道自己发）
- [x] `Hooks.Runtime` 补三钩子
- [x] `Agent.Stop()` 收到 4 个动作（内核侧三件归 InstanceManager 销毁链）
- [x] `AgentConfig` 收敛到 12 字段
- [x] 判据：基座 `publisher|EventBus(|Publish(|Notify(` = 0（实测）
- [x] 判据：基座 `TaskFrame|Scheduler|Suspend|TaskKind` 非注释 = 0（实测）
- [x] 判据：`AgentConfig` 字段 = 12（实测）

## 阶段 2 — `standard` 拆两份 sched

- [x] `mainagent/sched/`（scheduler / interrupt / status / surface / selfmsg / frame）
- [x] `resident/sched/`（同一份再复制）
- [x] 删 `internal/agent/standard/`
- [x] `mainagent/scheduler_agent.go` / `resident/driver.go` 全部走各自 `m.sched`
- [x] 判据：`test ! -d internal/agent/standard` + grep `internal/agent/standard` = 0

## 阶段 3 — `agenttypes` 拆解归各类型

- [x] `Step` / `Outcome` → 各类型自己
- [x] `ContextEvent` / `CompactPlan` / `ColdRecallPlan` / `ToolResultStore` → `mainagent/ctx` 与 `resident` 各一份
- [x] `ResidentOptions` / `ResidentInfo` / `InputchRecord` / `ResidualPolicy` / `ChannelDisposition` → `resident/opts.go`
- [x] `OffloadOptions` → `mainagent/offload.go`
- [x] `ChildTaskState` → `worker/state.go`
- [x] `SelfInputMsg` → 各类型 sched（已建）
- [x] `Terminal` → 各类型自己（mainagent 已建）
- [x] `ToolCall` / `BatchOpts` / `BatchResult` → `internal/kernelapi`
- [x] 删 `internal/agent/agenttypes/`
- [x] 判据：`test ! -d internal/agent/agenttypes` + grep `agenttypes` = 0

## 阶段 4 — 帧推进各持一份

- [x] `resident/task.go`（复制 + 改私有成员）
- [x] `resident/process.go`
- [x] `resident/loop.go`
- [x] `resident/type.go` 的 `residentLoop` 走本包
- [x] `resident/driver.go` 的 `m.runInputTask` 本包实现
- [x] 判据：`go list -deps resident | grep mainagent` = 0
- [x] 判据：`go list -deps rtchild | grep mainagent` = 0

## 阶段 5 — `kernelflow` 删除

- [x] `Marks` 键名 / `IsInterrupt` → `internal/agent/io`
- [x] `LevelOf` → 各类型 `marks.go`
- [x] `Driver` 循环形状 → 各类型 `loop.go`
- [x] `SelfEventOf` → 各类型自己
- [x] 删 `internal/agent/kernelflow/`

## 阶段 6 — 图记忆 / 文本记忆 / 冷文档搬进主 agent

- [x] `internal/memory/*` → `mainagent/memory/`
- [x] `internal/memory/text` → `mainagent/textmem/`
- [x] `internal/memory/coldcontext` → `mainagent/docstore/`
- [x] 删 `kernelmod/{memory,textmem,docstore}`
- [x] 删 8 个设施名
- [x] 断 6 条 Require 边（stagehost / pluginhost / agent）
- [x] 主 agent 自己 new 记忆（装配点在 `mainagent/New`）
- [x] 配置键 `core.memory.multimodal_space.*` → `core.multimodal.*`
- [x] 判据：三个 kernelmod 目录不存在
- [x] 判据：`FacMemory|FacTextMem|FacDocStore|FacGraphOpener|FacEmbedder` = 0

## 阶段 7 — 通用扩展槽 + graph 工具

- [x] 基座实现 `RegisterExtSlot(ExtSlot) error`
- [x] 主 agent 注册 `graph_open` / `graph_recall` / `graph_commit` / `graph_close` / `graph_export`
- [x] `resident` / `rtchild` 改为「调槽内工具 → handle → recall/commit/close」
- [x] 删子类型对 `GraphOpener` 等 6 个方法的直接调用
- [x] `admin_child` 用参数划定暴露哪些槽内工具
- [x] 判据：`resident|rtchild` 里 `GraphOpener|OpenReadOnly|OpenLight|LightCommon|LightTemp|ExportTriples` = 0
- [x] 判据：`resident|rtchild` 里 `internal/memory|internal/agent/mainagent` = 0

## 阶段 8 — 插件侧记忆面全删

- [x] 删 `sdk.MemoryAPI` / `TextMemoryAPI` / `DocMemoryAPI`
- [x] 删 `plugin.Registry.SetMemory` / `SetTextMemory` / `SetDocStore` / `SetIndexer`
- [x] `stagehost` 里 4 行 `pluginReg.SetXxx` + `Requires` 三个设施
- [x] cli `/memory` 五个子命令自读 sqlite
- [x] webui / healthcheck 同上
- [x] 判据：`internal/sdk` 里 `MemoryAPI|TextMemoryAPI|DocMemoryAPI` = 0
- [x] 判据：`SetMemory|SetTextMemory|SetDocStore|SetIndexer` = 0

## 阶段 9 — 可编译修正 + 全量验证

- [x] `go build ./...` = 0
- [x] `go vet ./...` = 0
- [x] `gofmt -l` = 0
- [x] `go test ./... -count=1 -race` 全绿
- [x] 真内核 6 层 / 18 模块 / 0 panic / `/status` 正常
- [x] 干净 worktree 复验

---

## 已完成记录

| 项 | 结果 |
|---|---|
| R-1 能力面 | `Meta.AgentCap` + `AssignWithCapability`；`IsRealtime`/`IsRealtimeAgent` 全删 |
| R-2 标记解释归位 | 共享包 `InterruptLevel` 删；`mainagent/marks.go` 自己解释 |
| R-3 驱动/分拣归位 | `resident/driver.go` + `rtchild/intercept.go` |
| 基座删调度器字段 | `sched` / `SetScheduler` / `Scheduler()` / `frame.go` / `sched_aliases.go` / `interrupt_vectors.go` / `kernelinterrupt.go` / `Hooks.Loop` |


---

## 2026-11-25 本轮追加（语义计算 + AgentConfig 12 + 生命周期）

- [x] `internal/kernelapi/semantic` 叶子包（清纯计算从 `mainagent/memory` 搬出）
- [x] `FacEmbedder` 由 `kernelmod/multimodal` 提供（provider 空时仍提供）
- [x] 基座 10 个语义计算 syscall（**批量**，一 call 多发）
- [x] `MountSemantic` / `MountSemanticOps` / `MountSurface` / `MountProviders` / `MountTypeFaces` / `MountMainValues`
- [x] `AgentConfig` **47 → 12**（实测 `awk` 计数 = 12）
- [x] 基座删 `GraphMem()` / `GraphDB()` / `MainGraph()`
- [x] `AgentConfig` 删 `Memory/Indexer/Tracker/DocStore/SocialStore/TextMemory` → `mainagent.InjectServices`
- [x] `HostDeps` 三个钩子**首次真正填充**（此前恒 nil ⇒ 同名重建漏撤销安全视图 = 提权）
- [x] 词嵌入重复加载修复（4 行日志 → 2 行）
- [x] `distill.verifyTriples` / `detectEntityMerge` 批量化
- [x] webui / cli 输出通道 handler 处理 `delta`/`reset`
- [x] 插件侧删 `Publish(EventStage/EventAgentOutput)` + events 六类型
- [x] 6.8 配置键 `core.memory.multimodal_space.*` → `core.multimodal.*`（14 处）
- [x] 7.5 `admin_child` 用参数划定暴露哪些槽内工具（判据 `TestExtSlotToolsObeyChildAllowDeny`）


## 2026-11-25 收尾轮（事件面 + 插件面）

- [x] webui 输出通道：`delta`/`reset` 直推 SSE（`Handler.addStream` 扇出）
- [x] webui stage：三个处理器直推，删 `Publish(EventStage)`
- [x] webui `EventAgentOutput` / `EventContentDelta` / `EventReasoningDelta` / `EventRawInput` 订阅全删
- [x] cli：输出通道 handler 直推 socket 帧 + 自己注册 stage 处理器
- [x] cli `EventRawInput`/`EventStage`/两个 delta 订阅全删
- [x] events + sdk 删六个事件类型
- [x] **`IOManager.StartOutputDispatch`（真实缺陷）**：`EmitOutputTo` 的队列此前**无消费者**，
      插件通道 handler 一次都不会被调。判据 `TestOpenAIStreamIsActuallyStreaming`
      从 3.30s（假流式）降到 0.36s（真流式）
- [x] **槽工具进渲染面（真实缺陷）**：`RegisterExtSlot` 登记成功、执行链可分派，
      但模型看不见。判据 `TestExtSlotToolsObeyChildAllowDeny`
- [x] 配置键 `core.multimodal.*` 全仓 0 遗留
