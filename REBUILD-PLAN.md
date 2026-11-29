# 重建计划：从 5da2b021 恢复 2026-11-27 → 11-29 的重构

> **本文是因一次误操作产生的工作单，不是设计文档。**
> 设计理由在 `ARCHITECTURE.md` 各节，本文只回答"现在要重建什么、按什么顺序、判据是什么"。
> 重建完成后删掉本文。

## 事故

```text
误操作：git checkout -- internal/
后果：HEAD 5da2b021（2026-11-27 18:25）之后对**已跟踪文件**的全部修改丢失
幸存：未跟踪的新建文件（git checkout 不碰），共 34 个
```

### 幸存清单（**不要重建，直接用**）

| 类别 | 文件 |
| --- | --- |
| 新包 | `internal/authz/algebra.go`、`internal/kernelmod/kernelbus/`、`internal/kernelmod/agent/agentreg/` |
| device 新文件 | `kernelmod/device/virtualstage.go`、`notify.go`、`persist.go` |
| 基座新文件 | `agent/agent/callparent_register.go`、`agent/agent/deviceface.go`、`agent/registry/grantarg.go`、`agent/api/toolexec.go`、`sdk/caller.go` |
| plghost 新文件 | `plugin/persist_grant.go` |
| 判据（全部幸存） | `agent/kit/test/stage_filter_contract_test.go`、`agent/test/facts_construction_contract_test.go`、`agent/test/kerneldefs_from_face_contract_test.go`、`agent/test/context_strategy_contract_test.go`、`device/channel_assign_contract_test.go`、`device/callparent_tools_contract_test.go`、`device/notify_internal_test.go`、`device/persist_internal_test.go`、`plugin/test/plugin_toggle_gate_contract_test.go`、`plugin/kernelcfg_internal_test.go`、`plugins/webui/plugin_internal_test.go`、`plugins/skillmgr/test/skill_ownership_contract_test.go`、`security/test/grant_wiring_contract_test.go`、`mainagent/promptsection_visibility_test.go`、`rtchild/rtwindow_internal_test.go`、`worker/compress_internal_test.go`、`kernelmod/agent/agenttype/test/`、`architecture/test/device_base_independence_test.go`、`architecture/test/device_tool_surface_test.go` |
| 文档 | `ARCHITECTURE.md`、`docs/archive/plans/` |

**判据全部幸存是关键** —— 它们是重建的验收标准。重建的正确性由它们判定，不靠记忆。

### 已重建（本次会话，勿重复）

- `events.EventDevicesChanged`
- `kernelapi.DeviceFace` + `KernelToolDef` + `VirtualDeviceDeriver` + `VirtualPluginDeriver` + `PluginVisibleGate`
- `meta.MinSDKVersion`、`proc.CompareVersion`、建链期最小版本判定

## 重建顺序

严格按依赖，每步**先编译通过再下一步**。每步结束 `git add`。

### 阶段 1：让内核能编译（阻塞项）

丢了 `deviceFace` 字段和 `SetKernelConfig`，全仓编译失败。

| # | 目标 | 位置 | 依据 |
| --- | --- | --- | --- |
| 1.1 | `deviceFace` 字段 + `deviceMu` | `agent/agent/agent.go` | `deviceface.go`（幸存）已按此字段写 |
| 1.2 | `deviceFaceUnsub` 字段 | 同上 | `deviceface.go` 的 `SubscribeDeviceFace` 返回值要存 |
| 1.3 | `agentreg.Store.ParentOf` | `agent/agentreg/store.go` | `device/virtual.go` 的 `channelAssignable` 调用它 |
| 1.4 | `plugin.Registry.SetKernelConfig` + `kernelCfg` 字段 + `readConfig` 合并 | `plugin/registry.go` | `kernelcfg_internal_test.go`（幸存）钉住行为 |
| 1.5 | `IOManager` 归 plghost | `plugin/registry.go` | `kernelio` 已删；`pluginhost` 要注册 `FacKernelIO` |

**验收**：`go build ./...` = 0。

### 阶段 2：device 的面（`KernelToolDefs` / `SlotTools` / `RegisterExtSlot`）

| # | 目标 | 位置 | 判据 |
| --- | --- | --- | --- |
| 2.1 | `DeviceView.KernelToolDefs()` + `computeKernelTools` | `device/virtual.go` | `agent/test/kerneldefs_from_face_contract_test.go` |
| 2.2 | `DeviceView.SlotTools()` + `computeSlotTools` | 同上 | `device/callparent_tools_contract_test.go` |
| 2.3 | `Device.RegisterExtSlot` + `DeviceView.RegisterExtSlot` 转发 | 同上 | 同上 |
| 2.4 | `KernelToolDefs` 里**跳过 `Slot` 项**（槽工具单独走 `SlotTools`） | 同上 | 同上 |
| 2.5 | `agent.RegistryToolDefs` 改走面 + 合并槽工具 | `agent/agent/registrytooldefs.go` | `kerneldefs_from_face_contract_test.go` |
| 2.6 | `agent.extslot.go` 改走 `df.RegisterExtSlot` | `agent/agent/extslot.go` | `facts_construction_contract_test.go` |

**关键点**（都是踩过的坑，别重犯）：

- 槽工具的 owner 是 **agent id 不是插件名** ⇒ `SlotTools` 里**不能**用 `pluginAllowed(t.Owner)` 裁
- 兜底分支（无面）也要合并 `admin_child` 的**现算 schema**，否则"可见但没说明"
- `computeKernelTools` 只按 **side** 算，不判设施（设施是基座的事实）

