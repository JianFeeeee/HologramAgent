package webui

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/JianFeeeee/HologramAgent/internal/plugin"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
	"sync"
)

func init() {
	plugin.RegisterPluginMeta("webui", "Web 控制台", "WebUI")
	plugin.RegisterFactory("webui", func(name string, config map[string]interface{}) (sdk.Plugin, error) {
		// ★ 监听地址覆盖从**内核注入的配置**读（§7.6），不再写包级全局。
		//
		// 改造前：stagehost 调 `webui.SetListenOverride(addr)` ⇒ 内核模块必须
		// import 这个插件（分层倒挂），且多实例互相污染。
		// 现在：plghost 把 `kernel.webui_addr` 注进 factory cfg，插件自己读。
		addr, _ := config[plugin.KernelCfgWebUIAddr].(string)
		return NewWithOverride(name, addr), nil
	})
}

type Plugin struct {
	name    string
	handler *Handler
	server  *http.Server
	mux     *http.ServeMux

	// llmShown 记录每个 agent **已推送过**的正文/思维链长度（用于算增量）。
	//
	// 按 agentID 分开：主 agent 与子 agent 并发跑时各自有独立的流，
	// 共用一份计数会把两边的增量算错（串号）。
	llmShownMu sync.Mutex
	llmShown   map[string][2]int // agentID → [正文已推送, 思维链已推送]

	// listenOverride 是本实例的监听地址覆盖（装配期注入，§7.6）。
	listenOverride string
}

func New(name string) *Plugin {
	return &Plugin{
		name:     name,
		mux:      http.NewServeMux(),
		llmShown: map[string][2]int{},
	}
}

// NewWithOverride 造一个带监听地址覆盖的实例（工厂用，§7.6）。
func NewWithOverride(name, addr string) *Plugin {
	p := New(name)
	p.listenOverride = strings.TrimSpace(addr)
	return p
}

func randomSecret(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	return hex.EncodeToString(buf)
}

// webFilesDir 是 agent 向 webui 发送文件时的中转目录（<data>/webui_files）。
// 由插件 Start 时从 daemon.data_dir 推导注入。
var webFilesDir string

// webDataDir 是 <data> 根目录（同上推导），供聊天记录等路径解析使用。
var webDataDir string

// uploadsDir 是用户经 webui 上传文件的存储目录（<data>/uploads）。
// handleChatFile 落盘、handleUploads 下载共用；参考 qq 插件 files_dir 收文件设计。
var uploadsDir string

// listenOverride 是**本实例**的监听地址覆盖（来自工厂 cfg，§7.6）。
//
// # 为什么从包级全局改成实例字段
//
// 改造前是 `var listenOverride string` + `SetListenOverride()`：
// 内核模块（stagehost）必须 import 本插件才能写它 —— 那是分层倒挂；
// 而且多实例下后创建的那个会把前一个的值顶掉（互相污染）。
//
// 现在由 plghost 在装配期把 `kernel.webui_addr` 注进工厂 cfg，
// 插件从自己的配置里读 —— 内核模块对 internal/plugins 的 import 归零。
func (p *Plugin) resolveAddr(setting string) string {
	return resolveListenAddr(setting, p.listenOverride)
}

// resolveListenAddr 是纯判定（优先级：覆盖值 > 插件设置 > 内置默认）。
//
// ★ 抽成纯函数是为了能被单测直接钉住优先级；生产路径经
//
//	`(*Plugin).resolveAddr` 调它（判定标准必须走生产路径，否则删掉那条
//	调用它仍然绿 —— 本仓踩过这种假判定标准）。
func resolveListenAddr(setting, override string) string {
	addr := ":8080"
	if setting != "" {
		addr = setting
	}
	if override != "" {
		addr = strings.TrimSpace(override)
	}
	return addr
}

