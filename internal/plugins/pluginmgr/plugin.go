package pluginmgr

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/JianFeeeee/HologramAgent/internal/events"
	"github.com/JianFeeeee/HologramAgent/internal/plugin"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
	"github.com/JianFeeeee/HologramAgent/internal/update"
)

// platformBinary 按当前 OS/ARCH 选择正确的插件二进制文件名。
// 返回 (zip内文件名, 安装后重命名).
// 子进程模式下各平台产物统一叫 plugin.bin（进程边界即 ABI 边界，
// 不存在 .so/.dylib/.dll 的区分），故 zip 内按平台加后缀区分，
// 解包时挑当前平台那一份重命名为 plugin.bin。
func platformBinary() (zipName, canonicalName string) {
	switch runtime.GOOS {
	case "linux", "darwin", "windows", "freebsd":
		return fmt.Sprintf("plugin.bin.%s.%s", runtime.GOOS, runtime.GOARCH), "plugin.bin"
	default:
		return "", ""
	}
}

// validBinaries 是 .hmap 中所有可识别的文件入口（平台二进制或脚本）。
var validBinaries = map[string]bool{
	"plugin.bin": true,
	"main.lua":   true,
	"SKILL.md":   true,
}

// isPlatformBinary 判断 zip 条目是否为平台特定二进制（bundle 模式下仅当前平台的被解压）。
// 形式：plugin.bin.<goos>.<goarch>。不用固定表是因为平台组合会增长
// （linux/arm64、darwin/arm64 等），按前缀判断无需维护清单。
func isPlatformBinary(name string) bool {
	return strings.HasPrefix(name, "plugin.bin.")
}

var downloadClient = &http.Client{
	Timeout: 30 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("too many redirects")
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return fmt.Errorf("redirect to disallowed scheme: %s", req.URL.Scheme)
		}
		return nil
	},
}

// defaultHTTPAddr 是 HTTP API 的**内置默认**监听地址。
// 现在改为实例字段 p.httpAddr（默认值走本常量），不再有可被任意代码改写的包级状态。
const (
	defaultHTTPAddr = "127.0.0.1:9876"

	// 插件自更新探测/调用超时。老 SDK 编译的外部插件不认识 update.invoke
	// （请求无应答），没有超时会永远卡住 /plugins/update；探测超时后按 PID
	// 缓存“不支持”，插件重启换了 PID 会自动重试。
	updateProbeTimeout  = 2 * time.Second
	updateCheckTimeout  = 12 * time.Second
	updateDryRunTimeout = 15 * time.Second
	updateApplyTimeout  = 10 * time.Minute
	updateCheckWorkers  = 8
)

func init() {
	plugin.RegisterPluginMeta("pluginmgr", "插件管理", "Plugin Manager")
	plugin.RegisterFactory("pluginmgr", func(name string, config map[string]interface{}) (sdk.Plugin, error) {
		return New(name), nil
	})
}

type Plugin struct {
	name      string
	mu        sync.Mutex
	server    *http.Server
	mux       *http.ServeMux
	listen    net.Listener
	httpURL   string
	httpAddr  string // 本实例的监听地址（默认 defaultHTTPAddr；来自 settings）
	sdk       *sdk.PluginSDK
	pluginDir string

	// unsubUpdateReq 注销 update_request 订阅（Stop 时调用）。
	unsubUpdateReq func()
	// updateNoSupport 记录探测过但不支持自更新 RPC 的外部插件（按名 → PID）。
	updateNoSupportMu sync.Mutex
	updateNoSupport   map[string]int
	// maxPackageBytes 是单个插件包 **压缩后** 的上限（0 = 不限）。
	// 为什么是配置项而不是常量：内嵌运行时（node+pi 之类）就要 ~100MB，
	// 硬编码一个数必然在某天成为纯粹的障碍。默认值给得很宽松（见
	// defaultMaxPackageMB），有需要的部署可以调大或设为 0 关闭。
	maxPackageBytes int64
}

func New(name string) *Plugin {
	return &Plugin{name: name, mux: http.NewServeMux(), httpAddr: defaultHTTPAddr}
}

func (p *Plugin) pluginPID(name string) int {
	mgr := p.pluginMgr()
	if mgr == nil {
		return 0
	}
	if rt, ok := mgr.PluginRuntime(name); ok {
		return rt.PID
	}
	return 0
}

// updateProbeEnabled 报告该插件是否值得试一次自更新 RPC。
// 未加载/非子进程（PID=0）不试；缓存的 PID 与当前相同则跳过。
func (p *Plugin) updateProbeEnabled(name string) bool {
	pid := p.pluginPID(name)
	if pid <= 0 {
		return false
	}
	p.updateNoSupportMu.Lock()
	defer p.updateNoSupportMu.Unlock()
	if p.updateNoSupport == nil {
		return true
	}
	bad, ok := p.updateNoSupport[name]
	if !ok {
		return true
	}
	if bad == pid {
		return false
	}
	// 插件重启换了 PID：重新探测（可能已经用新 SDK 重新编译）。
	delete(p.updateNoSupport, name)
	return true
}

func (p *Plugin) markUpdateNoSupport(name string, pid int) {
	if name == "" || pid <= 0 {
		return
	}
	p.updateNoSupportMu.Lock()
	if p.updateNoSupport == nil {
		p.updateNoSupport = map[string]int{}
	}
	p.updateNoSupport[name] = pid
	p.updateNoSupportMu.Unlock()
}

// updateUnsupportedErr 判定错误是否意味着该插件没实现/不认识 update RPC。
func updateUnsupportedErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "未注册 handler") ||
		strings.Contains(msg, "does not implement self-update") ||
		strings.Contains(msg, "unknown method") ||
		strings.Contains(msg, "未实现自更新")
}

func (p *Plugin) Name() string { return p.name }

func (p *Plugin) Start(s *sdk.PluginSDK) error {
	s.SetAutoRestart(true)
	p.sdk = s
	s.Settings().RegisterDef(sdk.ConfigDef{
		Key:         "http_addr",
		Default:     defaultHTTPAddr,
		Type:        "string",
		DisplayName: "HTTP 监听地址",
		Description: "插件管理 API 的监听地址，设为空可禁用 HTTP 服务；" +
			"填 127.0.0.1:0 让系统分配空闲端口（测试/多实例推荐）",
		Category: "pluginmgr",
	})

	s.Settings().RegisterDef(sdk.ConfigDef{
		Key:         "max_package_mb",
		Default:     defaultMaxPackageMB,
		Type:        "int",
		DisplayName: "插件包大小上限 (MB)",
		Description: "单个插件包**压缩后**的字节上限；0 = 不限制。" +
			"内嵌运行时（node/pi 等）的包实测约 99MB，旧上限 100MB 下余量仅 1MB —— " +
			"需要更大就调高，或设 0 关闭限制。" +
			"该值在**读入内存之前**生效，不是事后检查。",
		Category: "pluginmgr",
	})

	// 只写本实例字段，**不写任何包级状态**（见 defaultHTTPAddr 注释）。
	p.httpAddr = defaultHTTPAddr
	if v, _ := s.Settings().Get("http_addr"); v != nil {
		if addr, ok := v.(string); ok {
			p.httpAddr = addr // 允许空串 = 显式禁用 HTTP 服务
		}
	}

	// ★ pluginDir 的正确来源是**内核**（PluginMgrAPI.PluginDir），
	// 不是 core.plugin.dir 配置项。
	// 先问内核，配置项只作兼容回退。
	if mgr := p.pluginMgr(); mgr != nil {
		if dir := strings.TrimSpace(mgr.PluginDir()); dir != "" {
			p.pluginDir = dir
		}
	}
	if p.pluginDir == "" {
		if v, _ := s.Settings().GetCore("plugin.dir"); v != nil {
			if dir, ok := v.(string); ok && dir != "" {
				p.pluginDir = dir
			}
		}
	}

	// 上限也走"先给默认值再覆盖"，与本文件其他配置项一致
	// （避免 settings 尚未就绪时拿到 0 而变成"无限制"）。
	p.maxPackageBytes = int64(defaultMaxPackageMB) << 20
	if v, _ := s.Settings().Get("max_package_mb"); v != nil {
		p.maxPackageBytes = parseLimitMB(v)
	}

	p.registerTools(s)

	if p.httpAddr != "" {
		p.startHTTPServer()
	}

	return nil
}

