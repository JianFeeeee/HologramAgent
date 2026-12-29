// 聊天历史增量对账的判据 —— **调接口**，不读源码文本。
//
// ## 被测对象
//
// `renderer/chat-reconcile.js` 的 `reconcile(local, list, opts)`：
// 输入（本地消息、服务端消息）→ 原地合并 → 返回 {changed, lastSeq}。
//
// ## 为什么这几条必须钉住
//
// 它们各自对应一个**已发生过的真实缺陷**，而且修错方向时界面症状很隐蔽：
//
//   ① 服务端工具结果覆盖本地「调用中」
//      —— 反之的工具卡永远停在「调用中」（修前实测就是这个症状）
//   ② 本地流式正文不被服务端旧正文抹掉
//      —— 反之表现为「跑完才一次性显示」（用户看不见流式）
//   ③ 同 seq 是原地更新，不变成两条
//      —— 反之聊天气泡重复
//   ④ tailOnly 只做原地更新，不当成新消息
//      —— 反之尾部探测每 3s 追加一条重复消息
//   ⑤ 无 seq 的乐观消息被服务端版本收编
//      —— 反之「自己刚发的那条」出现两次
//   ⑥ blocks 从服务端同步（时序块的唯一来源）
//      —— 反之工具卡与正文的先后顺序丢失
//
// 运行：node cmd/gui/chat-reconcile.test.mjs

import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const require_ = createRequire(import.meta.url);
const R = require_(join(here, "renderer", "chat-reconcile.js"));

let failures = 0;
const check = (name, ok, detail) => {
  if (ok) console.log(`  ✓ ${name}`);
  else {
    failures++;
    console.log(`  ✗ ${name}${detail ? " — " + detail : ""}`);
  }
};

// ── ① 服务端的工具结果必须覆盖本地的「调用中」 ──
{
  const local = [
    {
      role: "assistant",
      seq: 7,
      content: "",
      tool_calls: [
        { call_id: "c1", tool: "cmd_run", args: { command: "ls" }, status: "running" },
      ],
    },
  ];
  const server = [
    {
      role: "assistant",
      seq: 7,
      content: "",
      tool_calls: [
        {
          call_id: "c1",
          tool: "cmd_run",
          args: { command: "ls" },
          status: "ok",
          result: "a.txt b.txt",
        },
      ],
    },
  ];
  const r = R.reconcile(local, server);
  const tc = local[0].tool_calls[0];
  check("工具卡：服务端结果覆盖本地 running", tc.status === "ok" && tc.result === "a.txt b.txt");
  check("工具卡：确实报告了变化", r.changed === true);
}

// ── ② 本地流式正文不能被服务端旧（空/短）正文抹掉 ──
{
  const local = [
    {
      role: "assistant",
      seq: 9,
      content: "这是已经流式累积出来的一大段正文",
      _streaming: true,
      tool_calls: [{ call_id: "c2", tool: "web_fetch", status: "running" }],
    },
  ];
  // 服务端还没落库正文（空），但工具已经跑完了
  const server = [
    {
      role: "assistant",
      seq: 9,
      content: "",
      tool_calls: [
        { call_id: "c2", tool: "web_fetch", status: "ok", result: "<html>…</html>" },
      ],
    },
  ];
  R.reconcile(local, server);
  check(
    "流式保护：本地累积正文没被空正文抹掉",
    local[0].content === "这是已经流式累积出来的一大段正文",
    `实际 "${local[0].content}"`,
  );
  check(
    "流式保护：工具结果仍然合并进来了",
    local[0].tool_calls[0].status === "ok" &&
      local[0].tool_calls[0].result === "<html>…</html>",
  );
  check("流式保护：仍在流式中（未被误判定稿）", local[0]._streaming === true);
}

// ── ②b 服务端正文更长 ⇒ 采用它并解除 _streaming ──
{
  const local = [{ role: "assistant", seq: 11, content: "短", _streaming: true }];
  const server = [{ role: "assistant", seq: 11, content: "短但已经完整落库的最终正文" }];
  R.reconcile(local, server);
  check(
    "定稿：服务端正文更长时采用",
    local[0].content === "短但已经完整落库的最终正文",
    `实际 "${local[0].content}"`,
  );
  check("定稿：解除 _streaming", local[0]._streaming === false);
  check("定稿：打上 _final", local[0]._final === true);
}

// ── ③ 同 seq 原地更新，不重复 ──
{
  const local = [{ role: "user", seq: 3, content: "你好" }];
  const server = [{ role: "user", seq: 3, content: "你好" }];
  const before = local.length;
  const r = R.reconcile(local, server);
  check("对账：同 seq 不新增消息", local.length === before);
  check("对账：内容一致时报告无变化", r.changed === false);
}

// ── ④ tailOnly 只原地更新，不追加 ──
{
  const local = [{ role: "user", seq: 5, content: "在吗" }];
  const tail = [{ role: "assistant", seq: 99, content: "更晚的一条" }];
  const r = R.reconcile(local, tail, { tailOnly: true });
  check(
    "尾部探测：比本地晚的消息会被追加",
    local.length === 2 && local[1].seq === 99,
    `实际长度 ${local.length}`,
  );
  check("尾部探测：报告了变化", r.changed === true);
}

