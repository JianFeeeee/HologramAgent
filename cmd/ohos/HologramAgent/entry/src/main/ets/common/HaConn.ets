import { socket } from '@kit.NetworkKit';
import haConn from 'libha_conn.so';

export interface WsUrlParts {
  host: string;
  port: number;
  path: string;
  isTLS: boolean;
  hostHeader: string;
}

export function parseWsUrl(url: string): WsUrlParts {
  let rest = url;
  let isTLS = false;
  if (rest.startsWith('wss://')) {
    isTLS = true;
    rest = rest.substring(6);
  } else if (rest.startsWith('ws://')) {
    rest = rest.substring(5);
  } else {
    throw new Error('unsupported websocket url');
  }
  let slash = rest.indexOf('/');
  let authority = slash >= 0 ? rest.substring(0, slash) : rest;
  let path = slash >= 0 ? rest.substring(slash) : '/';
  let host = '';
  let port = isTLS ? 443 : 80;
  if (authority.startsWith('[')) {
    let close = authority.indexOf(']');
    if (close < 0) {
      throw new Error('invalid websocket host');
    }
    host = authority.substring(1, close);
    if (close + 1 < authority.length && authority.charAt(close + 1) === ':') {
      port = Number(authority.substring(close + 2));
    }
  } else {
    let colon = authority.lastIndexOf(':');
    if (colon >= 0) {
      host = authority.substring(0, colon);
      port = Number(authority.substring(colon + 1));
    } else {
      host = authority;
    }
  }
  if (host.length === 0 || port <= 0 || port > 65535) {
    throw new Error('invalid websocket address');
  }
  const hostHeader = host.indexOf(':') >= 0
    ? '[' + host + ']:' + String(port)
    : host + ':' + String(port);
  return { host: host, port: port, path: path, isTLS: isTLS, hostHeader: hostHeader };
}

export function decodeUtf8Bytes(bytes: Uint8Array): string {
  let out = '';
  let i = 0;
  const n = bytes.length;
  while (i < n) {
    let b0 = bytes[i];
    if (b0 < 0x80) {
      out += String.fromCharCode(b0);
      i += 1;
    } else if (b0 >= 0xC2 && b0 <= 0xDF && i + 1 < n) {
      let b1 = bytes[i + 1];
      out += String.fromCharCode(((b0 & 0x1F) << 6) | (b1 & 0x3F));
      i += 2;
    } else if (b0 >= 0xE0 && b0 <= 0xEF && i + 2 < n) {
      let b1 = bytes[i + 1];
      let b2 = bytes[i + 2];
      out += String.fromCharCode(((b0 & 0x0F) << 12) | ((b1 & 0x3F) << 6) | (b2 & 0x3F));
      i += 3;
    } else if (b0 >= 0xF0 && b0 <= 0xF4 && i + 3 < n) {
      let b1 = bytes[i + 1];
      let b2 = bytes[i + 2];
      let b3 = bytes[i + 3];
      let cp = ((b0 & 0x07) << 18) | ((b1 & 0x3F) << 12) | ((b2 & 0x3F) << 6) | (b3 & 0x3F);
      cp -= 0x10000;
      out += String.fromCharCode(0xD800 + (cp >> 10), 0xDC00 + (cp & 0x3FF));
      i += 4;
    } else {
      i += 1;
    }
  }
  return out;
}

function toError(e: Object | null): Error {
  if (e instanceof Error) {
    return e;
  }
  return new Error(String(e));
}

/**
 * Device transport WebSocket built on the shared csrc C connection core.
 * The ArkTS layer only owns raw TCP/TLS I/O and timer scheduling;
 * framing, ping/pong, handshake construction and header parsing stay in C.
 */
export class HaWsConnection {
  private handle: Object | null = null;
  private tcp: socket.TCPSocket | null = null;
  private tls: socket.TLSSocket | null = null;
  private opened: boolean = false;
  private finished: boolean = false;
  private manualClose: boolean = false;
  private tickTimer: number = -1;
  private writeChain: Promise<void> = Promise.resolve();
  private onText: ((text: string) => void) | null = null;
  private onClose: ((err: Error | null) => void) | null = null;
  private connectResolve: (() => void) | null = null;
  private connectReject: ((err: Error) => void) | null = null;
  private lastError: Error | null = null;
  private closeAfterDrain: boolean = false;

