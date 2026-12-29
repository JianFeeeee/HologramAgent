# GUI 改造计划与进度

> 本文件是 GUI（`cmd/gui`）当前改造的**单一事实来源**：做完了什么、为什么这么做、
> 哪些结论是实测得到的、哪些还没做完。
>
> 相关文档：
> - `cmd/gui/DESIGN-NOTES.md` —— 借鉴 PiDeck 的设计与实现
> - 判据：`cmd/gui/*.test.mjs`，`npm test` 全绿为准（21 个判据文件 / 350 条断言）

---

## 一、当前状态

分支：`feature/gui-align-webui-glass`（从 main 开出，对齐 WebUI 的 12 月更新）

最近提交：

| 内容 |
|---|
| **对齐 WebUI 12 月更新**（A–H 八项，见 2.6） |
| 反代入口改应用内窗口 + 带凭据（2.7）；纯函数模块抽离（2.8） |
| 窗口三键/拖拽自实现、关掉 app-region（2.9） |
| `/kernel` sections 兼容层（2.10）；主题系统 mono 默认（2.11） |
| 星图块视图适配 + 标签避让（2.12）；消息重复气泡修复（2.13） |
| 插件页系统操作重构 / 运维页面板 / 侧栏分区、排序（2.14） |
| 修启动期误判服务端未启动；keybd_event 类型名致组合键全废 |
| computeruse 补高级操作（两端 9→18）；修 HiDPI 坐标；记录 PiDeck 借鉴 |
| 加载动画改三点式 + 新增系统通知 |

判据：`cd cmd/gui && npm test` —— **21 个判据文件 / 350 条断言全绿**
（`test-live` 另有 chat-perf / protocol-align 两组，需要真实后端）。

---

## 二、已完成

### 2.1 computeruse 能力面：9 → 18 个动作

此前 GUI 侧（`cmd/gui/main.js`）与 waiter 侧（`cmd/waiter/device.go`）都只有
9 个基础动作，与业界 computer-use 的基本盘差距明显。

GUI 侧现支持 **18 个**（已用脚本从 `main.js` 的 `case "computeruse"` 块精确提取核对）：

```
click       doubleclick  rightclick   middleclick  tripleclick
move        hover        drag         mousedown    mouseup
scroll      keypress     hotkey       combo
type        wait         sleep        display
```

waiter 侧（Linux）为 **20 个** —— 比 GUI 多 `middle`、`right` 两个
「button 简写形式」，少 `physical` 相关处理；其余一致。

要点：

- **拖拽分步移动**（默认 12 步，上限 60）。一步到位会让 canvas 拖拽、列表排序、
  滑动条失效 —— 这类应用依赖中间 `mousemove` 事件。
- **组合键归一化**（waiter 侧 `normKeySpec`）。旧实现把模型给的 key 字符串原样丢给
  `xdotool key`，于是 `"Ctrl+C"`、`"ctrl + c"`、`"CTRL-C"` **全部失效**。
- **`type` 加 `--clearmodifiers`**（waiter 侧）。避免残留的 Ctrl/Alt 把后续输入
  变成快捷键。
- **scroll 修正**（两端）。旧实现固定滚 `click 4/5`，忽略方向语义也不支持横向。

### 2.2 修 HiDPI 坐标错位 ⚠️ 重要，详见第五节

截图给模型的是**物理像素**，Win32 坐标 API 在 Electron 里也是物理像素，
**不需要换算**。详见第五节的实测与踩坑记录。

### 2.3 修启动期误判「服务端未启动」

`isServerRunning()` 原硬编码 `http://localhost:8080/`。实测该部署下：

```
localhost:8080      -> 000 连不上
192.168.2.60:8080   -> 302 正常（homed 跑在 WSL 里）
```

于是每次启动都：探测失败 → 误判服务没起 → 拉起 GUI 旁并不存在的 `homed.exe`
→ 干等 8s 超时 → 打印 `homed failed to start within timeout`。
该 ERR 曾累计出现数十次（实测 40+ 次，日志轮转后计数会变），
且是 `gui.log` 里唯一的错误项。

改法：按 `connections.json` 里已配置的连接（当前优先）探测，命中即在线；
服务可达时跳过 homed 自动拉起；无本地 homed 可执行文件时不再空等超时。

