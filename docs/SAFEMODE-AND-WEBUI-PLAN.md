# 安全模式收敛 + 安全模式 Agent + WebUI 重构 —— 实施计划

> 状态：进行中（逐步推进，每阶段验证后再进入下一阶段）
> 纪律：先做「安全模式收敛 + 安全模式 agent 类型」，再做「WebUI 全面重构」。

---

## 0. 指导原则（用户裁定）

1. **根 agent 由配置选出**：`core.agent.main_type` 决定拉起哪个类型当根 agent。
   ⇒ **安全模式 = 一套配置集**：把 `main_type` 指向 `safemode` 类型 +
   受限插件集（`failback_plugins`）+ rescue 源 + `trigger_prompt`。
   不必新造进程形态，复用同一条「按类型表 Construct 造根实例」的路径。
2. **实例区分体系以 agentID 为一等维度**：基座 / 虚拟 device / 虚拟插件管理器 /
   事件 / SDK 都已在同一个 `agentID` 体系下。WebUI 是唯一还停留在「单车道硬编码」
   的消费端，需要收敛到同一套 agentID 事实。
3. **webui 不复制所有权**：凡是能问内核的事实（实例可见插件/工具/设备/归属），
   一律经 `PluginsAt(agentID)` / 虚拟 `DeviceFace` / 注入归属表去问，不在 webui 里存。
4. **响亮失败，拒绝静默降级**；每步改动后 `go build ./... && go vet ./...`。

---

## 1. 当前实现的缺口（源码核实，非文档）

| # | 缺口 | 证据 |
| --- | --- | --- |
| G1 | `ks.BootMode` **声明了但全仓无赋值**；`pluginhost/mod.go:268` 的 `if ks.BootMode != "failback"` 恒为真 | `kstate/state.go:84`、`kernelmod/pluginhost/mod.go:268` |
| G2 | 安全模式下 worker 会拿 `ExpectedBuiltins()`(12 个) 对账，而只装了子集 ⇒ **panic 拒绝启动**风险 | `internal/plugins/all.go:128`、`kernelmod/pluginhost/mod.go:268` |
| G3 | failback 只跑确定性梯子，`runFailbackRecovery` 跑完即 `os.Exit`，**从不进入 agent 运行时** ⇒ "恢复 agent" 设计（`--boot=failback` 起恢复 agent）**未实现** | `cmd/homed/main.go:270`、`cmd/homed/failback.go:30` |
| G4 | `trigger_prompt` / `knowledge_base` 是**死管道**（写入点有、读者 0） | `guard.go:557`、`recovery.go:39` |
| G5 | `recoverydiag` 诊断插件已随"主仓不再跟踪 SDK 示例"移出 | `third_party/hologramagentsdk/example/` 仅 feiyu_voice/rtvoice |
| G6 | 没有向 SDK 暴露 boot / 安全模式状态；`internal/sdk/status.go` 的 `KernelStatus` 无相关字段 | `internal/sdk/status.go` |
| G7 | WebUI 聊天单车道：单份 `chatHistory` + 单 `pendingIdx`；SSE 全局单环无按 agent 订阅；注入固定 `source=webui` 不可定向 | `webui/handler.go:177,178`、`handler_chat.go:625`、`webui/push.go` |

---

## 2. 阶段划分

### Phase A —— 地基修复（安全模式能"不崩地"起来）

- **A1** 真正接活 boot 标识：`cmd/homed/main.go` 设 `ks.BootMode = opt.boot`（该字段现存但无人赋值）。
- **A2** 修 `pluginhost` 对账：`BootMode` 一旦真正为 `"failback"`（=安全模式），跳过 `ExpectedBuiltins()` 全量对账（安全模式按 allowlist 装子集，本就对不上）。语义统一为「安全模式不做内置全量对账，因为它有自己的 allowlist」。

### Phase B —— 安全模式 agent 类型 `safemode`

