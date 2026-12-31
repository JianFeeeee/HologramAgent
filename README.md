> ⚠️ **AI 辅助编程声明**：本项目代码、文档及提交历史中，部分内容由 AI 辅助生成或修改。人工已审阅关键改动，但使用时请自行评估与验证。

# HologramAgent

> **English**: [README_EN.md](./README_EN.md)

自托管 Agent 内核。跑在自己的机器上，插件以独立进程接入。

```bash
make build build-cli
./build/homed -data /tmp/ha
```

API 密钥在 WebUI（`http://localhost:8080`）里填。需要 Linux。

跟常见 agent 框架的主要差别在上下文管理：不是超窗就截断或让模型摘要，
而是按相关度取舍，低分的下沉成冷上下文、再蒸馏进图数据库。另外两处不太一样的是
启动顺序在编译期定序，以及插件按设施就绪提前启动（详见下方架构）。

## 架构

```text
                    homed（内核）
        LLM 编排 · 记忆 · 检索 · 调度
                       │
        ┌──────────────┼──────────────┐
        │              │              │
   stdio RPC       共享内存        事件环
    控制          大块数据         通知
        │              │              │
        └──────────────┼──────────────┘
                       │
              插件（各自独立进程）
   WebUI · QQ · 命令行 · 文件 · 浏览器
```

内核进程做编排、记忆、检索；HTTP、文件、设备都由插件负责（`internal/plugin`）。
插件崩溃后内核重启它，退避 1s / 2s / 3s；5 分钟内第 4 次崩溃停止自动重启，
等人工介入（`cmd/homed/kmod_runtime.go`）。

### 上下文窗口

`internal/agent/mainagent/ctx/context.go`（主 agent）· `internal/agent/resident/ctx/context.go`（驻留子）

事件进窗口时算两套向量：稠密向量与媒体、冷上下文共用同一空间；词向量用 TF-IDF
作退路。裁剪时用当前输入给每条历史事件打分，保留 topK，最近 N 条不参与打分直接保留。

N 默认 10，实际取值受预算约束：`min(配置值, ContextTokens / 单条平均 token)`。

这条约束来自一次实测。50k 窗口、单条事件平均 5800 token、预算 40000，固定保留 10 条
要占 58k，比预算本身还大。于是每轮裁剪都能达标却清不出空间，两轮后预算耗尽、任务终止，
召回率从 44% 降到 22%。现在小窗口会自动收紧，1M 窗口下用满配置值。

被裁掉的事件连同它持有的媒体块写入冷上下文层，块 ID 不变，只换持有层。
取回用 `coldcontext_query`：先 `Peek` 确认，再 `Remove` 源副本。
没有「取出即删除」的路径，删除排在确认之后。

### 三层记忆

`internal/agent/mainagent/ctx/context.go` · `internal/agent/mainagent/coldcontext/` · `internal/agent/mainagent/memory/graph.go`

| 层 | 持有物 | 进模型的方式 | 冷化 |
| --- | --- | --- | --- |
| L1 上下文 | 事件 + 块 | 直接进 system prompt | 相关性低分下沉 |
| L2 冷上下文 | 事件 + 块（与 L1 同构） | 召回后插回 L1 时序 | ≤2 次访问且 72h 未读，蒸馏 |
| L3 稳定记忆 | 三元组，节点即块 | 召回后注入 | 不流出 |

一块在任一层只有一个持有者，没有引用计数。图片和音频是 L2/L3 里的块，
有自己的向量，与文本在同一空间检索。

### 场面

`internal/agent/mainagent/memory/scene_emerge.go`

场面由五个特征构成，权重各不相同：通道 1.0、对话对象 1.0、工具 0.8、话题 0.4、时段 0.2。
同一指纹出现两次才建场面（`minSceneEvidence = 2`），一次性的交互不建。
归属阈值 0.5，唤起阈值 0.35；重现时强度 +1，久不重现按半衰期衰减。

两个入口并行：插件在注入点声明（如 `chan:qq/peer:group_1`），或者指纹自行聚类。
声明场景只从键本身解析特征，不吸收整轮指纹。吸收之后它会以接近 1.0 的相似度
匹配后续所有同类轮次，自行聚类那条路就长不出更细的场面。

### 九个阶段

常量定义在 SDK：`third_party/hologramagentsdk/sdk/plugin.go`；分层调度在 `internal/agent/agent/stagekernel.go`