// stageWebFile 把 agent 要发送的本地文件拷贝到 webui_files 中转目录，
// 返回可下载 URL 路径与字节数。image/file 的 payload 支持本地路径或 http(s) URL
// （URL 直接透传给前端，不落盘）。文件名用随机 UUID 防路径猜测，扩展名保留自源文件。
func stageWebFile(payload string, isImage bool) (url string, size int64, err error) {
	if strings.HasPrefix(payload, "http://") || strings.HasPrefix(payload, "https://") {
		return payload, 0, nil // 远程 URL 直接透传
	}
	if webFilesDir == "" {
		return "", 0, fmt.Errorf("webui files dir not initialized")
	}
	src := payload
	if _, err := os.Stat(src); err != nil {
		return "", 0, fmt.Errorf("文件不存在: %s", src)
	}
	if err := os.MkdirAll(webFilesDir, 0755); err != nil {
		return "", 0, fmt.Errorf("create webui_files: %w", err)
	}
	buf := make([]byte, 8)
	rand.Read(buf)
	ext := strings.ToLower(filepath.Ext(src))
	if extBad(ext) {
		ext = ".bin"
	}
	name := hex.EncodeToString(buf) + ext
	dst := filepath.Join(webFilesDir, name)
	in, err := os.Open(src)
	if err != nil {
		return "", 0, fmt.Errorf("open source: %w", err)
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return "", 0, fmt.Errorf("create dest: %w", err)
	}
	defer out.Close()
	n, err := io.Copy(out, in)
	if err != nil {
		os.Remove(dst)
		return "", 0, fmt.Errorf("copy: %w", err)
	}
	return "/files/" + name, n, nil
}

// extBad 过滤危险/无意义扩展名（防双扩展名绕过 Content-Type）。
func extBad(ext string) bool {
	switch ext {
	case "", ".html", ".htm", ".svg", ".js", ".exe", ".sh", ".bat", ".cmd", ".ps1":
		return true
	}
	return false
}

func (p *Plugin) ensureAuthBootstrap(s *sdk.PluginSDK) {
	sett := s.Settings()
	if sett == nil {
		return
	}
	if v, _ := sett.Get("username"); v == nil || fmt.Sprint(v) == "" {
		_ = sett.Set("username", "admin")
	}
	if v, _ := sett.Get("password"); v == nil || fmt.Sprint(v) == "" {
		pw := randomSecret(12)
		_ = sett.Set("password", pw)
		log.Printf("[webui] bootstrap password generated for user admin: %s", pw)
	}
	if v, _ := sett.Get("api_key"); v == nil || fmt.Sprint(v) == "" {
		key := randomSecret(16)
		_ = sett.Set("api_key", key)
		log.Printf("[webui] bootstrap api_key generated: %s", key)
	}
	if v, _ := sett.Get("session_ttl_hours"); v == nil || fmt.Sprint(v) == "" {
		_ = sett.Set("session_ttl_hours", "24")
	}
}

func (p *Plugin) Name() string { return p.name }

