[**中文**](../zh/ARCHITECTURE.md) | English

# HologramAgent Architecture

> This document ships with the kernel and describes the current code (kernel 1.4.0 /
> SDK 1.4.0). For developer-oriented solidified facts and verification commands, see the
> repository root `ARCHITECTURE.md`; design intent and historical decisions live in
> `docs/zh/` (code paths there mostly reflect the time of writing).

## 1. Kernel assembly: 19 modules / 9 layers

The kernel is not a monolithic "init top to bottom" sequence, but a **declarative dependency
graph**:

```text
internal/kernelmod/          module registry (core.go) + facility names (facilities.go)
  agent/ bootstrapargs/ config/ configsnapshot/ device/ kernelbus/ llm/
  logging/ lua/ migration/ multimodal/ onnx/ pluginhost/ security/ skill/ sudo/
  supervisor/ tracker/ update/   ← one folder per module
internal/kernelmod/all/      the single blank-import list (adding a module = one line)
```

Modules only declare `Requires()` (which facilities must be ready) and `Provides()` (which
facilities they produce); order is derived from the build-time graph. **Actual layers today**
(`go run ./cmd/homed-depgraph -print`):

```text
layer 0  bootstrap-args · kernel-bus
layer 1  config
layer 2  logging · security · skill · sudo · update
layer 3  config-snapshot
layer 4  lua · migration · multimodal · onnx-parser · supervisor · tracker
layer 5  llm
layer 6  plugin-host        ← creator of plghost (plugins/grants/tools/stages/prompt sections)
layer 7  device             ← single internalization layer for the tool data plane (owns IOManager)
layer 8  agent              ← base + five types + instance record table
```

- `homed-depgraph` computes the layering at **build time**, emits `depgraph.bin`, and injects its
  digest via `-ldflags -X ...EmbeddedGraphHash`. At runtime the digest is verified before
  assembly; a corrupt graph or digest mismatch refuses to start.
- `Provides` without an actual `ks.Provide` is caught by an AST check at build time; every
  `Facility*` declared by the public SDK must exist as a kernel facility (CI gate).
- Facility names (`config` / `kernel-io` / `memory.embedder` / `llm` / `onnx` / `stagehost` /
  `tool.reg` / `promptsec` / `plugin.registry` / `agent` / `security` / `device` / `skill` / `sudo` …)
  are the plugin `requires_facilities` contract; a typo makes a plugin never start, so they
  ship as SDK constants.

## 2. Real facts and virtualization

**There is exactly one copy of every real fact, each with its owner**:

| Fact | Owner | Persistence |
| --- | --- | --- |
| plugin table / tool table / stage pipeline / prompt sections / plugin grants | `plugin.Registry` (plghost) | `plugins/grants.json` |
| device table / inbound channel registry / execution chain / output & tool grant tables / IOManager | `kernelmod/device` | `channels/registry.json` |
| skill fact table + all file writes | `kernelmod/skill` (`internal/skill`) | `<data_dir>/skills/`, `skill_state.json` |
| sudo require items / per-agent sudo stack / requests & tickets / audit | `kernelmod/sudo` (`internal/sudo`) | in-process state + audit log (mode/items/timeout in config DB) |
| agent instance records (identity/parent/arg/workdir) | `agent` module record table | `agents/instances.json` |
| security baseline / profiles / principal policies / per-agent scope | `security.Runtime` | `variables.json`, config DB |

**Each agent instance sees virtual views computed for its agentID**:

```text
real facts (single copy)
 ├ plghost   → VirtualPlugins(agentID,writable) → virtual plugin manager (visibility / write gate)
 ├ device    → VirtualDevice(agentID,isChild)   → DeviceFace (the only face the base holds)
 │   ├ IOManager → VirtualIO(agentID,seeAll)    → IOView (device/channel/inbound filters + pre-exec grant gate)
 │   ├ StageHost → VirtualStageHost(agentID)    → stage handlers filtered by instance plugin table
 │   └ skill facts + grant table → SkillViewFor(agentID) → DeviceFace.SkillView() / Agent.SkillView()
 │       (visibility + write gate; prompt skill index is built via the base SkillView)
 └ security  → ForAgent(agentID,isChild)        → AgentScope (round profile / principal decision)
```

Three rules: ① real is the single source, views hold pointers; ② computable tables are computed
once at instantiation, decision queries read the live table; ③ the fact layer is never modified
by a view.

