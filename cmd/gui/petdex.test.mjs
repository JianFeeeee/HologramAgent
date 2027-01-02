// PetDex 桌宠统一格式的判据：格式/图集几何/存储导入/偏好默认值。
// 运行：node petdex.test.mjs
import {
  readFileSync,
  mkdtempSync,
  mkdirSync,
  writeFileSync,
  rmSync,
  existsSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createRequire } from "node:module";
import zlib from "node:zlib";

const F = createRequire(import.meta.url)("./petdex-format.js");
const S = createRequire(import.meta.url)("./petdex-store.js");
const P = createRequire(import.meta.url)("./renderer/prefs-parse.js");

let failures = 0;
const check = (name, ok, detail) => {
  if (ok) console.log("  ✓ " + name);
  else {
    failures++;
    console.log("  ✗ " + name + (detail ? " — " + detail : ""));
  }
};

function pngHeader(w, h) {
  const b = Buffer.alloc(33);
  Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]).copy(b, 0);
  b.writeUInt32BE(13, 8);
  b.write("IHDR", 12, "ascii");
  b.writeUInt32BE(w, 16);
  b.writeUInt32BE(h, 20);
  return b;
}

function webpVP8X(w, h) {
  const b = Buffer.alloc(30);
  b.write("RIFF", 0, "ascii");
  b.writeUInt32LE(22, 4);
  b.write("WEBP", 8, "ascii");
  b.write("VP8X", 12, "ascii");
  b.writeUInt32LE(10, 16);
  b.writeUIntLE(w - 1, 24, 3);
  b.writeUIntLE(h - 1, 27, 3);
  return b;
}

function zipBuffer(files) {
  const locals = [];
  const centrals = [];
  let offset = 0;
  for (const f of files) {
    const name = Buffer.from(f.name, "utf8");
    const data = Buffer.isBuffer(f.data) ? f.data : Buffer.from(f.data);
    const method = f.method === 0 ? 0 : 8;
    const comp = method === 8 ? zlib.deflateRawSync(data) : data;
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt16LE(method, 8);
    local.writeUInt32LE(comp.length, 18);
    local.writeUInt32LE(data.length, 22);
    local.writeUInt16LE(name.length, 26);
    locals.push(local, name, comp);
    const cd = Buffer.alloc(46);
    cd.writeUInt32LE(0x02014b50, 0);
    cd.writeUInt16LE(20, 4);
    cd.writeUInt16LE(20, 6);
    cd.writeUInt16LE(method, 10);
    cd.writeUInt32LE(comp.length, 20);
    cd.writeUInt32LE(data.length, 24);
    cd.writeUInt16LE(name.length, 28);
    cd.writeUInt32LE(offset, 42);
    centrals.push(cd, name);
    offset += 30 + name.length + comp.length;
  }
  const cdBuf = Buffer.concat(centrals);
  const eocd = Buffer.alloc(22);
  eocd.writeUInt32LE(0x06054b50, 0);
  eocd.writeUInt16LE(files.length, 8);
  eocd.writeUInt16LE(files.length, 10);
  eocd.writeUInt32LE(cdBuf.length, 12);
  eocd.writeUInt32LE(offset, 16);
  return Buffer.concat([...locals, cdBuf, eocd]);
}