- **B1** 新建 `internal/agent/safemode/` 包：`init()` 注册 `Descriptor{Type:"safemode"}`，`Construct` 走 `RootHost.SetRoot`（与 main 对称的"根宿主"路径），`Initialize` 挂**极简** hooks：
  - `ContextBudget`：整窗（`b.MaxContext`）
  - `OverflowHandler`：nil（安全模式不裁）
  - `Runtime.Start/Stop`：最小接线（**不**起主 agent 那套蒸馏/归档/维护任务）
  - `Restore`：nil（安全模式不恢复子 agent）
- **B2** 系统提示词来自 `trigger_prompt`（经配置读面 `a.Cfg()` 读 `core.agent.safemode.trigger_prompt` 或 fallback）。
- **B3** 在 `internal/kernelmod/agent/mod.go` 加 `_ "internal/agent/safemode"`（唯一注册入口）。
- **B4** `buildAgent`：若 `ks.BootMode == "failback"`（安全模式），用 `mainType = "safemode"` 覆盖（或读 `core.agent.safemode_type`），其余装配照旧。
- **B5** 安全模式插件 allowlist：`resolveFailbackAllowlist` 已存在，确认其产出（webui/pluginmgr/recoverydiag/…）真正被应用；`recoverydiag` 若缺失则退回核心必备集（见 B6）。
- **B6** `recoverydiag`：先**不重建**插件；安全模式首版只依赖 webui + 最小工具，诊断交给确定性梯子。若后续需要 diag 工具，再补一个内部极简版。

### Phase C —— Boot 状态经 SDK 暴露 + 轮次预算

- **C1** `internal/sdk/status.go`：`KernelStatus` 加 `Boot BootStatus`（字段见 §3）。`internal/sdk` 不受 third_party 0-diff 约束，webui 走 `StatusAPI` 读。
- **C2** `BootStatus` 数据来源：
  - `Mode`：装配期从 `ks.BootMode` 填。
  - `Round/MaxRounds/Exhausted/LastCause`：沿用**文件交接**（worker 拿不到 guard 内存）：guard 每轮 `writeRecoveryTask` 时写 `recovery/rounds.json`；worker 装配期读进 `KernelStatus.Boot`。
- **C3** `kernelstatus.go` 的 `collectKernelStatus` 填 `Boot`。

### Phase D —— 安全模式 agent 常驻（不再 os.Exit）

- **D1** `cmd/homed/main.go` 的 failback 分支改为：先跑确定性梯子（快路，成功即 `exitRecovered` 交回 guard）；**若失败**，不 `os.Exit`，而是**继续进入运行期**（`startRuntime` + `agent.Start`），以 safemode agent 常驻。
- **D2** 常驻期间：`BootStatus.Recovering/Exhausted` 反映状态；webui 得以存活、渲染蓝屏页。
- **D3** 轮次耗尽：safemode agent 经内核控制通道向 guard 请求"继续一轮"（新语义），由 guard 裁决重置失败轮次；**禁止** worker 自续（否则绕过预算）。
- **D4** 「重启」按钮：复用现有 `POST /api/v1/kernel/restart`（`KernelControlAPI.RequestKernelRestart`）。

### Phase E —— WebUI 全面重构（逐步）

- **E1（先做）** 蓝屏页：webui 读 `KernelStatus.Boot`；`Mode==safemode` 时**拦截全站路由**，只渲染蓝屏页（三态：恢复中 / 失败 / 预算耗尽请选择「继续尝试 / 重启」）。页面复用现有静态资源框架。
- **E2** SSE 按 agent 订阅：`/api/v1/chat/events?agent=<id>`，服务端按 `evt.Payload["agent_id"]` 过滤；默认根。
- **E3** 历史按 agent 分桶：`chatHistory` → `map[agentID][]ChatMsg`；`pendingIdx` → `map[agentID]int`；`after=<seq>` 语义不变。
- **E4** 注入可定向：`POST /api/v1/chat` 增可选 `agent_id`，后端据此路由（`SendToChild` 或归属表）。
- **E5** 面板跟实例：订阅 `EventPluginsChanged`/`EventDevicesChanged`，逐 agentID 用 `PluginsAt(agentID)` / `DeviceFace(agentID)` 重算。
- **E6** 更新/关闭/重启三个页面：与 `KernelControlAPI`（restart/shutdown）+ `update` 事件（update_check/progress/result）对齐，独立成页。

