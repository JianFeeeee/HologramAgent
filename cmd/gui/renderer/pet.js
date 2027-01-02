// 桌宠透明窗口渲染器：按 PetDex 状态帧表绘制单张图集。
(() => {
  var canvas = document.getElementById("pet");
  var fallback = document.getElementById("fallback");
  var ctx = canvas.getContext("2d");
  var payload = null;
  var model = null;
  var img = null;
  var stateMap = {};
  var currentState = "idle";
  var visualState = "idle";
  var dragAnimState = "";
  var playbackSpeed = 0.6;
  var stateStarted = 0;
  var lastFrameKey = "";
  var dragging = false;
  var dragStart = null;
  var dragMoved = false;
  var dragStartAt = 0;
  var dragTilt = 0;
  var dragTiltTarget = 0;
  var lastScreenX = 0;
  var pendingMove = null;
  var moveRaf = 0;
  var TRANSIENT = { waving: true, jumping: true, failed: true };
  // 竖向移动没有独立图集行，复用 jumping 帧并叠加方向性弹跳：
  // jumping-up 向上跃、jumping-down 向下跃，避免竖向移动看起来只是平移。
  var VERTICAL_JUMP = { "jumping-up": -1, "jumping-down": 1 };
  var lastScreenY = 0;

  function normState(s) {
    if (VERTICAL_JUMP[s] !== undefined) return "jumping";
    return stateMap[s] ? s : "idle";
  }

  function jumpDirFor(s) {
    var dir = VERTICAL_JUMP[s];
    return dir === undefined ? 0 : dir;
  }

  function isKnownVisualState(s) {
    return VERTICAL_JUMP[s] !== undefined || !!stateMap[s];
  }

  function draw(now) {
    window.requestAnimationFrame(draw);
    if (!model || !img || !img.complete || !img.naturalWidth) return;
    var canonical = normState(visualState);
    var st = stateMap[canonical] || stateMap.idle;
    if (!st) return;
    var jumpDir = jumpDirFor(visualState);
    var elapsed = ((now || performance.now()) - stateStarted) * playbackSpeed;
    var total = st.durationMs || 1;
    var local = elapsed;
    var holdEnd = false;
    if (TRANSIENT[st.id] && !jumpDir) {
      if (local >= total) {
        local = total - 1;
        holdEnd = true;
      }
    } else {
      local = local % total;
    }
    var acc = 0;
    var frame = 0;
    for (var i = 0; i < st.frames; i++) {
      var d = st.frameDurationsMs[i] || 100;
      if (local < acc + d) {
        frame = i;
        break;
      }
      acc += d;
      frame = i;
    }
    if (holdEnd) frame = st.frames - 1;
    var jumpOffset = 0;
    if (jumpDir) {
      var jumpAmp = Math.max(4, Math.round(model.frameHeight * 0.06));
      var phase = Math.max(0, Math.min(1, local / total));
      jumpOffset = Math.round(
        jumpDir * jumpAmp * Math.sin(Math.PI * phase),
      );
    }
    var dragAngle = 0;
    var dragLift = 0;
    if (dragging) {
      dragTilt += (dragTiltTarget - dragTilt) * 0.24;
      // 被抓住时悬空轻摆：倾斜 + 轻微钟摆 + 离地阴影，明确区别于走路/跳跃。
      dragAngle =
        dragTilt +
        Math.sin(((now || performance.now()) - dragStartAt) * 0.012) * 0.055;
      dragLift = 4;
    } else {
      dragTilt = 0;
      dragTiltTarget = 0;
    }
    var key =
      st.id +
      ":" +
      frame +
      ":" +
      jumpOffset +
      (dragging ? ":" + Math.round(dragAngle * 1000) + ":" + dragLift : "") +
      ":" +
      model.frameWidth +
      "x" +
      model.frameHeight;
    if (key === lastFrameKey) return;
    lastFrameKey = key;
    ctx.clearRect(0, 0, canvas.width, canvas.height);
    ctx.imageSmoothingEnabled = false;
    if (dragging) {
      ctx.save();
      ctx.globalAlpha = 0.24;
      ctx.fillStyle = "#000000";
      ctx.beginPath();
      ctx.ellipse(
        model.frameWidth / 2,
        model.frameHeight - Math.max(6, model.frameHeight * 0.04),
        model.frameWidth * 0.28,
        Math.max(4, model.frameHeight * 0.028),
        0,
        0,
        Math.PI * 2,
      );
      ctx.fill();
      ctx.restore();
    }
    ctx.save();
    if (dragging) {
      ctx.translate(model.frameWidth / 2, model.frameHeight / 2 - dragLift);
      ctx.rotate(dragAngle);
      ctx.translate(-model.frameWidth / 2, -model.frameHeight / 2);
    }
    if (jumpOffset) ctx.translate(0, jumpOffset);
    ctx.drawImage(
      img,
      frame * model.frameWidth,
      st.row * model.frameHeight,
      model.frameWidth,
      model.frameHeight,
      0,
      0,
      model.frameWidth,
      model.frameHeight,
    );
    ctx.restore();
  }

  function syncVisualState() {
    var raw = dragging && dragAnimState ? dragAnimState : currentState;
    var next = isKnownVisualState(raw) ? raw : "idle";
    if (next === visualState) {
      if (!stateStarted) stateStarted = performance.now();
      return;
    }
    visualState = next;
    canvas.dataset.petState = next;
    stateStarted = performance.now();
    lastFrameKey = "";
  }

  function applyState(next) {
    if (!isKnownVisualState(next)) next = "idle";
    if (next === currentState) {
      syncVisualState();
      return;
    }
    currentState = next;
    // 拖动中主进程仍可能收到聊天状态更新；先记住，松手后再切回。
    if (!dragging) syncVisualState();
  }

  function setDragAnim(next) {
    if (next === dragAnimState) return;
    dragAnimState = next;
    if (dragging) syncVisualState();
  }

  function flushMove() {
    moveRaf = 0;
    if (!pendingMove || !dragging) return;
    window.petAPI.dragMove(pendingMove);
    pendingMove = null;
  }

  function onPointerDown(e) {
    if (e.button !== undefined && e.button !== 0) return;
    dragging = true;
    dragMoved = false;
    dragAnimState = "";
    dragStartAt = performance.now();
    dragTilt = 0;
    dragTiltTarget = 0;
    lastFrameKey = "";
    lastScreenX = e.screenX;
    lastScreenY = e.screenY;
    dragStart = {
      screenX: e.screenX,
      screenY: e.screenY,
      t: performance.now(),
    };
    try {
      canvas.setPointerCapture(e.pointerId);
    } catch (err) {}
    window.petAPI.dragStart({ screenX: e.screenX, screenY: e.screenY });
    canvas.classList.add("dragging");
    e.preventDefault();
  }

  function onPointerMove(e) {
    if (!dragging || !dragStart) return;
    if (!dragMoved) {
      var dx = e.screenX - dragStart.screenX;
      var dy = e.screenY - dragStart.screenY;
      if (dx * dx + dy * dy > 16) dragMoved = true;
    }
    if (dragMoved) {
      // 拖动时横向播放 running-left/right；竖向播放向上跳/向下跳，不再横移滑行。
      var moveDx = e.screenX - lastScreenX;
      var moveDy = e.screenY - lastScreenY;
      if (Math.abs(moveDy) > Math.abs(moveDx) && Math.abs(moveDy) > 0.5) {
        setDragAnim(moveDy < 0 ? "jumping-up" : "jumping-down");
        dragTiltTarget = Math.max(-0.14, Math.min(0.14, -moveDx * 0.02));
      } else if (moveDx < -0.5) {
        setDragAnim("running-left");
        dragTiltTarget = Math.max(0.02, Math.min(0.26, -moveDx * 0.035));
      } else if (moveDx > 0.5) {
        setDragAnim("running-right");
        dragTiltTarget = Math.max(-0.26, Math.min(-0.02, -moveDx * 0.035));
      } else if (!dragAnimState) {
        setDragAnim("running-right");
      }
      lastScreenX = e.screenX;
      lastScreenY = e.screenY;
      pendingMove = { screenX: e.screenX, screenY: e.screenY };
      if (!moveRaf) moveRaf = window.requestAnimationFrame(flushMove);
    }
  }

  async function finishDrag(e) {
    if (!dragging) return;
    dragging = false;
    dragAnimState = "";
    dragTilt = 0;
    dragTiltTarget = 0;
    lastFrameKey = "";
    canvas.classList.remove("dragging");
    syncVisualState();
    if (moveRaf) {
      window.cancelAnimationFrame(moveRaf);
      moveRaf = 0;
    }
    pendingMove = null;
    var start = dragStart;
    dragStart = null;
    try {
      canvas.releasePointerCapture(e.pointerId);
    } catch (err) {}
    await window.petAPI.dragEnd({ moved: dragMoved });
    if (!dragMoved && start && performance.now() - start.t < 500) {
      window.petAPI.click();
    }
    dragMoved = false;
  }

  async function boot() {
    payload = await window.petAPI.getData();
    if (!payload || !payload.model || !payload.spriteDataUrl) {
      canvas.style.display = "none";
      fallback.style.display = "block";
      return;
    }
    model = payload.model;
    if (payload.config && Number(payload.config.playbackSpeed) > 0) {
      playbackSpeed = Math.max(
        0.25,
        Math.min(2, Number(payload.config.playbackSpeed)),
      );
    }
    model.states.forEach((s) => {
      stateMap[s.id] = s;
    });
    canvas.dataset.petState = visualState;
    canvas.width = model.frameWidth;
    canvas.height = model.frameHeight;
    img = new Image();
    img.onload = () => {
      stateStarted = performance.now();
      lastFrameKey = "";
    };
    img.onerror = () => {
      canvas.style.display = "none";
      fallback.style.display = "block";
    };
    img.src = payload.spriteDataUrl;
    window.petAPI.onState((s) => {
      applyState(s);
    });
    window.requestAnimationFrame(draw);
  }

  canvas.addEventListener("pointerdown", onPointerDown);
  canvas.addEventListener("pointermove", onPointerMove);
  canvas.addEventListener("pointerup", finishDrag);
  canvas.addEventListener("pointercancel", finishDrag);
  canvas.addEventListener("contextmenu", (e) => {
    e.preventDefault();
    window.petAPI.menu();
  });
  canvas.addEventListener("dblclick", (e) => {
    e.preventDefault();
    window.petAPI.showMain();
  });
  window.addEventListener("dragstart", (e) => {
    e.preventDefault();
  });
  boot().catch(() => {
    canvas.style.display = "none";
    fallback.style.display = "block";
  });
})();
