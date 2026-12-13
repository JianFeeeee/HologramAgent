// 插件配置表单的判据 —— **调接口**，不读源码文本。
//
// ## 被测对象
//
// `renderer/plugin-config.js`：
//   buildBody({settings, meta, t, esc}) → HTML 字符串
//   readValue(el, meta)                 → 保存时要写回的值
//
// ## 为什么这些点必须钉住
//
// 每种字段类型必须渲染成**正确的控件**，否则用户改不了配置：
//
//   ① bool   → checkbox。渲染成文本框时用户得手打 "true"/"false"，
//              而服务端可能把 "1"/"yes" 也当真值 ⇒ 改不动。
//   ② select → 下拉。渲染成文本框时用户得记住选项拼写，
//              拼错会被服务端静默吞掉。
//   ③ 其它   → 文本框。
//   ④ 值回读：bool 读 .checked（**不是** .value，那是 "on"）；
//              文本尝试 JSON.parse（否则 number 配置会悄悄变 string）。
//   ⑤ 键 → id 的映射必须稳定唯一（保存时按同一 id 读回）。
//   ⑥ 空配置给明确提示，而不是空容器（否则用户以为弹框卡住）。
//
// 运行：node cmd/gui/plugin-config.test.mjs

import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const require_ = createRequire(import.meta.url);
const F = require_(join(here, "renderer", "plugin-config.js"));

let failures = 0;
const check = (name, ok, detail) => {
  if (ok) console.log(`  ✓ ${name}`);
  else {
    failures++;
    console.log(`  ✗ ${name}${detail ? " — " + detail : ""}`);
  }
};

const t = (zh) => zh;
const esc = (s) => String(s);

// ── ① bool → checkbox，且已勾选态正确 ──
{
  const html = F.buildBody({
    settings: { "plugin.qq.enabled": "true" },
    meta: { "plugin.qq.enabled": { type: "bool", display_name: "启用" } },
    t,
    esc,
  });
  check("bool：渲染成 checkbox", /type="checkbox"/.test(html));
  check("bool：true 时为勾选态", /checked/.test(html));
  check("bool：不渲染文本框", !/<input type="text"/.test(html));
}

// ── ② 各种「真值」写法都要认 ──
{
  for (const v of ["true", true, 1, "1", "yes", "on"]) {
    check(`bool：${JSON.stringify(v)} 判为真`, F.isTruthy(v) === true);
  }
  for (const v of ["false", false, 0, "", null, undefined]) {
    check(`bool：${JSON.stringify(v)} 判为假`, F.isTruthy(v) === false);
  }
}

// ── ③ select → 下拉，且当前值被选中 ──
{
  const html = F.buildBody({
    settings: { "plugin.mcp.transport": "stdio" },
    meta: {
      "plugin.mcp.transport": {
        type: "select",
        options: ["stdio", "sse", "http"],
      },
    },
    t,
    esc,
  });
  check("select：渲染成 select", /<select/.test(html));
  check("select：三个选项都在", (html.match(/<option/g) || []).length === 3);
  check(
    "select：当前值被选中",
    /value="stdio" selected/.test(html),
    html.match(/<option[^>]*>/g)?.join(" "),
  );
}

// ── ④ 普通字段 → 文本框，且**确实调用了传入的 esc** ──
//
// ★ 这里不能用恒等 esc 去断言转义结果 —— 转义是 esc 的职责，不是本模块的。
//   本模块的契约是"所有插值都过 esc"。所以用一个**会改内容**的 esc 探针，
//   验证它的返回值真的出现在了输出里。（第一版判据写成断言 "a&quot;b&lt;c"，
//   而传的是恒等 esc ⇒ 假红。）
{
  const probeEsc = (s) =>
    String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const html = F.buildBody({
    settings: { "plugin.qq.token": 'a"b<c' },
    meta: { "plugin.qq.token": { display_name: "Token" } },
    t,
    esc: probeEsc,
  });
  check("string：渲染成文本框", /<input type="text"/.test(html));
  check(
    "string：值经过 esc 处理（不会破属性）",
    html.includes("a&quot;b&lt;c"),
    html.match(/<input[^>]*>/)?.[0],
  );
  check(
    "string：原始未转义串没出现",
    !html.includes('"b<c'),
    "裸引号会提前闭合 value 属性",
  );
}

// ── ⑤ 对象值 → JSON，不是 [object Object] ──
{
  check(
    "对象值转 JSON",
    F.valueToInput({ a: 1 }) === '{"a":1}',
    F.valueToInput({ a: 1 }),
  );
  check("null 转空串", F.valueToInput(null) === "");
  check("数字转字符串", F.valueToInput(42) === "42");
}

// ── ⑥ 键 → id 稳定唯一 ──
{
  const a = F.fieldId("plugin.qq.token");
  const b = F.fieldId("plugin.calendar.token");
  check("fieldId：不同键不同 id", a !== b, a + " vs " + b);
  check("fieldId：同键稳定", F.fieldId("plugin.qq.token") === a);
  check("fieldId：不含点号（合法 HTML id）", !a.includes("."), a);
}

// ── ⑦ 空配置给提示，不给空容器 ──
{
  const html = F.buildBody({ settings: {}, meta: {}, t, esc });
  check("空配置：有提示文案", /没有可配置项/.test(html));
  check("空配置：不是纯空串", html.trim().length > 0);
}

// ── ⑧ readValue：bool 读 checked 而不是 value ──
{
  check(
    "readValue：bool 勾选 → \"true\"",
    F.readValue({ checked: true, value: "on" }, { type: "bool" }) === "true",
  );
  check(
    "readValue：bool 未勾选 → \"false\"",
    F.readValue({ checked: false, value: "on" }, { type: "bool" }) === "false",
  );
}

// ── ⑨ readValue：数字保持数字（不悄悄变字符串）──
{
  check(
    "readValue：文本 \"42\" → 数字 42",
    F.readValue({ value: "42" }, { type: "string" }) === 42,
  );
  check(
    "readValue：文本 \"abc\" → 字符串",
    F.readValue({ value: "abc" }, { type: "string" }) === "abc",
  );
  check(
    "readValue：JSON 对象还原",
    JSON.stringify(F.readValue({ value: '{"a":1}' }, { type: "string" })) ===
      '{"a":1}',
  );
}

// ── ⑩ 每个配置项都有保存按钮（否则那一项改不了）──
{
  const html = F.buildBody({
    settings: {
      "plugin.a.x": "1",
      "plugin.a.y": "2",
      "plugin.a.z": "3",
    },
    meta: {},
    t,
    esc,
  });
  const saveBtns = (html.match(/savePluginConfig\(/g) || []).length;
  check("每项都带保存按钮", saveBtns === 3, `只找到 ${saveBtns} 个`);
}

console.log(failures === 0 ? "\n全部通过" : `\n${failures} 项未通过`);
process.exit(failures === 0 ? 0 : 1);