  connect(url: string, extraHeaders: string,
    onText: (text: string) => void,
    onClose: (err: Error | null) => void): Promise<void> {
    this.onText = onText;
    this.onClose = onClose;
    let parts: WsUrlParts;
    try {
      parts = parseWsUrl(url);
    } catch (e) {
      return Promise.reject(toError(e as Object));
    }
    this.handle = haConn.create(haConn.MODE_WS, {
      pingIntervalMs: 0,
      pongTimeoutMs: 45000,
      handshakeTimeoutMs: 10000,
      reconnectEnabled: false,
      maxMessageSize: 8 * 1024 * 1024
    });
    haConn.setReconnectWanted(this.handle, 0);
    return new Promise<void>((resolve, reject) => {
      this.connectResolve = resolve;
      this.connectReject = reject;
      this.startConnect(parts, extraHeaders).catch((e: Error) => {
        this.finish(toError(e as Object));
      });
    });
  }

  private async startConnect(parts: WsUrlParts, extraHeaders: string): Promise<void> {
    const address: socket.NetAddress = {
      address: parts.host,
      port: parts.port,
      family: parts.host.indexOf(':') >= 0 ? 2 : 1
    };
    if (parts.isTLS) {
      const tls = socket.constructTLSSocketInstance();
      this.tls = tls;
      tls.on('message', (info: socket.SocketMessageInfo) => {
        this.onSocketData(info.message);
      });
      tls.on('close', () => {
        this.onSocketClosed(null);
      });
      tls.on('error', (err: Error) => {
        this.onSocketClosed(toError(err as Object));
      });
      await tls.connect({
        address: address,
        secureOptions: {
          protocols: [socket.Protocol.TLSv12, socket.Protocol.TLSv13]
        },
        timeout: 10000
      });
    } else {
      const tcp = socket.constructTCPSocketInstance();
      this.tcp = tcp;
      tcp.on('message', (info: socket.SocketMessageInfo) => {
        this.onSocketData(info.message);
      });
      tcp.on('close', () => {
        this.onSocketClosed(null);
      });
      tcp.on('error', (err: Error) => {
        this.onSocketClosed(toError(err as Object));
      });
      await tcp.connect({
        address: address,
        timeout: 10000
      });
    }
    if (this.finished || this.handle === null) {
      return;
    }
    const rc = haConn.wsBegin(this.handle, Date.now(), parts.hostHeader, parts.path, extraHeaders);
    if (rc < 0) {
      throw new Error('ha_conn_ws_begin_client failed: ' + String(rc));
    }
    this.pump();
    this.scheduleTick();
  }

  private onSocketData(data: ArrayBuffer): void {
    if (this.finished || this.handle === null) {
      return;
    }
    let rc = 0;
    try {
      rc = haConn.feed(this.handle, Date.now(), data);
    } catch (e) {
      this.finish(toError(e as Object));
      return;
    }
    if (rc < 0) {
      this.lastError = new Error('ha_conn_feed failed: ' + String(rc));
      this.closeAfterDrain = true;
    }
    this.drainAndDispatch();
    if (this.finished) {
      return;
    }
    this.pump();
    this.scheduleTick();
  }

  private drainAndDispatch(): void {
    if (this.handle === null) {
      return;
    }
    for (;;) {
      const ev = haConn.nextEvent(this.handle);
      if (ev === null) {
        break;
      }
      if (ev.type === haConn.EV_OPEN) {
        this.opened = true;
        const resolve = this.connectResolve;
        this.connectResolve = null;
        this.connectReject = null;
        if (resolve !== null) {
          resolve();
        }
      } else if (ev.type === haConn.EV_TEXT) {
        if (this.onText !== null) {
          const bytes = new Uint8Array(ev.payload);
          this.onText(decodeUtf8Bytes(bytes));
        }
      } else if (ev.type === haConn.EV_ERROR) {
        this.lastError = new Error('connection error code ' + String(ev.flags));
      } else if (ev.type === haConn.EV_STATE) {
        if (ev.value === haConn.STATE_CLOSED || ev.value === haConn.STATE_RECONNECTING) {
          this.closeAfterDrain = true;
        }
      } else if (ev.type === haConn.EV_CLOSE || ev.type === haConn.EV_RECONNECT_DUE) {
        this.closeAfterDrain = true;
      }
    }
    if (!this.finished && this.closeAfterDrain) {
      this.pump();
      this.finish(this.lastError !== null ? this.lastError : new Error('device websocket closed'));
    }
  }

  private onSocketClosed(err: Error | null): void {
    if (this.finished || this.manualClose) {
      return;
    }
    this.lastError = err;
    this.finish(err);
  }