**Mounting and invalidation**:

- Every instance (root, resident, rtchild, worker, plugin types) mounts its faces and subscribes
  to `EventDevicesChanged` in `MountSurface`; it immediately re-pulls once after subscribing to
  cover the pre-subscription gap, and unsubscribes on `Stop`.
- plghost fact change → `EventPluginsChanged` → device first `SyncChannels()` (pull channel
  declarations through the virtual plugin manager and build/remove IOManager projections) then
  emits one `EventDevicesChanged` per affected `agent_id` → base handles only its own
  `agent_id`, remounts `a.deviceFace` and recomputes its tables.
- Channel ownership changes use the `ChannelRegistry.SetOnChange` hook: **persist first, notify
  after** (persistence is refused until startup restore completes, to avoid overwriting the
  previous process's data); `DeclareOutputs/DeclareToolGrant/DeclareSkillGrant` emit targeted
  notifications after writing.
- Write gates: channel assign/unregister/restore requires target to be self or own child
  (`AgentIndex.ParentOf`); plugin writes require `writable` + `visible`; skill writes require a
  root instance and a target visible in this instance.

## 3. Agent runtime

Five built-in types (registered only via `registry.Register`, not in the module graph):

| Type | Role | Context management |
| --- | --- | --- |
| `mainagent` | main agent (replaceable via `core.agent.main_type`) | `ctx/` relevance pruning + cold context + graph memory |
| `resident` | resident child (long-lived parallel executor) | `resident/ctx/` (full window, reports parent when full) |
| `rtchild` | realtime child (voice call) | rt window |
| `worker` | one-shot worker | `ContextNone` + `MemoryNone` (type denies: admin_child/plgreload/output_send__*/skillmgr write tools; result via `admin_child(type="worker", action="result")`, auto-retires after completion) |
| `safemode` | restricted root instance started after repeated main-agent crashes | minimal restricted surface |

**Nine stage hooks** (four layers):

| Layer | Stage | Timing | Plugin may |
| --- | --- | --- | --- |
| Input | `on_input` | message arrived | blocklist / rate-limit / short-circuit |
| LLM | `pre_action` | context ready, before LLM | inject external data |
| LLM | `post_action` | LLM returned text + tool calls | word filter / redirect |
| LLM | `on_llm_call` | before LLM request goes out | modify request, audit |
| Tool | `on_toolcall` | tool call accepted | block, change args |
| Tool | `before_toolcall` | before single tool executes | audit, deny, change args |
| Tool | `after_toolcall` | after single tool executes | scrub, reorder |
| Output | `before_output` | final text ready | format adaptation |
| Output | `after_output` | already sent | statistics |

Inner loop: `post_action → [before_toolcall → execute → after_toolcall] → post_action`;
exits when the model calls no tools, all are denied, or the turn limit is hit. Tool-layer
stages are driven by the kernel execution chain (`RunKernelDrivenStage`); types/agentloop must
not trigger them.

**Scheduling and interrupts**: schedulers in `mainagent/sched` / `resident/sched`; four
interrupt levels (L1 queue / L2 cooperative / L3 interactive / L4 immediate), external plugins
declaring L4 are clamped to L3; preemption, suspend/resume and stop are supported; the
interrupt stack has a structural bound.

**Tool execution chain** (`kernelmod/device/toolexec_*`): argument usability → tool grant gate
(six tiers + type-inherent denies) → tool security gate → path/network guards (by declared
`PathArgs`/`NetworkArgs`) → timeout & cancel → routing (kernel registry → plugin tool → IO/device)
→ scrubbing and content review.

## 4. Context and three-tier memory

Three tiers are three holding relations over the same **memory blocks**: a block is the only
carrier (text body and media bytes live in it), and moving between tiers is a **migration**
(block id/vector unchanged, only holding tier changes) — no copies, no refcounts.

- **L1 Context**: on append each event computes two vectors (dense vector + media/cold context
  share one space; word vectors are TF-IDF fallback). Pruning scores history against the current
  input, keeps topK, and always keeps the most recent N events; N defaults to 10 and is bounded
  by budget `min(configured, ContextTokens / average event tokens)`.
- **L2 Cold Context**: isomorphic to L1 (events + blocks); pruned events sink together with
  their media blocks. Retrieval via `coldcontext_query` first `Peek`s, then `Remove`s the source
  copy, and reinserts into L1 timeline by original timestamps; cold condition `≤2 accesses and
  72h unread`, followed by distillation.
- **L3 Stable Memory**: SQLite graph (triples; nodes are blocks), BFS recall, distillation
  pipeline writes triples from L2/dialogue; a block has exactly one holder in one tier.
- **Vector space**: primary path is the unified multimodal space `FacEmbedder`
  (`providers/chineseclip` default, optional `qwen3vl` / external provider registered via
  `pkg/embedding` SPI); text and images share space and fingerprint, different fingerprints are
  never mixed; TF-IDF is the text fallback (`internal/tfidf`).
- **Media**: content-addressed (digest-keyed, metadata in SQLite, blob buckets on disk), blocks
  carry their own multimodal vectors as first-class memory nodes.
- **Scenes**: five features (channel 1.0 / peer 1.0 / tools 0.8 / topic 0.4 / time-of-day 0.2),
  a scene is created only after the same fingerprint appears twice (`minSceneEvidence=2`),
  membership threshold 0.5, recall threshold 0.35; recurrence +1, decay by half-life. Two
  entry points: explicit declaration at injection (`chan:qq/peer:group_1`, parsed from the key
  only) or autonomous fingerprint clustering.
- **Others**: `internal/colddoc` (cold documents), `internal/agent/mainagent/textmem` (raw text
  log), `internal/agent/mainagent/memory/graph.go` (graph memory), `scene_emerge.go`.

## 5. Skill system

The kernel `skill` module (layer 2, `FacSkills`) owns the single fact table and executes **all
file writes**; `skillmgr` is a thin shell of 9 `skill_*` tools (read-only section parsing + kernel
`SkillAPI` calls) and also the **authorization carrier for skill operations**: whether an instance
may load/unload/create/install/export skills is decided by its plugin/tool grants. Child instances
(worker/resident/rt/plugin agent types) hide skillmgr write tools by default and keep only the
read-only `skill_list` / `skill_info` subset.

| Kind | Source / owner | Load & unload | Visibility |
| --- | --- | --- | --- |
| kernel (6) | embedded in `internal/skill/builtin/` | materialized to `<data_dir>/skills/` at start (`.builtin-sha256` stamp preserves user edits); always on, cannot unload | always visible |
| plugin | owner = plugin name | built-ins implement `SkillDeclProvider` (`BuiltinSkills()`), pulled by the kernel after `loadOne`/`LoadSkipping`; disk packages scanned under `<pluginDir>/skill/*`; plghost calls `RemoveOwner` on unload/disable | source plugin visible in the instance plugin table (device unified grant table) and not denied by `deny_skills` |
| global | unowned entries under `<data_dir>/skills/` | scanned into the available pool at start; `skill_load` re-reads; create/install/export/unload write by kernel | three tiers `allowed_skills` / `add_skills` / `deny_skills` (undeclared = no clipping) |

- Registration: public SDK `PluginSDK.Skills()` (`SkillAPI`); `Register/RegisterPath/Unregister`
  bind owner to the plugin name; caller-scoped calls (List/Get/Reload/Unload/SetEnabled/Create/
  Install/Export) pass `callerAgent` and go through the virtual skill view. External proc plugins
  obtain the caller via `sdk.CallerAgent(args)` in tool callbacks; the kernel verifies it comes
  from an active tool invocation (anti-forgery); Lua plugins are validated the same way.
- Index: base `Agent.PromptSections()` synthesizes `kernel.skills` (Order 100) from the
  instance's virtual skill view; plugins no longer declare `SourcePlugins` segments for skills.
- Parsing reuses `internal/plugin.LoadSKILL` / `ParseSKILLContent`; state persisted in
  `<data_dir>/skill_state.json` (disabled list).

## 5b. sudo authorization

The built-in `sudo` module (`kernelmod/sudo` + `internal/sudo`, `FacSudo`, layer 2) manages
high-risk operations that need extra authorization; plugins never mint permissions themselves:

- **Config**: `core.sudo.mode` (`full` / `observe` record-only / `auth`, default `full`);
  `core.sudo.enabled_items` per `<plugin>.<item>` (trailing `*`), empty = none enabled;
  `core.sudo.timeout` default `10s`.
- **Plugin registration**: capability plugins call `RegisterSudoRequire` and return
  `sudo_require` from tool handlers via `Sudo().Require`; any plugin can register an
  authorization request provider like an output channel via `RegisterSudoProvider`
  (`ToolDef.SudoProvider` marker), read the pending batch with `Sudo().Requests(args)`, and
  submit verification with `Sudo().Resolve`.
- **Execution**: in `auth` mode a `sudo_require` pushes a frame onto the per-agent-instance sudo
  stack and suspends the original call; only provider tools are exposed while the stack is active.
  Requests are idempotent with first-approved-wins, default 10s timeout keeps the frame for
  re-selection, frames pair by FrameID (push order is completion order, not model call order) and can be verified in one batch; approval pops the
  frame and **automatically re-runs the original call**. `observe` records without intercepting;
  `full` allows directly. LLM source errors clear the whole stack.
- **Security**: sudo never bypasses static security profiles/grants/deny; a provider may only
  resolve requests it owns and cannot sign tickets; plugin disable/unload/reload cancels pending
  requests and removes require items; the stack is isolated per agent and not inherited by children.

## 6. Security and permission model

- **Global baseline** `security.Policy` (startup snapshot of `core.security.*`): `tool_deny`
  (takes precedence) / `tool_allow` / `sandbox.enabled` + `read_roots` / `write_roots` /
  `allow_network`.
- **Instance grants**: `registry/grantarg.go` is the only parser of the ten `admin_child` arg
  keys (`allowed_/add_/deny_` × plugins/tools/skills + `allowed_outputs`); `registry.Instantiate`
  hands all grants to device and remounts the device face before `Initialize`/start. Reserved
  persistence paths (resident/rt) write back the complete grant. The single table algebra in
  `internal/authz` is `(all ∩ allow) ∪ add − deny`, deny always wins.
- **Declarative profiles** `Profile` (name `owner.<profile>`, cross-plugin overwrite refused):
  per-round `security_profile` is parsed by security, priority **session > longtime**; profiles
  only narrow (additional deny, sensitive words, injection markers, no network, sandbox) and can
  never bypass the global denylist. `AgentScope` is per-agent, so concurrent agents never leak
  profiles; TTL guards against abnormal turn termination.
- **Principal policies** `PrincipalPolicy`: `AllowTools/AddTools/DenyTools/HardPrivateTools`;
  principal kind is derived by security itself from facts (internal / subagent / user / group),
  never declared by the caller.
- **Credential firewall** `security.Store/Gate`: outbound plaintext → `@{sec_xxx}` alias,
  inbound scrubbed, `FillForExecution` before giving to external executors; log scrubbing
  `ScrubLog`; config at-rest encryption (`security.key`-derived domain-separated `Codec`).
- **Event bus authorization** `EventPolicy`: publishable/subscribable allowlists + per-subject
  `PublisherAllow` (e.g. `update_request` only webui/pluginmgr/cli) + plugin namespace
  `plugin.<name>.*` + payload key limit.
- **Interrupt priority clamping**: L4 from non-privileged sources is clamped to L3.
- **External plugin capability groups** (proc bridge `capability.go`): `core` / `io` / `memory` /
  `doc_memory` / `knowledge` / `text_memory` / `llm` / `social` / `events` / `plugin_mgr` /
  `settings_cross` / `skills`; `kernel_control` is registered but has no bridge implementation
  and is excluded from `KnownCapabilities`; `withheldCapabilities` lists kernel-internal
  mechanisms deliberately withheld (Selftest/Supervisor/Tracker/Status/Adapter/Config/Tool/
  Indexer/OutputChanRaw/EventPublish). An empty `capabilities` declaration stays unrestricted
  for legacy compatibility.
- **Output grants and device gates**: root undeclared = full, child undeclared = none;
  `IOView.ExecuteToolCtx` checks `OutputAllowed` for the tool's channel before executing; device
  tools additionally check the same gate for `device/<id>`.
- **Private tools** pass `SecurityDecisionFor` before the fork, so profile `Allow/DenyTools`
  also apply to private tool families.
- **Safe mode** `safemode` is the fifth built-in agent type.

## 7. Plugin system

| Dimension | Built-in plugins | External plugins |
| --- | --- | --- |
| Registration | `init()` → `plugin.RegisterFactory` | `plugin.bin` (proc) or `main.lua` (Lua) |
| Compilation | into `homed` | `hmapdev build` → `.hmap` (multi-platform bins) |
| Metadata | `RegisterPluginMeta` | `plugin.json` / `plg.json` manifest (incl. `capabilities`) |
| Directory | none | `<pluginDir>/<name>/` |
| SDK surface | full `internal/sdk` | narrowed `procCore` + RPC capability groups; Lua bridge via `sdk.lua` |
| Lifecycle | with the kernel | separate process; hot reload, runtime stop/start, persistent disable, crash backoff |

- **12 built-in plugins**: `agentcli` `cfgmgr` `cli` `healthcheck` `knowledge` `multimodal`
  `pluginmgr` `remotedevice` `seemedia` `seq` `skillmgr` `webui`.
- **Three plugin forms**: built-in Go, Lua (`main.lua`, gopher-lua, load-time registration staged
  and replayed after Start replaces stubs with the real SDK), Go subprocess (`plugin.bin`, stdio
  JSON-RPC control plane + unified shared-memory data plane + event ring notifications). The C
  ABI `.so` channel is retired and fails loudly with a rebuild hint.
- **Loading**: `Registry.Load()` / `LoadSkipping()` check the factory table (built-ins) first,
  otherwise dispatch by manifest entry to proc / lua / skill; `loadOne` is the per-plugin path.
- **Cleanup**: `detachPlugin` removes tools, stage handlers, IO channels, proxy declarations and
  skills (`RemoveOwner`) on unload/disable/crash/reload.
- **SDK layers**: internal SDK (`internal/sdk`, built-ins) and public SDK
  (`third_party/hologramagentsdk`, external plugins); public SDK defines `ToolDef` / `Skills` /
  `Security` / `Secrets` / `RawFiles` / `Settings.RegisterConfigWarning` / `PluginMgrAPI`, etc.
  `internal/sdk` reuses public types via aliases and injects kernel adapters.
- **proc bridge**: `internal/plugin/proc` (`protocol.go`, `corehandler*.go`). Kernel→plugin
  reverse calls: `tool.invoke` / `stage.invoke` / `output.invoke` / `cleaner.invoke` /
  `settings.warn`; plugin→kernel methods are checked against capability groups.
- **Lua bridge**: `internal/lua/sdk/sdk.lua` (three identical copies across core/public
  SDK/hmapdev assets); `internal/plugin/lua_plugin.go` binds real SDK APIs including
  `sdk.skills.*` in Start.
- **Config warnings**: plugins use `Settings().RegisterConfigWarning`; the kernel passes
  key/current value/previous value/scope snapshot and reads OK/WARN/ERROR; WebUI/CLI surface the
  message and block saving on ERROR unless explicitly confirmed (`--force`).

## 8. IO channels and output

- `internal/agent/io`: `IOManager` (shared device table + channel registry), per-instance local
  queues (inputCh/outputCh/pending/tool blocks are not in the virtual face; base accesses them
  through narrow actions), `IOView`.
- Output channels: plugin declarations (`RegisterOutputChannel` / `RegisterChannel`) → plghost
  stores declarations → device `SyncChannels` projects them into `declDevice` with tool
  projection `output_send__<ch>` + `_help`; `IOView.ExecuteToolCtx` filters by channel output
  grant before executing.
- Inbound channels: declarations held by plghost, tables built by device; `Owner` decides
  routing; `AssignChannel` / `OrphanChannel` / `RestoreChannel` / `ReturnEvents` all carry
  identity gates; orphaned channels belong to `agent0`.
- Devices: the `remotedevice` plugin provides the device gateway (default `127.0.0.1:9890`);
  online devices register output channel `device/<id>`; device tools like `devicedetect` pass
  the same device grant gate.

## 9. LLM providers and adapters

- `internal/agent/provider/provider.go`: multi-source management, fallback, active source,
  per-source accounting; protocol transforms are delegated to Lua (`transform_request` /
  `transform_response` / `transform_stream_chunk`).
- Built-in adapters embedded from `internal/lua/adapters/`: openai / deepseek / anthropic /
  gemini / mistral / groq / github / kimicode / ollama / server (gateway script); user overrides
  live in `<data_dir>/adapters/<name>.lua` and override same-named built-ins. See
  [ADAPTER.md](ADAPTER.md).
- Health probing (`internal/network/monitor.go`) uses HEAD; failures drive degraded/rollback.

## 10. Prompt layering

| Content | Belongs in | Why |
| --- | --- | --- |
| identity / address / tone / appearance | persona (`personal.md` or `core.agent.personal_prompt`) | lives with the persona |
| single tool usage / params / pitfalls | tool `description` | travels with the tool; absent when plugin not loaded |
| multi-step procedures / domain knowledge | skill (`SKILL.md`) | progressive disclosure: index always present, `skill_info` on demand |
| delivery rules / parallelism / timeline semantics | kernel runtime blocks | generated from real execution semantics |

- Plugin-declared prompt sections (`promptsec.Registry`) use `<owner>.<name>` naming and
  `Order`; sections with `SourcePlugins` are filtered by base `Agent.PromptSections()` according
  to the instance's plugin visibility (sections without sources always render; sourced sections
  without a device face are conservatively dropped).
