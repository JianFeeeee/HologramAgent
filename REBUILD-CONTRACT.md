# 重建契约（从编译产物反推，**唯一事实源**）

> 提取自 `/var/tmp/e2e/homed-e2e`（2026-11-29 19:21 构建，带完整 DWARF）。
> **只有当时真实编译通过的东西才会出现在这里。** 重建时逐条对照：字段顺序与类型必须一致。


---

## 当前源码里**缺失**的函数（与二进制对差）

> 判法：DWARF 里有该函数，但当前源码里 `func ... name(` 搜不到。
> 这就是「要补的清单」—— 不含 `init` / CGO 包装等噪声。


### `internal/plugin`  (28 项)
```text
  (*Registry).IOManager
  (*Registry).PluginMgrFor
  (*Registry).PluginsAt
  (*Registry).SetAgentIndex
  (*Registry).SetKernelConfig
  (*procPluginAdapter).Alive
  (*procPluginAdapter).Close
  (*procPluginAdapter).Name
  (*procPluginAdapter).PID
  (*procPluginAdapter).Stop
  (*virtualHost).DisablePlugin
  (*virtualHost).EnablePlugin
  (*virtualHost).IsPluginDisabled
  (*virtualHost).IsPluginRuntimeStopped
  (*virtualHost).ListDisabledPlugins
  (*virtualHost).ListPluginRuntimes
  (*virtualHost).PluginDir
  (*virtualHost).PluginMetas
  (*virtualHost).PluginRuntime
  (*virtualHost).ReloadPlugins
  (*virtualHost).RemovePlugin
  (*virtualHost).StartPlugin
  (*virtualHost).StopAndUnload
  (*virtualHost).StopPlugin
  (*virtualHost).Visible
  (*virtualHost).gateWrite
  grantFromFacts
  mergeGrants
```

### `internal/sdk`  (22 项)
```text
  (*PluginSDK).DocMemory
  (*PluginSDK).InjectInputMediaOpts
  (*PluginSDK).InjectInputMediaSyncOpts
  (*PluginSDK).InjectInputSyncOpts
  (*PluginSDK).InjectInterruptMedia
  (*PluginSDK).InjectInterruptMediaOpts
  (*PluginSDK).InjectInterruptTextOpts
  (*PluginSDK).InjectTextOpts
  (*PluginSDK).Memory
  (*PluginSDK).PluginMgrFor
  (*PluginSDK).PluginsAt
  (*PluginSDK).RegisterInputChannel
  (*PluginSDK).RegisterOutputChannel
  (*PluginSDK).RegisterPluginAPI
  (*PluginSDK).RegisterProxy
  (*PluginSDK).RegisterStage
  (*PluginSDK).RegisterTool
  (*PluginSDK).Secrets
  (*PluginSDK).Security
  (*PluginSDK).SetAutoRestart
  (*PluginSDK).Social
  (*PluginSDK).TextMemory
```

### `internal/kernelmod/device`  (12 项)
```text
  (*Device).SetAgentIndex
  (*DeviceView).AssignChannel
  (*DeviceView).AssignChannelWithCapability
  (*DeviceView).OrphanChannel
  (*DeviceView).Real
  (*DeviceView).RestoreChannelsOnReady
  (*DeviceView).RunStage
  (*DeviceView).channelAssignable
  (*Module).Init
  (*Module).Name
  (*Module).Provides
  (*Module).Requires
```

### `internal/plugins/skillmgr`  (9 项)
```text
  (*Plugin).buildIndexBySource
  (*Plugin).getForCaller
  (*Plugin).publishedSections
  (*Plugin).removeByPath
  (*Plugin).setPublishedSections
  (*Plugin).snapshotForCaller
  pluginTableSet
  skillSectionName
  skillSectionPrefix
```

### `internal/kernelmod/pluginhost`  (5 项)
```text
  (*Module).Init
  (*Module).Name
  (*Module).Provides
  (*Module).Requires
  resolveWebUIOverride
```

### `internal/kernelmod/update`  (4 项)
```text
  (*Module).Init
  (*Module).Name
  (*Module).Provides
  (*Module).Requires
```

### `internal/kernelmod/tracker`  (4 项)
```text
  (*Module).Init
  (*Module).Name
  (*Module).Provides
  (*Module).Requires
```

### `internal/kernelmod/tool`  (4 项)
```text
  (*Module).Init
  (*Module).Name
  (*Module).Provides
  (*Module).Requires
```

### `internal/kernelmod/supervisor`  (4 项)
```text
  (*Module).Init
  (*Module).Name
  (*Module).Provides
  (*Module).Requires
```

### `internal/kernelmod/stagehost`  (4 项)
```text
  (*Module).Init
  (*Module).Name
  (*Module).Provides
  (*Module).Requires
```

### `internal/kernelmod/security`  (4 项)
```text
  (*Module).Init
  (*Module).Name
  (*Module).Provides
  (*Module).Requires
```

### `internal/kernelmod/onnx`  (4 项)
```text
  (*Module).Init
  (*Module).Name
  (*Module).Provides
  (*Module).Requires
```

### `internal/kernelmod/multimodal`  (4 项)
```text
  (*Module).Init
  (*Module).Name
  (*Module).Provides
  (*Module).Requires
```

### `internal/kernelmod/migration`  (4 项)
```text
  (*Module).Init
  (*Module).Name
  (*Module).Provides
  (*Module).Requires
```

### `internal/kernelmod/lua`  (4 项)
```text
  (*Module).Init
  (*Module).Name
  (*Module).Provides
  (*Module).Requires
```

### `internal/kernelmod/llm`  (4 项)
```text
  (*Module).Init
  (*Module).Name
  (*Module).Provides
  (*Module).Requires
```

### `internal/kernelmod/kernelbus`  (4 项)
```text
  (*Module).Init
  (*Module).Name
  (*Module).Provides
  (*Module).Requires
```

### `internal/kernelmod/config`  (4 项)
```text
  (*Module).Init
  (*Module).Name
  (*Module).Provides
  (*Module).Requires
```

### `internal/kernelmod/agent`  (4 项)
```text
  (*Module).Init
  (*Module).Name
  (*Module).Provides
  (*Module).Requires
```

### `internal/agent/rtchild`  (4 项)
```text
  (*M).rtEntryOf
  (*rtChild).evaluateWindow
  (*rtChild).snapshotHistory
  rtWindowPlan
```

### `internal/plugins/webui`  (3 项)
```text
  (*Plugin).resolveAddr
  (*gzipResponseWriter).Header
  (*statusWriter).Header
```

### `internal/agent/mainagent`  (3 项)
```text
  (*Module).pluginVisibleGate
  mergePluginSections
  sectionVisibleWith
```

### `internal/agent/worker`  (2 项)
```text
  compressWorkerContext
  workerContextWindow
```

### `internal/agent/io`  (2 项)
```text
  (*ChannelRegistry).SetOnChange
  (*ChannelRegistry).fireOnChange
```

### `internal/agent/agentreg`  (2 项)
```text
  (*Store).ParentOf
  cloneFacts
```

### `internal/plugins/pluginmgr`  (1 项)
```text
  (*Plugin).pluginMgrFor
```

### `internal/security`  (1 项)
```text
  (*PrincipalPolicy).IsZero
```

### `internal/agent/kit`  (1 项)
```text
  withCallerAgent
```


---

## 第 5 层 device（唯一内化层）

### 结构体

**`internal/kernelmod/device.Device`** size=136

```text
   0  io                       *internal/agent/io.IOManager
   8  plugins                  internal/kernelapi.PluginHost
  24  tools                    *internal/agent/kit.ToolRegistry
  32  stages                   *internal/agent/kit.StageHostType
  40  exe                      *internal/kernelmod/device.Executor
  48  bus                      internal/kernelapi.EventBus
  64  subs                     *internal/kernelmod/device.subs
  72  subsMu                   sync.RWMutex
  96  pendingRestoreMu         sync.Mutex
 104  pending                  *internal/kernelmod/device.pendingRestore
 112  agentIndex               internal/kernelapi.AgentIndex
 128  restoreDone              sync/atomic.Bool
```

**`internal/kernelmod/device.DeviceView`** size=216

```text
   0  pluginTools              []internal/agent/io.ToolDef
  24  pluginToolIndex          map[string]int
  32  channels                 []internal/agent/io.ChannelInfo
  56  channelIndex             map[string]int
  64  inputs                   []internal/agent/io.InputChannel
  88  io                       *internal/agent/io.IOView
  96  plugins                  internal/kernelapi.PluginHost
 112  stages                   *internal/kernelmod/device.VirtualStageHost
 120  exe                      *internal/kernelmod/device.Executor
 128  agentID                  string
 144  owner                    *internal/kernelmod/device.Device
 152  kernelTools              []internal/kernelapi.KernelToolDef
 176  slotTools                []internal/agent/registry.Tool
 200  isChild                  bool
 208  sourceTools              *internal/agent/kit.ToolRegistry
```

**`internal/kernelmod/device.ExecDeps`** size=48

```text
   0  IO                       internal/kernelmod/device.IOAccess
  16  Security                 internal/kernelmod/device.SecurityAccess
  32  Tools                    internal/kernelmod/device.ToolAccess
```

**`internal/kernelmod/device.Executor`** size=8

```text
   0  deps                     *internal/kernelmod/device.ExecDeps
```

**`internal/kernelmod/device.Module`** size=0

```text
```

**`internal/kernelmod/device.VirtualStageHost`** size=32

```text
   0  real                     *internal/agent/kit.StageHostType
   8  agentID                  string
  24  allowed                  func(string)
```

**`internal/kernelmod/device.ioAccess`** size=8

```text
   0  m                        *internal/agent/io.IOManager
```

**`internal/kernelmod/device.pendingRestore`** size=24

```text
   0  dataDir                  string
  16  reg                      *internal/agent/io.ChannelRegistry
```

**`internal/kernelmod/device.persistedChannel`** size=48

```text
   0  Name                     string
  16  Owner                    string
  32  Orphaned                 bool
  40  Capacity                 int
```

**`internal/kernelmod/device.persistedChannels`** size=32

```text
   0  Version                  int
   8  Channels                 []internal/kernelmod/device.persistedChannel
```

**`internal/kernelmod/device.securityAccess`** size=16

```text
   0  g                        internal/kernelapi.SecurityGate
```

**`internal/kernelmod/device.subs`** size=8

```text
   0  ids                      map[string]bool
```

**`internal/kernelmod/device.toolAccess`** size=8

```text
   0  r                        *internal/agent/kit.ToolRegistry
```

**`internal/kernelmod/device.toolOutcome`** size=40

```text
   0  Text                     string
  16  Raw                      interface
  32  Denied                   bool
```

### 函数与方法

```text
kernelmod/device.(*Device).Executor(d *internal/kernelmod/device.Device)
kernelmod/device.(*Device).RegisterExtSlot(d *internal/kernelmod/device.Device, ownerAgentID string, tools []internal/agent/registry.Tool)
kernelmod/device.(*Device).RestoreChannelsOnReady(d *internal/kernelmod/device.Device)
kernelmod/device.(*Device).SetAgentIndex(d *internal/kernelmod/device.Device, idx internal/kernelapi.AgentIndex)
kernelmod/device.(*Device).SetEventBus(d *internal/kernelmod/device.Device, bus internal/kernelapi.EventBus)
kernelmod/device.(*Device).SetPendingRestore(d *internal/kernelmod/device.Device, dataDir string, reg *internal/agent/io.ChannelRegistry)
kernelmod/device.(*Device).SubscribePluginsChanged(d *internal/kernelmod/device.Device, bus internal/kernelapi.EventBus)
kernelmod/device.(*Device).Tools(d *internal/kernelmod/device.Device)
kernelmod/device.(*Device).VirtualDevice(d *internal/kernelmod/device.Device, agentID string, isChild bool, allowedOutputs []string)
kernelmod/device.(*Device).VirtualStageHost(d *internal/kernelmod/device.Device, agentID string, allowed func(string))
kernelmod/device.(*Device).affectedBy(d *internal/kernelmod/device.Device, target string, plugin string)
kernelmod/device.(*Device).onPluginsChanged(d *internal/kernelmod/device.Device, evt *internal/kernelapi/model.Event)
kernelmod/device.(*Device).publishChannelsChanged(d *internal/kernelmod/device.Device)
kernelmod/device.(*Device).publishDevicesChanged(d *internal/kernelmod/device.Device, agentID string, reason string, plugin string)
kernelmod/device.(*Device).registerSub(d *internal/kernelmod/device.Device, agentID string)
kernelmod/device.(*Device).registeredIDs(d *internal/kernelmod/device.Device)
kernelmod/device.(*Device).virtualPlugins(d *internal/kernelmod/device.Device, agentID string)
kernelmod/device.(*DeviceView).AgentID(v *internal/kernelmod/device.DeviceView)
kernelmod/device.(*DeviceView).AssignChannel(v *internal/kernelmod/device.DeviceView, name string, agentID string, capacity int)
kernelmod/device.(*DeviceView).AssignChannelWithCapability(v *internal/kernelmod/device.DeviceView, name string, agentID string, capacity int, wantCap internal/agent/io.OutputCapability, agentCap internal/agent/io.OutputCapability)
kernelmod/device.(*DeviceView).Execute(v *internal/kernelmod/device.DeviceView, ctx context.Context, h internal/agent/api.AgentHandle, calls []internal/agent/api.ToolCall)
kernelmod/device.(*DeviceView).KernelToolDefs(v *internal/kernelmod/device.DeviceView)
kernelmod/device.(*DeviceView).OrphanChannel(v *internal/kernelmod/device.DeviceView, name string)
kernelmod/device.(*DeviceView).PluginToolParallelSafe(v *internal/kernelmod/device.DeviceView, name string)
kernelmod/device.(*DeviceView).PluginTools(v *internal/kernelmod/device.DeviceView)
kernelmod/device.(*DeviceView).Plugins(v *internal/kernelmod/device.DeviceView)
kernelmod/device.(*DeviceView).Real(v *internal/kernelmod/device.DeviceView)
kernelmod/device.(*DeviceView).RegisterExtSlot(v *internal/kernelmod/device.DeviceView, ownerAgentID string, tools []internal/agent/registry.Tool)
kernelmod/device.(*DeviceView).RestoreChannelsOnReady(v *internal/kernelmod/device.DeviceView)
kernelmod/device.(*DeviceView).RunStage(v *internal/kernelmod/device.DeviceView, stage sdk:sdk.Stage, ctx *sdk:sdk.StageContext)
kernelmod/device.(*DeviceView).SlotTools(v *internal/kernelmod/device.DeviceView)
kernelmod/device.(*DeviceView).ToolDefOf(v *internal/kernelmod/device.DeviceView, name string)
kernelmod/device.(*DeviceView).Tools(v *internal/kernelmod/device.DeviceView)
kernelmod/device.(*DeviceView).channelAssignable(v *internal/kernelmod/device.DeviceView, name string, agentID string)
kernelmod/device.(*DeviceView).computeChannels(v *internal/kernelmod/device.DeviceView)
kernelmod/device.(*DeviceView).computeInputs(v *internal/kernelmod/device.DeviceView, isChild bool)
kernelmod/device.(*DeviceView).computeKernelTools(v *internal/kernelmod/device.DeviceView)
kernelmod/device.(*DeviceView).computePluginTools(v *internal/kernelmod/device.DeviceView)
kernelmod/device.(*DeviceView).computeSlotTools(v *internal/kernelmod/device.DeviceView)
kernelmod/device.(*DeviceView).pluginAllowed(v *internal/kernelmod/device.DeviceView, owner string)
kernelmod/device.(*Executor).Execute(x *internal/kernelmod/device.Executor, ctx context.Context, h internal/agent/api.AgentHandle, calls []internal/agent/api.ToolCall)
kernelmod/device.(*Module).Init(~p0 *internal/kernelmod/device.Module, ks *internal/kstate.State)
kernelmod/device.(*Module).Name(~p0 *internal/kernelmod/device.Module)
kernelmod/device.(*Module).Provides(~p0 *internal/kernelmod/device.Module)
kernelmod/device.(*Module).Requires(~p0 *internal/kernelmod/device.Module)
kernelmod/device.(*VirtualStageHost).RunStage(v *internal/kernelmod/device.VirtualStageHost, stage sdk:sdk.Stage, ctx *sdk:sdk.StageContext)
kernelmod/device.(*ioAccess).IO(a *internal/kernelmod/device.ioAccess)
kernelmod/device.(*securityAccess).SecurityGate(a *internal/kernelmod/device.securityAccess)
kernelmod/device.(*toolAccess).ToolRegistry(a *internal/kernelmod/device.toolAccess)
kernelmod/device.LoadChannels(dataDir string)
kernelmod/device.Module.Init(~p0 internal/kernelmod/device.Module, ks *internal/kstate.State)
kernelmod/device.Module.Name()
kernelmod/device.Module.Provides()
kernelmod/device.Module.Requires()
kernelmod/device.NewDevice(io *internal/agent/io.IOManager, plugins internal/kernelapi.PluginHost, tools *internal/agent/kit.ToolRegistry, stages *internal/agent/kit.StageHostType, exe *internal/kernelmod/device.Executor)
kernelmod/device.NewExecutor(io *internal/agent/io.IOManager, gate internal/kernelapi.SecurityGate, tools *internal/agent/kit.ToolRegistry)
kernelmod/device.RestoreChannels(dataDir string, reg *internal/agent/io.ChannelRegistry, restored int, skipped int)
kernelmod/device.SaveChannels(dataDir string, reg *internal/agent/io.ChannelRegistry)
kernelmod/device.batchParallelSafe(calls []internal/agent/api.ToolCall, deps *internal/kernelmod/device.ExecDeps)
kernelmod/device.channelsDir(dataDir string)
kernelmod/device.checkOutputGate(deps *internal/kernelmod/device.ExecDeps, agentID string, isChild bool, channel string)
kernelmod/device.dispatch(ctx context.Context, deps *internal/kernelmod/device.ExecDeps, h internal/agent/api.AgentHandle, tc internal/agent/api.ToolCall)
kernelmod/device.executeOne(ctx context.Context, deps *internal/kernelmod/device.ExecDeps, h internal/agent/api.AgentHandle, tc internal/agent/api.ToolCall)
kernelmod/device.executeWithBounds(ctx context.Context, deps *internal/kernelmod/device.ExecDeps, h internal/agent/api.AgentHandle, tc internal/agent/api.ToolCall, out internal/kernelmod/device.toolOutcome)
kernelmod/device.failAll(calls []internal/agent/api.ToolCall, msg string)
kernelmod/device.fmtDuration(d time.Duration)
kernelmod/device.guardDeclaredArgs(deps *internal/kernelmod/device.ExecDeps, h internal/agent/api.AgentHandle, tc internal/agent/api.ToolCall)
kernelmod/device.init.0()
kernelmod/device.ioAccess.IO(a internal/kernelmod/device.ioAccess)
kernelmod/device.logTool(agentID string, format string, args []interface)
kernelmod/device.outputChannelOf(name string)
kernelmod/device.pathDirection(toolName string)
kernelmod/device.resolveToolTimeout(deps *internal/kernelmod/device.ExecDeps, toolName string)
kernelmod/device.reviewToolOutput(deps *internal/kernelmod/device.ExecDeps, agentID string, isChild bool, tool string, text string)
kernelmod/device.runBatch(ctx context.Context, deps *internal/kernelmod/device.ExecDeps, h internal/agent/api.AgentHandle, calls []internal/agent/api.ToolCall)
kernelmod/device.runOne(ctx context.Context, deps *internal/kernelmod/device.ExecDeps, h internal/agent/api.AgentHandle, tc internal/agent/api.ToolCall)
kernelmod/device.runStage(h internal/agent/api.AgentHandle, stage sdk:sdk.Stage, tc internal/agent/api.ToolCall, result *sdk:sdk.ToolResult)
kernelmod/device.scrubToolOutput(deps *internal/kernelmod/device.ExecDeps, agentID string, isChild bool, tool string, text string)
kernelmod/device.securityAccess.SecurityGate(a internal/kernelmod/device.securityAccess)
kernelmod/device.securityCheckNetwork(deps *internal/kernelmod/device.ExecDeps)
kernelmod/device.securityCheckPath(deps *internal/kernelmod/device.ExecDeps, direction string, path string)
kernelmod/device.securityCheckTool(deps *internal/kernelmod/device.ExecDeps, agentID string, isChild bool, tool string)
kernelmod/device.stageDenialText(ctx *sdk:sdk.StageContext, tool string)
kernelmod/device.toolAccess.ToolRegistry(a internal/kernelmod/device.toolAccess)
kernelmod/device.toolDefOf(deps *internal/kernelmod/device.ExecDeps, name string)
kernelmod/device.toolParallelSafe(deps *internal/kernelmod/device.ExecDeps, name string)
```


---

## 契约层 kernelapi

### 结构体

**`internal/kernelapi.AllFailedError`** size=40

```text
   0  Reasons                  []string
  24  Last                     error
```

**`internal/kernelapi.KernelToolDef`** size=72

```text
   0  Name                     string
  16  Description              string
  32  Properties               map[string]interface
  40  Required                 []string
  64  OutputGate               bool
```

**`internal/kernelapi.LLMRequest`** size=48

```text
   0  AgentID                  string
  16  Preferred                string
  32  Request                  *internal/agent/api.CompletionRequest
  40  NoRetry                  bool
```

**`internal/kernelapi.LLMSourceInfo`** size=24

```text
   0  Name                     string
  16  Vision                   bool
  17  Audio                    bool
  18  Available                bool
```

**`internal/kernelapi.MultimodalStatus`** size=32

```text
   0  Provider                 string
  16  Error                    string
```

**`internal/kernelapi/model.AbstainReason`** size=64

```text
   0  Query                    string
  16  Ratio                    float64
  24  Matched                  []string
  48  Notice                   string
```

**`internal/kernelapi/model.AgentFacts`** size=184

```text
   0  AllowedOutputs           []string
  24  AllowedTools             []string
  48  AddTools                 []string
  72  DenyTools                []string
  96  AllowedPlugins           []string
 120  AddPlugins               []string
 144  DenyPlugins              []string
 168  LongtimeProfile          string
```

**`internal/kernelapi/model.AgentRecord`** size=288

```text
   0  ID                       string
  16  Type                     string
  32  ParentID                 string
  48  Arg                      map[string]interface
  56  Facts                    internal/kernelapi/model.AgentFacts
 240  WorkDir                  string
 256  Lifecycle                string
 272  Created                  string
```

**`internal/kernelapi/model.ArbitrationResult`** size=64

```text
   0  Kept                     []internal/kernelapi/model.BlockHit
  24  Superseded               []internal/kernelapi/model.BlockHit
  48  Status                   string
```

**`internal/kernelapi/model.BlockHit`** size=384

```text
   0  Block                    internal/kernelapi/model.MemoryBlock
 376  Score                    float64
```

**`internal/kernelapi/model.BlockModality`** size=16

```text
   0  str                      *uint8
   8  len                      int
```

**`internal/kernelapi/model.BlockRecallQuery`** size=80

```text
   0  Vector                   []float64
  24  Fingerprint              string
  40  TopK                     int
  48  MinScore                 float64
  56  Modality                 internal/kernelapi/model.BlockModality
  72  ExcludeText              bool
  73  SkipCentroid             bool
```

**`internal/kernelapi/model.BlockRole`** size=16

```text
   0  str                      *uint8
   8  len                      int
```

**`internal/kernelapi/model.ColdDoc`** size=272

```text
   0  ID                       string
  16  Summary                  string
  32  Content                  string
  48  Events                   []internal/kernelapi/model.ColdEvent
  72  CreatedAt                time.Time
  96  UpdatedAt                time.Time
 120  Source                   string
 136  Meta                     map[string]string
 144  AccessCount              int
 152  LastAccess               time.Time
 176  ArchiveAttempts          int
 184  ArchiveLastError         string
 200  Blocks                   []internal/kernelapi/model.MemoryBlock
 224  Vector                   internal/tfidf.Vector
 232  DenseVec                 []float64
 256  DenseFP                  string
```

**`internal/kernelapi/model.ColdEvent`** size=144

```text
   0  Timestamp                time.Time
  24  Source                   string
  40  ToolsUsed                []string
  64  ToolResults              []internal/kernelapi/model.ToolResultItem
  88  NoMemory                 bool
  96  ToolCalls                []internal/kernelapi/model.ToolCallItem
 120  Blocks                   []internal/kernelapi/model.MemoryBlock
```

**`internal/kernelapi/model.ColdHit`** size=16

```text
   0  Doc                      *internal/kernelapi/model.ColdDoc
   8  Score                    float64
```

**`internal/kernelapi/model.ContextEntry`** size=192

```text
   0  Timestamp                time.Time
  24  Source                   string
  40  Content                  string
  56  Response                 string
  72  NoMemory                 bool
  80  ReasoningContent         string
  96  ToolCalls                []internal/kernelapi/model.ToolCallItem
 120  ToolsUsed                []string
 144  ToolResults              []internal/kernelapi/model.ToolResultItem
 168  Blocks                   []internal/kernelapi/model.MemoryBlock
```

**`internal/kernelapi/model.Decision`** size=24

```text
   0  Allowed                  bool
   8  Reason                   string
```

**`internal/kernelapi/model.DeleteResult`** size=16

```text
   0  Blocks                   int
   8  Edges                    int
```

**`internal/kernelapi/model.Direction`** size=16

```text
   0  str                      *uint8
   8  len                      int
```

**`internal/kernelapi/model.Entity`** size=128

```text
   0  MatchRank                int
   8  Seq                      int64
  16  ID                       int64
  24  Name                     string
  40  Type                     string
  56  MentionCount             int
  64  CreatedAt                time.Time
  88  UpdatedAt                time.Time
 112  BlockKey                 string
```

**`internal/kernelapi/model.Event`** size=48

```text
   0  Type                     internal/kernelapi/model.EventType
  16  Source                   string
  32  Payload                  map[string]interface
  40  Timestamp                int64
```

**`internal/kernelapi/model.EventType`** size=16

```text
   0  str                      *uint8
   8  len                      int
```

**`internal/kernelapi/model.Evt`** size=80

```text
   0  Alias                    string
  16  Kind                     string
  32  Where                    string
  48  Len                      int
  56  Merged                   bool
  64  At                       string
```

**`internal/kernelapi/model.Finding`** size=80

```text
   0  Kind                     internal/kernelapi/model.FindingKind
  16  Where                    string
  32  Rule                     string
  48  Offset                   int
  56  Length                   int
  64  At                       string
```

**`internal/kernelapi/model.FindingKind`** size=16

```text
   0  str                      *uint8
   8  len                      int
```

**`internal/kernelapi/model.FusedHit`** size=88

```text
   0  BlockID                  string
  16  Text                     string
  32  Score                    float64
  40  VectorHit                float64
  48  SymbolHit                float64
  56  ExactHit                 bool
  64  Why                      []string
```

**`internal/kernelapi/model.ImportOptions`** size=56

```text
   0  Dir                      string
  16  Category                 string
  32  DryRun                   bool
  40  MaxItems                 int
  48  IncludeMedia             bool
```

**`internal/kernelapi/model.ImportStats`** size=88

```text
   0  Imported                 int
   8  Skipped                  int
  16  Failed                   int
  24  Media                    int
  32  Truncated                bool
  40  Names                    []string
  64  Errors                   []string
```

**`internal/kernelapi/model.IndexItem`** size=72

```text
   0  Name                     string
  16  Preview                  string
  32  Tags                     []string
  56  Vector                   map[string]float64
  64  Size                     int
```

**`internal/kernelapi/model.InjectedContext`** size=144

```text
   0  Entities                 []internal/kernelapi/model.Entity
  24  Relations                []internal/kernelapi/model.Relation
  48  Summary                  string
  64  TokenEstimate            int
  72  Scenes                   []string
  96  SceneRelations           []internal/kernelapi/model.Relation
 120  SceneBlocks              []internal/kernelapi/model.MemoryBlock
```

**`internal/kernelapi/model.Inspection`** size=96

```text
   0  Direction                internal/kernelapi/model.Direction
  16  Stage                    string
  32  Tool                     string
  48  Channel                  string
  64  AgentID                  string
  80  Source                   string
```

**`internal/kernelapi/model.Knowledge`** size=184

```text
   0  Name                     string
  16  Content                  string
  32  Path                     string
  48  Category                 string
  64  Tags                     []string
  88  UpdatedAt                time.Time
 112  Meta                     map[string]string
 120  Dense                    []float64
 144  DenseFP                  string
 160  Media                    []internal/kernelapi/model.KnowledgeMediaRef
```

**`internal/kernelapi/model.KnowledgeMediaRef`** size=88

```text
   0  Digest                   string
  16  MIME                     string
  32  Kind                     string
  48  File                     string
  64  Data                     []uint8
```

**`internal/kernelapi/model.MemoryBlock`** size=376

```text
   0  ID                       string
  16  Modality                 internal/kernelapi/model.BlockModality
  32  Text                     string
  48  Data                     []uint8
  72  MIME                     string
  88  Size                     int64
  96  Width                    int
 104  Height                   int
 112  Vector                   []float64
 136  Fingerprint              string
 152  Source                   string
 168  Tool                     string
 184  Scene                    string
 200  SemanticType             string
 216  FrameTS                  time.Time
 240  PageSeq                  int
 248  PageKind                 internal/kernelapi/model.PageKind
 264  BlockRole                internal/kernelapi/model.BlockRole
 280  CallID                   string
 296  Inactive                 bool
 304  LastRecalledAt           time.Time
 328  CreatedAt                time.Time
 352  UpdatedAt                time.Time
```

**`internal/kernelapi/model.PageKind`** size=16

```text
   0  str                      *uint8
   8  len                      int
```

**`internal/kernelapi/model.PersonProfile`** size=48

```text
   0  Name                     string
  16  Traits                   map[string]string
  24  Relations                []internal/kernelapi/model.SocialRelation
```

**`internal/kernelapi/model.PromptSection`** size=88

```text
   0  Section                  string
  16  Owner                    string
  32  Order                    int
  40  Content                  string
  56  Volatile                 bool
  64  SourcePlugins            []string
```

**`internal/kernelapi/model.Publisher`** size=16

```text
   0  Name                     string
```

**`internal/kernelapi/model.RecallResult`** size=48

```text
   0  Entities                 []internal/kernelapi/model.Entity
  24  Relations                []internal/kernelapi/model.Relation
```

**`internal/kernelapi/model.Relation`** size=304

```text
   0  ID                       int64
   8  SourceID                 int64
  16  TargetID                 int64
  24  SourceBlockID            string
  40  TargetBlockID            string
  56  SourceName               string
  72  TargetName               string
  88  RelationType             string
 104  Confidence               float64
 112  Status                   string
 128  SessionID                string
 144  TurnID                   int
 152  CreatedAt                time.Time
 176  DateBucket               string
 192  SentenceID               int64
 200  SentenceText             string
 216  SentenceBlockID          string
 232  SourceVec                []float64
 256  TargetVec                []float64
 280  SentenceVec              []float64
```

**`internal/kernelapi/model.RoundInput`** size=112

```text
   0  AgentID                  string
  16  IsChild                  bool
  24  Payload                  map[string]interface
  32  Channel                  string
  48  UserID                   string
  64  GroupID                  string
  80  Profile                  string
  96  Source                   string
```

**`internal/kernelapi/model.SecretInfo`** size=88

```text
   0  Alias                    string
  16  Source                   string
  32  Note                     string
  48  CreatedAt                string
  64  UpdatedAt                string
  80  Hits                     int
```

**`internal/kernelapi/model.SecretPattern`** size=16

```text
   0  Name                     string
```

**`internal/kernelapi/model.Situation`** size=24

```text
   0  Features                 []internal/kernelapi/model.SituationFeature
```

**`internal/kernelapi/model.SituationFeature`** size=32

```text
   0  Kind                     string
  16  Value                    string
```

**`internal/kernelapi/model.SocialRelation`** size=32

```text
   0  Person                   string
  16  Relation                 string
```

**`internal/kernelapi/model.SortMode`** size=16

```text
   0  str                      *uint8
   8  len                      int
```

**`internal/kernelapi/model.TextEvent`** size=96

```text
   0  Timestamp                int64
   8  Source                   string
  24  Input                    string
  40  Response                 string
  56  ToolsUsed                []string
  80  AgentID                  string
```

**`internal/kernelapi/model.ToolCallItem`** size=56

```text
   0  CallID                   string
  16  Name                     string
  32  Arguments                map[string]interface
  40  RawArguments             string
```

**`internal/kernelapi/model.ToolResultItem`** size=48

```text
   0  CallID                   string
  16  Name                     string
  32  Output                   string
```

**`internal/kernelapi/model.TreeIndex`** size=48

```text
   0  Name                     string
  16  Children                 map[string]*internal/kernelapi/model.TreeIndex
  24  Items                    []internal/kernelapi/model.IndexItem
```

**`internal/kernelapi/model.Triple`** size=168

```text
   0  Subject                  string
  16  Relation                 string
  32  Object                   string
  48  Confidence               float64
  56  SubjectType              string
  72  ObjectType               string
  88  SentenceText             string
 104  MediaDigests             []string
 128  Scene                    string
 144  Scenes                   []string
```

**`internal/kernelapi/model.TurnScene`** size=72

```text
   0  Primary                  string
  16  Keys                     []string
  40  Emergent                 bool
  48  DeclaredCreated          []string
```

**`internal/kernelapi/semantic.StaticEmbedder`** size=96

```text
   0  mu                       sync.RWMutex
  24  jieba                    *github.com/yanyiwu/gojieba.Jieba
  32  stopWords                map[string]bool
  40  words                    map[string][]float32
  48  dim                      int
  56  loaded                   bool
  64  unkVec                   []float32
  88  unkNorm                  float64
```

### 函数与方法

```text
kernelapi.(*AllFailedError).Error(e *internal/kernelapi.AllFailedError)
kernelapi.(*AllFailedError).Unwrap(e *internal/kernelapi.AllFailedError)
kernelapi.AgentRegistryOf(g internal/kernelapi.SecurityGate)
kernelapi.ClassifyLLMError(err error)
kernelapi.PluginVisibleGate.Visible-fm(name string)
kernelapi/model.Publisher.IsKernel(p internal/kernelapi/model.Publisher)
kernelapi/semantic.(*StaticEmbedder).Dim(e *internal/kernelapi/semantic.StaticEmbedder)
kernelapi/semantic.(*StaticEmbedder).EmbedTexts(e *internal/kernelapi/semantic.StaticEmbedder, texts []string)
kernelapi/semantic.(*StaticEmbedder).Loaded(e *internal/kernelapi/semantic.StaticEmbedder)
kernelapi/semantic.(*StaticEmbedder).Vectorize(e *internal/kernelapi/semantic.StaticEmbedder, text string)
kernelapi/semantic.(*StaticEmbedder).load(e *internal/kernelapi/semantic.StaticEmbedder, spec string, primary bool)
kernelapi/semantic.(*StaticEmbedder).loadAll(e *internal/kernelapi/semantic.StaticEmbedder, paths []string)
kernelapi/semantic.(*StaticEmbedder).tokenize(e *internal/kernelapi/semantic.StaticEmbedder, text string)
kernelapi/semantic.CleanText(text string)
kernelapi/semantic.Cosine(a map[string]float64, b map[string]float64)
kernelapi/semantic.DenseCosine(a []float64, b []float64)
kernelapi/semantic.ExtractKeywords(text string)
kernelapi/semantic.GetJieba()
kernelapi/semantic.IsStopWord(word string)
kernelapi/semantic.NewStaticEmbedder(modelPaths []string)
kernelapi/semantic.SetJiebaDataDir(dir string)
kernelapi/semantic.TokenizeContentWords(text string)
kernelapi/semantic.TokenizeWords(text string)
kernelapi/semantic.downloadFastTextModel(targetPath string, url string)
kernelapi/semantic.ensureModelFile(modelPath string)
kernelapi/semantic.init()
kernelapi/semantic.jiebaDataDirValue()
kernelapi/semantic.jiebaDictDir()
kernelapi/semantic.jiebaDictDirFromModuleCache()
kernelapi/semantic.map.init.0()
kernelapi/semantic.map.init.1()
kernelapi/semantic.modelDownloadURL(modelPath string)
kernelapi/semantic.parseModelSpec(p string, path string, topN int)
```


---

## 第 4 层 plghost

### 结构体

**`internal/plugin.EventRing`** size=64

```text
   0  ring                     *internal/plugin/proc.EvtRing
   8  bus                      internal/kernelapi.EventBus
  24  efd                      int
  32  mu                       sync.Mutex
  40  unsubs                   []func()
```

**`internal/plugin.Grant`** size=144

```text
   0  AllowPlugins             []string
  24  AddPlugins               []string
  48  DenyPlugins              []string
  72  AllowTools               []string
  96  AddTools                 []string
 120  DenyTools                []string
```

**`internal/plugin.IOConfig`** size=72

```text
   0  Type                     string
  16  InputRoute               string
  32  OutputRoute              string
  48  OutputCaps               []string
```

**`internal/plugin.PluginManifest`** size=320

```text
   0  Name                     string
  16  NameZh                   string
  32  NameEn                   string
  48  Version                  string
  64  Description              string
  80  Author                   string
  96  License                  string
 112  Homepage                 string
 128  Repository               string
 144  Entry                    string
 160  Platforms                []string
 184  MinVersion               string
 200  Tags                     []string
 224  Deprecated               bool
 232  HandshakeTimeoutSec      int
 240  RequiresFacilities       []string
 264  AutoStart                *bool
 272  Proxies                  []sdk:sdk.ProxyDef
 296  Capabilities             []string
```

**`internal/plugin.Registry`** size=464

```text
   0  kernelCtl                sdk:sdk.KernelControlAPI
  16  promptSections           *internal/promptsec.Registry
  24  secretStore              *internal/security.Store
  32  securityRT               *internal/security.Runtime
  40  mu                       sync.RWMutex
  64  plugins                  map[string]internal/sdk.Plugin
  72  instances                []internal/sdk.Plugin
  96  factories                map[string]internal/plugin.NativeFactory
 104  pluginAutoRestart        map[string]bool
 112  sdkRefs                  map[string]*internal/sdk.PluginSDK
 120  iom                      *internal/agent/io.IOManager
 128  evBus                    internal/kernelapi.EventBus
 144  mgr                      *internal/agent/provider.ProviderManager
 152  cfgReg                   *internal/config.ConfigRegistry
 160  plgDir                   string
 176  dataDir                  string
 192  kernelCfg                map[string]string
 200  lua                      *internal/lua.VM
 208  baseKey                  string
 224  regTool                  sdk:sdk.ToolRegistrar
 232  regStage                 sdk:sdk.StageRegistrar
 240  regAPI                   sdk:sdk.APIRegistrar
 248  toolCleaner              internal/plugin.PluginToolCleaner
 264  status                   internal/sdk.StatusAPI
 280  multimodal               internal/kernelapi.MultimodalSpace
 296  sup                      internal/sdk.SupervisorAPI
 312  trk                      *internal/tracker.Tracker
 320  cfg                      *pkg/types.Config
 328  stageHost                internal/sdk.ToolSource
 344  deviceAuth               func(string)
 352  knownDisabled            map[string]bool
 360  allowlist                map[string]bool
 368  grants                   map[string]*internal/plugin.Grant
 376  agentIndex               internal/kernelapi.AgentIndex
 392  runtimeStopped           map[string]bool
 400  pluginHashes             map[string]string
 408  procHostMu               sync.Mutex
 416  procHost                 *internal/plugin/proc.Host
 424  channelsMu               sync.Mutex
 432  pluginChannels           map[string]*internal/plugin.pluginChannelSet
 440  crashMu                  sync.Mutex
 448  procCrashes              map[string]*internal/plugin.procCrashRecord
 456  shuttingDown             sync/atomic.Bool
```