实测验证：修复后启动日志为 `server reachable, skip homed autostart`，该 ERR 消失。

> 这条很可能就是此前「聊天链路有问题」的根因 —— GUI 自以为服务端由自己托管，
> 实际聊天依赖的是 `connections.json` 里的连接。

### 2.4 修 keybd_event 类型名致组合键全废

koffi 不认 Win32 头文件里的 `byte`：

```
"void keybd_event(byte bVk, ...)"    -> Error: Unknown or invalid type name 'byte'
"void keybd_event(uint8 bVk, ...)"   -> 正常
```

原代码用的正是 `byte`，且整段包在**空 catch** 里，于是 `keybd_event` 恒为 null，
所有组合键返回 `keybd_event unavailable`。

这个 bug 极难发现：单键 click/move/scroll 走 `mouse_event`，完全不受影响。
现在签名解析失败会打日志，不再静默。

### 2.5 模式 A：agent 独立光标 + 后台注入（**代码已通，效果待验证**）

见第三节。

### 2.6 对齐 WebUI 2026-12 的八项（A–H）

WebUI 在 2026-11-16 之后有一批提交，GUI 此前**全部落后**。逐条对到 GUI 后分三类：

**类别一：聊天链路的真实缺陷**（症状肉眼可见）

| # | 症状 | GUI 根因 | 对齐来源 |
|---|---|---|---|
| A | 工具卡**永远停在「调用中」**，无参数无结果 | 只监听 `tool_call` SSE，而该事件在 `5f74271c` 之后**全仓已无发布者**；真正的事实走 stage `before/after_toolcall`，GUI 没接 | `09123e3b` |
| B | 工具卡全堆在正文之上，看不出「思考→调工具→看结果→再思考」 | 渲染固定 `推理 + 全部工具卡 + 正文` | `ada07f05` |
| C | 复杂任务（多工具、100s+）POST 超时/504 | 走同步 `/chat`，超时 120s；反代约 26s 就切 504 | `f1cb4cb8` |
| D | 刷新/重连后助手回复丢失；流式「跑完才一次性显示」 | 30s 整页重拉 + 按 seq 命中就**整体替换**本地流式消息 | `9f87e69d` / `ada07f05` |

**类别二：与内核现状不符的界面**

| # | 症状 | 根因 | 对齐来源 |
|---|---|---|---|
| E | 运行态画「排队/中断/栈/L1–L4 四级队列」—— 这套调度模型**重构后已不存在** | 仍是老模型；重构后的内核按 `agentID` 虚拟化，没有全局栈顶/四级队列 | `09123e3b` |
| F | 「运行时长」恒为 0 / 显示 `-` | 读 `/status.startedAt`——那是 **webui 插件进程**的存活时间，不是内核的 | `a287b274` |

**类别三：可用性打磨**

| # | 内容 | 对齐来源 |
|---|---|---|
| G | 聊天输入框 `<input>` → `<textarea rows=1>` + 自增高（多行消息原本根本写不了） | `566492c1` |
| H | 独立「运维」页：更新/重启/关机 + 实时日志 + goroutine 栈 | `0c77f0fb` / `d66d32eb` |

#### A/B/D 的关键判断：工具卡的权威来源是历史，不是 SSE

这是本轮最重要的一条结论，写下来免得后人重走弯路。

服务端才是工具卡事实的持有者（`internal/plugins/webui/handler_chat.go`）：

```
on_toolcall   阶段 → 建卡（status="running"，带 call_id）
after_toolcall 阶段 → 按 call_id 回填 result 与终态（ok/error）
output 阶段        → 追加 text 块，正文落库
```

而 SSE 的 stage 帧只带 `{phase, tool}`，**没有** call_id / args / result。
所以客户端**不可能**靠自己把工具卡收尾。

WebUI 的做法是轮询 `/chat/history`（`after=` 游标 + `limit=1` 探尾部），把服务端
已回填的那份合并进本地流式消息。GUI 原先 30s 整页重拉、且命中即整体替换 ——
这正是 D 的根因（30s 一次，且替换会抹掉已累积的正文）。

现在 GUI 的路径：

```
pollChatIncremental()
  ├─ GET /chat/history?after=<seq>   只拿新增
  ├─ GET /chat/history?limit=1       探尾部（回填是原地修改，不产生新 seq）
  └─ ChatReconcile.reconcile()       按 seq 对账合并
```

