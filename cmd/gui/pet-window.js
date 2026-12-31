// PetDex 桌宠透明悬浮窗管理（主进程模块）。
// 负责：按偏好创建/销毁无边框透明窗口、加载桌宠图集、状态驱动、拖拽、右键菜单。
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

function createPetManager(options) {
  const opts = options || {};
  const getPrefs = opts.getPrefs || (() => ({}));
  const setPrefs = opts.setPrefs || (() => {});
  const showMainWindow = opts.showMainWindow || (() => {});
  const openSettings = opts.openSettings || (() => showMainWindow());

  let win = null;
  let currentModel = null;
  let currentKey = "";
  let windowSize = null;
  let currentState = "idle";
  let transientTimer = null;
  let pendingState = null;
  let stateSwitchTimer = null;
  let stateChangedAt = 0;
  let drag = null;
  let destroyed = false;
  // Agent 主动接管桌宠时的视觉覆盖层：
  //   · agentMove  窗口径向/逐帧移动动画（桌宠作为「虚拟鼠标」本体）
  //   · agentAction 点击/响应动作（jumping/waving），播完恢复聊天基态
  //   · agentVisual 当前覆盖状态；空串表示跟随 currentState（聊天生命周期）
  // 用覆盖层而不是直接改 currentState，是为了不让 agent 的移动动画冲掉
  // 聊天驱动的 running/review/waving 基态。
  let agentMove = null;
  let agentAction = null;
  let agentVisual = "";
  let agentStateTimer = null;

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

  function sendToPet(channel, payload) {
    if (!win || win.isDestroyed()) return;
    try {
      win.webContents.send(channel, payload);
    } catch (e) {}
  }

  function clearTransient() {
    if (transientTimer) {
      clearTimeout(transientTimer);
      transientTimer = null;
    }
  }

  function clearPendingState() {
    if (stateSwitchTimer) {
      clearTimeout(stateSwitchTimer);
      stateSwitchTimer = null;
    }
    pendingState = null;
  }

  function sendEffectiveState() {
    sendToPet("pet:state", agentVisual || currentState);
  }

  function clearAgentStateTimer() {
    if (agentStateTimer) {
      clearTimeout(agentStateTimer);
      agentStateTimer = null;
    }
  }

  function stopAgentAction(sendNow) {
    clearAgentStateTimer();
    if (agentAction && agentAction.timer) {
      clearTimeout(agentAction.timer);
    }
    agentAction = null;
    if (sendNow) {
      agentVisual = agentMove ? agentMove.dir : "";
      sendEffectiveState();
    }
  }

  function stopAgentMove(restoreVisual) {
    if (agentMove && agentMove.timer) clearInterval(agentMove.timer);
    agentMove = null;
    if (restoreVisual && !agentAction) {
      agentVisual = "";
      sendEffectiveState();
    }
  }

  function commitState(next) {
    stateChangedAt = Date.now();
    currentState = next;
    clearTransient();
    sendEffectiveState();
    if (TRANSIENT_STATES.indexOf(next) !== -1) {
      const st = currentModel
        ? currentModel.states.find((s) => s.id === next)
        : null;
      const ms = (st ? st.durationMs : 900) / PLAYBACK_SPEED + 120;
      transientTimer = setTimeout(() => {
        transientTimer = null;
        clearPendingState();
        commitState("idle");
      }, ms);
    }
  }

  function setState(next, meta) {
    if (VALID_STATES.indexOf(next) === -1) return false;
    const manual = !!(meta && meta.manual);
    if (next === currentState) {
      clearPendingState();
      return true;
    }
    if (TRANSIENT_STATES.indexOf(next) !== -1 || manual) {
      clearPendingState();
      commitState(next);
      return true;
    }
    // waving/jumping/failed 期间收到 idle（例如回合收尾 reset 帧）时不截断瞬态动作，
    // 由 transientTimer 在动作完整播完后统一回到 idle。
    if (next === "idle" && TRANSIENT_STATES.indexOf(currentState) !== -1) {
      clearPendingState();
      return true;
    }
    const since = Date.now() - stateChangedAt;
    if (stateChangedAt && since < MIN_LOOP_STATE_MS) {
      pendingState = next;
      if (!stateSwitchTimer) {
        stateSwitchTimer = setTimeout(() => {
          stateSwitchTimer = null;
          const target = pendingState;
          pendingState = null;
          if (target && target !== currentState) commitState(target);
        }, MIN_LOOP_STATE_MS - since);
      }
      return true;
    }
    clearPendingState();
    commitState(next);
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

  function windowPayload() {
    if (!currentModel) return null;
    const cfg = petCfg();
    return {
      model: summarize(currentModel),
      spriteDataUrl: readSheetDataUrl(currentModel),
      config: {
        scale: cfg.scale || 0.75,
        clickThrough: !!cfg.clickThrough,
        playbackSpeed: PLAYBACK_SPEED,
      },
    };
  }

  function applyClickThrough() {
    if (!win || win.isDestroyed()) return;
    const ct = !!petCfg().clickThrough;
    try {
      if (ct) win.setIgnoreMouseEvents(true, { forward: true });
      else win.setIgnoreMouseEvents(false);
    } catch (e) {}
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

  function destroyWindow() {
    clearTransient();
    clearPendingState();
    clearAgentStateTimer();
    if (agentAction && agentAction.timer) clearTimeout(agentAction.timer);
    if (agentMove && agentMove.timer) clearInterval(agentMove.timer);
    agentAction = null;
    agentMove = null;
    agentVisual = "";
    stateChangedAt = 0;
    drag = null;
    if (win && !win.isDestroyed()) {
      try {
        win.destroy();
      } catch (e) {}
    }
    win = null;
    currentModel = null;
    currentKey = "";
    windowSize = null;
    currentState = "idle";
  }

  function buildMenu() {
    const stateItems = VALID_STATES.map((sid) => {
      const st = currentModel
        ? currentModel.states.find((s) => s.id === sid)
        : null;
      return {
        label: (st ? st.label : sid) + (sid === currentState ? "  ●" : ""),
        click: () => setState(sid, { manual: true }),
      };
    });
    return Menu.buildFromTemplate([
      {
        label: currentModel ? currentModel.displayName : "HologramAgent Pet",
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
    ipcMain.handle("pet:window-data", () => windowPayload());
    ipcMain.handle("pet:drag-start", (_, pos) => {
      if (!win || win.isDestroyed()) return false;
      // 用户手动抓取优先：立刻停掉 agent 移动/动作覆盖，避免两边抢窗口位置。
      stopAgentMove(false);
      stopAgentAction(false);
      if (agentVisual) {
        agentVisual = "";
        sendEffectiveState();
      }
      const b = win.getBounds();
      const sx = Number(pos && pos.screenX);
      const sy = Number(pos && pos.screenY);
      if (!Number.isFinite(sx) || !Number.isFinite(sy)) return false;
      // 始终锁定到创建时的逻辑尺寸。Linux 下每次 setPosition/setBounds 都可能因
      // 缩放取整返回略大的 bounds；若把 getBounds() 重新当基准，会一次比一次大。
      const ww = windowSize ? windowSize.width : b.width;
      const wh = windowSize ? windowSize.height : b.height;
      drag = { sx, sy, wx: b.x, wy: b.y, ww, wh };
      return true;
    });
    ipcMain.on("pet:drag-move", (_, pos) => {
      if (!win || win.isDestroyed() || !drag) return;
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
    });
    ipcMain.handle("pet:drag-end", (_, info) => {
      const moved = !!(info && info.moved);
      if (!win || win.isDestroyed()) {
        drag = null;
        return false;
      }
      const fixed = drag ? { ww: drag.ww, wh: drag.wh } : null;
      drag = null;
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
        setPrefs({ x: b.x, y: b.y }, { silent: true });
      }
      return moved;
    });
    ipcMain.handle("pet:click", () => {
      const next = currentState === "idle" ? "jumping" : "waving";
      setState(next);
      return next;
    });
    ipcMain.handle("pet:show-main", () => {
      showMainWindow();
      return true;
    });
    ipcMain.handle("pet:menu", () => {
      if (!win || win.isDestroyed()) return false;
      try {
        buildMenu().popup({ window: win });
        return true;
      } catch (e) {
        return false;
      }
    });
  }

  function createWindowFor(model, cfg) {
    const scale = clamp(Number(cfg.scale) || 0.75, 0.35, 1.6);
    const width = Math.round(model.frameWidth * scale);
    const height = Math.round(model.frameHeight * scale);
    let x;
    let y;
    if (Number.isFinite(cfg.x) && Number.isFinite(cfg.y)) {
      x = cfg.x;
      y = cfg.y;
    } else {
      const wa = screen.getPrimaryDisplay().workArea;
      x = wa.x + wa.width - width - 24;
      y = wa.y + wa.height - height - 24;
    }
    const pos = clampToWorkArea(x, y, width, height);
    windowSize = { width, height };
    win = new BrowserWindow({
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
      title: "HologramAgent Pet",
      icon: path.join(__dirname, "icon.ico"),
      show: false,
      webPreferences: {
        preload: path.join(__dirname, "pet-preload.js"),
        contextIsolation: true,
        nodeIntegration: false,
        backgroundThrottling: false,
      },
    });
    win.setMenuBarVisibility(false);
    try {
      win.setAlwaysOnTop(true, "floating");
    } catch (e) {}
    try {
      win.setVisibleOnAllWorkspaces(true, { visibleOnFullScreen: true });
    } catch (e) {}
    win.once("ready-to-show", () => {
      if (!win || win.isDestroyed()) return;
      applyClickThrough();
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
    });
    win.on("closed", () => {
      win = null;
      drag = null;
      if (agentMove && agentMove.timer) clearInterval(agentMove.timer);
      if (agentAction && agentAction.timer) clearTimeout(agentAction.timer);
      agentMove = null;
      agentAction = null;
      agentVisual = "";
    });
    win.loadFile(path.join(__dirname, "renderer", "pet.html"));
    currentKey = model.dir + "|" + scale + "|" + width + "x" + height;
  }

  function applyPrefs(prefs) {
    if (destroyed) return { active: false };
    const p = prefs || getPrefs() || {};
    const cfg = p.desktopPet || {};
    if (!cfg.enabled) {
      destroyWindow();
      return { active: false };
    }
    const model = findModel(cfg.petId);
    if (!model) {
      destroyWindow();
      return { active: false, error: "没有可用的 PetDex 桌宠" };
    }
    if (!cfg.petId) {
      // 开启但未选宠物：自动落盘第一个可用宠物，避免每次启动重新猜。
      setPrefs({ petId: model.id }, { silent: true });
    }
    const scale = clamp(Number(cfg.scale) || 0.75, 0.35, 1.6);
    const width = Math.round(model.frameWidth * scale);
    const height = Math.round(model.frameHeight * scale);
    const key = model.dir + "|" + scale + "|" + width + "x" + height;
    if (win && !win.isDestroyed() && key === currentKey && currentModel) {
      currentModel = model;
      applyClickThrough();
      if (!drag && Number.isFinite(cfg.x) && Number.isFinite(cfg.y)) {
        const w = windowSize ? windowSize.width : width;
        const h = windowSize ? windowSize.height : height;
        const pos = clampToWorkArea(cfg.x, cfg.y, w, h);
        const b = win.getBounds();
        if (b.x !== pos.x || b.y !== pos.y) {
          try {
            win.setBounds({ x: pos.x, y: pos.y, width: w, height: h }, false);
          } catch (e) {}
        }
      }
      sendEffectiveState();
      return { active: true, model: summarize(model) };
    }
    destroyWindow();
    currentModel = model;
    currentState = "idle";
    createWindowFor(model, cfg);
    return { active: true, model: summarize(model) };
  }

  function openPetSettingsFromTray() {
    openSettings();
  }

  function getStatus() {
    const active = !!(win && !win.isDestroyed());
    let bounds = null;
    if (active) {
      try {
        const b = win.getBounds();
        bounds = { x: b.x, y: b.y, width: b.width, height: b.height };
      } catch (e) {}
    }
    return {
      active,
      petId: currentModel ? currentModel.id : "",
      state: agentVisual || currentState,
      baseState: currentState,
      moving: !!agentMove,
      bounds,
      states: VALID_STATES.slice(),
    };
  }

  // ── Agent 主动控制接口（由 main.js 的 homeagent-petuse / 虚拟光标共用）──
  // 状态：设置桌宠动作；durationMs>0 时到点自动回到 idle。
  function agentSetState(next, meta) {
    if (!win || win.isDestroyed() || !currentModel) return false;
    if (VALID_STATES.indexOf(next) === -1) return false;
    stopAgentMove(false);
    stopAgentAction(false);
    agentVisual = "";
    clearAgentStateTimer();
    const ok = setState(next, { manual: true });
    if (!ok) return false;
    const durationMs = Number(meta && meta.durationMs);
    if (Number.isFinite(durationMs) && durationMs > 0 && next !== "idle") {
      const ms = clamp(Math.round(durationMs), 50, 60000);
      agentStateTimer = setTimeout(() => {
        agentStateTimer = null;
        if (currentState === next) commitState("idle");
      }, ms);
    }
    return true;
  }

  // 点击反馈：与用户点击桌宠一致（idle→jumping，其它→waving）。
  // 移动过程中也允许临时跳到动作帧；动作播完回到移动状态，移动结束后回到基态。
  function agentClick() {
    if (!win || win.isDestroyed() || !currentModel) return false;
    const base = agentAction ? agentAction.state : agentVisual || currentState;
    const next = base === "idle" ? "jumping" : "waving";
    const st = currentModel.states.find((s) => s.id === next);
    const ms = (st ? st.durationMs : 900) / PLAYBACK_SPEED;
    if (agentAction && agentAction.timer) clearTimeout(agentAction.timer);
    agentAction = { state: next, timer: null };
    agentVisual = next;
    sendEffectiveState();
    const token = agentAction;
    agentAction.timer = setTimeout(() => {
      if (agentAction !== token) return;
      agentAction = null;
      agentVisual = agentMove ? agentMove.dir : "";
      sendEffectiveState();
    }, ms);
    return true;
  }

  // 移动到屏幕 DIP 坐标（目标点为桌宠中心）；窗口尺寸锁定，逐帧平滑移动并
  // 播放 running-left/running-right，所以 agent 移动虚拟鼠标时看到的是桌宠在跑。
  function agentMoveTo(dipX, dipY, meta) {
    if (!win || win.isDestroyed() || !currentModel) return false;
    const nx = Number(dipX);
    const ny = Number(dipY);
    if (!Number.isFinite(nx) || !Number.isFinite(ny)) return false;
    const cur = win.getBounds();
    const w = windowSize ? windowSize.width : cur.width;
    const h = windowSize ? windowSize.height : cur.height;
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
    stopAgentMove(false);
    if (agentAction && agentAction.timer) clearTimeout(agentAction.timer);
    agentAction = null;
    const durationRaw = Number(meta && meta.durationMs);
    const duration = Number.isFinite(durationRaw)
      ? clamp(Math.round(durationRaw), 0, 5000)
      : clamp(dist * 1.1, 160, 480);
    if (duration <= 0) {
      try {
        win.setBounds({ x: tx, y: ty, width: w, height: h }, false);
      } catch (e) {}
      agentVisual = "";
      sendEffectiveState();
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
    agentMove = move;
    const dirFor = (remainX, remainY) => {
      if (remainX < -0.5) return "running-left";
      if (remainX > 0.5) return "running-right";
      if (Math.abs(remainY) > 0.5) return "running";
      return move.dir || "running";
    };
    const tick = () => {
      if (agentMove !== move || !win || win.isDestroyed()) return;
      const t = Math.min(1, (Date.now() - move.start) / move.duration);
      const e = t < 0.5 ? 2 * t * t : 1 - (-2 * t + 2) ** 2 / 2;
      const cx = Math.round(move.fromX + (move.toX - move.fromX) * e);
      const cy = Math.round(move.fromY + (move.toY - move.fromY) * e);
      const nextDir = dirFor(move.toX - cx, move.toY - cy);
      if (nextDir !== move.dir) {
        move.dir = nextDir;
        if (!agentAction) {
          agentVisual = nextDir;
          sendEffectiveState();
        }
      }
      try {
        win.setBounds({ x: cx, y: cy, width: move.w, height: move.h }, false);
      } catch (e) {}
      if (t >= 1) finishMove();
    };
    const finishMove = () => {
      if (agentMove !== move) return;
      if (move.timer) clearInterval(move.timer);
      agentMove = null;
      try {
        win.setBounds(
          { x: move.toX, y: move.toY, width: move.w, height: move.h },
          false,
        );
      } catch (e) {}
      if (!agentAction) {
        agentVisual = "";
        sendEffectiveState();
      }
    };
    move.dir = dirFor(dx, dy);
    if (!agentAction) {
      agentVisual = move.dir;
      sendEffectiveState();
    }
    tick();
    if (agentMove === move) move.timer = setInterval(tick, 16);
    return true;
  }

  function destroy() {
    destroyed = true;
    destroyWindow();
  }

  registerIpc();

  return {
    listPets,
    applyPrefs,
    setState,
    getStatus,
    agentSetState,
    agentClick,
    agentMoveTo,
    destroy,
    openPetSettingsFromTray,
  };
}

module.exports = { createPetManager };