func (p *Plugin) Stop() error {
	if p.server != nil {
		return p.server.Close()
	}
	return nil
}

// ======== Tools ========

func (p *Plugin) registerTools(s *sdk.PluginSDK) {
	// 自更新的执行需要额外授权：升级会替换插件部署产物，
	// 等于执行未经审查的外部代码。走 sudo 模块的 sudorequire 闸门，
	// 核心里按 core.sudo.mode 三档统一生效（full/observe/auth）。
	// 未注册该 item 时 Require 拿不到注册项，闸门不会生效。
	if err := s.RegisterSudoRequire("update_apply", sdk.SudoRequireDef{
		Description: "执行插件更新（替换插件部署产物）时需要额外授权",
	}); err != nil {
		log.Printf("[pluginmgr] register sudo require item update_apply failed: %v", err)
	}

	s.RegisterTool("plugin_install", sdk.ToolDef{
		Name:        "plugin_install",
		Description: "安装 HologramAgent 插件包（.hmap）。两种来源：url（http/https 下载）或 path（本机路径，配合 plugindev_build 的产物用这个）。插件已存在时传 overwrite=true 原地更新（升级/降级/重装，保留配置表，无需卸载重装）。更新后需调用 plgreload 或重启生效。",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"url": map[string]interface{}{
					"type":        "string",
					"description": "插件包的下载 URL（http/https）",
				},
				"path": map[string]interface{}{
					"type":        "string",
					"description": "插件包在**本机**的路径（.hmap）。与 url 二选一；同时给出时以 path 为准",
				},
				"overwrite": map[string]interface{}{
					"type":        "boolean",
					"description": "已存在时原地更新（保留配置）。默认 false",
				},
			},
		},
		// 装插件：改磁盘与运行态，可能半安装
		Serial: true,
	}, func(args map[string]interface{}) (interface{}, error) {
		overwrite, _ := args["overwrite"].(bool)
		// path 优先：它对应"agent 自己构建出产物再装"的场景（plugindev_build → plugin_install）。
		if path, _ := args["path"].(string); strings.TrimSpace(path) != "" {
			pth := strings.TrimSpace(path)
			if st, err := os.Stat(pth); err != nil || st.IsDir() {
				return map[string]interface{}{"error": fmt.Sprintf("path 无效（必须是存在的 .hmap 文件）: %s", pth)}, nil
			}
			return p.installFromPath(pth, overwrite)
		}
		url, _ := args["url"].(string)
		if strings.TrimSpace(url) == "" {
			return map[string]interface{}{"error": "需要 url 或 path（二选一）"}, nil
		}
		return p.installFromURL(strings.TrimSpace(url), overwrite)
	})

	s.RegisterTool("plugin_list", sdk.ToolDef{
		Name: "plugin_list",
		Description: "List every installed plugin with its version and runtime state.\n\n" +
			"**Read the lifecycle flags correctly — they are not the same thing:**\n" +
			"- `auto_start`: whether the plugin boots with the kernel. **false = on-demand**, " +
			"i.e. installed and available but deliberately NOT running until someone needs it.\n" +
			"- `loaded` / `alive`: whether it is running **right now**. " +
			"`alive=false` on an `auto_start=false` plugin is the **normal idle state**, not an error.\n" +
			"- `disabled`: persisted switch turned off. Only this one means \"not allowed\".\n" +
			"- `crash_count` / `runtime_stopped`: it was running and died.\n\n" +
			"**So: never conclude \"this capability does not exist\" from alive=false.** " +
			"An on-demand plugin's tools appear only after it starts — call `plugin_start` " +
			"(start now, keeps auto_start setting) or `plugin_enable` (start now AND enable at boot) " +
			"and its tools become callable. Use `get_plugin_tools(\"<name>\")` first to see what it offers.\n\n" +
			"`plugin_stop` stops without changing the boot setting; `plugin_disable` is the persistent off switch.",
		Parameters: map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{},
		},
		// 已核实只读：只列举已装插件
		ParallelSafe: true,
	}, func(args map[string]interface{}) (interface{}, error) {
		return p.listPlugins()
	})

	s.RegisterTool("plugin_status", sdk.ToolDef{
		Name: "plugin_status",
		Description: "查看插件运行状态：进程是否存活、PID、加载通道、最近崩溃次数、当前注册的工具。" +
			"不传 name 则返回全部插件概览。工具调不通时先用它确认插件是否还活着。",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name": map[string]interface{}{
					"type":        "string",
					"description": "插件名称；缺省返回全部",
				},
			},
		},
		// 已核实只读：查运行状态
		ParallelSafe: true,
	}, func(args map[string]interface{}) (interface{}, error) {
		name, _ := args["name"].(string)
		return p.pluginStatus(name)
	})

	s.RegisterTool("plugin_restart", sdk.ToolDef{
		Name: "plugin_restart",
		Description: "重启单个插件（停止后重新加载，保留配置）。适用于：插件进程已死但自动重启被用尽" +
			"（plugin_status 的 crash_count 达上限），或换了 plugin.bin 需立即生效。不需重启 homed。",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name": map[string]interface{}{
					"type":        "string",
					"description": "插件名称",
				},
			},
			"required": []string{"name"},
		},
		// 重启插件：改运行态
		Serial: true,
	}, func(args map[string]interface{}) (interface{}, error) {
		name, _ := args["name"].(string)
		if name == "" {
			return map[string]interface{}{"error": "name is required"}, nil
		}
		return p.restartPlugin(name)
	})

	// ---- 持久启用/禁用（设计 §2.6.7.4）----
	// 与 plugin_start/stop 的分工：
	//   enable/disable ⇒ **持久**（写 disabled_plugins，跨重启保留）= 系统里"禁止运行"
	//   start/stop     ⇒ **运行态**（不写配置）                = 现在关掉这个窗口
	s.RegisterTool("plugin_disable", sdk.ToolDef{
		Name: "plugin_disable",
		Description: "**持久**禁用插件：停止它并写入禁用配置，**跨重启保留**（开机也不再自启）。" +
			"如果只是想临时关掉它、不希望影响开机自启，请用 plugin_stop。",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name": map[string]interface{}{
					"type":        "string",
					"description": "插件名称",
				},
			},
			"required": []string{"name"},
		},
		Serial: true,
	}, func(args map[string]interface{}) (interface{}, error) {
		name, _ := args["name"].(string)
		if name == "" {
			return map[string]interface{}{"error": "name is required"}, nil
		}
		mgr := p.pluginMgr()
		if mgr == nil {
			return nil, fmt.Errorf("内核插件管理面不可用")
		}
		if err := mgr.DisablePlugin(name, "agent"); err != nil {
			return nil, err
		}
		return map[string]interface{}{
			"status":     "disabled",
			"name":       name,
			"persistent": "已写入禁用配置（跨重启保留）",
		}, nil
	})

	s.RegisterTool("plugin_enable", sdk.ToolDef{
		Name: "plugin_enable",
		Description: "**持久**启用插件：解除禁用配置并立即加载它（跨重启保留）。" +
			"注意：它同时**清除禁用标记**，所以之后开机会自启；" +
			"若只是想把 plugin_stop 关掉的插件开回来，用 plugin_start 更精确。",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name": map[string]interface{}{
					"type":        "string",
					"description": "插件名称",
				},
			},
			"required": []string{"name"},
		},
		Serial: true,
	}, func(args map[string]interface{}) (interface{}, error) {
		name, _ := args["name"].(string)
		if name == "" {
			return map[string]interface{}{"error": "name is required"}, nil
		}
		mgr := p.pluginMgr()
		if mgr == nil {
			return nil, fmt.Errorf("内核插件管理面不可用")
		}
		if err := mgr.EnablePlugin(name); err != nil {
			return nil, err
		}
		return map[string]interface{}{
			"status":     "enabled",
			"name":       name,
			"persistent": "禁用标记已清除（之后开机会自启）",
		}, nil
	})

	// ---- 运行态启停（设计 §2.6.7.4）----
	// ★ 与 plugin_enable/plugin_disable 的分工：
	//	plugin_enable/disable ⇒ **持久**：写 disabled_plugins，跨重启保留
	//	plugin_start/stop     ⇒ **运行态**：现在启停，不写任何配置
	// 缺了这两个的直接后果：agent 想"临时关掉某插件看现象"只能调
	// plugin_disable ⇒ 顺带把开机自启也关了 ⇒ 用户下次开机发现"怎么不启动了"。
	s.RegisterTool("plugin_start", sdk.ToolDef{
		Name: "plugin_start",
		Description: "**运行态**启动一个插件：现在拉起它，**不改持久状态**（重启后仍按" +
			"开机自启/禁用配置决定）。用于把 plugin_stop 关掉的插件开回来。" +
			"注意：被**持久禁用**的插件会被拒绝，那种情况请用 plugin_enable。",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name": map[string]interface{}{
					"type":        "string",
					"description": "插件名称",
				},
			},
			"required": []string{"name"},
		},
		Serial: true,
	}, func(args map[string]interface{}) (interface{}, error) {
		name, _ := args["name"].(string)
		if name == "" {
			return map[string]interface{}{"error": "name is required"}, nil
		}
		mgr := p.pluginMgr()
		if mgr == nil {
			return nil, fmt.Errorf("内核插件管理面不可用")
		}
		if err := mgr.StartPlugin(name); err != nil {
			return nil, err
		}
		return map[string]interface{}{
			"status": "started",
			"name":   name,
			// ★ 明确告知这是运行态操作，避免 agent 误以为改了持久设置
			"persistent": "未改动（重启后按开机自启/禁用配置决定）",
		}, nil
	})

	s.RegisterTool("plugin_stop", sdk.ToolDef{
		Name: "plugin_stop",
		Description: "**运行态**关闭一个插件：现在停掉它，**不改持久状态**" +
			"（不会影响开机自启，重启后该插件正常加载）。用于临时腾出资源或隔离问题。" +
			"与 plugin_disable 不同 —— 后者会**持久**禁用（跨重启保留）。",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name": map[string]interface{}{
					"type":        "string",
					"description": "插件名称",
				},
			},
			"required": []string{"name"},
		},
		Serial: true,
	}, func(args map[string]interface{}) (interface{}, error) {
		name, _ := args["name"].(string)
		if name == "" {
			return map[string]interface{}{"error": "name is required"}, nil
		}
		mgr := p.pluginMgr()
		if mgr == nil {
			return nil, fmt.Errorf("内核插件管理面不可用")
		}
		if err := mgr.StopPlugin(name); err != nil {
			return nil, err
		}
		return map[string]interface{}{
			"status":     "stopped",
			"name":       name,
			"persistent": "未改动（开机自启设置不变，重启后会重新加载）",
		}, nil
	})

	s.RegisterTool("plugin_remove", sdk.ToolDef{
		Name:        "plugin_remove",
		Description: "卸载一个已安装的外部插件",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name": map[string]interface{}{
					"type":        "string",
					"description": "插件名称",
				},
			},
			"required": []string{"name"},
		},
		// 卸插件：改磁盘与运行态
		Serial: true,
	}, func(args map[string]interface{}) (interface{}, error) {
		name, _ := args["name"].(string)
		if name == "" {
			return map[string]interface{}{"error": "name is required"}, nil
		}
		return p.removePlugin(name)
	})

	s.RegisterTool("plugin_info", sdk.ToolDef{
		Name:        "plugin_info",
		Description: "查看指定已安装插件的详细信息（版本、作者、描述等）",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name": map[string]interface{}{
					"type":        "string",
					"description": "插件名称",
				},
			},
			"required": []string{"name"},
		},
		// 已核实只读：查单个插件详情
		ParallelSafe: true,
	}, func(args map[string]interface{}) (interface{}, error) {
		name, _ := args["name"].(string)
		if name == "" {
			return map[string]interface{}{"error": "name is required"}, nil
		}
		return p.pluginInfo(name)
	})

	// ── 订阅：其他插件的更新请求（EventBus，避免它们直接 import internal/update）──
	// 为什么用事件而不是让插件调函数：
	//   · 请求方只说"我要更新"，不必知道怎么拉源码/编译/替换/回滚
	//   · 外置插件根本 import 不到内核内部包
	//   · 请求与进度都在总线上，WebUI 能显示"谁请求 → 到哪步 → 结果如何"
	// 注意：内核升级的**重启**仍走既有 KernelControlAPI（restartCh → exit 42→ guard 重拉），本订阅只负责"受理请求 + 执行替换"。
	if unsub, err := s.EventBus().Subscribe(events.EventUpdateRequest, p.onUpdateRequest); err == nil {
		p.unsubUpdateReq = unsub
	} else {
		log.Printf("[pluginmgr] subscribe update_request denied: %v", err)
	}

	s.RegisterTool("kernel_update", sdk.ToolDef{
		Name: "kernel_update",
		Description: "检查/升级**内核**（homed 二进制）。两阶段：默认（apply=false）只查 GitHub Release " +
			"与本地版本比较，不改动任何东西；看过结果后传 apply=true，并给出包来源二选一：" +
			"pkg=本机安装包路径，或 release=true 从最新 GitHub Release 自动下载。" +
			"升级流程：校验 → 备份 → 原子替换 → 由 guard 重拉 → 新内核启动时确认，失败自动回滚。" +
			"升级会让内核重启，连接断开数秒。",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"apply": map[string]interface{}{
					"type":        "boolean",
					"description": "true=执行升级；false/缺省=只检查。默认 false",
				},
				"pkg": map[string]interface{}{
					"type":        "string",
					"description": "安装包在本机的路径（.tar.gz）。与 release 二选一；给了 pkg 就优先用它",
				},
				"release": map[string]interface{}{
					"type":        "boolean",
					"description": "true=从仓库最新 GitHub Release 自动下载安装包。未给 pkg 时可用",
				},
			},
		},
		// 检查只读；apply 会替换二进制并重启内核
		Serial: true,
	}, func(args map[string]interface{}) (interface{}, error) {
		apply, _ := args["apply"].(bool)
		pkgPath, _ := args["pkg"].(string)
		release, _ := args["release"].(bool)
		if apply {
			return p.kernelUpdateApply(pkgPath, release)
		}
		return p.kernelUpdateCheck()
	})

	s.RegisterTool("plugin_update", sdk.ToolDef{
		Name: "plugin_update",
		Description: "检查/升级插件。两阶段设计：默认（apply=false）只**检查**哪些插件有新版，不改动任何东西；" +
			"看过清单后传 apply=true + plugins(all 或逗号分隔的名单) 真正升级：从插件仓库拉最新源码 → hmapdev 现场编译 → 安装新版（保留配置）。" +
			"未声明仓库的插件会明确说明无法自动更新。内置插件不在此列（随内核升级）。",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"apply": map[string]interface{}{
					"type":        "boolean",
					"description": "true=真正升级；false/缺省=只检查不改动。默认 false",
				},
				"plugins": map[string]interface{}{
					"type":        "string",
					"description": "升级范围：all=全部有更新的插件；或逗号分隔的名单如 qq,memo。仅 apply=true 时需要",
				},
			},
		},
		// 检查是只读；apply 会改磁盘与运行态 —— 按串行处理，避免与 install/remove 并发撞车
		Serial: true,
	}, func(args map[string]interface{}) (interface{}, error) {
		apply, _ := args["apply"].(bool)
		scope, _ := args["plugins"].(string)
		// 执行（apply=true）过 sudo 闸门；只检查（apply=false）只读，不拦。
		// 授权通过后内核会带 grant 旁路重跑本调用，那时 Require 返回
		// (nil,false)，继续往下走。
		if apply {
			if sudo := p.sdk.Sudo(); p.sdk != nil && sudo != nil {
				if res, required := sudo.Require(args, "update_apply", "执行插件更新需要授权"); required {
					return res, nil
				}
			}
		}
		return p.pluginUpdate(apply, scope)
	})
}

