// 插件 UI（反代页）子资源认证门禁。
// 根因：API key 连接下，插件页是在独立 Electron 窗口加载的；主文档可以带
// ?__token=，但 CSS/JS 等相对路径子资源是浏览器网络栈直接请求的，不会自动
// 带 token。旧实现 syncConnAuth 只把 c.headers 传给主进程 authRule（不含
// 连接上的 apiKey），于是子资源被反代 401 → 页面只剩无样式裸 HTML。
//
// 判据：
//   1. syncConnAuth 必须把 c.apiKey 合入主进程认证 headers（不覆盖显式头）；
//   2. authRule 注入请求头时，显式请求头优先（设备令牌不能被管理员 key 覆盖）；
//   3. 插件子资源请求（无显式头）能拿到 X-API-Key。

import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import vm from "node:vm";

const here = dirname(fileURLToPath(import.meta.url));
const APP = join(here, "renderer", "app.js");
const MAIN = join(here, "main.js");
const appSrc = readFileSync(APP, "utf8");
const mainSrc = readFileSync(MAIN, "utf8");

let failures = 0;
const check = (name, ok, detail) => {
  if (ok) console.log(`  ✓ ${name}`);
  else {
    failures++;
    console.log(`  ✗ ${name}${detail ? " — " + detail : ""}`);
  }
};

function extractFunction(src, signature) {
  const start = src.indexOf(signature);
  if (start < 0) return "";
  let i = src.indexOf("{", start);
  let depth = 0;
  for (; i < src.length; i++) {
    if (src[i] === "{") depth++;
    else if (src[i] === "}") {
      depth--;
      if (depth === 0) return src.slice(start, i + 1);
    }
  }
  return "";
}

// ── 1) 主进程 authRule：补齐缺失头、但保留显式头 ────────────────────
function makeHeaderHook() {
  const fn = extractFunction(mainSrc, "function installAuthRule()");
  if (!fn) return null;
  let hook = null;
  const sandbox = {
    URL,
    console: { log() {}, error() {} },
    log() {},
    require: () => ({
      session: {
        defaultSession: {
          webRequest: {
            onBeforeSendHeaders(cb) {
              hook = cb;
            },
            onHeadersReceived() {},
            onCompleted() {},
            onErrorOccurred() {},
          },
        },
      },
    }),
  };
  const init = [
    "let authRule = {",
    "  hosts: new Set(['example.com']),",
    "  urlHost: 'example.com',",
    "  headers: { 'X-API-Key': 'admin-key' },",
    "  cookie: '',",
    "  slSession: '',",
    "};",
  ].join("\n");
  vm.runInNewContext(init + "\n" + fn + "\ninstallAuthRule();", sandbox, {
    timeout: 3000,
  });
  return (url, requestHeaders) => {
    if (!hook) return null;
    let out = null;
    hook(
      {
        url,
        method: "GET",
        requestHeaders: Object.assign({}, requestHeaders || {}),
      },
      (res) => {
        out = res.requestHeaders;
      },
    );
    return out;
  };
}

const hook = makeHeaderHook();
check("能加载主进程 authRule 拦截器", hook !== null);
if (hook) {
  const sub = hook("https://example.com/qq/assets/webui.css", {});
  check(
    "★ 插件子资源请求自动补上 X-API-Key",
    !!sub && sub["X-API-Key"] === "admin-key",
    "插件窗口的 CSS/JS 请求没有被补 key（反代会 401）",
  );
  const explicit = hook("https://example.com/api/v1/device/online", {
    "X-API-Key": "device-token",
  });
  check(
    "显式 X-API-Key 不被管理员 key 覆盖（设备令牌优先）",
    !!explicit && explicit["X-API-Key"] === "device-token",
    "设备接口请求被管理员 key 覆盖 → device/online 会 401",
  );
  const explicitLower = hook("https://example.com/api/v1/device/online", {
    "x-api-key": "device-token",
  });
  const apiKeyHeaders = explicitLower
    ? Object.keys(explicitLower).filter((k) => k.toLowerCase() === "x-api-key")
    : [];
  check(
    "大小写不敏感地保留显式 X-API-Key",
    apiKeyHeaders.length === 1 &&
      explicitLower[apiKeyHeaders[0]] === "device-token",
    "出现了重复的 X-API-Key 头或值被覆盖",
  );
  const other = hook("https://other.example.net/x.css", {});
  check(
    "其它域名不被注入站点 API key",
    !!other && !other["X-API-Key"],
    "认证头泄露到了其它域名",
  );
}

// ── 2) 渲染进程 syncConnAuth：把连接 apiKey 交给主进程 ─────────────
const syncFn = extractFunction(appSrc, "async function syncConnAuth() {");
check("能从 app.js 抽出真实 syncConnAuth()", syncFn !== "");

async function runSync(conn) {
  let captured = null;
  const sandbox = {
    state: { currentConn: conn },
    window: {
      homeagent: {
        webui: {
          async setAuth(...args) {
            captured = args;
            return { ok: true };
          },
        },
      },
    },
    toast() {},
    __: (s) => s,
    openLoginWindow() {},
    setTimeout,
  };
  await vm.runInNewContext(
    `(async () => { ${syncFn}; return await syncConnAuth(); })()`,
    sandbox,
    { timeout: 3000 },
  );
  return captured;
}

{
  const captured = await runSync({
    type: "webui",
    url: "https://example.com",
    apiKey: "admin-key",
    headers: "",
    cookie: "",
    username: "",
    password: "",
  });
  check(
    "★ syncConnAuth 把连接 apiKey 合入主进程 headers",
    !!captured && captured[2] && captured[2]["X-API-Key"] === "admin-key",
    "主进程拿不到 API key ⇒ 插件窗口子资源仍会 401",
  );
}

{
  const captured = await runSync({
    type: "webui",
    url: "https://example.com",
    apiKey: "admin-key",
    headers: JSON.stringify({ "X-API-Key": "custom", "X-Other": "1" }),
    cookie: "",
    username: "",
    password: "",
  });
  check(
    "syncConnAuth 保留用户显式配置的 X-API-Key",
    !!captured &&
      captured[2]["X-API-Key"] === "custom" &&
      captured[2]["X-Other"] === "1",
    "自定义头被连接 apiKey 覆盖",
  );
}

console.log(failures === 0 ? "\n全部通过" : `\n${failures} 项未通过`);
process.exit(failures === 0 ? 0 : 1);