---

## 3. `BootStatus` 字段（Phase C 定稿）

```go
type BootStatus struct {
    Mode           string `json:"mode"`                       // normal | safemode
    Recovering     bool   `json:"recovering"`                 // 确定性梯子/恢复 agent 进行中
    Round          int    `json:"round"`                      // 当前恢复轮次
    MaxRounds      int    `json:"max_rounds"`                 // 轮次预算上限
    Exhausted      bool   `json:"exhausted"`                  // 预算耗尽（UI 显示选择页）
    LastCause      string `json:"last_cause,omitempty"`       // 最近失败原因
    HandoffPending bool   `json:"handoff_pending"`            // 恢复成功、待交回主 agent
}
```

---

## 4. 验证

- 每阶段：`go build ./...`、`go vet ./...`。
- Phase B/D：以 `--boot=failback` 起一次，确认根 agent 类型为 `safemode`、插件 allowlist 生效、不 panic。
- Phase C：`GET /api/v1/status` 的 `boot` 段随配置变化。
- Phase E：蓝屏页在 safemode 下拦截、正常模式下放行；SSE 按 agent 过滤。

---

## 5. 风险与回滚

- **Phase A2** 改 pluginhost 对账语义 → 仅影响 failback，正常路径不变。
- **Phase D** 让 failback worker 从"跑完即退"变"常驻" → 影响 guard 轮次判定；需保证常驻时退出码语义仍正确（交回 guard 的路径保持不变）。
- 全部改动**向后兼容**：normal 启动路径逐字不变；`ks.BootMode` 只在 failback 时非空。

---

## 6. 进度记录（本轮已完成）

- [x] **Phase A**：`cmd/homed/main.go` 设 `ks.BootMode = opt.boot`（G1 修复；
      pluginhost `!= "failback"` 分支随之真正生效，G2 一并修复）。
- [x] **Phase B**：新增 `internal/agent/safemode/type.go`（`safemode` 类型，
      根实例范式，极简 hooks）；`kernelmod/agent/mod.go` 加 blank import；
      `buildAgent` 在 `ks.BootMode=="failback"` 时把根类型切到 safemode。
      `internal/agent/agent/types.go` 加 `TypeNameSafeMode`。
- [x] **Phase C**：`internal/sdk/status.go` 加 `BootStatus` + `KernelStatus.Boot`；
      `collectKernelStatus`/`bootStatus()` 读 `kstate.BootMode` + `recovery/rounds.json`；
      `internal/recovery/recovery.go` 加 `Rounds`/`RoundsPath`/`SaveRounds`/`LoadRounds`；
      `guard.go` 在每轮决策点写 `rounds.json`（`writeRounds`）。
- [x] **Phase D**：`cmd/homed/failback.go` 重写为 `runFailbackResident`（常驻轮次循环，
      不再 os.Exit 除非恢复成功）；`main.go` failback 改为运行期后 `go runFailbackResident(...)`；
      `mountRestoreOnReady` 在 failback 下跳过子恢复。轮次预算 worker 侧权威；
      耗尽 → `Exhausted=true` → `waitContinue` 等 `continue.request` 哨兵。
- [x] **Phase E1/E6（部分）**：`internal/plugins/webui/safemode_page.go` 蓝屏页 +
      `safeModeGate` 最外层拦截（业务路径→蓝屏页，API→503 JSON，放行 login/static/status/safemode 端点）；
      路由 `/api/v1/safemode/status`、`/api/v1/safemode/continue`；重启复用 `/api/v1/kernel/restart`。

### 待继续（Phase E 剩余）

- [ ] E2 SSE 按 agent 订阅（`/chat/events?agent=`）。
- [ ] E3 历史按 agent 分桶（`chatHistory`→map，`pendingIdx`→map）。
- [ ] E4 注入可定向（`POST /chat` 增 `agent_id`）。
- [ ] E5 面板订阅 `EventPluginsChanged`/`EventDevicesChanged` 逐 agentID 重算。
- [ ] E6 前端 dashboard.js 增加独立「更新 / 关闭 / 重启」操作页（基于已有 kernelRestart/kernelShutdown kernelUpdate 逻辑重组）。

