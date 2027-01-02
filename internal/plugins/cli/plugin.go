package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/JianFeeeee/HologramAgent/internal/config"
	"github.com/JianFeeeee/HologramAgent/internal/plugin"
	"github.com/JianFeeeee/HologramAgent/internal/pluginview"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
)

// 它由 stagehost 在插件加载前赋值 ⇒ 内核模块必须 import 本插件（分层倒挂），
// 且多实例下包级全局必然串味。现在 plghost 把 `kernel.cli_socket` 注进
// factory cfg，下面从 config 读。

const (
	cliSource  = "cli"
	cliChannel = "cli"
)

func init() {
	plugin.RegisterPluginMeta("cli", "CLI", "CLI")
	plugin.RegisterFactory("cli", func(name string, config map[string]interface{}) (sdk.Plugin, error) {
		// ★ 内核注入的 socket 路径优先（§7.6：启动参数覆盖磁盘配置）。
		sock, _ := config[plugin.KernelCfgCLISocket].(string)
		if sock == "" {
			dataDir, ok := config["data_dir"].(string)
			if !ok {
				return nil, fmt.Errorf("cli plugin: config missing 'data_dir' or not a string")
			}
			sock = filepath.Join(dataDir, "cli.sock")
		}
		return New(name, sock), nil
	})
}

type Plugin struct {
	name       string
	socket     string
	ln         net.Listener
	mu         sync.Mutex
	wg         sync.WaitGroup
	termView   *pluginview.TerminalView
	termUnsubs []func()

	// activeMu / active 是**当前正在对话的客户端连接**（插件自己的状态）。
	// ★ 为什么不是事件总线：
	// 流式增量与阶段进度是 **agent 的状态**，不是内核事实。这两类信息的
	// 生产者（输出通道 handler / stage handler）都是**本插件自己的闭包**，
	// 它们与"当前有哪些连接"住在同一进程里 —— 中间加一层发布/订阅
	// 只是把同步调用改成异步消息，凭空多出订阅者表与事件类型。
	activeMu sync.Mutex
	active   map[*connWriter]struct{}
}

func New(name, socketPath string) *Plugin {
	return &Plugin{
		name:   name,
		socket: socketPath,
	}
}

func (p *Plugin) Name() string { return p.name }

func (p *Plugin) Start(s *sdk.PluginSDK) error {
	s.SetAutoRestart(true)
	// 终端状态归 agentcli，内核不再维护终端语义。
	// CLI 与 WebUI 用同一份 internal/pluginview 实现订阅事件总线，
	// /terminals 与 /cmd/history 读自己攒的视图。
	p.termView = pluginview.NewTerminalView()
	p.termUnsubs = append(p.termUnsubs,
		s.Subscribe(sdk.EventTerminalOutput, func(evt *sdk.Event) { p.termView.OnTerminalOutput(evt.Payload) }),
	)

	// inputch 先登记：本插件既用 "cli" 作输出目标，也用它注入输入（终端行）。
	// 输入侧必须显式登记，否则"把 inputch 划给驻留子"会找不到它。
	_ = s.RegisterInputChannel("cli", sdk.ChannelDef{})
	// ★ 输出通道只处理**完整输出**（`output_send__cli` 工具发来的 payload）。
	s.RegisterOutputChannel("cli", 1, "CLI 终端", sdk.ChannelDef{}, func(args map[string]interface{}) (interface{}, error) {
		text, _ := args["payload"].(string)
		if text != "" {
			fmt.Println(text)
		}
		return map[string]interface{}{"status": "ok"}, nil
	})

	// ★ 阶段进度：cli **自己注册 stage 处理器**直接推（docs §9.1）。
	// 现在每个插件在自己的stage handler 里决定要不要通知客户端 —— 那本就是插件自己的事。
	// 过滤 _consolidation_：内部记忆整理不属于用户这一轮对话。
	s.RegisterStage(sdk.StageOnInput, p.stagePusher("on_input", ""))
	s.RegisterStage(sdk.StagePreAction, p.stagePusher("pre_action", ""))
	s.RegisterStage(sdk.StagePostAction, p.stagePusher("post_action", ""))
	s.RegisterStage(sdk.StageOnToolcall, p.stageOnToolcall())
	s.RegisterStage(sdk.StageBeforeToolcall, p.stageToolPusher())
	s.RegisterStage(sdk.StageAfterToolcall, p.stageToolAfterPusher())
	s.RegisterStage(sdk.StageBeforeOutput, p.stagePusher("before_output", ""))
	s.RegisterStage(sdk.StageAfterOutput, p.stagePusher("after_output", ""))
	// ★ 流式增量的**唯一载体**。
	// 而 LLM 调用归基座（StreamLLM/CompleteLLM 是唯二入口），所以"模型逐
	// token 产出了什么"只有那条链在第一现场掌握；基座在 on_llm_call 上逐
	// chunk 推送，携带 agent 标识。
	s.RegisterStage(sdk.StageOnLLMCall, p.stageOnLLMCall())

	// sudo 授权承接：CLI 作为 provider 把待授权请求推到当前连接，
	// 用户用 /sudo approve|deny <request_id> [reason] 处理。
	if err := s.RegisterSudoProvider("cli", sdk.SudoProviderDef{
		Description: "在 CLI 连接上推送 sudo 授权请求；用 /sudo approve <request_id> [reason] 或 /sudo deny <request_id> [reason] 处理",
	}, func(args map[string]interface{}) (interface{}, error) {
		reqs := s.Sudo().Requests(args)
		ids := make([]string, 0, len(reqs))
		for _, r := range reqs {
			ids = append(ids, r.ID)
		}
		if len(reqs) > 0 {
			p.broadcast(map[string]interface{}{"type": "sudo_request", "requests": reqs})
		}
		return map[string]interface{}{"status": "pending", "request_ids": ids}, nil
	}); err != nil {
		return fmt.Errorf("cli: register sudo provider: %w", err)
	}

	s.Settings().RegisterDef(sdk.ConfigDef{
		Key: "api_key", Type: "password", DisplayName: "CLI API 密钥",
		Description: "CLI 客户端连接时需提供的认证密钥（留空则使用 WebUI 密钥）",
	})
	s.Settings().RegisterDef(sdk.ConfigDef{
		Key: "socket_path", Type: "string", DisplayName: "Socket 管道路径",
		Description: "CLI Unix 域套接字监听路径（留空则使用默认路径）",
	})
	if v, _ := s.Settings().Get("socket_path"); v != nil {
		if s, ok := v.(string); ok && s != "" {
			p.socket = s
		}
	}

	dir := filepath.Dir(p.socket)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("create socket dir: %w", err)
	}

	os.Remove(p.socket)

	ln, err := net.Listen("unix", p.socket)
	if err != nil {
		return fmt.Errorf("listen unix socket %s: %w", p.socket, err)
	}
	p.ln = ln

	os.Chmod(p.socket, 0666)

	p.wg.Add(1)
	go p.acceptLoop(s)

	log.Printf("[cli] unix socket listening on %s", p.socket)
	return nil
}

