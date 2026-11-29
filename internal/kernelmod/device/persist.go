package device

// persist.go —— **通道归属落盘**（plan-new §五，用户裁定 2026-11-27）。
//
// # 为什么通道表必须落盘
//
// 用户原话：「通道划分的持久化由 device 负责」。
//
// 现状（改前实测）：`ChannelRegistry` 有 12 个方法，**零 Save/Load**；
// `InputChannel.Owner` 只在内存里（`json:"owner"` 只是序列化字段，没人写盘）。
// ⇒ 重启后归属丢失，只能靠插件重新注册 + 重新划入 —— 而"谁原本拥有哪条
// 通道"是**父的决定**，重算不出来。
//
// # 为什么是 device 负责
//
// 通道归属是 device 的 io 通道管理能力的一部分（虚拟 device 的第②部分）。
// 类型不碰通道接口，所以持久化只能由持有登记表的 device 做。
//
// 三家的分工（plan-new §五）：
//
//	plghost  → grants（插件表 + 工具表）
//	device   → 出入通道表 + Owner
//	类型     → 自己的 context.json / graph.db
//
// # 落盘范式
//
// 照抄 `agent/registry/persist.go`（已稳定使用 3 年）：
// MkdirAll 0700 → MarshalIndent → 写 .tmp → os.Rename 原子提交。
//
// ★ 为什么必须走 .tmp + Rename：直接覆写在"写到一半崩了"时留下半截 JSON，
// 而读侧只能看到"格式错"或更糟——读到**半个通道表**（有的归属丢了、有的还在）。
// 原子提交保证读到的要么是旧完整版，要么是新完整版。

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"

	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
)

// channelsFile 是通道归属表文件名（相对 `<data>/channels/`）。
const channelsFile = "registry.json"

// channelsPersistVersion 是落盘格式版本（将来改结构时据此迁移）。
const channelsPersistVersion = 1

// persistedChannels 是落盘的整体结构。
type persistedChannels struct {
	Version int `json:"version"`
	// Channels 只存**归属相关**的字段，不存运行态（stash 内容、能力位等）。
	//
	// ★ 为什么只存这三样：Owner / Orphaned / Capacity 是"父的决定 + 生命周期"
	//   的合成结果，重算不出来；其余（Def / Capabilities / Tools）由插件注册时
	//   重建 —— 存了反而会与插件的新注册冲突（旧字段盖掉新注册）。
	Channels []persistedChannel `json:"channels"`
}

type persistedChannel struct {
	Name     string `json:"name"`
	Owner    string `json:"owner,omitempty"`
	Orphaned bool   `json:"orphaned,omitempty"`
	Capacity int    `json:"capacity,omitempty"`
}

// channelsDir 返回通道表的落盘目录。
func channelsDir(dataDir string) string { return filepath.Join(dataDir, "channels") }

// SaveChannels 把当前通道归属落盘（原子提交）。
//
// ★ 何时调：每次通道表操作**之后**（划入/悬空/接回/注销），
//
//	并且**先落盘、后通知** —— 否则订阅方拉到的是半成品状态。
//
// dataDir 为空 ⇒ 静默不落盘（单测/独立工具路径，与 registry.Save 同约定）。
func SaveChannels(dataDir string, reg *agentIO.ChannelRegistry) error {
	if dataDir == "" || reg == nil {
		return nil
	}
	all := reg.List()
	out := persistedChannels{Version: channelsPersistVersion}
	for _, ch := range all {
		// 只落**有归属信息**的通道：未分配且未悬空的通道重启后按插件重新注册
		// 即可，不必占用磁盘（也避免"旧通道复活"）。
		if ch.Owner == "" && !ch.Orphaned {
			continue
		}
		out.Channels = append(out.Channels, persistedChannel{
			Name: ch.Name, Owner: ch.Owner, Orphaned: ch.Orphaned, Capacity: ch.Capacity,
		})
	}
	sort.Slice(out.Channels, func(i, j int) bool { return out.Channels[i].Name < out.Channels[j].Name })

	dir := channelsDir(dataDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("device: 创建 %s 失败: %w", dir, err)
	}
	buf, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return fmt.Errorf("device: 序列化通道表失败: %w", err)
	}
	tmp := filepath.Join(dir, channelsFile+".tmp")
	if err := os.WriteFile(tmp, buf, 0o600); err != nil {
		return fmt.Errorf("device: 写临时文件失败: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, channelsFile)); err != nil {
		return fmt.Errorf("device: 提交通道表失败: %w", err)
	}
	return nil
}

