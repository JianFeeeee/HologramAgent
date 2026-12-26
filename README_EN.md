> ⚠️ **AI-Assisted Programming Notice**: Parts of this project's code, documentation, and commit history were generated or modified with AI assistance. Key changes have been human-reviewed, but please evaluate and verify before use.

# HologramAgent

> **中文**: [README.md](./README.md)

Self-hosted agent kernel. Runs on your own hardware; plugins attach as separate processes.

```bash
make build build-cli
./build/homed -data /tmp/ha
```

API keys go in the web UI at `http://localhost:8080`. Requires Linux.

The main difference from typical agent frameworks is context handling: instead of truncating
on overflow or asking the model to summarize, it scores history by relevance and sinks the
low-scoring events into cold context, then distills those into a graph. Two other things differ:
startup order is resolved at build time, and plugins launch as soon as their facilities are ready.

## Architecture

```text
                    homed (kernel)
        LLM orchestration · memory · retrieval
                       │
        ┌──────────────┼──────────────┐
        │              │              │
   stdio RPC       shared mem     event ring
     control       bulk data      notify
        │              │              │
        └──────────────┼──────────────┘
                       │
              plugins (separate processes)
   web UI · QQ · CLI · files · browser
```

The kernel process handles orchestration, memory and retrieval; HTTP, files and devices belong to
plugins (`internal/plugin`). A crashed plugin is restarted with backoff 1s / 2s / 3s; the 4th
crash within 5 minutes stops automatic restarting pending human intervention
(`cmd/homed/kmod_runtime.go`).

### Context window

`internal/agent/mainagent/ctx/context.go` (main agent) · `internal/agent/resident/ctx/context.go` (resident)

Each event gets two vectors on entry: a dense vector sharing one space with media and cold
context, and a TF-IDF word vector as fallback. Pruning scores history against the current input
and keeps topK, with the most recent N events exempt from scoring.

N defaults to 10, bounded by budget: `min(configured, ContextTokens / avg tokens per event)`.

That bound came from a measurement. At a 50k window with 5800 tokens per event and a 40000
budget, pinning 10 events needed 58k, more than the budget itself. Every prune met its target
without freeing space; the budget was gone after two rounds and the task terminated, with recall
falling from 44% to 22%. Small windows now tighten automatically; a 1M window uses the configured
value.

Pruned events move to the cold-context layer together with the media blocks they hold. Block IDs
stay the same; only the holding layer changes. Retrieval uses `coldcontext_query`: `Peek` to
confirm, then `Remove` the source copy. There is no fetch-and-delete path, since deletion follows
confirmation.

### Three layers

`internal/agent/mainagent/ctx/context.go` · `internal/agent/mainagent/coldcontext/` · `internal/agent/mainagent/memory/graph.go`

| Layer | Holds | Reaches the model | Cooling |
|---|---|---|---|
| L1 Context | events + blocks | directly, in the system prompt | low relevance sinks |
| L2 Cold Context | events + blocks (same shape as L1) | inserted back into L1 order on recall | ≤2 accesses and 72h idle, then distilled |
| L3 Stable | triples, nodes are blocks | on recall | never leaves |

A block has exactly one holder at any layer, with no reference counting. Images and audio are
blocks in L2/L3 with their own vectors, searched in the same space as text.

### Scenes

`internal/agent/mainagent/memory/scene_emerge.go`

A scene is built from five weighted features: channel 1.0, conversation partner 1.0, tools 0.8,
topic 0.4, time of day 0.2. A scene is created on the second occurrence of the same fingerprint
(`minSceneEvidence = 2`); one-off interactions don't create one. Join threshold 0.5, recall 0.35.
Recurrence adds 1 to strength; scenes that stop recurring decay by half-life.

Two entry points run in parallel: a plugin declares the scene at an injection point (e.g.
`chan:qq/peer:group_1`), or fingerprints cluster on their own. A declared scene derives features
only from its own key and does not absorb the full fingerprint. Absorbing it would make the
declared scene match nearly every later turn of that kind at close to 1.0 similarity, and the
clustering path could never grow narrower scenes.

