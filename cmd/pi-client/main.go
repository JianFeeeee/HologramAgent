package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/JianFeeeee/HologramAgent/internal/meta"
)

// cliHelp 由 main 入口的 help/-h/--help 直接打印，不依赖终端原始模式。
const cliHelp = "hologram-pi-client —— 面向树莓派/终端的 HologramAgent 客户端\n\n" +
	"用法:\n" +
	"  hologram-pi-client [global flags]                 启动 TUI（自动拉起共享 daemon）\n" +
	"  hologram-pi-client daemon                         前台运行共享 daemon（systemd 服务）\n" +
	"  hologram-pi-client chat <消息...>                 一次性同步对话\n" +
	"  hologram-pi-client history [条数]                 列出最近聊天记录\n" +
	"  hologram-pi-client agents                         列出可用 agent\n" +
	"  hologram-pi-client upload <文件路径> [附言...]     上传文件并可附带一条消息\n" +
	"  hologram-pi-client interrupt                      请求中断当前推理\n" +
	"  hologram-pi-client install-service [-config 路径] [-install-dir 目录] [-unit-dir 目录] [-user 用户]\n" +
	"                                                    安装二进制、配置模板与 systemd 服务\n" +
	"  hologram-pi-client version | help\n\n" +
	"全局 flags:\n" +
	"  -config <路径>   指定配置文件（默认 /etc/hologram-pi-client/config.json，\n" +
	"                   其次 ~/.config/hologram-pi-client/config.json）\n"

func main() {
	fs := flag.NewFlagSet("hologram-pi-client", flag.ExitOnError)
	cfgFlag := fs.String("config", "", "配置文件路径")
	_ = fs.Parse(os.Args[1:])
	args := fs.Args()
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		fmt.Print(cliHelp)
		return
	}
	if len(args) > 0 && (args[0] == "version" || args[0] == "--version") {
		fmt.Printf("hologram-pi-client %s\n", meta.Version)
		return
	}
	if len(args) > 0 && args[0] == "install-service" {
		if err := installService(*cfgFlag, args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "install-service 失败: %v\n", err)
			os.Exit(1)
		}
		return
	}
	cfg, path, err := LoadConfig(*cfgFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "配置加载失败: %v\n", err)
		os.Exit(1)
	}
	currentConfigPath = path
	if len(args) == 0 || args[0] == "tui" {
		if err := runTUI(cfg, path, *cfgFlag); err != nil {
			fmt.Fprintf(os.Stderr, "TUI 退出: %v\n", err)
			os.Exit(1)
		}
		return
	}
	switch args[0] {
	case "daemon":
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		logger := log.New(os.Stderr, "", log.LstdFlags)
		if err := runDaemon(ctx, cfg, logger); err != nil {
			fmt.Fprintf(os.Stderr, "daemon: %v\n", err)
			os.Exit(1)
		}
	case "chat", "history", "agents", "upload", "interrupt":
		if err := runOnce(cfg, args); err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "未知子命令: %s\n\n%s", args[0], cliHelp)
		os.Exit(2)
	}
}

func runOnce(cfg *Config, args []string) error {
	api := NewAPI(cfg.ServerURL, cfg.APIKey)
	ctx, cancel := context.WithTimeout(context.Background(), 320*time.Second)
	defer cancel()
	switch args[0] {
	case "chat":
		msg := strings.Join(args[1:], " ")
		if strings.TrimSpace(msg) == "" {
			return fmt.Errorf("用法: hologram-pi-client chat <消息...>")
		}
		devID := ""
		devName := ""
		if cfg.DeviceEnabled {
			devID = cfg.DeviceID
			devName = cfg.DeviceName
		}
		resp, err := api.ChatSync(ctx, msg, newClientMsgID(), devID, devName)
		if err != nil {
			return err
		}
		if strings.TrimSpace(resp) == "" {
			fmt.Println("(已完成，无文本回复；可用 history 查看工具调用记录)")
		} else {
			fmt.Println(strings.TrimRight(resp, "\n"))
		}
	case "history":
		limit := cfg.HistoryLimit
		if len(args) > 1 {
			if n := parseOptionInt(args[1], limit); n > 0 {
				limit = n
			}
		}
		page, err := api.History(ctx, cfg.ChatAgent, 0, false, limit)
		if err != nil {
			return err
		}
		printHistoryPage(page, cfg.ChatAgent)
	case "agents":
		agents, err := api.Agents(ctx)
		if err != nil {
			return err
		}
		sort.Slice(agents, func(i, j int) bool { return agents[i].ID < agents[j].ID })
		for _, a := range agents {
			label := a.Name
			if label == "" {
				label = "-"
			}
			st := a.Status
			if st == "" {
				st = "-"
			}
			fmt.Printf("%-16s %-20s %-12s %s\n", a.ID, truncateRunes(label, 20), a.Type, st)
		}
	case "upload":
		if len(args) < 2 {
			return fmt.Errorf("用法: hologram-pi-client upload <文件路径> [附言...]")
		}
		path := args[1]
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		msg := strings.Join(args[2:], " ")
		devID := ""
		devName := ""
		if cfg.DeviceEnabled {
			devID = cfg.DeviceID
			devName = cfg.DeviceName
		}
		res, err := api.Upload(ctx, path, msg, newClientMsgID(), devID, devName)
		if err != nil {
			return err
		}
		fmt.Printf("status=%s url=%s name=%s size=%s\n", res.Status, res.File.URL, res.File.Name, formatBytes(uint64(res.File.Size)))
		if res.Response != "" {
			fmt.Println(strings.TrimRight(res.Response, "\n"))
		}
	case "interrupt":
		if err := api.Interrupt(ctx, cfg.DeviceID); err != nil {
			return err
		}
		fmt.Println("已发送中断请求")
	}
	return nil
}

func printHistoryPage(page *HistoryPage, agent string) {
	if page == nil || len(page.Messages) == 0 {
		fmt.Println("(暂无消息)")
		return
	}
	for _, m := range page.Messages {
		if m.IsChild {
			continue
		}
		label := "用户"
		if m.Role == "assistant" {
			label = "助手"
			if m.AgentID != "" && m.AgentID != agent {
				label = "助手(" + m.AgentID + ")"
			}
		}
		content := strings.TrimSpace(m.Content)
		if m.Attachment != nil && content == "" {
			content = fmt.Sprintf("[%s] %s (%s)", m.Attachment.Type, m.Attachment.URL, formatBytes(uint64(m.Attachment.Size)))
		}
		if content != "" {
			fmt.Printf("%s: %s\n", label, content)
		}
		if m.Role == "assistant" {
			for _, tc := range m.ToolCalls {
				name := tc.Tool
				if name == "" {
					name = tc.Name
				}
				if name == "" {
					name = "tool"
				}
				fmt.Printf("  [工具:%s] %s => %s\n", name, jsonShort(tc.Args, 300), jsonShort(tc.Result, 400))
			}
		}
		fmt.Println()
	}
}

func newClientMsgID() string {
	return fmt.Sprintf("pi-client-%d", time.Now().UnixNano())
}
