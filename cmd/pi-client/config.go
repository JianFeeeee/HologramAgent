package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// systemConfigPath 是 install-service 写入的全局配置位置。
// 默认读取顺序：/etc 下已安装的配置优先，其次用户目录配置 —— 这样在
// 树莓派上装完服务后，直接运行 hologram-pi-client 无需重复传 --config。
const systemConfigPath = "/etc/hologram-pi-client/config.json"

// DefaultServerURL 是初始配置模板里的门户地址。仅作为可编辑默认值；
// 实际部署请按自己的服务地址修改。
const DefaultServerURL = "https://homeagent.jianfgit.xyz"

// Config 是 pi-client 的配置。字段名与 JSON 一一对应，便于手改。
type Config struct {
	ServerURL string `json:"server_url"`
	APIKey    string `json:"api_key"`
	ChatAgent string `json:"chat_agent"`

	HistoryLimit int `json:"history_limit"`

	// 设备桥：device_token 为空即自动不启动；device_enabled=false 可显式关闭。
	DeviceEnabled    bool   `json:"device_enabled"`
	DeviceID         string `json:"device_id"`
	DeviceName       string `json:"device_name"`
	DeviceToken      string `json:"device_token"`
	DeviceGateway    string `json:"device_gateway"`
	DeviceAuthorized bool   `json:"device_authorized"`

	ScreensueDuration int `json:"screensue_duration"`

	// 远程命令白名单（精确命令行匹配，空白归一化）。故意保守。
	ExtraAllowCommands []string `json:"extra_allow_commands"`

	ClipboardMaxBytes int `json:"clipboard_max_bytes"`

	SocketPath           string `json:"socket_path"`
	DataDir              string `json:"data_dir"`
	TelemetryIntervalSec int    `json:"telemetry_interval_sec"`
}

// DefaultConfig 返回带缺省值的配置。
func DefaultConfig() *Config {
	home, _ := os.UserHomeDir()
	if home == "" {
		home = "."
	}
	host, _ := os.Hostname()
	if host == "" {
		host = "pi"
	}
	return &Config{
		ServerURL:            DefaultServerURL,
		APIKey:               "",
		ChatAgent:            "main",
		HistoryLimit:         60,
		DeviceEnabled:        true,
		DeviceID:             "pi-" + sanitizeDeviceID(host),
		DeviceName:           "Hologram Pi (" + host + ")",
		DeviceToken:          "",
		DeviceGateway:        "",
		DeviceAuthorized:     true,
		ScreensueDuration:    10,
		ClipboardMaxBytes:    2 << 20,
		SocketPath:           filepath.Join(home, ".cache", "hologram-pi-client", "hub.sock"),
		DataDir:              filepath.Join(home, ".local", "share", "hologram-pi-client"),
		TelemetryIntervalSec: 2,
	}
}

func defaultConfigPath() string {
	if st, err := os.Stat(systemConfigPath); err == nil && !st.IsDir() {
		return systemConfigPath
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		home = "."
	}
	return filepath.Join(home, ".config", "hologram-pi-client", "config.json")
}

func expandHome(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		if home == "" {
			home = "."
		}
		if p == "~" {
			return home
		}
		return filepath.Join(home, p[2:])
	}
	return p
}

func sanitizeDeviceID(s string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if ok {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 36 {
		out = strings.TrimRight(out[:36], "-")
	}
	if out == "" {
		out = "device"
	}
	return out
}

// resolveConfigPath 计算实际使用的配置路径。
func resolveConfigPath(explicit string) string {
	if strings.TrimSpace(explicit) != "" {
		return expandHome(explicit)
	}
	return defaultConfigPath()
}

// LoadConfig 读取配置。首次以默认路径运行时会生成一份模板（0600）。
func LoadConfig(explicit string) (*Config, string, error) {
	path := resolveConfigPath(explicit)
	_, statErr := os.Stat(path)
	if os.IsNotExist(statErr) {
		if strings.TrimSpace(explicit) != "" {
			return nil, path, fmt.Errorf("配置文件不存在: %s", path)
		}
		cfg := DefaultConfig()
		if err := SaveConfig(path, cfg); err != nil {
			return nil, path, fmt.Errorf("创建默认配置失败: %w", err)
		}
		cfg, err := readConfigFile(path)
		if err != nil {
			return nil, path, err
		}
		applyEnvOverrides(cfg)
		if err := normalizeConfig(cfg, path); err != nil {
			return nil, path, err
		}
		return cfg, path, nil
	} else if statErr != nil {
		return nil, path, statErr
	}
	cfg, err := readConfigFile(path)
	if err != nil {
		return nil, path, err
	}
	applyEnvOverrides(cfg)
	if err := normalizeConfig(cfg, path); err != nil {
		return nil, path, err
	}
	if st, err := os.Stat(path); err == nil {
		if st.Mode().Perm()&0o077 != 0 {
			fmt.Fprintf(os.Stderr, "[config] 警告: %s 权限为 %o，建议 chmod 600（含 API key/设备令牌）\n", path, st.Mode().Perm())
		}
	}
	return cfg, path, nil
}

func readConfigFile(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg := DefaultConfig()
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, cfg); err != nil {
			return nil, fmt.Errorf("解析配置 %s 失败: %w", path, err)
		}
	}
	return cfg, nil
}

