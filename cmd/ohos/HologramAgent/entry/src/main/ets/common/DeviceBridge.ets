import { hilog } from '@kit.PerformanceAnalysisKit';
import { CapResult } from './BridgeCaps';
import { BridgeCmdHandler, bridgeHelloFrame, bridgeBindFrame, bridgeResultFrame,
  bridgeDataStartFrame, bridgeDataEndFrame, bridgeEventFrame, bridgeStatusFrame,
  bridgeChunkSlices } from './BridgeProtocol';
import { HaWsConnection } from './HaConn';

export class DeviceBridgeClient {
  private conn: HaWsConnection | null = null;
  private url: string = '';
  private token: string = '';
  private deviceId: string = '';
  private name: string = 'HologramAgent OHOS';
  private kind: string = 'phone';
  private caps: string[] = [];
  private hostname: string = 'ohos';
  private connected: boolean = false;
  private bound: boolean = false;
  private manualClose: boolean = false;
  private reconnectTimer: number = -1;
  private connectionGeneration: number = 0;
  private cmdHandler: BridgeCmdHandler | null = null;
  private onStateChange: ((open: boolean) => void) | null = null;
  private lastAuthorized: boolean = false;

  isConnected(): boolean {
    return this.connected && this.bound;
  }

  getDeviceId(): string {
    return this.deviceId;
  }

  setCmdHandler(handler: BridgeCmdHandler): void {
    this.cmdHandler = handler;
  }

  setStateListener(listener: (open: boolean) => void): void {
    this.onStateChange = listener;
  }

  async connect(url: string, token: string, deviceId: string,
                caps: string[], hostname: string,
                authorized: boolean, name: string): Promise<void> {
    this.url = url;
    this.token = token;
    this.deviceId = deviceId;
    this.caps = caps;
    this.hostname = hostname;
    this.name = name;
    this.manualClose = false;
    this.cancelReconnect();
    await this.openAndRegister(authorized);
  }

  private async openAndRegister(authorized: boolean): Promise<void> {
    this.connectionGeneration = this.connectionGeneration + 1;
    const generation: number = this.connectionGeneration;
    this.closeCurrentConnection();
    const conn = new HaWsConnection();
    this.conn = conn;
    this.connected = false;
    this.bound = false;
    try {
      await conn.connect(this.url, this.authExtraHeaders(),
        (text: string) => {
          if (generation === this.connectionGeneration) {
            this.handleTextFrame(text);
          }
        },
        (err: Error | null) => {
          this.handleConnectionEnd(generation);
        });
      if (generation !== this.connectionGeneration || this.manualClose) {
        await conn.close();
        return;
      }
      this.connected = true;
      this.bound = false;
      this.sendHello(authorized);
      this.sendBind();
    } catch (e) {
      if (generation === this.connectionGeneration && !this.manualClose) {
        this.connected = false;
        this.bound = false;
        this.notifyState(false);
        this.scheduleReconnect();
      }
    }
  }

  /** WebUI 用 API key 验证外层连接，并由反代向设备网关注入其内部 token。 */
  private authExtraHeaders(): string {
    if (this.token.length === 0) {
      return '';
    }
    const token = DeviceBridgeClient.sanitizeHeaderValue(this.token);
    return 'X-API-Key: ' + token + '\r\nAuthorization: Bearer ' + token + '\r\n';
  }

  private static sanitizeHeaderValue(value: string): string {
    let out = '';
    for (let i = 0; i < value.length; i++) {
      const ch = value.charAt(i);
      if (ch !== '\r' && ch !== '\n') {
        out += ch;
      }
    }
    return out;
  }

  private handleConnectionEnd(generation: number): void {
    if (generation !== this.connectionGeneration) {
      return;
    }
    this.connected = false;
    this.bound = false;
    this.closeCurrentConnection();
    this.notifyState(false);
    this.scheduleReconnect();
  }

  private closeCurrentConnection(): void {
    const old = this.conn;
    this.conn = null;
    if (old !== null) {
      old.close().catch(() => {
        // ignore stale connection close failure
      });
    }
  }

  private notifyState(open: boolean): void {
    if (this.onStateChange !== null) {
      this.onStateChange(open);
    }
  }

