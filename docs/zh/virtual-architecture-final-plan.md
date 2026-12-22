# 虚拟化收口：授权表归位 / skill 裁剪下沉 / agent0 悬空通道

> 状态：**已落地（2026-12-08 复核，逐项实测状态见第四节）**（2026-12-07 用户裁定）
>
> 起因：worker 没被划分通道却能调 `output_send__qq`；skill 索引在子 agent
> 提示词里断链；悬空通道在彻底虚拟化后无人可见。根因都是同一个形态——
> **虚拟对象本应让每个 agent 认为自己独占一个完整、已裁剪的世界，但
> 授权事实/裁剪逻辑散落在基座类型与 agent 模块里，靠类型抄写串起来，
> 漏一处就静默失效**。

---

## 一、用户裁定（原话要点）

1. 「虚拟对象本身就是为了让 agent 认为自己独占一个完整的授权」——授权事实
   必须跟"被裁剪的对象"同层，不能塞进基座。
2. 「agentfact 我从来没设计过」——`AgentFacts` 是 2026-11-18 五表合一的副产物，
   **删除**，不是保留兼容。
3. 「mergePluginSections 为什么是类型做？应该基座做」——提示词段/skill 的
   插件可见性裁剪下沉到基座虚拟面。
4. 「悬空通道挂 agentid 全 0 的 agent；agent0 是内核内部虚拟 agent，type 是
   kernel；adminchild 中列未分配通道就是读它的通道；input_channels view=all
   即它的通道；根兜底不再保留」。
5. 「rtch 不会自动划分通道」——rt 的 outputch 由 `AssignRealtime` 显式划，
   不划就停在 agent0 名下。

## 二、三层虚拟架构（现状与目标）

```text
真实事实层（唯一）：
  plghost (plugin.Registry)   → 插件/工具/stage/skill/grant
  device (Device)             → 设备表/通道表/inputch 归属表/输出授权表（已搬）
  kernelmod/agent (agentreg)  → 实例管理记录（ID/Type/ParentID/Arg/WorkDir/Lifecycle/Created）
  security (Runtime)          → 工具策略判定 + 凭据/内容/路径/日志（本职）

虚拟对象层（每 agentID 一份，现算，不缓存）：
  virtualHost (plghost)  → 按 grant 裁 插件/工具可见性
  DeviceView (device)    → 按授权表裁 通道/设备/设备工具；按 plugin visible 裁段
  （基座 a.PluginHost() / a.DeviceFaceOf() / a.PromptSections() 取）

agent 类型层（main/resident/rtchild/worker/safemode）：
  只构造自己的业务（人格/提示词模板/调度/任务），**不搬运任何授权事实**。
  经 registry.Instantiate 一处创建，授权由那里统一转交。
```

现状缺陷：`AgentFacts` 把六档授权 + LongtimeProfile 塞进 agent 模块的记录表；
`mergePluginSections` 只在 mainagent；悬空通道用 `Owner=""` 特殊状态。

---

## 三、施工块（四块，各自提交，各自三绿）

### 块 1：删除 `AgentFacts`（授权/档位归位）

- 六档授权（`AllowedTools/AddTools/DenyTools/AllowedPlugins/AddPlugins/DenyPlugins`）
  → 归 **plghost**（`plugin.Registry` 的 `Grant`/`SetGrant`，唯一事实源）
- `LongtimeProfile` → 归 **security**（Runtime 自持 `agentID→profile` 表，
  `SetLongtimeProfile`/`LongtimeProfile` 改读写它）
- `AgentRecord` 删 `Facts` 字段，只留实例管理字段
- `kernelapi.AgentIndex.Facts(...)` 从接口删除；`agentreg.Store.Facts` /
  snapshot clone 删除
- 相关调用点：`security/principals_facts.go`、`agentscope.go`、
  `plugin/registry.go grantFromFacts/GrantOf`

### 块 2：工具/插件授权一处收口（类型不参与）

- `registry.Instantiate` 在 construct 前解析 `GrantArg`（六档已解析），
  经 `kernelapi.OutputGrantWriter` 同款窄接口把六档写进 plghost `SetGrant`
  （新窄接口避免 registry import plugin）
- plghost 把六档推注给 security（判 `CheckTool` 用），单向 plghost→security，
  不形成环；security 不再读任何基座事实
- 删除：resident/rtchild 的六档抄写、worker 的 `AllowedTools:nil`、
  `AgentConfig` 六档、基座 `toolAllowSet/toolDenySet`、`recordFacts` 六档
- 渲染改问虚拟对象：`a.PluginHost().ToolTable(...)` / `DeviceFace`，
  不再读 `a.cfg` 副本

### 块 3：skill/提示词段裁剪下沉基座