func (p *Plugin) acceptLoop(s *sdk.PluginSDK) {
	defer p.wg.Done()
	for {
		conn, err := p.ln.Accept()
		if err != nil {
			break
		}
		p.wg.Add(1)
		go p.handleConn(conn, s)
	}
}

func (p *Plugin) handleConn(conn net.Conn, s *sdk.PluginSDK) {
	defer conn.Close()
	defer p.wg.Done()

	w := &connWriter{Conn: conn}
	scanner := bufio.NewScanner(conn)

	apiKey := p.cliAPIKey(s)
	if apiKey != "" {
		if !scanner.Scan() {
			return
		}
		line := scanner.Text()
		if !strings.HasPrefix(line, "/auth ") || strings.TrimSpace(line[6:]) != apiKey {
			writeLine(w, map[string]interface{}{
				"type":  "error",
				"error": "unauthorized",
			})
			return
		}
		writeLine(w, map[string]interface{}{
			"type":    "response",
			"content": "authenticated",
		})
	}

	// 连接从认证后一直到断开都登记为 active：sudo provider 需要把
	// 待授权请求广播给当前连接（不只是正在对话的那一路）。
	defer p.trackConn(w)()

	// 读循环与对话轮次解耦：InjectTextSync 阻塞期间仍能读取并处理
	// /sudo approve|deny 等内置命令（否则等待授权时用户无法输入）。
	chatCh := make(chan string, 16)
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		for line := range chatCh {
			p.handleChat(w, line, s)
		}
	}()
	defer close(chatCh)

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}

		if line[0] == '/' {
			if p.handleBuiltin(w, line, s) {
				continue
			}
		}

		select {
		case chatCh <- line:
		default:
			writeLine(w, map[string]interface{}{"type": "error", "error": "chat queue is full"})
		}
	}
}

// connWriter 为单条连接提供互斥保护的 JSON 行写入。
// 对话过程中事件订阅回调运行在事件总线的发布 goroutine 上，
// 与主循环写最终响应并发，因此写入必须串行化。
// 它实现 net.Conn（嵌入底层连接并覆盖 Write），这样把 *connWriter
// 传给仍接收 net.Conn 的内置命令 helper 时，writeLine(conn, ...)
// 也会走同一把锁。
type connWriter struct {
	net.Conn
	mu sync.Mutex
}

func (w *connWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.Conn.Write(p)
}

func (w *connWriter) writeLine(v interface{}) {
	writeLine(w, v)
}

// handleChat 处理一条对话消息：订阅内核的推理/工具调用事件并实时
// 转发给客户端（流式过程输出），InjectTextSync 返回后写出最终响应。
// 仅插件层改动：通过 SDK 订阅事件，不触碰内核。
func (p *Plugin) handleChat(w *connWriter, line string, s *sdk.PluginSDK) {
	// 连接登记已移到 handleConn（认证后即 active），这里不再重复 trackConn。

	unsubReasoning := s.Subscribe(sdk.EventReasoning, func(evt *sdk.Event) {
		if ch, _ := evt.Payload["channel"].(string); ch != cliChannel {
			return
		}
		content, _ := evt.Payload["content"].(string)
		if content == "" {
			return
		}
		frame := map[string]interface{}{"type": "reasoning", "content": content}
		if aid, _ := evt.Payload["agent_id"].(string); aid != "" {
			frame["agent_id"] = aid
		}
		w.writeLine(frame)
	})

	// system：内核级状态事件（目前唯一发布者是 plugin_crashed）。
	// ★ 为何要补：该事件一直在发（dynamic_proc.go:175），
	//   注释还写着「webui/诊断插件可订阅」，但 CLI 完全接不到 —— 插件崩溃
	//   对终端用户不可见，只能去翻 journal。
	// ★ 不过滤 channel：system 是**内核级**事件，不由某条输入通道产生，
	//   所以没有 channel 字段可比（这是它与其他事件的区别）。
	unsubSystem := s.Subscribe(sdk.EventSystem, func(evt *sdk.Event) {
		evtName, _ := evt.Payload["event"].(string)
		if evtName == "" {
			return
		}
		plugin, _ := evt.Payload["plugin"].(string)
		w.writeLine(map[string]interface{}{
			"type":   "system",
			"event":  evtName,
			"plugin": plugin,
		})
	})
	defer unsubReasoning()
	defer unsubSystem()

	resp := s.InjectTextSync(cliSource, cliChannel, line)
	if resp != nil {
		w.writeLine(chatResponseFrame(resp.Payload))
	} else {
		w.writeLine(map[string]interface{}{
			"type":  "error",
			"error": "agent is not available",
		})
	}
}

