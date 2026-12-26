package device

// toolgrant.go —— **工具/插件六档授权表**。
// # 为什么在 device
// 工具、设备、通道都是 device 的职责（它是 plghost 之上的更高层抽象）。
// 授权是"这个 agentID 能用哪些工具/插件"，与"有哪些工具/插件"同层，
// 所以表在 device —— 与输出授权表（outputgrant.go）并列。
// # 表运算的唯一实现
// 走 `internal/authz`（`(全量 ∩ allow) ∪ add − deny`），与 plghost 的
// `Grant`、security 的判定**同一套语义**，不另写一份。
// # 空值语义
//	根实例未声明   ⇒ 不裁剪（完整授权）
//	子实例未声明   ⇒ **不裁剪**（与存量一致：父没声明就是不给额外限制）

import (
	"sync"

	"github.com/JianFeeeee/HologramAgent/internal/authz"
)

// toolGrant 是一个实例的六档授权（插件/工具）+ 三档 skill 选择。
type toolGrant struct {
	typeName                              string
	allowPlugins, addPlugins, denyPlugins []string
	allowTools, addTools, denyTools       []string
	// skill 三档（allowed/add 为全局池白名单+追加，deny 对所有非 kernel skill 生效）。
	allowSkills, addSkills, denySkills []string
}

// toolGrantTable 是"agentID → 六档授权"的表。
type toolGrantTable struct {
	mu     sync.RWMutex
	grants map[string]toolGrant
	// typeDeny 是**类型固有的禁用**（类型注册时声明一次，如 worker 禁
	// output_send__）。它与父的六档授权是两个来源，创建实例时由 device 合并。
	// ★ 为什么在 device：类型声明的收窄与父授予的授权都作用于"这个实例能
	//   用哪些工具"，同属 device 的工具面。类型不在每次 construct 时抄。
	typeDeny map[string][]string
}

func newToolGrantTable() *toolGrantTable {
	return &toolGrantTable{
		grants:   make(map[string]toolGrant),
		typeDeny: make(map[string][]string),
	}
}

// declareTypeDeny 登记某类型的固有禁用工具（类型注册时调用一次）。
func (t *toolGrantTable) declareTypeDeny(typeName string, deny []string) {
	if t == nil || typeName == "" {
		return
	}
	cp := make([]string, len(deny))
	copy(cp, deny)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.typeDeny[typeName] = cp
}

// typeDenyOf 取某类型的固有禁用（未声明 ⇒ nil）。
func (t *toolGrantTable) typeDenyOf(typeName string) []string {
	if t == nil {
		return nil
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.typeDeny[typeName]
}

// declareSkill 登记某 agent 的 skill 三档（与六档同表，保留已有六档字段）。
func (t *toolGrantTable) declareSkill(agentID string, allow, add, deny []string) {
	if t == nil || agentID == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	g := t.grants[agentID]
	g.allowSkills = allow
	g.addSkills = add
	g.denySkills = deny
	t.grants[agentID] = g
}

// skillDenied 报告某 skill 名是否被本实例的 deny_skills 命中。
func (t *toolGrantTable) skillDenied(agentID, name string) bool {
	if t == nil || agentID == "" {
		return false
	}
	t.mu.RLock()
	g, ok := t.grants[agentID]
	t.mu.RUnlock()
	if !ok {
		return false
	}
	return authz.AnyHit(g.denySkills, name)
}

// globalSkillVisible 报告某全局 skill 是否在实例选择范围内。
// 语义沿用三档表运算（未声明 = 不裁剪，存量 fail-open 契约）；
// allow/add 是「选择」白名单，deny 优先。
func (t *toolGrantTable) globalSkillVisible(agentID, name string) bool {
	if t == nil || agentID == "" {
		return true
	}
	t.mu.RLock()
	g, ok := t.grants[agentID]
	t.mu.RUnlock()
	if !ok {
		return true
	}
	return authz.Visible(name, g.allowSkills, g.addSkills, g.denySkills)
}

// declare 登记某 agent 的六档（幂等覆盖）。
func (t *toolGrantTable) declare(agentID string, g toolGrant) {
	if t == nil || agentID == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.grants[agentID] = g
}

// release 撤销某 agent 的授权（实例销毁时调）。
func (t *toolGrantTable) release(agentID string) {
	if t == nil || agentID == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.grants, agentID)
}

// toolVisible 报告某工具在本实例的工具级授权表里可见吗。
// ★ 授权是**创建时的事实**：未登记 ⇒ 不裁剪（fail-open，与存量一致）。
func (t *toolGrantTable) toolVisible(agentID, name string) bool {
	if t == nil {
		return true
	}
	t.mu.RLock()
	g, declared := t.grants[agentID]
	deny := t.typeDeny[g.typeName]
	t.mu.RUnlock()
	// 类型固有禁用优先（它是对该类型所有实例的硬约束）。
	if len(deny) > 0 && !authz.Visible(name, nil, nil, deny) {
		return false
	}
	if !declared {
		return true // 未声明六档 ⇒ 不裁剪
	}
	return authz.Visible(name, g.allowTools, g.addTools, g.denyTools)
}

// pluginVisible 报告某插件在本实例的插件级授权表里可见吗。
func (t *toolGrantTable) pluginVisible(agentID, name string) bool {
	if t == nil {
		return true
	}
	t.mu.RLock()
	g, ok := t.grants[agentID]
	t.mu.RUnlock()
	if !ok {
		return true
	}
	return authz.Visible(name, g.allowPlugins, g.addPlugins, g.denyPlugins)
}

// snapshot 返回全表副本（审计/诊断用）。
func (t *toolGrantTable) snapshot() map[string]toolGrant {
	if t == nil {
		return nil
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make(map[string]toolGrant, len(t.grants))
	for k, v := range t.grants {
		out[k] = v
	}
	return out
}
