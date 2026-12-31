// PetDex 桌宠包的 Node 侧存储/导入/发现（主进程使用）。
//   · 发现：用户数据目录 + ~/.petdex/pets + ~/.codex/pets
//   · 导入：文件夹（只复制 pet.json + spritesheet）或 .zip（纯 JS 解析，不依赖 unzip）
//   · 校验：写盘前必须通过 petdex-format（尺寸/网格/状态全部 fail-closed）
const fs = require("fs");
const os = require("os");
const path = require("path");
const zlib = require("zlib");
const PetdexFormat = require("./petdex-format.js");

const MAX_JSON = 128 * 1024;
const MAX_SHEET = 32 * 1024 * 1024;
const MAX_ZIP_TOTAL = 64 * 1024 * 1024;
const MAX_ZIP_ENTRIES = 128;

function readImageSize(buf) {
  if (!buf || buf.length < 24) return null;
  // PNG: 8 字节签名 + IHDR
  if (
    buf.length >= 24 &&
    buf[0] === 0x89 &&
    buf[1] === 0x50 &&
    buf[2] === 0x4e &&
    buf[3] === 0x47 &&
    buf.toString("ascii", 12, 16) === "IHDR"
  ) {
    const width = buf.readUInt32BE(16);
    const height = buf.readUInt32BE(20);
    return width > 0 && height > 0 ? { width, height } : null;
  }
  // WebP: RIFF....WEBP + 第一个 VP8X/VP8/VP8L chunk
  // 注意：只读文件头窗口（64KB）时，VP8/VP8L 的 chunk size 可能远大于窗口；
  // 尺寸就在 chunk 头里，必须先解析再决定是否能跳过未知 chunk。
  if (
    buf.length >= 25 &&
    buf.toString("ascii", 0, 4) === "RIFF" &&
    buf.toString("ascii", 8, 12) === "WEBP"
  ) {
    let off = 12;
    while (off + 8 <= buf.length) {
      const fourcc = buf.toString("ascii", off, off + 4);
      const size = buf.readUInt32LE(off + 4);
      const data = off + 8;
      if (fourcc === "VP8X" && data + 10 <= buf.length) {
        const width = 1 + buf.readUIntLE(data + 4, 3);
        const height = 1 + buf.readUIntLE(data + 7, 3);
        if (width > 0 && height > 0) return { width, height };
      }
      if (fourcc === "VP8 " && data + 10 <= buf.length) {
        if (
          buf[data + 3] !== 0x9d ||
          buf[data + 4] !== 0x01 ||
          buf[data + 5] !== 0x2a
        ) {
          return null;
        }
        const width = buf.readUInt16LE(data + 6) & 0x3fff;
        const height = buf.readUInt16LE(data + 8) & 0x3fff;
        if (width > 0 && height > 0) return { width, height };
      }
      if (fourcc === "VP8L" && data + 5 <= buf.length) {
        if (buf[data] !== 0x2f) return null;
        const bits = buf.readUInt32LE(data + 1);
        const width = (bits & 0x3fff) + 1;
        const height = ((bits >>> 14) & 0x3fff) + 1;
        if (width > 0 && height > 0) return { width, height };
      }
      if (data + size > buf.length) return null;
      off = data + size + (size % 2);
    }
  }
  return null;
}

function readImageSizeFile(filePath) {
  const fd = fs.openSync(filePath, "r");
  try {
    const buf = Buffer.alloc(64 * 1024);
    const n = fs.readSync(fd, buf, 0, buf.length, 0);
    return readImageSize(buf.subarray(0, n));
  } finally {
    try {
      fs.closeSync(fd);
    } catch (e) {}
  }
}

function readPetMetadata(dir) {
  const petJson = path.join(dir, "pet.json");
  let st;
  try {
    st = fs.statSync(petJson);
  } catch (e) {
    return { ok: false, error: "缺少 pet.json" };
  }
  if (!st.isFile() || st.size > MAX_JSON) {
    return { ok: false, error: "pet.json 过大或不是文件" };
  }
  let raw;
  try {
    raw = fs.readFileSync(petJson, "utf8").replace(/^\uFEFF/, "");
  } catch (e) {
    return { ok: false, error: "读取 pet.json 失败: " + e.message };
  }
  let metadata;
  try {
    metadata = JSON.parse(raw);
  } catch (e) {
    return { ok: false, error: "pet.json 不是合法 JSON" };
  }
  return { ok: true, metadata };
}