  private pump(): void {
    if (this.finished || this.handle === null) {
      return;
    }
    let chunks: ArrayBuffer[] = [];
    for (;;) {
      const n = haConn.outSize(this.handle);
      if (n <= 0) {
        break;
      }
      const cap = n > 65536 ? 65536 : n;
      const buf = haConn.outRead(this.handle, cap);
      if (buf.byteLength === 0) {
        break;
      }
      chunks.push(buf);
    }
    for (let i = 0; i < chunks.length; i++) {
      const chunk = chunks[i];
      this.writeChain = this.writeChain.then(() => {
        if (this.finished) {
          return;
        }
        return this.sendSocketBytes(chunk);
      }).catch((e: Error) => {
        if (!this.finished) {
          this.finish(toError(e as Object));
        }
      });
    }
  }

  private sendSocketBytes(data: ArrayBuffer): Promise<void> {
    if (this.tls !== null) {
      return this.tls.send(data);
    }
    if (this.tcp !== null) {
      return this.tcp.send({ data: data });
    }
    return Promise.reject(new Error('socket not open'));
  }

  sendText(text: string): Promise<void> {
    if (this.finished || this.handle === null) {
      return Promise.reject(new Error('websocket closed'));
    }
    const rc = haConn.sendText(this.handle, text);
    if (rc < 0) {
      return Promise.reject(new Error('ha_conn_ws_send_text failed: ' + String(rc)));
    }
    this.pump();
    return Promise.resolve();
  }

  sendBinary(data: ArrayBuffer): Promise<void> {
    if (this.finished || this.handle === null) {
      return Promise.reject(new Error('websocket closed'));
    }
    const rc = haConn.sendBinary(this.handle, data);
    if (rc < 0) {
      return Promise.reject(new Error('ha_conn_ws_send_binary failed: ' + String(rc)));
    }
    this.pump();
    return Promise.resolve();
  }

  close(): Promise<void> {
    this.manualClose = true;
    if (!this.finished && this.handle !== null) {
      try {
        haConn.setReconnectWanted(this.handle, 0);
        haConn.sendClose(this.handle, 1000, '');
        this.pump();
      } catch (e) {
      }
    }
    this.finish(null);
    return Promise.resolve();
  }

  private scheduleTick(): void {
    if (this.finished || this.handle === null) {
      return;
    }
    if (this.tickTimer !== -1) {
      clearTimeout(this.tickTimer);
      this.tickTimer = -1;
    }
    const nowMs = Date.now();
    const deadline = haConn.nextDeadline(this.handle, nowMs);
    // nextDeadline 返回相对毫秒数；误当绝对时间戳会算出负数，
    // 被 Math.max(1, ...) 夹成 1ms 空转。
    const delay = deadline <= 0 ? 1000 : Math.max(1, Math.min(1000, deadline));
    this.tickTimer = setTimeout(() => {
      this.tickTimer = -1;
      this.onTick();
    }, delay);
  }

  private onTick(): void {
    if (this.finished || this.handle === null) {
      return;
    }
    try {
      const rc = haConn.tick(this.handle, Date.now());
      if (rc < 0) {
        this.lastError = new Error('ha_conn_tick failed: ' + String(rc));
        this.closeAfterDrain = true;
      }
    } catch (e) {
      this.finish(toError(e as Object));
      return;
    }
    this.drainAndDispatch();
    if (this.finished) {
      return;
    }
    this.pump();
    this.scheduleTick();
  }

  private finish(err: Error | null): void {
    if (this.finished) {
      return;
    }
    this.finished = true;
    if (this.tickTimer !== -1) {
      clearTimeout(this.tickTimer);
      this.tickTimer = -1;
    }
    const wasOpened = this.opened;
    this.opened = false;
    if (this.handle !== null) {
      try {
        haConn.setReconnectWanted(this.handle, 0);
      } catch (e) {
      }
      try {
        haConn.destroy(this.handle);
      } catch (e) {
      }
      this.handle = null;
    }
    this.closeSocket();
    const resolve = this.connectResolve;
    const reject = this.connectReject;
    this.connectResolve = null;
    this.connectReject = null;
    if (!wasOpened) {
      if (reject !== null) {
        reject(err !== null ? err : new Error('device websocket closed'));
      }
      return;
    }
    if (this.onClose !== null) {
      this.onClose(err);
    }
  }

  private closeSocket(): void {
    if (this.tls !== null) {
      const tls = this.tls;
      this.tls = null;
      try {
        tls.off('message');
        tls.off('close');
        tls.off('error');
      } catch (e) {
      }
      tls.close().catch(() => {
      });
    }
    if (this.tcp !== null) {
      const tcp = this.tcp;
      this.tcp = null;
      try {
        tcp.off('message');
        tcp.off('close');
        tcp.off('error');
      } catch (e) {
      }
      tcp.close().catch(() => {
      });
    }
  }
}
