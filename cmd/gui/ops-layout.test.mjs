// 运维页布局的判据 —— **调接口**，不读源码文本。
//
// ## 被测对象
//
// `renderer/ops-layout.js` 的 `buildOpsLayout(params)`：输入状态 →
// 返回 HTML 字符串。判据直接 require 它、拿输出断言。
//
// ## 为什么这些点必须钉住
//
//   ① 标签必须配平
//      —— 不配平 ⇒ 浏览器"尽力修复" ⇒ 后面的面板被塞进前一个内部，
//         父级 display:none ⇒ 看起来是空白页（chat-layout 上真发生过）
//   ② 四个不可逆动作按钮必须在，且 id 唯一
//      —— 缺一个就是功能缺失；id 重复会让 onclick 抓到错节点
//   ③ 危险动作必须与只读指标区分（重启/关机按钮不能是 btn-primary）
//      —— 误点会中断正在跑的对话
//   ④ 运行时长必须能读到（不能恒为 "-"）
//      —— 这是 WebUI 修过的真实缺陷（读错路径导致永远 "-"）
//   ⑤ 日志与栈两个容器必须在（id 唯一）
//
// 运行：node cmd/gui/ops-layout.test.mjs

import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const require_ = createRequire(import.meta.url);
const OpsLayout = require_(join(here, "renderer", "ops-layout.js"));

let failures = 0;
const check = (name, ok, detail) => {
  if (ok) console.log(`  ✓ ${name}`);
  else {
    failures++;
    console.log(`  ✗ ${name}${detail ? " — " + detail : ""}`);
  }
};

// 数 div 深度：最终必须回到 0（配平），且中途不得为负。
function divDepth(html) {
  const re = /<div\b|<\/div>/g;
  let depth = 0;
  let minDepth = 0;
  let m;
  while ((m = re.exec(html))) {
    depth += m[0] === "<div" ? 1 : -1;
    if (depth < minDepth) minDepth = depth;
  }
  return { depth, minDepth };
}

const CASES = [
  [
    "正常内核快照",
    {
      kernel: {
        uptime: "3h12m5s",
        build: { version: "1.4.0", commit: "abc1234" },
        runtime: { goroutines: 128, memory_mb: 256 },
      },
      uptime: "3h 12m 5s",
    },
  ],
  ["内核未响应（全空）", { kernel: {}, uptime: "" }],
];

for (const [label, params] of CASES) {
  const html = OpsLayout.buildOpsLayout({
    ...params,
    t: (zh) => zh,
    esc: (s) => String(s),
  });

  const { depth, minDepth } = divDepth(html);
  check(`${label}：div 标签配平`, depth === 0, `最终深度 ${depth}`);
  check(`${label}：没有多余的 </div>`, minDepth >= 0, `中途深度 ${minDepth}`);

  // 四个动作按钮：id 必须各自出现且唯一
  for (const id of ["ops-update-check", "ops-update-apply", "ops-restart", "ops-shutdown"]) {
    const count = html.split(`id="${id}"`).length - 1;
    check(`${label}：按钮 ${id} 出现且唯一`, count === 1, count === 0 ? "缺失" : `出现 ${count} 次`);
  }

  // 日志 / 栈容器
  for (const id of ["ops-log", "ops-stack"]) {
    const count = html.split(`id="${id}"`).length - 1;
    check(`${label}：容器 ${id} 出现且唯一`, count === 1, `出现 ${count} 次`);
  }

  // 危险动作必须是 danger/warning，不能是 primary（正强调色）
  check(
    `${label}：重启按钮不是 primary`,
    /btn-warning[^>]*id="ops-restart"|id="ops-restart"[^>]*btn-warning/.test(html),
  );
  check(
    `${label}：关机按钮是 danger`,
    /btn-danger[^>]*id="ops-shutdown"|id="ops-shutdown"[^>]*btn-danger/.test(html),
  );
}

// 运行时长：给了就必须渲染出来，不能恒为 "-"
{
  const html = OpsLayout.buildOpsLayout({
    kernel: { uptime: "5m0s" },
    uptime: "5m 0s",
    t: (zh) => zh,
    esc: (s) => String(s),
  });
  check("运行时长：渲染出传入的格式化值", html.includes("5m 0s"));
  check("运行时长：没有退化成占位符", !html.includes('>—<'));
}

// 缺 uptime 但 /kernel 有 → 不能显示 "-"（回退到内核字段）
{
  const html = OpsLayout.buildOpsLayout({
    kernel: { uptime: "42s" },
    uptime: "",
    t: (zh) => zh,
    esc: (s) => String(s),
  });
  check("运行时长：p.uptime 缺失时回退 /kernel.uptime", html.includes("42s"));
}

console.log(failures === 0 ? "\n全部通过" : `\n${failures} 项未通过`);
process.exit(failures === 0 ? 0 : 1);
