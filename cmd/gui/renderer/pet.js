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
  var lastScreenX = 0;
  var pendingMove = null;
  var moveRaf = 0;
  var TRANSIENT = { waving: true, jumping: true, failed: true };

  function normState(s) {
    return stateMap[s] ? s : "idle";
  }

  function draw(now) {
    window.requestAnimationFrame(draw);
    if (!model || !img || !img.complete || !img.naturalWidth) return;
    var st = stateMap[normState(visualState)] || stateMap.idle;
    if (!st) return;
    var elapsed = ((now || performance.now()) - stateStarted) * playbackSpeed;
    var total = st.durationMs || 1;
    var local = elapsed;
    var holdEnd = false;
    if (TRANSIENT[st.id]) {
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
    var key =
      st.id + ":" + frame + ":" + model.frameWidth + "x" + model.frameHeight;
    if (key === lastFrameKey) return;
    lastFrameKey = key;
    ctx.clearRect(0, 0, canvas.width, canvas.height);
    ctx.imageSmoothingEnabled = false;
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
  }

  function syncVisualState() {
    var next =
      dragging && dragAnimState ? dragAnimState : normState(currentState);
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
    if (!stateMap[next]) next = "idle";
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
    lastScreenX = e.screenX;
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
      // 拖动时按移动方向播放 running-left / running-right，避免桌宠僵住。
      if (!dragAnimState) setDragAnim("running-right");
      var moveDx = e.screenX - lastScreenX;
      if (moveDx < -0.5) setDragAnim("running-left");
      else if (moveDx > 0.5) setDragAnim("running-right");
      lastScreenX = e.screenX;
      pendingMove = { screenX: e.screenX, screenY: e.screenY };
      if (!moveRaf) moveRaf = window.requestAnimationFrame(flushMove);
    }
  }

  async function finishDrag(e) {
    if (!dragging) return;
    dragging = false;
    dragAnimState = "";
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
