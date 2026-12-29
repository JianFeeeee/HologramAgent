// GUI 偏好文件（gui-prefs.json）的**解析与归一化**（纯函数，无 fs/无全局）。
// ## 为什么单独一个模块
// 抽出来后判据直接喂字符串断言**归一化结果**：带 BOM 的能解析、
// 缺字段的拿到默认值、deviceBridge 子字段逐个补齐。
// ## 为什么去 BOM 是硬要求
// Windows 上 PowerShell `Set-Content -Encoding UTF8`、记事本等工具改过这个
// 文件，会在开头写入 UTF-8 BOM（EF BB BF）。JSON.parse 遇到它直接抛错 →
// 调用方 catch → 返回**默认 prefs** ⇒ silentStart / exitToTray / deviceBridge
// 全部被重置，而界面上开关"像是保存了但不起作用"。
// ## 接口
//	parsePrefs(text) → prefs 对象（永远返回完整结构，不会抛）
//	  · 空/坏 JSON/BOM → 默认值
//	  · 缺字段 → 逐个用默认值补
// 调用方（main.js）负责读文件；本模块只管"文本 → 结构"。
(function (root, factory) {
  if (typeof module === "object" && module.exports) {
    module.exports = factory();
  } else {
    root.PrefsParse = factory();
  }
})(typeof self !== "undefined" ? self : this, function () {
  // 默认偏好
  function defaultPrefs() {
    return {
      autoLaunch: false,
      silentStart: false,
      exitToTray: true,
      deviceBridge: {
        enabled: true,
        authorized: false, // 默认不授权，用户手动开启
        gateway: "",
        token: "",
        screensueDisplay: "0",
        screensueDuration: "5",
        exec: {},
        authSchedule: {},
        audio: {},
        agentCursor: {
          mode: "sendinput",
          deferMs: 3000,
        },
      },
    };
  }

  function parsePrefs(text) {
    if (typeof text !== "string" || text === "") return defaultPrefs();
    var d;
    try {
      d = JSON.parse(text.replace(/^\uFEFF/, "")); // ★ 先去 BOM
    } catch (e) {
      return defaultPrefs();
    }
    if (!d || typeof d !== "object") return defaultPrefs();

    var db = d.deviceBridge || {};
    var ac = db.agentCursor || {};
    var acMode =
      ac.mode === "overlay" || ac.mode === "real" || ac.mode === "sendinput"
        ? ac.mode
        : "sendinput";
    var acDefer =
      typeof ac.deferMs === "number" && isFinite(ac.deferMs)
        ? Math.max(0, Math.min(10000, ac.deferMs))
        : 3000;
    return {
      autoLaunch: !!d.autoLaunch,
      silentStart: !!d.silentStart,
      exitToTray: d.exitToTray === undefined ? true : !!d.exitToTray,
      deviceBridge: {
        enabled: !!db.enabled,
        authorized: !!db.authorized,
        gateway: db.gateway || "",
        token: db.token || "",
        screensueDisplay: db.screensueDisplay || "0",
        screensueDuration:
          db.screensueDuration === undefined ||
          db.screensueDuration === null ||
          db.screensueDuration === ""
            ? "5"
            : String(db.screensueDuration),
        exec: db.exec || {},
        authSchedule: db.authSchedule || {},
        audio: db.audio || {},
        agentCursor: {
          mode: acMode,
          deferMs: acDefer,
        },
      },
    };
  }

  return { parsePrefs: parsePrefs, defaultPrefs: defaultPrefs };
});