func (p *Plugin) Start(s *sdk.PluginSDK) error {
	s.SetAutoRestart(true)

	// 中转目录：<data>/webui_files，agent 发送 image/file 时拷贝至此
	if dd, err := s.Settings().GetCore("daemon.data_dir"); err == nil {
		if s2, ok := dd.(string); ok && s2 != "" {
			webDataDir = s2
			webFilesDir = filepath.Join(s2, "webui_files")
			uploadsDir = filepath.Join(s2, "uploads")
		}
	}

	addr := ":8080"
	if v, _ := s.Settings().Get("addr"); v != nil {
		if s2, ok := v.(string); ok && s2 != "" {
			addr = s2
		}
	}
	addr = p.resolveAddr(addr)

	// 能力位 7 = CapText|CapFile|CapImage；旧值 1 仅文本，agent 无法向 webui 发文件/图片
	// 入站通道：webui（控制台对话）与 http（外部 HTTP 注入），都由本插件注入输入。
	// http 通道还声明 NoMemory：外部抓来的内容不进记忆计算（见 handler 里的 NoMemory 注入）。
	_ = s.RegisterInputChannel("webui", sdk.ChannelDef{})
	_ = s.RegisterInputChannel("http", sdk.ChannelDef{NoMemory: true})
	s.RegisterOutputChannel("webui", 7, "Web 控制台（支持文字/图片/文件，图片内联展示、文件可下载）", sdk.ChannelDef{}, func(args map[string]interface{}) (interface{}, error) {
		// ★ 本 handler 只处理**完整输出**（`output_send__webui` 工具发来的
		//   payload/type）。
		//
		// 此前这里还接 `delta`/`reset` 两个键——那是**臆造**：输出通道是
		// `output_send__<name>` 工具的执行后端，SDK 契约只有
		// {payload, type, meta}。流式增量改走 `on_llm_call` 阶段（见下方注册）。

		payload, _ := args["payload"].(string)
		rawType, _ := args["type"].(string)
		if payload == "" {
			return nil, fmt.Errorf("payload 不能为空")
		}
		// 能力位：CapText|CapFile|CapImage = 1|2|4 = 7（旧值 1 仅文本）。
		// image/file 时 payload 为本地路径（或 http URL），拷贝到 webui_files
		// 并经 /files/ 带鉴权下发；前端按 kind 渲染图片预览/文件下载卡片。
		if rawType == "image" || rawType == "file" {
			url, size, err := stageWebFile(payload, rawType == "image")
			if err != nil {
				return nil, err
			}
			// ★ 完整输出（图片/文件卡片）直接推给浏览器，**不发事件**。
			out := map[string]interface{}{
				"type":        "agent_output",
				"channel":     "webui",
				"kind":        "channel_output",
				"content":     payload,
				"output_type": rawType,
				"url":         url,
				"size":        size,
			}
			p.handler.RecordChannelOutput(out)
			p.pushOutput(out)
			return map[string]interface{}{"status": "ok", "url": url, "size": size}, nil
		}
		// ★ 完整文本输出：同样直接推，不经事件总线。
		out := map[string]interface{}{
			"type":    "agent_output",
			"channel": "webui",
			"kind":    "channel_output",
			"content": payload,
		}
		p.handler.RecordChannelOutput(out)
		p.pushOutput(out)
		return map[string]interface{}{"status": "ok"}, nil
	})

	s.Settings().RegisterDef(sdk.ConfigDef{Key: "addr", Default: ":8080", Type: "string", DisplayName: "监听地址", Description: "Web 控制台监听地址", Category: "webui"})
	s.Settings().RegisterDef(sdk.ConfigDef{Key: "history_file", Default: "", Type: "string", DisplayName: "聊天记录文件", Description: "聊天记录存放路径。留空 = <data>/webui_chat_history.json；相对路径按 data 目录解析（可指向独立挂载盘）", Category: "webui"})
	s.Settings().RegisterDef(sdk.ConfigDef{Key: "trusted_proxies", Default: "", Type: "string", DisplayName: "受信反代网段", Description: "逗号分隔的 CIDR 或裸 IP（如 127.0.0.1,10.0.0.0/8）。只有来自这些网段的请求，其 X-Forwarded-For 才被采信用于登录限流计数。**经 frp/nginx 穿透到公网时必须配置**（反代通常就在本机 127.0.0.1），否则所有外部访问被视为同一来源，限流会误伤所有人。留空 = 不采信任何 XFF（保守默认）", Category: "webui"})
	s.Settings().RegisterDef(sdk.ConfigDef{Key: "api_key", Default: "", Type: "password", DisplayName: "API 密钥", Description: "访问 API 时需要的密钥", Category: "webui"})
	s.Settings().RegisterDef(sdk.ConfigDef{Key: "username", Default: "admin", Type: "string", DisplayName: "登录用户名", Description: "Web 控制台登录用户名", Category: "webui"})
	s.Settings().RegisterDef(sdk.ConfigDef{Key: "password", Default: "", Type: "password", DisplayName: "Web 控制台登录密码", Description: "Web 控制台登录密码", Category: "webui"})
	s.Settings().RegisterDef(sdk.ConfigDef{Key: "session_ttl_hours", Default: "24", Type: "int", DisplayName: "会话时长(小时)", Description: "登录 cookie 有效时长", Category: "webui"})
	// ---- 通用反代（HologramAgent 自带能力）----
	// 基域名：默认 localhost ⇒ <标签>.localhost:<端口> 开箱即用（RFC 6761 强制
	// 解析到 loopback，无需 DNS/证书/hosts）。远程访问时改成本机可达的域名，
	// 如 webui.example.com ⇒ <标签>.webui.example.com。
	// 外部入口 base URL：经 frp/nginx 穿透时，请求 Host 往往是内网地址或
	// 缺少协议信息，而生成给用户的链接必须是**外部可点的**。填这里即覆盖。
	// 例：https://homeagent.example.com —— 生成的链接一律用它做协议+主机。
	s.Settings().RegisterDef(sdk.ConfigDef{Key: "base_url", Default: "", Type: "string", DisplayName: "外部入口 Base URL", Description: "经反代/穿透暴露给外部的完整入口地址（含协议），如 https://homeagent.example.com。留空则按请求推导（直连时正确；经多层网关时可能拼错）。填了它，所有生成的外部链接都用它", Category: "webui"})
	s.Settings().RegisterDef(sdk.ConfigDef{Key: "base_domain", Default: "localhost", Type: "string", DisplayName: "反代基域名", Description: "插件服务按子域反代时用的基域名（如 webui.example.com 则 <插件标签>.webui.example.com）。默认 localhost 只对本机浏览器有效。若外层未放行子域，请改用手填反代条目或路径挂载", Category: "webui"})
	// 手填反代条目（自动发现之外的补充）：每行 `<标签> <上游地址> [ws] [auth=none]`
	s.Settings().RegisterDef(sdk.ConfigDef{Key: "proxy_routes", Default: "", Type: "text", DisplayName: "手填反代条目", Description: "每行一条：<子域标签> <上游地址> [ws] [auth=none|homeagent]。插件的 proxies 声明会自动发现，这里只用于补充未声明/第三方服务。例：grafana 127.0.0.1:3000", Category: "webui"})
	s.Settings().RegisterDef(sdk.ConfigDef{Key: "device_gateway_enabled", Default: "false", Type: "bool", DisplayName: "设备网关反代", Description: "启用后 /api/v1/device/* 反代到 remotedevice 插件（默认关闭，避免硬耦合）", Category: "webui"})
	s.Settings().RegisterDef(sdk.ConfigDef{Key: "device_gateway_addr", Default: "127.0.0.1:9890", Type: "string", DisplayName: "设备网关地址", Description: "remotedevice 插件的内部监听地址", Category: "webui"})
	s.Settings().RegisterDef(sdk.ConfigDef{Key: "device_gateway_token", Default: "", Type: "password", DisplayName: "设备网关令牌", Description: "访问 remotedevice 的 token（与 remotedevice 的 ws_token 一致）", Category: "webui"})
	p.ensureAuthBootstrap(s)
	// 注入设备网关反代配置（默认禁用；仅当用户开启时才挂载路由）
	if v, _ := s.Settings().Get("device_gateway_enabled"); v != nil {
		if s2, ok := v.(string); ok && s2 == "true" {
			deviceGatewayEnabled = true
		}
	}
	if v, _ := s.Settings().Get("device_gateway_addr"); v != nil {
		if s2, ok := v.(string); ok && s2 != "" {
			deviceGatewayAddr = s2
		}
	}
	if v, _ := s.Settings().Get("device_gateway_token"); v != nil {
		if s2, ok := v.(string); ok && s2 != "" {
			deviceGatewayToken = s2
		}
	}

	// ★ 阶段进度**由 stage 处理器自己推**（docs §9.1：类型 → StageHost → 插件
	//   stage handler；插件拿到 ctx 之后怎么办是插件自己的事）。
	//
	//   此前是 `s.Publish(EventStage)` 发到内核总线、webui 再订阅回来 ——
	//   同一件事走两圈，而且"当前有哪些浏览器连着"是插件自己的状态，
	//   不该借内核总线表达（用户裁定 2026-11-25）。
	// ★ 全部 8 个阶段都要消费（2026-11-27 补齐）。
	//
	// 此前只注册了 5 个，缺 `post_action` / `after_toolcall` / `after_output`
	// —— 前端于是**看不到"工具跑完了"和"这一轮结束了"**，进度条与工具卡片
	// 的状态永远停在"进行中"。clash 与 cli 的对照实验抓到过同一形态的缺失
	// （cli 因删统一广播少了 4 个阶段）。
	pushPhase := func(phase, msg string) func(*sdk.StageContext) error {
		return func(ctx *sdk.StageContext) error {
			frame := map[string]interface{}{"phase": phase, "message": msg}
			addStageAgent(frame, ctx)
			p.pushStage(frame)
			return nil
		}
	}
	s.RegisterStage(sdk.StagePreAction, pushPhase("pre_action", "thinking"))
	s.RegisterStage(sdk.StagePostAction, pushPhase("post_action", "thought"))
	s.RegisterStage(sdk.StageBeforeToolcall, func(ctx *sdk.StageContext) error {
		tool := ""
		if len(ctx.ToolCalls) > 0 {
			tool = ctx.ToolCalls[0].Name
		}
		frame := map[string]interface{}{"phase": "before_toolcall", "tool": tool, "message": "tool:" + tool}
		addStageAgent(frame, ctx)
		p.pushStage(frame)
		return nil
	})
	s.RegisterStage(sdk.StageAfterToolcall, func(ctx *sdk.StageContext) error {
		tool := ""
		if len(ctx.ToolCalls) > 0 {
			tool = ctx.ToolCalls[0].Name
		}
		frame := map[string]interface{}{"phase": "after_toolcall", "tool": tool, "message": "done:" + tool}
		addStageAgent(frame, ctx)
		p.pushStage(frame)
		return nil
	})
	s.RegisterStage(sdk.StageBeforeOutput, pushPhase("before_output", "output"))
	s.RegisterStage(sdk.StageAfterOutput, func(ctx *sdk.StageContext) error {
		// ★ agent 的**普通文本回复**只经 LLM 流式增量出现在前端，后端此前
		//   没有任何落库路径（RecordChannelOutput 只覆盖 output_send__webui
		//   工具的输出）。于是刷新/重连后助手回复全丢，历史里只剩用户消息。
		//   after_output 阶段带最终正文（ctx.FinalText）与 agent 身份，这里
		//   把它落进聊天历史（若该 agent 最近一条 assistant 正文已非空则不重复写）。
		p.handler.recordFinalReply(ctx)
		return pushPhase("after_output", "done")(ctx)
	})
	// ★ 流式增量的**唯一载体**（用户裁定 2026-11-27）。
	//
	// 此前 webui 靠输出通道的 `delta:true` 拿逐 token 文本 —— 那是臆造：
	// 输出通道是 `output_send__webui` 工具的**执行后端**，契约只有
	// {payload, type, meta}。而 LLM 调用归基座，只有那条链在流的第一现场
	// 掌握"模型逐 token 产出了什么"；基座在 on_llm_call 上逐 chunk 推送。
	s.RegisterStage(sdk.StageOnLLMCall, func(ctx *sdk.StageContext) error {
		p.handler.pushLLMDelta(ctx)
		return nil
	})

	// 反代接线：手填条目 + 自动发现回调。
	// 自动发现读插件目录里的 plugin.json（webui 已能拿到该目录），因此
	// **无需给内核接口加方法**即可发现声明，插件进程没起来也照样可见。
	if v, _ := s.Settings().Get("proxy_routes"); v != nil {
		if raw, ok := v.(string); ok {
			SetManualProxyRoutes(raw)
		}
	}
	if pm := s.PluginMgr(); pm != nil {
		dir := pm.PluginDir()
		SetProxyDeclProvider(func() []proxyDecl { return readPluginProxyDecls(dir) })
	}
	InvalidateProxyRoutes()

	p.handler = NewHandler(s)
	// 受信反代网段：限流要按真实客户端隔离，就得以可信方式拿到客户端 IP。
	// 穿透部署下反代通常就在本机 127.0.0.1（外部请求的 RemoteAddr 全是它），
	// 不配置的话所有人共用一个桶，限流会误伤所有人 —— 生产上踩过。
	p.handler.trustedProxies = parseTrustedProxies(settingString(s.Settings(), "trusted_proxies"))
	p.handler.RegisterRoutes(p.mux)

	// 最外层套 logged 中间件：记录每个请求的来源 IP / 方法 / 路径 / 认证方式 / 状态码。
	// 用于排查“谁调用了什么接口”（如插件禁用等变更操作）。
	//
	// 同步 Listen：端口被占时必须**在这里**失败并把错误交回加载器，
	// 而不是“后台 goroutine 里报一行日志、插件仍被当成加载成功”。
	// 修复前 Start 总是返回 nil，于是 :8080 被占时 WebUI 静默死亡，
	// 调用方看不到任何失败信号。
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("webui: 监听 %s 失败: %w", addr, err)
	}
	// 记录实际监听端口：「服务入口」链接必须带同一端口（单端口穿透的前提）。
	if _, port, err := net.SplitHostPort(ln.Addr().String()); err == nil {
		p.handler.hostPort = ":" + port
	}
	// 超时配置。为什么不"全设上"（读侧全设、写侧全不设）：
	//
	// 读侧必须有超时，否则 Slowloris —— 攻击者只占连接不发完整请求头，
	// 每个连接挂几 KB。MaxHeaderBytes 限的是头部**大小**，"慢慢发"不占大小，
	// 因此不受它约束；几百个连接就能耗尽 fd。这里三个读侧超时分别覆盖：
	//   ReadHeaderTimeout —— 请求头必须在此时间内发完（Slowloris 的正解）
	//   ReadTimeout       —— 读完整请求（含 body）的预算，防慢速上传
	//   IdleTimeout       —— keep-alive 空闲连接（另外两个都管不到）
	//
	// 写侧**刻意不设**：webui 有长连接 SSE（/api/v1/chat/events）与可跑
	// 300s 的流式 /v1/chat/completions。WriteTimeout 是"从请求开始到响应
	// 写完"的**总预算**，会把它们腰斩（表现为 SSE 每隔一段时间断一次、
	// 前端疯狂重连）—— 这类回归很难在功能测试里立刻发现，所以有专门
	// 的反向（无自动守护，靠 review）。
	p.server = &http.Server{
		Handler:           p.handler.Handler(),
		ReadHeaderTimeout: 20 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       120 * time.Second,
		// WriteTimeout 保持 0（见上方说明）
	}
	go func() {
		if err := p.server.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("[webui] server error: %v", err)
		}
	}()
	log.Printf("[webui] HTTP server listening on %s", ln.Addr())
	return nil
}

func (p *Plugin) Stop() error {
	// 先停聊天记录写盘协程并落最后一次，再关服务器：
	// 写盘是节流的（chatSaveThrottle），不显式关会丢掉最后一轮对话。
	if p.handler != nil {
		p.handler.Close()
	}
	if p.server != nil {
		return p.server.Close()
	}
	return nil
}
