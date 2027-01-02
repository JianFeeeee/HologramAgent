// PetDex 桌宠透明悬浮窗管理（主进程模块）。
// 负责：按偏好创建/销毁无边框透明窗口、加载桌宠图集、状态驱动、拖拽、右键菜单。
// 多 agent 模式：每个 agent 一只桌宠，主 agent 最大，子 agent 按序缩小，并带邻近互动。
const fs = require("fs");
const path = require("path");
const { app, BrowserWindow, ipcMain, Menu, screen } = require("electron");
const PetdexFormat = require("./petdex-format.js");
const PetdexStore = require("./petdex-store.js");

const TRANSIENT_STATES = ["waving", "jumping", "failed"];
const VALID_STATES = PetdexFormat.STATE_IDS;
// 1 = PetDex 原始节奏；降低播放速率让桌宠动作更从容。
const PLAYBACK_SPEED = 0.6;
// 循环状态至少展示这么久，避免思考/工作中事件抖动造成动作频繁闪切。
const MIN_LOOP_STATE_MS = 700;
// 多 agent 大小区分：rank 0 是主 agent，其余按出现顺序逐级缩小。
const AGENT_SCALE_FACTORS = [1, 0.78, 0.66, 0.58, 0.52, 0.48];
const SOCIAL_MARGIN = 40;
const SOCIAL_COOLDOWN_MS = 12000;
const SOCIAL_IDLE_COOLDOWN_MS = 18000;
const SOCIAL_TICK_MS = 6000;

function clamp(n, min, max) {
  return Math.max(min, Math.min(max, n));
}

function summarize(model) {
  return {
    id: model.id,
    slug: model.slug,
    displayName: model.displayName,
    description: model.description,
    license: model.license || "",
    schemaVersion: model.schemaVersion,
    source: model.source || "",
    dir: model.dir || "",
    frameWidth: model.frameWidth,
    frameHeight: model.frameHeight,
    columns: model.columns,
    rows: model.rows,
    states: model.states,
  };
}

function runtimePetStateForBrief(agent, isRoot) {
  if (isRoot) return "idle";
  const st = String((agent && agent.state) || "").toLowerCase();
  if (st === "running" || st === "active" || st === "ready") return "running";
  if (st === "contextfull" || st === "context_full") return "review";
  return "waiting";
}

function agentScaleForRank(baseScale, rank) {
  const base = clamp(Number(baseScale) || 0.75, 0.35, 1.6);
  if (!rank) return base;
  const factor =
    AGENT_SCALE_FACTORS[Math.min(rank, AGENT_SCALE_FACTORS.length - 1)] || 0.48;
  // 子桌宠允许缩到比主桌宠更小，仍保留清晰可辨的像素动作。
  return clamp(base * factor, 0.25, 1.6);
}

