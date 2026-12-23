// 聊天历史的**增量对账**：服务端消息列表 → 并入本地消息列表。
//
// ## 为什么单独一个模块
//
// 这段逻辑原本内联在 `app.js` 的 `applyServerMessages` / `pollChatIncremental`。
// 内联的后果是判据只能读源码文本 —— 而这里真正要钉住的是**合并语义**：
//
//   · 服务端的工具结果必须能覆盖本地的「调用中」；
//   · 本地正在流式的正文**不能**被服务端旧正文抹掉；
//   · seq 相同的消息是原地更新，不能变成两条。
//
// 这些都是纯数据变换，直接拿输入打输出就能判，不需要 DOM、不需要网络。
// 抽成模块后判据调 `reconcile(local, list, opts)` 拿到结果断言（见
// `chat-reconcile.test.mjs`），与 `chat-layout.js` 的处理方式一致。
//
// ## 为什么客户端必须做这件事（而不是靠 SSE 拼）
//
// 服务端才是工具卡事实的权威持有者：
//
//	webui 插件 on_toolcall  阶段 → 建卡（status="running"，带 call_id）
//	webui 插件 after_toolcall 阶段 → 按 call_id 回填 result 与终态
//	webui 插件 output 阶段        → 追加 text 块，正文落库
//
// 而 SSE 的 stage 帧只带 `{phase, tool}`，**没有** call_id / args / result。
// 客户端不可能靠自己把工具卡收尾，只能从 /chat/history 取服务端已回填的那份。
// （对齐 WebUI 的 applyServerMessages，见 internal/plugins/webui/dashboard.js）
//
// ## 加载方式
//
// 渲染进程用 `<script src="chat-reconcile.js">`（无 import），
// node 判据用 `require`。UMD 同时满足两者（与 renderer/vendor/*.min.js 同形态）。
(function (root, factory) {
  if (typeof module === "object" && module.exports) {
    module.exports = factory();
  } else {
    root.ChatReconcile = factory();
  }
})(typeof self !== "undefined" ? self : this, function () {
  // 在「最近 N 条」里按 seq 反查：服务端消息总是落在尾部附近，
  // 全表扫描没有收益（200 条上限时也一样）。
  var SCAN_WINDOW = 12;

  // carry 把旧节点上的**仅客户端**标记带到新节点上。
  // 它们表达的是 DOM 动画状态（刚长出来 / 已收尾），服务端不知道也不该知道。
  function carry(prev, next) {
    if (prev && prev._final) next._final = true;
    if (prev && prev._grow) next._grow = true;
    return next;
  }

  // mergeStreaming 处理「本地这条消息正在流式」的情况。
  //
  // ## 为什么不整体替换
  //
  // 服务端只在 output 阶段才把正文落库。轮询在流式过程中拿到的往往还是
  // 空正文/旧正文，一旦整体替换，就把 SSE content_delta 已经累积的正文
  // 抹掉了 —— 用户看到的症状是「跑完才一次性显示」。
  //
  // 所以流式中的合并规则是：
  //   · tool_calls 以**服务端**为准（结果/终态只有服务端有）；
  //   · blocks 以**服务端**为准（时序顺序只有服务端有）；
  //   · 正文只在服务端更长时才采用（更长 = 最终内容已落库）；
  //   · 服务端已定稿且没有在跑的工具 ⇒ 解除 _streaming。
  function mergeStreaming(local, server) {
    var merged = false;

    if (server.tool_calls && server.tool_calls.length) {
      local.tool_calls = server.tool_calls;
      merged = true;
    }
    if (server.blocks && server.blocks.length) {
      local.blocks = server.blocks;
      merged = true;
    }

    var lc = local.content || "";
    var sc = server.content || "";
    if (sc && sc.length > lc.length) {
      local.content = sc;
      merged = true;
    }

    var serverToolRunning = false;
    (server.tool_calls || []).forEach(function (tc) {
      if (tc && !tc.result && tc.status !== "denied") serverToolRunning = true;
    });

    if (
      sc &&
      sc.length >= lc.length &&
      !serverToolRunning &&
      !(server.blocks && server.blocks.length)
    ) {
      local._streaming = false;
      local._final = true;
      merged = true;
    }
    return merged;
  }

  // findUnsyncedMatch 在「未同步尾部」（连续没有 seq 的本地消息）里找
  // 与服务端这条 sm 对应的那条，返回下标（找不到 -1）。
  //
  // 只在还没拿到 seq 的尾部里找 —— 一旦遇到有 seq 的消息就停，
  // 这样不会把两条**真实相邻的同文消息**（比如连答两次「在。」）误合并：
  // 已同步区里的消息都带 seq，不参与匹配。
  function findUnsyncedMatch(local, sm) {
    var role = sm.role || "";
    var scontent = sm.content || "";
    for (var i = local.length - 1; i >= 0; i--) {
      var m = local[i];
      if (!m) continue;
      if (m.seq != null && m.seq !== "") break; // 到达已同步区
      if ((m.role || "") !== role) continue;
      var c = m.content || "";
      // 完全相同，或本地是服务端的前缀（流式中途被轮询撞上）
      if (c === scontent) return i;
      if (c && scontent && scontent.indexOf(c) === 0) return i;
    }
    return -1;
  }

  // reconcile 把一批服务端消息并进本地列表（**原地修改** local）。
  //
  // @param {Array} local           本地消息列表（会被原地修改）
  // @param {Array} list            服务端返回的消息
  // @param {Object} [opts]
  // @param {boolean} [opts.tailOnly=false]
  //        只做原地更新与「比本地新才追加」。尾部探测用：那一次请求只为了
  //        拿回填结果，不该被当成「发现了一批新消息」。
  // @returns {{changed:boolean, lastSeq:number}} lastSeq 是见到过的最大 seq
  function reconcile(local, list, opts) {
    var tailOnly = !!(opts && opts.tailOnly);
    if (!list || !list.length) {
      return { changed: false, lastSeq: seqOf(local) };
    }

    var changed = false;

    list.forEach(function (sm) {
      if (!sm) return;
      var seq = sm.seq;

      var found = -1;
      for (var j = local.length - 1; j >= 0 && j >= local.length - SCAN_WINDOW; j--) {
        if (seq && local[j] && local[j].seq === seq) {
          found = j;
          break;
        }
      }

      if (found >= 0) {
        var localM = local[found];
        if (localM && localM._streaming) {
          if (mergeStreaming(localM, sm)) changed = true;
          return;
        }
        if (JSON.stringify(localM) !== JSON.stringify(sm)) {
          local[found] = carry(localM, sm);
          changed = true;
        }
        return;
      }

      if (tailOnly) {
        var lastS = local.length ? local[local.length - 1].seq : 0;
        if (seq && (!lastS || seq > lastS)) {
          local.push(sm);
          changed = true;
        }
        return;
      }

      // 找「未同步尾部」（没有 seq 的本地消息）里和服务端这条对得上的那一条。
      //
      // ★ 为什么不能只看最后一条（原实现）：
      //
      //   实测到的重复消息：本地 SSE 落下的 assistant（seq=null，当时内容
      //   还在流式、较短），3s 轮询拿到服务端已落库的同一条（seq=12395，
      //   内容完整）—— 两者内容不等 ⇒ 原判据不认 ⇒ 服务端那条被**追加**成
      //   新消息。随后 SSE final 又把本地那条改成完整内容 ⇒ 两条一模一样。
      //
      //   所以要在整个未同步尾部里找（不只最后一条），并且允许
      //   「本地是服务端的前缀」（流式中间态）。
      var li = findUnsyncedMatch(local, sm);
      if (li >= 0) {
        local[li] = carry(local[li], sm);
        changed = true;
        return;
      }

      local.push(sm);
      changed = true;
    });

    return { changed: changed, lastSeq: seqOf(local) };
  }

  // seqOf 取列表里的最大 seq（建立/推进增量游标用）。
  //
  // 用 seq 而不是下标：服务端 chatHistory 有上限（200），超了从头丢，
  // 下标会整体前移 —— 拿它当游标要么重复要么漏。seq 只增不减且随记录落盘。
  function seqOf(list) {
    var mx = 0;
    (list || []).forEach(function (m) {
      if (m && m.seq > mx) mx = m.seq;
    });
    return mx;
  }

  // nextCursor 从**服务端响应**里取游标：优先服务端给的 last_seq，
  // 没有就退回消息里的最大值。
  function nextCursor(resp) {
    if (!resp) return 0;
    if (typeof resp.last_seq === "number") return resp.last_seq;
    return seqOf(resp.messages);
  }

  return {
    reconcile: reconcile,
    seqOf: seqOf,
    nextCursor: nextCursor,
  };
});