### 验证

- `go build ./...` = 0；`go vet ./...` 干净。

## 7. 进度记录（第二轮）

- [x] E2 SSE 按 agent 订阅：`addStream(agentFilter)` + `sendToStreams` 按 `payload.agent_id` 过滤（无 `?agent`=全量，兼容旧前端）。
- [x] E3 历史按 agent 分桶：`pendingIdx`→`pendingIdxByAgent` map（`setPendingIdxAt`/`pendingIdxFor`/`pendingAssistantLockedFor`/`shiftPendingLocked`），ChatMsg 写入时盖 `AgentID/AgentType/IsChild`；`/chat/history?agent=` 过滤。
- [x] E4 改向：**不做定向注入**（输入通道归 root agent 管），聊天页只显示 `webui` inputch 的 owner（`updateChatOwner`）。
- [x] 前端 bug 修复：`chatStick !== false`→`=== true`（防"阅读被拉回"）；`buildChatLayout` 保存/回填输入草稿（防"输入被清空"）。
- [x] **agent 类型经基座暴露**：`sdk.AgentsStatus`(+AgentBrief)；基座 `Start()` 注册 `agents` 段（`agentsStatusSnapshot` 读 `a.cfg.TypeName` + `a.children` 的 `Kind()/State()`）；`/runtime` 透出 `agents`。回退了此前"AgentIndex.TypeOf"的错误方向（类型是基座持有的事实，不应经登记表另开一套）。
- [x] 概览页通道拓扑重构：**彻底淘汰 SVG**，改纯 DOM 方块 — 每个 agent 一个方块（左输入 / 中卡片：编号·类型·繁忙率 / 右输出），悬空通道单独一方块；类型无关（只读 `rt.agents` 的 type 字符串）；输入/输出用**方框边缘高亮**（CSS box-shadow 动画）替代光点连线。

### 仍待

- [x] E5 面板刷新：**不接 eventbus**（遵守"插件侧状态不借内核总线"纪律）。拓扑/面板数据一律走 `/api/v1/runtime` 轮询（agents 段=类型+繁忙、input_channels=归属）；插件/设备变更在下一次轮询体现，不订阅 `EventPluginsChanged/DevicesChanged`。
- [ ] E6 前端独立「更新 / 关闭 / 重启」操作页。
- [ ] 液态玻璃视觉（基础已在 CSS，可继续打磨）。
- [ ] 实跑冒烟：`--boot=failback` 验证 safemode 根类型 + 蓝屏页 + 拓扑方块。

## 8. 进度记录（第三轮：拓扑重做 + 澄清）

- [x] **命名澄清**：`rt` 有两义——前端 `state.runtime` 局部变量 vs agent 类型 `rt`=**realtime**。
      把拓扑函数参数 `rt`→`runtimeSnapshot`，消除 `rt.agents` 歧义（那是"runtime 快照的 agents 字段"，与 realtime 无关）。
- [x] **类型真相**：main/resident/rt/worker/safemode 都在同一张 `registry` 表；`rt` 的"实时"只是
      类型声明的能力位 `Meta.AgentCap`（`CapRT`）。拓扑**只读统一 `agents` 段**，绝不按类型名分支。
- [x] **状态数据来源澄清**：SDK `StatusAPI.GetKernelStatus()` 是**拉取式快照**（无变更通知）；
      按"能不接 eventbus 就不接"，拓扑/面板全走 `/api/v1/runtime` 轮询（每 3s）。`agents` 段随轮询刷新。
- [x] **拓扑彻底去除 SVG**：改纯 DOM。
- [x] **squarified treemap 满铺正方形**：面积 ∝ 通道数，全部块（含悬空/空白）拼成 1:1 大正方形、无空洞；
      实测各块 ratio=1.00。
- [x] **增删/变形动画**：键控 DOM diff 复用节点 ⇒ left/top/width/height 过渡（生长/收缩/移动）；
      新增 `.tp-enter` 缩放淡入、移除 `.tp-leave` 缩放淡出；数据变化时块就地变换不重建。

