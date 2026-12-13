// 运维页的**布局模板**：输入状态 → 返回 HTML 字符串。
//
// ## 为什么单独一个模块
//
// 与 `chat-layout.js` 同一个理由：内联在 `app.js` 里时，判据只能切源码文本
// 数标签配平（脆弱且违反「不读源码做断言」的纪律）。抽成纯函数后判据直接拿
// 模板输出断言：`ops-layout.test.mjs` 数 div 深度、断言四个动作按钮都在、
// 断言 id 唯一。
//
// ## 为什么这个页面必须存在（对齐 WebUI 0c77f0fb / d66d32eb）
//
// 更新 / 重启 / 关机是**三个不可逆操作**，它们此前散落在「内核」页里，和
// 一堆只读指标混排 —— 用户一个误点就会重启内核（正在跑的对话直接中断）。
// 把它们集中到独立一页、并给出「运行时数字 + 实时日志 + goroutine 栈」的
// 上下文，是让操作者在**看到现场**的前提下动手。
//
// ## 依赖全部变成参数（p）
//
//	p.kernel   内核状态快照（版本 / 运行时长 / goroutines / 内存）
//	p.uptime   已格式化好的运行时长城（空则显示 "-"）
//	p.t        翻译函数（zh/en）
//	p.esc      转义函数
//
// 这样它零全局依赖 —— 渲染进程与 node 判据都能直接调。
(function (root, factory) {
  if (typeof module === "object" && module.exports) {
    module.exports = factory();
  } else {
    root.OpsLayout = factory();
  }
})(typeof self !== "undefined" ? self : this, function () {
  function buildOpsLayout(p) {
    p = p || {};
    var t = p.t || function (zh) { return zh; };
    var esc = p.esc || function (s) { return String(s); };
    var k = p.kernel || {};
    var b = k.build || {};
    var rt = k.runtime || {};

    // ★ 运行时长取 /kernel 的**顶层** uptime（sdk.KernelStatus.Uptime），
    //   不在 sections 的 runtime 段里。读错路径的症状是永远显示 "-"。
    var uptime = p.uptime || k.uptime || "-";
    var goroutines = rt.goroutines ? String(rt.goroutines) : "-";
    var mem = rt.memory_mb ? rt.memory_mb + " MB" : "-";
    var version = b.version ? "v" + b.version : "-";

    var html = '<div class="card ops">';

    // ── 顶栏：版本 / goroutines / 内存 / 运行时长 + 四个动作 ──
    html += '<div class="ops-top">';
    html += opsStat(t("当前版本", "Version"), esc(version));
    html += opsStat(t("运行时长", "Uptime"), esc(uptime));
    html += opsStat("Goroutines", esc(goroutines));
    html += opsStat(t("内存", "Memory"), esc(mem));

    html += '<div class="ops-actions">';
    html +=
      '<button class="btn btn-sm" onclick="opsUpdateCheck()" id="ops-update-check">' +
      t("检查更新", "Check") +
      "</button>";
    html +=
      '<button class="btn btn-sm btn-primary" onclick="opsUpdateApply()" id="ops-update-apply">' +
      t("立即更新", "Update now") +
      "</button>";
    html +=
      '<button class="btn btn-sm btn-warning" onclick="opsKernelRestart()" id="ops-restart">' +
      t("重启内核", "Restart") +
      "</button>";
    html +=
      '<button class="btn btn-sm btn-danger" onclick="opsKernelShutdown()" id="ops-shutdown">' +
      t("关机", "Shutdown") +
      "</button>";
    html += "</div>";

    html += '<div class="ops-status" id="ops-status"></div>';
    html += "</div>"; // .ops-top

    // ── 主体：左实时日志、右 goroutine 栈 ──
    html += '<div class="ops-main">';

    html += '<div class="ops-pane">';
    html += '<div class="ops-pane-head">';
    html += '<span class="ops-pane-title">' + t("实时日志", "Live logs") + "</span>";
    html += '<span class="ops-pane-meta" id="ops-log-meta"></span>';
    html +=
      '<label class="ops-toggle"><input type="checkbox" id="ops-log-follow" checked>' +
      t("跟随", "Follow") +
      "</label>";
    html +=
      '<button class="btn btn-sm btn-ghost" onclick="opsLogsClear()">' +
      t("清空", "Clear") +
      "</button>";
    html += "</div>";
    html += '<pre class="ops-log" id="ops-log"></pre>';
    html += "</div>"; // 日志栏

    html += '<div class="ops-pane">';
    html += '<div class="ops-pane-head">';
    html += '<span class="ops-pane-title">' + t("Go 堆栈", "Go stacks") + "</span>";
    html += '<span class="ops-pane-meta" id="ops-stack-meta"></span>';
    html +=
      '<button class="btn btn-sm btn-ghost" onclick="opsLoadStacks()">' +
      t("刷新", "Refresh") +
      "</button>";
    html += "</div>";
    html += '<pre class="ops-log ops-stack" id="ops-stack"></pre>';
    html += "</div>"; // 栈栏

    html += "</div>"; // .ops-main
    html += "</div>"; // .card
    return html;
  }

  function opsStat(label, value) {
    return (
      '<div class="ops-stat"><span class="ops-stat-k">' +
      label +
      '</span><span class="ops-stat-v">' +
      value +
      "</span></div>"
    );
  }

  return { buildOpsLayout: buildOpsLayout };
});