function inspectPetDir(dir, opts = {}) {
  const meta = readPetMetadata(dir);
  if (!meta.ok) return meta;
  const parsed = PetdexFormat.parsePetMetadata(meta.metadata);
  if (!parsed.ok) return parsed;
  const m = parsed.value;
  let sheetPath = path.join(dir, m.spritesheetPath);
  if (!fs.existsSync(sheetPath)) {
    // 元数据未显式给 spritesheetPath 时，兼容 spritesheet.png。
    const explicit =
      meta.metadata &&
      (meta.metadata.spritesheetPath !== undefined ||
        meta.metadata.spritesheet !== undefined);
    if (!explicit && m.spritesheetPath.toLowerCase().endsWith(".webp")) {
      const png = path.join(dir, m.spritesheetPath.replace(/\.webp$/i, ".png"));
      if (fs.existsSync(png)) sheetPath = png;
      else return { ok: false, error: "缺少 " + m.spritesheetPath };
    } else {
      return { ok: false, error: "缺少 " + m.spritesheetPath };
    }
  }
  let st;
  try {
    st = fs.statSync(sheetPath);
  } catch (e) {
    return { ok: false, error: "无法访问图集: " + e.message };
  }
  if (!st.isFile() || st.size > MAX_SHEET || st.size <= 0) {
    return { ok: false, error: "图集过大或为空" };
  }
  let size;
  try {
    size = readImageSizeFile(sheetPath);
  } catch (e) {
    size = null;
  }
  if (!size) return { ok: false, error: "无法解析图集图片尺寸" };
  const built = PetdexFormat.buildPetModel({
    metadata: meta.metadata,
    imageWidth: size.width,
    imageHeight: size.height,
    sheetPath,
    dir,
    source: opts.source || "",
  });
  if (!built.ok) return built;
  return { ok: true, model: built.model };
}

function defaultRoots(userDataDir) {
  const roots = [];
  if (userDataDir) roots.push(path.join(userDataDir, "pets"));
  roots.push(path.join(os.homedir(), ".petdex", "pets"));
  roots.push(path.join(os.homedir(), ".codex", "pets"));
  return roots;
}

function discoverPets(roots) {
  const seen = {};
  const out = [];
  for (const root of roots || []) {
    let names;
    try {
      names = fs.readdirSync(root);
    } catch (e) {
      continue;
    }
    names.sort();
    for (const name of names) {
      const dir = path.join(root, name);
      let st;
      try {
        st = fs.statSync(dir);
      } catch (e) {
        continue;
      }
      if (!st.isDirectory()) continue;
      const source =
        root.indexOf(".petdex") === -1
          ? root.indexOf(".codex") === -1
            ? "local"
            : "codex"
          : "petdex";
      const r = inspectPetDir(dir, { source });
      if (!r.ok) continue;
      if (seen[r.model.id]) continue;
      seen[r.model.id] = true;
      out.push(r.model);
    }
  }
  out.sort((a, b) => a.displayName.localeCompare(b.displayName));
  return out;
}

function ensureDir(dir) {
  fs.mkdirSync(dir, { recursive: true });
}

function removeQuiet(p) {
  try {
    fs.rmSync(p, { recursive: true, force: true });
  } catch (e) {}
}

function commitPetDir(tempDir, destRoot, id) {
  const dest = path.join(destRoot, id);
  if (path.dirname(dest) !== path.resolve(destRoot)) {
    throw new Error("非法宠物目录");
  }
  if (fs.existsSync(dest)) removeQuiet(dest);
  fs.renameSync(tempDir, dest);
  return dest;
}

