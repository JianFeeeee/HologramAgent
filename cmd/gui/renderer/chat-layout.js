// 对话页（chat 视图）的**布局模板**：输入状态 → 返回 HTML 字符串。
// ## 为什么单独一个模块
// 抽成模块后判据能直接拿**模板输出**断言：
//	布局({...}) → 字符串 → 数标签配平 / 断言每个面板都在 / 断言 id 唯一
// 这才是「面向接口」：判据调函数拿到产出，不读实现。
// ## 依赖全部变成参数（p）
//	p.kernel        内核状态快照（用于记忆/知识计数）
//	p.chatStage     当前阶段徽标文本
//	p.messages      消息数组（只用 .length，判空态）
//	p.currentConn   当前连接（决定是否渲染「未配置后端」引导页）
//	p.t             翻译函数（zh/en）
//	p.esc           转义函数
// 这样它零全局依赖 —— 渲染进程与 node 判据都能直接调。
//
// ## 页签：4 个（对齐 WebUI d66d32eb 的「页面精简」）
//
// 对话 / 星图 / 命令 / 知识。
//
//   · 删了「记忆」「上下文」—— WebUI 是整体删掉（不是搬走）：
//     queryMemoryContext 在 WebUI 已成孤儿函数，记忆能力收进星图与总览 KPI。
//     这两个面板各自只有一个输入框 + 一个按钮，却把页签栏撑成 7 个。
//   · 「终端」+「运行中命令」合并成「命令」（双栏：命令历史 | 终端会话）：
//     两者回答同一个问题「刚才跑了什么」，分两个页签要切两次屏才能拼出全貌。
//
// // ## 加载方式
//
// 渲染进程用 `<script src="chat-layout.js">`（无 import），
// node 判据用 `require`。UMD 同时满足两者（与 renderer/vendor/*.min.js 同形态）。
((root, factory) => {
  if (typeof module === "object" && module.exports) {
    module.exports = factory();
  } else {
    root.ChatLayout = factory();
  }
})(typeof self === "undefined" ? this : self, () => {
  function buildChatLayout(p) {
    var k = (p && p.kernel) || {};
    var html = '<div class="chat-layout">';
    // ★ 4 个页签（对齐 WebUI d66d32eb 的页面精简）：删「记忆」「上下文」，
    //   「终端」+「运行中命令」合并成「命令」。理由见本文件顶部注释。
    html +=
      '<div class="chat-tabs">' +
      '<span class="active" onclick="switchChatPanel(\'chat\',this)">' +
      p.t("对话", "Chat") +
      "</span>" +
      "<span onclick=\"switchChatPanel('starmap',this)\">" +
      p.t("星图", "Star Map") +
      "</span>" +
      "<span onclick=\"switchChatPanel('cmd',this)\">" +
      p.t("命令", "Commands") +
      "</span>" +
      "<span onclick=\"switchChatPanel('knowledge',this)\">" +
      p.t("知识", "Knowledge") +
      "</span>" +
      "</div>";
    if (!p.currentConn) {
      html +=
        '<div class="chat-panel active" id="chat-panel-chat"><div class="card setup-card">' +
        '<svg class="setup-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M21 11.5a8.38 8.38 0 0 1-.9 3.8 8.5 8.5 0 0 1-7.6 4.7 8.38 8.38 0 0 1-3.8-.9L3 21l1.9-5.7a8.38 8.38 0 0 1-.9-3.8 8.5 8.5 0 0 1 4.7-7.6 8.38 8.38 0 0 1 3.8-.9h.5a8.48 8.48 0 0 1 8 8v.5z"/></svg>' +
        "<h2>" +
        p.t("未配置后端", "No backend configured") +
        "</h2>" +
        "<p>" +
        p.t(
          "连接 HologramAgent 服务端后即可开始对话。请在设置中添加后端连接。",
          "Connect to a HologramAgent server to start chatting. Add a backend connection in Settings.",
        ) +
        "</p>" +
        '<button class="btn btn-primary" onclick="goSettingsConn()">' +
        p.t("前往设置添加后端", "Go to Settings to add backend") +
        "</button>" +
        "</div></div>";
      var offlinePanels = ["starmap", "cmd", "knowledge"];
      for (var p2 = 0; p2 < offlinePanels.length; p2++) {
        html +=
          '<div class="chat-panel" id="chat-panel-' +
          offlinePanels[p2] +
          '"><div class="card"><p style="color:var(--text-muted)">' +
          p.t(
            "请先在设置中添加后端连接",
            "Add a backend connection in Settings first",
          ) +
          "</p></div></div>";
      }
      html += "</div>"; // 闭合 .chat-layout
      return html;
    }
    html +=
      '<div class="chat-panel active" id="chat-panel-chat">' +
      '<div class="chat-workspace">' +
      '<aside class="chat-agent-sidebar" id="chat-agent-sidebar"></aside>' +
      '<div class="chat-main">';
    // ★ 不再自建「对话」标题（对齐 WebUI d66d32eb「页面内部自建 <h2> 标题
    //   全部移除，只留全局顶栏面包屑」）。面包屑已经写着「对话」，
    //   这里再写一遍就是同一屏内重复两次同一个词。
    //   只保留带信息的徐标行（阶段/用量）。
    html +=
      '<div class="card"><h2 class="panel-badges">' +
      '<span id="chat-stage" class="badge" style="font-size:11px;font-weight:400;display:none">' +
      p.esc(p.chatStage || "") +
      "</span>" +
      ' <span id="chat-owner-badge" class="badge" title="webui 输入当前归属" style="font-size:10px;font-weight:400;display:none"></span>' +
      '</h2><div class="chat-messages" id="chat-msgs">';
    if (p.messages.length === 0) {
      var emptyText =
        p.isMainAgent === false
          ? p.t("该 agent 暂无聊天记录", "No chat history for this agent yet")
          : p.t(
              "开始与您的 HologramAgent 聊天吧",
              "Start chatting with your HologramAgent",
            );
      html +=
        '<div class="empty-state" style="flex:1;display:flex;align-items:center;justify-content:center"><p>' +
        p.esc(emptyText) +
        "</p></div>";
    }
    var inputPlaceholder =
      p.placeholder ||
      p.t(
        "输入消息...（Enter 发送，Shift+Enter 换行）",
        "Type a message... (Enter to send, Shift+Enter for newline)",
      );
    html +=
      "</div>" +
      '<div class="chat-input-row">' +
      '<input type="file" id="chat-file" style="display:none" onchange="sendChatFile(this.files[0]);this.value=\'\'">' +
      '<button class="btn" onclick=\'document.getElementById("chat-file").click()\' id="chat-file-btn" title="' +
      p.esc(p.t("发送文件", "Send file")) +
      '" style="padding:0 12px;display:flex;align-items:center">' +
      '<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M21.44 11.05l-9.19 9.19a6 6 0 01-8.49-8.49l9.19-9.19a4 4 0 015.66 5.66l-9.2 9.19a2 2 0 01-2.83-2.83l8.49-8.48"/></svg>' +
      "</button>" +
      // ★ <input> → <textarea rows=1> + 自增高（对齐 WebUI 566492c1）。
      //
      // 单行 input 的问题不是「丑」，而是**多行消息根本写不了**：粘进来的多行
      // 文本会被抹成一行，而 agent 场景里粘代码、列清单是常态。
      //
      // Enter 发送 / Shift+Enter 换行 是两端统一的约定；shiftKey 与 isComposing
      // 两个判断都不能少（后者是中文输入法选字状态，此时回车是「确认候选词」，
      // 不能被当成发送）。
      '<textarea id="chat-input" rows="1" placeholder="' +
      p.esc(inputPlaceholder) +
      '" oninput="autoGrowChatInput(this)" onkeydown="if(event.key===\'Enter\'&&!event.shiftKey&&!event.isComposing){event.preventDefault();sendChat();}"></textarea>' +
      '<button class="btn" onclick="interruptChat()" id="chat-stop-btn" style="display:none;background:#d1383d;color:#fff">' +
      p.t("停止", "Stop") +
      "</button>" +
      '<button class="btn btn-primary" onclick="sendChat()" id="chat-send-btn">' +
      p.t("发送", "Send") +
      "</button>" +
      "</div></div></div></div></div>";
    html +=
      '<div class="chat-panel" id="chat-panel-starmap"><div class="card"><h2>' +
      p.t("星图", "Star Map") +
      "</h2>" +
      '<div id="sm-container-chat" style="display:flex;align-items:center;justify-content:center;min-height:480px"><div class="ha-dots-panel"><span class="ha-dots ha-dots-lg"><i></i><i></i><i></i></span></div></div></div></div>';
    html +=
      // ★ 「终端」+「运行中命令」合并成一个「命令」页，双栏并排
      //   （对齐 WebUI d66d32eb）。两者回答的是同一个问题「刚才跑了什么」，
      //   分成两个页签要把屏幕切两次才能拼出全貌。
      //   容器 id（term-list / cmd-list 与两个计数徽标）保持不变，
      //   renderTerminals / renderCmdHistory 无需改动。
      '<div class="chat-panel" id="chat-panel-cmd"><div class="card">' +
      '<div class="cmd-split">' +
      '<div class="cmd-col">' +
      '<div class="cmd-col-head">' +
      p.t("命令历史", "Command history") +
      ' <span id="cmd-count-badge" class="badge badge-blue">0</span></div>' +
      '<div id="cmd-list" class="cmd-list"></div>' +
      "</div>" +
      '<div class="cmd-col">' +
      '<div class="cmd-col-head">' +
      p.t("终端会话", "Terminal sessions") +
      ' <span id="term-count-badge" class="badge badge-blue">0</span></div>' +
      '<div id="term-list" class="cmd-list"></div>' +
      "</div>" +
      "</div></div></div>";
    html +=
      // ★ 知识库页双栏（对齐 WebUI d66d32eb）：左侧分类树 + 计数 +「+」，
      //   右侧搜索框与结果。旧实现把计数/搜索/创建堆成一列，分类树没有
      //   展示入口，也没法按分类过滤。
      '<div class="chat-panel" id="chat-panel-knowledge"><div class="card">' +
      '<div class="know-split">' +
      '<div class="know-side">' +
      '<div class="know-add-row">' +
      '<button class="know-add-btn" onclick="openKnowledgeAdd()" title="' +
      p.esc(p.t("添加知识", "Add knowledge")) +
      '" aria-label="' +
      p.esc(p.t("添加知识", "Add knowledge")) +
      '">+</button>' +
      '<span class="know-count"><b id="know-count">' +
      ((k?.knowledge &&
        (k.knowledge.item_count == null
          ? k.knowledge.stats && k.knowledge.stats.knowledge_count != null
            ? k.knowledge.stats.knowledge_count
            : k.knowledge.stats && k.knowledge.stats.vector_count
          : k.knowledge.item_count)) ??
        "-") +
      "</b> " +
      p.t("条知识", "items") +
      "</span>" +
      "</div>" +
      '<div class="know-side-title">' +
      p.t("分类", "Categories") +
      "</div>" +
      '<div id="know-tree" class="know-tree"></div>' +
      "</div>" +
      '<div class="know-main">' +
      '<div class="know-search">' +
      '<input id="know-query" placeholder="' +
      p.esc(p.t("搜索知识", "Search knowledge")) +
      '">' +
      '<button class="btn btn-primary btn-sm" onclick="searchKnowledgeChat()">' +
      p.t("搜索", "Search") +
      "</button>" +
      '<button class="btn btn-sm btn-ghost" onclick="clearKnowledgeCategory()">' +
      p.t("全库", "All") +
      "</button>" +
      "</div>" +
      '<div id="know-cat-scope" class="know-scope"></div>' +
      '<div id="know-result-chat" class="know-results"></div>' +
      '<span id="know-media-hint" class="know-add-hint"></span>' +
      "</div>" +
      "</div>" +
      "</div></div>";
    // ★ 闭合最外层 .chat-layout。
    // 原 buildChatLayout 里 `<div class="chat-layout">` 只有开标签、没有对应
    // 的 `</div>`。浏览器会"尽力修复"把它补在末尾，所以**肉眼看不出问题** ——
    // 这正是它一直没被发现的原因。但 `chat-panel-dom.test.mjs` 从
    // `chat-panel active` 处开始切片，把最外层那个 div 跳过了，于是判据是绿的。
    // 抽成纯模板后一数深度就露出来：无连接/有连接两个分支最终深度都是 1。
    html += "</div>";
    return html;
  }

  return { buildChatLayout: buildChatLayout };
});