// LoadChannels 读回通道归属快照（文件不存在 ⇒ 空，不报错）。
func LoadChannels(dataDir string) ([]persistedChannel, error) {
	if dataDir == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(filepath.Join(channelsDir(dataDir), channelsFile))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("device: 读通道表失败: %w", err)
	}
	var p persistedChannels
	if err := json.Unmarshal(raw, &p); err != nil {
		// ★ 坏表必须响亮：静默当成空表会让"重启后归属全丢"看起来像"本来就没配"。
		return nil, fmt.Errorf("device: 通道表格式损坏: %w", err)
	}
	if p.Version != channelsPersistVersion {
		return nil, fmt.Errorf("device: 通道表版本 %d 与当前 %d 不符", p.Version, channelsPersistVersion)
	}
	return p.Channels, nil
}

// RestoreChannels 把落盘的归属写回登记表（启动时一次）。
//
// 语义：**只改归属**，不创建通道。通道必须由插件先注册出来 ——
// 否则会凭空造出一个没人注册的通道（它的 Def / 能力位全空）。
//
// 返回 (恢复了, 跳过了)；跳过的是"落盘里有但当前未注册"的通道。
func RestoreChannels(dataDir string, reg *agentIO.ChannelRegistry) (restored, skipped int) {
	if dataDir == "" || reg == nil {
		return 0, 0
	}
	recs, err := LoadChannels(dataDir)
	if err != nil {
		log.Printf("[device] %v（跳过通道归属恢复，避免把坏表当成空表）", err)
		return 0, 0
	}
	for _, r := range recs {
		if _, ok := reg.Lookup(r.Name); !ok {
			skipped++
			continue
		}
		if r.Orphaned {
			if err := reg.Orphan(r.Name); err != nil {
				skipped++
				continue
			}
			restored++
			continue
		}
		if r.Owner != "" {
			if err := reg.Assign(r.Name, r.Owner, r.Capacity); err != nil {
				skipped++
				continue
			}
			restored++
		}
	}
	return restored, skipped
}

// pendingRestore 记录"等 ready 时再恢复"的落盘目录（Init 期设定）。
//
// ★ 为什么要等：通道必须由插件先注册出来。`RestoreChannels` 对未注册的
// 通道是**跳过**（不凭空造通道），所以时机早了就一条也恢复不了 ——
// 实测 `restored=0, skipped=2`。
type pendingRestore struct {
	dataDir string
	reg     *agentIO.ChannelRegistry
}

// SetPendingRestore 在装配期登记"恢复任务"，等 `RestoreChannelsOnReady` 执行。
func (d *Device) SetPendingRestore(dataDir string, reg *agentIO.ChannelRegistry) {
	if d == nil || dataDir == "" || reg == nil {
		return
	}
	d.pendingRestoreMu.Lock()
	d.pending = &pendingRestore{dataDir: dataDir, reg: reg}
	d.pendingRestoreMu.Unlock()
}

// RestoreChannelsOnReady 在"插件与通道已全部就位"之后恢复归属（只执行一次）。
//
// 由装配侧在 `EventToolsReady` 上调用（与子实例恢复同一处）。
// 返回 (恢复了, 跳过了)。
func (d *Device) RestoreChannelsOnReady() (int, int) {
	if d == nil {
		return 0, 0
	}
	d.pendingRestoreMu.Lock()
	p := d.pending
	d.pending = nil // 只跑一次
	d.pendingRestoreMu.Unlock()
	if p == nil {
		return 0, 0
	}
	restored, skipped := RestoreChannels(p.dataDir, p.reg)
	// ★ 恢复完成后才允许落盘（先落盘后通知的前提是"落的是恢复后的表"）。
	d.restoreDone.Store(true)
	if restored > 0 || skipped > 0 {
		log.Printf("[device] channel ownership restored: %d, skipped (not registered): %d",
			restored, skipped)
	}
	return restored, skipped
}
