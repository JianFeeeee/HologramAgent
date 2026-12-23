// 渲染进程「引用了但没定义」的判据 —— 在真实 Electron 里跑一遍。
//
// ## 为什么需要这条（它是用一次真实事故换来的）
//
// 2026-12-13：给 GUI 加「运行时长改读内核 start_time」时，辅助函数
// `uptimeText` / `kernelStartedAt` / `parseDurationMs` 的定义在某次大范围
// 删除里被一起切掉了，只剩调用点。而当时 **17 组判据全绿** ——
// 因为它们没有一条会在运行期求值 `uptimeText`。
//
// 症状是致命的：概览页渲染时抛 ReferenceError，整个 overview 白掉。
// 而静态检查（node --check）看不出来：语法完全合法，缺的是运行期绑定。
//
// ## 这条判据做什么
//
// 把 app.js 里的**顶层函数名**全列出来，逐个在页面上下文里求值
// `typeof <name>`，任何 `undefined` 都算失败。
//
// 覆盖不到的情况（明确写下来，免得以为它万能）：
//   · 只在特定分支才调用的函数（本判据只查定义存在性，不查调用正确性）
//   · 闭包内的局部函数
//   · 事件处理器里的字符串代码（onclick="..."）—— 那部分靠 CDP 冒烟
//
// 运行：node cmd/gui/renderer-bindings.test.mjs
// 前置：需要一个开着的 GUI 实例并暴露 CDP 端口（见下方 CDP_PORT）。
// 若连不上 CDP，本判据**跳过**并打印说明（不判失败）—— 它是冒烟级判据，
// 不该让 CI 在没有图形环境时红。

import fs from "node:fs";
import http from "node:http";
import crypto from "node:crypto";
import net from "node:net";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const CDP_PORT = Number(process.env.CDP_PORT || 9222);

let failures = 0;
const check = (name, ok, detail) => {
  if (ok) console.log(`  ✓ ${name}`);
  else {
    failures++;
    console.log(`  ✗ ${name}${detail ? " — " + detail : ""}`);
  }
};