// chatResponseFrame 把内核的同步回执转成 chat 的 response 帧。
// 透传字段：
//   - content：回复正文；
//   - reasoning_content：思考内容（非空才带，不给普通回复挂空字段）；
//   - usage：用量（存在且非 nil 才带 —— 缺失与 0 是两回事，
//     消费方据此显示「—」而不是把「不知道」画成 0）。
func chatResponseFrame(payload map[string]interface{}) map[string]interface{} {
	frame := map[string]interface{}{
		"type":    "response",
		"content": "",
	}
	if payload == nil {
		return frame
	}
	if content, _ := payload["content"].(string); content != "" {
		frame["content"] = content
	}
	if reasoning, _ := payload["reasoning_content"].(string); reasoning != "" {
		frame["reasoning_content"] = reasoning
	}
	// 注意用「comma ok 且非 nil」而不是 != nil：
	// map 里存着一个 nil 值也是常见形态，那种情况同样算「没有」。
	if usage, ok := payload["usage"]; ok && usage != nil {
		frame["usage"] = usage
	}
	if aid, _ := payload["agent_id"].(string); aid != "" {
		frame["agent_id"] = aid
	}
	return frame
}

func (p *Plugin) cliAPIKey(s *sdk.PluginSDK) string {
	if s != nil {
		if v, _ := s.Settings().Get("api_key"); v != nil {
			if k, ok := v.(string); ok && k != "" {
				return k
			}
		}
	}
	return p.webuiAPIKey(s)
}

func (p *Plugin) webuiAPIKey(s *sdk.PluginSDK) string {
	if s == nil {
		return ""
	}
	v, _ := s.Settings().GetPlugin("webui", "api_key")
	if k, ok := v.(string); ok {
		return k
	}
	return ""
}

func (p *Plugin) handleBuiltin(conn net.Conn, line string, s *sdk.PluginSDK) bool {
	parts := strings.Fields(line)
	if len(parts) == 0 {
		return false
	}

	switch parts[0] {
	case "/help":
		p.cmdHelp(conn)
	case "/stop", "/interrupt":
		p.cmdInterrupt(conn, parts, s)
	case "/status":
		p.cmdStatus(conn, s)
	case "/kernel":
		p.cmdKernel(conn, s)
	case "/settings":
		p.cmdSettings(conn, parts, s)
	case "/plugin":
		p.cmdPlugin(conn, parts, s)
	case "/memory":
		p.cmdMemory(conn, parts, s)
	case "/knowledge":
		p.cmdKnowledge(conn, parts, s)
	case "/_ui/agents":
		p.cmdUIAgents(conn, s)
	case "/_ui/history":
		p.cmdUIHistory(conn, parts, s)
	case "/agents":
		p.cmdAgents(conn, s)
	case "/config":
		p.cmdConfig(conn, s)
	case "/tracker":
		p.cmdTracker(conn, parts, s)
	case "/adapters":
		p.cmdAdapters(conn, parts, s)
	case "/network":
		p.cmdNetwork(conn, s)
	case "/runtime":
		p.cmdRuntime(conn, s)
	case "/persona":
		p.cmdPersona(conn, parts, s)
	case "/terminals":
		p.cmdTerminals(conn, s)
	case "/cmd/history":
		p.cmdCmdHistory(conn, s)
	case "/terminal":
		p.cmdTerminal(conn, parts, s)
	case "/sudo":
		p.cmdSudo(conn, parts, s)
	default:
		return false
	}
	return true
}

func (p *Plugin) cmdHelp(conn net.Conn) {
	writeLine(conn, map[string]interface{}{
		"type": "response",
		"content": `内置命令（直接对话内核，不依赖网络）:
  /help                        显示此帮助
  /stop [消息]                 停止当前生成/发送中断消息（别名 /interrupt）
  /status                      系统运行状态
  /kernel                      内核状态（插件、工具、LLM、记忆）
  /settings                    列出所有配置（含配置项警告）
  /settings set <key> <val>    修改配置项（[ERROR] 需追加 --force 确认）
  /settings core.llm           按前缀筛选
  /plugin list                 列出所有插件
  /plugin install <url>        安装插件（需回环网络）
  /plugin remove <name>        卸载插件
  /plugin disable <name>       禁用插件
  /plugin enable <name>        启用插件
  /plugin info <name>          查看插件详情
  /plugin reload               重载插件
  /memory query <关键词>        查询图记忆
  /memory graph                导出整张图记忆快照
  /memory text [n]             最近 n 条文本记忆事件 + 统计
  /memory context [q]          组装后的记忆上下文（会注入什么）
  /memory tools                记忆工具定义 + 工具提示词
  /knowledge                   列出知识库
  /knowledge delete <name>     删除一条知识
  /knowledge stats             知识库统计
  /config [prefix]             导出内核配置（可按前缀筛选）
  /tracker                     变更追踪统计
  /tracker rollback            回滚本次会话的文件变更
  /adapters                    列出已加载的 Lua 适配器
  /adapters remove <name>      卸载适配器
  /network                     网络状态与 LLM 端点
  /runtime                     调度器/驻留子/通道拓扑快照
  /persona                     当前人格设定（/persona set <mode> [内容] 修改）
  /terminals                   终端会话列表（与 WebUI /terminals 同源）
  /cmd/history                 命令执行历史（cmd_run）
  /terminal create|write|read|close …  创建/写入/读取/关闭终端（调 agentcli 工具）
  /sudo approve|deny <id> [reason]     处理 sudo 授权请求
  /agents                      列出 Agent

其他文本直接发送给 Agent 处理。`,
	})
}

// ======== /sudo ========

// cmdSudo 处理 sudo 授权请求的批准/拒绝。
// 读循环与对话轮次解耦后，等待授权期间仍可输入本命令。
func (p *Plugin) cmdSudo(conn net.Conn, parts []string, s *sdk.PluginSDK) {
	usage := "用法: /sudo approve <request_id> [reason] | /sudo deny <request_id> [reason]"
	if len(parts) < 3 || (parts[1] != "approve" && parts[1] != "deny") {
		writeLine(conn, map[string]interface{}{"type": "response", "content": usage})
		return
	}
	id := strings.TrimSpace(parts[2])
	reason := strings.TrimSpace(strings.Join(parts[3:], " "))
	api := s.Sudo()
	if api == nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": "sudo API unavailable"})
		return
	}
	approved := parts[1] == "approve"
	if err := api.Resolve(id, sdk.SudoDecision{Approved: approved, Reason: reason}); err != nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
		return
	}
	p.broadcast(map[string]interface{}{"type": "sudo_resolved", "request_id": id, "approved": approved})
	state := "已拒绝"
	if approved {
		state = "已批准"
	}
	writeLine(conn, map[string]interface{}{
		"type":    "response",
		"content": fmt.Sprintf("sudo 请求 %s %s", id, state),
	})
}