**`internal/plugin.SKILLPlugin`** size=160

```text
   0  mu                       sync.RWMutex
  24  name                     string
  40  description              string
  56  version                  string
  72  author                   string
  88  enabled                  bool
  96  rawContent               string
 112  sourceDir                string
 128  toolDefs                 []internal/agent/io.ToolDef
 152  ioConfig                 *internal/plugin.IOConfig
```

**`internal/plugin.channelDevice`** size=120

```text
   0  name                     string
  16  desc                     string
  32  caps                     internal/agent/io.OutputCapability
  40  handler                  sdk:sdk.ToolHandler
  48  chDef                    sdk:sdk.ChannelDef
```

**`internal/plugin.lazyKernelControl`** size=24

```text
   0  r                        *internal/plugin.Registry
   8  name                     string
```

**`internal/plugin.luaPlugin`** size=112

```text
   0  name                     string
  16  L                        *github.com/yuin/gopher-lua.LState
  24  tbl                      *github.com/yuin/gopher-lua.LTable
  32  tools                    map[string]*internal/plugin.toolReg
  40  stages                   map[sdk:sdk.Stage]*internal/plugin.stageReg
  48  outputChs                map[string]*internal/plugin.outputChReg
  56  inputDefs                map[string]sdk:sdk.ChannelDef
  64  subs                     []func()
  88  subsMu                   sync.Mutex
  96  closed                   bool
 100  mu                       sync.Mutex
```

**`internal/plugin.luaReg`** size=32

```text
   0  L                        *github.com/yuin/gopher-lua.LState
   8  t                        *github.com/yuin/gopher-lua.LTable
  16  plg                      *internal/plugin.luaPlugin
  24  s                        *internal/sdk.PluginSDK
```

**`internal/plugin.outputChReg`** size=104

```text
   0  caps                     int
   8  desc                     string
  24  def                      sdk:sdk.ChannelDef
  96  handler                  *github.com/yuin/gopher-lua.LFunction
```

**`internal/plugin.persistedGrant`** size=160

```text
   0  AgentID                  string
  16  AllowPlugins             []string
  40  AddPlugins               []string
  64  DenyPlugins              []string
  88  AllowTools               []string
 112  AddTools                 []string
 136  DenyTools                []string
```

**`internal/plugin.persistedGrants`** size=32

```text
   0  Version                  int
   8  Grants                   []internal/plugin.persistedGrant
```

**`internal/plugin.pluginChannelSet`** size=16

```text
   0  outputs                  map[string]bool
   8  inputs                   map[string]bool
```

**`internal/plugin.procCore`** size=8

```text
   0  sdk                      *internal/sdk.PluginSDK
```

**`internal/plugin.procCrashRecord`** size=32

```text
   0  count                    int
   8  last                     time.Time
```

**`internal/plugin.procPluginAdapter`** size=8

```text
   0  Plugin                   *internal/plugin/proc.Plugin
```

**`internal/plugin.restartOnly`** size=16

```text
   0  full                     sdk:sdk.KernelControlAPI
```

**`internal/plugin.sdkDeps`** size=240

```text
   0  plgDir                   string
  16  dataDir                  string
  32  cfgReg                   *internal/config.ConfigRegistry
  40  iom                      *internal/agent/io.IOManager
  48  evBus                    internal/kernelapi.EventBus
  64  mgr                      *internal/agent/provider.ProviderManager
  72  lua                      *internal/lua.VM
  80  baseKey                  string
  96  regTool                  sdk:sdk.ToolRegistrar
 104  regStage                 sdk:sdk.StageRegistrar
 112  regAPI                   sdk:sdk.APIRegistrar
 120  status                   internal/sdk.StatusAPI
 136  multimodal               internal/kernelapi.MultimodalSpace
 152  sup                      internal/sdk.SupervisorAPI
 168  trk                      *internal/tracker.Tracker
 176  cfg                      *pkg/types.Config
 184  stageHost                internal/sdk.ToolSource
 200  kernelCtl                sdk:sdk.KernelControlAPI
 216  secretStore              *internal/security.Store
 224  securityRT               *internal/security.Runtime
 232  promptSections           *internal/promptsec.Registry
```

**`internal/plugin.stageReg`** size=16

```text
   0  handler                  *github.com/yuin/gopher-lua.LFunction
   8  scope                    sdk:sdk.StageScope
```

**`internal/plugin.stopTarget`** size=24

```text
   0  plugin                   internal/sdk.Plugin
  16  sdkRef                   *internal/sdk.PluginSDK
```

**`internal/plugin.toolReg`** size=192

```text
   0  def                      sdk:sdk.ToolDef
 184  handler                  *github.com/yuin/gopher-lua.LFunction
```

**`internal/plugin.virtualHost`** size=32

```text
   0  real                     *internal/plugin.Registry
   8  agentID                  string
  24  writable                 bool
```

### 函数与方法

```text
plugin.(*EventRing).Close(er *internal/plugin.EventRing)
plugin.(*EventRing).EvtRingSubscribe(er *internal/plugin.EventRing, types []sdk:sdk.EventType)
plugin.(*EventRing).EvtRingSubscribeTracked(er *internal/plugin.EventRing, types []sdk:sdk.EventType)
plugin.(*EventRing).Subscribe(er *internal/plugin.EventRing, eventType sdk:sdk.EventType)
plugin.(*Grant).IsZero(g *internal/plugin.Grant)
plugin.(*PluginManifest).HandshakeTimeout(m *internal/plugin.PluginManifest, def time.Duration)
plugin.(*PluginManifest).ShouldAutoStart(m *internal/plugin.PluginManifest)
plugin.(*Registry).AutoRestartEnabled(r *internal/plugin.Registry, name string)
plugin.(*Registry).DisablePlugin(r *internal/plugin.Registry, name string, by string)
plugin.(*Registry).Enable(r *internal/plugin.Registry, name string)
plugin.(*Registry).EnablePlugin(r *internal/plugin.Registry, name string)
plugin.(*Registry).GrantOf(r *internal/plugin.Registry, agentID string)
plugin.(*Registry).IOManager(r *internal/plugin.Registry)
plugin.(*Registry).InstallBuiltinSkill(r *internal/plugin.Registry, pluginName string, p internal/sdk.Plugin)
plugin.(*Registry).IsBuiltinPlugin(r *internal/plugin.Registry, name string)
plugin.(*Registry).IsBuiltinPlugin-fm(name string)
plugin.(*Registry).IsPluginDisabled(r *internal/plugin.Registry, name string)
plugin.(*Registry).IsPluginRuntimeStopped(r *internal/plugin.Registry, name string)
plugin.(*Registry).List(r *internal/plugin.Registry)
plugin.(*Registry).ListDisabledPlugins(r *internal/plugin.Registry)
plugin.(*Registry).ListKnown(r *internal/plugin.Registry)
plugin.(*Registry).ListLoadedPlugins(r *internal/plugin.Registry)
plugin.(*Registry).ListPluginRuntimes(r *internal/plugin.Registry)
plugin.(*Registry).LoadOneDir(r *internal/plugin.Registry, plgDir string, name string)
plugin.(*Registry).LoadSkipping(r *internal/plugin.Registry, dir string, skip map[string]bool)
plugin.(*Registry).PluginDir(r *internal/plugin.Registry)
plugin.(*Registry).PluginMetas(r *internal/plugin.Registry)
plugin.(*Registry).PluginMgrFor(r *internal/plugin.Registry, agentID string, writable bool)
plugin.(*Registry).PluginRuntime(r *internal/plugin.Registry, name string)
plugin.(*Registry).PluginsAt(r *internal/plugin.Registry, agentID string)
plugin.(*Registry).Reload(r *internal/plugin.Registry, dir string)
plugin.(*Registry).ReloadOne(r *internal/plugin.Registry, name string)
plugin.(*Registry).ReloadPlugins(r *internal/plugin.Registry)
plugin.(*Registry).RemovePlugin(r *internal/plugin.Registry, name string)
plugin.(*Registry).RestoreGrantsForStartup(r *internal/plugin.Registry)
plugin.(*Registry).SetAPIRegistrar(r *internal/plugin.Registry, fn sdk:sdk.APIRegistrar)
plugin.(*Registry).SetAgentIndex(r *internal/plugin.Registry, idx internal/kernelapi.AgentIndex)
plugin.(*Registry).SetBaseAPIKey(r *internal/plugin.Registry, key string)
plugin.(*Registry).SetConfig(r *internal/plugin.Registry, cfg *pkg/types.Config)
plugin.(*Registry).SetConfigRegistry(r *internal/plugin.Registry, cfgReg *internal/config.ConfigRegistry)
plugin.(*Registry).SetDataDir(r *internal/plugin.Registry, dir string)
plugin.(*Registry).SetDeviceAuthQuery(r *internal/plugin.Registry, fn func(string))
plugin.(*Registry).SetEventBus(r *internal/plugin.Registry, evBus internal/kernelapi.EventBus)
plugin.(*Registry).SetKernelConfig(r *internal/plugin.Registry, kv map[string]string)
plugin.(*Registry).SetKernelControl(r *internal/plugin.Registry, k sdk:sdk.KernelControlAPI)
plugin.(*Registry).SetLoadAllowlist(r *internal/plugin.Registry, names []string)
plugin.(*Registry).SetLuaVM(r *internal/plugin.Registry, vm *internal/lua.VM)
plugin.(*Registry).SetMultimodal(r *internal/plugin.Registry, space internal/kernelapi.MultimodalSpace)
plugin.(*Registry).SetPluginDir(r *internal/plugin.Registry, dir string)
plugin.(*Registry).SetPromptSections(r *internal/plugin.Registry, reg *internal/promptsec.Registry)
plugin.(*Registry).SetProviderManager(r *internal/plugin.Registry, mgr *internal/agent/provider.ProviderManager)
plugin.(*Registry).SetSecretStore(r *internal/plugin.Registry, s *internal/security.Store)
plugin.(*Registry).SetSecurityRuntime(r *internal/plugin.Registry, rt *internal/security.Runtime)
plugin.(*Registry).SetStageHost(r *internal/plugin.Registry, sh internal/sdk.ToolSource)
plugin.(*Registry).SetStageRegistrar(r *internal/plugin.Registry, fn sdk:sdk.StageRegistrar)
plugin.(*Registry).SetStatusProvider(r *internal/plugin.Registry, sp internal/sdk.StatusAPI)
plugin.(*Registry).SetSupervisor(r *internal/plugin.Registry, sup internal/sdk.SupervisorAPI)
plugin.(*Registry).SetToolCleaner(r *internal/plugin.Registry, tc internal/plugin.PluginToolCleaner)
plugin.(*Registry).SetToolRegistrar(r *internal/plugin.Registry, fn sdk:sdk.ToolRegistrar)
plugin.(*Registry).SetTracker(r *internal/plugin.Registry, trk *internal/tracker.Tracker)
plugin.(*Registry).StartPlugin(r *internal/plugin.Registry, name string)
plugin.(*Registry).StopAll(r *internal/plugin.Registry)
plugin.(*Registry).StopAndUnload(r *internal/plugin.Registry, name string)
plugin.(*Registry).StopPlugin(r *internal/plugin.Registry, name string)
plugin.(*Registry).VirtualPlugins(r *internal/plugin.Registry, agentID string, writable bool)
plugin.(*Registry).agentTypeRegistrarFor(r *internal/plugin.Registry, pluginName string)
plugin.(*Registry).allowlistAllows(r *internal/plugin.Registry, name string)
plugin.(*Registry).announceSkill(r *internal/plugin.Registry, pluginName string, dir string)
plugin.(*Registry).announceSkillRemovedLocked(r *internal/plugin.Registry, pluginName string, dir string)
plugin.(*Registry).arenaBytesFromConfig(r *internal/plugin.Registry)
plugin.(*Registry).buildSDK(r *internal/plugin.Registry, name string)
plugin.(*Registry).cfgRegistryOrNil(r *internal/plugin.Registry)
plugin.(*Registry).closeDynamic(r *internal/plugin.Registry, p internal/sdk.Plugin)
plugin.(*Registry).closeProcHost(r *internal/plugin.Registry)
plugin.(*Registry).crashCount(r *internal/plugin.Registry, name string)
plugin.(*Registry).currentKernelControl(r *internal/plugin.Registry)
plugin.(*Registry).detachPlugin(r *internal/plugin.Registry, name string)
plugin.(*Registry).ensureProcHost(r *internal/plugin.Registry)
plugin.(*Registry).eventBusOrNil(r *internal/plugin.Registry)
plugin.(*Registry).forgetChannel(r *internal/plugin.Registry, plugin string, channel string)
plugin.(*Registry).installedPluginNames(r *internal/plugin.Registry)
plugin.(*Registry).ioManagerOrNil(r *internal/plugin.Registry)
plugin.(*Registry).isDisabled(r *internal/plugin.Registry, name string)
plugin.(*Registry).isRuntimeStopped(r *internal/plugin.Registry, name string)
plugin.(*Registry).loadFailureReason(r *internal/plugin.Registry, name string)
plugin.(*Registry).loadOne(r *internal/plugin.Registry, plgDir string, name string)
plugin.(*Registry).loadProc(r *internal/plugin.Registry, dir string, name string, config map[string]interface)
plugin.(*Registry).maybeAutoDisableIncompatible(r *internal/plugin.Registry, name string, err error)
plugin.(*Registry).noteChannel(r *internal/plugin.Registry, plugin string, channel string, output bool)
plugin.(*Registry).noteCrash(r *internal/plugin.Registry, name string)
plugin.(*Registry).onProcCrash(r *internal/plugin.Registry, name string, err error)
plugin.(*Registry).onProcCrash-fm(name string, err error)
plugin.(*Registry).pluginDirOrEmpty(r *internal/plugin.Registry)
plugin.(*Registry).pluginInstalled(r *internal/plugin.Registry, name string)
plugin.(*Registry).publishPluginsChanged(r *internal/plugin.Registry, agentID string, reason string, pluginName string)
plugin.(*Registry).readConfig(r *internal/plugin.Registry, plgDir string)
plugin.(*Registry).refuseSelfLock(r *internal/plugin.Registry, name string, action string)
plugin.(*Registry).releasePluginChannels(r *internal/plugin.Registry, plugin string)
plugin.(*Registry).removeBuiltinSkillLocked(r *internal/plugin.Registry, pluginName string, p internal/sdk.Plugin, dataDir string)
plugin.(*Registry).restoreGrants(r *internal/plugin.Registry)
plugin.(*Registry).runOnRemoveHandlers(r *internal/plugin.Registry, name string)
plugin.(*Registry).runStopHandlers(r *internal/plugin.Registry, name string)
plugin.(*Registry).scheduleProcRestart(r *internal/plugin.Registry, name string, cause error)
plugin.(*Registry).setGrantLocked(r *internal/plugin.Registry, agentID string, g internal/plugin.Grant)
plugin.(*Registry).skillDirOf(r *internal/plugin.Registry, skillName string)
plugin.(*Registry).snapshotDeps(r *internal/plugin.Registry)
plugin.(*Registry).stageHostOrNil(r *internal/plugin.Registry)
plugin.(*Registry).toolCleanerOrNil(r *internal/plugin.Registry)
plugin.(*Registry).tryDynamic(r *internal/plugin.Registry, plgDir string, name string, config map[string]interface)
plugin.(*Registry).warnOutputOnlyChannels(r *internal/plugin.Registry, plugin string)
plugin.(*SKILLPlugin).Description(p *internal/plugin.SKILLPlugin)
plugin.(*SKILLPlugin).Enabled(p *internal/plugin.SKILLPlugin)
plugin.(*SKILLPlugin).Name(p *internal/plugin.SKILLPlugin)
plugin.(*SKILLPlugin).RawContent(p *internal/plugin.SKILLPlugin)
plugin.(*SKILLPlugin).SetEnabled(p *internal/plugin.SKILLPlugin, v bool)
plugin.(*SKILLPlugin).Tools(p *internal/plugin.SKILLPlugin)
plugin.(*SKILLPlugin).Version(p *internal/plugin.SKILLPlugin)
plugin.(*channelDevice).Description(d *internal/plugin.channelDevice)
plugin.(*channelDevice).Execute(d *internal/plugin.channelDevice, tool string, args map[string]interface)
plugin.(*channelDevice).Name(d *internal/plugin.channelDevice)
plugin.(*channelDevice).OutputCapabilities(d *internal/plugin.channelDevice)
plugin.(*channelDevice).Stop(d *internal/plugin.channelDevice)
plugin.(*channelDevice).Tools(d *internal/plugin.channelDevice)
plugin.(*channelDevice).Type(d *internal/plugin.channelDevice)
plugin.(*lazyKernelControl).RequestKernelRestart(l *internal/plugin.lazyKernelControl, reason string)
plugin.(*lazyKernelControl).RequestKernelShutdown(l *internal/plugin.lazyKernelControl, reason string)
plugin.(*luaPlugin).Name(p *internal/plugin.luaPlugin)
plugin.(*luaPlugin).Start(p *internal/plugin.luaPlugin, s *internal/sdk.PluginSDK)
plugin.(*luaPlugin).Stop(p *internal/plugin.luaPlugin)
plugin.(*luaReg).pushErr(c *internal/plugin.luaReg, err error)
plugin.(*luaReg).pushErr-fm(err error)
plugin.(*luaReg).pushList(c *internal/plugin.luaReg, val interface)
plugin.(*luaReg).pushList-fm(val interface)
plugin.(*luaReg).pushNil(c *internal/plugin.luaReg)
plugin.(*luaReg).pushNil-fm()
plugin.(*luaReg).pushVal(c *internal/plugin.luaReg, val interface)
plugin.(*luaReg).pushVal-fm(val interface)
plugin.(*luaReg).registerDataAPIs(c *internal/plugin.luaReg)
plugin.(*luaReg).registerEventsAndMgr(c *internal/plugin.luaReg)
plugin.(*luaReg).registerInjectors(c *internal/plugin.luaReg)
plugin.(*luaReg).registerRegistrars(c *internal/plugin.luaReg)
plugin.(*luaReg).registerSettings(c *internal/plugin.luaReg)
plugin.(*luaReg).subTable(c *internal/plugin.luaReg, name string)
plugin.(*luaReg).subTable-fm(name string)
plugin.(*procCore).DocMemory(c *internal/plugin.procCore)
plugin.(*procCore).InjectInputMediaOpts(c *internal/plugin.procCore, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
plugin.(*procCore).InjectInputMediaSyncOpts(c *internal/plugin.procCore, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
plugin.(*procCore).InjectInputSyncOpts(c *internal/plugin.procCore, source string, channel string, text string, opts sdk:sdk.InjectOptions)
plugin.(*procCore).InjectInterruptMedia(c *internal/plugin.procCore, source string, channel string, text string, blocks []sdk:sdk.ContentBlock)
plugin.(*procCore).InjectInterruptMediaOpts(c *internal/plugin.procCore, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
plugin.(*procCore).InjectInterruptTextOpts(c *internal/plugin.procCore, source string, channel string, text string, opts sdk:sdk.InjectOptions)
plugin.(*procCore).InjectTextOpts(c *internal/plugin.procCore, source string, channel string, text string, opts sdk:sdk.InjectOptions)
plugin.(*procCore).Knowledge(c *internal/plugin.procCore)
plugin.(*procCore).LLM(c *internal/plugin.procCore)
plugin.(*procCore).Memory(c *internal/plugin.procCore)
plugin.(*procCore).PluginMgr(c *internal/plugin.procCore)
plugin.(*procCore).RegisterInputChannel(c *internal/plugin.procCore, name string, def sdk:sdk.ChannelDef)
plugin.(*procCore).RegisterOutputChannel(c *internal/plugin.procCore, name string, caps int, desc string, def sdk:sdk.ChannelDef, handler sdk:sdk.ToolHandler)
plugin.(*procCore).RegisterPluginAPI(c *internal/plugin.procCore, name string)
plugin.(*procCore).RegisterProxy(c *internal/plugin.procCore, name string, def sdk:sdk.ProxyDef)
plugin.(*procCore).RegisterStage(c *internal/plugin.procCore, stage sdk:sdk.Stage, handler sdk:sdk.StageHandler, scope []sdk:sdk.StageScope)
plugin.(*procCore).RegisterTool(c *internal/plugin.procCore, name string, def sdk:sdk.ToolDef, handler sdk:sdk.ToolHandler)
plugin.(*procCore).Secrets(c *internal/plugin.procCore)
plugin.(*procCore).Security(c *internal/plugin.procCore)
plugin.(*procCore).SetAutoRestart(c *internal/plugin.procCore, enabled bool)
plugin.(*procCore).SetToolBlocks(c *internal/plugin.procCore, blocks []sdk:sdk.ContentBlock)
plugin.(*procCore).Settings(c *internal/plugin.procCore)
plugin.(*procCore).Social(c *internal/plugin.procCore)
plugin.(*procCore).TextMemory(c *internal/plugin.procCore)
plugin.(*procPluginAdapter).Alive(p *internal/plugin.procPluginAdapter)
plugin.(*procPluginAdapter).Close(p *internal/plugin.procPluginAdapter)
plugin.(*procPluginAdapter).Name(p *internal/plugin.procPluginAdapter)
plugin.(*procPluginAdapter).PID(p *internal/plugin.procPluginAdapter)
plugin.(*procPluginAdapter).Start(a *internal/plugin.procPluginAdapter, s *internal/sdk.PluginSDK)
plugin.(*procPluginAdapter).Stop(p *internal/plugin.procPluginAdapter)
plugin.(*restartOnly).RequestKernelRestart(r *internal/plugin.restartOnly, reason string)
plugin.(*restartOnly).RequestKernelShutdown(r *internal/plugin.restartOnly, reason string)
plugin.(*virtualHost).AutoRestartEnabled(v *internal/plugin.virtualHost, name string)
plugin.(*virtualHost).DisablePlugin(v *internal/plugin.virtualHost, name string, by string)
plugin.(*virtualHost).EnablePlugin(v *internal/plugin.virtualHost, name string)
plugin.(*virtualHost).IsBuiltinPlugin(v *internal/plugin.virtualHost, name string)
plugin.(*virtualHost).IsPluginDisabled(v *internal/plugin.virtualHost, name string)
plugin.(*virtualHost).IsPluginRuntimeStopped(v *internal/plugin.virtualHost, name string)
plugin.(*virtualHost).List(v *internal/plugin.virtualHost)
plugin.(*virtualHost).ListDisabledPlugins(v *internal/plugin.virtualHost)
plugin.(*virtualHost).ListLoadedPlugins(v *internal/plugin.virtualHost)
plugin.(*virtualHost).ListPluginRuntimes(v *internal/plugin.virtualHost)
plugin.(*virtualHost).PluginDir(v *internal/plugin.virtualHost)
plugin.(*virtualHost).PluginMetas(v *internal/plugin.virtualHost)
plugin.(*virtualHost).PluginRuntime(v *internal/plugin.virtualHost, name string)
plugin.(*virtualHost).Reload(v *internal/plugin.virtualHost, dir string)
plugin.(*virtualHost).ReloadOne(v *internal/plugin.virtualHost, name string)
plugin.(*virtualHost).ReloadPlugins(v *internal/plugin.virtualHost)
plugin.(*virtualHost).RemovePlugin(v *internal/plugin.virtualHost, name string)
plugin.(*virtualHost).StartPlugin(v *internal/plugin.virtualHost, name string)
plugin.(*virtualHost).StopAndUnload(v *internal/plugin.virtualHost, name string)
plugin.(*virtualHost).StopPlugin(v *internal/plugin.virtualHost, name string)
plugin.(*virtualHost).Visible(v *internal/plugin.virtualHost, name string)
plugin.(*virtualHost).gateWrite(v *internal/plugin.virtualHost, name string, action string)
plugin.(*virtualHost).grantOf(v *internal/plugin.virtualHost)
plugin.(*virtualHost).visible(v *internal/plugin.virtualHost, name string)
plugin.Grant.IsZero(g internal/plugin.Grant)
plugin.Grant.PluginTable(g internal/plugin.Grant, all []string)
plugin.Grant.PluginVisible(g internal/plugin.Grant, name string)
plugin.LoadSKILL(path string)
plugin.NewEventRing(ring *internal/plugin/proc.EvtRing, efd int, bus internal/kernelapi.EventBus)
plugin.NewRegistry()
plugin.ReadManifest(dir string)
plugin.RegisterFactory(name string, factory internal/plugin.NativeFactory)
plugin.RegisterPluginMeta(name string, nameZh string, nameEn string)
plugin.ValidateSKILLContent(content string)
plugin.applyLuaStageResult(sc *sdk:sdk.StageContext, modified interface)
plugin.classifyEntry(entry string)
plugin.codecOf(rt *internal/security.Runtime)
plugin.detectEntryKind(plgDir string)
plugin.docFromLua(tbl *github.com/yuin/gopher-lua.LTable)
plugin.editDistance(a string, b string)
plugin.entryKind.String(k internal/plugin.entryKind)
plugin.extractDescription(content string)
plugin.extractField(content string, field string)
plugin.extractIOConfig(content string)
plugin.extractToolDefs(content string)
plugin.formatIncompatibleReason(err error)
plugin.goValueToLua(L *github.com/yuin/gopher-lua.LState, val interface)
plugin.grantFromFacts(f internal/kernelapi/model.AgentFacts)
plugin.grantsDir(dataDir string)
plugin.hasLegacyCABIEntry(plgDir string)
plugin.init()
plugin.isNonToolSection(name string)
plugin.isVersionIncompatibleErr(err error)
plugin.jsonToIface(v interface)
plugin.jsonToLuaValue(L *github.com/yuin/gopher-lua.LState, v interface)
plugin.kernelControlFor(name string, r *internal/plugin.Registry)
plugin.kernelControlForCtl(ctl sdk:sdk.KernelControlAPI, name string)
plugin.lazyKernelControl.RequestKernelRestart(l internal/plugin.lazyKernelControl, reason string)
plugin.lazyKernelControl.RequestKernelShutdown(l internal/plugin.lazyKernelControl, reason string)
plugin.lazyKernelControl.resolve(l internal/plugin.lazyKernelControl)
plugin.luaSyncUnavailable(L *github.com/yuin/gopher-lua.LState)
plugin.luaToAttachments(L *github.com/yuin/gopher-lua.LState, val github.com/yuin/gopher-lua.LValue)
plugin.luaToContentBlocks(L *github.com/yuin/gopher-lua.LState, idx int)
plugin.luaValueToGo(lv github.com/yuin/gopher-lua.LValue)
plugin.makeLuaCleaner(plg *internal/plugin.luaPlugin, fn *github.com/yuin/gopher-lua.LFunction)
plugin.makeOutputHandler(plg *internal/plugin.luaPlugin, fn *github.com/yuin/gopher-lua.LFunction)
plugin.makeOutputHandler.1(args map[string]interface)
plugin.makeStageHandler(plg *internal/plugin.luaPlugin, stage sdk:sdk.Stage, fn *github.com/yuin/gopher-lua.LFunction)
plugin.makeStageHandler.1(sc *sdk:sdk.StageContext)
plugin.makeToolHandler(plg *internal/plugin.luaPlugin, name string, fn *github.com/yuin/gopher-lua.LFunction)
plugin.makeToolHandler.1(args map[string]interface)
plugin.mergeGrants(base internal/plugin.Grant, over internal/plugin.Grant)
plugin.nearestName(name string, candidates []string)
plugin.newLuaPlugin(luaPath string, name string)
plugin.parseChannelDef(L *github.com/yuin/gopher-lua.LState, defTbl *github.com/yuin/gopher-lua.LTable, plg *internal/plugin.luaPlugin)
plugin.parseInjectOptions(L *github.com/yuin/gopher-lua.LState, idx int)
plugin.parseStageScope(L *github.com/yuin/gopher-lua.LState)
plugin.parseToolDef(L *github.com/yuin/gopher-lua.LState, defTbl *github.com/yuin/gopher-lua.LTable, plg *internal/plugin.luaPlugin, name string)
plugin.pluginEntryHash(plgDir string)
plugin.procCore.DocMemory(c internal/plugin.procCore)
plugin.procCore.InjectInputMediaOpts(c internal/plugin.procCore, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
plugin.procCore.InjectInputMediaSyncOpts(c internal/plugin.procCore, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
plugin.procCore.InjectInputSyncOpts(c internal/plugin.procCore, source string, channel string, text string, opts sdk:sdk.InjectOptions)
plugin.procCore.InjectInterruptMedia(c internal/plugin.procCore, source string, channel string, text string, blocks []sdk:sdk.ContentBlock)
plugin.procCore.InjectInterruptMediaOpts(c internal/plugin.procCore, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
plugin.procCore.InjectInterruptTextOpts(c internal/plugin.procCore, source string, channel string, text string, opts sdk:sdk.InjectOptions)
plugin.procCore.InjectTextOpts(c internal/plugin.procCore, source string, channel string, text string, opts sdk:sdk.InjectOptions)
plugin.procCore.Knowledge(c internal/plugin.procCore)
plugin.procCore.LLM(c internal/plugin.procCore)
plugin.procCore.Memory(c internal/plugin.procCore)
plugin.procCore.PluginMgr(c internal/plugin.procCore)
plugin.procCore.RegisterInputChannel(c internal/plugin.procCore, name string, def sdk:sdk.ChannelDef)
plugin.procCore.RegisterOutputChannel(c internal/plugin.procCore, name string, caps int, desc string, def sdk:sdk.ChannelDef, handler sdk:sdk.ToolHandler)
plugin.procCore.RegisterPluginAPI(c internal/plugin.procCore, name string)
plugin.procCore.RegisterProxy(c internal/plugin.procCore, name string, def sdk:sdk.ProxyDef)
plugin.procCore.RegisterStage(c internal/plugin.procCore, stage sdk:sdk.Stage, handler sdk:sdk.StageHandler, scope []sdk:sdk.StageScope)
plugin.procCore.RegisterTool(c internal/plugin.procCore, name string, def sdk:sdk.ToolDef, handler sdk:sdk.ToolHandler)
plugin.procCore.Secrets(c internal/plugin.procCore)
plugin.procCore.Security(c internal/plugin.procCore)
plugin.procCore.SetAutoRestart(c internal/plugin.procCore, enabled bool)
plugin.procCore.SetToolBlocks(c internal/plugin.procCore, blocks []sdk:sdk.ContentBlock)
plugin.procCore.Settings(c internal/plugin.procCore)
plugin.procCore.Social(c internal/plugin.procCore)
plugin.procCore.TextMemory(c internal/plugin.procCore)
plugin.procPluginAdapter.Alive(p internal/plugin.procPluginAdapter)
plugin.procPluginAdapter.Close(p internal/plugin.procPluginAdapter)
plugin.procPluginAdapter.Name(p internal/plugin.procPluginAdapter)
plugin.procPluginAdapter.PID(p internal/plugin.procPluginAdapter)
plugin.procPluginAdapter.Start(a internal/plugin.procPluginAdapter, s *internal/sdk.PluginSDK)
plugin.procPluginAdapter.Stop(p internal/plugin.procPluginAdapter)
plugin.readManifest(dir string)
plugin.replaceSDKReal(L *github.com/yuin/gopher-lua.LState, t *github.com/yuin/gopher-lua.LTable, plg *internal/plugin.luaPlugin, s *internal/sdk.PluginSDK)
plugin.replaceSDKStubs(L *github.com/yuin/gopher-lua.LState, t *github.com/yuin/gopher-lua.LTable, plg *internal/plugin.luaPlugin)
plugin.restartOnly.RequestKernelRestart(r internal/plugin.restartOnly, reason string)
plugin.restartOnly.RequestKernelShutdown(r internal/plugin.restartOnly, reason string)
plugin.skillDirFrom(dataDir string, skillName string)
plugin.splitLines(s string)
plugin.stageRegistrarForSource(sh internal/sdk.ToolSource)
plugin.tableOf(all []string, allow []string, add []string, deny []string)
plugin.trimSpace(s string)
plugin.tryLoadLua(dir string, name string, config map[string]interface)
plugin.validateProcBinary(dir string, name string)
plugin.visibleIn(name string, allow []string, add []string, deny []string)
```


---

## 基座工具包 kit

### 结构体

**`internal/agent/kit.ContextTuning`** size=32

```text
   0  UtilizationPercent       int
   8  MaxTargetTokens          int
  16  MemoryRatioPercent       int
  24  ProtectedCount           int
```

**`internal/agent/kit.Ledger`** size=72

```text
   0  mu                       sync.Mutex
   8  totals                   internal/agent/kit.UsageTotals
```

**`internal/agent/kit.OutputPump`** size=112

```text
   0  resolve                  func()
   8  mu                       sync.Mutex
  16  q                        []string
  40  notify                   chan
  48  closing                  bool
  56  wg                       sync.WaitGroup
  72  dropped                  uint64
  80  firstDrop                sync.Once
  96  name                     string
```

**`internal/agent/kit.PluginHealthRecord`** size=64

```text
   0  CrashCount               int
   8  LastCrash                time.Time
  32  Unhealthy                bool
  40  LastReload               time.Time
```

**`internal/agent/kit.PluginHealthTracker`** size=16

```text
   0  mu                       sync.Mutex
   8  records                  map[string]*internal/agent/kit.PluginHealthRecord
```

**`internal/agent/kit.StageHostType`** size=40

```text
   0  frozenFn                 func()
   8  mu                       sync.RWMutex
  32  stages                   map[sdk:sdk.Stage][]internal/agent/kit.stageEntry
```

**`internal/agent/kit.TokenBudget`** size=48

```text
   0  MaxContext               int
   8  TargetUsage              int
  16  FixedTokens              int
  24  MemoryTokens             int
  32  ContextTokens            int
  40  Reserved                 int
```

**`internal/agent/kit.ToolRegistry`** size=112

```text
   0  mu                       sync.RWMutex
  24  tools                    map[string]sdk:sdk.ToolHandler
  32  defs                     []sdk:sdk.ToolDef
  56  plugins                  map[string]string
  64  cancelable               map[string]bool
  72  secretMu                 sync.RWMutex
  96  secretV                  internal/kernelapi.SecretStore
```

**`internal/agent/kit.UsageTotals`** size=64

```text
   0  Prompt                   int64
   8  Completion               int64
  16  Total                    int64
  24  CacheRead                int64
  32  CacheMiss                int64
  40  Reasoning                int64
  48  Calls                    int64
  56  CacheReportedCalls       int64
```

**`internal/agent/kit.stageEntry`** size=24

```text
   0  plugin                   string
  16  fn                       sdk:sdk.StageHandler
```

### 函数与方法

```text
agent/kit.(*Ledger).Record(l *internal/agent/kit.Ledger, u internal/agent/api.TokenUsage)
agent/kit.(*Ledger).Reset(l *internal/agent/kit.Ledger)
agent/kit.(*Ledger).Snapshot(l *internal/agent/kit.Ledger)
agent/kit.(*OutputPump).Close(p *internal/agent/kit.OutputPump)
agent/kit.(*OutputPump).Emit(p *internal/agent/kit.OutputPump, text string)
agent/kit.(*OutputPump).Loop(p *internal/agent/kit.OutputPump)
agent/kit.(*OutputPump).Push(p *internal/agent/kit.OutputPump, text string)
agent/kit.(*PluginHealthTracker).IsHealthy(t *internal/agent/kit.PluginHealthTracker, plugin string)
agent/kit.(*PluginHealthTracker).MarkReloaded(t *internal/agent/kit.PluginHealthTracker, plugin string)
agent/kit.(*PluginHealthTracker).PendingReloads(t *internal/agent/kit.PluginHealthTracker)
agent/kit.(*PluginHealthTracker).RecordCrash(t *internal/agent/kit.PluginHealthTracker, plugin string)
agent/kit.(*StageHostType).RegisterStage(h *internal/agent/kit.StageHostType, stage sdk:sdk.Stage, handler sdk:sdk.StageHandler)
agent/kit.(*StageHostType).RegisterStage-fm(stage sdk:sdk.Stage, handler sdk:sdk.StageHandler)
agent/kit.(*StageHostType).RegisterStageFor(h *internal/agent/kit.StageHostType, plugin string, stage sdk:sdk.Stage, handler sdk:sdk.StageHandler)
agent/kit.(*StageHostType).RunStage(h *internal/agent/kit.StageHostType, stage sdk:sdk.Stage, ctx *sdk:sdk.StageContext)
agent/kit.(*StageHostType).RunStageFiltered(h *internal/agent/kit.StageHostType, stage sdk:sdk.Stage, ctx *sdk:sdk.StageContext, allow func(string))
agent/kit.(*StageHostType).UnregisterPluginStages(h *internal/agent/kit.StageHostType, pluginName string)
agent/kit.(*StageHostType).runEntries(h *internal/agent/kit.StageHostType, stage sdk:sdk.Stage, ctx *sdk:sdk.StageContext, entries []internal/agent/kit.stageEntry)
agent/kit.(*ToolRegistry).ConcurrencySafeOf(r *internal/agent/kit.ToolRegistry, name string, safe bool, found bool)
agent/kit.(*ToolRegistry).ExecuteTool(r *internal/agent/kit.ToolRegistry, name string, args map[string]interface, ret interface, err error)
agent/kit.(*ToolRegistry).ExecuteToolCtx(r *internal/agent/kit.ToolRegistry, ctx context.Context, name string, args map[string]interface, callerAgent string, ret interface, err error)
agent/kit.(*ToolRegistry).GetToolDefs(r *internal/agent/kit.ToolRegistry)
agent/kit.(*ToolRegistry).NoMemoryOf(r *internal/agent/kit.ToolRegistry, name string, v bool, found bool)
agent/kit.(*ToolRegistry).RegisterTool(r *internal/agent/kit.ToolRegistry, name string, def sdk:sdk.ToolDef, handler sdk:sdk.ToolHandler)
agent/kit.(*ToolRegistry).RegisterTool-fm(name string, def sdk:sdk.ToolDef, handler sdk:sdk.ToolHandler)
agent/kit.(*ToolRegistry).ToolDef(r *internal/agent/kit.ToolRegistry, name string)
agent/kit.(*ToolRegistry).ToolDefCleaner(r *internal/agent/kit.ToolRegistry, name string)
agent/kit.(*ToolRegistry).ToolPlugin(r *internal/agent/kit.ToolRegistry, name string)
agent/kit.(*ToolRegistry).UnregisterPluginTools(r *internal/agent/kit.ToolRegistry, pluginName string)
agent/kit.(*ToolRegistry).findLocked(r *internal/agent/kit.ToolRegistry, name string)
agent/kit.(*ToolRegistry).secretStore(r *internal/agent/kit.ToolRegistry)
agent/kit.(*UsageTotals).Add(t *internal/agent/kit.UsageTotals, u internal/agent/api.TokenUsage)
agent/kit.ComputeTokenBudget(maxCtx int, systemPromptBase string, t internal/agent/kit.ContextTuning)
agent/kit.DropUnpairedToolCalls(msgs []internal/agent/api.Message)
agent/kit.EstimateTokens(text string)
agent/kit.HasUnpairedToolCalls(msgs []internal/agent/api.Message)
agent/kit.IsToolError(v interface)
agent/kit.NewOutputPump(name string, resolve func())
agent/kit.NewPluginHealthTracker()
agent/kit.NewStageHost()
agent/kit.NewToolError(reason string, field string, detail string, hint string)
agent/kit.NewToolRegistry()
agent/kit.RenderToolError(toolName string, e *sdk:sdk.ToolError)
agent/kit.RenderToolResult(toolName string, raw interface)
agent/kit.ToolErrorText(toolName string, v interface)
agent/kit.TruncateByTokens(s string, maxTokens int)
agent/kit.TurnUsageMap(u internal/agent/api.TokenUsage)
agent/kit.UsageMapFromInts(in map[string]int)
agent/kit.UsageTotals.CacheHitRate(t internal/agent/kit.UsageTotals)
agent/kit.inferToolPlugin(name string)
agent/kit.withCallerAgent(args map[string]interface, agentID string)
agent/kit.withExecuteCtx(ctx context.Context, args map[string]interface)
```