function installFolder(srcDir, destRoot) {
  if (!srcDir || !fs.existsSync(srcDir))
    return { ok: false, error: "源文件夹不存在" };
  const inspected = inspectPetDir(srcDir, { source: "local" });
  if (!inspected.ok) return inspected;
  const model = inspected.model;
  ensureDir(destRoot);
  const tempDir = fs.mkdtempSync(path.join(destRoot, ".import-"));
  try {
    fs.copyFileSync(
      path.join(srcDir, "pet.json"),
      path.join(tempDir, "pet.json"),
    );
    const sheetName = path.basename(model.sheetPath);
    fs.copyFileSync(model.sheetPath, path.join(tempDir, sheetName));
    const finalInspect = inspectPetDir(tempDir, { source: "local" });
    if (!finalInspect.ok) return finalInspect;
    const dest = commitPetDir(tempDir, destRoot, model.id);
    finalInspect.model.dir = dest;
    finalInspect.model.sheetPath = path.join(dest, sheetName);
    finalInspect.model.source = "local";
    return { ok: true, model: finalInspect.model };
  } catch (e) {
    removeQuiet(tempDir);
    return { ok: false, error: "导入文件夹失败: " + e.message };
  }
}

function findEocd(buf) {
  const min = Math.max(0, buf.length - 65557);
  for (let i = buf.length - 22; i >= min; i--) {
    if (buf.readUInt32LE(i) === 0x06054b50) return i;
  }
  return -1;
}

