package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
	"golang.org/x/sys/unix"

	"github.com/JianFeeeee/HologramAgent/internal/meta"
)

// ---------- 颜色 ----------
const (
	colReset   = "\x1b[0m"
	colBold    = "\x1b[1m"
	colDim     = "\x1b[2m"
	colRed     = "\x1b[31m"
	colGreen   = "\x1b[32m"
	colYellow  = "\x1b[33m"
	colBlue    = "\x1b[34m"
	colMagenta = "\x1b[35m"
	colCyan    = "\x1b[36m"
	colWhite   = "\x1b[37m"
	colGray    = "\x1b[90m"
	colBar     = "\x1b[7;36m"
)

// ---------- 事件 ----------
type daemonEventMsg struct{ ev daemonEvent }

type daemonClosedMsg struct{ err error }

type historyResultMsg struct {
	agent string
	gen   int
	limit int
	page  *HistoryPage
	err   error
}

type agentsResultMsg struct {
	agents []AgentSummary
	err    error
}

type chatPostMsg struct{ err error }

type uploadResultMsg struct {
	res    *UploadResult
	err    error
	hadMsg bool
	msg    string
	path   string
}

type sseStatusMsg struct {
	agent     string
	connected bool
	err       string
}

type sseDataMsg struct {
	agent string
	event string
	data  string
	id    string
}

type keyMsg struct{ key string }

type sizeMsg struct{}

type pushEntry struct {
	time int64
	typ  string
	text string
	file bool
}

type sline struct {
	text  string
	color string
}

// hubStateView 是 TUI 从 daemon state 事件拼出来的本地快照。
type hubStateView struct {
	Time         int64
	Telemetry    *Telemetry
	Bridge       BridgeStatus
	Chat         ChatActivity
	ClipboardLen int
	Overlay      *OverlayMeta
}