### 仍待

- [ ] E6 独立「更新/关闭/重启」操作页。
- [ ] 液态玻璃视觉打磨（拓扑块已是玻璃拟态基调，可全站统一）。
- [ ] `--boot=failback` 实跑冒烟（safemode 根 + 蓝屏页 + 拓扑）。

## 9. 进度记录（第四轮：E6 内核运维卡 + 液态玻璃）

- [x] **E6 内核运维**：内核页 `renderKernel` 末尾新增「内核运维」卡 —— 更新（检查 `GET /kernel/update` 读 `current/latest/has_update/reason` + 执行 `POST` → 进度经 SSE `update_check/progress/result` 回填）、重启（`kernelRestart`）、关机（`kernelShutdown`，二次确认）。
- [x] SSE 订阅 `update_check/update_progress/update_result` → 回填运维卡状态（跨重启可补到结局）。
- [x] **液态玻璃**：全局 `.card` 升级 —— 更深模糊(20px)+饱和(1.6)、顶部内高光 + `.card::before` 玻璃反光带、多层柔投影、细描边高光。全站一致受益。
- [x] `.ko-*` 运维卡样式（玻璃拟态小卡）。

### 仍待

- [ ] `--boot=failback` 实跑冒烟（safemode 根 + 蓝屏页 + 拓扑）。
- [ ] 拓扑小格"严格正方 vs 铺满"的最终口径确认（当前：铺满优先、格子近方）。

## 10. 进度记录（第五轮：融入现有浅色设计 + 冒烟通过）

**问题**：上一轮把全局 `.card`、`--glass-blur`、`--shadow-*` 改坏了，且拓扑硬编码深色 `rgba`；但 webui 默认是**浅色主题 + CSS 变量体系**，导致页面"丑、脱离现有设计"。

- [x] **回退全局破坏性改动**：撤销 `.card` 的 `overflow:hidden` / `::before` 反光带 / 模糊阴影改动，恢复原设计语言（蓝竖条标题、柔灰卡片、`--glass-border`）。
- [x] **拓扑 CSS 全主题化**：`.tp-tile/.tp-sq/.tp-card/.tp-mid/.tp-grid-*` 全改用 `--bg-input/--border-color/--text-*/--radius-md/--accent`，浅/深主题自适应；无硬编码深色。
- [x] **id 着色重构**：agent id 用 `--text-primary` 深色正文 + **业主色小圆点**（`.tp-dot`），不再用浅 pastel 作文字（浅色下发虚）；类型行仅 `type≠id` 时显示（消除 `main/main` 重复）。
- [x] **去描述性文字**：拓扑标题精简为「通道拓扑」；内核运维卡只留 `更新/重启/关机` 标签+按钮，删除所有 `ko-sub` 长说明；蓝屏页精简冗余段落，仅留「请选择下一步 / 登录入口」。
- [x] **浅/深双主题渲染确认**：真实 dashboard.html+css+js + mock 数据、chromium 无头渲染，两主题下拓扑均融入现有设计（截图 /tmp/real_topo_light.png、/tmp/real_topo_dark2.png）。

### `--boot=failback` 实跑冒烟（通过）

用 `go build` 构建 homed + homed-depgraph，生成 depgraph.bin，`unshare -n`（独立网络命名空间，不碰生产实例端口）跑 `./homed --role=agent --boot=failback`：

- [x] `[agent] failback boot: root agent type overridden to "safemode"` —— 安全模式根类型生效。
- [x] `[safemode:main] security posture: guarded (gate assembled)` + `main started, waiting for IO interrupts` —— safemode 根实例运行、安全门装配。
- [x] `[failback] no recovery task, safemode stays resident (no auto-recovery)` —— **常驻不退出**（重写目标达成）。
- [x] `GET /api/v1/safemode/status` → `{"mode":"safemode","recovering":false,"round":0,"max_rounds":1,"exhausted":true,"last_cause":"no recovery task","handoff_pending":false}`。
- [x] `GET /` → `503` + 蓝屏页 HTML（安全门拦截）。
- [x] `POST /api/v1/safemode/continue` → `{"status":"ok",...}`（重置轮次预算继续）。
- [x] 蓝屏页真实渲染确认（截图 /tmp/safemode_real2.png）。