// ======== /stop ========

// cmdInterrupt 注入用户中断。核心拦截语义（interceptLoop）：
//   - 有 LLM 在跑：cancelLLM 取消当前流式请求，中断入队，process() 以
//     [中断消息] 重启轮次（模型看到被打断的上下文 + 用户新输入）；
//   - 无 LLM 在跑：作为普通输入处理（等同发了一条消息）。
//
// 可选附带消息：/stop 换个话题（空参数 = 纯取消）。
func (p *Plugin) cmdInterrupt(conn net.Conn, parts []string, s *sdk.PluginSDK) {
	msg := strings.TrimSpace(strings.TrimPrefix(line2(parts), "/stop"))
	if alias := strings.TrimSpace(strings.TrimPrefix(line2(parts), "/interrupt")); alias != "" {
		msg = alias
	}
	// PriorityL3（交互）：/stop 是人在终端上当场下的指令，属于"需要及时处理"，
	// 不该用默认的 L1（后台）——那样它会被排在其它后台注入后面，停得不及时。
	payload := map[string]interface{}{
		"content":  msg,
		"priority": sdk.PriorityL3,
	}
	if msg == "" {
		payload["stop"] = true
	}
	s.InjectInterrupt(cliSource, cliChannel, "text", payload)
	writeLine(conn, map[string]interface{}{
		"type":    "response",
		"content": "已发送中断信号",
	})
}

// line2 将命令行参数重组为原始字符串（保留词间空格，去掉首 token）。
func line2(parts []string) string {
	if len(parts) < 2 {
		return ""
	}
	return strings.Join(parts[1:], " ")
}

// ======== /status ========

func (p *Plugin) cmdStatus(conn net.Conn, s *sdk.PluginSDK) {
	st := s.Status()
	if st == nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": "status provider not available"})
		return
	}
	ks := st.GetKernelStatus()

	// ★ 状态面已注册表化：按 key 取"段"，不再读 KernelStatus 的字段
	// （那些字段在生产下 9 个恒空、3 个是类型专属结构）。
	var llmSec sdk.LLMStatus
	_ = sectionInto(ks, "llm", &llmSec)
	var rtSec sdk.RuntimeStatus
	_ = sectionInto(ks, "runtime", &rtSec)
	var memSec sdk.MemoryStatus
	_ = sectionInto(ks, "memory", &memSec)

	llmStatus := "不可用"
	if llmSec.Available {
		llmStatus = fmt.Sprintf("%s (%d sources)", llmSec.Provider, llmSec.Sources)
	}
	memInfo := "未初始化"
	if memSec.Available {
		memInfo = fmt.Sprintf("%d entities, %d relations", memSec.EntityCount, memSec.RelationCount)
	}
	runtime := fmt.Sprintf("goroutines=%d mem=%dMB", rtSec.Goroutines, rtSec.MemoryMB)
	uptime := ks.Uptime

	writeLine(conn, map[string]interface{}{
		"type": "response",
		"content": fmt.Sprintf(`HologramAgent 内核状态
  状态:   running
  运行:   %s
  LLM:    %s
  记忆:   %s
  运行时: %s
  插件:   %d loaded
  工具:   %d registered`, uptime, llmStatus, memInfo, runtime,
			len(ks.Plugins), len(ks.Tools)),
	})
}

// ======== /kernel ========

func (p *Plugin) cmdKernel(conn net.Conn, s *sdk.PluginSDK) {
	st := s.Status()
	if st == nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": "status provider not available"})
		return
	}
	data, _ := json.MarshalIndent(st.GetKernelStatus(), "", "  ")
	writeLine(conn, map[string]interface{}{"type": "response", "content": string(data)})
}

// ======== /settings ========

func (p *Plugin) cmdSettings(conn net.Conn, parts []string, s *sdk.PluginSDK) {
	sett := s.Settings()
	if sett == nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": "config registry not available"})
		return
	}

	if len(parts) >= 2 && parts[1] == "set" {
		if len(parts) < 4 {
			writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /settings set <key> <value> [--force]"})
			return
		}
		key := parts[2]
		valParts := append([]string{}, parts[3:]...)
		force := false
		if n := len(valParts); n > 0 && valParts[n-1] == "--force" {
			force = true
			valParts = valParts[:n-1]
		}
		if len(valParts) == 0 {
			writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /settings set <key> <value> [--force]"})
			return
		}
		val := strings.Join(valParts, " ")
		fullKey := key
		if !strings.HasPrefix(fullKey, "core.") {
			fullKey = "core." + fullKey
		}
		prevStr := ""
		if prev, err := sett.GetCore(fullKey); err == nil && prev != nil {
			prevStr = fmt.Sprint(prev)
		}
		warn := sett.EvaluateConfigWarning(fullKey, val, prevStr, true)
		if warn != nil && warn.Level == sdk.ConfigWarningError && !force {
			writeLine(conn, map[string]interface{}{
				"type":  "error",
				"error": fmt.Sprintf("配置 %s 校验失败 [ERROR]: %s；确认仍要保存请追加 --force", fullKey, warn.Message),
			})
			return
		}
		if err := sett.SetCore(key, val); err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
			return
		}
		msg := fmt.Sprintf("已设置: %s = %s", key, val)
		if warn != nil && warn.Level != sdk.ConfigWarningOK {
			msg += fmt.Sprintf("\n[%s] %s: %s", warn.Level, fullKey, warn.Message)
		}
		writeLine(conn, map[string]interface{}{"type": "response", "content": msg})
		return
	}

	prefix := ""
	if len(parts) >= 2 {
		prefix = parts[1]
	}
	keys, _ := sett.ListCore(prefix)
	sort.Strings(keys)
	warnPrefix := "core."
	if prefix != "" {
		warnPrefix = prefix
		if !strings.HasPrefix(warnPrefix, "core.") {
			warnPrefix = "core." + warnPrefix
		}
	}
	warnings := sett.ConfigWarnings(warnPrefix)
	warnByKey := make(map[string]sdk.ConfigWarningReport, len(warnings))
	for _, w := range warnings {
		warnByKey[w.Key] = w
	}
	if len(keys) == 0 && len(warnings) == 0 {
		writeLine(conn, map[string]interface{}{"type": "response", "content": "无匹配配置项"})
		return
	}
	var lines []string
	seen := map[string]bool{}
	for _, k := range keys {
		v, _ := sett.GetCore(k)
		line := fmt.Sprintf("  %s = %v", k, v)
		if w, ok := warnByKey[k]; ok {
			line += fmt.Sprintf("  [%s] %s", w.Level, w.Message)
			seen[k] = true
		}
		lines = append(lines, line)
	}
	var warnLines []string
	for _, w := range warnings {
		if seen[w.Key] {
			continue
		}
		warnLines = append(warnLines, fmt.Sprintf("  [%s] %s: %s", w.Level, w.Key, w.Message))
	}
	if len(warnLines) > 0 {
		lines = append(lines, "\n配置警告:")
		lines = append(lines, warnLines...)
	}
	title := fmt.Sprintf("配置 (%d 项)", len(keys))
	if len(warnings) > 0 {
		title += fmt.Sprintf("，警告 %d 项", len(warnings))
	}
	writeLine(conn, map[string]interface{}{
		"type":    "response",
		"content": fmt.Sprintf("%s:\n%s", title, strings.Join(lines, "\n")),
	})
}