type daemonEvent struct {
	Type         string          `json:"type"`
	Time         int64           `json:"time"`
	Telemetry    *Telemetry      `json:"telemetry"`
	Bridge       BridgeStatus    `json:"bridge"`
	Chat         ChatActivity    `json:"chat"`
	ClipboardLen int             `json:"clipboard_len"`
	Overlay      json.RawMessage `json:"overlay"`
	DaemonUptime float64         `json:"daemon_uptime"`

	ReqID   string `json:"req_id"`
	Typ     string `json:"typ"`
	Payload string `json:"payload"`
	Meta    string `json:"meta"`
	Kind    string `json:"kind"`
	Mime    string `json:"mime"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Text    string `json:"text"`
	Message string `json:"message"`
	Length  int    `json:"length"`
}

type tuiModel struct {
	cfg     *Config
	cfgPath string
	api     *API
	out     *os.File

	conn    net.Conn
	writeMu sync.Mutex

	events     chan interface{}
	rootCtx    context.Context
	rootCancel context.CancelFunc

	agent        string
	hub          hubStateView
	hubConnected bool
	sseConnected bool
	sseErr       string
	hadSSEError  bool
	sseCancel    context.CancelFunc
	historyGen   int
	historyLimit int

	msgs            []ChatMsg
	streamText      string
	streamReasoning string
	streamTools     []ChatToolCall
	toolLines       []string
	busy            bool
	stage           string
	hubBusy         bool
	hubStage        string

	input   []rune
	cursor  int
	history []string
	histIdx int

	scroll  int
	overlay *OverlayState

	pushLog  []pushEntry
	notice   string
	noticeAt time.Time
	showHelp bool

	width  int
	height int

	quit     bool
	fatal    error
	prevClip int
}

func newTUIModel(cfg *Config, cfgPath string, conn net.Conn) *tuiModel {
	ctx, cancel := context.WithCancel(context.Background())
	agent := cfg.ChatAgent
	if agent == "" {
		agent = "main"
	}
	limit := cfg.HistoryLimit
	if limit <= 0 {
		limit = 60
	}
	// ChatAgent 也用于 daemon 展示；若为空则记录默认值。
	cfg.ChatAgent = agent
	return &tuiModel{
		cfg:          cfg,
		cfgPath:      cfgPath,
		api:          NewAPI(cfg.ServerURL, cfg.APIKey),
		out:          os.Stdout,
		conn:         conn,
		events:       make(chan interface{}, 4096),
		rootCtx:      ctx,
		rootCancel:   cancel,
		agent:        agent,
		historyLimit: limit,
		width:        80,
		height:       24,
	}
}

func (m *tuiModel) emit(ev interface{}) {
	select {
	case m.events <- ev:
	case <-m.rootCtx.Done():
	}
}

func (m *tuiModel) close() {
	m.rootCancel()
	if m.sseCancel != nil {
		m.sseCancel()
	}
	if m.conn != nil {
		_ = m.conn.Close()
	}
}

// startGoroutines 启动 daemon 读、键盘读、SSE 与窗口尺寸监听。
func (m *tuiModel) startGoroutines(tty *os.File) {
	go m.readHub()
	go m.keyLoop(tty)
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGWINCH, syscall.SIGINT, syscall.SIGTERM)
		defer signal.Stop(sig)
		for {
			select {
			case <-sig:
				m.emit(sizeMsg{})
			case <-m.rootCtx.Done():
				return
			}
		}
	}()
	m.startSSE()
	m.loadHistoryAsync(m.historyLimit)
}

func (m *tuiModel) readHub() {
	sc := bufio.NewScanner(m.conn)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev daemonEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		m.emit(daemonEventMsg{ev: ev})
	}
	m.emit(daemonClosedMsg{err: sc.Err()})
}

func (m *tuiModel) run() error {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case ev := <-m.events:
			m.handleEvent(ev)
		case <-ticker.C:
			m.onTick()
		}
		for {
			select {
			case ev := <-m.events:
				m.handleEvent(ev)
				continue
			default:
			}
			break
		}
		if m.fatal != nil {
			return m.fatal
		}
		if m.quit {
			return nil
		}
		m.render()
	}
}

func (m *tuiModel) onTick() {
	if m.notice != "" && time.Since(m.noticeAt) > 7*time.Second {
		m.notice = ""
	}
}

func (m *tuiModel) setNotice(s string) {
	m.notice = s
	m.noticeAt = time.Now()
}

func (m *tuiModel) sendHub(req map[string]interface{}) {
	raw, err := json.Marshal(req)
	if err != nil {
		return
	}
	m.writeMu.Lock()
	_ = m.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_, err = m.conn.Write(append(raw, '\n'))
	m.writeMu.Unlock()
	if err != nil {
		m.setNotice("daemon 写入失败: " + err.Error())
	}
}

func (m *tuiModel) setHubStage(stage string, busy bool) {
	if m.hubStage == stage && m.hubBusy == busy {
		return
	}
	m.hubStage = stage
	m.hubBusy = busy
	m.sendHub(map[string]interface{}{
		"op": "activity", "stage": stage, "agent": m.agent, "busy": busy,
	})
}

func (m *tuiModel) startSSE() {
	if m.sseCancel != nil {
		m.sseCancel()
	}
	ctx, cancel := context.WithCancel(m.rootCtx)
	m.sseCancel = cancel
	agent := m.agent
	go func() {
		backoff := 2 * time.Second
		lastID := ""
		for ctx.Err() == nil {
			connected := false
			err := m.api.StreamSSEWithReady(ctx, agent, lastID,
				func() {
					connected = true
					m.emit(sseStatusMsg{agent: agent, connected: true})
				},
				func(event, data, id string) {
					if id != "" {
						lastID = id
					}
					connected = true
					m.emit(sseDataMsg{agent: agent, event: event, data: data, id: id})
				})
			if ctx.Err() != nil {
				return
			}
			errText := "SSE 连接结束"
			if err != nil && !errors.Is(err, io.EOF) {
				errText = err.Error()
			}
			m.emit(sseStatusMsg{agent: agent, connected: false, err: errText})
			wait := backoff
			if connected {
				backoff = 2 * time.Second
				wait = 2 * time.Second
			} else {
				backoff = nextBackoff(backoff)
			}
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
}

func (m *tuiModel) loadHistoryAsync(limit int) {
	if limit <= 0 {
		limit = m.historyLimit
	}
	m.historyGen++
	gen := m.historyGen
	agent := m.agent
	go func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 20*time.Second)
		defer cancel()
		page, err := m.api.History(ctx, agent, 0, false, limit)
		m.emit(historyResultMsg{agent: agent, gen: gen, limit: limit, page: page, err: err})
	}()
}

// ---------- 终端原始模式与尺寸 ----------

func makeRaw(fd int) (*unix.Termios, error) {
	old, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return nil, err
	}
	raw := *old
	raw.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	raw.Oflag &^= unix.OPOST
	raw.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	raw.Cflag &^= unix.CSIZE | unix.PARENB
	raw.Cflag |= unix.CS8
	raw.Cc[unix.VMIN] = 1
	raw.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &raw); err != nil {
		return nil, err
	}
	return old, nil
}

func restoreRaw(fd int, old *unix.Termios) {
	if old == nil {
		return
	}
	_ = unix.IoctlSetTermios(fd, unix.TCSETS, old)
}

func terminalSize(fd int) (int, int, bool) {
	ws, err := unix.IoctlGetWinsize(fd, unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 || ws.Row == 0 {
		return 0, 0, false
	}
	return int(ws.Col), int(ws.Row), true
}

func waitReadable(fd int, timeout time.Duration) bool {
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, int(timeout/time.Millisecond))
	return err == nil && n > 0
}

// ---------- 键盘读取 ----------

func (m *tuiModel) keyLoop(tty *os.File) {
	fd := int(tty.Fd())
	br := bufio.NewReaderSize(tty, 4096)
	for {
		if m.rootCtx.Err() != nil {
			return
		}
		if br.Buffered() == 0 && !waitReadable(fd, 200*time.Millisecond) {
			continue
		}
		key, err := readTerminalKey(br, fd)
		if err != nil {
			if errors.Is(err, io.EOF) || m.rootCtx.Err() != nil {
				return
			}
			m.emit(daemonClosedMsg{err: fmt.Errorf("键盘读取失败: %w", err)})
			return
		}
		if key != "" {
			m.emit(keyMsg{key: key})
		}
	}
}

func readTerminalKey(br *bufio.Reader, fd int) (string, error) {
	b, err := br.ReadByte()
	if err != nil {
		return "", err
	}
	switch b {
	case 3:
		return "ctrl+c", nil
	case 4:
		return "ctrl+d", nil
	case 18:
		return "ctrl+r", nil
	case 21:
		return "ctrl+u", nil
	case 23:
		return "ctrl+w", nil
	case 12:
		return "ctrl+l", nil
	case 9:
		return "tab", nil
	case 13, 10:
		return "enter", nil
	case 8, 127:
		return "backspace", nil
	case 27:
		if br.Buffered() == 0 && !waitReadable(fd, 40*time.Millisecond) {
			return "esc", nil
		}
		b2, err := br.ReadByte()
		if err != nil {
			return "esc", nil
		}
		if b2 != '[' && b2 != 'O' {
			return "esc", nil
		}
		var seq []byte
		for len(seq) < 32 {
			c, err := br.ReadByte()
			if err != nil {
				return "esc", err
			}
			seq = append(seq, c)
			if c >= 0x40 && c <= 0x7E {
				break
			}
		}
		s := string(seq)
		if s == "200~" {
			var data []byte
			limit := 1 << 20
			for len(data) < limit {
				c, err := br.ReadByte()
				if err != nil {
					break
				}
				data = append(data, c)
				if bytes.HasSuffix(data, []byte("\x1b[201~")) {
					data = data[:len(data)-6]
					break
				}
			}
			txt := strings.ReplaceAll(string(data), "\r\n", "\n")
			txt = strings.ReplaceAll(txt, "\r", "\n")
			return "paste:" + txt, nil
		}
		params := s
		final := byte(0)
		if len(s) > 0 {
			params = s[:len(s)-1]
			final = s[len(s)-1]
		}
		base := params
		if i := strings.Index(base, ";"); i >= 0 {
			base = base[:i]
		}
		switch final {
		case 'A':
			return "up", nil
		case 'B':
			return "down", nil
		case 'C':
			return "right", nil
		case 'D':
			return "left", nil
		case 'H':
			return "home", nil
		case 'F':
			return "end", nil
		case '~':
			switch base {
			case "1", "7":
				return "home", nil
			case "4", "8":
				return "end", nil
			case "3":
				return "delete", nil
			case "5":
				return "pgup", nil
			case "6":
				return "pgdn", nil
			}
		}
		return "", nil
	}
	if b >= 0x80 {
		n := 0
		switch {
		case b&0xE0 == 0xC0:
			n = 2
		case b&0xF0 == 0xE0:
			n = 3
		case b&0xF8 == 0xF0:
			n = 4
		default:
			return "", nil
		}
		buf := []byte{b}
		for i := 1; i < n; i++ {
			c, err := br.ReadByte()
			if err != nil {
				return "", err
			}
			buf = append(buf, c)
		}
		if utf8.Valid(buf) {
			return "text:" + string(buf), nil
		}
		return "", nil
	}
	if b < 32 {
		return "", nil
	}
	return "text:" + string(b), nil
}

// ---------- 守护进程连接（必要时自动拉起）----------

func ensureDaemon(cfg *Config, configFlag string) (net.Conn, error) {
	if conn, err := net.DialTimeout("unix", cfg.SocketPath, 300*time.Millisecond); err == nil {
		return conn, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	args := []string{}
	if strings.TrimSpace(configFlag) != "" {
		args = append(args, "-config", strings.TrimSpace(configFlag))
	}
	args = append(args, "daemon")
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, err
	}
	logPath := filepath.Join(cfg.DataDir, "daemon.log")
	lf, lerr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	// exe 来自 os.Executable() 并已解析绝对路径；argv 为固定 daemon 子命令与单个配置路径，不经 shell。
	// nosemgrep: dangerous-exec-command
	// #nosec G204 -- 重新执行自身以拉起共享 daemon，参数无 shell 拼接
	cmd := exec.Command(exe, args...)
	if lerr == nil {
		cmd.Stdout = lf
		cmd.Stderr = lf
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		if lf != nil {
			_ = lf.Close()
		}
		return nil, fmt.Errorf("启动共享 daemon 失败: %w", err)
	}
	go func() {
		_ = cmd.Wait()
		if lf != nil {
			_ = lf.Close()
		}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if conn, err := net.DialTimeout("unix", cfg.SocketPath, 300*time.Millisecond); err == nil {
			return conn, nil
		}
		time.Sleep(120 * time.Millisecond)
	}
	return nil, fmt.Errorf("无法连接共享 daemon（日志: %s）", logPath)
}

func runTUI(cfg *Config, cfgPath, configFlag string) error {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("打开终端失败: %w", err)
	}
	defer tty.Close()
	fd := int(tty.Fd())
	old, err := makeRaw(fd)
	if err != nil {
		return fmt.Errorf("设置终端原始模式失败: %w", err)
	}
	defer restoreRaw(fd, old)

	fmt.Fprint(tty, "\x1b[?1049h\x1b[?25l\x1b[2J\x1b[H")
	defer fmt.Fprint(tty, "\x1b[0m\x1b[?25h\x1b[?1049l")

	conn, err := ensureDaemon(cfg, configFlag)
	if err != nil {
		return err
	}
	m := newTUIModel(cfg, cfgPath, conn)
	m.out = tty
	defer m.close()
	if w, h, ok := terminalSize(fd); ok {
		m.width = w
		m.height = h
	}
	m.startGoroutines(tty)
	return m.run()
}

// ---------- 事件分发 ----------

func (m *tuiModel) handleEvent(ev interface{}) {
	switch x := ev.(type) {
	case keyMsg:
		m.handleKey(x.key)
	case sizeMsg:
		if w, h, ok := terminalSize(int(m.out.Fd())); ok {
			m.width = w
			m.height = h
		}
	case daemonEventMsg:
		m.handleHubEvent(x.ev)
	case daemonClosedMsg:
		if x.err != nil {
			m.fatal = fmt.Errorf("daemon 连接断开: %v", x.err)
		} else {
			m.fatal = errors.New("daemon 连接已断开")
		}
	case historyResultMsg:
		m.applyHistory(x)
	case agentsResultMsg:
		m.applyAgents(x)
	case chatPostMsg:
		if x.err != nil {
			m.busy = false
			m.stage = "idle"
			m.setHubStage("idle", false)
			m.addSystem("发送失败: " + x.err.Error())
			m.setNotice("发送失败")
		}
	case uploadResultMsg:
		m.handleUploadResult(x)
	case asyncNoticeMsg:
		if x.system != "" {
			m.addSystem(x.system)
		}
		if x.notice != "" {
			m.setNotice(x.notice)
		}
	case sseStatusMsg:
		if x.agent != m.agent {
			return
		}
		m.sseConnected = x.connected
		if x.connected {
			m.sseErr = ""
			if m.hadSSEError && !m.busy {
				m.hadSSEError = false
				m.loadHistoryAsync(m.historyLimit)
			}
		} else {
			m.sseErr = x.err
			m.hadSSEError = true
		}
	case sseDataMsg:
		if x.agent != m.agent {
			return
		}
		m.handleSSE(x.event, x.data)
	}
}

func (m *tuiModel) addSystem(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	m.msgs = append(m.msgs, ChatMsg{Role: "system", Content: text, Time: time.Now().Format(time.RFC3339)})
}

func (m *tuiModel) addPush(typ, text string, file bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	m.pushLog = append(m.pushLog, pushEntry{time: time.Now().UnixMilli(), typ: typ, text: text, file: file})
	if len(m.pushLog) > 40 {
		m.pushLog = m.pushLog[len(m.pushLog)-40:]
	}
}

func (m *tuiModel) handleHubEvent(ev daemonEvent) {
	switch ev.Type {
	case "state":
		m.hubConnected = true
		m.hub.Time = ev.Time
		if ev.Telemetry != nil {
			m.hub.Telemetry = ev.Telemetry
		}
		m.hub.Bridge = ev.Bridge
		m.hub.Chat = ev.Chat
		m.hub.ClipboardLen = ev.ClipboardLen
		if len(ev.Overlay) > 0 && string(ev.Overlay) != "null" {
			var meta OverlayMeta
			if json.Unmarshal(ev.Overlay, &meta) == nil {
				m.hub.Overlay = &meta
			}
		} else {
			m.hub.Overlay = nil
		}
		if m.hub.Overlay == nil {
			if m.overlay != nil {
				m.overlay = nil
				m.scroll = 0
			}
		} else if m.overlay != nil && m.overlay.ID != m.hub.Overlay.ID {
			m.overlay = nil
			m.scroll = 0
		}
	case "overlay":
		if len(ev.Overlay) > 0 && string(ev.Overlay) != "null" {
			var ov OverlayState
			if json.Unmarshal(ev.Overlay, &ov) == nil {
				m.overlay = &ov
				m.scroll = 0
			}
		} else {
			m.overlay = nil
			m.scroll = 0
		}
	case "push_text":
		typ := ev.Typ
		if typ == "" {
			typ = "text"
		}
		text := ev.Payload
		if ev.Meta != "" {
			text += "\n" + ev.Meta
		}
		m.addPush(typ, text, false)
		m.scroll = 0
		m.setNotice("收到远程推送 (" + typ + ")")
	case "push_file":
		kind := ev.Kind
		if kind == "" {
			kind = "file"
		}
		text := fmt.Sprintf("%s %s %s (%s)", kind, ev.Mime, ev.Path, formatBytes(uint64(ev.Size)))
		m.addPush("file:"+kind, text, true)
		m.scroll = 0
		m.setNotice("收到远程文件 (" + kind + ")")
	case "clipboard":
		if strings.TrimSpace(ev.Text) == "" {
			m.addSystem("共享剪贴板为空")
		} else {
			m.addSystem("共享剪贴板:\n" + ev.Text)
		}
		m.setNotice("已读取共享剪贴板")
	case "clipboard_meta":
		m.hub.ClipboardLen = ev.Length
	case "error":
		msg := ev.Message
		if msg == "" {
			msg = "未知 daemon 错误"
		}
		m.addSystem("daemon: " + msg)
		m.setNotice(msg)
	}
}

func (m *tuiModel) applyHistory(ev historyResultMsg) {
	if ev.agent != m.agent || ev.gen != m.historyGen {
		return
	}
	if ev.err != nil {
		m.setNotice("历史加载失败: " + ev.err.Error())
		if !m.busy {
			m.promoteStreamToMsg()
		}
		return
	}
	if ev.page == nil {
		return
	}
	m.msgs = ev.page.Messages
	if !m.busy {
		m.streamText = ""
		m.streamReasoning = ""
		m.streamTools = nil
		m.toolLines = nil
	}
}

func (m *tuiModel) applyAgents(ev agentsResultMsg) {
	if ev.err != nil {
		m.addSystem("获取 agent 列表失败: " + ev.err.Error())
		m.setNotice("获取 agent 列表失败")
		return
	}
	var b strings.Builder
	b.WriteString("可用 agent:")
	if len(ev.agents) == 0 {
		b.WriteString("\n  (列表为空)")
	}
	for _, a := range ev.agents {
		id := a.ID
		label := a.Name
		if id == "" {
			id = a.AgentID
		}
		if id == "" {
			id = "-"
		}
		if label == "" {
			label = "-"
		}
		cur := ""
		if id == m.agent {
			cur = "  ← 当前"
		}
		b.WriteString(fmt.Sprintf("\n  %s  %s  type=%s status=%s%s", id, label, a.Type, a.Status, cur))
	}
	m.addSystem(b.String())
	m.scroll = 0
}

func (m *tuiModel) promoteStreamToMsg() {
	if strings.TrimSpace(m.streamText) == "" {
		m.streamText = ""
		m.streamReasoning = ""
		m.streamTools = nil
		m.toolLines = nil
		return
	}
	m.msgs = append(m.msgs, ChatMsg{
		Role:      "assistant",
		Content:   m.streamText,
		ToolCalls: m.streamTools,
		Time:      time.Now().Format(time.RFC3339),
	})
	m.streamText = ""
	m.streamReasoning = ""
	m.streamTools = nil
	m.toolLines = nil
	m.scroll = 0
}

func (m *tuiModel) onTurnFinal() {
	m.busy = false
	m.stage = "idle"
	m.setHubStage("idle", false)
	m.loadHistoryAsync(m.historyLimit)
}

func mapString(m map[string]interface{}, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func unwrapSSEPayload(raw map[string]interface{}) map[string]interface{} {
	if inner, ok := raw["payload"].(map[string]interface{}); ok {
		return inner
	}
	if d, ok := raw["data"].(string); ok && strings.HasPrefix(strings.TrimSpace(d), "{") {
		var tmp map[string]interface{}
		if json.Unmarshal([]byte(d), &tmp) == nil {
			return tmp
		}
	}
	return raw
}

func (m *tuiModel) handleSSE(event, data string) {
	var raw map[string]interface{}
	if err := json.Unmarshal([]byte(data), &raw); err != nil || raw == nil {
		return
	}
	p := unwrapSSEPayload(raw)
	if ch := mapString(p, "channel"); ch == "_consolidation_" {
		return
	}
	if b, ok := p["is_child"].(bool); ok && b {
		return
	}
	aid := mapString(p, "agent_id")
	if aid == "" {
		aid = mapString(raw, "agent_id")
	}
	if aid != "" && aid != m.agent {
		return
	}
	switch event {
	case "content_delta":
		if b, ok := p["reset"].(bool); ok && b {
			m.promoteStreamToMsg()
			return
		}
		c := mapString(p, "content")
		if c == "" {
			return
		}
		m.streamText += c
		m.busy = true
		m.stage = "回复中"
		m.setHubStage("replying", true)
	case "reasoning_delta":
		if b, ok := p["reset"].(bool); ok && b {
			m.streamReasoning = ""
			return
		}
		c := mapString(p, "content")
		if c == "" {
			return
		}
		m.streamReasoning += c
		m.busy = true
		m.stage = "思考中"
		m.setHubStage("thinking", true)
	case "stage":
		phase := mapString(p, "phase")
		msg := mapString(p, "message")
		tool := mapString(p, "tool")
		if msg != "" {
			m.stage = msg
		} else if phase != "" {
			m.stage = phase
		}
		switch phase {
		case "pre_action":
			m.busy = true
			m.setHubStage("thinking", true)
		case "before_toolcall":
			if tool != "" {
				line := "→ " + tool
				if len(m.toolLines) == 0 || m.toolLines[len(m.toolLines)-1] != line {
					m.toolLines = append(m.toolLines, line)
				}
				m.streamTools = append(m.streamTools, ChatToolCall{Tool: tool, Name: tool, Status: "running"})
			}
			m.busy = true
			m.setHubStage("tool: "+tool, true)
		case "after_toolcall":
			m.busy = true
			m.setHubStage("thinking", true)
		case "after_output":
			m.onTurnFinal()
		default:
			if phase == "done" || msg == "done" {
				m.onTurnFinal()
			} else if phase != "" || msg != "" {
				m.busy = true
				m.setHubStage(phase, true)
			}
		}
	case "agent_output":
		kind := mapString(p, "kind")
		ot := mapString(p, "output_type")
		content := mapString(p, "content")
		url := mapString(p, "url")
		if kind == "channel_output" {
			if ot == "image" || ot == "file" || ot == "audio" {
				u := url
				if u == "" {
					u = content
				}
				m.addSystem(fmt.Sprintf("[输出 %s] %s", ot, u))
			} else if strings.TrimSpace(content) != "" {
				if m.streamText == "" {
					m.msgs = append(m.msgs, ChatMsg{Role: "assistant", Content: content, Source: "webui", Time: time.Now().Format(time.RFC3339)})
				}
			}
		} else if strings.TrimSpace(content) != "" {
			if m.streamText == "" {
				m.msgs = append(m.msgs, ChatMsg{Role: "assistant", Content: content, Time: time.Now().Format(time.RFC3339)})
			} else {
				m.streamText = content
			}
		}
	case "tool_call":
		tool := mapString(p, "tool")
		if tool == "" {
			tool = mapString(p, "name")
		}
		if tool == "" {
			return
		}
		args := p["args"]
		line := fmt.Sprintf("→ %s %s", tool, jsonShort(args, 120))
		if len(m.toolLines) == 0 || m.toolLines[len(m.toolLines)-1] != line {
			m.toolLines = append(m.toolLines, line)
		}
		m.streamTools = append(m.streamTools, ChatToolCall{
			CallID: mapString(p, "call_id"),
			Tool:   tool,
			Name:   tool,
			Args:   args,
			Result: p["result"],
			Status: mapString(p, "status"),
		})
		m.busy = true
		m.stage = "工具: " + tool
		m.setHubStage("tool: "+tool, true)
	}
}

func (m *tuiModel) appendUserMsg(content string) {
	content = strings.TrimSpace(content)
	if content == "" {
		return
	}
	if n := len(m.msgs); n > 0 && m.msgs[n-1].Role == "user" && m.msgs[n-1].Content == content && time.Since(parseMsgTime(m.msgs[n-1].Time)) < 3*time.Second {
		return
	}
	m.msgs = append(m.msgs, ChatMsg{Role: "user", Content: content, Time: time.Now().Format(time.RFC3339)})
	m.scroll = 0
}

func parseMsgTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	return time.Time{}
}

func (m *tuiModel) handleUploadResult(msg uploadResultMsg) {
	if msg.err != nil {
		m.busy = false
		m.stage = "idle"
		m.setHubStage("idle", false)
		m.addSystem("上传失败: " + msg.err.Error())
		m.setNotice("上传失败")
		return
	}
	if msg.res == nil {
		m.busy = false
		m.stage = "idle"
		m.setHubStage("idle", false)
		return
	}
	f := msg.res.File
	m.addSystem(fmt.Sprintf("[上传完成] %s (%s)\nURL: %s\n服务端路径: %s", f.Name, formatBytes(uint64(f.Size)), f.URL, f.Path))
	m.scroll = 0
	if msg.hadMsg {
		if m.busy {
			m.stage = "等待回复"
			m.setHubStage("thinking", true)
			// 本地先展示带附件的用户消息；服务端最终历史会以权威版本覆盖。
			if n := len(m.msgs); n == 0 || m.msgs[n-1].Role != "user" || m.msgs[n-1].Content != msg.msg {
				m.msgs = append(m.msgs, ChatMsg{
					Role:       "user",
					Content:    msg.msg,
					Attachment: &Attachment{Type: "file", URL: f.URL, Size: f.Size, Name: f.Name},
					Time:       time.Now().Format(time.RFC3339),
				})
			}
		}
		return
	}
	m.busy = false
	m.stage = "idle"
	m.setHubStage("idle", false)
	if strings.TrimSpace(msg.res.Response) != "" && strings.TrimSpace(m.streamText) == "" {
		m.msgs = append(m.msgs, ChatMsg{Role: "assistant", Content: msg.res.Response, Time: time.Now().Format(time.RFC3339)})
		m.scroll = 0
	}
	m.loadHistoryAsync(m.historyLimit)
}

type asyncNoticeMsg struct {
	system string
	notice string
}

// ---------- 键盘与输入 ----------

func (m *tuiModel) dismissOverlay() {
	id := ""
	if m.overlay != nil {
		id = m.overlay.ID
	}
	m.overlay = nil
	m.scroll = 0
	m.sendHub(map[string]interface{}{"op": "overlay_dismiss", "id": id})
}

func (m *tuiModel) handleKey(key string) {
	if m.overlay != nil {
		switch key {
		case "esc":
			m.dismissOverlay()
		case "pgup":
			m.scroll += 5
		case "pgdn":
			if m.scroll < 5 {
				m.scroll = 0
			} else {
				m.scroll -= 5
			}
		case "home":
			m.scroll = 1 << 30
		case "end":
			m.scroll = 0
		case "ctrl+c":
			if m.busy {
				m.interrupt()
			} else {
				m.quit = true
			}
		case "ctrl+d":
			m.quit = true
		}
		return
	}
	switch key {
	case "enter":
		m.submitInput()
	case "backspace":
		m.deleteBack()
	case "delete":
		m.deleteAt()
	case "left":
		if m.cursor > 0 {
			m.cursor--
		}
	case "right":
		if m.cursor < len(m.input) {
			m.cursor++
		}
	case "home":
		m.cursor = 0
	case "end":
		m.cursor = len(m.input)
	case "up":
		m.historyPrev()
	case "down":
		m.historyNext()
	case "pgup":
		m.scroll += 5
	case "pgdn":
		if m.scroll < 5 {
			m.scroll = 0
		} else {
			m.scroll -= 5
		}
	case "ctrl+c":
		if m.busy {
			m.interrupt()
		} else if len(m.input) > 0 {
			m.input = nil
			m.cursor = 0
		} else {
			m.quit = true
		}
	case "ctrl+d":
		m.quit = true
	case "ctrl+r":
		m.loadHistoryAsync(m.historyLimit)
		m.setNotice("刷新历史…")
	case "ctrl+u":
		m.input = nil
		m.cursor = 0
	case "ctrl+w":
		m.deletePrevWord()
	case "ctrl+l":
		// 主循环下一帧会全量重绘。
	case "esc":
		if len(m.input) > 0 {
			m.input = nil
			m.cursor = 0
		} else {
			m.notice = ""
		}
	default:
		if strings.HasPrefix(key, "paste:") {
			txt := strings.TrimPrefix(key, "paste:")
			m.insertRunes([]rune(txt))
		} else if strings.HasPrefix(key, "text:") {
			m.insertRunes([]rune(strings.TrimPrefix(key, "text:")))
		}
	}
}

func (m *tuiModel) insertRunes(rs []rune) {
	clean := make([]rune, 0, len(rs))
	for _, r := range rs {
		if r == '\n' || r == '\r' || r == '\t' {
			clean = append(clean, ' ')
			continue
		}
		if r < 32 {
			continue
		}
		clean = append(clean, r)
	}
	if len(clean) == 0 {
		return
	}
	out := make([]rune, 0, len(m.input)+len(clean))
	out = append(out, m.input[:m.cursor]...)
	out = append(out, clean...)
	out = append(out, m.input[m.cursor:]...)
	m.input = out
	m.cursor += len(clean)
}

func (m *tuiModel) deleteBack() {
	if m.cursor <= 0 || len(m.input) == 0 {
		return
	}
	m.input = append(m.input[:m.cursor-1], m.input[m.cursor:]...)
	m.cursor--
}

func (m *tuiModel) deleteAt() {
	if m.cursor >= len(m.input) {
		return
	}
	m.input = append(m.input[:m.cursor], m.input[m.cursor+1:]...)
}

func (m *tuiModel) deletePrevWord() {
	if m.cursor <= 0 {
		return
	}
	i := m.cursor
	for i > 0 && m.input[i-1] == ' ' {
		i--
	}
	for i > 0 && m.input[i-1] != ' ' {
		i--
	}
	m.input = append(m.input[:i], m.input[m.cursor:]...)
	m.cursor = i
}

func (m *tuiModel) historyPrev() {
	if len(m.history) == 0 || m.histIdx <= 0 {
		return
	}
	m.histIdx--
	m.input = []rune(m.history[m.histIdx])
	m.cursor = len(m.input)
}

func (m *tuiModel) historyNext() {
	if len(m.history) == 0 || m.histIdx >= len(m.history) {
		return
	}
	m.histIdx++
	if m.histIdx == len(m.history) {
		m.input = nil
		m.cursor = 0
		return
	}
	m.input = []rune(m.history[m.histIdx])
	m.cursor = len(m.input)
}

func (m *tuiModel) submitInput() {
	raw := strings.TrimSpace(string(m.input))
	if raw == "" {
		return
	}
	if len(m.history) == 0 || m.history[len(m.history)-1] != raw {
		m.history = append(m.history, raw)
		if len(m.history) > 100 {
			m.history = m.history[len(m.history)-100:]
		}
	}
	m.histIdx = len(m.history)
	m.input = nil
	m.cursor = 0
	if strings.HasPrefix(raw, "/") {
		m.handleSlash(raw)
		return
	}
	if m.agent != m.cfg.ChatAgent {
		m.setNotice("当前 agent 仅用于查看历史/事件；请 /agent " + m.cfg.ChatAgent + " 后发送")
		return
	}
	if m.busy {
		m.setNotice("正在回复中，可用 Ctrl+C 中断或等待完成")
		return
	}
	m.appendUserMsg(raw)
	m.busy = true
	m.stage = "提交中"
	m.scroll = 0
	m.setHubStage("thinking", true)
	m.streamText = ""
	m.streamReasoning = ""
	m.streamTools = nil
	m.toolLines = nil
	devID, devName := "", ""
	if m.cfg.DeviceEnabled {
		devID = m.cfg.DeviceID
		devName = m.cfg.DeviceName
	}
	msg := raw
	go func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 30*time.Second)
		defer cancel()
		err := m.api.ChatAsync(ctx, msg, newClientMsgID(), devID, devName)
		m.emit(chatPostMsg{err: err})
	}()
}

func (m *tuiModel) handleSlash(raw string) {
	fields := splitArgs(raw)
	if len(fields) == 0 {
		return
	}
	cmd := strings.ToLower(fields[0])
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), fields[0]))
	switch cmd {
	case "/help", "/?":
		m.addSystem(helpText)
	case "/quit", "/exit":
		m.quit = true
	case "/clear":
		m.msgs = nil
		m.pushLog = nil
		m.streamText = ""
		m.streamReasoning = ""
		m.streamTools = nil
		m.toolLines = nil
		m.scroll = 0
		m.setNotice("已清屏（仅清本地显示）")
	case "/refresh":
		m.loadHistoryAsync(m.historyLimit)
		m.setNotice("刷新历史…")
	case "/history":
		limit := m.historyLimit
		if len(fields) > 1 {
			limit = parseOptionInt(fields[1], limit)
		}
		m.loadHistoryAsync(limit)
		m.setNotice("加载最近 " + fmt.Sprint(limit) + " 条历史…")
	case "/agent":
		if len(fields) < 2 {
			m.addSystem("当前 agent: " + m.agent + "\n用法: /agent <id>（仅切换查看历史与事件；发送使用 " + m.cfg.ChatAgent + "）")
			return
		}
		m.switchAgent(fields[1])
	case "/agents":
		go func() {
			ctx, cancel := context.WithTimeout(m.rootCtx, 20*time.Second)
			defer cancel()
			agents, err := m.api.Agents(ctx)
			m.emit(agentsResultMsg{agents: agents, err: err})
		}()
	case "/status":
		m.addSystem(m.statusText())
	case "/clipboard":
		m.handleClipboardCmd(rest)
	case "/copy":
		m.copyLastAssistant()
	case "/upload":
		m.startUpload(rest)
	case "/interrupt":
		m.interrupt()
	default:
		m.addSystem("未知命令: " + fields[0] + "（/help 查看全部命令）")
	}
}

func (m *tuiModel) switchAgent(id string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	if m.busy {
		m.setNotice("正在回复中，不能切换 agent")
		return
	}
	m.agent = id
	m.msgs = nil
	m.pushLog = nil
	m.streamText = ""
	m.streamReasoning = ""
	m.streamTools = nil
	m.toolLines = nil
	m.scroll = 0
	m.sseConnected = false
	m.sseErr = ""
	m.hadSSEError = false
	m.historyLimit = m.cfg.HistoryLimit
	if m.historyLimit <= 0 {
		m.historyLimit = 60
	}
	m.startSSE()
	m.loadHistoryAsync(m.historyLimit)
	m.setHubStage("idle", false)
	m.addSystem("已切换查看 agent: " + id)
	if m.agent != m.cfg.ChatAgent {
		m.addSystem("提示: 发送消息始终投递给主 agent " + m.cfg.ChatAgent + "；此视图仅过滤历史与实时事件。")
	}
}

func (m *tuiModel) interrupt() {
	devID := m.cfg.DeviceID
	go func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 15*time.Second)
		defer cancel()
		err := m.api.Interrupt(ctx, devID)
		if err != nil {
			m.emit(asyncNoticeMsg{system: "中断请求失败: " + err.Error(), notice: "中断失败"})
			return
		}
		m.emit(asyncNoticeMsg{notice: "已发送中断请求"})
	}()
}

func (m *tuiModel) startUpload(rest string) {
	if m.busy {
		m.setNotice("正在回复中，不能上传")
		return
	}
	if m.agent != m.cfg.ChatAgent {
		m.setNotice("当前 agent 仅用于查看历史/事件；请 /agent " + m.cfg.ChatAgent + " 后上传")
		return
	}
	args := splitArgs(rest)
	if len(args) == 0 {
		m.addSystem("用法: /upload <文件路径> [附言...]")
		return
	}
	path := args[0]
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, path[2:])
		}
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	st, err := os.Stat(path)
	if err != nil {
		m.addSystem("上传失败: " + err.Error())
		return
	}
	if st.IsDir() {
		m.addSystem("上传失败: 不能上传目录 " + path)
		return
	}
	msg := strings.Join(args[1:], " ")
	m.addSystem(fmt.Sprintf("开始上传: %s (%s)", filepath.Base(path), formatBytes(uint64(st.Size()))))
	m.scroll = 0
	m.busy = true
	m.stage = "上传中"
	m.setHubStage("uploading", true)
	m.streamText = ""
	m.streamReasoning = ""
	m.streamTools = nil
	m.toolLines = nil
	devID, devName := "", ""
	if m.cfg.DeviceEnabled {
		devID = m.cfg.DeviceID
		devName = m.cfg.DeviceName
	}
	go func() {
		ctx, cancel := context.WithTimeout(m.rootCtx, 320*time.Second)
		defer cancel()
		res, err := m.api.Upload(ctx, path, msg, newClientMsgID(), devID, devName)
		m.emit(uploadResultMsg{res: res, err: err, hadMsg: msg != "", msg: msg, path: path})
	}()
}

func (m *tuiModel) copyLastAssistant() {
	text := m.streamText
	if strings.TrimSpace(text) == "" {
		for i := len(m.msgs) - 1; i >= 0; i-- {
			if m.msgs[i].Role == "assistant" && !m.msgs[i].IsChild && strings.TrimSpace(m.msgs[i].Content) != "" {
				text = m.msgs[i].Content
				break
			}
		}
	}
	if strings.TrimSpace(text) == "" {
		m.setNotice("没有可复制的回复")
		return
	}
	m.sendHub(map[string]interface{}{"op": "clipboard_set", "text": text})
	// 同时尝试 OSC52 写系统终端剪贴板（终端支持时生效）。
	b64 := base64.StdEncoding.EncodeToString([]byte(text))
	if len(b64) <= 100*1024 {
		fmt.Fprintf(m.out, "\x1b]52;c;%s\x07", b64)
	}
	m.setNotice(fmt.Sprintf("已复制回复 (%d 字) 到共享剪贴板/终端剪贴板", len([]rune(text))))
}

func (m *tuiModel) handleClipboardCmd(rest string) {
	fields := splitArgs(rest)
	if len(fields) == 0 || strings.EqualFold(fields[0], "get") {
		m.sendHub(map[string]interface{}{"op": "clipboard_get"})
		m.setNotice("读取共享剪贴板…")
		return
	}
	switch strings.ToLower(fields[0]) {
	case "set":
		text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), fields[0]))
		if text == "" {
			m.addSystem("用法: /clipboard set <文本>（可带引号）")
			return
		}
		m.sendHub(map[string]interface{}{"op": "clipboard_set", "text": text})
		m.setNotice(fmt.Sprintf("已写入共享剪贴板 (%d 字)", len([]rune(text))))
	case "clear":
		m.sendHub(map[string]interface{}{"op": "clipboard_set", "text": ""})
		m.setNotice("已清空共享剪贴板")
	default:
		m.addSystem("用法: /clipboard [get|set <文本>|clear]")
	}
}

func (m *tuiModel) statusText() string {
	var b strings.Builder
	b.WriteString("设备: " + m.cfg.DeviceID + " / " + m.cfg.DeviceName + "\n")
	b.WriteString(fmt.Sprintf("服务端: %s\n", m.cfg.ServerURL))
	b.WriteString(fmt.Sprintf("聊天视图: %s  SSE 连接=%v\n", m.agent, m.sseConnected))
	br := m.hub.Bridge
	b.WriteString(fmt.Sprintf("设备桥: 启用=%v 状态=%s 连接=%v 已绑定=%v 设备=%s\n", br.Enabled, br.Status, br.Connected, br.Bound, br.DeviceID))
	if br.LastError != "" {
		b.WriteString("设备桥错误: " + br.LastError + "\n")
	}
	b.WriteString(fmt.Sprintf("共享剪贴板: %d 字符\n", m.hub.ClipboardLen))
	if t := m.hub.Telemetry; t != nil {
		b.WriteString(fmt.Sprintf("宿主: %s %s 内核 %s 运行 %s\n", t.Hostname, t.Model, t.Kernel, formatDuration(t.UptimeSec)))
		b.WriteString(fmt.Sprintf("CPU: %.1f%% (%d 核) load %.2f/%.2f/%.2f 温度 %.1f°C\n", t.CPUPercent, t.Cores, t.Load1, t.Load5, t.Load15, t.TempC))
		b.WriteString(fmt.Sprintf("内存: 可用 %s / 总 %s  Swap 空闲 %s / %s\n", formatBytes(t.MemAvail), formatBytes(t.MemTotal), formatBytes(t.SwapFree), formatBytes(t.SwapTotal)))
		b.WriteString(fmt.Sprintf("磁盘: 已用 %s / %s\n", formatBytes(t.DiskUsed), formatBytes(t.DiskTotal)))
		if t.NvmeTotal > 0 {
			b.WriteString(fmt.Sprintf("NVMe: 已用 %s / %s 温度 %.1f°C\n", formatBytes(t.NvmeUsed), formatBytes(t.NvmeTotal), t.NvmeTempC))
		}
		b.WriteString(fmt.Sprintf("网络: 接收 %s 发送 %s\n", formatRate(t.NetRxRate), formatRate(t.NetTxRate)))
	} else {
		b.WriteString("宿主遥测: 暂无数据\n")
	}
	if m.overlay != nil {
		rem := "常驻"
		if m.overlay.ExpiresAt > 0 {
			sec := (m.overlay.ExpiresAt - time.Now().UnixMilli()) / 1000
			if sec < 0 {
				sec = 0
			}
			rem = fmt.Sprintf("%ds", sec)
		}
		b.WriteString(fmt.Sprintf("screensue 覆盖层: 剩余 %s 来源=%s\n", rem, m.overlay.Source))
	}
	return strings.TrimRight(b.String(), "\n")
}

func splitArgs(s string) []string {
	var out []string
	var b strings.Builder
	inQuote := rune(0)
	escaped := false
	has := false
	for _, r := range s {
		if escaped {
			b.WriteRune(r)
			escaped = false
			has = true
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		if inQuote != 0 {
			if r == inQuote {
				inQuote = 0
				continue
			}
			b.WriteRune(r)
			continue
		}
		if r == '"' || r == '\'' {
			inQuote = r
			has = true
			continue
		}
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			if has || b.Len() > 0 {
				out = append(out, b.String())
				b.Reset()
				has = false
			}
			continue
		}
		b.WriteRune(r)
	}
	if has || b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}

const helpText = "可用命令:\n" +
	"  /help                         显示本帮助\n" +
	"  /status                       设备桥、遥测、覆盖层与连接状态\n" +
	"  /agents                       列出服务端可用 agent\n" +
	"  /agent <id>                   切换查看的历史/事件过滤（发送始终投递给主 agent）\n" +
	"  /history [条数]               按条数重新加载聊天历史\n" +
	"  /refresh                      刷新当前视图历史\n" +
	"  /clear                        清空本地屏幕显示（不动服务端历史）\n" +
	"  /clipboard [get]              读取共享剪贴板\n" +
	"  /clipboard set <文本>         写入共享剪贴板（支持引号）\n" +
	"  /clipboard clear              清空共享剪贴板\n" +
	"  /copy                         复制最近一条助手回复（共享剪贴板 + OSC52）\n" +
	"  /upload <文件路径> [附言...] 上传文件给 agent，可附一条消息\n" +
	"  /interrupt                    请求中断当前推理\n" +
	"  /quit 或 /exit                退出 TUI（共享 daemon 保持运行）\n" +
	"\n" +
	"快捷键: Enter 发送 | 方向键/Home/End 编辑 | ↑↓ 输入历史 | PgUp/PgDn 滚动 | Ctrl+C 中断/清输入/退出 | Ctrl+R 刷新历史 | Ctrl+U 清输入 | Ctrl+W 删词\n" +
	"提示: 设备桥推送文本/文件、screensue 覆盖层与共享剪贴板由共享 daemon 统一接收并显示。"

// ---------- 文本清洗、宽度与换行 ----------

var (
	ansiRe      = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*(?:\x07|\x1b\\)|\x1b[@-_]`)
	htmlStyleRe = regexp.MustCompile(`(?is)<(style|script)[^>]*>.*?</(style|script)>`)
	htmlBreakRe = regexp.MustCompile(`(?i)<\s*(br\s*/?|/p|/div|/h[1-6]|/tr|/li)[^>]*>`)
	htmlTagRe   = regexp.MustCompile(`(?s)<[^>]*>`)
)