### 仍待

- [ ] E6 独立「更新/关闭/重启」操作页（当前已并入内核页运维卡）。
- [ ] 恢复轮次预算耗尽 → 「继续」→ 再跑一轮确定性恢复 的**完整闭环**冒烟（需真实 recovery task / 触发崩溃）。

## 11. 进度记录（第六轮：真 BSOD + 恢复闭环冒烟 + 修 bug）

### 蓝屏页重做为真正的 Win10 BSOD

- [x] 纯蓝 `#0078D7` 全屏、Segoe UI 无衬线、左对齐、左上巨大 `:(`。
- [x] 主文案 **"Your agent ran into a problem and needs to restart."**（用户指定）。
- [x] `XX% complete` 进度行（恢复中按轮次递增，耗尽 100%）、`Stop code: AGENT_SAFEMODE_…` + ⧉ 复制（内联 SVG 图标，点击 toast「已复制错误码」）。
- [x] 两态按钮：恢复中→「立即重启」；耗尽→「继续尝试恢复 / 重启内核」。
- [x] 新增 `safeModePercent` / `safeModeStopCode`。真实 serve 渲染确认两态（/tmp/bsod_final.png、/tmp/bsod_recovering.png）。

### 恢复闭环冒烟（真失败→耗尽→继续→再跑）通过

构造 `recovery/recovery_task.json`（rescue 源指向不可达 `10.255.255.1:9`、`max_attempts=1`、`attempt_timeout=3s`），`unshare -n` 跑 `--boot=failback`：

- [x] 第 1 轮 `resident recovery round 1/1` → `unreachable` → `budget 1/1 used, waiting for user choice`；`/status` 返回 `round:1,max_rounds:1,exhausted:true`。
- [x] `POST /api/v1/safemode/continue` → 哨兵被消费 → `continue requested: resetting recovery budget` → **真的再跑一轮**（日志再现 `resident recovery round 1/1`）。
- [x] 进程全程常驻。

### 修 bug：第 2 轮起 rescue 源丢失

- **现象**：`ReloadFromConfig()` 内部 `mgr.Reset()` 清空全部 provider（含 `rescue`），只按 config 源重建；而循环外只 `Register("rescue")`+`SetDefault` 一次 ⇒ 第 2 轮起 `SetDefault("rescue")` 报 `provider rescue not found`，initial/post-network probe 退化为打真实配置源（deepseek），废掉 rescue 本意。
- **修复**（`cmd/homed/failback.go`）：每轮开头 `providerMgr.Register("rescue", rescueProvider)` + `SetDefault("rescue")`。验证：第 2 轮 initial probe 改回走 rescue（`lua transform_request: adapter not loaded`），不再打 deepseek。
- 门禁：`go build ./...`、`GOOS=linux go vet ./cmd/homed/ ./internal/plugins/webui/`、`node --check`、CSS 括号（516/516）全绿。

## 12. 进度记录（第七轮：E6 独立「运维」操作页）

- [x] 新增独立页签「运维」(ops)：更新 / 重启 / 关机 从内核页的「内核运维」卡拆出，成为独立操作页（`renderOps`）。
- [x] `switchTab('ops')` + `<div id="tab-ops">` + 导航项（循环箭头图标）+ i18n `navOps`（运维/Ops）。
- [x] TABS 注册 `ops: { fetch:["status"], render:["renderOps"] }`；更新进度仍经 SSE `update_*` 回填到 `#ko-update-status`（跨页保留）。
- [x] 内核页 `renderKernel` 移除运维卡，止于「插件」卡；删除无用 CSS `.ko-row/.ko-item/.ko-lbl`，保留 `.ko-actions/.ko-status`。
- [x] 真实渲染确认（浅色主题）：/tmp/e6_ops.png、/tmp/e6_kernel_bottom.png。门禁 build/vet/gofmt/node/CSS(513/513) 全绿。
