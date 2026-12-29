// 插件配置弹框的**表单渲染**：配置项 + meta → HTML 字符串。
//
// ## 为什么单独一个模块
//
// 与 `chat-layout.js` / `ops-layout.js` 同一理由：内联在 app.js 里时判据只能
// 读源码文本，而这里真正要钉住的是**每种字段类型渲染成什么控件**：
//
//   bool   → checkbox（而不是文本框里写 "true"）
//   select → 下拉（而不是文本框里让用户手打选项名）
//   其它   → 文本框
//
// 这些是行为契约，直接拿输入打输出就能判（见 plugin-config.test.mjs）。
//
// ## 为什么需要它（对齐 WebUI 2026-12-06）
//
// WebUI 的改动是：「设置页只放内核配置（core）+ 外观。插件配置已迁到
// 「插件」页 —— 每个插件行有「配置」按钮 + 弹框」。
//
// GUI 之前把插件配置全塞在设置页侧栏（每个插件一个页签），装十几个插件后
// 侧栏就是一串插件名，改内核超时得先在一堆插件名里找 core。而且**GUI 的
// 插件页没有任何配置入口** —— 侧栏收窄之后如果不补这个弹框，
// 插件配置在界面上就彻底无法编辑了。
((root, factory) => {
  if (typeof module === "object" && module.exports) {
    module.exports = factory();
  } else {
    root.PluginConfigForm = factory();
  }
})(typeof self === "undefined" ? this : self, () => {
  // fieldId 由配置键派生（"plugin.qq.token" → "pcfg-plugin_qq_token"）。
  //
  // 必须稳定且唯一：保存时要按同一个 id 把值读回来。
  function fieldId(key) {
    return "pcfg-" + String(key).replace(/[^A-Za-z0-9]/g, "_");
  }

  var SECRET_PLACEHOLDER = "••••••••";

  // isSecretPlaceholderValue 判定输入框里的是否是掩码占位符（而非真实值）。
  function isSecretPlaceholderValue(v) {
    return typeof v === "string" && v.trim() === SECRET_PLACEHOLDER;
  }

  // toggleSecretVisibility 在「遮蔽 / 明文」间切换敏感输入框。
  function toggleSecretVisibility(inpId) {
    var el = document.getElementById(inpId);
    if (!el) return;
    var showing = el.type === "text";
    el.type = showing ? "password" : "text";
    var btn = el.parentElement
      ? el.parentElement.querySelector("button")
      : null;
    if (btn)
      btn.textContent = showing
        ? typeof __ === "function"
          ? __("显示", "Show")
          : "Show"
        : typeof __ === "function"
          ? __("隐藏", "Hide")
          : "Hide";
  }
  if (typeof window !== "undefined")
    window.toggleSecretVisibility = toggleSecretVisibility;

  function cfgWarningHtml(w) {
    if (!w || !w.level || w.level === "OK") return "";
    var cls = w.level === "ERROR" ? "error" : "warn";
    var label =
      w.level === "ERROR"
        ? typeof __ === "function"
          ? __("错误", "ERROR")
          : "ERROR"
        : typeof __ === "function"
          ? __("警告", "WARN")
          : "WARN";
    var esc = (s) =>
      String(s)
        .replace(/&/g, "&amp;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;")
        .replace(/"/g, "&quot;");
    return (
      '<div class="cfg-warning ' +
      cls +
      '"><b>' +
      esc(label) +
      "</b> " +
      esc(w.message || "") +
      "</div>"
    );
  }

  function cfgWarningBannerHtml(warnings) {
    if (!warnings || !warnings.length) return "";
    var errs = warnings.filter((w) => w.level === "ERROR").length;
    var warns = warnings.filter((w) => w.level === "WARN").length;
    var cls = errs ? "error" : "warn";
    var t = typeof __ === "function" ? __ : (zh) => zh;
    var esc = (s) =>
      String(s)
        .replace(/&/g, "&amp;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;")
        .replace(/"/g, "&quot;");
    var items = warnings
      .map(
        (w) =>
          "<li><code>" +
          esc(w.key || "") +
          "</code> <b>" +
          esc(w.level) +
          "</b> " +
          esc(w.message || "") +
          "</li>",
      )
      .join("");
    return (
      '<div class="cfg-warning-banner ' +
      cls +
      '"><div><b>' +
      esc(t("配置项提醒", "Configuration notices")) +
      "</b>：" +
      esc(t("错误 ", "errors ")) +
      errs +
      esc(t(" 项，警告 ", " · warnings ")) +
      warns +
      "</div><ul>" +
      items +
      "</ul></div>"
    );
  }

  // valueToInput 把服务端返回的值转成输入框里的字符串。
  //
  // 对象/数组走 JSON —— 否则会渲染成 "[object Object]"，
  // 用户看不出里面是什么，也没法改。
  function valueToInput(v) {
    if (v === null || v === undefined) return "";
    if (typeof v === "object") return JSON.stringify(v);
    return String(v);
  }

  // isTruthy 判断 bool 字段的当前值。
  //
  // 服务端可能给 "true" / true / 1 —— 都要认。
  function isTruthy(v) {
    if (v === true) return true;
    if (v === false || v === null || v === undefined) return false;
    var s = String(v).trim().toLowerCase();
    return s === "true" || s === "1" || s === "yes" || s === "on";
  }

  // buildRow 渲染单个配置项。
  //
  // p: { key, value, meta, t, esc }
  function buildRow(p) {
    var key = p.key;
    var v = p.value;
    var m = (p.meta || {})[key] || {};
    var t = p.t || ((zh) => zh);
    var esc = p.esc || ((s) => String(s));
    var typ = m.type || "string";
    var label =
      m.display_name || String(key).split(".").pop().replace(/_/g, " ");
    var desc = m.description || "";
    var id = fieldId(key);
    var raw = valueToInput(v);
    var inp;

    if (typ === "bool") {
      // 复选框：label 与控件同一行（否则勾选框孤零零在一行）。
      inp =
        '<label class="pcfg-bool"><input type="checkbox" id="' +
        id +
        '"' +
        (isTruthy(v) ? " checked" : "") +
        "><span>" +
        esc(label) +
        "</span></label>";
    } else if (typ === "select" && Array.isArray(m.options)) {
      var opts = m.options
        .map((o) => {
          var sv = String(o);
          return (
            '<option value="' +
            esc(sv) +
            '"' +
            (sv === raw ? " selected" : "") +
            ">" +
            esc(sv) +
            "</option>"
          );
        })
        .join("");
      inp = '<select id="' + id + '">' + opts + "</select>";
    } else if (typ === "password" || m.secret) {
      inp =
        '<div style="display:flex;gap:6px;align-items:center">' +
        '<input type="password" id="' +
        id +
        '" value="' +
        esc(raw) +
        '" placeholder="' +
        esc(m.placeholder || "") +
        '" autocomplete="new-password" style="flex:1">' +
        '<button type="button" class="btn-sm" style="flex:0 0 auto" onclick="toggleSecretVisibility(\'' +
        id +
        "')\">" +
        t("显示", "Show") +
        "</button></div>";
    } else {
      inp =
        '<input type="text" id="' +
        id +
        '" value="' +
        esc(raw) +
        '" placeholder="' +
        esc(m.placeholder || "") +
        '">';
    }

    return (
      '<div class="pcfg-row" data-key="' +
      esc(key) +
      '">' +
      (typ === "bool"
        ? ""
        : '<div class="pcfg-label">' + esc(label) + "</div>") +
      inp +
      (desc ? '<div class="pcfg-desc">' + esc(desc) + "</div>" : "") +
      cfgWarningHtml((p.warnings || {})[key]) +
      '<div class="pcfg-actions">' +
      '<button class="btn btn-sm btn-primary" onclick="savePluginConfig(' +
      JSON.stringify(key).replace(/"/g, "&quot;") +
      ')">' +
      t("保存", "Save") +
      "</button></div>" +
      "</div>"
    );
  }

  // buildBody 渲染整个弹框内容。
  //
  // p: { settings, meta, t, esc }
  // @returns {string} 空配置时返回一句提示而不是空容器（否则用户以为卡住了）
  function buildBody(p) {
    var t = p.t || ((zh) => zh);
    var settings = p.settings || {};
    var keys = Object.keys(settings).sort();
    if (!keys.length) {
      return (
        '<p class="pcfg-empty">' +
        t("该插件没有可配置项", "This plugin has no settings") +
        "</p>"
      );
    }
    var warnings = p.warnings || {};
    var banner = cfgWarningBannerHtml(
      Object.keys(warnings).map((k) => warnings[k]),
    );
    return (
      banner +
      keys
        .map((k) =>
          buildRow({
            key: k,
            value: settings[k],
            meta: p.meta || {},
            warnings: warnings,
            t: t,
            esc: p.esc,
          }),
        )
        .join("")
    );
  }

  // readValue 从 DOM 元素读回值，并按 meta.type 做类型转换。
  //
  // 这段单独提出来是因为它容易被写错：bool 要读 .checked（不是 .value），
  // 而文本要尝试 JSON.parse —— 服务端存的可能是数字/对象，原样回传字符串
  // 会让配置类型悄悄从 number 变成 string。
  function readValue(el, meta) {
    if (!el) return undefined;
    var typ = (meta || {}).type || "string";
    if (typ === "bool") return el.checked ? "true" : "false";
    if (typ === "select") return el.value;
    var raw = el.value;
    try {
      return JSON.parse(raw);
    } catch (e) {
      return raw;
    }
  }

  return {
    fieldId: fieldId,
    valueToInput: valueToInput,
    isTruthy: isTruthy,
    isSecretPlaceholderValue: isSecretPlaceholderValue,
    toggleSecretVisibility: toggleSecretVisibility,
    cfgWarningHtml: cfgWarningHtml,
    cfgWarningBannerHtml: cfgWarningBannerHtml,
    buildRow: buildRow,
    buildBody: buildBody,
    readValue: readValue,
  };
});