func cleanDisplay(s string, keepNewline bool) string {
	s = ansiRe.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	var b strings.Builder
	for _, r := range s {
		if r == '\n' {
			if keepNewline {
				b.WriteByte('\n')
			} else {
				b.WriteByte(' ')
			}
			continue
		}
		if r == '\t' {
			b.WriteString("    ")
			continue
		}
		if r < 32 || r == 127 {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func runeCellWidth(r rune) int {
	w := runewidth.RuneWidth(r)
	if w < 0 {
		return 0
	}
	return w
}

func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += runeCellWidth(r)
	}
	return w
}

func truncateWidth(s string, width int) string {
	if width <= 0 {
		return ""
	}
	var b strings.Builder
	used := 0
	for _, r := range s {
		rw := runeCellWidth(r)
		if used+rw > width {
			break
		}
		b.WriteRune(r)
		used += rw
	}
	return b.String()
}

func padRightWidth(s string, width int) string {
	s = truncateWidth(s, width)
	if d := displayWidth(s); d < width {
		s += strings.Repeat(" ", width-d)
	}
	return s
}

func wrapWidth(s string, width int) []string {
	if width < 4 {
		width = 4
	}
	s = cleanDisplay(s, true)
	paras := strings.Split(s, "\n")
	var out []string
	for _, para := range paras {
		para = strings.TrimRight(para, " ")
		if para == "" {
			out = append(out, "")
			continue
		}
		var line strings.Builder
		lw := 0
		for _, r := range para {
			rw := runeCellWidth(r)
			if lw+rw > width && lw > 0 {
				out = append(out, strings.TrimRight(line.String(), " "))
				line.Reset()
				lw = 0
				if r == ' ' {
					continue
				}
			}
			line.WriteRune(r)
			lw += rw
		}
		out = append(out, strings.TrimRight(line.String(), " "))
	}
	if len(out) == 0 {
		out = []string{""}
	}
	return out
}

func appendWrapped(dst *[]sline, text, color string, width int) {
	for _, l := range wrapWidth(text, width) {
		*dst = append(*dst, sline{text: l, color: color})
	}
}

func appendBlock(dst *[]sline, prefixColored, plainPrefix, body, bodyColor string, width int) {
	body = truncateRunes(cleanDisplay(body, true), 12000)
	w := width - displayWidth(plainPrefix)
	if w < 8 {
		w = 8
	}
	parts := wrapWidth(body, w)
	if len(parts) == 1 && parts[0] == "" {
		*dst = append(*dst, sline{text: prefixColored, color: bodyColor})
		return
	}
	indent := strings.Repeat(" ", displayWidth(plainPrefix))
	for i, part := range parts {
		if i == 0 {
			*dst = append(*dst, sline{text: prefixColored + part, color: bodyColor})
		} else {
			*dst = append(*dst, sline{text: indent + part, color: bodyColor})
		}
	}
}

var htmlEntityReplacer = strings.NewReplacer(
	"&nbsp;", " ",
	"&amp;", "&",
	"&lt;", "<",
	"&gt;", ">",
	"&quot;", "\"",
	"&#39;", "'",
	"&apos;", "'",
)

func htmlToText(html string) string {
	s := htmlStyleRe.ReplaceAllString(html, " ")
	s = htmlBreakRe.ReplaceAllString(s, "\n")
	s = htmlTagRe.ReplaceAllString(s, "")
	s = htmlEntityReplacer.Replace(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	rawLines := strings.Split(s, "\n")
	var lines []string
	blank := 0
	for _, line := range rawLines {
		line = strings.TrimSpace(line)
		if line == "" {
			blank++
			if blank <= 2 && len(lines) > 0 {
				lines = append(lines, "")
			}
			continue
		}
		blank = 0
		lines = append(lines, line)
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

// ---------- 渲染 ----------

func (m *tuiModel) headerText() string {
	sse := "○"
	if m.sseConnected {
		sse = "●"
	}
	bridge := m.hub.Bridge.Status
	if bridge == "" {
		bridge = "?"
	}
	if m.hub.Bridge.Bound {
		bridge += "·绑定"
	} else if m.hub.Bridge.Connected {
		bridge += "·连接"
	}
	stage := m.stage
	if !m.busy {
		stage = "空闲"
	} else if stage == "" {
		stage = "处理中"
	}
	clip := ""
	if m.hub.ClipboardLen > 0 {
		clip = fmt.Sprintf(" clip:%d", m.hub.ClipboardLen)
	}
	return cleanDisplay(fmt.Sprintf(" Hologram Pi Client %s | agent:%s | SSE:%s | 桥:%s%s | %s", meta.Version, m.agent, sse, bridge, clip, stage), false)
}

func (m *tuiModel) footerText() (string, string) {
	if m.notice != "" && time.Since(m.noticeAt) <= 7*time.Second {
		return cleanDisplay(m.notice, false), colYellow
	}
	if m.overlay != nil {
		return "screensue 展示中 · Esc 关闭 · PgUp/PgDn 滚动", colCyan
	}
	if m.sseErr != "" {
		return "SSE: " + cleanDisplay(m.sseErr, false) + "（自动重连中…）", colRed
	}
	br := m.hub.Bridge
	if br.LastError != "" && (br.Status == "bind_rejected" || br.Status == "disconnected") {
		return "设备桥: " + cleanDisplay(br.LastError, false) + "（/status 查看详情）", colRed
	}
	return "Enter 发送 | ↑↓ 历史 | PgUp/PgDn 滚动 | Ctrl+C 中断/退出 | /help 命令", colGray
}

func (m *tuiModel) renderInput(width int) string {
	avail := width - 2
	if avail < 1 {
		avail = 1
	}
	var b strings.Builder
	b.WriteString(colBold + colGreen + "> " + colReset)
	if len(m.input) == 0 {
		b.WriteString("\x1b[7m \x1b[0m")
		if avail > 1 {
			b.WriteString(colGray)
			b.WriteString(truncateWidth("输入消息或 /help", avail-1))
			b.WriteString(colReset)
		}
		return b.String()
	}
	start := 0
	if m.cursor >= len(m.input) {
		start = len(m.input)
		cells := 0
		for start > 0 {
			rw := runeCellWidth(m.input[start-1])
			if cells+rw > avail-1 {
				break
			}
			cells += rw
			start--
		}
	} else {
		start = m.cursor
		cells := 0
		for start > 0 {
			rw := runeCellWidth(m.input[start-1])
			if cells+rw > avail-1 {
				break
			}
			cells += rw
			start--
		}
	}
	cells := 0
	for i := start; i < len(m.input); i++ {
		r := m.input[i]
		rw := runeCellWidth(r)
		if cells+rw > avail {
			break
		}
		if i == m.cursor {
			b.WriteString("\x1b[7m")
			b.WriteRune(r)
			b.WriteString(colReset)
		} else {
			b.WriteRune(r)
		}
		cells += rw
	}
	if m.cursor >= len(m.input) && cells < avail {
		b.WriteString("\x1b[7m \x1b[0m")
	}
	return b.String()
}

func (m *tuiModel) renderOverlayLines(width int) []sline {
	ov := m.overlay
	var lines []sline
	rem := "常驻"
	if ov.ExpiresAt > 0 {
		sec := (ov.ExpiresAt - time.Now().UnixMilli() + 999) / 1000
		if sec < 0 {
			sec = 0
		}
		rem = fmt.Sprintf("%ds", sec)
	}
	title := fmt.Sprintf(" screensue 展示中 · 剩余 %s · Esc 关闭 · PgUp/PgDn 滚动 ", rem)
	lines = append(lines, sline{text: padRightWidth(cleanDisplay(title, false), width), color: colBar})
	content := ov.Content
	if ov.HTML {
		content = htmlToText(content)
	}
	content = strings.TrimSpace(cleanDisplay(content, true))
	if content == "" {
		content = "(空)"
	}
	for _, l := range wrapWidth(truncateRunes(content, 20000), width) {
		lines = append(lines, sline{text: l})
	}
	return lines
}

func (m *tuiModel) renderTranscriptLines(width int) []sline {
	var lines []sline
	if len(m.msgs) == 0 && !m.busy && m.streamText == "" && m.streamReasoning == "" && len(m.pushLog) == 0 {
		lines = append(lines, sline{text: colBold + colCyan + "欢迎使用 Hologram Pi Client " + meta.Version + colReset})
		appendWrapped(&lines, "直接输入消息回车发送；/help 查看全部命令；/status 查看设备桥与遥测。", colGray, width)
		lines = append(lines, sline{})
	}
	for _, msg := range m.msgs {
		if msg.IsChild {
			continue
		}
		switch msg.Role {
		case "user":
			appendBlock(&lines, colBold+colCyan+"你: "+colReset, "你: ", msg.Content, "", width)
			if msg.Attachment != nil {
				appendWrapped(&lines, fmt.Sprintf("  [附件 %s] %s (%s)", msg.Attachment.Type, msg.Attachment.URL, formatBytes(uint64(msg.Attachment.Size))), colGray, width)
			}
		case "assistant":
			content := msg.Content
			if strings.TrimSpace(content) == "" && msg.Attachment != nil {
				content = fmt.Sprintf("[%s] %s", msg.Attachment.Type, msg.Attachment.URL)
			}
			if strings.TrimSpace(msg.ReasoningContent) != "" {
				appendBlock(&lines, colDim+"思考: "+colReset, "思考: ", truncateRunes(msg.ReasoningContent, 1200), colGray, width)
			}
			for i, tc := range msg.ToolCalls {
				if i >= 8 {
					appendWrapped(&lines, fmt.Sprintf("  … 其余 %d 个工具调用", len(msg.ToolCalls)-i), colGray, width)
					break
				}
				name := tc.Tool
				if name == "" {
					name = tc.Name
				}
				if name == "" {
					name = "tool"
				}
				txt := name + " " + jsonShort(tc.Args, 160)
				if tc.Result != nil {
					txt += " => " + jsonShort(tc.Result, 240)
				}
				appendWrapped(&lines, "  [工具] "+txt, colYellow, width)
			}
			appendBlock(&lines, colBold+colGreen+"助手: "+colReset, "助手: ", content, "", width)
			if msg.Attachment != nil {
				appendWrapped(&lines, fmt.Sprintf("  [附件 %s] %s (%s)", msg.Attachment.Type, msg.Attachment.URL, formatBytes(uint64(msg.Attachment.Size))), colGray, width)
			}
		case "system":
			appendBlock(&lines, colCyan+"系统: "+colReset, "系统: ", msg.Content, colGray, width)
		default:
			label := msg.Role
			if label == "" {
				label = "消息"
			}
			appendBlock(&lines, colGray+label+": "+colReset, label+": ", msg.Content, colDim, width)
		}
		lines = append(lines, sline{})
	}
	if m.busy || m.streamText != "" || m.streamReasoning != "" || len(m.toolLines) > 0 {
		if strings.TrimSpace(m.streamReasoning) != "" {
			appendBlock(&lines, colDim+"思考: "+colReset, "思考: ", truncateRunes(m.streamReasoning, 1200), colGray, width)
		}
		for _, tl := range m.toolLines {
			appendWrapped(&lines, "  "+tl, colYellow, width)
		}
		if m.streamText != "" {
			appendBlock(&lines, colBold+colGreen+"助手: "+colReset, "助手: ", m.streamText, "", width)
		}
		if m.busy && m.streamText == "" {
			appendWrapped(&lines, "⏳ "+m.stage+"…", colYellow, width)
		}
		lines = append(lines, sline{})
	}
	if len(m.pushLog) > 0 {
		start := 0
		if len(m.pushLog) > 10 {
			start = len(m.pushLog) - 10
		}
		lines = append(lines, sline{text: colBold + colMagenta + "远程推送（最近）" + colReset})
		for _, pe := range m.pushLog[start:] {
			ts := time.UnixMilli(pe.time).Format("15:04:05")
			prefix := fmt.Sprintf("[%s 推送 %s] ", ts, pe.typ)
			color := colWhite
			if pe.file {
				color = colCyan
			}
			appendBlock(&lines, colMagenta+prefix+colReset, prefix, truncateRunes(pe.text, 4000), color, width)
			lines = append(lines, sline{})
		}
	}
	return lines
}

func (m *tuiModel) render() {
	if m.out == nil {
		return
	}
	if w, h, ok := terminalSize(int(m.out.Fd())); ok {
		m.width = w
		m.height = h
	}
	width := m.width
	if width < 24 {
		width = 24
	}
	height := m.height
	if height < 8 {
		height = 8
	}
	mainH := height - 4
	if mainH < 1 {
		mainH = 1
	}
	var lines []sline
	if m.overlay != nil {
		lines = m.renderOverlayLines(width)
	} else {
		lines = m.renderTranscriptLines(width)
	}
	maxScroll := len(lines) - mainH
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.scroll < 0 {
		m.scroll = 0
	}
	if m.scroll > maxScroll {
		m.scroll = maxScroll
	}
	start := len(lines) - mainH - m.scroll
	if start < 0 {
		start = 0
	}
	end := start + mainH
	if end > len(lines) {
		end = len(lines)
	}
	var b strings.Builder
	b.WriteString("\x1b[H")
	b.WriteString("\x1b[1;1H\x1b[2K")
	b.WriteString(colBar)
	b.WriteString(padRightWidth(m.headerText(), width))
	b.WriteString(colReset)
	b.WriteString("\x1b[K")
	for i := 0; i < mainH; i++ {
		row := 2 + i
		b.WriteString(fmt.Sprintf("\x1b[%d;1H\x1b[2K", row))
		if start+i < end {
			sl := lines[start+i]
			if sl.text != "" {
				if sl.color != "" {
					b.WriteString(sl.color)
				}
				b.WriteString(sl.text)
				b.WriteString(colReset)
			}
		}
		b.WriteString("\x1b[K")
	}
	inputRow := height - 1
	b.WriteString(fmt.Sprintf("\x1b[%d;1H\x1b[2K", inputRow))
	b.WriteString(m.renderInput(width))
	footRow := height
	b.WriteString(fmt.Sprintf("\x1b[%d;1H\x1b[2K", footRow))
	foot, fcol := m.footerText()
	b.WriteString(fcol)
	b.WriteString(padRightWidth(foot, width))
	b.WriteString(colReset)
	if _, err := io.WriteString(m.out, b.String()); err != nil {
		return
	}
}
