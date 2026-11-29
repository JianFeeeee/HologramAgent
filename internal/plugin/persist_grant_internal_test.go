package plugin

// persist_grant_internal_test.go —— **授权表落盘能回读**（plan-new §五）。
//
// # 它钉什么
//
// 改前实测：`SetGrant` 只写内存 map，`ClearGrant` 只删内存。
// 后果：进程重启后父为每个子声明的 allowed/deny 全部丢失
// ⇒ 子恢复成"不裁剪"（全量可见），而父以为收窄还在。
//
// 三条：
//
//	① 六档全部字段写出能读回（含 AddTools —— 它最容易漏）
//	② ClearGrant 也落盘（否则重启后"已撤销的授权"复活）
//	③ 坏表让 **restoreGrants 报错**，但装配方按"无授权"继续（fail-open）

import (
	"os"
	"path/filepath"
	"testing"
)

// newReg 造一个带 dataDir 的空 Registry（不走 New，避免拉起整个插件系统）。
func newReg(dataDir string) *Registry {
	return &Registry{dataDir: dataDir}
}

func TestGrantRoundTripsAllSixSlices(t *testing.T) {
	dir := t.TempDir()
	r := newReg(dir)
	r.SetGrant("child-a", Grant{
		AllowPlugins: []string{"cli"},
		AddPlugins:   []string{"seq"},
		DenyPlugins:  []string{"webui"},
		AllowTools:   []string{"read_file"},
		AddTools:     []string{"cmd_*"}, // ★ 最容易漏的一档
		DenyTools:    []string{"write_file"},
	})

	// 换一个只有 dataDir 的新实例（模拟重启）。
	r2 := newReg(dir)
	n, err := r2.restoreGrants()
	if err != nil {
		t.Fatalf("恢复失败: %v", err)
	}
	if n != 1 {
		t.Fatalf("应恢复 1 条授权，实际 %d", n)
	}
	g, ok := r2.GrantOf("child-a")
	if !ok {
		t.Fatal("恢复后取不到 child-a 的授权")
	}
	eqSlices(t, "AllowPlugins", g.AllowPlugins, []string{"cli"})
	eqSlices(t, "AddPlugins", g.AddPlugins, []string{"seq"})
	eqSlices(t, "DenyPlugins", g.DenyPlugins, []string{"webui"})
	eqSlices(t, "AllowTools", g.AllowTools, []string{"read_file"})
	eqSlices(t, "AddTools", g.AddTools, []string{"cmd_*"})
	eqSlices(t, "DenyTools", g.DenyTools, []string{"write_file"})
}

func TestClearGrantIsPersisted(t *testing.T) {
	dir := t.TempDir()
	r := newReg(dir)
	r.SetGrant("child-a", Grant{DenyPlugins: []string{"cli"}})
	r.ClearGrant("child-a")

	r2 := newReg(dir)
	n, err := r2.restoreGrants()
	if err != nil {
		t.Fatalf("恢复失败: %v", err)
	}
	if n != 0 {
		t.Fatalf("★ ClearGrant 没落盘：重启后又恢复了 %d 条已撤销的授权", n)
	}
	if _, ok := r2.GrantOf("child-a"); ok {
		t.Fatal("★ 已撤销的授权重启后复活 —— 父以为撤了，实际还生效")
	}
}

func TestRestoreGrantsFailsLoudlyOnCorruption(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(grantsDir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(grantsDir(dir), grantsFile), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := newReg(dir)
	if _, err := r.restoreGrants(); err == nil {
		t.Fatal("★ 坏表被静默接受 —— 重启后授权全丢，而调用方以为是'本来没配'")
	}
}

func TestMissingGrantsFileIsNotAnError(t *testing.T) {
	r := newReg(t.TempDir())
	n, err := r.restoreGrants()
	if err != nil {
		t.Fatalf("首次启动（无文件）不该报错: %v", err)
	}
	if n != 0 {
		t.Fatalf("应恢复 0 条，实际 %d", n)
	}
}

// eqSlices 比较两个字符串切片（顺序敏感：落盘保持声明顺序）。
func eqSlices(t *testing.T, label string, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: 得到 %v，期望 %v", label, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s: 得到 %v，期望 %v", label, got, want)
		}
	}
}