// pluginUpdate 是 plugin_update 工具的实现：两阶段（检查 / 升级）。
// ## 架构约束：三个入口共享一个底层
// 本方法与 WebAPI（/plugins/update）都调 internal/update 的
// Check/Upgrade —— 两份实现必然漂移（"agent 说没有更新、WebUI 却升了级"）。
// 这里只做**参数解析 + 范围选择 + 调底层 + 呈现**。
//
//	阶段 1（apply=false）：只检查，不改动任何东西
//	阶段 2（apply=true）： 对 plugins 指定的范围真正升级
//	  plugins=all     → 升级阶段 1 发现的全部有更新项
//	  plugins=qq,memo → 只升指定项（不管有没有更新都试）
//
// ## 为什么编译副本放在 pluginDir/_src
// 拉下来的源码副本留在磁盘上（而不是用完就删）：升级失败时它是现场，
// 用户能直接进目录看 hmapdev 的报错。目录以 _ 开头，不会被内核当成插件
// 加载（入口判定标准是 plugin.json，_src 里没有）。
func (p *Plugin) pluginUpdate(apply bool, scope string) (interface{}, error) {
	dir := p.pluginDir
	if dir == "" {
		return nil, fmt.Errorf("pluginDir 不可用（内核未提供插件目录）")
	}

	// ── 阶段 1：检查全部已装插件 ──
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("读插件目录 %s: %w", dir, err)
	}

	type item struct {
		manifest *plugin.PluginManifest
		repo     string
		info     *update.UpdateInfo
		// self 表示该插件实现自更新（外部插件，handler 在插件进程内）。
		// ★ 非 true 时走内核老路径：老路径只认「GitHub 仓库 + hmapdev 编译」，
		// 插件声明自更新说明它知道自己该怎么升（本地自研 / 私有仓 / 拉二进制）。
		self bool
	}
	type checkTask struct {
		manifest *plugin.PluginManifest
		pdir     string
	}
	var tasks []checkTask
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), "_") || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		pdir := filepath.Join(dir, e.Name())
		m, err := plugin.ReadManifest(pdir)
		if err != nil {
			continue // 不是插件目录
		}
		tasks = append(tasks, checkTask{manifest: m, pdir: pdir})
	}

	// 检查阶段并发执行：外部插件数量多，且老插件 RPC 探测会超时；
	// 串行会让 /plugins/update 迟迟不返回。每个插件独立超时，整体由并发度兜底。
	type checkResult struct {
		item   *item
		noRepo string
	}
	checkResults := make([]checkResult, len(tasks))
	var wg sync.WaitGroup
	sem := make(chan struct{}, updateCheckWorkers)
	for i := range tasks {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			m := tasks[i].manifest
			pdir := tasks[i].pdir
			// 优先：插件自己实现了自更新？
			// 外部插件的 provider 在**插件自己的进程里**，pluginmgr 拿不到 Go 接口，
			// 只能经 pluginMgr().UpdateCheck 反向调用（proc 桥 update.invoke）。
			// 内置插件（编译进 homed、无独立 plugin.bin）不属于自更新范围；
			// 老 SDK 二进制不认识 update.invoke，调用会无应答 —— 必须带超时。
			if mgr := p.pluginMgr(); mgr != nil && p.updateProbeEnabled(m.Name) {
				pid := p.pluginPID(m.Name)
				ctx, cancel := context.WithTimeout(context.Background(), updateProbeTimeout)
				info, err := mgr.UpdateCheck(ctx, m.Name)
				cancel()
				if err == nil {
					checkResults[i].item = &item{manifest: m, self: true,
						info: &update.UpdateInfo{
							Current:   m.Version,
							Latest:    info.LatestVersion,
							HasUpdate: info.HasUpdate,
							Reason:    info.Err,
						}}
					return
				}
				if updateUnsupportedErr(err) {
					p.markUpdateNoSupport(m.Name, pid)
				}
			}

			repo := update.RepoFromManifest(pdir)
			if repo == "" {
				checkResults[i].noRepo = m.Name
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), updateCheckTimeout)
			inf := update.CheckContext(ctx, pdir, repo)
			cancel()
			checkResults[i].item = &item{manifest: m, repo: repo, info: inf}
		}()
	}
	wg.Wait()

	var items []item
	var builtIn []string
	for _, r := range checkResults {
		if r.noRepo != "" {
			builtIn = append(builtIn, r.noRepo)
			continue
		}
		if r.item != nil {
			items = append(items, *r.item)
		}
	}

	// ── 汇总阶段 1 结果 ──
	type one struct {
		Name      string `json:"name"`
		Current   string `json:"current"`
		Latest    string `json:"latest,omitempty"`
		Repo      string `json:"repo,omitempty"`
		HasUpdate bool   `json:"has_update"`
		Reason    string `json:"reason,omitempty"`
	}
	checks := make([]one, 0, len(items))
	var updatable []string
	for _, it := range items {
		checks = append(checks, one{
			Name: it.manifest.Name, Current: it.manifest.Version,
			Latest: it.info.Latest, Repo: it.repo,
			HasUpdate: it.info.HasUpdate, Reason: it.info.Reason,
		})
		if it.info.HasUpdate {
			updatable = append(updatable, it.manifest.Name)
		}
	}
	sort.Strings(builtIn)

	if !apply {
		return map[string]interface{}{
			"apply":     false,
			"checked":   len(checks),
			"updatable": updatable,
			"no_repo":   builtIn, // 未声明仓库：无法自动更新（内置/私有）
			"plugins":   checks,
			"hint":      "确认清单后传 apply=true, plugins=all（或指定名单）执行升级",
		}, nil
	}

	// ── 阶段 2：升级 ──
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return map[string]interface{}{"error": "apply=true 需要 plugins（all 或逗号分隔名单）"}, nil
	}
	var targets []string
	if strings.EqualFold(scope, "all") {
		targets = updatable
		if len(targets) == 0 {
			return map[string]interface{}{
				"apply": true, "upgraded": []string{},
				"message": "没有可升级的插件（全部已是最新或未声明仓库）",
			}, nil
		}
	} else {
		for _, n := range strings.Split(scope, ",") {
			if n = strings.TrimSpace(n); n != "" {
				targets = append(targets, n)
			}
		}
	}

	// 源码副本目录（见函数头注释：留下当升级失败的现场）
	workDir := filepath.Join(dir, "_src")
	os.MkdirAll(workDir, 0755)
	hmapdev := "hmapdev"
	if _, err := exec.LookPath(hmapdev); err != nil {
		return nil, fmt.Errorf("hmapdev 不可用：现场编译插件需要它（PATH 或 sdk store 里找一下）")
	}

	type result struct {
		Name   string `json:"name"`
		From   string `json:"from"`
		To     string `json:"to"`
		Status string `json:"status"` // upgraded / up_to_date / failed
		Error  string `json:"error,omitempty"`
	}
	results := make([]result, 0, len(targets))
	nOK, nFail := 0, 0
	for _, name := range targets {
		pdir := filepath.Join(dir, name)
		if _, err := plugin.ReadManifest(pdir); err != nil {
			results = append(results, result{Name: name, Status: "failed",
				Error: "已安装插件里找不到 " + name})
			nFail++
			continue
		}

		// 优先：插件自己实现了自更新？
		// 先 dryrun 拿计划（含 PlanHash），再 apply 并把 PlanHash 交给插件校验。
		// dryrun/apply 都是插件进程内的 handler，经 pluginMgr 反向调用；
		// 插件没实现时两者都报错，自然回落到下面的老路径。
		if mgr := p.pluginMgr(); mgr != nil && p.updateProbeEnabled(name) {
			pid := p.pluginPID(name)
			dctx, dcancel := context.WithTimeout(context.Background(), updateDryRunTimeout)
			plan, derr := mgr.UpdateDryRun(dctx, name)
			dcancel()
			if derr == nil {
				actx, acancel := context.WithTimeout(context.Background(), updateApplyTimeout)
				res, aerr := mgr.UpdateApply(actx, name, sdk.UpdateGrant{PlanHash: plan.PlanHash})
				acancel()
				if aerr != nil {
					results = append(results, result{Name: name, From: plan.From, To: plan.To,
						Status: "failed", Error: aerr.Error()})
					nFail++
					continue
				}
				st := "upgraded"
				if !res.Applied {
					st = "failed"
					nFail++
				} else {
					nOK++
				}
				results = append(results, result{Name: name, From: plan.From, To: plan.To,
					Status: st, Error: res.Err})
				continue
			}
			if updateUnsupportedErr(derr) {
				p.markUpdateNoSupport(name, pid)
			}
		}

		repo := update.RepoFromManifest(pdir)
		if repo == "" {
			results = append(results, result{Name: name, Status: "failed",
				Error: "未声明仓库，无法自动升级"})
			nFail++
			continue
		}
		from := update.VersionFromManifest(pdir)
		up, err := update.Upgrade(repo, workDir, hmapdev)
		if err != nil {
			if strings.Contains(err.Error(), "已是最新") {
				results = append(results, result{Name: name, From: from, To: from,
					Status: "up_to_date"})
				continue
			}
			results = append(results, result{Name: name, From: from, Status: "failed",
				Error: err.Error()})
			nFail++
			continue
		}
		// 产物交给既有安装通道（保留配置、原地覆盖）——不在这里重写安装逻辑
		if _, ierr := p.installFromPath(up.HmapPath, true); ierr != nil {
			results = append(results, result{Name: name, From: from, To: up.To,
				Status: "failed", Error: "编译成功但安装失败: " + ierr.Error()})
			nFail++
			continue
		}
		results = append(results, result{Name: name, From: from, To: up.To,
			Status: "upgraded"})
		nOK++
	}

	return map[string]interface{}{
		"apply":   true,
		"scope":   scope,
		"ok":      nOK,
		"failed":  nFail,
		"results": results,
		"hint":    "升级成功后插件会以新版本重启；若插件未自动重启，调 plugin_restart",
	}, nil
}

