# 判据总表（历史存档，截至 a3b23088 / 2026-12-04）

> 本文件是 ARCHITECTURE.md §八 的存档。其中所有判据在 a3b23088 已删除
> （本仓零进程内判据，用户裁定）。**不要按本文找文件** —— 它们不存在。
> 存档目的：记录"曾经守过什么"，供将来若重新引入判据时参考。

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