- Kernel framework sections and plugin sections are merged by a single ordering; the skill
  index `kernel.skills` has Order 100.

## 11. Configuration system

- SQLite config store: `config` table + per-plugin `config_<plugin>` tables; `core.*` /
  `plugin.<name>.*` namespaces.
- Sensitive entries encrypted at rest (`Codec`, domain-separated subkeys); `RegisterDefault`
  seeds defaults; WebUI settings page `/api/v1/settings` reads/writes; CLI/WebUI show config
  warnings.
- Policy-like keys (`core.security.*` etc.) are startup snapshots, not hot-reloaded.

## 12. Code structure (current)

```text
cmd/
  homed/            main daemon       waiter/          CLI client
  gui/              Electron GUI      ohos/            HarmonyOS side
  homed-depgraph/   module graph generator   homed-{upgrade,key-rotate,kb-migrate,...}/  maintenance tools
  initconfig/ memgc/ mockllm/ mock-server/
internal/
  agent/{agent,mainagent,resident,rtchild,worker,safemode,registry,io,kit,api,provider,agentreg}
  kernelmod/{agent,bootstrapargs,config,configsnapshot,device,kernelbus,llm,logging,
             lua,migration,multimodal,onnx,pluginhost,security,skill,supervisor,tracker,update}
  plugin/           plghost (plugin.go/registry.go/grant.go/virtual.go/lua_plugin.go/dynamic*.go/proc/)
  plugins/          12 built-in plugins (all.go is the single authoritative list)
  skill/            skill fact table + file writes + built-in skills (builtin/)
  security/         Policy/Gate/Store/Profile/Principal/EventPolicy/logscrub/…
  authz/            single implementation of three-tier grant algebra
  sdk/              internal SDK (public SDK types + kernel facility adapters)
  config/ lua/ pluginview/ promptsec/ events/ kstate/ kernelapi/ kernelboot/ kernelloop/
  nlp/ tfidf/ vector/ network/ tracker/ update/ supervisor/ recovery/
  colddoc/ devicebridge/ artifacts/ meta/ log/ systemd/ ipc/ safeclose/ jiebalib/
pkg/{embedding,generation,types}
providers/{chineseclip,ollama,qwen3vl,qwen3vlgen}
adapters/            LLM Lua adapter scripts (same set embedded in internal/lua/adapters/)
scripts/kernel-stress/  real-kernel + mock-LLM black-box e2e (the only behavioral verification)
third_party/hologramagentsdk/  public SDK (independent repo, go.mod replace to local copy)
```

## 13. Verification and discipline

- Zero in-repo in-process tests (no `_test.go`; CI gate blocks them; the public SDK repo keeps
  its own tests in its independent module).
- Compile-time gates: `homed-depgraph` (module layering / facility reconciliation / SDK facility
  parity), `check-ci-gates.py`, `go build ./...`, `go vet ./...`, `gofmt`, staticcheck.
- Runtime verification: five `scripts/kernel-stress/` mock-LLM black-box e2e suites
  (structure / round7 / extreme / io / mechanism, each with its own data dir); known uncovered
  items are listed in repo-root `ARCHITECTURE.md` §9.
- Versioning: `internal/meta.Version` is the single source of truth; clients (GUI/HarmonyOS/
  waiter) are checked by `make check-client-versions`; SDK version follows the kernel minor.

---

*Project overview: [OVERVIEW.md](OVERVIEW.md) · Plugin development: [PLUGIN_DEV.md](PLUGIN_DEV.md) · LLM adapters: [ADAPTER.md](ADAPTER.md)*