// ── 静态侧：从 app.js 抽出所有顶层函数名 ──
const appSrc = fs.readFileSync(join(here, "renderer", "app.js"), "utf8");
const fnNames = [
  ...appSrc.matchAll(/^function ([A-Za-z_$][\w$]*)\s*\(/gm),
].map((m) => m[1]);

check(
  "能抽出 app.js 的顶层函数名",
  fnNames.length >= 50,
  `只抽到 ${fnNames.length} 个 —— 正则可能已与写法漂移`,
);

// ── 试探 CDP 是否可用 ──
const cdpUp = await new Promise((res) => {
  const req = http.get(
    { host: "127.0.0.1", port: CDP_PORT, path: "/json/list", timeout: 1500 },
    (r) => {
      let d = "";
      r.on("data", (c) => (d += c));
      r.on("end", () => {
        try {
          res(JSON.parse(d).some((t) => t.type === "page"));
        } catch {
          res(false);
        }
      });
    },
  );
  req.on("error", () => res(false));
  req.on("timeout", () => {
    req.destroy();
    res(false);
  });
});

if (!cdpUp) {
  console.log(
    `\n  ⓘ 跳过运行时绑定检查：CDP ${CDP_PORT} 连不上。\n` +
      `    要跑这条判据，先启动 GUI 并带 --remote-debugging-port=${CDP_PORT}：\n` +
      `      cd cmd/gui && ./node_modules/.bin/electron . --no-sandbox --remote-debugging-port=${CDP_PORT}\n` +
      `    静态侧已通过（${fnNames.length} 个顶层函数名已抽出）。`,
  );
  process.exit(0);
}

// ── 最小 WebSocket 客户端（避免引入第三方依赖）──
function wsConnect(url) {
  return new Promise((resolve, reject) => {
    const u = new URL(url);
    const key = crypto.randomBytes(16).toString("base64");
    const sock = net.connect(Number(u.port), u.hostname, () => {
      sock.write(
        `GET ${u.pathname}${u.search} HTTP/1.1\r\nHost: ${u.host}\r\n` +
          `Upgrade: websocket\r\nConnection: Upgrade\r\n` +
          `Sec-WebSocket-Key: ${key}\r\nSec-WebSocket-Version: 13\r\n\r\n`,
      );
    });
    let handshaked = false;
    let buf = Buffer.alloc(0);
    const listeners = [];
    sock.on("data", (chunk) => {
      buf = Buffer.concat([buf, chunk]);
      if (!handshaked) {
        const idx = buf.indexOf("\r\n\r\n");
        if (idx < 0) return;
        if (!/101/.test(buf.slice(0, idx).toString())) {
          return reject(new Error("ws handshake failed"));
        }
        handshaked = true;
        buf = buf.slice(idx + 4);
        resolve({ send, onMessage, close });
      }
      while (buf.length >= 2) {
        const masked = (buf[1] & 0x80) !== 0;
        let len = buf[1] & 0x7f;
        let off = 2;
        if (len === 126) {
          if (buf.length < 4) return;
          len = buf.readUInt16BE(2);
          off = 4;
        } else if (len === 127) {
          if (buf.length < 10) return;
          len = Number(buf.readBigUInt64BE(2));
          off = 10;
        }
        const maskLen = masked ? 4 : 0;
        if (buf.length < off + maskLen + len) return;
        let payload = buf.slice(off + maskLen, off + maskLen + len);
        if (masked) {
          const mask = buf.slice(off, off + 4);
          payload = Buffer.from(payload.map((b, i) => b ^ mask[i % 4]));
        }
        buf = buf.slice(off + maskLen + len);
        const txt = payload.toString();
        listeners.forEach((fn) => fn(txt));
      }
    });
    sock.on("error", reject);

    function send(obj) {
      const data = Buffer.from(JSON.stringify(obj));
      const mask = crypto.randomBytes(4);
      let header;
      if (data.length < 126) header = Buffer.from([0x81, 0x80 | data.length]);
      else if (data.length < 65536) {
        header = Buffer.alloc(4);
        header[0] = 0x81;
        header[1] = 0x80 | 126;
        header.writeUInt16BE(data.length, 2);
      } else {
        header = Buffer.alloc(10);
        header[0] = 0x81;
        header[1] = 0x80 | 127;
        header.writeBigUInt64BE(BigInt(data.length), 2);
      }
      const m = Buffer.from(data.map((b, i) => b ^ mask[i % 4]));
      sock.write(Buffer.concat([header, mask, m]));
    }
    function onMessage(fn) {
      listeners.push(fn);
    }
    function close() {
      sock.end();
    }
  });
}

const targets = await new Promise((res, rej) => {
  http
    .get({ host: "127.0.0.1", port: CDP_PORT, path: "/json/list" }, (r) => {
      let d = "";
      r.on("data", (c) => (d += c));
      r.on("end", () => res(JSON.parse(d)));
    })
    .on("error", rej);
});
// ★ 必须精确选中**主窗口**（file://…/index.html）。
//
//   原来写的是“第一个 type===page”—— 而主窗口打开过插件 UI
//   之后，CDP 的 target 列表里会多出那些页面，顺序不保证。
const page = targets.find(
  (t) => t.type === "page" && /\/index\.html$/.test(t.url || ""),
);
//   实测：连到了 /qq/ 页面 ⇒ 所有函数都 typeof=undefined，
//   判据全红，而真相是“没连对窗口”。
//
//   这是判据自身的缺陷：宁可报“找不到主窗口”，
//   也不能拿别的窗口去断言。
if (!page) {
  console.log(
    "\n  ⓘ 跳过：CDP 没有主窗口（需 url 以 /index.html 结尾）。\n" +
      "    现有 target：" +
      targets.map((t) => t.url).join(", "),
  );
  process.exit(0);
}

const ws = await wsConnect(page.webSocketDebuggerUrl);
let msgId = 0;
const pending = new Map();
ws.onMessage((raw) => {
  const m = JSON.parse(raw);
  if (m.id && pending.has(m.id)) {
    pending.get(m.id)(m);
    pending.delete(m.id);
  }
});
const send = (method, params) =>
  new Promise((res) => {
    const mid = ++msgId;
    pending.set(mid, res);
    ws.send({ id: mid, method, params });
  });

await send("Runtime.enable");

const missing = [];
for (const name of fnNames) {
  const r = await send("Runtime.evaluate", {
    expression: `typeof ${name}`,
    returnByValue: true,
  });
  const t = r.result?.result?.value;
  if (t !== "function") missing.push(`${name} (typeof=${t})`);
}

check(
  "★ 每个顶层函数在运行期都能解析到定义",
  missing.length === 0,
  missing.length
    ? `以下函数被引用但未定义（概览/对话页会抛 ReferenceError）：\n       - ` +
      missing.join("\n       - ")
    : "",
);

// ── 关键页面能真渲染出来（不只是函数存在）──
//
// 内容门槛要容忍「未连接」状态：没有后端连接时 kernel 页只有一句
// 「内核未响应」（91 字符），那是**正常内容**而非空页。判据不该依赖
// 连接状态 —— 否则换个干净的 userData 目录就红。
const NOT_CONNECTED_HINT = /未响应|未连接|请先在设置|No backend/;

for (const view of ["chat", "overview", "ops", "kernel"]) {
  const r = await send("Runtime.evaluate", {
    expression: `(function(){
      try {
        switchView(${JSON.stringify(view)});
        var el = document.getElementById("view-${view}");
        return JSON.stringify({
          ok: true,
          len: el ? el.innerHTML.length : 0,
          text: el ? el.innerText.slice(0, 200) : ""
        });
      } catch (e) { return JSON.stringify({ ok: false, err: e.message }); }
    })()`,
    returnByValue: true,
  });
  const raw = r.result?.result?.value || "{}";
  let parsed = {};
  try {
    parsed = JSON.parse(raw);
  } catch {}
  check(
    `页面 ${view} 渲染无异常`,
    parsed.ok === true,
    parsed.err || "",
  );
  const hasContent =
    (parsed.len || 0) > 100 || NOT_CONNECTED_HINT.test(parsed.text || "");
  check(
    `页面 ${view} 有内容`,
    hasContent,
    `innerHTML 只有 ${parsed.len} 字符，文本「${(parsed.text || "").slice(0, 60)}」`,
  );
}

ws.close();
console.log(failures === 0 ? "\n全部通过" : `\n${failures} 项未通过`);
process.exit(failures === 0 ? 0 : 1);