三条必须守住的合并语义（判据见 `chat-reconcile.test.mjs`）：

1. 服务端的工具结果必须覆盖本地「调用中」；
2. 本地正在流式的正文**不能**被服务端旧正文抹掉；
3. `blocks` 从服务端同步（时序块的唯一来源）。

`tool_call` 那条 SSE 分支保留但已标为死分支 —— 留着是为了让后来人看到
「为什么这里不能加逻辑」，而不是删掉后重新踩一遍。

#### E 的关键判断：不画不存在的调度模型

原运行态面板画「排队 / 中断 / 两级抢占 / 四级中断队列 / 中断栈」—— 那是
**旧内核的调度模型**。重构后内核按 `agentID` 虚拟化：主 agent、驻留子、rt 子
并发跑，各有自己的现场，不存在全局栈顶或四级队列。

继续画等于**把多 agent 并发现场抹成一个不存在的单线程**。所以改成
「每个 agent 一条阶段管道」，stage 帧按 `payload.agent_id` 分桶。

#### F 的关键判断：uptime 的口径

`/status.startedAt` 来自 `webui.Handler.startTime`，是**插件进程**的启动时刻。
插件被重启过、或连的是别人的内核时，它与内核真实运行时长分叉。

权威源是 `/kernel.start_time`（内核实例 `a.startedAt`）。`/kernel.uptime`
（Go duration 字符串）作为兜底，前端解析成毫秒后可自走 ticker。

---

### 2.7 反代入口：应用内窗口 + 带凭据（2026-12-13）

用户指出两个错误判断，都已修正：

**① 不该甩到系统浏览器。** 反代页的用途就是打开插件 UI。弹到系统浏览器
意味着用户要在两个应用之间切换、且在浏览器里没有本应用已建立的会话。
WebUI 用 `target="_blank"`，在浏览器里天然是"同上下文开新标签"——
桌面端要还原的是这个语义。

**② 应该带 key。** 原先我把凭据从链接里剥掉了（理由是"用户自己有会话"
—— 见 ① 的错误前提）。服务端 `proxy.go` 的 authorizeProxy 接受三种凭证，
其中 `?__token=` 与 `X-API-Key` 是同一把密钥，正是"点一下就打开"用的。

实测链路（公网门户 `https://homeagent.jianfgit.xyz`）：

    POST /api/v1/login               → Set-Cookie: homeagent_session=…
    setAuth 写入 session.defaultSession    ← 关键：写进 cookie jar
    反代页点「打开」→ openServiceUi() → window.open
    setWindowOpenHandler 放行 → 应用内新窗口（同 session）
    GET /qq/                          → 200 + 完整插件 UI（真实群消息）

**踩过的坑：`partition: "persist:external"`**

我一开始给新窗口加了独立 session 分区，理由是"避免第三方页面读主窗口的
localStorage"。实测发现它把**门户登录 cookie 也隔离掉了** —— 弹出的窗口
直接返回"需要先登录门户"。而"打开插件 UI 并保留登录态"正是改应用内打开的
全部理由，等于把刚修的东西又破坏了。

正解：用默认 session。隔离靠 `contextIsolation` + 无 node + 无 preload，
不是靠分区；而 localStorage 本来就按 **origin** 隔离（`file://` 与
`https://` 不同 origin），不存在"第三方页面读主窗口 localStorage"的风险。

**跨域时的行为（正确，不是 bug）**

反代入库与当前连接不同域时，cookie 不共享（浏览器同源策略）。此时要么
`?__token=` 生效，要么提示用户先登录门户。实测：连接指向
`192.168.2.60` 而入口在 `homeagent.jianfgit.xyz` 时，后者 401 —— 那是
正确的安全边界。

### 2.8 新增的纯函数模块（判据要求）

| 文件 | 职责 | 判据 |
|---|---|---|
| `renderer/chat-reconcile.js` | 服务端消息 → 本地列表的增量对账（UMD，零全局依赖） | `chat-reconcile.test.mjs` |
| `renderer/ops-layout.js` | 运维页布局模板（输入状态 → HTML） | `ops-layout.test.mjs` |
| `renderer/plugin-config.js` | 插件配置弹框表单（每种字段类型 → 控件） | `plugin-config.test.mjs` |