// applyEnvOverrides 允许用环境变量覆盖机密字段（避免写进文件）。
func applyEnvOverrides(cfg *Config) {
	if v := strings.TrimSpace(os.Getenv("HOLOGRAM_SERVER_URL")); v != "" {
		cfg.ServerURL = v
	}
	if v := strings.TrimSpace(os.Getenv("HOLOGRAM_API_KEY")); v != "" {
		cfg.APIKey = v
	}
	if v := strings.TrimSpace(os.Getenv("HOLOGRAM_DEVICE_TOKEN")); v != "" {
		cfg.DeviceToken = v
	}
	if v := strings.TrimSpace(os.Getenv("HOLOGRAM_PI_CMD_ALLOW")); v != "" {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				cfg.ExtraAllowCommands = append(cfg.ExtraAllowCommands, p)
			}
		}
	}
}

func normalizeConfig(cfg *Config, path string) error {
	cfg.ServerURL = strings.TrimRight(strings.TrimSpace(cfg.ServerURL), "/")
	if cfg.ServerURL == "" {
		return fmt.Errorf("server_url 不能为空")
	}
	u, err := url.Parse(cfg.ServerURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("server_url 需为 http(s) 地址: %q", cfg.ServerURL)
	}
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	cfg.DeviceToken = strings.TrimSpace(cfg.DeviceToken)
	cfg.DeviceID = strings.TrimSpace(cfg.DeviceID)
	if cfg.DeviceID == "" {
		host, _ := os.Hostname()
		cfg.DeviceID = "pi-" + sanitizeDeviceID(host)
	} else {
		cfg.DeviceID = sanitizeDeviceID(cfg.DeviceID)
	}
	if cfg.DeviceName = strings.TrimSpace(cfg.DeviceName); cfg.DeviceName == "" {
		host, _ := os.Hostname()
		cfg.DeviceName = "Hologram Pi (" + host + ")"
	}
	cfg.DeviceGateway = strings.TrimSpace(cfg.DeviceGateway)
	if cfg.ChatAgent = strings.TrimSpace(cfg.ChatAgent); cfg.ChatAgent == "" {
		cfg.ChatAgent = "main"
	}
	if cfg.HistoryLimit <= 0 {
		cfg.HistoryLimit = 60
	}
	if cfg.HistoryLimit < 10 {
		cfg.HistoryLimit = 10
	}
	if cfg.HistoryLimit > 200 {
		cfg.HistoryLimit = 200
	}
	if cfg.TelemetryIntervalSec < 1 {
		cfg.TelemetryIntervalSec = 2
	}
	if cfg.TelemetryIntervalSec > 30 {
		cfg.TelemetryIntervalSec = 30
	}
	if cfg.ScreensueDuration < 0 {
		cfg.ScreensueDuration = 0
	}
	if cfg.ScreensueDuration > 3600 {
		cfg.ScreensueDuration = 3600
	}
	if cfg.ClipboardMaxBytes <= 0 {
		cfg.ClipboardMaxBytes = 2 << 20
	}
	cfg.SocketPath = expandHome(cfg.SocketPath)
	if cfg.SocketPath == "" {
		home, _ := os.UserHomeDir()
		if home == "" {
			home = "."
		}
		cfg.SocketPath = filepath.Join(home, ".cache", "hologram-pi-client", "hub.sock")
	}
	if !filepath.IsAbs(cfg.SocketPath) {
		cfg.SocketPath = filepath.Join(filepath.Dir(path), cfg.SocketPath)
	}
	if len(cfg.SocketPath) >= 104 {
		return fmt.Errorf("socket_path 过长（unix socket 上限约 108 字节）: %d 字节，请换更短路径", len(cfg.SocketPath))
	}
	cfg.DataDir = expandHome(cfg.DataDir)
	if cfg.DataDir == "" {
		home, _ := os.UserHomeDir()
		if home == "" {
			home = "."
		}
		cfg.DataDir = filepath.Join(home, ".local", "share", "hologram-pi-client")
	}
	if !filepath.IsAbs(cfg.DataDir) {
		cfg.DataDir = filepath.Join(filepath.Dir(path), cfg.DataDir)
	}
	// 清理白名单中的空项并去重
	seen := make(map[string]bool)
	clean := make([]string, 0, len(cfg.ExtraAllowCommands))
	for _, c := range cfg.ExtraAllowCommands {
		c = strings.Join(strings.Fields(c), " ")
		if c != "" && !seen[c] {
			seen[c] = true
			clean = append(clean, c)
		}
	}
	cfg.ExtraAllowCommands = clean
	return nil
}

// SaveConfig 原子写入配置，权限 0600。
func SaveConfig(path string, cfg *Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := path + ".tmp." + strconv.Itoa(os.Getpid())
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func configOwnerHint() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return runtime.GOOS
}