// ======== /plugin ========

func (p *Plugin) cmdPlugin(conn net.Conn, parts []string, s *sdk.PluginSDK) {
	if len(parts) < 2 {
		writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /plugin list|install <url>|remove <name>|info <name>|disable <name>|enable <name>"})
		return
	}

	pmgr := s.PluginMgr()

	switch parts[1] {
	case "list":
		if pmgr == nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": "plugin manager not available"})
			return
		}
		names := pmgr.ListLoadedPlugins()
		disabled := pmgr.ListDisabledPlugins()
		disabledNames := make(map[string]bool)
		for _, d := range disabled {
			disabledNames[d.Name] = true
		}
		all := make(map[string]string)
		for _, n := range names {
			all[n] = "\033[32m已加载\033[0m"
		}
		for _, d := range disabled {
			if _, ok := all[d.Name]; !ok {
				all[d.Name] = "\033[31m已禁用\033[0m"
			} else {
				all[d.Name] = "\033[32m已加载\033[0m (禁用将在重启后生效)"
			}
		}
		if len(all) == 0 {
			writeLine(conn, map[string]interface{}{"type": "response", "content": "无插件"})
			return
		}
		var lines []string
		for name, status := range all {
			lines = append(lines, fmt.Sprintf("  %s %s", name, status))
		}
		sort.Strings(lines)
		writeLine(conn, map[string]interface{}{
			"type":    "response",
			"content": fmt.Sprintf("插件 (%d):\n%s", len(all), strings.Join(lines, "\n")),
		})

	case "install":
		if len(parts) < 3 {
			writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /plugin install <url>"})
			return
		}
		// 与 WebUI 同一实现：插件安装/升级逻辑在 pluginmgr 插件里，它监听一个
		// 回环 HTTP 地址（默认 127.0.0.1:9876，无鉴权）。WebUI 也是转发到它，
		// 这里直连同一端点，不再只打印一句“请去 WebUI”。
		addr := "127.0.0.1:9876"
		if v, err := s.Settings().GetPlugin("pluginmgr", "http_addr"); err == nil {
			if str, ok := v.(string); ok && str != "" {
				addr = str
			}
		}
		reqBody, _ := json.Marshal(map[string]interface{}{"url": parts[2]})
		resp, err := http.Post("http://"+addr+"/plugins", "application/json", strings.NewReader(string(reqBody)))
		if err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": "无法连接 pluginmgr(" + addr + "): " + err.Error()})
			return
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		writeLine(conn, map[string]interface{}{"type": "response", "content": string(data)})

	case "remove":
		if len(parts) < 3 {
			writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /plugin remove <name>"})
			return
		}
		if pmgr == nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": "plugin manager not available"})
			return
		}
		name := parts[2]
		dir := pmgr.PluginDir()
		if dir == "" {
			writeLine(conn, map[string]interface{}{"type": "error", "error": "plugin dir not configured"})
			return
		}
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
			return
		}
		// 同步清理禁用表
		_ = pmgr.EnablePlugin(name)
		writeLine(conn, map[string]interface{}{"type": "response", "content": fmt.Sprintf("插件 %s 已删除，执行 /plugin reload 生效", name)})

	case "info":
		if len(parts) < 3 {
			writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /plugin info <name>"})
			return
		}
		if pmgr == nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": "plugin manager not available"})
			return
		}
		name := parts[2]
		metas := pmgr.PluginMetas()
		meta, hasMeta := metas[name]
		loaded := false
		for _, n := range pmgr.ListLoadedPlugins() {
			if n == name {
				loaded = true
				break
			}
		}
		if loaded {
			display := name
			if hasMeta && meta.NameZh != "" {
				display = meta.NameZh
			}
			writeLine(conn, map[string]interface{}{"type": "response", "content": fmt.Sprintf("名称: %s (%s)\n状态: 已加载", display, name)})
			return
		}
		if pmgr.IsPluginDisabled(name) {
			writeLine(conn, map[string]interface{}{"type": "response", "content": fmt.Sprintf("插件 %q 已禁用", name)})
			return
		}
		writeLine(conn, map[string]interface{}{"type": "response", "content": fmt.Sprintf("插件 %q 未安装", name)})

	case "disable":
		if len(parts) < 3 {
			writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /plugin disable <name>"})
			return
		}
		if pmgr == nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": "plugin manager not available"})
			return
		}
		if err := pmgr.DisablePlugin(parts[2], "cli"); err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
			return
		}
		writeLine(conn, map[string]interface{}{"type": "response", "content": fmt.Sprintf("插件 %s 已禁用", parts[2])})

	case "enable":
		if len(parts) < 3 {
			writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /plugin enable <name>"})
			return
		}
		if pmgr == nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": "plugin manager not available"})
			return
		}
		if err := pmgr.EnablePlugin(parts[2]); err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
			return
		}
		writeLine(conn, map[string]interface{}{"type": "response", "content": fmt.Sprintf("插件 %s 已启用", parts[2])})

	case "reload":
		if pmgr == nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": "plugin manager not available"})
			return
		}
		if _, err := pmgr.ReloadPlugins(); err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
			return
		}
		writeLine(conn, map[string]interface{}{"type": "response", "content": "插件已重载"})

	default:
		writeLine(conn, map[string]interface{}{"type": "response", "content": "未知: /plugin " + parts[1] + "。支持: list, install, remove, info, disable, enable, reload"})
	}
}

