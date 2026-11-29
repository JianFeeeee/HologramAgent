package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// §7.6：内核级启动配置必须**真的**进到插件工厂的 cfg 里。
//
// 这条钉的是整条注入链的最后一米：`SetKernelConfig` 写进去 ⇒ `readConfig`
// 合出来 ⇒ 工厂读得到。只测 SetKernelConfig 存了值是不够的（那样即使
// readConfig 忘了合并也会绿）。
func TestKernelConfigReachesFactoryConfig(t *testing.T) {
	dir := t.TempDir()
	// 插件目录里放一份磁盘 cfg，用于验证**覆盖顺序**。
	if err := os.WriteFile(filepath.Join(dir, "skill.json"),
		[]byte(`{"kernel.cli_socket":"/from/disk.sock","keep":"me"}`), 0644); err != nil {
		t.Fatal(err)
	}

	r := NewRegistry()
	r.SetKernelConfig(map[string]string{
		KernelCfgCLISocket: "/from/startup.sock",
		KernelCfgWebUIAddr: "127.0.0.1:7777",
	})

	cfg := r.readConfig(dir)

	// ① 内核启动参数必须到达工厂。
	if got, _ := cfg[KernelCfgCLISocket].(string); got != "/from/startup.sock" {
		t.Fatalf("cfg[%s] = %q，要 /from/startup.sock —— 内核启动参数没到工厂",
			KernelCfgCLISocket, got)
	}
	if got, _ := cfg[KernelCfgWebUIAddr].(string); got != "127.0.0.1:7777" {
		t.Fatalf("cfg[%s] = %q，要 127.0.0.1:7777", KernelCfgWebUIAddr, got)
	}

	// ② 启动参数**覆盖**磁盘值（运维显式指定优先）。
	//    若合并顺序反了，这里会拿到 /from/disk.sock。
	if got, _ := cfg[KernelCfgCLISocket].(string); got == "/from/disk.sock" {
		t.Fatal("磁盘 skill.json 顶掉了 --cli-socket —— 合并顺序反了")
	}

	// ③ 磁盘里的其它键不能被内核注入冲掉。
	if got, _ := cfg["keep"].(string); got != "me" {
		t.Fatalf("cfg[keep] = %v，磁盘配置被内核注入冲掉了", cfg["keep"])
	}
}

// §7.6 回归：`skill.json` 内容是 `null` 时不能让 readConfig panic。
//
// 真因：json.Unmarshal 对 `null` **不报错**，但 map 仍是 nil；
// 若实现直接 `cfg = meta` 再往 nil map 里写内核配置 ⇒ panic。
func TestReadConfigToleratesNullSkillJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "skill.json"), []byte("null"), 0644); err != nil {
		t.Fatal(err)
	}

	r := NewRegistry()
	r.SetKernelConfig(map[string]string{KernelCfgCLISocket: "/s.sock"})

	cfg := r.readConfig(dir) // 不得 panic

	if cfg == nil {
		t.Fatal("cfg 为 nil —— 后面用它会 panic")
	}
	if got, _ := cfg[KernelCfgCLISocket].(string); got != "/s.sock" {
		t.Fatalf("null skill.json 时内核配置也丢了: %q", got)
	}

	// 还能正常序列化（不是坏 map）。
	if _, err := json.Marshal(cfg); err != nil {
		t.Fatalf("cfg 不可序列化: %v", err)
	}
}
