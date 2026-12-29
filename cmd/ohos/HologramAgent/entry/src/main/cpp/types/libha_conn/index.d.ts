export interface HaConnOptions {
  pingIntervalMs?: number;
  pongTimeoutMs?: number;
  handshakeTimeoutMs?: number;
  reconnectEnabled?: boolean;
  reconnectBaseMs?: number;
  reconnectMaxMs?: number;
  maxMessageSize?: number;
}

export interface HaConnEvent {
  type: number;
  subType: number;
  opcode: number;
  flags: number;
  value: number;
  payload: ArrayBuffer;
}

export interface HaConnModule {
  readonly ABI_VERSION: number;
  readonly MODE_WS: number;
  readonly MODE_SSE: number;
  readonly STATE_IDLE: number;
  readonly STATE_HANDSHAKING: number;
  readonly STATE_OPEN: number;
  readonly STATE_CLOSED: number;
  readonly STATE_RECONNECTING: number;
  readonly EV_STATE: number;
  readonly EV_OPEN: number;
  readonly EV_TEXT: number;
  readonly EV_BINARY: number;
  readonly EV_PING: number;
  readonly EV_PONG: number;
  readonly EV_CLOSE: number;
  readonly EV_ERROR: number;
  readonly EV_RECONNECT_DUE: number;
  readonly EV_SSE: number;
  readonly EV_SSE_RETRY: number;
  readonly ERR_NONE: number;
  readonly ERR_INVALID_ARG: number;
  readonly ERR_NOMEM: number;
  readonly ERR_STATE: number;
  readonly ERR_TOO_LARGE: number;
  readonly ERR_BAD_HANDSHAKE: number;
  readonly ERR_BAD_FRAME: number;
  readonly ERR_HANDSHAKE_TIMEOUT: number;
  readonly ERR_PONG_TIMEOUT: number;
  readonly ERR_SSE_SYNTAX: number;

  create(mode: number, options?: HaConnOptions): Object;
  destroy(handle: Object): void;
  state(handle: Object): number;
  mode(handle: Object): number;
  wsBegin(
    handle: Object,
    nowMs: number,
    host: string,
    path: string,
    extraHeaders?: string,
  ): number;
  sseBegin(handle: Object, nowMs: number): number;
  feed(handle: Object, nowMs: number, data: ArrayBuffer): number;
  tick(handle: Object, nowMs: number): number;
  markClosed(handle: Object, nowMs: number, reason: number): number;
  setReconnectWanted(handle: Object, wanted: number | boolean): number;
  nextDeadline(handle: Object, nowMs: number): number;
  outSize(handle: Object): number;
  outRead(handle: Object, cap: number): ArrayBuffer;
  sendText(handle: Object, text: string): number;
  sendBinary(handle: Object, data: ArrayBuffer): number;
  sendPing(handle: Object, data: ArrayBuffer): number;
  sendPong(handle: Object, data: ArrayBuffer): number;
  sendClose(handle: Object, code: number, reason?: string): number;
  nextEvent(handle: Object): HaConnEvent | null;
  lastEventId(handle: Object): string;
}

declare const haConn: HaConnModule;
export default haConn;
