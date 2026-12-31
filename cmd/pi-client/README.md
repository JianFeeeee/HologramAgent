# hologram-pi-client

面向树莓派等资源受限 Linux 终端的 **HologramAgent 专用客户端**：Go 编写、纯终端交互（无 Electron/GUI），一个前台 TUI + 一个共享后台 daemon。设备连接层通过 cgo 复用 `csrc/` 的共享 C 连接核（与 waiter / GUI / 鸿蒙同源，不各写一份）。

## 设计目标

- **轻量**：TUI 只做终端渲染和本地编辑；SSE、设备桥、遥测、剪贴板、screensue 覆盖层全部在共享 daemon 中跑，关闭 TUI 后远程能力不中断。
- **聊天能力**：异步发消息 + SSE 流式回复（思考/正文/工具调用/阶段）、历史加载、`/upload` 上传文件并附言、`/interrupt` 中断、`/copy` 复制最近回复、共享剪贴板。
- **RemoteDevice 能力**：
  - `status` / `deviceinfo`：返回树莓派温度、负载、CPU/内存/Swap/磁盘/NVMe、网络速率等。
  - `cmdrun`：只读命令白名单精确匹配，不经 shell；支持用 `extra_allow_commands` 扩展。
  - `screensue`：把 agent 下发的文字或 HTML（去标签转文本）显示为全屏覆盖层，支持倒计时/常驻，按 Esc 本地关闭。
  - `clipboardsee` / `clipboardsue`：与服务端共享剪贴板双向同步，落盘持久化。
  - 设备主动推送：`push_text` / 结构化文本、`data:` 内联二进制、分块二进制文件；文件落盘到 `data_dir/pushes` 并在 TUI 展示。
- **共享 daemon**：TUI 启动时若 unix socket 无 daemon 会自动拉起（`daemon.log` 在 data_dir）；多个 CLI/TUI 共用一份连接与状态。

## 构建

```bash
# 本机（amd64 等）
make build-pi-client
# 树莓派 64 位（需要 aarch64-linux-gnu-gcc/g++，或按需覆盖 CC_ARM64/CXX_ARM64）
make build-pi-client-arm64
```

产物：`build/hologram-pi-client`（或 `build/hologram-pi-client-arm64`）。依赖 Go 1.27+、gcc（cgo）与共享 `csrc/`。可加 `-ldflags` 注入版本信息（Makefile 已做）。

## 运行与配置

默认配置路径：先 `/etc/hologram-pi-client/config.json`，否则 `~/.config/hologram-pi-client/config.json`（首次默认路径运行会生成 0600 模板）。也可用 `-config <路径>`。

```json
{
  "server_url": "https://homeagent.jianfgit.xyz",
  "api_key": "你的 API Key",
  "chat_agent": "main",
  "history_limit": 60,
  "device_enabled": true,
  "device_id": "pi-raspberrypi",
  "device_name": "Hologram Pi (raspberrypi)",
  "device_token": "设备令牌",
  "device_gateway": "",
  "device_authorized": true,
  "screensue_duration": 10,
  "extra_allow_commands": [],
  "clipboard_max_bytes": 2097152,
  "socket_path": "~/.cache/hologram-pi-client/hub.sock",
  "data_dir": "~/.local/share/hologram-pi-client",
  "telemetry_interval_sec": 2
}
```

- `device_token` 为空或 `device_enabled=false` 时不启动设备桥，其余聊天/SSE 功能不受影响。
- 可用环境变量覆盖机密：`HOLOGRAM_SERVER_URL`、`HOLOGRAM_API_KEY`、`HOLOGRAM_DEVICE_TOKEN`、`HOLOGRAM_PI_CMD_ALLOW`（逗号分隔追加白名单）。
- 配置文件含密钥，建议 `chmod 600`。
- `device_gateway` 留空时自动向服务端 `/api/v1/device/gateway` 查询，失败回退到由 `server_url` 推导的 WebSocket 地址。

### systemd 常驻（install-service）

```bash
# 用 sudo 安装：复制二进制到 /usr/local/bin，生成 /etc/hologram-pi-client/config.json
# 与 /etc/systemd/system/hologram-pi-client.service
sudo ./build/hologram-pi-client install-service -user pi
# 如果不带 -user，默认使用 SUDO_USER（sudo 时的原用户）；root 身份运行则省略 User=
```