---

## 工具注册表 registry

### 结构体

**`internal/agent/registry.Action`** size=64

```text
   0  Name                     string
  16  Description              string
  32  Args                     map[string]interface
  40  Required                 []string
```

**`internal/agent/registry.ChildBrief`** size=80

```text
   0  ID                       string
  16  Type                     string
  32  State                    string
  48  InputChs                 []string
  72  Extra                    map[string]interface
```

**`internal/agent/registry.Descriptor`** size=104

```text
   0  Meta                     internal/agent/registry.Meta
  48  Actions                  []internal/agent/registry.Action
  72  Construct                func(internal/agent/registry.Host,
  80  Initialize               func(interface
  88  Admin                    func(internal/agent/registry.Host,
  96  Help                     func(internal/agent/registry.Host)
```

**`internal/agent/registry.GrantArg`** size=168

```text
   0  AllowedPlugins           []string
  24  AddPlugins               []string
  48  DenyPlugins              []string
  72  AllowedTools             []string
  96  AddTools                 []string
 120  DenyTools                []string
 144  AllowedOutputs           []string
```

**`internal/agent/registry.Meta`** size=48

```text
   0  Type                     string
  16  Description              string
  32  NeedsInputCh             bool
  33  NeedsOutputCh            bool
  34  MayOffload               bool
  40  AgentCap                 internal/agent/io.OutputCapability
```

**`internal/agent/registry.Record`** size=88

```text
   0  Type                     string
  16  ID                       string
  32  Arg                      map[string]interface
  40  Created                  string
  56  WorkDir                  string
  72  Lifecycle                string
```

**`internal/agent/registry.Tool`** size=128

```text
   0  Name                     string
  16  Description              string
  32  Side                     internal/agent/registry.Side
  40  Owner                    string
  56  Properties               map[string]interface
  64  Required                 []string
  88  Parallel                 bool
  89  NoMemory                 bool
  96  Timeout                  string
 112  Handle                   internal/agent/registry.ToolHandler
 120  Slot                     bool
 121  OutputGate               bool
```

**`internal/agent/registry.ToolCtx`** size=56

```text
   0  Host                     interface
  16  Channel                  string
  32  TurnScenes               []string
```

**`internal/agent/registry.ToolDef`** size=88

```text
   0  Name                     string
  16  Description              string
  32  Properties               map[string]interface
  40  Required                 []string
  64  Parallel                 bool
  65  NoMemory                 bool
  72  Timeout                  string
```

**`internal/agent/registry.persistedFile`** size=32

```text
   0  Version                  int
   8  Instances                []internal/agent/registry.persistedInstance
```

**`internal/agent/registry.persistedInstance`** size=88

```text
   0  Type                     string
  16  ID                       string
  32  Arg                      map[string]interface
  40  Created                  string
  56  WorkDir                  string
  72  Lifecycle                string
```

### 函数与方法

```text
agent/registry.ChildAdminTools()
agent/registry.DeclareOwnership(name string, owner string)
agent/registry.Dispatch(host internal/agent/registry.Host, typeName string, action string, arg map[string]interface)
agent/registry.DispatchTool(c internal/agent/registry.ToolCtx, tc internal/agent/api.ToolCall)
agent/registry.GrantArg.ValidationError(g internal/agent/registry.GrantArg)
agent/registry.GrantArg.WriteTo(g internal/agent/registry.GrantArg, arg map[string]interface)
agent/registry.HandleRegisterEvent(eventType string, payload map[string]interface, isBuiltin func(string))
agent/registry.HandleUnregisterEvent(payload map[string]interface, alive []string)
agent/registry.Help(host internal/agent/registry.Host, typeName string)
agent/registry.Instantiate(d internal/agent/registry.Descriptor, host internal/agent/registry.Host, arg map[string]interface)
agent/registry.Load(dataDir string)
agent/registry.Lookup(typeName string)
agent/registry.LookupTool(name string)
agent/registry.NewlyCreated(host internal/agent/registry.Host)
agent/registry.OwnerOf(name string)
agent/registry.ParseGrantArg(arg map[string]interface)
agent/registry.Record.ShouldRestore(r internal/agent/registry.Record)
agent/registry.Register(d internal/agent/registry.Descriptor)
agent/registry.RegisterTool(t internal/agent/registry.Tool)
agent/registry.RegisterToolReplace(t internal/agent/registry.Tool)
agent/registry.Restore(host internal/agent/registry.Host, recs []internal/agent/registry.Record)
agent/registry.Save(dataDir string, recs []internal/agent/registry.Record)
agent/registry.StartInstance(instance interface)
agent/registry.ToolOwner(name string)
agent/registry.ToolsFor(side internal/agent/registry.Side)
agent/registry.Types()
agent/registry.Unregister(typeName string, alive []string)
agent/registry.actionNames(d internal/agent/registry.Descriptor)
agent/registry.containsStr(list []string, s string)
agent/registry.decodeRegisterPayload(payload map[string]interface)
agent/registry.destroyAll(host internal/agent/registry.Host, typeName string)
agent/registry.errf(format string, args []interface)
agent/registry.init()
agent/registry.listAll(host internal/agent/registry.Host)
agent/registry.listOf(host internal/agent/registry.Host, typeName string)
agent/registry.normalizeList(in []string)
agent/registry.restartChild(host internal/agent/registry.Host, d internal/agent/registry.Descriptor, id string)
agent/registry.splitArgList(arg map[string]interface, key string)
agent/registry.splitCommaList(s string)
agent/registry.str(m map[string]interface, k string)
agent/registry.strOf(m map[string]interface, k string)
agent/registry.trim(s string)
```


---

## 记录表 agentreg

### 结构体

**`internal/agent/agentreg.Store`** size=40

```text
   0  mu                       sync.RWMutex
  24  recs                     map[string]*internal/kernelapi/model.AgentRecord
  32  onChange                 func([]internal/kernelapi/model.AgentRecord)
```

### 函数与方法

```text
agent/agentreg.(*Store).Facts(s *internal/agent/agentreg.Store, id string)
agent/agentreg.(*Store).ParentOf(s *internal/agent/agentreg.Store, agentID string)
agent/agentreg.(*Store).Present(s *internal/agent/agentreg.Store, id string)
agent/agentreg.(*Store).Records(s *internal/agent/agentreg.Store)
agent/agentreg.(*Store).Register(s *internal/agent/agentreg.Store, rec internal/kernelapi/model.AgentRecord)
agent/agentreg.(*Store).Remove(s *internal/agent/agentreg.Store, id string)
agent/agentreg.(*Store).Update(s *internal/agent/agentreg.Store, id string, fn func(*internal/kernelapi/model.AgentRecord))
agent/agentreg.(*Store).snapshotLocked(s *internal/agent/agentreg.Store)
agent/agentreg.New()
agent/agentreg.clone(s []string)
agent/agentreg.cloneArg(m map[string]interface)
agent/agentreg.cloneFacts(f internal/kernelapi/model.AgentFacts)
```


---

## 第 6 层基座 agent

### 结构体

**`internal/agent/agent.Agent`** size=1504

```text
   0  logIdentity              internal/agent/agent/child.LogIdentity
  32  id                       pkg/types.AgentID
  48  provider                 internal/agent/api.Provider
  64  providerManager          *internal/agent/provider.ProviderManager
  72  io                       *internal/agent/io.IOManager
  80  kernelSource             string
  96  parentID                 string
 112  preferredProvider        string
 128  systemPrompt             string
 144  taskPrompt               string
 160  dataDir                  string
 176  workDir                  string
 192  children                 internal/agent/agent/child.Registry
 216  impl                     interface
 232  callParent               internal/agent/agent.CallParentFunc
 240  instances                *internal/agent/agent.InstanceManager
 248  cfg                      internal/agent/agent.AgentConfig
 568  stageHooks               internal/agent/agent.stageHookTable
 600  stageHost                *internal/agent/kit.StageHostType
 608  rtOut                    internal/agent/agent.rtOutputState
 656  cfgStore                 internal/kernelapi.ConfigStore
 672  ctx                      context.Context
 688  cancel                   context.CancelFunc
 696  agentCap                 internal/agent/io.OutputCapability
 704  allowedOutputs           []string
 728  toolAllow                []string
 752  toolAdd                  []string
 776  toolDeny                 []string
 800  toolAllowSet             []string
 824  toolAddSet               []string
 848  toolDenySet              []string
 872  selfInputCh              chan
 880  llm                      internal/kernelapi.LLMClient
 896  extractor                internal/artifacts.Extractor
 912  norm                     internal/artifacts.Norm
 928  memOps                   internal/kernelapi.MemoryOps
 944  embedder                 internal/agent/agent.Embedder
 960  multimodal               internal/kernelapi.MultimodalSpace
 976  semanticMu               sync.RWMutex
1000  toolExec                 internal/agent/api.ToolExecutor
1016  gate                     internal/kernelapi.SecurityGate
1032  pluginDir                string
1048  toolDefs                 internal/agent/agent.ToolDefsFace
1056  contextStats             internal/agent/agent.ContextStats
1072  depParser                func()
1080  fusionCfg                interface
1096  personality              interface
1112  personaStore             interface
1128  cancelLLM                context.CancelFunc
1136  llmMu                    sync.Mutex
1144  cancelTools              map[uint64]context.CancelFunc
1152  toolSeq                  uint64
1160  toolMu                   sync.Mutex
1168  interruptInput           bool
1176  lastInput                map[string]time.Time
1184  lastInputMu              sync.Mutex
1192  deviceFace               internal/kernelapi.DeviceFace
1208  deviceMu                 sync.RWMutex
1232  deviceFaceUnsub          func()
1240  agents                   internal/kernelapi.AgentRegistry
1256  securityScopeView        internal/kernelapi.SecurityScope
1272  securityScopeOnce        sync.Once
1288  usageLedger              internal/agent/kit.Ledger
1360  statusSecMu              sync.RWMutex
1384  statusSections           map[string]internal/agent/agent.StatusSection
1392  startOnce                sync.Once
1408  hooks                    internal/agent/agent.Hooks
1480  periodic                 []internal/agent/agent.PeriodicTask
```

**`internal/agent/agent.AgentConfig`** size=320

```text
   0  ID                       pkg/types.AgentID
  16  KernelSource             string
  32  TypeName                 string
  48  ParentID                 string
  64  DataDir                  string
  80  WorkDir                  string
  96  TaskPrompt               string
 112  AllowedTools             []string
 136  AddTools                 []string
 160  DenyTools                []string
 184  AllowedPlugins           []string
 208  AddPlugins               []string
 232  DenyPlugins              []string
 256  AllowedOutputs           []string
 280  Agents                   internal/kernelapi.AgentRegistry
 296  AgentCap                 internal/agent/io.OutputCapability
 304  Cfg                      internal/kernelapi.ConfigStore
```

**`internal/agent/agent.CallKind`** size=16

```text
   0  str                      *uint8
   8  len                      int
```

**`internal/agent/agent.CallLevel`** size=16

```text
   0  str                      *uint8
   8  len                      int
```

**`internal/agent/agent.Hooks`** size=72

```text
   0  Runtime                  internal/agent/agent.RuntimeHooks
  56  ContextBudget            func(*internal/agent/agent.Agent,
  64  OverflowHandler          func(*internal/agent/agent.Agent,
```

**`internal/agent/agent.HostDeps`** size=56

```text
   0  RevokePolicy             func(string)
   8  UnregisterInbound        func(string)
  16  OnDispose                func(internal/agent/agent/child.Entry)
  24  ChannelRegistry          *internal/agent/io.ChannelRegistry
  32  DeviceFaceOf             func()
  40  RouteTo                  func(string,
  48  SkipReply                func(*internal/agent/io.InputEvent,
```

**`internal/agent/agent.InstanceManager`** size=120

```text
   0  host                     internal/agent/agent.InstanceHost
  16  deps                     internal/agent/agent.HostDeps
  72  createdMu                sync.Mutex
  80  lastCreated              interface
  96  ownMu                    sync.Mutex
 104  own                      internal/kernelapi.AgentRegistry
```

**`internal/agent/agent.MainValuesView`** size=48

```text
   0  FusionCfg                interface
  16  Personality              interface
  32  PersonaStore             interface
```

**`internal/agent/agent.OverflowRequest`** size=32

```text
   0  Kind                     internal/agent/agent.OverflowKind
   8  Query                    string
  24  Force                    bool
```

**`internal/agent/agent.PeriodicTask`** size=32

```text
   0  Name                     string
  16  Interval                 time.Duration
  24  Run                      func(*internal/agent/agent.Agent)
```

**`internal/agent/agent.ReturnTarget`** size=32

```text
   0  Channel                  string
  16  AgentID                  string
```

**`internal/agent/agent.RootHost`** size=328

```text
   0  seed                     internal/agent/agent.AgentConfig
 320  root                     *internal/agent/agent.Agent
```

**`internal/agent/agent.RuntimeHooks`** size=56

```text
   0  Initialize               func(*internal/agent/agent.Agent)
   8  Restore                  func(*internal/agent/agent.Agent,
  16  Start                    func(*internal/agent/agent.Agent)
  24  Stop                     func(*internal/agent/agent.Agent)
  32  DrainTerminal            func(*internal/agent/agent.Agent,
  40  InterruptPending         func(*internal/agent/agent.Agent)
  48  RoundsExecuted           func(*internal/agent/agent.Agent)
```

**`internal/agent/agent.SelfInputMsg`** size=48

```text
   0  Text                     string
  16  Channel                  string
  32  Kind                     string
```

**`internal/agent/agent.StageHook`** size=48

```text
   0  Name                     string
  16  Order                    int
  24  Scope                    internal/agent/agent.StageScope
  32  OwnsTool                 func(string)
  40  Fn                       func(*sdk:sdk.StageContext)
```

**`internal/agent/agent.StageLayer`** size=16

```text
   0  str                      *uint8
   8  len                      int
```

**`internal/agent/agent.StatusSection`** size=32

```text
   0  Key                      string
  16  Payload                  interface
```

**`internal/agent/agent.callParentTool`** size=64

```text
   0  name                     string
  16  desc                     string
  32  level                    internal/agent/agent.CallLevel
  48  kind                     internal/agent/agent.CallKind
```

**`internal/agent/agent.inputSink`** size=8

```text
   0  a                        *internal/agent/agent.Agent
```

**`internal/agent/agent.item·1`** size=48

```text
   0  name                     string
  16  plugin                   string
  32  desc                     string
```

**`internal/agent/agent.kernelFamilyTool`** size=80

```text
   0  name                     string
  16  desc                     string
  32  props                    map[string]interface
  40  required                 []string
  64  outputGate               bool
  72  handle                   func(internal/agent/registry.ToolCtx,
```

**`internal/agent/agent.rtOutputState`** size=48

```text
   0  mu                       sync.Mutex
   8  name                     string
  24  pump                     *internal/agent/kit.OutputPump
  32  bindErr                  error
```

**`internal/agent/agent.securitySection`** size=24

```text
   0  Posture                  string
  16  Enabled                  bool
```

**`internal/agent/agent.stageHookTable`** size=32

```text
   0  mu                       sync.RWMutex
  24  byID                     map[sdk:sdk.Stage][]internal/agent/agent.StageHook
```

### 函数与方法

```text
agent/agent.(*Agent).ActiveLLMSource(a *internal/agent/agent.Agent)
agent/agent.(*Agent).AdminChild(a *internal/agent/agent.Agent, typeName string, action string, arg map[string]interface)
agent/agent.(*Agent).AgentCapabilities(a *internal/agent/agent.Agent)
agent/agent.(*Agent).AgentID(a *internal/agent/agent.Agent)
agent/agent.(*Agent).AgentsRegistry(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ArchiveBeforeWrite(a *internal/agent/agent.Agent, path string)
agent/agent.(*Agent).BeginSecurityRound(a *internal/agent/agent.Agent, payload map[string]interface, source string)
agent/agent.(*Agent).CallParent(a *internal/agent/agent.Agent, level internal/agent/agent.CallLevel, kind internal/agent/agent.CallKind, text string, meta map[string]interface)
agent/agent.(*Agent).Cancel(a *internal/agent/agent.Agent)
agent/agent.(*Agent).CancelCurrentLLM(a *internal/agent/agent.Agent)
agent/agent.(*Agent).Cfg(a *internal/agent/agent.Agent)
agent/agent.(*Agent).CfgBool(a *internal/agent/agent.Agent, key string, def bool)
agent/agent.(*Agent).CfgDuration(a *internal/agent/agent.Agent, key string, def time.Duration)
agent/agent.(*Agent).CfgInt(a *internal/agent/agent.Agent, key string, def int)
agent/agent.(*Agent).CfgString(a *internal/agent/agent.Agent, key string, def string)
agent/agent.(*Agent).CheckNetwork(a *internal/agent/agent.Agent)
agent/agent.(*Agent).CheckPath(a *internal/agent/agent.Agent, direction string, path string)
agent/agent.(*Agent).Children(a *internal/agent/agent.Agent)
agent/agent.(*Agent).CleanText(a *internal/agent/agent.Agent, text string)
agent/agent.(*Agent).CloseRTOutput(a *internal/agent/agent.Agent)
agent/agent.(*Agent).CollectStatusSections(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ComefromForAgent(a *internal/agent/agent.Agent)
agent/agent.(*Agent).CompleteLLMNoRetry(a *internal/agent/agent.Agent, ctx context.Context, req *internal/agent/api.CompletionRequest)
agent/agent.(*Agent).Config(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ContextAccumulated(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ContextLen(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ContextTokenBudget(a *internal/agent/agent.Agent, b internal/agent/kit.TokenBudget)
agent/agent.(*Agent).ContextWindow(a *internal/agent/agent.Agent)
agent/agent.(*Agent).Ctx(a *internal/agent/agent.Agent)
agent/agent.(*Agent).CtxTuning(a *internal/agent/agent.Agent)
agent/agent.(*Agent).DataDir(a *internal/agent/agent.Agent)
agent/agent.(*Agent).DeclareChildPolicy(a *internal/agent/agent.Agent, childID string, allow []string, deny []string)
agent/agent.(*Agent).DenseDim(a *internal/agent/agent.Agent)
agent/agent.(*Agent).DenseFingerprint(a *internal/agent/agent.Agent)
agent/agent.(*Agent).DenseSimilarity(a *internal/agent/agent.Agent, x []float64, y []float64)
agent/agent.(*Agent).DeviceFaceOf(a *internal/agent/agent.Agent)
agent/agent.(*Agent).EmbedTexts(a *internal/agent/agent.Agent, texts []string)
agent/agent.(*Agent).EmbedTextsDense(a *internal/agent/agent.Agent, texts []string)
agent/agent.(*Agent).EmbedderLoaded(a *internal/agent/agent.Agent)
agent/agent.(*Agent).EmitRTText(a *internal/agent/agent.Agent, text string, queued bool)
agent/agent.(*Agent).EmitReply(a *internal/agent/agent.Agent, evt *internal/agent/io.InputEvent, text string)
agent/agent.(*Agent).EmitSkippedReply(a *internal/agent/agent.Agent, evt *internal/agent/io.InputEvent, reason string)
agent/agent.(*Agent).EnsureInstanceManager(a *internal/agent/agent.Agent)
agent/agent.(*Agent).EnsureWorkDir(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ExecuteAdminChild(a *internal/agent/agent.Agent, tc internal/agent/api.ToolCall)
agent/agent.(*Agent).ExecuteAdminChildHelp(a *internal/agent/agent.Agent, tc internal/agent/api.ToolCall)
agent/agent.(*Agent).ExecuteAdminChildList(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ExecuteCallParent(a *internal/agent/agent.Agent, level internal/agent/agent.CallLevel, kind internal/agent/agent.CallKind, text string)
agent/agent.(*Agent).ExecuteGetPluginTools(a *internal/agent/agent.Agent, pluginName string)
agent/agent.(*Agent).ExecuteInputChannels(a *internal/agent/agent.Agent, tc internal/agent/api.ToolCall)
agent/agent.(*Agent).ExecuteLLMTool(a *internal/agent/agent.Agent, tc internal/agent/api.ToolCall)
agent/agent.(*Agent).ExecuteOutputListChannels(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ExecutePluginReload(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ExecuteSecretTool(a *internal/agent/agent.Agent, tc internal/agent/api.ToolCall)
agent/agent.(*Agent).ExtractKeywords(a *internal/agent/agent.Agent, text string)
agent/agent.(*Agent).FilterToolDefsForRender(a *internal/agent/agent.Agent, tools []interface)
agent/agent.(*Agent).Gate(a *internal/agent/agent.Agent)
agent/agent.(*Agent).GetKernelStatus(a *internal/agent/agent.Agent)
agent/agent.(*Agent).Hooks(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ID(a *internal/agent/agent.Agent)
agent/agent.(*Agent).IO(a *internal/agent/agent.Agent)
agent/agent.(*Agent).IOView(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ImageDense(a *internal/agent/agent.Agent, img []uint8, mime string)
agent/agent.(*Agent).InjectSelf(a *internal/agent/agent.Agent, task string)
agent/agent.(*Agent).InjectSelfChannel(a *internal/agent/agent.Agent, msg internal/agent/agent.SelfInputMsg)
agent/agent.(*Agent).InstallCallParent(a *internal/agent/agent.Agent, fn internal/agent/agent.CallParentFunc)
agent/agent.(*Agent).InstanceDir(a *internal/agent/agent.Agent)
agent/agent.(*Agent).IsChild(a *internal/agent/agent.Agent)
agent/agent.(*Agent).IsChildAgent(a *internal/agent/agent.Agent)
agent/agent.(*Agent).IsDuplicateInput(a *internal/agent/agent.Agent, source string, content string)
agent/agent.(*Agent).IsKernelLevelSource(a *internal/agent/agent.Agent, source string)
agent/agent.(*Agent).IsOutputAllowed(a *internal/agent/agent.Agent, channel string)
agent/agent.(*Agent).LLM(a *internal/agent/agent.Agent)
agent/agent.(*Agent).LLMMaxContextTokens(a *internal/agent/agent.Agent)
agent/agent.(*Agent).LLMSourceSupports(a *internal/agent/agent.Agent, kind string)
agent/agent.(*Agent).LLMSources(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ListChildren(a *internal/agent/agent.Agent, typeName string)
agent/agent.(*Agent).Logf(a *internal/agent/agent.Agent, format string, args []interface)
agent/agent.(*Agent).MainValues(a *internal/agent/agent.Agent)
agent/agent.(*Agent).MaxToolTurns(a *internal/agent/agent.Agent)
agent/agent.(*Agent).MediaBlockID(a *internal/agent/agent.Agent, mime string, data []uint8)
agent/agent.(*Agent).MountDeviceFace(a *internal/agent/agent.Agent, deriver interface)
agent/agent.(*Agent).MountDeviceFaceFromKernel(a *internal/agent/agent.Agent)
agent/agent.(*Agent).MountMainValues(a *internal/agent/agent.Agent, fusionCfg interface, personality interface, personaStore interface)
agent/agent.(*Agent).MountProviders(a *internal/agent/agent.Agent, p internal/agent/api.Provider, pm *internal/agent/provider.ProviderManager)
agent/agent.(*Agent).MountSemantic(a *internal/agent/agent.Agent, embedder internal/agent/agent.Embedder, multimodal internal/kernelapi.MultimodalSpace)
agent/agent.(*Agent).MountSemanticOps(a *internal/agent/agent.Agent, extractor internal/artifacts.Extractor, norm internal/artifacts.Norm, memOps internal/kernelapi.MemoryOps)
agent/agent.(*Agent).MountSurface(a *internal/agent/agent.Agent, io *internal/agent/io.IOManager, stageHost *internal/agent/kit.StageHostType, gate internal/kernelapi.SecurityGate, agents internal/kernelapi.AgentRegistry, pluginDir string, llm internal/kernelapi.LLMClient)
agent/agent.(*Agent).MountTypeFaces(a *internal/agent/agent.Agent, toolDefs internal/agent/agent.ToolDefsFace, stats internal/agent/agent.ContextStats, depParser func())
agent/agent.(*Agent).NewSituation(a *internal/agent/agent.Agent, features []internal/kernelapi/model.SituationFeature)
agent/agent.(*Agent).OwnerID(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ParentSource(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ParseSortMode(a *internal/agent/agent.Agent, s string)
agent/agent.(*Agent).PeriodicForLoop(a *internal/agent/agent.Agent)
agent/agent.(*Agent).PluginDirPath(a *internal/agent/agent.Agent)
agent/agent.(*Agent).PluginHost(a *internal/agent/agent.Agent)
agent/agent.(*Agent).PluginToolParallelSafe(a *internal/agent/agent.Agent, name string)
agent/agent.(*Agent).PreferredProvider(a *internal/agent/agent.Agent)
agent/agent.(*Agent).PromptSections(a *internal/agent/agent.Agent)
agent/agent.(*Agent).PublicToolDefs(a *internal/agent/agent.Agent)
agent/agent.(*Agent).PushLLMDelta(a *internal/agent/agent.Agent, round int, text string, reasoning string)
agent/agent.(*Agent).PushLLMFinal(a *internal/agent/agent.Agent, round int, resp *internal/agent/api.CompletionResponse)
agent/agent.(*Agent).RegisterExtSlot(a *internal/agent/agent.Agent, tools []internal/agent/registry.Tool)
agent/agent.(*Agent).RegisterInboundChannel(a *internal/agent/agent.Agent, ch string, plugin string)
agent/agent.(*Agent).RegisterPeriodic(a *internal/agent/agent.Agent, t internal/agent/agent.PeriodicTask)
agent/agent.(*Agent).RegisterSection(a *internal/agent/agent.Agent, key string, provider func())
agent/agent.(*Agent).RegisterStatusSection(a *internal/agent/agent.Agent, s internal/agent/agent.StatusSection)
agent/agent.(*Agent).RegisterToolCancel(a *internal/agent/agent.Agent, cancel context.CancelFunc)
agent/agent.(*Agent).RegistryToolDefs(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ResolveOutputTarget(a *internal/agent/agent.Agent, channel string)
agent/agent.(*Agent).RestoreInstance(a *internal/agent/agent.Agent, dir string)
agent/agent.(*Agent).ReturnPending(a *internal/agent/agent.Agent, events []*internal/agent/io.InputEvent, target internal/agent/agent.ReturnTarget)
agent/agent.(*Agent).ReviewToolResultContent(a *internal/agent/agent.Agent, tool string, text string)
agent/agent.(*Agent).RevokeChildPolicy(a *internal/agent/agent.Agent, childID string)
agent/agent.(*Agent).RevokeChildPolicy-fm(childID string)
agent/agent.(*Agent).RoundsExecuted(a *internal/agent/agent.Agent)
agent/agent.(*Agent).RouteInputByOwner(a *internal/agent/agent.Agent, evt *internal/agent/io.InputEvent)
agent/agent.(*Agent).RouteInputByOwner-fm(evt *internal/agent/io.InputEvent)
agent/agent.(*Agent).RouteInputTo(a *internal/agent/agent.Agent, agentID string, evt *internal/agent/io.InputEvent)
agent/agent.(*Agent).RunKernelDrivenStage(a *internal/agent/agent.Agent, stage sdk:sdk.Stage, ctx *sdk:sdk.StageContext)
agent/agent.(*Agent).RunStage(a *internal/agent/agent.Agent, stage sdk:sdk.Stage, ctx *sdk:sdk.StageContext)
agent/agent.(*Agent).RunToolBatch(a *internal/agent/agent.Agent, ctx context.Context, calls []internal/agent/api.ToolCall)
agent/agent.(*Agent).RunToolStage(a *internal/agent/agent.Agent, stage sdk:sdk.Stage, tc internal/agent/api.ToolCall, result *sdk:sdk.ToolResult)
agent/agent.(*Agent).ScrubForLog(a *internal/agent/agent.Agent, text string, where string)
agent/agent.(*Agent).SecretStore(a *internal/agent/agent.Agent)
agent/agent.(*Agent).SecurityPosture(a *internal/agent/agent.Agent)
agent/agent.(*Agent).SelfInputChan(a *internal/agent/agent.Agent)
agent/agent.(*Agent).SetCtx(a *internal/agent/agent.Agent, ctx context.Context, cancel context.CancelFunc)
agent/agent.(*Agent).SetHooks(a *internal/agent/agent.Agent, h internal/agent/agent.Hooks)
agent/agent.(*Agent).SetPreferredProvider(a *internal/agent/agent.Agent, name string)
agent/agent.(*Agent).SetProviderSecretStore(a *internal/agent/agent.Agent, s internal/kernelapi.SecretStore)
agent/agent.(*Agent).SetRTOutputChannel(a *internal/agent/agent.Agent, name string)
agent/agent.(*Agent).SetSystemPrompt(a *internal/agent/agent.Agent, p string)
agent/agent.(*Agent).SetToolExec(a *internal/agent/agent.Agent, t internal/agent/api.ToolExecutor)
agent/agent.(*Agent).Similarity(a *internal/agent/agent.Agent, x map[string]float64, y map[string]float64)
agent/agent.(*Agent).SituationKeys(a *internal/agent/agent.Agent, s internal/kernelapi/model.Situation)
agent/agent.(*Agent).StageHost(a *internal/agent/agent.Agent)
agent/agent.(*Agent).Start(a *internal/agent/agent.Agent)
agent/agent.(*Agent).Start-fm()
agent/agent.(*Agent).Stop(a *internal/agent/agent.Agent)
agent/agent.(*Agent).StreamLLM(a *internal/agent/agent.Agent, ctx context.Context, req *internal/agent/api.CompletionRequest)
agent/agent.(*Agent).SubscribeDeviceFace(a *internal/agent/agent.Agent, bus internal/kernelapi.EventBus)
agent/agent.(*Agent).SystemPrompt(a *internal/agent/agent.Agent)
agent/agent.(*Agent).TaskPrompt(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ThinkingEnabled(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ToolParallelSafe(a *internal/agent/agent.Agent, name string)
agent/agent.(*Agent).TypeName(a *internal/agent/agent.Agent)
agent/agent.(*Agent).UnregisterToolCancel(a *internal/agent/agent.Agent, seq uint64)
agent/agent.(*Agent).UsageLedger(a *internal/agent/agent.Agent)
agent/agent.(*Agent).agentsRegistry(a *internal/agent/agent.Agent)
agent/agent.(*Agent).channelRegistry(a *internal/agent/agent.Agent)
agent/agent.(*Agent).clampPriority(a *internal/agent/agent.Agent, declared string, source string)
agent/agent.(*Agent).clampPriority-fm(declared string, source string)
agent/agent.(*Agent).completeLLM(a *internal/agent/agent.Agent, ctx context.Context, req *internal/agent/api.CompletionRequest, noRetry bool)
agent/agent.(*Agent).contextStatsFace(a *internal/agent/agent.Agent)
agent/agent.(*Agent).gateField(a *internal/agent/agent.Agent)
agent/agent.(*Agent).kernelIO(a *internal/agent/agent.Agent)
agent/agent.(*Agent).logPosture(a *internal/agent/agent.Agent)
agent/agent.(*Agent).outputSendChannels(a *internal/agent/agent.Agent)
agent/agent.(*Agent).ownsTool(a *internal/agent/agent.Agent, name string)
agent/agent.(*Agent).pluginDirField(a *internal/agent/agent.Agent)
agent/agent.(*Agent).pluginRegForStatus(a *internal/agent/agent.Agent)
agent/agent.(*Agent).pluginToolDef(a *internal/agent/agent.Agent, name string)
agent/agent.(*Agent).pluginToolDefs(a *internal/agent/agent.Agent)
agent/agent.(*Agent).pluginToolParallelSafe(a *internal/agent/agent.Agent, name string)
agent/agent.(*Agent).pluginViewFor(a *internal/agent/agent.Agent, agentID string, writable bool)
agent/agent.(*Agent).renderInputChannels(a *internal/agent/agent.Agent, list []internal/agent/io.InputChannel, title string)
agent/agent.(*Agent).renderInputChannelsByAgent(a *internal/agent/agent.Agent, all []internal/agent/io.InputChannel)
agent/agent.(*Agent).returnToChannels(a *internal/agent/agent.Agent, events []*internal/agent/io.InputEvent, channel string)
agent/agent.(*Agent).runOwnTool(a *internal/agent/agent.Agent, ctx context.Context, c internal/agent/api.ToolCall)
agent/agent.(*Agent).runPluginStages(a *internal/agent/agent.Agent, stage sdk:sdk.Stage, ctx *sdk:sdk.StageContext)
agent/agent.(*Agent).scrubForLog(a *internal/agent/agent.Agent, text string, where string)
agent/agent.(*Agent).securityRoundDegraded(a *internal/agent/agent.Agent, err error)
agent/agent.(*Agent).securitySectionValue(a *internal/agent/agent.Agent)
agent/agent.(*Agent).stageHooksFor(a *internal/agent/agent.Agent, stage sdk:sdk.Stage)
agent/agent.(*Agent).stageLayerOf(a *internal/agent/agent.Agent, stage sdk:sdk.Stage)
agent/agent.(*Agent).stampStageIdentity(a *internal/agent/agent.Agent, ctx *sdk:sdk.StageContext)
agent/agent.(*Agent).startOnceBody(a *internal/agent/agent.Agent)
agent/agent.(*Agent).startOnceBody-fm()
agent/agent.(*Agent).streamLLM(a *internal/agent/agent.Agent, ctx context.Context, req *internal/agent/api.CompletionRequest)
agent/agent.(*Agent).toolAllowedForRender(a *internal/agent/agent.Agent, name string)
agent/agent.(*Agent).toolDefOf(a *internal/agent/agent.Agent, name string)
agent/agent.(*Agent).toolDefsFace(a *internal/agent/agent.Agent)
agent/agent.(*Agent).toolExecutor(a *internal/agent/agent.Agent)
agent/agent.(*Agent).usageStatusSnapshot(a *internal/agent/agent.Agent)
agent/agent.(*Agent).wireIO(a *internal/agent/agent.Agent)
agent/agent.(*Agent).wrapStreamWithStage(a *internal/agent/agent.Agent, ctx context.Context, in <-chan, round int)
agent/agent.(*InstanceManager).DataDir(m *internal/agent/agent.InstanceManager)
agent/agent.(*InstanceManager).DestroyChild(m *internal/agent/agent.InstanceManager, id string, residual string, channels string)
agent/agent.(*InstanceManager).Forget(m *internal/agent/agent.InstanceManager, id string)
agent/agent.(*InstanceManager).GetChild(m *internal/agent/agent.InstanceManager, id string)
agent/agent.(*InstanceManager).ListChildren(m *internal/agent/agent.InstanceManager, typeName string)
agent/agent.(*InstanceManager).MarkCreated(m *internal/agent/agent.InstanceManager, a *internal/agent/agent.Agent)
agent/agent.(*InstanceManager).NewlyCreated(m *internal/agent/agent.InstanceManager)
agent/agent.(*InstanceManager).OwnerID(m *internal/agent/agent.InstanceManager)
agent/agent.(*InstanceManager).Records(m *internal/agent/agent.InstanceManager)
agent/agent.(*InstanceManager).RecreateChild(m *internal/agent/agent.InstanceManager, typeName string, id string)
agent/agent.(*InstanceManager).Remember(m *internal/agent/agent.InstanceManager, typeName string, id string, arg map[string]interface)
agent/agent.(*InstanceManager).Restore(m *internal/agent/agent.InstanceManager)
agent/agent.(*InstanceManager).RollbackConstruct(m *internal/agent/agent.InstanceManager, typeName string, id string)
agent/agent.(*InstanceManager).Root(m *internal/agent/agent.InstanceManager)
agent/agent.(*InstanceManager).SendToChild(m *internal/agent/agent.InstanceManager, id string, text string)
agent/agent.(*InstanceManager).WorkDirOf(m *internal/agent/agent.InstanceManager, typeName string, id string)
agent/agent.(*InstanceManager).applyChannelPolicy(m *internal/agent/agent.InstanceManager, id string, chans []string, decl string)
agent/agent.(*InstanceManager).markCreated(m *internal/agent/agent.InstanceManager, a *internal/agent/agent.Agent)
agent/agent.(*InstanceManager).persist(m *internal/agent/agent.InstanceManager)
agent/agent.(*InstanceManager).registry(m *internal/agent/agent.InstanceManager)
agent/agent.(*InstanceManager).snapshotOf(m *internal/agent/agent.InstanceManager, id string)
agent/agent.(*RootHost).DataDir(h *internal/agent/agent.RootHost)
agent/agent.(*RootHost).DestroyChild(h *internal/agent/agent.RootHost, id string, residual string, channels string)
agent/agent.(*RootHost).GetChild(h *internal/agent/agent.RootHost, id string)
agent/agent.(*RootHost).ListChildren(h *internal/agent/agent.RootHost, typeName string)
agent/agent.(*RootHost).NewlyCreated(h *internal/agent/agent.RootHost)
agent/agent.(*RootHost).OwnerID(h *internal/agent/agent.RootHost)
agent/agent.(*RootHost).RollbackConstruct(h *internal/agent/agent.RootHost, ~p1 string, ~p2 string)
agent/agent.(*RootHost).Root(h *internal/agent/agent.RootHost)
agent/agent.(*RootHost).SendToChild(h *internal/agent/agent.RootHost, id string, text string)
agent/agent.(*RootHost).SetRoot(h *internal/agent/agent.RootHost, instance interface)
agent/agent.(*RootHost).WorkDirOf(h *internal/agent/agent.RootHost, typeName string, id string)
agent/agent.(*RootHost).noChildren(h *internal/agent/agent.RootHost)
agent/agent.(*inputSink).Deliver(s *internal/agent/agent.inputSink, evt interface)
agent/agent.BuildCallParent(parent *internal/agent/agent.Agent, childID string, inboundCh string)
agent/agent.CallKind.Validate(k internal/agent/agent.CallKind)
agent/agent.CallLevel.Validate(l internal/agent/agent.CallLevel)
agent/agent.ChildInboundChannel(childID string)
agent/agent.FirstNonEmpty(a string, b string)
agent/agent.GetFloat(m map[string]interface, key string)
agent/agent.GetString(m map[string]interface, key string)
agent/agent.GetStringSlice(m map[string]interface, key string)
agent/agent.IsOutputGateTool(name string)
agent/agent.New(cfg internal/agent/agent.AgentConfig)
agent/agent.NewInstanceManager(host internal/agent/agent.InstanceHost)
agent/agent.NewLLMSection(providerName string, sourceCount int)
agent/agent.NewRootHost(seed internal/agent/agent.AgentConfig)
agent/agent.NewRuntimeSection()
agent/agent.ReviewInputContent(round internal/kernelapi.SecurityRound, payload map[string]interface, source string, text string)
agent/agent.SecurityPosture.String(p internal/agent/agent.SecurityPosture)
agent/agent.StageHostOf()
agent/agent.StageLayerOf(stage sdk:sdk.Stage)
agent/agent.StampComeFrom(extra map[string]interface, v string)
agent/agent.ToolExecOf()
agent/agent.ToolRegistryOf()
agent/agent.TruncateStr(s string, max int)
agent/agent.agentLogIdentity(cfg internal/agent/agent.AgentConfig)
agent/agent.agentOf(c internal/agent/registry.ToolCtx)
agent/agent.callParentTools()
agent/agent.channelDirection(t internal/agent/io.DeviceType)
agent/agent.channelInfoFromIO(ch internal/agent/io.ChannelInfo)
agent/agent.channelPolicyName(decl string)
agent/agent.childStopDeps(m *internal/agent/agent.InstanceManager)
agent/agent.cleanParamsOf(p map[string]interface)
agent/agent.collectKernelStatus(startTime time.Time, agentID string, providerName string, sourceCount int, toolReg *internal/agent/kit.ToolRegistry, iom *internal/agent/io.IOManager, pluginReg internal/kernelapi.PluginHost)
agent/agent.comeFromFor(parentID string)
agent/agent.contentReview(round internal/kernelapi.SecurityRound, text string, source string)
agent/agent.delivered(owner string, evt *internal/agent/io.InputEvent)
agent/agent.encodeSection(key string, s internal/agent/agent.StatusSection, raw encoding/json/jsontext.Value)
agent/agent.firstLines(s string, n int, maxRunes int)
agent/agent.handleAdminChild(c internal/agent/registry.ToolCtx, tc internal/agent/api.ToolCall)
agent/agent.handleAdminChildHelp(c internal/agent/registry.ToolCtx, tc internal/agent/api.ToolCall)
agent/agent.handleAdminChildList(c internal/agent/registry.ToolCtx, tc internal/agent/api.ToolCall)
agent/agent.hookApplies(h internal/agent/agent.StageHook, ctx *sdk:sdk.StageContext)
agent/agent.init()
agent/agent.init.0()
agent/agent.init.1()
agent/agent.init.2()
agent/agent.kernelFamilyTools()
agent/agent.llmToolSchema(name string, desc string, params map[string]interface)
agent/agent.map.init.0()
agent/agent.orDash(s string)
agent/agent.ownerLabel(owner string)
agent/agent.pluginSuffix(ch internal/agent/io.InputChannel)
agent/agent.policyLabel(ch internal/agent/io.InputChannel)
agent/agent.policySuffix(ch internal/agent/io.InputChannel)
agent/agent.registerCallParentTools()
agent/agent.registerChildAdminTools()
agent/agent.renderInputChannelDetail(ch internal/agent/io.InputChannel)
agent/agent.runStageHooks(hooks []internal/agent/agent.StageHook, ctx *sdk:sdk.StageContext)
agent/agent.sanitizeDirName(s string)
agent/agent.splitToolPatterns(in []string)
agent/agent.stageDeniedText(ctx *sdk:sdk.StageContext, tool string)
agent/agent.strArg(tc internal/agent/api.ToolCall, key string)
agent/agent.toolNameOfDef(raw interface)
agent/agent.toolPluginOf(name string)
agent/agent.toolSchemaOf(name string, desc string, properties map[string]interface)
agent/agent.topLevelExtraArgs(tc internal/agent/api.ToolCall)
```