// ── 1) 格式与图集几何 ───────────────────────────────────────────────
{
  check(
    "标准 9 状态顺序与 PetDex 一致",
    F.STATE_IDS.join(",") ===
      "idle,running-right,running-left,waving,jumping,failed,waiting,running,review",
  );
  check(
    "帧尺寸 192×208、8 列",
    F.FRAME_WIDTH === 192 && F.FRAME_HEIGHT === 208 && F.COLUMNS === 8,
  );
  const v1 = {
    id: "deepseek",
    displayName: "deepseek酱",
    description: "蓝发鲸尾女仆",
    spritesheetPath: "spritesheet.webp",
  };
  const m1 = F.buildPetModel({
    metadata: v1,
    imageWidth: 1536,
    imageHeight: 1872,
  });
  check("v1 DeepSeek pet.json 校验通过", m1.ok, m1.error);
  if (m1.ok) {
    check(
      "v1 解析为 8×9 网格/192×208 帧",
      m1.model.columns === 8 &&
        m1.model.rows === 9 &&
        m1.model.frameWidth === 192 &&
        m1.model.frameHeight === 208,
    );
    const idle = m1.model.states.find((s) => s.id === "idle");
    const review = m1.model.states.find((s) => s.id === "review");
    check(
      "9 个状态齐全且行号 0..8",
      m1.model.states.length === 9 && review.row === 8,
    );
    check(
      "idle 帧表与原生一致（6 帧/1100ms）",
      idle.frames === 6 &&
        idle.durationMs === 1100 &&
        idle.frameDurationsMs.join(",") === "280,110,110,140,140,320",
    );
    check(
      "waving 4 帧/700ms",
      m1.model.states.find((s) => s.id === "waving").durationMs === 700,
    );
  }
  const v2 = F.buildPetModel({
    metadata: {
      id: "v2cat",
      schemaVersion: 2,
      spritesheetPath: "spritesheet.webp",
    },
    imageWidth: 1536,
    imageHeight: 2288,
  });
  check(
    "v2 8×11 图集通过并保留 11 行",
    v2.ok && v2.model.rows === 11 && v2.model.columns === 8,
    v2.error,
  );
  const v3meta = {
    schemaVersion: 3,
    slug: "atlas-test",
    displayName: "Atlas Test",
    license: "cc0",
    atlas: {
      width: 1536,
      height: 2288,
      frameWidth: 192,
      frameHeight: 208,
      states: {
        idle: { row: 0, frames: 6, frameDurationMs: 100 },
        review: { row: 10, frames: 3, frameDurationMs: 50 },
      },
    },
  };
  const m3 = F.buildPetModel({
    metadata: v3meta,
    imageWidth: 1536,
    imageHeight: 2288,
  });
  check(
    "v3 atlas.states 覆盖 row/frames/帧时长",
    m3.ok &&
      m3.model.states.find((s) => s.id === "review").row === 10 &&
      m3.model.states.find((s) => s.id === "review").durationMs === 150 &&
      m3.model.states.find((s) => s.id === "idle").durationMs === 600,
    m3.error,
  );
  const v3scaled = {
    schemaVersion: 3,
    slug: "scaled",
    displayName: "Scaled",
    license: "cc0",
    atlas: {
      width: 3072,
      height: 3744,
      frameWidth: 384,
      frameHeight: 416,
      states: { idle: { row: 0, frames: 6 } },
    },
  };
  const ms = F.buildPetModel({
    metadata: v3scaled,
    imageWidth: 3072,
    imageHeight: 3744,
  });
  check(
    "v3 支持整数倍缩放帧（384×416）",
    ms.ok && ms.model.scaleFactor === 2,
    ms.error,
  );
  check(
    "拒绝 ../ 路径穿越",
    !F.parsePetMetadata({ id: "x", spritesheetPath: "../evil.webp" }).ok,
  );
  check(
    "拒绝绝对路径",
    !F.parsePetMetadata({ id: "x", spritesheetPath: "/tmp/a.webp" }).ok,
  );
  check(
    "拒绝 v3 缺 atlas",
    !F.parsePetMetadata({ schemaVersion: 3, slug: "x" }).ok,
  );
  check(
    "拒绝非 8 列/非 9|11 行图集",
    !F.buildPetModel({
      metadata: { id: "bad" },
      imageWidth: 1600,
      imageHeight: 1872,
    }).ok,
  );
  check(
    "拒绝非整数倍帧尺寸",
    !F.buildPetModel({
      metadata: { id: "bad" },
      imageWidth: 1600,
      imageHeight: 2080,
    }).ok,
  );
  check(
    "拒绝 v3 状态越界",
    !F.buildPetModel({
      metadata: {
        schemaVersion: 3,
        slug: "x",
        atlas: {
          width: 1536,
          height: 1872,
          frameWidth: 192,
          frameHeight: 208,
          states: { idle: { row: 9, frames: 1 } },
        },
      },
      imageWidth: 1536,
      imageHeight: 1872,
    }).ok,
  );
}

// ── 2) 图片尺寸解析 ────────────────────────────────────────────────
{
  const pw = S.readImageSize(pngHeader(192, 208));
  check("PNG 尺寸解析", pw && pw.width === 192 && pw.height === 208);
  const ww = S.readImageSize(webpVP8X(1536, 1872));
  check("WebP VP8X 尺寸解析", ww && ww.width === 1536 && ww.height === 1872);
  const realPath = "/tmp/petdex/sprite.webp";
  if (existsSync(realPath)) {
    const rw = S.readImageSizeFile(realPath);
    check(
      "真实 DeepSeek WebP 为 1536×1872",
      rw && rw.width === 1536 && rw.height === 1872,
      JSON.stringify(rw),
    );
  }
}

