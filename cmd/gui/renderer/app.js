// 全局 JS 错误捕获（透传到 gui.log 便于诊断）
window.onerror = (msg, src, line, col, err) => {
  try {
    if (window.homeagent && window.homeagent.log)
      window.homeagent.log(
        "JS-ERR " + msg + " @ " + src + ":" + line + ":" + col,
      );
  } catch (e) {}
};
window.onunhandledrejection = (e) => {
  try {
    if (window.homeagent && window.homeagent.log)
      window.homeagent.log(
        "JS-REJ " +
          (e && e.reason ? String(e.reason).slice(0, 200) : "unknown"),
      );
  } catch (e2) {}
};

// ===== State =====
const state = {
  status: {},
  kernel: null,
  settings: {},
  meta: {},
  settingsWarnings: {},
  pluginCfgWarnings: {},
  pluginMeta: {},
  settingsPlugins: ["core"],
  disabledPlugins: [],
  currentView: "chat",
  selectedSection: "core",
  messages: [],
  chatAgent: "",
  _chatHistoryEpoch: 0,
  chatLoading: false,
  chatStage: "",
  _turnWatchdog: null,
  healthResult: null,
  // agentStages：按 agentID 分桶的阶段进度（虚拟化的多 agent 现场）。
  //   buckets[id] = { phase: "...", trail: [...], timer: null }
  //   SSE stage 帧带 agent_id 时进对应桶；无 agent_id 时落根/默认桶。
  //   见 rtAgentBucket / rtAgentPipelinesHtml。
  agentStages: {},
  starmapInit: false,
  starmapLoading: false,
  starmapData: null,
  chatHistory: [],
  terminals: [],
  terminalsLoaded: false, // 终端/命令列表是否已拉过一次（区分“加载中”与“真的没有”）
  cmdHistory: [],
  termScreens: {},
  chatStick: true,
  pendingTools: [],
  eventSource: null,
  chatFinalIdx: -1,
  chatOffset: 0, // 分段历史：当前已加载消息在服务端全量中的起始下标
  chatTotal: 0, // 服务端历史总条数
  chatHasMore: false, // 是否还有更早历史可向上加载
  // chatLastSeq 是增量轮询游标（服务端消息的单调 seq）。
  // 用 seq 而不是下标：chatHistory 有上限（200），超了从头丢，下标会整体
  // 前移；seq 只增不减且随记录落盘，重启后编号不重置。
  chatLastSeq: 0,
  sseLastEventID: "", // 最近一次 SSE 事件 id，断线重连时随 Last-Event-ID 头回传
  lang: localStorage.getItem("ha-lang") || "zh",
  connections: [],
  currentConn: null,
  devices: [],
  displays: [],
  selfDeviceId: "",
  selfGateway: "",
  deviceBridgeToken: "", // 设备接入令牌明文（来自 device-bridge:get），用于 /device/* 的 requireToken
  _notifyState: null, // 本轮通知去重状态 { turnSig, notified }
  _notifySupported: null, // 系统通知是否可用（null=未探测）
  // ---- 星图活动数据源（对齐服务端 /memory/graph/pulse + /runtime）----
  starmapPulses: [], // { mesh, until, kind } 活动脉冲队列
  starmapGrown: {}, // nodeId -> 生长动画截止时间戳（ms）
  starmapLastPulseAt: 0, // 最后一次活动时间（ms），驱动全局呼吸
  starmapPulseSince: 0, // 下次 pulse 的回看起点（unix 秒）
  starmapPulseTimer: null, // /runtime 3s 轮询 id
  starmapActivityTimer: null, // /memory/graph/pulse 10s 轮询 id
  _smPrevSched: null, // 上一拍 /runtime 调度器快照（做差值判定）
};

// ===== I18n =====
window._i18n = {
  navOverview: ["概览", "Overview"],
  navChat: ["对话", "Chat"],
  navPlugins: ["插件", "Plugins"],
  navSettings: ["设置", "Settings"],
  navAdapters: ["适配器", "Adapters"],
  navKernel: ["内核", "Kernel"],
  navDevices: ["设备", "Devices"],
  navPersona: ["人设", "Persona"],
  navProxy: ["反代", "Proxy"],
  navOps: ["运维", "Ops"],
  navLogout: ["退出登录", "Logout"],
  themeToggle: ["切换亮色/暗色模式", "Toggle theme"],
  clickManage: ["点击管理连接", "Click to manage connections"],
  secondsAgo: ["秒前", "s ago"],
  minutesAgo: ["分钟前", "min ago"],
  hoursAgo: ["小时前", "h ago"],
  noConnection: ["未连接", "Not connected"],
  agentAvatar: ["小宅", "Agent"],
  waitingAI: ["等待AI回复...", "Waiting for AI..."],
  noResponse: ["(无响应)", "(no response)"],
  error: ["错误: ", "Error: "],
  requestFailed: ["请求失败: ", "Request failed: "],
  send: ["发送", "Send"],
  queryFailed: ["查询失败: ", "Query failed: "],
  searchFailed: ["搜索失败: ", "Search failed: "],
  getFailed: ["获取失败: ", "Get failed: "],
  createFailed: ["创建失败", "Create failed"],
  createFailedWith: ["创建失败: ", "Create failed: "],
  nameContentEmpty: ["名称和内容不能为空", "Name and content cannot be empty"],
  knowledgeCreated: ["知识「", 'Knowledge "'],
  knowledgeCreatedEnd: ["」已创建", '" created'],
  noContext: ["无上下文", "No context"],
  noSessions: ["暂无终端会话", "No terminal sessions"],
  noHistory: ["暂无命令记录", "No command history"],
  running: ["运行中", "Running"],
  closed: ["已关闭", "Closed"],
  command: ["命令", "Command"],
  status: ["状态", "Status"],
  created: ["创建时间", "Created"],
  uptime: ["运行时长", "Uptime"],
  output: ["输出预览", "Output"],
  time: ["时间", "Time"],
  actions: ["操作", "Actions"],
  name: ["名称", "Name"],
  description: ["描述", "Description"],
  version: ["版本", "Version"],
  details: ["详情", "Details"],
  close: ["关闭", "Close"],
  install: ["安装", "Install"],
  installPlugin: ["安装插件", "Install Plugin"],
  packageUrl: [".hmap 包下载 URL", "Package URL"],
  uploadHmap: ["选择 .hmap 文件上传", "Upload .hmap file"],
  loadedPlugins: ["已加载插件", "Loaded Plugins"],
  noLoadedPlugins: ["暂无已加载插件", "No loaded plugins"],
  loaded: ["已加载", "Loaded"],
  builtin: ["内置", "Built-in"],
  unload: ["卸载", "Unload"],
  installedExternal: ["已安装外部插件", "Installed Plugins"],
  pluginDetails: ["插件详情", "Plugin Details"],
  registeredTools: ["已注册工具", "Registered Tools"],
  systemOps: ["系统操作", "System Operations"],
  reloadPlugins: ["重载插件", "Reload Plugins"],
};

function __(zh, en) {
  return state.lang === "en" ? en : zh;
}
function L() {
  return state.lang;
}

function toggleLang() {
  state.lang = state.lang === "zh" ? "en" : "zh";
  localStorage.setItem("ha-lang", state.lang);
  applyI18n();
  renderAll();
}

function applyI18n() {
  var lang = state.lang;
  // 语言按钮内层有一个 <span class="lang-text">：侧栏图标栏的按钮宽度有限，
  // 直接写 textContent 会把 span 抹掉（下一次切语言就找不到它了）。
  var txt = document.querySelector("#lang-btn .lang-text");
  if (txt) txt.textContent = lang === "zh" ? "EN" : "中";
  document.querySelectorAll("[data-i18n]").forEach((el) => {
    var k = el.getAttribute("data-i18n");
    var m = window._i18n && window._i18n[k];
    if (m) el.textContent = lang === "en" ? m[1] : m[0];
  });
  // 面包屑里的「当前页」也要跟着切（它不是 data-i18n，而是按 currentView 写的）。
  updateBreadcrumb();
}

// ===== 窗口拖拽（自实现，替代 -webkit-app-region）=====
//
// ## 为什么自己做
//
// -webkit-app-region: drag 会让该区域吞掉鼠标命中：子元素即使显式
// no-drag + pointer-events:auto，**真实鼠标**也点不到（CDP 派发能通）。
// 实测三层 app-region 值都正确仍无效，于是放弃这套机制。
//
// ## 做法
//
// 给可拖区域标 data-drag，这里监听 pointerdown：
//   按下 → 上报主进程 dragStart（主进程轮询光标并移动窗口）
//   抬起/失焦 → dragEnd
//
// 按钮等交互元素在按下时**不启动拖拽**（判断 closest("button")），
// 所以它们走普通点击路径，完全不受影响。
(function bindWindowDrag() {
  var dragging = false;

  function isInteractive(el) {
    // 按钮 / 链接 / 输入控件不参与拖拽
    return !!(
      el &&
      el.closest &&
      el.closest("button, a, input, select, textarea, [data-no-drag]")
    );
  }

  function beginDrag(e) {
    if (e.button !== 0) return; // 只处理左键
    var zone = e.target.closest && e.target.closest("[data-drag]");
    if (!zone) return;
    if (isInteractive(e.target)) return; // 按钮：交给 click
    if (!window.homeagent || !window.homeagent.win) return;
    if (!window.homeagent.win.dragStart) return;
    if (dragging) return;
    dragging = true;
    e.preventDefault();
    window.homeagent.win.dragStart().catch(() => {});
  }

  // ★ 同时监听 pointerdown 与 mousedown：
  //
  //   某些环境下真实鼠标只产生 mousedown 而不合成 pointerdown
  //   （实测：只绑 pointerdown 时拖拽完全不响应）。两个都绑，
  //   dragging 标志保证只启动一次。
  document.addEventListener("pointerdown", beginDrag, true);
  document.addEventListener("mousedown", beginDrag, true);

  function endDrag() {
    if (!dragging) return;
    dragging = false;
    if (
      window.homeagent &&
      window.homeagent.win &&
      window.homeagent.win.dragEnd
    ) {
      window.homeagent.win.dragEnd().catch(() => {});
    }
  }

  document.addEventListener("pointerup", endDrag, true);
  document.addEventListener("pointercancel", endDrag, true);
  document.addEventListener("mouseup", endDrag, true);
  // 窗口失焦也要停：否则鼠标在窗外抬起时拖拽永不停。
  window.addEventListener("blur", endDrag);
  document.addEventListener("mouseleave", endDrag);
})();

// ===== Theme =====

function setTheme(name) {
  document.documentElement.setAttribute("data-theme", name);
  localStorage.setItem("ha-theme", name);
  // 侧栏的主题按钮已移除（对齐 WebUI），主题入口只在设置页外观段。
  // 背景图分析失败时曾按主题兜底反色，切主题后要同步更新兜底方向。
  if (
    document.documentElement.classList.contains("has-bg") &&
    !localStorage.getItem("ha-bg-analysis")
  ) {
    applyBgAnalysis(null);
  }
}

// ===== Appearance: 主题色 / 背景图 =====
var PALETTES_GUI = {
  // mono 放第一位：它是现在的默认配色（黑白灰），对齐 WebUI 76e6309f。
  mono: "#c2c7d0",
  sakura: "#ff7fac",
  cyan: "#2dd4bf",
  violet: "#a78bfa",
  emerald: "#34d399",
  amber: "#fbbf24",
  blue: "#60a5fa",
};

function setColor(name) {
  document.documentElement.setAttribute("data-color", name);
  localStorage.setItem("ha-color", name);
  // 侧栏的调色盘弹层已移除，配色入口只在设置页外观段。
}

function resetBgAdaptation() {
  var de = document.documentElement;
  de.classList.remove("has-bg");
  de.removeAttribute("data-bg-tone");
  de.removeAttribute("data-bg-mixed");
  localStorage.removeItem("ha-bg-analysis");
}

function applyBgAnalysis(a) {
  var de = document.documentElement;
  de.classList.add("has-bg");
  var lum = a && typeof a.luminance === "number" ? a.luminance : null;
  if (lum === null) {
    // 无法分析时退回当前主题的对比方向：浅色主题用深字，深色用浅字。
    var theme = de.getAttribute("data-theme") || "light";
    de.setAttribute("data-bg-tone", theme === "light" ? "light" : "dark");
    de.setAttribute("data-bg-mixed", "0");
    return;
  }
  // data-bg-tone 描述**背景图**明暗：light=浅底深字，dark=深底浅字。
  de.setAttribute("data-bg-tone", lum >= 0.56 ? "light" : "dark");
  var contrast = a && typeof a.contrast === "number" ? a.contrast : 0;
  var bright = a && typeof a.brightRatio === "number" ? a.brightRatio : 0.5;
  var mixed = contrast >= 0.16 || (bright > 0.18 && bright < 0.82);
  de.setAttribute("data-bg-mixed", mixed ? "1" : "0");
}

async function analyzeBgSrcAsync(finalSrc) {
  try {
    if (!window.homeagent || !window.homeagent.analyzeBg) {
      applyBgAnalysis(null);
      return;
    }
    var r = await window.homeagent.analyzeBg(finalSrc);
    if (r && r.ok && r.analysis) {
      applyBgAnalysis(r.analysis);
      localStorage.setItem("ha-bg-analysis", JSON.stringify(r.analysis));
    } else {
      applyBgAnalysis(null);
    }
  } catch (e) {
    applyBgAnalysis(null);
  }
}

async function applyBgImg(input) {
  var src = (input || "").trim();
  if (!src) {
    document.documentElement.style.setProperty("--bg-img", "none");
    localStorage.removeItem("ha-bg-img");
    localStorage.removeItem("ha-bg-final");
    resetBgAdaptation();
    return;
  }
  var finalSrc = src;
  var cachedAnalysis = null;
  if (window.homeagent && window.homeagent.cacheBg) {
    try {
      var r = await window.homeagent.cacheBg(src);
      if (r && r.ok && r.file) {
        finalSrc = r.file;
        cachedAnalysis = r.analysis || null;
      } else if (r && r.error && !r.useOriginal) {
        toast(__("背景图加载失败: ", "Bg load failed: ") + r.error, true);
      }
    } catch (e) {
      toast(__("背景图加载失败: ", "Bg load failed: ") + e.message, true);
    }
  }
  document.documentElement.style.setProperty(
    "--bg-img",
    'url("' + finalSrc.replace(/"/g, '\\"') + '")',
  );
  if (/^data:/.test(src)) {
    localStorage.setItem("ha-bg-img", finalSrc);
  } else {
    localStorage.setItem("ha-bg-img", src);
  }
  localStorage.setItem("ha-bg-final", finalSrc);
  if (cachedAnalysis) {
    applyBgAnalysis(cachedAnalysis);
    localStorage.setItem("ha-bg-analysis", JSON.stringify(cachedAnalysis));
  } else {
    analyzeBgSrcAsync(finalSrc);
  }
}

function setBgImgVar(finalSrc) {
  document.documentElement.style.setProperty(
    "--bg-img",
    'url("' + (finalSrc || "").replace(/"/g, '\\"') + '")',
  );
}

function applyBgBlur(n) {
  n = Math.max(0, Math.min(30, Number(n) || 0));
  document.documentElement.style.setProperty("--bg-blur", String(n));
  localStorage.setItem("ha-bg-blur", String(n));
  var v = document.getElementById("bg-blur-val");
  if (v) v.textContent = n + "px";
  var r = document.getElementById("bg-blur-range");
  if (r) r.value = String(n);
}

(() => {
  var saved = localStorage.getItem("ha-theme");
  setTheme(saved || "light");
  // ★ 默认配色 = 黑白：必须**主动** setColor 一次。
  //   只设 data-theme 时 base 主题仍是樱粉（:root 的 --accent 就是粉色），
  //   不写 data-color 就会默认花。用户选过别的颜色时以 localStorage 为准。
  setColor(localStorage.getItem("ha-color") || "mono");
  var finalSrc = localStorage.getItem("ha-bg-final");
  var img = localStorage.getItem("ha-bg-img");
  var blur = localStorage.getItem("ha-bg-blur");
  if (img) {
    if (finalSrc) {
      setBgImgVar(finalSrc);
      var savedAnalysis = null;
      try {
        savedAnalysis = JSON.parse(
          localStorage.getItem("ha-bg-analysis") || "null",
        );
      } catch (e) {}
      if (savedAnalysis) applyBgAnalysis(savedAnalysis);
      else analyzeBgSrcAsync(finalSrc);
    } else {
      applyBgImg(img);
    }
  }
  if (blur) applyBgBlur(blur);
})();

// ===== Utility =====
// 安全渲染 markdown：marked 转 HTML 后由 DOMPurify 剥离脚本/事件/危险标签。
// ★ 净化器不可用时**不降级**，直接退到纯文本。
// 旧写法是在净化器缺失时掉到手写正则（剥 <script>/on*=/javascript:）再返回。
// 那不是完备的 HTML sanitizer：它漏掉的东西包括 <iframe srcdoc>、
// SVG 内联事件、data: URI、CSS url()/expression 等一整类。
// 而 renderMd 渲染的是**模型输出与记忆文本**——两者都是不可信输入。
// 让不可信输入绕过净化，比不显示 markdown 危险得多。
// 库已本地化（renderer/vendor/purify.min.js），正常走不到这个分支；
// 万一打包漏了文件，看到纯文本 + 控制台一条 error，远好过静默开一个 XSS 口子。
function renderMd(text) {
  if (typeof text !== "string") text = String(text || "");
  var html;
  if (typeof marked === "undefined") {
    html = "<pre>" + escHtml(text) + "</pre>";
  } else {
    try {
      html = marked.parse(text);
    } catch (e) {
      html = "<pre>" + escHtml(text) + "</pre>";
    }
  }
  if (
    typeof DOMPurify === "undefined" ||
    typeof DOMPurify.sanitize !== "function"
  ) {
    return "<pre>" + escHtml(text) + "</pre>";
  }
  try {
    return DOMPurify.sanitize(html, { USE_PROFILES: { html: true } });
  } catch (e) {
    return "<pre>" + escHtml(text) + "</pre>";
  }
}

function escHtml(s) {
  return String(s)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

// 生成客户端唯一消息 ID（服务端据此去重，避免断线/重试重放）
function clientMsgId() {
  return (
    "cli-" +
    Date.now().toString(36) +
    "-" +
    Math.random().toString(36).slice(2, 8)
  );
}
// 最近一次发送的消息 ID（防重复重发提示用）
var lastClientMsgId = null;

function toast(m, isError, warn) {
  var t = document.getElementById("toast");
  t.textContent = m;
  var cls = "toast";
  if (isError) cls += " error";
  else if (warn) cls += " warn";
  else cls += " success";
  t.className = cls;
  t.style.display = "block";
  t.style.animation = "none";
  void t.offsetWidth;
  t.style.animation = "";
  clearTimeout(t._hideTimer);
  t._hideTimer = setTimeout(() => {
    t.style.display = "none";
  }, 3000);
}

// confirmDialog 替换原生 confirm()：玻璃态弹窗 + Esc/Enter/遮罩关闭，返回 Promise<boolean>
function confirmDialog(action, isDanger) {
  var o = document.getElementById("confirm-overlay");
  if (!o) return Promise.resolve(false);
  o.innerHTML =
    '<div class="confirm-box" role="alertdialog" aria-modal="true" aria-labelledby="confirm-title">' +
    '<h3 id="confirm-title">' +
    __("确认操作", "Confirm action") +
    "</h3>" +
    "<p>" +
    escHtml(action) +
    "</p>" +
    '<div class="confirm-actions">' +
    '<button class="btn btn-ghost" data-confirm="no">' +
    __("取消", "Cancel") +
    "</button>" +
    '<button class="btn ' +
    (isDanger ? "btn-danger" : "btn-primary") +
    '" data-confirm="yes">' +
    __("确认", "Confirm") +
    "</button>" +
    "</div></div>";
  o.style.display = "flex";
  o.querySelector('[data-confirm="no"]').focus();
  // 复用持久遮罩层的单一委托监听（首次挂载），避免每次调用累积监听器
  if (!o._bound) {
    o._bound = true;
    o.addEventListener("click", (e) => {
      if (o.style.display !== "flex") return;
      var btn = e.target.closest("[data-confirm]");
      if (btn) {
        var ok = btn.getAttribute("data-confirm") === "yes";
        o._close(ok);
      } else if (e.target === o) {
        o._close(false);
      }
    });
    document.addEventListener("keydown", (ev) => {
      if (o.style.display !== "flex") return;
      if (ev.key === "Escape") o._close(false);
      else if (ev.key === "Enter") o._close(true);
    });
  }
  return new Promise((resolve) => {
    o._close = (ok) => {
      o.innerHTML = "";
      o.style.display = "none";
      o._close = null;
      resolve(ok);
    };
  });
}

// ===== API =====
// ===== 系统通知 =====
// 何时通知：agent **完成一轮输出**时。
// 不在流式过程中逐 token 通知 —— 那是噪音（一轮可能几十个 delta），
// 用户要的是"有结果了"，不是"正在打字"。
// 去重：同一轮（signature 相同）只通知一次。SSE 有 tool_call / stage /
// agent_output 多个事件都可能判定"一轮结束"，不去重会连弹好几次。
// 前台可见且聚焦时不通知：用户正看着界面，弹窗只会烦人。
// 静默启动（窗口 hidden）正好走"要通知"这条 —— 这也是静默后
// 唯一能让用户知道"agent 回了"的途径。
function shouldNotify() {
  if (!state._notifySupported) return false;
  return true;
}

async function notifyTurn(title, body, msgKey) {
  if (!shouldNotify()) return;
  try {
    await window.homeagent.notify.show({
      title: title,
      body: body,
      msgKey: msgKey || "",
      silent: false,
    });
  } catch (e) {}
}

// notifyTurnOnce 保证同一轮只通知一次。
function notifyTurnOnce(sig, title, body, msgKey) {
  if (!shouldNotify()) return;
  // 去重决策抽在 notify-once.js（纯函数，判据直接调它断言）。
  var d = NotifyOnce.decideNotify(state._notifyState, sig);
  state._notifyState = d.state;
  if (!d.notify) return;
  notifyTurn(title, body, msgKey);
}

// onNotifyClicked 点系统通知后：切到 chat 视图并滚到那条消息。
function onNotifyClicked() {
  try {
    switchView("chat");
    var el = document.querySelector(".msg-assistant:last-of-type");
    if (el && el.scrollIntoView) el.scrollIntoView({ block: "end" });
  } catch (e) {}
}

async function cliRequest(line) {
  var conn = state.currentConn;
  if (!conn) throw new Error(__("未选择连接", "No connection selected"));
  if (!window.homeagent || !window.homeagent.cli)
    throw new Error("cli bridge unavailable");
  var resp = await window.homeagent.cli.request(
    conn.socketPath || conn.url,
    conn.apiKey,
    line,
  );
  if (resp && resp.error) throw new Error(resp.error);
  return resp;
}

// CLI 传输映射：将 REST 路径转换为 cli 内置命令或直接对话
function cliMap(path, o) {
  o = o || {};
  var m = o.method || "GET";
  if (m === "POST" && path.indexOf("/chat") !== -1) {
    var body = {};
    try {
      body = JSON.parse(o.body || "{}");
    } catch (e) {}
    return cliRequest(body.message || "");
  }
  if (path === "/status") return cliRequest("/status");
  if (path === "/kernel") return cliRequest("/kernel");
  if (path === "/settings") return cliRequest("/settings");
  if (path === "/chat/history") return Promise.resolve({ messages: [] });
  return Promise.reject(
    new Error(__("CLI 连接不支持此功能", "Not supported on CLI connection")),
  );
}

// HTTP API 错误对象：携带 status/statusText/body，便于调用方按 HTTP 语义分支处理。
function ApiError(message, status, statusText, body) {
  this.name = "ApiError";
  this.message = message;
  this.status = status;
  this.statusText = statusText || "";
  this.body = body || null;
  this.stack = new Error().stack;
}
ApiError.prototype = Object.create(Error.prototype);

// deviceTokenPaths 列出走**设备接入令牌**鉴权的端点。
// 为什么要单独判：服务端 /api/v1/device/ 命名空间下并存**两套鉴权**——· /device/gateway   注册在 webui 插件，走 requireAPI，认 session cookie
// · /device/online、/device/、/device/push
// 三种能工作的客户端做法一致：
//   · WebUI 浏览器：cookie 进内核，reverseToUpstream 里注入
//     deviceGatewayToken（handler_device.go:118）
//   · waiter：客户端自己带 X-API-Key（gateway_discover.go:103）
//   · GUI：两者都没做 ⇒ 设备页永远空白（本次修复的内容）
function isDeviceTokenPath(p) {
  return (
    (p === "/device/online" ||
      p === "/device" ||
      p === "/device/push" ||
      p.indexOf("/device/") === 0) &&
    p !== "/device/gateway"
  );
}

// deviceApiKey 取设备接入令牌。
// 优先用连接自身的 apiKey（为该连接显式配的管理员凭据）；
// 退回本机设备桥的 token（state.deviceBridgeToken，来自
// device-bridge:get，桥与 waiter 同源）——那才是 requireToken 要的那份。
// 两者都没有时返回空：此时发出去的请求会被服务端 401，属预期，
// 调用方负责给用户可读提示（见 deviceAuthHint）。
function deviceApiKey() {
  // 设备接入面（requireToken）只认设备网关令牌（ws_token）。连接上的
  // apiKey 是门户/WebUI 管理员凭据，两者不是同一个东西：优先发管理员
  // key 会让 /device/online 永远 401，设备页就只剩前端合成的本机空条目。
  if (state.deviceBridgeToken) return state.deviceBridgeToken;
  // 兼容极老部署：确实存在把网关 token 填在连接 apiKey 里的用法。
  return (state.currentConn && state.currentConn.apiKey) || "";
}

// deviceAuthHint 在设备接口 401 时拼一句可读原因。
function deviceAuthHint() {
  if (state.deviceBridgeToken) return "";
  return __(
    "设备接口需要设备接入令牌：请在「设置 → 设备」里配置设备桥令牌（ws_token），且需与服务端设备网关令牌一致。",
    "Device endpoints require the device gateway token: set ws_token in Settings → Devices and make sure it matches the server's device gateway token.",
  );
}

// flattenKernel 把 /kernel 的 sections 平铺到顶层（兼容层）。
//
// ★ 为什么需要它（对齐 WebUI 2026-11-18 的同一处修复）：
//
// 内核在「状态面注册表化」重构后，把 runtime / llm / memory / documents /
// text_memory / knowledge 从 KernelStatus 的**顶层字段**改成了
// 「持有者注册段」：ks.sections[key]。/kernel 原样返回快照，于是
// 前端读 k.llm / k.runtime 全是 undefined ⇒ 页面显示「未配置 / 0 / 未初始化」。
//
// 这里只做「顶层缺失时用 sections 补」，不改 /kernel 契约、也不必把
// 几十处读取逐条改写。
// knowledgeCount 取知识库条目数（兼容两种 section 形状）。
//
// 知识库现在是个**内置插件**，section 形状是
//   {available, stats:{knowledge_count, vector_count, ...}}
// 不再是内核组件那种顶层 item_count。两种都认。
function knowledgeCount(kn) {
  if (!kn) return null;
  if (kn.item_count != null) return kn.item_count;
  if (kn.stats) {
    if (kn.stats.knowledge_count != null) return kn.stats.knowledge_count;
    if (kn.stats.vector_count != null) return kn.stats.vector_count;
  }
  return null;
}

function flattenKernel(k) {
  if (!k || !k.sections) return k;
  for (var key in k.sections) {
    if (Object.hasOwn(k.sections, key) && k[key] === undefined) {
      k[key] = k.sections[key];
    }
  }
  return k;
}

async function api(p, o) {
  if (!state.currentConn)
    throw new Error(__("未选择连接", "No connection selected"));
  if (state.currentConn.type === "cli") {
    return cliMap(p, o);
  }
  var opts = o || {};
  var to = opts.timeout || 8000;
  var isForm = typeof FormData !== "undefined" && opts.body instanceof FormData;
  var headers = isForm
    ? { ...(opts.headers || {}) }
    : { "Content-Type": "application/json", ...(opts.headers || {}) };
  // 设备接入面与门户 API 是两套凭据：设备端点必须用设备令牌，
  // 不能被连接上的管理员 apiKey 抢占（否则 /device/online 必 401）。
  if (!headers["X-API-Key"]) {
    if (isDeviceTokenPath(p)) {
      var devKey = deviceApiKey();
      if (devKey) headers["X-API-Key"] = devKey;
    } else if (state.currentConn.apiKey) {
      headers["X-API-Key"] = state.currentConn.apiKey;
    }
  }
  var ctl = new AbortController();
  var timer = setTimeout(() => {
    ctl.abort();
  }, to);
  var r;
  try {
    r = await fetch(state.currentConn.url + "/api/v1" + p, {
      ...opts,
      headers: headers,
      signal: ctl.signal,
    });
  } catch (e) {
    clearTimeout(timer);
    throw new Error(__("连接超时或失败", "Timeout or connection failed"));
  }
  clearTimeout(timer);
  if (r.status === 401) {
    // 认证失败：尝试自动重新登录一次（避免 cookie 过期后界面持续报错）
    if (window._haReloginLock)
      throw new ApiError(
        __("认证失败", "unauthorized"),
        401,
        r.statusText,
        null,
      );
    window._haReloginLock = true;
    try {
      await syncConnAuth();
      await new Promise((res2) => setTimeout(res2, 30));
    } catch (e2) {}
    // ★★ 锁必须在**递归返回之后**才释放。
    // 原写法在递归前 `window._haReloginLock = false` ⇒ 每层递归进来看到的都是「没人在重登」⇒ 无限自我递归。
    // try/finally 保证：递归正常返回后锁才释放（下次真实 401 仍可重登），
    // 递归抛错时也一定释放（不会把后续所有请求都锁死成直接 401）。
    try {
      return await api(p, o);
    } finally {
      window._haReloginLock = false;
    }
  }
  if (r.status === 408 || r.status === 504) {
    // 网关超时：API 层直接抛错，调用方可选择提示用户重试或自动降级
    throw new ApiError(
      __("请求超时", "Request timeout"),
      r.status,
      r.statusText,
      null,
    );
  }
  if (r.status === 429) {
    // 限流：抛错 + 建议调用方退避
    var retryAfter = r.headers.get("Retry-After");
    throw new ApiError(
      __("请求过于频繁，请稍后重试", "Rate limited, please retry later"),
      429,
      r.statusText,
      retryAfter ? { retryAfterSeconds: parseInt(retryAfter, 10) } : null,
    );
  }
  if (opts.raw) return r;
  var body = await r.text();
  // 网关会话过期：返回 200 但内容为登录页 HTML —— 自动重登后重试
  if (
    body.indexOf("THEME_PLACEHOLDER") !== -1 ||
    body.indexOf("统一门户登录") !== -1 ||
    (body.indexOf("<title>") !== -1 && body.indexOf("login") !== -1)
  ) {
    if (window._haReloginLock)
      throw new ApiError(
        __("认证失败", "unauthorized"),
        r.status,
        r.statusText,
        body,
      );
    window._haReloginLock = true;
    try {
      await syncConnAuth();
      await new Promise((res2) => setTimeout(res2, 30));
    } catch (e2) {}
    // ★★ 同上：锁在递归返回后才释放（递归前清锁 = 无限重试）
    try {
      return await api(p, o);
    } finally {
      window._haReloginLock = false;
    }
  }
  // 非 2xx 状态码：解包 server error + 以 ApiError 抛出，调用方按 status 分支处理
  if (!r.ok) {
    var errMsg = body;
    try {
      var parsed = JSON.parse(body);
      if (parsed.error) errMsg = parsed.error;
      else if (parsed.message) errMsg = parsed.message;
    } catch (e) {}
    throw new ApiError(
      __("请求失败: ", "Request failed: ") + errMsg,
      r.status,
      r.statusText,
      body,
    );
  }
  var ct = r.headers.get("content-type") || "";
  if (ct.includes("json")) {
    try {
      return JSON.parse(body);
    } catch (e3) {
      return body;
    }
  }
  return body;
}

// 从服务端发现设备网关地址（自动链接的权威来源）。
// 失败不报错：老版本 HologramAgent 没有这个端点，回退到本地推导即可
// （见 renderDeviceChannel 里的 state.discoveredGateway || 旧口径）。
// 优先 url_portal（门户同源形态）：GUI 主进程连 WS 走系统解析器，devices.localhost 这类子域在系统解析器下通常解析不到 —— *.localhost是浏览器内置特例（RFC 6761），不适用于普通进程。
async function loadDiscoveredGateway() {
  if (!state.currentConn || state.currentConn.type !== "webui") {
    state.discoveredGateway = "";
    return;
  }
  // 已有值则跳过：网关地址在一次会话内基本不变，
  // 而 refreshAll 会被 15s 定时器反复触发。
  if (state.discoveredGateway) return;
  try {
    var d = await api("/device/gateway");
    state.discoveredGateway =
      (d && d.available && (d.url_portal || d.url)) || "";
    if (state.discoveredGateway) {
      console.log(
        "[device-bridge] discovered gateway: " + state.discoveredGateway,
      );
      // ★ 回写到主进程，让设备桥**真的**用上发现结果。
      // 仅当本地未配置 gateway 时才写：手填的值优先（用户可能故意指向
      // 内网直连或灰度实例），发现只做**缺省补全**。
      if (window.homeagent && window.homeagent.deviceBridge) {
        try {
          var cur = await window.homeagent.deviceBridge.get();
          // 回写决策抽在 gateway-backfill.js（纯函数，判据直接调它）。
          // 语义：本地已配置则手填优先；只 set gateway，不碰 token。
          var backfillGw = GatewayBackfill.decideBackfill(
            cur,
            state.discoveredGateway,
          );
          if (backfillGw) {
            await window.homeagent.deviceBridge.set({ gateway: backfillGw });
            console.log(
              "[device-bridge] gateway auto-configured from discovery: " +
                state.discoveredGateway,
            );
          }
        } catch (e2) {
          console.log("[device-bridge] auto-config skipped: " + e2.message);
        }
      }
    }
  } catch (e) {
    state.discoveredGateway = "";
  }
}

// ===== Navigation =====
// updateBreadcrumb 把「当前页」写进顶栏面包屑。
//
// 为何要有（对齐 WebUI 顶栏形态）：顶栏原来的最大字号给了**固定不变**的
// 应用名 —— 那等于把标题位置浪费在一个不告知任何信息的字符串上。
// 面包屑的品牌部分是常数（用户已经知道自己在用哪个应用），真正需要
// 标题字号的是「我现在在哪一页」。
//
// 标签从 i18n 表取（navChat / navOps / …），找不到就回退到视图 id，
// 这样新增页面不写 i18n 也不会显示空白。
function updateBreadcrumb() {
  var el = document.getElementById("crumb-current");
  if (!el) return;
  var n = state.currentView || "chat";
  var key = "nav" + n.charAt(0).toUpperCase() + n.slice(1);
  var m = window._i18n && window._i18n[key];
  el.textContent = m ? __(m[0], m[1]) : n;
}

function switchView(n) {
  document.querySelectorAll(".view").forEach((e) => {
    e.classList.remove("active");
  });
  var el = document.getElementById("view-" + n);
  if (el) el.classList.add("active");
  document.querySelectorAll(".rail-btn").forEach((e) => {
    e.classList.remove("active");
  });
  var rb = document.getElementById("rail-" + n);
  if (rb) rb.classList.add("active");
  state.currentView = n;
  updateBreadcrumb();
  if (n === "chat") {
    state.chatStick = true;
    var scrollToBottom = () => {
      var msgsEl = document.getElementById("chat-msgs");
      if (!msgsEl) return;
      try {
        msgsEl.scrollTop = msgsEl.scrollHeight;
      } catch (e) {}
    };
    // 立即滚 + 渲染完成后/延迟再滚（DOM 重建后会重置滚动位置）
    scrollToBottom();
    setTimeout(scrollToBottom, 60);
    setTimeout(scrollToBottom, 300);
  }
  renderAll();
  if (n === "chat") {
    // renderAll（含异步 refreshAll）完成后确保仍在底部
    setTimeout(scrollToBottom, 600);
    setTimeout(scrollToBottom, 1500);
  }
}

// ===== Tab Render Dispatch =====
async function doRenderAll() {
  // 如果连接表单正在显示（用户正在编辑），跳过全量刷新，避免擦掉用户输入
  var connForm = document.getElementById("conn-form");
  if (connForm && connForm.style.display === "block") {
    // 仅刷新数据，不重建 DOM
    await refreshDataOnly();
    return;
  }
  await refreshAll();
}

function renderAll() {
  try {
    renderOverview();
  } catch (e) {
    console.error("renderOverview", e);
  }
  try {
    // 聊天视图未激活时不重建聊天 DOM（避免每次轮询/切换全量重建→卡死）
    if (!state.currentView || state.currentView === "chat") {
      renderChat();
      renderChatStarmap();
    }
  } catch (e) {
    console.error("renderChat", e);
  }
  try {
    renderPlugins();
  } catch (e) {
    console.error("renderPlugins", e);
  }
  try {
    renderKernel();
  } catch (e) {
    console.error("renderKernel", e);
  }
  try {
    renderOps();
  } catch (e) {
    console.error("renderOps", e);
  }
  try {
    renderOneSettings();
  } catch (e) {
    console.error("renderOneSettings", e);
  }
  try {
    renderAdapters();
  } catch (e) {
    console.error("renderAdapters", e);
  }
  try {
    renderDevices();
  } catch (e) {
    console.error("renderDevices", e);
  }
  applyI18n();
  applyCardTilt();
  refreshAll();
}

// ensureDeviceToken 拉取设备桥配置并缓存设备令牌。
// ★ 必须在任何 /device/* 请求**之前**调用：那些端点走服务端
// requireToken，只认 X-API-Key；令牌不在手上就必然 401。
async function ensureDeviceToken() {
  try {
    if (!window.homeagent || !window.homeagent.deviceBridge) return "";
    var dbinfo = await window.homeagent.deviceBridge.get();
    state.dbConfig = dbinfo || state.dbConfig;
    state.deviceBridgeToken = (dbinfo && dbinfo.token) || "";
    // 顺带按需发现网关地址：设备通道配置（renderDevices 的 webuiUrl）
    // 依赖 state.discoveredGateway，而它是服务端配置、客户端无从推导。
    // loadDiscoveredGateway 自带缓存，这里不会反复请求。
    try {
      await loadDiscoveredGateway();
    } catch (e) {}
    return state.deviceBridgeToken;
  } catch (e) {
    return "";
  }
}

async function refreshDataOnly() {
  // 仅刷新 state 数据，不重建 DOM（用于定时轮询时避免擦掉用户输入）
  try {
    var s = await api("/status");
    state.status = s;
    updateConnIndicator();
  } catch (e) {}
  try {
    state.kernel = flattenKernel(await api("/kernel"));
    // ★ 运行时长口径改成**内核**的启动时刻（/kernel.start_time），
    //   不再用 /status.startedAt（那是 webui 插件进程的存活时间）。见 kernelStartedAt。
    state.startedAt = kernelStartedAt() || null;
  } catch (e) {}
  try {
    // 运行态快照：只给指标与队列/阶段展示用，不影响其他卡片。
    state.runtime = await api("/runtime");
    syncPetAgentsFromRuntime();
  } catch (e) {}
  try {
    var s = await api("/settings");
    state.settings = s.settings || {};
    state.meta = s.meta || {};
    state.settingsWarnings = {};
    (s.warnings || []).forEach((w) => {
      if (w && w.key) state.settingsWarnings[w.key] = w;
    });
    state.settingsPlugins = s.plugins || ["core"];
    state.pluginMeta = s.plugin_meta || {};
    state.disabledPlugins = s.disabled_plugins || [];
  } catch (e) {}
  try {
    state.installedPlugins = await api("/plugins");
  } catch (e) {}
  try {
    await loadTerminals();
  } catch (e) {}
  try {
    await loadCmdHistory();
  } catch (e) {}
  try {
    if (
      state.currentConn &&
      state.currentConn.type === "webui" &&
      state.currentConn.url
    ) {
      // 令牌必须先到位，否则 /device/online 必 401（见 ensureDeviceToken）。
      await ensureDeviceToken();
      var d = await api("/device/online");
      state.devices = (d && d.devices) || [];
      state.deviceAuthError = "";
    } else {
      state.devices = [];
    }
  } catch (e) {
    // 静默置空会把「没鉴权/接口失败」显示成「没设备」，两者界面上无法区分。
    state.devices = [];
    state.deviceAuthError =
      e && e.status === 401
        ? deviceAuthHint() ||
          __(
            "设备令牌被服务端拒绝，请检查设备桥令牌是否与网关一致。",
            "Device token rejected; check that it matches the gateway token.",
          )
        : e && e.message
          ? e.message
          : __("设备列表请求失败", "Device list request failed");
  }
  try {
    try {
      if (window.homeagent && window.homeagent.displays) {
        state.displays = (await window.homeagent.displays.list()) || [];
      }
    } catch (e) {}
    try {
      if (window.homeagent && window.homeagent.audio) {
        state.audioDevices = (await window.homeagent.audio.list()) || [];
      }
    } catch (e) {}
    if (window.homeagent && window.homeagent.deviceBridge) {
      var dbinfo = await window.homeagent.deviceBridge.get();
      state.dbConfig = dbinfo || state.dbConfig;
      if (dbinfo && dbinfo.enabled) {
        if (dbinfo.deviceId) {
          state.selfDeviceId = dbinfo.deviceId;
          state.selfGateway = dbinfo.address || state.selfGateway;
        }
        if (
          state.devices.length === 0 &&
          dbinfo.gateway &&
          window.homeagent &&
          window.homeagent.device
        ) {
          try {
            var eb = await window.homeagent.device.identity();
            if (eb && eb.device_id) {
              state.selfDeviceId = eb.device_id;
              state.selfGateway = eb.address || dbinfo.gateway;
            }
          } catch (e2) {}
        }
      }
    }
  } catch (e) {}
}

async function refreshAll() {
  try {
    var s = await api("/status");
    state.status = s;
    updateConnIndicator();
  } catch (e) {}
  try {
    state.kernel = flattenKernel(await api("/kernel"));
    // ★ 运行时长口径改成**内核**的启动时刻（/kernel.start_time），
    //   不再用 /status.startedAt（那是 webui 插件进程的存活时间）。见 kernelStartedAt。
    state.startedAt = kernelStartedAt() || null;
  } catch (e) {}
  try {
    // 运行态快照（调度器/驻留子/通道），供总览的运行态面板使用。
    state.runtime = await api("/runtime");
    syncPetAgentsFromRuntime();
  } catch (e) {}
  try {
    var s = await api("/settings");
    state.settings = s.settings || {};
    state.meta = s.meta || {};
    state.settingsWarnings = {};
    (s.warnings || []).forEach((w) => {
      if (w && w.key) state.settingsWarnings[w.key] = w;
    });
    state.settingsPlugins = s.plugins || ["core"];
    state.pluginMeta = s.plugin_meta || {};
    state.disabledPlugins = s.disabled_plugins || [];
  } catch (e) {}
  try {
    state.installedPlugins = await api("/plugins");
  } catch (e) {}
  try {
    await loadTerminals();
  } catch (e) {}
  try {
    await loadCmdHistory();
  } catch (e) {}
  try {
    // 设备列表：webui 连接时经 webui 反代 /api/v1/device/online 拉取（反代只挂 /api/v1/device/ 前缀）
    if (
      state.currentConn &&
      state.currentConn.type === "webui" &&
      state.currentConn.url
    ) {
      // 网关发现**不在**这里做：doRenderAll 每 15s 会走到 refreshAll，
      // 而网关地址是服务端配置（慢变量），15s 拉一次纯属浪费。
      // 它由 ensureDeviceToken 同批按需拉取（下面 deviceRefresh/切连接时），
      // 且有缓存：discoveredGateway 一旦拿到就不重复请求。
      await ensureDeviceToken();
      var d = await api("/device/online");
      state.devices = (d && d.devices) || [];
      state.deviceAuthError = "";
    } else {
      state.devices = [];
    }
  } catch (e) {
    state.devices = [];
    state.deviceAuthError =
      e && e.status === 401
        ? deviceAuthHint() ||
          __(
            "设备令牌被服务端拒绝，请检查设备桥令牌是否与网关一致。",
            "Device token rejected; check that it matches the gateway token.",
          )
        : e && e.message
          ? e.message
          : __("设备列表请求失败", "Device list request failed");
  }
  try {
    // 本机显示器列表（screensue 默认屏幕配置用）
    try {
      if (window.homeagent && window.homeagent.displays) {
        state.displays = (await window.homeagent.displays.list()) || [];
      }
    } catch (e) {}
    // 本机音频输出设备列表（speakeruse 声卡选择用）
    try {
      if (window.homeagent && window.homeagent.audio) {
        state.audioDevices = (await window.homeagent.audio.list()) || [];
      }
    } catch (e) {}
    // 本机设备桥身份：设备桥由 gui-prefs 驱动，独立于当前连接类型
    if (window.homeagent && window.homeagent.deviceBridge) {
      var dbinfo = await window.homeagent.deviceBridge.get();
      state.dbConfig = dbinfo || state.dbConfig;
      if (dbinfo && dbinfo.enabled) {
        if (dbinfo.deviceId) {
          state.selfDeviceId = dbinfo.deviceId;
          state.selfGateway = dbinfo.address || state.selfGateway;
        }
        // 本机授权状态以客户端本地为准（服务端自报值仅展示）
        if (typeof dbinfo.authorized === "boolean") {
          var found = false;
          for (var di = 0; di < state.devices.length; di++) {
            if (state.devices[di].device_id === dbinfo.deviceId) {
              state.devices[di].authorized = dbinfo.authorized;
              found = true;
              break;
            }
          }
          if (!found && dbinfo.authorized) {
            // 服务端列表未含本机（可能离线），仍展示本地状态
            state.devices.push({
              device_id: dbinfo.deviceId,
              name: "HologramAgent GUI",
              kind: "computer",
              authorized: dbinfo.authorized,
              online: false,
              caps: [],
            });
          }
        }
        // 若尚未有设备列表且已启用设备桥但非 device 连接，尝试经设备桥网关拉取
        if (
          state.devices.length === 0 &&
          dbinfo.gateway &&
          window.homeagent &&
          window.homeagent.device
        ) {
          try {
            var eb = await window.homeagent.device.identity();
            if (eb && eb.device_id) {
              state.selfDeviceId = eb.device_id;
              state.selfGateway = eb.address || dbinfo.gateway;
            }
          } catch (e2) {}
        }
      }
    }
  } catch (e) {}
  try {
    renderOverview();
  } catch (e) {
    console.error("renderOverview", e);
  }
  try {
    // 聊天视图未激活时不重建聊天 DOM（避免每次轮询/切换全量重建→卡死）
    if (!state.currentView || state.currentView === "chat") {
      renderChat();
      renderChatStarmap();
    }
  } catch (e) {
    console.error("renderChat", e);
  }
  try {
    renderPlugins();
  } catch (e) {
    console.error("renderPlugins", e);
  }
  try {
    renderKernel();
  } catch (e) {
    console.error("renderKernel", e);
  }
  try {
    renderOps();
  } catch (e) {
    console.error("renderOps", e);
  }
  try {
    renderOneSettings();
  } catch (e) {
    console.error("renderOneSettings", e);
  }
  try {
    renderAdapters();
  } catch (e) {
    console.error("renderAdapters", e);
  }
  try {
    renderDevices();
  } catch (e) {
    console.error("renderDevices", e);
  }
  // ★ 协议对齐补齐的 6 个端点。
  // ★ 只加进 refreshAll，**不加** refreshDataOnly：后者每 15 秒一轮，
  // 6 个端点虽只 +3ms，但没必要为诊断数据高频轮询。
  await refreshDiagData();
  try {
    renderOverview();
    renderPersona();
    renderProxy();
  } catch (e) {
    console.error("render diag panels", e);
  }
  applyI18n();
  applyCardTilt();
}

// refreshDiagData 拉取协议对齐补齐的诊断类端点。
// 刻意每个都独立 try/catch：某个端点挂了（如老版本内核没有该路由），
// 不该拖垮整轮刷新 —— 与既有 6 个 loader 的写法一致。
async function refreshDiagData() {
  try {
    state.agents = await api("/agents");
  } catch (e) {}
  try {
    state.network = await api("/network");
  } catch (e) {}
  try {
    state.tracker = await api("/tracker");
  } catch (e) {}
  try {
    state.runConfig = await api("/config");
  } catch (e) {}
  try {
    state.persona = await api("/persona");
  } catch (e) {}
  try {
    state.proxy = await api("/proxy");
  } catch (e) {}
  try {
    state.proxyServices = await api("/proxy/services");
  } catch (e) {}
}

// ===== 动效补齐：卡片 3D tilt + 光标光斑（事件委托，动态渲染后自动生效） =====
function applyCardTilt() {
  if (!window.matchMedia || window.matchMedia("(hover: none)").matches) return;
  if (!document.body._tiltApplied) {
    document.body._tiltApplied = true;
    document.addEventListener("mousemove", onCardTiltMove);
    document.addEventListener("mouseleave", (e) => {
      var card = e.target.closest && e.target.closest(".card.tilt");
      if (card) card.style.transform = "";
    });
  }
  // 给概览/插件/内核三类页面的卡片补上 tilt-glow 子元素并启用 tilt
  var holders = ["#view-overview", "#view-plugins", "#view-kernel"];
  holders.forEach((sel) => {
    var root = document.querySelector(sel);
    if (!root) return;
    root.querySelectorAll(".card").forEach((c) => {
      if (c.classList.contains("tilt")) return;
      if (!c.querySelector(".tilt-glow")) {
        var g = document.createElement("span");
        g.className = "tilt-glow";
        c.appendChild(g);
      }
      c.classList.add("tilt");
    });
  });
}

function onCardTiltMove(e) {
  var card = e.target.closest ? e.target.closest(".card.tilt") : null;
  if (!card) return;
  var r = card.getBoundingClientRect();
  if (r.width === 0 || r.height === 0) return;
  card.style.setProperty("--mx", e.clientX - r.left + "px");
  card.style.setProperty("--my", e.clientY - r.top + "px");
  var rx = ((e.clientY - r.top) / r.height - 0.5) * -4;
  var ry = ((e.clientX - r.left) / r.width - 0.5) * 4;
  card.style.transform =
    "perspective(1000px) rotateX(" +
    rx.toFixed(2) +
    "deg) rotateY(" +
    ry.toFixed(2) +
    "deg) translateY(-1px)";
}

function fmtUptime(ms) {
  var s = Math.floor(ms / 1000);
  if (s < 60) return s + "s";
  var m = Math.floor(s / 60);
  s = s % 60;
  if (m < 60) return m + "m " + s + "s";
  var h = Math.floor(m / 60);
  m = m % 60;
  return h + "h " + m + "m " + s + "s";
}

// parseDurationMs 把服务端给的 Go time.Duration 字符串（"1h2m3.5s" / "45s" /
// "1.5ms"）转成毫秒。解析失败返回 0。
//
// 为何需要：/kernel.uptime 是 Go 的 `time.Since(...).Round(time.Second).String()`，
// 而 ticker 要自己走秒就必须有毫秒基准。
function parseDurationMs(s) {
  var txt = String(s || "").trim();
  if (!txt) return 0;
  var re = /([0-9]+(?:\.[0-9]+)?)(h|ms|us|µs|ns|m|s)/g;
  var total = 0;
  var m;
  var hit = false;
  while ((m = re.exec(txt)) !== null) {
    hit = true;
    var v = parseFloat(m[1]);
    switch (m[2]) {
      case "h":
        total += v * 3600000;
        break;
      case "m":
        total += v * 60000;
        break;
      case "s":
        total += v * 1000;
        break;
      case "ms":
        total += v;
        break;
      case "us":
      case "µs":
        total += v / 1000;
        break;
      case "ns":
        total += v / 1e6;
        break;
    }
  }
  return hit ? total : 0;
}

// kernelStartedAt 返回**内核**的启动时刻（毫秒时间戳），0 表示未知。
//
// ★ 唯一权威源是 /kernel.start_time（内核实例真实构造时刻）。
//
// 此前一直用 /status.startedAt —— 那是 **webui 插件进程**自己的 startTime
// （internal/plugins/webui/handler.go 的 h.startTime），不是内核的。
// 插件被重启过、或连接的是别人的内核时，两个数就分叉，界面上「运行时间」
// 显示的是插件的存活时间。
//
// /kernel 顶层还有 uptime（Go duration 字符串），作为 start_time 缺失时的
// 兜底：换算成 startedAt = now - uptime。
function kernelStartedAt() {
  var k = state.kernel || {};
  var t = k.start_time ? Date.parse(k.start_time) : NaN;
  if (!isNaN(t)) return t;
  var ms = parseDurationMs(k.uptime);
  if (ms > 0) return Date.now() - ms;
  return 0;
}

// uptimeText 渲染当前运行时长。
//
// 优先用 ticker 的毫秒基准自走；基准还没建立时退回服务端字符串 ——
// **不要回退成 "-"**，那会被误读成「没数据」。
function uptimeText() {
  var at = state.startedAt || 0;
  if (at) return fmtUptime(Date.now() - at);
  var k = state.kernel || {};
  return k.uptime ? String(k.uptime) : "-";
}

var uptimeTick = null;
var _chatSyncTick = null;
function startUptimeTicker() {
  if (uptimeTick) clearInterval(uptimeTick);
  uptimeTick = setInterval(() => {
    var el = document.querySelector("#uptime-val");
    if (!el) return;
    el.textContent = uptimeText();
  }, 1000);
  // 消息同步轮询兜底：每 3s 增量同步 chatHistory。
  //
  // ★ 为何从 30s 降到 3s（对齐 WebUI startChatTicker）：
  //   服务端才是工具卡事实的权威持有者（on_toolcall 建卡 / after_toolcall
  //   按 call_id 回填 result 与终态，并维护 blocks 时序块），而 SSE 的 stage
  //   帧只带 {phase, tool}，不带 call_id/args/result。
  //   30s 一次的代价是：工具卡要卡「调用中」最长 30 秒、正文要等 30 秒
  //   才能从服务端对齐 —— 用户看到的就是「跑完不动」。
  //   3s 与 WebUI 同节奏，且后端支持 after 游标增量（几十字节），开销可忽。
  if (_chatSyncTick) clearInterval(_chatSyncTick);
  _chatSyncTick = setInterval(() => {
    if (
      state.currentConn &&
      state.currentConn.type !== "cli" &&
      state.currentView === "chat"
    ) {
      syncChatFromHistory();
      api("/runtime")
        .then((rt) => {
          state.runtime = rt;
          syncPetAgentsFromRuntime();
          renderChatAgentSidebar();
          updateChatOwner();
          updateChatInputState();
        })
        .catch(() => {});
    }
  }, 3000);
}

// ===== Overview =====
function statCard(l, v) {
  // ★ 长文本（域名 / 模式 / 主机名之类）不该用 26px 粗体强调色。
  //
  //   statCard 最初是给「运行状态 / 插件数 / 版本」这类**短值**设计的：
  //   它们扮演的是 KPI，大字好认。但反代页把 base_domain（"localhost"）
  //   和 mode（"host"）也往里塞 —— 于是一个域名比页面标题还大。
  //
  //   判据是「长度」而不是「页面」：同一页里也可能一半是数字一半是名字，
  //   按页面切样式会得到不一致的同类卡。
  //   判据改成「是不是短 KPI 值」，而不是「长度 > N」：
  //   “localhost”(9) / “host”(4) 都很短，但它们是**名字**不是**计数**，
  //   用 26px 强调色就像把一个域名当成成绩单。
  //
  //   短 KPI 值的形状很固定：纯数字（含 / . 与 %）、或者单个 ASCII 词
  //   （running / unknown）、或者 v1.4.0 这类版本串。带中文/带空格/带点的一律当文本。
  var plain = String(v == null ? "" : v)
    .replace(/<[^>]*>/g, "")
    .trim();
  var isShortKpi =
    /^[d.,%x/+-]+$/i.test(plain) ||
    /^v?[d][w.+-]*$/i.test(plain) ||
    /^(running|stopped|unknown|ok|error|idle|active)$/i.test(plain);
  var long = plain.length > 0 && !isShortKpi;
  // 占位符 "-"（数据未就绪）也不该用 26px 强调色 ——
  // 一条粗横杠比真实数值还显眼，而它代表的是“没数据”。
  var isPlaceholder = plain === "-" || plain === "—";
  return (
    '<div class="card stat-card"><div class="stat-value' +
    (long || isPlaceholder ? " stat-value-text" : "") +
    '">' +
    v +
    '</div><div class="stat-label">' +
    l +
    "</div></div>"
  );
}

// ===== 运行态面板：按 agent 分组的阶段管道 =====
//
// 数据来自 /api/v1/runtime（KernelStatus 的运行态子集）与 SSE stage 帧；
// 面板与 WebUI 总览**同一套设计语言：等大表框**（对齐 d66d32eb）。
//
// 七阶段归并成五格（与内核 sdk.Stage 的顺序一致）：
// 一轮里工具调用会反复回到「行动后」，线性滑块本身就是错的表述，
// 所以画成 输入 → 行动 ⇄(工具) → 输出 → 结束，工具那格带循环标记。
var RT_PIPE_GROUPS = [
  { zh: "输入", en: "in", ico: "in" },
  { zh: "行动", en: "act", ico: "act" },
  { zh: "工具", en: "tool", ico: "tool", loop: true },
  { zh: "输出", en: "out", ico: "out" },
  { zh: "结束", en: "done", ico: "done" },
];
// 图标一律内联 SVG（24x24 / currentColor），不用 emoji/符号字符充当图标。
var RT_ICO = {
  in: '<svg class="rt-ico" viewBox="0 0 24 24"><path d="M21 12H8"/><path d="M13 6l-6 6 6 6"/></svg>',
  act: '<svg class="rt-ico" viewBox="0 0 24 24"><circle cx="12" cy="12" r="3.2"/><path d="M12 2v3M12 19v3M2 12h3M19 12h3M5.5 5.5l2.1 2.1M16.4 16.4l2.1 2.1M18.5 5.5l-2.1 2.1M7.6 16.4l-2.1 2.1"/></svg>',
  tool: '<svg class="rt-ico" viewBox="0 0 24 24"><path d="M14.5 6.5a3.8 3.8 0 0 1 5 5L10 21l-5-5z"/><path d="M14.5 6.5 17.5 9.5"/></svg>',
  out: '<svg class="rt-ico" viewBox="0 0 24 24"><path d="M4 12h13"/><path d="M13 6l6 6-6 6"/></svg>',
  done: '<svg class="rt-ico" viewBox="0 0 24 24"><path d="M20 6 9 17l-5-5"/></svg>',
  loop: '<svg class="rt-ico" viewBox="0 0 24 24"><path d="M20.5 12a8.5 8.5 0 1 1-2.5-6"/><path d="M21 3.5V9h-5.5"/></svg>',
};

function rtPhaseGroup(phase) {
  switch (phase) {
    case "on_input":
      return 0;
    case "pre_action":
    case "post_action":
      return 1;
    case "before_toolcall":
    case "after_toolcall":
      return 2;
    case "before_output":
      return 3;
    case "after_output":
      return 4;
  }
  return -1;
}
function rtShortTool(name) {
  var n = String(name || "");
  var i = n.lastIndexOf("__");
  if (i >= 0) n = n.slice(i + 2);
  return n.length > 14 ? n.slice(0, 13) + "…" : n;
}
// ## 为什么删掉「排队 / 中断 / 栈 / L1–L4 队列」
//
// 那四个数字块与五条队列**假设了一种具体的调度模型**（四级中断 + 可抢占栈，
// 有全局栈顶、有全局就绪队列）。重构后的内核是**虚拟化、按 agentID 划分**的：
// 每个 agent 各有自己的现场与进度，不存在一个全局的「栈顶」或「四级队列」。
//
// 强行画全局调度图会把多 agent 的并发现场抹成一个不存在的单线程 —— 用户看到的
// 「6 个子 agent 在并行」会被画成「一个 agent 在排队」。所以运行态只回答一件事：
// **每个 agent 走到哪一步**。
//
// （对齐 WebUI 09123e3b，那是同一裁定在服务端前端的落地。）
//
// ## 数据从哪来
//
// SSE stage 帧按 payload.agent_id 分桶到 state.agentStages：
//     buckets[agentID] = { phase: "...", trail: [...] }
// 没有 agent_id 的帧落空 key 桶，展示时归到根 agent 名下（与 WebUI 同口径）。

// rtAgentBucket 取/建某个 agent 的阶段桶。空 key = 根/默认桶。
function rtAgentBucket(agentID) {
  if (!state.agentStages) state.agentStages = {};
  var k = agentID || "";
  var b = state.agentStages[k];
  if (!b) b = state.agentStages[k] = { phase: "", trail: [], timer: null };
  if (!b.trail) b.trail = [];
  return b;
}

// rtTrailPushTo 往指定桶的阶段轨迹里落一条；同阶段同项只累加计数，不刷屏。
function rtTrailPushTo(bucket, g, kind, label, short) {
  if (!bucket) return;
  if (!bucket.trail) bucket.trail = [];
  var arr = bucket.trail;
  var last = arr.length ? arr[arr.length - 1] : null;
  if (last && last.g === g && last.kind === kind && last.short === short) {
    last.n = (last.n || 1) + 1;
    return;
  }
  arr.push({ g: g, kind: kind, label: label, short: short, n: 1 });
  if (arr.length > 24) arr.shift();
}

// rtPipelineHtml 渲染一条 5 段管道（输入 → 行动 ⇄工具 → 输出 → 结束）。
//
// hideTitle：卡内渲染时不要在每条管道上方重复「阶段管道」标题。
function rtPipelineHtml(phase, trail, hideTitle) {
  var g = rtPhaseGroup(phase || "");
  var toolFlash = !!state.toolFlash;
  var html = "";
  if (!hideTitle) {
    html +=
      '<div class="rt-section-title">' +
      __("阶段管道", "Stage pipeline") +
      (g < 0 ? "　" + __("（空闲）", "(idle)") : "") +
      "</div>";
  }
  html += '<div class="rt-pipe-row' + (g < 0 ? " rt-pipe-idle" : "") + '">';
  html += RT_PIPE_GROUPS.map((s, i) => {
    var items = (trail || []).filter((t) => (t.g | 0) === i);
    // 「工具」是循环格：一轮里可能调几十次工具/输出通道，全部追加会把这一格
    // 撑成长条，反而看不出「现在在调什么」。只留**最新一条**，右侧给本轮累计
    // 次数（与 WebUI 同一口径）。
    var cls = "rt-pipe-events";
    var body;
    if (!items.length) {
      body =
        '<span class="rt-chip rt-chip-none">' + __("无", "none") + "</span>";
    } else if (s.loop) {
      cls += " rt-pipe-scroll";
      var total = 0;
      for (var k = 0; k < items.length; k++) total += items[k].n || 1;
      var latest = items[items.length - 1];
      var lkind = latest.kind || "stage";
      var lico =
        lkind === "output" ? RT_ICO.out : lkind === "tool" ? RT_ICO.tool : "";
      body =
        '<span class="rt-chip rt-chip-' +
        lkind +
        (toolFlash ? " rt-chip-enter" : "") +
        '" title="' +
        escHtml(latest.label) +
        '">' +
        lico +
        '<b class="rt-chip-t">' +
        escHtml(latest.short || latest.label) +
        "</b>" +
        (latest.n > 1 ? '<i class="rt-chip-n">x' + latest.n + "</i>" : "") +
        "</span>" +
        '<i class="rt-scroll-count" title="' +
        __("本轮工具调用累计次数", "tool calls this turn") +
        '">x' +
        total +
        "</i>";
    } else {
      body = items
        .map((t) => {
          var kind = t.kind || "stage";
          var ico =
            kind === "output" ? RT_ICO.out : kind === "tool" ? RT_ICO.tool : "";
          return (
            '<span class="rt-chip rt-chip-' +
            kind +
            '" title="' +
            escHtml(t.label) +
            '">' +
            ico +
            '<b class="rt-chip-t">' +
            escHtml(t.short || t.label) +
            "</b>" +
            (t.n > 1 ? '<i class="rt-chip-n">x' + t.n + "</i>" : "") +
            "</span>"
          );
        })
        .join("");
    }
    return (
      '<div class="rt-pipe-cell' +
      (i === g ? " active" : "") +
      '">' +
      '<div class="rt-pipe-head">' +
      RT_ICO[s.ico] +
      "<b>" +
      __(s.zh, s.en) +
      "</b>" +
      (s.loop
        ? '<em class="rt-loop" title="' +
          __(
            "工具调用会回到行动后，可多次",
            "tool calls loop back; may repeat",
          ) +
          '">' +
          RT_ICO.loop +
          "</em>"
        : "") +
      '</div><div class="' +
      cls +
      '">' +
      body +
      "</div></div>"
    );
  }).join("");
  html += "</div>";
  return html;
}

// rtAgentPipelinesHtml 按 agentID 分组渲染阶段管道。
//
// 每个 agent 一张卡（id + 类型/根徽标），里面是它自己那份 5 段管道与轨迹。
// 没有阶段数据的 agent 也显示空管道 —— 读者能看到「它还没动」而不是「它不存在」。
function rtAgentPipelinesHtml(rt) {
  var agents = (rt && rt.agents && rt.agents.agents) || [];
  var rootID = (rt && rt.agent_id) || "";
  var buckets = state.agentStages || {};
  // 无 agent_id 的 stage 帧落空 key 桶；展示时归到根 agent 名下。
  var rootBucket = buckets[rootID] || buckets[""] || null;

  var order = [];
  var seen = {};
  function push(id) {
    if (!id || seen[id]) return;
    seen[id] = true;
    order.push(id);
  }
  if (rootID) push(rootID);
  agents.forEach((a) => push(a.id));
  Object.keys(buckets).forEach((id) => {
    if (id === "") return; // 空 key 桶归根，不单列
    push(id);
  });

  if (!order.length) {
    return (
      '<div class="rt-section-title">' +
      __("阶段管道", "Stage pipeline") +
      "</div>" +
      '<div class="rt-empty">' +
      __("暂无 agent", "no agents") +
      "</div>"
    );
  }

  var meta = {};
  agents.forEach((a) => (meta[a.id] = a));

  var cards = order
    .map((id) => {
      var b = id === rootID && rootBucket ? rootBucket : buckets[id] || {};
      var a = meta[id] || {};
      var type = a.type || "";
      var isRoot = id === rootID || a.child === false;
      var badges =
        (type && type !== id
          ? '<span class="rt-agent-type">' + escHtml(type) + "</span>"
          : "") +
        (isRoot
          ? '<span class="rt-agent-type rt-agent-root">' +
            __("根", "root") +
            "</span>"
          : "");
      return (
        '<div class="rt-agent-pipe">' +
        '<div class="rt-agent-pipe-head"><b>' +
        escHtml(id) +
        "</b>" +
        badges +
        "</div>" +
        rtPipelineHtml(b.phase || "", b.trail || [], true) +
        "</div>"
      );
    })
    .join("");

  return (
    '<div class="rt-section-title">' +
    __("阶段管道", "Stage pipeline") +
    "</div>" +
    '<div class="rt-agent-pipes">' +
    cards +
    "</div>"
  );
}

// ===== 通道拓扑（正方形网格布局，对齐 WebUI 7620f240）=====
// 每个 agent 一个方块：左输入、中卡片、右输出；块边长按 k·ln(通道数+b)
// 定，整体按正方形网格满铺（空格由填充块补上）。
var RT_OWNER_COLORS = [
  "#88c0d0",
  "#b48ead",
  "#a3be8c",
  "#ebcb8b",
  "#d08770",
  "#8fbcbb",
];
var RT_OWNER_COLORS_MONO = [
  "#e6e9ef",
  "#c2c7d0",
  "#9aa0ad",
  "#7b818d",
  "#5f6570",
  "#454a55",
];
function rtOwnerColors() {
  return document.documentElement.getAttribute("data-color") === "mono"
    ? RT_OWNER_COLORS_MONO
    : RT_OWNER_COLORS;
}
function rtLoadPct(sc, ctxFull) {
  sc = sc || {};
  var q = sc.interrupt_queues || [0, 0, 0, 0, 0];
  var backlog =
    (sc.ready_queue_depth || 0) +
    (sc.pending_interrupts || 0) * 1.5 +
    (sc.suspend_stack || 0) * 2 +
    (q[1] || 0) * 1 +
    (q[2] || 0) * 1.2 +
    (q[3] || 0) * 1.5 +
    (q[4] || 0) * 2;
  var pct = 100 * (backlog / (backlog + 8));
  if (ctxFull) pct += 15;
  return Math.max(0, Math.min(100, Math.round(pct)));
}

function rtAgentIndex(runtimeSnapshot) {
  var rootID = runtimeSnapshot.agent_id || "";
  var list = (runtimeSnapshot.agents && runtimeSnapshot.agents.agents) || [];
  var residents = runtimeSnapshot.residents || [];
  var resMap = {};
  residents.forEach((r) => {
    if (r && r.id) resMap[r.id] = r;
  });
  var inputs = runtimeSnapshot.input_channels || [];
  var outChans = (runtimeSnapshot.channels || []).filter(
    (c) => c.direction === "out" || c.direction === "io",
  );
  var result = [];
  var byId = {};
  var colors = rtOwnerColors();
  function ensure(id, type, state, child, channelsArr) {
    if (byId[id]) return byId[id];
    var a = {
      id: id,
      type: type || "",
      state: state || "",
      child: !!child,
      inputs: [],
      outputs: [],
      load: 0,
      color: colors[result.length % colors.length],
      res: resMap[id] || null,
      ownCh: Array.isArray(channelsArr) ? channelsArr.slice() : [],
    };
    byId[id] = a;
    result.push(a);
    return a;
  }
  list.forEach((x) => {
    ensure(x.id, x.type, x.state, x.child, x.channels);
  });
  if (rootID && !byId[rootID]) ensure(rootID, "", "running", false, null);

  // 输入归属优先级：owner 明确指向 → 归它；owner 空/指向 root → 归 root；
  // 都没有时仅唯一声明者才认。
  var claimed = {};
  function claim(a, c) {
    if (!a) return false;
    a.inputs.push(c);
    claimed[c.name] = true;
    return true;
  }
  inputs.forEach((c) => {
    var o = c.owner || "";
    if (o === rootID) o = "";
    if (o && byId[o]) {
      claim(byId[o], c);
      return;
    }
    if (!o && byId[rootID]) {
      claim(byId[rootID], c);
      return;
    }
  });
  inputs.forEach((c) => {
    if (claimed[c.name]) return;
    var hits = result.filter((a) => a.ownCh.indexOf(c.name) !== -1);
    if (hits.length === 1) claim(hits[0], c);
  });
  var orphans = inputs.filter((c) => !claimed[c.name]);

  // 输出 + 繁忙。
  result.forEach((a) => {
    if (a.child) {
      var allowed = a.res && a.res.allowed_outputs;
      if (allowed && allowed.length) {
        allowed.forEach((n) => a.outputs.push(n));
      } else {
        a.inputs.forEach((c) => {
          if (c.output) a.outputs.push(c.output);
        });
      }
    } else {
      outChans.forEach((c) => a.outputs.push(c.name));
    }
    a.outputs = a.outputs.filter((v, i, s) => v && s.indexOf(v) === i);
    if (!a.child) a.load = rtLoadPct(runtimeSnapshot.scheduler || {}, false);
    else if (a.res) {
      a.load = rtLoadPct(
        {
          ready_queue_depth: a.res.ready_queue_depth,
          pending_interrupts: a.res.pending_interrupts,
          suspend_stack: a.res.suspend_stack,
          interrupt_queues: a.res.interrupt_queues || [],
        },
        a.res.context_full,
      );
    }
  });
  return { agents: result, orphans: orphans, rootID: rootID };
}

// rtSquareGrid：每块严格正方形、整图严格正方形且满铺（对齐 WebUI 7620f240）。
function rtSquareGrid(items, W) {
  var B = 2;
  var MIN_BLOCK_PX = 190;
  var L = items.map((it) => Math.log((it.w > 0 ? it.w : 1) + B));
  var sumL2 = L.reduce((a, v) => a + v * v, 0) || 1;
  var root = Math.sqrt(sumL2);
  var ratios = L.map((v) => v / root);
  var minRatio = Math.min.apply(null, ratios);
  var S = Math.max(W, MIN_BLOCK_PX / Math.max(minRatio, 0.0001));
  if (S > W * 1.35) S = W * 1.35;

  var cell = Math.max(56, Math.round(S / Math.max(2, Math.round(S / 150))));
  var gridN = Math.max(1, Math.round(S / cell));
  var sides = ratios.map((r) => Math.max(1, Math.round(r * gridN)));
  var guard = 0;
  while (
    sides.reduce((a, d) => a + d * d, 0) > gridN * gridN &&
    guard++ < 200
  ) {
    var mi = 0;
    for (var i = 1; i < sides.length; i++) {
      if (sides[i] > sides[mi]) mi = i;
    }
    if (sides[mi] <= 1) break;
    sides[mi]--;
  }

  var occ = [];
  for (var y = 0; y < gridN; y++) occ.push(new Array(gridN).fill(false));
  function fits(x, y, d) {
    if (x + d > gridN || y + d > gridN) return false;
    for (var yy = y; yy < y + d; yy++) {
      for (var xx = x; xx < x + d; xx++) {
        if (occ[yy][xx]) return false;
      }
    }
    return true;
  }
  function mark(x, y, d) {
    for (var yy = y; yy < y + d; yy++) {
      for (var xx = x; xx < x + d; xx++) occ[yy][xx] = true;
    }
  }

  var out = [];
  var order = items
    .map((it, i) => ({ i: i, d: sides[i] }))
    .sort((a, b) => b.d - a.d);
  var placed = {};
  order.forEach((o) => {
    var d = o.d;
    var pos = null;
    for (var y = 0; y < gridN && !pos; y++) {
      for (var x = 0; x < gridN; x++) {
        if (fits(x, y, d)) {
          pos = { x: x, y: y };
          break;
        }
      }
    }
    if (!pos) {
      d = 1;
      for (var y2 = 0; y2 < gridN && !pos; y2++) {
        for (var x2 = 0; x2 < gridN; x2++) {
          if (fits(x2, y2, 1)) {
            pos = { x: x2, y: y2 };
            break;
          }
        }
      }
      if (!pos) return;
    }
    mark(pos.x, pos.y, d);
    placed[o.i] = {
      x: pos.x * cell,
      y: pos.y * cell,
      w: d * cell,
      h: d * cell,
    };
  });
  items.forEach((it, i) => {
    if (placed[i]) {
      out.push({
        i: i,
        x: placed[i].x,
        y: placed[i].y,
        w: placed[i].w,
        h: placed[i].h,
      });
    }
  });
  for (var y = 0; y < gridN; y++) {
    for (var x = 0; x < gridN; x++) {
      if (occ[y][x]) continue;
      var maxd = 1;
      while (x + maxd <= gridN && y + maxd <= gridN && fits(x, y, maxd)) {
        maxd++;
      }
      maxd--;
      if (maxd < 1) maxd = 1;
      mark(x, y, maxd);
      out.push({
        fill: true,
        x: x * cell,
        y: y * cell,
        w: maxd * cell,
        h: maxd * cell,
      });
    }
  }
  out.gridN = gridN;
  out.cell = cell;
  out.size = gridN * cell;
  return out;
}

// rtTileInner：一个方块内部（左输入 / 中卡片 / 右输出）。
function rtTileInner(b, w, h) {
  var isOrphan = !!b.orphan;
  var nin = (b.inputs || []).length;
  var nout = (b.outputs || []).length;
  var hasIn = nin > 0;
  var hasOut = nout > 0;
  var sidesN = (hasIn ? 1 : 0) + (hasOut ? 1 : 0);
  var fontPx = 13;
  function needPx(list, isIn) {
    var mx = 0;
    (list || []).forEach((ch) => {
      var nm = isIn
        ? ch && ch.name != null
          ? ch.name
          : ch
        : ch == null
          ? ""
          : ch;
      var txt = String(nm == null ? "" : nm);
      var wpx = 0;
      for (var i = 0; i < txt.length; i++) {
        wpx += txt.charCodeAt(i) > 0x2e80 ? fontPx : fontPx * 0.56;
      }
      if (wpx > mx) mx = wpx;
    });
    return mx;
  }
  var sideW = 0;
  if (sidesN > 0) {
    var needIn = hasIn ? needPx(b.inputs, true) + 10 : 0;
    var needOut = hasOut ? needPx(b.outputs, false) + 10 : 0;
    var need = Math.max(needIn, needOut);
    var maxSide = Math.round(w * 0.5);
    var minSide = 48;
    sideW = Math.max(minSide, Math.min(maxSide, need));
    if (sidesN === 2) {
      var s1 = Math.max(minSide, Math.min(maxSide, needIn));
      var s2 = Math.max(minSide, Math.min(maxSide, needOut));
      if (s1 + s2 > w - 60) {
        var scale = (w - 60) / (s1 + s2);
        s1 = Math.round(s1 * scale);
        s2 = Math.round(s2 * scale);
      }
      sideW = Math.max(s1, s2);
    }
  }
  if (sideW < 0) sideW = 0;
  var midW = w - sideW * sidesN;
  if (midW < 60 && sidesN > 0) {
    var give = Math.max(0, sideW - Math.max(0, (w - 60) / sidesN));
    sideW -= give;
    midW = w - sideW * sidesN;
  }

  function pickK(n) {
    var best = { k: 1, score: Infinity };
    var maxK = Math.max(1, Math.min(n, 4));
    for (var k = 1; k <= maxK; k++) {
      var rows = Math.ceil(n / k);
      var cw = sideW / k;
      var ch = h / rows;
      var score = Math.abs(cw / ch - 1);
      if (score < best.score) best = { k: k, score: score };
    }
    return best.k;
  }
  function grid(list, isIn) {
    if (!list || !list.length) return "";
    var k = pickK(list.length);
    var rows = Math.ceil(list.length / k);
    var cells = list
      .map((ch) => {
        var nm = isIn
          ? ch && ch.name != null
            ? ch.name
            : ch
          : ch == null
            ? ""
            : ch;
        var cap = isIn && ch && ch.capacity ? ch.capacity : "";
        var tt = escHtml(nm) + (cap ? " · " + escHtml(cap) : "");
        var accent = isIn
          ? "background:color-mix(in srgb, " +
            b.color +
            " 16%, var(--bg-input));border-color:color-mix(in srgb, " +
            b.color +
            " 45%, var(--border-color))"
          : "background:var(--bg-input);border-color:var(--border-color)";
        return (
          '<div class="tp-sq ' +
          (isIn ? "tp-sq-in" : "tp-sq-out") +
          '" data-ch="' +
          escHtml(nm) +
          '" title="' +
          tt +
          '" style="' +
          accent +
          '"><span class="tp-sq-lb">' +
          escHtml(nm) +
          "</span></div>"
        );
      })
      .join("");
    return (
      '<div class="tp-grid ' +
      (isIn ? "tp-grid-in" : "tp-grid-out") +
      '" style="flex:0 0 ' +
      sideW +
      "px;grid-template-columns:repeat(" +
      k +
      ",1fr);grid-template-rows:repeat(" +
      rows +
      ',1fr)">' +
      cells +
      "</div>"
    );
  }
  var inGrid = hasIn ? grid(b.inputs, true) : "";
  var outGrid = hasOut ? grid(b.outputs, false) : "";
  var mid;
  if (isOrphan) {
    mid =
      '<div class="tp-card tp-card-orphan">' +
      escHtml(__("悬空", "orphan")) +
      "</div>";
  } else {
    var showType = b.type && b.type !== b.id;
    mid =
      '<div class="tp-card" data-agent="' +
      escHtml(b.id) +
      '" style="--card-accent:' +
      b.color +
      '">' +
      '<div class="tp-card-id" title="' +
      escHtml(b.id) +
      '"><i class="tp-dot"></i>' +
      escHtml(b.id || "—") +
      "</div>" +
      (showType
        ? '<div class="tp-card-type">' + escHtml(b.type) + "</div>"
        : "") +
      '<div class="tp-card-bar"><i style="width:' +
      Math.max(2, b.load || 0) +
      '%"></i></div>' +
      '<div class="tp-card-load">' +
      (b.load || 0) +
      "% " +
      escHtml(__("繁忙", "busy")) +
      "</div></div>";
  }
  var midStyle =
    midW > 0 ? ' style="flex:0 0 ' + midW + 'px"' : ' style="flex:1"';
  return (
    inGrid + '<div class="tp-mid"' + midStyle + ">" + mid + "</div>" + outGrid
  );
}

function rtTopologyHtml(runtimeSnapshot, W) {
  var idx = rtAgentIndex(runtimeSnapshot);
  var boxes = idx.agents.slice();
  if (idx.orphans.length) {
    boxes.push({
      id: "__orphan__",
      orphan: true,
      inputs: idx.orphans,
      outputs: [],
      color: "#6b7280",
      load: 0,
    });
  }
  var title =
    '<div class="rt-section-title">' +
    __("通道拓扑", "Channel topology") +
    "</div>";
  if (!boxes.length) {
    return (
      title +
      '<div class="tp-treemap"><div class="rt-empty">' +
      __("暂无通道 / agent", "no channels / agents") +
      "</div></div>"
    );
  }
  var items = boxes.map((b) => {
    var w;
    if (b.orphan) w = 1.2;
    else {
      var n =
        (b.inputs ? b.inputs.length : 0) + (b.outputs ? b.outputs.length : 0);
      w = n > 0 ? n : 1;
    }
    return { b: b, w: w };
  });
  var rects = rtSquareGrid(items, W);
  var gridSize = rects.size || W;
  var GAP = 8;
  var html = "";
  rects.forEach((rc) => {
    var pos =
      "left:" +
      (rc.x + GAP / 2) +
      "px;top:" +
      (rc.y + GAP / 2) +
      "px;width:" +
      Math.max(0, rc.w - GAP) +
      "px;height:" +
      Math.max(0, rc.h - GAP) +
      "px;";
    if (rc.fill) {
      html += '<div class="tp-tile tp-fill" style="' + pos + '"></div>';
      return;
    }
    var b = items[rc.i].b;
    var pw = Math.max(0, rc.w - GAP - 18);
    var ph = Math.max(0, rc.h - GAP - 18);
    var inner = rtTileInner(b, pw, ph);
    var shortSide = Math.min(rc.w, rc.h);
    var tpScale = Math.max(1, Math.min(2.6, shortSide / 190));
    var tpSq = Math.max(1, Math.min(1.35, shortSide / 260));
    html +=
      '<div class="tp-tile' +
      (b.orphan ? " tp-box-orphan" : "") +
      '" style="' +
      pos +
      "--box-accent:" +
      (b.orphan ? "#6b7280" : b.color) +
      ";--tp-scale:" +
      tpScale.toFixed(2) +
      ";--tp-sq:" +
      tpSq.toFixed(2) +
      '">' +
      inner +
      "</div>";
  });
  return (
    title +
    '<div id="rt-topo-dom" class="tp-treemap" style="width:' +
    gridSize +
    "px;height:" +
    gridSize +
    'px">' +
    html +
    "</div>"
  );
}

function renderRuntimePanel() {
  var title = __("运行态", "Runtime");
  var rt = state.runtime;
  // 工具格的滑入动画只在「新到一条工具调用」那一次播放：overview 是整块
  // innerHTML 重建，节点每次都是新的；若无条件带动画类，任何重渲染都会闪一下。
  if (!rt) {
    state.toolFlash = false;
    return (
      '<div class="card"><h2>' +
      title +
      '</h2><p class="rt-empty">' +
      __("运行态数据不可用", "runtime unavailable") +
      "</p></div>"
    );
  }
  var html = '<div class="card"><h2>' + title + "</h2>";
  html += rtAgentPipelinesHtml(rt);
  // 拓扑按可用宽度布局；view-overview 已有上一轮节点，可直接量。
  var ovWrap = document.getElementById("view-overview");
  var availW =
    ovWrap && ovWrap.clientWidth ? Math.max(240, ovWrap.clientWidth - 28) : 720;
  html += rtTopologyHtml(rt, availW);
  html += "</div>";
  state.toolFlash = false;
  return html;
}

// 开源许可卡：协议标识 + 协议全文 + 源码仓库。
// AGPL-3.0 §13 的义务是「向网络使用者提供取得 Corresponding Source 的机会」——
// 只给一个仓库链接、不写协议名，使用者看不出这受什么许可约束。
function renderLegalCard() {
  var b = (state.kernel || {}).build || {};
  var src = b.source_url || "";
  var lic = b.license || "";
  var licURL = b.license_url || "";
  if (!lic && !src) return "";
  function row(key, val) {
    return (
      '<div class="kv-row"><span class="key">' +
      escHtml(key) +
      '</span><span class="val">' +
      val +
      "</span></div>"
    );
  }
  function a(href, text) {
    return (
      '<a href="' +
      escHtml(href) +
      '" target="_blank" rel="noopener noreferrer">' +
      escHtml(text) +
      "</a>"
    );
  }
  var rows = "";
  if (lic)
    rows += row(
      __("许可协议", "License"),
      licURL ? a(licURL, lic) : escHtml(lic),
    );
  if (src) rows += row(__("源码仓库", "Source"), a(src, src));
  // 网络条款只在 AGPL 系的许可下才成立，所以按标识判断，不硬写协议名。
  var note =
    lic && lic.toUpperCase().indexOf("AGPL") >= 0
      ? '<p class="rt-empty">' +
        __(
          "网络服务条款（§13）：把修改后的版本作为网络服务对外提供时，必须向使用者提供取得对应源码的途径。",
          "Network clause (section 13): offering a modified version as a network service requires giving users a way to obtain the Corresponding Source.",
        ) +
        "</p>"
      : "";
  return (
    '<div class="card"><h2>' +
    __("开源许可", "License") +
    "</h2>" +
    rows +
    note +
    "</div>"
  );
}

function renderOverview() {
  var s = state.status || {};
  var k = state.kernel;
  var html =
    '<div class="grid-4">' +
    statCard(__("运行状态", "Status"), s.status || "unknown", "running") +
    statCard(
      __("运行时间", "Uptime"),
      '<span id="uptime-val">' +
        (state.startedAt ? fmtUptime(Date.now() - state.startedAt) : "-") +
        "</span>",
      "uptime",
    ) +
    statCard(__("插件", "Plugins"), (k?.plugins || []).length || 0, "plugin") +
    statCard(
      __("版本", "Version"),
      (() => {
        // 构建身份取自 /kernel 的 build。
        var b = (k && k.build) || {};
        var v = b.version || s.version || "";
        if (!v) return "-";
        var sha =
          b.commit && b.commit !== "unknown"
            ? String(b.commit).slice(0, 7)
            : "";
        return (
          "v" +
          escHtml(v) +
          '<div class="stat-sub">' +
          escHtml(b.kernel_name || "HologramAgent") +
          (sha ? " · " + escHtml(sha) : "") +
          "</div>"
        );
      })(),
      "version",
    ) +
    "</div>";
  if (k) {
    html +=
      '<div class="grid-2">' +
      '<div class="card"><h2>' +
      __("LLM 状态", "LLM Status") +
      "</h2>" +
      '<div class="kv-row"><span class="key">Provider</span><span class="val">' +
      (k.llm?.provider || __("未配置", "Not configured")) +
      "</span></div>" +
      '<div class="kv-row"><span class="key">' +
      __("可用源", "Sources") +
      '</span><span class="val">' +
      (k.llm?.sources || 0) +
      "</span></div>" +
      '<div class="kv-row"><span class="key">' +
      __("状态", "Status") +
      '</span><span class="val"><span class="status-dot ' +
      (k.llm?.available ? "dot-green" : "dot-red") +
      '"></span>' +
      (k.llm?.available
        ? __("运行中", "Running")
        : __("不可用", "Unavailable")) +
      "</span></div>" +
      "</div>" +
      '<div class="card"><h2>' +
      __("记忆状态", "Memory Status") +
      "</h2>" +
      '<div class="kv-row"><span class="key">' +
      __("图记忆", "Graph Memory") +
      '</span><span class="val"><span class="status-dot ' +
      (k.memory?.available ? "dot-green" : "dot-gray") +
      '"></span>' +
      (k.memory?.available
        ? k.memory.entity_count +
          __(" 实体, ", " entities, ") +
          k.memory.relation_count +
          __(" 关系", " relations")
        : __("未初始化", "Uninitialized")) +
      "</span></div>" +
      '<div class="kv-row"><span class="key">' +
      __("文档记忆", "Document Memory") +
      '</span><span class="val">' +
      (k.documents?.available
        ? k.documents.doc_count + __(" 文档", " docs")
        : __("未初始化", "Uninitialized")) +
      "</span></div>" +
      '<div class="kv-row"><span class="key">' +
      __("文本记忆", "Text Memory") +
      '</span><span class="val">' +
      (k.text_memory?.available
        ? k.text_memory.file_count + __(" 文件", " files")
        : __("未初始化", "Uninitialized")) +
      "</span></div>" +
      '<div class="kv-row"><span class="key">' +
      __("知识库", "Knowledge") +
      '</span><span class="val">' +
      (k.knowledge?.available
        ? knowledgeCount(k.knowledge) == null
          ? __("0 项", "0 items")
          : knowledgeCount(k.knowledge) + __(" 项", " items")
        : __("未初始化", "Uninitialized")) +
      "</span></div>" +
      "</div></div>";
  }
  html += renderRuntimePanel();
  html +=
    '<div class="card"><h2>' +
    __("运行时", "Runtime") +
    '</h2><div class="grid-3">' +
    statCard("Goroutines", k?.runtime?.goroutines || "-", "") +
    statCard(
      __("内存", "Memory"),
      k?.runtime?.memory_mb ? k.runtime.memory_mb + " MB" : "-",
      "",
    ) +
    statCard("Go " + __("版本", "Version"), k?.runtime?.go_version || "-", "") +
    "</div></div>";
  html += renderDiagPanel();
  html += renderLegalCard();
  document.getElementById("view-overview").innerHTML = html;
}

// renderDiagPanel 协议对齐补齐的诊断卡片（agents / network / tracker / config）。
// 全部走 `(x && x.y)` 的安全取值：任一端点没取到（老内核无该路由、
// 连接断开）都只显示 "-"，不抛错 —— 与既有卡片一致。
function renderDiagPanel() {
  var a = state.agents || {};
  var list = a.agents || [];
  var main0 = list[0] || {};
  var nw = state.network || {};
  var tk = state.tracker || {};
  var cfg = state.runConfig || {};
  var llmOk = main0.network && main0.network.llm_api_reachable;

  return (
    '<div class="card"><h2>' +
    __("诊断", "Diagnostics") +
    '</h2><div class="grid-4">' +
    statCard(
      __("Agent 健康", "Agent health"),
      main0.health === 1
        ? __("正常", "healthy")
        : main0.health === 0
          ? "-"
          : __("异常", "unhealthy"),
      main0.health === 1 ? "running" : "",
    ) +
    statCard(
      __("LLM 可达", "LLM reachable"),
      llmOk === true ? __("是", "yes") : llmOk === false ? __("否", "no") : "-",
      llmOk === false ? "denied" : "",
    ) +
    statCard(
      __("网络端点", "Endpoints"),
      Array.isArray(nw.endpoints) ? String(nw.endpoints.length) : "-",
      "",
    ) +
    statCard(
      __("文件变更集", "Changesets"),
      tk.changesets === undefined ? "-" : String(tk.changesets),
      tk.has_changes ? "warn" : "",
    ) +
    "</div>" +
    '<div class="grid-2" style="margin-top:10px">' +
    "<div><b>" +
    __("数据目录", "Data dir") +
    "</b>: " +
    escHtml(cfg?.daemon?.data_dir || "-") +
    "</div>" +
    "<div><b>" +
    __("心跳间隔", "Heartbeat") +
    "</b>: " +
    (cfg?.daemon?.heartbeat_interval
      ? Math.round(cfg.daemon.heartbeat_interval / 1e6) + " ms"
      : "-") +
    "</div>" +
    "</div></div>"
  );
}

// renderPersona 人设面板：展示 /persona 返回的人格设定。
// 只读展示。当前先不做编辑 —— 编辑要处理保存、失败回滚、并发覆盖，
// 与"协议对齐"是两件事，混在一起容易做半。
function renderPersona() {
  var el = document.getElementById("view-persona");
  if (!el) return;
  var p = state.persona || {};
  var prompt = p.current_prompt || "";
  el.innerHTML =
    '<div class="card"><h2>' +
    __("人设", "Persona") +
    '</h2><div class="grid-3">' +
    statCard(
      __("已初始化", "Initialized"),
      p.initialized ? __("是", "yes") : __("否", "no"),
      p.initialized ? "running" : "",
    ) +
    statCard(
      __("文件覆盖", "File override"),
      p.file_override ? __("开", "on") : __("关", "off"),
      "",
    ) +
    statCard(__("提示词长度", "Prompt length"), String(prompt.length), "") +
    "</div>" +
    '<h2 class="mt-12">' +
    __("当前提示词", "Current prompt") +
    '</h2><pre class="pre-wrap">' +
    escHtml(prompt || __("（空）", "(empty)")) +
    "</pre></div>";
}

// renderProxy 反代面板：展示 /proxy 的挂载与模式。
function renderProxy() {
  var el = document.getElementById("view-proxy");
  if (!el) return;
  var px = state.proxy || {};
  var svc = state.proxyServices || null;
  var list = svc && Array.isArray(svc.services) ? svc.services : null;

  // 顶部只留**有用的三条**：基础域名、模式、服务数。
  // 原来还有「手动」一项 —— 它回答的是"配置来源"，而用户来这一页是为了
  // "打开某个插件 UI"，那个数字不改变任何操作。
  var head =
    '<div class="card"><h2>' +
    __("反代", "Reverse Proxy") +
    '</h2><div class="grid-3">' +
    statCard(__("基础域名", "Base domain"), px.base_domain || "-", "") +
    statCard(__("模式", "Mode"), px.mode || "-", "") +
    statCard(__("服务", "Services"), list ? String(list.length) : "-", "") +
    "</div>";

  if (!list) {
    el.innerHTML =
      head +
      '<p class="muted";font-size:13px">' +
      __("反代服务不可用", "Proxy services unavailable") +
      "</p></div>";
    return;
  }

  if (!list.length) {
    el.innerHTML =
      head +
      '<p class="muted";font-size:13px">' +
      __(
        "暂无被反代的插件服务。插件在 plugin.json 的 proxies 字段里声明后会自动出现在这里。",
        "No proxied plugin services yet. Declare them in plugin.json's proxies field.",
      ) +
      "</p></div>";
    return;
  }

  // ★ 不带 token 拼到链接里：GUI 与浏览器同源策略不同，
  //   __token 是 WebUI 给浏览器子域场景用的；GUI 直接开系统浏览器，
  //   用户在那里有自己的会话。硬塞 token 反而把凭据写进了 URL 历史。
  var rows = list
    .map((s) => {
      var ok = s.ok !== false;
      var dot =
        '<span class="svc-dot" style="background:' +
        (ok ? "var(--ok, #22c55e)" : "var(--danger, #d1383d)") +
        '"></span>';
      var tags =
        (s.websocket ? '<span class="svc-tag">WS</span>' : "") +
        (s.auth === "none"
          ? '<span class="svc-tag svc-tag-warn">' +
            __("未保护", "unprotected") +
            "</span>"
          : "");
      // 主入口优先 url_portal（路径形态）：无 DNS 依赖，单端口穿透/子域无
      // 证书时都能用。子域形态要求 DNS 能解析 <host>.<基域名>，外部常常不可达。
      //
      // ★ 带上 ?__token=<api_key>（对齐 WebUI renderProxyServicesCard）。
      //
      //   服务端 proxy.go 的 authorizeProxy 接受三种凭证：
      //     ① 门户会话 cookie（同站子域导航时自带）
      //     ② X-API-Key / Bearer（脚本与非浏览器客户端）
      //     ③ ?__token=（与 X-API-Key 同一把密钥，专为「点一下直接打开」）
      //
      //   不带 token 时，反代入口与当前连接**不同域**就必迒 401：
      //   cookie 按域名隔离（正确的安全行为），而 GUI 的会话建在连接的 host 上。
      //   实测：连接是 192.168.2.60，打开 homeagent.jianfgit.xyz/qq/ → 直接返回
      //   “需要先登录门户或用 X-API-Key 访问”。
      //
      //   ★ token 只加在**主入口**，不加在子域备选上：子域形态
      //     本来就靠同站 cookie 工作，往里塞密钥会让凭据进入 URL 历史与日志。
      var apiKey = (state.currentConn && state.currentConn.apiKey) || "";
      function withToken(u) {
        if (!u || !apiKey) return u;
        return (
          u +
          (u.indexOf("?") >= 0 ? "&" : "?") +
          "__token=" +
          encodeURIComponent(apiKey)
        );
      }
      var primary = withToken(s.url_portal || s.url || "");
      var secondary =
        s.url && s.url_portal && s.url !== s.url_portal ? s.url : "";
      var action;
      if (ok && primary) {
        action =
          '<button class="btn btn-primary btn-sm" onclick="openServiceUi(' +
          JSON.stringify(primary).replace(/"/g, "&quot;") +
          ')">' +
          __("打开", "Open") +
          "</button>";
        if (secondary) {
          action +=
            '<button class="btn btn-ghost btn-sm" title="' +
            escHtml(secondary) +
            '" onclick="openServiceUi(' +
            JSON.stringify(secondary).replace(/"/g, "&quot;") +
            ')">' +
            __("子域", "subdomain") +
            "</button>";
        }
      } else {
        action =
          '<span class="svc-err" title="' +
          escHtml(s.error || "") +
          '">' +
          escHtml(s.error || __("不可用", "unavailable")) +
          "</span>";
      }
      return (
        '<div class="svc-row">' +
        dot +
        '<span class="svc-name">' +
        escHtml(s.plugin_name || s.plugin || "?") +
        "</span>" +
        '<span class="svc-sub">' +
        escHtml(s.name || "") +
        "</span>" +
        tags +
        '<span class="svc-actions">' +
        action +
        "</span>" +
        "</div>"
      );
    })
    .join("");

  el.innerHTML =
    head +
    '<div class="card"><div class="svc-list">' +
    rows +
    "</div></div></div>";
}

// openServiceUi 在应用内新窗口打开反代入口（带 ?__token= 或门户会话）。
//
// 为什么不在**主窗口**直接跳转：主窗口是应用本体，被导航走就回不来了。
// 开新窗口则既保留会话（同 session），又能随时关掉。
// 主进程侧只放行 http/https（见 main.js 的 setWindowOpenHandler）。
// openServiceUi 在**应用内新窗口**打开插件 UI（带 ?__token=）。
//
// 为什么不是"openExternal 到系统浏览器"：反代页的用途就是打开插件 UI，
// 甩到系统浏览器用户要在两个应用之间切换、且浏览器里没有本应用的门户会话。
// （主进程侧仍有 openExternal IPC，留给确实需要离开应用的场景。）
function openServiceUi(url) {
  if (!url) return;
  // ★ 应用内新窗口打开，不抽系统浏览器。
  //
  //   反代页的用途就是打开插件 UI。甩到系统浏览器意味着用户要在两个
  //   应用之间切换、而且浏览器里没有本应用已建立的登录态。
  //   WebUI 用 target="_blank"，在浏览器里天然就是“同上下文开新标签”——
  //   桌面端要还原的是**这个语义**。
  //
  //   安全边界在主进程侧（main.js 的 setWindowOpenHandler）：
  //   只放行 http/https、新窗口不给 preload/node、用独立 session 分区。
  window.open(url, "_blank", "noopener");
}

// ===== Chat =====
var _chatLayoutBuilt = false;

// 字节数人性化显示（附件卡片用，对齐 WebUI formatBytes）。
function formatBytes(n) {
  if (!n || n <= 0) return "";
  var units = ["B", "KB", "MB", "GB"];
  var i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return (i === 0 ? n : n.toFixed(1)) + " " + units[i];
}

// resolveAttUrl 把服务端相对上传路径解析到当前后端地址。
// WebUI 与后端同源，相对路径可直接用；GUI 是独立渲染进程，必须补
// currentConn.url，否则 <img>/<a> 会指向 Electron 本地文件而不是服务器。
function resolveAttUrl(u) {
  if (!u) return "";
  var s = String(u);
  if (s.startsWith("/uploads/") || s.startsWith("/files/")) {
    var base = (state.currentConn && state.currentConn.url) || "";
    return base.replace(/\/+$/, "") + s;
  }
  return s;
}

// openImgViewer：在聊天里点图片时开一个全屏放大层（避免直接跳新页）。
function openImgViewer(src) {
  if (!src) return;
  var old = document.getElementById("img-viewer");
  if (old) old.remove();
  var ov = document.createElement("div");
  ov.id = "img-viewer";
  ov.style.cssText =
    "position:fixed;inset:0;z-index:9999;background:rgba(0,0,0,0.82);" +
    "display:flex;align-items:center;justify-content:center;cursor:zoom-out";
  var im = document.createElement("img");
  im.src = src;
  im.style.cssText =
    "max-width:94vw;max-height:92vh;border-radius:8px;box-shadow:0 8px 40px rgba(0,0,0,0.5)";
  ov.appendChild(im);
  ov.addEventListener("click", () => {
    ov.remove();
  });
  document.addEventListener("keydown", function esc(e) {
    if (e.key === "Escape") {
      ov.remove();
      document.removeEventListener("keydown", esc);
    }
  });
  document.body.appendChild(ov);
}

function buildChatLayout() {
  // 布局模板已抽到 renderer/chat-layout.js（纯函数，输入状态 → 返回 HTML）。
  // 判据可以直接 require 那个模块断言标签配平 / 面板齐全，不必再切源码文本。
  var cont = document.getElementById("view-chat");
  var html = ChatLayout.buildChatLayout({
    kernel: state.kernel || {},
    chatStage: state.chatStage,
    messages: state.messages,
    currentConn: state.currentConn,
    agentId: activeChatAgent(),
    isMainAgent: isMainChatAgent(),
    placeholder: chatInputPlaceholder(canInputChatAgent()),
    t: __,
    esc: escHtml,
  });
  cont.innerHTML = html;
  _chatLayoutBuilt = true;
  initChatDragDrop();
  renderChatAgentSidebar();
  updateChatInputState();
}

// autoGrowChatInput 让输入框跟着内容长高（上限 40vh，超过则内部滚动）。
//
// 为何需要：<textarea rows=1> 默认高度固定，多行内容只能靠内部滚动条看 ——
// 用户无法一眼看到自己写了多少，粘贴长文本时尤其难受。
//
// 做法：先置 height=auto 让浏览器按内容算出 scrollHeight，再夹到上限。
// 必须先置 auto：否则 height 已定死，scrollHeight 恒等于当前高度，
// 永远长不大（这是这类写法最常见的 bug）。
//
// 对齐 WebUI 的 autoGrowChatInput。
function autoGrowChatInput(el) {
  if (!el) return;
  el.style.height = "auto";
  var max = Math.round(window.innerHeight * 0.4);
  var next = Math.min(el.scrollHeight, max);
  el.style.height = next + "px";
  el.style.overflowY = el.scrollHeight > max ? "auto" : "hidden";
}

var CHAN_COLORS = [
  "#e08a5f",
  "#5f9fe0",
  "#6bbf8f",
  "#c06bbf",
  "#d9a13b",
  "#5fb3bf",
  "#b06b6b",
  "#7f8ce0",
];

function chanColor(src) {
  var h = 0;
  for (var i = 0; i < src.length; i++) h = (h * 31 + src.charCodeAt(i)) >>> 0;
  return CHAN_COLORS[h % CHAN_COLORS.length];
}

function chanLetter(src) {
  var s = (src || "").trim();
  if (!s) return "C";
  var ch = s.charAt(0).toUpperCase();
  return /[A-Za-z0-9]/.test(ch) ? ch : "C";
}

// renderToolCard 渲染单个工具调用卡。
// 独立成函数是为了让分组逻辑能复用（组卡展开后要逐个渲染）。
function renderToolCard(tc, drip) {
  var argsStr =
    typeof tc.args === "object"
      ? JSON.stringify(tc.args, null, 1)
      : tc.args || "";
  var resultStr = tc.result
    ? typeof tc.result === "object"
      ? JSON.stringify(tc.result, null, 1)
      : String(tc.result)
    : "";
  var running = !resultStr && tc.status !== "denied";
  var error = tc.status === "error" || tc.status === "denied" || !!tc.error;
  var iconSvg = error
    ? '<svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="9"/><path d="M5.6 5.6l12.8 12.8"/></svg>'
    : running
      ? '<span class="tc-spinner"></span>'
      : '<svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M14.7 6.3a4 4 0 0 0-5.4 5.4L3 18l3 3 6.3-6.3a4 4 0 0 0 5.4-5.4l-2.9 2.9-2.5-.6-.6-2.5z"/></svg>';
  var statusHtml =
    tc.status === "denied"
      ? '<span class="tc-state tc-deny">' + __("已拒绝", "Denied") + "</span>"
      : running
        ? '<span class="tc-state tc-run">' + __("调用中", "Running") + "</span>"
        : '<span class="tc-state tc-done">' + __("完成", "Done") + "</span>";
  var pluginHtml = tc.plugin
    ? '<span class="tc-plugin">' + escHtml(tc.plugin) + "</span>"
    : "";
  return (
    '<div class="tool-card' +
    (error ? " tc-error" : running ? " tc-running" : " tc-done") +
    (drip ? " tool-drip-in" : "") +
    '" data-tool="' +
    escHtml(tc.tool || tc.name || "") +
    '" onclick="toggleToolCall(this)">' +
    '<div class="tc-line"><span class="tc-ico">' +
    iconSvg +
    '</span><span class="tc-name">' +
    escHtml(tc.tool || tc.name || "") +
    "</span>" +
    pluginHtml +
    statusHtml +
    '<span class="tc-caret">▾</span></div>' +
    '<div class="tc-detail" style="display:none">' +
    (argsStr && argsStr !== "{}"
      ? '<div class="tc-args"><div class="tc-detail-label">' +
        __("参数", "Args") +
        "</div>" +
        escHtml(argsStr) +
        "</div>"
      : "") +
    (resultStr
      ? '<div class="tc-result"><div class="tc-detail-label">' +
        __("结果", "Result") +
        "</div>" +
        escHtml(resultStr) +
        "</div>"
      : "") +
    "</div></div>"
  );
}

// renderToolGroupOrSingle 按数量决定形态：1 个走单卡，多个折成组卡。
// ★ 分组策略参考 PiDeck 的 tool-group-card。
function renderToolGroupOrSingle(tcs, newlyDone) {
  var cards = tcs.map((tc) =>
    renderToolCard(tc, newlyDone.indexOf(tc.tool || tc.name || "") !== -1),
  );
  if (cards.length === 1) return cards[0];
  return renderToolGroup(tcs, cards);
}

// renderToolGroup 组卡：头部脉冲点 + 计数 + 状态摘要，展开后逐个单卡。
function renderToolGroup(tcs, cards) {
  var runningN = 0;
  var errN = 0;
  tcs.forEach((tc) => {
    if (!tc.result && tc.status !== "denied") runningN++;
    if (tc.status === "error" || tc.status === "denied" || tc.error) errN++;
  });
  var tone =
    errN > 0 ? "tone-error" : runningN > 0 ? "tone-running" : "tone-done";
  var summary =
    errN > 0
      ? __("部分失败", "some failed")
      : runningN > 0
        ? __("进行中", "running")
        : __("完成", "done");
  return (
    '<div class="tool-group-card ' +
    tone +
    '">' +
    '<div class="tool-group-head" onclick="toggleToolGroup(this)">' +
    '<span class="tool-group-dot"></span>' +
    '<span class="tool-group-count">' +
    cards.length +
    "</span>" +
    '<span class="tool-group-label">' +
    __("个工具调用", "tool calls") +
    "</span>" +
    '<span class="tc-state">' +
    escHtml(summary) +
    "</span>" +
    '<span class="tc-caret"></span>' +
    "</div>" +
    '<div class="tool-group-body" style="display:none">' +
    cards.join("") +
    "</div></div>"
  );
}

// PiDeck 风格思考卡片：Brain 图标 + 折叠时单行预览（流式中扫光）+ 展开/收起
// PiDeck 风格思考卡片：Brain 图标 + 折叠单行预览（流式中扫光）+ 展开懒加载全文
function renderReasoningCard(text, isStreaming, idx) {
  var preview =
    typeof marked === "undefined"
      ? escHtml(text)
          .replace(/<[^>]+>/g, " ")
          .slice(0, 60)
      : text.replace(/[\s\n]+/g, " ").slice(0, 60);
  return (
    '<div class="reasoning-card' +
    (isStreaming ? " rc-streaming" : "") +
    '" data-idx="' +
    (idx | 0) +
    '">' +
    '<div class="reasoning-head" onclick="toggleReasoning(this)">' +
    '<svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="rc-ico"><path d="M9 3a2 2 0 0 0-2 2v2a2 2 0 0 1-2 2H3a2 2 0 0 0-2 2v6a2 2 0 0 0 2 2h2a2 2 0 0 1 2 2v2a2 2 0 0 0 2 2h1a2 2 0 0 0 2-2v-2a2 2 0 0 1 2-2h2a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-2a2 2 0 0 1-2-2V3a2 2 0 0 0-2-2H9zM12 8v4m0 4h.01"/></svg>' +
    '<span class="rc-title">' +
    (isStreaming ? __("思考中...", "Thinking...") : __("思考", "Thinking")) +
    "</span>" +
    '<span class="rc-chev">▾</span></div>' +
    '<div class="reasoning-body" style="display:' +
    (isStreaming ? "block" : "none") +
    '">' +
    (isStreaming
      ? '<div class="reasoning-preview">' +
        escHtml(preview) +
        '</div><div class="reasoning-sweep"></div>'
      : '<div class="reasoning-content"></div>') +
    "</div></div>"
  );
}

// 拖拽文件到聊天区、粘贴截图/文件直接发送（对齐 WebUI initChatDragDrop）。
function initChatDragDrop() {
  var panel = document.getElementById("chat-panel-chat");
  if (panel && !panel.__dnd) {
    panel.__dnd = true;
    panel.addEventListener("dragover", (e) => {
      e.preventDefault();
      panel.style.outline = "2px dashed var(--accent, #4a90d9)";
    });
    panel.addEventListener("dragleave", () => {
      panel.style.outline = "";
    });
    panel.addEventListener("drop", (e) => {
      e.preventDefault();
      panel.style.outline = "";
      if (!canInputChatAgent()) return;
      if (e.dataTransfer.files && e.dataTransfer.files.length) {
        sendChatFile(e.dataTransfer.files[0]);
      }
    });
  }
  if (window.__chatPasteBound) return;
  window.__chatPasteBound = true;
  document.addEventListener("paste", (e) => {
    var pnl = document.getElementById("chat-panel-chat");
    var inp = document.getElementById("chat-input");
    if (!pnl || !inp || !pnl.classList.contains("active")) return;
    if (!canInputChatAgent()) return;
    var files = e.clipboardData && e.clipboardData.files;
    if (files && files.length) sendChatFile(files[0]);
  });
}

// 上传文件并注入 agent：multipart POST /api/v1/chat/file。
async function sendChatFile(fileObj, extraText) {
  if (!fileObj || state.chatLoading) return;
  if (!canInputChatAgent()) return;
  if (state.currentConn && state.currentConn.type === "cli") {
    toast(
      __(
        "设备网关连接不支持聊天文件上传",
        "Device gateway does not support file upload",
      ),
      true,
    );
    return;
  }
  var inp = document.getElementById("chat-input");
  var message = (extraText || (inp && inp.value) || "").trim();
  if (inp) {
    inp.value = "";
    autoGrowChatInput(inp);
  }
  var fd = new FormData();
  fd.append("file", fileObj);
  if (message) fd.append("message", message);
  fd.append("client_msg_id", clientMsgId());
  state.chatStick = true;
  state.chatFinalIdx = -1;
  state.messages.push({
    role: "user",
    content: message,
    attachment: {
      type: /^image\//.test(fileObj.type)
        ? "image"
        : /^audio\//.test(fileObj.type)
          ? "audio"
          : "file",
      url: URL.createObjectURL(fileObj),
      name: fileObj.name,
      size: fileObj.size,
    },
  });
  rerenderChat(true);
  state.chatLoading = true;
  state._chatLoadingSince = Date.now();
  state.chatStage = __("等待AI回复...", "Waiting for AI...");
  var btn = document.getElementById("chat-send-btn");
  var stopBtn = document.getElementById("chat-stop-btn");
  if (btn) {
    btn.disabled = true;
    btn.textContent = "";
  }
  if (stopBtn) stopBtn.style.display = "";
  updateChatInputState();
  rerenderChat(true);
  try {
    // 无附言时服务端同步等回复（最长 300s）；有附言则受理即返回，
    // 回复经 SSE 流式到达。
    var r = await api("/chat/file", {
      method: "POST",
      body: fd,
      timeout: 330000,
    });
    if (r && r.response && state.chatLoading) {
      var last = state.messages[state.messages.length - 1];
      if (last && last.role === "assistant" && last._streaming) {
        last.content = r.response || __("(无响应)", "(no response)");
        last._grow = true;
        if (!last.reasoning_content)
          last.reasoning_content = r.reasoning_content || "";
        last._final = true;
        delete last._streaming;
      } else {
        state.messages.push({
          role: "assistant",
          content: r.response || __("(无响应)", "(no response)"),
          reasoning_content: r.reasoning_content,
          _final: true,
          _grow: true,
        });
      }
      state.chatFinalIdx = state.messages.length - 1;
      rerenderChat(true);
      endChatTurn();
    } else if (state.chatLoading) {
      armTurnWatchdog();
    }
  } catch (e) {
    toast(
      __("文件发送失败：" + e.message, "File send failed: " + e.message),
      true,
    );
    endChatTurn();
  }
}

// ===== 聊天视图内部 agent 侧栏 / 输入归属（对齐 WebUI cb735413/84f5222e）=====
function chatRootAgent() {
  return (state.runtime && state.runtime.agent_id) || "main";
}
// sseChatActiveFor：只让属于当前查看 agent 的聊天事件进入聊天视图。
// 未带 agent_id 的帧视为根/全局帧，仅查看主 agent 时生效。
function sseChatActiveFor(ev, p) {
  var aid = "";
  if (p && typeof p.agent_id === "string") aid = p.agent_id;
  if (!aid && ev && typeof ev.agent_id === "string") aid = ev.agent_id;
  var active = activeChatAgent();
  if (!aid) return active === chatRootAgent();
  return aid === active;
}
function activeChatAgent() {
  return state.chatAgent || chatRootAgent();
}
function isMainChatAgent() {
  return activeChatAgent() === chatRootAgent();
}
// chatInputAgent 返回当前可输入消息的 agent：
// webui 输入通道已分配给某实例时由它接收，未分配（00000000）由根 agent 兜底。
function chatInputAgent() {
  var rt = state.runtime || {};
  var ics =
    rt.input_channels || (state.status && state.status.input_channels) || [];
  for (var i = 0; i < ics.length; i++) {
    if (ics[i].name === "webui") {
      var owner = ics[i].owner || "";
      if (owner && owner !== "00000000") return owner;
      break;
    }
  }
  return chatRootAgent();
}
function canInputChatAgent() {
  return activeChatAgent() === chatInputAgent();
}

function chatAgentList() {
  var root = chatRootAgent();
  var rt = state.runtime || {};
  var raw = (rt.agents && rt.agents.agents) || [];
  var map = {};
  raw.forEach((a) => {
    if (a && a.id && !map[a.id]) map[a.id] = a;
  });
  if (!map[root])
    map[root] = { id: root, type: "main", state: "running", child: false };
  var cur = activeChatAgent();
  if (cur && !map[cur])
    map[cur] = {
      id: cur,
      type: "",
      state: "running",
      child: true,
      stale: true,
    };
  var list = Object.keys(map).map((k) => map[k]);
  list.sort((a, b) => {
    if (a.id === root) return -1;
    if (b.id === root) return 1;
    return String(a.id).localeCompare(String(b.id));
  });
  return list;
}

function chatAgentTypeLabel(a, root) {
  if (!a) return __("agent", "agent");
  if (a.id === root) return __("主 agent", "main agent");
  switch (a.type) {
    case "resident":
      return __("驻留子", "resident");
    case "worker":
      return __("工作式子", "worker");
    case "rt":
    case "rtchild":
      return __("实时子", "rt");
    case "safemode":
      return __("安全模式", "safemode");
    default:
      return a.type || __("子 agent", "child agent");
  }
}

function renderChatAgentSidebar() {
  var el = document.getElementById("chat-agent-sidebar");
  if (!el) return;
  var agents = chatAgentList();
  var cur = activeChatAgent();
  var root = chatRootAgent();
  var sig =
    cur +
    "|" +
    chatInputAgent() +
    "|" +
    agents
      .map(
        (a) =>
          a.id +
          ":" +
          (a.type || "") +
          ":" +
          (a.state || "") +
          ":" +
          (a.channels || []).join(","),
      )
      .join("|");
  if (el.__sig === sig) return;
  el.__sig = sig;
  var html =
    '<div class="chat-agent-side-head">' + __("智能体", "Agents") + "</div>";
  agents.forEach((a) => {
    var active = a.id === cur;
    var isRoot = a.id === root;
    var running =
      isRoot ||
      a.state === "running" ||
      a.state === "active" ||
      a.state === "ready";
    var chCount = (a.channels || []).length;
    html +=
      '<button type="button" class="chat-agent-item' +
      (active ? " active" : "") +
      '" data-agent-id="' +
      escHtml(a.id) +
      '"><span class="chat-agent-dot ' +
      (running ? "run" : "stop") +
      '"></span><span class="chat-agent-meta"><span class="chat-agent-name">' +
      escHtml(isRoot ? __("主 agent", "main agent") : a.id) +
      '</span><span class="chat-agent-sub">' +
      escHtml(chatAgentTypeLabel(a, root)) +
      (chCount ? " · " + chCount + " ch" : "") +
      (a.id === chatInputAgent() ? " · " + __("可输入", "input") : "") +
      "</span></span></button>";
  });
  el.innerHTML = html;
  el.querySelectorAll(".chat-agent-item").forEach((btn) => {
    btn.onclick = function () {
      selectChatAgent(this.getAttribute("data-agent-id"));
    };
  });
}

function selectChatAgent(id) {
  if (!id || id === activeChatAgent()) return;
  state.chatAgent = id;
  state._chatHistoryEpoch = (state._chatHistoryEpoch || 0) + 1;
  state.messages = [];
  state.chatLoading = false;
  state._chatLoadingSince = 0;
  if (state._turnWatchdog) {
    clearTimeout(state._turnWatchdog);
    state._turnWatchdog = null;
  }
  state.chatOffset = 0;
  state.chatTotal = 0;
  state.chatHasMore = false;
  state.chatLastSeq = 0;
  state.chatFinalIdx = -1;
  state.pendingTools = [];
  state.chatStage = "";
  state.chatStick = true;
  renderChatAgentSidebar();
  updateChatInputState();
  rerenderChat(true);
  loadChatHistory()
    .then(() => {
      renderChatAgentSidebar();
      updateChatInputState();
      rerenderChat(true);
    })
    .catch(() => {});
}

// chatInputPlaceholder 按可用宽度给输入框占位文案：窄屏去掉键盘操作提示，避免裁切。
function chatInputPlaceholder(canInput) {
  var narrow = window.innerWidth <= 600;
  if (!canInput) {
    if (narrow) return __("只读：当前 agent 不可输入", "Read-only agent");
    return __(
      "当前查看的 agent 只读；仅持有 webui 输入通道的 agent 可输入消息",
      "Read-only agent view; only the agent holding the webui input channel accepts input",
    );
  }
  if (narrow) return __("输入消息...", "Type a message...");
  return __(
    "输入消息...（Enter 发送，Shift+Enter 换行）",
    "Type a message... (Enter to send, Shift+Enter for newline)",
  );
}

function updateChatInputState() {
  var inp = document.getElementById("chat-input");
  if (!inp) return;
  var row = inp.closest ? inp.closest(".chat-input-row") : inp.parentElement;
  var send = document.getElementById("chat-send-btn");
  var file = document.getElementById("chat-file-btn");
  var stop = document.getElementById("chat-stop-btn");
  if (canInputChatAgent()) {
    inp.disabled = false;
    inp.placeholder = chatInputPlaceholder(true);
    if (send) send.disabled = !!state.chatLoading;
    if (file) file.disabled = false;
    if (stop) stop.disabled = false;
    if (row) row.classList.remove("chat-readonly");
  } else {
    inp.disabled = true;
    inp.placeholder = chatInputPlaceholder(false);
    if (send) send.disabled = true;
    if (file) file.disabled = true;
    if (stop) stop.disabled = true;
    if (row) row.classList.add("chat-readonly");
  }
}

// updateChatOwner 显示 webui 输入通道当前归属（只读展示，不做定向注入）。
function updateChatOwner() {
  var el = document.getElementById("chat-owner-badge");
  if (!el) return;
  var s = state.status || {};
  var ics =
    (state.runtime && state.runtime.input_channels) || s.input_channels || [];
  var owner = "";
  for (var i = 0; i < ics.length; i++) {
    if (ics[i].name === "webui") {
      owner = ics[i].owner || "";
      break;
    }
  }
  var root = chatRootAgent();
  var unassigned = !owner || owner === "00000000" || owner === root;
  var label = unassigned
    ? owner === "00000000" || !owner
      ? __("主 agent（未分配兜底）", "main agent (unassigned fallback)")
      : __("主 agent", "main agent")
    : owner;
  el.textContent = __("归属: ", "Owner: ") + label;
  el.style.display = "";
}

window.addEventListener("resize", () => {
  var inp = document.getElementById("chat-input");
  if (!inp) return;
  updateChatInputState();
  autoGrowChatInput(inp);
});

function renderChat() {
  if (!_chatLayoutBuilt) {
    buildChatLayout();
    renderChatStarmap();
    renderTerminals();
    renderCmdHistory();
  }
  var msgsEl = document.getElementById("chat-msgs");
  if (!msgsEl) return;
  if (!msgsEl._stickBound) {
    msgsEl._stickBound = true;
    msgsEl.addEventListener(
      "scroll",
      () => {
        state.chatStick =
          msgsEl.scrollHeight - msgsEl.scrollTop - msgsEl.clientHeight < 80;
        // 触顶（近顶部 60px）且服务端还有更早历史 → 向上懒加载下一页
        if (msgsEl.scrollTop < 60 && state.chatHasMore) {
          loadOlderChat();
        }
      },
      { passive: true },
    );
  }
  // 附件图片加载失败时用捕获阶段兜底替换为提示节点（error 不冒泡）。
  if (!msgsEl._attErrBound) {
    msgsEl._attErrBound = true;
    msgsEl.addEventListener(
      "error",
      (e) => {
        var t = e.target;
        if (
          !t ||
          t.tagName !== "IMG" ||
          !t.classList ||
          !t.classList.contains("chat-attachment-img")
        ) {
          return;
        }
        var box = t.parentElement;
        if (!box) return;
        var span = document.createElement("span");
        span.className = "att-err";
        span.textContent = __("图片加载失败", "Image failed to load");
        box.replaceChildren(span);
      },
      true,
    );
  }
  var msgs = state.messages;
  var sig =
    msgs
      .map((m) => {
        var c = m.content || "";
        return (
          (m.role || "") +
          ":" +
          c.length +
          ":" +
          c.slice(-40) +
          ":" +
          ":" +
          (m.attachment
            ? m.attachment.type +
              ":" +
              (m.attachment.url || "") +
              ":" +
              (m.attachment.size || 0)
            : "") +
          ":" +
          (m.tool_calls || [])
            .map((t) => (t.tool || t.name || "") + "/" + (t.status || ""))
            .join(",")
        );
      })
      .join("|") +
    "|L" +
    (state.chatLoading ? "1" : "0") +
    "|P" +
    (state.pendingTools || []).join(",");
  if (msgsEl._chatSig === sig && msgsEl.childElementCount > 0) {
    return;
  }
  msgsEl._chatSig = sig;
  var prevPending = msgsEl._lastPending || [];
  var newPending = (state.pendingTools || []).slice();
  var lastM = msgs.length ? msgs[msgs.length - 1] : null;
  // 同上：不依赖 chatLoading。
  if (
    (state.chatLoading || (lastM && lastM._streaming && !lastM._final)) &&
    lastM &&
    lastM.role === "assistant"
  ) {
    (lastM.tool_calls || []).forEach((tc) => {
      if (!tc.result && tc.status !== "denied") {
        var nm = tc.tool || tc.name || "";
        if (newPending.indexOf(nm) === -1) newPending.push(nm);
      }
    });
  }
  var newlyDone = prevPending.filter((n) => newPending.indexOf(n) === -1);
  msgsEl._lastPending = newPending;
  // ★ 同 rerenderChatIfActive 的判据：看消息自身的 _streaming，
  // 不依赖 state.chatLoading。
  // chatLoading 只在「用户从 GUI 自己发消息」（sendChat）时为 true。agent
  // 响应 memo/QQ/email 等其他渠道时，GUI 是通过 SSE 旁观流式帧，
  // chatLoading 恒 false ⇒ streamingLast 恒假 ⇒ 每个增量帧都走**全量**
  // innerHTML 重建。
  // 所有 SSE 流式帧创建的 assistant 消息都带 _streaming:true，
  // 收尾时才置 _final —— 所以正确判据是「最后一条是尚未收尾的流式 assistant」。
  var streamingLast = !!(
    lastM &&
    lastM.role === "assistant" &&
    !lastM._final &&
    lastM._streaming
  );
  function pillHtml() {
    var s = "";
    newPending.forEach((nm) => {
      var anim = prevPending.indexOf(nm) === -1 ? " pill-in" : "";
      s +=
        '<span class="thinking-tool' +
        anim +
        '" data-tool="' +
        escHtml(nm) +
        '">' +
        '<svg viewBox="0 0 24 24" width="11" height="11" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M14.7 6.3a4 4 0 0 0-5.4 5.4L3 18l3 3 6.3-6.3a4 4 0 0 0 5.4-5.4l-2.9 2.9-2.5-.6-.6-2.5z"/></svg>' +
        escHtml(nm) +
        "</span>";
    });
    return s;
  }
  var html = "";
  if (msgs.length === 0) {
    html =
      '<div class="empty-state" style="flex:1;display:flex;align-items:center;justify-content:center"><p>' +
      __(
        "开始与您的 HologramAgent 聊天吧",
        "Start chatting with your HologramAgent",
      ) +
      "</p></div>";
  } else {
    msgs.forEach((m, i) => {
      var role = m.role || "user";
      var c = m.content || "";
      // ★ 稳定标识：role + 序号 + 内容长度 + 首尾片段。
      //   序号参与是为了区分「连续两条同 role 同长度」的消息；
      //   内容片段参与是为了让「同一条消息内容变了」能被识别出来。
      //   增量渲染靠它定位可复用的 DOM 节点（**不能靠下标** ——
      //   loadOlderChat 会 unshift 前插消息，下标整体位移）。
      var mkey =
        role +
        ":" +
        i +
        ":" +
        c.length +
        ":" +
        c.slice(0, 24) +
        ":" +
        c.slice(-24);
      // 附件消息：agent 经输出通道发送或用户上传。与普通消息同一套
      // 头像 + msg-content + 气泡布局，区别仅是 att-bubble 贴合内容宽度。
      if (m.attachment) {
        var att = m.attachment;
        var isUserAtt = role === "user";
        var srcLabel = isUserAtt
          ? __("你发送的", "You sent")
          : __("小宅发送的", "Sent by agent");
        var attUrl = resolveAttUrl(att.url || "");
        var attHtml = "";
        if (att.type === "image") {
          attHtml =
            '<img class="chat-attachment-img" src="' +
            escHtml(attUrl) +
            '" alt="image" loading="lazy" onclick="openImgViewer(this.src)"/>';
        } else if (att.type === "audio") {
          attHtml =
            '<audio class="chat-attachment-audio" controls preload="metadata" src="' +
            escHtml(attUrl) +
            '" style="max-width:320px;display:block"></audio>' +
            '<a href="' +
            escHtml(attUrl) +
            '" download style="font-size:12px;color:var(--text-muted,#888);text-decoration:none">' +
            escHtml(att.name || "audio") +
            (att.size ? " (" + formatBytes(att.size) + ")" : "") +
            "</a>";
        } else {
          var sizeStr = att.size ? formatBytes(att.size) : "";
          attHtml =
            '<a class="chat-attachment-file" href="' +
            escHtml(attUrl) +
            '" download style="display:inline-flex;align-items:center;gap:8px;padding:8px 14px;border-radius:10px;background:' +
            (isUserAtt
              ? "var(--accent-weak, rgba(74,144,217,0.12))"
              : "var(--bg-sec,#f0f2f5)") +
            ';text-decoration:none;color:inherit">' +
            '<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2"><path d="M21 15v4a2 2 0 01-2 2H5a2 2 0 01-2-2v-4M7 10l5 5 5-5M12 15V3"/></svg>' +
            "<span>" +
            escHtml(att.name || "附件") +
            (sizeStr ? " <small>(" + sizeStr + ")</small>" : "") +
            "</span></a>";
        }
        var attUserAvatar =
          '<svg viewBox="0 0 24 24" style="width:16px;height:16px" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="8" r="4"/><path d="M4 20c0-4 4-6 8-6s8 2 8 6"/></svg>';
        var attAiAvatar =
          '<img src="mascot.webp" style="width:28px;height:28px;border-radius:50%;object-fit:cover" alt="' +
          __("小宅", "Agent") +
          '">';
        html +=
          '<div class="msg msg-' +
          (isUserAtt ? "user" : "assistant") +
          '" data-msgkey="' +
          escHtml(mkey) +
          '"><div class="msg-avatar">' +
          (isUserAtt ? attUserAvatar : attAiAvatar) +
          '</div><div class="msg-content"><div class="msg-bubble att-bubble">' +
          '<div class="att-src">' +
          srcLabel +
          "</div>" +
          attHtml +
          (c ? '<div class="text">' + renderMd(c) + "</div>" : "") +
          "</div></div></div>";
        return;
      }
      if (role === "assistant") {
        if (typeof marked === "undefined") {
          c = "<pre>" + escHtml(c) + "</pre>";
        } else {
          c = renderMd(c);
        }
      } else if (role === "system") {
        c = escHtml(c);
      } else {
        c = escHtml(c);
      }
      var isChan = !!(m.source && m.source !== "webui");
      var rc = "";
      if (m.reasoning_content) {
        rc = renderReasoningCard(m.reasoning_content, isStreamingLast, i);
      }
      // ===== 工具卡与时序块 =====
      //
      // ★ 为何要按时序（对齐 WebUI ada07f05）：
      //   旧渲染是固定顺序「推理卡 → 全部工具卡 → 正文」，于是工具调用
      //   永远堆在正文之上、彼此聚成一坨。而 agent 的真实执行顺序是
      //   思考 → 调工具 → 看结果 → 再思考 → … → 生成回复。
      //   服务端为此维护了 ChatMsg.Blocks（kind=text/tool 的有序块序列），
      //   有了它就能还原先后。
      //
      // ★ 为什么 TSX 不能靠本地积累：blocks 由服务端在 on_toolcall 与
      //   output 阶段追加并随消息落盘，客户端只负责按序渲染。没有 blocks
      //   （旧记录 / 流式中的本地消息）时回退到「工具卡聚在一起」。
      var tcMap = {};
      (m.tool_calls || []).forEach((tc) => {
        if (tc.call_id) tcMap[tc.call_id] = tc;
        else if (tc.callID) tcMap[tc.callID] = tc;
      });
      var tcs = "";
      var hasBlocks = !!(m.blocks && m.blocks.length);
      if (hasBlocks) {
        // 没有 call_id 的旧记录（或服务端未填）时，按**出现顺序**取工具卡。
        //
        // 对齐 WebUI：
        //     var tc = blk.call_id ? tcMap[blk.call_id] : null;
        //     if (!tc) tc = tcOrder[_toolSeq] || null;
        //     _toolSeq++;
        //
        // 为什么需要这个兜底：tool 块与 tool_calls 数组本应一一对应，
        // 但旧历史记录里 call_id 可能为空。那时若直接 skip，
        // 工具卡会**整批消失**（消息里只剩正文）—— 用户以为
        // agent 没调工具。按顺序取虽然不太精确，但至少不丢。
        var tcSeq = 0;
        m.blocks.forEach((blk) => {
          if (!blk) return;
          if (blk.kind === "tool") {
            // 单卡渲染：时序块里每个工具是独立的一段，不再折成组卡
            // （折成组就丢失了它与正文之间的先后关系）。
            var tc = blk.call_id ? tcMap[blk.call_id] : null;
            if (!tc) tc = (m.tool_calls || [])[tcSeq] || null;
            tcSeq++;
            if (tc) {
              tcs += renderToolCard(
                tc,
                newlyDone.indexOf(tc.tool || tc.name || "") !== -1,
              );
            }
          } else if (blk.kind === "text" && blk.text) {
            tcs +=
              '<div class="msg-bubble blk-text"><div class="text">' +
              renderMd(blk.text) +
              "</div></div>";
          }
        });
      } else if (m.tool_calls && m.tool_calls.length > 0) {
        tcs = renderToolGroupOrSingle(m.tool_calls, newlyDone);
      }
      // 有时序块时，正文已经作为 text 块渲染在 tcs 里了 —— 清空 c 避免重复。
      var body = rc + tcs;
      if (hasBlocks) c = "";
      var growCls = m._grow ? " grow-in" : "";
      if (m._grow) m._grow = false;
      var isStreamingLast = i === msgs.length - 1 && streamingLast;
      if (isStreamingLast) {
        var liveRow =
          '<span class="live-spinner"><i></i><i></i><i></i></span>' +
          (newPending.length
            ? '<span class="thinking-tools">' + pillHtml() + "</span>"
            : "");
        // ★ msg-running：整条气泡的呼吸光晕。参考 PiDeck 的
        // .turn-row--running:before —— 一层极淡的 accent 底色缓慢明暗
        // 交替。单看气泡里那几个点，视线要缩到一小块；光晕铺在整条消息
        // 上，余光就能感知「agent 正在回」。只加在最后一条且未收尾的
        // 流式消息上，已完成的历史消息不带。
        var runCls = " msg-running";
        if (c) {
          body +=
            '<div class="msg-bubble' +
            growCls +
            '">' +
            liveRow +
            '<div class="text">' +
            c +
            "</div></div>";
          c = "";
        } else {
          body += '<div class="msg-bubble">' + liveRow + "</div>";
        }
      } else if (c) {
        body +=
          '<div class="msg-bubble' +
          growCls +
          '"><div class="text">' +
          c +
          "</div></div>";
      }
      if (role === "system") {
        html +=
          '<div class="msg msg-system" data-msgkey="' +
          escHtml(mkey) +
          '"><div class="msg-bubble">' +
          (c || "") +
          "</div></div>";
      } else if (isChan) {
        html +=
          '<div class="msg msg-channel" data-msgkey="' +
          escHtml(mkey) +
          '">' +
          '<div class="msg-avatar chan-avatar" style="background:' +
          chanColor(m.source) +
          '">' +
          chanLetter(m.source) +
          "</div>" +
          '<div class="msg-content"><div class="msg-chan-name">' +
          escHtml(m.source) +
          "</div>" +
          body +
          "</div>" +
          "</div>";
      } else {
        var userAvatar =
          '<svg viewBox="0 0 24 24" style="width:16px;height:16px" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="8" r="4"/><path d="M4 20c0-4 4-6 8-6s8 2 8 6"/></svg>';
        var aiAvatar =
          '<img src="mascot.webp" style="width:28px;height:28px;border-radius:50%;object-fit:cover" alt="' +
          __("小宅", "Agent") +
          '">';
        html +=
          '<div class="msg msg-' +
          role +
          '" data-msgkey="' +
          escHtml(mkey) +
          '">' +
          '<div class="msg-avatar">' +
          (role === "user" ? userAvatar : aiAvatar) +
          "</div>" +
          '<div class="msg-content">' +
          body +
          "</div>" +
          "</div>";
      }
    });
  }
  if (state.chatLoading && !streamingLast) {
    var aiAvatar2 =
      '<img src="mascot.webp" style="width:28px;height:28px;border-radius:50%;object-fit:cover" alt="' +
      __("小宅", "Agent") +
      '">';
    html +=
      '<div class="msg msg-assistant" data-msgkey="__loading__"><div class="msg-avatar">' +
      aiAvatar2 +
      '</div><div class="msg-content"><div class="msg-bubble">' +
      '<span class="live-spinner"><i></i><i></i><i></i></span>' +
      (newPending.length
        ? '<span class="thinking-tools">' + pillHtml() + "</span>"
        : "") +
      "</div></div></div>";
  }
  // ★ 增量渲染：能复用就复用，别整棵重建（见 applyIncrementalChatRender）。
  applyIncrementalChatRender(msgsEl, html);
  if (state.chatStick !== false) {
    // ★ 必须用 scrollTop 立即到位，**不能**用 scrollTo({behavior:"smooth"})。
    // 原因：上面刚做完 DOM 变更，smooth 动画的起点算的是**旧**布局；
    // 动画启动前布局又变了，于是滚到错误位置。重建后本就不该有动画
    // ——用户要的是「立刻看到最新消息」。
    msgsEl.scrollTop = msgsEl.scrollHeight;
  }
  updateChatBadge();
  updateChatOwner();
  renderChatAgentSidebar();
  updateChatInputState();
  if (window.homeagent && window.homeagent.log) {
    window.homeagent.log(
      "render: msgs=" +
        msgs.length +
        " sig=" +
        sig.slice(0, 60) +
        " last=" +
        (lastM
          ? lastM.role +
            "/C=" +
            String(lastM.content || "").length +
            "/T=" +
            (lastM.tool_calls || []).length
          : "none") +
        " roles=" +
        msgs
          .map(
            (m) =>
              m.role +
              (m.content ? "#" + String(m.content).length : "") +
              (m.source ? "@" + m.source : "") +
              (m.tool_calls && m.tool_calls.length
                ? "T" + m.tool_calls.length
                : ""),
          )
          .join(","),
    );
  }
}

function guardedRenderChat() {
  try {
    renderChat();
  } catch (e) {
    if (window.homeagent && window.homeagent.log)
      window.homeagent.log(
        "renderChat ERROR: " +
          e.message +
          " stack=" +
          (e.stack || "").split("\n").slice(0, 2).join(";"),
      );
    console.error("renderChat error", e);
  }
}

function updateChatBadge() {
  var badge = document.getElementById("chat-stage");
  if (!badge) return;
  badge.textContent = state.chatStage || "";
  badge.style.display = "none";
}

// applyIncrementalChatRender 按 data-msgkey 复用可用的 DOM 节点。
// 策略（从便宜到贵）：
//   1) 尾部追加 —— 新 key 序列是旧序列的前缀 + 新增（最常见：发消息/工具轮）
//   2) 头部前插 —— loadOlderChat 往上翻：新序列 = 新前缀 + 旧序列
//   3) 局部替换 —— 个别 key 变了（某条消息内容更新）
//   4) 兜底整棵重建 —— 序列既非前缀也非后缀（删除/去重/重排）
function applyIncrementalChatRender(msgsEl, html) {
  var want = [];
  var re = /data-msgkey="([^"]*)"/g;
  var m;
  while ((m = re.exec(html)) !== null) want.push(m[1]);

  var kids = Array.prototype.slice.call(msgsEl.children);
  var have = kids.map((n) => n.getAttribute("data-msgkey") || "");

  // 没带 key（老结构 / 空列表）⇒ 只能整棵重建
  if (want.length === 0 || have.length === 0) {
    msgsEl.innerHTML = html;
    return;
  }

  // 情况 2：头部前插。新序列 = 新前缀 + 旧序列
  if (want.length > have.length) {
    var off = want.length - have.length;
    var isPrepend = true;
    for (var p = 0; p < have.length; p++) {
      if (want[p + off] !== have[p]) {
        isPrepend = false;
        break;
      }
    }
    if (isPrepend) {
      var prevH = msgsEl.scrollHeight;
      var prevTop = msgsEl.scrollTop;
      for (var q = off - 1; q >= 0; q--) {
        var tn = parseChatNode(html, want[q]);
        if (tn) msgsEl.insertBefore(tn, msgsEl.firstChild);
      }
      // 保持滚动锚点：内容变高后把视口往下挪相同高度
      msgsEl.scrollTop = prevTop + (msgsEl.scrollHeight - prevH);
      return;
    }
  }

  // 情况 1：尾部追加。新序列是旧序列的前缀
  var isAppend = have.length <= want.length;
  for (var a = 0; a < have.length && isAppend; a++) {
    if (want[a] !== have[a]) isAppend = false;
  }
  if (isAppend) {
    var frag = document.createDocumentFragment();
    for (var b = have.length; b < want.length; b++) {
      var node = parseChatNode(html, want[b]);
      if (node) frag.appendChild(node);
    }
    msgsEl.appendChild(frag);
    return;
  }

  // 情况 3：局部替换
  for (var c = 0; c < want.length && c < kids.length; c++) {
    if (have[c] === want[c]) continue;
    var fresh = parseChatNode(html, want[c]);
    if (fresh && kids[c] && kids[c].parentNode === msgsEl) {
      msgsEl.replaceChild(fresh, kids[c]);
    }
  }
  // 尾部有删除 ⇒ 截断
  while (msgsEl.childElementCount > want.length) {
    msgsEl.removeChild(msgsEl.lastElementChild);
  }
  if (msgsEl.childElementCount === want.length) return;
  // 兜底
  msgsEl.innerHTML = html;
}

// parseChatNode 从整段 html 里切出 key 对应的那一个顶层消息节点。
// 用一个容器承载并逐个子节点比对 data-msgkey —— 不引 DOMParser 重新解析整棵
// html（那会抵消掉增量渲染省下的开销）。
function parseChatNode(html, key) {
  var holder = document.createElement("div");
  holder.innerHTML = html;
  for (var i = 0; i < holder.children.length; i++) {
    if ((holder.children[i].getAttribute("data-msgkey") || "") === key) {
      return holder.children[i];
    }
  }
  return null;
}

function rerenderChat() {
  guardedRenderChat();
  renderChatStarmap();
  renderTerminals();
  renderCmdHistory();
}

// toggleToolGroup 展开/收起工具调用组卡。
// 只切 body 的 display，不重建 DOM —— 展开时里面的单卡已是渲染好的
// HTML，重建会丢掉它们各自的折叠状态与"刚完成"的入场动画。
function toggleToolGroup(el) {
  var card = el.parentNode;
  if (!card) return;
  var body = card.querySelector(".tool-group-body");
  if (!body) return;
  var open = body.style.display !== "none";
  body.style.display = open ? "none" : "block";
  el.classList.toggle("open", !open);
}

function toggleToolCall(el) {
  var d = el.querySelector(".tc-detail");
  if (!d) return;
  var open = d.style.display !== "none";
  d.style.display = open ? "none" : "block";
  if (open) {
    el.classList.remove("open");
  } else {
    el.classList.add("open");
  }
}

function toggleReasoning(el) {
  var card = el.closest(".reasoning-card");
  if (!card) return;
  var body = card.querySelector(".reasoning-body");
  if (!body) return;
  var open = body.style.display !== "none";
  if (open) {
    body.style.display = "none";
    card.classList.remove("open");
    return;
  }
  // 展开时懒加载全文（流式中只有 preview，未 parse 全文）
  var content = card.querySelector(".reasoning-content");
  if (content && !content.childElementCount) {
    var idx = parseInt(card.getAttribute("data-idx"), 10) || 0;
    var text =
      (state.messages[idx] && state.messages[idx].reasoning_content) || "";
    content.innerHTML = renderMd(text);
  }
  body.style.display = "block";
  card.classList.add("open");
}

function renderChatStarmap() {
  var cont = document.getElementById("sm-container-chat");
  if (!cont) return;
  if (
    window._THREE_FAILED ||
    (!window.THREE && window._THREE_FAILED !== undefined)
  ) {
    cont.innerHTML =
      '<p class="muted";padding:20px;text-align:center;font-size:13px">' +
      __(
        "3D 星图不可用（本地 three.js 缺失）",
        "Star map unavailable (local three.js missing)",
      ) +
      "</p>";
    state.starmapInit = true;
    state.starmapLoading = false;
    return;
  }
  if (!window.THREE) {
    cont.innerHTML =
      '<div class="ha-dots-panel"><span class="ha-dots ha-dots-lg"><i></i><i></i><i></i></span></div>';
    state.starmapInit = false;
    state.starmapLoading = false;
    return;
  }
  if (cont.querySelector("canvas")) {
    // 已有 canvas：只调尺寸。但若上轮 pulse 置了脏标志，
    // 必须在这里消费（否则新实体永远进不来）。
    if (starmapDirty) starmapRefreshFull();
    var rect = cont.getBoundingClientRect();
    if (starmapRen && rect.width > 0)
      starmapRen.setSize(rect.width, Math.max(rect.height, 250));
    return;
  }
  if (state.starmapInit) {
    if (starmapRen) {
      var rect = cont.getBoundingClientRect();
      if (rect.width > 0)
        starmapRen.setSize(rect.width, Math.max(rect.height, 250));
      cont.appendChild(starmapRen.domElement);
      starmapRen.domElement.style.display = "block";
    } else {
      // starmapRen was destroyed (e.g. re-render cycle), restart
      state.starmapInit = false;
      state.starmapLoading = false;
    }
    return;
  }
  if (state.starmapLoading) return;
  // 为何必须在这里拦：GUI 的**默认视图就是 chat**（state.currentView = "chat"），而 renderAll 在 chat 视图会调 renderChatStarmap()。
  // 判据用 offsetParent：面板 display:none 或未挂载时为 null。
  // 等用户真点到「星图」子面板，switchChatPanel 会再调本函数。
  var visCheck = document.getElementById("sm-container-chat");
  if (!visCheck || !visCheck.offsetParent) {
    state.starmapLoading = false;
    state.starmapInit = false;
    return;
  }
  state.starmapLoading = true;
  loadChatStarmapData();
}

// starmapDirty 置位后需要重拉全量图，但 renderChatStarmap() 在已有 canvas
// 时会早退（只做 setSize），标志会一直没人消费。
// 所以这里直接驱动重建：拉新数据 → 就地重画（initChatStarmap 在 starmapRen
// 已存在时只重建 graph，不重建 renderer/camera/控制器）。
// 轻忘“清标志”而不是“清 canvas”：initChatStarmap 开头对已存在的
// starmapRen 是早退的，所以光清 canvas 不会触发重拉。
async function starmapRefreshFull() {
  if (state.starmapLoading) return;
  state.starmapLoading = true;
  starmapDirty = false;
  await loadChatStarmapData();
  if (starmapRen) {
    buildChatStarmapGraph();
    try {
      starmapRen.render(starmapScene, starmapCam);
    } catch (e) {}
  }
}

// smAdaptGraph 把 /memory/graph 的**块视图**归一化成星图的节点/边。
//
// ★ 为什么要它（对齐 WebUI 2026-10-08 的同一处修复）：
//
// 服务端 /memory/graph 现在返回的是
//   { entities, relations, memory_blocks, memory_block_edges }
// 而不再是旧格式的 { nodes, edges }。旧字段 nodes 读的是 entities 表，
// 自 2026-10-04 停双写后不再增长；真实记忆全在 memory_blocks 里。
//
// 旧代码判空看 resp.data.nodes ⇒ 永远为空 ⇒ 星图显示「暂无记忆数据」。
function smAdaptGraph(d) {
  var blocks = d.memory_blocks || [];
  var bEdges = d.memory_block_edges || [];
  if (!blocks.length) {
    // 后端仍是旧格式（或块表空）：照旧渲染，不报错。
    return { nodes: d.nodes || [], edges: d.edges || [] };
  }
  // 1) 节点：块 → 星图节点
  var nodes = blocks.map((b) => {
    var text = String(b.text || "")
      .replace(/\s+/g, " ")
      .trim();
    // 媒体块没有正文（只有 digest/描述）—— 用模态拼一个可读名，
    // 否则它们全叫「」在图上无法区分。
    var name = text;
    if (!name) {
      var mod = b.modality || "block";
      name =
        mod === "image"
          ? __("图像", "image")
          : mod === "audio"
            ? __("音频", "audio")
            : __("记录", "record");
      if (b.tool) name += " · " + b.tool;
    }
    return {
      id: b.id,
      name: name,
      // type 用于配色/图例：媒体块按 modality 归类，文本块按语义类型，
      // 都没给就用 source。比全填 "Concept" 更能看出图里长什么。
      type: b.semantic_type || b.modality || b.source || "block",
      mention_count: 0, // 稍后按度数回填
      source: b.source || "",
      modality: b.modality || "",
      scene: b.scene || "",
      created_at: b.created_at,
      updated_at: b.updated_at,
      _block: true,
    };
  });
  // 2) 边：只保留两端都在节点集里的边（端点缺失的边画不出来）。
  var byID = {};
  nodes.forEach((n) => {
    byID[n.id] = n;
  });
  var edges = [];
  for (var i = 0; i < bEdges.length; i++) {
    var e = bEdges[i];
    if (!byID[e.source_id] || !byID[e.target_id]) continue;
    // 只画活跃边：deleted/merged 的边留着会让已失效的关系看着还在。
    if (e.status && e.status !== "active" && e.status !== "") continue;
    edges.push({
      source_id: e.source_id,
      target_id: e.target_id,
      relation_type: e.type || "",
    });
  }
  // 3) mention_count 回填为**度数**。
  //
  // 块体系里没有 mention_count 这一列（那是旧实体表的概念），而星图的
  // 节点大小/布局/标签优先级都靠它。度数是最好的替代：被引用越多的块
  // 越大 —— 与「越常被提起的实体越大」是同一个直觉。
  edges.forEach((e) => {
    byID[e.source_id].mention_count++;
    byID[e.target_id].mention_count++;
  });
  return { nodes: nodes, edges: edges };
}

async function loadChatStarmapData() {
  try {
    var resp = await api("/memory/graph");
    // 空图判据取 memory_blocks（不是旧字段 nodes）。
    var blocks = (resp && resp.data && resp.data.memory_blocks) || [];
    var oldNodes = (resp && resp.data && resp.data.nodes) || [];
    if (
      !resp ||
      !resp.success ||
      !resp.data ||
      (blocks.length === 0 && oldNodes.length === 0)
    ) {
      document.getElementById("sm-container-chat").innerHTML =
        '<p class="muted";padding:20px;text-align:center">' +
        __("暂无记忆数据", "No memory data") +
        "</p>";
      state.starmapInit = true;
      state.starmapLoading = false;
      return;
    }
    var norm = smAdaptGraph(resp.data);
    starmapNodes = norm.nodes;
    starmapEdges = norm.edges;
    state.starmapInit = true;
    state.starmapLoading = false;
    initChatStarmap();
  } catch (e) {
    document.getElementById("sm-container-chat").innerHTML =
      '<p class="muted";padding:20px;text-align:center">' +
      __("加载失败", "Load failed") +
      "</p>";
    state.starmapInit = true;
    state.starmapLoading = false;
  }
}

// starmapStartActivity 启动两路活动轮询（幂等）。
// 两个 setInterval 的 id **必须分开记**：写进同一个字段会被后者覆盖，
// 于是 stopStarmapActivity 只能清掉一个，留下一个永远跑的僵尸定时器。
function starmapStartActivity() {
  if (state.starmapPulseTimer) return;
  starmapPullActivity();
  starmapPullPulse();
  state.starmapPulseTimer = setInterval(starmapPullActivity, 3000);
  state.starmapActivityTimer = setInterval(starmapPullPulse, 10000);
}

// starmapStopActivity 停掉两路轮询（切连接 / 星图重建时用）。
function starmapStopActivity() {
  if (state.starmapPulseTimer) {
    clearInterval(state.starmapPulseTimer);
    state.starmapPulseTimer = null;
  }
  if (state.starmapActivityTimer) {
    clearInterval(state.starmapActivityTimer);
    state.starmapActivityTimer = null;
  }
}

// starmapPullActivity 拉 /runtime 快照，把调度器状态映射成图的整体节奏。
// ★ 关键：**只读已有的 state.runtime，不自己再发一轮请求**。
// refreshDataOnly() 已经每 15s 取过 /runtime；这里如果再拉，就是把
// 「秒级刷新的活动源」变成「凭空多出来的高频轮询」。
// /runtime 的设计意图正是这条注释（handler.go）：让前端秒级刷新而不必
// 反复拉 30KB 的 /kernel。
function starmapPullActivity() {
  if (!starmapScene) return;
  var s = state.runtime;
  if (!s || !s.scheduler) return;
  var prev = state._smPrevSched;
  if (prev) {
    var sum = (a) => (a || []).reduce((x, y) => x + y, 0);
    // 队列变深 ⇒ 图整体「绷紧」；中断/抢占上升 ⇒ 强脉冲。
    // 判定用差值而不是绝对值：绝对值在长会话里会一直触发，脉冲退化成常亮。
    if ((s.ready_queue_depth || 0) > (prev.ready_queue_depth || 0)) {
      starmapPulse("tool", null);
    }
    if (
      sum(s.interrupts_by_level) - sum(prev.interrupts_by_level) > 0 ||
      sum(s.preempts_by_level) - sum(prev.preempts_by_level) > 0
    ) {
      starmapPulse("output", null);
    }
  }
  state._smPrevSched = s.scheduler;
}

// starmapPullPulse 拉轻量活动端点，把新长出来的节点标记为「生长」。
function starmapPullPulse() {
  if (!starmapScene) return;
  var since = state.starmapPulseSince || 0;
  api("/memory/graph/pulse?since=" + since)
    .then((r) => {
      if (!r || !r.success || !r.data) return;
      var now = Math.floor(Date.now() / 1000);
      // 30s 重叠窗口：宁可重复点亮几个，也不漏掉刚好卡在边界上的节点。
      state.starmapPulseSince = now - 30;
      var nodes = r.data.nodes || [];
      if (!nodes.length) return;
      var known = 0;
      nodes.forEach((n) => {
        var m = starmapNodeMeshes.find((x) => x.userData.nodeId === n.id);
        // 全量图里没有（可能刚创建）⇒ 本拍忽略，等下次全量重拉。
        if (!m) return;
        known++;
        state.starmapGrown[m.userData.nodeId] = Date.now() + SM_PULSE_MS * 2;
        starmapPulse("grow", n.name);
      });
      // 有新实体却一个都没匹配上 ⇒ 全量图已经过期，标脏让下一拍重拉。
      // 阈值取 2：单双节点抖动（同一实体反复 mention）不该触发全量重拉。
      // ★ 惰性重拉：**不能**在脉冲回调里直接重拉。pulse 是 10s 一次的，
      // 而 refreshDataOnly / SSE 也会调 renderChatStarmap；若在这里直接拉，
      // 就把「几 KB 的轻量活动源」变成「每 10s 拉一次 408KB 全量」——
      // 正好是 pulse 端点存在的理由。所以只置标志，由下一次
      // renderChatStarmap 消费。
      if (known === 0 && nodes.length > 2) starmapDirty = true;
    })
    .catch(() => {});
}

// starmapPulse 发出一次活动脉冲。kind: "tool" | "stage" | "output" | "grow"
function starmapPulse(kind, hint) {
  if (!starmapScene || !starmapNodeMeshes.length) return;
  var now = Date.now();
  state.starmapLastPulseAt = now;
  var targets = starmapPickPulseTargets(hint);
  if (!targets.length) return;
  var life = kind === "grow" ? SM_PULSE_MS * 1.6 : SM_PULSE_MS;
  targets.forEach((m) => {
    // 去重：同一个节点已在队列里就只延长到期时间，不再 push 新项。
    // 否则「stage 事件 + tool_call 事件」会点亮两次同一个节点，
    // 队列里出现重复项，脉冲结束时要复位两次。
    var existing = null;
    for (var i = 0; i < state.starmapPulses.length; i++) {
      if (state.starmapPulses[i].mesh === m) {
        existing = state.starmapPulses[i];
        break;
      }
    }
    if (existing) {
      existing.until = now + life;
      existing.kind = kind;
    } else {
      state.starmapPulses.push({ mesh: m, until: now + life, kind: kind });
    }
  });
  // 队列上限：密集工具调用时脉冲无限堆积会占内存。
  if (state.starmapPulses.length > 260)
    state.starmapPulses = state.starmapPulses.slice(-260);
}

// starmapPickPulseTargets 选出该被点亮的节点。
// ★ 匹配必须用「词」而不是子串包含：hint="knowledge" 与实体名 "k"/"e"
// 互为子串，会让半个图谱（含「时」「会」这类单字实体）全部命中 ⇒
// 脉冲退化成「全图齐亮」，既看不出关联，又把队列瞬间打满。
function starmapPickPulseTargets(hint) {
  var out = [];
  if (!starmapNodeMeshes.length) return out;
  if (hint) {
    var keys = starmapHintTokens(hint);
    if (keys.length) {
      for (var i = 0; i < starmapNodeMeshes.length && out.length < 26; i++) {
        var nd = starmapNodeMeshes[i].userData.nodeData || {};
        var nm = String(nd.name || "").toLowerCase();
        var ty = String(nd.type || "").toLowerCase();
        if (!nm) continue;
        for (var k = 0; k < keys.length; k++) {
          var key = keys[k];
          // 词边界命中：恰好等于该词，或以该词为词首（knowledge_base 命中 knowledge）。
          if (nm === key || nm.indexOf(key + "_") === 0 || ty === key) {
            out.push(starmapNodeMeshes[i]);
            break;
          }
        }
      }
    }
  }
  // 不足时按 mention_count 补齐：高权重节点本身就是最常被 agent 触碰的，
  // 用它们代表「整体活动」合理。
  if (out.length < 8) {
    var cand = starmapNodeMeshes
      .filter((m) => out.indexOf(m) === -1)
      .sort(
        (a, b) =>
          (b.userData.nodeData.mention_count || 0) -
          (a.userData.nodeData.mention_count || 0),
      );
    for (var c = 0; c < cand.length && out.length < 8; c++) out.push(cand[c]);
  }
  return out;
}

// starmapHintTokens 把提示切成「词」（≥3 字符），供上面做词边界匹配。
function starmapHintTokens(hint) {
  var raw = String(hint)
    .toLowerCase()
    .split(/[^a-z0-9\u4e00-\u9fa5]+/);
  var out = [];
  for (var i = 0; i < raw.length; i++) {
    var t = raw[i];
    if (t.length >= 3 && out.indexOf(t) === -1) out.push(t);
  }
  return out;
}

// starmapTickActivity 在渲染循环里推进所有脉冲与余晖。
// 挂在已有的 starmapAnimate（~12fps）里，不额外起定时器 ——
// 12fps 对「发光冲高 + 缩放」这类动画足够，多起一个 rAF 只会和它抢帧。
function starmapTickActivity() {
  var now = Date.now();
  // 1) 活动脉冲：发光冲高 + 尺寸微扩
  if (state.starmapPulses.length) {
    var keep = [];
    for (var i = 0; i < state.starmapPulses.length; i++) {
      var p = state.starmapPulses[i];
      if (p.until <= now) {
        p.mesh.material.emissiveIntensity = p.mesh.userData.baseEmissive;
        p.mesh.scale.setScalar(p.mesh.userData.baseScale || 1);
        continue;
      }
      keep.push(p);
      var left = (p.until - now) / SM_PULSE_MS; // 1→0
      var k = 1 - left; // 0→1
      var wave = Math.sin(Math.min(1, k) * Math.PI);
      var amp = p.kind === "output" ? 1.8 : 1.2;
      p.mesh.material.emissiveIntensity =
        p.mesh.userData.baseEmissive + wave * amp;
      // hover 期间不覆写 scale（会打断 hover 的 1.2 倍高亮）
      if (p.mesh !== starmapHovered)
        p.mesh.scale.setScalar(p.mesh.userData.baseScale * (1 + wave * 0.28));
      // 生长：新节点从 0 弹到正常大小
      if (p.kind === "grow") {
        var g = Math.min(1, k * 1.4);
        p.mesh.scale.setScalar(p.mesh.userData.baseScale * (0.15 + 0.85 * g));
      }
    }
    state.starmapPulses = keep;
  }
  // 2) 「生长」余晖：脉冲结束后短暂保留一点亮
  if (state.starmapGrown) {
    for (var gid in state.starmapGrown) {
      if (state.starmapGrown[gid] <= now) {
        delete state.starmapGrown[gid];
        continue;
      }
      var gm = starmapNodeMeshes.find((x) => String(x.userData.nodeId) === gid);
      if (gm)
        gm.material.emissiveIntensity = Math.max(
          gm.material.emissiveIntensity,
          gm.userData.baseEmissive + 0.6,
        );
    }
  }
  // 3) 全局呼吸：距上次活动越近越亮，实现「agent 一忙图就活」。
  // 只抽样一部分节点，避免每帧改 1151 个材质。
  var idle = (now - (state.starmapLastPulseAt || 0)) / 4000;
  var breathe = Math.max(0, 1 - idle);
  if (breathe > 0.01 && starmapNodeMeshes.length) {
    var stride = 24;
    for (var b = 0; b < starmapNodeMeshes.length; b += stride) {
      var m2 = starmapNodeMeshes[b];
      if (m2.userData.baseEmissive === undefined) continue;
      if (m2 === starmapHovered) continue;
      m2.material.emissiveIntensity = m2.userData.baseEmissive + breathe * 0.25;
    }
  }
}

function initChatStarmap() {
  var cont = document.getElementById("sm-container-chat");
  if (!cont) return;
  var rect = cont.getBoundingClientRect();
  var w = Math.max(rect.width || 300, 100);
  var h = Math.max(rect.height || 250, 100);
  if (starmapRen) {
    starmapRen.setSize(w, h);
    cont.appendChild(starmapRen.domElement);
    starmapRen.domElement.style.display = "block";
    return;
  }
  starmapScene = new THREE.Scene();
  starmapScene.fog = new THREE.FogExp2(0x0a0a1a, 0.015);
  starmapCam = new THREE.PerspectiveCamera(60, w / h, 0.1, 2000);
  starmapCam.position.set(0, 20, 40);
  // 性能：关抗锯齿 + pixelRatio 1（装饰背景，视觉差异极小，GPU 负载显著下降）
  starmapRen = new THREE.WebGLRenderer({ antialias: false, alpha: true });
  starmapRen.setSize(w, h);
  starmapRen.setPixelRatio(1);
  starmapRen.setClearColor(0x0a0a1a, 1);
  cont.innerHTML = "";
  cont.appendChild(starmapRen.domElement);
  starmapCtrl = new THREE.OrbitControls(starmapCam, starmapRen.domElement);
  starmapCtrl.enableDamping = true;
  starmapCtrl.dampingFactor = 0.05;
  starmapCtrl.rotateSpeed = 0.5;
  starmapCtrl.zoomSpeed = 0.8;
  var al = new THREE.AmbientLight(0x444466, 0.6);
  starmapScene.add(al);
  var dl = new THREE.DirectionalLight(0xffffff, 0.8);
  dl.position.set(50, 100, 50);
  starmapScene.add(dl);
  createStarField();
  createNebula();
  buildChatStarmapGraph();
  starmapRen.domElement.addEventListener("mousemove", onStarmapMove);
  starmapRen.domElement.addEventListener("click", onStarmapClick);
  window.addEventListener("resize", onStarmapResize);
  // 活动数据源：/runtime 3s + /memory/graph/pulse 10s。
  // 为什么要接：服务端**专门**为星图造了 /memory/graph/pulse 这个轻量活动
  // 端点（handler_memory.go 的注释写了动机：生产实例全量图谱 408KB /
  // 1151 节点 / 866 边，为了「知道哪些节点是新的」而每 N 秒拉一次全量，
  // 是把带宽和 JSON.parse 全花在重复数据上；pulse 只回 id+name+type+
  // mention_count+updated_at，几百字节 ~ 几 KB，差两个数量级）。
  // 幂等：重复 initChatStarmap（切连接/重建）不会起第二轮定时器。
  starmapStartActivity();
  if (starmapRaf) cancelAnimationFrame(starmapRaf);
  // 首次加载强制渲染一帧
  try {
    if (starmapRen && starmapScene && starmapCam)
      starmapRen.render(starmapScene, starmapCam);
  } catch (e) {}
  starmapAnimate();
}
// ===== BEGIN shared:starmap/layout =====
// 星图力导向布局 —— WebUI 与 GUI 的**唯一事实源**。
// 这个文件为什么存在（别把它当成“又一份副本”）
//   1. WebUI 把 O(n²) 布局换成网格近邻（生产库 3754 块：3.52 亿次配对 →
//      n·k 次），GUI 那份没跟着改 ⇒ 换客户端卡顿原样存在。
//   2. 把空闲帧跳过从 WebUI 抄进 GUI 时抄了 `starmapMorphSet`（WebUI 独有），
//      GUI 实际用 `state.starmapGrown` ⇒ 渲染循环每帧 ReferenceError、星图 0 帧。
// 所以这里放**唯一一份**实现，由 `tools/starmap-sync.mjs` 写进两个客户端文件
// 的 `BEGIN/END shared:starmap/layout` 标记块内，并由判据钉住“三处逐字节相同”。
// 算法
// 关键观察：原斥力体里本来就有 `if (d < 25)` —— **只对近邻施力**。既然只关心
// 近邻，就没必要算全对全：把空间切成边长 == 斥力半径的格子，每个节点只与
// 「自身格 + 相邻 26 格」（3×3×3）内的点比较即可。
// ★ 为何格边长必须恰等于斥力半径：这样「距离 < 25 的点」必然落在相邻 26 格内，
//   **绝不遗漏** —— 这是敢跳过远处配对的唯一依据。格边长一旦小于斥力半径，
//   就会漏掉真实邻居，图会塌成一团。
// 复杂度 O(n·k)：均匀分布下每格约 1 点 ⇒ 每轮约 27n 次比较。
// 配合迭代数自适应与收敛早停，3754 节点实测 8365ms → 438ms。

// 自适应迭代数：小图跑满 50 轮（值得精细），大图退到 14 轮。
// n=3754 时约 15 轮。
function starmapLayoutIterationsFor(n) {
	if (n <= 400) return 50;
	var it = Math.floor(60000 / n);
	if (it < 14) it = 14;
	if (it > 50) it = 50;
	return it;
}

// 早停阈值：取「节点平均间距的 0.2%」。
// 用相对量而不是绝对值，否则同一个阈值在不同规模的图上含义完全不同。
function starmapLayoutMaxMoveThreshold(n, maxR) {
	var perimeter = 2 * Math.PI * maxR;
	var gap = n > 0 ? perimeter / n : maxR;
	var th = gap * 0.002;
	var cap = maxR * 2 * 0.001;
	return th < cap ? th : cap;
}

// starmapLayoutRelax 就地松弛坐标。
// 入参/出参见调用方：flat 是扁平 Float64Array（长度 3n），
// nodes 提供 id 与 mention_count（权重），edges 提供 source_id/target_id。
// 用扁平数组而非对象数组，是为了让可行时能直接走结构化克隆交给 Worker。
function starmapLayoutRelax(flat, nodes, edges, maxR) {
	var n = nodes.length;
	if (n === 0) return flat;
	var CUTOFF = 25; // == 斥力半径，见文件头说明
	var BASE_R = 15;
	// 归一化权重（斥力/吸力都按它加权）
	var mn = new Float64Array(n);
	var maxMc = 1,
		minMc = 0;
	for (var a = 0; a < n; a++) {
		var m = (nodes[a] && nodes[a].mention_count) || 0;
		if (m > maxMc) maxMc = m;
		if (a === 0 || m < minMc) minMc = m;
	}
	var rng = maxMc - minMc || 1;
	for (var b = 0; b < n; b++) {
		mn[b] = (((nodes[b] && nodes[b].mention_count) || 0) - minMc) / rng;
	}
	// 边下标（id → 下标对）。下标化是为了内层循环不做字符串比较。
	var idx = {};
	for (var i0 = 0; i0 < n; i0++) idx[nodes[i0].id] = i0;
	var edgeIdx = [];
	for (var e0 = 0; e0 < edges.length; e0++) {
		var s0 = idx[edges[e0].source_id],
			t0 = idx[edges[e0].target_id];
		if (s0 === undefined || t0 === undefined || s0 === t0) continue;
		edgeIdx.push([s0, t0]);
	}
	var grid = new Map();
	function rebuildGrid() {
		grid.clear();
		for (var i = 0; i < n; i++) {
			var key =
				Math.floor(flat[i * 3] / CUTOFF) +
				"|" +
				Math.floor(flat[i * 3 + 1] / CUTOFF) +
				"|" +
				Math.floor(flat[i * 3 + 2] / CUTOFF);
			var bucket = grid.get(key);
			if (!bucket) grid.set(key, (bucket = []));
			bucket.push(i);
		}
	}
	var iters = starmapLayoutIterationsFor(n);
	var th = starmapLayoutMaxMoveThreshold(n, maxR);
	var shadow = new Float64Array(flat.length);
	shadow.set(flat);
	for (var it = 0; it < iters; it++) {
		rebuildGrid();
		for (var i1 = 0; i1 < n; i1++) {
			var cxi = Math.floor(flat[i1 * 3] / CUTOFF);
			var cyi = Math.floor(flat[i1 * 3 + 1] / CUTOFF);
			var czi = Math.floor(flat[i1 * 3 + 2] / CUTOFF);
			for (var dx = -1; dx <= 1; dx++) {
				for (var dy = -1; dy <= 1; dy++) {
					for (var dz = -1; dz <= 1; dz++) {
						var bk = grid.get(cxi + dx + "|" + (cyi + dy) + "|" + (czi + dz));
						if (!bk) continue;
						for (var bi = 0; bi < bk.length; bi++) {
							var j = bk[bi];
							if (j <= i1) continue;
							var xi = flat[i1 * 3],
								yi = flat[i1 * 3 + 1],
								zi = flat[i1 * 3 + 2];
							var ex = xi - flat[j * 3];
							var ey = yi - flat[j * 3 + 1];
							var ez = zi - flat[j * 3 + 2];
							var dd = Math.sqrt(ex * ex + ey * ey + ez * ez) + 0.1;
							if (dd >= CUTOFF) continue;
							var rf = 0.5 + (mn[i1] + mn[j]) * 0.5;
							var force = (0.06 * rf) / Math.max(dd, 0.5);
							var fx = (ex / dd) * force,
								fy = (ey / dd) * force,
								fz = (ez / dd) * force;
							flat[i1 * 3] += fx;
							flat[i1 * 3 + 1] += fy;
							flat[i1 * 3 + 2] += fz;
							flat[j * 3] -= fx;
							flat[j * 3 + 1] -= fy;
							flat[j * 3 + 2] -= fz;
						}
					}
				}
			}
		}
		// 吸力（沿边，线性）
		for (var e2 = 0; e2 < edgeIdx.length; e2++) {
			var s2 = edgeIdx[e2][0],
				t2 = edgeIdx[e2][1];
			var ax = flat[s2 * 3],
				ay = flat[s2 * 3 + 1],
				az = flat[s2 * 3 + 2];
			var bx = flat[t2 * 3],
				by = flat[t2 * 3 + 1],
				bz = flat[t2 * 3 + 2];
			var gx = bx - ax,
				gy = by - ay,
				gz = bz - az;
			var gd = Math.sqrt(gx * gx + gy * gy + gz * gz) + 0.1;
			if (gd <= 20) continue;
			var af = 0.04 * Math.max(0.3, 1.0 - (mn[s2] + mn[t2]) * 0.3);
			var ux = (gx / gd) * af,
				uy = (gy / gd) * af,
				uz = (gz / gd) * af;
			flat[s2 * 3] += ux;
			flat[s2 * 3 + 1] += uy;
			flat[s2 * 3 + 2] += uz;
			flat[t2 * 3] -= ux;
			flat[t2 * 3 + 1] -= uy;
			flat[t2 * 3 + 2] -= uz;
		}
		// 向心约束 + 早停位移统计（一次遍历同时做完，省一趟内存读）
		var maxA = maxR * 1.5;
		var maxMove = 0;
		for (var i3 = 0; i3 < n; i3++) {
			var x3 = flat[i3 * 3],
				y3 = flat[i3 * 3 + 1],
				z3 = flat[i3 * 3 + 2];
			var dist = Math.sqrt(x3 * x3 + y3 * y3 + z3 * z3);
			if (dist > maxA) {
				var sc = maxA / dist;
				x3 *= sc;
				y3 *= sc;
				z3 *= sc;
				flat[i3 * 3] = x3;
				flat[i3 * 3 + 1] = y3;
				flat[i3 * 3 + 2] = z3;
			}
			var mvx = x3 - shadow[i3 * 3];
			if (mvx < 0) mvx = -mvx;
			var mvy = y3 - shadow[i3 * 3 + 1];
			if (mvy < 0) mvy = -mvy;
			var mvz = z3 - shadow[i3 * 3 + 2];
			if (mvz < 0) mvz = -mvz;
			var mv = mvx > mvy ? mvx : mvy;
			if (mvz > mv) mv = mvz;
			if (mv > maxMove) maxMove = mv;
		}
		shadow.set(flat);
		if (maxMove < th) break; // 收敛：剩余轮次只是重复同一状态
	}
	return flat;
}
// 本块由 tools/starmap-sync.mjs 从 shared/starmap/layout.js 生成 —— 请改共享源，不要直接改这里。
// ===== END shared:starmap/layout =====

var starmapUnitSphere = null;
// starmapGlowMesh：全部节点的光晕合并成的一个 InstancedMesh，以及它的构建参数。
// 为何合并：原每节点一个光晕子 mesh（1294 个），使 draw call
// 达 3477/帧。光晕是纯静态装饰（glowSphere 全仓只有写入、从无读取）。
var starmapGlowMesh = null;
var starmapGlowItems = [];

// starmapBuildGlowInstances 把全部节点的光晕球合并成一个 InstancedMesh。
// ★ 半径换算：主球 mesh 是按 baseScale(=rad/0.5) 缩放的，而光晕现在脱离了该缩放链，所以必须用**世界半径**直接调 scale：共享单位球半径 0.5 ⇒scale = worldRadius / 0.5。
function starmapBuildGlowInstances(items, pos) {
  if (!items.length) return;
  var unit = starmapSphereGeometry();
  var gm = new THREE.MeshBasicMaterial({
    transparent: true,
    opacity: 0.16,
    side: THREE.BackSide,
    blending: THREE.AdditiveBlending,
  });
  var inst = new THREE.InstancedMesh(unit, gm, items.length);
  inst.instanceMatrix.setUsage(THREE.StaticDrawUsage);
  var dummy = new THREE.Object3D();
  var c = new THREE.Color();
  for (var i = 0; i < items.length; i++) {
    var it = items[i];
    var p = pos[it.id];
    if (p) {
      dummy.position.set(p.x, p.y, p.z);
      dummy.scale.setScalar(it.worldRadius / 0.5);
    } else {
      dummy.position.set(0, 0, 0);
      dummy.scale.setScalar(0);
    }
    dummy.updateMatrix();
    inst.setMatrixAt(i, dummy.matrix);
    inst.setColorAt(i, c.setHex(it.color));
  }
  inst.instanceMatrix.needsUpdate = true;
  if (inst.instanceColor) inst.instanceColor.needsUpdate = true;
  inst.frustumCulled = false;
  starmapScene.add(inst);
  starmapGlowMesh = inst;
  starmapGlowItems = items;
}

function starmapSphereGeometry() {
  if (!starmapUnitSphere)
    starmapUnitSphere = new THREE.SphereGeometry(0.5, 16, 12);
  return starmapUnitSphere;
}

// 释放一个 three.js 子树占用的 GPU 资源（geometry / material / texture）。
// 递归处理子树：节点 mesh 下挂着 glow sphere（子 mesh）与 label sprite，
// 只 dispose 顶层会漏掉子节点的资源。
// 共享资源要防误 dispose：starmapUnitSphere 被全场景共用，
// dispose 掉它会让仍在渲染的 mesh 变黑/报错 —— 用 seen 集合兜底。
function disposeStarmapObject(root) {
  // 释放决策抽在 dispose-plan.js（纯逻辑：去重 + 排除共享资源 + 收齐纹理）。
  // 这里只负责执行副作用（THREE 的 dispose()）与场景移除。
  if (starmapScene) starmapScene.remove(root);
  var plan = DisposePlan.planDispose(root, starmapUnitSphere);
  plan.geometries.forEach((g) => {
    if (g.dispose) g.dispose();
  });
  plan.textures.forEach((t) => {
    if (t.dispose) t.dispose();
  });
  plan.materials.forEach((m) => {
    if (m.dispose) m.dispose();
  });
}

function buildChatStarmapGraph() {
  starmapNodeMeshes.forEach((m) => {
    disposeStarmapObject(m);
  });
  starmapEdgeLines.forEach((l) => {
    disposeStarmapObject(l);
  });
  starmapNodeMeshes = [];
  starmapEdgeLines = [];
  // ★ 光晕实例要一并释放（同一次重建里它会被重建）。
  if (starmapGlowMesh) {
    starmapScene.remove(starmapGlowMesh);
    if (starmapGlowMesh.material) starmapGlowMesh.material.dispose();
    // geometry 是共享单位球（starmapSphereGeometry），不能 dispose。
    starmapGlowMesh = null;
  }
  var glowItems = [];
  if (starmapNodes.length === 0) return;
  // Calculate node degrees for leaf node detection
  var nodeDegs = {};
  starmapNodes.forEach((n) => {
    nodeDegs[n.id] = 0;
  });
  starmapEdges.forEach((e) => {
    nodeDegs[e.source_id] = (nodeDegs[e.source_id] || 0) + 1;
    nodeDegs[e.target_id] = (nodeDegs[e.target_id] || 0) + 1;
  });
  var nodeMap = {};
  starmapNodes.forEach((n) => {
    nodeMap[n.id] = n;
  });
  var sorted = starmapNodes
    .slice()
    .sort((a, b) => (b.mention_count || 0) - (a.mention_count || 0));
  var mc = sorted.map((n) => n.mention_count || 0);
  var maxMc = Math.max(...mc, 1),
    minMc = Math.min(...mc, 0),
    rng = maxMc - minMc || 1;
  // Layout positions
  var pos = {};
  var baseR = 15,
    maxR = 80;
  var total = sorted.length;
  var acc = 0;
  sorted.forEach((n, i) => {
    var m = n.mention_count || 0,
      mn = rng > 0 ? (m - minMc) / rng : 0;
    var radius = baseR + mn * (maxR - baseR);
    var baseStep = (Math.PI * 2) / total;
    var extra = mn * baseStep * 2;
    var angle = acc + extra / 2;
    acc += baseStep + extra;
    pos[n.id] = {
      x: radius * Math.cos(angle),
      y: (Math.random() - 0.5) * (10 + mn * 20),
      z: radius * Math.sin(angle),
      mn: mn,
      rad: radius,
    };
  });
  // Leaf nodes (degree 1) reposition near parent
  sorted.forEach((n) => {
    var deg = nodeDegs[n.id] || 0;
    if (deg !== 1) return;
    var edge = starmapEdges.find(
      (e) => e.source_id === n.id || e.target_id === n.id,
    );
    if (!edge) return;
    var parentId = edge.source_id === n.id ? edge.target_id : edge.source_id;
    if (!pos[parentId]) return;
    var pp = pos[parentId];
    var m = n.mention_count || 0,
      mn = rng > 0 ? (m - minMc) / rng : 0;
    var off = 6 + mn * 8 + Math.random() * 4;
    var a2 = Math.random() * Math.PI * 2;
    pos[n.id] = {
      x: pp.x + off * Math.cos(a2),
      y: pp.y + (Math.random() - 0.5) * (4 + mn * 6),
      z: pp.z + off * Math.sin(a2),
      mn: mn,
      rad: off,
    };
  });
  // Force-directed simulation
  // ★ 为何这里不像 WebUI 那样走 Worker：GUI 用 file:// 加载页面（main.js 的
  //   loadFile），外部 Worker 脚本与 Blob Worker 的可靠性都需要在打包环境
  //   里单独验证，不能在“性能修复”里顺带赌上星图能否初始化。网格法本身
  //   已把建图从秒级降到百毫秒级，先把它坐实。
  var flatLayout = new Float64Array(starmapNodes.length * 3);
  for (var li = 0; li < starmapNodes.length; li++) {
    var lp = pos[starmapNodes[li].id];
    flatLayout[li * 3] = lp.x;
    flatLayout[li * 3 + 1] = lp.y;
    flatLayout[li * 3 + 2] = lp.z;
  }
  starmapLayoutRelax(flatLayout, starmapNodes, starmapEdges, maxR);
  for (var lj = 0; lj < starmapNodes.length; lj++) {
    var lq = pos[starmapNodes[lj].id];
    if (!lq) continue;
    lq.x = flatLayout[lj * 3];
    lq.y = flatLayout[lj * 3 + 1];
    lq.z = flatLayout[lj * 3 + 2];
  }
  // Create nodes
  starmapNodes.forEach((n) => {
    var p = pos[n.id];
    if (!p) return;
    var mn = n.mention_count || 0,
      mnr = rng > 0 ? (mn - minMc) / rng : 0;
    var rad = 0.5 + mnr * 2.0;
    var col = smTypeColors[n.type] || 0xcccccc;
    var ei = 0.3 + mnr * 0.7;
    var g = starmapSphereGeometry();
    var mat = new THREE.MeshPhongMaterial({
      color: col,
      emissive: col,
      emissiveIntensity: ei,
      shininess: 30,
    });
    var mesh = new THREE.Mesh(g, mat);
    mesh.position.set(p.x, p.y, p.z);
    mesh.userData.nodeData = n;
    mesh.userData.nodeId = n.id;
    mesh.userData.baseEmissive = ei;
    // baseScale 必须记：脉冲结束时要把 scale 复原到「按 mention_count
    // 缩放后」的值，而不是 set(1,1,1)—— 那会把大节点缩成最小尺寸。
    mesh.userData.baseScale = rad / 0.5;
    // Glow sphere
    // Glow sphere —— 共享单位球，靠 scale 表达半径（详见 starmapSphereGeometry）。
    var gr = rad * 1.2 + mnr * 0.5;
    // mesh 已按 rad/baseScale 缩放过（baseScale = rad/0.5），故 glow 用
    // 相对比例：世界半径 gr = mesh 缩放 × 本地 scale。
    var parentScale = mesh.scale.x || 1;
    // 光晕是**纯静态装饰**（全仓 grep：glowSphere 只有写入、从无读取，
    // 任何动画都不碰它），故合并成单个 InstancedMesh：1294 → 1 draw call。
    glowItems.push({ id: n.id, worldRadius: gr, color: col });
    // Label sprite
    var canvas = document.createElement("canvas");
    canvas.width = 256;
    canvas.height = 64;
    var ctx = canvas.getContext("2d");
    ctx.clearRect(0, 0, 256, 64);
    ctx.font = "Bold 24px Courier New";
    ctx.textAlign = "center";
    ctx.textBaseline = "middle";
    ctx.shadowColor = "#aaccff";
    ctx.shadowBlur = 8;
    ctx.fillStyle = "#ffffff";
    ctx.fillText((n.name || n.id).substring(0, 12), 128, 32);
    var tex = new THREE.CanvasTexture(canvas);
    tex.needsUpdate = true;
    var spMat = new THREE.SpriteMaterial({
      map: tex,
      transparent: true,
      opacity: 0.9,
      depthTest: false,
      depthWrite: false,
      blending: THREE.AdditiveBlending,
    });
    var sprite = new THREE.Sprite(spMat);
    sprite.scale.set(8, 2, 1);
    sprite.position.y = rad + 2;
    // ★ 记下引用：标签由 starmapUpdateLabels 按屏幕碰撞统一显隐。
    //   原来 800 个节点 = 800 个精灵全显示 ⇒ 糊成一片看不清。见该函数。
    mesh.userData.labelSprite = sprite;
    mesh.add(sprite);
    starmapScene.add(mesh);
    starmapNodeMeshes.push(mesh);
  });
  // Create edges
  var edgeByColor = {};
  starmapEdges.forEach((e) => {
    var a = pos[e.source_id],
      b = pos[e.target_id];
    if (!a || !b) return;
    var col = smEdgeColors[e.relation_type] || smEdgeColors[e.type] || 0x444466;
    var k = String(col);
    if (!edgeByColor[k]) edgeByColor[k] = { col: col, pts: [] };
    edgeByColor[k].pts.push(a.x, a.y, a.z, b.x, b.y, b.z);
  });
  Object.keys(edgeByColor).forEach((k) => {
    var g = edgeByColor[k];
    if (!g.pts.length) return;
    var geo = new THREE.BufferGeometry();
    geo.setAttribute("position", new THREE.Float32BufferAttribute(g.pts, 3));
    var mat = new THREE.LineBasicMaterial({
      color: g.col,
      transparent: true,
      opacity: 0.4,
    });
    var seg = new THREE.LineSegments(geo, mat);
    starmapScene.add(seg);
    starmapEdgeLines.push(seg);
  });
  starmapBuildGlowInstances(glowItems, pos);
}

// 回合收尾：由 SSE 事件（agent_output final / reset 帧）或 watchdog 驱动。
// POST 结束 ≠ 回合结束：agent 可能还在生成（排队+长生成），提前复位
// chatLoading 会让后续 delta 走全量重建、停止按钮消失、用户误发重复消息。
var _lastPetStates = {};
var _lastPetRuntimeStates = {};
function petSetState(s, agentId) {
  if (!s) return;
  var aid =
    agentId ||
    (typeof activeChatAgent === "function" ? activeChatAgent() : "") ||
    (state.runtime && state.runtime.agent_id) ||
    "main";
  aid = String(aid);
  if (_lastPetStates[aid] === s) return;
  _lastPetStates[aid] = s;
  try {
    if (window.homeagent && window.homeagent.pet) {
      var p = window.homeagent.pet.state(s, aid);
      if (p && p.catch) p.catch(() => {});
    }
  } catch (e) {}
}
function petRuntimeStateForAgent(a) {
  var st = String((a && a.state) || "").toLowerCase();
  if (st === "running" || st === "active" || st === "ready") return "running";
  if (st === "contextfull" || st === "context_full") return "review";
  return "waiting";
}
// 把 /runtime 里的 agent 身份列表同步给主进程桌面宠物窗口管理器：
// 每个 agent 一只桌宠（主最大、子按序缩小）；子 agent 的运行态变化
// 单独映射，根桌宠仍由 SSE/聊天生命周期驱动，避免 3s 轮询覆盖精细状态。
function syncPetAgentsFromRuntime() {
  if (!window.homeagent || !window.homeagent.pet) return;
  var rt = state.runtime || {};
  var root = (rt.agent_id && String(rt.agent_id)) || chatRootAgent();
  var raw = (rt.agents && rt.agents.agents) || [];
  var map = {};
  map[root] = {
    id: root,
    type: "main",
    state: "running",
    child: false,
  };
  raw.forEach((a) => {
    if (a && a.id) {
      var id = String(a.id);
      if (!map[id]) map[id] = a;
    }
  });
  var agents = Object.keys(map).map((k) => map[k]);
  agents.sort((a, b) => {
    if (String(a.id) === root) return -1;
    if (String(b.id) === root) return 1;
    return String(a.id).localeCompare(String(b.id));
  });
  try {
    var p = window.homeagent.pet.syncAgents(agents, root);
    if (p && p.catch) p.catch(() => {});
  } catch (e) {}
  var seen = {};
  agents.forEach((a) => {
    var id = String(a.id);
    if (id === root) return;
    seen[id] = 1;
    var rs = String(a.state || "");
    if (_lastPetRuntimeStates[id] !== rs) {
      _lastPetRuntimeStates[id] = rs;
      petSetState(petRuntimeStateForAgent(a), id);
    }
  });
  Object.keys(_lastPetRuntimeStates).forEach((id) => {
    if (!seen[id]) delete _lastPetRuntimeStates[id];
  });
}

function endChatTurn() {
  state._chatLoadingSince = 0;
  if (!state.chatLoading) return;
  state.chatLoading = false;
  state.chatStage = "";
  if (state._turnWatchdog) {
    clearTimeout(state._turnWatchdog);
    state._turnWatchdog = null;
  }
  var btn = document.getElementById("chat-send-btn");
  if (btn) {
    btn.disabled = false;
    btn.textContent = __("发送", "Send");
  }
  var sb = document.getElementById("chat-stop-btn");
  if (sb) sb.style.display = "none";
  updateChatInputState();
  rerenderChatIfActive();
}

// 回合看门狗：POST 已超时且 SSE 迟迟无终帧时兕底收尾（连接不稳/事件丢失），
// 提示用户回复可能已生成、可刷新查看历史。避免回合永久卡在 loading。
function armTurnWatchdog() {
  if (state._turnWatchdog) clearTimeout(state._turnWatchdog);
  state._turnWatchdog = setTimeout(() => {
    state._turnWatchdog = null;
    if (state.chatLoading) {
      endChatTurn();
      toast(
        __(
          "长时间未收到回复，连接可能不稳定；回复可能已生成，可刷新连接后查看",
          "No reply for a long time; the reply may have been generated, reconnect to check",
        ),
        true,
      );
      petSetState("failed");
    }
  }, 120000);
}

async function sendChat() {
  if (!canInputChatAgent()) return;
  var inp = document.getElementById("chat-input");
  var btn = document.getElementById("chat-send-btn");
  var stopBtn = document.getElementById("chat-stop-btn");
  var text = inp.value.trim();
  // chatLoading 硬看门狗：任何异常路径导致卡死超过 150s 强制复位。
  if (
    state.chatLoading &&
    state._chatLoadingSince &&
    Date.now() - state._chatLoadingSince > 150000
  ) {
    endChatTurn();
  }
  if (!text || state.chatLoading) return;
  if (state.currentConn && state.currentConn.type === "cli") {
    toast(
      __(
        "设备网关连接不支持聊天",
        "Device gateway connection does not support chat",
      ),
      true,
    );
    return;
  }
  if (!canInputChatAgent()) {
    toast(
      __(
        "当前查看的 agent 只读；仅持有 webui 输入通道的 agent 可输入消息",
        "Read-only agent view; only the agent holding the webui input channel accepts input",
      ),
      true,
    );
    return;
  }
  state.chatStick = true;
  state.chatFinalIdx = -1;
  state.messages.push({ role: "user", content: text });
  inp.value = "";
  autoGrowChatInput(inp);
  rerenderChat();
  state.chatLoading = true;
  state._chatLoadingSince = Date.now();
  petSetState("running");
  state.chatStage = __("等待AI回复...", "Waiting for AI...");
  btn.disabled = true;
  btn.textContent = "";
  if (stopBtn) stopBtn.style.display = ""; // 生成期间可停止
  rerenderChat();
  try {
    // webui 连接：同步 POST 等完整回复（服务端 X-Trigger-Only 也返回 response；SSE 公网不稳时靠同步兜底）
    var isWebui = !state.currentConn || state.currentConn.type !== "cli";
    var r = null;
    // 唯一消息 ID：服务端据此去重（断线重放/超时重试不再重复处理）
    var cid = clientMsgId();
    lastClientMsgId = cid;
    try {
      r = await api("/chat", {
        method: "POST",
        body: JSON.stringify({
          message: text,
          client_msg_id: cid,
          async: true,
        }),
        timeout: 600000,
      });
    } catch (e) {
      // 同步超时/失败：不阻塞 UI，等 SSE 兜底；若 SSE 也无响应则报错。
      // 明确提示"可能已发送"，避免用户在超时后重复点击导致服务端收到多条相同消息
      console.warn("[sendChat] trigger failed: " + e.message);
      toast(
        __(
          "已发出，AI 正在处理（复杂任务可能要一两分钟）。请等待回复，不要重复发送。",
          "Sent — the AI is working (complex tasks may take a minute or two). Please wait; do not resend.",
        ),
        false,
      );
      r = null;
    }
    state.chatStage = __("AI 回复中...", "AI replying...");
    var last = state.messages[state.messages.length - 1];
    // 无论 webui/cli：同步 POST 拿到完整回复就直接填充（SSE 公网不稳靠此兜底）
    if (r && r.response) {
      if (last && last.role === "assistant" && last._streaming) {
        last.content = r.response || __("(无响应)", "(no response)");
        last._grow = true;
        if (!last.reasoning_content)
          last.reasoning_content = r.reasoning_content || "";
        last._final = true;
        delete last._streaming;
      } else {
        state.messages.push({
          role: "assistant",
          content: r.response || __("(无响应)", "(no response)"),
          reasoning_content: r.reasoning_content,
          tool_calls:
            last && last.role === "assistant" && last.tool_calls
              ? last.tool_calls
              : [],
          _final: true,
          _grow: true,
        });
      }
      state.chatFinalIdx = state.messages.length - 1;
    }
    rerenderChat();
  } catch (e) {
    state.messages.push({
      role: "assistant",
      content: __("错误: ", "Error: ") + e.message,
      _final: true,
    });
    rerenderChat();
    petSetState("failed");
    toast(__("请求失败: ", "Request failed: ") + e.message, true);
  } finally {
    if (r && r.response) {
      // 同步兜底已拿到完整回复：回合结束
      petSetState("waving");
      endChatTurn();
    } else {
      // 触发式受理（POST 超时/失败）：回合仍打开，等 SSE 流式渲染；
      // 由 agent_output final / reset 帧 / watchdog 收尾
      armTurnWatchdog();
    }
  }
}

// 停止生成 / 发送中断消息。核心拦截语义：有 LLM 在跑则取消当前请求并以
// [中断消息] 重启轮次；无则在跑则作为普通消息处理。
async function interruptChat() {
  if (!canInputChatAgent()) return;
  try {
    await api("/chat/interrupt", {
      method: "POST",
      body: JSON.stringify({}),
    });
    petSetState("idle");
    toast(__("已发送中断信号", "Interrupt signal sent"));
  } catch (e) {
    toast(__("中断失败: ", "Interrupt failed: ") + e.message, true);
  }
}

// ===== 知识库：左分类树 | 右搜索/结果（对齐 WebUI d66d32eb/566492c1）=====
// 数据来自 /knowledge/tree（只读树接口）与 /knowledge（搜索/增删）。
// 当前分类存 state，搜索时自动带上 —— 先定位分类再检索这个用法只需点两下，
// 不必手打分类路径。
var _knowCat = "";
var _knowCollapsed = {};

function knowEsc(v) {
  return escHtml(v == null ? "" : v);
}

async function refreshKnowledgeCount() {
  try {
    var d = await api("/knowledge");
    var el = document.getElementById("know-count");
    if (el && d && d.names) el.textContent = d.names.length;
    // 稠密路（多模态）状态提示
    var hint = document.getElementById("know-media-hint");
    if (hint && d && d.dense) {
      if (d.dense.enabled) {
        hint.textContent =
          __("多模态已就绪 ", "Multimodal ready ") +
          (d.dense.ready || 0) +
          "/" +
          ((d.dense.ready || 0) + (d.dense.stale || 0));
      } else {
        hint.textContent = __(
          "未接入多模态：图片只记录不参与召回",
          "Multimodal off: images recorded but not searchable",
        );
      }
    }
  } catch (e) {
    /* 计数刷新失败不该打断用户操作 */
  }
}

function renderKnowledgeResults(views) {
  if (!views || !views.length) {
    return (
      '<p style="opacity:.7;font-size:12px">' +
      __("未找到相关知识", "No matching knowledge") +
      "</p>"
    );
  }
  var html = "";
  views.forEach((v) => {
    html +=
      '<div class="know-item" style="padding:6px 0;border-bottom:1px solid var(--border-color)">';
    html += '<div style="display:flex;gap:6px;align-items:baseline">';
    // ★ 名称可点开看完整正文（与分类树条目一致）。
    html +=
      '<strong class="know-result-name" onclick="openKnowledgeContent(' +
      JSON.stringify(v.name).replace(/"/g, "&quot;") +
      ')" title="' +
      knowEsc(v.name) +
      '">' +
      knowEsc(v.name) +
      "</strong>";
    if (v.size) {
      html += '<span style="font-size:10px;opacity:.6">' + v.size + " B</span>";
    }
    html +=
      '<button class="btn btn-sm" style="font-size:10px" onclick="deleteKnowledge(' +
      JSON.stringify(v.name).replace(/"/g, "&quot;") +
      ')">' +
      __("删除", "Delete") +
      "</button>";
    html += "</div>";
    if (v.media && v.media.length) {
      html += '<div style="font-size:10px;opacity:.7;margin-top:2px">';
      v.media.forEach((m) => {
        var kind = m.kind || "file";
        html +=
          '<span style="margin-right:6px">[' +
          knowEsc(kind) +
          "] " +
          knowEsc(m.digest.slice(0, 8)) +
          "…</span>";
      });
      html += "</div>";
    }
    if (v.preview) {
      // 预览区同样可点开看全文
      html +=
        '<div class="know-result-preview" onclick="openKnowledgeContent(' +
        JSON.stringify(v.name).replace(/"/g, "&quot;") +
        ')">' +
        knowEsc(v.preview) +
        "</div>";
    }
    html += "</div>";
  });
  return html;
}

function toggleKnowCat(path) {
  if (_knowCollapsed[path]) delete _knowCollapsed[path];
  else _knowCollapsed[path] = true;
  // 只重画树，不重新拉数据
  var box = document.getElementById("know-tree");
  if (box && box.__tree) box.innerHTML = renderKnowTree(box.__tree, 0);
}

// renderKnowTree：分类可折叠展开，条目可点开看正文。
function renderKnowTree(node, depth) {
  var html = "";
  // 本节点的条目：点开看正文
  (node.items || []).forEach((it) => {
    html +=
      '<div class="know-item" style="padding-left:' +
      (depth * 12 + 16) +
      'px">' +
      '<span class="know-item-name" onclick="openKnowledgeContent(\'' +
      knowEsc(it.name).replace(/'/g, "&#39;") +
      '\')" title="' +
      knowEsc(it.name) +
      '">' +
      knowEsc(it.name.split("/").pop()) +
      "</span>" +
      (it.size ? '<span class="know-item-size">' + it.size + "B</span>" : "") +
      (it.media && it.media.length
        ? '<span class="know-item-media">[' +
          it.media.length +
          __(" 媒体", " media") +
          "]</span>"
        : "") +
      "</div>";
  });
  // 子分类：可折叠
  (node.children || []).forEach((c) => {
    var isCur = _knowCat === c.path;
    var folded = !!_knowCollapsed[c.path];
    var hasKids =
      (c.children && c.children.length) || (c.items && c.items.length);
    html +=
      '<div class="know-cat' +
      (isCur ? " on" : "") +
      '" style="padding-left:' +
      depth * 12 +
      'px">' +
      '<span class="know-cat-caret" onclick="toggleKnowCat(\'' +
      knowEsc(c.path).replace(/'/g, "&#39;") +
      "')\">" +
      (hasKids ? (folded ? "▸" : "▾") : "·") +
      "</span>" +
      '<span class="know-cat-name" onclick="selectKnowledgeCategory(\'' +
      knowEsc(c.path).replace(/'/g, "&#39;") +
      "')\">" +
      knowEsc(c.name) +
      "</span>" +
      '<span class="know-cat-count">' +
      c.item_count +
      "/" +
      c.total_count +
      "</span>" +
      "</div>";
    if (!folded) html += renderKnowTree(c, depth + 1);
  });
  return html;
}

// openKnowledgeContent：点条目 → 弹框显示完整正文（读盘上的 content.md）。
async function openKnowledgeContent(name) {
  var ov = document.createElement("div");
  ov.className = "confirm-overlay";
  ov.id = "know-content-overlay";
  ov.style.display = "flex";
  ov.innerHTML =
    '<div class="confirm-box know-content-box">' +
    '<div class="know-content-head">' +
    "<h3>" +
    escHtml(name) +
    "</h3>" +
    '<button class="btn btn-sm btn-ghost" onclick="closeKnowledgeContent()">' +
    escHtml(__("关闭", "Close")) +
    "</button>" +
    "</div>" +
    '<div class="know-content-body" id="know-content-body">' +
    '<div class="ha-dots-panel"><span class="ha-dots"><i></i><i></i><i></i></span></div>' +
    "</div></div>";
  document.body.appendChild(ov);
  ov.addEventListener("click", (e) => {
    if (e.target === ov) closeKnowledgeContent();
  });
  var body = document.getElementById("know-content-body");
  try {
    var d = await api("/knowledge/content?name=" + encodeURIComponent(name));
    body.innerHTML =
      '<div class="know-content-md">' + renderMd(d.content || "") + "</div>";
  } catch (e) {
    body.innerHTML =
      '<p style="color:var(--error)">' +
      escHtml(__("读取失败: ", "Read failed: ") + e.message) +
      "</p>";
  }
}

function closeKnowledgeContent() {
  var ov = document.getElementById("know-content-overlay");
  if (ov) ov.remove();
}

async function loadKnowledgeTree() {
  var box = document.getElementById("know-tree");
  if (!box) return;
  box.innerHTML =
    '<div class="ha-dots-panel"><span class="ha-dots"><i></i><i></i><i></i></span></div>';
  try {
    var d = await api("/knowledge/tree?items=1");
    if (!d || !d.tree) {
      box.innerHTML =
        '<p style="opacity:.6;font-size:11px">' +
        __("暂无分类", "No categories yet") +
        "</p>";
      return;
    }
    box.__tree = d.tree;
    box.innerHTML = renderKnowTree(d.tree, 0);
  } catch (e) {
    box.innerHTML =
      '<p style="color:#fca5a5;font-size:11px">' +
      __("加载分类失败: ", "Load categories failed: ") +
      knowEsc(e.message) +
      "</p>";
  }
}

function selectKnowledgeCategory(path) {
  _knowCat = path || "";
  var lbl = document.getElementById("know-cat-scope");
  if (lbl) {
    lbl.textContent = _knowCat
      ? __("范围：", "scope: ") + _knowCat
      : __("范围：全库", "scope: all");
  }
  loadKnowledgeTree();
  // 立刻按新范围搜一次，省一次点击
  var q = document.getElementById("know-query")?.value;
  if (q) searchKnowledgeChat();
}

function clearKnowledgeCategory() {
  selectKnowledgeCategory("");
}

async function searchKnowledgeChat() {
  var q = document.getElementById("know-query")?.value;
  var cat = _knowCat || "";
  var r = document.getElementById("know-result-chat");
  if (!r) return;
  if (!q) {
    r.innerHTML =
      '<p style="opacity:.7;font-size:12px">' +
      __("请输入查询关键词", "Enter a keyword") +
      "</p>";
    return;
  }
  r.innerHTML =
    '<div class="ha-dots-panel"><span class="ha-dots"><i></i><i></i><i></i></span></div>';
  try {
    var url = "/knowledge?q=" + encodeURIComponent(q);
    if (cat) url += "&category=" + encodeURIComponent(cat);
    var data = await api(url);
    r.innerHTML = renderKnowledgeResults(data && data.results);
  } catch (e) {
    r.innerHTML =
      '<p style="color:#fca5a5">' +
      __("搜索失败: ", "Search failed: ") +
      knowEsc(e.message) +
      "</p>";
  }
}

async function deleteKnowledge(name) {
  if (
    !confirm(
      __("确定删除知识「", 'Delete knowledge "') +
        name +
        __("」？此操作不可撤销。", '"? This cannot be undone.'),
    )
  ) {
    return;
  }
  try {
    await api("/knowledge?name=" + encodeURIComponent(name), {
      method: "DELETE",
    });
    toast(__("知识「", 'Knowledge "') + name + __("」已删除", '" deleted'));
    refreshKnowledgeCount();
    searchKnowledgeChat();
    loadKnowledgeTree();
  } catch (e) {
    toast(__("删除失败: ", "Delete failed: ") + e.message, true);
  }
}

// openKnowledgeAdd：点「+」弹出添加知识的玻璃弹框。
// 表单（名称/内容/媒体）只在弹框里出现，面板上只留一个悬浮 + 按钮。
function openKnowledgeAdd() {
  if (document.getElementById("know-add-overlay")) return;
  var ov = document.createElement("div");
  ov.className = "confirm-overlay";
  ov.id = "know-add-overlay";
  ov.style.display = "flex";
  ov.innerHTML =
    '<div class="confirm-box know-add-box">' +
    "<h3>" +
    escHtml(__("添加知识", "Add knowledge")) +
    "</h3>" +
    '<input id="know-name" placeholder="' +
    escHtml(__("知识名称", "Knowledge name")) +
    '">' +
    '<textarea id="know-content" rows="6" placeholder="' +
    escHtml(__("内容", "Content")) +
    '"></textarea>' +
    '<input type="file" id="know-media" multiple accept="image/*,audio/*,video/*,.md,.txt">' +
    '<div class="confirm-actions">' +
    '<button class="btn btn-ghost btn-sm" onclick="closeKnowledgeAdd()">' +
    escHtml(__("取消", "Cancel")) +
    "</button>" +
    '<button class="btn btn-primary btn-sm" onclick="createKnowledgeChat()">' +
    escHtml(__("创建", "Create")) +
    "</button>" +
    "</div></div>";
  document.body.appendChild(ov);
  // 点遮罩空白处关闭
  ov.addEventListener("click", (e) => {
    if (e.target === ov) closeKnowledgeAdd();
  });
  var ni = document.getElementById("know-name");
  if (ni) ni.focus();
}

function closeKnowledgeAdd() {
  var ov = document.getElementById("know-add-overlay");
  if (ov) ov.remove();
}

async function createKnowledgeChat() {
  var name = document.getElementById("know-name")?.value;
  var content = document.getElementById("know-content")?.value;
  var fileInput = document.getElementById("know-media");
  var files = fileInput && fileInput.files ? fileInput.files : null;
  if (!name) {
    toast(__("名称不能为空", "Name is required"), true);
    return;
  }
  if ((!content || !content.trim()) && (!files || !files.length)) {
    toast(__("内容与媒体至少要有一项", "Content or media is required"), true);
    return;
  }
  try {
    var r;
    if (files && files.length) {
      // 有文件走 multipart：服务端按探测到的真实类型分流，
      // 图片/音视频入媒体库并按 digest 挂到条目上，文本存正文。
      var fd = new FormData();
      fd.append("name", name);
      if (content) fd.append("content", content);
      for (var i = 0; i < files.length; i++) fd.append("file", files[i]);
      r = await api("/knowledge", { method: "POST", body: fd });
    } else {
      r = await api("/knowledge", {
        method: "POST",
        body: JSON.stringify({ name: name, content: content }),
      });
    }
    closeKnowledgeAdd();
    var msg = __("知识「", 'Knowledge "') + name + __("」已创建", '" created');
    if (r && r.media)
      msg += __("，含 ", " with ") + r.media + __(" 个媒体", " media item(s)");
    if (r && r.rejected && r.rejected.length) {
      msg += __("；", "; ") + r.rejected.length + __(" 项被跳过", " skipped");
    }
    toast(msg);
    refreshKnowledgeCount();
    loadKnowledgeTree();
    if (document.getElementById("know-query")?.value) searchKnowledgeChat();
  } catch (e) {
    toast(__("创建失败: ", "Create failed: ") + e.message, true);
  }
}

function switchChatPanel(tab, el) {
  var panels = {
    chat: document.getElementById("chat-panel-chat"),
    starmap: document.getElementById("chat-panel-starmap"),
    terminal: document.getElementById("chat-panel-terminal"),
    cmd: document.getElementById("chat-panel-cmd"),
    memory: document.getElementById("chat-panel-memory"),
    context: document.getElementById("chat-panel-context"),
    knowledge: document.getElementById("chat-panel-knowledge"),
  };
  Object.keys(panels).forEach((k) => {
    var p = panels[k];
    if (p) p.classList.toggle("active", k === tab);
  });
  if (el) {
    var parent = el.parentElement;
    if (parent) {
      Array.from(parent.children).forEach((ch) => {
        ch.classList.remove("active");
      });
      el.classList.add("active");
    }
  }
  if (tab === "starmap") {
    renderChatStarmap();
    onStarmapResize();
    // 星图面板激活：若动画未在跑则启动
    if (!starmapRaf) {
      starmapLastFrame = 0;
      starmapAnimate();
    }
  }
  // 命令页现在是双栏（命令历史 + 终端会话），两个列表要一起刷。
  // 「终端」「运行中命令」两个页签已合并（对齐 WebUI d66d32eb）。
  if (tab === "cmd") {
    renderCmdHistory();
    renderTerminals();
  }
  // 切到知识面板时拉实时计数：面板里的数字来自 state.kernel 快照，
  // 而知识条目会经工具/上传增删，快照不会自己变（创建后仍显示 "-"）。
  if (tab === "knowledge") {
    refreshKnowledgeCount();
    var lbl = document.getElementById("know-cat-scope");
    if (lbl && !lbl.textContent) {
      lbl.textContent = _knowCat
        ? __("范围：", "scope: ") + _knowCat
        : __("范围：全库", "scope: all");
    }
    loadKnowledgeTree();
  }
}

// 首屏分段加载条数：只拉最新 N 条，向上滚动触顶时再拉更早的。
var CHAT_PAGE_SIZE = 40;

async function loadChatHistory(after) {
  var epoch = state._chatHistoryEpoch || 0;
  var agent = activeChatAgent();
  try {
    var data = await api(
      "/chat/history?limit=" +
        CHAT_PAGE_SIZE +
        "&agent=" +
        encodeURIComponent(agent),
    );
    if (epoch !== (state._chatHistoryEpoch || 0) || agent !== activeChatAgent())
      return;
    if (data && data.messages) {
      state.messages = data.messages;
      state.chatOffset = typeof data.offset === "number" ? data.offset : 0;
      state.chatTotal =
        typeof data.total === "number" ? data.total : data.messages.length;
      state.chatHasMore = !!data.has_more;
      // ★ 建立增量游标：后续轮询只拉 seq > chatLastSeq 的增量，
      //   不再每 3s 整页重拉（整页重拉会白白重建 DOM，也是旧实现
      //   「一闪一闪」的来源）。
      state.chatLastSeq = historyLastSeq(data);
      if (window.homeagent && window.homeagent.log)
        window.homeagent.log(
          "history: loaded " +
            data.messages.length +
            "/" +
            state.chatTotal +
            (state.chatHasMore ? " (has more)" : "") +
            " lastSeq=" +
            state.chatLastSeq,
        );
    } else if (window.homeagent && window.homeagent.log) {
      window.homeagent.log("history: no messages field");
    }
  } catch (e) {
    if (window.homeagent && window.homeagent.log)
      window.homeagent.log("history: error " + e.message);
  }
  if (typeof after === "function") after();
}

// loadOlderChat 向上翻页：拉 offset 之前的一页，前置到 messages 头部。
// 保持滚动位置补偿，避免视口跳动。
var _loadingOlder = false;
async function loadOlderChat() {
  if (_loadingOlder || !state.chatHasMore) return;
  _loadingOlder = true;
  var msgsEl = document.getElementById("chat-msgs");
  var prevH = msgsEl ? msgsEl.scrollHeight : 0;
  var prevTop = msgsEl ? msgsEl.scrollTop : 0;
  try {
    var before = state.chatOffset || 0;
    var epoch = state._chatHistoryEpoch || 0;
    var agent = activeChatAgent();
    if (before <= 0) {
      state.chatHasMore = false;
      return;
    }
    var data = await api(
      "/chat/history?limit=" +
        CHAT_PAGE_SIZE +
        "&before=" +
        before +
        "&agent=" +
        encodeURIComponent(agent),
    );
    if (epoch !== (state._chatHistoryEpoch || 0) || agent !== activeChatAgent())
      return;
    if (data && data.messages && data.messages.length) {
      state.messages = data.messages.concat(state.messages);
      state.chatOffset = typeof data.offset === "number" ? data.offset : 0;
      state.chatHasMore = !!data.has_more;
      state.chatStick = false;
      rerenderChatIfActive();
      if (msgsEl) {
        msgsEl.scrollTop = prevTop + (msgsEl.scrollHeight - prevH);
      }
      if (window.homeagent && window.homeagent.log)
        window.homeagent.log(
          "history: older " +
            data.messages.length +
            " (offset=" +
            state.chatOffset +
            ")",
        );
    } else {
      state.chatHasMore = false;
    }
  } catch (e) {
  } finally {
    _loadingOlder = false;
  }
}

// ===== 历史增量对账（对齐 WebUI：applyServerMessages / pollChatIncremental）=====
//
// ## 为什么必须走这条路（而不是只靠 SSE 拼）
//
// 服务端才是**工具卡事实的权威持有者**：webui 插件在 on_toolcall 阶段建卡
// （status="running"，带 call_id），在 after_toolcall 阶段按 call_id 回填
// result 与终态，并维护 ChatMsg.Blocks（正文段与工具调用**按时序**交替）。
//
// 而 SSE 的 stage 帧只带 {phase, tool}，**不带** call_id / args / result。
// 所以客户端不可能靠自己把工具卡「收尾」—— 它必须从 /chat/history 取服务端
// 已回填的那份。这正是 WebUI 的做法（见 internal/plugins/webui/handler_chat.go
// 的 on_toolcall / after_toolcall 两个 RegisterStage）。
//
// 历史包袱：GUI 的 SSE 分发里还留着 `tool_call` 分支，但那个事件在 5f74271c
// 重构后**全仓已无发布者**（webui 的 subTypes 里也删了），所以它永远不触发；
// 工具卡要么永远停在「调用中」，要么根本不出。这是「工具卡不收尾」的真因。
//
// ## 做法
//
//   GET /chat/history?after=<last_seq>   只拿新增（不漏、不重复）
//   GET /chat/history?limit=1            探一次尾部（结果回填是**原地修改**，
//                                        不产生新 seq，只靠 after 拿不到）
//   按 seq 对账合并进 state.messages，视图走 applyIncrementalChatRender
//
// 合并规则里最关键的一条：**本地正在流式的消息（_streaming）不能被服务端版本
// 整体替换**。服务端只在 output 阶段才把正文落库，轮询拿到的往往还是空正文/
// 旧正文，一替换就把 SSE 已累积的流式正文抹掉 —— 表现就是「跑完才一次性显示」。
// （对齐 WebUI ada07f05）

// historyLastSeq / applyServerMessages 是对账模块的薄包装。
//
// ★ 真正的合并语义在 renderer/chat-reconcile.js（UMD 模块）—— 那里能
//   被 node 判据直接 require 并按输入/输出断言，而内联在 app.js 时判据
//   只能读源码文本。这里只负责：换掉 state.messages 的引用、触发重渲。
function historyLastSeq(data) {
  return ChatReconcile.nextCursor(data);
}

function applyServerMessages(list, tailOnly) {
  var r = ChatReconcile.reconcile(state.messages, list, {
    tailOnly: !!tailOnly,
  });
  if (r.lastSeq > (state.chatLastSeq || 0)) state.chatLastSeq = r.lastSeq;
  if (r.changed) rerenderChatIfActive();
  return r.changed;
}

// pollChatIncremental 轮询「自上次以来新增了什么」+ 探一次尾部。
//
// 尾部探测不可省：工具结果回填与正文落库都是**原地改**同一条 seq 的消息，
// 只靠 after 游标拿不到这些变化 —— 而那正是「工具卡收尾」的唯一来源。
function pollChatIncremental() {
  var after = state.chatLastSeq || 0;
  var agent = activeChatAgent();
  var epoch = state._chatHistoryEpoch || 0;
  var q = "&agent=" + encodeURIComponent(agent);
  function stale() {
    return (
      epoch !== (state._chatHistoryEpoch || 0) || agent !== activeChatAgent()
    );
  }
  if (!after) {
    // 还没建立游标（首次 / 本地为空）：退回一次性全量加载。
    return loadChatHistory(() => {
      if (!stale()) rerenderChatIfActive();
    });
  }
  return api("/chat/history?after=" + after + q)
    .then((data) => {
      if (!data || stale()) return;
      state.chatLastSeq = historyLastSeq(data) || after;
      applyServerMessages(data.messages || [], false);
      return api("/chat/history?limit=1" + q);
    })
    .then((tail) => {
      if (tail && !stale() && tail.messages && tail.messages.length) {
        applyServerMessages(tail.messages.slice(-1), true);
      }
    });
}

// syncChatFromHistory 是轮询入口（定时器与若干调用点都用这个名字）。
// WebUI 的 _syncingChat 防重入：避免 3s 轮询与 SSE after_output 同时发两轮请求。
var _syncingChat = false;
function syncChatFromHistory() {
  if (_syncingChat) return Promise.resolve();
  _syncingChat = true;
  return pollChatIncremental()
    .catch(() => {})
    .then(() => {
      _syncingChat = false;
    });
}

async function loadTerminals() {
  try {
    var data = await api("/terminals");
    if (data && data.terminals) state.terminals = data.terminals;
    // 拉过一次就置位：用来区分「还没拉」与「真的没有会话」——
    // 两者在界面上长一样（都是“暂无”），而前者应该转三点动画。
    state.terminalsLoaded = true;
  } catch (e) {
    // 失败也置位：否则永远停在加载动画上（比显示空列表更误导）。
    state.terminalsLoaded = true;
  }
}

async function loadCmdHistory() {
  try {
    var data = await api("/cmd/history");
    if (data && data.history) state.cmdHistory = data.history;
  } catch (e) {}
}

// toggleSecretVisibility 只切换 input.type（纯客户端显隐，不额外请求后端）。
function toggleSecretVisibility(id) {
  var el = document.getElementById(id);
  if (!el) return;
  var hidden = el.type === "password";
  el.type = hidden ? "text" : "password";
  var btn = el.parentElement ? el.parentElement.querySelector("button") : null;
  if (btn) btn.textContent = hidden ? __("隐藏", "Hide") : __("显示", "Show");
}

// cleanTerminalText 去除 ANSI/OSC 控制序列与不可打印控制字符（与 WebUI 同一实现，纯模块便于判据）。
function cleanTerminalText(s) {
  if (window.TerminalText && TerminalText.cleanTerminalText)
    return TerminalText.cleanTerminalText(s);
  if (!s) return "";
  return String(s)
    .replace(/\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)/g, "")
    .replace(/\x1b\[[0-?]*[ -/]*[@-~]/g, "")
    .replace(/\x1b[@-_]/g, "")
    .replace(/\r\n/g, "\n")
    .replace(/\r/g, "")
    .replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/g, "")
    .replace(/[\u200b\u200c\u200d\ufeff]/g, "");
}

function appendTermBuf(el, text) {
  if (!text) return;
  el.textContent += cleanTerminalText(text);
  if (el.textContent.length > 262144) {
    el.textContent = el.textContent.slice(el.textContent.length - 262144);
  }
  el.scrollTop = el.scrollHeight;
}

function renderTerminals() {
  var r = document.getElementById("term-list");
  var cnt = document.getElementById("term-count-badge");
  if (!r) return;
  var list = state.terminals || [];
  if (cnt) cnt.textContent = list.length;
  if (list.length === 0) {
    // ★ 区分「首次还在拉」与「确实没有」：
    //   两者旧实现都直接写“暂无终端会话”，于是首屏那几百毫秒里
    //   用户看到的是“你没有终端”，而不是“正在读”。
    r.innerHTML = state.terminalsLoaded
      ? '<p class="muted";padding:8px;text-align:center;font-size:13px">' +
        __("暂无终端会话", "No terminal sessions") +
        "</p>"
      : '<div class="ha-dots-panel"><span class="ha-dots"><i></i><i></i><i></i></span></div>';
    return;
  }
  var html = "";
  // 按 agent 分组（对齐 WebUI d66d32eb）：同一内核主/子 agent 并发时，
  // 不分组会看不出哪条会话属于哪个 agent。
  var _lastTermAgent = null;
  list.forEach((t, i) => {
    var ag = t.agent_id || "";
    if (ag !== _lastTermAgent) {
      _lastTermAgent = ag;
      html +=
        '<div class="cmd-agent-head">' +
        escHtml(ag || __("未归属", "unassigned")) +
        "</div>";
    }
    var detailId = "term-detail-" + i;
    var scr = (state.termScreens && state.termScreens[t.id]) || null;
    var running = scr ? scr.running : !!t.running;
    var fullOut = scr ? scr.output : t.output || "";
    if (fullOut) {
      fullOut = escHtml(cleanTerminalText(fullOut));
    } else {
      fullOut =
        '<span style="color:#5c6672">' +
        __("[终端暂无输出]", "[No terminal output]") +
        "</span>";
    }
    html +=
      '<div style="border:1px solid var(--border-color);border-radius:6px;margin-bottom:4px;font-size:13px">';
    html +=
      '<div style="display:flex;align-items:center;gap:6px;padding:6px 8px;cursor:pointer;background:var(--bg-hover)" onclick="var d=document.getElementById(\'' +
      detailId +
      "');d.style.display=d.style.display==='none'?'block':'none'\">";
    html +=
      '<span style="font-family:monospace;font-size:12px;flex:1">' +
      escHtml(t.id || "-") +
      "</span>";
    html +=
      '<span style="flex:1;color:var(--text-muted);overflow:hidden;text-overflow:ellipsis;white-space:nowrap">' +
      escHtml(t.command || "") +
      "</span>";
    html +=
      '<span class="badge ' +
      (running ? "badge-green" : "badge-red") +
      '">' +
      (running ? __("运行中", "Running") : __("已关闭", "Closed")) +
      "</span>";
    html +=
      '<span class="muted small">' + escHtml(t.created_at || "") + "</span>";
    html += "</div>";
    html +=
      '<div id="' +
      detailId +
      '" style="display:none;padding:8px;border-top:1px solid var(--border-color);background:var(--bg-input)">';
    html += '<div class="term-screen">';
    html +=
      '<div class="term-head"><span class="term-dot' +
      (running ? "" : " stopped") +
      '" id="term-dot-' +
      escHtml(t.id) +
      '"></span><span style="font-weight:600">' +
      escHtml(t.id) +
      "</span><span>" +
      escHtml(t.command || "") +
      '</span><span class="grow"></span><span>' +
      escHtml(t.uptime || "") +
      "</span></div>";
    html +=
      '<pre class="term-buf" id="term-buf-' +
      escHtml(t.id) +
      '">' +
      fullOut +
      "</pre>";
    html += "</div></div></div>";
  });
  r.innerHTML = html;
}

function renderCmdHistory() {
  var r = document.getElementById("cmd-list");
  var cnt = document.getElementById("cmd-count-badge");
  if (!r) return;
  var running = (state.terminals || []).filter((t) => t.running);
  if (cnt) cnt.textContent = running.length;
  if (running.length === 0) {
    // 同 renderTerminals：首次还在拉时给三点，别直接说“没有”。
    r.innerHTML = state.terminalsLoaded
      ? '<p class="muted";padding:8px;text-align:center;font-size:13px">' +
        __("暂无运行中的命令", "No running commands") +
        "</p>"
      : '<div class="ha-dots-panel"><span class="ha-dots"><i></i><i></i><i></i></span></div>';
    return;
  }
  var html =
    '<table style="font-size:12px"><tr><th>' +
    __("命令", "Command") +
    "</th><th>" +
    __("状态", "Status") +
    "</th><th>" +
    __("运行时长", "Uptime") +
    "</th></tr>";
  running.forEach((t) => {
    var scr = (state.termScreens && state.termScreens[t.id]) || null;
    var out = cleanTerminalText(scr ? scr.output : t.output || "");
    html +=
      "<tr>" +
      '<td style="font-family:monospace;max-width:200px;overflow:hidden;text-overflow:ellipsis">' +
      escHtml(t.command || t.id || "") +
      "</td>" +
      '<td><span class="badge badge-green">' +
      __("运行中", "Running") +
      "</span></td>" +
      '<td style="color:var(--text-muted);white-space:nowrap">' +
      escHtml(t.uptime || "-") +
      "</td>" +
      "</tr>";
    if (out) {
      html +=
        '<tr><td colspan="3" style="padding:0"><pre style="margin:0;padding:4px 8px;max-height:120px;overflow:auto;background:var(--bg-input);border-radius:4px;font-size:12px;color:var(--text-secondary)">' +
        escHtml(out.substring(0, 2000)) +
        "</pre></td></tr>";
    }
  });
  html += "</table>";
  r.innerHTML = html;
}

// ===== Plugins =====
function renderPlugins() {
  var k = state.kernel;
  var plugins = k?.plugins || [];
  var tools = k?.tools || [];
  var installed = state.installedPlugins || [];
  var html =
    '<div class="card"><h2>' +
    __("安装插件", "Install Plugin") +
    "</h2>" +
    '<div class="row-gap8-mb8">' +
    '<input id="plugin-url" placeholder=".hmap ' +
    __("包下载 URL", "Package URL") +
    '" class="grow" onkeydown="if(event.key==\'Enter\')installPlugin()">' +
    '<button class="btn btn-primary" onclick="installPlugin()">' +
    __("安装", "Install") +
    "</button></div>" +
    '<div><input type="file" id="plugin-file" accept=".hmap" style="display:inline;width:auto" onchange="installPluginFile(this.files[0])">' +
    '<label for="plugin-file" class="btn btn-ghost" style="cursor:pointer">' +
    __("选择 .hmap 文件上传", "Upload .hmap file") +
    "</label></div></div>";
  var installedNames = (state.installedPlugins || []).map((p) => p.name);
  var disabledNames = {};
  (state.disabledPlugins || []).forEach((d) => {
    disabledNames[d.name] = d;
  });
  html +=
    '<div class="card"><h2>' +
    __("已加载插件", "Loaded Plugins") +
    " (" +
    plugins.length +
    ")</h2>";
  if (plugins.length === 0 && (state.disabledPlugins || []).length === 0) {
    html +=
      '<div class="empty-state"><p>' +
      __("暂无已加载插件", "No loaded plugins") +
      "</p></div>";
  } else {
    html +=
      "<table><tr><th>" +
      __("名称", "Name") +
      "</th><th>" +
      __("状态", "Status") +
      "</th><th>" +
      __("操作", "Actions") +
      "</th></tr>";
    var allNames = {};
    plugins.forEach((p) => {
      allNames[p.name] = true;
    });
    (state.disabledPlugins || []).forEach((d) => {
      allNames[d.name] = true;
    });
    Object.keys(allNames)
      .sort()
      .forEach((name) => {
        var loaded = plugins.some((p) => p.name === name);
        var isDisabled = !!disabledNames[name];
        var isExternal = installedNames.indexOf(name) >= 0;
        var statusHtml =
          loaded && !isDisabled
            ? '<span class="badge badge-green">' +
              __("已加载", "Loaded") +
              "</span>"
            : loaded && isDisabled
              ? '<span class="badge badge-yellow">' +
                __("运行中(禁用待生效)", "Running (disable pending)") +
                "</span>"
              : isDisabled
                ? '<span class="badge badge-red">' +
                  __("已禁用", "Disabled") +
                  "</span>"
                : '<span class="badge">' +
                  __("未加载", "Not Loaded") +
                  "</span>";
        var actionsHtml = "";
        // ★ 「配置」入口（对齐 WebUI）。
        //
        //   为何必须在这里：设置页侧栏已收窄为「外观 + 内核」，
        //   插件配置改由这里弹框编辑。没这个按钮，
        //   插件配置在界面上就彻底无法编辑了。
        //
        //   不限已加载/未加载：未加载插件也常需先配好参数再启用。
        if (!isDisabled || loaded) {
          actionsHtml +=
            '<button class="btn btn-sm" onclick="openPluginConfig(' +
            JSON.stringify(name).replace(/"/g, "&quot;") +
            ')" class="mr-4">' +
            __("配置", "Configure") +
            "</button>";
        }
        if (loaded && !isDisabled) {
          actionsHtml +=
            '<button class="btn btn-sm btn-warning" onclick="disablePlugin(\'' +
            escHtml(name) +
            '\')" class="mr-4">' +
            __("禁用", "Disable") +
            "</button>";
        }
        if (isDisabled) {
          actionsHtml +=
            '<button class="btn btn-sm btn-primary" onclick="enablePlugin(\'' +
            escHtml(name) +
            '\')" class="mr-4">' +
            __("启用", "Enable") +
            "</button>";
        }
        if (loaded && isExternal) {
          actionsHtml +=
            '<button class="btn btn-sm btn-danger" onclick="removePlugin(\'' +
            escHtml(name) +
            "')\">" +
            __("卸载", "Unload") +
            "</button>";
        } else if (loaded) {
          actionsHtml +=
            '<span class="badge badge-blue">' +
            __("内置", "Built-in") +
            "</span>";
        }
        html +=
          "<tr><td>" +
          escHtml(name) +
          "</td>" +
          "<td>" +
          statusHtml +
          "</td>" +
          "<td>" +
          actionsHtml +
          "</td></tr>";
      });
    html += "</table>";
  }
  html += "</div>";
  if (installed.length > 0) {
    html +=
      '<div class="card"><h2>' +
      __("已安装外部插件", "Installed Plugins") +
      " (" +
      installed.length +
      ")</h2>" +
      "<table><tr><th>" +
      __("名称", "Name") +
      "</th><th>" +
      __("版本", "Version") +
      "</th><th>" +
      __("描述", "Description") +
      "</th><th>" +
      __("操作", "Actions") +
      "</th></tr>";
    installed.forEach((p) => {
      html +=
        "<tr><td>" +
        escHtml(p.name) +
        "</td>" +
        "<td>" +
        escHtml(p.version || "-") +
        "</td>" +
        "<td>" +
        escHtml((p.description || "").substring(0, 50)) +
        "</td>" +
        '<td><button class="btn btn-sm btn-ghost" onclick="showPluginInfo(\'' +
        escHtml(p.name) +
        "')\">" +
        __("详情", "Details") +
        "</button> " +
        '<button class="btn btn-sm btn-danger" onclick="removePlugin(\'' +
        escHtml(p.name) +
        "')\">" +
        __("卸载", "Unload") +
        "</button></td></tr>";
    });
    html += "</table></div>";
  }
  if (state.pluginInfo) {
    html +=
      '<div class="card"><h2>' +
      __("插件详情", "Plugin Details") +
      ": " +
      escHtml(state.pluginInfo.name) +
      "</h2>" +
      "<pre>" +
      escHtml(JSON.stringify(state.pluginInfo, null, 2)) +
      "</pre>" +
      '<button class="btn btn-ghost" onclick="closePluginInfo()">' +
      __("关闭", "Close") +
      "</button></div>";
  }
  if (tools.length > 0) {
    html +=
      '<div class="card"><h2>' +
      __("已注册工具", "Registered Tools") +
      " (" +
      tools.length +
      ")</h2>" +
      '<div class="row-tags">';
    tools.forEach((t) => {
      html +=
        '<span class="tool-badge" title="' +
        escHtml(t.description || "") +
        '">' +
        escHtml(t.name) +
        "</span>";
    });
    html += "</div></div>";
  }
  // ★ 系统操作：一张卡、两行「说明 + 按钮」，健康检查结果直接落在同一张卡下方。
  //
  // 原来拆成两张卡：上面「系统操作」两个按钮，下面「健康检查」写着
  // "点击上方按钮运行" —— 用户得把两处对应起来才明白；而且那句提示还带
  // 一个语法写错的 style（`<p class="muted";font-size:13px>`，分号跑到属性外）。
  // 重载插件那句按钮还写了两遍 class 属性（后者无效）。
  html +=
    '<div class="card"><h2>' +
    __("系统操作", "System Operations") +
    "</h2>" +
    '<div class="sysop-list">' +
    '<div class="sysop-row">' +
    '<div class="sysop-info">' +
    '<div class="sysop-title">' +
    __("重载插件", "Reload Plugins") +
    "</div>" +
    '<div class="sysop-desc">' +
    __(
      "重新加载插件定义与工具。安装 / 卸载插件后需要点一次。",
      "Reload plugin definitions and tools. Needed after installing or removing a plugin.",
    ) +
    "</div></div>" +
    '<button class="btn" onclick="reloadPlugins()">' +
    __("重载", "Reload") +
    "</button>" +
    "</div>" +
    '<div class="sysop-row">' +
    '<div class="sysop-info">' +
    '<div class="sysop-title">' +
    __("健康检查", "Health Check") +
    "</div>" +
    '<div class="sysop-desc">' +
    __(
      "通过 Agent 运行 healthcheck 工具，逐项体检内核状态。",
      "Runs the healthcheck tool through the agent to inspect kernel state item by item.",
    ) +
    "</div></div>" +
    '<button class="btn" onclick="runHealthcheck()" id="health-run-btn">' +
    __("运行", "Run") +
    "</button>" +
    "</div>" +
    "</div>" +
    '<div id="health-panel" class="health-panel">' +
    (state.healthResult
      ? renderHealthResult(state.healthResult)
      : '<p class="muted small">' + __("尚未运行", "Not run yet") + "</p>") +
    "</div>" +
    "</div>";
  document.getElementById("view-plugins").innerHTML = html;
}

async function loadInstalledPlugins() {
  try {
    state.installedPlugins = await api("/plugins");
  } catch (e) {
    state.installedPlugins = [];
  }
}

async function installPlugin() {
  var inp = document.getElementById("plugin-url");
  var url = inp?.value.trim();
  if (!url) {
    toast(__("请输入插件包 URL", "Please enter plugin URL"), true);
    return;
  }
  try {
    var r = await api("/plugins", {
      method: "POST",
      body: JSON.stringify({ url: url }),
    });
    toast(
      __("安装结果: ", "Install result: ") + (r.status || JSON.stringify(r)),
    );
    if (r.action === "reload_required")
      toast(
        __(
          "已安装，请点击「重载插件」加载",
          'Installed, click "Reload Plugins" to load',
        ),
        false,
      );
    loadInstalledPlugins();
    renderPlugins();
  } catch (e) {
    toast(__("安装失败: ", "Install failed: ") + e.message, true);
  }
}

async function installPluginFile(file) {
  if (!file) return;
  try {
    var r = await fetch("/api/v1/plugins", {
      method: "POST",
      body: file,
      headers: { "Content-Type": "application/octet-stream" },
    });
    var data = await r.json();
    toast(
      __("上传安装: ", "Upload install: ") +
        (data.status || JSON.stringify(data)),
    );
    if (data.action === "reload_required")
      toast(
        __(
          "已安装，请点击「重载插件」加载",
          'Installed, click "Reload Plugins" to load',
        ),
        false,
      );
    loadInstalledPlugins();
    renderPlugins();
  } catch (e) {
    toast(__("上传失败: ", "Upload failed: ") + e.message, true);
  }
}

// ===== 插件配置弹框（对齐 WebUI 2026-12-06 的 openPluginConfig）=====
//
// 为什么要弹框而不是塞进设置页：
//   设置页侧栏原先每个插件一个页签，装十几个插件后就是一串插件名，
//   改内核超时得先在一堆插件名里找 core。插件的配置本来就该跟插件在一起。
//
// 渲染逻辑在 renderer/plugin-config.js（纯函数，判据可直接断言每种字段
// 类型渲染成什么控件）。这里只负责取数据、开弹框、保存。
var _pluginCfgMeta = {};

async function openPluginConfig(name) {
  var ov = document.createElement("div");
  ov.className = "confirm-overlay";
  ov.id = "plugin-cfg-overlay";
  ov.style.display = "flex";
  ov.innerHTML =
    '<div class="confirm-box plugin-cfg-box">' +
    '<div class="pcfg-head"><h3>' +
    escHtml(name) +
    '</h3><span class="pcfg-hint">' +
    __("插件配置", "Plugin settings") +
    "</span></div>" +
    '<div class="plugin-cfg-body"><div class="ha-dots-panel"><span class="ha-dots"><i></i><i></i><i></i></span></div></div>' +
    '<div class="confirm-actions">' +
    '<button class="btn btn-ghost btn-sm" onclick="closePluginConfig()">' +
    __("关闭", "Close") +
    "</button></div></div>";
  document.body.appendChild(ov);
  // 点遮罩空白处关闭（与其它弹框一致）
  ov.addEventListener("click", (e) => {
    if (e.target === ov) closePluginConfig();
  });

  var body = ov.querySelector(".plugin-cfg-body");
  try {
    // 按插件前缀拉：键形如 plugin.<name>.<key>
    var data = await api("/settings?prefix=plugin." + encodeURIComponent(name));
    var settings = (data && data.settings) || {};
    var meta = (data && data.meta) || {};
    _pluginCfgMeta = meta;
    state.pluginCfgWarnings = {};
    ((data && data.warnings) || []).forEach((w) => {
      if (w && w.key) state.pluginCfgWarnings[w.key] = w;
    });
    if (Object.keys(settings).length) {
      body.innerHTML = PluginConfigForm.buildBody({
        settings: settings,
        meta: meta,
        warnings: state.pluginCfgWarnings,
        t: __,
        esc: escHtml,
      });
    } else {
      body.innerHTML =
        '<p class="pcfg-empty">' +
        __("该插件没有可配置项", "This plugin has no settings") +
        "</p>";
    }
  } catch (e) {
    body.innerHTML =
      '<p class="pcfg-empty" style="color:var(--danger,#d1383d)">' +
      __("加载失败: ", "Load failed: ") +
      escHtml(e.message) +
      "</p>";
  }
}

function closePluginConfig() {
  var ov = document.getElementById("plugin-cfg-overlay");
  if (ov) ov.remove();
}

// savePluginConfig 保存弹框里的**单个**配置项。
//
// 为什么逐项保存而不是整表提交：插件配置项之间可能相互独立（qq 的 token
// 与 calendar 的路径毫无关系），整表提交会让一次校验失败阻塞全部修改。
// WebUI 也是逐项保存按钮。
async function savePluginConfig(key, force) {
  var el = document.getElementById(PluginConfigForm.fieldId(key));
  if (!el) return;
  // 掩码占位符不是值：未改动密钥时静默跳过（后端也会拒绝占位符）。
  if (PluginConfigForm.isSecretPlaceholderValue(el.value)) return;
  var m = _pluginCfgMeta[key] || {};
  var val;
  try {
    val = PluginConfigForm.readValue(el, m);
  } catch (e) {
    toast(__("取值失败: ", "Read failed: ") + e.message, true);
    return;
  }
  try {
    var payload = { key: key, value: val };
    if (force) payload.force = true;
    var r = await api("/settings", {
      method: "PUT",
      body: JSON.stringify(payload),
    });
    if (r && r.status === "confirm_required") {
      var msg = (r.warning && r.warning.message) || r.error || "配置不合规";
      if (
        await confirmDialog(
          __("配置校验失败 [ERROR]: ", "Config check failed [ERROR]: ") +
            msg +
            "\n\n" +
            __("仍要保存吗？", "Save anyway?"),
          true,
        )
      ) {
        return savePluginConfig(key, true);
      }
      return;
    }
    if (r && r.status === "ok") {
      // 侧栏收窄后不再有插件配置段，但 state.settings 仍被别处读取，
      // 保持同步避免两处显示不一致。
      if (!state.settings) state.settings = {};
      state.settings[key] = val;
      if (r.warning) {
        state.pluginCfgWarnings = state.pluginCfgWarnings || {};
        state.pluginCfgWarnings[key] = r.warning;
        toast(
          __("已保存（", "Saved (") +
            r.warning.level +
            "）：" +
            (r.warning.message || ""),
        );
      } else {
        toast(__("已保存: ", "Saved: ") + key);
      }
    } else {
      toast(
        __("保存失败: ", "Save failed: ") + ((r && r.error) || "unknown"),
        true,
      );
    }
  } catch (e) {
    toast(__("保存失败: ", "Save failed: ") + e.message, true);
  }
}

async function showPluginInfo(name) {
  try {
    state.pluginInfo = await api("/plugins/" + encodeURIComponent(name));
    renderPlugins();
  } catch (e) {
    toast(__("获取详情失败: ", "Get details failed: ") + e.message, true);
  }
}

function closePluginInfo() {
  state.pluginInfo = null;
  renderPlugins();
}

async function removePlugin(name) {
  if (
    !(await confirmDialog(
      __("确定卸载插件", "Are you sure to unload plugin") +
        "「" +
        name +
        "」？",
      true,
    ))
  )
    return;
  try {
    var r = await api("/plugins/" + encodeURIComponent(name), {
      method: "DELETE",
    });
    toast(__("已卸载: ", "Unloaded: ") + (r.status || r.name));
    if (r.action === "reload_required")
      toast(
        __(
          "已卸载，请点击「重载插件」生效",
          'Unloaded, click "Reload Plugins" to apply',
        ),
        false,
      );
    loadInstalledPlugins();
    renderPlugins();
  } catch (e) {
    toast(__("卸载失败: ", "Unload failed: ") + e.message, true);
  }
}

async function disablePlugin(name) {
  if (name === "webui") {
    var r = await confirmDialog(
      __(
        "禁用 WebUI 后将无法通过 URL:端口访问此管理面板，若要重新启用需要通过 CLI 命令 /plugin enable webui 恢复。\n\n确定要禁用吗？",
        "Disabling WebUI will make this management panel inaccessible via URL:port. To re-enable, use CLI command /plugin enable webui.\n\nAre you sure?",
      ),
      true,
    );
    if (!r) return;
  }
  try {
    await api("/plugins/" + encodeURIComponent(name) + "/disable", {
      method: "POST",
    });
    toast(__("已禁用: ", "Disabled: ") + name);
    state.kernel = flattenKernel(await api("/kernel"));
    var s = await api("/settings");
    state.disabledPlugins = s.disabled_plugins || [];
    renderPlugins();
  } catch (e) {
    toast(__("禁用失败: ", "Disable failed: ") + e.message, true);
  }
}

async function enablePlugin(name) {
  try {
    await api("/plugins/" + encodeURIComponent(name) + "/enable", {
      method: "POST",
    });
    toast(__("已启用: ", "Enabled: ") + name);
    state.kernel = flattenKernel(await api("/kernel"));
    var s = await api("/settings");
    state.disabledPlugins = s.disabled_plugins || [];
    renderPlugins();
  } catch (e) {
    toast(__("启用失败: ", "Enable failed: ") + e.message, true);
  }
}

async function reloadPlugins() {
  try {
    var r = await api("/plugins/reload", { method: "POST" });
    toast(__("插件已重载", "Plugins reloaded"));
    state.kernel = flattenKernel(await api("/kernel"));
    renderPlugins();
  } catch (e) {
    toast(__("重载失败: ", "Reload failed: ") + e.message, true);
  }
}

async function runHealthcheck() {
  var panel = document.getElementById("health-panel");
  var btn = document.getElementById("health-run-btn");
  if (!panel) return;
  if (btn) {
    btn.disabled = true;
    btn.textContent = __("运行中…", "Running…");
  }
  panel.innerHTML =
    '<div class="ha-dots-panel"><span class="ha-dots"><i></i><i></i><i></i></span></div>';
  try {
    var r = await api("/kernel");
    var tools = (r && r.tools) || [];
    var healthTool = tools.find((t) => t.name === "healthcheck");
    if (!healthTool) {
      panel.innerHTML =
        '<p class="muted small">' +
        __("healthcheck 工具未注册", "healthcheck tool not registered") +
        "</p>";
      return;
    }
    var chatR = await api("/chat", {
      method: "POST",
      body: JSON.stringify({
        message: __(
          "请运行 healthcheck 工具进行全面健康检查并报告结果",
          "Please run the healthcheck tool for a full system check and report the results",
        ),
      }),
    });
    // ★ 不再把 /chat 的整段 JSON 丢进 <pre>（那对使用者毫无信息价值）。
    //   优先按结构化 checks 渲染（healthcheck 工具会返回 {checks:[{name,pass,...}]}）；
    //   不是 JSON 就按 Markdown 渲染文本回复。
    var text =
      (chatR && (chatR.response || chatR.content)) ||
      (typeof chatR === "string" ? chatR : "");
    var parsed = null;
    try {
      parsed = JSON.parse(text);
    } catch (e) {}
    if (parsed && parsed.checks) {
      state.healthResult = parsed;
      panel.innerHTML = renderHealthResult(parsed);
    } else if (text) {
      state.healthResult = null;
      panel.innerHTML = '<div class="health-text">' + renderMd(text) + "</div>";
    } else {
      panel.innerHTML =
        '<p class="muted small">' +
        __("健康检查未返回内容", "Health check returned no content") +
        "</p>";
    }
  } catch (e) {
    panel.innerHTML =
      '<p class="danger">' +
      __("错误: ", "Error: ") +
      escHtml(e.message) +
      "</p>";
    toast(__("健康检查失败: ", "Health check failed: ") + e.message, true);
  } finally {
    if (btn) {
      btn.disabled = false;
      btn.textContent = __("运行", "Run");
    }
  }
}

function renderHealthResult(r) {
  if (!r || !r.checks)
    return (
      '<p style="color:var(--text-secondary)">' +
      __("暂无健康检查数据", "No health check data") +
      "</p>"
    );
  var checks = r.checks || [];
  var passed = checks.filter((c) => c.pass).length;
  var failed = checks.filter((c) => !c.pass).length;
  var html =
    '<div class="health-sum">' +
    '<span class="badge badge-green">' +
    __("通过: ", "Pass: ") +
    passed +
    "</span>" +
    '<span class="badge ' +
    (failed > 0 ? "badge-red" : "badge-green") +
    '">' +
    __("失败: ", "Fail: ") +
    failed +
    "</span>" +
    '<span class="badge badge-blue">' +
    __("总计: ", "Total: ") +
    checks.length +
    "</span></div>";
  checks.forEach((c) => {
    var passClass = c.pass ? "check-pass" : "check-fail";
    if (c.status === "skip") passClass = "check-skip";
    html +=
      '<div class="health-item">' +
      '<span class="check-name">' +
      escHtml(c.name) +
      "</span>" +
      '<span class="check-status ' +
      passClass +
      '">' +
      (c.status || "unknown") +
      "</span>" +
      '<span style="color:var(--text-muted);font-size:13px">' +
      escHtml(c.detail || "") +
      "</span></div>";
  });
  return html;
}

// ===== Kernel =====
function renderKernel() {
  var k = state.kernel;
  if (!k) {
    document.getElementById("view-kernel").innerHTML =
      '<div class="card"><p class="muted"">' +
      __("内核未响应", "Kernel not responding") +
      "</p></div>";
    return;
  }
  var html =
    '<div class="card"><h2>' +
    __("运行时", "Runtime") +
    '</h2><div class="grid-3">' +
    statCard("Goroutines", k?.runtime?.goroutines || "-", "") +
    statCard(
      __("内存", "Memory"),
      k?.runtime?.memory_mb ? k.runtime.memory_mb + " MB" : "-",
      "",
    ) +
    statCard("Go " + __("版本", "Version"), k?.runtime?.go_version || "-", "") +
    "</div></div>";
  html +=
    '<div class="card"><h2>LLM</h2>' +
    '<div class="kv-row"><span class="key">Provider</span><span class="val">' +
    (k.llm?.provider || __("未配置", "Not configured")) +
    "</span></div>" +
    '<div class="kv-row"><span class="key">' +
    __("可用源", "Sources") +
    '</span><span class="val">' +
    (k.llm?.sources || 0) +
    "</span></div>" +
    '<div class="kv-row"><span class="key">' +
    __("状态", "Status") +
    '</span><span class="val"><span class="status-dot ' +
    (k.llm?.available ? "dot-green" : "dot-red") +
    '"></span>' +
    (k.llm?.available ? __("运行中", "Running") : __("不可用", "Unavailable")) +
    "</span></div></div>";
  html +=
    '<div class="card"><h2>' +
    __("记忆", "Memory") +
    "</h2>" +
    '<div class="kv-row"><span class="key">' +
    __("图记忆", "Graph Memory") +
    '</span><span class="val">' +
    (k.memory?.available
      ? k.memory.entity_count +
        __(" 实体, ", " entities, ") +
        k.memory.relation_count +
        __(" 关系", " relations")
      : __("未初始化", "Uninitialized")) +
    "</span></div>" +
    '<div class="kv-row"><span class="key">' +
    __("文档记忆", "Document Memory") +
    '</span><span class="val">' +
    (k.documents?.available
      ? k.documents.doc_count + __(" 文档", " docs")
      : __("未初始化", "Uninitialized")) +
    "</span></div>" +
    '<div class="kv-row"><span class="key">' +
    __("文本记忆", "Text Memory") +
    '</span><span class="val">' +
    (k.text_memory?.available
      ? k.text_memory.file_count + __(" 文件", " files")
      : __("未初始化", "Uninitialized")) +
    "</span></div>" +
    '<div class="kv-row"><span class="key">' +
    __("知识库", "Knowledge") +
    '</span><span class="val">' +
    (k.knowledge?.available
      ? knowledgeCount(k.knowledge) == null
        ? __("0 项", "0 items")
        : knowledgeCount(k.knowledge) + __(" 项", " items")
      : __("未初始化", "Uninitialized")) +
    "</span></div></div>";
  html +=
    '<div class="card"><h2>' +
    __("插件", "Plugins") +
    " (" +
    (k.plugins?.length || 0) +
    ")</h2>";
  if (k.plugins?.length) {
    html += '<div class="row-tags">';
    k.plugins.forEach((p) => {
      html += '<span class="badge badge-blue">' + escHtml(p.name) + "</span>";
    });
    html += "</div>";
  } else {
    html += '<p class="muted"">' + __("无", "None") + "</p>";
  }
  html += "</div>";
  document.getElementById("view-kernel").innerHTML = html;
}

// ===== 运维页（对齐 WebUI 0c77f0fb / d66d32eb）=====
//
// 为什么单独一页而不是塞进「内核」页：更新 / 重启 / 关机是三个**不可逆操作**，
// 与一堆只读指标混排时一个误点就会中断正在跑的对话。集中到独立一页、并给出
// 运行时数字 + 实时日志 + goroutine 栈的现场，是让操作者在**看到现场**的前提下动手。
//
// 布局模板在 renderer/ops-layout.js（纯函数，判据可直接断言）。

// 日志轮询状态：offset = 已显示行数（服务端按行增量返回）。
var _opsTimer = null;
var _opsLogLines = [];
var _opsLogFile = "";
// _opsBuilt 钉住「骨架只建一次」：每 2s 重建 innerHTML 会把用户的
// 「跟随」勾选态、日志滚动位置、栈展开态全部重置 —— 那是典型的周期性闪。
var _opsBuilt = false;

function renderOps() {
  var host = document.getElementById("view-ops");
  if (!host) return;
  if (!_opsBuilt) {
    host.innerHTML = OpsLayout.buildOpsLayout({
      kernel: state.kernel || {},
      uptime: uptimeText(),
      t: __,
      esc: escHtml,
    });
    _opsBuilt = true;
  }
  // 已建骨架 ⇒ 只更新数字与状态，不碰结构。
  var k = state.kernel || {};
  var b = k.build || {};
  var rt = k.runtime || {};
  var vals = [
    b.version ? "v" + b.version : "-",
    uptimeText(),
    rt.goroutines ? String(rt.goroutines) : "-",
    rt.memory_mb ? rt.memory_mb + " MB" : "-",
  ];
  var stats = host.querySelectorAll(".ops-stat-v");
  for (var i = 0; i < stats.length && i < vals.length; i++) {
    if (stats[i].textContent !== String(vals[i])) {
      stats[i].textContent = String(vals[i]);
    }
  }
  // 只有这一页可见时才轮询：否则后台空转（每 2s 一次 /ops/logs）。
  if (state.currentView === "ops") opsStartPolling();
  else opsStopPolling();
}

function opsStopPolling() {
  if (_opsTimer) {
    clearInterval(_opsTimer);
    _opsTimer = null;
  }
}

function opsStartPolling() {
  if (_opsTimer) return; // 已在轮询
  opsLoadLogs();
  opsLoadStacks();
  _opsTimer = setInterval(() => {
    if (state.currentView !== "ops") {
      opsStopPolling();
      return;
    }
    opsLoadLogs();
  }, 2000);
}

// opsLoadLogs 拉日志尾部增量。
//
// offset 语义是「已显示多少行」：服务端多读 offset 行再丢掉最老的，
// 于是前端拿到的是「比上次多的那部分」。日志文件换掉（内核重启）时
// 必须整体重置，否则新旧两段会拼成一段读不懂的东西。
async function opsLoadLogs() {
  var pre = document.getElementById("ops-log");
  if (!pre) return;
  var meta = document.getElementById("ops-log-meta");
  try {
    var data = await api("/ops/logs?lines=400&offset=" + _opsLogLines.length);
    if (!data) return;
    if (meta) {
      meta.textContent =
        (data.file || "-") +
        (data.fileCount
          ? " · " + data.fileCount + __(" 个文件", " files")
          : "") +
        (data.modified ? " · " + data.modified : "");
    }
    if (_opsLogFile && data.file && data.file !== _opsLogFile) {
      _opsLogLines = [];
    }
    if (data.file) _opsLogFile = data.file;
    var lines = data.lines || [];
    if (!lines.length) return;
    _opsLogLines = _opsLogLines.concat(lines);
    if (_opsLogLines.length > 4000) _opsLogLines = _opsLogLines.slice(-4000);
    pre.textContent = _opsLogLines.join("\n");
    var follow = document.getElementById("ops-log-follow");
    if (!follow || follow.checked) pre.scrollTop = pre.scrollHeight;
  } catch (e) {
    if (meta) meta.textContent = __("读取失败: ", "read failed: ") + e.message;
  }
}

function opsLogsClear() {
  _opsLogLines = [];
  var pre = document.getElementById("ops-log");
  if (pre) pre.textContent = "";
}

// opsLoadStacks 拉 goroutine 栈。
//
// ★ 这里不做 2s 轮询（只随「刷新」按钮与进入页面各拉一次）：
//   goroutine dump 在节点多时是几百 KB，每 2s 拉一次会自己把内核拖慢 ——
//   一个用来诊断卡顿的页面不该成为卡顿的来源。日志是增量小包，才适合高频。
async function opsLoadStacks() {
  var pre = document.getElementById("ops-stack");
  var meta = document.getElementById("ops-stack-meta");
  if (!pre) return;
  try {
    var d = await api("/ops/goroutines");
    if (!d) return;
    var list = d.list || [];
    if (meta) {
      meta.textContent =
        (d.goroutines || 0) + " goroutines" + (d.at ? " · " + d.at : "");
    }
    var lines = [];
    (d.summary || []).forEach((s) => {
      lines.push(s.state + " × " + s.count);
    });
    if (lines.length) lines.push("");
    list.forEach((g) => {
      var top = (g.frames && g.frames[0]) || {};
      lines.push(
        "[" +
          (g.id || "?") +
          "] " +
          (g.state || "") +
          (g.wait ? " " + g.wait : "") +
          "  " +
          (top.func || ""),
      );
      (g.frames || []).slice(1, 4).forEach((f) => {
        lines.push("      " + (f.func || "") + "  " + (f.file || ""));
      });
    });
    pre.textContent = lines.join("\n") || __("（无数据）", "(no data)");
  } catch (e) {
    if (meta) meta.textContent = __("读取失败: ", "read failed: ") + e.message;
  }
}

function opsSetStatus(msg) {
  var el = document.getElementById("ops-status");
  if (el) el.textContent = msg || "";
}

// opsUpdateCheck 只检查、不改动（GET）。
async function opsUpdateCheck() {
  var btn = document.getElementById("ops-update-check");
  opsSetStatus(__("检查中…", "Checking…"));
  if (btn) btn.disabled = true;
  try {
    var r = await api("/kernel/update", { method: "GET" });
    if (r && r.reason) {
      opsSetStatus(__("检查结果: ", "Result: ") + r.reason);
      return;
    }
    var cur = (r && r.current) || "";
    var latest = (r && r.latest) || "";
    if (r && r.has_update) {
      opsSetStatus(
        __("发现新版本 ", "New version ") +
          (latest || "?") +
          __("（当前 ", " (current ") +
          (cur || "?") +
          "）",
      );
    } else {
      opsSetStatus(
        __("已是最新", "Up to date") +
          (cur ? "（" + cur + "）" : "") +
          (latest ? __(" · 远端 ", " · remote ") + latest : ""),
      );
    }
  } catch (e) {
    opsSetStatus(__("检查失败: ", "Check failed: ") + e.message);
  } finally {
    if (btn) btn.disabled = false;
  }
}

// opsUpdateApply 执行升级（POST）。
//
// 安装形态不支持自升级时服务端返回 409 并带可执行指引（deb/rpm 归包管理器所有、
// 容器文件系统会还原）—— 那种情况下**不能**显示「失败」，要原样把指引告诉用户。
async function opsUpdateApply() {
  if (
    !(await confirmDialog(
      __(
        "立即更新内核？更新会下载并替换内核二进制，随后重启；期间的对话会中断。",
        "Update the kernel now? It downloads and replaces the binary, then restarts; in-flight chats are interrupted.",
      ),
      true,
    ))
  ) {
    return;
  }
  var btn = document.getElementById("ops-update-apply");
  opsSetStatus(__("已提交更新，正在下载/安装…", "Submitted, downloading…"));
  if (btn) btn.disabled = true;
  try {
    var r = await api("/kernel/update", {
      method: "POST",
      body: JSON.stringify({ reason: "gui ops page" }),
      timeout: 120000,
    });
    if (r && r.error) {
      opsSetStatus(__("更新失败: ", "Update failed: ") + r.error);
      if (btn) btn.disabled = false;
      return;
    }
    opsSetStatus(__("更新已应用，内核正在重启", "Applied; kernel restarting"));
  } catch (e) {
    // 409 = 安装形态不支持自升级，不是故障：把服务端给的操作指引读出来。
    if (e && e.status === 409) {
      opsSetStatus(
        __("此安装形态需走包管理器: ", "Use the package manager: ") + e.message,
      );
    } else {
      // 重启期间连接中断属正常：不要报成失败。
      opsSetStatus(
        __(
          "已发起更新（连接中断可能属正常，正在替换/重启）",
          "Update initiated (connection loss may be normal)",
        ),
      );
    }
    if (btn) btn.disabled = false;
  }
}

async function opsKernelRestart() {
  if (
    !(await confirmDialog(
      __(
        "重启内核？正在进行的对话会被中断。",
        "Restart the kernel? In-flight chats will be interrupted.",
      ),
      true,
    ))
  ) {
    return;
  }
  await opsKernelControl("/kernel/restart", __("内核重启中…", "Restarting…"));
}

async function opsKernelShutdown() {
  if (
    !(await confirmDialog(
      __(
        "关机？内核进程会退出，需要手动或由服务托管重新拉起。",
        "Shut down? The kernel exits and must be restarted manually or by its supervisor.",
      ),
      true,
    ))
  ) {
    return;
  }
  await opsKernelControl(
    "/kernel/shutdown",
    __("内核停机中…", "Shutting down…"),
  );
}

// opsKernelControl 两个动作共用一条路径：POST → 显示状态 → 等内核回来。
//
// ★ 「等内核回来」不能省：重启/关机后连接必然断，若只显示「已发送」，
//   用户无法区分「正在重启」和「挂了起不来」。
// path 是**完整路径**（如 "/kernel/restart"），而不是拼出来的动作名。
//
// 为什么不拼：若写成动作名拼接，源码里只能抽到一个前缀字符串
// 这个前缀，而 endpoint-align 判据要比对的是**实际下发的路径**。
// 拼字符串会让判据失效（只能看到前缀）—— 那等于把一个硬门禁
// 换成了软弱提示。显式写两个路径也更容易读。
async function opsKernelControl(path, busyMsg) {
  opsSetStatus(busyMsg);
  try {
    await api(path, {
      method: "POST",
      body: JSON.stringify({ reason: "gui ops page" }),
      timeout: 15000,
    });
  } catch (e) {
    // 连接在动作生效瞬间断掉是预期行为，继续往下等。
  }
  // 轮询 /status 直到恢复（最多约 60s）。
  for (var i = 0; i < 30; i++) {
    await new Promise((r) => setTimeout(r, 2000));
    try {
      var s = await api("/status", { timeout: 3000 });
      if (s && s.status === "running") {
        opsSetStatus(__("内核已恢复运行", "Kernel is back up"));
        await refreshDataOnly();
        renderAll();
        return;
      }
    } catch (e2) {
      // 还没起来，继续等
    }
  }
  opsSetStatus(
    __(
      "等待超时：内核可能未启动，请查看日志",
      "Timed out: kernel may be down — check the logs",
    ),
  );
}

// ===== Star Map =====
var starmapScene = null,
  starmapCam = null,
  starmapRen = null,
  starmapCtrl = null;
var starmapNodes = [],
  starmapEdges = [];
var starmapNodeMeshes = [],
  starmapEdgeLines = [],
  starmapStarField = null;
var starmapHovered = null,
  starmapSelected = null,
  starmapAutoView = true;
var starmapRaf = null;
var smTypeColors = {
  person: 0x4488ff,
  task: 0xff8844,
  ai: 0xaa44ff,
  concept: 0x44ff88,
  object: 0xff4444,
};
var smEdgeColors = {
  喜欢: 0xff6b6b,
  学习: 0x4ecdc4,
  属于: 0x45b7d1,
  相关: 0x96ceb4,
  使用: 0xfeca57,
  创建: 0xff9ff3,
};

function createStarField() {
  var c = 1200;
  var p = new Float32Array(c * 3),
    cl = new Float32Array(c * 3),
    s = new Float32Array(c);
  for (var i = 0; i < c; i++) {
    var i3 = i * 3;
    var r = 400 + Math.random() * 600,
      th = Math.random() * Math.PI * 2,
      ph = Math.acos(2 * Math.random() - 1);
    p[i3] = r * Math.sin(ph) * Math.cos(th);
    p[i3 + 1] = r * Math.sin(ph) * Math.sin(th);
    p[i3 + 2] = r * Math.cos(ph);
    if (Math.random() < 0.7) {
      cl[i3] = 0.8 + Math.random() * 0.2;
      cl[i3 + 1] = 0.8 + Math.random() * 0.2;
      cl[i3 + 2] = 1;
    } else {
      cl[i3] = 1;
      cl[i3 + 1] = 0.9 + Math.random() * 0.1;
      cl[i3 + 2] = 0.8 + Math.random() * 0.2;
    }
    s[i] = 0.5 + Math.random() * 2;
  }
  var g = new THREE.BufferGeometry();
  g.setAttribute("position", new THREE.BufferAttribute(p, 3));
  g.setAttribute("color", new THREE.BufferAttribute(cl, 3));
  g.setAttribute("size", new THREE.BufferAttribute(s, 1));
  var m = new THREE.PointsMaterial({
    size: 1.5,
    vertexColors: true,
    transparent: true,
    opacity: 0.8,
    sizeAttenuation: true,
  });
  starmapStarField = new THREE.Points(g, m);
  starmapScene.add(starmapStarField);
}

function onStarmapMove(e) {
  if (!starmapRen || !starmapCam) return;
  var rect = starmapRen.domElement.getBoundingClientRect();
  var mouse = new THREE.Vector2(
    ((e.clientX - rect.left) / rect.width) * 2 - 1,
    -((e.clientY - rect.top) / rect.height) * 2 + 1,
  );
  var rc = new THREE.Raycaster();
  rc.setFromCamera(mouse, starmapCam);
  var hits = rc.intersectObjects(starmapNodeMeshes);
  var infoEl = document.getElementById("starmap-info");
  if (hits.length > 0) {
    var n = hits[0].object;
    if (starmapHovered !== n) {
      // 复位用 baseScale，不能用 set(1,1,1)：节点是按 mention_count
      // 缩放过的（userData.baseScale），置 1 会把大节点缩成最小尺寸；
      // 同时脉冲也靠 baseScale 复原，两边必须用同一个基准。
      if (starmapHovered)
        starmapHovered.scale.setScalar(starmapHovered.userData.baseScale || 1);
      starmapHovered = n;
      n.scale.setScalar(n.userData.baseScale * 1.2);
      var nd = n.userData.nodeData;
      if (infoEl) {
        var e1 = document.getElementById("sm-info-name");
        if (e1) e1.textContent = nd.name || "";
        var e2 = document.getElementById("sm-info-type");
        if (e2) e2.textContent = nd.type || "";
        var e3 = document.getElementById("sm-info-mentions");
        if (e3) e3.textContent = (nd.mention_count || 0) + "";
        var lk = starmapEdges.filter(
          (e) => e.source_id === nd.id || e.target_id === nd.id,
        ).length;
        var e4 = document.getElementById("sm-info-links");
        if (e4) e4.textContent = lk + "";
        infoEl.style.display = "block";
      }
    }
  } else {
    if (starmapHovered) {
      starmapHovered.scale.setScalar(starmapHovered.userData.baseScale || 1);
      starmapHovered = null;
    }
    if (!starmapSelected && infoEl) infoEl.style.display = "none";
  }
}

function onStarmapClick(e) {
  if (!starmapRen || !starmapCam) return;
  var rect = starmapRen.domElement.getBoundingClientRect();
  var mouse = new THREE.Vector2(
    ((e.clientX - rect.left) / rect.width) * 2 - 1,
    -((e.clientY - rect.top) / rect.height) * 2 + 1,
  );
  var rc = new THREE.Raycaster();
  rc.setFromCamera(mouse, starmapCam);
  var hits = rc.intersectObjects(starmapNodeMeshes);
  if (hits.length > 0) {
    var n = hits[0].object;
    starmapSelected = starmapSelected === n ? null : n;
    if (starmapAutoView && starmapSelected)
      flyStarmapTo(starmapSelected.userData.nodeId, 500);
    onStarmapMove(e);
  } else {
    starmapSelected = null;
  }
}

function flyStarmapTo(nodeId, dur) {
  if (!starmapAutoView) return;
  var m = starmapNodeMeshes.find((x) => x.userData.nodeId === nodeId);
  if (!m) return;
  var tp = m.position.clone(),
    sp = starmapCam.position.clone(),
    st = starmapCtrl.target.clone();
  var dist = tp.length() + 25,
    ep = new THREE.Vector3(tp.x, tp.y + dist * 0.4, tp.z + dist * 0.8);
  var t0 = Date.now();
  (function lerp() {
    var t = Math.min((Date.now() - t0) / dur, 1),
      e = 1 - (1 - t) ** 3;
    starmapCam.position.lerpVectors(sp, ep, e);
    starmapCtrl.target.lerpVectors(st, tp, e);
    if (t < 1) requestAnimationFrame(lerp);
  })();
}

function onStarmapResize() {
  if (!starmapRen || !starmapCam) return;
  var cont = starmapRen.domElement.parentElement;
  if (!cont) return;
  var rect = cont.getBoundingClientRect();
  var w = rect.width || 800,
    h = Math.max(rect.height || 250, 100);
  if (w > 0 && h > 0) {
    starmapCam.aspect = w / h;
    starmapCam.updateProjectionMatrix();
    starmapRen.setSize(w, h);
  }
}

var starmapLastFrame = 0;
// 空闲帧跳过与星空时间驱动的状态。
// ★ 为何需要：GUI 每帧要提交 1809 draw call（1294 标签精灵 + 节点球），
//   图形静止时按 12fps 重绘是纯浪费。配合“星空按 dt 推进”，空闲时可降频
//   而不让星空跳变。
var starmapLastRenderKey = null;
var starmapLastRenderAt = 0;
var starmapLastFrameTs = 0;
var SM_IDLE_RENDER_MS = 5000;
var SM_PULSE_MS = 1400; // 单个脉冲的生命期
var starmapDirty = false; // 全量图过期标记（pulse 检出未知新实体时置位）
function starmapPanelActive() {
  // 仅当 chat 视图且"星图"子面板激活时才运行动画
  if (!state.currentView || state.currentView !== "chat") return false;
  var panel = document.getElementById("chat-panel-starmap");
  return panel && panel.classList.contains("active");
}
// ===== 星图标签预算（避让）=====
//
// ## 为什么需要
//
// GUI 给每个节点都建了一个文字 sprite（three.js 的 3D 标签）。节点少时没问题；
// 图里现在有 800+ 记忆块（WebUI 是同一份数据），全显示就是一片糊 —— 看不清
// 哪个标签属于哪个节点。
//
// ## 做法
//
// 按「重要度（mention_count 降序）」依次尝试摆放；每个标签在屏幕上算一个
// 矩形，与已摆好的矩形重叠就隐藏，不重叠才显示。悬停/选中的节点永远优先。
//
// 开销：800 个节点做一次投影 + 矩形相交，4Hz 刷新（250ms）足够，
// 12fps 的渲染循环里几乎看不到成本。
var _starmapLabelLastAt = 0;

function starmapUpdateLabels() {
  if (!starmapCam || !starmapRen || !starmapNodeMeshes.length) return;
  var now = Date.now();
  if (now - _starmapLabelLastAt < 250) return;
  _starmapLabelLastAt = now;

  var cw = starmapRen.domElement.clientWidth || 1;
  var ch = starmapRen.domElement.clientHeight || 1;

  // 收集候选
  var cands = [];
  for (var i = 0; i < starmapNodeMeshes.length; i++) {
    var m = starmapNodeMeshes[i];
    var sp = m.userData.labelSprite;
    if (!sp) continue;
    cands.push(m);
  }
  // 排序：悬停/选中优先，其次 mention_count 降序
  cands.sort((a, b) => {
    var ah = a === starmapHovered || a === starmapSelected ? 1 : 0;
    var bh = b === starmapHovered || b === starmapSelected ? 1 : 0;
    if (ah !== bh) return bh - ah;
    var am = (a.userData.nodeData || {}).mention_count || 0;
    var bm = (b.userData.nodeData || {}).mention_count || 0;
    return bm - am;
  });

  var v = new THREE.Vector3();
  // 已占用的屏幕矩形（保留 4px 边距）
  var placed = [];
  var MAX_LABELS = 42; // 上限：再多也读不过来
  var placedCount = 0;

  for (var j = 0; j < cands.length; j++) {
    var mesh = cands[j];
    var sprite = mesh.userData.labelSprite;
    // 投影节点（世界坐标）
    v.copy(mesh.position);
    v.project(starmapCam);
    // 相机背后 / 超出视锥 ⇒ 隐藏
    if (v.z > 1 || v.z < -1) {
      sprite.visible = false;
      continue;
    }
    var sx = (v.x * 0.5 + 0.5) * cw;
    var sy = (-v.y * 0.5 + 0.5) * ch;
    // 估算标签宽度：按字数，最小 34px
    var txt = (mesh.userData.nodeData || {}).name || "";
    var wpx = Math.max(34, Math.min(150, txt.length * 7 + 8));
    var hpx = 16;
    var rect = {
      x1: sx - wpx / 2,
      x2: sx + wpx / 2,
      y1: sy - hpx / 2 - 10,
      y2: sy + hpx / 2 - 10,
    };
    // 必显：悬停/选中
    var mustShow = mesh === starmapHovered || mesh === starmapSelected;
    var overlap = false;
    for (var k = 0; k < placed.length; k++) {
      var r = placed[k];
      if (
        rect.x1 < r.x2 + 4 &&
        rect.x2 > r.x1 - 4 &&
        rect.y1 < r.y2 + 4 &&
        rect.y2 > r.y1 - 4
      ) {
        overlap = true;
        break;
      }
    }
    if (overlap && !mustShow) {
      sprite.visible = false;
      continue;
    }
    if (!mustShow && placedCount >= MAX_LABELS) {
      sprite.visible = false;
      continue;
    }
    sprite.visible = true;
    if (!mustShow) {
      placed.push(rect);
      placedCount++;
    }
  }
}

function starmapAnimate() {
  if (!starmapPanelActive()) {
    starmapRaf = null;
    return;
  }
  starmapRaf = requestAnimationFrame(starmapAnimate);
  // 帧率限制 ~12fps：装饰背景无需 60fps（GPU 高占用主因）
  var now = Date.now();
  if (now - starmapLastFrame < 83) return;
  starmapLastFrame = now;
  if (starmapCtrl) starmapCtrl.update();
  // 标签避让（内部 250ms 节流）
  starmapUpdateLabels();
  // 星空按**真实流逝时间**旋转（而非每帧固定 0.0001）。
  var dtSec = starmapLastFrameTs ? (now - starmapLastFrameTs) / 1000 : 0;
  starmapLastFrameTs = now;
  // 0.0001 弧度/帧 @12fps ≈ 0.0012 弧度/秒（等值换算，保持原观感速度）
  if (starmapStarField && dtSec > 0 && dtSec < 1) {
    starmapStarField.rotation.y += dtSec * 0.0012;
  }
  // 推进活动脉冲（发光/缩放/呼吸），放在渲染前，
  // 这样本帧看到的就是本帧推进后的材质状态。
  // hover 冲突由 starmapTickActivity 内部逐节点跳过处理，
  // **不**在这里整段跳过 —— 那样会在 hover 期间冻结全部脉冲，
  // hover 一放开就看到一堆积压的脉冲同时弹。
  starmapTickActivity();
  // 为何要做：GUI 的 draw call 已从 3477 降到 1809，但**每帧仍是实成本**
  // （1294 个标签精灵 + 节点球）。图形完全静止时按 12fps 重绘是纯浪费。
  // 判据：相机姿态 + 活动集。任何交互（拖动/悬停/点击）或脉冲都会改变
  // camKey ⇒ 立即重绘，不受此间隔限制，手感不受影响。
  // ★ 必须先判 starmapCam/starmapCtrl：switchChatPanel 里 renderChatStarmap()是**异步**拉数据建图的（loadChatStarmapData），但它紧接着就同步调了starmapAnimate()。
  if (!starmapRen || !starmapCam || !starmapCtrl) return;
  // ★ 活跃集概念两仓不同，不能相抄：GUI 用 state.starmapGrown（nodeId → 截止时间戳），WebUI 用 starmapMorphSet。
  var grownCount = 0;
  for (var _gk in state.starmapGrown) grownCount++;
  var camKey =
    starmapCam.position.x.toFixed(3) +
    "," +
    starmapCam.position.y.toFixed(3) +
    "," +
    starmapCam.position.z.toFixed(3) +
    "," +
    starmapCtrl.target.x.toFixed(3) +
    "," +
    starmapCtrl.target.y.toFixed(3) +
    "," +
    starmapCtrl.target.z.toFixed(3) +
    "," +
    state.starmapPulses.length +
    "," +
    grownCount +
    "," +
    (starmapHovered ? starmapHovered.userData.nodeId : "") +
    "," +
    (starmapSelected ? starmapSelected.userData.nodeId : "");
  var changed = camKey !== starmapLastRenderKey;
  if (!changed && now - starmapLastRenderAt < SM_IDLE_RENDER_MS) return;
  starmapLastRenderKey = camKey;
  starmapLastRenderAt = now;
  if (starmapRen && starmapScene && starmapCam)
    starmapRen.render(starmapScene, starmapCam);
}

function createNebula() {
  var nc = 500;
  var p = new Float32Array(nc * 3),
    cl = new Float32Array(nc * 3);
  for (var i = 0; i < nc; i++) {
    var i3 = i * 3;
    p[i3] = (Math.random() - 0.5) * 800;
    p[i3 + 1] = (Math.random() - 0.5) * 800;
    p[i3 + 2] = (Math.random() - 0.5) * 800;
    var ch = Math.random();
    if (ch < 0.33) {
      cl[i3] = 0.5 + Math.random() * 0.3;
      cl[i3 + 1] = 0.2 + Math.random() * 0.2;
      cl[i3 + 2] = 0.7 + Math.random() * 0.3;
    } else if (ch < 0.66) {
      cl[i3] = 0.2 + Math.random() * 0.2;
      cl[i3 + 1] = 0.3 + Math.random() * 0.3;
      cl[i3 + 2] = 0.8 + Math.random() * 0.2;
    } else {
      cl[i3] = 0.7 + Math.random() * 0.3;
      cl[i3 + 1] = 0.2 + Math.random() * 0.2;
      cl[i3 + 2] = 0.5 + Math.random() * 0.3;
    }
  }
  var g = new THREE.BufferGeometry();
  g.setAttribute("position", new THREE.BufferAttribute(p, 3));
  g.setAttribute("color", new THREE.BufferAttribute(cl, 3));
  var m = new THREE.PointsMaterial({
    size: 8,
    vertexColors: true,
    transparent: true,
    opacity: 0.15,
    sizeAttenuation: true,
    blending: THREE.AdditiveBlending,
  });
  var np = new THREE.Points(g, m);
  starmapScene.add(np);
}

// ===== Settings =====
function pluginDisplayName(p) {
  if (p === "core") return __("核心", "Core");
  var name = p.replace("plugin.", "");
  var meta = state.pluginMeta && state.pluginMeta[name];
  if (meta)
    return state.lang === "en" ? meta.name_en || name : meta.name_zh || name;
  return name;
}

function renderSettingsTabs() {
  var el = document.getElementById("settings-tabs");
  if (!el) return;
  el.innerHTML = "";
  // ★ 设置页只放**内核配置**（core）+ 外观（GUI 自己的）。
  //
  //   对齐 WebUI d66d32eb：「设置页只放内核配置（core）+ 外观。
  //   插件配置已迁到「插件」页 —— 每个插件行有「配置」按钮」。
  //
  //   为何要这样分：
  //     · settingsPlugins 里每个插件都往设置侧栏塞一个页签，装十几个插件
  //       后侧栏就是一串插件名，而用户改内核超时时得先在一堆插件名里找 core；
  //     · 插件的配置项本来就应该与插件本身在一起（哪个插件坏了就去看它那页）。
  //
  //   外观是 GUI 自己的配置（主题/配色/背景），它不是插件，所以单独一项。
  var tabs = [{ id: "appearance", label: __("外观", "Appearance") }];
  if ((state.settingsPlugins || []).indexOf("core") !== -1) {
    tabs.push({ id: "core", label: pluginDisplayName("core") });
  }
  // 当前选中的若是已被移除的插件段，回落一项而不是渲染空页。
  var ids = tabs.map((t) => t.id);
  if (ids.indexOf(state.selectedSection) === -1) {
    state.selectedSection = ids[ids.length - 1] || "core";
  }
  tabs.forEach((t) => {
    var s = document.createElement("span");
    s.textContent = t.label;
    if (t.id === state.selectedSection) s.className = "active";
    s.onclick = () => {
      state.selectedSection = t.id;
      renderOneSettings();
    };
    el.appendChild(s);
  });
}

// appearanceHtml 外观设置段：主题 + 配色 + 背景图。
//
// 为何要单独一段（对齐 WebUI d66d32eb）：外观是 GUI 自己的本地偏好，
// 不是插件配置 —— 它不在 state.settings 里，也不该跟着内核走。
// 而原来这些开关只藏在**侧栏底部的调色盘图标**里（palette-pop），
// 那是"能找到但不好找"：用户要改主题，直觉是去设置页，不是去猜一个图标。
//
// 三个控件都直接复用已有的 setTheme / setColor / applyBgImg / applyBgBlur，
// 不重写一套（否则侧栏弹层与设置页会各自维护状态、互相覆盖）。
function appearanceHtml() {
  var theme = document.documentElement.getAttribute("data-theme") || "dark";
  var color = localStorage.getItem("ha-color") || "mono";
  var img = localStorage.getItem("ha-bg-img") || "";
  var blur = localStorage.getItem("ha-bg-blur") || "0";

  var dots = "";
  Object.keys(PALETTES_GUI).forEach((k) => {
    // 用 data-color 属性 + 事件委托，**不把颜色名拼进 HTML 属性**。
    // 拼字符串要处理三层引号（HTML 属性 / JS 字符串 / onclick 里的 JS），
    // 极易漏转义（这处一开始就写坏过）。属性 + 委托只有一个层级。
    dots +=
      '<button class="ap-dot' +
      (k === color ? " on" : "") +
      '" data-color="' +
      k +
      '" title="' +
      k +
      '" style="background:' +
      PALETTES_GUI[k] +
      '"></button>';
  });
  return (
    '<div class="card"><h2>' +
    __("外观", "Appearance") +
    "</h2>" +
    '<div class="kv-row"><span class="key">' +
    __("主题", "Theme") +
    '</span><span class="val">' +
    '<button class="btn btn-sm' +
    (theme === "light" ? "" : " btn-ghost") +
    '" onclick="pickGuiTheme(\'light\')">' +
    __("浅色", "Light") +
    "</button> " +
    '<button class="btn btn-sm' +
    (theme === "dark" ? "" : " btn-ghost") +
    '" onclick="pickGuiTheme(\'dark\')">' +
    __("深色", "Dark") +
    "</button>" +
    "</span></div>" +
    '<div class="kv-row"><span class="key">' +
    __("配色", "Accent") +
    '</span><span class="val"><span class="ap-dots">' +
    dots +
    "</span></span></div>" +
    "<label>" +
    __("背景图片 URL", "Background image URL") +
    "</label>" +
    '<input type="text" id="ap-bg-img" value="' +
    escHtml(img) +
    '" placeholder="https://...jpg / png">' +
    '<div style="display:flex;gap:8px;margin-top:8px">' +
    '<button class="btn btn-sm" onclick="applyBgImg(document.getElementById(\'ap-bg-img\').value)">' +
    __("应用", "Apply") +
    "</button>" +
    "<button class=\"btn btn-ghost btn-sm\" onclick=\"applyBgImg('');var e=document.getElementById('ap-bg-img');if(e)e.value=''\">" +
    __("清除", "Clear") +
    "</button>" +
    "</div>" +
    '<label style="margin-top:12px;display:block">' +
    __("背景模糊", "Background blur") +
    '：<span id="ap-blur-val">' +
    blur +
    "px</span></label>" +
    '<input type="range" id="ap-blur-range" min="0" max="30" value="' +
    blur +
    "\" oninput=\"applyBgBlur(this.value);var v=document.getElementById('ap-blur-val');if(v)v.textContent=this.value+'px'\">" +
    '<p class="muted";font-size:12px;margin-top:10px">' +
    __(
      "配色只影响本客户端界面的强调色，不改动 Agent 的人格或数据。",
      "Colors only affect this client's accent; agent behavior and data are unchanged.",
    ) +
    "</p></div>"
  );
}

// pickGuiTheme / pickGuiColor：设置页里改完要**重绘当前段**，
// 否则按钮的选中态还停在旧值上（用户会以为没生效）。
function pickGuiTheme(name) {
  setTheme(name);
  renderOneSettings();
}

// 配色圆点走事件委托（见 appearanceHtml 里的 data-color）。
document.addEventListener("click", (e) => {
  var t = e.target;
  if (!t || !t.classList || !t.classList.contains("ap-dot")) return;
  var c = t.getAttribute("data-color");
  if (c) pickGuiColor(c);
});

function renderOneSettings() {
  // 外观段：不走内核配置表（它不是插件、不在 state.settings 里），
  // 而是 GUI 自己的本地偏好（主题/配色/背景）。
  if (state.selectedSection === "appearance") {
    var host0 = document.querySelector(".settings-content");
    if (host0) host0.innerHTML = appearanceHtml();
    return;
  }
  var prefix = state.selectedSection + ".";
  var allKeys = Object.keys(state.settings || {});
  var filtered = allKeys.filter(
    (k) => k === prefix.slice(0, -1) || k.startsWith(prefix),
  );
  filtered.sort();
  var hideTopLlms = [
    "core.llm.base_url",
    "core.llm.model",
    "core.llm.api_key",
    "core.llm.adapter",
    "core.llm.adapter_path",
    "core.llm.thinking_enabled",
  ];
  var sourceKeys = filtered.filter((k) => k.startsWith("core.llm.sources."));
  var sourceMap = {};
  sourceKeys.forEach((k) => {
    var parts = k.split(".");
    var srcName = parts[3];
    if (!sourceMap[srcName]) sourceMap[srcName] = {};
    sourceMap[srcName][k] = true;
  });
  var mcpServerKeys = filtered.filter(
    (k) => k.startsWith("plugin.mcp.servers.") && k.split(".").length >= 5,
  );
  var mcpServerMap = {};
  mcpServerKeys.forEach((k) => {
    var parts = k.split(".");
    var srvName = parts[3];
    if (!mcpServerMap[srvName]) mcpServerMap[srvName] = {};
    mcpServerMap[srvName][k] = true;
  });
  var regularKeys = filtered.filter(
    (k) =>
      !k.startsWith("core.llm.sources.") &&
      hideTopLlms.indexOf(k) === -1 &&
      !k.startsWith("plugin.mcp.servers.") &&
      k !== "plugin.mcp.servers",
  );
  var html =
    '<div class="card"><h2>' +
    __("后端连接", "Backend Connections") +
    "</h2>" +
    '<div id="conn-manager"></div></div>' +
    '<div id="gui-prefs"></div>' +
    '<div class="settings-tabs" id="settings-tabs"></div>' +
    '<div class="settings-content">';
  var sectionWarnings = Object.keys(state.settingsWarnings || {})
    .map((k) => state.settingsWarnings[k])
    .filter(
      (w) =>
        w &&
        w.key &&
        (w.key === prefix.slice(0, -1) || w.key.startsWith(prefix)),
    );
  html += PluginConfigForm.cfgWarningBannerHtml(sectionWarnings);
  if (
    regularKeys.length === 0 &&
    Object.keys(sourceMap).length === 0 &&
    Object.keys(mcpServerMap).length === 0 &&
    state.selectedSection !== "plugin.mcp"
  ) {
    html +=
      '<div class="card"><h2>' +
      escHtml(state.selectedSection) +
      '</h2><p class="muted"">' +
      __("暂无设置项", "No settings") +
      "</p></div>";
  } else {
    regularKeys.forEach((k) => {
      var v = state.settings[k];
      var sv = typeof v === "object" ? JSON.stringify(v) : String(v);
      var m = state.meta?.[k];
      var shortName = k.split(".").pop().replace(/_/g, " ");
      var label = m?.display_name || shortName;
      var desc = m?.description || "";
      var typ = m?.type || "string";
      var ph = m?.placeholder || "";
      var opts = m?.options || [];
      var inpId = "inp-" + k.replace(/\./g, "_");
      var inp = "";
      if (typ === "bool") {
        var chk = sv === "true" ? "checked" : "";
        inp =
          '<label style="display:flex;align-items:center;gap:8px;cursor:pointer"><input type="checkbox" id="' +
          inpId +
          '" ' +
          chk +
          " onchange=\"markDirty('" +
          k +
          '\')" style="width:auto;margin:0"> ' +
          label +
          "</label>";
      } else if (typ === "select") {
        var selOpts = "";
        opts.forEach((o) => {
          selOpts +=
            '<option value="' +
            o +
            '"' +
            (sv === o ? " selected" : "") +
            ">" +
            o +
            "</option>";
        });
        inp =
          "<label>" +
          label +
          '</label><select id="' +
          inpId +
          '" onchange="markDirty(\'' +
          k +
          "')\">" +
          selOpts +
          "</select>";
      } else if (typ === "password" || m?.secret) {
        // 敏感项默认遮蔽；服务端只回掩码占位符，保存时跳过占位符。
        inp =
          "<label>" +
          label +
          '</label><div style="display:flex;gap:6px;align-items:center">' +
          '<input type="password" id="' +
          inpId +
          '" value="' +
          escHtml(sv) +
          '" placeholder="' +
          escHtml(ph) +
          '" onchange="markDirty(\'' +
          k +
          '\')" style="flex:1" autocomplete="new-password">' +
          '<button type="button" class="btn-sm" style="flex:0 0 auto" onclick="toggleSecretVisibility(\'' +
          inpId +
          "')\">" +
          __("显示", "Show") +
          "</button></div>";
      } else if (typ === "text") {
        inp =
          "<label>" +
          label +
          '</label><textarea id="' +
          inpId +
          '" placeholder="' +
          escHtml(ph) +
          '" onchange="markDirty(\'' +
          k +
          "')\">" +
          escHtml(sv) +
          "</textarea>";
      } else {
        inp =
          "<label>" +
          label +
          '</label><input type="text" id="' +
          inpId +
          '" value="' +
          escHtml(sv) +
          '" placeholder="' +
          escHtml(ph) +
          '" onchange="markDirty(\'' +
          k +
          "')\">";
      }
      var extra = "";
      if (m?.extra) {
        m.extra.forEach((f) => {
          var fk = (k ? k + "." : "") + f.key;
          var fv = state.settings?.[fk];
          var fph = f.placeholder || __("输入", "Enter ") + f.label;
          extra +=
            '<div class="form-row" style="margin-left:16px;margin-top:4px"><label>' +
            f.label +
            "</label>";
          if (f.type === "select") {
            var fopts = "";
            if (f.options)
              f.options.forEach((o) => {
                fopts +=
                  '<option value="' +
                  o +
                  '"' +
                  (fv === o ? "selected" : "") +
                  ">" +
                  o +
                  "</option>";
              });
            extra +=
              "<select onchange=\"saveSetting('" +
              fk +
              "',this.value)\">" +
              fopts +
              "</select>";
          } else {
            extra +=
              '<input type="text" value="' +
              escHtml(fv || "") +
              '" placeholder="' +
              escHtml(fph) +
              '" onchange="markDirty(\'' +
              fk +
              '\')" style="margin-bottom:0">';
          }
          extra += "</div>";
        });
      }
      var descHtml = desc
        ? '<p style="font-size:13px;color:var(--text-muted);margin:-6px 0 10px">' +
          escHtml(desc) +
          "</p>"
        : "";
      html +=
        '<div class="card"><div class="settings-key">' +
        escHtml(k) +
        "</div>" +
        inp +
        descHtml +
        PluginConfigForm.cfgWarningHtml(state.settingsWarnings?.[k]) +
        extra +
        '<button class="btn btn-sm btn-ghost" style="border-color:var(--save-btn-border);margin-top:4px" onclick="saveSetting(\'' +
        k +
        "')\">" +
        __("保存", "Save") +
        "</button></div>";
    });
    // LLM Sources
    Object.keys(sourceMap)
      .sort()
      .forEach((src) => {
        var baseKey = "core.llm.sources." + src;
        var srcData =
          state.settings?.[baseKey + ".adapter"] ||
          state.settings?.[baseKey + ".base_url"] ||
          "";
        var fields = [
          { key: "adapter", label: __("适配器", "Adapter"), type: "text" },
          { key: "base_url", label: "Base URL", type: "text" },
          { key: "model", label: __("模型", "Model"), type: "text" },
          { key: "api_key", label: "API Key", type: "password" },
          {
            key: "thinking_enabled",
            label: __("思考模式", "Thinking Mode"),
            type: "select",
            options: ["true", "false"],
          },
          {
            key: "adapter_path",
            label: __("适配器路径", "Adapter Path"),
            type: "text",
          },
          {
            key: "context_window",
            label: __(
              "上下文窗口（token，留空按模型推断）",
              "Context window (tokens; empty = infer)",
            ),
            type: "text",
          },
          {
            key: "priority",
            label: __("AUTO 优先级（大者优先）", "AUTO priority (higher wins)"),
            type: "text",
          },
          {
            key: "vision",
            label: __("支持图片", "Vision"),
            type: "select",
            options: ["true", "false"],
          },
          {
            key: "audio",
            label: __("支持音频", "Audio"),
            type: "select",
            options: ["true", "false"],
          },
        ];
        var headerLabel = mL10n(src, "LLM Source: " + src);
        html += '<div class="card"><h2>' + escHtml(headerLabel) + "</h2>";
        fields.forEach((f) => {
          var fk = baseKey + "." + f.key;
          var fv = state.settings?.[fk] || "";
          var flabel = f.label;
          var fieldId = "inp-" + fk.replace(/\./g, "_");
          if (f.type === "select") {
            var fopts = "";
            f.options.forEach((o) => {
              fopts +=
                '<option value="' +
                o +
                '"' +
                (fv === o ? "selected" : "") +
                ">" +
                o +
                "</option>";
            });
            html +=
              "<label>" +
              flabel +
              '</label><select id="' +
              fieldId +
              '" onchange="markDirty(\'' +
              fk +
              '\')" style="margin-bottom:4px">' +
              fopts +
              "</select>";
          } else if (f.type === "password") {
            html +=
              "<label>" +
              flabel +
              '</label><div style="display:flex;gap:6px;align-items:center;margin-bottom:4px">' +
              '<input type="password" id="' +
              fieldId +
              '" value="' +
              escHtml(fv) +
              '" placeholder="' +
              __("输入 API Key", "Enter API Key") +
              '" onchange="markDirty(\'' +
              fk +
              '\')" style="flex:1;margin-bottom:0" autocomplete="new-password">' +
              '<button type="button" class="btn-sm" style="flex:0 0 auto" onclick="toggleSecretVisibility(\'' +
              fieldId +
              "')\">" +
              __("显示", "Show") +
              "</button></div>";
          } else {
            html +=
              "<label>" +
              flabel +
              '</label><input type="text" id="' +
              fieldId +
              '" value="' +
              escHtml(fv) +
              '" placeholder="' +
              __("输入", "Enter ") +
              flabel +
              '" onchange="markDirty(\'' +
              fk +
              '\')" style="margin-bottom:4px">';
          }
          html += PluginConfigForm.cfgWarningHtml(state.settingsWarnings?.[fk]);
        });
        html +=
          '<div style="display:flex;gap:8px;margin-top:8px">' +
          '<button class="btn btn-sm btn-ghost" style="border-color:var(--save-btn-border)" onclick="saveSetting(\'' +
          baseKey +
          ".adapter');saveSetting('" +
          baseKey +
          ".base_url');saveSetting('" +
          baseKey +
          ".model');saveSetting('" +
          baseKey +
          ".api_key');saveSetting('" +
          baseKey +
          ".adapter_path');var inp=document.getElementById('" +
          ("inp-" + baseKey + ".thinking_enabled").replace(/\./g, "_") +
          "');if(inp)saveSetting('" +
          baseKey +
          ".thinking_enabled');saveSetting('" +
          baseKey +
          ".context_window');saveSetting('" +
          baseKey +
          ".priority');saveSetting('" +
          baseKey +
          ".vision');saveSetting('" +
          baseKey +
          ".audio');toast('" +
          __("源", "Source") +
          " \\'" +
          src +
          "\\' " +
          __("已保存", "saved") +
          "')\">" +
          __("保存", "Save") +
          "</button>" +
          '<button class="btn btn-sm btn-danger" onclick="deleteSource(\'' +
          src +
          "')\">" +
          __("删除", "Delete") +
          "</button></div></div>";
      });
    if (
      Object.keys(sourceMap).length > 0 ||
      state.selectedSection === "core.llm"
    ) {
      html +=
        '<button class="btn btn-ghost btn-sm" onclick="showAddSourceDialog()" style="margin-bottom:16px">+ ' +
        __("添加 LLM 源", "Add LLM Source") +
        "</button>";
    }
    // MCP Servers
    if (
      state.selectedSection === "plugin.mcp" ||
      Object.keys(mcpServerMap).length > 0
    ) {
      html +=
        '<div class="card"><h2>' +
        __("MCP 服务器", "MCP Servers") +
        '</h2><p style="font-size:13px;color:var(--text-muted);margin-bottom:8px">' +
        __(
          "配置 Model Context Protocol 服务端连接",
          "Configure Model Context Protocol server connections",
        ) +
        "</p></div>";
      Object.keys(mcpServerMap)
        .sort()
        .forEach((srv) => {
          var baseKey = "plugin.mcp.servers." + srv;
          var fields = [
            { key: "command", label: __("启动命令", "Command"), type: "text" },
            { key: "url", label: "SSE URL", type: "text" },
            {
              key: "args",
              label: __("参数(JSON数组)", "Args (JSON array)"),
              type: "text",
            },
            {
              key: "env",
              label: __("环境变量(JSON数组)", "Env (JSON array)"),
              type: "text",
            },
          ];
          html += '<div class="card"><h2>' + escHtml(srv) + "</h2>";
          fields.forEach((f) => {
            var fk = baseKey + "." + f.key;
            var fv = state.settings?.[fk] || "";
            var fieldId = "inp-" + fk.replace(/\./g, "_");
            html +=
              "<label>" +
              f.label +
              '</label><input type="text" id="' +
              fieldId +
              '" value="' +
              escHtml(fv) +
              '" placeholder="' +
              __("输入", "Enter ") +
              f.label +
              '" onchange="markDirty(\'' +
              fk +
              '\')" style="margin-bottom:4px">' +
              PluginConfigForm.cfgWarningHtml(state.settingsWarnings?.[fk]);
          });
          html +=
            '<div style="display:flex;gap:8px;margin-top:8px">' +
            '<button class="btn btn-sm btn-ghost" style="border-color:var(--save-btn-border)" onclick="saveSetting(\'' +
            baseKey +
            ".command');saveSetting('" +
            baseKey +
            ".url');saveSetting('" +
            baseKey +
            ".args');saveSetting('" +
            baseKey +
            ".env');toast('MCP \\'" +
            srv +
            "\\' " +
            __("已保存", "saved") +
            "')\">" +
            __("保存", "Save") +
            "</button>" +
            '<button class="btn btn-sm btn-danger" onclick="deleteMCPServer(\'' +
            srv +
            "')\">" +
            __("删除", "Delete") +
            "</button></div></div>";
        });
      html +=
        '<button class="btn btn-ghost btn-sm" onclick="addMCPSource()" style="margin-bottom:16px">+ ' +
        __("添加 MCP 服务器", "Add MCP Server") +
        "</button>";
    }
  }
  html += "</div></div>";
  document.getElementById("view-settings").innerHTML = html;
  renderGuiPrefs();
  renderSettingsTabs();
  renderConnSection();
  loadGuiPrefs();
}

function markDirty(k) {
  var inp = document.getElementById("inp-" + k.replace(/\./g, "_"));
  if (inp) inp.style.borderColor = "var(--save-btn-border)";
}

async function saveSetting(k, force) {
  var inp = document.getElementById("inp-" + k.replace(/\./g, "_"));
  if (!inp) return;
  // 掩码占位符不是值：未改动密钥时静默跳过，绝不回传覆盖真值。
  if (PluginConfigForm.isSecretPlaceholderValue(inp.value)) return;
  var val;
  var m = state.meta?.[k];
  if (m?.type === "bool") {
    val = inp.checked ? "true" : "false";
  } else if (m?.type === "select") {
    val = inp.value;
  } else {
    var raw = inp.value;
    try {
      val = JSON.parse(raw);
    } catch (e) {
      val = raw;
    }
  }
  try {
    var payload = { key: k, value: val };
    if (force) payload.force = true;
    var r = await api("/settings", {
      method: "PUT",
      body: JSON.stringify(payload),
    });
    if (r && r.status === "confirm_required") {
      var msg = (r.warning && r.warning.message) || r.error || "配置不合规";
      if (
        await confirmDialog(
          __("配置校验失败 [ERROR]: ", "Config check failed [ERROR]: ") +
            msg +
            "\n\n" +
            __("仍要保存吗？", "Save anyway?"),
          true,
        )
      ) {
        return saveSetting(k, true);
      }
      return;
    }
    if (r.status === "ok") {
      inp.style.borderColor = "";
      state.settings[k] = val;
      state.settingsWarnings = state.settingsWarnings || {};
      if (r.warning) state.settingsWarnings[k] = r.warning;
      else delete state.settingsWarnings[k];
      if (r.warning) {
        toast(
          __("已保存（", "Saved (") +
            r.warning.level +
            "）：" +
            (r.warning.message || ""),
        );
      } else {
        toast(__("已保存: ", "Saved: ") + k);
      }
    } else {
      toast(__("保存失败: ", "Save failed: ") + (r.error || "unknown"), true);
    }
  } catch (e) {
    toast(__("保存失败: ", "Save failed: ") + e.message, true);
  }
}

function mL10n(key, fallback) {
  var meta = state.meta?.[key];
  if (meta?.display_name) return meta.display_name;
  return fallback || key;
}

function showAddSourceDialog() {
  var name = prompt(
    __(
      "输入新 LLM 源名称（如 openai、anthropic）:",
      "Enter new LLM source name (e.g. openai, anthropic):",
    ),
  );
  if (!name || !name.trim()) return;
  name = name
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9_]/g, "_");
  if (!name) {
    toast(__("名称无效", "Invalid name"), true);
    return;
  }
  var keys = [
    "base_url",
    "model",
    "api_key",
    "adapter",
    "adapter_path",
    "thinking_enabled",
    "context_window",
    "priority",
    "vision",
    "audio",
  ];
  var values = {
    base_url: "https://api." + name + ".com",
    model: "",
    api_key: "",
    adapter: name,
    adapter_path: "",
    thinking_enabled: "false",
    context_window: "",
    priority: "0",
    vision: "false",
    audio: "false",
  };
  var promises = keys.map((f) =>
    api("/settings", {
      method: "PUT",
      body: JSON.stringify({
        key: "core.llm.sources." + name + "." + f,
        value: values[f],
      }),
    }),
  );
  Promise.all(promises)
    .then(() => {
      toast(
        __("源", "Source") +
          ' "' +
          name +
          '" ' +
          __("已创建，请配置各项参数", "created, please configure parameters"),
      );
      renderAll();
    })
    .catch((e) => {
      toast(__("创建失败: ", "Create failed: ") + e.message, true);
    });
}

async function deleteSource(name) {
  if (
    !(await confirmDialog(
      __("确认删除源", "Are you sure to delete source") + ' "' + name + '"?',
      true,
    ))
  )
    return;
  var base = "core.llm.sources." + name;
  var fields = [
    "adapter",
    "base_url",
    "model",
    "api_key",
    "thinking_enabled",
    "adapter_path",
    "context_window",
    "priority",
    "vision",
    "audio",
  ];
  try {
    for (var f of fields) {
      await api("/settings", {
        method: "PUT",
        body: JSON.stringify({ key: base + "." + f, value: null }),
      });
    }
    toast(__("源", "Source") + ' "' + name + '" ' + __("已删除", "deleted"));
    renderAll();
  } catch (e) {
    toast(__("删除失败: ", "Delete failed: ") + e.message, true);
  }
}

function addMCPSource() {
  var name = prompt(__("输入新 MCP 服务器名称:", "Enter new MCP server name:"));
  if (!name || !name.trim()) return;
  name = name
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9_]/g, "_");
  if (!name) {
    toast(__("名称无效", "Invalid name"), true);
    return;
  }
  var fields = ["command", "url", "args", "env"];
  var values = { command: "", url: "", args: "[]", env: "[]" };
  var promises = fields.map((f) =>
    api("/settings", {
      method: "PUT",
      body: JSON.stringify({
        key: "plugin.mcp.servers." + name + "." + f,
        value: values[f],
      }),
    }),
  );
  Promise.all(promises)
    .then(() => {
      toast(
        "MCP " +
          __("服务器", "server") +
          ' "' +
          name +
          '" ' +
          __("已创建", "created"),
      );
      renderAll();
    })
    .catch((e) => {
      toast(__("创建失败: ", "Create failed: ") + e.message, true);
    });
}

async function deleteMCPServer(name) {
  if (
    !(await confirmDialog(
      __("确认删除 MCP 服务器", "Are you sure to delete MCP server") +
        ' "' +
        name +
        '"?',
      true,
    ))
  )
    return;
  var fields = ["command", "url", "args", "env"];
  try {
    for (var f of fields) {
      await api("/settings", {
        method: "PUT",
        body: JSON.stringify({
          key: "plugin.mcp.servers." + name + "." + f,
          value: null,
        }),
      });
    }
    toast(
      "MCP " +
        __("服务器", "server") +
        ' "' +
        name +
        '" ' +
        __("已删除", "deleted"),
    );
    renderAll();
  } catch (e) {
    toast(__("删除失败: ", "Delete failed: ") + e.message, true);
  }
}

// ===== Adapters =====
async function renderAdapters() {
  var html = "";
  try {
    var r = await api("/adapters");
    var adapters = r.adapters || [];
    window._adapters = adapters;
    html +=
      '<div class="card"><h2>' +
      __("已加载的适配器", "Loaded Adapters") +
      " (" +
      adapters.length +
      ")</h2>";
    if (adapters.length === 0) {
      html += '<p class="muted"">' + __("暂无适配器", "No adapters") + "</p>";
    } else {
      html +=
        "<table><tr><th>" +
        __("名称", "Name") +
        "</th><th>" +
        __("版本", "Version") +
        "</th><th>" +
        __("操作", "Actions") +
        "</th></tr>";
      adapters.forEach((a) => {
        html +=
          "<tr><td>" +
          escHtml(a.name) +
          "</td><td>" +
          escHtml(a.version || "-") +
          "</td>" +
          '<td><button class="btn btn-danger btn-sm" onclick="deleteAdapter(\'' +
          escHtml(a.name) +
          "')\">" +
          __("删除", "Delete") +
          "</button></td></tr>";
      });
      html += "</table>";
    }
    html += "</div>";
    html +=
      '<div class="card"><h2>' +
      __("上传新适配器", "Upload New Adapter") +
      "</h2>" +
      "<label>" +
      __("适配器名称（不带 .lua）", "Adapter name (without .lua)") +
      "</label>" +
      '<input id="adapter-name" placeholder="' +
      __("如 openai", "e.g. openai") +
      '">' +
      "<label>" +
      __("Lua 脚本代码", "Lua Script Code") +
      "</label>" +
      '<textarea id="adapter-code" rows="12" placeholder="-- ' +
      __("返回一个适配器表", "return an adapter table") +
      '\nreturn {\n  name = &quot;openai&quot;,\n  version = &quot;1.0&quot;,\n  transform_request = function(raw) ... end,\n  transform_response = function(raw) ... end,\n}"></textarea>' +
      '<button class="btn btn-primary" onclick="uploadAdapter()">' +
      __("上传", "Upload") +
      "</button></div>";
  } catch (e) {
    html +=
      '<div class="card"><p class="muted"">' +
      __("加载适配器失败: ", "Failed to load adapters: ") +
      escHtml(e.message) +
      "</p></div>";
  }
  document.getElementById("view-adapters").innerHTML = html;
}

async function uploadAdapter() {
  var name = document.getElementById("adapter-name")?.value;
  var code = document.getElementById("adapter-code")?.value;
  if (!name || !code) {
    toast(__("名称和代码不能为空", "Name and code cannot be empty"), true);
    return;
  }
  try {
    var r = await api("/adapters", {
      method: "POST",
      body: JSON.stringify({ name: name, code: code }),
    });
    if (r.status === "loaded") {
      toast(
        __("适配器", "Adapter") + ' "' + name + '" ' + __("已加载", "loaded"),
      );
      renderAdapters();
    } else {
      toast(__("上传失败: ", "Upload failed: ") + (r.error || "unknown"), true);
    }
  } catch (e) {
    toast(__("上传失败: ", "Upload failed: ") + e.message, true);
  }
}

async function deleteAdapter(name) {
  if (
    !(await confirmDialog(
      __("确定删除适配器", "Are you sure to delete adapter") +
        ' "' +
        name +
        '"？',
      true,
    ))
  )
    return;
  try {
    var r = await api("/adapters/" + encodeURIComponent(name), {
      method: "DELETE",
    });
    if (r.status === "deleted") {
      toast(
        __("适配器", "Adapter") + ' "' + name + '" ' + __("已删除", "deleted"),
      );
      renderAdapters();
    } else {
      toast(__("删除失败", "Delete failed"), true);
    }
  } catch (e) {
    toast(__("删除失败: ", "Delete failed: ") + e.message, true);
  }
}

// ===== Init =====

(async () => {
  if (
    window.homeagent &&
    window.homeagent.pet &&
    window.homeagent.pet.onOpenSettings
  ) {
    window.homeagent.pet.onOpenSettings(() => {
      switchView("settings");
      setTimeout(() => {
        var el = document.getElementById("gui-pet-card");
        if (el) el.scrollIntoView({ block: "start" });
      }, 150);
    });
  }
  var data = await window.homeagent.connections.list();
  state.connections = data.connections || [];
  if (data.currentId)
    state.currentConn =
      state.connections.find((c) => c.id === data.currentId) || null;
  if (state.currentConn) {
    await syncConnAuth();
    connectSSE();
    await loadChatHistory();
    doRenderAll();
    startUptimeTicker();
    setInterval(doRenderAll, 15000);
    // 系统通知：探测可用性 + 接点击跳转（放在连上之后，避免无连接时空转）
    if (window.homeagent && window.homeagent.notify) {
      try {
        const sup = await window.homeagent.notify.supported();
        state._notifySupported = !!(sup && sup.supported);
      } catch (e) {
        state._notifySupported = false;
      }
      window.homeagent.notify.onClicked(onNotifyClicked);
    }
  } else {
    renderAll();
    updateConnIndicator();
  }
})();

// ===== Connection Management =====
function updateConnIndicator() {
  var el = document.getElementById("conn-name-display");
  var dot = document.getElementById("conn-dot");
  // rail-conn-dot（侧栏底部的裸状态点）已随顶栏重构移除 ——
  // 连接胶囊本身现在就在侧栏底栏，不需要两个地方重复表状态。
  if (!el || !dot) return;
  if (state.currentConn) {
    el.textContent = state.currentConn.name;
    var cls =
      state.status.status === "running" ? "dot-green pulse" : "dot-yellow";
    dot.className = "status-dot " + cls;
  } else {
    el.textContent = __("未连接", "Not connected");
    dot.className = "status-dot dot-gray";
  }
}

function goSettingsConn() {
  switchView("settings");
  renderConnSection();
}

// ===== 客户端偏好（开机自启/静默启动/退出进托盘/桌宠） =====
var guiPrefs = { autoLaunch: false, silentStart: false, exitToTray: true };
var petCache = { loaded: false, loading: false, pets: [] };

async function loadPetList(force) {
  if (!window.homeagent || !window.homeagent.pet) return;
  if (petCache.loading || (petCache.loaded && !force)) return;
  petCache.loading = true;
  try {
    var list = await window.homeagent.pet.list();
    petCache.pets = Array.isArray(list) ? list : [];
    petCache.loaded = true;
  } catch (e) {
    petCache.loaded = true;
  } finally {
    petCache.loading = false;
    renderGuiPrefs();
  }
}

async function petSetConfig(patch, silent) {
  if (!window.homeagent || !window.homeagent.pet) return;
  try {
    var r = await window.homeagent.pet.setConfig(patch || {});
    if (r && r.prefs) guiPrefs = r.prefs;
    if (r && Array.isArray(r.pets)) {
      petCache.pets = r.pets;
      petCache.loaded = true;
    }
    if (!silent) toast(__("已保存", "Saved"));
    renderGuiPrefs();
  } catch (e) {
    toast(
      __("保存桌宠配置失败: ", "Save pet prefs failed: ") + e.message,
      true,
    );
  }
}

function petPreviewState(state) {
  if (!state) return;
  try {
    if (window.homeagent && window.homeagent.pet) {
      window.homeagent.pet.previewState(state);
    }
  } catch (e) {}
}

async function petToggleEnabled(on) {
  var dp = guiPrefs.desktopPet || {};
  if (!on) {
    await petSetConfig({ enabled: false });
    return;
  }
  if (!petCache.loaded) await loadPetList(true);
  var petId = dp.petId || "";
  if (!petId || !petCache.pets.some((p) => p.id === petId)) {
    petId = petCache.pets.length ? petCache.pets[0].id : "";
  }
  if (!petId) {
    toast(
      __(
        "未找到 PetDex 桌宠，请先导入宠物包（pet.json + spritesheet.webp）",
        "No PetDex pet found; import a pet pack first (pet.json + spritesheet.webp)",
      ),
      true,
    );
    renderGuiPrefs();
    return;
  }
  await petSetConfig({ enabled: true, petId: petId });
}

function petSelectChange(value) {
  petSetConfig({ petId: value });
}

function petScaleChange(value) {
  var v = parseFloat(value);
  if (!isFinite(v)) return;
  var disp = document.getElementById("pet-scale-value");
  if (disp) disp.textContent = v.toFixed(2) + "×";
}

function petScaleCommit(value) {
  var v = parseFloat(value);
  if (!isFinite(v)) return;
  petSetConfig({ scale: Math.max(0.35, Math.min(1.6, v)) });
}

function petToggleClickThrough(on) {
  petSetConfig({ clickThrough: !!on });
}

async function petImport(kind) {
  if (!window.homeagent || !window.homeagent.pet) return;
  try {
    var fn =
      kind === "zip"
        ? window.homeagent.pet.importZip
        : window.homeagent.pet.importFolder;
    var r = await fn();
    if (!r || r.canceled) return;
    if (!r.ok) {
      toast(__("导入失败: ", "Import failed: ") + (r.error || "unknown"), true);
      if (Array.isArray(r.pets)) {
        petCache.pets = r.pets;
        petCache.loaded = true;
      }
      return;
    }
    petCache.pets = Array.isArray(r.pets) ? r.pets : petCache.pets;
    petCache.loaded = true;
    await loadGuiPrefs();
    toast(__("已导入桌宠: ", "Imported pet: ") + (r.displayName || r.petId));
    renderGuiPrefs();
  } catch (e) {
    toast(__("导入失败: ", "Import failed: ") + e.message, true);
  }
}
async function loadGuiPrefs() {
  try {
    if (window.homeagent && window.homeagent.prefs) {
      guiPrefs = (await window.homeagent.prefs.get()) || guiPrefs;
    }
  } catch (e) {}
}
async function saveGuiPrefs(key, val) {
  var next = Object.assign({}, guiPrefs, { [key]: val });
  try {
    if (window.homeagent && window.homeagent.prefs) {
      guiPrefs = (await window.homeagent.prefs.set(next)) || next;
    } else {
      guiPrefs = next;
    }
  } catch (e) {
    toast(__("保存偏好失败: ", "Save prefs failed: ") + e.message, true);
    return;
  }
  toast(__("已保存", "Saved"));
  renderGuiPrefs();
}
function renderGuiPrefs() {
  var el = document.getElementById("gui-prefs");
  if (!el) return;
  function sw(key, label, desc, onchange) {
    return (
      '<div class="pref-row" style="margin:8px 0;display:flex;justify-content:space-between;align-items:center">' +
      "<div><div>" +
      label +
      "</div>" +
      (desc
        ? '<div style="font-size:13px;color:var(--text-muted)">' +
          desc +
          "</div>"
        : "") +
      "</div>" +
      '<label class="switch"><input type="checkbox" ' +
      (guiPrefs[key] ? "checked" : "") +
      ' onchange="' +
      onchange +
      '"><span></span></label></div>'
    );
  }
  el.innerHTML =
    '<div class="card" id="gui-prefs-card"><h2>' +
    __("客户端偏好", "Client Preferences") +
    "</h2>" +
    sw(
      "autoLaunch",
      __("开机自启", "Auto launch on start"),
      __("登录后自动启动 HologramAgent（静默）", "Start silently at login"),
      "saveGuiPrefs('autoLaunch', this.checked)",
    ) +
    sw(
      "silentStart",
      __("静默启动", "Silent start"),
      __("启动时不显示主窗口，驻留托盘后台运行", "Start hidden, keep in tray"),
      "saveGuiPrefs('silentStart', this.checked)",
    ) +
    sw(
      "exitToTray",
      __("退出进托盘", "Exit to tray"),
      __("关闭窗口时驻留托盘而不是退出", "Closing window keeps app in tray"),
      "saveGuiPrefs('exitToTray', this.checked)",
    ) +
    "</div>" +
    petCardHtml();
  if (
    !petCache.loaded &&
    !petCache.loading &&
    window.homeagent &&
    window.homeagent.pet
  ) {
    loadPetList(false);
  }
}

function petCardHtml() {
  var dp = guiPrefs.desktopPet || {};
  var pets = petCache.pets || [];
  var currentId = dp.petId || "";
  var selected = null;
  for (var i = 0; i < pets.length; i++) {
    if (pets[i].id === currentId) {
      selected = pets[i];
      break;
    }
  }
  var opts =
    '<option value="">' + __("请选择桌宠", "Select a pet") + "</option>";
  pets.forEach((p) => {
    opts +=
      '<option value="' +
      escHtml(p.id) +
      '"' +
      (p.id === currentId ? " selected" : "") +
      ">" +
      escHtml(p.displayName || p.id) +
      " (" +
      escHtml(p.id) +
      ")</option>";
  });
  if (currentId && !selected) {
    opts +=
      '<option value="' +
      escHtml(currentId) +
      '" selected>' +
      escHtml(currentId) +
      __("（未找到）", " (not found)") +
      "</option>";
  }
  var petStates = [
    ["idle", __("待机", "Idle")],
    ["review", __("思考", "Review")],
    ["running", __("工作", "Running")],
    ["waiting", __("等待", "Waiting")],
    ["waving", __("招手", "Waving")],
    ["jumping", __("跳跃", "Jumping")],
    ["failed", __("失败", "Failed")],
    ["running-right", __("右跑", "Run Right")],
    ["running-left", __("左跑", "Run Left")],
  ];
  var stateBtns = petStates
    .map(
      (s) =>
        '<button class="btn btn-ghost btn-sm" onclick="petPreviewState(\'' +
        s[0] +
        "')\">" +
        s[1] +
        "</button>",
    )
    .join(" ");
  var scale = Number.isFinite(dp.scale) ? dp.scale : 0.75;
  var desc =
    selected && selected.description
      ? '<div style="font-size:13px;color:var(--text-muted);margin-top:6px">' +
        escHtml(selected.description) +
        "</div>"
      : "";
  var sourceHint =
    pets.length === 0
      ? '<div style="font-size:13px;color:var(--text-muted);margin-top:8px">' +
        __(
          "未发现 PetDex 桌宠。把宠物包放到 ~/.petdex/pets/<id>/（pet.json + spritesheet.webp），或点击下方导入，也可运行 npx petdex install deepseek。",
          "No PetDex pets found. Put a pack under ~/.petdex/pets/<id>/ (pet.json + spritesheet.webp), import below, or run npx petdex install deepseek.",
        ) +
        "</div>"
      : "";
  return (
    '<div class="card" id="gui-pet-card"><h2>' +
    __("桌宠（PetDex 统一格式）", "Desktop Pet (PetDex)") +
    "</h2>" +
    '<div class="pref-row" style="margin:8px 0;display:flex;justify-content:space-between;align-items:center">' +
    "<div><div>" +
    __("启用桌宠", "Enable desktop pet") +
    "</div>" +
    '<div style="font-size:13px;color:var(--text-muted)">' +
    __(
      "独立透明悬浮窗，随对话状态切换待机/思考/工作/招手/失败动作",
      "Transparent overlay whose animation follows chat state",
    ) +
    "</div></div>" +
    '<label class="switch"><input type="checkbox" ' +
    (dp.enabled ? "checked" : "") +
    ' onchange="petToggleEnabled(this.checked)"><span></span></label></div>' +
    '<div style="display:flex;gap:8px;align-items:center;margin:10px 0">' +
    '<label style="min-width:88px">' +
    __("宠物", "Pet") +
    "</label>" +
    '<select id="pet-select" style="flex:1" onchange="petSelectChange(this.value)">' +
    opts +
    "</select>" +
    '<button class="btn btn-ghost btn-sm" onclick="loadPetList(true)">' +
    __("刷新", "Refresh") +
    "</button></div>" +
    desc +
    '<div style="display:flex;gap:8px;align-items:center;margin:10px 0">' +
    '<label style="min-width:88px">' +
    __("缩放", "Scale") +
    "</label>" +
    '<input id="pet-scale" type="range" min="0.4" max="1.5" step="0.05" value="' +
    scale +
    '" style="flex:1" oninput="petScaleChange(this.value)" onchange="petScaleCommit(this.value)">' +
    '<span id="pet-scale-value" style="width:48px;text-align:right">' +
    scale.toFixed(2) +
    "×</span></div>" +
    '<div class="pref-row" style="margin:8px 0;display:flex;justify-content:space-between;align-items:center">' +
    "<div>" +
    __("鼠标穿透", "Click-through") +
    "</div>" +
    '<label class="switch"><input type="checkbox" ' +
    (dp.clickThrough ? "checked" : "") +
    ' onchange="petToggleClickThrough(this.checked)"><span></span></label></div>' +
    '<div style="display:flex;gap:8px;flex-wrap:wrap;margin:10px 0">' +
    '<button class="btn btn-ghost btn-sm" onclick="petImport(\'folder\')">' +
    __("导入文件夹", "Import folder") +
    "</button>" +
    '<button class="btn btn-ghost btn-sm" onclick="petImport(\'zip\')">' +
    __("导入 ZIP", "Import ZIP") +
    "</button>" +
    '<span style="margin-left:auto;color:var(--text-muted);font-size:12px">' +
    __("共 ", "Total ") +
    pets.length +
    __(" 个", "") +
    "</span></div>" +
    '<div style="display:flex;gap:6px;flex-wrap:wrap;align-items:center;margin:10px 0">' +
    '<span style="color:var(--text-muted);font-size:13px">' +
    __("动作预览:", "Preview:") +
    "</span>" +
    stateBtns +
    "</div>" +
    '<div style="font-size:12px;color:var(--text-muted);margin-top:8px">' +
    __(
      "桌宠窗口左键拖动；单击播放动作；双击打开主界面；右键打开菜单",
      "Drag with left mouse; click to react; double-click opens main window; right-click shows menu",
    ) +
    "</div>" +
    sourceHint +
    "</div>"
  );
}
function renderConnSection() {
  var cont = document.getElementById("conn-manager");
  if (!cont) return;
  cont.innerHTML = "";
  if (state.connections.length === 0) {
    cont.innerHTML +=
      '<div class="card"><p class="muted"">' +
      __(
        "暂无后端连接，添加一个以开始使用",
        "No backend connections yet. Add one to get started.",
      ) +
      "</p></div>";
  } else {
    state.connections.forEach((c) => {
      var div = document.createElement("div");
      div.className =
        "conn-item " +
        (state.currentConn && state.currentConn.id === c.id ? "active" : "");
      div.innerHTML =
        '<span class="status-dot ' +
        (state.currentConn && state.currentConn.id === c.id
          ? "dot-green"
          : "dot-gray") +
        '"></span>' +
        '<div class="conn-info"><div class="conn-name">' +
        escHtml(c.name) +
        (c.gateway
          ? ' <span class="gw-badge">' + __("总网关", "Gateway") + "</span>"
          : "") +
        '</div><div class="conn-url">' +
        escHtml(c.url) +
        "</div></div>" +
        '<div class="conn-actions">' +
        '<button class="btn btn-ghost btn-sm" onclick="selectConnection(\'' +
        c.id +
        "')\">" +
        __("连接", "Connect") +
        "</button> " +
        '<button class="btn btn-ghost btn-sm" onclick="editConnection(\'' +
        c.id +
        "', event)\">" +
        __("编辑", "Edit") +
        "</button> " +
        '<button class="btn btn-danger btn-sm" onclick="deleteConnection(\'' +
        c.id +
        "', event)\">" +
        __("删除", "Delete") +
        "</button></div>";
      cont.appendChild(div);
    });
  }
  var form = document.createElement("div");
  form.className = "conn-form";
  form.id = "conn-form";
  form.style.display = "none";
  form.innerHTML =
    '<h3 id="conn-form-title">' +
    __("添加连接", "Add Connection") +
    "</h3>" +
    "<label>" +
    __("名称", "Name") +
    '</label><input id="conn-name" placeholder="My HologramAgent">' +
    "<label>" +
    __("连接类型", "Type") +
    '</label><select id="conn-type" onchange="toggleConnType()">' +
    '<option value="webui">WebUI (HTTP)</option>' +
    '<option value="cli">CLI (unix socket)</option></select>' +
    '<div id="conn-addr-webui"><label>' +
    __("地址", "URL") +
    '</label><input id="conn-url" placeholder="http://localhost:18080"></div>' +
    '<div id="conn-addr-cli" style="display:none"><label>' +
    __("Socket 路径", "Socket Path") +
    '</label><input id="conn-sock" placeholder="C:\\path\\to\\cli.sock"></div>' +
    // ★ 认证方式二选一（对齐后端 requireAPI 的语义）：
    //
    //   服务端 requireAPI 是 validAPIKey(r) || validSession(r) ——
    //   **两把钥匙开同一扇门**。以前表单把"账号密码"和"API 密钥"都摊开，
    //   让人以为要同时填。改成单选：选账号密码就只填账号密码，
    //   选 API 密钥就只填密钥。
    '<div id="conn-auth-webui">' +
    '<div class="conn-authmode" id="conn-authmode">' +
    '<label><input type="radio" name="conn-authmode" value="password" checked onchange="toggleAuthMode()"><span>' +
    __("WebUI 账号密码", "WebUI account / password") +
    "</span></label>" +
    '<label><input type="radio" name="conn-authmode" value="apikey" onchange="toggleAuthMode()"><span>' +
    __("API 密钥", "API key") +
    "</span></label>" +
    "</div>" +
    '<div id="conn-auth-password">' +
    "<label>" +
    __("WebUI 账号", "WebUI Username") +
    ' <span style="color:var(--text-muted);font-weight:400">(' +
    __("自动登录第二层网关", "auto-login 2nd gateway") +
    ")</span></label>" +
    '<input id="conn-user" placeholder="admin">' +
    "<label>" +
    __("密码", "Password") +
    '</label><input id="conn-pass" type="password" placeholder="••••">' +
    '<div style="display:flex;gap:6px;align-items:center;padding:4px 0 8px;color:var(--text-secondary);font-size:12px">' +
    '<input type="checkbox" id="conn-gw" onchange="toggleGwFields()" style="width:auto;margin:0">' +
    '<label for="conn-gw" style="margin:0;font-size:12px">' +
    __("经过总网关（可选）", "Via gateway (optional)") +
    "</label>" +
    "</div>" +
    '<div id="conn-gw-fields" style="display:none">' +
    "<label>" +
    __("总网关 Cookie", "Gateway Cookie") +
    ' <span style="color:var(--text-muted);font-weight:400">(' +
    __("登录窗口自动抓取", "auto-captured by login window") +
    ")</span></label>" +
    '<textarea id="conn-cookie" rows="2" placeholder="sl-session=...; gateway_session=..." style="min-height:40px"></textarea>' +
    '<div style="display:flex;gap:6px;align-items:center;margin-bottom:10px">' +
    '<button class="btn btn-ghost btn-sm" onclick="openLoginWindow()">' +
    __(
      "打开登录窗口（自动抓取 Cookie）",
      "Open login window (auto-grab cookies)",
    ) +
    "</button>" +
    "</div>" +
    "</div>" +
    "</div>" + // #conn-auth-password
    "</div>" + // #conn-auth-webui
    "<label>" +
    __("额外请求头 JSON", "Extra Headers JSON") +
    ' <span style="color:var(--text-muted);font-weight:400">(' +
    __("可选", "optional") +
    ")</span></label>" +
    '<input id="conn-headers" placeholder=\'{"X-Api-Key":"..."}\'>' +
    '<div id="conn-apikey-wrap">' +
    "<label>" +
    __("API 密钥", "API Key") +
    "</label>" +
    '<input id="conn-key" type="password" placeholder="sk-...">' +
    "</div>" +
    '<div class="conn-form-actions">' +
    '<button class="btn btn-ghost" onclick="cancelConnForm()">' +
    __("取消", "Cancel") +
    "</button>" +
    '<button class="btn btn-primary" onclick="saveConnForm()" id="conn-save-btn">' +
    __("保存", "Save") +
    "</button></div>";
  cont.appendChild(form);
  var addBtn = document.createElement("button");
  addBtn.className = "btn btn-primary";
  addBtn.id = "conn-add-btn";
  addBtn.textContent = "+ " + __("添加连接", "Add Connection");
  addBtn.style.marginTop = "8px";
  addBtn.onclick = showConnForm;
  cont.appendChild(addBtn);
}

function toggleConnType() {
  var t = document.getElementById("conn-type").value;
  document.getElementById("conn-addr-webui").style.display =
    t === "cli" ? "none" : "block";
  document.getElementById("conn-addr-cli").style.display =
    t === "cli" ? "block" : "none";
  document.getElementById("conn-auth-webui").style.display =
    t === "cli" ? "none" : "block";
  toggleGwFields();
  toggleAuthMode();
}

// toggleAuthMode：账号密码 / API 密钥 二选一。
//
// CLI 类型不走这个选择（它只用 API 密钥），所以把单选组藏起来。
function toggleAuthMode() {
  var t = (document.getElementById("conn-type") || {}).value || "webui";
  var mode = "password";
  var radios = document.querySelectorAll("input[name=conn-authmode]");
  for (var i = 0; i < radios.length; i++) {
    if (radios[i].checked) mode = radios[i].value;
  }
  var modeBox = document.getElementById("conn-authmode");
  if (modeBox) modeBox.style.display = t === "cli" ? "none" : "flex";
  var pwdBox = document.getElementById("conn-auth-password");
  if (pwdBox)
    pwdBox.style.display =
      t === "webui" && mode === "password" ? "block" : "none";
  var keyWrap = document.getElementById("conn-apikey-wrap");
  if (keyWrap)
    keyWrap.style.display = t === "cli" || mode === "apikey" ? "block" : "none";
}

// setAuthMode 设置单选项（表单初始化/编辑回填用）。
function setAuthMode(mode) {
  var radios = document.querySelectorAll("input[name=conn-authmode]");
  for (var i = 0; i < radios.length; i++) {
    radios[i].checked = radios[i].value === mode;
  }
  toggleAuthMode();
}

function toggleGwFields() {
  var gw = document.getElementById("conn-gw");
  var fields = document.getElementById("conn-gw-fields");
  if (gw && fields) fields.style.display = gw.checked ? "block" : "none";
}

async function openLoginWindow(useForm) {
  if (useForm === undefined) useForm = true;
  var url, us, ps;
  if (useForm) {
    url = document.getElementById("conn-url").value.trim().replace(/\/+$/, "");
    us = document.getElementById("conn-user").value.trim();
    ps = document.getElementById("conn-pass").value;
  } else {
    url = arguments[1];
    us = arguments[2] || "";
    ps = arguments[3] || "";
  }
  if (!url) {
    toast(__("请先填写地址", "Set URL first"), true);
    return;
  }
  var handled = false;
  window.homeagent.webui.onLoginResult((d) => {
    if (handled) return;
    handled = true;
    if (window.homeagent && window.homeagent.log)
      window.homeagent.log(
        "r: login-result ok=" + (d && d.ok) + " count=" + (d && d.count),
      );
    if (_loginWaitRes) {
      var r = _loginWaitRes;
      _loginWaitRes = null;
      r(d);
      return;
    }
    if (!d || !d.ok) {
      toast(
        __("未取得 Cookie: ", "No cookies: ") + ((d && d.error) || "unknown"),
        true,
      );
      return;
    }
    var form = document.getElementById("conn-form");
    var editing = form && form.style.display === "block";
    if (editing) {
      document.getElementById("conn-cookie").value = d.cookie || "";
      toast(
        __("已取得 ", "Got ") +
          (d.count || 0) +
          __(" 个 Cookie，点保存生效", " cookies, click Save to apply"),
      );
      return;
    }
    if (
      state.currentConn &&
      d.url.replace(/\/+$/, "") === state.currentConn.url
    ) {
      window.homeagent.connections
        .update(state.currentConn.id, { cookie: d.cookie || "" })
        .then((data) => {
          state.connections = data.connections;
          state.currentConn =
            data.connections.find((c) => c.id === data.currentId) ||
            state.currentConn;
          updateConnIndicator();
          return syncConnAuth();
        })
        .then(() => {
          toast(
            __(
              "总网关 Cookie 已自动生效",
              "Gateway cookie applied automatically",
            ),
          );
          if (state.messages.length === 0)
            loadChatHistory()
              .then(() => {
                rerenderChat();
              })
              .catch(() => {});
          return null;
        })
        .catch((e) => {
          toast(
            __("应用 Cookie 失败: ", "Apply cookie failed: ") + e.message,
            true,
          );
        });
    } else {
      toast(
        __(
          "已获得 Cookie（请切换到对应连接后保存）",
          "Cookies acquired (switch to the matching connection to save)",
        ),
        false,
      );
    }
  });
  var r = await window.homeagent.webui.openLogin(url, us, ps);
  if (!r || !r.ok)
    toast(
      __("无法打开登录窗口: ", "Cannot open login window: ") +
        ((r && r.error) || ""),
      true,
    );
}

function showConnForm() {
  editingConnId = null;
  document.getElementById("conn-form-title").textContent = __(
    "添加连接",
    "Add Connection",
  );
  document.getElementById("conn-name").value = "";
  document.getElementById("conn-url").value = "http://localhost:18080";
  document.getElementById("conn-sock").value = "";
  document.getElementById("conn-key").value = "";
  document.getElementById("conn-user").value = "";
  document.getElementById("conn-pass").value = "";
  document.getElementById("conn-cookie").value = "";
  document.getElementById("conn-headers").value = "";
  document.getElementById("conn-gw").checked = false;
  toggleGwFields();
  document.getElementById("conn-type").value = "webui";
  setAuthMode("password");
  toggleConnType();
  document.getElementById("conn-form").style.display = "block";
  document.getElementById("conn-add-btn").style.display = "none";
}

function editConnection(id, e) {
  if (e) e.stopPropagation();
  var c = state.connections.find((x) => x.id === id);
  if (!c) return;
  editingConnId = id;
  document.getElementById("conn-form-title").textContent = __(
    "编辑连接",
    "Edit Connection",
  );
  document.getElementById("conn-name").value = c.name;
  document.getElementById("conn-url").value = c.url || "http://localhost:18080";
  document.getElementById("conn-sock").value = c.socketPath || "";
  document.getElementById("conn-key").value = c.apiKey;
  document.getElementById("conn-user").value = c.username || "";
  document.getElementById("conn-pass").value = c.password || "";
  document.getElementById("conn-cookie").value = c.cookie || "";
  document.getElementById("conn-headers").value = c.headers || "";
  document.getElementById("conn-gw").checked = !!(c.gateway || c.cookie);
  toggleGwFields();
  document.getElementById("conn-type").value =
    c.type === "cli" ? "cli" : "webui";
  // 回填时按已有凭据选模式（两者都有时优先账号密码，因为它能自动登录网关）
  setAuthMode(
    c.username || c.password ? "password" : c.apiKey ? "apikey" : "password",
  );
  toggleConnType();
  document.getElementById("conn-form").style.display = "block";
  document.getElementById("conn-add-btn").style.display = "none";
}

function cancelConnForm() {
  document.getElementById("conn-form").style.display = "none";
  document.getElementById("conn-add-btn").style.display = "block";
}

async function selectConnection(id) {
  if (state.eventSource) {
    state.eventSource.close();
    state.eventSource = null;
  }
  var data = await window.homeagent.connections.setCurrent(id);
  state.currentConn = data.connections.find((c) => c.id === id) || null;
  state.connections = data.connections;
  state.messages = [];
  updateConnIndicator();
  await syncConnAuth();
  connectSSE();
  await loadChatHistory();
  doRenderAll();
  startUptimeTicker();
  switchView("chat");
  renderConnSection();
}

async function deleteConnection(id, e) {
  if (e) e.stopPropagation();
  if (
    !(await confirmDialog(
      __("确定删除此连接？", "Delete this connection?"),
      true,
    ))
  )
    return;
  var wasCurrent = state.currentConn && state.currentConn.id === id;
  var data = await window.homeagent.connections.delete(id);
  state.connections = data.connections;
  state.currentConn = data.currentId
    ? state.connections.find((c) => c.id === data.currentId)
    : null;
  if (wasCurrent && state.eventSource) {
    state.eventSource.close();
    state.eventSource = null;
  }
  if (state.currentConn) {
    updateConnIndicator();
    doRenderAll();
    syncConnAuth();
    connectSSE();
  } else {
    updateConnIndicator();
    if (window.homeagent.webui)
      await window.homeagent.webui.setAuth("", "", "", "", "");
  }
  renderConnSection();
}

var editingConnId = null;
var _loginWaitRes = null;

function waitLogin() {
  return new Promise((res) => {
    _loginWaitRes = res;
  });
}

async function syncConnAuth() {
  var c = state.currentConn;
  if (!c || c.type !== "webui" || !c.url) {
    if (window.homeagent.webui)
      await window.homeagent.webui.setAuth("", "", "", "", "");
    return true;
  }
  var headers = {};
  if (c.headers) {
    try {
      headers = JSON.parse(c.headers) || {};
    } catch (e) {}
  }
  // API 密钥模式下，主进程 authRule 也必须拿到 X-API-Key：
  // 插件 UI（如 /qq/）是独立新窗口，它加载的 CSS/JS 等子资源由 Electron 网络栈
  // 直接发出，不带渲染层 api() 的显式请求头，缺 key 会被反代 401 → 无样式裸 HTML。
  if (c.apiKey) {
    var hasApiKeyHeader = Object.keys(headers).some(
      (k) => k.toLowerCase() === "x-api-key",
    );
    if (!hasApiKeyHeader) headers["X-API-Key"] = c.apiKey;
  }
  var r = await window.homeagent.webui.setAuth(
    c.url,
    c.cookie || "",
    headers,
    c.username || "",
    c.password || "",
  );
  if (r && r.ok === false) {
    toast(
      __(
        "自动登录 WebUI 失败（已忽略，继续使用现有 Cookie）: ",
        "WebUI auto-login failed (ignored): ",
      ) + r.error,
      true,
    );
    if (c.gateway && !c.cookie) {
      setTimeout(() => {
        openLoginWindow(false, c.url, c.username || "", c.password || "");
      }, 900);
    }
    return false;
  }
  if (c.gateway && c.cookie && r && r.ok !== false) {
    toast(__("总网关 Cookie 已生效", "Gateway cookie active"));
  }
  return true;
}

async function saveConnForm() {
  if (window.homeagent && window.homeagent.log)
    window.homeagent.log("save: start");
  var name = document.getElementById("conn-name").value.trim();
  var ctype = document.getElementById("conn-type").value;
  var url = document
    .getElementById("conn-url")
    .value.trim()
    .replace(/\/+$/, "");
  var sock = document.getElementById("conn-sock").value.trim();
  // ★ 凭证二选一：只读当前选中的那套，另一套置空。
  //
  //   不这么做的后果：用户先用账号密码登录一次（存下了 username/password）
  //   后改用 API 密钥，表单里隐藏的旧密码仍会被一并保存，
  //   于是下次打开又自动回到“账号密码”模式 —— 选择被静默覆盖。
  var authMode = "password";
  if (ctype === "cli") {
    authMode = "apikey";
  } else {
    var amRadios = document.querySelectorAll("input[name=conn-authmode]");
    for (var am = 0; am < amRadios.length; am++) {
      if (amRadios[am].checked) authMode = amRadios[am].value;
    }
  }
  var apiKey =
    authMode === "apikey"
      ? document.getElementById("conn-key").value.trim()
      : "";
  var username =
    authMode === "password"
      ? document.getElementById("conn-user").value.trim()
      : "";
  var password =
    authMode === "password" ? document.getElementById("conn-pass").value : "";
  var gwEnabled =
    authMode === "password" &&
    !!(
      document.getElementById("conn-gw") &&
      document.getElementById("conn-gw").checked
    );
  var cookie = gwEnabled
    ? document.getElementById("conn-cookie").value.trim()
    : "";
  var headersRaw = document.getElementById("conn-headers").value.trim();
  var headers = "";
  if (headersRaw) {
    try {
      JSON.parse(headersRaw);
      headers = headersRaw;
    } catch (e) {
      toast(
        __("额外请求头不是合法 JSON", "Extra headers not valid JSON"),
        true,
      );
      return;
    }
  }
  if (ctype === "cli") {
    if (!name || !sock) {
      toast(
        __("名称和 Socket 路径不能为空", "Name and Socket Path required"),
        true,
      );
      return;
    }
  } else if (!name || !url) {
    toast(__("名称和地址不能为空", "Name and URL required"), true);
    return;
  }
  var testBtn = document.querySelector("#conn-form .btn-primary");
  testBtn.textContent = __("测试中...", "Testing...");
  testBtn.disabled = true;
  try {
    if (ctype === "cli") {
      if (!window.homeagent.cli) throw new Error("cli bridge unavailable");
      var testR = await window.homeagent.cli.request(sock, apiKey, "/status");
      if (testR.error || testR.type === "error") {
        toast(
          __("CLI 连接测试失败: ", "CLI test failed: ") +
            (testR.error || testR.type),
          true,
        );
        testBtn.textContent = __("保存", "Save");
        testBtn.disabled = false;
        return;
      }
    } else {
      if (window.homeagent && window.homeagent.webui) {
        if (gwEnabled && !cookie) {
          testBtn.textContent = __(
            "请在登录窗口完成网关登录…",
            "Complete gateway login…",
          );
          testBtn.disabled = true;
          openLoginWindow(false, url, username, password);
          var lg = await waitLogin();
          if (!lg || !lg.ok) {
            toast(
              __(
                "网关登录未完成，已取消保存",
                "Gateway login incomplete, save cancelled",
              ) + (lg && lg.error ? ": " + lg.error : ""),
              true,
            );
            testBtn.textContent = __("保存", "Save");
            testBtn.disabled = false;
            return;
          }
          cookie = lg.cookie || "";
        }
        var tHeaders = {};
        if (headersRaw) {
          try {
            tHeaders = JSON.parse(headersRaw);
          } catch (e) {}
        }
        // ★ API 密钥模式：把 key 也交给主进程（它的请求不经渲染段的 api()）。
        // 否则主进程發出的请求（状态探测、设备桥）会缺少凭据。
        if (authMode === "apikey" && apiKey) {
          tHeaders["X-API-Key"] = apiKey;
        }
        if (window.homeagent.log)
          window.homeagent.log(
            "save: setAuth url=" +
              url +
              " gw=" +
              gwEnabled +
              " cookieLen=" +
              cookie.length,
          );
        try {
          await window.homeagent.webui.setAuth(
            url,
            cookie,
            tHeaders,
            username,
            password,
          );
        } catch (e) {
          toast(__("应用认证失败: ", "Apply auth failed: ") + e.message, true);
        }
      }
      if (window.homeagent.log)
        window.homeagent.log("save: testing " + url + "/api/v1/status");
      var testR;
      try {
        testR = await fetch(url + "/api/v1/status", {
          headers: apiKey ? { "X-API-Key": apiKey } : {},
        });
      } catch (e) {
        if (window.homeagent.log)
          window.homeagent.log("save: fetch error: " + e.message);
        toast(
          __("无法连接到 ", "Cannot connect to ") + url + ": " + e.message,
          true,
        );
        testBtn.textContent = __("保存", "Save");
        testBtn.disabled = false;
        return;
      }
      if (window.homeagent.log)
        window.homeagent.log("save: status=" + testR.status);
      if (!testR.ok) {
        toast(
          __("连接测试失败: HTTP ", "Connection test failed: HTTP ") +
            testR.status +
            "（" +
            (await testR.text()).slice(0, 120) +
            "）",
          true,
        );
        testBtn.textContent = __("保存", "Save");
        testBtn.disabled = false;
        return;
      }
    }
  } catch (e) {
    toast(
      __("无法连接到 ", "Cannot connect to ") +
        (ctype === "cli" ? sock : url) +
        ": " +
        e.message,
      true,
    );
    testBtn.textContent = __("保存", "Save");
    testBtn.disabled = false;
    return;
  }
  testBtn.textContent = __("保存", "Save");
  testBtn.disabled = false;
  var connData =
    ctype === "cli"
      ? { name: name, type: "cli", socketPath: sock, url: "", apiKey: apiKey }
      : {
          name: name,
          type: "webui",
          url: url,
          apiKey: apiKey,
          username: username,
          password: password,
          cookie: cookie,
          headers: headers,
          gateway: gwEnabled,
        };
  var data;
  if (editingConnId) {
    data = await window.homeagent.connections.update(editingConnId, connData);
  } else {
    data = await window.homeagent.connections.add(connData);
  }
  state.connections = data.connections;
  var cur = data.connections.find((c) => c.id === data.currentId);
  var switched =
    !!cur && (!state.currentConn || state.currentConn.id !== cur.id);
  if (cur) {
    state.currentConn = cur;
    await syncConnAuth();
    if (switched) {
      if (state.eventSource) {
        state.eventSource.close();
        state.eventSource = null;
      }
      // 切连接时停掉星图轮询：旧后端的图谱/调度器数据对上新后端无意义，
      // 而定时器闭包里的 api() 会一直打旧地址。
      starmapStopActivity();
      starmapDirty = false;
      // 切连接后网关地址要重新发现（缓存属于旧后端）
      state.discoveredGateway = "";
      state.starmapPulses = [];
      state.starmapGrown = {};
      state._smPrevSched = null;
      state.messages = [];
      updateConnIndicator();
      connectSSE();
      await loadChatHistory();
      doRenderAll();
      startUptimeTicker();
      switchView("chat");
    } else {
      updateConnIndicator();
      doRenderAll();
    }
  }
  cancelConnForm();
  renderConnSection();
}

document.addEventListener("keydown", (e) => {
  if (
    e.key === "Escape" &&
    document.getElementById("conn-form").style.display === "block"
  )
    cancelConnForm();
});

// ===== SSE (fetch-based) =====
// 用 fetch + ReadableStream 而不是 EventSource：需要自定义请求头
// （X-API-Key / Last-Event-ID），EventSource 不支持。
// ★ 必须用 function 声明而不是 `connectSSE = () => {}`：
// 后者是隐式全局赋值，依赖非严格模式。一旦给 app.js 加 "use strict"
// （或改成 ES module），就在这一行 ReferenceError，而它位于文件靠后
// 位置 —— 报错点离调用点很远，难查。
function connectSSE() {
  if (state.eventSource) {
    state.eventSource.close();
    state.eventSource = null;
  }
  if (!state.currentConn) return;
  // CLI/device 连接无 SSE 通道，聊天走同步
  if (state.currentConn.type === "cli") return;
  connectFetchSSE(state.currentConn.url + "/api/v1/chat/events");
}

async function connectFetchSSE(url) {
  try {
    var headers = {};
    if (state.currentConn && state.currentConn.apiKey)
      headers["X-API-Key"] = state.currentConn.apiKey;
    // 断线重连时回传 Last-Event-ID，让服务端重放遗漏事件
    if (state.sseLastEventID) headers["Last-Event-ID"] = state.sseLastEventID;
    var resp = await fetch(url, { headers: headers, cache: "no-store" });
    if (!resp.ok || !resp.body) {
      setTimeout(() => {
        connectSSE();
      }, 5000);
      return;
    }
    // ★ 建连成功 ⇒ 退避计数清零。
    // 为什么要在这里清：_sseRetryAttempts 只在下面 catch（**建立**连接失败）
    // 里自增，而 pump() 中途断流后的重连**只读它算延迟**。不清零的话，
    // 只要历史上累计过 5 次，之后每次断连都固定等 32s —— 哪怕这次刚成功
    // 连上、说明服务端和网络都好好的。
    // 这正是「消息流不稳 / 看着卡」的一个共因：滞后、卡顿、闪断不是四个
    // 独立问题，而是同一条退避链在空等。
    state._sseRetryAttempts = 0;
    var reader = resp.body.getReader();
    var decoder = new TextDecoder();
    var buffer = "";
    var reconnectTimer = null;
    state.eventSource = {
      close: () => {
        reader.cancel();
        if (reconnectTimer) clearTimeout(reconnectTimer);
      },
    };
    function processLines() {
      var lines = buffer.split("\n");
      buffer = lines.pop() || "";
      var eventType = "",
        data = "",
        id = "";
      for (var i = 0; i < lines.length; i++) {
        var line = lines[i];
        if (line.startsWith("id: ")) {
          id = line.slice(4).trim();
          if (id) state.sseLastEventID = id;
        } else if (line.startsWith("event: ")) eventType = line.slice(7).trim();
        else if (line.startsWith("data: ")) data = line.slice(6).trim();
        else if (line === "" && eventType && data) {
          handleSSEEvent(eventType, data);
          eventType = "";
          data = "";
        }
      }
    }
    function handleSSEEvent(type, raw) {
      try {
        var ev = JSON.parse(raw);
        var p =
          ev && ev.payload && typeof ev.payload === "object"
            ? ev.payload
            : ev || {};
        // 桌宠按帧所属 agent 分发（没有 agent_id 的帧归根 agent），
        // 这样即使正在查看子 agent，主 agent 的桌宠也会同步状态。
        var evtAgentId =
          (p && typeof p.agent_id === "string" && p.agent_id) ||
          (ev && typeof ev.agent_id === "string" && ev.agent_id) ||
          chatRootAgent();
        if (type === "agent_output") {
          if (p.kind !== "channel_output" && p.content) {
            petSetState("waving", evtAgentId);
          }
          if (!sseChatActiveFor(ev, p)) return;
          if (!p.content) return;
          state.chatStage = __("AI 回复中...", "AI replying...");
          if (p.kind === "channel_output") {
            // 附件输出（output_type=image/audio/file）渲染为媒体卡；
            // WebUI 同款字段：type/url/size/name。
            var att = null;
            if (
              p.output_type === "image" ||
              p.output_type === "audio" ||
              p.output_type === "file"
            ) {
              att = {
                type: p.output_type,
                url: resolveAttUrl(p.url || p.content),
                size: p.size || 0,
                name: p.name || (p.url || "").split("/").pop() || "附件",
              };
            }
            var cm = {
              role: "assistant",
              content: att ? "" : p.content || "",
              source: p.channel || "",
              _final: true,
              _grow: true,
              attachment: att,
            };
            if (
              state.chatFinalIdx >= 0 &&
              state.chatFinalIdx < state.messages.length
            ) {
              state.messages.splice(state.chatFinalIdx, 0, cm);
              state.chatFinalIdx++;
            } else {
              state.messages.push(cm);
            }
            rerenderChatIfActive();
            return;
          }
          var last =
            state.messages.length > 0
              ? state.messages[state.messages.length - 1]
              : null;
          if (last && last.role === "assistant" && !last._final) {
            // 聚合最终响应：覆盖 delta 累积的中间内容（以聚合为准，含 stage 插件改写后的文本），置 final 结束本轮流式。
            last._grow = true;
            last.content = p.content || "";
            last._final = true;
            rerenderChatIfActive();
            // 星图：回复产出也是一次活动（agent 说完了 → 图亮一下）。
            // 用文本前若干字符当 hint，让点亮落到**本轮相关**的实体上，
            // 而不是每次都亮同一批高权重节点。
            starmapPulse("output", String(p.content || "").slice(0, 60));
            // 系统通知：一轮输出收尾时通知一次（不在流式过程中逐 token 弹）。
            var _sig =
              (p.content || "").length +
              ":" +
              String(p.content || "").slice(0, 40);
            notifyTurnOnce(
              _sig,
              "HologramAgent",
              String(p.content || "").slice(0, 160) ||
                __("（空回复）", "(empty reply)"),
            );
            petSetState("waving");
            endChatTurn();
            return;
          }
          if (
            last &&
            last.role === "assistant" &&
            last._final &&
            !last.source &&
            last.content === (p.content || "")
          ) {
            // 去重：同一轮的重复帧（如 SSE 重连回放）内容相同则忽略，仅收尾回合
            endChatTurn();
            return;
          }
          state.messages.push({
            role: "assistant",
            content: p.content || "",
            _streaming: true,
            _grow: true,
            _final: true,
          });
          rerenderChatIfActive();
          endChatTurn();
        } else if (type === "reasoning") {
          if (p.channel === "_consolidation_") return;
          if (p.content) petSetState("review", evtAgentId);
          if (!sseChatActiveFor(ev, p)) return;
          if (p.content) {
            state.chatStage = __("AI 思考中...", "AI thinking...");
            petSetState("review");
            var last =
              state.messages.length > 0
                ? state.messages[state.messages.length - 1]
                : null;
            if (!last || last.role !== "assistant" || last._final) {
              state.messages.push({
                role: "assistant",
                content: "",
                reasoning_content: "",
                tool_calls: [],
                _streaming: true,
              });
              last = state.messages[state.messages.length - 1];
            }
            last.reasoning_content = p.content;
            rerenderChatIfActive();
          }
        } else if (type === "reasoning_delta") {
          // token 级思考流式增量：逐块追加到当前思考内容；reset 帧表示轮次作废
          if (p.channel === "_consolidation_") return;
          if (p.reset) petSetState("idle", evtAgentId);
          else if (p.content) petSetState("review", evtAgentId);
          if (!sseChatActiveFor(ev, p)) return;
          if (p.reset) {
            var lm = state.messages.length
              ? state.messages[state.messages.length - 1]
              : null;
            if (lm && lm.role === "assistant" && !lm._final) {
              lm._final = true;
              rerenderChatIfActive();
            }
            petSetState("idle");
            armTurnWatchdog();
            return;
          }
          if (!p.content) return;
          state.chatStage = __("AI 思考中...", "AI thinking...");
          petSetState("review");
          var last =
            state.messages.length > 0
              ? state.messages[state.messages.length - 1]
              : null;
          if (!last || last.role !== "assistant" || last._final) {
            state.messages.push({
              role: "assistant",
              content: "",
              reasoning_content: "",
              tool_calls: [],
              _streaming: true,
            });
            last = state.messages[state.messages.length - 1];
          }
          last.reasoning_content = (last.reasoning_content || "") + p.content;
          rerenderChatIfActive();
        } else if (type === "content_delta") {
          // token 级回复流式增量：逐块追加到当前回复内容；reset 帧表示轮次作废（中断）
          if (p.channel === "_consolidation_") return;
          if (p.reset) petSetState("idle", evtAgentId);
          else if (p.content) petSetState("running", evtAgentId);
          if (!sseChatActiveFor(ev, p)) return;
          if (p.reset) {
            var lm = state.messages.length
              ? state.messages[state.messages.length - 1]
              : null;
            if (lm && lm.role === "assistant" && !lm._final) {
              lm._final = true;
              rerenderChatIfActive();
            }
            petSetState("idle");
            armTurnWatchdog();
            return;
          }
          if (!p.content) return;
          state.chatStage = __("AI 回复中...", "AI replying...");
          petSetState("running");
          var last =
            state.messages.length > 0
              ? state.messages[state.messages.length - 1]
              : null;
          if (!last || last.role !== "assistant" || last._final) {
            state.messages.push({
              role: "assistant",
              content: "",
              tool_calls: [],
              _streaming: true,
              _grow: true,
            });
            last = state.messages[state.messages.length - 1];
          }
          last.content += p.content;
          rerenderChatIfActive();
        } else if (type === "tool_call") {
          // ⚠️ 死分支，保留只为可读性说明（不要往里加逻辑）。
          //
          // `tool_call` 这个 SSE 事件在 5f74271c（内核解耦 + agent 模块化）
          // 之后**全仓已无发布者**：webui 的 subTypes 里已经把它删掉，内核
          // 总线上也没有 EventToolCall 的 Publisher。原来的实现还从这条
          // 事件里 push 工具卡 —— 它永远不会触发。
          //
          // 工具卡的**唯一**权威来源是 /chat/history（服务端在 on_toolcall
          // 阶段建卡、after_toolcall 阶段按 call_id 回填 result/终态，
          // 见 internal/plugins/webui/handler_chat.go）。客户端经
          // pollChatIncremental 的 after 游标 + 尾部探测拿到它，见
          // applyServerMessages。
          //
          // 阶段管道（"正在调什么"）走 stage 的 before_toolcall 分支，
          // 与工具卡是两件事：前者是瞬时进度，后者是落库事实。
          return;
        } else if (type === "terminal_output") {
          if (!p.terminal_id) return;
          var tid = p.terminal_id;
          if (!state.termScreens) state.termScreens = {};
          var scr =
            state.termScreens[tid] ||
            (state.termScreens[tid] = { output: "", running: true });
          var cleanOut = p.output ? cleanTerminalText(p.output) : "";
          if (cleanOut) {
            scr.output += cleanOut;
            if (scr.output.length > 262144)
              scr.output = scr.output.slice(scr.output.length - 262144);
          }
          if (typeof p.running === "boolean") scr.running = p.running;
          var bufel = document.getElementById("term-buf-" + tid);
          if (bufel) {
            appendTermBuf(bufel, cleanOut);
            var dot = document.getElementById("term-dot-" + tid);
            if (dot)
              dot.className = "term-dot" + (scr.running ? "" : " stopped");
          }
        } else if (type === "stage") {
          var phase = p.phase || "";
          var tool = p.tool || "";
          var chatActive = sseChatActiveFor(ev, p);
          if (p.channel !== "_consolidation_") {
            // ★ 按 agentID 分桶（对齐 WebUI 09123e3b）。
            //
            // 重构后的内核是**虚拟化、按 agentID 划分**的：主 agent 与
            // 驻留子 / rt 子并发跑，各自有自己的现场与进度。
            // 把它们合成一条流，界面上就是「一个 agent 在同时干两件事」。
            // 无 agent_id 的帧落空 key 桶，展示时归到根 agent 名下。
            var bucket = rtAgentBucket(p.agent_id || "");
            // 阶段轨迹：本轮真实发生过什么，按阶段落到运行态面板的对应框里。
            // 与 WebUI 同一套 g（阶段组）编号，见 rtPhaseGroup。
            if (phase === "on_input") {
              petSetState("running", evtAgentId);
              bucket.trail = [];
              rtTrailPushTo(
                bucket,
                0,
                "stage",
                __("输入", "input"),
                __("输入", "input"),
              );
            } else if (phase === "pre_action") {
              petSetState("review", evtAgentId);
              rtTrailPushTo(
                bucket,
                1,
                "stage",
                __("组装上下文并思考", "assemble context and think"),
                __("思考", "think"),
              );
              if (chatActive) {
                state.chatStage = __("AI 思考中...", "AI thinking...");
                petSetState("review");
              }
            } else if (phase === "before_toolcall") {
              petSetState("running", evtAgentId);
              if (tool)
                rtTrailPushTo(
                  bucket,
                  2,
                  tool.indexOf("output_") === 0 ? "output" : "tool",
                  tool,
                  rtShortTool(tool),
                );
              if (tool) state.toolFlash = true;
              if (chatActive) {
                state.chatStage = __("工具调用: ", "Tool: ") + (tool || "");
                petSetState("running");
              }
              // 星图：工具名就是最好的 hint（调 knowledge_* 就亮知识节点）。
              if (tool) starmapPulse("tool", tool);
              if (
                tool &&
                chatActive &&
                (state.pendingTools || []).indexOf(tool) === -1
              ) {
                if (!state.pendingTools) state.pendingTools = [];
                state.pendingTools.push(tool);
                rerenderChatIfActive();
              }
            } else if (phase === "after_toolcall") {
              petSetState("review", evtAgentId);
              // ★ 工具跑完了（对齐 WebUI「补齐全部 8 个阶段」那次修）。
              //
              // 此前 GUI 只处理 5 个阶段，**缺 after_toolcall / post_action**
              // —— 于是「running 小药丸」（pendingTools）永远不会被收掉，
              // 界面上一轮工具调完仍挂着「调用中」。
              //
              // 注意：这里只负责**进度收尾**，不负责填工具卡的结果。
              // 结果与终态由服务端 after_toolcall 里按 call_id 回填，
              // 客户端经 /chat/history 拿（见 pollChatIncremental）。
              // 这一区分很重要：stage 帧里根本没有 call_id/result。
              if (tool && chatActive) {
                var pidx2 = (state.pendingTools || []).indexOf(tool);
                if (pidx2 !== -1) state.pendingTools.splice(pidx2, 1);
                // 立即拉一次历史：这是工具卡能最快收到 result 的时机
                // （否则要等下一次 3s 轮询）。
                syncChatFromHistory();
                rerenderChatIfActive();
                if (!state.pendingTools || state.pendingTools.length === 0) {
                  petSetState("review");
                }
              }
            } else if (phase === "before_output") {
              petSetState("running", evtAgentId);
              rtTrailPushTo(
                bucket,
                3,
                "stage",
                __("生成回复", "generate reply"),
                __("生成", "gen"),
              );
              if (chatActive)
                state.chatStage = __("生成回复中...", "Generating response...");
            } else if (phase === "post_action") {
              petSetState("review", evtAgentId);
              // 思考轮收尾（此前未接）。它不改变管道归属（同属第 1 组），
              // 但让「思考中」的停留状态有个明确的结束点。
              if (
                chatActive &&
                String(state.chatStage || "").indexOf(
                  __("AI 思考中", "AI thinking"),
                ) === 0
              ) {
                state.chatStage = __("继续处理...", "Working...");
              }
            } else if (phase === "after_output") {
              petSetState("waving", evtAgentId);
              rtTrailPushTo(
                bucket,
                4,
                "stage",
                __("本轮完成", "turn complete"),
                __("完成", "done"),
              );
              // 本轮结束：工具卡/正文都已落库，立即对齐一次。
              if (
                chatActive &&
                state.currentConn &&
                state.currentConn.type !== "cli"
              ) {
                syncChatFromHistory();
              }
            }
            bucket.phase = phase;
            // 阶段停留一会儿就回空闲，避免留下一个永远停在 after_output 的假状态。
            // 计时器也归桶：多 agent 并发时各自独立回空闲。
            if (bucket.timer) clearTimeout(bucket.timer);
            bucket.timer = setTimeout(() => {
              bucket.phase = "";
              if (state.currentView === "overview") renderOverview();
            }, 2500);
            if (state.currentView === "overview") renderOverview();
          }
          var badge = document.getElementById("chat-stage");
          if (badge) {
            badge.textContent = state.chatStage || "";
            badge.style.display = "none";
          }
        } else if (type === "sync_required") {
          // Server 因 Last-Event-ID 不在 ring（delta ID / 已到 tip）无法重放，
          // 通知前端增量补拉历史——避免空等后续聚合事件导致「消息同步不及时」。
          syncChatFromHistory();
        } else if (type === "system") {
          // 内核级状态事件（目前唯一发布者是 plugin_crashed）。
          // ★ 为何必须补上：该事件一直在发
          // （internal/plugin/dynamic_proc.go:175），而 GUI 的事件分发里
          // 没有任何分支接它 —— 插件崩溃对桌面端用户完全不可见。
          // toast(m, isError, warn)：GUI 是三参数形态，warn 走黄色样式。
          if (p.event === "plugin_crashed") {
            var nm = p.plugin || "?";
            toast(
              __(
                "插件 " + nm + " 异常退出，内核正在重启它",
                "Plugin " + nm + " crashed; kernel is restarting it",
              ),
              false,
              true,
            );
          }
        }
      } catch (err) {}
    }
    async function pump() {
      while (true) {
        try {
          var result = await reader.read();
          if (result.done) break;
          buffer += decoder.decode(result.value, { stream: true });
          processLines();
        } catch (e) {
          break;
        }
      }
      // 断连后先增量同步历史（补偿断连窗口期丢失的事件），再重连
      syncChatFromHistory().catch(() => {});
      // ★ 此处也清零：本次连接曾成功建立（上面已清），断流是运行期事件，
      //   不该把「建连失败」的累计次数带进下一次退避。
      state._sseRetryAttempts = 0;
      reconnectTimer = setTimeout(
        () => {
          connectSSE();
        },
        Math.min(1000 * 2 ** Math.min(state._sseRetryAttempts || 0, 5), 32000),
      );
    }
    pump();
  } catch (e) {
    var attempts = (state._sseRetryAttempts || 0) + 1;
    state._sseRetryAttempts = attempts;
    setTimeout(
      () => {
        connectSSE();
      },
      Math.min(1000 * 2 ** Math.min(attempts - 1, 5), 60000),
    );
  }
}

function rerenderChatIfActive() {
  var tab = document.getElementById("view-chat");
  if (!tab || !tab.classList.contains("active")) return;
  // 流式增量路径：防抖合并 + 只更新最后一条消息的正文/思考节点，避免全量重建
  var msgs = state.messages;
  var last = msgs.length ? msgs[msgs.length - 1] : null;
  // ★ 判据必须看**消息自身的 _streaming**，不能依赖 state.chatLoading。
  // 而所有 SSE 流式帧创建的 assistant 消息都带 _streaming:true
  // （content_delta / reasoning_delta / tool_call / agent_output 五个 push 点），
  // 收尾时才置 _final。所以正确判据是「最后一条是尚未收尾的流式 assistant」。
  var streamingLast =
    !!last && last.role === "assistant" && !last._final && last._streaming;
  if (streamingLast) {
    if (state._streamTimer) clearTimeout(state._streamTimer);
    state._streamTimer = setTimeout(() => {
      state._streamTimer = null;
      renderChatStreamChunk();
    }, 90);
    return;
  }
  // 非流式（完成/工具/历史变化）：全量渲染
  if (state._streamTimer) {
    clearTimeout(state._streamTimer);
    state._streamTimer = null;
  }
  renderChat();
  renderChatStarmap();
  renderTerminals();
  renderCmdHistory();
}

// 流式增量渲染：仅更新最后一条 assistant 消息的正文（渐进，节流 parse）与思考预览
function renderChatStreamChunk() {
  var msgsEl = document.getElementById("chat-msgs");
  var msgs = state.messages;
  var last = msgs.length ? msgs[msgs.length - 1] : null;
  if (!msgsEl || !last) return;
  var el = msgsEl.lastElementChild;
  if (!el) {
    renderChat();
    return;
  }
  // 更新正文文本（节流 parse：内容变化 >200 字符或时间 >300ms 才 parse）
  var textEl = el.querySelector(".msg-bubble .text");
  var c = last.content || "";
  if (textEl) {
    var now = Date.now();
    var lastParse = el.__lastParse || 0;
    var lastLen = el.__lastLen || 0;
    if (c.length - lastLen > 200 || now - lastParse > 300) {
      textEl.innerHTML = renderMd(c);
      el.__lastParse = now;
      el.__lastLen = c.length;
    } else {
      // 小增量：纯文本渐进，避免反复 parse
      var tail = c.slice(lastLen);
      if (tail) {
        var tn = document.createTextNode(tail);
        textEl.appendChild(tn);
      }
      el.__lastLen = c.length;
    }
    if (state.chatStick !== false) {
      try {
        msgsEl.scrollTop = msgsEl.scrollHeight;
      } catch (e) {}
    }
    return;
  }
  // 思考预览更新（流式中折叠，只刷 preview + sweep）
  var rc = el.querySelector(".reasoning-card.rc-streaming .reasoning-preview");
  if (rc && last.reasoning_content) {
    var prev = last.reasoning_content.replace(/[\s\n]+/g, " ").slice(0, 60);
    rc.textContent = prev;
    return;
  }
  // 兜底：结构变化则全量
  renderChat();
}

// ===== Devices (remotedevice gateway) =====
function renderDevices() {
  var el = document.getElementById("view-devices");
  if (!el) return;
  var conn = state.currentConn;
  var devs = state.devices || [];
  // 设备列表鉴权失败的显式提示。
  // 为什么必须显式：/device/online 走服务端 requireToken（只认X-API-Key），而普通面板用管理员 cookie。
  var authErrHtml = state.deviceAuthError
    ? '<div class="card card-danger">' +
      "<h2>" +
      __("设备列表不可用", "Device list unavailable") +
      '</h2><p class="muted">' +
      escHtml(state.deviceAuthError) +
      "</p></div>"
    : "";
  var selfDev = null;
  if (state.selfDeviceId) {
    for (var si = 0; si < devs.length; si++) {
      if (devs[si].device_id === state.selfDeviceId) {
        selfDev = devs[si];
        break;
      }
    }
  }
  // 本机 GUI 设备卡片：始终显示（不依赖当前连接类型），
  // 设备桥由 gui-prefs 的 deviceBridge 驱动，独立于连接。
  var selfHtml =
    '<div class="card card-accent"><h2>' +
    __("本机 GUI 设备", "Local GUI Device") +
    "</h2>";
  if (state.selfDeviceId) {
    var sOnline = selfDev ? selfDev.online : false;
    var sAuth = selfDev ? selfDev.authorized : false;
    selfHtml +=
      '<div class="kv-row"><span class="key">' +
      __("设备 ID", "Device ID") +
      '</span><span class="val">' +
      escHtml(state.selfDeviceId) +
      "</span></div>" +
      '<div class="kv-row"><span class="key">' +
      __("网关", "Gateway") +
      '</span><span class="val">' +
      escHtml(state.selfGateway || "-") +
      "</span></div>" +
      '<div class="kv-row"><span class="key">' +
      __("状态", "Status") +
      "</span><span>" +
      (sOnline
        ? '<span class="dot-green"></span>' + __("在线", "Online")
        : '<span class="dot-gray"></span>' + __("离线", "Offline")) +
      "</span></div>" +
      '<div class="kv-row"><span class="key">' +
      __("授权", "Authorized") +
      '</span><span class="val row-center">' +
      '<label class="switch"><input type="checkbox" ' +
      (sAuth ? "checked" : "") +
      " onchange=\"deviceToggleAuth('" +
      state.selfDeviceId +
      "',this.checked)\"><span></span></label>" +
      (sAuth
        ? '<span class="dot-green"></span>' + __("已授权", "Yes")
        : '<span class="dot-red"></span>' + __("未授权", "No")) +
      "</span></div>";
  } else {
    selfHtml +=
      '<p class="muted"">' +
      __(
        "未接入设备网关。请在设置中配置「设备网关 (remotedevice)」连接后重启。",
        "Not connected. Configure a Remote Device Gateway connection in Settings then restart.",
      ) +
      "</p>";
  }
  // 设备通道配置（独立于连接类型：devicced 是 GUI 组件，默认走 webui 反代端口）
  var dbc = state.dbConfig || {};
  // 网关地址优先用**服务端发现的权威值**（state.discoveredGateway），
  // 其次才是用户手填 / 本地推导。
  // 为什么不能继续用「门户 URL 同 host 拼 /api/v1/device/ws」：
  // 网关改造为子域反代后位于 devices.<基域名>，而**基域名与子域标签都是
  // 服务端配置**，客户端无从得知。硬拼的结果是连到门户自己的路由上。
  // 服务端 /api/v1/device/gateway 是唯一不会漂移的来源。
  var webuiUrl = state.discoveredGateway || "";
  if (
    !webuiUrl &&
    state.currentConn &&
    state.currentConn.type === "webui" &&
    state.currentConn.url
  ) {
    // 回退：老部署（无发现端点）仍按旧口径推导，保持向后兼容。
    webuiUrl = state.currentConn.url.replace(/\/+$/, "") + "/api/v1/device/ws";
  }
  var curGateway = dbc.gateway || webuiUrl || "";
  var dbExec = dbc.exec || {};
  var dbAuthSchedule = dbc.authSchedule || {};
  var dispIdx = dbc.screensueDisplay || "0";
  var dispOpts = (state.displays || [])
    .map(
      (d) =>
        '<option value="' +
        d.index +
        '"' +
        (String(d.index) === String(dispIdx) ? " selected" : "") +
        ">" +
        escHtml(d.name) +
        (d.size ? " (" + escHtml(d.size) + ")" : "") +
        (d.primary ? " 主" : "") +
        "</option>",
    )
    .join("");
  var audioDev = dbc.audio && dbc.audio.device ? dbc.audio.device : "default";
  var audioOpts = (state.audioDevices || [])
    .map(
      (a) =>
        '<option value="' +
        escHtml(a.name) +
        '"' +
        (a.name === audioDev ? " selected" : "") +
        ">" +
        escHtml(a.name) +
        (a.desc ? " — " + escHtml(String(a.desc).slice(0, 32)) : "") +
        "</option>",
    )
    .join("");
  selfHtml +=
    '<div class="kv-row"><span class="key">' +
    __("设备通道", "Device Channel") +
    '</span><span class="val col-stretch">' +
    '<div class="row-wrap">' +
    '<span class="muted sub">' +
    (dbc.connected
      ? __("设备桥已连接", "Bridge connected")
      : __("设备桥未连接", "Bridge not connected")) +
    (dbc.deviceId ? " · " + escHtml(dbc.deviceId) : "") +
    "</span></div>" +
    '<input id="dev-bridge-gw" value="' +
    escHtml(curGateway) +
    '" style="width:100%;font-size:13px;padding:4px 6px;border-radius:4px;border:1px solid var(--border-color);background:var(--bg-input);color:var(--text-primary)">' +
    '<input id="dev-bridge-token" value="' +
    escHtml(dbc.tokenSet ? "" : "") +
    '" placeholder="' +
    __("ws_token（留空保留已存）", "ws_token (empty keeps stored)") +
    '" type="password" style="width:100%;font-size:13px;padding:4px 6px;border-radius:4px;border:1px solid var(--border-color);background:var(--bg-input);color:var(--text-primary)">' +
    '<div class="row-inline">' +
    "<label style='font-size:13px'>" +
    __("screensue 屏幕", "screensue display") +
    '</label><select id="dev-bridge-display" class="input-sm">' +
    (dispOpts || '<option value="0">默认</option>') +
    "</select>" +
    "<label style='font-size:13px;margin-left:8px'>" +
    __("默认时长(秒)", "default duration(s)") +
    '</label><input id="dev-bridge-duration" value="' +
    escHtml(
      dbc.screensueDuration === undefined || dbc.screensueDuration === null
        ? "5"
        : String(dbc.screensueDuration),
    ) +
    '" placeholder="5，0=常驻" title="' +
    __(
      "screensue 默认显示秒数；0=永不超时常驻。命令带数字可临时覆盖",
      "screensue default seconds; 0=persistent. Command number overrides",
    ) +
    '" class="input-sm w-70">' +
    "</div>" +
    '<div class="row-inline">' +
    "<label style='font-size:13px'>" +
    __("speakeruse 声卡", "speakeruse audio out") +
    '</label><select id="dev-bridge-audio" class="input-sm min-w-160">' +
    (audioOpts || '<option value="default">default</option>') +
    "</select>" +
    "</div>" +
    '<div class="row-inline">' +
    "<label style='font-size:13px'>" +
    __("cmdrun 目录", "cmdrun cwd") +
    '</label><input id="dev-bridge-cwd" value="' +
    escHtml(dbExec.cwd || "") +
    '" placeholder="' +
    __("留空=用户主目录", "empty=home dir") +
    '" class="input-sm grow">' +
    "</div>" +
    '<div class="row-inline">' +
    "<label style='font-size:13px'>" +
    __("沙箱", "Sandbox") +
    '</label><select id="dev-bridge-sandbox" class="input-sm">' +
    '<option value="off"' +
    ((dbExec.sandbox || "off") === "off" ? " selected" : "") +
    ">" +
    __("不限", "off") +
    "</option>" +
    '<option value="home"' +
    (dbExec.sandbox === "home" ? " selected" : "") +
    ">" +
    __("主目录", "home") +
    "</option>" +
    '<option value="box"' +
    (dbExec.sandbox === "box" ? " selected" : "") +
    ">" +
    __("指定目录", "box") +
    "</option></select>" +
    (dbExec.sandbox === "box"
      ? '<input id="dev-bridge-boxdir" value="' +
        escHtml(dbExec.boxDir || "") +
        '" placeholder="沙箱目录" class="input-sm grow">'
      : '<input id="dev-bridge-boxdir" style="display:none">') +
    "</div>" +
    // 定时撤销/恢复授权（睡眠期间自动撤销，醒来自动恢复）
    '<div class="row-inline">' +
    "<label style='font-size:13px'>" +
    __("定时撤销授权", "Scheduled revoke") +
    '</label><label class="switch mr-4"><input type="checkbox" id="dev-auth-sched-enabled" ' +
    (dbAuthSchedule && dbAuthSchedule.enabled ? "checked" : "") +
    "><span></span></label>" +
    __("撤销", "Revoke") +
    ' <input type="time" id="dev-auth-revoke" value="' +
    escHtml((dbAuthSchedule && dbAuthSchedule.revokeTime) || "") +
    '" class="input-sm">' +
    __("恢复", "Restore") +
    ' <input type="time" id="dev-auth-restore" value="' +
    escHtml((dbAuthSchedule && dbAuthSchedule.restoreTime) || "") +
    '" class="input-sm">' +
    "</div>" +
    '<button class="btn btn-ghost btn-sm" onclick="saveBridgeChannel()">' +
    __("保存并应用", "Save & Apply") +
    "</button></div></div>";

  selfHtml += "</div>";
  var html =
    selfHtml +
    '<div class="card"><h2>' +
    __("设备网关", "Device Gateway") +
    " (" +
    devs.length +
    ")" +
    "</h2>" +
    '<div class="mb-8"><button class="btn btn-ghost btn-sm" onclick="deviceRefresh()">' +
    __("刷新", "Refresh") +
    "</button></div>";
  if (devs.length === 0) {
    html +=
      '<p class="muted"">' +
      __(
        "暂无设备接入。设备通过 WebSocket 连接到设备网关（默认经 HologramAgent 反代到 devices.<基域名>，或直连 127.0.0.1:9890/api/v1/device/ws），携带 token 后 hello 登记、bind 授权。",
        "No devices yet. Devices connect via WebSocket (proxied by HologramAgent at devices.<base-domain>, or directly 127.0.0.1:9890/api/v1/device/ws), hello to register, bind to authorize.",
      ) +
      "</p>";
  } else {
    html +=
      "<table><tr><th>" +
      __("设备", "Device") +
      "</th><th>" +
      __("种类", "Kind") +
      "</th><th>" +
      __("状态", "Status") +
      "</th><th>" +
      __("授权", "Authorized") +
      "</th><th>" +
      __("能力", "Caps") +
      "</th><th>" +
      __("操作", "Actions") +
      "</th></tr>";
    devs.forEach((d) => {
      var online = d.online
        ? '<span class="dot-green"></span>' + __("在线", "Online")
        : '<span class="dot-gray"></span>' + __("离线", "Offline");
      var auth = d.authorized
        ? '<span class="dot-green"></span>' + __("已授权", "Yes")
        : '<span class="dot-red"></span>' + __("未授权", "No");
      var caps = (d.caps || []).join(", ") || "-";
      html +=
        "<tr><td><b>" +
        escHtml(d.name || d.device_id) +
        '</b><br><span class="muted sub">' +
        escHtml(d.device_id) +
        "</span></td><td>" +
        escHtml(d.kind || "-") +
        "</td><td>" +
        online +
        "</td><td>" +
        auth +
        "</td><td>" +
        escHtml(caps) +
        "</td><td>";
      // 客户端鉴权：只有本机设备可切换授权开关；其它设备的授权由其自身控制
      if (d.device_id === state.selfDeviceId) {
        html +=
          '<label class="switch"><input type="checkbox"' +
          (d.authorized ? " checked" : "") +
          " onchange=\"deviceToggleAuth('" +
          d.device_id +
          "',this.checked)\"><span></span></label>";
      } else {
        html +=
          '<span class="muted small">' +
          __("由该设备自行控制", "Controlled by device itself") +
          "</span>";
      }
      // 远程命令：向受控设备下发一条 shell 命令（/device/push）。
      //
      // ★ 这个按钮补的是一个**早就有后端、却从未接线**的能力：
      //   deviceSendCmd() 从 c36ac7e3（设备网关首次落地）起就存在，
      //   但一直没有任何按钮/菜单调用它 —— 功能写了、没人能用。
      //   离线设备不给按钮（发了也不会有回执，只会让人以为下发了）。
      if (d.online) {
        html +=
          ' <button class="btn btn-sm" onclick="deviceSendCmd(\'' +
          escHtml(d.device_id) +
          "')\">" +
          __("下发命令", "Send command") +
          "</button>";
      }
      html += "</td></tr>";
    });
    html += "</table>";
  }
  html += "</div>";
  el.innerHTML = authErrHtml + html;
}

// 保存设备通道配置（网关 + token + 启用），调主进程 deviceBridge:set
async function saveBridgeChannel() {
  try {
    if (!window.homeagent || !window.homeagent.deviceBridge) {
      toast(__("设备桥不可用", "Device bridge unavailable"), true);
      return;
    }
    var gw = (document.getElementById("dev-bridge-gw").value || "").trim();
    var tok = (document.getElementById("dev-bridge-token").value || "").trim();
    if (!gw) {
      toast(__("请填设备通道地址", "Set device channel URL first"), true);
      return;
    }
    var cfg = { enabled: true, gateway: gw };
    if (tok) cfg.token = tok;
    // 能力配置：screensue 屏幕/时长 / cmdrun 目录 / 沙箱
    var disp = document.getElementById("dev-bridge-display");
    if (disp) cfg.screensueDisplay = disp.value || "0";
    var dur = document.getElementById("dev-bridge-duration");
    if (dur) {
      var dv = parseInt(dur.value, 10);
      cfg.screensueDuration = Number.isFinite(dv) && dv >= 0 ? String(dv) : "5";
    }
    var audioSel = document.getElementById("dev-bridge-audio");
    if (audioSel) cfg.audio = { device: audioSel.value || "default" };
    var cwd = document.getElementById("dev-bridge-cwd");
    var sandbox = document.getElementById("dev-bridge-sandbox");
    var boxdir = document.getElementById("dev-bridge-boxdir");
    var ex = {};
    if (cwd) ex.cwd = cwd.value.trim();
    if (sandbox) ex.sandbox = sandbox.value || "off";
    if (boxdir) ex.boxDir = boxdir.value.trim();
    cfg.exec = ex;
    // 定时撤销/恢复授权
    var schedEnabled = document.getElementById("dev-auth-sched-enabled");
    var schedRevoke = document.getElementById("dev-auth-revoke");
    var schedRestore = document.getElementById("dev-auth-restore");
    cfg.authSchedule = {
      enabled: !!(schedEnabled && schedEnabled.checked),
      revokeTime: schedRevoke ? schedRevoke.value || "" : "",
      restoreTime: schedRestore ? schedRestore.value || "" : "",
    };
    var r = await window.homeagent.deviceBridge.set(cfg);
    state.dbConfig = r || state.dbConfig;
    toast(__("设备通道已保存并应用", "Device channel saved & applied"));
    refreshAll();
    renderDevices();
  } catch (e) {
    toast(__("保存失败: ", "Save failed: ") + e.message, true);
  }
}

async function deviceRefresh() {
  try {
    // 手动刷新是显式动作：破掉网关地址缓存，确保拿到服务端当前值
    state.discoveredGateway = "";
    await loadDiscoveredGateway();
    await ensureDeviceToken();
    var d = await api("/device/online");
    state.devices = d.devices || [];
    renderDevices();
  } catch (e) {
    toast(__("设备列表刷新失败: ", "Refresh failed: ") + e.message, true);
  }
}

async function deviceToggleAuth(deviceID, auth) {
  try {
    // 客户端鉴权：授权状态存在设备本地（gui-prefs），不经服务端，agent 无法篡改
    if (window.homeagent && window.homeagent.deviceBridge) {
      await window.homeagent.deviceBridge.setAuthorized(auth);
    }
    toast(
      __("本机授权已更新", "Local authorization updated") +
        " (" +
        (auth ? __("已授权", "Yes") : __("未授权", "No")) +
        ")",
    );
    deviceRefresh();
  } catch (e) {
    toast(__("授权失败: ", "Auth failed: ") + e.message, true);
  }
}

function deviceSendCmd(deviceID) {
  var cmd = prompt(__("输入要执行的命令", "Enter command to run"));
  if (!cmd) return;
  api("/device/push", {
    method: "POST",
    body: JSON.stringify({
      device_id: deviceID,
      payload: { op: "cmd", command: cmd },
    }),
  })
    .then(() => {
      toast(__("命令已下发", "Command sent"));
      deviceRefresh();
    })
    .catch((e) => {
      toast(__("下发失败: ", "Send failed: ") + e.message, true);
    });
}