**验收**：`go test ./internal/kernelmod/device/ ./internal/agent/agent/test/`。

### 阶段 3：通道划分归 device

| # | 目标 | 位置 | 判据 |
| --- | --- | --- | --- |
| 3.1 | `channelAssignable`（两条：身份 ∧ 在算定输入表内） | `device/virtual.go` | `device/channel_assign_contract_test.go` |
| 3.2 | 身份三条：本人 / 幂等 / **我的子**（`ParentOf`） | 同上 | 同上（`TestAssignChannelAllowsOwnChild`） |
| 3.3 | `AssignChannel` / `AssignChannelWithCapability` / `OrphanChannel` | 同上 | 同上 |
| 3.4 | `resident` / `rtchild` / `instances.go` 改走面 | 三处 | 同上 |
| 3.5 | `SubscribeDeviceFace` 订阅后**立刻重算一次** | `agent/agent/deviceface.go` | e2e（订阅前黑洞） |

**关键点**：

- 划通道**必须在 `agent.New` 之后**（子记录要先落表，`ParentOf` 才查得到）
- `resident` 失败要**回滚已划的通道**（否则 owner 指向不存在的 agent）

### 阶段 4：四类型上下文策略

| # | 目标 | 位置 | 判据 |
| --- | --- | --- | --- |
| 4.1 | rt：`rtWindowPlan` 抽纯判定 + `OverflowHandler` 注册 | `rtchild/rtchild.go`、`rtchild/type.go` | `rtchild/rtwindow_internal_test.go` |
| 4.2 | rt：`evaluateWindow` / `snapshotHistory` / `rtEntryOf` | 同上 | 同上 |
| 4.3 | worker：`compressWorkerContext`（折叠中段）+ 两个钩子 | `worker/worker.go`、`worker/type.go` | `worker/compress_internal_test.go` |
| 4.4 | mainagent：钩子从 `New()` 移到 `InitRuntime` | `mainagent/mainagent.go` | `agent/test/context_strategy_contract_test.go` |

**关键点**：

- `compressWorkerContext` 的 `start := keepFrom - 1`（写 `start := keepFrom` 会死循环）
- 删 `Hooks.Validate()` —— 它声明 `ContextBudget` 必填，而 `ContextTokenBudget` 有正确兜底；且制造阶段倒置
- `rt` 的判定与 `rtTrimToWindow` **共用** `rtWindowPlan`（各算一次必然偏差）

### 阶段 5：callparent 组工具

| # | 目标 | 位置 | 判据 |
| --- | --- | --- | --- |
| 5.1 | `ExecuteCallParent`（三类失败各自可辨） | `agent/agent/callparent.go` | `device/callparent_tools_contract_test.go` |
| 5.2 | 删 `notifyParent` 字段（两处）+ `mkResident` 形参 | `resident/state.go`、`rtchild/state.go`、`resident/manager.go` | e2e |

### 阶段 6：工具表收进 device（plan-new §三②）

| # | 目标 | 位置 | 判据 |
| --- | --- | --- | --- |
| 6.1 | 删基座 `toolReg` 字段 + `ToolRegistry()` + `MountToolRegistry` | `agent/agent/agent.go`、`stagekernel.go` | `awk '/^type Agent struct/,/^}/' \| grep -c kit.ToolRegistry` = 0 |
| 6.2 | 5 处 `MountToolRegistry` 调用删除 | `kernelmod/agent/mod.go`、`construct.go`、`resident`、`rtchild`、`worker` | 同上 |
| 6.3 | 消费点改 `ToolRegistryOf()` | `deviceface.go`、`kernel_tools.go`、`kernelstatus.go`、`mainagent/surface_now.go`、`resident/process.go` | 判据全绿 |
| 6.4 | 判据辅助 `faces.mount` 改为装 `kstate.FacToolReg`，**每次挂全新 kstate** | `agent/test/mount_helper_test.go` | 判据不互相污染 |

**关键点**：`kstate` 单例 `Provide` 拒绝覆盖 ⇒ 同包判据互相污染（"某工具莫名消失"）。

### 阶段 7：SDK 最小版本（**已重建，验收即可**）

| # | 目标 | 判据 |
| --- | --- | --- |
| 7.1 | 8 个 testdata 插件 `sdk_version` → 1.4.0+ | `go test ./internal/plugin/proc/...` |
| 7.2 | 删 `oldminorplugin.go`（零引用 + 语义冲突） | 已删 |
| 7.3 | `third_party/hologramagentsdk/meta.Version` = 1.5.0 | `TestMinSDKVersionTracksCurrentSDK` |

### 阶段 8：全量验收

```bash
go build ./...                    # 0
go vet ./...                      # 0
gofmt -l internal/                # 空
go test ./... -count=1 -p 4       # 0 失败
go test ./... -count=1 -race -p 2 # EXIT=0，0 竞态
# 干净副本
rsync -a --exclude=.git ... /tmp/clean && cd /tmp/clean && go build ./... && go vet ./...
# 真内核 e2e（mock LLM，私有 netns）
e2e-round7.py      # 12 条
e2e-structure.py   # 13 条
e2e-extreme.py     # 20 子并发
```

**每完成一个阶段立刻 `git add -A`** —— 这是这次事故唯一的硬预防。

## 禁止事项

1. **不许用 `git checkout -- <目录>`**。要回滚单个改动，先 `git stash`，或用 `git checkout -- <单个文件>` 且确认该文件没有未提交的重要改动。
2. **不许在未 `git add` 的状态下做批量替换**。
3. **不许凭记忆重建**：优先读幸存的判据与 `deviceface.go` 这类幸存文件，它们直接规定了接口形状。