// ── 3) 存储：发现/导入文件夹/导入 ZIP ───────────────────────────────
{
  const root = mkdtempSync(join(tmpdir(), "ha-pet-test-"));
  try {
    const src = join(root, "src-pet");
    mkdirSync(src);
    writeFileSync(
      join(src, "pet.json"),
      JSON.stringify({
        id: "deepsleep",
        displayName: "DeepSleep",
        description: "test",
        spritesheetPath: "spritesheet.webp",
      }),
    );
    writeFileSync(join(src, "spritesheet.webp"), webpVP8X(1536, 1872));
    const destRoot = join(root, "pets");
    const inst = S.installFolder(src, destRoot);
    check(
      "installFolder 校验并安装到 pets/<id>",
      inst.ok && existsSync(join(destRoot, "deepsleep", "pet.json")),
      inst.error,
    );
    const found = S.discoverPets([destRoot]);
    check(
      "discoverPets 发现本地宠物",
      found.length === 1 &&
        found[0].id === "deepsleep" &&
        found[0].states.length === 9,
    );

    const zipPath = join(root, "pack.zip");
    const zip = zipBuffer([
      {
        name: "pet.json",
        data: JSON.stringify({
          id: "zippy",
          displayName: "Zippy",
          spritesheetPath: "spritesheet.webp",
        }),
      },
      { name: "spritesheet.webp", data: webpVP8X(1536, 2288), method: 0 },
      { name: "README.md", data: "ignored" },
    ]);
    writeFileSync(zipPath, zip);
    const zi = S.importZip(zipPath, destRoot);
    check(
      "importZip 解析 deflate/store ZIP 并校验",
      zi.ok && existsSync(join(destRoot, "zippy", "spritesheet.webp")),
      zi.error,
    );
    const nestedZip = join(root, "nested.zip");
    writeFileSync(
      nestedZip,
      zipBuffer([
        {
          name: "folder/pet.json",
          data: JSON.stringify({
            id: "nestedpet",
            displayName: "Nested",
            spritesheetPath: "spritesheet.webp",
          }),
        },
        { name: "folder/spritesheet.webp", data: webpVP8X(1536, 1872) },
      ]),
    );
    const ni = S.importZip(nestedZip, destRoot);
    check("importZip 支持单层文件夹结构", ni.ok, ni.error);
    const evilZip = join(root, "evil.zip");
    writeFileSync(
      evilZip,
      zipBuffer([
        { name: "../pet.json", data: JSON.stringify({ id: "evil" }) },
        { name: "spritesheet.webp", data: webpVP8X(1536, 1872) },
      ]),
    );
    const ei = S.importZip(evilZip, destRoot);
    check("importZip 拒绝路径穿越条目", !ei.ok);
    const badZip = join(root, "bad.zip");
    writeFileSync(
      badZip,
      zipBuffer([
        {
          name: "pet.json",
          data: JSON.stringify({
            id: "bad",
            spritesheetPath: "spritesheet.webp",
          }),
        },
        { name: "spritesheet.webp", data: webpVP8X(1536, 1800) },
      ]),
    );
    const bi = S.importZip(badZip, destRoot);
    check(
      "importZip 拒绝不合规图集且不落盘",
      !bi.ok && !existsSync(join(destRoot, "bad")),
    );
    if (existsSync("/tmp/petdex/deepseek.zip")) {
      const real = S.importZip(
        "/tmp/petdex/deepseek.zip",
        join(root, "real-pets"),
      );
      check(
        "真实 DeepSeek ZIP 导入成功（1536×1872）",
        real.ok && real.model.id === "deepseek" && real.model.rows === 9,
        real.error,
      );
    }
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

// ── 4) prefs-parse 桌宠字段 ───────────────────────────────────────
{
  const def = P.defaultPrefs();
  check(
    "默认关闭桌宠并带完整子字段",
    def.desktopPet &&
      def.desktopPet.enabled === false &&
      def.desktopPet.petId === "" &&
      def.desktopPet.scale === 0.75 &&
      def.desktopPet.clickThrough === false &&
      def.desktopPet.x === null &&
      def.desktopPet.y === null,
  );
  const part = P.parsePrefs(
    '{"desktopPet":{"enabled":true,"petId":"../evil id","scale":99,"clickThrough":true,"x":10,"y":"bad"}}',
  );
  check(
    "桌宠偏好归一化：id 清洗/缩放钳制/坐标容错",
    part.desktopPet.enabled === true &&
      part.desktopPet.petId === "evil-id" &&
      part.desktopPet.scale === 1.6 &&
      part.desktopPet.clickThrough === true &&
      part.desktopPet.x === 10 &&
      part.desktopPet.y === null,
    JSON.stringify(part.desktopPet),
  );
  const missing = P.parsePrefs("{}");
  check(
    "旧偏好文件缺 desktopPet 时补默认值",
    missing.desktopPet.enabled === false && missing.desktopPet.scale === 0.75,
  );
}

// ── 5) 主进程/渲染器接线静态判据 ────────────────────────────────────
{
  const main = readFileSync(join(import.meta.dirname, "main.js"), "utf8");
  const appjs = readFileSync(
    join(import.meta.dirname, "renderer", "app.js"),
    "utf8",
  );
  const preload = readFileSync(join(import.meta.dirname, "preload.js"), "utf8");
  check(
    "main 创建桌宠管理器并应用偏好",
    /createPetManager\(/.test(main) && /petManager\.applyPrefs/.test(main),
  );
  check(
    "main 注册 pet:list/pet:set/pet:import 与状态 IPC",
    /ipcMain\.handle\("pet:list"/.test(main) &&
      /ipcMain\.handle\("pet:set"/.test(main) &&
      /ipcMain\.handle\("pet:import-folder"/.test(main) &&
      /ipcMain\.handle\("pet:import-zip"/.test(main) &&
      /ipcMain\.handle\("pet:state"/.test(main),
  );
  check(
    "preload 暴露 pet API 与打开设置事件",
    /pet:\s*\{/.test(preload) &&
      /previewState/.test(preload) &&
      /pet:preview-state/.test(main) &&
      /petPreviewState[\s\S]*previewState/.test(appjs) &&
      /onOpenSettings/.test(preload),
  );
  check(
    "settings 页包含桌宠卡与导入/缩放/穿透/预览",
    /gui-pet-card/.test(appjs) &&
      /petImport\(/.test(appjs) &&
      /petScaleCommit/.test(appjs) &&
      /petToggleClickThrough/.test(appjs) &&
      /petPreviewState/.test(appjs),
  );
  const petWin = readFileSync(
    join(import.meta.dirname, "pet-window.js"),
    "utf8",
  );
  const petRenderer = readFileSync(
    join(import.meta.dirname, "renderer", "pet.js"),
    "utf8",
  );
  check(
    "桌宠播放已减速且状态切换有最小停留防抖",
    /PLAYBACK_SPEED = 0\.6/.test(petWin) &&
      /MIN_LOOP_STATE_MS = 700/.test(petWin) &&
      /playbackSpeed: PLAYBACK_SPEED/.test(petWin) &&
      /playbackSpeed/.test(petRenderer) &&
      /stateSwitchTimer/.test(petWin),
  );
  check(
    "桌宠拖动锁定尺寸并播放方向动画",
    /windowSize = \{ width, height \}/.test(petWin) &&
      /windowSize \? windowSize\.width : b\.width/.test(petWin) &&
      /win\.setBounds\(\s*\{\s*x: p\.x, y: p\.y, width: drag\.ww, height: drag\.wh/.test(
        petWin,
      ) &&
      /win\.setBounds\(\{ x: pos\.x, y: pos\.y, width, height \}, false\)/.test(
        petWin,
      ) &&
      /dragAnimState/.test(petRenderer) &&
      /running-left/.test(petRenderer) &&
      /running-right/.test(petRenderer),
  );
  check(
    "桌宠竖向移动上跳/下跳且寻路带灵动摆动、拖拽有悬空倾斜阴影样式",
    /function movementDirFor/.test(petWin) &&
      /jumping-up/.test(petWin) &&
      /jumping-down/.test(petWin) &&
      /wobblePhase/.test(petWin) &&
      /speedBias/.test(petWin) &&
      /offsetFollowCandidate/.test(petWin) &&
      /VERTICAL_JUMP/.test(petRenderer) &&
      /jumping-up/.test(petRenderer) &&
      /jumping-down/.test(petRenderer) &&
      /dragTiltTarget/.test(petRenderer) &&
      /ctx\.ellipse\(/.test(petRenderer) &&
      /ctx\.rotate\(/.test(petRenderer),
  );
  check(
    "聊天生命周期驱动桌宠状态（running/review/waving/failed/idle）",
    /petSetState\("running"\)/.test(appjs) &&
      /petSetState\("review"\)/.test(appjs) &&
      /petSetState\("waving"\)/.test(appjs) &&
      /petSetState\("failed"\)/.test(appjs) &&
      /petSetState\("idle"\)/.test(appjs),
  );
  check(
    "多 agent 桌宠：按 agent ID 分流、大小区分并注册同步 IPC",
    /syncAgents/.test(petWin) &&
      /setAgentState/.test(petWin) &&
      /agentScaleForRank/.test(petWin) &&
      /AGENT_SCALE_FACTORS/.test(petWin) &&
      /petManager\.syncAgents\(/.test(main) &&
      /ipcMain\.handle\("pet:sync-agents"/.test(main) &&
      /syncAgents/.test(preload) &&
      /syncPetAgentsFromRuntime/.test(appjs) &&
      /evtAgentId/.test(appjs) &&
      /petSetState\("running", evtAgentId\)/.test(appjs),
  );
  check(
    "多桌宠具备邻近互动（挥手/跳跃、拖动响应、冷却与周期空闲互动）",
    /gestureFor/.test(petWin) &&
      /socialCheckAround/.test(petWin) &&
      /pairCooldown/.test(petWin) &&
      /SOCIAL_MARGIN/.test(petWin) &&
      /SOCIAL_IDLE_COOLDOWN_MS/.test(petWin) &&
      /startSocialTimer/.test(petWin) &&
      /agentAction/.test(petWin) &&
      /agentVisual/.test(petWin) &&
      /fanRight/.test(petWin),
  );
  const pkg = JSON.parse(
    readFileSync(join(import.meta.dirname, "package.json"), "utf8"),
  );
  const files = (pkg.build && pkg.build.files) || [];
  check(
    "打包 files 包含桌宠模块",
    [
      "petdex-format.js",
      "petdex-store.js",
      "pet-window.js",
      "pet-preload.js",
    ].every((f) => files.includes(f)),
  );
  const pkgLinux = readFileSync(
    join(
      import.meta.dirname,
      "..",
      "..",
      "deploy",
      "packaging",
      "package-linux.sh",
    ),
    "utf8",
  );
  check(
    "Linux 打包脚本同步桌宠模块",
    /petdex-format\.js/.test(pkgLinux) &&
      /petdex-store\.js/.test(pkgLinux) &&
      /pet-window\.js/.test(pkgLinux) &&
      /pet-preload\.js/.test(pkgLinux),
  );
}

// ── 7) Agent 主动控制桌宠 + 虚拟鼠标与桌宠二合一 ─────────────────────
{
  const main = readFileSync(join(import.meta.dirname, "main.js"), "utf8");
  const petWin = readFileSync(
    join(import.meta.dirname, "pet-window.js"),
    "utf8",
  );
  const agentCursor = readFileSync(
    join(import.meta.dirname, "agent-cursor.js"),
    "utf8",
  );
  check(
    "GUI 两处能力声明都登记了 petuse",
    (main.match(/"/g) && (main.match(/"petuse"/g) || []).length >= 2) ||
      (main.match(/"petuse"/g) || []).length >= 2,
  );
  check(
    "main 实现 homeagent-petuse（status/show/hide/state/move/click）",
    /case "petuse"/.test(main) &&
      /action === "status"/.test(main) &&
      /action === "show"/.test(main) &&
      /action === "hide"/.test(main) &&
      /action === "state" \|\| action === "play"/.test(main) &&
      /action === "move" \|\| action === "moveto"/.test(main) &&
      /action === "click"/.test(main),
  );
  check(
    "pet-window 暴露 agentSetState/agentClick/agentMoveTo 且移动播放方向动画",
    /agentSetState/.test(petWin) &&
      /agentClick/.test(petWin) &&
      /agentMoveTo/.test(petWin) &&
      /running-left/.test(petWin) &&
      /running-right/.test(petWin) &&
      /getStatus/.test(petWin),
  );
  check(
    "main 把 agent 虚拟光标桥接到桌宠窗口（桌宠开启时接管）",
    /agentCursor\.setPetBridge\(/.test(main) &&
      /petManager\.agentMoveTo\(/.test(main) &&
      /petManager\.agentClick\(\)/.test(main) &&
      /getStatus\(\)\.active/.test(main),
  );
  check(
    "agent-cursor 支持桌宠后端并做物理→DIP 换算与回退 overlay",
    /setPetBridge/.test(agentCursor) &&
      /physicalToDip/.test(agentCursor) &&
      /petBridge\.moveTo/.test(agentCursor) &&
      /petBridge\.click/.test(agentCursor) &&
      /hideOverlayWindow/.test(agentCursor),
  );
  check(
    "Linux xdotool 分支具备 run 执行器并同步驱动桌宠视觉",
    /const run = \(argv, onDone\)/.test(main) &&
      /cp\.execFile\(\s*cli/.test(main) &&
      /agentCursor\.agentCursorMove\(/.test(main) &&
      /cuMove\(absX, absY\)/.test(main),
  );
}

console.log("");
if (failures > 0) {
  console.log("全部失败：" + failures + " 条");
  process.exit(1);
}
console.log("全部通过");
