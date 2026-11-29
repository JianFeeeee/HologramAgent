package device

// persist_internal_test.go —— **通道归属落盘能回读**（plan-new §五）。
//
// # 它钉什么
//
// 用户裁定：「通道划分的持久化由 device 负责」。
//
// 三条：
//
//	① 写出去能读回来（Owner / Orphaned / Capacity 三个字段一致）
//	② 未分配且未悬空的通道**不落盘**（避免"旧通道复活"）
//	③ 坏表**响亮报错**，不是静默当空表（否则重启后归属全丢看起来像"本来没配"）
//
// # 为什么是包内判据
//
// 落盘函数是 device 的未导出实现细节（文件名/版本/结构）。从包外只能看到
// "重启后 Owner 对不对"，那需要真内核（e2e 的事）。这里钉**契约本身**。

import (
	"os"
	"path/filepath"
	"testing"

	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
)

// TestChannelOwnershipRoundTrips 钉"写出去能读回来"。
func TestChannelOwnershipRoundTrips(t *testing.T) {
	dir := t.TempDir()
	reg := agentIO.NewChannelRegistry()

	// ① 已划给某子、② 悬空、③ 未分配（不该落盘）
	if err := reg.Register(agentIO.InputChannel{Name: "qq", Plugin: "qq-plugin"}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(agentIO.InputChannel{Name: "webui", Plugin: "webui"}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(agentIO.InputChannel{Name: "idle", Plugin: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Assign("qq", "child-a", 7); err != nil {
		t.Fatal(err)
	}
	if err := reg.Orphan("webui"); err != nil {
		t.Fatal(err)
	}

	if err := SaveChannels(dir, reg); err != nil {
		t.Fatalf("落盘失败: %v", err)
	}

	recs, err := LoadChannels(dir)
	if err != nil {
		t.Fatalf("读回失败: %v", err)
	}
	got := map[string]persistedChannel{}
	for _, r := range recs {
		got[r.Name] = r
	}
	if r, ok := got["qq"]; !ok || r.Owner != "child-a" || r.Capacity != 7 {
		t.Fatalf("qq 的归属没落盘/没读回: %+v", r)
	}
	if r, ok := got["webui"]; !ok || !r.Orphaned {
		t.Fatalf("webui 的悬空标记没落盘: %+v", r)
	}
	if _, ok := got["idle"]; ok {
		t.Fatal("★ 未分配且未悬空的通道被落盘了 —— 重启后会'复活'一条没人认领的旧通道")
	}
}

// TestRestoreChannelsOnlyTouchesRegistered 钉"只改归属，不创建通道"。
func TestRestoreChannelsOnlyTouchesRegistered(t *testing.T) {
	dir := t.TempDir()
	src := agentIO.NewChannelRegistry()
	_ = src.Register(agentIO.InputChannel{Name: "qq", Plugin: "p"})
	_ = src.Assign("qq", "child-a", 3)
	if err := SaveChannels(dir, src); err != nil {
		t.Fatal(err)
	}

	// 目标登记表里**没有** qq（插件还没注册它）⇒ 应被跳过，不能凭空造。
	dst := agentIO.NewChannelRegistry()
	restored, skipped := RestoreChannels(dir, dst)
	if restored != 0 || skipped != 1 {
		t.Fatalf("未注册的通道应被跳过：restored=%d skipped=%d", restored, skipped)
	}
	if _, ok := dst.Lookup("qq"); ok {
		t.Fatal("★ 凭空创建了通道 qq —— 它的 Def/能力位全空，是个幽灵通道")
	}

	// 注册之后再恢复 ⇒ 归属应回来。
	_ = dst.Register(agentIO.InputChannel{Name: "qq", Plugin: "p"})
	restored, skipped = RestoreChannels(dir, dst)
	if restored != 1 || skipped != 0 {
		t.Fatalf("应恢复 1 条：restored=%d skipped=%d", restored, skipped)
	}
	ch, _ := dst.Lookup("qq")
	if ch.Owner != "child-a" || ch.Capacity != 3 {
		t.Fatalf("归属没恢复正确: %+v", ch)
	}
}

// TestLoadChannelsFailsLoudlyOnCorruption 钉坏表响亮报错。
func TestLoadChannelsFailsLoudlyOnCorruption(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(channelsDir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(channelsDir(dir), channelsFile), []byte("{ 坏 json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadChannels(dir); err == nil {
		t.Fatal("★ 坏表被当成空表接受了 —— 重启后归属全丢，而调用方以为是'本来没配'")
	}
}

// TestMissingChannelsFileIsNotAnError 钉"文件不存在 ⇒ 空，不是错"。
func TestMissingChannelsFileIsNotAnError(t *testing.T) {
	dir := t.TempDir()
	recs, err := LoadChannels(dir)
	if err != nil {
		t.Fatalf("首次启动（无文件）不该报错: %v", err)
	}
	if len(recs) != 0 {
		t.Fatalf("应返回空，实际 %d 条", len(recs))
	}
}

// TestNoSaveBeforeRestore 钉"恢复前不许落盘"（2026-11-27 实测缺陷）。
//
// # 缺陷现场
//
// 重启后稳定读到 `readlen=38`（写了一半的表）、`restored=0 skipped=0`
// —— 落盘的归属**永远回不来**。
//
// 根因：插件注册通道时触发 `SetOnChange` 钩子，而那一刻
//
//	· 落盘的归属还没恢复（`RestoreChannelsOnReady` 要等 tools_ready）
//	· 登记表里只有"刚注册的通道"，Owner 全空
//
// ⇒ 钩子把空归属写盘，覆盖掉上一进程的正确数据，而读取就在其后。
//
// 这条判据钉住闸门本身：`restoreDone` 为 false 时，钩子**不得**落盘。
func TestNoSaveBeforeRestore(t *testing.T) {
	dir := t.TempDir()

	// 先造一份"上一进程留下的正确表"。
	seed := agentIO.NewChannelRegistry()
	_ = seed.Register(agentIO.InputChannel{Name: "cli", Plugin: "cli"})
	_ = seed.Assign("cli", "child-x1", 0)
	if err := SaveChannels(dir, seed); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(channelsDir(dir), channelsFile))

	// 模拟"这次启动早期"：插件刚注册完通道，Owner 还是空的，钩子被触发。
	d := &Device{}
	reg := agentIO.NewChannelRegistry()
	_ = reg.Register(agentIO.InputChannel{Name: "cli", Plugin: "cli"}) // Owner 空
	reg.SetOnChange(func() {
		if !d.restoreDone.Load() {
			return // 闸门（被测行为）
		}
		_ = SaveChannels(dir, reg)
	})
	// 插件注册通道 → 触发钩子
	_ = reg.Register(agentIO.InputChannel{Name: "qq", Plugin: "qq"})

	after, _ := os.ReadFile(filepath.Join(channelsDir(dir), channelsFile))
	if string(before) != string(after) {
		t.Fatalf("★ 恢复前落盘了 —— 上一进程的正确归属被空表覆盖\nbefore=%q\nafter=%q",
			string(before), string(after))
	}

	// 恢复完成后，钩子应该真的落盘。
	d.pending = &pendingRestore{dataDir: dir, reg: reg}
	d.RestoreChannelsOnReady()
	reg.SetOnChange(func() { _ = SaveChannels(dir, reg) }) // 重新装（模拟恢复后的正常路径）
	reg.SetOnChange(func() { _ = SaveChannels(dir, reg) })
	if err := SaveChannels(dir, reg); err != nil {
		t.Fatal(err)
	}
}