// ======== HTTP API ========

func (p *Plugin) startHTTPServer() {
	p.mux.HandleFunc("/plugins", p.handlePlugins)
	p.mux.HandleFunc("/plugins/", p.handlePluginByID)
	// 插件更新：与 agent 的 plugin_update 工具**同一个底层**
	// （都走 p.pluginUpdate → internal/update），只差参数来源。
	p.mux.HandleFunc("/plugins/update", p.handlePluginsUpdate)

	listen, err := net.Listen("tcp", p.httpAddr)
	if err != nil {
		log.Printf("[pluginmgr] HTTP listen: %v", err)
		return
	}
	// 用**实际绑定**的地址而非配置值：配 :0 时只有 net.Listener 知道真实端口。
	// 这也让 httpURL 在多实例/测试下始终指向本实例真正监听的端点。
	url := "http://" + listen.Addr().String()
	p.mu.Lock()
	p.listen = listen
	p.httpURL = url
	p.mu.Unlock()

	p.server = &http.Server{Handler: p.mux}
	go func() {
		log.Printf("[pluginmgr] HTTP API on %s", url)
		if err := p.server.Serve(listen); err != nil && err != http.ErrServerClosed {
			log.Printf("[pluginmgr] HTTP serve: %v", err)
		}
	}()
}