function normalizeZipName(raw) {
  let s = String(raw || "").replace(/\\/g, "/");
  if (s.indexOf("\0") !== -1) return null;
  if (s.startsWith("/") || /^[a-zA-Z]:/.test(s)) return null;
  s = s.replace(/^\.\//, "");
  const parts = s.split("/").filter(Boolean);
  if (parts.some((p) => p === "..")) return null;
  return parts.join("/");
}

function readZipEntries(buf) {
  const eocd = findEocd(buf);
  if (eocd < 0) return { ok: false, error: "不是合法 ZIP（缺少 EOCD）" };
  const total = buf.readUInt16LE(eocd + 10);
  const cdSize = buf.readUInt32LE(eocd + 12);
  const cdOff = buf.readUInt32LE(eocd + 16);
  if (total > MAX_ZIP_ENTRIES) return { ok: false, error: "ZIP 条目过多" };
  if (cdOff + cdSize > buf.length)
    return { ok: false, error: "ZIP 中央目录越界" };
  const entries = [];
  let off = cdOff;
  let totalUncomp = 0;
  for (let i = 0; i < total; i++) {
    if (off + 46 > buf.length || buf.readUInt32LE(off) !== 0x02014b50) {
      return { ok: false, error: "ZIP 中央目录损坏" };
    }
    const method = buf.readUInt16LE(off + 10);
    const compSize = buf.readUInt32LE(off + 20);
    const uncompSize = buf.readUInt32LE(off + 24);
    const nameLen = buf.readUInt16LE(off + 28);
    const extraLen = buf.readUInt16LE(off + 30);
    const commentLen = buf.readUInt16LE(off + 32);
    const localOff = buf.readUInt32LE(off + 42);
    if (off + 46 + nameLen + extraLen + commentLen > buf.length) {
      return { ok: false, error: "ZIP 中央目录越界" };
    }
    const nameRaw = buf.toString("utf8", off + 46, off + 46 + nameLen);
    const name = normalizeZipName(nameRaw);
    if (name === null)
      return { ok: false, error: "ZIP 含非法路径: " + nameRaw };
    if (compSize === 0xffffffff || uncompSize === 0xffffffff) {
      return { ok: false, error: "不支持 ZIP64" };
    }
    totalUncomp += uncompSize;
    if (totalUncomp > MAX_ZIP_TOTAL)
      return { ok: false, error: "ZIP 解压后过大" };
    entries.push({ name, method, compSize, uncompSize, localOff });
    off += 46 + nameLen + extraLen + commentLen;
  }
  return { ok: true, entries };
}

function extractZipEntry(buf, entry) {
  const off = entry.localOff;
  if (off + 30 > buf.length || buf.readUInt32LE(off) !== 0x04034b50) {
    throw new Error("ZIP 本地文件头损坏");
  }
  const nameLen = buf.readUInt16LE(off + 26);
  const extraLen = buf.readUInt16LE(off + 28);
  const start = off + 30 + nameLen + extraLen;
  if (start + entry.compSize > buf.length) throw new Error("ZIP 条目越界");
  const data = buf.subarray(start, start + entry.compSize);
  if (entry.uncompSize > MAX_SHEET) throw new Error("ZIP 单文件过大");
  let out;
  if (entry.method === 0) {
    out = Buffer.from(data);
  } else if (entry.method === 8) {
    try {
      out = zlib.inflateRawSync(data, {
        maxOutputLength: Math.min(MAX_ZIP_TOTAL, MAX_SHEET) + 1,
      });
    } catch (e) {
      throw new Error("ZIP 解压失败: " + e.message);
    }
  } else {
    throw new Error("不支持的 ZIP 压缩方法: " + entry.method);
  }
  if (out.length > MAX_SHEET) throw new Error("ZIP 解压后文件过大");
  if (entry.uncompSize > 0 && out.length !== entry.uncompSize) {
    throw new Error("ZIP 解压尺寸不匹配");
  }
  return out;
}

function importZip(zipPath, destRoot) {
  if (!zipPath || !fs.existsSync(zipPath))
    return { ok: false, error: "ZIP 文件不存在" };
  let st;
  try {
    st = fs.statSync(zipPath);
  } catch (e) {
    return { ok: false, error: "无法读取 ZIP" };
  }
  if (!st.isFile() || st.size <= 0 || st.size > 64 * 1024 * 1024) {
    return { ok: false, error: "ZIP 大小非法" };
  }
  const buf = fs.readFileSync(zipPath);
  const zr = readZipEntries(buf);
  if (!zr.ok) return zr;
  const entries = zr.entries.filter((e) => !e.name.endsWith("/"));
  // 找 pet.json：优先包根，其次单层目录（例如 zip 里套了一层 <slug>/）
  let petEntry = null;
  let prefix = "";
  const pets = entries.filter(
    (e) => path.posix.basename(e.name) === "pet.json",
  );
  if (pets.length === 0) return { ok: false, error: "ZIP 里没有 pet.json" };
  pets.sort((a, b) => a.name.split("/").length - b.name.split("/").length);
  const chosen = pets[0];
  const parts = chosen.name.split("/");
  if (parts.length > 2) {
    return { ok: false, error: "ZIP 目录层级过深（需根目录或单层文件夹）" };
  }
  prefix = parts.length === 2 ? parts[0] + "/" : "";
  for (const e of pets) {
    if (e.name === prefix + "pet.json") {
      petEntry = e;
      break;
    }
  }
  if (!petEntry) return { ok: false, error: "ZIP 里找不到同层 pet.json" };
  // 只放行同层的 pet.json / 图片，忽略其它条目（README 等）
  const allowed = entries.filter((e) => {
    if (prefix && !e.name.startsWith(prefix)) return false;
    const rest = e.name.slice(prefix.length);
    if (rest.indexOf("/") !== -1) return false;
    return rest === "pet.json" || /\.(webp|png)$/i.test(rest);
  });
  if (allowed.length > 16) return { ok: false, error: "ZIP 内宠物文件过多" };
  ensureDir(destRoot);
  const tempDir = fs.mkdtempSync(path.join(destRoot, ".import-"));
  try {
    for (const e of allowed) {
      const base = path.posix.basename(e.name);
      if (!base || base === "." || base === "..")
        return { ok: false, error: "非法文件名" };
      const data = extractZipEntry(buf, e);
      fs.writeFileSync(path.join(tempDir, base), data);
    }
    const inspected = inspectPetDir(tempDir, { source: "local" });
    if (!inspected.ok) {
      removeQuiet(tempDir);
      return inspected;
    }
    const model = inspected.model;
    const dest = commitPetDir(tempDir, destRoot, model.id);
    model.dir = dest;
    model.sheetPath = path.join(dest, path.basename(model.sheetPath));
    model.source = "local";
    return { ok: true, model };
  } catch (e) {
    removeQuiet(tempDir);
    return { ok: false, error: "导入 ZIP 失败: " + e.message };
  }
}

module.exports = {
  MAX_SHEET,
  readImageSize,
  readImageSizeFile,
  readPetMetadata,
  inspectPetDir,
  defaultRoots,
  discoverPets,
  installFolder,
  importZip,
};