function createPetManager(options) {
  const opts = options || {};
  const getPrefs = opts.getPrefs || (() => ({}));
  const setPrefs = opts.setPrefs || (() => {});
  const showMainWindow = opts.showMainWindow || (() => {});
  const openSettings = opts.openSettings || (() => showMainWindow());

  const slots = new Map();
  let rootId = "main";
  let knownAgents = [];
  let destroyed = false;
  let socialTimer = null;
  let socialTickCount = 0;
  const pairCooldown = new Map();

  function makeSlot(id) {
    return {
      id: String(id),
      type: "",
      runtimeState: "",
      isRoot: false,
      rank: 1,
      fresh: true,
      win: null,
      currentModel: null,
      currentKey: "",
      windowSize: null,
      scale: 0.75,
      currentState: "idle",
      transientTimer: null,
      pendingState: null,
      stateSwitchTimer: null,
      stateChangedAt: 0,
      drag: null,
      agentMove: null,
      agentAction: null,
      agentVisual: "",
      agentStateTimer: null,
      layoutKey: "",
      userPos: null,
      _lastDragSocialAt: 0,
    };
  }

  function roots() {
    return PetdexStore.defaultRoots(app.getPath("userData"));
  }

  function listPets() {
    return PetdexStore.discoverPets(roots()).map(summarize);
  }

  function findModel(petId) {
    const all = PetdexStore.discoverPets(roots());
    if (!petId) return all[0] || null;
    return all.find((m) => m.id === petId) || null;
  }

  function petCfg() {
    const p = getPrefs() || {};
    return p.desktopPet || {};
  }

  function slotForSender(sender) {
    for (const slot of slots.values()) {
      if (
        slot.win &&
        !slot.win.isDestroyed() &&
        slot.win.webContents === sender
      ) {
        return slot;
      }
    }
    return null;
  }

  function sendToSlot(slot, channel, payload) {
    if (!slot || !slot.win || slot.win.isDestroyed()) return;
    try {
      slot.win.webContents.send(channel, payload);
    } catch (e) {}
  }

  function clearTransient(slot) {
    if (slot.transientTimer) {
      clearTimeout(slot.transientTimer);
      slot.transientTimer = null;
    }
  }

  function clearPendingState(slot) {
    if (slot.stateSwitchTimer) {
      clearTimeout(slot.stateSwitchTimer);
      slot.stateSwitchTimer = null;
    }
    slot.pendingState = null;
  }

  function clearAgentStateTimer(slot) {
    if (slot.agentStateTimer) {
      clearTimeout(slot.agentStateTimer);
      slot.agentStateTimer = null;
    }
  }

  function sendEffectiveState(slot) {
    sendToSlot(slot, "pet:state", slot.agentVisual || slot.currentState);
  }

  function stopAgentAction(slot, sendNow) {
    clearAgentStateTimer(slot);
    if (slot.agentAction && slot.agentAction.timer) {
      clearTimeout(slot.agentAction.timer);
    }
    slot.agentAction = null;
    if (sendNow) {
      slot.agentVisual = slot.agentMove ? slot.agentMove.dir : "";
      sendEffectiveState(slot);
    }
  }

  function stopAgentMove(slot, restoreVisual) {
    if (slot.agentMove && slot.agentMove.timer) clearInterval(slot.agentMove.timer);
    slot.agentMove = null;
    if (restoreVisual && !slot.agentAction) {
      slot.agentVisual = "";
      sendEffectiveState(slot);
    }
  }

  function commitState(slot, next) {
    slot.stateChangedAt = Date.now();
    slot.currentState = next;
    clearTransient(slot);
    sendEffectiveState(slot);
    if (TRANSIENT_STATES.indexOf(next) !== -1) {
      const st = slot.currentModel
        ? slot.currentModel.states.find((s) => s.id === next)
        : null;
      const ms = (st ? st.durationMs : 900) / PLAYBACK_SPEED + 120;
      slot.transientTimer = setTimeout(() => {
        slot.transientTimer = null;
        clearPendingState(slot);
        commitState(slot, "idle");
      }, ms);
    }
  }

  function setSlotState(slot, next, meta) {
    if (!slot || VALID_STATES.indexOf(next) === -1) return false;
    const manual = !!(meta && meta.manual);
    if (next === slot.currentState) {
      clearPendingState(slot);
      return true;
    }
    if (TRANSIENT_STATES.indexOf(next) !== -1 || manual) {
      clearPendingState(slot);
      commitState(slot, next);
      return true;
    }
    // waving/jumping/failed 期间收到 idle（例如回合收尾 reset 帧）时不截断瞬态动作，
    // 由 transientTimer 在动作完整播完后统一回到 idle。
    if (
      next === "idle" &&
      TRANSIENT_STATES.indexOf(slot.currentState) !== -1
    ) {
      clearPendingState(slot);
      return true;
    }
    const since = Date.now() - slot.stateChangedAt;
    if (slot.stateChangedAt && since < MIN_LOOP_STATE_MS) {
      slot.pendingState = next;
      if (!slot.stateSwitchTimer) {
        slot.stateSwitchTimer = setTimeout(() => {
          slot.stateSwitchTimer = null;
          const target = slot.pendingState;
          slot.pendingState = null;
          if (target && target !== slot.currentState) commitState(slot, target);
        }, MIN_LOOP_STATE_MS - since);
      }
      return true;
    }
    clearPendingState(slot);
    commitState(slot, next);
    return true;
  }

  function readSheetDataUrl(model) {
    try {
      const buf = fs.readFileSync(model.sheetPath);
      if (buf.length > PetdexStore.MAX_SHEET) return "";
      const mime = /\.png$/i.test(model.sheetPath) ? "image/png" : "image/webp";
      return "data:" + mime + ";base64," + buf.toString("base64");
    } catch (e) {
      return "";
    }
  }

  function windowPayload(slot) {
    if (!slot || !slot.currentModel) return null;
    const cfg = petCfg();
    return {
      model: summarize(slot.currentModel),
      spriteDataUrl: readSheetDataUrl(slot.currentModel),
      agentId: slot.id,
      isRoot: !!slot.isRoot,
      config: {
        scale: slot.scale || agentScaleForRank(cfg.scale, slot.isRoot ? 0 : slot.rank),
        clickThrough: !!cfg.clickThrough,
        playbackSpeed: PLAYBACK_SPEED,
      },
    };
  }

  function applyClickThroughSlot(slot) {
    if (!slot || !slot.win || slot.win.isDestroyed()) return;
    const ct = !!petCfg().clickThrough;
    try {
      if (ct) slot.win.setIgnoreMouseEvents(true, { forward: true });
      else slot.win.setIgnoreMouseEvents(false);
    } catch (e) {}
  }

  function applyClickThroughAll() {
    for (const slot of slots.values()) applyClickThroughSlot(slot);
  }

  function clampToWorkArea(x, y, w, h) {
    let display;
    try {
      display = screen.getDisplayMatching({
        x: Math.round(x),
        y: Math.round(y),
        width: w,
        height: h,
      });
    } catch (e) {
      display = screen.getPrimaryDisplay();
    }
    const wa = display.workArea;
    return {
      x: Math.round(clamp(x, wa.x, Math.max(wa.x, wa.x + wa.width - w))),
      y: Math.round(clamp(y, wa.y, Math.max(wa.y, wa.y + wa.height - h))),
    };
  }

  function destroySlotWindow(slot) {
    if (!slot) return;
    clearTransient(slot);
    clearPendingState(slot);
    clearAgentStateTimer(slot);
    if (slot.agentAction && slot.agentAction.timer)
      clearTimeout(slot.agentAction.timer);
    if (slot.agentMove && slot.agentMove.timer)
      clearInterval(slot.agentMove.timer);
    slot.agentAction = null;
    slot.agentMove = null;
    slot.agentVisual = "";
    slot.stateChangedAt = 0;
    slot.drag = null;
    const oldWin = slot.win;
    slot.win = null;
    if (oldWin && !oldWin.isDestroyed()) {
      try {
        oldWin.destroy();
      } catch (e) {}
    }
    slot.currentModel = null;
    slot.currentKey = "";
    slot.windowSize = null;
    slot.currentState = "idle";
    slot.layoutKey = "";
  }

  function destroyAllSlots() {
    for (const slot of slots.values()) destroySlotWindow(slot);
    slots.clear();
  }

  function socialBounds(slot) {
    if (!slot || !slot.win || slot.win.isDestroyed()) return null;
    try {
      return slot.win.getBounds();
    } catch (e) {
      return null;
    }
  }

  function boundsNear(a, b, margin) {
    if (!a || !b) return false;
    return !(
      a.x + a.width + margin < b.x ||
      b.x + b.width + margin < a.x ||
      a.y + a.height + margin < b.y ||
      b.y + b.height + margin < a.y
    );
  }

  function pairKey(a, b) {
    return String(a.id) < String(b.id)
      ? a.id + "|" + b.id
      : b.id + "|" + a.id;
  }

  // 用视觉覆盖层做社交动作，避免把 agent 的思考/工作基态冲成 idle。
  function gestureFor(slot, gesture) {
    if (!slot || !slot.win || slot.win.isDestroyed() || !slot.currentModel)
      return false;
    if (slot.agentAction || slot.agentMove) return false;
    const st = slot.currentModel.states.find((s) => s.id === gesture);
    if (!st) return false;
    const ms = (st.durationMs || 900) / PLAYBACK_SPEED;
    const token = { state: gesture, timer: null };
    slot.agentAction = token;
    slot.agentVisual = gesture;
    sendEffectiveState(slot);
    token.timer = setTimeout(() => {
      if (slot.agentAction !== token) return;
      slot.agentAction = null;
      slot.agentVisual = slot.agentMove ? slot.agentMove.dir : "";
      sendEffectiveState(slot);
    }, ms);
    return true;
  }

  // 邻近互动：较小者跳一下、较大者挥手；拖动中的桌宠由邻居先回应。
  function socialCheckAround(slot, opts) {
    if (destroyed || !slot || !slot.win || slot.win.isDestroyed()) return false;
    if (!petCfg().enabled) return false;
    const now = Date.now();
    const margin =
      opts && Number.isFinite(opts.margin) ? opts.margin : SOCIAL_MARGIN;
    const cooldown =
      opts && Number.isFinite(opts.cooldown)
        ? opts.cooldown
        : SOCIAL_COOLDOWN_MS;
    const bA = socialBounds(slot);
    if (!bA) return false;
    let acted = false;
    for (const other of slots.values()) {
      if (other === slot) continue;
      const bb = socialBounds(other);
      if (!bb) continue;
      if (!boundsNear(bA, bb, margin)) continue;
      const pk = pairKey(slot, other);
      if (now - (pairCooldown.get(pk) || 0) < cooldown) continue;
      if (other.agentMove) continue;
      pairCooldown.set(pk, now);
      const aw = slot.windowSize ? slot.windowSize.width : bA.width;
      const bw = other.windowSize ? other.windowSize.width : bb.width;
      let smaller = slot;
      if (bw < aw) smaller = other;
      if (!slot.drag) gestureFor(slot, slot === smaller ? "jumping" : "waving");
      if (!other.drag) {
        gestureFor(other, other === smaller ? "jumping" : "waving");
      }
      acted = true;
    }
    return acted;
  }

  function stopSocialTimer() {
    if (socialTimer) clearInterval(socialTimer);
    socialTimer = null;
  }

  function startSocialTimer() {
    stopSocialTimer();
    socialTimer = setInterval(() => {
      if (destroyed || !petCfg().enabled) return;
      socialTickCount++;
      const list = Array.from(slots.values()).filter(
        (s) => s.win && !s.win.isDestroyed(),
      );
      const now = Date.now();
      for (let i = 0; i < list.length; i++) {
        for (let j = i + 1; j < list.length; j++) {
          const a = list[i];
          const b = list[j];
          if (
            a.drag ||
            b.drag ||
            a.agentMove ||
            b.agentMove ||
            a.agentAction ||
            b.agentAction
          ) {
            continue;
          }
          const aIdle = a.currentState === "idle" || a.currentState === "waiting";
          const bIdle = b.currentState === "idle" || b.currentState === "waiting";
          if (!aIdle || !bIdle) continue;
          const ba = socialBounds(a);
          const bb = socialBounds(b);
          if (!ba || !bb || !boundsNear(ba, bb, 26)) continue;
          const pk = pairKey(a, b);
          if (now - (pairCooldown.get(pk) || 0) < SOCIAL_IDLE_COOLDOWN_MS)
            continue;
          pairCooldown.set(pk, now);
          const aFirst = (i + j + socialTickCount) % 2 === 0;
          gestureFor(a, aFirst ? "waving" : "jumping");
          gestureFor(b, aFirst ? "jumping" : "waving");
        }
      }
    }, SOCIAL_TICK_MS);
  }

  function desiredPosition(slot, width, height, cfg) {
    if (slot.isRoot) {
      if (Number.isFinite(cfg.x) && Number.isFinite(cfg.y)) {
        return clampToWorkArea(cfg.x, cfg.y, width, height);
      }
      const wa = screen.getPrimaryDisplay().workArea;
      return clampToWorkArea(
        wa.x + wa.width - width - 24,
        wa.y + wa.height - height - 24,
        width,
        height,
      );
    }
    if (
      slot.userPos &&
      Number.isFinite(slot.userPos.x) &&
      Number.isFinite(slot.userPos.y)
    ) {
      return clampToWorkArea(
        slot.userPos.x,
        slot.userPos.y,
        width,
        height,
      );
    }
    const root = slots.get(rootId);
    let rootBounds = null;
    if (root && root.win && !root.win.isDestroyed()) {
      try {
        rootBounds = root.win.getBounds();
      } catch (e) {}
    }
    if (!rootBounds) {
      const wa = screen.getPrimaryDisplay().workArea;
      rootBounds = {
        x: wa.x + wa.width - 24,
        y: wa.y + wa.height - 24,
        width: 0,
        height: 0,
      };
    }
    const children = Array.from(slots.values())
      .filter((s) => !s.isRoot)
      .sort((a, b) => (a.rank || 0) - (b.rank || 0));
    let offsetX = 12;
    for (const c of children) {
      if (c === slot) break;
      const cw = c.windowSize ? c.windowSize.width : width;
      offsetX += cw + 10;
    }
    let wa = screen.getPrimaryDisplay().workArea;
    try {
      wa = screen.getDisplayMatching(rootBounds).workArea;
    } catch (e) {}
    const leftSpace = rootBounds.x - wa.x;
    const rightSpace = wa.x + wa.width - (rootBounds.x + rootBounds.width);
    // 根桌宠贴左边缘时没有向左的空间：改向右侧扇出，
    // 否则所有子桌宠会被 clamp 到同一条竖线上互相重叠。
    const fanRight = leftSpace < rightSpace;
    const x = fanRight
      ? rootBounds.x + rootBounds.width + offsetX
      : rootBounds.x - offsetX - width;
    return clampToWorkArea(
      x,
      rootBounds.y + rootBounds.height - height,
      width,
      height,
    );
  }

  function layoutKeyFor(slot, model, scale, cfg) {
    const root = slots.get(rootId);
    let rootPart = "";
    if (slot.isRoot) {
      rootPart = (cfg.x == null ? "" : cfg.x) + "," + (cfg.y == null ? "" : cfg.y);
    } else if (root && root.win && !root.win.isDestroyed()) {
      try {
        const rb = root.win.getBounds();
        rootPart = rb.x + "," + rb.y + "," + rb.width + "," + rb.height;
      } catch (e) {}
    }
    const up = slot.userPos ? slot.userPos.x + "," + slot.userPos.y : "";
    return [
      model.dir,
      scale,
      slot.rank || 0,
      slot.isRoot ? "root" : "child",
      up,
      rootPart,
    ].join("|");
  }

  function ensureSlotWindow(slot, cfg, model) {
    if (!slot || destroyed) return false;
    const scale = agentScaleForRank(cfg.scale, slot.isRoot ? 0 : slot.rank || 1);
    const width = Math.round(model.frameWidth * scale);
    const height = Math.round(model.frameHeight * scale);
    const key = model.dir + "|" + scale + "|" + width + "x" + height;
    const pos = desiredPosition(slot, width, height, cfg);
    const layoutKey = layoutKeyFor(slot, model, scale, cfg);
    if (
      slot.win &&
      !slot.win.isDestroyed() &&
      slot.currentModel &&
      key === slot.currentKey
    ) {
      slot.currentModel = model;
      slot.scale = scale;
      applyClickThroughSlot(slot);
      if (!slot.drag) {
        const b = slot.win.getBounds();
        const shouldMove =
          b.x !== pos.x || b.y !== pos.y || b.width !== width || b.height !== height;
        if (shouldMove && (slot.isRoot || (!slot.userPos && slot.layoutKey !== layoutKey))) {
          try {
            slot.win.setBounds(
              { x: pos.x, y: pos.y, width, height },
              false,
            );
          } catch (e) {}
        }
      }
      slot.layoutKey = layoutKey;
      sendEffectiveState(slot);
      return true;
    }
    const prevState =
      TRANSIENT_STATES.indexOf(slot.currentState) === -1
        ? slot.currentState || "idle"
        : "idle";
    destroySlotWindow(slot);
    slot.currentModel = model;
    slot.scale = scale;
    slot.currentState = prevState;
    slot.layoutKey = layoutKey;
    createWindowFor(slot, model, scale, pos);
    return true;
  }

  function createWindowFor(slot, model, scale, pos) {
    const width = Math.round(model.frameWidth * scale);
    const height = Math.round(model.frameHeight * scale);
    slot.windowSize = { width, height };
    const win = (slot.win = new BrowserWindow({
      width,
      height,
      x: pos.x,
      y: pos.y,
      frame: false,
      transparent: true,
      backgroundColor: "#00000000",
      resizable: false,
      minimizable: false,
      maximizable: false,
      fullscreenable: false,
      skipTaskbar: true,
      alwaysOnTop: true,
      hasShadow: false,
      acceptFirstMouse: true,
      title: slot.isRoot ? "HologramAgent Pet" : "HologramAgent Pet · " + slot.id,
      icon: path.join(__dirname, "icon.ico"),
      show: false,
      webPreferences: {
        preload: path.join(__dirname, "pet-preload.js"),
        contextIsolation: true,
        nodeIntegration: false,
        backgroundThrottling: false,
      },
    }));
    win.setMenuBarVisibility(false);
    try {
      win.setAlwaysOnTop(true, "floating");
    } catch (e) {}
    try {
      win.setVisibleOnAllWorkspaces(true, { visibleOnFullScreen: true });
    } catch (e) {}
    win.once("ready-to-show", () => {
      if (!win || win.isDestroyed() || slot.win !== win) return;
      applyClickThroughSlot(slot);
      // Linux 显示窗口时会自动把无边框透明窗放大 2~6px；显示前显式设回
      // 创建尺寸，之后拖动也锁在同一尺寸，视觉大小全程不变。
      try {
        win.setBounds({ x: pos.x, y: pos.y, width, height }, false);
      } catch (e) {}
      try {
        win.showInactive();
      } catch (e) {
        try {
          win.show();
        } catch (e2) {}
      }
      setTimeout(() => socialCheckAround(slot, { margin: 44 }), 500);
    });
    win.on("closed", () => {
      if (slot.win !== win) return;
      clearTransient(slot);
      clearPendingState(slot);
      clearAgentStateTimer(slot);
      if (slot.agentMove && slot.agentMove.timer)
        clearInterval(slot.agentMove.timer);
      if (slot.agentAction && slot.agentAction.timer)
        clearTimeout(slot.agentAction.timer);
      slot.win = null;
      slot.drag = null;
      slot.agentMove = null;
      slot.agentAction = null;
      slot.agentVisual = "";
    });
    win.loadFile(path.join(__dirname, "renderer", "pet.html"));
    slot.currentKey = model.dir + "|" + scale + "|" + width + "x" + height;
  }

  function normalizeAgents(raw, rootHint) {
    const list = (Array.isArray(raw) ? raw : []).filter((a) => a && a.id);
    let rid = rootHint ? String(rootHint) : "";
    if (!rid) {
      const rc =
        list.find((a) => a.child === false) ||
        list.find((a) => String(a.type) === "main") ||
        list[0];
      rid = rc ? String(rc.id) : rootId || "main";
    }
    const byId = {};
    list.forEach((a) => {
      const id = String(a.id);
      if (!byId[id]) byId[id] = a;
    });
    const rootAgent = byId[rid] || {
      id: rid,
      type: "main",
      state: "running",
      child: false,
    };
    const agents = [
      {
        id: rid,
        type: String(rootAgent.type || "main"),
        state: String(rootAgent.state || "running"),
        child: false,
      },
    ];
    Object.keys(byId)
      .filter((id) => id !== rid)
      .sort((a, b) => a.localeCompare(b))
      .forEach((id) => {
        const a = byId[id];
        agents.push({
          id,
          type: String(a.type || ""),
          state: String(a.state || ""),
          child: a.child !== false,
        });
      });
    return { rootId: rid, agents };
  }

  function applyWindows() {
    if (destroyed) return;
    const cfg = petCfg();
    if (!cfg.enabled) return;
    const model = findModel(cfg.petId);
    if (!model) return;
    if (!slots.has(rootId)) {
      const root = makeSlot(rootId);
      root.isRoot = true;
      root.rank = 0;
      root.fresh = false;
      slots.set(rootId, root);
    }
    const ordered = Array.from(slots.values()).sort((a, b) => {
      if (a.isRoot !== b.isRoot) return a.isRoot ? -1 : 1;
      return (a.rank || 99) - (b.rank || 99);
    });
    for (const slot of ordered) {
      if (slot.id === rootId) {
        slot.isRoot = true;
        slot.rank = 0;
      } else {
        slot.isRoot = false;
      }
      ensureSlotWindow(slot, cfg, model);
    }
  }

  function syncAgents(rawAgents, meta) {
    const hint = meta && meta.rootId ? String(meta.rootId) : "";
    const normalized = normalizeAgents(rawAgents, hint);
    const newRootId = normalized.rootId;
    if (newRootId !== rootId) {
      const oldRoot = slots.get(rootId);
      if (oldRoot && oldRoot.isRoot && !slots.has(newRootId)) {
        // 首次收到真实根 agent id（如从占位 main 换成实例 id）时原地改名，
        // 保留已创建的窗口与子 agent 桌宠，避免启动瞬间整批闪烁重建。
        slots.delete(rootId);
        oldRoot.id = newRootId;
        oldRoot.isRoot = true;
        oldRoot.rank = 0;
        oldRoot.layoutKey = "";
        slots.set(newRootId, oldRoot);
      } else {
        destroyAllSlots();
      }
      rootId = newRootId;
    }
    const desired = normalized.agents;
    const desiredMap = {};
    desired.forEach((a) => {
      desiredMap[a.id] = a;
    });
    for (const id of Array.from(slots.keys())) {
      if (!desiredMap[id]) {
        const stale = slots.get(id);
        destroySlotWindow(stale);
        slots.delete(id);
      }
    }
    desired.forEach((agent, idx) => {
      let slot = slots.get(agent.id);
      if (!slot) {
        slot = makeSlot(agent.id);
        slots.set(agent.id, slot);
      }
      slot.type = agent.type || "";
      slot.runtimeState = agent.state || "";
      slot.isRoot = agent.id === rootId;
      slot.rank = idx;
      if (slot.fresh) {
        slot.fresh = false;
        slot.currentState = runtimePetStateForBrief(agent, slot.isRoot);
      }
    });
    knownAgents = desired;
    applyWindows();
    const st = getStatus();
    return { active: st.active, count: st.count, agents: st.agents };
  }

  function applyPrefs(prefs) {
    if (destroyed) return { active: false };
    const p = prefs || getPrefs() || {};
    const cfg = p.desktopPet || {};
    if (!cfg.enabled) {
      stopSocialTimer();
      destroyAllSlots();
      return { active: false };
    }
    const model = findModel(cfg.petId);
    if (!model) {
      stopSocialTimer();
      destroyAllSlots();
      return { active: false, error: "没有可用的 PetDex 桌宠" };
    }
    if (!cfg.petId) {
      // 开启但未选宠物：自动落盘第一个可用宠物，避免每次启动重新猜。
      setPrefs({ petId: model.id }, { silent: true });
    }
    applyClickThroughAll();
    if (slots.size) {
      applyWindows();
    } else {
      const agents =
        knownAgents && knownAgents.length
          ? knownAgents
          : [
              {
                id: rootId,
                type: "main",
                state: "running",
                child: false,
              },
            ];
      syncAgents(agents, { rootId: rootId });
    }
    startSocialTimer();
    const st = getStatus();
    return { active: st.active, count: st.count, model: summarize(model) };
  }

  function setAgentState(agentId, next, meta) {
    if (destroyed) return false;
    if (VALID_STATES.indexOf(next) === -1) return false;
    const aid = String(agentId || rootId || "main");
    let slot = slots.get(aid);
    if (!slot) {
      const cfg = petCfg();
      if (!cfg.enabled) return false;
      if (!findModel(cfg.petId)) return false;
      slot = makeSlot(aid);
      slot.isRoot = aid === rootId;
      slot.fresh = false;
      let maxRank = 0;
      for (const s of slots.values()) {
        if (s !== slot) maxRank = Math.max(maxRank, s.rank || 0);
      }
      slot.rank = slot.isRoot ? 0 : maxRank + 1;
      slots.set(aid, slot);
      applyWindows();
    }
    return setSlotState(slot, next, meta);
  }

  function primarySlot() {
    const root = slots.get(rootId);
    if (root) return root;
    for (const slot of slots.values()) {
      if (slot.win && !slot.win.isDestroyed()) return slot;
    }
    return null;
  }

  function setState(next, meta) {
    if (VALID_STATES.indexOf(next) === -1) return false;
    let root = slots.get(rootId);
    if (!root && petCfg().enabled) {
      applyWindows();
      root = slots.get(rootId);
    }
    if (root) return setSlotState(root, next, meta);
    const primary = primarySlot();
    return primary ? setSlotState(primary, next, meta) : false;
  }

  function buildMenu(slot) {
    const stateItems = VALID_STATES.map((sid) => {
      const st = slot.currentModel
        ? slot.currentModel.states.find((s) => s.id === sid)
        : null;
      return {
        label: (st ? st.label : sid) + (sid === slot.currentState ? "  ●" : ""),
        click: () => setSlotState(slot, sid, { manual: true }),
      };
    });
    const title = slot.currentModel
      ? slot.currentModel.displayName
      : "HologramAgent Pet";
    return Menu.buildFromTemplate([
      {
        label: slot.isRoot ? title : title + " · " + slot.id,
        enabled: false,
      },
      { type: "separator" },
      { label: "动作预览", submenu: stateItems },
      { type: "separator" },
      {
        label: "鼠标穿透",
        type: "checkbox",
        checked: !!petCfg().clickThrough,
        click: (item) => setPrefs({ clickThrough: !!item.checked }),
      },
      {
        label: "打开设置",
        click: () => openSettings(),
      },
      {
        label: "隐藏桌宠",
        click: () => setPrefs({ enabled: false }),
      },
    ]);
  }

  function registerIpc() {
    ipcMain.handle("pet:window-data", (event) => {
      const slot = slotForSender(event.sender);
      return windowPayload(slot);
    });
    ipcMain.handle("pet:drag-start", (event, pos) => {
      const slot = slotForSender(event.sender);
      if (!slot || !slot.win || slot.win.isDestroyed()) return false;
      const win = slot.win;
      // 用户手动抓取优先：立刻停掉 agent 移动/动作覆盖，避免两边抢窗口位置。
      stopAgentMove(slot, false);
      stopAgentAction(slot, false);
      if (slot.agentVisual) {
        slot.agentVisual = "";
        sendEffectiveState(slot);
      }
      const b = win.getBounds();
      const sx = Number(pos && pos.screenX);
      const sy = Number(pos && pos.screenY);
      if (!Number.isFinite(sx) || !Number.isFinite(sy)) return false;
      // 始终锁定到创建时的逻辑尺寸。Linux 下每次 setPosition/setBounds 都可能因
      // 缩放取整返回略大的 bounds；若把 getBounds() 重新当基准，会一次比一次大。
      const windowSize = slot.windowSize;
      const ww = windowSize ? windowSize.width : b.width;
      const wh = windowSize ? windowSize.height : b.height;
      slot.drag = { sx, sy, wx: b.x, wy: b.y, ww, wh };
      return true;
    });
    ipcMain.on("pet:drag-move", (event, pos) => {
      const slot = slotForSender(event.sender);
      if (!slot || !slot.win || slot.win.isDestroyed()) return;
      const win = slot.win;
      const drag = slot.drag;
      if (!drag) return;
      const sx = Number(pos && pos.screenX);
      const sy = Number(pos && pos.screenY);
      if (!Number.isFinite(sx) || !Number.isFinite(sy)) return;
      const p = clampToWorkArea(
        drag.wx + (sx - drag.sx),
        drag.wy + (sy - drag.sy),
        drag.ww,
        drag.wh,
      );
      try {
        win.setBounds(
          { x: p.x, y: p.y, width: drag.ww, height: drag.wh },
          false,
        );
      } catch (e) {}
      const now = Date.now();
      if (!slot._lastDragSocialAt || now - slot._lastDragSocialAt > 350) {
        slot._lastDragSocialAt = now;
        socialCheckAround(slot, { margin: 44, cooldown: 4000 });
      }
    });
    ipcMain.handle("pet:drag-end", (event, info) => {
      const slot = slotForSender(event.sender);
      const moved = !!(info && info.moved);
      if (!slot || !slot.win || slot.win.isDestroyed()) {
        if (slot) slot.drag = null;
        return false;
      }
      const win = slot.win;
      const drag = slot.drag;
      const fixed = drag ? { ww: drag.ww, wh: drag.wh } : null;
      slot.drag = null;
      if (moved) {
        let b = win.getBounds();
        if (fixed && (b.width !== fixed.ww || b.height !== fixed.wh)) {
          try {
            win.setBounds(
              { x: b.x, y: b.y, width: fixed.ww, height: fixed.wh },
              false,
            );
            b = win.getBounds();
          } catch (e) {}
        }
        if (slot.isRoot) {
          setPrefs({ x: b.x, y: b.y }, { silent: true });
        } else {
          slot.userPos = { x: b.x, y: b.y };
        }
        socialCheckAround(slot, { margin: 44 });
      }
      return moved;
    });
    ipcMain.handle("pet:click", (event) => {
      const slot = slotForSender(event.sender);
      if (!slot) return "";
      const next =
        slot.currentState === "idle" ? "jumping" : "waving";
      setSlotState(slot, next);
      return next;
    });
    ipcMain.handle("pet:show-main", () => {
      showMainWindow();
      return true;
    });
    ipcMain.handle("pet:menu", (event) => {
      const slot = slotForSender(event.sender);
      if (!slot || !slot.win || slot.win.isDestroyed()) return false;
      try {
        buildMenu(slot).popup({ window: slot.win });
        return true;
      } catch (e) {
        return false;
      }
    });
  }

  function getStatus() {
    const activeSlots = Array.from(slots.values()).filter(
      (s) => s.win && !s.win.isDestroyed(),
    );
    const root = slots.get(rootId) || activeSlots[0] || null;
    let bounds = null;
    const rootBounds = root ? socialBounds(root) : null;
    if (rootBounds) {
      bounds = {
        x: rootBounds.x,
        y: rootBounds.y,
        width: rootBounds.width,
        height: rootBounds.height,
      };
    }
    return {
      active: activeSlots.length > 0,
      count: activeSlots.length,
      petId: root && root.currentModel ? root.currentModel.id : "",
      state: root ? root.agentVisual || root.currentState : "",
      baseState: root ? root.currentState : "idle",
      moving: root ? !!root.agentMove : false,
      bounds,
      states: VALID_STATES.slice(),
      agents: activeSlots.map((slot) => {
        const b = socialBounds(slot);
        return {
          id: slot.id,
          isRoot: !!slot.isRoot,
          rank: slot.rank || 0,
          petId: slot.currentModel ? slot.currentModel.id : "",
          state: slot.agentVisual || slot.currentState,
          baseState: slot.currentState,
          moving: !!slot.agentMove,
          scale: slot.scale,
          size: slot.windowSize,
          bounds: b
            ? { x: b.x, y: b.y, width: b.width, height: b.height }
            : null,
        };
      }),
    };
  }

  function agentSetState(next, meta) {
    const slot = primarySlot();
    if (!slot || !slot.win || slot.win.isDestroyed() || !slot.currentModel)
      return false;
    if (VALID_STATES.indexOf(next) === -1) return false;
    stopAgentMove(slot, false);
    stopAgentAction(slot, false);
    slot.agentVisual = "";
    clearAgentStateTimer(slot);
    const ok = setSlotState(slot, next, { manual: true });
    if (!ok) return false;
    const durationMs = Number(meta && meta.durationMs);
    if (Number.isFinite(durationMs) && durationMs > 0 && next !== "idle") {
      const ms = clamp(Math.round(durationMs), 50, 60000);
      slot.agentStateTimer = setTimeout(() => {
        slot.agentStateTimer = null;
        if (slot.currentState === next) commitState(slot, "idle");
      }, ms);
    }
    return true;
  }

  // 点击反馈：与用户点击桌宠一致（idle→jumping，其它→waving）。
  function agentClick() {
    const slot = primarySlot();
    if (!slot || !slot.win || slot.win.isDestroyed() || !slot.currentModel)
      return false;
    const base = slot.agentAction
      ? slot.agentAction.state
      : slot.agentVisual || slot.currentState;
    const next = base === "idle" ? "jumping" : "waving";
    const st = slot.currentModel.states.find((s) => s.id === next);
    const ms = (st ? st.durationMs : 900) / PLAYBACK_SPEED;
    if (slot.agentAction && slot.agentAction.timer)
      clearTimeout(slot.agentAction.timer);
    slot.agentAction = { state: next, timer: null };
    slot.agentVisual = next;
    sendEffectiveState(slot);
    const token = slot.agentAction;
    slot.agentAction.timer = setTimeout(() => {
      if (slot.agentAction !== token) return;
      slot.agentAction = null;
      slot.agentVisual = slot.agentMove ? slot.agentMove.dir : "";
      sendEffectiveState(slot);
    }, ms);
    return true;
  }

  // 移动到屏幕 DIP 坐标（目标点为桌宠中心）；窗口尺寸锁定，逐帧平滑移动并
  // 播放 running-left/running-right，所以 agent 移动虚拟鼠标时看到的是桌宠在跑。
  function agentMoveTo(dipX, dipY, meta) {
    const slot = primarySlot();
    if (!slot || !slot.win || slot.win.isDestroyed() || !slot.currentModel)
      return false;
    const win = slot.win;
    const nx = Number(dipX);
    const ny = Number(dipY);
    if (!Number.isFinite(nx) || !Number.isFinite(ny)) return false;
    const cur = win.getBounds();
    const w = slot.windowSize ? slot.windowSize.width : cur.width;
    const h = slot.windowSize ? slot.windowSize.height : cur.height;
    let display = null;
    try {
      display = screen.getDisplayMatching({
        x: Math.round(nx),
        y: Math.round(ny),
        width: 1,
        height: 1,
      });
    } catch (e) {
      display = screen.getPrimaryDisplay();
    }
    const db =
      display && display.bounds
        ? display.bounds
        : screen.getPrimaryDisplay().bounds;
    const tx = Math.round(
      clamp(nx - w / 2, db.x, Math.max(db.x, db.x + db.width - w)),
    );
    const ty = Math.round(
      clamp(ny - h / 2, db.y, Math.max(db.y, db.y + db.height - h)),
    );
    const dx = tx - cur.x;
    const dy = ty - cur.y;
    const dist = Math.hypot(dx, dy);
    if (dist < 1) return true;
    stopAgentMove(slot, false);
    if (slot.agentAction && slot.agentAction.timer)
      clearTimeout(slot.agentAction.timer);
    slot.agentAction = null;
    const durationRaw = Number(meta && meta.durationMs);
    const duration = Number.isFinite(durationRaw)
      ? clamp(Math.round(durationRaw), 0, 5000)
      : clamp(dist * 1.1, 160, 480);
    if (duration <= 0) {
      try {
        win.setBounds({ x: tx, y: ty, width: w, height: h }, false);
      } catch (e) {}
      slot.agentMove = null;
      slot.agentVisual = "";
      sendEffectiveState(slot);
      socialCheckAround(slot, { margin: 44 });
      return true;
    }
    const move = {
      fromX: cur.x,
      fromY: cur.y,
      toX: tx,
      toY: ty,
      w,
      h,
      dir: "",
      start: Date.now(),
      duration,
      timer: null,
    };
    slot.agentMove = move;
    const dirFor = (remainX, remainY) => {
      if (remainX < -0.5) return "running-left";
      if (remainX > 0.5) return "running-right";
      if (Math.abs(remainY) > 0.5) return "running";
      return move.dir || "running";
    };
    const tick = () => {
      if (slot.agentMove !== move || !win || win.isDestroyed()) return;
      const t = Math.min(1, (Date.now() - move.start) / move.duration);
      const e = t < 0.5 ? 2 * t * t : 1 - (-2 * t + 2) ** 2 / 2;
      const cx = Math.round(move.fromX + (move.toX - move.fromX) * e);
      const cy = Math.round(move.fromY + (move.toY - move.fromY) * e);
      const nextDir = dirFor(move.toX - cx, move.toY - cy);
      if (nextDir !== move.dir) {
        move.dir = nextDir;
        if (!slot.agentAction) {
          slot.agentVisual = nextDir;
          sendEffectiveState(slot);
        }
      }
      try {
        win.setBounds({ x: cx, y: cy, width: move.w, height: move.h }, false);
      } catch (e) {}
      if (t >= 1) finishMove();
    };
    const finishMove = () => {
      if (slot.agentMove !== move) return;
      if (move.timer) clearInterval(move.timer);
      slot.agentMove = null;
      try {
        win.setBounds(
          { x: move.toX, y: move.toY, width: move.w, height: move.h },
          false,
        );
      } catch (e) {}
      if (!slot.agentAction) {
        slot.agentVisual = "";
        sendEffectiveState(slot);
      }
      socialCheckAround(slot, { margin: 44 });
    };
    move.dir = dirFor(dx, dy);
    if (!slot.agentAction) {
      slot.agentVisual = move.dir;
      sendEffectiveState(slot);
    }
    tick();
    if (slot.agentMove === move) move.timer = setInterval(tick, 16);
    return true;
  }

  function openPetSettingsFromTray() {
    return applyPrefs(getPrefs());
  }

  function destroy() {
    destroyed = true;
    stopSocialTimer();
    destroyAllSlots();
  }

  registerIpc();

  return {
    listPets,
    applyPrefs,
    syncAgents,
    setState,
    setAgentState,
    getStatus,
    agentSetState,
    agentClick,
    agentMoveTo,
    destroy,
    openPetSettingsFromTray,
  };
}

module.exports = { createPetManager };