---

## 授权代数 authz

### 函数与方法

```text
authz.AnyHit(patterns []string, name string)
authz.Table(all []string, allow []string, add []string, deny []string)
authz.Visible(name string, allow []string, add []string, deny []string)
authz.wildcardHit(pattern string, name string)
```


---

## agent 模块装配

### 结构体

**`internal/kernelmod/agent.Module`** size=0

```text
```

**`internal/kernelmod/agent/agenttype.Host`** size=0

```text
```

**`internal/kernelmod/agent/agenttype.pluginChild`** size=216

```text
   0  base                     *internal/agent/agent/child.Child
   8  def                      sdk:sdk.AgentTypeDef
 208  a                        *internal/agent/agent.Agent
```

**`internal/kernelmod/agent/agenttype.pluginFrame`** size=16

```text
   0  a                        *internal/agent/agent.Agent
   8  f                        *internal/kernelmod/agent/agenttype.pluginTask
```

**`internal/kernelmod/agent/agenttype.pluginRuntime`** size=8

```text
   0  a                        *internal/agent/agent.Agent
```

**`internal/kernelmod/agent/agenttype.pluginTask`** size=120

```text
   0  Input                    string
  16  Msgs                     []internal/agent/api.Message
  40  PendingTools             []internal/agent/api.ToolCall
  64  ToolResults              []internal/kernelmod/agent/agenttype.toolResultItem
  88  Response                 string
 104  Turn                     int
 112  evt                      *internal/agent/io.InputEvent
```

**`internal/kernelmod/agent/agenttype.toolResultItem`** size=48

```text
   0  CallID                   string
  16  Name                     string
  32  Output                   string
```

### 函数与方法

```text
kernelmod/agent.(*Module).Init(~p0 *internal/kernelmod/agent.Module, k *internal/kstate.State)
kernelmod/agent.(*Module).Name(~p0 *internal/kernelmod/agent.Module)
kernelmod/agent.(*Module).Provides(~p0 *internal/kernelmod/agent.Module)
kernelmod/agent.(*Module).Requires(~p0 *internal/kernelmod/agent.Module)
kernelmod/agent.Module.Init(~p0 internal/kernelmod/agent.Module, k *internal/kstate.State)
kernelmod/agent.Module.Name()
kernelmod/agent.Module.Provides()
kernelmod/agent.Module.Requires()
kernelmod/agent.agentregOf(k *internal/kstate.State)
kernelmod/agent.buildAgent(k *internal/kstate.State)
kernelmod/agent.errMissing(moduleName string, facility string)
kernelmod/agent.init.0()
kernelmod/agent.llmClientOf(k *internal/kstate.State)
kernelmod/agent.loadPersonality(cfg *pkg/types.Config, cfgReg *internal/config.ConfigRegistry)
kernelmod/agent.mountRestoreOnReady(k *internal/kstate.State, agent *internal/agent/agent.Agent)
kernelmod/agent.mountSemanticFacilities(k *internal/kstate.State, a *internal/agent/agent.Agent)
kernelmod/agent.restoreChildren(a *internal/agent/agent.Agent)
kernelmod/agent.wirePluginSDK(k *internal/kstate.State)
kernelmod/agent/agenttype.(*Host).Assemble(h *internal/kernelmod/agent/agenttype.Host, plugin string, raw interface)
kernelmod/agent/agenttype.(*pluginChild).Agent(e *internal/kernelmod/agent/agenttype.pluginChild)
kernelmod/agent/agenttype.(*pluginChild).Base(e *internal/kernelmod/agent/agenttype.pluginChild)
kernelmod/agent/agenttype.(*pluginChild).Channels(e *internal/kernelmod/agent/agenttype.pluginChild)
kernelmod/agent/agenttype.(*pluginChild).Dispose(e *internal/kernelmod/agent/agenttype.pluginChild)
kernelmod/agent/agenttype.(*pluginChild).Kind(e *internal/kernelmod/agent/agenttype.pluginChild)
kernelmod/agent/agenttype.(*pluginChild).State(e *internal/kernelmod/agent/agenttype.pluginChild)
kernelmod/agent/agenttype.(*pluginRuntime).IsChild(r *internal/kernelmod/agent/agenttype.pluginRuntime)
kernelmod/agent/agenttype.SubscribeTypeEvents(ks *internal/kstate.State, aliveOf func(string))
kernelmod/agent/agenttype.adminImpl(def sdk:sdk.AgentTypeDef, host internal/agent/registry.Host, action string, arg map[string]interface)
kernelmod/agent/agenttype.agentCapOf(def sdk:sdk.AgentTypeDef)
kernelmod/agent/agenttype.applyMemory(cfg *internal/agent/agent.AgentConfig, kind string, root *internal/agent/agent.Agent, workDir string)
kernelmod/agent/agenttype.builtinPluginFn(ks *internal/kstate.State)
kernelmod/agent/agenttype.childIOOf(root *internal/agent/agent.Agent)
kernelmod/agent/agenttype.constructImpl(def sdk:sdk.AgentTypeDef, host internal/agent/registry.Host, arg map[string]interface)
kernelmod/agent/agenttype.contextBudgetFor(kind sdk:sdk.ContextKind, a *internal/agent/agent.Agent)
kernelmod/agent/agenttype.helpImpl(def sdk:sdk.AgentTypeDef, host internal/agent/registry.Host)
kernelmod/agent/agenttype.init.0()
kernelmod/agent/agenttype.initializeImpl(def sdk:sdk.AgentTypeDef, instance interface)
kernelmod/agent/agenttype.inputTextOf(evt *internal/agent/io.InputEvent)
kernelmod/agent/agenttype.installCallbacks(def sdk:sdk.AgentTypeDef, a *internal/agent/agent.Agent)
kernelmod/agent/agenttype.memoryKindOf(kind string)
kernelmod/agent/agenttype.newEntry(def sdk:sdk.AgentTypeDef, a *internal/agent/agent.Agent, id string)
kernelmod/agent/agenttype.newFrame(a *internal/agent/agent.Agent, f *internal/kernelmod/agent/agenttype.pluginTask)
kernelmod/agent/agenttype.newRuntime(a *internal/agent/agent.Agent)
kernelmod/agent/agenttype.nextInput(ctx context.Context, iom *internal/agent/io.IOManager, queue bool)
kernelmod/agent/agenttype.runLoop(def sdk:sdk.AgentTypeDef, a *internal/agent/agent.Agent, queue bool)
kernelmod/agent/agenttype.startLoop(def sdk:sdk.AgentTypeDef, a *internal/agent/agent.Agent)
kernelmod/agent/agenttype.strOf(arg map[string]interface, key string)
kernelmod/agent/agenttype.strPayload(m map[string]interface, k string)
kernelmod/agent/agenttype.toDescriptor(def sdk:sdk.AgentTypeDef, cap internal/agent/io.OutputCapability)
kernelmod/agent/agenttype.validateSpec(typeName string, spec sdk:sdk.AgentTypeSpec)
```


---

## rt 子

### 结构体

**`internal/agent/rtchild.M`** size=16

```text
   0  A                        *internal/agent/agent.Agent
   8  st                       *internal/agent/rtchild.rtState
```

**`internal/agent/rtchild.RTChildOptions`** size=272

```text
   0  ID                       string
  16  Input                    string
  32  Output                   string
  48  SystemPrompt             string
  64  PreferredProvider        string
  80  MaxTools                 int
  88  TempPath                 string
 104  WorkDir                  string
 120  AllowGraphWrite          bool
 128  AllowedTools             []string
 152  AddTools                 []string
 176  DenyTools                []string
 200  AllowedPlugins           []string
 224  AddPlugins               []string
 248  DenyPlugins              []string
```

**`internal/agent/rtchild.RTChildStats`** size=56

```text
   0  ID                       string
  16  Rounds                   uint64
  24  LastSeq                  uint64
  32  Dropped                  uint64
  40  Pending                  bool
  48  SuppressedCancels        uint64
```

**`internal/agent/rtchild.rtChild`** size=144

```text
   0  Child                    *internal/agent/agent/child.Child
   8  agent                    *internal/agent/agent.Agent
  16  slot                     *internal/agent/rtchild.rtSlot
  24  input                    string
  40  contextFullReported      bool
  48  output                   string
  64  createArg                map[string]interface
  72  mu                       sync.Mutex
  80  round                    uint64
  88  lastSeq                  uint64
  96  curCancel                context.CancelFunc
 104  critical                 int
 112  suppressedCancels        uint64
 120  history                  []internal/agent/api.Message
```

**`internal/agent/rtchild.rtSlot`** size=40

```text
   0  mu                       sync.Mutex
   8  seq                      uint64
  16  pending                  *internal/agent/io.InputEvent
  24  dropped                  uint64
  32  wake                     chan
```

**`internal/agent/rtchild.rtState`** size=16

```text
   0  slot                     *internal/agent/rtchild.rtSlot
   8  maxTools                 int
```

**`internal/agent/rtchild.rtWindowVerdict`** size=24

```text
   0  dropped                  int
   8  kept                     int
  16  unsatisfiable            bool
```

### 函数与方法

```text
agent/rtchild.(*M).AssignRealtime(m *internal/agent/rtchild.M, target *internal/agent/agent.Agent, name string)
agent/rtchild.(*M).CloseRTChild(m *internal/agent/rtchild.M, id string)
agent/rtchild.(*M).InterceptLoop(m *internal/agent/rtchild.M)
agent/rtchild.(*M).PersistRTChildren(m *internal/agent/rtchild.M)
agent/rtchild.(*M).RTChildOf(m *internal/agent/rtchild.M, id string)
agent/rtchild.(*M).RTChildStats(m *internal/agent/rtchild.M, id string)
agent/rtchild.(*M).RTChildren(m *internal/agent/rtchild.M)
agent/rtchild.(*M).RTTranscript(m *internal/agent/rtchild.M, id string)
agent/rtchild.(*M).SpawnRTChild(m *internal/agent/rtchild.M, opts internal/agent/rtchild.RTChildOptions)
agent/rtchild.(*M).StopRTChild(m *internal/agent/rtchild.M, id string)
agent/rtchild.(*M).buildRTContext(m *internal/agent/rtchild.M, rc *internal/agent/rtchild.rtChild, history []internal/agent/api.Message, input string)
agent/rtchild.(*M).dispatchRTInput(m *internal/agent/rtchild.M, evt *internal/agent/io.InputEvent)
agent/rtchild.(*M).listRTChannels(m *internal/agent/rtchild.M)
agent/rtchild.(*M).rtAdmin(m *internal/agent/rtchild.M, action string, arg map[string]interface)
agent/rtchild.(*M).rtAppendHistory(m *internal/agent/rtchild.M, rc *internal/agent/rtchild.rtChild, msgs []internal/agent/api.Message)
agent/rtchild.(*M).rtByInputChannel(m *internal/agent/rtchild.M, ch string)
agent/rtchild.(*M).rtEmit(m *internal/agent/rtchild.M, rc *internal/agent/rtchild.rtChild, text string)
agent/rtchild.(*M).rtEnterCritical(m *internal/agent/rtchild.M, rc *internal/agent/rtchild.rtChild)
agent/rtchild.(*M).rtEntryOf(m *internal/agent/rtchild.M, id string)
agent/rtchild.(*M).rtExitCritical(m *internal/agent/rtchild.M, rc *internal/agent/rtchild.rtChild)
agent/rtchild.(*M).rtLoop(m *internal/agent/rtchild.M, rc *internal/agent/rtchild.rtChild)
agent/rtchild.(*M).rtReportContextFull(m *internal/agent/rtchild.M, rc *internal/agent/rtchild.rtChild, msgCount int)
agent/rtchild.(*M).rtRunOnce(m *internal/agent/rtchild.M, rc *internal/agent/rtchild.rtChild, evt *internal/agent/io.InputEvent, seq uint64)
agent/rtchild.(*M).rtStopDeps(m *internal/agent/rtchild.M)
agent/rtchild.(*M).rtStream(m *internal/agent/rtchild.M, ctx context.Context, rc *internal/agent/rtchild.rtChild, round uint64, msgs []internal/agent/api.Message, tools []interface)
agent/rtchild.(*M).rtSuperseded(m *internal/agent/rtchild.M, rc *internal/agent/rtchild.rtChild, seq uint64)
agent/rtchild.(*M).rtTranscriptText(m *internal/agent/rtchild.M, id string, arg map[string]interface)
agent/rtchild.(*M).spawnRTChildForAdmin(m *internal/agent/rtchild.M, arg map[string]interface)
agent/rtchild.(*rtChild).Agent(rc *internal/agent/rtchild.rtChild)
agent/rtchild.(*rtChild).Base(rc *internal/agent/rtchild.rtChild)
agent/rtchild.(*rtChild).Channels(rc *internal/agent/rtchild.rtChild)
agent/rtchild.(*rtChild).Dispose(rc *internal/agent/rtchild.rtChild)
agent/rtchild.(*rtChild).Kind(rc *internal/agent/rtchild.rtChild)
agent/rtchild.(*rtChild).State(rc *internal/agent/rtchild.rtChild)
agent/rtchild.(*rtChild).evaluateWindow(rc *internal/agent/rtchild.rtChild)
agent/rtchild.(*rtChild).pushInput(rc *internal/agent/rtchild.rtChild, evt *internal/agent/io.InputEvent)
agent/rtchild.(*rtChild).snapshotHistory(rc *internal/agent/rtchild.rtChild)
agent/rtchild.(*rtChild).takeCurCancel(rc *internal/agent/rtchild.rtChild)
agent/rtchild.(*rtChild).toAdminArg(rc *internal/agent/rtchild.rtChild)
agent/rtchild.(*rtSlot).Clear(s *internal/agent/rtchild.rtSlot)
agent/rtchild.(*rtSlot).Dropped(s *internal/agent/rtchild.rtSlot)
agent/rtchild.(*rtSlot).Pending(s *internal/agent/rtchild.rtSlot)
agent/rtchild.(*rtSlot).Push(s *internal/agent/rtchild.rtSlot, evt *internal/agent/io.InputEvent)
agent/rtchild.(*rtSlot).Seq(s *internal/agent/rtchild.rtSlot)
agent/rtchild.(*rtSlot).Take(s *internal/agent/rtchild.rtSlot)
agent/rtchild.(*rtSlot).Wake(s *internal/agent/rtchild.rtSlot)
agent/rtchild.FormatRTTranscript(msgs []internal/agent/api.Message)
agent/rtchild.StartRuntime(a *internal/agent/agent.Agent)
agent/rtchild.StopRuntime(a *internal/agent/agent.Agent)
agent/rtchild.Wrap(a *internal/agent/agent.Agent)
agent/rtchild.boolOf(m map[string]interface, k string)
agent/rtchild.init.0()
agent/rtchild.installRTHooks(a *internal/agent/agent.Agent)
agent/rtchild.intOf(m map[string]interface, k string)
agent/rtchild.newRTSlot()
agent/rtchild.respContentOr(resp *internal/agent/api.CompletionResponse)
agent/rtchild.rtArgsSummary(args map[string]interface)
agent/rtchild.rtChildClosedText(id string, n int, chars int)
agent/rtchild.rtDescriptor()
agent/rtchild.rtFlushToolCalls(acc []*internal/agent/api.ToolCall)
agent/rtchild.rtHelpText()
agent/rtchild.rtMsgTokens(m internal/agent/api.Message)
agent/rtchild.rtTrimToWindow(msgs []internal/agent/api.Message, window int)
agent/rtchild.rtWindowPlan(msgs []internal/agent/api.Message, window int, groups [][]internal/agent/api.Message, drop int, kept int, unsatisfiable bool)
agent/rtchild.strOf(m map[string]interface, k string)
```


---

## 工作式子

### 结构体

**`internal/agent/worker.ChildTaskState`** size=104

```text
   0  Running                  bool
   8  Result                   string
  24  Delivered                bool
  32  Seq                      int64
  40  ParentID                 string
  56  StartedAt                time.Time
  80  FinishedAt               time.Time
```

**`internal/agent/worker.M`** size=16

```text
   0  A                        *internal/agent/agent.Agent
   8  st                       *internal/agent/worker.State
```

**`internal/agent/worker.State`** size=32

```text
   0  mu                       sync.Mutex
   8  nextID                   int64
  16  seq                      int64
  24  tasks                    map[string]*internal/agent/worker.ChildTaskState
```

**`internal/agent/worker.errNoTask`** size=16

```text
   0  str                      *uint8
   8  len                      int
```

**`internal/agent/worker.workerDenyRule`** size=72

```text
   0  class                    string
  16  tool                     string
  32  prefix                   string
  48  isPref                   bool
  56  hint                     string
```

**`internal/agent/worker.workerEntry`** size=48

```text
   0  Child                    *internal/agent/agent/child.Child
   8  a                        interface
  24  m                        *internal/agent/worker.M
  32  taskID                   string
```

### 函数与方法

```text
agent/worker.(*M).adminWorker(m *internal/agent/worker.M, action string, arg map[string]interface)
agent/worker.(*M).chatWithInstance(m *internal/agent/worker.M, ca *internal/agent/agent.Agent, req *internal/agent/api.CompletionRequest)
agent/worker.(*M).childResultOf(m *internal/agent/worker.M, taskID string)
agent/worker.(*M).newInstance(m *internal/agent/worker.M, id string, task string, parentChannel string, maxTurns int)
agent/worker.(*M).runChildTask(m *internal/agent/worker.M, ent *internal/agent/worker.workerEntry, task string, parentChannel string, maxTurns int)
agent/worker.(*M).salvageSummary(m *internal/agent/worker.M, ca *internal/agent/agent.Agent, msgs []internal/agent/api.Message, maxTurns int)
agent/worker.(*M).spawnFromAdmin(m *internal/agent/worker.M, arg map[string]interface)
agent/worker.(*M).state(m *internal/agent/worker.M)
agent/worker.(*State).Bind(s *internal/agent/worker.State, id string, parentID string)
agent/worker.(*State).Finish(s *internal/agent/worker.State, id string, result string)
agent/worker.(*State).MarkDelivered(s *internal/agent/worker.State, id string, first bool, result string, ok bool)
agent/worker.(*State).NextID(s *internal/agent/worker.State)
agent/worker.(*State).Snapshot(s *internal/agent/worker.State, id string)
agent/worker.(*State).evictLocked(s *internal/agent/worker.State)
agent/worker.(*errNoTask).Error(e *internal/agent/worker.errNoTask)
agent/worker.(*workerEntry).Agent(e *internal/agent/worker.workerEntry)
agent/worker.(*workerEntry).Base(e *internal/agent/worker.workerEntry)
agent/worker.(*workerEntry).Channels(e *internal/agent/worker.workerEntry)
agent/worker.(*workerEntry).Dispose(e *internal/agent/worker.workerEntry)
agent/worker.(*workerEntry).Kind(e *internal/agent/worker.workerEntry)
agent/worker.(*workerEntry).State(e *internal/agent/worker.workerEntry)
agent/worker.Of(a *internal/agent/agent.Agent)
agent/worker.compressWorkerContext(msgs []internal/agent/api.Message, window int)
agent/worker.errNoTask.Error(e internal/agent/worker.errNoTask)
agent/worker.hostRoot(host internal/agent/registry.Host)
agent/worker.init.0()
agent/worker.intOf(arg map[string]interface, key string)
agent/worker.newWorkerEntry(id string, a interface, m *internal/agent/worker.M, parentID string, ioM *internal/agent/io.IOManager, ctx context.Context, cancel context.CancelFunc)
agent/worker.strOf(arg map[string]interface, key string)
agent/worker.taskMaxTurnsHint(maxTurns int)
agent/worker.truncateStr(s string, n int)
agent/worker.workerContextWindow(a *internal/agent/agent.Agent)
agent/worker.workerDenyRuleFor(name string)
agent/worker.workerDescriptor()
agent/worker.workerHelp()
agent/worker.workerToolAllowed(name string)
```


---

## 驻留子

### 结构体

**`internal/agent/resident.InputchRecord`** size=64

```text
   0  InputCh                  string
  16  At                       time.Time
  40  Proactive                bool
  48  Text                     string
```

**`internal/agent/resident.M`** size=48

```text
   0  A                        *internal/agent/agent.Agent
   8  sched                    *internal/agent/resident/sched.Scheduler
  16  st                       *internal/agent/resident.state
  24  ctx                      internal/agent/resident.ContextMgr
  40  currentInterrupt         bool
```

**`internal/agent/resident.ResidentFrame`** size=784

```text
   0  Input                    string
  16  StageCtx                 *sdk:sdk.StageContext
  24  Msgs                     []internal/agent/api.Message
  48  Tools                    []interface
  72  ToolsUsed                []string
  96  ToolResults              []internal/agent/resident/ctx.ToolResultItem
 120  ToolCalls                []internal/kernelapi/model.ToolCallItem
 144  Turn                     int
 152  LastBatchReplyOnly       bool
 160  OverflowRecover          int
 168  EventID                  string
 184  PendingTools             []internal/agent/api.ToolCall
 208  ToolIdx                  int
 216  ReplyOnly                bool
 217  ContentOnce              bool
 224  CurTool                  internal/agent/api.ToolCall
 304  CurToolPlugin            string
 320  CurResult                string
 336  CurRaw                   interface
 352  ToolCtxs                 []sdk:sdk.StageContext
 376  OversizeTools            int
 384  OversizeToolNames        []string
 408  AssistantMsgIdx          int
 416  BatchAttachments         []internal/agent/api.Message
 440  BatchRecall              string
 456  Resp                     *internal/agent/api.CompletionResponse
 464  TurnReasoning            string
 480  Scene                    string
 496  TurnScene                internal/kernelapi/model.TurnScene
 568  SceneDone                bool
 576  Step                     internal/agent/resident.Step
 584  Response                 string
 600  Err                      error
 616  TurnUsage                internal/agent/api.TokenUsage
 672  Evt                      *internal/agent/io.InputEvent
 680  CleanInput               string
 696  IsInterrupt              bool
 704  StartedAt                time.Time
 728  Terminal                 internal/agent/resident.Terminal
 736  OutputChannel            string
 752  PrefixLen                int
 760  InputBlocks              []internal/agent/api.ContentBlock
```

**`internal/agent/resident.ResidentInfo`** size=224

```text
   0  ID                       string
  16  State                    string
  32  InputChs                 []string
  56  AllowedOutputs           []string
  80  Rounds                   int
  88  ContextFull              bool
  96  CreatedAt                time.Time
 120  TableSize                int
 128  OffloadOwned             bool
 136  Table                    []internal/agent/resident.InputchRecord
 160  SchedReady               int
 168  SchedPending             int
 176  SchedStack               int
 184  SchedQueues              []int
```

**`internal/agent/resident.ResidentOptions`** size=288

```text
   0  ID                       string
  16  TaskPrompt               string
  32  InputChs                 []string
  56  AllowedOutputs           []string
  80  Capacity                 int
  88  WorkDir                  string
 104  TempPath                 string
 120  PreferredProvider        string
 136  OffloadOwned             bool
 144  AllowedTools             []string
 168  AddTools                 []string
 192  DenyTools                []string
 216  AllowedPlugins           []string
 240  AddPlugins               []string
 264  DenyPlugins              []string
```

**`internal/agent/resident.ResidualPolicy`** size=16

```text
   0  str                      *uint8
   8  len                      int
```

**`internal/agent/resident.batchItemResult`** size=72

```text
   0  name                     string
  16  plugin                   string
  32  text                     string
  48  raw                      interface
  64  denied                   bool
```

**`internal/agent/resident.embedderFace`** size=8

```text
   0  a                        *internal/agent/agent.Agent
```

**`internal/agent/resident.inputParts`** size=88

```text
   0  text                     string
  16  blocks                   []internal/agent/api.ContentBlock
  40  mediaType                string
  56  captureTool              string
  72  selfKind                 string
```

**`internal/agent/resident.l1Group·1`** size=32

```text
   0  msgs                     []internal/agent/api.Message
  24  cost                     int
```

**`internal/agent/resident.residentChild`** size=192

```text
   0  Child                    *internal/agent/agent/child.Child
   8  agent                    *internal/agent/agent.Agent
  16  parentAgent              *internal/agent/agent.Agent
  24  ctx                      internal/agent/resident.ContextMgr
  40  tempPath                 string
  56  dir                      string
  72  inputChs                 []string
  96  allowed                  []string
 120  offloadOwned             bool
 124  mu                       sync.Mutex
 136  state                    string
 152  taskPrompt               string
 168  capacity                 int
 176  preferredProvider        string
```

**`internal/agent/resident.state`** size=80

```text
   0  onContextFull            func()
   8  ctxFullMu                sync.Mutex
  16  ctxFullSignaled          bool
  20  tableMu                  sync.Mutex
  32  table                    []internal/agent/resident.InputchRecord
  56  pending                  *internal/agent/resident.InputchRecord
  64  currentInputch           string
```

**`internal/agent/resident.toolCallAcc`** size=64

```text
   0  id                       string
  16  name                     string
  32  argsRaw                  strings.Builder
```

**`internal/agent/resident.toolOutcome`** size=56

```text
   0  Text                     string
  16  Raw                      interface
  32  Denied                   bool
  40  Tool                     interface
```

**`internal/agent/resident.vectorArgs`** size=24

```text
   0  Task                     *internal/agent/resident/sched.Task
   8  Panic                    interface
```

**`internal/agent/resident/ctx.CompactPlan`** size=56

```text
   0  Old                      []*internal/agent/resident/ctx.ContextEvent
  24  Keep                     int
  32  Total                    int
  40  PrefixText               string
```

**`internal/agent/resident/ctx.ContextEvent`** size=304

```text
   0  ID                       string
  16  Timestamp                time.Time
  40  Source                   string
  56  Input                    string
  72  Response                 string
  88  ReasoningContent         string
 104  ToolsUsed                []string
 128  ToolResults              []internal/agent/resident/ctx.ToolResultItem
 152  ToolCalls                []internal/kernelapi/model.ToolCallItem
 176  InactivePages            []int
 200  ToolResultStores         []internal/agent/resident/ctx.ToolResultStore
 224  NoMemory                 bool
 232  Blocks                   []internal/kernelapi/model.MemoryBlock
 256  Vector                   internal/vector.Vector
 264  DenseVec                 []float64
 288  DenseFP                  string
```

**`internal/agent/resident/ctx.RelevanceContext`** size=144

```text
   0  mu                       sync.Mutex
   8  events                   []*internal/agent/resident/ctx.ContextEvent
  32  embedder                 internal/agent/resident/ctx.Embedder
  48  denseSpace               internal/vector.MultimodalEmbedder
  64  savePath                 string
  80  pendingToolResults       map[string][]internal/agent/resident/ctx.ToolResultStore
  88  saveTimer                *time.Timer
  96  dirty                    bool
 104  toolDefLookup            func(string)
 112  secretStore              internal/kernelapi.SecretStore
 128  channelDefLookup         func(string)
 136  protectedCount           int
```

**`internal/agent/resident/ctx.ToolResultItem`** size=48

```text
   0  CallID                   string
  16  Name                     string
  32  Output                   string
```

**`internal/agent/resident/ctx.ToolResultStore`** size=56

```text
   0  Tool                     string
  16  File                     string
  32  TotalBytes               int
  40  TotalLines               int
  48  TruncatedBytes           int
```

**`internal/agent/resident/sched.Scheduler`** size=408

```text
   0  mu                       sync.Mutex
   8  queue                    []*internal/agent/resident/sched.Task
  32  running                  *internal/agent/resident/sched.Task
  40  seq                      uint64
  48  stats                    internal/agent/resident/sched.SchedulerStats
 176  maxQueue                 int
 184  interruptQueues          [][]*internal/agent/resident/sched.Task
 304  immediate                *internal/agent/resident/sched.Task
 312  interruptState           internal/agent/resident/sched.interruptState
 376  backpressured            bool
 384  wake                     chan
 392  cancelBudget             int
 400  stopArmed                bool
```

**`internal/agent/resident/sched.SchedulerSnapshot`** size=344

```text
   0  Running                  *internal/agent/resident/sched.Task
   8  Queue                    []*internal/agent/resident/sched.Task
  32  InterruptQueues          [][]*internal/agent/resident/sched.Task
 152  Immediate                *internal/agent/resident/sched.Task
 160  PendingInterrupts        []*internal/agent/resident/sched.Task
 184  SuspendStack             []*internal/agent/resident/sched.SuspendedTask
 208  Stats                    internal/agent/resident/sched.SchedulerStats
 336  MaxInterruptFrames       int
```

**`internal/agent/resident/sched.SchedulerStats`** size=128

```text
   0  Enqueued                 uint64
   8  Executed                 uint64
  16  Rejected                 uint64
  24  Backpressure             uint64
  32  Suspended                uint64
  40  Resumed                  uint64
  48  InterruptsByLevel        []uint64
  88  PreemptsByLevel          []uint64
```

**`internal/agent/resident/sched.SelfInputMsg`** size=48

```text
   0  Text                     string
  16  Channel                  string
  32  Kind                     string
```

**`internal/agent/resident/sched.SuspendedTask`** size=24

```text
   0  Task                     *internal/agent/resident/sched.Task
   8  Frame                    internal/agent/resident/sched.Suspended
```

**`internal/agent/resident/sched.Task`** size=144

```text
   0  ID                       uint64
   8  Class                    internal/agent/resident/sched.TaskClass
  16  Level                    internal/agent/resident/sched.Level
  24  Kind                     internal/agent/resident/sched.TaskKind
  32  EnqueuedAt               time.Time
  56  Event                    *internal/agent/io.InputEvent
  64  Self                     internal/agent/resident/sched.SelfInputMsg
 112  PreemptCount             int
 120  LastPreemptAt            time.Time
```

**`internal/agent/resident/sched.interruptState`** size=64

```text
   0  suspendStack             []*internal/agent/resident/sched.SuspendedTask
  24  preemptArmed             bool
  32  preemptLevel             internal/agent/resident/sched.Level
  40  critical                 sync/atomic.Bool
  48  maxInterruptFrames       int
  56  stackNotify              func()
```

### 函数与方法