// ======== /memory ========

// writeJSONContent 把一个结构以缩进 JSON 写入 response 帧。
// CLI 与 WebUI 对齐的口径：结构化数据一律 JSON（带缩进便于人读），
// 不再每个子命令各拼一种文本格式。
func writeJSONContent(conn net.Conn, v interface{}) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
		return
	}
	writeLine(conn, map[string]interface{}{"type": "response", "content": string(data)})
}

func (p *Plugin) cmdMemory(conn net.Conn, parts []string, s *sdk.PluginSDK) {
	sub := ""
	if len(parts) >= 2 {
		sub = parts[1]
	}
	switch sub {
	case "query":
		if len(parts) < 3 {
			writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /memory query <关键词>"})
			return
		}
		q := strings.Join(parts[2:], " ")
		dataDir := s.Settings().DataDir()
		entities, relations, err := queryMemory(dataDir, []string{q}, 2)
		if err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
			return
		}
		writeJSONContent(conn, map[string]interface{}{
			"entities":  entities,
			"relations": relations,
		})
	case "graph":
		data, err := memoryStats(s.Settings().DataDir())
		if err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
			return
		}
		writeJSONContent(conn, data)
	case "text":
		n := 20
		if len(parts) >= 3 {
			if v, err := strconv.Atoi(parts[2]); err == nil && v > 0 {
				n = v
			}
		}
		events, stats, err := recentTextEvents(s.Settings().DataDir(), n)
		if err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
			return
		}
		writeJSONContent(conn, map[string]interface{}{
			"events": events,
			"stats":  stats,
		})
	case "context":
		// ★ 上下文拼装是**内核 agentloop 的事**（谁的预算、谁的渲染），
		//   CLI 不再复刻那份逻辑。要看去调 `stablemem_*` 工具或看 /status。
		writeLine(conn, map[string]interface{}{"type": "response",
			"content": "已废弃：上下文拼装归 agent 自己的 agentloop。用 stablemem_recall 工具或 /status 查看。"})
	case "tools":
		writeLine(conn, map[string]interface{}{"type": "response",
			"content": "已废弃：工具表归内核注册表。用 /status 或 get_plugin_tools 查看。"})
	default:
		writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /memory query <关键词> | /memory graph | /memory text [n] | /memory context [q] | /memory tools"})
	}
}

// ======== /knowledge ========

func (p *Plugin) cmdKnowledge(conn net.Conn, parts []string, s *sdk.PluginSDK) {
	ks := s.Knowledge()
	if ks == nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": "knowledge not available"})
		return
	}
	sub := "list"
	if len(parts) >= 2 {
		sub = parts[1]
	}
	switch sub {
	case "list":
		items, err := ks.List()
		if err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
			return
		}
		writeJSONContent(conn, items)
	case "delete", "remove":
		if len(parts) < 3 {
			writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /knowledge delete <name>"})
			return
		}
		if err := ks.Remove(parts[2]); err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
			return
		}
		writeLine(conn, map[string]interface{}{"type": "response", "content": "已删除知识: " + parts[2]})
	case "stats":
		writeJSONContent(conn, ks.Stats())
	default:
		writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /knowledge | /knowledge delete <name> | /knowledge stats"})
	}
}

// ======== /config ========

func (p *Plugin) cmdConfig(conn net.Conn, s *sdk.PluginSDK) {
	cfg := s.Config()
	if cfg == nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": "config not available"})
		return
	}
	writeJSONContent(conn, cfg.Get())
}

// ======== /tracker ========

func (p *Plugin) cmdTracker(conn net.Conn, parts []string, s *sdk.PluginSDK) {
	tr := s.Tracker()
	if tr == nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": "tracker not available"})
		return
	}
	if len(parts) >= 2 && parts[1] == "rollback" {
		if err := tr.Rollback(); err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
			return
		}
		writeLine(conn, map[string]interface{}{"type": "response", "content": "已回滚文件变更"})
		return
	}
	writeJSONContent(conn, map[string]interface{}{
		"stats":       tr.Stats(),
		"has_changes": tr.HasChanges(),
		"changesets":  tr.ChangeSets(),
	})
}

// ======== /adapters ========

func (p *Plugin) cmdAdapters(conn net.Conn, parts []string, s *sdk.PluginSDK) {
	ad := s.Adapter()
	if ad == nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": "lua adapter not available"})
		return
	}
	if len(parts) >= 3 && (parts[1] == "remove" || parts[1] == "delete") {
		if err := ad.Remove(parts[2]); err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
			return
		}
		writeLine(conn, map[string]interface{}{"type": "response", "content": "已卸载适配器: " + parts[2]})
		return
	}
	writeJSONContent(conn, map[string]interface{}{"adapters": ad.List()})
}

// ======== /persona ========

