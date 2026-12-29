import { http } from '@kit.NetworkKit';
import { ConnectionConfig } from '../model/Model';
import haConn from 'libha_conn.so';
import { decodeUtf8Bytes } from './HaConn';

export interface SseEvent {
  event: string;
  data: string;
  id: string;
}

export type SseHandler = (ev: SseEvent) => void;
export type SseCloseHandler = () => void;
export type SseOpenHandler = () => void;

function parseSsePayload(payload: ArrayBuffer): SseEvent {
  const bytes = new Uint8Array(payload);
  const n = bytes.length;
  let p = 0;
  while (p < n && bytes[p] !== 0) {
    p++;
  }
  const id = decodeUtf8Bytes(bytes.slice(0, p));
  if (p < n) {
    p++;
  }
  const eventStart = p;
  while (p < n && bytes[p] !== 0) {
    p++;
  }
  const eventName = decodeUtf8Bytes(bytes.slice(eventStart, p));
  if (p < n) {
    p++;
  }
  const dataStart = p;
  while (p < n && bytes[p] !== 0) {
    p++;
  }
  const data = decodeUtf8Bytes(bytes.slice(dataStart, p));
  return { event: eventName, data: data, id: id };
}

export class SseClient {
  private httpRequest: http.HttpRequest | null = null;
  private handle: Object | null = null;
  private coreStarted: boolean = false;
  private pending: ArrayBuffer[] = [];
  private lastEventId: string = '';
  private closed: boolean = false;
  private opened: boolean = false;
  private onEvent: SseHandler | null = null;
  private onClose: SseCloseHandler | null = null;
  private onOpen: SseOpenHandler | null = null;

  setLastEventId(id: string): void {
    this.lastEventId = id;
  }

  getLastEventId(): string {
    return this.lastEventId;
  }

  async connect(conn: ConnectionConfig, path: string,
                onEvent: SseHandler, onClose: SseCloseHandler,
                onOpen: SseOpenHandler | null = null): Promise<void> {
    this.cleanupTransport();
    this.onEvent = onEvent;
    this.onClose = onClose;
    this.onOpen = onOpen;
    this.closed = false;
    this.opened = false;
    this.coreStarted = false;
    this.pending = [];

    this.handle = haConn.create(haConn.MODE_SSE, {
      pingIntervalMs: 0,
      pongTimeoutMs: 0,
      handshakeTimeoutMs: 15000,
      reconnectEnabled: false,
      maxMessageSize: 8 * 1024 * 1024
    });
    haConn.setReconnectWanted(this.handle, 0);

    const base: string = conn.url.replace(/\/+$/, '');
    const url: string = base + '/api/v1' + path;

    const headers: Record<string, string> = {
      'Accept': 'text/event-stream',
      'Cache-Control': 'no-store',
    };
    if (conn.apiKey.length > 0) {
      // 后端 validAPIKey 两种都认；有些反代只放行 Authorization，两个都带更稳
      headers['X-API-Key'] = conn.apiKey;
      headers['Authorization'] = 'Bearer ' + conn.apiKey;
    }
    if (this.lastEventId.length > 0) {
      headers['Last-Event-ID'] = this.lastEventId;
    }

    const req: http.HttpRequest = http.createHttp();
    this.httpRequest = req;

    req.on('headersReceive', (header: Object) => {
      if (this.closed) {
        return;
      }
      const ct: string = this.getHeaderValue(header, 'content-type');
      if (ct.indexOf('text/event-stream') >= 0) {
        this.startCore();
      } else {
        this.finish();
      }
    });

    req.on('dataReceive', (chunk: ArrayBuffer) => {
      if (this.closed) {
        return;
      }
      if (!this.coreStarted) {
        this.pending.push(chunk);
        return;
      }
      this.feedChunk(chunk);
    });

    req.on('dataEnd', () => {
      this.finish();
    });

    const options: http.HttpRequestOptions = {
      method: http.RequestMethod.GET,
      header: headers,
      expectDataType: http.HttpDataType.ARRAY_BUFFER,
      usingCache: false,
      readTimeout: 3600000,
      connectTimeout: 15000,
    };

    try {
      await req.requestInStream(url, options);
    } catch (e) {
      this.finish();
    }
  }

  private startCore(): void {
    if (this.closed || this.coreStarted || this.handle === null) {
      return;
    }
    const rc = haConn.sseBegin(this.handle, Date.now());
    if (rc < 0) {
      this.finish();
      return;
    }
    this.coreStarted = true;
    this.drainEvents();
    if (this.closed) {
      return;
    }
    const chunks = this.pending;
    this.pending = [];
    for (let i = 0; i < chunks.length; i++) {
      this.feedChunk(chunks[i]);
      if (this.closed) {
        return;
      }
    }
  }

  private feedChunk(chunk: ArrayBuffer): void {
    if (this.closed || this.handle === null || !this.coreStarted) {
      return;
    }
    const rc = haConn.feed(this.handle, Date.now(), chunk);
    if (rc < 0) {
      this.drainEvents();
      if (!this.closed) {
        this.finish();
      }
      return;
    }
    this.drainEvents();
  }

  private drainEvents(): void {
    if (this.handle === null) {
      return;
    }
    let shouldFinish = false;
    for (;;) {
      const ev = haConn.nextEvent(this.handle);
      if (ev === null) {
        break;
      }
      if (ev.type === haConn.EV_OPEN) {
        this.markOpened();
      } else if (ev.type === haConn.EV_SSE) {
        const parsed = parseSsePayload(ev.payload);
        if (parsed.id.length > 0) {
          this.lastEventId = parsed.id;
        }
        if (this.onEvent !== null) {
          this.onEvent(parsed);
        }
      } else if (ev.type === haConn.EV_ERROR) {
        shouldFinish = true;
      } else if (ev.type === haConn.EV_STATE) {
        if (ev.value === haConn.STATE_CLOSED || ev.value === haConn.STATE_RECONNECTING) {
          shouldFinish = true;
        }
      } else if (ev.type === haConn.EV_RECONNECT_DUE) {
        shouldFinish = true;
      }
    }
    if (shouldFinish && !this.closed) {
      this.finish();
    }
  }

  private getHeaderValue(header: Object, name: string): string {
    try {
      const rec: Record<string, string> = header as Record<string, string>;
      const lower: string = name.toLowerCase();
      const keys: string[] = Object.keys(rec);
      for (let i = 0; i < keys.length; i++) {
        if (keys[i].toLowerCase() === lower) {
          const val: string | undefined = rec[keys[i]];
          return val !== undefined ? val : '';
        }
      }
    } catch (e) {
      // ignore
    }
    return '';
  }

  close(): void {
    this.closed = true;
    this.opened = false;
    this.cleanupTransport();
  }

  private cleanupTransport(): void {
    this.coreStarted = false;
    this.pending = [];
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
    if (this.httpRequest !== null) {
      try {
        this.httpRequest.off('dataReceive');
        this.httpRequest.off('dataEnd');
        this.httpRequest.off('headersReceive');
        this.httpRequest.destroy();
      } catch (e) {
        // ignore
      }
      this.httpRequest = null;
    }
  }

  private markOpened(): void {
    if (this.opened || this.closed) {
      return;
    }
    this.opened = true;
    if (this.onOpen !== null) {
      this.onOpen();
    }
  }

  private finish(): void {
    if (this.closed) {
      return;
    }
    this.closed = true;
    this.opened = false;
    this.cleanupTransport();
    if (this.onClose !== null) {
      this.onClose();
    }
  }
}