| 层 | 阶段 | 时机 | 插件可做 |
| --- | --- | --- | --- |
| Input | `on_input` | 消息到达 | 黑名单、限流、短路回复 |
| LLM | `pre_action` | 上下文就绪，调 LLM 前 | 注入外部数据 |
| LLM | `post_action` | LLM 返回文本与工具调用 | 敏感词过滤、强制改向 |
| LLM | `on_llm_call` | LLM 请求发出前 | 改请求、审计 |
| Tool | `on_toolcall` | 工具调用受理 | 拦断、改参 |
| Tool | `before_toolcall` | 单个工具执行前 | 审计、拒绝、改参 |
| Tool | `after_toolcall` | 单个工具执行完 | 脱敏、排序 |
| Output | `before_output` | 最终文本就绪 | 格式适配 |
| Output | `after_output` | 已发送 | 统计 |

内循环是 `post_action → [before_toolcall → 执行 → after_toolcall] → post_action`，
模型不再调工具、全部被拒、或达到上限时退出。

## 虚拟化分层

内核里真实事实只有一份，每个 agent 实例看到的是**按它的 agentID 算定的虚拟对象**。
授权、可见性、裁剪都在虚拟对象里，基座（`internal/agent/agent`）不持有任何授权表。

```text
真实事实（各自持有自己的表）
  plghost（internal/plugin）      插件 / 插件工具 / 插件授权
  device（internal/kernelmod/device）  设备 / 通道 / inputch 归属 / 输出授权 / 工具授权
  registry（internal/agent/registry） 内核族工具（Handle 指向基座方法）
         │
         │  VirtualDevice(agentID) · VirtualPlugins(agentID)
         ▼
虚拟对象（每实例一份，实例化时算定表，之后查表）
  DeviceView     → 通道 / 设备 / 工具 / 授权可见性
  virtualHost    → 插件可见性
         │
         ▼
基座（internal/agent/agent）：拼提示词、调度 LLM、渲染虚拟对象给的表、
                               把调用交回 DeviceFace.Execute
```

几条硬约束（都是实测踩过之后立的）：

- **授权表归被裁剪的那一层**，不归基座。输出通道授权与工具/插件六档授权都在
  device；插件可见性在 plghost。
- **类型不搬运授权**。五个 agent 类型（main / resident / rtchild / worker /
  safemode）只构造自己的业务；授权由 `registry.Instantiate` 一处收口从创建参数
  转交，用**实例真 id**登记（不是 `arg["id"]` —— 对 worker 那是任务 id）。
- **子实例未声明输出授权 = 无授权**；根实例未声明 = 完整授权。
- **悬空/未分配通道挂在 agent0**（`agentID` 全 0，`type=kernel` 的内部虚拟 agent）。
  `input_channels` 的 `unassigned` 视图读它的表；根 agent 不再兜底持有。
- **提示词段的插件裁剪在基座**（`Agent.PromptSections()`），所有类型共用同一入口，
  不在各类型里各写一份。

## 技能与安全

**技能（skill）** 是给模型的操作说明书，采用渐进披露：提示词常驻紧凑技能索引，
模型调插件工具前先 `skill_info("名称")` 读 `SKILL.md`，长文档再按 `section` 按需读章节。
内核 `skill` 模块（19 个装配模块之一，第 2 层）持有唯一事实表与全部文件写入，来源分三类：
kernel（内嵌 6 条恒激活）/ plugin（随插件 `skill/` 目录或 SDK 注册，owner 绑定插件名，卸载自动摘除）/
global（`<data>/skills` 用户池）。每个 agent 实例有按 agentID 算定的虚拟技能视图（`DeviceFace.SkillView()` / `Agent.SkillView()`）；skill 管理工具（`skillmgr`）仍走实例工具/插件授权，子实例默认不渲染写工具。
可见性与写门禁由 device 统一裁剪；插件通过 `PluginSDK.Skills()` 注册与使用。

**安全** 由内核统一判定，插件只陈述事实与声明档位：

- **声明式安全档位**：插件可声明命名档位（`AllowTools` / `DenyTools` / `SensitiveWords` /
  `ToolSensitiveWords` / `DetectInjection`），按来源身份在注入时选择；权限只能收窄，全局黑名单先判。
- **密钥防火墙与日志脱敏**：模型上下文只见 `sec_xxx` 别名，真实值在执行器内替换，出入双向擦除。
- **执行前闸门与沙箱**：私有工具、路径/网络参数（`PathArgs` / `NetworkArgs`）与外部插件
  `capabilities` 能力组均由内核在执行前校验。