// cmdPersona 与 WebUI 的 GET/POST /api/v1/persona 同口径。
// 人格的读写落在 core.agent.personal_prompt / core.internal.persona_initialized
// 两个配置键上，而插件 SDK 的 Settings() 恰好满足 internal/config.PersonaKV
// （GetCore/SetCore）—— WebUI 也是直接把 settings 传进去的，所以内部插件同样能做。
func (p *Plugin) cmdPersona(conn net.Conn, parts []string, s *sdk.PluginSDK) {
	sett := s.Settings()
	if sett == nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": "settings not available"})
		return
	}
	if len(parts) >= 2 && parts[1] == "set" {
		if len(parts) < 3 {
			writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /persona set default|custom|later [内容]"})
			return
		}
		mode := parts[2]
		content := strings.Join(parts[3:], " ")
		restart, err := config.SetPersonaKV(sett, mode, content)
		if err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
			return
		}
		writeJSONContent(conn, map[string]interface{}{
			"status": "ok", "mode": mode, "restart_required": restart,
		})
		return
	}
	// 存在人格文件时它优先（与 WebUI 一致，路径取 core.daemon.data_dir）
	fileOverride := false
	if v, err := sett.GetCore("core.daemon.data_dir"); err == nil {
		if dir, ok := v.(string); ok && dir != "" {
			if _, statErr := os.Stat(filepath.Join(dir, "personal", "personal.md")); statErr == nil {
				fileOverride = true
			}
		}
	}
	writeJSONContent(conn, map[string]interface{}{
		"initialized":    config.PersonaInitializedKV(sett),
		"current_prompt": config.CurrentPersonaKV(sett),
		"file_override":  fileOverride,
	})
}

// ======== /runtime ========

// cmdRuntime 与 WebUI 的 GET /api/v1/runtime 同口径。
// 数据来自 SDK 已经对内部插件开放的 KernelStatus（s.Status().GetKernelStatus()），
// 不是 WebUI 专属：Scheduler / Residents / Channels / InputChannels 都在里面。
// 之前 CLI 没接这一条，是漏接，不是没开放。
func (p *Plugin) cmdRuntime(conn net.Conn, s *sdk.PluginSDK) {
	st := s.Status()
	if st == nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": "status provider not available"})
		return
	}
	ks := st.GetKernelStatus()
	if ks == nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": "kernel status not available"})
		return
	}
	writeJSONContent(conn, map[string]interface{}{
		"uptime":         ks.Uptime,
		"agent_id":       ks.AgentID,
		"scheduler":      sectionRaw(ks, "scheduler"),
		"residents":      sectionRaw(ks, "resident"),
		"channels":       ks.Channels,
		"input_channels": ks.InputChannels,
	})
}

// ======== /network ========

// cmdNetwork 与 WebUI 的 GET /api/v1/network 同口径：网络状态 + LLM 端点。
func (p *Plugin) cmdNetwork(conn net.Conn, s *sdk.PluginSDK) {
	var endpoints interface{}
	if cfg := s.Config(); cfg != nil {
		if c := cfg.Get(); c != nil {
			endpoints = c.Defaults.LLMEndpoints
		}
	}
	writeJSONContent(conn, map[string]interface{}{
		"network_status": "monitoring",
		"endpoints":      endpoints,
	})
}

// ======== /agents ========

// cmdAgents 与 WebUI 的 GET /api/v1/agents 同口径：返回受监管的 agent 列表。
// 之前只回了内核自己的 agent_id，驻留子信息全丢——而这正是 supervisor 对插件
// 已经开放的 ListAgents()。
func (p *Plugin) cmdAgents(conn net.Conn, s *sdk.PluginSDK) {
	if sup := s.Supervisor(); sup != nil {
		if agents := sup.ListAgents(); len(agents) > 0 {
			writeJSONContent(conn, map[string]interface{}{"agents": agents})
			return
		}
	}
	// 退化：supervisor 不可用时至少给出内核 agent_id
	st := s.Status()
	if st == nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": "status provider not available"})
		return
	}
	ks := st.GetKernelStatus()
	writeJSONContent(conn, map[string]interface{}{"agents": []interface{}{map[string]string{"id": ks.AgentID, "state": "running"}}})
}

// ======== /_ui/agents /_ui/history（CLI 客户端侧边栏数据源） ========

// cmdUIAgents 返回 WebUI /api/v1/runtime 同形的 agents + input_channels 快照。
func (p *Plugin) cmdUIAgents(conn net.Conn, s *sdk.PluginSDK) {
	st := s.Status()
	if st == nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": "status provider not available"})
		return
	}
	ks := st.GetKernelStatus()
	if ks == nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": "kernel status not available"})
		return
	}
	agentsRaw := json.RawMessage(sectionRaw(ks, "agents"))
	if len(agentsRaw) == 0 || string(agentsRaw) == "null" {
		agentsRaw = json.RawMessage(fmt.Sprintf(`{"root_id":%q,"agents":[{"id":%q,"type":"main","state":"running","child":false}]}`, ks.AgentID, ks.AgentID))
	}
	payload := map[string]interface{}{
		"agent_id":       ks.AgentID,
		"agents":         agentsRaw,
		"input_channels": ks.InputChannels,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
		return
	}
	writeLine(conn, map[string]interface{}{"type": "ui_agents", "content": string(data)})
}

// cmdUIHistory 从 WebUI 聊天记录文件读取指定 agent 的历史（分页尾部），
// 供 CLI 侧边栏切换 agent 时显示历史记录。远程模式由 WebUI HTTP 直接提供。
func (p *Plugin) cmdUIHistory(conn net.Conn, parts []string, s *sdk.PluginSDK) {
	root := ""
	if st := s.Status(); st != nil {
		if ks := st.GetKernelStatus(); ks != nil {
			root = ks.AgentID
		}
	}
	if root == "" {
		root = "main"
	}
	agent := root
	if len(parts) >= 2 && strings.TrimSpace(parts[1]) != "" {
		agent = strings.TrimSpace(parts[1])
	}
	limit := 40
	if len(parts) >= 3 {
		if n, err := strconv.Atoi(parts[2]); err == nil && n > 0 {
			limit = n
		}
	}
	path := cliHistoryPath(s)
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		log.Printf("[cli] read history %s: %v", path, err)
	}
	var msgs []map[string]interface{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &msgs)
	}
	filtered := make([]map[string]interface{}, 0, len(msgs))
	for _, m := range msgs {
		aid, _ := m["agent_id"].(string)
		match := false
		if agent == "main" || agent == root {
			match = aid == "" || aid == "main" || aid == root
		} else {
			match = aid == agent
		}
		if match {
			filtered = append(filtered, m)
		}
	}
	if len(filtered) > limit {
		filtered = filtered[len(filtered)-limit:]
	}
	data, err := json.Marshal(map[string]interface{}{"messages": filtered, "agent_id": agent})
	if err != nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
		return
	}
	writeLine(conn, map[string]interface{}{
		"type":     "ui_history",
		"agent_id": agent,
		"content":  string(data),
	})
}

