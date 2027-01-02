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
const SOCIAL_MARGIN = 48;
const SOCIAL_COOLDOWN_MS = 4200;
const SOCIAL_IDLE_COOLDOWN_MS = 4200;
const SOCIAL_TICK_MS = 1600;
const SOCIAL_GROUP_MARGIN = 96;
// 拖动一只桌宠时，其余桌宠自主寻路到它周围的编队位置。
const FOLLOW_GAP = 14;
const FOLLOW_SPEED = 220; // DIP/秒，肉眼可见的步行/奔跑速度
const FOLLOW_REPLAN_MS = 180;
const PATH_CELL = 40;
const PATH_AVOID_GAP = 4;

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
  const socialTimers = new Set();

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
      follow: null,
      _followAssigned: false,
      _followStartTimer: null,
      _followRound: 0,
      motionSeed: stableHash(String(id)),
      socialEpoch: 0,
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

  function clearFollowStart(slot) {
    if (slot && slot._followStartTimer) {
      clearTimeout(slot._followStartTimer);
      slot._followStartTimer = null;
    }
  }

  function stopAgentMove(slot, restoreVisual) {
    clearFollowStart(slot);
    if (slot.agentMove && slot.agentMove.timer)
      clearInterval(slot.agentMove.timer);
    slot.agentMove = null;
    // 开始新的移动/被用户抓取时，丢弃此前排队的社交动作，避免拖动结束后突然补做旧招呼。
    slot.socialEpoch = (slot.socialEpoch || 0) + 1;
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
    if (next === "idle" && TRANSIENT_STATES.indexOf(slot.currentState) !== -1) {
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
        scale:
          slot.scale ||
          agentScaleForRank(cfg.scale, slot.isRoot ? 0 : slot.rank),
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
    clearFollowStart(slot);
    if (slot.agentAction && slot.agentAction.timer)
      clearTimeout(slot.agentAction.timer);
    if (slot.agentMove && slot.agentMove.timer)
      clearInterval(slot.agentMove.timer);
    slot.agentAction = null;
    slot.agentMove = null;
    slot.agentVisual = "";
    slot.stateChangedAt = 0;
    slot.drag = null;
    slot.follow = null;
    slot._followAssigned = false;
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
    return String(a.id) < String(b.id) ? a.id + "|" + b.id : b.id + "|" + a.id;
  }

  function pairSeed(a, b, extra) {
    const s = String(a.id) + "|" + String(b.id);
    let h = (Number(extra) || 0) * 31;
    for (let i = 0; i < s.length; i++) {
      h = (h * 33 + s.charCodeAt(i)) % 2147483647;
    }
    return Math.abs(h);
  }

  function scheduleSocial(fn, delay) {
    const ms = Number.isFinite(delay) ? Math.max(0, delay) : 0;
    const id = setTimeout(() => {
      socialTimers.delete(id);
      if (destroyed || !petCfg().enabled) return;
      try {
        fn();
      } catch (e) {}
    }, ms);
    socialTimers.add(id);
    return id;
  }

  function clearSocialTimers() {
    for (const id of socialTimers) clearTimeout(id);
    socialTimers.clear();
  }

  // 每个动作组合都带一点先后错峰，避免两只桌宠像同一帧镜像播放那么机械。
  function socialStyleFor(seed) {
    const styles = [
      { a: ["waving"], b: ["jumping"] },
      { a: ["jumping"], b: ["waving"] },
      { a: ["waving", "jumping"], b: ["waving"] },
      { a: ["jumping"], b: ["waving", "jumping"] },
      { a: ["waving"], b: ["waving", "jumping"] },
      { a: ["jumping", "waving"], b: ["jumping"] },
      { a: ["waving", "jumping"], b: ["jumping"] },
    ];
    return styles[seed % styles.length];
  }

  function cueSocialGesture(slot, gestures, delay, opts) {
    if (!slot || !slot.win || slot.win.isDestroyed()) return false;
    const seq = (Array.isArray(gestures) ? gestures : [gestures]).filter(
      (g) => VALID_STATES.indexOf(g) !== -1,
    );
    if (!seq.length) return false;
    const epoch = slot.socialEpoch || 0;
    const idleOnly = !!(opts && opts.idleOnly);
    scheduleSocial(() => {
      if (!slot || !slot.win || slot.win.isDestroyed()) return;
      if ((slot.socialEpoch || 0) !== epoch) return;
      if (slot.drag || slot.agentMove || slot.agentAction) return;
      if (
        idleOnly &&
        slot.currentState !== "idle" &&
        slot.currentState !== "waiting"
      ) {
        return;
      }
      gestureFor(
        slot,
        seq[0],
        seq.length > 1 ? { then: seq.slice(1) } : undefined,
      );
    }, delay);
    return true;
  }

  function findGroupReactor(a, b, margin) {
    const ba = socialBounds(a);
    const bb = socialBounds(b);
    if (!ba || !bb) return null;
    const candidates = [];
    for (const s of slots.values()) {
      if (s === a || s === b) continue;
      if (!s.win || s.win.isDestroyed()) continue;
      if (s.drag || s.agentMove || s.agentAction) continue;
      if (s.currentState !== "idle" && s.currentState !== "waiting") continue;
      const bs = socialBounds(s);
      if (!bs) continue;
      if (boundsNear(ba, bs, margin) || boundsNear(bb, bs, margin)) {
        candidates.push(s);
      }
    }
    if (!candidates.length) return null;
    return candidates[socialTickCount % candidates.length];
  }

  function socialPairInteract(a, b, seed, opts) {
    if (destroyed || !a || !b || a === b) return false;
    const options = opts || {};
    const baseDelay = Number.isFinite(options.delay)
      ? Math.max(0, options.delay)
      : 0;
    const n = Math.abs(Math.floor(Number(seed) || 0));
    const style = socialStyleFor(n);
    const bDelay = 240 + (n % 4) * 85;
    const idleOnly = !!options.idleOnly;
    const cueA = cueSocialGesture(a, style.a, baseDelay, { idleOnly });
    const cueB = cueSocialGesture(b, style.b, baseDelay + bDelay, {
      idleOnly,
    });
    if (options.group) {
      const third = findGroupReactor(a, b, SOCIAL_GROUP_MARGIN);
      if (third) {
        const thirdGestures =
          n % 3 === 0
            ? ["jumping", "waving"]
            : [n % 2 === 0 ? "waving" : "jumping"];
        cueSocialGesture(
          third,
          thirdGestures,
          baseDelay + bDelay + 320 + (n % 3) * 140,
          { idleOnly: true },
        );
      }
    }
    return cueA || cueB;
  }

  // 用视觉覆盖层做社交动作，避免把 agent 的思考/工作基态冲成 idle。
  function gestureFor(slot, gesture, opts) {
    if (!slot || !slot.win || slot.win.isDestroyed() || !slot.currentModel)
      return false;
    if (slot.agentAction || slot.agentMove) return false;
    const st = slot.currentModel.states.find((s) => s.id === gesture);
    if (!st) return false;
    const ms = (st.durationMs || 900) / PLAYBACK_SPEED;
    const then =
      opts && Array.isArray(opts.then) && opts.then.length
        ? opts.then.slice()
        : null;
    const token = { state: gesture, timer: null };
    slot.agentAction = token;
    slot.agentVisual = gesture;
    sendEffectiveState(slot);
    token.timer = setTimeout(() => {
      if (slot.agentAction !== token) return;
      slot.agentAction = null;
      slot.agentVisual = slot.agentMove ? slot.agentMove.dir : "";
      sendEffectiveState(slot);
      if (then && then.length) cueSocialGesture(slot, then, 90, {});
    }, ms);
    return true;
  }

  // 邻近互动：错峰挥手/跳跃/连续动作，并让附近第三只桌宠也来凑热闹；
  // 拖动中的桌宠由邻居先回应。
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
    let acted = 0;
    for (const other of slots.values()) {
      if (other === slot) continue;
      const bb = socialBounds(other);
      if (!bb) continue;
      if (!boundsNear(bA, bb, margin)) continue;
      const pk = pairKey(slot, other);
      if (now - (pairCooldown.get(pk) || 0) < cooldown) continue;
      if (other.agentMove) continue;
      pairCooldown.set(pk, now);
      const seed = pairSeed(slot, other, socialTickCount + acted);
      socialPairInteract(slot, other, seed, {
        delay: acted * 190 + (seed % 120),
        group: acted === 0,
        idleOnly: false,
      });
      acted++;
      if (acted >= 3) break;
    }
    return acted > 0;
  }

  function stopSocialTimer() {
    if (socialTimer) clearInterval(socialTimer);
    socialTimer = null;
    clearSocialTimers();
  }

  function startSocialTimer() {
    stopSocialTimer();
    socialTimer = setInterval(() => {
      if (destroyed || !petCfg().enabled) return;
      socialTickCount++;
      const now = Date.now();
      const list = Array.from(slots.values()).filter((s) => {
        if (!s.win || s.win.isDestroyed()) return false;
        if (s.drag || s.agentMove || s.agentAction) return false;
        return s.currentState === "idle" || s.currentState === "waiting";
      });
      if (list.length < 2) return;
      const candidates = [];
      for (let i = 0; i < list.length; i++) {
        for (let j = i + 1; j < list.length; j++) {
          const a = list[i];
          const b = list[j];
          const ba = socialBounds(a);
          const bb = socialBounds(b);
          if (!ba || !bb || !boundsNear(ba, bb, SOCIAL_MARGIN)) continue;
          const pk = pairKey(a, b);
          const last = pairCooldown.get(pk) || 0;
          if (now - last < SOCIAL_IDLE_COOLDOWN_MS) continue;
          candidates.push({ a, b, pk, last });
        }
      }
      if (!candidates.length) return;
      // 先让最久没互动的组合上场，避免总是同一对邻居在表演。
      candidates.sort(
        (x, y) => x.last - y.last || x.pk.localeCompare(y.pk),
      );
      const want = socialTickCount % 4 === 0 ? 1 : 2;
      const picked = new Set();
      let scheduled = 0;
      for (const c of candidates) {
        if (scheduled >= want) break;
        if (picked.has(c.a) || picked.has(c.b)) continue;
        pairCooldown.set(c.pk, now);
        picked.add(c.a);
        picked.add(c.b);
        const seed = pairSeed(c.a, c.b, socialTickCount + scheduled);
        const delay = scheduled * 360 + (seed % 160);
        socialPairInteract(c.a, c.b, seed, {
          delay,
          group: true,
          idleOnly: true,
        });
        scheduled++;
      }
    }, SOCIAL_TICK_MS);
  }

  function greetAfterStateChange(slot, next, meta, changed) {
    if (!changed || (meta && meta.manual)) return;
    if (next !== "idle" && next !== "waiting") return;
    if (!slot || !slot.win || slot.win.isDestroyed()) return;
    const epoch = slot.socialEpoch || 0;
    scheduleSocial(() => {
      if (destroyed || !petCfg().enabled) return;
      if (!slot.win || slot.win.isDestroyed()) return;
      if ((slot.socialEpoch || 0) !== epoch) return;
      if (slot.drag || slot.agentMove) return;
      if (slot.currentState !== next) return;
      socialCheckAround(slot, {
        margin: SOCIAL_MARGIN,
        cooldown: SOCIAL_COOLDOWN_MS,
      });
    }, 820);
  }

  function rectsOverlap(a, b, gap) {
    const g = gap || 0;
    return (
      a.x < b.x + b.width + g &&
      a.x + a.width + g > b.x &&
      a.y < b.y + b.height + g &&
      a.y + a.height + g > b.y
    );
  }

  function workAreaForBounds(b) {
    try {
      return screen.getDisplayMatching({
        x: Math.round(b.x),
        y: Math.round(b.y),
        width: Math.max(1, Math.round(b.width)),
        height: Math.max(1, Math.round(b.height)),
      }).workArea;
    } catch (e) {
      return screen.getPrimaryDisplay().workArea;
    }
  }

  function pathObstacles(slot) {
    const list = [];
    for (const other of slots.values()) {
      if (other === slot) continue;
      const b = socialBounds(other);
      if (b && b.width > 0 && b.height > 0) {
        list.push({ x: b.x, y: b.y, width: b.width, height: b.height });
      }
    }
    return list;
  }

  function pathBlockedAt(cx, cy, w, h, obstacles, gap) {
    const left = cx - w / 2 - gap;
    const right = cx + w / 2 + gap;
    const top = cy - h / 2 - gap;
    const bottom = cy + h / 2 + gap;
    for (const o of obstacles) {
      if (
        right > o.x &&
        left < o.x + o.width &&
        bottom > o.y &&
        top < o.y + o.height
      ) {
        return true;
      }
    }
    return false;
  }

  function pathLineClear(x1, y1, x2, y2, w, h, obstacles) {
    const dist = Math.hypot(x2 - x1, y2 - y1);
    const steps = Math.max(1, Math.ceil(dist / 10));
    for (let i = 1; i <= steps; i++) {
      const t = i / steps;
      const cx = x1 + (x2 - x1) * t + w / 2;
      const cy = y1 + (y2 - y1) * t + h / 2;
      if (pathBlockedAt(cx, cy, w, h, obstacles, PATH_AVOID_GAP)) {
        return false;
      }
    }
    return true;
  }

  // 在屏幕工作区上做轻量 A* 栅格寻路，绕开其他桌宠窗口，再做视线拉直。
  function planPetPath(slot, goalX, goalY) {
    const win = slot.win;
    if (!win || win.isDestroyed()) return [];
    const cur = win.getBounds();
    const w = slot.windowSize ? slot.windowSize.width : cur.width;
    const h = slot.windowSize ? slot.windowSize.height : cur.height;
    const goal = clampToWorkArea(goalX, goalY, w, h);
    const obstacles = pathObstacles(slot);
    if (pathLineClear(cur.x, cur.y, goal.x, goal.y, w, h, obstacles)) {
      return [goal];
    }
    const wa = workAreaForBounds({
      x: goal.x,
      y: goal.y,
      width: w,
      height: h,
    });
    const minCx = wa.x + w / 2;
    const maxCx = wa.x + wa.width - w / 2;
    const minCy = wa.y + h / 2;
    const maxCy = wa.y + wa.height - h / 2;
    if (!(maxCx > minCx && maxCy > minCy)) return [goal];
    const cols = Math.max(2, Math.ceil((maxCx - minCx) / PATH_CELL) + 1);
    const rows = Math.max(2, Math.ceil((maxCy - minCy) / PATH_CELL) + 1);
    const stepX = (maxCx - minCx) / (cols - 1);
    const stepY = (maxCy - minCy) / (rows - 1);
    const cellX = (i) => minCx + i * stepX;
    const cellY = (j) => minCy + j * stepY;
    const total = cols * rows;
    const blocked = new Uint8Array(total);
    for (let j = 0; j < rows; j++) {
      for (let i = 0; i < cols; i++) {
        if (
          pathBlockedAt(cellX(i), cellY(j), w, h, obstacles, PATH_AVOID_GAP)
        ) {
          blocked[j * cols + i] = 1;
        }
      }
    }
    const indexFor = (x, y) => {
      const i = clamp(Math.round((x + w / 2 - minCx) / stepX), 0, cols - 1);
      const j = clamp(Math.round((y + h / 2 - minCy) / stepY), 0, rows - 1);
      return j * cols + i;
    };
    const startIdx = indexFor(cur.x, cur.y);
    let targetIdx = indexFor(goal.x, goal.y);
    const goalCx = goal.x + w / 2;
    const goalCy = goal.y + h / 2;
    if (blocked[targetIdx]) {
      let best = -1;
      let bestD = Infinity;
      for (let idx = 0; idx < total; idx++) {
        if (blocked[idx]) continue;
        const i = idx % cols;
        const j = (idx - i) / cols;
        const d = Math.hypot(cellX(i) - goalCx, cellY(j) - goalCy);
        if (d < bestD) {
          bestD = d;
          best = idx;
        }
      }
      if (best === -1) return [goal];
      targetIdx = best;
    }
    blocked[startIdx] = 0;
    const gScore = new Float64Array(total);
    gScore.fill(Infinity);
    const fScore = new Float64Array(total);
    fScore.fill(Infinity);
    const parent = new Int32Array(total);
    parent.fill(-1);
    const closed = new Uint8Array(total);
    const heap = [];
    const push = (idx, f) => {
      heap.push(idx);
      fScore[idx] = f;
      let k = heap.length - 1;
      while (k > 0) {
        const p = (k - 1) >> 1;
        if (fScore[heap[p]] <= fScore[heap[k]]) break;
        const tmp = heap[p];
        heap[p] = heap[k];
        heap[k] = tmp;
        k = p;
      }
    };
    const pop = () => {
      const top = heap[0];
      const last = heap.pop();
      if (heap.length) {
        heap[0] = last;
        let k = 0;
        for (;;) {
          const l = 2 * k + 1;
          const r = l + 1;
          let m = k;
          if (l < heap.length && fScore[heap[l]] < fScore[heap[m]]) m = l;
          if (r < heap.length && fScore[heap[r]] < fScore[heap[m]]) m = r;
          if (m === k) break;
          const tmp = heap[m];
          heap[m] = heap[k];
          heap[k] = tmp;
          k = m;
        }
      }
      return top;
    };
    const heuristic = (idx) => {
      const i = idx % cols;
      const j = (idx - i) / cols;
      return Math.hypot(cellX(i) - goalCx, cellY(j) - goalCy);
    };
    gScore[startIdx] = 0;
    push(startIdx, heuristic(startIdx));
    while (heap.length) {
      const idx = pop();
      if (closed[idx]) continue;
      closed[idx] = 1;
      if (idx === targetIdx) break;
      const i = idx % cols;
      const j = (idx - i) / cols;
      for (let dj = -1; dj <= 1; dj++) {
        for (let di = -1; di <= 1; di++) {
          if (!di && !dj) continue;
          const ni = i + di;
          const nj = j + dj;
          if (ni < 0 || ni >= cols || nj < 0 || nj >= rows) continue;
          const nidx = nj * cols + ni;
          if (blocked[nidx] && nidx !== startIdx) continue;
          if (di && dj && (blocked[j * cols + ni] || blocked[nj * cols + i])) {
            continue;
          }
          const step = Math.hypot(di * stepX, dj * stepY);
          const tentative = gScore[idx] + step;
          if (tentative + 0.01 < gScore[nidx]) {
            gScore[nidx] = tentative;
            parent[nidx] = idx;
            push(nidx, tentative + heuristic(nidx));
          }
        }
      }
    }
    if (gScore[targetIdx] === Infinity) return [goal];
    const nodes = [];
    for (let at = targetIdx; at !== -1; at = parent[at]) {
      const i = at % cols;
      const j = (at - i) / cols;
      nodes.push({ x: cellX(i) - w / 2, y: cellY(j) - h / 2 });
      if (at === startIdx) break;
    }
    nodes.reverse();
    const points = nodes.slice(1);
    if (!points.length) return [goal];
    const last = points[points.length - 1];
    if (Math.hypot(last.x - goal.x, last.y - goal.y) < 1) {
      points[points.length - 1] = goal;
    } else if (pathLineClear(last.x, last.y, goal.x, goal.y, w, h, obstacles)) {
      points.push(goal);
    }
    const smoothed = [];
    let base = { x: cur.x, y: cur.y };
    let idx = 0;
    while (idx < points.length) {
      let far = idx;
      for (let j = points.length - 1; j > idx; j--) {
        if (
          pathLineClear(
            base.x,
            base.y,
            points[j].x,
            points[j].y,
            w,
            h,
            obstacles,
          )
        ) {
          far = j;
          break;
        }
      }
      smoothed.push(points[far]);
      base = points[far];
      idx = far + 1;
    }
    return smoothed;
  }

  function stableHash(text) {
    const s = String(text || "");
    let h = 7;
    for (let i = 0; i < s.length; i++) {
      h = (h * 33 + s.charCodeAt(i)) % 2147483647;
    }
    return Math.abs(h);
  }

  function movementDirFor(dx, dy, fallback) {
    const ax = Math.abs(dx);
    const ay = Math.abs(dy);
    if (ay > ax && ay > 0.5) return dy < 0 ? "jumping-up" : "jumping-down";
    if (dx < -0.5) return "running-left";
    if (dx > 0.5) return "running-right";
    return fallback || "running";
  }

  // 通用平滑步行：resolveTarget 每帧读取目标，拖动中的目标移动时会边追边重规划，
  // 不会把窗口一次性 setBounds 到终点造成“闪一下过去”。
  function walkSlotTo(slot, targetResolver, opts) {
    if (destroyed || !slot || !slot.win || slot.win.isDestroyed()) return false;
    if (!slot.currentModel) return false;
    const win = slot.win;
    const resolve =
      typeof targetResolver === "function"
        ? targetResolver
        : () => targetResolver;
    const initial = resolve();
    if (
      !initial ||
      !Number.isFinite(initial.x) ||
      !Number.isFinite(initial.y)
    ) {
      return false;
    }
    const cur = win.getBounds();
    const w = slot.windowSize ? slot.windowSize.width : cur.width;
    const h = slot.windowSize ? slot.windowSize.height : cur.height;
    const stopDist =
      opts && Number.isFinite(opts.stopDistance) ? opts.stopDistance : 2;
    const startGoal = clampToWorkArea(initial.x, initial.y, w, h);
    if (Math.hypot(startGoal.x - cur.x, startGoal.y - cur.y) <= stopDist) {
      if (opts && opts.onArrive) {
        try {
          opts.onArrive(slot, cur);
        } catch (e) {}
      }
      return true;
    }
    stopAgentMove(slot, false);
    stopAgentAction(slot, false);
    const speedRaw = Number(opts && opts.speed);
    const speed =
      Number.isFinite(speedRaw) && speedRaw > 0 ? speedRaw : FOLLOW_SPEED;
    const move = {
      kind: (opts && opts.kind) || "walk",
      resolveTarget: resolve,
      w,
      h,
      speed,
      timer: null,
      path: [],
      lastPlanAt: 0,
      lastGoalX: NaN,
      lastGoalY: NaN,
      dir: "",
      hopPhase: 0,
      wobblePhase: ((slot.motionSeed || stableHash(slot.id)) % 628) / 100,
      wobbleAmp:
        0.045 + ((slot.motionSeed || stableHash(slot.id)) % 45) / 1000,
      speedBias:
        0.9 + ((slot.motionSeed || stableHash(slot.id)) % 21) / 100,
      speedNow: 0,
      lastTick: Date.now(),
      stopDist,
      onArrive: (opts && opts.onArrive) || null,
    };
    slot.agentMove = move;
    const setMoveDir = (dir) => {
      if (!dir || dir === move.dir) return;
      move.dir = dir;
      if (!slot.agentAction) {
        slot.agentVisual = dir;
        sendEffectiveState(slot);
      }
    };
    const finish = (arrived) => {
      if (slot.agentMove !== move) return;
      if (move.timer) clearInterval(move.timer);
      slot.agentMove = null;
      if (!slot.agentAction) {
        slot.agentVisual = "";
        sendEffectiveState(slot);
      }
      if (arrived && move.onArrive) {
        try {
          move.onArrive(slot, win.getBounds());
        } catch (e) {}
      }
    };
    const tick = () => {
      if (destroyed || slot.agentMove !== move || !win || win.isDestroyed())
        return;
      if (slot.drag) {
        finish(false);
        return;
      }
      const now = Date.now();
      const dt = clamp((now - move.lastTick) / 1000, 0.001, 0.05);
      move.lastTick = now;
      const raw = move.resolveTarget();
      if (!raw || !Number.isFinite(raw.x) || !Number.isFinite(raw.y)) {
        finish(false);
        return;
      }
      const goal = clampToWorkArea(raw.x, raw.y, w, h);
      const curB = win.getBounds();
      if (Math.hypot(goal.x - curB.x, goal.y - curB.y) <= move.stopDist) {
        finish(true);
        return;
      }
      const goalMoved =
        !Number.isFinite(move.lastGoalX) ||
        Math.hypot(goal.x - move.lastGoalX, goal.y - move.lastGoalY) > 24;
      if (
        !move.path.length ||
        now - move.lastPlanAt > FOLLOW_REPLAN_MS ||
        goalMoved
      ) {
        move.path = planPetPath(slot, goal.x, goal.y);
        move.lastPlanAt = now;
        move.lastGoalX = goal.x;
        move.lastGoalY = goal.y;
      }
      while (
        move.path.length &&
        Math.hypot(move.path[0].x - curB.x, move.path[0].y - curB.y) <= 6
      ) {
        move.path.shift();
      }
      const aim = move.path.length ? move.path[0] : goal;
      const dx = aim.x - curB.x;
      const dy = aim.y - curB.y;
      const len = Math.hypot(dx, dy);
      if (len < 0.001) return;
      const absX = Math.abs(dx);
      const absY = Math.abs(dy);
      const verticalMove = absY > absX && absY > 0.5;
      // 竖向移动不是匀速平移：按跳跃周期做速度脉冲，配合渲染层的上跳/下跳动作。
      let rhythm = 1;
      if (verticalMove) {
        move.hopPhase = ((move.hopPhase || 0) + dt / 0.42) % 1;
        rhythm = 0.55 + 0.95 * Math.abs(Math.sin(Math.PI * move.hopPhase));
      } else {
        move.hopPhase = 0;
      }
      // 每只桌宠有独立的步速/摆动相位与轻微加减速，路径不再是直线匀速平移。
      const seed = slot.motionSeed || stableHash(slot.id);
      move.wobblePhase +=
        dt * (1.55 + 0.55 * Math.sin(move.wobblePhase * 0.7 + seed * 0.001));
      rhythm *= 0.94 + 0.1 * Math.sin(move.wobblePhase * 0.9);
      const targetSpeed = move.speed * move.speedBias * rhythm;
      const accel = targetSpeed > move.speedNow ? 760 : 1500;
      move.speedNow += clamp(targetSpeed - move.speedNow, -accel * dt, accel * dt);
      move.speedNow = clamp(move.speedNow, 0, move.speed * 1.35);
      const distGoal = Math.hypot(goal.x - curB.x, goal.y - curB.y);
      const step = Math.min(move.speedNow * dt, len);
      let nx = curB.x + (dx / len) * step;
      let ny = curB.y + (dy / len) * step;
      if (!move.path.length && step >= distGoal) {
        nx = goal.x;
        ny = goal.y;
      } else if (step > 0.01) {
        // 在直线路径上叠加轻微蛇形/摆动，绕障时仍沿 A* 路径点前进。
        const bend = Math.sin(move.wobblePhase) * move.wobbleAmp;
        const cosB = Math.cos(bend);
        const sinB = Math.sin(bend);
        const ux = dx / len;
        const uy = dy / len;
        const cleanX = curB.x + ux * step;
        const cleanY = curB.y + uy * step;
        const curvedX = curB.x + (ux * cosB - uy * sinB) * step;
        const curvedY = curB.y + (ux * sinB + uy * cosB) * step;
        if (
          pathBlockedAt(
            curvedX + move.w / 2,
            curvedY + move.h / 2,
            move.w,
            move.h,
            pathObstacles(slot),
            PATH_AVOID_GAP,
          )
        ) {
          nx = cleanX;
          ny = cleanY;
        } else {
          nx = curvedX;
          ny = curvedY;
        }
      }
      nx = Math.round(nx);
      ny = Math.round(ny);
      const nextDir = movementDirFor(dx, dy, "running");
      setMoveDir(nextDir);
      try {
        win.setBounds({ x: nx, y: ny, width: move.w, height: move.h }, false);
      } catch (e) {}
    };
    slot.agentVisual = movementDirFor(
      startGoal.x - cur.x,
      startGoal.y - cur.y,
      "running",
    );
    sendEffectiveState(slot);
    tick();
    if (slot.agentMove === move) move.timer = setInterval(tick, 16);
    return true;
  }

  function chooseFollowCandidate(
    follower,
    leaderBounds,
    fw,
    fh,
    assignedRects,
    wa,
  ) {
    const fb = socialBounds(follower);
    const fx = fb ? fb.x : leaderBounds.x;
    const fy = fb ? fb.y : leaderBounds.y;
    const lcx = leaderBounds.x + leaderBounds.width / 2;
    const lcy = leaderBounds.y + leaderBounds.height / 2;
    const baseRx = (leaderBounds.width + fw) / 2 + FOLLOW_GAP;
    const baseRy = (leaderBounds.height + fh) / 2 + FOLLOW_GAP;
    const candidates = [];
    for (let layer = 0; layer < 3; layer++) {
      const rx = baseRx + layer * (fw + FOLLOW_GAP) * 0.9;
      const ry = baseRy + layer * (fh + FOLLOW_GAP) * 0.9;
      for (let k = 0; k < 20; k++) {
        const angle = (k / 20) * Math.PI * 2 + Math.PI / 20;
        let x = lcx + Math.cos(angle) * rx - fw / 2;
        let y = lcy + Math.sin(angle) * ry - fh / 2;
        x = clamp(x, wa.x, Math.max(wa.x, wa.x + wa.width - fw));
        y = clamp(y, wa.y, Math.max(wa.y, wa.y + wa.height - fh));
        x = Math.round(x);
        y = Math.round(y);
        const rect = { x, y, width: fw, height: fh };
        if (rectsOverlap(rect, leaderBounds, 4)) continue;
        if (candidates.some((c) => Math.hypot(c.x - x, c.y - y) < 4)) {
          continue;
        }
        candidates.push({
          x,
          y,
          layer,
          dist: Math.hypot(x - fx, y - fy),
        });
      }
    }
    // 优先贴近被拖桌宠的内圈，再在同圈里挑离自己当前位置最近的角度，
    // 避免为了少走几步就被排到外圈、最后散成松散的远距离大圈。
    candidates.sort((a, b) => a.layer - b.layer || a.dist - b.dist);
    for (const c of candidates) {
      const rect = { x: c.x, y: c.y, width: fw, height: fh };
      if (assignedRects.some((r) => rectsOverlap(rect, r, 6))) continue;
      return c;
    }
    if (candidates.length) return candidates[0];
    return {
      x: Math.round(
        clamp(
          leaderBounds.x + leaderBounds.width + FOLLOW_GAP,
          wa.x,
          Math.max(wa.x, wa.x + wa.width - fw),
        ),
      ),
      y: Math.round(
        clamp(leaderBounds.y, wa.y, Math.max(wa.y, wa.y + wa.height - fh)),
      ),
    };
  }

  function followTargetFor(slot) {
    const f = slot && slot.follow;
    if (!f) return null;
    const leader = slots.get(f.leaderId);
    if (!leader || !leader.win || leader.win.isDestroyed()) return null;
    const lb = leader.win.getBounds();
    const wa = workAreaForBounds(lb);
    return {
      x: Math.round(
        clamp(lb.x + f.relX, wa.x, Math.max(wa.x, wa.x + wa.width - f.w)),
      ),
      y: Math.round(
        clamp(lb.y + f.relY, wa.y, Math.max(wa.y, wa.y + wa.height - f.h)),
      ),
    };
  }

  function followerArrive(slot, b) {
    if (slot.isRoot) {
      setPrefs({ x: b.x, y: b.y }, { silent: true });
    } else {
      slot.userPos = { x: b.x, y: b.y };
    }
    const leader = slot.follow ? slots.get(slot.follow.leaderId) : null;
    if (!leader || !leader.drag) slot.follow = null;
    socialCheckAround(slot, { margin: SOCIAL_MARGIN });
  }

  function startFollowerWalk(slot) {
    if (destroyed || !slot || !slot.follow) return false;
    if (!slot.win || slot.win.isDestroyed() || slot.drag) return false;
    const target = followTargetFor(slot);
    if (!target) {
      slot.follow = null;
      return false;
    }
    if (slot.agentMove && slot.agentMove.kind === "follow") return true;
    const cur = slot.win.getBounds();
    if (Math.hypot(target.x - cur.x, target.y - cur.y) <= 3) {
      if (slot.isRoot) {
        setPrefs({ x: cur.x, y: cur.y }, { silent: true });
      } else {
        slot.userPos = { x: cur.x, y: cur.y };
      }
      const leader = slots.get(slot.follow.leaderId);
      if (!leader || !leader.drag) slot.follow = null;
      return true;
    }
    return walkSlotTo(slot, () => followTargetFor(slot), {
      speed: FOLLOW_SPEED,
      kind: "follow",
      onArrive: followerArrive,
    });
  }

  function offsetFollowCandidate(
    slot,
    cand,
    lb,
    fw,
    fh,
    wa,
    assignedRects,
    round,
  ) {
    if (!cand) return cand;
    const seed =
      (slot.motionSeed || stableHash(slot.id)) + (Number(round) || 1) * 131;
    const jitter = Math.min(14, Math.max(5, fw * 0.1));
    const jx = (((seed % 101) / 100) * 2 - 1) * jitter;
    const jy = ((((Math.floor(seed / 101)) % 101) / 100) * 2 - 1) * jitter;
    const x = Math.round(
      clamp(
        cand.x + jx,
        wa.x,
        Math.max(wa.x, wa.x + wa.width - fw),
      ),
    );
    const y = Math.round(
      clamp(
        cand.y + jy,
        wa.y,
        Math.max(wa.y, wa.y + wa.height - fh),
      ),
    );
    const rect = { x, y, width: fw, height: fh };
    if (rectsOverlap(rect, lb, 4)) return cand;
    if (assignedRects.some((r) => rectsOverlap(rect, r, 6))) return cand;
    return { ...cand, x, y };
  }

  function ensureDragFollowers(leader) {
    if (destroyed || !leader || !leader.drag) return false;
    if (!leader.win || leader.win.isDestroyed()) return false;
    const lb = leader.win.getBounds();
    const wa = workAreaForBounds(lb);
    const followers = Array.from(slots.values())
      .filter(
        (s) =>
          s !== leader &&
          s.win &&
          !s.win.isDestroyed() &&
          !s.drag &&
          s.currentModel,
      )
      .sort((a, b) => (a.rank || 0) - (b.rank || 0));
    if (leader._followAssigned) {
      const assignedRects = [];
      for (const f of followers) {
        if (!f.follow || f.follow.leaderId !== leader.id) continue;
        const t = followTargetFor(f);
        if (t) {
          assignedRects.push({
            x: t.x,
            y: t.y,
            width: f.follow.w,
            height: f.follow.h,
          });
        }
      }
      for (const f of followers) {
        if (f.follow && f.follow.leaderId === leader.id) continue;
        const fw = f.windowSize ? f.windowSize.width : lb.width;
        const fh = f.windowSize ? f.windowSize.height : lb.height;
        let cand = chooseFollowCandidate(f, lb, fw, fh, assignedRects, wa);
        cand = offsetFollowCandidate(
          f,
          cand,
          lb,
          fw,
          fh,
          wa,
          assignedRects,
          leader._followRound || 1,
        );
        if (!cand) continue;
        f.follow = {
          leaderId: leader.id,
          relX: cand.x - lb.x,
          relY: cand.y - lb.y,
          w: fw,
          h: fh,
        };
        assignedRects.push({ x: cand.x, y: cand.y, width: fw, height: fh });
      }
    } else {
      leader._followRound = (leader._followRound || 0) + 1;
      for (const s of slots.values()) {
        if (s === leader) continue;
        if (s.follow && s.follow.leaderId === leader.id) {
          clearFollowStart(s);
          if (!s.drag && s.agentMove && s.agentMove.kind === "follow") {
            stopAgentMove(s, true);
          }
          s.follow = null;
        }
      }
      const assignedRects = [];
      for (const f of followers) {
        const fw = f.windowSize ? f.windowSize.width : lb.width;
        const fh = f.windowSize ? f.windowSize.height : lb.height;
        let cand = chooseFollowCandidate(f, lb, fw, fh, assignedRects, wa);
        cand = offsetFollowCandidate(
          f,
          cand,
          lb,
          fw,
          fh,
          wa,
          assignedRects,
          leader._followRound || 1,
        );
        if (!cand) continue;
        f.follow = {
          leaderId: leader.id,
          relX: cand.x - lb.x,
          relY: cand.y - lb.y,
          w: fw,
          h: fh,
        };
        assignedRects.push({ x: cand.x, y: cand.y, width: fw, height: fh });
      }
      leader._followAssigned = true;
    }
    let startOrder = 0;
    for (const f of followers) {
      if (!f.follow || f.follow.leaderId !== leader.id) continue;
      if (f.agentMove && f.agentMove.kind === "follow") continue;
      if (f._followStartTimer) continue;
      // 其余桌宠不是同一帧齐刷刷起步：按 rank 和各自相位错峰出发，更有反应感。
      const wait =
        startOrder === 0
          ? 0
          : Math.min(
              260,
              startOrder * 44 + ((f.motionSeed || 0) % 36),
            );
      startOrder++;
      if (wait <= 0) {
        startFollowerWalk(f);
        continue;
      }
      f._followStartTimer = setTimeout(() => {
        f._followStartTimer = null;
        if (destroyed || !leader || !leader.drag) return;
        if (!f.follow || f.follow.leaderId !== leader.id) return;
        if (f.drag || !f.win || f.win.isDestroyed()) return;
        if (f.agentMove && f.agentMove.kind === "follow") return;
        startFollowerWalk(f);
      }, wait);
    }
    return true;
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
      return clampToWorkArea(slot.userPos.x, slot.userPos.y, width, height);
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
      rootPart =
        (cfg.x == null ? "" : cfg.x) + "," + (cfg.y == null ? "" : cfg.y);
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
    const scale = agentScaleForRank(
      cfg.scale,
      slot.isRoot ? 0 : slot.rank || 1,
    );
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
      if (!slot.drag && !slot.agentMove) {
        const b = slot.win.getBounds();
        const shouldMove =
          b.x !== pos.x ||
          b.y !== pos.y ||
          b.width !== width ||
          b.height !== height;
        if (
          shouldMove &&
          (slot.isRoot || (!slot.userPos && slot.layoutKey !== layoutKey))
        ) {
          if (slot.isRoot) {
            try {
              slot.win.setBounds({ x: pos.x, y: pos.y, width, height }, false);
            } catch (e) {}
          } else {
            // 子桌宠的自动布局位移也走平滑步行，禁止一次性瞬移。
            walkSlotTo(slot, () => ({ x: pos.x, y: pos.y }), {
              speed: FOLLOW_SPEED,
              kind: "layout",
            });
          }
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
      title: slot.isRoot
        ? "HologramAgent Pet"
        : "HologramAgent Pet · " + slot.id,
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
      setTimeout(() => socialCheckAround(slot, { margin: SOCIAL_MARGIN }), 500);
    });
    win.on("closed", () => {
      if (slot.win !== win) return;
      clearTransient(slot);
      clearPendingState(slot);
      clearAgentStateTimer(slot);
      clearFollowStart(slot);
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
    const changed = slot.currentState !== next;
    const ok = setSlotState(slot, next, meta);
    if (ok && changed) greetAfterStateChange(slot, next, meta, changed);
    return ok;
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
    if (root) {
      const changed = root.currentState !== next;
      const ok = setSlotState(root, next, meta);
      if (ok && changed) greetAfterStateChange(root, next, meta, changed);
      return ok;
    }
    const primary = primarySlot();
    if (!primary) return false;
    const changed = primary.currentState !== next;
    const ok = setSlotState(primary, next, meta);
    if (ok && changed) greetAfterStateChange(primary, next, meta, changed);
    return ok;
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
      slot.follow = null;
      slot._followAssigned = false;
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
      // 第一次真正拖动后，其余桌宠进入跟随编队并自主寻路围拢过来。
      if (
        slot._followAssigned ||
        Math.abs(p.x - drag.wx) > 1 ||
        Math.abs(p.y - drag.wy) > 1
      ) {
        ensureDragFollowers(slot);
      }
      const now = Date.now();
      if (!slot._lastDragSocialAt || now - slot._lastDragSocialAt > 350) {
        slot._lastDragSocialAt = now;
        socialCheckAround(slot, { margin: SOCIAL_MARGIN, cooldown: 3000 });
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
      if (moved && slot._followAssigned) ensureDragFollowers(slot);
      slot.drag = null;
      for (const other of slots.values()) {
        if (
          other !== slot &&
          other.follow &&
          other.follow.leaderId === slot.id &&
          !other.agentMove
        ) {
          clearFollowStart(other);
          other.follow = null;
        }
      }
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
        socialCheckAround(slot, { margin: SOCIAL_MARGIN });
      }
      return moved;
    });
    ipcMain.handle("pet:click", (event) => {
      const slot = slotForSender(event.sender);
      if (!slot) return "";
      const next = slot.currentState === "idle" ? "jumping" : "waving";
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
    slot.follow = null;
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
      socialCheckAround(slot, { margin: SOCIAL_MARGIN });
      return true;
    }
    const seed = slot.motionSeed || stableHash(slot.id);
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
      // 主 agent / 虚拟光标移动也带独立相位的弧线摆动，避免看起来像机械直线。
      wobblePhase: (seed % 628) / 100,
      wobbleAmp: Math.min(16, Math.max(4, dist * 0.04)),
      perpX: dist > 0.001 ? -dy / dist : 0,
      perpY: dist > 0.001 ? dx / dist : 0,
    };
    slot.agentMove = move;
    const dirFor = (remainX, remainY) =>
      movementDirFor(remainX, remainY, move.dir || "running");
    const verticalTrip =
      Math.abs(move.toY - move.fromY) > Math.abs(move.toX - move.fromX) &&
      Math.abs(move.toY - move.fromY) > 0.5;
    const tripDirY = move.toY < move.fromY ? -1 : 1;
    const tripHopAmp = Math.min(
      22,
      Math.max(6, Math.abs(move.toY - move.fromY) * 0.06),
    );
    const tick = () => {
      if (slot.agentMove !== move || !win || win.isDestroyed()) return;
      const t = Math.min(1, (Date.now() - move.start) / move.duration);
      const e = t < 0.5 ? 2 * t * t : 1 - (-2 * t + 2) ** 2 / 2;
      let cx = Math.round(move.fromX + (move.toX - move.fromX) * e);
      let cy = Math.round(move.fromY + (move.toY - move.fromY) * e);
      if (dist > 24 && t > 0 && t < 1) {
        const lateral =
          Math.sin(Math.PI * t) *
          Math.sin(Math.PI * 2 * t + move.wobblePhase) *
          move.wobbleAmp;
        cx = Math.round(
          clamp(cx + move.perpX * lateral, db.x, Math.max(db.x, db.x + db.width - w)),
        );
        cy = Math.round(
          clamp(cy + move.perpY * lateral, db.y, Math.max(db.y, db.y + db.height - h)),
        );
      }
      if (verticalTrip && t < 1) {
        cy = Math.round(
          move.fromY +
            (move.toY - move.fromY) * e +
            tripDirY * tripHopAmp * Math.sin(Math.PI * t),
        );
      }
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
      socialCheckAround(slot, { margin: SOCIAL_MARGIN });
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
