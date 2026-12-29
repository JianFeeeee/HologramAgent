// ha-conn.js —— GUI 对 csrc/libha_conn.so 的 FFI 绑定（koffi）。
//
// 客户端连接协议（WS 握手/掩码/分片/控制帧/心跳/超时）全部由 C 连接核完成，
// 本文件只做宿主职责：TCP/TLS 建连、把收到的字节喂给 C 核、把 C 核出站字节
// 写回套接字、把 C 核事件转成 Node 回调。协议实现不在 JS 里重写一份。

const path = require("path");
const fs = require("fs");

const MODE_WS = 1;
const MODE_SSE = 2;

const EV_STATE = 1;
const EV_OPEN = 2;
const EV_TEXT = 3;
const EV_BINARY = 4;
const EV_PING = 5;
const EV_PONG = 6;
const EV_CLOSE = 7;
const EV_ERROR = 8;
const EV_RECONNECT_DUE = 9;
const EV_SSE = 10;
const EV_SSE_RETRY = 11;

const STATE_CLOSED = 3;
const STATE_RECONNECTING = 4;

const POLL_EVENT = 1;
const POLL_MORE = -1;
const POLL_BAD = -2;

let cachedCore = null;

function libFileName() {
  if (process.platform === "win32") return "ha_conn.dll";
  if (process.platform === "darwin") return "libha_conn.dylib";
  return "libha_conn.so";
}

function libraryCandidates() {
  const name = libFileName();
  const out = [];
  if (process.env.HA_CONN_LIB) out.push(process.env.HA_CONN_LIB);
  if (typeof process.resourcesPath === "string" && process.resourcesPath) {
    out.push(path.join(process.resourcesPath, "app", name));
    out.push(path.join(process.resourcesPath, "app", "native", name));
    out.push(path.join(process.resourcesPath, "lib", name));
  }
  out.push(path.join(__dirname, name));
  out.push(path.join(__dirname, "native", name));
  out.push(path.resolve(__dirname, "../../csrc/build", name));
  out.push("/usr/lib/hologram/libha_conn.so");
  out.push("/usr/lib64/hologram/libha_conn.so");
  out.push("/usr/local/lib/libha_conn.so");
  return out;
}

function loadCore() {
  if (cachedCore) return cachedCore;
  let koffi;
  try {
    koffi = require("koffi");
  } catch (e) {
    throw new Error(
      "ha_conn: koffi is required for the shared C connection core: " +
        e.message,
    );
  }
  let libPath = "";
  try {
    libPath = path.join(__dirname, libFileName());
    if (!fs.existsSync(libPath)) libPath = "";
  } catch (e) {
    libPath = "";
  }
  if (!libPath) {
    const found = libraryCandidates().find((p) => {
      try {
        return fs.existsSync(p);
      } catch (e) {
        return false;
      }
    });
    if (!found) {
      throw new Error(
        "ha_conn: shared library not found (set HA_CONN_LIB or build csrc): " +
          libraryCandidates().join(", "),
      );
    }
    libPath = found;
  }
  const lib = koffi.load(libPath);

  const Config = koffi.struct("ha_conn_config", {
    struct_size: "uint32_t",
    mode: "uint32_t",
    ping_interval_ms: "uint32_t",
    pong_timeout_ms: "uint32_t",
    handshake_timeout_ms: "uint32_t",
    reconnect_enabled: "uint32_t",
    reconnect_base_ms: "uint32_t",
    reconnect_max_ms: "uint32_t",
    max_message_size: "uint32_t",
    random_seed: koffi.array("uint8_t", 16),
  });
  const Event = koffi.struct("ha_conn_event", {
    type: "uint32_t",
    sub_type: "uint32_t",
    opcode: "uint32_t",
    flags: "uint32_t",
    value: "uint64_t",
    payload_len: "size_t",
  });

  const fns = {
    create: lib.func("void *ha_conn_create(const ha_conn_config *cfg)"),
    destroy: lib.func("void ha_conn_destroy(void *conn)"),
    configInit: lib.func(
      "void ha_conn_config_init(_Out_ ha_conn_config *cfg, uint32_t mode)",
    ),
    state: lib.func("uint32_t ha_conn_state(const void *conn)"),
    wsBegin: lib.func(
      "int ha_conn_ws_begin_client(void *conn, uint64_t now_ms, const char *host, const char *path, const char *extra_headers)",
    ),
    sseBegin: lib.func("int ha_conn_sse_begin(void *conn, uint64_t now_ms)"),
    feed: lib.func(
      "int ha_conn_feed(void *conn, uint64_t now_ms, const void *data, size_t len)",
    ),
    tick: lib.func("int ha_conn_tick(void *conn, uint64_t now_ms)"),
    markClosed: lib.func(
      "int ha_conn_mark_closed(void *conn, uint64_t now_ms, uint32_t reason)",
    ),
    setReconnectWanted: lib.func(
      "int ha_conn_set_reconnect_wanted(void *conn, int wanted)",
    ),
    nextDeadline: lib.func(
      "uint64_t ha_conn_next_deadline(const void *conn, uint64_t now_ms)",
    ),
    outSize: lib.func("size_t ha_conn_out_size(const void *conn)"),
    outRead: lib.func(
      "size_t ha_conn_out_read(void *conn, void *dst, size_t cap)",
    ),
    sendText: lib.func(
      "int ha_conn_ws_send_text(void *conn, const void *data, size_t len)",
    ),
    sendBinary: lib.func(
      "int ha_conn_ws_send_binary(void *conn, const void *data, size_t len)",
    ),
    sendPing: lib.func(
      "int ha_conn_ws_send_ping(void *conn, const void *data, size_t len)",
    ),
    sendPong: lib.func(
      "int ha_conn_ws_send_pong(void *conn, const void *data, size_t len)",
    ),
    sendClose: lib.func(
      "int ha_conn_ws_send_close(void *conn, uint16_t code, const char *reason)",
    ),
    nextEvent: lib.func(
      "int ha_conn_next_event(void *conn, _Out_ ha_conn_event *ev, void *payload, size_t payload_cap, _Out_ size_t *payload_len)",
    ),
    lastEventId: lib.func(
      "size_t ha_conn_last_event_id(const void *conn, char *dst, size_t cap)",
    ),
  };

  cachedCore = { koffi, libPath, Config, Event, fns };
  return cachedCore;
}