### Nine stages

Constants live in the SDK (`third_party/hologramagentsdk/sdk/plugin.go`); layered dispatch in `internal/agent/agent/stagekernel.go`

| Layer | Stage | When | Plugins can |
|---|---|---|---|
| Input | `on_input` | message arrives | blocklist, rate limit, short-circuit reply |
| LLM | `pre_action` | context ready, before LLM | inject external data |
| LLM | `post_action` | LLM returns text and tool calls | filter, force redirect |
| LLM | `on_llm_call` | before the LLM request | rewrite request, audit |
| Tool | `on_toolcall` | tool call accepted | intercept, rewrite args |
| Tool | `before_toolcall` | before one tool runs | audit, deny, rewrite args |
| Tool | `after_toolcall` | after one tool runs | redact, sort results |
| Output | `before_output` | final text ready | format adaptation |
| Output | `after_output` | after sending | statistics |

The inner loop is `post_action → [before_toolcall → run → after_toolcall] → post_action`. It exits
when the model stops calling tools, all calls are denied, or the limit is reached.

## Virtualization layers

The kernel holds each fact exactly once. Every agent instance sees **virtual objects computed
for its own agentID** — authorization, visibility and trimming live there. The base
(`internal/agent/agent`) holds no authorization tables of its own.

```text
Real facts (each owns its own tables)
  plghost (internal/plugin)              plugins / plugin tools / plugin grants
  device (internal/kernelmod/device)     devices / channels / inputch ownership /
                                         output grants / tool grants
  registry (internal/agent/registry)     kernel-family tools (Handle points at base methods)
         │
         │  VirtualDevice(agentID) · VirtualPlugins(agentID)
         ▼
Virtual objects (one per instance; table computed at construction, then lookups)
  DeviceView     → channels / devices / tools / grant visibility
  virtualHost    → plugin visibility
         │
         ▼
Base (internal/agent/agent): assembles the prompt, drives the LLM, renders the tables the
                             virtual objects hand it, and passes calls back to DeviceFace.Execute
```

Hard rules, each one written down after being burned in practice:

- **The grant table belongs to the layer being trimmed**, never to the base. Output-channel
  grants and the six tool/plugin grant fields live in device; plugin visibility lives in plghost.
- **Types do not carry authorization.** The five agent types (main / resident / rtchild / worker /
  safemode) only build their own business; `registry.Instantiate` hands the grant over in one
  place, registering it under the **instance's real id** (not `arg["id"]` — for a worker that is
  the task id).
- **A child instance with no declared output grant has none**; a root with none has full grant.
- **Orphaned / unassigned channels belong to agent0** (an internal virtual agent whose agentID is
  all zeros, `type=kernel`). The `unassigned` view of `input_channels` reads its table; the root
  no longer holds a fallback.
- **Plugin trimming of prompt sections happens in the base** (`Agent.PromptSections()`), one entry
  every type shares — not one copy per type.

## Skills and security

**Skills** are on-demand operation manuals with progressive disclosure: the prompt carries a
compact index; before calling a plugin tool the model reads `SKILL.md` via `skill_info(name)`,
and long documents are read by section. The kernel `skill` module (one of 18 assembly modules,
layer 2) owns the single fact table and all file writes: kernel (6 built-in always-on skills),
plugin (shipped under `skill/` or registered via SDK, owner bound to the plugin name, removed on
unload) and global (`<data>/skills` pool). Every agent instance gets a virtual skill view derived
from its agentID (`DeviceFace.SkillView()` / `Agent.SkillView()`); visibility and write gates are
enforced in device. Skill management tools (`skillmgr`) remain authorized through instance
plugin/tool grants, and child instances hide write tools by default. Plugins use
`PluginSDK.Skills()`.

**Security** is decided by the kernel while plugins only declare facts and profiles:

- **Declarative security profiles**: `AllowTools` / `DenyTools` / `SensitiveWords` /
  `ToolSensitiveWords` / `DetectInjection`, selected per injection by source; profiles can only
  narrow, and the global deny list is checked first.