为什么必须抽出来：仓库纪律禁止「读源码文本做断言」。这两段原先内联在
`app.js` 里，判据只能切字符串数 `<div>` —— 而它们真正要钉住的是**合并语义**
与**危险操作的可达性**，那是行为契约，不是文本形状。

（`chat-layout.js` 当初抽出来的理由完全一样，见该文件头部注释。）


### 2.9 窗口三键与拖拽：弃用 -webkit-app-region（2026-12-13）

两轮教训合起来写清楚：

**症状**：自绘标题栏（`frame: false`）的三个窗口按钮点不动 —— 最小化/最大化
全无反应，只有 ✕ 偶发能用。

**走错的路**：以为是 CSS 问题，反复改 `-webkit-app-region` 的层级/取值，
三层都验证算出 `no-drag`，CDP 派发点击也能触发 `click` 事件 —— 但**真实鼠标**
就是不行。期间还用 `WindowFromPoint / IsIconic` 做过真实鼠标验证。

**根因**：`-webkit-app-region: drag` 会让该区域吞掉真实鼠标命中，子元素即使
显式 `no-drag` + `pointer-events: auto` 也拿不到。这是 Electron/Chromium 的
已知行为，靠 CSS 绕不开。

**改法**：彻底弃用 app-region：
- CSS 删掉全部 app-region 声明；
- 可拖区域标 `data-drag`（顶栏、侧栏 logo）；
- 渲染进程 `pointerdown`/`mousedown` → `window.homeagent.win.dragStart()`；
- 主进程用 `screen.getCursorScreenPoint()` 16ms 轮询光标并移动窗口；抬起 → `dragEnd`。

**又踩一坑**：主进程里写 `_dragMoves = (_dragMoves || 0) + 1` 但**忘了声明** ——
strict 下 ReferenceError 被 try/catch 吞掉，拖拽静默失效（日志只有 dragStart，
一次 tick 都没跑）。补上 `let _dragMoves = 0` 后实测窗口移动 144,96。

**验证**（真实鼠标）：最小化 `IsIconic=True`、最大化 `IsZoomed=True`、
拖拽 `delta=144,96`。

判据：`window-liveness.test.mjs` 断言「CSS 不再有 app-region / 有 data-drag /
渲染层双绑 pointerdown+mousedown / 主进程 IPC / preload 暴露」。

### 2.10 「配置了后端还是显示没有配置」：/kernel sections 兼容层

内核在「状态面注册表化」重构后，把 `llm / runtime / memory / documents /
text_memory / knowledge` 从 `/kernel` 的**顶层字段**移进了 `ks.sections[key]`。
WebUI 在 2026-11-18 就补了兼容层（把 sections 平铺回顶层），**GUI 一直缺**：

- `k.llm` 全是 undefined ⇒ 页面显示「未配置 / 0 / 未初始化」。

修复：`flattenKernel()` 在 5 处 `state.kernel` 赋值后把 sections 平铺到顶层
（仅当顶层缺失）。顺带修知识库计数——插件化后的形状是
`{available, stats:{knowledge_count}}`，不再是顶层 `item_count`，
补 `knowledgeCount()` 兼容两种形状（app.js 两处 + chat-layout.js 一处）。

### 2.11 主题系统：mono 黑白配色成默认 + accent 收敛到 --accent-rgb

GUI 一直没跟上 WebUI `76e6309f`（2026-09-14「默认配色改黑白」）：

- 缺 `mono`（黑白灰）配色；未设 `data-color` 时沿用 `:root` 的樱粉 ⇒ 首次
  打开就是一片粉。现在 `mono` 是默认（启动与外观段都主动 setColor）。
- `--glass-border / --glass-hover / --shadow-glow / --grad-*` 里硬编码了
  `rgba(255,127,172,x)` —— 换成 cyan/violet 也不变（残留粉色）。
  收敛为 `--accent-rgb` / `--accent-strong-rgb`，各配色块自己声明。

实测：default → accent #2f333b / glass-border rgba(0,0,0,.1)；
cyan → glass-border rgba(15,118,110,.22)。

### 2.12 星图「暂无记忆数据」+ 标签糊成一片

`/memory/graph` 早就改成**块视图**（`{entities, relations, memory_blocks,
memory_block_edges}`），旧字段 `nodes` 读的是已停双写的 entities 表。
WebUI 在 2026-10-08 补过 `smAdaptGraph` 把块归一成节点/边，GUI 一直没有 ——
判空看 `resp.data.nodes` ⇒ 永远空 ⇒ 显示「暂无记忆数据」。