function nowMs() {
  return Number(process.hrtime.bigint() / 1000000n);
}

function makeConfig(core, mode, options) {
  const o = options || {};
  const cfg = {};
  core.fns.configInit(cfg, mode);
  if (typeof o.pingIntervalMs === "number") {
    cfg.ping_interval_ms = o.pingIntervalMs >>> 0;
  }
  if (typeof o.pongTimeoutMs === "number") {
    cfg.pong_timeout_ms = o.pongTimeoutMs >>> 0;
  }
  if (typeof o.handshakeTimeoutMs === "number") {
    cfg.handshake_timeout_ms = o.handshakeTimeoutMs >>> 0;
  }
  if (typeof o.reconnectEnabled === "boolean") {
    cfg.reconnect_enabled = o.reconnectEnabled ? 1 : 0;
  }
  if (typeof o.reconnectBaseMs === "number") {
    cfg.reconnect_base_ms = o.reconnectBaseMs >>> 0;
  }
  if (typeof o.reconnectMaxMs === "number") {
    cfg.reconnect_max_ms = o.reconnectMaxMs >>> 0;
  }
  if (typeof o.maxMessageSize === "number") {
    cfg.max_message_size = o.maxMessageSize >>> 0;
  }
  return cfg;
}

function createConn(core, mode, options) {
  const cfg = makeConfig(core, mode, options);
  const conn = core.fns.create(cfg);
  if (!conn) {
    throw new Error("ha_conn: ha_conn_create failed (invalid config)");
  }
  return conn;
}

// 拉空 C 事件队列并交给 onEvent(ev, payload)。返回所有事件处理完后的状态。
function drainEvents(core, conn, onEvent) {
  const f = core.fns;
  for (;;) {
    const ev = {};
    const plen = [0];
    let cap = 4096;
    let payload = Buffer.allocUnsafe(cap);
    let rc = Number(f.nextEvent(conn, ev, payload, cap, plen));
    if (rc === POLL_MORE) {
      const need = Number(plen[0]);
      if (!Number.isFinite(need) || need < 0 || need > 64 * 1024 * 1024) {
        return POLL_BAD;
      }
      cap = Math.max(need, 1);
      payload = Buffer.allocUnsafe(cap);
      rc = Number(f.nextEvent(conn, ev, payload, cap, plen));
    }
    if (rc === 0) break;
    if (rc !== POLL_EVENT) return rc;
    const len = Number(plen[0]);
    const data = Buffer.from(payload.subarray(0, len));
    onEvent(ev, data);
  }
  return 0;
}

function pumpOut(core, conn, writeBytes) {
  const f = core.fns;
  for (;;) {
    const n = Number(f.outSize(conn));
    if (!n) break;
    const cap = Math.min(n, 64 * 1024);
    const buf = Buffer.allocUnsafe(cap);
    const got = Number(f.outRead(conn, buf, cap));
    if (!got) break;
    writeBytes(buf.subarray(0, got));
  }
}