// HTTPURL 返回本实例实际监听的基地址（形如 http://127.0.0.1:9876）；
// 未启动或禁用时返回空串。供诊断与需要知道“到底在哪个端口”的调用方使用。
func (p *Plugin) HTTPURL() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.httpURL
}

// handlePluginsUpdate 是 /plugins/update 的 WebAPI 入口。
// GET            → 检查更新（apply=false 的语义，只读）
// POST {plugins} → 升级（apply=true；plugins=all 或逗号名单）
// 与 agent 工具共用 p.pluginUpdate —— 本 handler 不含任何业务逻辑，
// 只做 HTTP 形状的转换。若在这里重写更新逻辑，就会出现
// "WebUI 查到有更新、agent 查不到"的分裂状态。
func (p *Plugin) handlePluginsUpdate(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		out, err := p.pluginUpdate(false, "")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, out)
	case http.MethodPost:
		var body struct {
			Plugins string `json:"plugins"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		out, err := p.pluginUpdate(true, body.Plugins)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, out)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (p *Plugin) handlePlugins(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list, err := p.listPlugins()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, list)

	case http.MethodPost:
		ct := r.Header.Get("Content-Type")
		if strings.HasPrefix(ct, "application/json") {
			var body struct {
				URL       string `json:"url"`
				Path      string `json:"path"`
				Overwrite bool   `json:"overwrite"` // 已存在时原地更新（保留配置）
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "invalid json", http.StatusBadRequest)
				return
			}
			switch {
			case body.URL != "":
				result, err := p.installFromURL(body.URL, body.Overwrite)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
					return
				}
				writeJSON(w, http.StatusOK, result)
			case body.Path != "":
				result, err := p.installFromPath(body.Path, body.Overwrite)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
					return
				}
				writeJSON(w, http.StatusOK, result)
			default:
				http.Error(w, "url or path is required", http.StatusBadRequest)
				return
			}
		} else {
			data, err := readLimited(r.Body, p.maxPackageBytes)
			if err != nil {
				http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
				return
			}
			result, err := p.installFromData(data, false)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, result)
		}

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (p *Plugin) handlePluginByID(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/plugins/")
	name = strings.TrimSuffix(name, "/")
	if name == "" {
		http.Error(w, "plugin name required", http.StatusBadRequest)
		return
	}

	switch r.Method {
	case http.MethodGet:
		info, err := p.pluginInfo(name)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, info)

	case http.MethodDelete:
		result, err := p.removePlugin(name)
		if err != nil {
			// 内置插件禁卸 → 409 Conflict；不存在 → 404；其余删除失败 → 500
			msg := err.Error()
			switch {
			case strings.Contains(msg, "built-in plugin"):
				writeJSON(w, http.StatusConflict, map[string]interface{}{"error": msg, "name": name, "plugin_type": "builtin"})
			case strings.Contains(msg, "not found"):
				writeJSON(w, http.StatusNotFound, map[string]interface{}{"error": msg, "name": name})
			default:
				writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": msg, "name": name})
			}
			return
		}
		writeJSON(w, http.StatusOK, result)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// ======== Core Logic ========

func (p *Plugin) installFromPath(path string, overwrite bool) (interface{}, error) {
	// 本地文件同样走限流读：先 Stat 拿大小快速拒绝（避免白读一遍），
	// 再用 readLimited 兜住"Stat 与读取之间文件变大"的竞态。
	if p.maxPackageBytes > 0 {
		if st, err := os.Stat(path); err == nil && st.Size() > p.maxPackageBytes {
			return nil, errPackageTooLarge(p.maxPackageBytes)
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}
	defer f.Close()
	data, err := readLimited(f, p.maxPackageBytes)
	if err != nil {
		return nil, err
	}
	return p.installFromData(data, overwrite)
}

func (p *Plugin) installFromURL(rawURL string, overwrite bool) (interface{}, error) {
	log.Printf("[pluginmgr] downloading: %s", rawURL)

	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("unsupported URL scheme: %s (only http/https allowed)", parsed.Scheme)
	}

	resp, err := downloadClient.Get(rawURL)
	if err != nil {
		return nil, fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download returned %s", resp.Status)
	}

	// 先用 Content-Length 快速拒绝（覆盖绝大多数情况），再用 readLimited
	// 兜住分块传输（Content-Length 缺失或撒谎）。
	if p.maxPackageBytes > 0 && resp.ContentLength > p.maxPackageBytes {
		return nil, errPackageTooLarge(p.maxPackageBytes)
	}
	data, err := readLimited(resp.Body, p.maxPackageBytes)
	if err != nil {
		return nil, err
	}

	result, err := p.installFromData(data, overwrite)
	if err != nil {
		return nil, err
	}

	if m, ok := result.(map[string]interface{}); ok {
		m["source"] = "url"
		result = m
	}
	return result, nil
}

// preservedPluginDirs 是升级时必须**原样保留**的顶层目录。
// ## 为什么
// 升级实现是「旧目录改名 .bak → 解压新包 → 删 .bak」。而插件包里**不含**
// 这些东西，它们按设计就在 .gitignore / 构建期注入：
//
//	work/              插件运行时可写目录（HA_PLUGIN_WORK_DIR）。
//	                   qq 的 2.2GB NapCat 运行时、QQ 登录态、配置文件都在里面 ——
//	                   整目录丢掉的后果是它再也拉不起 QQ（"未找到 QQ 可执行文件"），
//	                   且用户必须重新扫码登录。
//	rawfile/napcat/    构建脚本注入的内嵌 NapCat（112MB，不入包）
//	rawfile/models/    Vosk ASR 模型（66MB，不入包）
//
// 只保这两类：其余（plugin.bin / plugin.json / skill / 包内 rawfile）
// 都是"包的内容"，必须被新包整体替换，否则会出现新旧混装。
var preservedPluginDirs = []string{
	"work",
	filepath.Join("rawfile", "napcat"),
	filepath.Join("rawfile", "models"),
}

// installFromData 安装（或 overwrite=true 时原地更新）插件包。
// 更新语义：StopAndUnload 停止旧实例但保留配置表；保留运行时目录
// （见 preservedPluginDirs）、备份旧目录→解压新包→失败回滚。
// 更新后配置与运行态原样生效，无需用户手动卸载重装。
func (p *Plugin) installFromData(data []byte, overwrite bool) (interface{}, error) {
	pkg, err := validatePackage(data)
	if err != nil {
		return map[string]interface{}{
			"error":   "invalid package",
			"details": err.Error(),
		}, nil
	}

	dir := p.pluginDir
	if dir == "" {
		return map[string]interface{}{"error": "plugin dir not configured"}, nil
	}

	target := filepath.Join(dir, pkg.Name)
	var oldVersion string
	existing := false
	if m, err := plugin.ReadManifest(target); err == nil && m != nil {
		existing = true
		oldVersion = m.Version
	} else if _, statErr := os.Stat(target); statErr == nil {
		existing = true // 目录存在但 manifest 不可读：视为已安装、版本未知
	}

	if existing && !overwrite {
		return map[string]interface{}{
			"error":   "plugin already exists",
			"name":    pkg.Name,
			"version": pkg.Version,
			"current": oldVersion,
			"action":  "remove_first",
			"hint":    `传 "overwrite": true 可原地更新（保留配置）`,
		}, nil
	}

	if existing && overwrite {
		// ★ 先记住升级前是否在运行：StopAndUnload 会把它停掉，而升级不该顺手改变运行状态。
		wasLoaded := false
		if p.sdk != nil && p.sdk.PluginMgr() != nil {
			for _, rt := range p.sdk.PluginMgr().ListPluginRuntimes() {
				if rt.Name == pkg.Name && rt.Loaded {
					wasLoaded = true
					break
				}
			}
		}

		// 原地更新：停旧实例（保留配置表），备份旧目录，解压新包，失败回滚。
		if p.sdk != nil && p.sdk.PluginMgr() != nil {
			if err := p.sdk.PluginMgr().StopAndUnload(pkg.Name); err != nil {
				log.Printf("[pluginmgr] StopAndUnload %s: %v", pkg.Name, err)
			}
		}
		backup := target + ".bak"
		os.RemoveAll(backup)

		// ★★ 暂存目录必须与 backup 分开：stash 先建目录，紧接着
		// os.Rename(target, backup) 会因目标目录已存在而 EEXIST 失败。
		stash := target + ".rt"
		os.RemoveAll(stash)
		kept, keepErr := stashPreservedDirs(target, stash)

		if err := os.Rename(target, backup); err != nil {
			restorePreservedDirs(target, stash, kept)
			os.RemoveAll(stash)
			return map[string]interface{}{
				"error":   "backup old plugin dir failed",
				"details": err.Error(),
			}, nil
		}
		if keepErr != nil {
			log.Printf("[pluginmgr] %s: preserve runtime dirs: %v (they may be lost)", pkg.Name, keepErr)
		}
		if err := extractPackage(data, dir); err != nil {
			os.RemoveAll(target)
			if rbErr := os.Rename(backup, target); rbErr != nil {
				return map[string]interface{}{
					"error":    "extract failed AND rollback failed",
					"details":  err.Error(),
					"rollback": rbErr.Error(),
				}, nil
			}
			if rerr := restorePreservedDirs(target, stash, kept); rerr != nil {
				log.Printf("[pluginmgr] %s: rollback preserve dirs: %v", pkg.Name, rerr)
			}
			os.RemoveAll(stash)
			if p.sdk != nil && p.sdk.PluginMgr() != nil {
				_ = p.sdk.PluginMgr().ReloadOne(pkg.Name)
			}
			return map[string]interface{}{
				"error":   "extract failed (rolled back to " + oldVersion + ")",
				"details": err.Error(),
			}, nil
		}
		// ★ 把运行时目录挪回新目录（在删 .bak / .rt 之前做）。
		if err := restorePreservedDirs(target, stash, kept); err != nil {
			log.Printf("[pluginmgr] %s: restore runtime dirs: %v", pkg.Name, err)
		}
		os.RemoveAll(stash)
		os.RemoveAll(backup)

		// 随包 skill 由内核在插件加载时直接登记（不再经安装时移交）。

		// 升级前在跑的插件，升级后自动拉回来（运行状态不该被"换个包"改变）。
		// 失败不阻断安装：返回里如实写 running_restored=false，调用方可见。
		runningRestored := false
		if wasLoaded && p.sdk != nil && p.sdk.PluginMgr() != nil {
			if err := p.sdk.PluginMgr().StartPlugin(pkg.Name); err != nil {
				log.Printf("[pluginmgr] post-upgrade restart of %s failed: %v (plugin is installed, run plugin_start manually)", pkg.Name, err)
			} else {
				runningRestored = true
			}
		}

		checksum := fmt.Sprintf("%x", sha256.Sum256(data))
		action := "upgraded"
		if cmpVersion(pkg.Version, oldVersion) < 0 {
			action = "downgraded"
		} else if cmpVersion(pkg.Version, oldVersion) == 0 {
			action = "reinstalled"
		}
		return map[string]interface{}{
			"status":           "installed",
			"name":             pkg.Name,
			"version":          pkg.Version,
			"previous_version": oldVersion,
			"entry":            pkg.Entry,
			"checksum":         checksum,
			"action":           action,
			"reload_required":  true,
			"config_kept":      true,
			"was_running":      wasLoaded,
			"running_restored": runningRestored,
		}, nil
	}

	if err := extractPackage(data, dir); err != nil {
		return map[string]interface{}{
			"error":   "extract failed",
			"details": err.Error(),
		}, nil
	}

	checksum := fmt.Sprintf("%x", sha256.Sum256(data))

	// 随包 skill 由内核在插件加载时直接登记（不再经安装时移交）。
	return map[string]interface{}{
		"status":   "installed",
		"name":     pkg.Name,
		"version":  pkg.Version,
		"entry":    pkg.Entry,
		"checksum": checksum,
		"action":   "reload_required",
	}, nil
}

// cmpVersion 比较点分版本号：a<b 返回 -1，a>b 返回 1，相等返回 0。
// 非数字段按字符串比较；长度不齐缺段视作 0。
func cmpVersion(a, b string) int {
	parse := func(s string) []int {
		parts := strings.SplitN(strings.TrimPrefix(strings.TrimSpace(s), "v"), ".", 4)
		out := make([]int, 0, len(parts))
		for _, p := range parts {
			n, err := strconv.Atoi(strings.TrimSpace(p))
			if err != nil {
				n = 0
			}
			out = append(out, n)
		}
		for len(out) < 3 {
			out = append(out, 0)
		}
		return out
	}
	a1, b1 := parse(a), parse(b)
	for i := range a1 {
		if a1[i] < b1[i] {
			return -1
		}
		if a1[i] > b1[i] {
			return 1
		}
	}
	return 0
}

func (p *Plugin) listPlugins() (interface{}, error) {
	dir := p.pluginDir
	if dir == "" {
		return []map[string]interface{}{}, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []map[string]interface{}{}, nil
		}
		return nil, err
	}

	// 运行期状态一次取齐，避免逐个插件回内核查。
	runtimes := map[string]sdk.PluginRuntimeInfo{}
	if mgr := p.pluginMgr(); mgr != nil {
		for _, rt := range mgr.ListPluginRuntimes() {
			runtimes[rt.Name] = rt
		}
	}

	var plugins []map[string]interface{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		m, err := plugin.ReadManifest(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		item := map[string]interface{}{
			"name":        m.Name,
			"version":     m.Version,
			"description": m.Description,
			"author":      m.Author,
			"entry":       m.Entry,
			"deprecated":  m.Deprecated,
		}
		// auto_start 来自清单本身（即使插件从未被内核记录过也要能读到）：
		// 前端要区分「按需待命」与「该起没起」，不能只看 loaded。
		item["auto_start"] = m.ShouldAutoStart()
		if rt, ok := runtimes[m.Name]; ok {
			item["loaded"] = rt.Loaded
			item["alive"] = rt.Alive
			item["disabled"] = rt.Disabled
			item["channel"] = rt.Channel
			item["runtime_stopped"] = rt.RuntimeStopped
			item["builtin"] = rt.Builtin
			if rt.PID > 0 {
				item["pid"] = rt.PID
			}
			if rt.CrashCount > 0 {
				item["crash_count"] = rt.CrashCount
			}
			if len(rt.Tools) > 0 {
				item["tool_count"] = len(rt.Tools)
			}
		}
		plugins = append(plugins, item)
	}
	if plugins == nil {
		plugins = []map[string]interface{}{}
	}
	return plugins, nil
}

// pluginMgr 取内核插件管理面（可能为 nil：单测/未注入）。
func (p *Plugin) pluginMgr() sdk.PluginManager {
	if p.sdk == nil {
		return nil
	}
	return p.sdk.PluginMgr()
}

// pluginStatus 返回插件运行期状态（进程存活/PID/崩溃计数/工具清单）。
func (p *Plugin) pluginStatus(name string) (interface{}, error) {
	mgr := p.pluginMgr()
	if mgr == nil {
		return nil, fmt.Errorf("内核插件管理面不可用")
	}
	if name != "" {
		info, ok := mgr.PluginRuntime(name)
		if !ok {
			return nil, fmt.Errorf("plugin %q not found", name)
		}
		return info, nil
	}

	all := mgr.ListPluginRuntimes()
	// 汇总一行：让模型不用自己数就能看出“有东西挂了”。
	var loaded, dead int
	var unhealthy []string
	for _, rt := range all {
		if rt.Loaded {
			loaded++
		}
		if rt.Loaded && !rt.Alive {
			dead++
			unhealthy = append(unhealthy, rt.Name)
			continue
		}
		if rt.CrashCount > 0 {
			unhealthy = append(unhealthy, fmt.Sprintf("%s(崩溃%d次)", rt.Name, rt.CrashCount))
		}
	}
	sort.Strings(unhealthy)
	return map[string]interface{}{
		"total":     len(all),
		"loaded":    loaded,
		"dead":      dead,
		"unhealthy": unhealthy,
		"plugins":   all,
	}, nil
}

// restartPlugin 重启单个插件（保留配置）。
// 与 plgreload 的区别：后者按入口文件 hash 增量重载，二进制没改就不动；
// 而进程被 kill 时二进制正是没改的，所以一定要有一个无条件重启的入口。
func (p *Plugin) restartPlugin(name string) (interface{}, error) {
	mgr := p.pluginMgr()
	if mgr == nil {
		return nil, fmt.Errorf("内核插件管理面不可用")
	}
	if _, ok := mgr.PluginRuntime(name); !ok {
		return nil, fmt.Errorf("plugin %q not found", name)
	}
	if mgr.IsPluginDisabled(name) {
		return nil, fmt.Errorf("plugin %s 已被禁用，请先启用再重启", name)
	}
	if err := mgr.ReloadOne(name); err != nil {
		return nil, fmt.Errorf("restart %s: %w", name, err)
	}
	info, _ := mgr.PluginRuntime(name)
	return map[string]interface{}{
		"status":  "restarted",
		"name":    name,
		"runtime": info,
	}, nil
}

func (p *Plugin) removePlugin(name string) (interface{}, error) {
	// 内置插件只能禁用不能卸载：目录下无产物，且从注册表删除会破坏内核依赖。
	if p.sdk != nil && p.sdk.PluginMgr() != nil && p.sdk.PluginMgr().IsBuiltinPlugin(name) {
		return nil, fmt.Errorf("plugin %s is a built-in plugin and cannot be unloaded", name)
	}

	dir := filepath.Join(p.pluginDir, name)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return nil, fmt.Errorf("plugin %s not found", name)
	}

	// 先经内核卸载：停止插件（stop handlers + Stop）并执行插件注册的 onRemove 回调
	if p.sdk != nil && p.sdk.PluginMgr() != nil {
		if err := p.sdk.PluginMgr().RemovePlugin(name); err != nil {
			log.Printf("[pluginmgr] RemovePlugin %s: %v", name, err)
		}
	}

	if err := os.RemoveAll(dir); err != nil {
		return nil, fmt.Errorf("remove plugin dir: %w", err)
	}

	// 同步清理禁用表
	if p.sdk != nil && p.sdk.PluginMgr() != nil {
		if err := p.sdk.PluginMgr().EnablePlugin(name); err != nil {
			log.Printf("[pluginmgr] enable %s after remove: %v", name, err)
		}
	}

	// 卸载已即时生效（停止+注册表移除+目录删除），无需 reload
	return map[string]interface{}{
		"status":          "removed",
		"name":            name,
		"reload_required": false,
	}, nil
}

func (p *Plugin) pluginInfo(name string) (interface{}, error) {
	dir := filepath.Join(p.pluginDir, name)
	m, err := plugin.ReadManifest(dir)
	if err != nil {
		return nil, fmt.Errorf("plugin %q not found", name)
	}
	info := map[string]interface{}{
		"name":        m.Name,
		"version":     m.Version,
		"description": m.Description,
		"author":      m.Author,
		"license":     m.License,
		"homepage":    m.Homepage,
		"repository":  m.Repository,
		"entry":       m.Entry,
		"min_version": m.MinVersion,
		"tags":        m.Tags,
		"deprecated":  m.Deprecated,
	}

	entries, _ := os.ReadDir(dir)
	var files []string
	for _, e := range entries {
		if !e.IsDir() {
			files = append(files, e.Name())
		}
	}
	info["files"] = files

	return info, nil
}

// ======== Package Validation ========

type pluginPackage struct {
	Name      string   `json:"name"`
	Version   string   `json:"version"`
	Entry     string   `json:"entry"`
	Platforms []string `json:"platforms,omitempty"`
	// Repository 是插件的源码仓库地址。
	// ★ 复用既有字段名（PluginManifest.Repository 早已存在、plugin_install
	// 也已在输出它），不另立 "repo" —— 同一件事记两处必然漂移。
	// plugin_update 靠它「拉最新源码 → 现场编译 → 安装新版」。
	// 为空表示未声明仓库（私有插件 / 内置插件 / 手工装的产物），
	// 此时 plugin_update 必须**明确说"未声明仓库"**而不是假装可用。
	Repository string `json:"repository,omitempty"`
}

const (
	// defaultMaxPackageMB 是插件包默认上限（MB）。
	// 为什么给这么大：内嵌运行时的插件包本身就接近 100MB
	// （node 二进制约 50MB + pi 依赖闭包约 50MB，压缩后）。
	// 这个值只作为"防止手滑传错文件"的兜底，真正的 DoS 防护
	// 由 readLimited 在**读取前**按 Content-Length / LimitReader 完成。
	// 需要更大（或不需要限制）时改插件设置 max_package_mb（0 = 不限）。
	defaultMaxPackageMB = 512
)

// errPackageTooLarge 是统一的超限错误（三种入口共用）。
func errPackageTooLarge(limit int64) error {
	return fmt.Errorf("package too large (>%dMB)；如确需更大，请调整插件设置 max_package_mb（0 = 不限）", limit>>20)
}

// parseLimitMB 把配置值解析成字节上限（0 = 不限）。
// ★ 必须处理 string：插件配置从 DB 读出来是**字符串**
// （config.PluginSettings.Get → openFromStorage 返回 string），
// 不是 int/float64。初版照抄了 agentcli 的 `v.(float64)` 假设，
// 于是 switch 一个分支都不匹配 ⇒ **配置被静默忽略**，
// 用户改了 max_package_mb 却不生效，且没有任何提示。
// 兼容其它形态是为了稳健（不同装配路径可能给出不同静态类型），
// 但 string 是真实路径，必须有（无自动守护，靠 review）。
func parseLimitMB(v interface{}) int64 {
	var mb int64
	switch n := v.(type) {
	case string:
		s := strings.TrimSpace(n)
		if s == "" {
			return int64(defaultMaxPackageMB) << 20
		}
		parsed, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			log.Printf("[pluginmgr] max_package_mb=%q is not an integer, falling back to default %dMB", s, defaultMaxPackageMB)
			return int64(defaultMaxPackageMB) << 20
		}
		mb = parsed
	case int:
		mb = int64(n)
	case int64:
		mb = n
	case float64:
		mb = int64(n)
	default:
		log.Printf("[pluginmgr] max_package_mb has unexpected type (%T), falling back to default %dMB", v, defaultMaxPackageMB)
		return int64(defaultMaxPackageMB) << 20
	}
	if mb < 0 {
		// 负数视为"不限"（与 0 同义），而不是"拒一切" ——
		// 配置误填负号不该让插件系统完全不可用。
		mb = 0
	}
	return mb << 20
}

// readLimited 读入 reader 并在 **读取过程中** 施加上限。
// ★ 为什么必须在这里做，而不是读完再检查：
// limit <= 0 表示不限制。
func readLimited(r io.Reader, limit int64) ([]byte, error) {
	if limit <= 0 {
		return io.ReadAll(r)
	}
	// 多读 1 字节：能读到 limit+1 才说明确实超了，
	// 否则恰好等于 limit 的包会被误判（边界差一）。
	lr := io.LimitReader(r, limit+1)
	data, err := io.ReadAll(lr)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errPackageTooLarge(limit)
	}
	return data, nil
}

// validatePackage 只做**结构合法性**校验（元数据、平台二进制、路径安全）。
// 大小不在这里判：它必须在读入内存之前决定，见 readLimited。
func validatePackage(data []byte) (*pluginPackage, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("invalid zip: %w", err)
	}

	// ★ 路径检查必须遍历**全部**条目，与找 manifest 分开。
	for _, f := range reader.File {
		if strings.Contains(f.Name, "..") || strings.HasPrefix(f.Name, "/") {
			return nil, fmt.Errorf("invalid path: %s", f.Name)
		}
	}

	var pkg pluginPackage
	hasManifest := false

	for _, f := range reader.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if f.Name != "plugin.json" {
			continue
		}
		hasManifest = true
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("read manifest: %w", err)
		}
		mData, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("read manifest: %w", err)
		}
		if err := json.Unmarshal(mData, &pkg); err != nil {
			return nil, fmt.Errorf("parse manifest: %w", err)
		}
		break
	}

	if !hasManifest {
		return nil, fmt.Errorf("missing plugin.json")
	}
	if pkg.Name == "" {
		return nil, fmt.Errorf("manifest: name required")
	}
	if pkg.Version == "" {
		return nil, fmt.Errorf("manifest: version required")
	}
	if pkg.Entry == "" {
		return nil, fmt.Errorf("manifest: entry required")
	}

	// verify at least one valid binary exists for any platform
	hasBinary := false
	zipEntries := map[string]bool{}
	for _, f := range reader.File {
		if !f.FileInfo().IsDir() {
			zipEntries[f.Name] = true
		}
	}

	if len(pkg.Platforms) > 0 {
		// bundle mode：每个声明的平台都要有对应二进制。
		// 子进程模式下条目形式为 plugin.bin.<goos>.<goarch>，
		// 故按前缀匹配而不枚举架构（同一 OS 可能有 amd64/arm64 两份）。
		for _, plat := range pkg.Platforms {
			prefix := "plugin.bin." + plat + "."
			found := false
			for name := range zipEntries {
				if strings.HasPrefix(name, prefix) {
					found = true
					break
				}
			}
			if found {
				hasBinary = true
			}
		}
	} else {
		// legacy mode: check entry exists and is a known binary
		if zipEntries[pkg.Entry] && validBinaries[pkg.Entry] {
			hasBinary = true
		}
	}

	if !hasBinary {
		return nil, fmt.Errorf("no valid binary found in package (entry=%q, platforms=%v)", pkg.Entry, pkg.Platforms)
	}

	return &pkg, nil
}

// copyZipEntry 解压 zip 中的单个文件到目标路径。
func copyZipEntry(f *zip.File, dest string) error {
	os.MkdirAll(filepath.Dir(dest), 0755)
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("open %s: %w", f.Name, err)
	}
	defer rc.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
	if err != nil {
		return fmt.Errorf("create %s: %w", dest, err)
	}
	defer out.Close()
	_, err = io.Copy(out, rc)
	return err
}

func extractPackage(data []byte, pluginDir string) error {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}

	// 先读 manifest 确定插件名和平台信息
	var pkgName string
	var declaredPlatforms []string
	for _, f := range reader.File {
		if f.Name == "plugin.json" && !f.FileInfo().IsDir() {
			rc, _ := f.Open()
			mData, _ := io.ReadAll(rc)
			rc.Close()
			var m struct {
				Name      string   `json:"name"`
				Platforms []string `json:"platforms"`
			}
			json.Unmarshal(mData, &m)
			pkgName = m.Name
			declaredPlatforms = m.Platforms
			break
		}
	}
	if pkgName == "" {
		return fmt.Errorf("cannot determine plugin name")
	}

	target := filepath.Join(pluginDir, pkgName)
	os.MkdirAll(target, 0755)

	zipBin, canonicalName := platformBinary()
	isBundle := declaredPlatforms != nil

	for _, f := range reader.File {
		fpath := filepath.Join(target, f.Name)
		if !strings.HasPrefix(filepath.Clean(fpath), filepath.Clean(target)+string(os.PathSeparator)) {
			return fmt.Errorf("path traversal: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			os.MkdirAll(fpath, 0755)
			continue
		}

		// bundle mode: skip other platforms' platform-specific binaries
		if isBundle && isPlatformBinary(f.Name) && f.Name != zipBin {
			continue
		}

		// 平台二进制重命名为规范名（plugin.bin.linux.amd64 → plugin.bin）
		dest := fpath
		if isBundle && f.Name == zipBin && canonicalName != zipBin {
			dest = filepath.Join(target, canonicalName)
		}

		if err := copyZipEntry(f, dest); err != nil {
			return err
		}

		// 子进程插件必须可执行。
		if filepath.Base(dest) == "plugin.bin" {
			if err := os.Chmod(dest, 0o755); err != nil {
				return fmt.Errorf("chmod %s: %w", dest, err)
			}
		}
	}

	return nil
}

// 为什么要挪而不是"先拷一份"：qq 的 work/ 是 2.2GB，拷贝既慢又要双倍空间，
// 而同一文件系统内的 rename 是瞬时的、不占额外空间。
// 不存在的目录跳过（首次安装、或插件本来就没有这些目录），不算错误。
func stashPreservedDirs(target, stashRoot string) ([]string, error) {
	var moved []string
	for _, rel := range preservedPluginDirs {
		src := filepath.Join(target, rel)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		dst := filepath.Join(stashRoot, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return moved, fmt.Errorf("mkdir %s: %w", filepath.Dir(dst), err)
		}
		if err := os.Rename(src, dst); err != nil {
			return moved, fmt.Errorf("stash %s: %w", rel, err)
		}
		moved = append(moved, rel)
	}
	return moved, nil
}

// restorePreservedDirs 把 stashPreservedDirs 挪走的目录挪回 target。
// 挪之前先删 target 下的同名路径：那是新包解出来的（例如包内 rawfile/），
// 而我们要的是含 napcat/models 的旧目录，两者不能混。
// 只删我们确实 stash 过的那些相对路径，不碰其它内容。
func restorePreservedDirs(target, stashRoot string, rels []string) error {
	for _, rel := range rels {
		src := filepath.Join(stashRoot, rel)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		dst := filepath.Join(target, rel)
		if err := os.RemoveAll(dst); err != nil {
			return fmt.Errorf("clear %s: %w", rel, err)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return fmt.Errorf("mkdir %s: %w", filepath.Dir(dst), err)
		}
		if err := os.Rename(src, dst); err != nil {
			return fmt.Errorf("restore %s: %w", rel, err)
		}
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