修复：`smAdaptGraph()`（块→节点、只留两端都在的活跃边、mention_count 用度数
回填），判空改看 `memory_blocks`。实测 800 节点 / 19 边。

**随之暴露**：GUI 给每个节点都建了 sprite 且全显示 ⇒ 800 个文字糊成一片。
补 `starmapUpdateLabels()`：按重要度（悬停/选中优先 → mention_count 降序）
做屏幕矩形碰撞避让，重叠就隐藏，上限 42 个，4Hz 节流。

### 2.13 消息重复气泡：去重改为「未同步尾部」匹配

实测 `state.messages` 末尾有两条一样的 assistant：一条 `seq: null`（SSE 落下的）、
一条 `seq: 12395`（轮询拿到的）。

原因：3s 轮询在流式还没完时撞上服务端已落库的同一条，内容不等（本地还是短的
中间态）⇒ 旧的去重只看「最后一条」不认 ⇒ 服务端那条被**追加**；随后 SSE final
又把本地补成完整内容 ⇒ 两条一样。

修复：`chat-reconcile.js` 的 dedupe 改为在整个**未同步尾部**（连续无 seq 的本地
消息）里找匹配：角色相同且「内容完全相同」或「本地是服务端的前缀」（流式中途）。
一旦遇到带 seq 的消息就停止匹配 —— 已同步区里两条同文的真实消息不会被误合并。

### 2.14 其余 UI 修复（用户逐条指出）

- **运维页面板下面空一大块**：全局 `pre { max-height: 400px }` 是给正文代码块
  用的，但日志/堆栈本来就是「有多少显示多少」的容器。`.ops-log { max-height: none }`
  ⇒ 高度 400 → 619（填满）。
- **插件页「系统操作 / 健康检查」**：原是两张卡（上面两个按钮、下面写"点击上方
  按钮运行"），重载插件按钮还写了两遍 `class` 属性、`<p class="muted";font-size:13px>`
  分号跑出属性外；`runHealthcheck` 把 `/chat` 的整段 JSON 塞进 `<pre>`。
  改为一张卡两行「标题 + 说明 → 右侧按钮」，结果落在同卡下方；结构化 checks 走
  `renderHealthResult`，否则 Markdown 渲染回复文本。
- **侧栏**：7 个图标排一列没有分组 ⇒ 改为「主区（对话/概览/插件/设置/适配器/运维/
  内核）— 分隔 — 次区（设备/人设/反代）— 分隔 — 连接/EN」。次区三图标**贴底、
  从下往上堆**（两个 `margin-top:auto` 会平分剩余空间，让图标漂在中间）。
  logo 顶部留白 12px（原来 2px 几乎贴边）；图标 40→36px 让底部能装进 860px 窗口；
  `stroke-width` 统一为 2。
  WebUI 明确删掉的「侧栏主题/调色盘入口」一并删除（设置页外观段已有）。
- **连接表单**：`requireAPI` 是 `validAPIKey || validSession`（两把钥匙开同一扇门），
  原来把「账号密码」和「API 密钥」都摊开填。改成单选二选一，保存时只存当前那套。
  apikey 模式下把 `X-API-Key` 也交给主进程 `setAuth` 的 headers
  （主进程请求不经渲染层 api()）；`setAuth` 在 headers 非空时不再清空 authRule。
- **玻璃化**：补上 GUI 完全缺失的 `--glass-sheen`（内高光）—— 那是「玻璃」与
  「半透明色块」的区别所在；按钮/页签/气泡/输入区/工具卡按 WebUI 的决策逐个玻璃化，
  `.card` 退化为分组容器，表格/输入框去硬边框改内发光。
- **顶栏**：品牌+连接胶囊+大片空白+EN → 面包屑（品牌作次级小字、当前页做标题）；
  连接胶囊与 EN 挪到侧栏底栏。`/status.startedAt` 是 webui 插件进程的存活时间，
  运行时长改读 `/kernel.start_time`。
- **页签 7 → 4**：删「记忆」「上下文」，「终端」+「运行中命令」合并成「命令」双栏。
- **消息渲染**：补 WebUI 的 `blocks` 顺序兜底（无 call_id 时按出现顺序取工具卡）；
  `statCard` 长文本变体（判据是"是不是短 KPI 值"而不是"长度 > N"）。