```text
agent/resident.(*M).AutoRecordInputch(m *internal/agent/resident.M, f *internal/agent/resident.ResidentFrame)
agent/resident.(*M).BuildMessages(m *internal/agent/resident.M, sysPrompt string, input string, ctxTokens int)
agent/resident.(*M).BuildSystemPrompt(m *internal/agent/resident.M, memContext string, input string)
agent/resident.(*M).BuildTaskMemoryContext(m *internal/agent/resident.M, f *internal/agent/resident.ResidentFrame, query string, budget int)
agent/resident.(*M).BuildToolDefs(m *internal/agent/resident.M)
agent/resident.(*M).CompressResident(m *internal/agent/resident.M, id string)
agent/resident.(*M).ComputeTokenBudget(m *internal/agent/resident.M)
agent/resident.(*M).DestroyResident(m *internal/agent/resident.M, id string)
agent/resident.(*M).EmitResponse(m *internal/agent/resident.M, evt *internal/agent/io.InputEvent, response string, usage internal/agent/api.TokenUsage)
agent/resident.(*M).FinishInputTask(m *internal/agent/resident.M, f *internal/agent/resident.ResidentFrame, out internal/agent/resident.Outcome)
agent/resident.(*M).FinishResidentWithTarget(m *internal/agent/resident.M, id string, policy internal/agent/resident.ResidualPolicy, onDestroy func(*internal/agent/resident.residentChild), n int, msg string, err error)
agent/resident.(*M).InjectSourceContext(m *internal/agent/resident.M, ctx *sdk:sdk.StageContext, evt *internal/agent/io.InputEvent)
agent/resident.(*M).OpenContext(m *internal/agent/resident.M)
agent/resident.(*M).PersistResidents(m *internal/agent/resident.M)
agent/resident.(*M).ResidentTable(m *internal/agent/resident.M, id string)
agent/resident.(*M).ResolveInput(m *internal/agent/resident.M, evt *internal/agent/io.InputEvent)
agent/resident.(*M).ResolveToolPlugin(m *internal/agent/resident.M, name string)
agent/resident.(*M).RunInputTask(m *internal/agent/resident.M, evt *internal/agent/io.InputEvent)
agent/resident.(*M).RunTaskSteps(m *internal/agent/resident.M, f *internal/agent/resident.ResidentFrame)
agent/resident.(*M).SchedulerLoop(m *internal/agent/resident.M)
agent/resident.(*M).SchedulerStatus(m *internal/agent/resident.M)
agent/resident.(*M).SpawnResident(m *internal/agent/resident.M, opts internal/agent/resident.ResidentOptions)
agent/resident.(*M).applyResidualEvents(m *internal/agent/resident.M, id string, events []*internal/agent/io.InputEvent, policy internal/agent/resident.ResidualPolicy)
agent/resident.(*M).batchRunnable(m *internal/agent/resident.M, f *internal/agent/resident.ResidentFrame)
agent/resident.(*M).buildEventGroup(m *internal/agent/resident.M, e *internal/agent/resident/ctx.ContextEvent)
agent/resident.(*M).clearInputchTable(m *internal/agent/resident.M)
agent/resident.(*M).executeNewTask(m *internal/agent/resident.M, t *internal/agent/resident/sched.Task)
agent/resident.(*M).executeOrDelegateTool(m *internal/agent/resident.M, tc internal/agent/api.ToolCall, channel string, scenes []string)
agent/resident.(*M).handleChildContextFull(m *internal/agent/resident.M, rc *internal/agent/resident.residentChild)
agent/resident.(*M).inputchTableSnapshot(m *internal/agent/resident.M)
agent/resident.(*M).isInterruptTurn(m *internal/agent/resident.M)
agent/resident.(*M).mkResident(m *internal/agent/resident.M, onContextFull func())
agent/resident.(*M).newResidentFrame(m *internal/agent/resident.M, input string, stageCtx *sdk:sdk.StageContext)
agent/resident.(*M).prepareInputTask(m *internal/agent/resident.M, evt *internal/agent/io.InputEvent)
agent/resident.(*M).pumpInbox(m *internal/agent/resident.M)
agent/resident.(*M).raiseKernelInterruptAt(m *internal/agent/resident.M, source string, channel string, text string, level internal/agent/resident/sched.Level)
agent/resident.(*M).raiseVector(m *internal/agent/resident.M, id string, args internal/agent/resident.vectorArgs)
agent/resident.(*M).renderL1Messages(m *internal/agent/resident.M, maxTokens int)
agent/resident.(*M).reportTaskPanic(m *internal/agent/resident.M, t *internal/agent/resident/sched.Task, r interface)
agent/resident.(*M).residentAdmin(m *internal/agent/resident.M, action string, arg map[string]interface)
agent/resident.(*M).residentEntryOf(m *internal/agent/resident.M, id string)
agent/resident.(*M).residentInboundChannel(m *internal/agent/resident.M, childID string)
agent/resident.(*M).residentParentSource(m *internal/agent/resident.M)
agent/resident.(*M).residentTaskOutputChannel(m *internal/agent/resident.M, opts internal/agent/resident.ResidentOptions)
agent/resident.(*M).runOneTool(m *internal/agent/resident.M, f *internal/agent/resident.ResidentFrame, idx int)
agent/resident.(*M).setInterruptInput(m *internal/agent/resident.M, v bool)
agent/resident.(*M).spawnResidentForAdmin(m *internal/agent/resident.M, arg map[string]interface)
agent/resident.(*M).stageCtxFromInput(m *internal/agent/resident.M, text string, source string, channel string)
agent/resident.(*M).step(m *internal/agent/resident.M, f *internal/agent/resident.ResidentFrame)
agent/resident.(*M).stepLLM(m *internal/agent/resident.M, f *internal/agent/resident.ResidentFrame)
agent/resident.(*M).stepPrepare(m *internal/agent/resident.M, f *internal/agent/resident.ResidentFrame)
agent/resident.(*M).stepToolAfter(m *internal/agent/resident.M, f *internal/agent/resident.ResidentFrame)
agent/resident.(*M).stepToolBatch(m *internal/agent/resident.M, f *internal/agent/resident.ResidentFrame)
agent/resident.(*M).stepToolBegin(m *internal/agent/resident.M, f *internal/agent/resident.ResidentFrame)
agent/resident.(*M).stepToolExec(m *internal/agent/resident.M, f *internal/agent/resident.ResidentFrame)
agent/resident.(*M).stepTurnEnd(m *internal/agent/resident.M, f *internal/agent/resident.ResidentFrame)
agent/resident.(*M).summarizeForCompaction(m *internal/agent/resident.M, text string)
agent/resident.(*M).teardownResidentWith(m *internal/agent/resident.M, rc *internal/agent/resident.residentChild, persistTemp bool)
agent/resident.(*M).toolResultStoreFor(m *internal/agent/resident.M, e *internal/agent/resident/ctx.ContextEvent, tool string)
agent/resident.(*embedderFace).DenseSimilarity(e *internal/agent/resident.embedderFace, a []float64, b []float64)
agent/resident.(*embedderFace).EmbedTexts(e *internal/agent/resident.embedderFace, texts []string)
agent/resident.(*embedderFace).Loaded(e *internal/agent/resident.embedderFace)
agent/resident.(*residentChild).Agent(rc *internal/agent/resident.residentChild)
agent/resident.(*residentChild).Base(rc *internal/agent/resident.residentChild)
agent/resident.(*residentChild).Channels(rc *internal/agent/resident.residentChild)
agent/resident.(*residentChild).Dispose(rc *internal/agent/resident.residentChild)
agent/resident.(*residentChild).Kind(rc *internal/agent/resident.residentChild)
agent/resident.(*residentChild).State(rc *internal/agent/resident.residentChild)
agent/resident.(*residentChild).info(rc *internal/agent/resident.residentChild)
agent/resident.(*residentChild).loadContext(rc *internal/agent/resident.residentChild, dir string)
agent/resident.(*residentChild).toAdminArg(rc *internal/agent/resident.residentChild)
agent/resident.MarshalResidentInfo(info internal/agent/resident.ResidentInfo)
agent/resident.Of(host interface)
agent/resident.RunTaskSteps(a *internal/agent/agent.Agent, f *internal/agent/resident.ResidentFrame)
agent/resident.StartRuntime(a *internal/agent/agent.Agent)
agent/resident.StopRuntime(a *internal/agent/agent.Agent)
agent/resident.Wrap(a *internal/agent/agent.Agent)
agent/resident.accumulateStream(ctx context.Context, ch <-chan, a *internal/agent/agent.Agent, maxTokens int)
agent/resident.appendOrReplaceRecall(msgs []internal/agent/api.Message, recallText string)
agent/resident.appendToolCallRecord(f *internal/agent/resident.ResidentFrame, tc internal/agent/api.ToolCall)
agent/resident.buildToolContexts(f *internal/agent/resident.ResidentFrame)
agent/resident.chatStreamWithFallback(ctx context.Context, a *internal/agent/agent.Agent, req *internal/agent/api.CompletionRequest)
agent/resident.chatUtteranceFromResults(trs []internal/agent/resident/ctx.ToolResultItem)
agent/resident.continuationFor(replyOnly bool)
agent/resident.convertBackToolCalls(tcs []sdk:sdk.ToolCall)
agent/resident.convertToolCalls(tcs []internal/agent/api.ToolCall)
agent/resident.copyExtraMap(src map[string]interface)
agent/resident.dropContinuationPlaceholders(msgs []internal/agent/api.Message)
agent/resident.embedderFaceOf(a *internal/agent/agent.Agent)
agent/resident.ensureBatchAssistant(f *internal/agent/resident.ResidentFrame)
agent/resident.firstNonEmpty(a string, b string)
agent/resident.flushBatchAttachments(f *internal/agent/resident.ResidentFrame)
agent/resident.inboundChannelName(childID string)
agent/resident.init()
agent/resident.init.0()
agent/resident.inputTextOf(evt *internal/agent/io.InputEvent)
agent/resident.installResidentHooks(a *internal/agent/agent.Agent)
agent/resident.intOf(m map[string]interface, k string)
agent/resident.isContinuationPlaceholder(m internal/agent/api.Message)
agent/resident.isCriticalChannel(channel string)
agent/resident.isOutputDeliveryTool(name string)
agent/resident.malformedArgsError(name string, raw string)
agent/resident.oneLine(s string)
agent/resident.outputChannelOf(evt *internal/agent/io.InputEvent)
agent/resident.outputSendChannel(name string)
agent/resident.parseToolArgsJSON(s string)
agent/resident.ratioOf(x *internal/agent/agent.Agent)
agent/resident.repairToolArgsJSON(s string)
agent/resident.residentContextFullText(id string)
agent/resident.residentDescriptor()
agent/resident.residentHelpText()
agent/resident.residentOf(m *internal/agent/resident.M, id string)
agent/resident.selfEventOf(msg internal/agent/resident/sched.SelfInputMsg)
agent/resident.splitComma(s string)
agent/resident.stageHint(ctx *sdk:sdk.StageContext, key string)
agent/resident.strOf(m map[string]interface, k string)
agent/resident.timelineUserText(e *internal/agent/resident/ctx.ContextEvent)
agent/resident.toolCtxFor(f *internal/agent/resident.ResidentFrame, i int)
agent/resident.truncatedArgsError(name string, rawLen int, maxTokens int)
agent/resident.wrapOf(rc *internal/agent/resident.residentChild)
agent/resident/ctx.(*RelevanceContext).Append(c *internal/agent/resident/ctx.RelevanceContext, evt internal/agent/resident/ctx.ContextEvent)
agent/resident/ctx.(*RelevanceContext).ApplyCompaction(c *internal/agent/resident/ctx.RelevanceContext, plan internal/agent/resident/ctx.CompactPlan, summary string)
agent/resident/ctx.(*RelevanceContext).ClaimPendingToolResultsLocked(c *internal/agent/resident/ctx.RelevanceContext, evt *internal/agent/resident/ctx.ContextEvent)
agent/resident/ctx.(*RelevanceContext).ComputeVector(c *internal/agent/resident/ctx.RelevanceContext, evt *internal/agent/resident/ctx.ContextEvent)
agent/resident/ctx.(*RelevanceContext).DenseSimilarity(c *internal/agent/resident/ctx.RelevanceContext, a []float64, b []float64)
agent/resident/ctx.(*RelevanceContext).EventsCopy(c *internal/agent/resident/ctx.RelevanceContext)
agent/resident/ctx.(*RelevanceContext).Flush(c *internal/agent/resident/ctx.RelevanceContext)
agent/resident/ctx.(*RelevanceContext).Flush-fm()
agent/resident/ctx.(*RelevanceContext).Len(c *internal/agent/resident/ctx.RelevanceContext)
agent/resident/ctx.(*RelevanceContext).PlanCompaction(c *internal/agent/resident/ctx.RelevanceContext, keepRecent int)
agent/resident/ctx.(*RelevanceContext).SnapshotEvents(c *internal/agent/resident/ctx.RelevanceContext)
agent/resident/ctx.(*RelevanceContext).TrimKeepRecent(c *internal/agent/resident/ctx.RelevanceContext, n int)
agent/resident/ctx.(*RelevanceContext).Vectorize(c *internal/agent/resident/ctx.RelevanceContext, text string)
agent/resident/ctx.(*RelevanceContext).VectorizeBatch(c *internal/agent/resident/ctx.RelevanceContext, texts []string)
agent/resident/ctx.(*RelevanceContext).load(c *internal/agent/resident/ctx.RelevanceContext)
agent/resident/ctx.(*RelevanceContext).save(c *internal/agent/resident/ctx.RelevanceContext)
agent/resident/ctx.(*RelevanceContext).scrubEventSecrets(c *internal/agent/resident/ctx.RelevanceContext, evt *internal/agent/resident/ctx.ContextEvent)
agent/resident/ctx.ContainsInt(s []int, v int)
agent/resident/ctx.NewRelevanceContext(savePath string, embedder internal/agent/resident/ctx.Embedder)
agent/resident/ctx.TextForVector(evt *internal/agent/resident/ctx.ContextEvent, toolDefLookup func(string), channelDefLookup func(string))
agent/resident/ctx.cleanVectorText(text string)
agent/resident/ctx.logEvtHits(where string, evts []internal/kernelapi/model.Evt)
agent/resident/ctx.newCompactionEvent(plan internal/agent/resident/ctx.CompactPlan, summary string)
agent/resident/ctx.renderEventsForSummary(evts []*internal/agent/resident/ctx.ContextEvent)
agent/resident/ctx.truncateStr(s string, max int)
agent/resident/sched.(*Level).String(l *internal/agent/resident/sched.Level)
agent/resident/sched.(*Scheduler).AllocateIDLocked(s *internal/agent/resident/sched.Scheduler, t *internal/agent/resident/sched.Task)
agent/resident/sched.(*Scheduler).ClearBackpressure(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).ConsumeCancel(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).Done(s *internal/agent/resident/sched.Scheduler, t *internal/agent/resident/sched.Task)
agent/resident/sched.(*Scheduler).Enqueue(s *internal/agent/resident/sched.Scheduler, t *internal/agent/resident/sched.Task)
agent/resident/sched.(*Scheduler).EnqueueInterruptLocked(s *internal/agent/resident/sched.Scheduler, t *internal/agent/resident/sched.Task)
agent/resident/sched.(*Scheduler).HasRoom(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).HighestInterruptLocked(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).InstallImmediateLocked(s *internal/agent/resident/sched.Scheduler, t *internal/agent/resident/sched.Task)
agent/resident/sched.(*Scheduler).InterruptCountLocked(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).MaxQueue(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).NextInterruptSelection(s *internal/agent/resident/sched.Scheduler, task *internal/agent/resident/sched.Task, frame internal/agent/resident/sched.Suspended, sel internal/agent/resident/sched.NextSelection, ok bool)
agent/resident/sched.(*Scheduler).NextRef(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).NoteBackpressure(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).NotifyStackLocked(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).PopInterruptLocked(s *internal/agent/resident/sched.Scheduler, lv internal/agent/resident/sched.Level)
agent/resident/sched.(*Scheduler).PopSuspendLocked(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).RearmPending(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).RegisterInterrupt(s *internal/agent/resident/sched.Scheduler, t *internal/agent/resident/sched.Task)
agent/resident/sched.(*Scheduler).RestoreTopLocked(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).SetCritical(s *internal/agent/resident/sched.Scheduler, v bool)
agent/resident/sched.(*Scheduler).SetImmediateLocked(s *internal/agent/resident/sched.Scheduler, t *internal/agent/resident/sched.Task)
agent/resident/sched.(*Scheduler).SignalWake(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).Snapshot(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).StackTopLocked(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).TakeAllPendingEvents(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).TakeStop(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*Scheduler).WaitSchedulerStopped(s *internal/agent/resident/sched.Scheduler, timeout time.Duration, name string)
agent/resident/sched.(*Scheduler).Wake(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.(*SchedulerStats).bumpInterruptLevel(st *internal/agent/resident/sched.SchedulerStats, dst *[]uint64, lv internal/agent/resident/sched.Level)
agent/resident/sched.(*TaskClass).String(c *internal/agent/resident/sched.TaskClass)
agent/resident/sched.(*TaskKind).String(k *internal/agent/resident/sched.TaskKind)
agent/resident/sched.DescribeTask(t *internal/agent/resident/sched.Task)
agent/resident/sched.Level.String(l internal/agent/resident/sched.Level)
agent/resident/sched.New(maxQueue int)
agent/resident/sched.NewInputTask(evt *internal/agent/io.InputEvent)
agent/resident/sched.NewKernelInterruptTaskAt(evt *internal/agent/io.InputEvent, level internal/agent/resident/sched.Level)
agent/resident/sched.NewSelfTask(msg internal/agent/resident/sched.SelfInputMsg)
agent/resident/sched.SourceOf(t *internal/agent/resident/sched.Task, f internal/agent/resident/sched.Suspended, eventOf internal/agent/resident/sched.EventOf)
agent/resident/sched.StatusOf(s *internal/agent/resident/sched.Scheduler)
agent/resident/sched.TaskClass.String(c internal/agent/resident/sched.TaskClass)
agent/resident/sched.TaskKind.String(k internal/agent/resident/sched.TaskKind)
agent/resident/sched.canPreempt(incoming *internal/agent/resident/sched.Task, running *internal/agent/resident/sched.Task)
agent/resident/sched.effectiveLevel(t *internal/agent/resident/sched.Task)
```


---

## 主 agent

### 结构体

**`internal/agent/mainagent.ConsolidationTask`** size=48

```text
   0  Type                     string
  16  Reason                   string
  32  Data                     interface
```

**`internal/agent/mainagent.ContextSection`** size=88

```text
   0  Events                   int
   8  Accumulated              int
  16  WindowTokens             int
  24  Ratio                    float64
  32  Overflow                 internal/agent/mainagent.OverflowStat
```

**`internal/agent/mainagent.CrossModalFusionConfig`** size=32

```text
   0  WeightText               float64
   8  WeightVisual             float64
  16  DoubleHitBonus           float64
  24  MinMaxEps                float64
```

**`internal/agent/mainagent.CrossModalHit`** size=48

```text
   0  Doc                      *internal/kernelapi/model.ColdDoc
   8  Media                    *internal/kernelapi/model.MemoryBlock
  16  MediaScore               float64
  24  DocScore                 float64
  32  Fused                    float64
  40  DoubleHit                bool
```

**`internal/agent/mainagent.Module`** size=88

```text
   0  a                        *internal/agent/agent.Agent
   8  sched                    *internal/agent/mainagent/sched.Scheduler
  16  st                       *internal/agent/mainagent.state
  24  ctx                      *internal/agent/mainagent/ctx.RelevanceContext
  32  sv                       *internal/agent/mainagent/services.Services
  40  graph                    *internal/agent/mainagent/memory.GraphDB
  48  extractor                internal/artifacts.Extractor
  64  interruptInput           bool
  72  norm                     internal/artifacts.Norm
```

**`internal/agent/mainagent.OffloadOptions`** size=32

```text
   0  BusyAfter                time.Duration
   8  MinPending               int
  16  MaxResidents             int
  24  Enabled                  bool
```

**`internal/agent/mainagent.OverflowLedger`** size=64

```text
   0  mu                       sync.Mutex
   8  st                       internal/agent/mainagent.OverflowStat
```

**`internal/agent/mainagent.OverflowStat`** size=56

```text
   0  Checked                  int
   8  Triggered                int
  16  Aborted                  int
  24  Upstream                 int
  32  LastPruned               int
  40  LastRatio                float64
  48  LastEvents               int
```

**`internal/agent/mainagent.TaskFrame`** size=784

```text
   0  Input                    string
  16  StageCtx                 *sdk:sdk.StageContext
  24  Msgs                     []internal/agent/api.Message
  48  Tools                    []interface
  72  ToolsUsed                []string
  96  ToolResults              []internal/agent/mainagent/ctx.ToolResultItem
 120  ToolCalls                []internal/kernelapi/model.ToolCallItem
 144  Turn                     int
 152  LastBatchReplyOnly       bool
 160  OverflowRecover          int
 168  EventID                  string
 184  PendingTools             []internal/agent/api.ToolCall
 208  ToolIdx                  int
 216  ReplyOnly                bool
 217  ContentOnce              bool
 224  CurTool                  internal/agent/api.ToolCall
 304  CurToolPlugin            string
 320  CurResult                string
 336  CurRaw                   interface
 352  ToolCtxs                 []sdk:sdk.StageContext
 376  OversizeTools            int
 384  OversizeToolNames        []string
 408  AssistantMsgIdx          int
 416  BatchAttachments         []internal/agent/api.Message
 440  BatchRecall              string
 456  Resp                     *internal/agent/api.CompletionResponse
 464  TurnReasoning            string
 480  Scene                    string
 496  TurnScene                internal/kernelapi/model.TurnScene
 568  SceneDone                bool
 576  Step                     internal/agent/mainagent.Step
 584  Response                 string
 600  Err                      error
 616  TurnUsage                internal/agent/api.TokenUsage
 672  Evt                      *internal/agent/io.InputEvent
 680  CleanInput               string
 696  IsInterrupt              bool
 704  StartedAt                time.Time
 728  Terminal                 internal/agent/mainagent.Terminal
 736  OutputChannel            string
 752  PrefixLen                int
 760  InputBlocks              []internal/agent/api.ContentBlock
```

**`internal/agent/mainagent.archiveStats`** size=72

```text
   0  Scanned                  int
   8  Archived                 int
  16  Blocks                   int
  24  Triples                  int
  32  NoTriples                int
  40  Empty                    int
  48  Retried                  int
  56  Quarantin                int
  64  Stuck                    int
```

**`internal/agent/mainagent.batchItemResult`** size=72

```text
   0  name                     string
  16  plugin                   string
  32  text                     string
  48  raw                      interface
  64  denied                   bool
```

**`internal/agent/mainagent.builtinDefRegistry`** size=40

```text
   0  mu                       sync.RWMutex
  24  byName                   map[string]internal/sdk.BuiltinToolDef
  32  built                    bool
```

**`internal/agent/mainagent.builtinErr`** size=16

```text
   0  msg                      string
```

**`internal/agent/mainagent.builtinProvider`** size=8

```text
   0  m                        *internal/agent/mainagent.Module
```

**`internal/agent/mainagent.contextStats`** size=8

```text
   0  m                        *internal/agent/mainagent.Module
```

**`internal/agent/mainagent.denseAdapter`** size=8

```text
   0  a                        *internal/agent/agent.Agent
```

**`internal/agent/mainagent.denseErr`** size=16

```text
   0  str                      *uint8
   8  len                      int
```

**`internal/agent/mainagent.embedderFace`** size=8

```text
   0  a                        *internal/agent/agent.Agent
```

**`internal/agent/mainagent.inputPayload`** size=88

```text
   0  text                     string
  16  blocks                   []internal/agent/api.ContentBlock
  40  mediaType                string
  56  captureTool              string
  72  selfKind                 string
```

**`internal/agent/mainagent.kernelSection`** size=40

```text
   0  order                    int
   8  section                  string
  24  content                  string
```

**`internal/agent/mainagent.l1Group·1`** size=32

```text
   0  msgs                     []internal/agent/api.Message
  24  cost                     int
```

**`internal/agent/mainagent.logReporter`** size=8

```text
   0  id                       *internal/agent/agent/child.LogIdentity
```

**`internal/agent/mainagent.memoryPassOut`** size=24

```text
   0  Archived                 int
   8  RecallText               string
```

**`internal/agent/mainagent.modalFallbackResult`** size=48

```text
   0  Text                     string
  16  Converted                int
  24  Skipped                  int
  32  Notice                   string
```

**`internal/agent/mainagent.renderableSection`** size=40

```text
   0  order                    int
   8  name                     string
  24  content                  string
```

**`internal/agent/mainagent.state`** size=368

```text
   0  indexer                  internal/kernelapi.MemoryIndexer
  16  tracker                  internal/kernelapi.Tracker
  32  coldcontextStore         internal/kernelapi.DocStore
  48  social                   internal/kernelapi.SocialStore
  64  textMem                  internal/kernelapi.TextMemory
  80  injected                 bool
  88  sem                      *internal/agent/agent.Agent
  96  embeddingProvider        string
 112  embeddingError           string
 128  fusionCfg                internal/agent/mainagent.CrossModalFusionConfig
 160  pluginReg                internal/kernelapi.PluginHost
 176  pluginDir                string
 192  stageHost                *internal/agent/kit.StageHostType
 200  pluginHealth             *internal/agent/kit.PluginHealthTracker
 208  personality              *internal/agent.Personality
 216  personaStore             internal/agent/mainagent.PersonaStore
 232  pendingMedia             map[string]interface
 240  pendingMediaBlocks       []internal/kernelapi/model.MemoryBlock
 264  pendingToolBlocks        []interface
 288  noMergeMarkers           map[string]int
 296  noMergeMu                sync.Mutex
 304  toolResultWarnTokens     int
 312  toolResultReporter       internal/agent/mainagent.toolResultReporter
 328  startTime                time.Time
 352  knowledge                interface
```

**`internal/agent/mainagent.toolCallAcc`** size=64

```text
   0  id                       string
  16  name                     string
  32  argsRaw                  strings.Builder
```

**`internal/agent/mainagent.toolDefOptions`** size=32

```text
   0  parallel                 bool
   8  timeout                  string
  24  noMemory                 bool
```

**`internal/agent/mainagent.toolOutcome`** size=224

```text
   0  Text                     string
  16  Raw                      interface
  32  Denied                   bool
  40  Tool                     sdk:sdk.ToolDef
```

**`internal/agent/mainagent/coldcontext.Store`** size=144

```text
   0  dir                      string
  16  mu                       sync.RWMutex
  40  docs                     map[string]*internal/kernelapi/model.ColdDoc
  48  dirty                    bool
  56  tfidfEmb                 *internal/tfidf.Embedder
  64  tfidfIdx                 *internal/tfidf.SearchableIndex
  72  trainTexts               []string
  96  tfidfOnce                sync.Once
 112  denseSpace               internal/vector.MultimodalEmbedder
 128  secretStore              internal/kernelapi.SecretStore
```

**`internal/agent/mainagent/coldcontext.scored·1`** size=24

```text
   0  did                      string
  16  score                    float64
```

**`internal/agent/mainagent/ctx.ColdRecallPlan`** size=64

```text
   0  Docs                     []*internal/kernelapi/model.ColdDoc
  24  Evict                    map[string][]int
  32  OriginalNeed             int
  40  Need                     int
  48  Budget                   int
  56  Over                     bool
```

**`internal/agent/mainagent/ctx.ContextEvent`** size=304

```text
   0  ID                       string
  16  Timestamp                time.Time
  40  Source                   string
  56  Input                    string
  72  Response                 string
  88  ReasoningContent         string
 104  ToolsUsed                []string
 128  ToolResults              []internal/agent/mainagent/ctx.ToolResultItem
 152  ToolCalls                []internal/kernelapi/model.ToolCallItem
 176  InactivePages            []int
 200  ToolResultStores         []internal/agent/mainagent/ctx.ToolResultStore
 224  NoMemory                 bool
 232  Blocks                   []internal/kernelapi/model.MemoryBlock
 256  Vector                   internal/vector.Vector
 264  DenseVec                 []float64
 288  DenseFP                  string
```

**`internal/agent/mainagent/ctx.RelevanceContext`** size=144

```text
   0  mu                       sync.Mutex
   8  events                   []*internal/agent/mainagent/ctx.ContextEvent
  32  embedder                 internal/agent/mainagent/ctx.Embedder
  48  denseSpace               internal/vector.MultimodalEmbedder
  64  savePath                 string
  80  pendingToolResults       map[string][]internal/agent/mainagent/ctx.ToolResultStore
  88  saveTimer                *time.Timer
  96  dirty                    bool
 104  toolDefLookup            func(string)
 112  secretStore              internal/kernelapi.SecretStore
 128  channelDefLookup         func(string)
 136  protectedCount           int
```

**`internal/agent/mainagent/ctx.ToolResultItem`** size=48

```text
   0  CallID                   string
  16  Name                     string
  32  Output                   string
```

**`internal/agent/mainagent/ctx.ToolResultStore`** size=56

```text
   0  Tool                     string
  16  File                     string
  32  TotalBytes               int
  40  TotalLines               int
  48  TruncatedBytes           int
```

**`internal/agent/mainagent/ctx.cand·1`** size=16

```text
   0  page                     int
   8  score                    float64
```

**`internal/agent/mainagent/ctx.pageCand·2`** size=40

```text
   0  docIdx                   int
   8  eventIdx                 int
  16  page                     int
  24  tokens                   int
  32  score                    float64
```

**`internal/agent/mainagent/ctx.scoredEvent`** size=24

```text
   0  event                    *internal/agent/mainagent/ctx.ContextEvent
   8  score                    float64
  16  idx                      int
```

**`internal/agent/mainagent/memory.AccessEvent`** size=128

```text
   0  Op                       string
  16  Blocks                   []string
  40  Created                  []string
  64  Removed                  []string
  88  Merged                   []internal/agent/mainagent/memory.MergePair
 112  Tool                     string
```

**`internal/agent/mainagent/memory.Centroid`** size=40

```text
   0  Sum                      []float64
  24  Count                    int
  32  Dim                      int
```

**`internal/agent/mainagent/memory.CentroidStats`** size=24

```text
   0  MeanLength               float64
   8  AvgPairCosine            float64
  16  Anomalous                bool
```

**`internal/agent/mainagent/memory.FusionWeights`** size=16

```text
   0  Vector                   float64
   8  Symbol                   float64
```

**`internal/agent/mainagent/memory.GraphDB`** size=80

```text
   0  db                       *database/sql.DB
   8  mu                       sync.RWMutex
  32  dbPath                   string
  48  hookMu                   sync.RWMutex
  72  onAccess                 internal/agent/mainagent/memory.AccessHook
```

**`internal/agent/mainagent/memory.Indexer`** size=136

```text
   0  db                       *internal/agent/mainagent/memory.GraphDB
   8  vec                      *internal/vector.Store
  16  veczer                   *internal/vector.TFIDFVectorizer
  24  mu                       sync.RWMutex
  48  trained                  bool
  56  recalled                 map[string]bool
  64  recalledOrder            []string
  88  lastSyncCount            int
  96  lastSyncAt               time.Time
 120  dense                    internal/vector.MultimodalEmbedder
```

**`internal/agent/mainagent/memory.MemoryOps`** size=0

```text
```

**`internal/agent/mainagent/memory.MergePair`** size=32

```text
   0  From                     string
  16  To                       string
```

**`internal/agent/mainagent/memory.SceneRecall`** size=120

```text
   0  Scenes                   []string
  24  Relations                []internal/kernelapi/model.Relation
  48  Entities                 []internal/kernelapi/model.Entity
  72  Blocks                   []internal/kernelapi/model.MemoryBlock
  96  Documents                []string
```

**`internal/agent/mainagent/memory.StaticEmbedder`** size=8

```text
   0  s                        *internal/kernelapi/semantic.StaticEmbedder
```

**`internal/agent/mainagent/memory.blockFact`** size=96

```text
   0  Subject                  string
  16  Dimension                string
  32  Value                    string
  48  Text                     string
  64  When                     time.Time
  88  Score                    float64
```

**`internal/agent/mainagent/memory.centroidMeta`** size=80

```text
   0  Fingerprint              string
  16  Dim                      int
  24  BlockCount               int
  32  VectoredCount            int
  40  MeanLength               float64
  48  Anomalous                bool
  56  BuiltAt                  time.Time
```

**`internal/agent/mainagent/memory.emergentScene`** size=40

```text
   0  ID                       int64
   8  Key                      string
  24  Strength                 int
  32  Weights                  map[string]float64
```

**`internal/agent/mainagent/memory.legacyEntity·6`** size=24

```text
   0  id                       int64
   8  name                     string
```

**`internal/agent/mainagent/memory.parsed·1`** size=504

```text
   0  hit                      internal/kernelapi/model.BlockHit
 384  fact                     internal/agent/mainagent/memory.blockFact
 480  ok                       bool
 488  sameOf                   string
```

**`internal/agent/mainagent/memory.row·2`** size=40

```text
   0  vec                      []float64
  24  fp                       string
```

**`internal/agent/mainagent/memory.row·9`** size=24

```text
   0  id                       int64
   8  key                      string
```

**`internal/agent/mainagent/memory.scored·5`** size=312

```text
   0  rel                      internal/kernelapi/model.Relation
 304  sim                      float64
```

**`internal/agent/mainagent/memory/distill.BlockPayload`** size=40

```text
   0  Sentence                 string
  16  Fields                   []internal/agent/mainagent/memory/distill.FieldBlock
```

**`internal/agent/mainagent/memory/distill.Extractor`** size=32

```text
   0  gen                      pkg/generation.Provider
  16  subjectFrom              func(string)
  24  subjectsFrom             func(string)
```

**`internal/agent/mainagent/memory/distill.Field`** size=32

```text
   0  Name                     string
  16  Value                    string
```

**`internal/agent/mainagent/memory/distill.FieldBlock`** size=48

```text
   0  Subject                  string
  16  Dimension                string
  32  Value                    string
```

**`internal/agent/mainagent/memory/distill.Subject`** size=40

```text
   0  Name                     string
  16  Anchor                   int
  24  Start                    int
  32  End                      int
```

**`internal/agent/mainagent/memory/pipeline.Distiller`** size=200

```text
   0  pauseMu                  sync.Mutex
   8  paused                   bool
  16  pauseCh                  chan
  24  inflight                 sync.WaitGroup
  40  mu                       sync.Mutex
  48  db                       *internal/agent/mainagent/memory.GraphDB
  56  rawPath                  string
  72  records                  []internal/agent/mainagent/memory/pipeline.RawRecord
  96  nextID                   int64
 104  cfg                      internal/agent/mainagent/memory/pipeline.DistillerConfig
 128  ctx                      context.Context
 144  cancel                   context.CancelFunc
 152  onMemory                 func(string,
 160  embedder                 internal/nlp.Vectorizer
 176  embed                    internal/agent/mainagent/memory/pipeline.EmbedFunc
 184  splitter                 internal/agent/mainagent/memory/pipeline.RecordSplitter
```

**`internal/agent/mainagent/memory/pipeline.DistillerConfig`** size=24

```text
   0  Interval                 time.Duration
   8  RetentionDays            int
  16  BatchSize                int
```

**`internal/agent/mainagent/memory/pipeline.RawRecord`** size=88

```text
   0  ID                       int64
   8  SessionID                string
  24  Role                     string
  40  Content                  string
  56  CreatedAt                time.Time
  80  Distilled                bool
  81  persisted                bool
```

**`internal/agent/mainagent/memory/pipeline.fileInfo·1`** size=40

```text
   0  name                     string
  16  mod                      time.Time
```

**`internal/agent/mainagent/memory/social.SocialStore`** size=32

```text
   0  db                       *internal/agent/mainagent/memory.GraphDB
   8  mu                       sync.RWMutex
```

**`internal/agent/mainagent/sched.OffloadCandidate`** size=8

```text
   0  Event                    *internal/agent/io.InputEvent
```

**`internal/agent/mainagent/sched.Scheduler`** size=408

```text
   0  mu                       sync.Mutex
   8  queue                    []*internal/agent/mainagent/sched.Task
  32  running                  *internal/agent/mainagent/sched.Task
  40  seq                      uint64
  48  stats                    internal/agent/mainagent/sched.SchedulerStats
 176  maxQueue                 int
 184  interruptQueues          [][]*internal/agent/mainagent/sched.Task
 304  immediate                *internal/agent/mainagent/sched.Task
 312  interruptState           internal/agent/mainagent/sched.interruptState
 376  backpressured            bool
 384  wake                     chan
 392  cancelBudget             int
 400  stopArmed                bool
```

**`internal/agent/mainagent/sched.SchedulerSnapshot`** size=344

```text
   0  Running                  *internal/agent/mainagent/sched.Task
   8  Queue                    []*internal/agent/mainagent/sched.Task
  32  InterruptQueues          [][]*internal/agent/mainagent/sched.Task
 152  Immediate                *internal/agent/mainagent/sched.Task
 160  PendingInterrupts        []*internal/agent/mainagent/sched.Task
 184  SuspendStack             []*internal/agent/mainagent/sched.SuspendedTask
 208  Stats                    internal/agent/mainagent/sched.SchedulerStats
 336  MaxInterruptFrames       int
```

**`internal/agent/mainagent/sched.SchedulerStats`** size=128

```text
   0  Enqueued                 uint64
   8  Executed                 uint64
  16  Rejected                 uint64
  24  Backpressure             uint64
  32  Suspended                uint64
  40  Resumed                  uint64
  48  InterruptsByLevel        []uint64
  88  PreemptsByLevel          []uint64
```

**`internal/agent/mainagent/sched.SelfInputMsg`** size=48

```text
   0  Text                     string
  16  Channel                  string
  32  Kind                     string
```

**`internal/agent/mainagent/sched.SuspendedTask`** size=24

```text
   0  Task                     *internal/agent/mainagent/sched.Task
   8  Frame                    internal/agent/mainagent/sched.Suspended
```

**`internal/agent/mainagent/sched.Task`** size=144

```text
   0  ID                       uint64
   8  Class                    internal/agent/mainagent/sched.TaskClass
  16  Level                    internal/agent/mainagent/sched.Level
  24  Kind                     internal/agent/mainagent/sched.TaskKind
  32  EnqueuedAt               time.Time
  56  Event                    *internal/agent/io.InputEvent
  64  Self                     internal/agent/mainagent/sched.SelfInputMsg
 112  PreemptCount             int
 120  LastPreemptAt            time.Time
```

**`internal/agent/mainagent/sched.interruptState`** size=64

```text
   0  suspendStack             []*internal/agent/mainagent/sched.SuspendedTask
  24  preemptArmed             bool
  32  preemptLevel             internal/agent/mainagent/sched.Level
  40  critical                 sync/atomic.Bool
  48  maxInterruptFrames       int
  56  stackNotify              func()
```

**`internal/agent/mainagent/services.Deps`** size=32

```text
   0  Cfg                      internal/kernelapi.ConfigStore
  16  DataDir                  string
```

**`internal/agent/mainagent/services.Services`** size=112

```text
   0  Memory                   *internal/agent/mainagent/memory.GraphDB
   8  Indexer                  *internal/agent/mainagent/memory.Indexer
  16  Social                   *internal/agent/mainagent/memory/social.SocialStore
  24  DocStore                 *internal/agent/mainagent/coldcontext.Store
  32  TextMemory               *internal/agent/mainagent/textmem.Memory
  40  Tracker                  *internal/tracker.Tracker
  48  Embedder                 *internal/agent/mainagent/memory.StaticEmbedder
  56  Distiller                *internal/agent/mainagent/memory/pipeline.Distiller
  64  Closers                  []func()
  88  quiescers                []struct
```

**`internal/agent/mainagent/textmem.Memory`** size=136

```text
   0  pauseMu                  sync.Mutex
   8  paused                   bool
  16  pauseCh                  chan
  24  stopOnce                 sync.Once
  40  dir                      string
  56  interval                 time.Duration
  64  maxSize                  int64
  72  mu                       sync.Mutex
  80  current                  *os.File
  88  encoder                  *encoding/json.Encoder
  96  created                  time.Time
 120  size                     int64
 128  stopCh                   chan
```

### 函数与方法