func cliHistoryPath(s *sdk.PluginSDK) string {
	dataDir := ""
	setting := ""
	if s != nil && s.Settings() != nil {
		// 与 webui 插件同源：优先 core.daemon.data_dir，缺失再退回内核数据目录。
		if v, err := s.Settings().GetCore("daemon.data_dir"); err == nil && v != nil {
			dataDir, _ = v.(string)
		}
		if dataDir == "" {
			dataDir = s.Settings().DataDir()
		}
		if v, err := s.Settings().GetPlugin("webui", "history_file"); err == nil && v != nil {
			setting, _ = v.(string)
		}
	}
	setting = strings.TrimSpace(setting)
	if setting != "" {
		if filepath.IsAbs(setting) {
			return setting
		}
		if dataDir == "" {
			dataDir = os.TempDir()
		}
		return filepath.Join(dataDir, setting)
	}
	if dataDir == "" {
		dataDir = os.TempDir()
	}
	return filepath.Join(dataDir, "webui_chat_history.json")
}

// ======== /terminals /cmd/history /terminal ========

// 终端视图：订阅事件总线攒的（与 WebUI 共用 internal/pluginview 实现）。
// 状态真值在 agentcli；内核不参与终端语义。

// cmdTerminals 返回终端会话快照，与 WebUI 的 GET /api/v1/terminals 同口径。
func (p *Plugin) cmdTerminals(conn net.Conn, s *sdk.PluginSDK) {
	if p.termView == nil {
		writeJSONContent(conn, map[string]interface{}{"terminals": []interface{}{}})
		return
	}
	terms, _ := p.termView.Snapshot()
	if terms == nil {
		terms = []sdk.TerminalStatus{}
	}
	writeJSONContent(conn, map[string]interface{}{"terminals": terms})
}

// cmdCmdHistory 返回命令历史快照，与 WebUI 的 GET /api/v1/cmd/history 同口径。
func (p *Plugin) cmdCmdHistory(conn net.Conn, s *sdk.PluginSDK) {
	if p.termView == nil {
		writeJSONContent(conn, map[string]interface{}{"history": []interface{}{}})
		return
	}
	_, cmds := p.termView.Snapshot()
	if cmds == nil {
		cmds = []sdk.CmdExecStatus{}
	}
	writeJSONContent(conn, map[string]interface{}{"history": cmds})
}

// cmdTerminal 通过 ToolAPI.ExecuteTool 调 agentcli 的终端工具。
// 终端本体属于 agentcli 插件（terminal_create/write/read/close），SDK 的
// ToolAPI.ExecuteTool 已允许跨插件调用工具，所以 CLI 不必新增接口就能开/写/读/关。
func (p *Plugin) cmdTerminal(conn net.Conn, parts []string, s *sdk.PluginSDK) {
	if len(parts) < 2 {
		writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /terminal create <命令> | write <id> <输入> | read <id> | close <id>"})
		return
	}
	tools := s.Tool()
	if tools == nil {
		writeLine(conn, map[string]interface{}{"type": "error", "error": "tool api not available"})
		return
	}
	switch parts[1] {
	case "create":
		if len(parts) < 3 {
			writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /terminal create <命令>"})
			return
		}
		res, err := tools.ExecuteTool("terminal_create", map[string]interface{}{"command": strings.Join(parts[2:], " ")})
		if err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
			return
		}
		writeJSONContent(conn, res)
	case "write":
		if len(parts) < 4 {
			writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /terminal write <id> <输入>"})
			return
		}
		res, err := tools.ExecuteTool("terminal_write", map[string]interface{}{
			"id": parts[2], "input": strings.Join(parts[3:], " "),
		})
		if err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
			return
		}
		writeJSONContent(conn, res)
	case "read", "close":
		if len(parts) < 3 {
			writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /terminal " + parts[1] + " <id>"})
			return
		}
		res, err := tools.ExecuteTool("terminal_"+parts[1], map[string]interface{}{"id": parts[2]})
		if err != nil {
			writeLine(conn, map[string]interface{}{"type": "error", "error": err.Error()})
			return
		}
		writeJSONContent(conn, res)
	default:
		writeLine(conn, map[string]interface{}{"type": "response", "content": "用法: /terminal create|write|read|close …"})
	}
}

// ======== helpers ========

// truncateOneLine 将多行文本压成单行并按 rune 截断，用于事件结果预览。
func truncateOneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > max {
		return string(r[:max]) + "…"
	}
	return s
}

func writeLine(conn net.Conn, v interface{}) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	data = append(data, '\n')
	conn.Write(data)
}

func (p *Plugin) Stop() error {
	for _, unsub := range p.termUnsubs {
		if unsub != nil {
			unsub()
		}
	}
	p.termUnsubs = nil

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ln != nil {
		p.ln.Close()
	}
	p.wg.Wait()
	os.Remove(p.socket)
	return nil
}

// sectionRaw 取一个已注册状态段的原始 JSON（未注册 ⇒ nil）。
// ★ 消费方按 key 取、自己解码：状态面的结构由**持有者**定义，
// 基座不承诺字段名（它连"有哪些段"都不知道）。
func sectionRaw(ks *sdk.KernelStatus, key string) json.RawMessage {
	if ks == nil || ks.Sections == nil {
		return nil
	}
	return ks.Sections[key]
}

// sectionInto 把一个已注册状态段解码进 out（未注册或解码失败 ⇒ false）。
func sectionInto(ks *sdk.KernelStatus, key string, out any) bool {
	raw := sectionRaw(ks, key)
	if raw == nil {
		return false
	}
	return json.Unmarshal(raw, out) == nil
}