- **安全模式（safemode）**：五个内置 agent 类型之一；主 agent 连续崩溃超限后拉起受限根实例，
  维持最小可用面等待恢复或重启。
- **sudo 授权**：内核内置 `sudo` 模块，支持 `full` / `observe` / `auth` 三档状态；插件注册自己的
  `sudo_require` 触发项与授权请求途径（`RegisterSudoProvider`，像 outputch 一样），每 agent 实例持有
  sudo 栈，支持单项启停、多途径幂等、超时重选、批量验证、验证通过后自动重跑与审计。
- **配置项警告**：插件通过 `Settings().RegisterConfigWarning` 为配置注册警告 handler，内核传入
  当前值/前值/作用域快照并读取 `OK/WARN/ERROR`；WebUI 与 CLI 展示提示，`ERROR` 默认拦截保存
  （显式确认或 `/settings set ... --force` 可继续）。

模块装配共 **19 个模块 / 9 层**：构建期由各模块 `Requires/Provides` 算出依赖图并嵌入二进制，
同层并行启动（`go run ./cmd/homed-depgraph -print` 可复核）。

## 其余

- **通道**：WebUI、命令行、QQ 群与私聊、A2A、IDE 里的 ACP
- **工具**：文件、命令、代码、浏览器（真实 Chrome）、日程、备忘、RSS、音乐
- **模态**：图片、视频、语音、截图、网页

**12 个内置插件**（编译进 `homed`）；其余全部是外部插件，一插件一仓，按需安装 —— 装多少就多出多少工具，因此不在这里钉具体工具数（生产实测 26 个插件 / 284 个工具）。见 [github.com/HologramAgent](https://github.com/HologramAgent)。

## 下载

[Releases](https://github.com/JianFeeeee/HologramAgent/releases) 提供三种变体：

| 变体 | 内容 | 适用 |
| --- | --- | --- |
| **full** | homed + waiter + 桌面 GUI + systemd unit | 单机全功能 |
| **server** | homed + waiter + systemd unit | 服务器（无桌面环境） |
| **client** | waiter + 桌面 GUI | 连接远程 HologramAgent |

- Linux：`.deb`（amd64/arm64）、`.rpm`（x86_64）、`.tar.gz`
- 免安装：`hologramagent_<version>_linux_<arch>.tar.gz`（含 homed/waiter/initconfig）

> **Windows 原生支持已放弃**（2026-12-04）。此前承诺的 NSIS 安装向导从未在
> `release.yml` 里出现（`grep -c windows` = 0），而平台专属原语
> （`ptywin` / `evtfd_windows` / `shmalloc_windows` / `shmpass_windows`）
> 已一并删除。需要 Windows 请用 WSL2 跑 Linux 包。

- 校验：`SHA256SUMS`

macOS 的 `homed` 需在原生 macOS 构建（CGO + sqlite3），发布包仅含 `waiter`/`initconfig`。

## 构建

依赖 Go 1.27+、CGo（go-sqlite3）、Linux。

```bash
make build build-cli    # 守护进程 + CLI
make test               # （本仓零进程内判据；验证请走 scripts/kernel-stress/ e2e）
make install            # 安装到系统
```

`homed` 只能在 Linux 上跑（依赖 fd 继承与共享内存段的段内偏移解引用）。
macOS 要原生构建 `homed`（CGO + sqlite3）。Windows 走 WSL2。

## 许可

以 **AGPL-3.0-only** 发布，全文见 [LICENSE](LICENSE)。

随包的第三方组件保持各自许可，全文在 `/usr/share/doc/hologramagent/licenses/`。

### 随包分发的第三方组件

| 组件 | 许可 | 位置 |
| --- | --- | --- |
| Chinese-CLIP ViT-B/16（ONNX 产物） | Apache-2.0 | `/usr/lib/hologram/models/chinese-clip-vit-b16-onnx/` |
| ONNX Runtime（`libonnxruntime.so`） | MIT | `/usr/lib/hologram/onnxruntime/` |
| jieba 词库（内嵌进二进制） | MIT | 源码 `internal/jiebalib/jiebadict/` |
| Go 依赖（go-sqlite3、gojieba、bubbletea 等） | MIT / BSD-3 / Apache-2.0 | 均为宽松许可，与 AGPL-3.0 兼容 |

发行包在 dep/rpm 元数据里声明本包许可为 `AGPL-3.0-only`。
