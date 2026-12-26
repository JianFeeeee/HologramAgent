[**中文**](../zh/OVERVIEW.md) | English

# HologramAgent — Overview

## What this is

HologramAgent is a self-hosted, continuously running agent kernel. A long-lived daemon
(`homed`) owns LLM orchestration, context and memory, retrieval, scheduling, the security
gate and plugin lifecycle. Peripheral capabilities (web UI, QQ, CLI, files, devices,
browser, …) attach as **separate-process plugins** (built-in plugins compile into the kernel).

The kernel is not a monolithic "init top to bottom" sequence: **18 modules in 9 layers**
assemble in parallel from a build-time dependency graph (`go run ./cmd/homed-depgraph -print`).
Startup order is a build artifact (`depgraph.bin` + `EmbeddedGraphHash`), not a runtime guess.

### Design points

- **Kernel domain vs plugin domain**: business objects (terminal sessions, QQ groups,
  device state) live in plugins. Plugins register tools, stage hooks, channels, event
  subscriptions, security profiles and skills; the kernel only orchestrates.
- **One copy of truth, one virtual view per instance**: facts for plugins / tools / channels /
  stages / skills are owned by their modules (plghost, device, skill, …). Every agent instance
  sees virtual views computed for its `agentID` (`DeviceFace`, `IOView`, `VirtualStageHost`,
  virtual plugin manager, virtual skill view). Authorization, visibility and write gates live
  in these views; no full handle is passed between parent and child.
- **Three memory tiers (L1 Context / L2 Cold Context / L3 Stable Memory) are three holding
  relations over the same memory blocks**: blocks are the only carrier (text body and media
  bytes live in the block) and moving between tiers is a **migration**, not a copy. Low-scoring
  events sink to L2; L2 distils triples into the L3 graph. Retrieval uses the unified
  multimodal space first (`FacEmbedder`: chineseclip / qwen3vl / external provider — text and
  images in one space with one fingerprint), TF-IDF as text fallback; media is first-class,
  content-addressed memory.
- **Skills** are operation manuals for the model (`SKILL.md`, progressive disclosure: compact
  index in the prompt, `skill_info` reads the full body or a section on demand). The kernel
  `skill` module owns the single fact table and all file writes (create / install / export /
  unload / persist / enabled state). Sources: kernel (6 embedded, always on) / plugin (shipped
  `skill/` dir or SDK registration, owner bound to plugin name, removed on unload) / global
  (user pool).
- **Security is decided by the kernel**: global tool allow/deny and path/network sandbox,
  per-instance plugin/tool/skill grants, plugin-declared named profiles (session > longtime,
  narrowing only), credential firewall (`@{sec_xxx}` aliases), event-bus authorization,
  output-channel grants, external plugin capability groups, and the restricted root
  `safemode` instance.
- **Five built-in agent types**: main / resident / rtchild / worker / safemode; each owns its
  own context-management method and scheduler.

## What it actually does

- **Agent runtime** (`internal/agent/`)
  - base `internal/agent/agent`: prompt assembly, stage scheduling, tool-batch routing, virtual
    face mounting;
  - `mainagent`: main agent (`ctx/` relevance pruning, `coldcontext`, `memory/` graph memory,
    `sched/` scheduler, `distill` / `overflow` / `scene`, …);
  - `resident` / `rtchild` / `worker` / `safemode`: the other four types;
  - nine stage hooks (Input / LLM / Tool / Output layers); inner loop
    `post_action → [before_toolcall → execute → after_toolcall] → post_action`;
  - `internal/agent/io`: IOManager (input queues / interrupts / device and channel registry);
  - `internal/agent/registry`: the single instantiation entry and the single grant-arg parser
    (`grantarg.go`).
- **Kernel modules** (`internal/kernelmod/`, 18 modules)
  - `config` → `configsnapshot` / `logging` / `security` / `update` / `skill`; then
    `lua` / `migration` / `multimodal` / `onnx` / `supervisor` / `tracker` → `llm` →
    `pluginhost` → `device` → `agent`;
  - `internal/kernelmod/device` is the single internalization layer for the tool data plane:
    IOManager, execution chain (routing / security gate / path & network guards / timeout /
    cancel / scrubbing / content review), output and tool grant tables, virtual view derivation.
- **Skills** (`internal/kernelmod/skill` + `internal/skill`)
  - 6 kernel skills are embedded and materialized to `<data_dir>/skills/`; plugin skills are
    pulled by the kernel at plugin load (`SkillDeclProvider`) or discovered under
    `<pluginDir>/skill/`, and removed by plghost on unload/disable;
  - plugins register and use skills through the public SDK `PluginSDK.Skills()`
    (`SkillAPI`); `grantarg`'s `allowed_skills` / `add_skills` / `deny_skills` select global
    skills;
  - the `kernel.skills` prompt section (Order 100) is generated from the instance's virtual
    skill view.