```text
agent/mainagent.(*Module).AccumulatedTokens(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).Agent(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).ArchiveTask(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).BindEventMedia(m *internal/agent/mainagent.Module, evt *internal/agent/mainagent/ctx.ContextEvent, blocks []internal/kernelapi/model.MemoryBlock)
agent/mainagent.(*Module).BlockLabelsForDoc(m *internal/agent/mainagent.Module, d *internal/kernelapi/model.ColdDoc)
agent/mainagent.(*Module).BuildMessages(m *internal/agent/mainagent.Module, sysPrompt string, input string, ctxTokens int)
agent/mainagent.(*Module).BuildSystemPrompt(m *internal/agent/mainagent.Module, memContext string, userInput string)
agent/mainagent.(*Module).BuildTaskMemoryContext(m *internal/agent/mainagent.Module, f *internal/agent/mainagent.TaskFrame, input string, maxTokens int)
agent/mainagent.(*Module).BuildToolCatalog(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).BuildToolDefs(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).CaptureBlockMedia(m *internal/agent/mainagent.Module, blocks []internal/agent/api.ContentBlock, tool string)
agent/mainagent.(*Module).CommitTriplesWithMedia(m *internal/agent/mainagent.Module, triples []internal/kernelapi/model.Triple, sessionID string, turnID int, seed []internal/kernelapi/model.MemoryBlock, written int, blocks int, err error)
agent/mainagent.(*Module).ComputeTokenBudget(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).ContextLen(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).ContextTopK(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).ContextTopKForProtected(m *internal/agent/mainagent.Module, protected int)
agent/mainagent.(*Module).ContextWindowTokens(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).CrossModalMarkdown(m *internal/agent/mainagent.Module, hits []internal/agent/mainagent.CrossModalHit)
agent/mainagent.(*Module).DeclarePrivateTools(m *internal/agent/mainagent.Module, names []string)
agent/mainagent.(*Module).DenseCall(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).DistillTask(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).DrainPendingTerminal(m *internal/agent/mainagent.Module, reason string)
agent/mainagent.(*Module).DumpScheduler(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).EffectiveProtectedCount(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).EmitResponse(m *internal/agent/mainagent.Module, evt *internal/agent/io.InputEvent, response string, turnUsage internal/agent/api.TokenUsage)
agent/mainagent.(*Module).EvictOversizedPages(m *internal/agent/mainagent.Module, query string, evicted int, reduced bool)
agent/mainagent.(*Module).ExecuteToolCall(m *internal/agent/mainagent.Module, tc internal/agent/api.ToolCall, channel string, turnScenes []string)
agent/mainagent.(*Module).ExecuteToolCallOutcome(m *internal/agent/mainagent.Module, tc internal/agent/api.ToolCall, channel string, turnScenes []string, out internal/agent/mainagent.toolOutcome)
agent/mainagent.(*Module).FinishInputTask(m *internal/agent/mainagent.Module, f *internal/agent/mainagent.TaskFrame, out internal/agent/mainagent.Outcome)
agent/mainagent.(*Module).HasStoredToolResults(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).InjectSecretStore(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).InjectSourceContext(m *internal/agent/mainagent.Module, stageCtx *sdk:sdk.StageContext, evt *internal/agent/io.InputEvent)
agent/mainagent.(*Module).InstallBuiltinToolProvider(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).InstallContext(m *internal/agent/mainagent.Module, c *internal/agent/mainagent/ctx.RelevanceContext)
agent/mainagent.(*Module).InstallScheduler(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).LastUserQueryForPrune(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).LinkBlocksToDocument(m *internal/agent/mainagent.Module, docID string, blocks []internal/kernelapi/model.MemoryBlock, scene string)
agent/mainagent.(*Module).MemoryPass(m *internal/agent/mainagent.Module, query string, trigger string, prune bool, recall bool, scenes []string)
agent/mainagent.(*Module).MergeTask(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).MigrateLegacyGraphMedia(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).OpenContext(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).OverflowRatioNow(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).PendingInterrupts(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).PruneByQuery(m *internal/agent/mainagent.Module, query string)
agent/mainagent.(*Module).PruneContext(m *internal/agent/mainagent.Module, query string, protected int)
agent/mainagent.(*Module).PruneOnInput(m *internal/agent/mainagent.Module, evt *internal/agent/io.InputEvent, cleanInput string)
agent/mainagent.(*Module).RebaseFramePrefix(m *internal/agent/mainagent.Module, f *internal/agent/mainagent.TaskFrame)
agent/mainagent.(*Module).RecallDeclared(m *internal/agent/mainagent.Module, evt *internal/agent/io.InputEvent)
agent/mainagent.(*Module).RecallTextFor(m *internal/agent/mainagent.Module, query string, trigger string, scenes []string)
agent/mainagent.(*Module).ReembedStaleMedia(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).RegisterToolCancel(m *internal/agent/mainagent.Module, cancel context.CancelFunc)
agent/mainagent.(*Module).ResolveInput(m *internal/agent/mainagent.Module, evt *internal/agent/io.InputEvent)
agent/mainagent.(*Module).ResolveToolPlugin(m *internal/agent/mainagent.Module, name string)
agent/mainagent.(*Module).RestoreContext(m *internal/agent/mainagent.Module, dir string)
agent/mainagent.(*Module).ReviewTask(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).RoundsExecuted(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).RunInputTask(m *internal/agent/mainagent.Module, evt *internal/agent/io.InputEvent)
agent/mainagent.(*Module).RunTaskSteps(m *internal/agent/mainagent.Module, f *internal/agent/mainagent.TaskFrame)
agent/mainagent.(*Module).SceneKeysFor(m *internal/agent/mainagent.Module, evt *internal/agent/io.InputEvent, toolName string)
agent/mainagent.(*Module).SchedulerLoop(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).SchedulerStatus(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).StartMainRuntime(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).TokenOf(m *internal/agent/mainagent.Module, i int)
agent/mainagent.(*Module).ToolParallelSafe(m *internal/agent/mainagent.Module, name string)
agent/mainagent.(*Module).UnregisterToolCancel(m *internal/agent/mainagent.Module, id uint64)
agent/mainagent.(*Module).archiveColdDocs(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).archiveOneColdDoc(m *internal/agent/mainagent.Module, coldDoc *internal/kernelapi/model.ColdDoc, st *internal/agent/mainagent.archiveStats)
agent/mainagent.(*Module).attachBlocksToSentenceBlock(m *internal/agent/mainagent.Module, sentenceBlockID string, refs []string, seed map[string]internal/kernelapi/model.MemoryBlock, scene string)
agent/mainagent.(*Module).autoReloadPlugins(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).buildEventGroup(m *internal/agent/mainagent.Module, e *internal/agent/mainagent/ctx.ContextEvent)
agent/mainagent.(*Module).buildMemoryContext(m *internal/agent/mainagent.Module, input string, maxTokens int, scenes []string)
agent/mainagent.(*Module).buildToolDefs(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).builtinToolParallelSafe(m *internal/agent/mainagent.Module, name string)
agent/mainagent.(*Module).chatModalFallbackBatch(m *internal/agent/mainagent.Module, srcName string, kind string, urls []string, details []string)
agent/mainagent.(*Module).checkToolResultSize(m *internal/agent/mainagent.Module, tool string, result string)
agent/mainagent.(*Module).coldcontextStoreSize(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).collectPrivateNames(m *internal/agent/mainagent.Module, raw []interface)
agent/mainagent.(*Module).currentFingerprint(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).dedupeScenes(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).delegateToKernel(m *internal/agent/mainagent.Module, tc internal/agent/api.ToolCall, channel string, turnScenes []string)
agent/mainagent.(*Module).detectEntityMerge(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).distillContext(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).drainInboxToQueue(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).drainMediaBlocks(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).embedBlockOnIngest(m *internal/agent/mainagent.Module, b *internal/kernelapi/model.MemoryBlock)
agent/mainagent.(*Module).emitMemoryCandidate(m *internal/agent/mainagent.Module, source string, input string, response string, reasoning string, toolResults []internal/agent/mainagent/ctx.ToolResultItem, toolsUsed []string)
agent/mainagent.(*Module).enqueueConsolidationTask(m *internal/agent/mainagent.Module, task internal/agent/mainagent.ConsolidationTask)
agent/mainagent.(*Module).ensureOffloadResident(m *internal/agent/mainagent.Module, opts internal/agent/mainagent.OffloadOptions)
agent/mainagent.(*Module).executeDocTool(m *internal/agent/mainagent.Module, tc internal/agent/api.ToolCall)
agent/mainagent.(*Module).executeMemoryTool(m *internal/agent/mainagent.Module, tc internal/agent/api.ToolCall, turnScenes []string)
agent/mainagent.(*Module).executeNewTask(m *internal/agent/mainagent.Module, t *internal/agent/mainagent/sched.Task)
agent/mainagent.(*Module).executeOrDelegateTool(m *internal/agent/mainagent.Module, tc internal/agent/api.ToolCall, channel string, turnScenes []string)
agent/mainagent.(*Module).executePersonaTool(m *internal/agent/mainagent.Module, tc internal/agent/api.ToolCall)
agent/mainagent.(*Module).executeSocialTool(m *internal/agent/mainagent.Module, tc internal/agent/api.ToolCall)
agent/mainagent.(*Module).executeToolCallInner(m *internal/agent/mainagent.Module, ctx context.Context, tc internal/agent/api.ToolCall, channel string, turnScenes []string)
agent/mainagent.(*Module).forwardInputToResident(m *internal/agent/mainagent.Module, residentID string, evt *internal/agent/io.InputEvent)
agent/mainagent.(*Module).graphCommit(m *internal/agent/mainagent.Module, c internal/agent/registry.ToolCtx, args map[string]interface)
agent/mainagent.(*Module).graphDB(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).graphMem(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).graphRecall(m *internal/agent/mainagent.Module, c internal/agent/registry.ToolCtx, args map[string]interface)
agent/mainagent.(*Module).graphSlotTools(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).installBuiltinProvider(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).isRegisteredPlugin(m *internal/agent/mainagent.Module, name string)
agent/mainagent.(*Module).kernelSections(m *internal/agent/mainagent.Module, memContext string)
agent/mainagent.(*Module).mediaContextForInjectedEntities(m *internal/agent/mainagent.Module, injected *internal/kernelapi/model.InjectedContext)
agent/mainagent.(*Module).mediaContextForRelations(m *internal/agent/mainagent.Module, relations []internal/kernelapi/model.Relation)
agent/mainagent.(*Module).mediaContextForSentences(m *internal/agent/mainagent.Module, sentenceBlockIDs []string)
agent/mainagent.(*Module).mediaToBlocks(m *internal/agent/mainagent.Module, payload map[string]interface, mediaType string, source string)
agent/mainagent.(*Module).modalFallbackModel(m *internal/agent/mainagent.Module, kind string)
agent/mainagent.(*Module).modalFallbackPrompt(m *internal/agent/mainagent.Module, kind string)
agent/mainagent.(*Module).newTaskFrame(m *internal/agent/mainagent.Module, input string, stageCtx *sdk:sdk.StageContext)
agent/mainagent.(*Module).noteArchiveFailureWith(m *internal/agent/mainagent.Module, coldDoc *internal/kernelapi/model.ColdDoc, st *internal/agent/mainagent.archiveStats, reason string, contentLanded bool)
agent/mainagent.(*Module).offloadPendingTasks(m *internal/agent/mainagent.Module, opts internal/agent/mainagent.OffloadOptions)
agent/mainagent.(*Module).offloadToolResult(m *internal/agent/mainagent.Module, f *internal/agent/mainagent.TaskFrame, tool string, content string)
agent/mainagent.(*Module).ownsTool(m *internal/agent/mainagent.Module, name string)
agent/mainagent.(*Module).pluginRegNow(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).pluginVisibleGate(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).prepareInputTask(m *internal/agent/mainagent.Module, evt *internal/agent/io.InputEvent)
agent/mainagent.(*Module).prepareToolBlocks(m *internal/agent/mainagent.Module, blocks []internal/agent/api.ContentBlock)
agent/mainagent.(*Module).process(m *internal/agent/mainagent.Module, input string, stageCtx *sdk:sdk.StageContext, response string, toolsUsed []string, toolResults []internal/agent/mainagent/ctx.ToolResultItem, err error)
agent/mainagent.(*Module).processConsolidation(m *internal/agent/mainagent.Module, evt *internal/agent/io.InputEvent, input string)
agent/mainagent.(*Module).providerCanAudio(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).providerCanVision(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).pruneDeclared(m *internal/agent/mainagent.Module, evt *internal/agent/io.InputEvent)
agent/mainagent.(*Module).pruneWithHook(m *internal/agent/mainagent.Module, query string, protected int)
agent/mainagent.(*Module).pumpInbox(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).raiseKernelInterruptAt(m *internal/agent/mainagent.Module, source string, channel string, text string, level internal/agent/mainagent/sched.Level)
agent/mainagent.(*Module).raiseTaskPanic(m *internal/agent/mainagent.Module, t *internal/agent/mainagent/sched.Task, r interface)
agent/mainagent.(*Module).readStoredToolResult(m *internal/agent/mainagent.Module, args map[string]interface)
agent/mainagent.(*Module).recallBudget(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).recallByBlocks(m *internal/agent/mainagent.Module, query string)
agent/mainagent.(*Module).recallText(m *internal/agent/mainagent.Module, query string, trigger string, maxTokens int, scenes []string)
agent/mainagent.(*Module).reembedOneBlock(m *internal/agent/mainagent.Module, b internal/kernelapi/model.MemoryBlock, fp string)
agent/mainagent.(*Module).renderL1Messages(m *internal/agent/mainagent.Module, maxTokens int)
agent/mainagent.(*Module).renderSystemPrompt(m *internal/agent/mainagent.Module, memContext string)
agent/mainagent.(*Module).reportTaskPanic(m *internal/agent/mainagent.Module, t *internal/agent/mainagent/sched.Task, r interface)
agent/mainagent.(*Module).residentTempPath(m *internal/agent/mainagent.Module, id string)
agent/mainagent.(*Module).resolveMediaRefs(m *internal/agent/mainagent.Module, refs []string)
agent/mainagent.(*Module).resolveModalFallback(m *internal/agent/mainagent.Module, kind string)
agent/mainagent.(*Module).resolveToolTimeout(m *internal/agent/mainagent.Module, toolName string, args map[string]interface)
agent/mainagent.(*Module).resolveTurnScenes(m *internal/agent/mainagent.Module, f *internal/agent/mainagent.TaskFrame, tool string)
agent/mainagent.(*Module).restoreDocEvents(m *internal/agent/mainagent.Module, d *internal/kernelapi/model.ColdDoc, inactivePages []int)
agent/mainagent.(*Module).resumeTask(m *internal/agent/mainagent.Module, t *internal/agent/mainagent/sched.Task, f *internal/agent/mainagent.TaskFrame)
agent/mainagent.(*Module).retrieveCrossModal(m *internal/agent/mainagent.Module, query string, topK int, cfg internal/agent/mainagent.CrossModalFusionConfig)
agent/mainagent.(*Module).reviewRelations(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).runOneTool(m *internal/agent/mainagent.Module, f *internal/agent/mainagent.TaskFrame, idx int)
agent/mainagent.(*Module).sceneSuppressed(m *internal/agent/mainagent.Module, evt *internal/agent/io.InputEvent)
agent/mainagent.(*Module).situationFeaturesFor(m *internal/agent/mainagent.Module, evt *internal/agent/io.InputEvent, cleanInput string, tool string)
agent/mainagent.(*Module).spawnResidentViaAdmin(m *internal/agent/mainagent.Module, arg map[string]interface)
agent/mainagent.(*Module).stageCtxFromInput(m *internal/agent/mainagent.Module, input string, userID string, groupID string)
agent/mainagent.(*Module).stageHostNow(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).stageMediaBlocks(m *internal/agent/mainagent.Module, blocks []internal/kernelapi/model.MemoryBlock)
agent/mainagent.(*Module).step(m *internal/agent/mainagent.Module, f *internal/agent/mainagent.TaskFrame)
agent/mainagent.(*Module).stepLLM(m *internal/agent/mainagent.Module, f *internal/agent/mainagent.TaskFrame)
agent/mainagent.(*Module).stepPrepare(m *internal/agent/mainagent.Module, f *internal/agent/mainagent.TaskFrame)
agent/mainagent.(*Module).stepToolAfter(m *internal/agent/mainagent.Module, f *internal/agent/mainagent.TaskFrame)
agent/mainagent.(*Module).stepToolBatch(m *internal/agent/mainagent.Module, f *internal/agent/mainagent.TaskFrame)
agent/mainagent.(*Module).stepToolBegin(m *internal/agent/mainagent.Module, f *internal/agent/mainagent.TaskFrame)
agent/mainagent.(*Module).stepToolExec(m *internal/agent/mainagent.Module, f *internal/agent/mainagent.TaskFrame)
agent/mainagent.(*Module).stepTurnEnd(m *internal/agent/mainagent.Module, f *internal/agent/mainagent.TaskFrame)
agent/mainagent.(*Module).storeToolResult(m *internal/agent/mainagent.Module, evtID string, tool string, text string)
agent/mainagent.(*Module).syntheticEvent(m *internal/agent/mainagent.Module, text string)
agent/mainagent.(*Module).toolDeclaresNoMemory(m *internal/agent/mainagent.Module, name string)
agent/mainagent.(*Module).toolDeclaresNoMemory-fm(name string)
agent/mainagent.(*Module).toolDefsFace(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).toolDefsFace-fm()
agent/mainagent.(*Module).toolOutputForQuery(m *internal/agent/mainagent.Module, toolName string, raw string)
agent/mainagent.(*Module).toolOwnerOf(m *internal/agent/mainagent.Module, name string)
agent/mainagent.(*Module).toolRegNow(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).toolResultStoreFor(m *internal/agent/mainagent.Module, e *internal/agent/mainagent/ctx.ContextEvent, tool string)
agent/mainagent.(*Module).toolResultWarnLimit(m *internal/agent/mainagent.Module)
agent/mainagent.(*Module).transcribeBlocksForFallback(m *internal/agent/mainagent.Module, blocks []internal/agent/api.ContentBlock)
agent/mainagent.(*Module).writeMemoryCandidate(m *internal/agent/mainagent.Module, payload map[string]interface)
agent/mainagent.(*OverflowLedger).Aborted(l *internal/agent/mainagent.OverflowLedger, ratio float64, events int)
agent/mainagent.(*OverflowLedger).Check(l *internal/agent/mainagent.OverflowLedger)
agent/mainagent.(*OverflowLedger).PruneRequested(l *internal/agent/mainagent.OverflowLedger)
agent/mainagent.(*OverflowLedger).Pruned(l *internal/agent/mainagent.OverflowLedger, n int)
agent/mainagent.(*OverflowLedger).Snapshot(l *internal/agent/mainagent.OverflowLedger)
agent/mainagent.(*OverflowLedger).Upstream(l *internal/agent/mainagent.OverflowLedger)
agent/mainagent.(*builtinErr).Error(e *internal/agent/mainagent.builtinErr)
agent/mainagent.(*builtinProvider).Defs(p *internal/agent/mainagent.builtinProvider)
agent/mainagent.(*builtinProvider).Exec(p *internal/agent/mainagent.builtinProvider, name string, args map[string]interface)
agent/mainagent.(*contextStats).Accumulated(c *internal/agent/mainagent.contextStats)
agent/mainagent.(*contextStats).Events(c *internal/agent/mainagent.contextStats)
agent/mainagent.(*contextStats).Window(c *internal/agent/mainagent.contextStats)
agent/mainagent.(*denseAdapter).Close(d *internal/agent/mainagent.denseAdapter)
agent/mainagent.(*denseAdapter).Dim(d *internal/agent/mainagent.denseAdapter)
agent/mainagent.(*denseAdapter).EmbedImageDense(d *internal/agent/mainagent.denseAdapter, img []uint8, mime string)
agent/mainagent.(*denseAdapter).Fingerprint(d *internal/agent/mainagent.denseAdapter)
agent/mainagent.(*denseAdapter).Loaded(d *internal/agent/mainagent.denseAdapter)
agent/mainagent.(*denseAdapter).VectorizeDense(d *internal/agent/mainagent.denseAdapter, text string)
agent/mainagent.(*denseErr).Error(e *internal/agent/mainagent.denseErr)
agent/mainagent.(*embedderFace).DenseSimilarity(e *internal/agent/mainagent.embedderFace, a []float64, b []float64)
agent/mainagent.(*embedderFace).EmbedTexts(e *internal/agent/mainagent.embedderFace, texts []string)
agent/mainagent.(*embedderFace).Loaded(e *internal/agent/mainagent.embedderFace)
agent/mainagent.(*logReporter).report(r *internal/agent/mainagent.logReporter, tool string, tokens int, budget int, msg string)
agent/mainagent.ContextBudgetRelevance(~p0 *internal/agent/agent.Agent, b internal/agent/kit.TokenBudget)
agent/mainagent.CrossModalFusionConfig.minMaxEps(c internal/agent/mainagent.CrossModalFusionConfig)
agent/mainagent.CrossModalFusionConfig.textWeight(c internal/agent/mainagent.CrossModalFusionConfig)
agent/mainagent.CrossModalFusionConfig.visualWeight(c internal/agent/mainagent.CrossModalFusionConfig)
agent/mainagent.EnforceOverflowWith(a *internal/agent/agent.Agent, f *internal/agent/mainagent.TaskFrame, req internal/agent/agent.OverflowRequest, led *internal/agent/mainagent.OverflowLedger)
agent/mainagent.HasOversizedFrame(a *internal/agent/agent.Agent)
agent/mainagent.InitRuntime(a *internal/agent/agent.Agent)
agent/mainagent.InjectSelfAirInterrupt(a *internal/agent/agent.Agent)
agent/mainagent.IsPrivateToolName(name string)
agent/mainagent.New(cfg internal/agent/agent.AgentConfig)
agent/mainagent.RunTaskSteps(a *internal/agent/agent.Agent, f *internal/agent/mainagent.TaskFrame)
agent/mainagent.SingleEventFitsBudget(a *internal/agent/agent.Agent)
agent/mainagent.Wrap(a *internal/agent/agent.Agent)
agent/mainagent.accumulateStream(ctx context.Context, ch <-chan, a *internal/agent/agent.Agent, maxTokens int)
agent/mainagent.appendOrReplaceRecall(msgs []internal/agent/api.Message, recallText string)
agent/mainagent.appendToolCallRecord(f *internal/agent/mainagent.TaskFrame, tc internal/agent/api.ToolCall)
agent/mainagent.appendToolResultRecord(f *internal/agent/mainagent.TaskFrame, callID string, name string, output string)
agent/mainagent.batchRunnable(f *internal/agent/mainagent.TaskFrame, a *internal/agent/agent.Agent)
agent/mainagent.blockLabel(b *internal/kernelapi/model.MemoryBlock)
agent/mainagent.blockModalityFromMIME(mime string)
agent/mainagent.buildToolContexts(f *internal/agent/mainagent.TaskFrame)
agent/mainagent.builtinProvider.Defs(p internal/agent/mainagent.builtinProvider)
agent/mainagent.builtinProvider.Exec(p internal/agent/mainagent.builtinProvider, name string, args map[string]interface)
agent/mainagent.builtinToolTimeout(name string)
agent/mainagent.callerID(c internal/agent/registry.ToolCtx)
agent/mainagent.chatStreamWithFallback(ctx context.Context, a *internal/agent/agent.Agent, req *internal/agent/api.CompletionRequest)
agent/mainagent.chatUtteranceFromResults(trs []internal/agent/mainagent/ctx.ToolResultItem)
agent/mainagent.cleanInputOf(f *internal/agent/mainagent.TaskFrame)
agent/mainagent.coldDocToTriples(coldDoc *internal/kernelapi/model.ColdDoc, extractor internal/artifacts.Extractor, norm internal/artifacts.Norm, toolNoMemory func(string))
agent/mainagent.coldcontextOriginalText(coldDoc *internal/kernelapi/model.ColdDoc, toolNoMemory func(string))
agent/mainagent.coldcontextRecallHeadline(d *internal/kernelapi/model.ColdDoc, eventCount int)
agent/mainagent.coldcontextRecallPreview(d *internal/kernelapi/model.ColdDoc, eventCount int, maxLines int)
agent/mainagent.collectJSONStrings(v interface, depth int)
agent/mainagent.concurrencySafeOf(name string)
agent/mainagent.contextStats.Accumulated(c internal/agent/mainagent.contextStats)
agent/mainagent.contextStats.Events(c internal/agent/mainagent.contextStats)
agent/mainagent.contextStats.Window(c internal/agent/mainagent.contextStats)
agent/mainagent.continuationFor(replyOnly bool)
agent/mainagent.convertBackToolCalls(tcs []sdk:sdk.ToolCall)
agent/mainagent.convertToolCalls(tcs []internal/agent/api.ToolCall)
agent/mainagent.copyExtraMap(src map[string]interface)
agent/mainagent.countPlanPages(evict map[string][]int)
agent/mainagent.declareNoMemoryTool(name string)
agent/mainagent.declareParallelTool(name string)
agent/mainagent.declarePrivate(name string)
agent/mainagent.denseErr.Error(e internal/agent/mainagent.denseErr)
agent/mainagent.docBodyExcerptForPrompt(d *internal/kernelapi/model.ColdDoc, n int)
agent/mainagent.docHeadlineForPrompt(d *internal/kernelapi/model.ColdDoc)
agent/mainagent.documentsStatusOf(store internal/kernelapi.DocStore)
agent/mainagent.dropContinuationPlaceholders(msgs []internal/agent/api.Message)
agent/mainagent.embedderFaceOf(a *internal/agent/agent.Agent)
agent/mainagent.enforceOverflowMain(a *internal/agent/agent.Agent, f *internal/agent/mainagent.TaskFrame, req internal/agent/agent.OverflowRequest)
agent/mainagent.ensureBatchAssistant(f *internal/agent/mainagent.TaskFrame)
agent/mainagent.entitySimilarity(a string, b string)
agent/mainagent.evtOf(f *internal/agent/mainagent.TaskFrame)
agent/mainagent.expandPromptVars(s string)
agent/mainagent.filterNoiseTriples(triples []internal/kernelapi/model.Triple, norm internal/artifacts.Norm)
agent/mainagent.firstMeaningfulLineForPrompt(s string)
agent/mainagent.firstRealSource(events []internal/kernelapi/model.ColdEvent)
agent/mainagent.flushBatchAttachments(f *internal/agent/mainagent.TaskFrame)
agent/mainagent.fmtDuration(d time.Duration)
agent/mainagent.formatRecallRelations(relations []internal/kernelapi/model.Relation, max int)
agent/mainagent.frameEventOf(site internal/agent/mainagent/sched.Suspended)
agent/mainagent.frameTailLen(f *internal/agent/mainagent.TaskFrame)
agent/mainagent.fuseCrossModal(textHits []internal/agent/mainagent.CrossModalHit, visualHits []internal/agent/mainagent.CrossModalHit, topK int, cfg internal/agent/mainagent.CrossModalFusionConfig)
agent/mainagent.handleContextOverflow(a *internal/agent/agent.Agent, query string, ratio float64, led *internal/agent/mainagent.OverflowLedger)
agent/mainagent.headRunes(s string, n int)
agent/mainagent.init()
agent/mainagent.init.0()
agent/mainagent.init.1()
agent/mainagent.init.2()
agent/mainagent.injectedBlocks(payload map[string]interface)
agent/mainagent.installState(m *internal/agent/mainagent.Module, cfg internal/agent/agent.AgentConfig)
agent/mainagent.isContinuationPlaceholder(m internal/agent/api.Message)
agent/mainagent.isCriticalChannel(channel string)
agent/mainagent.isOutputDeliveryTool(name string)
agent/mainagent.isTemplateSummary(s string)
agent/mainagent.kernelOutputRules()
agent/mainagent.logReporter.report(r internal/agent/mainagent.logReporter, tool string, tokens int, budget int, msg string)
agent/mainagent.mainDescriptor()
agent/mainagent.malformedArgsError(name string, raw string)
agent/mainagent.max(a int, b int)
agent/mainagent.memoryStatusOf(indexer internal/kernelapi.MemoryIndexer)
agent/mainagent.memoryStatusOfDB(db internal/kernelapi.GraphMemory)
agent/mainagent.memoryToolDefs()
agent/mainagent.mergePluginSections(sections []internal/kernelapi/model.PromptSection, gate internal/kernelapi.PluginVisibleGate)
agent/mainagent.mergeSceneKeys(declared []string, emergent []string)
agent/mainagent.newEventID()
agent/mainagent.noMemoryOf(name string)
agent/mainagent.normalizedOffload(o internal/agent/mainagent.OffloadOptions)
agent/mainagent.noteOversizeTool(f *internal/agent/mainagent.TaskFrame, name string)
agent/mainagent.offloadNotice(count int, residentID string)
agent/mainagent.offloadTask(a *internal/agent/agent.Agent)
agent/mainagent.oneLine(s string)
agent/mainagent.oneLinePreview(s string, maxRunes int)
agent/mainagent.outputChannelOf(evt *internal/agent/io.InputEvent)
agent/mainagent.parseDataURL(url string, mime string, data []uint8, ok bool)
agent/mainagent.parseToolArgsJSON(s string)
agent/mainagent.parseTriplesArg(v interface)
agent/mainagent.partOfDay(t time.Time)
agent/mainagent.payloadString(v interface)
agent/mainagent.percentOf(v int, total int)
agent/mainagent.registerBuiltinToolTimeout(name string, d string)
agent/mainagent.registerMaintenance(a *internal/agent/agent.Agent)
agent/mainagent.registerStatusSections(a *internal/agent/agent.Agent)
agent/mainagent.repairToolArgsJSON(s string)
agent/mainagent.resumeQueryFrom(f *internal/agent/mainagent.TaskFrame)
agent/mainagent.sectionVisibleWith(s internal/kernelapi/model.PromptSection, gate internal/kernelapi.PluginVisibleGate)
agent/mainagent.selfEvent(msg internal/agent/agent.SelfInputMsg)
agent/mainagent.sentenceBlockIDOf(text string)
agent/mainagent.sentenceIDsFromRelations(relations []internal/kernelapi/model.Relation)
agent/mainagent.shortFP(fp string)
agent/mainagent.shortID(id string)
agent/mainagent.sortLabel(m internal/kernelapi/model.SortMode)
agent/mainagent.sortStrings(s []string)
agent/mainagent.stageHint(ctx *sdk:sdk.StageContext, key string)
agent/mainagent.timelineUserText(e *internal/agent/mainagent/ctx.ContextEvent)
agent/mainagent.toolCtxFor(f *internal/agent/mainagent.TaskFrame, i int)
agent/mainagent.toolDef(name string, description string, properties map[string]interface, required []string)
agent/mainagent.toolDefWith(name string, description string, properties map[string]interface, required []string, opts internal/agent/mainagent.toolDefOptions)
agent/mainagent.toolPluginOf(name string)
agent/mainagent.toolResultExcerptForPrompt(raw string)
agent/mainagent.truncateRunesForPrompt(s string, max int)
agent/mainagent.truncatedArgsError(name string, rawLen int, maxTokens int)
agent/mainagent/coldcontext.(*Store).BuildDenseIndex(s *internal/agent/mainagent/coldcontext.Store, ds internal/kernelapi.MultimodalSpace)
agent/mainagent/coldcontext.(*Store).ContextToColdContext(s *internal/agent/mainagent/coldcontext.Store, source string, entries []internal/kernelapi/model.ContextEntry, embedder interface, cleanFn func(string), toolCleanFn func(string,, channelCleaner internal/kernelapi.ChannelCleaner)
agent/mainagent/coldcontext.(*Store).Dirty(s *internal/agent/mainagent/coldcontext.Store)
agent/mainagent/coldcontext.(*Store).FindColdContexts(s *internal/agent/mainagent/coldcontext.Store, maxAge time.Duration, minAccess int)
agent/mainagent/coldcontext.(*Store).Insert(s *internal/agent/mainagent/coldcontext.Store, doc *internal/kernelapi/model.ColdDoc)
agent/mainagent/coldcontext.(*Store).NoteArchiveFailure(s *internal/agent/mainagent/coldcontext.Store, id string, reason string)
agent/mainagent/coldcontext.(*Store).Peek(s *internal/agent/mainagent/coldcontext.Store, text string, topK int)
agent/mainagent/coldcontext.(*Store).QueryScored(s *internal/agent/mainagent/coldcontext.Store, text string, topK int)
agent/mainagent/coldcontext.(*Store).Reindex(s *internal/agent/mainagent/coldcontext.Store)
agent/mainagent/coldcontext.(*Store).Remove(s *internal/agent/mainagent/coldcontext.Store, id string)
agent/mainagent/coldcontext.(*Store).SetDenseSpace(s *internal/agent/mainagent/coldcontext.Store, ds internal/kernelapi.MultimodalSpace)
agent/mainagent/coldcontext.(*Store).Start(s *internal/agent/mainagent/coldcontext.Store)
agent/mainagent/coldcontext.(*Store).Stats(s *internal/agent/mainagent/coldcontext.Store)
agent/mainagent/coldcontext.(*Store).Stop(s *internal/agent/mainagent/coldcontext.Store)
agent/mainagent/coldcontext.(*Store).Stop-fm()
agent/mainagent/coldcontext.(*Store).denseFor(s *internal/agent/mainagent/coldcontext.Store, doc *internal/kernelapi/model.ColdDoc)
agent/mainagent/coldcontext.(*Store).denseSearchScored(s *internal/agent/mainagent/coldcontext.Store, queryVec []float64, topK int)
agent/mainagent/coldcontext.(*Store).ensureTFIDF(s *internal/agent/mainagent/coldcontext.Store)
agent/mainagent/coldcontext.(*Store).flush(s *internal/agent/mainagent/coldcontext.Store)
agent/mainagent/coldcontext.(*Store).flushLocked(s *internal/agent/mainagent/coldcontext.Store)
agent/mainagent/coldcontext.(*Store).loadAll(s *internal/agent/mainagent/coldcontext.Store)
agent/mainagent/coldcontext.(*Store).markAccess(s *internal/agent/mainagent/coldcontext.Store, hits []internal/kernelapi/model.ColdHit)
agent/mainagent/coldcontext.(*Store).removeDoc(s *internal/agent/mainagent/coldcontext.Store, id string)
agent/mainagent/coldcontext.(*Store).searchLocked(s *internal/agent/mainagent/coldcontext.Store, text string, topK int)
agent/mainagent/coldcontext.(*Store).vectorFingerprint(s *internal/agent/mainagent/coldcontext.Store)
agent/mainagent/coldcontext.HasEvents(d *internal/kernelapi/model.ColdDoc)
agent/mainagent/coldcontext.InOut(ev *internal/kernelapi/model.ColdEvent, input string, response string, held []internal/kernelapi/model.MemoryBlock)
agent/mainagent/coldcontext.NewStore(dir string, tokenizer internal/tfidf.Tokenizer)
agent/mainagent/coldcontext.blocksToEntry(ev *internal/kernelapi/model.ColdEvent, input string, response string, held []internal/kernelapi/model.MemoryBlock)
agent/mainagent/coldcontext.blocksToEntryWithReasoning(ev *internal/kernelapi/model.ColdEvent, input string, response string, reasoning string, held []internal/kernelapi/model.MemoryBlock)
agent/mainagent/coldcontext.coldcontextTextForVector(doc *internal/kernelapi/model.ColdDoc)
agent/mainagent/coldcontext.contentFromEvents(events []internal/kernelapi/model.ColdEvent)
agent/mainagent/coldcontext.denseCosine(a []float64, b []float64)
agent/mainagent/coldcontext.docBlocksForEntry(e internal/kernelapi/model.ContextEntry)
agent/mainagent/coldcontext.docEventsFromEntries(entries []internal/kernelapi/model.ContextEntry)
agent/mainagent/coldcontext.entryTextBlockID(evtTS time.Time, source string, role string, text string)
agent/mainagent/coldcontext.entryToolBlockID(evtTS time.Time, source string, page int, role internal/kernelapi/model.BlockRole, callID string, text string)
agent/mainagent/coldcontext.firstMeaningfulLine(s string)
agent/mainagent/coldcontext.flattenEventBlocks(events []internal/kernelapi/model.ColdEvent)
agent/mainagent/coldcontext.isEntryTextBlock(b internal/kernelapi/model.MemoryBlock, ev *internal/kernelapi/model.ColdEvent, role string)
agent/mainagent/coldcontext.matchToolResult(results []internal/kernelapi/model.ToolResultItem, tc *internal/kernelapi/model.ToolCallItem)
agent/mainagent/coldcontext.simpleHash(s string)
agent/mainagent/coldcontext.summarizeEntries(entries []internal/kernelapi/model.ContextEntry, cleanText func(string), toolCleanFn func(string,, channelCleaner internal/kernelapi.ChannelCleaner)
agent/mainagent/coldcontext.toolCallPageText(tc *internal/kernelapi/model.ToolCallItem)
agent/mainagent/coldcontext.truncateRunes(s string, max int)
agent/mainagent/ctx.(*RelevanceContext).Append(c *internal/agent/mainagent/ctx.RelevanceContext, evt internal/agent/mainagent/ctx.ContextEvent)
agent/mainagent/ctx.(*RelevanceContext).ClaimPendingToolResultsLocked(c *internal/agent/mainagent/ctx.RelevanceContext, evt *internal/agent/mainagent/ctx.ContextEvent)
agent/mainagent/ctx.(*RelevanceContext).ComputeVector(c *internal/agent/mainagent/ctx.RelevanceContext, evt *internal/agent/mainagent/ctx.ContextEvent)
agent/mainagent/ctx.(*RelevanceContext).DenseSimilarity(c *internal/agent/mainagent/ctx.RelevanceContext, a []float64, b []float64)
agent/mainagent/ctx.(*RelevanceContext).EventsCopy(c *internal/agent/mainagent/ctx.RelevanceContext)
agent/mainagent/ctx.(*RelevanceContext).EvictOversizedPages(c *internal/agent/mainagent/ctx.RelevanceContext, budget int, query string, evicted int, reduced bool)
agent/mainagent/ctx.(*RelevanceContext).EvictPagesLocked(c *internal/agent/mainagent/ctx.RelevanceContext, e *internal/agent/mainagent/ctx.ContextEvent, budgetTokens int, query string)
agent/mainagent/ctx.(*RelevanceContext).FindToolResultStore(c *internal/agent/mainagent/ctx.RelevanceContext, evtID string)
agent/mainagent/ctx.(*RelevanceContext).Flush(c *internal/agent/mainagent/ctx.RelevanceContext)
agent/mainagent/ctx.(*RelevanceContext).Flush-fm()
agent/mainagent/ctx.(*RelevanceContext).HasAnyToolResultStore(c *internal/agent/mainagent/ctx.RelevanceContext)
agent/mainagent/ctx.(*RelevanceContext).InsertByTimestamp(c *internal/agent/mainagent/ctx.RelevanceContext, evt internal/agent/mainagent/ctx.ContextEvent)
agent/mainagent/ctx.(*RelevanceContext).Len(c *internal/agent/mainagent/ctx.RelevanceContext)
agent/mainagent/ctx.(*RelevanceContext).PageCount(c *internal/agent/mainagent/ctx.RelevanceContext, e *internal/agent/mainagent/ctx.ContextEvent)
agent/mainagent/ctx.(*RelevanceContext).PageSimilarity(c *internal/agent/mainagent/ctx.RelevanceContext, e *internal/agent/mainagent/ctx.ContextEvent, page int, queryDense []float64, queryFP string, queryVec map[string]float64)
agent/mainagent/ctx.(*RelevanceContext).PageTexts(c *internal/agent/mainagent/ctx.RelevanceContext, e *internal/agent/mainagent/ctx.ContextEvent, page int, call string, result string)
agent/mainagent/ctx.(*RelevanceContext).PersistToolResult(c *internal/agent/mainagent/ctx.RelevanceContext, evtID string, tool string, text string)
agent/mainagent/ctx.(*RelevanceContext).PlanColdRecall(c *internal/agent/mainagent/ctx.RelevanceContext, docs []*internal/kernelapi/model.ColdDoc, query string, budget int)
agent/mainagent/ctx.(*RelevanceContext).ProtectedCount(c *internal/agent/mainagent/ctx.RelevanceContext)
agent/mainagent/ctx.(*RelevanceContext).Prune(c *internal/agent/mainagent/ctx.RelevanceContext, currentInput string, topK int, coldcontextStore internal/kernelapi.DocStore)
agent/mainagent/ctx.(*RelevanceContext).PruneWithProtected(c *internal/agent/mainagent/ctx.RelevanceContext, currentInput string, topK int, coldcontextStore internal/kernelapi.DocStore, pCount int)
agent/mainagent/ctx.(*RelevanceContext).QueryDenseFor(c *internal/agent/mainagent/ctx.RelevanceContext, query string)
agent/mainagent/ctx.(*RelevanceContext).ReadToolResultBody(c *internal/agent/mainagent/ctx.RelevanceContext, evtID string, st *internal/agent/mainagent/ctx.ToolResultStore, offset int, limit int)
agent/mainagent/ctx.(*RelevanceContext).Recent(c *internal/agent/mainagent/ctx.RelevanceContext, n int)
agent/mainagent/ctx.(*RelevanceContext).ResetInactivePagesLocked(c *internal/agent/mainagent/ctx.RelevanceContext)
agent/mainagent/ctx.(*RelevanceContext).SavePath(c *internal/agent/mainagent/ctx.RelevanceContext)
agent/mainagent/ctx.(*RelevanceContext).SetSecretStore(c *internal/agent/mainagent/ctx.RelevanceContext, s internal/kernelapi.SecretStore)
agent/mainagent/ctx.(*RelevanceContext).TokenAt(c *internal/agent/mainagent/ctx.RelevanceContext, i int)
agent/mainagent/ctx.(*RelevanceContext).TrimKeepRecent(c *internal/agent/mainagent/ctx.RelevanceContext, n int)
agent/mainagent/ctx.(*RelevanceContext).VectorForText(c *internal/agent/mainagent/ctx.RelevanceContext, text string)
agent/mainagent/ctx.(*RelevanceContext).Vectorize(c *internal/agent/mainagent/ctx.RelevanceContext, text string)
agent/mainagent/ctx.(*RelevanceContext).VectorizeBatch(c *internal/agent/mainagent/ctx.RelevanceContext, texts []string)
agent/mainagent/ctx.(*RelevanceContext).VectorizeClean(c *internal/agent/mainagent/ctx.RelevanceContext, text string)
agent/mainagent/ctx.(*RelevanceContext).WithProtected(c *internal/agent/mainagent/ctx.RelevanceContext, n int)
agent/mainagent/ctx.(*RelevanceContext).channelCleanerForDoc(c *internal/agent/mainagent/ctx.RelevanceContext)
agent/mainagent/ctx.(*RelevanceContext).load(c *internal/agent/mainagent/ctx.RelevanceContext)
agent/mainagent/ctx.(*RelevanceContext).purgeToolResultDir(c *internal/agent/mainagent/ctx.RelevanceContext, evtID string)
agent/mainagent/ctx.(*RelevanceContext).save(c *internal/agent/mainagent/ctx.RelevanceContext)
agent/mainagent/ctx.(*RelevanceContext).scrubEventSecrets(c *internal/agent/mainagent/ctx.RelevanceContext, evt *internal/agent/mainagent/ctx.ContextEvent)
agent/mainagent/ctx.(*RelevanceContext).toolOutputClean(c *internal/agent/mainagent/ctx.RelevanceContext, name string, output string)
agent/mainagent/ctx.(*RelevanceContext).toolOutputClean-fm(name string, output string)
agent/mainagent/ctx.ColdPageSimilarity(c *internal/agent/mainagent/ctx.RelevanceContext, d *internal/kernelapi/model.ColdDoc, eventIdx int, page int, queryDense []float64, queryFP string, queryVec map[string]float64)
agent/mainagent/ctx.ColdToolResult(ev *internal/kernelapi/model.ColdEvent, tc *internal/kernelapi/model.ToolCallItem)
agent/mainagent/ctx.ContainsInt(s []int, v int)
agent/mainagent/ctx.EstimateColdEventTokens(d *internal/kernelapi/model.ColdDoc)
agent/mainagent/ctx.EventTokens(e internal/agent/mainagent/ctx.ContextEvent)
agent/mainagent/ctx.FormatReadBack(st *internal/agent/mainagent/ctx.ToolResultStore, offset int, body string, atEnd bool)
agent/mainagent/ctx.HeadLinesOf(s string, n int)
agent/mainagent/ctx.NewEventID()
agent/mainagent/ctx.NewRelevanceContext(savePath string, embedder internal/agent/mainagent/ctx.Embedder)
agent/mainagent/ctx.PageTokens(ev *internal/kernelapi/model.ColdEvent, page int)
agent/mainagent/ctx.PreviewToolResult(evtID string, st *internal/agent/mainagent/ctx.ToolResultStore, head string, headLines int)
agent/mainagent/ctx.ScrubMemoryCandidate(payload map[string]interface, s internal/kernelapi.SecretStore)
agent/mainagent/ctx.TextForVector(evt *internal/agent/mainagent/ctx.ContextEvent, toolDefLookup func(string), channelDefLookup func(string))
agent/mainagent/ctx.ToolResultPageIndex(e *internal/agent/mainagent/ctx.ContextEvent)
agent/mainagent/ctx.cleanVectorText(text string)
agent/mainagent/ctx.convertToolResults(items []internal/agent/mainagent/ctx.ToolResultItem)
agent/mainagent/ctx.logEvtHits(where string, evts []internal/kernelapi/model.Evt)
agent/mainagent/ctx.nextToolResultSeq(dir string)
agent/mainagent/ctx.toolCallItemsToDoc(in []internal/kernelapi/model.ToolCallItem)
agent/mainagent/memory.(*Centroid).Add(c *internal/agent/mainagent/memory.Centroid, v []float64)
agent/mainagent/memory.(*Centroid).CenterVector(c *internal/agent/mainagent/memory.Centroid, v []float64)
agent/mainagent/memory.(*Centroid).Mean(c *internal/agent/mainagent/memory.Centroid)
agent/mainagent/memory.(*Centroid).Stats(c *internal/agent/mainagent/memory.Centroid)
agent/mainagent/memory.(*Centroid).Subtract(c *internal/agent/mainagent/memory.Centroid, v []float64)
agent/mainagent/memory.(*GraphDB).AddMemoryBlockEdge(g *internal/agent/mainagent/memory.GraphDB, sourceKind string, sourceID string, targetKind string, targetID string, edgeType string)
agent/mainagent/memory.(*GraphDB).BlockByIDPrefix(g *internal/agent/mainagent/memory.GraphDB, prefix string)
agent/mainagent/memory.(*GraphDB).BlockData(g *internal/agent/mainagent/memory.GraphDB, blockID string)
agent/mainagent/memory.(*GraphDB).BlocksForNode(g *internal/agent/mainagent/memory.GraphDB, nodeKind string, nodeID string)
agent/mainagent/memory.(*GraphDB).CleanupOrphanedSentences(g *internal/agent/mainagent/memory.GraphDB)
agent/mainagent/memory.(*GraphDB).ClearSentenceID(g *internal/agent/mainagent/memory.GraphDB, edgeID int64)
agent/mainagent/memory.(*GraphDB).Close(g *internal/agent/mainagent/memory.GraphDB)
agent/mainagent/memory.(*GraphDB).Commit(g *internal/agent/mainagent/memory.GraphDB, triples []internal/kernelapi/model.Triple, sessionID string, turnID int)
agent/mainagent/memory.(*GraphDB).CommitReady(g *internal/agent/mainagent/memory.GraphDB, triples []internal/kernelapi/model.Triple, sessionID string, turnID int, sentenceIDs map[string]string, written int, err error)
agent/mainagent/memory.(*GraphDB).DecaySceneRefs(g *internal/agent/mainagent/memory.GraphDB, halfLife time.Duration, floor float64)
agent/mainagent/memory.(*GraphDB).DedupeScenes(g *internal/agent/mainagent/memory.GraphDB)
agent/mainagent/memory.(*GraphDB).DeleteEntity(g *internal/agent/mainagent/memory.GraphDB, name string)
agent/mainagent/memory.(*GraphDB).EnsureScene(g *internal/agent/mainagent/memory.GraphDB, key string)
agent/mainagent/memory.(*GraphDB).EnterScene(g *internal/agent/mainagent/memory.GraphDB, sig internal/kernelapi/model.Situation)
agent/mainagent/memory.(*GraphDB).EnterSceneWithHint(g *internal/agent/mainagent/memory.GraphDB, sig internal/kernelapi/model.Situation, declaredKeys []string)
agent/mainagent/memory.(*GraphDB).FindRelations(g *internal/agent/mainagent/memory.GraphDB, subject string, relationType string, object string)
agent/mainagent/memory.(*GraphDB).Introspect(g *internal/agent/mainagent/memory.GraphDB)
agent/mainagent/memory.(*GraphDB).LoadCentroid(g *internal/agent/mainagent/memory.GraphDB, fingerprint string, queryDim int)
agent/mainagent/memory.(*GraphDB).MemoryBlockCount(g *internal/agent/mainagent/memory.GraphDB)
agent/mainagent/memory.(*GraphDB).MemoryBlocks(g *internal/agent/mainagent/memory.GraphDB)
agent/mainagent/memory.(*GraphDB).MemoryEdgeCount(g *internal/agent/mainagent/memory.GraphDB)
agent/mainagent/memory.(*GraphDB).MergeBlocks(g *internal/agent/mainagent/memory.GraphDB, sourceText string, targetText string)
agent/mainagent/memory.(*GraphDB).MergeEntities(g *internal/agent/mainagent/memory.GraphDB, sourceName string, targetName string)
agent/mainagent/memory.(*GraphDB).MigrateLegacyMediaEntities(g *internal/agent/mainagent/memory.GraphDB, resolve internal/kernelapi.LegacyMediaResolver, blocks int, entities int, err error)
agent/mainagent/memory.(*GraphDB).NeighbourBlocks(g *internal/agent/mainagent/memory.GraphDB, startID string)
agent/mainagent/memory.(*GraphDB).Purge(g *internal/agent/mainagent/memory.GraphDB, criteria map[string]string, mode string)
agent/mainagent/memory.(*GraphDB).PutDocumentNode(g *internal/agent/mainagent/memory.GraphDB, id string, summary string)
agent/mainagent/memory.(*GraphDB).PutMemoryBlocks(g *internal/agent/mainagent/memory.GraphDB, blocks []internal/kernelapi/model.MemoryBlock)
agent/mainagent/memory.(*GraphDB).RebuildCentroid(g *internal/agent/mainagent/memory.GraphDB, fingerprint string)
agent/mainagent/memory.(*GraphDB).Recall(g *internal/agent/mainagent/memory.GraphDB, keywords []string, seedEntities []string, depth int, sessionFilter string)
agent/mainagent/memory.(*GraphDB).RecallBlocks(g *internal/agent/mainagent/memory.GraphDB, q internal/kernelapi/model.BlockRecallQuery)
agent/mainagent/memory.(*GraphDB).RecallBlocksFused(g *internal/agent/mainagent/memory.GraphDB, q internal/kernelapi/model.BlockRecallQuery, query string)
agent/mainagent/memory.(*GraphDB).RecallBlocksFusedBFS(g *internal/agent/mainagent/memory.GraphDB, q internal/kernelapi/model.BlockRecallQuery, query string, depth int)
agent/mainagent/memory.(*GraphDB).RecallBlocksGuarded(g *internal/agent/mainagent/memory.GraphDB, q internal/kernelapi/model.BlockRecallQuery, query string)
agent/mainagent/memory.(*GraphDB).RecallByScene(g *internal/agent/mainagent/memory.GraphDB, scenes []string, limit int)
agent/mainagent/memory.(*GraphDB).RecallSorted(g *internal/agent/mainagent/memory.GraphDB, keywords []string, seedEntities []string, depth int, sessionFilter string, fingerprint string, mode internal/kernelapi/model.SortMode)
agent/mainagent/memory.(*GraphDB).RecentRelations(g *internal/agent/mainagent/memory.GraphDB, limit int)
agent/mainagent/memory.(*GraphDB).SaveCentroid(g *internal/agent/mainagent/memory.GraphDB, c *internal/agent/mainagent/memory.Centroid, fingerprint string)
agent/mainagent/memory.(*GraphDB).ScenesOfRelation(g *internal/agent/mainagent/memory.GraphDB, relationID int64)
agent/mainagent/memory.(*GraphDB).SetBlockVector(g *internal/agent/mainagent/memory.GraphDB, blockID string, vec []float64, fp string)
agent/mainagent/memory.(*GraphDB).StaleBlockVectors(g *internal/agent/mainagent/memory.GraphDB, currentFP string)
agent/mainagent/memory.(*GraphDB).TagSceneDocument(g *internal/agent/mainagent/memory.GraphDB, sceneKey string, docID string)
agent/mainagent/memory.(*GraphDB).blockByTextTxLocked(g *internal/agent/mainagent/memory.GraphDB, text string)
agent/mainagent/memory.(*GraphDB).blocksByIDsLocked(g *internal/agent/mainagent/memory.GraphDB, ids []string)
agent/mainagent/memory.(*GraphDB).blocksByTextLikeTx(g *internal/agent/mainagent/memory.GraphDB, fragment string)
agent/mainagent/memory.(*GraphDB).blocksByTextTx(g *internal/agent/mainagent/memory.GraphDB, text string)
agent/mainagent/memory.(*GraphDB).cleanupOrphanedSentencesLocked(g *internal/agent/mainagent/memory.GraphDB)
agent/mainagent/memory.(*GraphDB).commit(g *internal/agent/mainagent/memory.GraphDB, triples []internal/kernelapi/model.Triple, sessionID string, turnID int, trackSentences bool)
agent/mainagent/memory.(*GraphDB).commitLocked(g *internal/agent/mainagent/memory.GraphDB, triples []internal/kernelapi/model.Triple, sessionID string, turnID int, trackSentences bool)
agent/mainagent/memory.(*GraphDB).countBlocksLocked(g *internal/agent/mainagent/memory.GraphDB)
agent/mainagent/memory.(*GraphDB).countVectoredBlocksLocked(g *internal/agent/mainagent/memory.GraphDB)
agent/mainagent/memory.(*GraphDB).createSceneLocked(g *internal/agent/mainagent/memory.GraphDB, sig internal/kernelapi/model.Situation)
agent/mainagent/memory.(*GraphDB).deleteEntityLocked(g *internal/agent/mainagent/memory.GraphDB, name string)
agent/mainagent/memory.(*GraphDB).emitAccess(g *internal/agent/mainagent/memory.GraphDB, ev internal/agent/mainagent/memory.AccessEvent)
agent/mainagent/memory.(*GraphDB).ensureCentroidSchema(g *internal/agent/mainagent/memory.GraphDB)
agent/mainagent/memory.(*GraphDB).initSchema(g *internal/agent/mainagent/memory.GraphDB)
agent/mainagent/memory.(*GraphDB).loadEmergentScenesLocked(g *internal/agent/mainagent/memory.GraphDB)
agent/mainagent/memory.(*GraphDB).markRecalled(g *internal/agent/mainagent/memory.GraphDB, ids []string)
agent/mainagent/memory.(*GraphDB).mergeBlocksLocked(g *internal/agent/mainagent/memory.GraphDB, sourceText string, targetText string)
agent/mainagent/memory.(*GraphDB).migrateRelationUnique(g *internal/agent/mainagent/memory.GraphDB, tx *database/sql.Tx)
agent/mainagent/memory.(*GraphDB).purgeStaleSceneRefsLocked(g *internal/agent/mainagent/memory.GraphDB)
agent/mainagent/memory.(*GraphDB).recallSortedLocked(g *internal/agent/mainagent/memory.GraphDB, keywords []string, seedEntities []string, depth int, sessionFilter string, fingerprint string, mode internal/kernelapi/model.SortMode)
agent/mainagent/memory.(*GraphDB).recordSituationEvidenceLocked(g *internal/agent/mainagent/memory.GraphDB, sig internal/kernelapi/model.Situation)
agent/mainagent/memory.(*GraphDB).reinforceSceneLocked(g *internal/agent/mainagent/memory.GraphDB, sceneID int64, sig internal/kernelapi/model.Situation)
agent/mainagent/memory.(*GraphDB).scheduleCentroidRebuild(g *internal/agent/mainagent/memory.GraphDB, fingerprint string)
agent/mainagent/memory.(*Indexer).BuildContextInScene(idx *internal/agent/mainagent/memory.Indexer, userInput string, scenes []string)
agent/mainagent/memory.(*Indexer).BuildToolPrompt(idx *internal/agent/mainagent/memory.Indexer)
agent/mainagent/memory.(*Indexer).DB(idx *internal/agent/mainagent/memory.Indexer)
agent/mainagent/memory.(*Indexer).FormatContext(idx *internal/agent/mainagent/memory.Indexer, ctx *internal/kernelapi/model.InjectedContext)
agent/mainagent/memory.(*Indexer).MarkRecalled(idx *internal/agent/mainagent/memory.Indexer, names []string)
agent/mainagent/memory.(*Indexer).SetDenseSpace(idx *internal/agent/mainagent/memory.Indexer, ds internal/kernelapi.MultimodalSpace)
agent/mainagent/memory.(*Indexer).Sync(idx *internal/agent/mainagent/memory.Indexer)
agent/mainagent/memory.(*Indexer).rankSceneRelationsByVector(idx *internal/agent/mainagent/memory.Indexer, query string, rels []internal/kernelapi/model.Relation)
agent/mainagent/memory.(*Indexer).syncIfStale(idx *internal/agent/mainagent/memory.Indexer)
agent/mainagent/memory.(*Indexer).vectorSearchEntities(idx *internal/agent/mainagent/memory.Indexer, query string)
agent/mainagent/memory.(*MemoryOps).CleanText(~p0 *internal/agent/mainagent/memory.MemoryOps, text string)
agent/mainagent/memory.(*MemoryOps).ExtractKeywords(~p0 *internal/agent/mainagent/memory.MemoryOps, text string)
agent/mainagent/memory.(*MemoryOps).MediaBlockID(~p0 *internal/agent/mainagent/memory.MemoryOps, mime string, data []uint8)
agent/mainagent/memory.(*MemoryOps).NewSituation(~p0 *internal/agent/mainagent/memory.MemoryOps, features []internal/kernelapi/model.SituationFeature)
agent/mainagent/memory.(*MemoryOps).ParseSortMode(~p0 *internal/agent/mainagent/memory.MemoryOps, s string)
agent/mainagent/memory.(*MemoryOps).SituationKeys(~p0 *internal/agent/mainagent/memory.MemoryOps, s internal/kernelapi/model.Situation)
agent/mainagent/memory.(*StaticEmbedder).Dim(e *internal/agent/mainagent/memory.StaticEmbedder)
agent/mainagent/memory.(*StaticEmbedder).EmbedTexts(e *internal/agent/mainagent/memory.StaticEmbedder, texts []string)
agent/mainagent/memory.(*StaticEmbedder).Loaded(e *internal/agent/mainagent/memory.StaticEmbedder)
agent/mainagent/memory.AbstainCheck(query string, blocks []internal/kernelapi/model.MemoryBlock)
agent/mainagent/memory.AbstainNotice(query string, ratio float64, matched []string)
agent/mainagent/memory.Channel(source string)
agent/mainagent/memory.ChannelScene(source string)
agent/mainagent/memory.CleanText(text string)
agent/mainagent/memory.ExtractKeywords(text string)
agent/mainagent/memory.FeatureKey(f internal/kernelapi/model.SituationFeature)
agent/mainagent/memory.FeaturesFromSceneKey(key string)
agent/mainagent/memory.FilterNoiseTriples(triples []internal/kernelapi/model.Triple)
agent/mainagent/memory.GetJieba()
agent/mainagent/memory.IsNoiseEntity(name string)
agent/mainagent/memory.IsTemplateSummaryName(name string)
agent/mainagent/memory.IsValidEntityName(name string)
agent/mainagent/memory.LegacyMediaEntityDigest(name string)
agent/mainagent/memory.MediaBlockID(mime string, data []uint8)
agent/mainagent/memory.MemoryOps.CleanText(text string)
agent/mainagent/memory.MemoryOps.ExtractKeywords(text string)
agent/mainagent/memory.MemoryOps.MediaBlockID(mime string, data []uint8)
agent/mainagent/memory.MemoryOps.NewSituation(features []internal/kernelapi/model.SituationFeature)
agent/mainagent/memory.MemoryOps.ParseSortMode(s string)
agent/mainagent/memory.MemoryOps.SituationKeys(s internal/kernelapi/model.Situation)
agent/mainagent/memory.NewCentroid(dim int)
agent/mainagent/memory.NewGraphDB(dbPath string)
agent/mainagent/memory.NewIndexer(db *internal/agent/mainagent/memory.GraphDB)
agent/mainagent/memory.NewSentenceBlock(text string, createdAt time.Time, updatedAt time.Time)
agent/mainagent/memory.NewSituation(features []internal/kernelapi/model.SituationFeature)
agent/mainagent/memory.Normalize(key string)
agent/mainagent/memory.NormalizeSceneKey(key string)
agent/mainagent/memory.ParseSortMode(s string)
agent/mainagent/memory.QuerySymbols(query string)
agent/mainagent/memory.SentenceBlockID(text string)
agent/mainagent/memory.SetJiebaDataDir(dir string)
agent/mainagent/memory.SituationEmpty(s internal/kernelapi/model.Situation)
agent/mainagent/memory.SituationKeys(s internal/kernelapi/model.Situation)
agent/mainagent/memory.SituationLabel(s internal/kernelapi/model.Situation, max int)
agent/mainagent/memory.SymbolScore(symbols []string, text string, score float64, matched []string, exact bool)
agent/mainagent/memory.TokenizeWords(text string)
agent/mainagent/memory.Tool(tool string)
agent/mainagent/memory.ToolScene(tool string)
agent/mainagent/memory.TripleBlockID(name string)
agent/mainagent/memory.WeightOf(f internal/kernelapi/model.SituationFeature)
agent/mainagent/memory.addContainsEdgeTx(tx *database/sql.Tx, sentenceBlockID string, edgeID int64, weight float64)
agent/mainagent/memory.arbitrate(db *internal/agent/mainagent/memory.GraphDB, hits []internal/kernelapi/model.BlockHit)
agent/mainagent/memory.attachBlockToLegacySentences(tx *database/sql.Tx, entityID int64, blockID string)
agent/mainagent/memory.bestSpecificRank(rank int, name string, keywords []string)
agent/mainagent/memory.blockSemanticType(b internal/kernelapi/model.MemoryBlock)
agent/mainagent/memory.buildIndexSummary(entities []internal/kernelapi/model.Entity)
agent/mainagent/memory.centerBoth(c *internal/agent/mainagent/memory.Centroid, blockVec []float64, queryVec []float64)
agent/mainagent/memory.cjkWindows(run string)
agent/mainagent/memory.columnExists(tx *database/sql.Tx, table string, column string)
agent/mainagent/memory.cosine(a []float64, b []float64)
agent/mainagent/memory.decodeVector(s string)
agent/mainagent/memory.denseCosine(a []float64, b []float64)
agent/mainagent/memory.effectiveScenes(t internal/kernelapi/model.Triple)
agent/mainagent/memory.effectiveTopK(k int)
agent/mainagent/memory.emergentScene.similarity(a internal/agent/mainagent/memory.emergentScene, b internal/agent/mainagent/memory.emergentScene)
agent/mainagent/memory.ensureRelationEdgeUniqueness(tx *database/sql.Tx)
agent/mainagent/memory.escapeLike(s string)
agent/mainagent/memory.estimateTokens(s string)
agent/mainagent/memory.frameTSArg(t time.Time)
agent/mainagent/memory.fuseCandidates(vectorHits []internal/kernelapi/model.BlockHit, allBlocks []internal/kernelapi/model.MemoryBlock, query string, w internal/agent/mainagent/memory.FusionWeights)
agent/mainagent/memory.graphNodeExists(tx *database/sql.Tx, kind string, id string)
agent/mainagent/memory.hasExactSymbol(syms []string)
agent/mainagent/memory.hasSameSentenceSibling(db *internal/agent/mainagent/memory.GraphDB, sentenceID string, excludeBlockID string)
agent/mainagent/memory.init()
agent/mainagent/memory.insertMigratedBlock(tx *database/sql.Tx, block internal/kernelapi/model.MemoryBlock)
agent/mainagent/memory.isDeprecatedDim(dim string)
agent/mainagent/memory.isNumericSymbol(s string)
agent/mainagent/memory.isTrailingParticle(r int32)
agent/mainagent/memory.l2Normalize(v []float64)
agent/mainagent/memory.map.init.0()
agent/mainagent/memory.map.init.1()
agent/mainagent/memory.map.init.2()
agent/mainagent/memory.normalizeSegment(seg string)
agent/mainagent/memory.parseFact(text string, subject string, dimension string, value string, ok bool)
agent/mainagent/memory.placeholders(n int)
agent/mainagent/memory.putBlockTx(tx *database/sql.Tx, b internal/kernelapi/model.MemoryBlock)
agent/mainagent/memory.putTripleBlocksTx(tx *database/sql.Tx, t internal/kernelapi/model.Triple, sessionID string, turnID int)
agent/mainagent/memory.sameSentenceOf(db *internal/agent/mainagent/memory.GraphDB, hits []internal/kernelapi/model.BlockHit)
agent/mainagent/memory.scanBlockRow(rows *database/sql.Rows)
agent/mainagent/memory.scanBlockRowWithRank(rows *database/sql.Rows)
agent/mainagent/memory.shortBlockDigest(d string)
agent/mainagent/memory.shortFP(fp string)
agent/mainagent/memory.situationSimilarity(sig internal/kernelapi/model.Situation, sc internal/agent/mainagent/memory.emergentScene)
agent/mainagent/memory.sortFused(out []internal/kernelapi/model.FusedHit)
agent/mainagent/memory.sortHitsByTimeThenScore(hits []internal/kernelapi/model.BlockHit)
agent/mainagent/memory.sortRecallEntities(ents []internal/kernelapi/model.Entity, rank map[int64]int, keywords []string, mode internal/kernelapi/model.SortMode)
agent/mainagent/memory.sortRecallRelations(rels []internal/kernelapi/model.Relation, mode internal/kernelapi/model.SortMode)
agent/mainagent/memory.supersedes(earlier internal/agent/mainagent/memory.blockFact, later internal/agent/mainagent/memory.blockFact)
agent/mainagent/memory.supersedesSentence(earlier string, later string)
agent/mainagent/memory.tagSceneRefTx(tx *database/sql.Tx, sceneKey string, kind string, id int64, textID string, weight float64)
agent/mainagent/memory.tagSceneTripleTx(tx *database/sql.Tx, sceneKey string, srcBlockID string, dstBlockID string, edgeID int64, weight float64)
agent/mainagent/memory.truncateRunes(s string, max int)
agent/mainagent/memory.validBlockModality(modality internal/kernelapi/model.BlockModality)
agent/mainagent/memory.validEntityName(name string)
agent/mainagent/memory.validGraphNodeKind(kind string)
agent/mainagent/memory/distill.(*Extractor).Blocks(e *internal/agent/mainagent/memory/distill.Extractor, ctx context.Context, record string)
agent/mainagent/memory/distill.(*Extractor).Split(e *internal/agent/mainagent/memory/distill.Extractor, ctx context.Context, record string)
agent/mainagent/memory/distill.(*Extractor).deriveSubjects(e *internal/agent/mainagent/memory/distill.Extractor, record string)
agent/mainagent/memory/distill.BlockID(sentence string, subject string, dimension string, value string)
agent/mainagent/memory/distill.DeriveSubjects(record string)
agent/mainagent/memory/distill.FieldBlock.ToMemoryBlock(f internal/agent/mainagent/memory/distill.FieldBlock, sentence string)
agent/mainagent/memory/distill.NewExtractor(gen pkg/generation.Provider, subjectFrom func(string))
agent/mainagent/memory/distill.NormalizeDimension(name string)
agent/mainagent/memory/distill.SentenceBlock(sentence string)
agent/mainagent/memory/distill.WritePayload(ctx context.Context, g *internal/agent/mainagent/memory.GraphDB, payload *internal/agent/mainagent/memory/distill.BlockPayload, embed func(string))
agent/mainagent/memory/distill.containsAnyRune(haystack []int32, needles []string)
agent/mainagent/memory/distill.defaultSubject(record string)
agent/mainagent/memory/distill.deriveAttributeSubject(runes []int32)
agent/mainagent/memory/distill.deriveControlledSubject(runes []int32)
agent/mainagent/memory/distill.deriveMultiSubject(runes []int32)
agent/mainagent/memory/distill.indexOfAnyRune(haystack []int32, needles []string)
agent/mainagent/memory/distill.indexOfRunes(haystack []int32, needle []int32)
agent/mainagent/memory/distill.init()
agent/mainagent/memory/distill.isCrossWordTailMatch(name string, alias string)
agent/mainagent/memory/distill.isDigit(r int32)
agent/mainagent/memory/distill.map.init.0()
agent/mainagent/memory/distill.map.init.1()
agent/mainagent/memory/distill.matchedHead(seg []int32, heads []string)
agent/mainagent/memory/distill.parseFields(text string)
agent/mainagent/memory/pipeline.(*Distiller).Append(d *internal/agent/mainagent/memory/pipeline.Distiller, sessionID string, role string, content string)
agent/mainagent/memory/pipeline.(*Distiller).Pause(d *internal/agent/mainagent/memory/pipeline.Distiller)
agent/mainagent/memory/pipeline.(*Distiller).Resume(d *internal/agent/mainagent/memory/pipeline.Distiller)
agent/mainagent/memory/pipeline.(*Distiller).SetEmbedder(d *internal/agent/mainagent/memory/pipeline.Distiller, ev internal/nlp.Vectorizer)
agent/mainagent/memory/pipeline.(*Distiller).SetSplitter(d *internal/agent/mainagent/memory/pipeline.Distiller, s internal/agent/mainagent/memory/pipeline.RecordSplitter)
agent/mainagent/memory/pipeline.(*Distiller).Start(d *internal/agent/mainagent/memory/pipeline.Distiller)
agent/mainagent/memory/pipeline.(*Distiller).Stats(d *internal/agent/mainagent/memory/pipeline.Distiller)
agent/mainagent/memory/pipeline.(*Distiller).Stop(d *internal/agent/mainagent/memory/pipeline.Distiller)
agent/mainagent/memory/pipeline.(*Distiller).cleanupRawFiles(d *internal/agent/mainagent/memory/pipeline.Distiller)
agent/mainagent/memory/pipeline.(*Distiller).distillBatch(d *internal/agent/mainagent/memory/pipeline.Distiller, batch []internal/agent/mainagent/memory/pipeline.RawRecord)
agent/mainagent/memory/pipeline.(*Distiller).distillLoop(d *internal/agent/mainagent/memory/pipeline.Distiller)
agent/mainagent/memory/pipeline.(*Distiller).distillOnce(d *internal/agent/mainagent/memory/pipeline.Distiller)
agent/mainagent/memory/pipeline.(*Distiller).extractTriples(d *internal/agent/mainagent/memory/pipeline.Distiller, userContent string, assistantContent string)
agent/mainagent/memory/pipeline.(*Distiller).flush(d *internal/agent/mainagent/memory/pipeline.Distiller)
agent/mainagent/memory/pipeline.(*Distiller).flushLocked(d *internal/agent/mainagent/memory/pipeline.Distiller)
agent/mainagent/memory/pipeline.(*Distiller).isPaused(d *internal/agent/mainagent/memory/pipeline.Distiller)
agent/mainagent/memory/pipeline.(*Distiller).loadExisting(d *internal/agent/mainagent/memory/pipeline.Distiller)
agent/mainagent/memory/pipeline.(*Distiller).removeRawRecords(d *internal/agent/mainagent/memory/pipeline.Distiller, batch []internal/agent/mainagent/memory/pipeline.RawRecord)
agent/mainagent/memory/pipeline.(*Distiller).waitNotPaused(d *internal/agent/mainagent/memory/pipeline.Distiller)
agent/mainagent/memory/pipeline.(*Distiller).writeBlocks(d *internal/agent/mainagent/memory/pipeline.Distiller, bs internal/agent/mainagent/memory/pipeline.BlockSplitter, userContent string, assistantContent string)
agent/mainagent/memory/pipeline.NewDistiller(db *internal/agent/mainagent/memory.GraphDB, dataDir string, cfg internal/agent/mainagent/memory/pipeline.DistillerConfig)
agent/mainagent/memory/pipeline.extractKeyTriples(userContent string, assistantContent string, embedder internal/nlp.Vectorizer)
agent/mainagent/memory/pipeline.memoryTripleOf(t internal/nlp.Triple)
agent/mainagent/memory/pipeline.rawKey(session string, role string, content string, ts int64)
agent/mainagent/memory/pipeline.splitLine(line string)
agent/mainagent/memory/pipeline.splitSentences(text string)
agent/mainagent/memory/pipeline.writeFileAtomic(path string, data []uint8)
agent/mainagent/memory/social.(*SocialStore).AddRelation(s *internal/agent/mainagent/memory/social.SocialStore, personA string, relation string, personB string)
agent/mainagent/memory/social.(*SocialStore).GetNetwork(s *internal/agent/mainagent/memory/social.SocialStore, name string, depth int)
agent/mainagent/memory/social.(*SocialStore).GetPerson(s *internal/agent/mainagent/memory/social.SocialStore, name string)
agent/mainagent/memory/social.(*SocialStore).GetTrait(s *internal/agent/mainagent/memory/social.SocialStore, name string, trait string)
agent/mainagent/memory/social.(*SocialStore).ListPersons(s *internal/agent/mainagent/memory/social.SocialStore)
agent/mainagent/memory/social.(*SocialStore).SetTrait(s *internal/agent/mainagent/memory/social.SocialStore, name string, trait string, value string)
agent/mainagent/memory/social.New(db *internal/agent/mainagent/memory.GraphDB)
agent/mainagent/sched.(*Level).String(l *internal/agent/mainagent/sched.Level)
agent/mainagent/sched.(*Scheduler).AllocateIDLocked(s *internal/agent/mainagent/sched.Scheduler, t *internal/agent/mainagent/sched.Task)
agent/mainagent/sched.(*Scheduler).CanSuspend(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).ClearBackpressure(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).ConsumeCancel(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).Done(s *internal/agent/mainagent/sched.Scheduler, t *internal/agent/mainagent/sched.Task)
agent/mainagent/sched.(*Scheduler).DrainQueuedEvents(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).Enqueue(s *internal/agent/mainagent/sched.Scheduler, t *internal/agent/mainagent/sched.Task)
agent/mainagent/sched.(*Scheduler).EnqueueInterruptLocked(s *internal/agent/mainagent/sched.Scheduler, t *internal/agent/mainagent/sched.Task)
agent/mainagent/sched.(*Scheduler).Executed(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).HasRoom(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).HighestInterruptLocked(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).InstallImmediateLocked(s *internal/agent/mainagent/sched.Scheduler, t *internal/agent/mainagent/sched.Task)
agent/mainagent/sched.(*Scheduler).InterruptCountLocked(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).MaxQueue(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).NextInterruptSelection(s *internal/agent/mainagent/sched.Scheduler, task *internal/agent/mainagent/sched.Task, frame internal/agent/mainagent/sched.Suspended, sel internal/agent/mainagent/sched.NextSelection, ok bool)
agent/mainagent/sched.(*Scheduler).NextRef(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).NoteBackpressure(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).NoteResumed(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).NotifyStackLocked(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).PopInterruptLocked(s *internal/agent/mainagent/sched.Scheduler, lv internal/agent/mainagent/sched.Level)
agent/mainagent/sched.(*Scheduler).PopSuspendLocked(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).PreemptGrantedFor(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).RearmPending(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).RegisterInterrupt(s *internal/agent/mainagent/sched.Scheduler, t *internal/agent/mainagent/sched.Task)
agent/mainagent/sched.(*Scheduler).RequeueFront(s *internal/agent/mainagent/sched.Scheduler, cands []internal/agent/mainagent/sched.OffloadCandidate)
agent/mainagent/sched.(*Scheduler).RestoreTopLocked(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).RunningFor(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).RunningTask(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).SetCritical(s *internal/agent/mainagent/sched.Scheduler, v bool)
agent/mainagent/sched.(*Scheduler).SetImmediateLocked(s *internal/agent/mainagent/sched.Scheduler, t *internal/agent/mainagent/sched.Task)
agent/mainagent/sched.(*Scheduler).SignalWake(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).Snapshot(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).StackTopLocked(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).Suspend(s *internal/agent/mainagent/sched.Scheduler, t *internal/agent/mainagent/sched.Task, f internal/agent/mainagent/sched.Suspended)
agent/mainagent/sched.(*Scheduler).SuspendDepth(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).TakeQueuedInputs(s *internal/agent/mainagent/sched.Scheduler, min int)
agent/mainagent/sched.(*Scheduler).TakeStop(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*Scheduler).Wake(s *internal/agent/mainagent/sched.Scheduler)
agent/mainagent/sched.(*SchedulerStats).bumpInterruptLevel(st *internal/agent/mainagent/sched.SchedulerStats, dst *[]uint64, lv internal/agent/mainagent/sched.Level)
agent/mainagent/sched.(*TaskClass).String(c *internal/agent/mainagent/sched.TaskClass)
agent/mainagent/sched.(*TaskKind).String(k *internal/agent/mainagent/sched.TaskKind)
agent/mainagent/sched.DescribeTask(t *internal/agent/mainagent/sched.Task)
agent/mainagent/sched.IsKernelNotice(evt *internal/agent/io.InputEvent)
agent/mainagent/sched.Level.String(l internal/agent/mainagent/sched.Level)
agent/mainagent/sched.New(maxQueue int)
agent/mainagent/sched.NewInputTask(evt *internal/agent/io.InputEvent)
agent/mainagent/sched.NewKernelInterruptTaskAt(evt *internal/agent/io.InputEvent, level internal/agent/mainagent/sched.Level)
agent/mainagent/sched.NewSelfTask(msg internal/agent/mainagent/sched.SelfInputMsg)
agent/mainagent/sched.SourceOf(t *internal/agent/mainagent/sched.Task, f internal/agent/mainagent/sched.Suspended, eventOf internal/agent/mainagent/sched.EventOf)
agent/mainagent/sched.TaskClass.String(c internal/agent/mainagent/sched.TaskClass)
agent/mainagent/sched.TaskKind.String(k internal/agent/mainagent/sched.TaskKind)
agent/mainagent/sched.canPreempt(incoming *internal/agent/mainagent/sched.Task, running *internal/agent/mainagent/sched.Task)
agent/mainagent/sched.effectiveLevel(t *internal/agent/mainagent/sched.Task)
agent/mainagent/services.(*Services).initDocStore(s *internal/agent/mainagent/services.Services, d internal/agent/mainagent/services.Deps)
agent/mainagent/services.(*Services).initMemory(s *internal/agent/mainagent/services.Services, d internal/agent/mainagent/services.Deps)
agent/mainagent/services.(*Services).initTextMemory(s *internal/agent/mainagent/services.Services, d internal/agent/mainagent/services.Deps)
agent/mainagent/services.(*Services).quiesce(s *internal/agent/mainagent/services.Services, name string, pause func(), resume func())
agent/mainagent/services.Install(d internal/agent/mainagent/services.Deps)
agent/mainagent/services.initDistillSplitter(cfgReg internal/kernelapi.ConfigStore)
agent/mainagent/textmem.(*Memory).Append(m *internal/agent/mainagent/textmem.Memory, evt internal/kernelapi/model.TextEvent)
agent/mainagent/textmem.(*Memory).FileCount(m *internal/agent/mainagent/textmem.Memory)
agent/mainagent/textmem.(*Memory).PurgeByFilter(m *internal/agent/mainagent/textmem.Memory, filter func(internal/kernelapi/model.TextEvent))
agent/mainagent/textmem.(*Memory).ReplaceByFilter(m *internal/agent/mainagent/textmem.Memory, filter func(internal/kernelapi/model.TextEvent), replace func(internal/kernelapi/model.TextEvent))
agent/mainagent/textmem.(*Memory).Start(m *internal/agent/mainagent/textmem.Memory)
agent/mainagent/textmem.(*Memory).Stats(m *internal/agent/mainagent/textmem.Memory)
agent/mainagent/textmem.(*Memory).Stop(m *internal/agent/mainagent/textmem.Memory)
agent/mainagent/textmem.(*Memory).Stop-fm()
agent/mainagent/textmem.(*Memory).isPaused(m *internal/agent/mainagent/textmem.Memory)
agent/mainagent/textmem.(*Memory).listFiles(m *internal/agent/mainagent/textmem.Memory)
agent/mainagent/textmem.(*Memory).needRotate(m *internal/agent/mainagent/textmem.Memory)
agent/mainagent/textmem.(*Memory).openCurrent(m *internal/agent/mainagent/textmem.Memory)
agent/mainagent/textmem.(*Memory).purgeFile(m *internal/agent/mainagent/textmem.Memory, path string, filter func(internal/kernelapi/model.TextEvent), kept []internal/kernelapi/model.TextEvent, removed int, err error)
agent/mainagent/textmem.(*Memory).replaceFile(m *internal/agent/mainagent/textmem.Memory, path string, filter func(internal/kernelapi/model.TextEvent), replace func(internal/kernelapi/model.TextEvent), events []internal/kernelapi/model.TextEvent, replaced int, err error)
agent/mainagent/textmem.(*Memory).rewriteFile(m *internal/agent/mainagent/textmem.Memory, path string, events []internal/kernelapi/model.TextEvent)
agent/mainagent/textmem.(*Memory).rotateLocked(m *internal/agent/mainagent/textmem.Memory)
agent/mainagent/textmem.(*Memory).rotationLoop(m *internal/agent/mainagent/textmem.Memory)
agent/mainagent/textmem.New(dir string, opts []internal/agent/mainagent/textmem.Option)
```


