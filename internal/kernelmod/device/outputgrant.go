package device

// outputgrant.go —— **输出通道授权表**（归 device，用户裁定 2026-12-07）。
//
// # 为什么在 device
//
// 输出授权回答的是"这个 agentID 能向哪些通道发东西"——而"有哪些通道"
// 本来就是 device 的事实（IOManager 的设备表 + 通道登记表都由它持有）。
// 授权表放在别处，就等于让"有哪些通道"和"允许用哪些通道"分居两个模块，
// 每次判定都要跨模块取两份数据再对齐。
//
// 与 inputch 归属表（`ChannelRegistry`）**同构**：那张表一直在 device，
// 这张表此前错放在 agent 模块的记录表里（`AgentFacts.AllowedOutputs`），
// 于是"授权信息要绕 agent 类型 → 基座字段 → 记录表 → security → device"
// 一大圈，而 worker 忘了填那个字段 ⇒ 整条链静默全开（真实事故）。
//
// # 判定也归 device
//
// 表与判定都在 device（2026-12-07 用户裁定终版）：`SecurityGate` 里已**删掉**
// CheckOutput/DeclareOutputs/ReleaseOutputs —— 让 security 判就是让它反过来
// 持有 device，形成双向耦合。security 只管它的本职（工具/路径/网络/内容/密钥）。
//
// # 空值语义（本轮收紧）
//
//	根实例（isChild=false）未声明  ⇒ 完整授权（它是未分配通道的兜底持有者）
//	子实例（isChild=true）未声明   ⇒ **无授权**（没划就是没有）
//
// 旧语义"空 = 完整授权"对子实例是危险的默认值：新建子类型忘了声明，
// 不会报错，而是拿到全部通道。worker 事故正是这个形态。

import (
	"sort"
	"sync"
)

// outputGrantTable 是"agentID → 被授权通道"的表。
//
// 零值可用（map 懒初始化）；读写都加锁 —— 授权在创建子时写、
// 在每次渲染/执行时读，两者并发。
type outputGrantTable struct {
	mu     sync.RWMutex
	grants map[string][]string
	// children 记录哪些 agentID 是**子实例**（决定空值语义）。
	children map[string]bool
}

func newOutputGrantTable() *outputGrantTable {
	return &outputGrantTable{
		grants:   make(map[string][]string),
		children: make(map[string]bool),
	}
}

// declare 登记某 agent 的授权通道（幂等覆盖）。
//
// channels 为 nil/空：**仍然记录一条**（空集合 = 该子无授权），
// 与"从未声明过"不同 —— 后者连 isChild 都不知道。
func (t *outputGrantTable) declare(agentID string, channels []string, isChild bool) {
	if t == nil || agentID == "" {
		return
	}
	cp := make([]string, len(channels))
	copy(cp, channels)
	sort.Strings(cp)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.grants[agentID] = cp
	t.children[agentID] = isChild
}

// release 撤销某 agent 的授权（实例销毁时调）。
func (t *outputGrantTable) release(agentID string) {
	if t == nil || agentID == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.grants, agentID)
	delete(t.children, agentID)
}

// allowed 报告某 agent 能否用某通道（**事实查询，不是最终判定**）。
//
// 语义：
//
//	已声明 + 命中白名单       ⇒ true
//	已声明 + 不在白名单       ⇒ false
//	已声明 + 白名单为空 + 根  ⇒ true（根是兜底持有者）
//	已声明 + 白名单为空 + 子  ⇒ false（没划就是没有）
//	从未声明                  ⇒ 按"未知"处理（ok=false，调用方决定兜底）
func (t *outputGrantTable) allowed(agentID, channel string) (allowed bool, known bool) {
	if t == nil || agentID == "" {
		return false, false
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	list, declared := t.grants[agentID]
	if !declared {
		return false, false
	}
	if len(list) == 0 {
		// 空集合：根放行（兜底持有者），子拒绝（没划就是没有）。
		return !t.children[agentID], true
	}
	for _, c := range list {
		if c == channel {
			return true, true
		}
	}
	return false, true
}

// list 返回某 agent 的授权通道副本（诊断面用）。
func (t *outputGrantTable) list(agentID string) []string {
	if t == nil || agentID == "" {
		return nil
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	src := t.grants[agentID]
	out := make([]string, len(src))
	copy(out, src)
	return out
}

// snapshot 返回全表副本（审计/诊断用）。
func (t *outputGrantTable) snapshot() map[string][]string {
	if t == nil {
		return nil
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make(map[string][]string, len(t.grants))
	for k, v := range t.grants {
		cp := make([]string, len(v))
		copy(cp, v)
		out[k] = cp
	}
	return out
}