**只被测试使用的，连测试断言一起删**

判据不该成为死代码的"免死金牌"：

- `.loading` / `.loading-spinner` 两个旧 CSS 别名（生产代码早已全部换用
  `ha-dots`/`live-spinner`，只有 `loading-notify.test.mjs` 断言它们存在）→
  删别名 + 删那条断言。
- `@keyframes haDotFloat` / `haSweep` —— 只被判据断言"定义存在"，
  没有任何 `animation` 引用 → 删。
- `renderer/computeruse-actions.js` —— 一个 renderer/ 目录下、但只有
  `computeruse.test.mjs` 会 `require` 的文件（应用运行时不加载它）。
  按"只给测试用就删掉"的规矩删除该模块，期望动作清单内联回测试本身。

---

## 三、模式 A：agent 独立光标（进行中）

### 3.1 目标

现有 `computeruse` 走 `SetCursorPos` + `mouse_event`，**会抢走用户的真实鼠标**，
agent 一干活用户就没法用电脑。

模式 A 的目标：GUI 自绘一个 agent 专属光标（mascot 形象），实际输入通过
`PostMessage` 直接投递到目标窗口句柄，**用户真实鼠标全程不动**。

### 3.2 新增文件

| 文件 | 职责 |
|---|---|
| `cmd/gui/agent-cursor.js` | 透明置顶层窗口 + mascot 指针 + 移动/点击脉冲动画；记录上次命中的窗口句柄 |
| `cmd/gui/agent-inject.js` | 两种注入路径：`SendInput`（默认）与 `PostMessage`（后台）；含用户活动感知 |

### 3.3 配置

`gui-prefs.json` → `deviceBridge.agentCursor`：

| 键 | 值 | 行为 |
|---|---|---|
| `mode` | `"sendinput"` | **默认**。`SendInput` 注入系统输入队列，可靠性高（Chromium/游戏都能操作）。代价：会移动真实光标，故先等用户停手 |
| `mode` | `"overlay"` | `PostMessage` 直投窗口句柄。用户鼠标纹丝不动，但自绘界面常忽略合成消息 |
| `mode` | `"real"` | 保留旧代码路径（兼容） |
| `deferMs` | 数字 | 用户活动时最多等多久（默认 3000，上限 10000）。0 = 不等待 |

> 为什么默认改成 `sendinput`：用户要求「可靠 + 用户正在操作则暂缓」。
> 参考 `Pal-AI-Lab/Coopanion`。
>
> ⚠ 实测发现：`GetLastInputInfo` 是**全局**的，agent 自己的 `SendInput`
> 也会被算作「用户输入」，若不排除则**永远处于「用户正在操作」状态**。
> 已按 Coopanion 的三重判定修正（ownTick / ownCursor / 无符号差值）。

### 3.4 已验证（端到端）

用假网关（自实现 WS 服务端）下发 computeruse 命令，GUI 执行并回执。
两轮合计：

**overlay（PostMessage）路径**：8/8 有响应，错误处理正确 ——
无窗口时报「WindowFromPoint 返回空」，而不是静默回退到真实鼠标。

**sendinput 路径**（当前默认）：8/8 有响应，回执形如
`sendinput click @ (300,300)` / `sendinput typed 2 chars` /
`sendinput drag (100,100) -> (400,300)`。

### 3.5 ⚠️ 未完成：真实点击效果未验证

当前执行环境**没有可供注入的可见目标窗口**
（`WindowFromPoint` 对所有坐标返回 null，`GetCursorPos` 读回 0,0）。

**因此：「点击真的落到目标窗口上」这一步尚未被证明。** 需要在有交互桌面的
会话里跑一个端到端测试：

> 打开记事本 → agent 点它 → 输入文字 → 截图回读验证

同时验证「`overlay` 模式下用户鼠标位置在全过程未变」。

### 3.6 设计取舍（明确的边界）