  private scheduleReconnect(): void {
    if (this.manualClose || this.reconnectTimer >= 0) {
      return;
    }
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = -1;
      if (this.manualClose || this.url.length === 0) {
        return;
      }
      this.openAndRegister(this.lastAuthorized);
    }, 5000);
  }

  private cancelReconnect(): void {
    if (this.reconnectTimer >= 0) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = -1;
    }
  }

  /** 更新本地授权状态并在已绑定连接上同步到服务端。 */
  updateAuthorized(authorized: boolean): void {
    this.lastAuthorized = authorized;
    if (this.connected && this.bound) {
      this.sendHello(authorized);
    }
  }

  disconnect(): void {
    this.manualClose = true;
    this.connectionGeneration = this.connectionGeneration + 1;
    this.cancelReconnect();
    this.connected = false;
    this.bound = false;
    this.closeCurrentConnection();
    this.notifyState(false);
  }

  private sendHello(authorized: boolean): void {
    this.lastAuthorized = authorized;
    this.send(bridgeHelloFrame(this.deviceId, this.name, this.kind, this.caps,
      this.hostname, authorized));
  }

  private sendBind(): void {
    this.send(bridgeBindFrame(this.deviceId, this.token));
  }

  // ===== 命令处理 =====

  private handleTextFrame(text: string): void {
    let obj: Record<string, Object>;
    try {
      obj = JSON.parse(text) as Record<string, Object>;
    } catch (e) {
      return;
    }
    const op: string = obj['op'] as string ?? '';
    if (op === 'bind_ack') {
      const accepted: boolean = obj['ok'] === true;
      if (accepted && this.connected && !this.manualClose) {
        this.bound = true;
        this.cancelReconnect();
        this.notifyState(true);
      } else {
        this.bound = false;
        this.notifyState(false);
        this.closeCurrentConnection();
      }
      return;
    }
    if (op !== 'cmd') {
      // op=push / cmd_speech_start / cmd_speech_end / hello_ack。
      // 本机（鸿蒙端）只做「被控设备」，不做输出通道，所以收到这些 op属预期——但**静默丢弃**会让「服务端以为发出去了、本端却毫无痕迹」，排查时只能对时序猜。
      // 至少留一行日志，让“收到了但不支持”与“根本没收到”可区分。
      //   为何不报错回去：这些 op 不要求回执（服务端 pushToDevice 不等
      //   device→server 的应答），回一个错误帧反而会被当成未知帧处理。
      if (op.length > 0) {
        hilog.debug(0x0000, 'HologramAgent', 'device bridge: ignoring unsupported op %{public}s', op);
      }
      return;
    }
    if (!this.bound) {
      return;
    }
    const reqId: string = obj['req_id'] as string ?? '';
    const command: string = obj['command'] as string ?? '';
    if (reqId.length === 0 || command.length === 0) {
      return;
    }
    if (!this.lastAuthorized) {
      this.sendResult(reqId, 'error', '', '设备未授权：请在设备页开启远程控制授权');
      return;
    }
    this.dispatchCommand(reqId, command);
  }

  private dispatchCommand(reqId: string, command: string): void {
    if (this.cmdHandler === null) {
      this.sendResult(reqId, 'error', '', '本机能力尚未就绪，请保持应用在前台后重试');
      return;
    }
    const handler: BridgeCmdHandler = this.cmdHandler;
    handler(reqId, command).then((res: CapResult) => {
      // res.chunked 时结果已由能力自己用二进制分块发完（如录像）：
      // 此时再发 cmd_result 会让网关把一条已完成请求与后续分块错配。
      if (res.chunked === true) {
        return;
      }
      this.sendResult(reqId, res.status, res.output, res.error);
    }).catch((e: Object) => {
      this.sendResult(reqId, 'error', '', '本机能力执行失败，请稍后重试');
    });
  }

  sendResult(reqId: string, status: string, output: string, errMsg: string): void {
    this.send(bridgeResultFrame(reqId, status, output, errMsg));
  }

  // ===== 二进制分块回传（协议与 GUI 客户端一致）=====

  sendDataChunked(reqId: string, kind: string, mime: string, bytes: Uint8Array): void {
    this.send(bridgeDataStartFrame(reqId, kind, mime, bytes.byteLength));
    const chunks: Uint8Array[] = bridgeChunkSlices(bytes);
    for (let i = 0; i < chunks.length; i++) {
      const ab: ArrayBuffer = chunks[i].buffer as ArrayBuffer;
      const conn = this.conn;
      if (conn === null || !this.connected) {
        break;
      }
      try {
        conn.sendBinary(ab).catch(() => {
          // ignore per-chunk failure; end frame reports error below
        });
      } catch (e) {
        break;
      }
    }
    this.send(bridgeDataEndFrame(reqId));
  }

  sendEvent(eventType: string, detail: string): void {
    this.send(bridgeEventFrame(this.deviceId, eventType, detail));
  }

  sendStatus(status: string): void {
    this.send(bridgeStatusFrame(this.deviceId, status));
  }

  send(text: string): void {
    if (!this.connected) {
      return;
    }
    const conn = this.conn;
    if (conn === null) {
      return;
    }
    conn.sendText(text).catch(() => {
      // ignore
    });
  }
}

export const deviceBridge: DeviceBridgeClient = new DeviceBridgeClient();