// 建立一条由 C 连接核管理的客户端 WebSocket。
// 传输层由 Node net/tls 提供，协议/心跳/超时由 C 核负责。
function connectWS(options) {
  const core = loadCore();
  const opts = options || {};
  const isTLS = !!opts.isTLS;
  let net;
  let tls;
  if (isTLS) {
    tls = require("tls");
  } else {
    net = require("net");
  }

  return new Promise((resolve, reject) => {
    let conn;
    try {
      conn = createConn(core, MODE_WS, {
        pingIntervalMs:
          typeof opts.pingIntervalMs === "number" ? opts.pingIntervalMs : 30000,
        pongTimeoutMs:
          typeof opts.pongTimeoutMs === "number" ? opts.pongTimeoutMs : 45000,
        handshakeTimeoutMs:
          typeof opts.handshakeTimeoutMs === "number"
            ? opts.handshakeTimeoutMs
            : 10000,
        reconnectEnabled: false,
        maxMessageSize:
          typeof opts.maxMessageSize === "number"
            ? opts.maxMessageSize
            : 8 * 1024 * 1024,
      });
      core.fns.setReconnectWanted(conn, 0);
    } catch (e) {
      reject(e);
      return;
    }

    let sock;
    try {
      sock = isTLS
        ? tls.connect({
            host: opts.host,
            port: opts.port,
            rejectUnauthorized: false,
          })
        : net.createConnection({ host: opts.host, port: opts.port });
    } catch (e) {
      core.fns.destroy(conn);
      reject(e);
      return;
    }

    let started = false;
    let opened = false;
    let finished = false;
    let closedNotified = false;
    let tickTimer = null;
    let forceCloseTimer = null;
    let lastError = null;
    let peerClosed = false;
    let closeAfterDrain = false;

    function clearTimers() {
      if (tickTimer) {
        clearTimeout(tickTimer);
        tickTimer = null;
      }
    }

    function scheduleTick() {
      clearTimers();
      if (finished || !conn) return;
      let d = 0;
      try {
        d = Number(core.fns.nextDeadline(conn, nowMs()));
      } catch (e) {
        d = 0;
      }
      if (!d || !Number.isFinite(d) || d <= 0) return;
      tickTimer = setTimeout(
        () => {
          tickTimer = null;
          if (finished || !conn) return;
          try {
            core.fns.tick(conn, nowMs());
          } catch (e) {}
          drainAndDispatch();
          pump();
          scheduleTick();
        },
        Math.max(1, Math.min(d, 0x7fffffff)),
      );
    }

    function resultApi() {
      function sendText(text) {
        if (finished || !conn) throw new Error("device websocket is closed");
        const buf = Buffer.isBuffer(text)
          ? text
          : Buffer.from(String(text), "utf8");
        const rc = Number(core.fns.sendText(conn, buf, buf.length));
        if (rc < 0) throw new Error("ha_conn_ws_send_text failed: " + rc);
        pump();
      }
      function sendBinary(buf) {
        if (finished || !conn) throw new Error("device websocket is closed");
        const b = Buffer.isBuffer(buf) ? buf : Buffer.from(buf);
        const rc = Number(core.fns.sendBinary(conn, b, b.length));
        if (rc < 0) throw new Error("ha_conn_ws_send_binary failed: " + rc);
        pump();
      }
      function close() {
        if (finished) return;
        if (conn) {
          try {
            core.fns.setReconnectWanted(conn, 0);
            core.fns.sendClose(conn, 1000, "");
            pump();
          } catch (e) {}
        }
        notifyClosed(null, true);
      }
      const rawSock = {
        __haManaged: true,
        get destroyed() {
          return finished || !sock || sock.destroyed;
        },
        sendText: sendText,
        sendBinary: sendBinary,
        destroy: close,
      };
      return {
        send: (obj) =>
          sendText(typeof obj === "string" ? obj : JSON.stringify(obj)),
        sendText: sendText,
        sendBinary: sendBinary,
        __sock: rawSock,
        close: close,
      };
    }
    let api = null;

    function pump() {
      if (finished || !conn) return;
      if (!sock || sock.destroyed) return;
      try {
        pumpOut(core, conn, (bytes) => {
          if (!sock || sock.destroyed) return;
          sock.write(bytes);
        });
      } catch (e) {
        lastError = e;
      }
    }

    function notifyClosed(err, immediateDestroy) {
      if (closedNotified) return;
      closedNotified = true;
      const wasOpened = opened;
      finished = true;
      clearTimers();
      if (forceCloseTimer) {
        clearTimeout(forceCloseTimer);
        forceCloseTimer = null;
      }
      if (conn) {
        try {
          core.fns.setReconnectWanted(conn, 0);
          core.fns.destroy(conn);
        } catch (e) {}
        conn = null;
      }
      if (sock) {
        try {
          if (immediateDestroy) sock.destroy();
          else if (!sock.destroyed) {
            sock.end();
            forceCloseTimer = setTimeout(() => {
              try {
                if (sock && !sock.destroyed) sock.destroy();
              } catch (e) {}
            }, 500);
            if (forceCloseTimer.unref) forceCloseTimer.unref();
          }
        } catch (e) {}
      }
      if (!wasOpened) {
        reject(
          err || lastError || new Error("device websocket closed before open"),
        );
      } else if (typeof opts.onClose === "function") {
        try {
          opts.onClose(err || null);
        } catch (e) {}
      }
    }

    function failConnect(message) {
      lastError = lastError || new Error(message);
      notifyClosed(lastError, true);
    }

    function drainAndDispatch() {
      if (!conn) return;
      let rc = 0;
      try {
        rc = drainEvents(core, conn, (ev, payload) => {
          const t = Number(ev.type);
          if (t === EV_OPEN) {
            if (!opened) {
              opened = true;
              api = resultApi();
              try {
                core.fns.tick(conn, nowMs());
              } catch (e) {}
              pump();
              resolve(api);
            }
          } else if (t === EV_TEXT) {
            if (typeof opts.onText === "function") {
              try {
                opts.onText(payload.toString("utf8"));
              } catch (e) {}
            }
          } else if (t === EV_BINARY) {
            if (typeof opts.onBinary === "function") {
              try {
                opts.onBinary(payload);
              } catch (e) {}
            }
          } else if (t === EV_ERROR) {
            const code = Number(ev.value);
            lastError = new Error("ha_conn error " + code);
            if (opened) closeAfterDrain = true;
            else failConnect(lastError.message);
          } else if (t === EV_CLOSE) {
            peerClosed = true;
          } else if (t === EV_RECONNECT_DUE) {
            closeAfterDrain = true;
          } else if (t === EV_STATE) {
            const st = Number(ev.value);
            if (st === STATE_CLOSED) {
              if (opened) closeAfterDrain = true;
              else failConnect("connection closed before open");
            } else if (st === STATE_RECONNECTING) {
              if (opened) closeAfterDrain = true;
              else failConnect("connection rejected");
            }
          }
        });
      } catch (e) {
        lastError = e;
        closeAfterDrain = true;
      }
      if (rc === POLL_BAD) {
        lastError = new Error("ha_conn event poll failed");
        closeAfterDrain = true;
      }
      if (finished || !conn) return;
      if (closeAfterDrain || peerClosed) {
        pump();
        if (peerClosed && sock && !sock.destroyed) {
          try {
            sock.end();
          } catch (e) {}
        }
        notifyClosed(lastError || null, !peerClosed && !!lastError);
      }
    }

    function onSocketReady() {
      if (finished) return;
      if (started) return;
      started = true;
      try {
        if (opts.extraHeaders) {
          if (!/\r\n$/.test(opts.extraHeaders)) {
            throw new Error("extraHeaders must end with CRLF");
          }
        }
        const rc = Number(
          core.fns.wsBegin(
            conn,
            nowMs(),
            opts.host + ":" + opts.port,
            opts.path,
            opts.extraHeaders || null,
          ),
        );
        if (rc < 0) {
          failConnect("ha_conn_ws_begin_client failed: " + rc);
          return;
        }
      } catch (e) {
        failConnect(e.message);
        return;
      }
      pump();
      scheduleTick();
    }

    sock.on(isTLS ? "secureConnect" : "connect", onSocketReady);
    sock.on("data", (chunk) => {
      if (finished || !conn) return;
      if (started) {
        try {
          const rc = Number(core.fns.feed(conn, nowMs(), chunk, chunk.length));
          if (rc < 0 && !lastError) {
            lastError = new Error("ha_conn_feed failed: " + rc);
          }
        } catch (e) {
          lastError = e;
        }
        drainAndDispatch();
        pump();
        scheduleTick();
      }
    });
    sock.on("error", (e) => {
      if (finished) return;
      lastError = e;
      if (!opened) {
        notifyClosed(e, true);
        return;
      }
      if (conn) {
        try {
          core.fns.markClosed(conn, nowMs(), 0);
        } catch (e2) {}
        drainAndDispatch();
      }
      if (!finished) notifyClosed(e, true);
    });
    sock.on("close", () => {
      if (finished) return;
      if (conn) {
        try {
          core.fns.markClosed(conn, nowMs(), 0);
        } catch (e) {}
        drainAndDispatch();
      }
      if (!finished) notifyClosed(lastError || null, true);
    });
    sock.on("end", () => {
      if (finished) return;
      if (conn) {
        try {
          core.fns.markClosed(conn, nowMs(), 0);
        } catch (e) {}
        drainAndDispatch();
      }
      if (!finished) notifyClosed(lastError || null, false);
    });
  });
}

module.exports = {
  loadCore,
  connectWS,
  libraryCandidates,
  nowMs,
};