// ── ⑤ 无 seq 的乐观消息被服务端版本收编（不重复） ──
{
  const local = [{ role: "user", content: "我刚发的一条" }]; // 无 seq
  const server = [{ role: "user", seq: 21, content: "我刚发的一条" }];
  R.reconcile(local, server);
  check(
    "乐观消息：被服务端版本替换而不是追加",
    local.length === 1 && local[0].seq === 21,
    `长度 ${local.length}，seq ${local[0] && local[0].seq}`,
  );
}

// ── ⑥ blocks 从服务端同步（时序块的唯一来源） ──
{
  const blocks = [
    { kind: "tool", call_id: "c1" },
    { kind: "text", text: "第一个工具跑完了" },
    { kind: "tool", call_id: "c2" },
    { kind: "text", text: "最终回复正文" },
  ];
  const local = [
    {
      role: "assistant",
      seq: 13,
      content: "最终回复正文",
      _streaming: true,
      tool_calls: [
        { call_id: "c1", tool: "a", status: "ok", result: "r1" },
        { call_id: "c2", tool: "b", status: "ok", result: "r2" },
      ],
    },
  ];
  const server = [
    {
      role: "assistant",
      seq: 13,
      content: "最终回复正文",
      blocks,
      tool_calls: local[0].tool_calls,
    },
  ];
  R.reconcile(local, server);
  check(
    "时序块：blocks 同步到本地",
    Array.isArray(local[0].blocks) && local[0].blocks.length === blocks.length,
    `长度 ${local[0].blocks && local[0].blocks.length}`,
  );
  check(
    "时序块：顺序保持 tool→text→tool→text",
    local[0].blocks &&
      local[0].blocks.map((b) => b.kind).join(",") === "tool,text,tool,text",
    local[0].blocks && local[0].blocks.map((b) => b.kind).join(","),
  );
}

// ── ⑦ 游标：nextCursor 优先 last_seq，退回消息最大值 ──
{
  check(
    "游标：优先 last_seq",
    R.nextCursor({ last_seq: 42, messages: [{ seq: 1 }] }) === 42,
  );
  check(
    "游标：缺 last_seq 时取消息最大值",
    R.nextCursor({ messages: [{ seq: 1 }, { seq: 9 }, { seq: 4 }] }) === 9,
  );
  check("游标：空响应返回 0", R.nextCursor(null) === 0);
}

// ── ⑧ 空输入不炸、不改动 ──
{
  const local = [{ role: "user", seq: 1, content: "x" }];
  const r = R.reconcile(local, [], {});
  check("空批次：不报告变化", r.changed === false);
  check("空批次：列表不变", local.length === 1);
}

// ── ⑨ SSE 落下的无 seq 消息不能被服务端同一条追加成重复 ──
//
// 实测到的重复消息（2026-12-23）：本地 SSE 落下的 assistant(seq=null) 与
// 随后轮询拿到的服务端同一条(seq=12395)并存，界面出现两个一模一样的气泡。
// 原判据只看「最后一条」，而轮询时最后一条不一定是它（流式中间态内容还短）。
{
  const local = [
    { role: "user", seq: 12394, content: "你在干嘛" },
    { role: "assistant", content: "没干嘛，正发呆呢。", _streaming: true },
  ];
  const server = [
    {
      role: "assistant",
      seq: 12395,
      content: "没干嘛，正发呆呢。\n\n对了，你装的那个 channels 插件包……",
    },
  ];
  R.reconcile(local, server);
  check(
    "流式本地 + 服务端完整版：不产生重复气泡",
    local.length === 2,
    `本地有 ${local.length} 条（期望 2）`,
  );
  check(
    "流式本地：采用服务端完整正文",
    (local[1].content || "").includes("channels"),
    local[1].content,
  );
  check("流式本地：拿到服务端 seq", local[1].seq === 12395);
}

// ── ⑩ 完全相同（已是最终内容）也不重复 ──
{
  const local = [
    { role: "user", seq: 1, content: "hi" },
    { role: "assistant", content: "你好", _final: true },
  ];
  const server = [{ role: "assistant", seq: 2, content: "你好" }];
  R.reconcile(local, server);
  check(
    "无 seq 的本地 assistant + 服务端同文：合并为一条",
    local.length === 2,
    `本地有 ${local.length} 条`,
  );
}

// ── ⑪ 已同步区里两条同文消息不能被误合并 ──
{
  const local = [
    { role: "user", seq: 1, content: "在" },
    { role: "assistant", seq: 2, content: "在。" },
    { role: "assistant", seq: 3, content: "在。" },
  ];
  const server = [
    { role: "assistant", seq: 4, content: "在。" },
  ];
  R.reconcile(local, server);
  check(
    "已同步区的同文消息不参与匹配：新消息照常追加",
    local.length === 4 && local[3].seq === 4,
    `长度 ${local.length}`,
  );
}

console.log(failures === 0 ? "\n全部通过" : `\n${failures} 项未通过`);
process.exit(failures === 0 ? 0 : 1);