- **Secret firewall and log scrubbing**: model context only sees `sec_xxx` aliases; real values are
  substituted inside executors and scrubbed in both directions.
- **sudo authorization**: a built-in `sudo` module with `full` / `observe` / `auth` modes; plugins
  register their own `sudo_require` items and authorization request providers (`RegisterSudoProvider`,
  like output channels), with per-agent sudo stack, per-item enablement, idempotent multi-provider
  requests, timeout re-selection, batch verification, automatic re-run on approval, and audit.
- **Pre-execution gates and sandbox**: private tools, `PathArgs` / `NetworkArgs` and external
  plugin `capabilities` groups are validated by the kernel before execution.
- **Safe mode (`safemode`)**: one of the five built-in agent types; if the main agent crashes too
  often, the kernel starts a restricted root instance that keeps the minimal surface available
  until recovery or restart.

Kernel assembly has **19 modules / 9 layers**: the dependency graph is computed at build time from
each module's `Requires/Provides` and embedded in the binary; modules in the same layer start in
parallel (`go run ./cmd/homed-depgraph -print` verifies).

## Everything else

- **Channels**: web UI, CLI, QQ groups and DMs, A2A, ACP in your IDE
- **Tools**: files, shell, code, browser (real Chrome), calendar, notes, RSS, music
- **Modalities**: images, video, voice, screenshots, web pages

12 built-in plugins (compiled into `homed`); everything else is an external plugin, one per repo, installed on demand — more plugins means more tools, so the tool count is not pinned here (production: 26 plugins / 284 tools). See [github.com/HologramAgent](https://github.com/HologramAgent).

## Downloads

[Releases](https://github.com/JianFeeeee/HologramAgent/releases) ship three variants:

| Variant | Contents | For |
| --- | --- | --- |
| **full** | homed + waiter + desktop GUI + systemd unit | Single-machine, everything |
| **server** | homed + waiter + systemd unit | Servers (no desktop environment) |
| **client** | waiter + desktop GUI | Connecting to a remote HologramAgent |

- Linux: `.deb` (amd64/arm64), `.rpm` (x86_64), `.tar.gz`
- Windows native support was dropped (2026-12-04); use WSL2 for `homed`. Linux packages work inside the WSL2 distribution, and `waiter.exe` is built for Windows clients.
- Portable: `hologramagent_<version>_linux_<arch>.tar.gz` (homed/waiter/initconfig)
- Verification: `SHA256SUMS`

The macOS `homed` requires a native macOS build (CGO + sqlite3), so release packages ship only `waiter`/`initconfig`.

## Build

```bash
make build build-cli    # Build daemon + CLI
make install            # Install to system
# Verification uses mock-LLM black-box e2e under scripts/kernel-stress/ (zero in-process tests)
```

Dependencies: Go 1.27+, CGo (go-sqlite3), Linux.

> `homed` requires Linux (it relies on fd inheritance and intra-segment offset
dereferencing of the shared memory region; see `cmd/homed/platform_windows.go`).
On Windows only `waiter.exe` is built and `homed` runs under WSL2 (see Downloads).
macOS can build `waiter`/`initconfig`; `homed` must be built on native macOS.

## License

**AGPL-3.0-only**. See [LICENSE](LICENSE).

Bundled third-party components keep their own licenses; full texts ship in
`/usr/share/doc/hologramagent/licenses/`.

### Third-party components shipped with the packages

| Component | License | Location |
| --- | --- | --- |
| Chinese-CLIP ViT-B/16 (ONNX artifacts) | Apache-2.0 | `/usr/lib/hologram/models/chinese-clip-vit-b16-onnx/` |
| ONNX Runtime (`libonnxruntime.so`) | MIT | `/usr/lib/hologram/onnxruntime/` |
| jieba dictionary (embedded in the binary) | MIT | `internal/jiebalib/jiebadict/` |
| Go dependencies (go-sqlite3, gojieba, bubbletea, …) | MIT / BSD-3 / Apache-2.0 | permissive, AGPL-3.0-compatible |

The package metadata declares this package as `AGPL-3.0-only`.