---

## 设备与通道 io

### 结构体

**`internal/agent/io.ChannelInfo`** size=72

```text
   0  Name                     string
  16  Type                     internal/agent/io.DeviceType
  24  Description              string
  40  Tools                    []internal/agent/io.ToolDef
  64  OutputCaps               internal/agent/io.OutputCapability
```

**`internal/agent/io.ChannelRegistry`** size=56

```text
   0  mu                       sync.RWMutex
  24  channels                 map[string]internal/agent/io.InputChannel
  32  stash                    map[string][]*internal/agent/io.InputEvent
  40  outputTargets            map[string]internal/agent/io.OutputTarget
  48  onChange                 func()
```

**`internal/agent/io.IOManager`** size=120

```text
   0  mu                       sync.RWMutex
  24  devices                  map[string]internal/agent/io.Device
  32  inputCh                  chan
  40  outputCh                 chan
  48  outputOnce               sync.Once
  64  nextReqID                int64
  72  channelReg               *internal/agent/io.ChannelRegistry
  80  parent                   *internal/agent/io.IOManager
  88  priorityClamp            func(string,
  96  inputRouter              internal/agent/io.InputRouter
 104  toolBlocksMu             sync.Mutex
 112  toolPendingBlocks        map[string][]interface
```

**`internal/agent/io.IOView`** size=56

```text
   0  real                     *internal/agent/io.IOManager
   8  agentID                  string
  24  seeAll                   bool
  32  allowed                  []string
```

**`internal/agent/io.InputChannel`** size=160

```text
   0  Name                     string
  16  Plugin                   string
  32  Owner                    string
  48  Orphaned                 bool
  56  Capacity                 int
  64  Output                   string
  80  Def                      sdk:sdk.ChannelDef
 152  Capabilities             internal/agent/io.OutputCapability
```

**`internal/agent/io.InputEvent`** size=80

```text
   0  RequestID                string
  16  Source                   string
  32  Type                     string
  48  Payload                  map[string]interface
  56  ResponseCh               chan<-
  64  OutputChannel            string
```

**`internal/agent/io.OutputEvent`** size=80

```text
   0  RequestID                string
  16  Target                   string
  32  Type                     string
  48  Payload                  map[string]interface
  56  Done                     bool
  64  OutputChannel            string
```

**`internal/agent/io.OutputTarget`** size=32

```text
   0  AgentID                  string
  16  InputCh                  string
```

**`internal/agent/io.ToolDef`** size=56

```text
   0  Name                     string
  16  Description              string
  32  Parameters               map[string]interface
  40  Handler                  internal/agent/io.ToolHandler
  48  ParallelSafe             bool
  49  Serial                   bool
```

