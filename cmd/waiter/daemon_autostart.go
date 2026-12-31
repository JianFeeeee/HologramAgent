package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// daemonLogPath 是自动拉起的 waiter daemon 日志位置。
func daemonLogPath() string {
	return filepath.Join(filepath.Dir(daemonSocketPath()), "waiter-daemon.log")
}

func daemonLockPath() string {
	return filepath.Join(filepath.Dir(daemonSocketPath()), "waiter-daemon.lock")
}

// ensureDaemon 确保后台 daemon 在运行；没有则 detached 启动自身 -daemon。
// 成功返回 true，调用方据此跳过前台设备桥（daemon 已接管持续在线的设备连接）。
func ensureDaemon(cfg *Config) bool {
	if daemonIsRunning() {
		return true
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	if err := os.MkdirAll(filepath.Dir(daemonSocketPath()), 0755); err != nil {
		return false
	}
	logPath := daemonLogPath()
	lf, lerr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	// exe 来自 os.Executable()；argv 是过滤后的原始 flags + -daemon，不经 shell。
	cmd := exec.Command(exe, daemonSpawnArgs()...)
	cmd.Env = os.Environ()
	if lerr == nil {
		cmd.Stdout = lf
		cmd.Stderr = lf
	}
	cmd.SysProcAttr = detachProcAttr()
	if err := cmd.Start(); err != nil {
		if lf != nil {
			_ = lf.Close()
		}
		fmt.Fprintf(os.Stderr, "waiter daemon start failed: %v\n", err)
		return false
	}
	go func() {
		_ = cmd.Wait()
		if lf != nil {
			_ = lf.Close()
		}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if daemonIsRunning() {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	fmt.Fprintf(os.Stderr, "waiter daemon not ready (log: %s)\n", logPath)
	return false
}

// daemonSpawnArgs 保留用户本次传入的连接/设备 flags（-config/-remote/-api-key/...），
// 过滤掉一次性聊天参数和重复的 -daemon，保证后台进程使用同一份配置。
func daemonSpawnArgs() []string {
	var args []string
	raw := os.Args[1:]
	skipNext := false
	for i := 0; i < len(raw); i++ {
		if skipNext {
			skipNext = false
			continue
		}
		a := raw[i]
		switch a {
		case "-daemon", "--daemon":
			continue
		case "-chat", "--chat", "-say", "--say":
			skipNext = true
			continue
		}
		if strings.HasPrefix(a, "-chat=") || strings.HasPrefix(a, "--chat=") ||
			strings.HasPrefix(a, "-say=") || strings.HasPrefix(a, "--say=") {
			continue
		}
		args = append(args, a)
	}
	return append(args, "-daemon")
}
