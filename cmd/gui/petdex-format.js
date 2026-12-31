// PetDex 桌宠包（pet.json + 单张 spritesheet 图集）格式解析（纯函数）。
//
// 统一格式来源：https://petdex.dev / petdex-repo 的 Pet Pack v1-v3 规范。
//   · v1: 8×9 帧网格（192×208/帧，1536×1872）
//   · v2: 8×11 帧网格（192×208/帧，1536×2288，末两行预留）
//   · v3: schemaVersion=3，atlas 显式声明图集尺寸/帧尺寸/每状态 row/frames/帧时长
//   九个标准状态顺序固定：idle, running-right, running-left, waving, jumping,
//   failed, waiting, running, review。
//
// 这个模块不碰文件系统：main / preload / 测试直接复用它，判据可以喂纯数据断言。
((root, factory) => {
  if (typeof module === "object" && module.exports) {
    module.exports = factory();
  } else {
    root.PetdexFormat = factory();
  }
})(typeof self === "undefined" ? this : self, () => {
  const FRAME_WIDTH = 192;
  const FRAME_HEIGHT = 208;
  const COLUMNS = 8;

  // 与 petdex-repo/packages/petdex-desktop-native/src/sprite.zig 完全一致的逐帧时长。
  const STATE_DEFS = [
    {
      id: "idle",
      label: "Idle",
      purpose: "Neutral breathing and blinking loop",
      row: 0,
      durations: [280, 110, 110, 140, 140, 320],
    },
    {
      id: "running-right",
      label: "Run Right",
      purpose: "Directional locomotion to the right",
      row: 1,
      durations: [120, 120, 120, 120, 120, 120, 120, 220],
    },
    {
      id: "running-left",
      label: "Run Left",
      purpose: "Directional locomotion to the left",
      row: 2,
      durations: [120, 120, 120, 120, 120, 120, 120, 220],
    },
    {
      id: "waving",
      label: "Waving",
      purpose: "Greeting or attention gesture",
      row: 3,
      durations: [140, 140, 140, 280],
    },
    {
      id: "jumping",
      label: "Jumping",
      purpose: "Anticipation, lift, peak, descent, settle",
      row: 4,
      durations: [140, 140, 140, 140, 280],
    },
    {
      id: "failed",
      label: "Failed",
      purpose: "Readable error or sad reaction",
      row: 5,
      durations: [140, 140, 140, 140, 140, 140, 140, 240],
    },
    {
      id: "waiting",
      label: "Waiting",
      purpose: "Patient idle variant",
      row: 6,
      durations: [150, 150, 150, 150, 150, 260],
    },
    {
      id: "running",
      label: "Running",
      purpose: "Generic in-place run loop",
      row: 7,
      durations: [120, 120, 120, 120, 120, 220],
    },
    {
      id: "review",
      label: "Review",
      purpose: "Focused inspecting or thinking loop",
      row: 8,
      durations: [150, 150, 150, 150, 150, 280],
    },
  ];
  const STATE_IDS = STATE_DEFS.map((s) => s.id);

  function isPosInt(n) {
    return typeof n === "number" && Number.isInteger(n) && n > 0;
  }

  function asSlug(v) {
    return typeof v === "string" ? v.trim() : "";
  }

  // 只允许相对文件名（或路径分隔后 basename 校验）：绝不允许 ../ 或绝对路径。
  function safeSpritePath(p) {
    const raw = typeof p === "string" ? p.trim() : "";
    if (!raw) return "spritesheet.webp";
    if (raw.indexOf("\0") !== -1) return null;
    const norm = raw.replace(/\\/g, "/");
    if (norm.startsWith("/") || /^[a-zA-Z]:/.test(norm)) return null;
    const parts = norm.split("/").filter((s) => s && s !== ".");
    if (parts.length !== 1 || parts[0] === "..") return null;
    if (!/\.(webp|png)$/i.test(parts[0])) return null;
    return parts[0];
  }

  // 解析并归一化 pet.json 元数据；不认识/不合法的字段 fail-closed。
  function parsePetMetadata(metadata) {
    if (!metadata || typeof metadata !== "object" || Array.isArray(metadata)) {
      return { ok: false, error: "pet.json 必须是对象" };
    }
    const schemaVersion =
      metadata.schemaVersion === undefined ? 1 : Number(metadata.schemaVersion);
    if ([1, 2, 3].indexOf(schemaVersion) === -1) {
      return {
        ok: false,
        error: "不支持的 schemaVersion: " + metadata.schemaVersion,
      };
    }
    const rawId = asSlug(metadata.id) || asSlug(metadata.slug);
    if (!rawId) return { ok: false, error: "pet.json 缺少 id/slug" };
    const id = rawId
      .toLowerCase()
      .replace(/[^a-z0-9-]+/g, "-")
      .replace(/^-+|-+$/g, "");
    if (!id || !/^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(id)) {
      return {
        ok: false,
        error: "id/slug 不是合法的小写 kebab-case: " + rawId,
      };
    }
    const displayName =
      asSlug(metadata.displayName) || asSlug(metadata.name) || id;
    if (displayName.length > 80) {
      return { ok: false, error: "displayName 过长（>80）" };
    }
    const description =
      typeof metadata.description === "string"
        ? metadata.description.trim().slice(0, 400)
        : "";
    const spritePath = safeSpritePath(
      metadata.spritesheetPath || metadata.spritesheet || "spritesheet.webp",
    );
    if (!spritePath) {
      return {
        ok: false,
        error: "spritesheetPath 必须是包内单个 .webp/.png 文件名",
      };
    }
    let atlas = null;
    if (metadata.atlas !== undefined) {
      const a = metadata.atlas;
      if (!a || typeof a !== "object" || Array.isArray(a)) {
        return { ok: false, error: "atlas 必须是对象" };
      }
      if (
        !isPosInt(a.width) ||
        !isPosInt(a.height) ||
        !isPosInt(a.frameWidth) ||
        !isPosInt(a.frameHeight)
      ) {
        return {
          ok: false,
          error: "atlas 需要正整数 width/height/frameWidth/frameHeight",
        };
      }
      if (!a.states || typeof a.states !== "object") {
        return { ok: false, error: "atlas 缺少 states" };
      }
      atlas = {
        width: a.width,
        height: a.height,
        frameWidth: a.frameWidth,
        frameHeight: a.frameHeight,
        states: {},
      };
      for (const key of Object.keys(a.states)) {
        if (STATE_IDS.indexOf(key) === -1) {
          return { ok: false, error: "atlas.states 含未知状态: " + key };
        }
        const s = a.states[key];
        if (!s || typeof s !== "object") {
          return { ok: false, error: "atlas.states." + key + " 必须是对象" };
        }
        if (!Number.isInteger(s.row) || s.row < 0) {
          return { ok: false, error: "atlas.states." + key + ".row 非法" };
        }
        if (!isPosInt(s.frames)) {
          return { ok: false, error: "atlas.states." + key + ".frames 非法" };
        }
        if (s.frameDurationMs !== undefined && !isPosInt(s.frameDurationMs)) {
          return {
            ok: false,
            error: "atlas.states." + key + ".frameDurationMs 非法",
          };
        }
        atlas.states[key] = {
          row: s.row,
          frames: s.frames,
          frameDurationMs: s.frameDurationMs,
        };
      }
      if (!atlas.states.idle) {
        return { ok: false, error: "atlas.states 必须包含 idle" };
      }
    }
    if (schemaVersion === 3 && !atlas) {
      return { ok: false, error: "schemaVersion=3 需要 atlas 字段" };
    }
    const license =
      typeof metadata.license === "string" ? metadata.license : undefined;
    return {
      ok: true,
      value: {
        schemaVersion,
        id,
        slug: id,
        displayName,
        description,
        spritesheetPath: spritePath,
        license,
        atlas,
        raw: metadata,
      },
    };
  }

  // 根据图片真实像素尺寸 + 元数据解析网格。
  // 规范：8 列；行数 9（v1）或 11（v2/v3 预留行）；帧尺寸 192×208 的整数倍。
  function resolveLayout(metadata, imageWidth, imageHeight) {
    if (!isPosInt(imageWidth) || !isPosInt(imageHeight)) {
      return { ok: false, error: "读不出桌宠图集尺寸" };
    }
    let fw = FRAME_WIDTH;
    let fh = FRAME_HEIGHT;
    let width = imageWidth;
    let height = imageHeight;
    if (metadata.atlas) {
      const a = metadata.atlas;
      if (a.width !== imageWidth || a.height !== imageHeight) {
        return {
          ok: false,
          error:
            "atlas 声明尺寸 " +
            a.width +
            "×" +
            a.height +
            " 与图集实际 " +
            imageWidth +
            "×" +
            imageHeight +
            " 不一致",
        };
      }
      fw = a.frameWidth;
      fh = a.frameHeight;
      width = a.width;
      height = a.height;
    }
    if (width % fw !== 0 || height % fh !== 0) {
      return { ok: false, error: "图集尺寸不能被帧尺寸整除" };
    }
    const columns = width / fw;
    const rows = height / fh;
    if (columns !== COLUMNS) {
      return { ok: false, error: "图集列数必须为 8（实际 " + columns + "）" };
    }
    if (rows !== 9 && rows !== 11) {
      return {
        ok: false,
        error: "图集行数必须为 9 或 11（实际 " + rows + "）",
      };
    }
    if (fw % FRAME_WIDTH !== 0 || fh % FRAME_HEIGHT !== 0) {
      return { ok: false, error: "帧尺寸必须是 192×208 的整数倍" };
    }
    const k = fw / FRAME_WIDTH;
    if (k < 1 || fh !== FRAME_HEIGHT * k) {
      return { ok: false, error: "帧尺寸宽高缩放不一致" };
    }
    if (metadata.atlas) {
      for (const key of Object.keys(metadata.atlas.states)) {
        const s = metadata.atlas.states[key];
        if (s.row >= rows) {
          return {
            ok: false,
            error: "atlas.states." + key + ".row 超出图集行数",
          };
        }
        if (s.frames > columns) {
          return {
            ok: false,
            error: "atlas.states." + key + ".frames 超出图集列数",
          };
        }
      }
      // 未显式覆盖的标准状态沿用默认 row(0..8)，确保行存在。
      for (const def of STATE_DEFS) {
        if (!metadata.atlas.states[def.id] && def.row >= rows) {
          return {
            ok: false,
            error: "标准状态 " + def.id + " 的行号超出图集",
          };
        }
      }
    }
    return {
      ok: true,
      value: {
        columns,
        rows,
        frameWidth: fw,
        frameHeight: fh,
        scaleFactor: k,
      },
    };
  }

  function buildStates(metadata, columns, rows) {
    const states = [];
    for (const def of STATE_DEFS) {
      const override = metadata.atlas && metadata.atlas.states[def.id];
      let row = def.row;
      let frames = def.durations.length;
      let durations = def.durations.slice();
      if (override) {
        row = override.row;
        frames = override.frames;
        if (override.frameDurationMs) {
          durations = [];
          for (let i = 0; i < frames; i++) {
            durations.push(override.frameDurationMs);
          }
        } else if (frames !== durations.length) {
          const total = durations.reduce((a, b) => a + b, 0);
          const each = Math.max(1, Math.round(total / frames));
          durations = [];
          for (let i = 0; i < frames; i++) durations.push(each);
        }
      }
      if (row < 0 || row >= rows || frames < 1 || frames > columns) {
        return { ok: false, error: "状态 " + def.id + " 超出图集网格" };
      }
      if (durations.length !== frames) {
        return { ok: false, error: "状态 " + def.id + " 帧时长数量不匹配" };
      }
      states.push({
        id: def.id,
        label: def.label,
        purpose: def.purpose,
        row,
        frames,
        frameDurationsMs: durations,
        durationMs: durations.reduce((a, b) => a + b, 0),
      });
    }
    return { ok: true, value: states };
  }

  function buildPetModel(input) {
    const opts = input || {};
    const parsed = parsePetMetadata(opts.metadata);
    if (!parsed.ok) return parsed;
    const m = parsed.value;
    const layout = resolveLayout(m, opts.imageWidth, opts.imageHeight);
    if (!layout.ok) return layout;
    const l = layout.value;
    const states = buildStates(m, l.columns, l.rows);
    if (!states.ok) return states;
    return {
      ok: true,
      model: {
        format: "petdex",
        schemaVersion: m.schemaVersion,
        id: m.id,
        slug: m.slug,
        displayName: m.displayName,
        description: m.description,
        license: m.license,
        spritePath: m.spritesheetPath,
        frameWidth: l.frameWidth,
        frameHeight: l.frameHeight,
        columns: l.columns,
        rows: l.rows,
        scaleFactor: l.scaleFactor,
        states: states.value,
        source: opts.source || "",
        dir: opts.dir || "",
        sheetPath: opts.sheetPath || "",
      },
    };
  }

  return {
    FRAME_WIDTH: FRAME_WIDTH,
    FRAME_HEIGHT: FRAME_HEIGHT,
    COLUMNS: COLUMNS,
    STATE_DEFS: STATE_DEFS,
    STATE_IDS: STATE_IDS,
    safeSpritePath: safeSpritePath,
    parsePetMetadata: parsePetMetadata,
    resolveLayout: resolveLayout,
    buildPetModel: buildPetModel,
  };
});
