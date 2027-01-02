// 窗口/renderer 存活性的行为判据。
// ## 要判的是什么
// 原因链（三个洞叠加）：
//  1. **没有任何崩溃监听**。全代码搜不到 render-process-gone /
//     unresponsive / child-process-gone。renderer 被 Chromium 回收
//     （GPU context lost，或渲染进程被判hung 杀掉）后，没有任何代码
//     感知这件事。
// 2. **窗口「可见」不等于「有内容」**。
//  3. **ready-to-show 用了 once**。once 只等第一次首帧；窗口被系统回收后
//     重建、或 GPU 重启后重新 load，那些路径都需要再show 一次，
//     once 让它们静默失败。
// ## 为什么用文本扫描而非真跑
// 故从源码判「该有的监听与判据是否在位」——与 endpoint-align / device-bridge-liveness 同路子。
// 真正需要证明「重载后能出内容」时，靠 device-bridge-liveness 那类跑真实函数的判据。
// 运行：node window-liveness.test.mjs

import { readFileSync, existsSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import { createRequire } from "node:module";

const here = dirname(fileURLToPath(import.meta.url));
const MAIN = join(here, "main.js");

function loadWindowShow() {
  try {
    return createRequire(import.meta.url)(join(here, "renderer", "window-show.js"));
  } catch (e) {
    return null;
  }
}

let failures = 0;
const check = (name, ok, detail) => {
  if (ok) {
    console.log(`  ✓ ${name}`);
  } else {
    failures++;
    console.log(`  ✗ ${name}${detail ? " — " + detail : ""}`);
  }
};

if (!existsSync(MAIN)) {
  console.error(`找不到 main.js：${MAIN}`);
  process.exit(1);
}
const src = readFileSync(MAIN, "utf8");

// ── 1) renderer 崩溃监听必须存在 ───────────────────────────────────
// 没有它 ⇒ renderer 挂掉全程无感知，窗口留在白屏态。

check(
  "监听 render-process-gone",
  /webContents\.on\(\s*["']render-process-gone["']/.test(src),
  "没有 renderer 崩溃监听 —— 渲染进程挂掉时窗口会永久白屏",
);

const goneHandler = src.match(
  /webContents\.on\(\s*["']render-process-gone["'][\s\S]{0,900}?\n {2}\}\);/,
);
check(
  "renderer 崩溃后有恢复动作",
  goneHandler ? /reload\(\)/.test(goneHandler[0]) : false,
  goneHandler
    ? "崩溃分支里没有 reload —— 监听到了也不自愈"
    : "找不到 render-process-gone 处理块",
);

// OOM 时必须**不**reload：重建只会立刻再崩一次，反复重启会把机器拖死。
check(
  "OOM 崩溃不自动重载",
  goneHandler ? /oom/.test(goneHandler[0]) : false,
  "未区分 reason==='oom' —— 内存不足时反复 reload 会打爆机器",
);

// ── 2) GPU 崩溃监听 ────────────────────────────────────────────────
// 无边框窗口（frame:false）在 GPU 进程重启后，常见「停在上一帧不动」
// 或整片白 —— 与 renderer 崩溃是不同现象，但表现重合。

check(
  "监听 child-process-gone 且覆盖 GPU",
  /app\.on\(\s*["']child-process-gone["']/.test(src) &&
    /type\s*!==\s*["']GPU["']\s*\)?\s*return/.test(src),
  "没有 GPU 崩溃恢复 —— 无边框窗口在 GPU 重启后可能停在空白帧",
);

// ── 3) 显示路径必须查 renderer 健康 ───────────────────────────────
// 这是「白屏」被直接看见的地方：只判 isVisible() 会跳过 show()。

// showMainWindow 的源码切片。
// ★ 不用 /function showMainWindow\(\)[\s\S]*?\n}\n/ —— 函数体内有多处嵌套闭合（try/catch/if），非贪婪匹配会在中途的 `\n}\n` 就停，切片里根本不含函数尾部那几行。
function sliceFunction(name) {
  const start = src.indexOf(`function ${name}(`);
  if (start < 0) return null;
  const lines = src.slice(start).split("\n");
  const out = [lines[0]];
  for (let i = 1; i < lines.length; i++) {
    out.push(lines[i]);
    // 列 0 的右花括号 = 顶层函数体结束（嵌套闭合都有缩进）。
    if (lines[i] === "}") return out.join("\n");
  }
  return out.join("\n");
}

// ── 3) 「唤起窗口」的决策：**调接口**断言 ─────────────────────────
// 决策已抽到 `renderer/window-show.js` 的 `decideShow(state)`。
// 原判据正则匹配 showMainWindow 切片里有没有 `if (wc.isCrashed())` 与
// 紧跟的 `reload()` —— 那只能证明"源码里出现过这两个词"。
// 现在喂状态、断言动作：
{
  const W = loadWindowShow();
  check("能加载 window-show.js", W !== null);
  if (W) {
    const d = W.decideShow;

    const crashed = d({ exists: true, crashed: true, visible: true });
    check(
      "★ renderer 崩溃时必须先 reload 再 show",
      crashed.reload === true && crashed.show === true,
      "崩溃了只 show 不 reload ⇒ 窗口句柄还在、isVisible() 仍为 true，" +
        "但内容是空的 ⇒ 托盘打开就是白屏且**永远不会自愈**（2026-10-05 实测故障）",
    );

    const loading = d({ exists: true, crashed: true, loading: true, visible: true });
    check(
      "★ 加载中不 reload（会把正在进行的加载推倒重来）",
      loading.reload === false,
      "isLoading 时 reload ⇒ 白等一轮，用户看到的是长时间空白",
    );

    const gone = d({ exists: false });
    check(
      "★ 窗口不存在时重建",
      gone.action === "create",
      "只 show 不创建 ⇒ 托盘菜单点了没反应，进程成唤不起来的僵尸",
    );

    const hidden = d({ exists: true, visible: false });
    check(
      "隐藏窗口要 show",
      hidden.show === true,
      "静默创建的窗口可能无法被托盘唤起",
    );

    const visible = d({ exists: true, visible: true });
    check(
      "已可见时只 focus（不重复 show）",
      visible.show === false && visible.focus === true,
      "重复 show 会触发不必要的重绘/焦点抖动",
    );
  }
}

// ── 4) ready-to-show 不能是 once ──────────────────────────────────
// once 只等第一次首帧；窗口重建 / GPU 重启后的再显示路径全靠它。

check(
  "ready-to-show 用 on 而非 once",
  /mainWindow\.on\(\s*["']ready-to-show["']/.test(src) &&
    !/mainWindow\.once\(\s*["']ready-to-show["']/.test(src),
  "仍是 once —— 窗口重建 / GPU 重启后再显示会静默失败",
);

// ── 5) 所有「显示窗口」的入口都应走 showMainWindow ──────────────────
// 通知点击、托盘菜单若自己调 show()，就绕过了上面的健康检查。

const directShows = [
  ...src.matchAll(/mainWindow\.show\(\)/g),
].length;
const showMainCalls = [...src.matchAll(/showMainWindow\(\)/g)].length;
check(
  "无绕过健康检查的直接 show",
  directShows <= 2, // createWindow 的 ready-to-show + showMainWindow 内部各一处
  `发现 ${directShows} 处 mainWindow.show()；除 createWindow 与 showMainWindow 自身外，` +
    "其余入口（如通知点击）应改走 showMainWindow()，否则会开出白窗口",
);
check(
  "通知点击走 showMainWindow",
  /n\.on\(["']click["'][\s\S]{0,300}?showMainWindow\(\)/.test(src),
  "通知点击仍直接 show() —— 绕过 renderer 健康检查",
);

// ── 汇总 ────────────────────────────────────────────────────────────

console.log("");
console.log(`  show() 调用 ${directShows} 处 / showMainWindow() 调用 ${showMainCalls} 处`);
console.log("");

// ── 窗口三键必须可点（2026-12-13 实测事故）──
//
// ## 事故
//
// 为了把图标与标题上移到顶部，我把 .topbar 与系统拖拽区重合，
// 并把 .titlebar 改成透明浮层，顺手加了 pointer-events: none 想让空白区域
// 的事件穿透—— 结果**三个窗口按钮全点不动**。
//
// ## 真正原因（比 pointer-events 更隐蔽）
//
// -webkit-app-region: drag **不会从父级继承到子元素**。只在
// .titlebar-controls 写 no-drag 时，实测子元素算出来的 app-region 仍是
// "none" —— 按钮被父级 drag 区域吞掉命中。必须在每个可点元素上显式声明。
{
  const css = readFileSync(join(here, "renderer", "style.css"), "utf8");

  // 先剥掉注释再找块：注释里也会有 } 会让 [^}]* 提前截断。
  const noComment = css.replace(/\/\*[\s\S]*?\*\//g, "");
  function blockOf(sel) {
    const at = noComment.indexOf(sel + " {");
    if (at < 0) return "";
    const open = noComment.indexOf("{", at);
    const close = noComment.indexOf("}", open);
    return close < 0 ? "" : noComment.slice(open + 1, close);
  }

  check(
    "能找到 .tb-btn 规则块",
    blockOf(".tb-btn").length > 0,
    "CSS 里没有 .tb-btn{…}，判据可能已与写法漂移",
  );
  // 2026-12-13 二次改：彻底放弃 -webkit-app-region（实测无解：
  // 子元素显式 no-drag 也被父级 drag 区域吞掉真实鼠标命中），
  // 改成渲染进程上报 + 主进程轮询光标移动窗口。
  check(
    "CSS 不再声明任何 -webkit-app-region（不再用该机制）",
    noComment.indexOf("-webkit-app-region") < 0,
    "还残留 app-region 声明 —— 它会重新吞掉按钮命中",
  );
  check(
    "CSS 用 [data-drag] 标记拖拽区",
    /\[data-drag\][^,{]*\{/.test(noComment) || noComment.indexOf("[data-drag]") >= 0,
    "缺少 [data-drag] 规则：无处标记可拖区域",
  );

  // JS 侧：渲染进程拖拽绑定 + 主进程 IPC + preload 暴露
  const appSrc = readFileSync(join(here, "renderer", "app.js"), "utf8");
  check(
    "渲染进程监听 data-drag 并调 dragStart",
    appSrc.indexOf("[data-drag]") >= 0 && appSrc.indexOf("dragStart") >= 0,
    "app.js 缺少拖拽绑定",
  );
  check(
    "拖拽同时监听 pointerdown 与 mousedown",
    appSrc.indexOf('"pointerdown"') >= 0 && appSrc.indexOf('"mousedown"') >= 0,
    "只绑一个可能环境不触发（实测 pointerdown 可能不同步产生）",
  );
  const mainSrc = readFileSync(join(here, "main.js"), "utf8");
  check(
    "主进程有 window:dragStart / dragEnd",
    mainSrc.indexOf('"window:dragStart"') >= 0 && mainSrc.indexOf('"window:dragEnd"') >= 0,
    "缺 IPC handler",
  );
  // 2026-12-31 实测：按住顶部栏不动，窗口也会一点点变大。
  // 原因是拖拽定时器每 16ms 调一次 setPosition；Linux/XWayland 分数缩放下
  // 反复定位会累加 bounds 取整误差。必须锁定起始宽高、用 setBounds 固定尺寸，
  // 并在光标没动时直接跳过原生调用。
  {
    const dragStartAt = mainSrc.indexOf('ipcMain.handle("window:dragStart"');
    const dragEndAt = mainSrc.indexOf('ipcMain.handle("window:dragEnd"');
    const dragBlock =
      dragStartAt >= 0 && dragEndAt > dragStartAt
        ? mainSrc.slice(dragStartAt, mainSrc.indexOf('ipcMain.handle("window:minimize"', dragEndAt))
        : "";
    check(
      "拖拽锁定起始尺寸并用 setBounds（不再反复 setPosition）",
      dragBlock.indexOf("winW") >= 0 &&
        dragBlock.indexOf("winH") >= 0 &&
        dragBlock.indexOf("win.setBounds(") >= 0 &&
        dragBlock.indexOf("win.setPosition(") < 0,
      "拖拽未锁定宽高或仍用 setPosition：按住顶部栏时窗口会因缩放取整持续变大",
    );
    check(
      "拖拽光标未移动时不重复调用窗口定位",
      dragBlock.indexOf("_dragLast") >= 0 &&
        dragBlock.indexOf("x === _dragLast.x && y === _dragLast.y") >= 0,
      "定时器原地空转仍调用原生定位，会触发尺寸漂移",
    );
  }
  const preloadSrc = readFileSync(join(here, "preload.js"), "utf8");
  check(
    "preload 暴露 dragStart / dragEnd",
    preloadSrc.indexOf("dragStart") >= 0 && preloadSrc.indexOf("dragEnd") >= 0,
    "渲染进程拿不到拖拽 API",
  );

  for (const sel of [".titlebar", ".titlebar-controls"]) {
    const bad = blockOf(sel).indexOf("pointer-events: none") >= 0;
    check(
      sel + " 没有 pointer-events: none",
      !bad,
      "那会让窗口按钮收不到点击（实测三键全废）",
    );
  }
}
if (failures > 0) {
  console.log(`失败 ${failures} 条`);
  process.exit(1);
}
console.log("全部通过");
