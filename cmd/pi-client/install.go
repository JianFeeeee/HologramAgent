package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	serviceName             = "hologram-pi-client"
	defaultInstallDir       = "/usr/local/bin"
	defaultSystemdUnitDir   = "/etc/systemd/system"
	defaultOpenRCServiceDir = "/etc/init.d"
)

type serviceInstallOptions struct {
	configPath string
	installDir string
	unitDir    string
	user       string
}

func defaultInstallUser() string {
	if v := strings.TrimSpace(os.Getenv("SUDO_USER")); v != "" && v != "root" {
		return v
	}
	if u, err := user.Current(); err == nil && u.Username != "" && u.Username != "root" {
		return u.Username
	}
	return ""
}

func validServiceUser(name string) bool {
	if name == "" {
		return true
	}
	if len(name) > 64 {
		return false
	}
	for i, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.'
		if !ok || (i == 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// systemdQuoteArg 转义 ExecStart 的单个参数，避免空格/引号破坏 unit 语法。
func systemdQuoteArg(s string) string {
	if s == "" {
		return "\"\""
	}
	if !strings.ContainsAny(s, " \t\n\r\"\\'") {
		return s
	}
	r := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", " ", "\r", " ", "\t", " ")
	return "\"" + r.Replace(s) + "\""
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-"+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	_ = os.Chmod(path, mode)
	return nil
}

func copySelfBinary(installDir string) (string, error) {
	src, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(src); err == nil {
		src = resolved
	}
	dest := filepath.Join(installDir, serviceName)
	if abs, err := filepath.Abs(src); err == nil {
		src = abs
	}
	if abs, err := filepath.Abs(dest); err == nil {
		dest = abs
	}
	if src == dest {
		return dest, nil
	}
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		return "", err
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(installDir, ".tmp-"+serviceName+"-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Chmod(0o755); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return "", err
	}
	_ = os.Chmod(dest, 0o755)
	return dest, nil
}

func ensureServiceConfig(explicit string) (string, error) {
	explicit = strings.TrimSpace(explicit)
	target := systemConfigPath
	if explicit != "" {
		target = resolveConfigPath(explicit)
	}
	target = filepath.Clean(target)
	if _, err := os.Stat(target); err == nil {
		if _, _, err := LoadConfig(target); err != nil {
			return "", err
		}
		return target, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if explicit != "" {
		return "", fmt.Errorf("配置文件不存在: %s", target)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return "", fmt.Errorf("创建配置目录失败: %w（写入 %s 可能需要 sudo，或用 -config 指定可写路径）", err, filepath.Dir(target))
	}
	home, _ := os.UserHomeDir()
	userCfg := filepath.Join(home, ".config", "hologram-pi-client", "config.json")
	if home != "" {
		if _, err := os.Stat(userCfg); err == nil {
			cfg, _, err := LoadConfig(userCfg)
			if err != nil {
				return "", fmt.Errorf("读取现有用户配置失败: %w", err)
			}
			if err := SaveConfig(target, cfg); err != nil {
				return "", err
			}
			return target, nil
		}
	}
	if err := SaveConfig(target, DefaultConfig()); err != nil {
		return "", err
	}
	return target, nil
}

func chownConfigForService(configPath, serviceUser string) {
	if serviceUser == "" || serviceUser == "root" || os.Geteuid() != 0 {
		return
	}
	u, err := user.Lookup(serviceUser)
	if err != nil {
		return
	}
	uid, err1 := strconv.Atoi(u.Uid)
	gid, err2 := strconv.Atoi(u.Gid)
	if err1 != nil || err2 != nil {
		return
	}
	_ = os.Chown(configPath, uid, gid)
	parent := filepath.Dir(configPath)
	if parent == filepath.Dir(systemConfigPath) {
		_ = os.Chown(parent, uid, gid)
	}
}

func buildServiceUnit(execPath, configPath, serviceUser string) string {
	var b strings.Builder
	b.WriteString("[Unit]\n")
	b.WriteString("Description=HologramAgent Pi Client (shared device/chat daemon)\n")
	b.WriteString("After=network-online.target\n")
	b.WriteString("Wants=network-online.target\n\n")
	b.WriteString("[Service]\n")
	b.WriteString("Type=simple\n")
	b.WriteString("ExecStart=" + systemdQuoteArg(execPath) + " -config " + systemdQuoteArg(configPath) + " daemon\n")
	if serviceUser != "" {
		b.WriteString("User=" + serviceUser + "\n")
	}
	b.WriteString("Restart=always\n")
	b.WriteString("RestartSec=3\n")
	b.WriteString("NoNewPrivileges=true\n\n")
	b.WriteString("[Install]\n")
	b.WriteString("WantedBy=multi-user.target\n")
	return b.String()
}

func detectInitSystem() string {
	if _, err := os.Stat("/etc/alpine-release"); err == nil {
		return "openrc"
	}
	if _, err := os.Stat("/sbin/openrc"); err == nil {
		return "openrc"
	}
	return "systemd"
}

func buildOpenRCService(execPath, configPath, serviceUser string) string {
	if serviceUser == "" {
		serviceUser = "root"
	}
	return "#!/sbin/openrc-run\n" +
		"# Generated by hologram-pi-client install-service\n\n" +
		"name=\"HologramAgent Pi Client\"\n" +
		"description=\"HologramAgent Pi Client shared device/chat daemon\"\n" +
		"command=" + systemdQuoteArg(execPath) + "\n" +
		"command_args=\"-config " + strings.ReplaceAll(systemdQuoteArg(configPath), "\"", "\\\"") + " daemon\"\n" +
		"command_user=" + serviceUser + "\n" +
		"supervisor=\"supervise-daemon\"\n" +
		"pidfile=\"/run/" + serviceName + ".pid\"\n" +
		"output_log=\"/var/log/" + serviceName + ".log\"\n" +
		"error_log=\"/var/log/" + serviceName + ".log\"\n" +
		"respawn_delay=3\n" +
		"respawn_max=0\n\n" +
		"depend() {\n" +
		"\tneed net\n" +
		"\tafter firewall\n" +
		"}\n"
}

func installService(configFlag string, args []string) error {
	fs := flag.NewFlagSet("install-service", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	cfgFlag := fs.String("config", configFlag, "服务使用的配置文件路径")
	installDir := fs.String("install-dir", defaultInstallDir, "二进制安装目录")
	unitDir := fs.String("unit-dir", "", "服务脚本目录（默认按 init 系统：/etc/systemd/system 或 /etc/init.d）")
	initFlag := fs.String("init", "auto", "init 系统: auto|systemd|openrc|none")
	serviceUser := fs.String("user", defaultInstallUser(), "服务运行用户（空=root）")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w\n用法: hologram-pi-client install-service [-config 路径] [-install-dir 目录] [-unit-dir 目录] [-user 用户]", err)
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("install-service 不接受额外参数: %s", strings.Join(fs.Args(), " "))
	}
	if !validServiceUser(*serviceUser) {
		return fmt.Errorf("非法服务用户名: %q", *serviceUser)
	}
	initSystem := strings.ToLower(strings.TrimSpace(*initFlag))
	if initSystem == "" || initSystem == "auto" {
		initSystem = detectInitSystem()
	}
	if initSystem != "systemd" && initSystem != "openrc" && initSystem != "none" {
		return fmt.Errorf("不支持的 init 系统: %q（可用 auto|systemd|openrc|none）", *initFlag)
	}
	if initSystem == "openrc" && strings.TrimSpace(*serviceUser) == "" && strings.TrimSpace(os.Getenv("SUDO_USER")) == "" && os.Geteuid() == 0 {
		*serviceUser = "root"
	}
	for _, p := range []string{*cfgFlag, *installDir, *unitDir} {
		if strings.ContainsAny(p, "\r\n\x00") {
			return fmt.Errorf("路径包含非法控制字符: %q", p)
		}
	}
	if strings.TrimSpace(*installDir) == "" {
		return fmt.Errorf("install-dir 不能为空")
	}
	if initSystem != "none" && strings.TrimSpace(*unitDir) == "" {
		if initSystem == "openrc" {
			*unitDir = defaultOpenRCServiceDir
		} else {
			*unitDir = defaultSystemdUnitDir
		}
	}
	configPath, err := ensureServiceConfig(*cfgFlag)
	if err != nil {
		return err
	}
	if err := os.Chmod(configPath, 0o600); err != nil && os.Geteuid() == 0 {
		return fmt.Errorf("设置配置权限失败: %w", err)
	}
	binPath, err := copySelfBinary(filepath.Clean(*installDir))
	if err != nil {
		return fmt.Errorf("安装二进制失败: %w（写入 %s 可能需要 sudo，或用 -install-dir 指定可写目录）", err, filepath.Clean(*installDir))
	}
	unitPath := ""
	switch initSystem {
	case "systemd":
		unitPath = filepath.Join(filepath.Clean(*unitDir), serviceName+".service")
		unit := buildServiceUnit(binPath, configPath, *serviceUser)
		if err := writeFileAtomic(unitPath, []byte(unit), 0o644); err != nil {
			return fmt.Errorf("写入 systemd unit 失败: %w（写入 %s 可能需要 sudo，或用 -unit-dir 指定可写目录）", err, unitPath)
		}
	case "openrc":
		unitPath = filepath.Join(filepath.Clean(*unitDir), serviceName)
		unit := buildOpenRCService(binPath, configPath, *serviceUser)
		if err := writeFileAtomic(unitPath, []byte(unit), 0o755); err != nil {
			return fmt.Errorf("写入 OpenRC 服务脚本失败: %w（写入 %s 可能需要 sudo，或指定 -unit-dir）", err, unitPath)
		}
	case "none":
		fmt.Println("已跳过服务脚本生成（-init none）")
	}
	chownConfigForService(configPath, *serviceUser)
	fmt.Printf("已安装二进制: %s\n", binPath)
	fmt.Printf("配置文件: %s\n", configPath)
	if unitPath != "" {
		fmt.Printf("init 系统: %s\n服务脚本: %s\n", initSystem, unitPath)
	}
	if strings.TrimSpace(*serviceUser) != "" {
		fmt.Printf("服务用户: %s\n", *serviceUser)
	}
	fmt.Println("下一步:")
	fmt.Println("  1. 编辑配置文件，填入 api_key 与 device_token")
	switch initSystem {
	case "systemd":
		fmt.Println("  2. sudo systemctl daemon-reload")
		fmt.Println("  3. sudo systemctl enable --now " + serviceName)
	case "openrc":
		fmt.Println("  2. rc-update add " + serviceName + " default")
		fmt.Println("  3. rc-service " + serviceName + " start")
	default:
		fmt.Println("  2. 手动运行 " + binPath + " -config " + configPath + " daemon")
	}
	fmt.Println("  4. 直接运行 " + serviceName + " 会连接该共享 daemon")
	return nil
}