- **两种注入的适用范围不同**：
  - `sendinput`（默认）：注入系统输入队列，等价真实硬件事件。
    Chromium/Electron 自绘界面、多数游戏都能接收 —— **可靠**。
    代价：会移动用户真实光标，故先等用户停手（`deferMs`）。
  - `overlay`：`PostMessage` 直投窗口句柄，用户鼠标纹丝不动。
    但自绘界面常忽略合成消息 ⇒ 只能操作原生 Win32 程序。

  > 本仓曾把「自绘界面点不动」写成「Windows 消息模型的硬限制」——
  > **那个说法是错的**，它只是 `PostMessage` 这条 API 的限制。
  > 用 `SendInput` 就不受此限（参考 Coopanion）。

- **不做静默降级**。无论哪种模式，失败即 `status=error` 并说明原因，
  不会自作主张换成另一种注入方式。
- **`sendinput` 模式下用户正在操作会暂缓**（而不是硬抢）：
  轮询等到用户空闲，超时则跳过本次操作并报错。
  已在 `agent-inject.js` 中排除「自身注入被误判为用户操作」的陷阱。
- **`overlay` 模式下键盘类动作依赖先前的鼠标操作**。
  `keypress`/`hotkey`/`type` 不带坐标，而该模式不移动真实光标，
  所以 `GetCursorPos` 拿到的是**用户自己**的光标位置；
  故记录「上次鼠标操作命中的 hwnd」，键盘动作投递到那里。从未点过则报错。

### 3.7 跨平台状态

| 平台 | 状态 |
|---|---|
| Windows | 已实现（sendinput 默认 / overlay 可选；真实效果待验证） |
| Linux | waiter 侧仍是 `xdotool`，**会动真鼠标**。未做独立光标 |
| macOS | 同上 |

---

## 四、待办

### 4.1 优先：修 `deferMs` 读取不生效

实测：`gui-prefs.json` 里 `agentCursor.deferMs = 0`，但命令仍按默认 3000ms
暂缓（回执写「已等待 3000ms」）。`loadGuiPrefs()` 会重建对象且**不透传
`agentCursor` 字段**，导致读取永远拿到默认值。

- [ ] `loadGuiPrefs()` 透传 `deviceBridge.agentCursor`
- [ ] 判据：配置 `deferMs:0` 时不得进入暂缓路径

### 4.2 验证 sendinput 的真实效果

当前环境无可注入的可见目标窗口（`WindowFromPoint` 恒返回 null，
`GetCursorPos` 读回 0,0），故「点击真的落到目标窗口上」尚未证明。

- [ ] 端到端测试：打开真实应用 → 点它 → 输入 → 截图回读
- [ ] 断言：`overlay` 模式下全过程用户鼠标位置未变
- [ ] 判据：固化进 `npm test`（需能在无桌面 CI 环境跳过）

### 4.3 服务端配合（待服务端同步）

- [ ] 放开 `device.go` 的 action 白名单（schema enum + switch default 双重限制）
- [ ] 透传新参数 `tox`/`toy`/`steps`/`dx`/`ms`/`physical`
- [ ] 统一 scroll 方向语义（服务端写「正=向下」，Windows 惯例是正=向上）
- [ ] 把坐标约定写进注释（防重蹈 `/scale` 覆辙）

> ⚠ 不改白名单，则新增的 11 个动作**根本下发不到设备**。

### 4.4 设置页

- [ ] `agentCursor.mode` / `deferMs` 的 UI（目前只能手改 `gui-prefs.json`）

### 4.5 可选增强

- [ ] `main.js` 显式调 `SetProcessDpiAwarenessContext(-4)`，不依赖 Electron 默认值
- [ ] mascot 姿态：思考 / 等待 / 出错
- [ ] 动作解析容错：未知动作丢弃而非整条失败
- [ ] mascot 待机自主行为：闲置时轻微眨眼/呼吸
- [ ] Linux 侧若也要「不抢鼠标」，需 Wayland + uinput 虚拟设备
      （X11 下做不到 —— XTEST 合成的是真实设备事件）

### 4.6 其它已定位但未修

- [ ] `overlay` 模式下键盘类动作「必须先点过」的限制可放宽：
      可改为「取当前前台窗口」作为兵底，而不是直接报错。
- [ ] `real` 模式与 `sendinput` 模式代码重叠较多，可考虑合并；
      目前保留 `real` 仅为兼容旧路径，实际上与 `sendinput` 行为重复。
- [ ] `p3.js` / `p4.js` 是 2026-10-05 遗留的临时补丁脚本（未被跟踪），
      确认无价值后删除，避免占坑。