**`internal/agent/io.nameDevice·1`** size=32

```text
   0  name                     string
  16  dev                      internal/agent/io.Device
```

### 函数与方法

```text
agent/io.(*ChannelRegistry).Assign(r *internal/agent/io.ChannelRegistry, name string, agentID string, capacity int)
agent/io.(*ChannelRegistry).AssignAndDrainStash(r *internal/agent/io.ChannelRegistry, name string, agentID string, capacity int)
agent/io.(*ChannelRegistry).AssignWithCapability(r *internal/agent/io.ChannelRegistry, name string, agentID string, capacity int, cap internal/agent/io.OutputCapability, agentCap internal/agent/io.OutputCapability)
agent/io.(*ChannelRegistry).List(r *internal/agent/io.ChannelRegistry)
agent/io.(*ChannelRegistry).ListByOwner(r *internal/agent/io.ChannelRegistry, agentID string)
agent/io.(*ChannelRegistry).Lookup(r *internal/agent/io.ChannelRegistry, name string)
agent/io.(*ChannelRegistry).Orphan(r *internal/agent/io.ChannelRegistry, name string)
agent/io.(*ChannelRegistry).Register(r *internal/agent/io.ChannelRegistry, ch internal/agent/io.InputChannel)
agent/io.(*ChannelRegistry).ResolveOutputTarget(r *internal/agent/io.ChannelRegistry, output string)
agent/io.(*ChannelRegistry).SetOnChange(r *internal/agent/io.ChannelRegistry, fn func())
agent/io.(*ChannelRegistry).Stash(r *internal/agent/io.ChannelRegistry, channel string, events []*internal/agent/io.InputEvent)
agent/io.(*ChannelRegistry).TakeStash(r *internal/agent/io.ChannelRegistry, channel string)
agent/io.(*ChannelRegistry).Unregister(r *internal/agent/io.ChannelRegistry, name string)
agent/io.(*ChannelRegistry).fireOnChange(r *internal/agent/io.ChannelRegistry)
agent/io.(*IOManager).ChannelRegistry(m *internal/agent/io.IOManager)
agent/io.(*IOManager).ConsumeToolBlocks(m *internal/agent/io.IOManager)
agent/io.(*IOManager).ConsumeToolBlocksFor(m *internal/agent/io.IOManager, callID string)
agent/io.(*IOManager).DeliverRouted(m *internal/agent/io.IOManager, evt *internal/agent/io.InputEvent)
agent/io.(*IOManager).DeviceOfTool(m *internal/agent/io.IOManager, name string)
agent/io.(*IOManager).EmitOutputTo(m *internal/agent/io.IOManager, target string, outputChannel string, outputType string, payload map[string]interface)
agent/io.(*IOManager).ExecuteTool(m *internal/agent/io.IOManager, name string, args map[string]interface, ret interface, err error)
agent/io.(*IOManager).ExecuteToolCtx(m *internal/agent/io.IOManager, ctx context.Context, name string, args map[string]interface, ret interface, err error)
agent/io.(*IOManager).GetAllTools(m *internal/agent/io.IOManager)
agent/io.(*IOManager).GetChannelCapabilities(m *internal/agent/io.IOManager, channel string)
agent/io.(*IOManager).GetDevice(m *internal/agent/io.IOManager, name string)
agent/io.(*IOManager).GetInputChannelDef(m *internal/agent/io.IOManager, name string)
agent/io.(*IOManager).InjectInputMediaOpts(m *internal/agent/io.IOManager, source string, outputChannel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
agent/io.(*IOManager).InjectInputMediaSyncOpts(m *internal/agent/io.IOManager, source string, outputChannel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
agent/io.(*IOManager).InjectInputSyncTo(m *internal/agent/io.IOManager, source string, outputChannel string, eventType string, payload map[string]interface)
agent/io.(*IOManager).InjectInputSyncToOpts(m *internal/agent/io.IOManager, source string, outputChannel string, eventType string, payload map[string]interface, opts sdk:sdk.InjectOptions)
agent/io.(*IOManager).InjectInputTo(m *internal/agent/io.IOManager, source string, outputChannel string, eventType string, payload map[string]interface)
agent/io.(*IOManager).InjectInputToOpts(m *internal/agent/io.IOManager, source string, outputChannel string, eventType string, payload map[string]interface, opts sdk:sdk.InjectOptions)
agent/io.(*IOManager).InjectInterrupt(m *internal/agent/io.IOManager, source string, channel string, payload map[string]interface)
agent/io.(*IOManager).InjectInterruptMediaOpts(m *internal/agent/io.IOManager, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
agent/io.(*IOManager).InjectInterruptOpts(m *internal/agent/io.IOManager, source string, channel string, payload map[string]interface, opts sdk:sdk.InjectOptions)
agent/io.(*IOManager).InjectInterruptTextOpts(m *internal/agent/io.IOManager, source string, channel string, text string, opts sdk:sdk.InjectOptions)
agent/io.(*IOManager).InjectTextOpts(m *internal/agent/io.IOManager, source string, channel string, text string, opts sdk:sdk.InjectOptions)
agent/io.(*IOManager).InputChan(m *internal/agent/io.IOManager)
agent/io.(*IOManager).InputChannels(m *internal/agent/io.IOManager)
agent/io.(*IOManager).ListChannels(m *internal/agent/io.IOManager)
agent/io.(*IOManager).LookupInputChannel(m *internal/agent/io.IOManager, name string)
agent/io.(*IOManager).OutputChan(m *internal/agent/io.IOManager)
agent/io.(*IOManager).RegisterDevice(m *internal/agent/io.IOManager, dev internal/agent/io.Device)
agent/io.(*IOManager).RegisterInputChannelFrom(m *internal/agent/io.IOManager, plugin string, name string, def sdk:sdk.ChannelDef)
agent/io.(*IOManager).SetChannelRegistry(m *internal/agent/io.IOManager, r *internal/agent/io.ChannelRegistry)
agent/io.(*IOManager).SetInputRouter(m *internal/agent/io.IOManager, r internal/agent/io.InputRouter)
agent/io.(*IOManager).SetParentIO(m *internal/agent/io.IOManager, p *internal/agent/io.IOManager)
agent/io.(*IOManager).SetPriorityClamp(m *internal/agent/io.IOManager, fn func(string,)
agent/io.(*IOManager).SetToolBlocks(m *internal/agent/io.IOManager, blocks []interface)
agent/io.(*IOManager).SetToolBlocksFor(m *internal/agent/io.IOManager, callID string, blocks []interface)
agent/io.(*IOManager).StartOutputDispatch(m *internal/agent/io.IOManager, stop <-chan)
agent/io.(*IOManager).ToolDefOf(m *internal/agent/io.IOManager, name string)
agent/io.(*IOManager).UnregisterDevice(m *internal/agent/io.IOManager, name string)
agent/io.(*IOManager).UnregisterInputChannel(m *internal/agent/io.IOManager, name string)
agent/io.(*IOManager).VirtualIO(m *internal/agent/io.IOManager, agentID string, seeAll bool, allowedOutputs []string)
agent/io.(*IOManager).clampInterruptPriority(m *internal/agent/io.IOManager, source string, payload map[string]interface)
agent/io.(*IOManager).deliverInput(m *internal/agent/io.IOManager, evt *internal/agent/io.InputEvent)
agent/io.(*IOManager).dispatchOutput(m *internal/agent/io.IOManager, evt *internal/agent/io.OutputEvent)
agent/io.(*IOManager).lookupDevice(m *internal/agent/io.IOManager, name string)
agent/io.(*IOManager).nextRequestID(m *internal/agent/io.IOManager)
agent/io.(*IOManager).pushLocal(m *internal/agent/io.IOManager, evt *internal/agent/io.InputEvent)
agent/io.(*IOView).InputChannels(v *internal/agent/io.IOView)
agent/io.(*IOView).ListChannels(v *internal/agent/io.IOView)
agent/io.(*IOView).OutputAllowed(v *internal/agent/io.IOView, channel string)
agent/io.(*IOView).Real(v *internal/agent/io.IOView)
agent/io.(*OutputCapability).String(c *internal/agent/io.OutputCapability)
agent/io.CapabilityByName(name string)
agent/io.CapabilityNames()
agent/io.IsReservedPayloadKey(k string)
agent/io.IsToolNotFound(err error)
agent/io.Marks.Flag(m internal/agent/io.Marks, key string)
agent/io.MarksOf(payload map[string]interface)
agent/io.NewChannelRegistry()
agent/io.NewIOManager()
agent/io.OutputCapability.String(c internal/agent/io.OutputCapability)
agent/io.OutputCapability.Supports(c internal/agent/io.OutputCapability, cap internal/agent/io.OutputCapability)
agent/io.ToolNotFound(name string)
agent/io.applyInjectOpts(payload map[string]interface, opts sdk:sdk.InjectOptions)
agent/io.bindExecCtx(ctx context.Context, args map[string]interface)
agent/io.channelPatternHit(pattern string, name string)
agent/io.init()
agent/io.map.init.0()
```


---

## SDK 面

### 结构体

**`internal/sdk.APIAdapter`** size=32

```text
   0  Name                     string
  16  Version                  string
```

**`internal/sdk.AgentStatus`** size=88

```text
   0  ID                       pkg/types.AgentID
  16  State                    pkg/types.AgentState
  24  Health                   pkg/types.HealthStatus
  32  Uptime                   time.Duration
  40  Network                  pkg/types.NetworkCheckResult
  80  TrackerStats             map[string]interface
```

**`internal/sdk.BuildStatus`** size=128

```text
   0  Version                  string
  16  Commit                   string
  32  BuildTime                string
  48  SDKCompatible            string
  64  KernelName               string
  80  SourceURL                string
  96  License                  string
 112  LicenseURL               string
```

**`internal/sdk.BuiltinToolDef`** size=72

```text
   0  Name                     string
  16  Description              string
  32  Parameters               map[string]interface
  40  ParallelSafe             bool
  41  Serial                   bool
  48  Timeout                  string
  64  NoMemory                 bool
```

**`internal/sdk.BusHandle`** size=32

```text
   0  bus                      internal/kernelapi.EventBus
  16  name                     string
```

**`internal/sdk.ChangeSet`** size=80

```text
   0  ID                       string
  16  Action                   string
  32  Timestamp                time.Time
  56  Files                    []internal/sdk.FileChange
```

**`internal/sdk.ChangeType`** size=16

```text
   0  str                      *uint8
   8  len                      int
```

**`internal/sdk.ChannelInfo`** size=120

```text
   0  Name                     string
  16  Type                     string
  32  Direction                string
  48  Ready                    bool
  56  Description              string
  72  Tools                    []string
  96  OutputCaps               int
 104  CapsText                 string
```

**`internal/sdk.CmdExecStatus`** size=88

```text
   0  Command                  string
  16  Stdout                   string
  32  Stderr                   string
  48  ExitCode                 int
  56  Status                   string
  72  Time                     string
```

**`internal/sdk.DisabledPluginInfo`** size=64

```text
   0  Name                     string
  16  DisabledAt               string
  32  DisabledBy               string
  48  Reason                   string
```

**`internal/sdk.DocumentStatus`** size=24

```text
   0  Available                bool
   8  DocCount                 int
  16  VectorCount              int
```

**`internal/sdk.FileChange`** size=104

```text
   0  Path                     string
  16  Type                     internal/sdk.ChangeType
  32  SizeBefore               int64
  40  SizeAfter                int64
  48  HashBefore               string
  64  HashAfter                string
  80  Content                  []uint8
```

**`internal/sdk.InputChannelInfo`** size=72

```text
   0  Name                     string
  16  Plugin                   string
  32  Owner                    string
  48  Capacity                 int
  56  Output                   string
```

**`internal/sdk.KernelStatus`** size=352

```text
   0  Uptime                   string
  16  StartTime                string
  32  Build                    internal/sdk.BuildStatus
 160  AgentID                  string
 176  Plugins                  []internal/sdk.PluginInfo
 200  Tools                    []sdk:sdk.ToolDef
 224  Channels                 []internal/sdk.ChannelInfo
 248  InputChannels            []internal/sdk.InputChannelInfo
 272  Sections                 map[string]encoding/json/jsontext.Value
 280  Usage                    internal/sdk.UsageStatus
```

**`internal/sdk.KnowledgeTreeOptions`** size=24

```text
   0  MaxDepth                 int
   8  IncludeItems             bool
  16  PreviewLimit             int
```

**`internal/sdk.LLMCompletionRequest`** size=112

```text
   0  Model                    string
  16  Messages                 []internal/sdk.LLMMessage
  40  Temperature              float64
  48  MaxTokens                int
  56  Stream                   bool
  64  Tools                    []interface
  88  ToolChoice               interface
 104  DisableThinking          bool
```

**`internal/sdk.LLMCompletionResponse`** size=96

```text
   0  Content                  string
  16  ReasoningContent         string
  32  FinishReason             string
  48  TokenUsage               internal/sdk.LLMTokenUsage
  72  ToolCalls                []internal/sdk.LLMToolCall
```

**`internal/sdk.LLMContentBlock`** size=48

```text
   0  Type                     string
  16  Text                     string
  32  ImageURL                 string
```

**`internal/sdk.LLMMessage`** size=112

```text
   0  Role                     string
  16  Content                  string
  32  ReasoningContent         string
  48  ToolCallID               string
  64  ToolCalls                []internal/sdk.LLMToolCall
  88  Blocks                   []internal/sdk.LLMContentBlock
```

**`internal/sdk.LLMStatus`** size=32

```text
   0  Available                bool
   8  Provider                 string
  24  Sources                  int
```

**`internal/sdk.LLMTokenUsage`** size=24

```text
   0  Prompt                   int
   8  Completion               int
  16  Total                    int
```

**`internal/sdk.LLMToolCall`** size=40

```text
   0  ID                       string
  16  Name                     string
  32  Arguments                map[string]interface
```

**`internal/sdk.MemoryStatus`** size=32

```text
   0  Available                bool
   8  EntityCount              int
  16  RelationCount            int
  24  EntityTypes              int
```

**`internal/sdk.PluginInfo`** size=24

```text
   0  Name                     string
  16  Loaded                   bool
```

**`internal/sdk.PluginMeta`** size=32

```text
   0  NameZh                   string
  16  NameEn                   string
```

**`internal/sdk.PluginRuntimeInfo`** size=96

```text
   0  Name                     string
  16  Loaded                   bool
  17  Disabled                 bool
  18  Builtin                  bool
  24  Channel                  string
  40  PID                      int
  48  Alive                    bool
  56  CrashCount               int
  64  AutoRestart              bool
  65  AutoStart                bool
  66  RuntimeStopped           bool
  72  Tools                    []string
```

**`internal/sdk.PluginSDK`** size=320

```text
   0  PluginSDK                *sdk:sdk.PluginSDK
   8  name                     string
  24  settings                 internal/sdk.SettingsAPI
  40  know                     internal/sdk.KnowledgeAPI
  56  multimodal               internal/kernelapi.MultimodalSpace
  72  llm                      internal/sdk.LLMAPI
  88  iom                      *internal/agent/io.IOManager
  96  eventBus                 internal/kernelapi.EventBus
 112  events                   sdk:sdk.EventsAPI
 128  logger                   *log.Logger
 136  pluginMgr                internal/sdk.PluginManager
 152  status                   internal/sdk.StatusAPI
 168  supervisor               internal/sdk.SupervisorAPI
 184  adapter                  internal/sdk.AdapterAPI
 200  tracker                  internal/sdk.TrackerAPI
 216  config                   internal/sdk.ConfigAPI
 232  tool                     internal/sdk.ToolAPI
 248  selftestMu               sync.Mutex
 256  selftest                 *internal/sdk.VirtualInstance
 264  srcVisMu                 sync.RWMutex
 288  pluginMgrDeriver         internal/sdk.PluginManagerDeriver
 304  srcVis                   internal/sdk.SourceVisibility
```

**`internal/sdk.RuntimeStatus`** size=32

```text
   0  Goroutines               int
   8  MemoryMB                 int64
  16  GoVersion                string
```

**`internal/sdk.SDKConfig`** size=376

```text
   0  IOManager                *internal/agent/io.IOManager
   8  EventBus                 internal/kernelapi.EventBus
  24  SecurityRuntime          *internal/security.Runtime
  32  PromptSections           *internal/promptsec.Registry
  40  PluginManagerDeriver     internal/sdk.PluginManagerDeriver
  56  SourceVisibility         internal/sdk.SourceVisibility
  72  Multimodal               internal/kernelapi.MultimodalSpace
  88  Knowledge                internal/sdk.KnowledgeAPI
 104  LLM                      internal/sdk.LLMAPI
 120  Settings                 internal/sdk.SettingsAPI
 136  Secrets                  sdk:sdk.SecretsAPI
 152  Security                 sdk:sdk.SecurityAPI
 168  RawFiles                 sdk:sdk.RawFilesAPI
 184  RegTool                  sdk:sdk.ToolRegistrar
 192  RegStage                 sdk:sdk.StageRegistrar
 200  RegAgentType             sdk:sdk.AgentTypeRegistrar
 208  RegAgentTypeUnreg        sdk:sdk.AgentTypeUnregistrar
 216  RegAPI                   sdk:sdk.APIRegistrar
 224  RegOutput                sdk:sdk.OutputChannelRegistrar
 232  RegOutputUnreg           sdk:sdk.OutputChannelUnregistrar
 240  RegInput                 sdk:sdk.InputChannelRegistrar
 248  PluginMgr                internal/sdk.PluginManager
 264  KernelControl            sdk:sdk.KernelControlAPI
 280  Status                   internal/sdk.StatusAPI
 296  Supervisor               internal/sdk.SupervisorAPI
 312  Adapter                  internal/sdk.AdapterAPI
 328  Tracker                  internal/sdk.TrackerAPI
 344  Config                   internal/sdk.ConfigAPI
 360  Tool                     internal/sdk.ToolAPI
```

**`internal/sdk.SchedulerFrame`** size=32

```text
   0  Task                     internal/sdk.SchedulerTask
```

**`internal/sdk.SchedulerStatus`** size=248

```text
   0  Running                  *internal/sdk.SchedulerTask
   8  Immediate                *internal/sdk.SchedulerTask
  16  ReadyQueueDepth          int
  24  PendingInterrupts        int
  32  SuspendStack             int
  40  MaxSuspendDepth          int
  48  InterruptQueues          []int
  88  SuspendFrames            []internal/sdk.SchedulerFrame
 112  InterruptsByLevel        []uint64
 152  PreemptsByLevel          []uint64
 192  Enqueued                 uint64
 200  Executed                 uint64
 208  Rejected                 uint64
 216  Suspended                uint64
 224  Resumed                  uint64
 232  Preempted                uint64
 240  Backpressure             uint64
```

**`internal/sdk.SchedulerTask`** size=32

```text
   0  ID                       uint64
   8  Level                    int
  16  Kind                     string
```

**`internal/sdk.TerminalStatus`** size=88

```text
   0  ID                       string
  16  Command                  string
  32  Running                  bool
  40  Output                   string
  56  CreatedAt                string
  72  Uptime                   string
```

**`internal/sdk.UsageStatus`** size=72

```text
   0  Calls                    int64
   8  Prompt                   int64
  16  Completion               int64
  24  Total                    int64
  32  CacheRead                int64
  40  CacheMiss                int64
  48  Reasoning                int64
  56  CacheReportedCalls       int64
  64  CacheHitRate             *float64
```

**`internal/sdk.VirtualInstance`** size=48

```text
   0  Knowledge                internal/sdk.KnowledgeAPI
  16  dir                      string
  32  mu                       sync.Mutex
  40  created                  bool
```

**`internal/sdk.adapterImpl`** size=8

```text
   0  vm                       *internal/lua.VM
```

**`internal/sdk.configImpl`** size=8

```text
   0  cfg                      *pkg/types.Config
```

**`internal/sdk.eventsAPI`** size=80

```text
   0  pluginName               string
  16  bus                      internal/kernelapi.EventBus
  32  sec                      *internal/security.Runtime
  40  unsubs                   []func()
  64  unavailable              string
```

**`internal/sdk.ioAdapter`** size=8

```text
   0  iom                      *internal/agent/io.IOManager
```

**`internal/sdk.knowledgeImpl`** size=8

```text
   0  ks                       *internal/plugins/knowledge.Store
```

**`internal/sdk.llmImpl`** size=40

```text
   0  mgr                      *internal/agent/provider.ProviderManager
   8  cfgReg                   *internal/config.ConfigRegistry
  16  lua                      *internal/lua.VM
  24  baseAPIKey               string
```

**`internal/sdk.promptSectionAdapter`** size=8

```text
   0  reg                      *internal/promptsec.Registry
```

**`internal/sdk.rawFilesImpl`** size=32

```text
   0  root                     string
  16  workDir                  string
```

**`internal/sdk.secretsImpl`** size=16

```text
   0  store                    *internal/security.Store
   8  codec                    *internal/security.Codec
```

**`internal/sdk.securityImpl`** size=24

```text
   0  pluginName               string
  16  rt                       *internal/security.Runtime
```

**`internal/sdk.settingsImpl`** size=40

```text
   0  pluginName               string
  16  reg                      *internal/config.ConfigRegistry
  24  dataDir                  string
```

**`internal/sdk.toolImpl`** size=24

```text
   0  stageHost                internal/sdk.ToolSource
  16  iom                      *internal/agent/io.IOManager
```

### 函数与方法

```text
sdk.(*PluginSDK).Adapter(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).Config(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).DocMemory(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).EventBus(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).InjectInput(s *internal/sdk.PluginSDK, source string, channel string, eventType string, payload map[string]interface)
sdk.(*PluginSDK).InjectInputMediaOpts(s *internal/sdk.PluginSDK, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
sdk.(*PluginSDK).InjectInputMediaSyncOpts(s *internal/sdk.PluginSDK, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
sdk.(*PluginSDK).InjectInputSync(s *internal/sdk.PluginSDK, source string, channel string, eventType string, payload map[string]interface)
sdk.(*PluginSDK).InjectInputSyncOpts(s *internal/sdk.PluginSDK, source string, channel string, text string, opts sdk:sdk.InjectOptions)
sdk.(*PluginSDK).InjectInterrupt(s *internal/sdk.PluginSDK, source string, channel string, eventType string, payload map[string]interface)
sdk.(*PluginSDK).InjectInterruptMedia(s *internal/sdk.PluginSDK, source string, channel string, text string, blocks []sdk:sdk.ContentBlock)
sdk.(*PluginSDK).InjectInterruptMediaOpts(s *internal/sdk.PluginSDK, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
sdk.(*PluginSDK).InjectInterruptTextOpts(s *internal/sdk.PluginSDK, source string, channel string, text string, opts sdk:sdk.InjectOptions)
sdk.(*PluginSDK).InjectTextOpts(s *internal/sdk.PluginSDK, source string, channel string, text string, opts sdk:sdk.InjectOptions)
sdk.(*PluginSDK).InjectTextSync(s *internal/sdk.PluginSDK, source string, channel string, text string)
sdk.(*PluginSDK).InjectTextSyncNoMemory(s *internal/sdk.PluginSDK, source string, channel string, text string)
sdk.(*PluginSDK).Knowledge(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).LLM(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).Memory(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).Multimodal(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).PluginMgr(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).PluginMgrFor(s *internal/sdk.PluginSDK, agentID string, writable bool)
sdk.(*PluginSDK).PluginsAt(s *internal/sdk.PluginSDK, agentID string)
sdk.(*PluginSDK).Publish(s *internal/sdk.PluginSDK, evt *internal/kernelapi/model.Event)
sdk.(*PluginSDK).RegisterChannel(s *internal/sdk.PluginSDK, name string, dev internal/agent/io.Device)
sdk.(*PluginSDK).RegisterInputChannel(s *internal/sdk.PluginSDK, name string, def sdk:sdk.ChannelDef)
sdk.(*PluginSDK).RegisterOutputChannel(s *internal/sdk.PluginSDK, name string, caps int, desc string, def sdk:sdk.ChannelDef, handler sdk:sdk.ToolHandler)
sdk.(*PluginSDK).RegisterPluginAPI(s *internal/sdk.PluginSDK, name string)
sdk.(*PluginSDK).RegisterProxy(s *internal/sdk.PluginSDK, name string, def sdk:sdk.ProxyDef)
sdk.(*PluginSDK).RegisterSection(s *internal/sdk.PluginSDK, key string, provider func())
sdk.(*PluginSDK).RegisterStage(s *internal/sdk.PluginSDK, stage sdk:sdk.Stage, handler sdk:sdk.StageHandler, scope []sdk:sdk.StageScope)
sdk.(*PluginSDK).RegisterTool(s *internal/sdk.PluginSDK, name string, def sdk:sdk.ToolDef, handler sdk:sdk.ToolHandler)
sdk.(*PluginSDK).Secrets(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).Security(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).Selftest(s *internal/sdk.PluginSDK, scope string)
sdk.(*PluginSDK).SelftestReset(s *internal/sdk.PluginSDK, scope string)
sdk.(*PluginSDK).SetAutoRestart(s *internal/sdk.PluginSDK, enabled bool)
sdk.(*PluginSDK).SetToolBlocks(s *internal/sdk.PluginSDK, blocks []sdk:sdk.ContentBlock)
sdk.(*PluginSDK).Settings(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).Social(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).Status(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).Subscribe(s *internal/sdk.PluginSDK, eventType internal/kernelapi/model.EventType, handler internal/kernelapi/model.Handler)
sdk.(*PluginSDK).Supervisor(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).TextMemory(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).Tool(s *internal/sdk.PluginSDK)
sdk.(*PluginSDK).Tracker(s *internal/sdk.PluginSDK)
sdk.(*VirtualInstance).Cleanup(v *internal/sdk.VirtualInstance)
sdk.(*VirtualInstance).Reset(v *internal/sdk.VirtualInstance, scope string)
sdk.(*VirtualInstance).initLocked(v *internal/sdk.VirtualInstance)
sdk.(*adapterImpl).List(a *internal/sdk.adapterImpl)
sdk.(*adapterImpl).Load(a *internal/sdk.adapterImpl, name string, code string)
sdk.(*adapterImpl).Remove(a *internal/sdk.adapterImpl, name string)
sdk.(*configImpl).Get(c *internal/sdk.configImpl)
sdk.(*configImpl).Put(c *internal/sdk.configImpl, cfg *pkg/types.Config)
sdk.(*ioAdapter).InjectInputMediaOpts(a *internal/sdk.ioAdapter, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
sdk.(*ioAdapter).InjectInputMediaSyncOpts(a *internal/sdk.ioAdapter, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
sdk.(*ioAdapter).InjectInputSyncOpts(a *internal/sdk.ioAdapter, source string, channel string, text string, opts sdk:sdk.InjectOptions)
sdk.(*ioAdapter).InjectInterruptMedia(a *internal/sdk.ioAdapter, source string, channel string, text string, blocks []sdk:sdk.ContentBlock)
sdk.(*ioAdapter).InjectInterruptMediaOpts(a *internal/sdk.ioAdapter, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
sdk.(*ioAdapter).InjectInterruptTextOpts(a *internal/sdk.ioAdapter, source string, channel string, text string, opts sdk:sdk.InjectOptions)
sdk.(*ioAdapter).InjectTextOpts(a *internal/sdk.ioAdapter, source string, channel string, text string, opts sdk:sdk.InjectOptions)
sdk.(*ioAdapter).SetToolBlocks(a *internal/sdk.ioAdapter, blocks []sdk:sdk.ContentBlock)
sdk.(*knowledgeImpl).Add(k *internal/sdk.knowledgeImpl, name string, content string)
sdk.(*knowledgeImpl).AddWithMedia(k *internal/sdk.knowledgeImpl, name string, content string, media []internal/kernelapi/model.KnowledgeMediaRef)
sdk.(*knowledgeImpl).Categories(k *internal/sdk.knowledgeImpl)
sdk.(*knowledgeImpl).CategoryCounts(k *internal/sdk.knowledgeImpl)
sdk.(*knowledgeImpl).DenseStats(k *internal/sdk.knowledgeImpl)
sdk.(*knowledgeImpl).List(k *internal/sdk.knowledgeImpl)
sdk.(*knowledgeImpl).Remove(k *internal/sdk.knowledgeImpl, name string)
sdk.(*knowledgeImpl).Search(k *internal/sdk.knowledgeImpl, query string, topK int)
sdk.(*knowledgeImpl).SearchIn(k *internal/sdk.knowledgeImpl, query string, category string, topK int)
sdk.(*knowledgeImpl).Stats(k *internal/sdk.knowledgeImpl)
sdk.(*knowledgeImpl).Subtree(k *internal/sdk.knowledgeImpl, category string, opt internal/sdk.KnowledgeTreeOptions)
sdk.(*llmImpl).Chat(l *internal/sdk.llmImpl, ctx context.Context, req *internal/sdk.LLMCompletionRequest)
sdk.(*llmImpl).CurrentSource(l *internal/sdk.llmImpl)
sdk.(*llmImpl).ListSources(l *internal/sdk.llmImpl)
sdk.(*llmImpl).ReloadFromConfig(l *internal/sdk.llmImpl)
sdk.(*llmImpl).SetSource(l *internal/sdk.llmImpl, name string)
sdk.(*promptSectionAdapter).DeclarePromptSection(a *internal/sdk.promptSectionAdapter, s sdk:sdk.PromptSection)
sdk.(*promptSectionAdapter).RemovePromptSection(a *internal/sdk.promptSectionAdapter, section string)
sdk.(*rawFilesImpl).List(r *internal/sdk.rawFilesImpl, rel string)
sdk.(*rawFilesImpl).resolve(r *internal/sdk.rawFilesImpl, rel string)
sdk.(*secretsImpl).Available(s *internal/sdk.secretsImpl)
sdk.(*secretsImpl).Decrypt(s *internal/sdk.secretsImpl, stored string)
sdk.(*secretsImpl).Encrypt(s *internal/sdk.secretsImpl, plain []uint8)
sdk.(*secretsImpl).Fill(s *internal/sdk.secretsImpl, text string)
sdk.(*secretsImpl).Forget(s *internal/sdk.secretsImpl, alias string)
sdk.(*secretsImpl).List(s *internal/sdk.secretsImpl)
sdk.(*secretsImpl).Store(s *internal/sdk.secretsImpl, value string, note string)
sdk.(*securityImpl).DeclareProfile(s *internal/sdk.securityImpl, p sdk:sdk.SecurityProfile)
sdk.(*securityImpl).DeclareProfiles(s *internal/sdk.securityImpl, ps []sdk:sdk.SecurityProfile)
sdk.(*settingsImpl).DataDir(s *internal/sdk.settingsImpl)
sdk.(*settingsImpl).Defs(s *internal/sdk.settingsImpl, prefix string)
sdk.(*settingsImpl).DefsCore(s *internal/sdk.settingsImpl, prefix string)
sdk.(*settingsImpl).DefsPlugin(s *internal/sdk.settingsImpl, plugin string, prefix string)
sdk.(*settingsImpl).Dump(s *internal/sdk.settingsImpl)
sdk.(*settingsImpl).Get(s *internal/sdk.settingsImpl, key string)
sdk.(*settingsImpl).GetCore(s *internal/sdk.settingsImpl, key string)
sdk.(*settingsImpl).GetPlugin(s *internal/sdk.settingsImpl, plugin string, key string)
sdk.(*settingsImpl).GetSecret(s *internal/sdk.settingsImpl, key string)
sdk.(*settingsImpl).IsSecret(s *internal/sdk.settingsImpl, key string)
sdk.(*settingsImpl).List(s *internal/sdk.settingsImpl, prefix string)
sdk.(*settingsImpl).ListCore(s *internal/sdk.settingsImpl, prefix string)
sdk.(*settingsImpl).ListPlugin(s *internal/sdk.settingsImpl, plugin string, prefix string)
sdk.(*settingsImpl).Plugins(s *internal/sdk.settingsImpl)
sdk.(*settingsImpl).RegisterDef(s *internal/sdk.settingsImpl, def sdk:sdk.ConfigDef)
sdk.(*settingsImpl).Remove(s *internal/sdk.settingsImpl, key string)
sdk.(*settingsImpl).RemoveCore(s *internal/sdk.settingsImpl, key string)
sdk.(*settingsImpl).RemovePlugin(s *internal/sdk.settingsImpl, plugin string, key string)
sdk.(*settingsImpl).Set(s *internal/sdk.settingsImpl, key string, value interface)
sdk.(*settingsImpl).SetCore(s *internal/sdk.settingsImpl, key string, value interface)
sdk.(*settingsImpl).SetDataDir(s *internal/sdk.settingsImpl, dir string)
sdk.(*settingsImpl).SetPlugin(s *internal/sdk.settingsImpl, plugin string, key string, value interface)
sdk.(*settingsImpl).SetSecret(s *internal/sdk.settingsImpl, key string, value interface)
sdk.(*toolImpl).ExecuteTool(t *internal/sdk.toolImpl, name string, args map[string]interface)
sdk.(*toolImpl).GetAllTools(t *internal/sdk.toolImpl)
sdk.(*toolImpl).GetToolDefs(t *internal/sdk.toolImpl)
sdk.(*toolImpl).ToolDefByName(t *internal/sdk.toolImpl, name string)
sdk.BuiltinProxyDefs()
sdk.BuiltinProxyVersion()
sdk.BuiltinToolDef.ConcurrencySafe(d internal/sdk.BuiltinToolDef)
sdk.BuiltinToolDef.ToSchema(d internal/sdk.BuiltinToolDef)
sdk.BusHandle.Subscribe(h internal/sdk.BusHandle, eventType internal/kernelapi/model.EventType, handler internal/kernelapi/model.Handler)
sdk.CallerAgent(args map[string]interface)
sdk.ClearBuiltinProxyDefs(plugin string)
sdk.ClearKnowledgeProvider()
sdk.CollectPluginStatusSections()
sdk.EffectiveProxyAuth(auth string)
sdk.New(name string, cfg internal/sdk.SDKConfig)
sdk.NewAdapter(vm *internal/lua.VM)
sdk.NewConfig(cfg *pkg/types.Config)
sdk.NewKnowledge(ks *internal/plugins/knowledge.Store)
sdk.NewLLM(mgr *internal/agent/provider.ProviderManager, cfgReg *internal/config.ConfigRegistry, lua *internal/lua.VM, baseAPIKey string)
sdk.NewRawFilesAPI(pluginDir string)
sdk.NewSecretsAPI(store *internal/security.Store, codec *internal/security.Codec)
sdk.NewSecurityAPI(pluginName string, rt *internal/security.Runtime)
sdk.NewSettings(name string, reg *internal/config.ConfigRegistry)
sdk.NewTool(sh internal/sdk.ToolSource, iom *internal/agent/io.IOManager)
sdk.NewVirtualInstance(scope string)
sdk.NormalizeProxyHost(plugin string)
sdk.PluginSDK.DocMemory(s internal/sdk.PluginSDK)
sdk.PluginSDK.InjectInputMediaOpts(s internal/sdk.PluginSDK, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
sdk.PluginSDK.InjectInputMediaSyncOpts(s internal/sdk.PluginSDK, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
sdk.PluginSDK.InjectInputSyncOpts(s internal/sdk.PluginSDK, source string, channel string, text string, opts sdk:sdk.InjectOptions)
sdk.PluginSDK.InjectInterruptMedia(s internal/sdk.PluginSDK, source string, channel string, text string, blocks []sdk:sdk.ContentBlock)
sdk.PluginSDK.InjectInterruptMediaOpts(s internal/sdk.PluginSDK, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
sdk.PluginSDK.InjectInterruptTextOpts(s internal/sdk.PluginSDK, source string, channel string, text string, opts sdk:sdk.InjectOptions)
sdk.PluginSDK.InjectTextOpts(s internal/sdk.PluginSDK, source string, channel string, text string, opts sdk:sdk.InjectOptions)
sdk.PluginSDK.Memory(s internal/sdk.PluginSDK)
sdk.PluginSDK.RegisterInputChannel(s internal/sdk.PluginSDK, name string, def sdk:sdk.ChannelDef)
sdk.PluginSDK.RegisterOutputChannel(s internal/sdk.PluginSDK, name string, caps int, desc string, def sdk:sdk.ChannelDef, handler sdk:sdk.ToolHandler)
sdk.PluginSDK.RegisterPluginAPI(s internal/sdk.PluginSDK, name string)
sdk.PluginSDK.RegisterProxy(s internal/sdk.PluginSDK, name string, def sdk:sdk.ProxyDef)
sdk.PluginSDK.RegisterStage(s internal/sdk.PluginSDK, stage sdk:sdk.Stage, handler sdk:sdk.StageHandler, scope []sdk:sdk.StageScope)
sdk.PluginSDK.RegisterTool(s internal/sdk.PluginSDK, name string, def sdk:sdk.ToolDef, handler sdk:sdk.ToolHandler)
sdk.PluginSDK.Secrets(s internal/sdk.PluginSDK)
sdk.PluginSDK.Security(s internal/sdk.PluginSDK)
sdk.PluginSDK.SetAutoRestart(s internal/sdk.PluginSDK, enabled bool)
sdk.PluginSDK.Social(s internal/sdk.PluginSDK)
sdk.PluginSDK.TextMemory(s internal/sdk.PluginSDK)
sdk.RegisterBuiltinProxy(plugin string, name string, d sdk:sdk.ProxyDef)
sdk.RegisterStatusSection(key string, provider func())
sdk.SetBuiltinProvider(p internal/sdk.BuiltinProvider)
sdk.SetDeviceAuthQuery(fn func(string))
sdk.SetKnowledgeProvider(k internal/sdk.KnowledgeAPI)
sdk.ValidateProxyDef(d sdk:sdk.ProxyDef)
sdk.builtinDefs()
sdk.builtinExec(name string, args map[string]interface)
sdk.coreKey(key string)
sdk.dirNames(entries []io/fs.DirEntry)
sdk.hasBuiltin(name string)
sdk.init()
sdk.ioAdapter.InjectInputMediaOpts(a internal/sdk.ioAdapter, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
sdk.ioAdapter.InjectInputMediaSyncOpts(a internal/sdk.ioAdapter, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
sdk.ioAdapter.InjectInputSyncOpts(a internal/sdk.ioAdapter, source string, channel string, text string, opts sdk:sdk.InjectOptions)
sdk.ioAdapter.InjectInterruptMedia(a internal/sdk.ioAdapter, source string, channel string, text string, blocks []sdk:sdk.ContentBlock)
sdk.ioAdapter.InjectInterruptMediaOpts(a internal/sdk.ioAdapter, source string, channel string, text string, blocks []sdk:sdk.ContentBlock, opts sdk:sdk.InjectOptions)
sdk.ioAdapter.InjectInterruptTextOpts(a internal/sdk.ioAdapter, source string, channel string, text string, opts sdk:sdk.InjectOptions)
sdk.ioAdapter.InjectTextOpts(a internal/sdk.ioAdapter, source string, channel string, text string, opts sdk:sdk.InjectOptions)
sdk.ioAdapter.SetToolBlocks(a internal/sdk.ioAdapter, blocks []sdk:sdk.ContentBlock)
sdk.mapDefs(defs []*internal/config.ConfigDef)
sdk.newBaseDir(scope string)
sdk.newEventsAPI(pluginName string, bus internal/kernelapi.EventBus, rt *internal/security.Runtime)
sdk.promptSectionAdapter.DeclarePromptSection(a internal/sdk.promptSectionAdapter, s sdk:sdk.PromptSection)
sdk.promptSectionAdapter.RemovePromptSection(a internal/sdk.promptSectionAdapter, section string)
sdk.stringifyDefault(v interface)
```