- `mergePluginSections` 从 `mainagent/promptsections.go` 搬进基座
  `agent/promptsec_surface.go`
- `a.PromptSections()` 返回**已按 `DeviceFace.PluginVisible` 裁过**的段
  （nil gate ⇒ 有来源的段保守剔除）
- 所有类型（main/resident/rtchild/worker/safemode）统一调 `a.PromptSections()`；
  删 mainagent 私有副本
- 判据：被 deny 插件的 skill 段在子 agent 提示词里不出现，且 skill_list 也看不到

### 块 4：agent0 悬空通道

- 定义 `AgentID` 常量：`const KernelAgentID types.AgentID = "00000000"`（可读全 0）
- `agent0` 是一条真实 `AgentRecord{ID:"00000000", Type:"kernel"}`，装配期注册
- 所有现 `Owner==""` 的未分配/悬空通道归属改为 agent0
- `input_channels view=all` 读 agent0 的通道表（`admin_child` 的未分配视图同理）
- 删除"根兜底"（`!Orphaned` 时输入归根）逻辑：未分配一律 agent0
- rt outputch 由 `AssignRealtime` 显式划，不划则停在 agent0

---

## 四、验收判据

- [x] `AgentFacts` 类型、`AgentRecord.Facts` 字段、`AgentIndex.Facts` 生产引用已清零（仅剩注释）
- [~] 六档授权唯一事实源**实际落在 `device` 的 `toolGrantTable`**（提交 `2eb1b01e`），而非原计划的 plghost；`outputGrantTable` 同样在 device
- [x] worker `arg` 无六档 ⇒ 授权为空（授权由 `registry.Instantiate` 用实例真 id 转交，`28f7f8d8`）
- [x] skill 段裁剪在基座生效（`a.PromptSections()` / `SystemPromptWithSections()`）；**2026-12-08 补回断链的 `FacPromptSections`**（由 plghost 内建并由 plugin-host Provide）
- [x] `a.PromptSections()` 是唯一裁剪入口，类型里零 `mergePluginSections`
- [x] agent0 记录存在（`KernelAgentID = "00000000"`, `type="kernel"`）；未分配通道 Owner=agent0；`view=unassigned` 读它
- [~] **输入路由的根兜底仍保留**（`internal/agent/agent/inputroute.go`：`entry.Owner == "" || KernelAgentID || a.id` → 根处理；`Orphaned` 才进 stash）；`outputGrantTable` 注释也仍保留根未声明=完整授权
- [x] 三绿：`go build ./...` / `go vet ./...` / `gofmt` 全过
- [ ] 真内核 e2e 全套回归（本轮未重跑全套，仅做过 `FacPromptSections` 冒烟验证）
- [ ] 带 onnx 构建 + 部署 + 生产验证

## 四之二、已澄清：两项**不是**同形缺陷（复核后撤销）

### LLM provider 源 —— 已是按 agentID 索引的虚拟源

复核 `kernelmod/llm/client.go`：`LLMClient` 是**按值查询的设施**，不是全局表：
- `ActiveSource(agentID)` 按 ID 查活动源（`activeByAgent` map，client.go:46,58）
- `Complete/Stream(req)` 的 `req.AgentID` + `req.Preferred` 每次现算候选链
  （`resolve(req)`，`client.go:127`）—— 没有"每实例可见的源表"需要算定

基座持 `LLMClient` 相当于持"虚拟源入口"，与 device/plghost 不同（它们有
需要算定的授权表，不虚拟化会导致渲染/执行分叉）。再造 `VirtualLLM(agentID)`
只是把 `req.AgentID` 固化进对象，对多轮切源反而不对。**结论：不改。**

### SecretStore —— 基座持有是本职，不是越权

`a.SecretStore()` 的三个消费者都在基座职责内：
- `mainagent/toolcall.go:193`：工具结果出向脱敏（明文→别名）
- `agent/kernel_tools.go:90`：`secret_submit/list/forget` 内核族工具（Handle 在基座）
- `mainagent/distill.go:717`：记忆候选清洗（防明文进长期记忆）

device 侧 `outchan.go` 用的是 `scope.gate.Store().Fill`（执行前回填别名→明文），
与基座这三个是**不同阶段**（出向 vs 执行前），不是两份事实。**结论：不改。**

> 这两条曾在初稿里误记为"同形缺陷"，复核后撤销 —— 记为去伪存真的结论。

## 五、不做的事

- 不改 security 的工具策略三层机制（profile/principal/policy）——只换它的六档事实来源
- 不改通道授权表（已在 device，本次沿用）
- 不改类型自己的调度/记忆/人格实现
- 不新增 `_test.go`（本仓零进程内判据纪律）；临时探针用完即删