---

## 五、坐标空间：实测结论与踩坑记录 ⚠️

**结论：截图给模型的像素、Win32 坐标 API 的坐标，是同一个坐标系 —— 物理像素。
不要换算。**

实测证据（Electron 主进程内，192 DPI / 200% 缩放屏）：

```
Electron screen API (DIP) : 1260 x 840    scaleFactor=2
GetSystemMetrics          : 2520 x 1680
SetCursorPos(200,200)  →  GetCursorPos 读回 (200,200)      ← 恒等，不缩放
```

原因是 Electron 主进程是 **per-monitor DPI-aware**，此感知下 Win32 坐标不做虚拟化。

### 踩坑：曾经加错的 `/scaleFactor` 换算

本仓曾在 `main.js` 加过：

```js
absX = ox + rawX / scaleFactor   // ← 错的
```

理由是「SetCursorPos 期望 DIP」—— **那个前提不成立**，DIP 行为只出现在
DPI-*unaware* 进程里。加了之后反而把原本正确的点击改坏：200% 缩放屏上
点 (600,400) 会被送到 (400,267)，**越靠右下偏得越远**。

已改回 `physical ? rawX : rawX * scale`，并在 `computeruse.test.mjs` 加判据
防止回退（检测 `/scale` 是否回来了）。

### 为什么会误判（重要）

**在普通 node 进程里测同一个函数，读到的是 1260×840**（虚拟化后的值），
会让人以为 Win32 用 DIP。**必须在 Electron 内测** —— 同一份代码，
不同进程的 DPI 感知状态不同，答案也不同。

同理，`python`/`go` 等非 DPI-aware 宿主里测同样不可作为依据。

---

## 六、端到端测试方法（可复用）

不依赖真实服务端，用自实现的假网关驱动 GUI：

1. 起一个最小 WS 服务端（自实现 HTTP `Upgrade` 握手 + 帧编解码）
2. 改写 `gui-prefs.json` 指向它，并置 `deviceBridge.authorized = true`
3. 启动 GUI，等 `hello` / `bind` 完成
4. 下发 `{op:"cmd", cmd_type:"homeagent", command:"computeruse {...}"}`
5. 读取 GUI 回的 `{op:"cmd_result", status, output, error}`

### 两个踩过的坑

- **服务端→客户端的帧不能加掩码。** RFC 6455 只要求客户端→服务端掩码。
  照抄 GUI 主进程（客户端方向）的 `sendDeviceFrame` 会导致 GUI 解不出。
- **客户端→服务端的帧是掩码的**，解帧时必须先解掩码。

---

## 七、koffi 3.x 使用约定（踩坑记录）

| 事项 | 正确做法 | 错误做法 / 现象 |
|---|---|---|
| 类型名 | `uint8` / `int32_t` / `long` | `byte` → `Unknown or invalid type name` |
| 指针参数 | 传 **Node `Buffer`** | 传普通 JS 对象 → **不写回**，读回仍是原值 |
| 结构体 | `koffi.struct(name, {...})` 后传普通对象 | 重复 `koffi.struct("POINT")` → `Duplicate type name` |
| 字符串 | `Buffer.from(s + "\0", "utf16le")` | `koffi.alloc(str)` 把 str 当**类型名** |

**指针参数必须用 Buffer** 这条尤其重要：`WindowFromPoint` 若用普通对象，
会拿不到真实 hwnd ⇒ 点击落到错误窗口上。

跨进程/跨模块重复声明同名结构体会抛 `Duplicate type name`，需 try/catch 换名注册。

---

## 八、环境注意事项

- 本仓库文件多为 **CRLF**。用 Node 脚本打补丁时先 `replace(/\r\n/g, "\n")` 处理，
  写回时按原行尾还原。
- `git status` 会把大量文件标成 `M`，但 `git diff --numstat` 显示 `0 0`
  —— 那是 CRLF 归一化噪声，不是真实改动。**提交前用 `--numstat` 甄别。**
- 本机没有 Go 工具链（`go: command not found`），`cmd/waiter/` 的改动
  **未经过编译验证**，需在有 Go 环境的机器上 `go build ./cmd/waiter` 确认。
- 本会话多数为无头/无交互桌面环境，`WindowFromPoint` / 真实光标相关行为
  **无法在此验证**，需在有桌面的会话实测。