- 可选项：`-config <路径>`（服务配置路径）、`-install-dir <目录>`（默认 `/usr/local/bin`）、`-unit-dir <目录>`（默认按 init 系统：`/etc/systemd/system` 或 `/etc/init.d`）、`-init auto|systemd|openrc|none`（默认 auto，Alpine/OpenRC 会自动识别）、`-user <用户名>`（空表示 root）。
- Alpine 上自动生成 `/etc/init.d/hologram-pi-client`（`#!/sbin/openrc-run` + `supervise-daemon`），启动方式：`rc-update add hologram-pi-client default && rc-service hologram-pi-client start`。
- 若 `/etc/hologram-pi-client/config.json` 不存在且 `~/.config/hologram-pi-client/config.json` 已有配置，会自动迁移过去（避免重复填 key）；否则生成模板。配置权限强制 0600，root 安装时会将其 chown 给服务用户。
- 命令只写文件和打印步骤，不会自动重启 systemd：编辑配置后执行 `sudo systemctl daemon-reload && sudo systemctl enable --now hologram-pi-client`。
- 装成服务后直接运行 `hologram-pi-client` 会连接已有 daemon，不会重复拉起；关闭 TUI 服务仍保持设备桥与 SSE 状态。

## 使用

```bash
hologram-pi-client                    # TUI（自动拉起共享 daemon）
hologram-pi-client daemon             # 前台运行 daemon（systemd 用）
hologram-pi-client chat "你好"        # 一次性同步对话
hologram-pi-client history 40         # 打印最近历史
hologram-pi-client agents             # 列出可用 agent
hologram-pi-client upload ./x.bin 说明 # 上传文件并附言
hologram-pi-client interrupt          # 请求中断当前推理
hologram-pi-client install-service -user pi  # 安装二进制/配置/systemd 服务
```

### TUI 快捷键

- `Enter` 发送；`↑/↓` 输入历史；`←/→/Home/End/Delete/Backspace` 编辑；支持终端括号粘贴。
- `PgUp/PgDn` 滚动记录/覆盖层；`Ctrl+C` 回复中中断、空闲时清输入/退出；`Ctrl+D` 退出。
- `Ctrl+R` 刷新历史；`Ctrl+U` 清输入；`Ctrl+W` 删词；`Ctrl+L` 重绘。
- screensue 覆盖层全屏显示时：`Esc` 关闭，`PgUp/PgDn` 滚动。

### 斜杠命令

| 命令 | 说明 |
| --- | --- |
| `/help` | 帮助 |
| `/status` | 设备桥、遥测、覆盖层、剪贴板、SSE 状态 |
| `/agents` | 列出服务端 agent |
| `/agent <id>` | 切换查看的历史/事件过滤（发送始终投递给主 agent） |
| `/history [条数]` | 重新加载历史 |
| `/refresh` | 刷新当前视图历史 |
| `/clear` | 清本地显示 |
| `/clipboard [get]` | 读取共享剪贴板 |
| `/clipboard set <文本>` / `clear` | 写入/清空共享剪贴板（支持引号） |
| `/copy` | 复制最近助手回复（共享剪贴板 + OSC52 终端剪贴板） |
| `/upload <文件> [附言...]` | 上传文件并可选附言 |
| `/interrupt` | 请求中断当前推理 |
| `/quit` / `/exit` | 退出 TUI（daemon 保持运行） |

## 安全边界

- 远程 `cmdrun` 只接受精确整行白名单（空白归一化），按 argv 直接执行，不经过 shell；管道只允许白名单内单行 `|` 拆分。默认白名单见 `daemon.go: defaultAllowCommands`。
- screensue 在 TUI 渲染前去除 ANSI 转义、控制字符与 HTML 标签/脚本，避免终端注入；单条覆盖层内容上限 1MB。
- 剪贴板有字节上限（默认 2MB），拒绝超限而不是静默截断；socket 权限 0600。
- `cmdrun` 能力声明会让服务端按全能力设备兼容处理；未实现能力（如 screensee/computeruse/camerasue/speakeruse）会收到明确错误回执，不会假装成功。

## 测试

```bash
go test ./cmd/pi-client
```