- **Plugin system** (`internal/plugin/` + `internal/plugins/`)
  - 12 built-in plugins (compiled into `homed`): `agentcli`, `cfgmgr`, `cli`, `healthcheck`,
    `knowledge`, `multimodal`, `pluginmgr`, `remotedevice`, `seemedia`, `seq`, `skillmgr`,
    `webui`;
  - external plugins: Go subprocess (`plugin.bin`, stdio JSON-RPC + shared-memory arena + event
    ring) and Lua plugins (`main.lua`), packaged as `.hmap` via `hmapdev`; manifests declare
    `capabilities` groups;
  - plugin registration facts (tool table / stage pipeline / prompt sections / channel
    declarations / skills) live in plghost; device derives per-instance views; the SDK is split
    into internal SDK (`internal/sdk`) and public SDK (`third_party/hologramagentsdk`, used by
    external plugins: `ToolDef` / `Skills` / `Security` / `Secrets` / `RawFiles` /
    `Settings.RegisterConfigWarning`, …).
- **Memory and vectors** (`internal/agent/mainagent/{memory,coldcontext}`, `internal/colddoc`,
  `internal/kernelmod/multimodal`, `providers/{chineseclip,qwen3vl,ollama}`, `internal/tfidf`)
  - L1 Context prunes by relevance (topK + recent N, with N bounded by token budget);
  - L2 Cold Context is isomorphic to L1; `coldcontext_query` does Peek then Remove;
  - L3 graph memory is SQLite triples/blocks; distillation writes stable facts from L2;
  - scenes cluster on five features (channel / peer / tools / topic / time-of-day), reinforce
    on recurrence and decay by half-life.
- **Security** (`internal/security` + `internal/authz` + `internal/kernelmod/security`)
  - global policy (`core.security.*` tool lists + path/network sandbox), declarative profiles,
    principal policies (`HardPrivateTools`, …), credential firewall and log scrubbing, event
    bus authorization, interrupt priority clamping;
  - one table algebra implementation in `internal/authz`
    (`(all ∩ allow) ∪ add − deny`);
  - private tools and the external-plugin RPC boundary both pass a pre-execution security gate;
    caller identity for external skill calls must come from an active tool invocation.
- **LLM sources and adapters**
  - `internal/agent/provider` provides multi-source fallback and active source; protocol
    transforms are Lua adapters (built-in under `internal/lua/adapters/`, user overrides in
    `<data_dir>/adapters/`): openai / deepseek / anthropic / gemini / mistral / groq / github /
    kimicode / ollama / server.
- **Channels and devices** (`internal/agent/io` + `internal/kernelmod/device`)
  - channels: web UI, CLI (`cmd/waiter`), QQ, A2A, IDE ACP, device gateway;
  - `output_send__<channel>` projections live in device; inbound channels are owned per
    instance with assign/orphan/restore and persistence; media travels as content-addressed
    blocks.
- **Configuration** (`internal/config`)
  - SQLite config store (`config` plus per-plugin tables), sensitive entries encrypted at rest
    (master key derived from `security.key`, domain-separated subkeys);
  - plugins declare `ConfigDef` and optional config-warning handlers
    (`RegisterConfigWarning`, OK/WARN/ERROR; ERROR blocks saving by default).

## Project status

Core is runnable; plugin system and SDK are ready for independent plugin development.

- **12 built-in plugins** (listed above; only plugins needing internal-only SDK capability
  stay built in, everything else is external);
- **External plugins**: one repo per plugin under the GitHub org `HologramAgent`; examples kept
  in the SDK repo `example/` (`feiyu_voice`, `rtvoice`);
- **Packaging**: `.hmap` plugin bundles installed via WebUI / pluginmgr / `hmapdev`; kernel
  releases ship as full / server / client;
- **Language / platform**: Go 1.27+, CGO (sqlite3 / gojieba / onnxruntime), Linux only
  (Windows via WSL2);
- **License**: AGPL-3.0-only (bundled third-party components keep their own licenses).

Further reading:

- Architecture: [ARCHITECTURE.md](ARCHITECTURE.md)
- Plugin development: [PLUGIN_DEV.md](PLUGIN_DEV.md)
- LLM adapters: [ADAPTER.md](ADAPTER.md)
- Plugin SDK docs: [jianfeeeee.github.io/hologramagentsdk](https://jianfeeeee.github.io/hologramagentsdk/)
- Repository root `ARCHITECTURE.md`: developer-oriented solidified architecture with
  verification commands (shipped with the source repo).
