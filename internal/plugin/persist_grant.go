package plugin

// persist_grant.go —— **授权声明落盘**（plan-new §五）。
//
// # 为什么 Grant 必须落盘
//
// 用户裁定（plan.md §14/§15 原话方向）：「plghost 负责 grants 落盘」。
//
// 而现状（改前实测）：`SetGrant` 只写内存 map，`ClearGrant` 只删内存。
// 后果：进程重启后，父为每个子声明的`allowed_plugins / deny_plugins …`全部丢失
// ⇒ 子实例恢复成"不裁剪"（全量可见），而父以为自己的收窄还在。
//
// 这与 `AgentRecord.Arg` 是**两条**事实：
//
//	AgentRecord.Arg  父的创建参数（含授权的原始写法）
//	Registry.grants  **算好的授权表**（运行期可二次修改，改完就与 Arg 不同）
//
// 两者都必须存：Arg 用于重建实例，grants 用于重建"它现在能用什么"。
//
// # 落盘格式
//
// `<data>/plugins/grants.json`，与 `agents/instances.json`、
// `channels/registry.json` 平级 —— 三张表各归其主，互不干扰。
//
// 原子提交（.tmp + Rename），与另两处同一范式。

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
)

const (
	// grantsFile 是授权表文件名（相对 `<data>/plugins/`）。
	grantsFile = "grants.json"
	// grantsVersion 是落盘格式版本。
	grantsVersion = 1
)

// persistedGrants 是落盘的整体结构。
type persistedGrants struct {
	Version int              `json:"version"`
	Grants  []persistedGrant `json:"grants"`
}

// persistedGrant 是**一条**实例授权（Grant 的字段全部落盘）。
//
// ★ 为什么不用 Grant 直接序列化：Grant 是运行期结构，将来可能加
//
//	与落盘无关的派生字段。显式映射让"落盘契约"独立于"内存结构"。
type persistedGrant struct {
	AgentID      string   `json:"agent_id"`
	AllowPlugins []string `json:"allow_plugins,omitempty"`
	AddPlugins   []string `json:"add_plugins,omitempty"`
	DenyPlugins  []string `json:"deny_plugins,omitempty"`
	AllowTools   []string `json:"allow_tools,omitempty"`
	AddTools     []string `json:"add_tools,omitempty"`
	DenyTools    []string `json:"deny_tools,omitempty"`
}

func grantsDir(dataDir string) string { return filepath.Join(dataDir, "plugins") }

// saveGrants 把当前全部授权落盘（原子提交）。dataDir 空 ⇒ 不落盘（单测路径）。
//
// ★ 必须在**持锁之外**调用：写盘是毫秒级，持 r.mu 会让插件加载/工具注册排队。
func (r *Registry) saveGrants() error {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	dataDir := r.dataDir
	snapshot := make([]persistedGrant, 0, len(r.grants))
	for id, g := range r.grants {
		if g == nil {
			continue
		}
		snapshot = append(snapshot, persistedGrant{
			AgentID:      id,
			AllowPlugins: g.AllowPlugins, AddPlugins: g.AddPlugins, DenyPlugins: g.DenyPlugins,
			AllowTools: g.AllowTools, AddTools: g.AddTools, DenyTools: g.DenyTools,
		})
	}
	r.mu.RUnlock()

	if dataDir == "" {
		return nil
	}
	out := persistedGrants{Version: grantsVersion, Grants: snapshot}
	sort.Slice(out.Grants, func(i, j int) bool { return out.Grants[i].AgentID < out.Grants[j].AgentID })

	dir := grantsDir(dataDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("plugin: 创建 %s 失败: %w", dir, err)
	}
	buf, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return fmt.Errorf("plugin: 序列化授权表失败: %w", err)
	}
	tmp := filepath.Join(dir, grantsFile+".tmp")
	if err := os.WriteFile(tmp, buf, 0o600); err != nil {
		return fmt.Errorf("plugin: 写临时文件失败: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, grantsFile)); err != nil {
		return fmt.Errorf("plugin: 提交授权表失败: %w", err)
	}
	return nil
}

// restoreGrants 读回授权表并装进内存（装配期一次，插件加载前即可调）。
//
// 坏表**响亮报错但不阻断**：返回 error 由调用方记日志。
// 阻断的代价是整个内核启不来，而授权表坏掉的正确处置是"按无授权运行 + 告警"
//
//	（无授权 = 不裁剪 = 存量 fail-open 契约），不是拒绝启动。
func (r *Registry) restoreGrants() (int, error) {
	if r == nil || r.dataDir == "" {
		return 0, nil
	}
	raw, err := os.ReadFile(filepath.Join(grantsDir(r.dataDir), grantsFile))
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("plugin: 读授权表失败: %w", err)
	}
	var p persistedGrants
	if err := json.Unmarshal(raw, &p); err != nil {
		return 0, fmt.Errorf("plugin: 授权表格式损坏: %w", err)
	}
	if p.Version != grantsVersion {
		return 0, fmt.Errorf("plugin: 授权表版本 %d 与当前 %d 不符", p.Version, grantsVersion)
	}
	n := 0
	for _, pg := range p.Grants {
		if pg.AgentID == "" {
			continue
		}
		r.setGrantLocked(pg.AgentID, Grant{
			AllowPlugins: pg.AllowPlugins, AddPlugins: pg.AddPlugins, DenyPlugins: pg.DenyPlugins,
			AllowTools: pg.AllowTools, AddTools: pg.AddTools, DenyTools: pg.DenyTools,
		})
		n++
	}
	return n, nil
}

// setGrantLocked 直接写内存（不加锁保护已由调用方持有）。
func (r *Registry) setGrantLocked(agentID string, g Grant) {
	if r.grants == nil {
		r.grants = map[string]*Grant{}
	}
	gc := g
	r.grants[agentID] = &gc
}

// logIfErr 记一条落盘错误（不阻断调用方）。
func logIfErr(what string, err error) {
	if err != nil {
		log.Printf("[plugin] %s: %v（本次内存态已生效，重启后会丢失）", what, err)
	}
}

// RestoreGrantsForStartup 是给装配期用的导出包装（kernelmod/pluginhost 调）。
//
// ★ 为什么不直接导出 restoreGrants：装配方只需要这一个动作，
// 其余落盘细节（文件名/版本/原子提交）保持在包内。
func (r *Registry) RestoreGrantsForStartup() (int, error) {
	return r.restoreGrants()
}
