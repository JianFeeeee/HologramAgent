package security

// principals_facts.go —— 主体策略改从 **agent 记录** 读（§3.2.2 五表合一）。
//
// ## 删掉的是什么
//
// 原 `principalRegistry` 有一张 `byID`：父在创建子时 `DeclareChildPolicy`
// 往里塞 `PrincipalPolicy{AllowTools, DenyTools}`，销毁时 `RevokeChildPolicy`
// 删掉。它与另外三张表（outputsByAgent / scopesByAgent / InstanceManager.recs）
// 描述的是**同一件事**：父为这个 agent 声明了什么。
//
// 现在这些声明全在 `AgentRecord.Facts` 一个地方：
//
//	AllowedOutputs  → CheckOutput
//	AllowedTools    → 本文件（主体 allow）
//	DenyTools       → 本文件（主体 deny，**优先**）
//	LongtimeProfile → AgentScope.EffectiveProfile
//
// ⇒ 清理点只剩"记录消失"一处。
//
// ## 保留的是什么
//
// `byTag` 仍是**部署级**声明（插件声明 tag=external 这类策略），
// 它的生命周期不跟随任何具体执行体，所以它继续住在 `principalRegistry`。

import (
	"strings"
)

// declareChildFacts 是**兼容入口**（已无实际写入）。
//
// ★ 2026-12-07 用户裁定：工具/插件六档授权表与判定都归 device 的虚拟面
//
//	（渲染与执行同一把尺）。security 不再持有任何授权事实 —— 它只管本职：
//	全局策略 + 档位 + 部署级标签策略。
//	保留方法只为不破坏 kernelapi.SecurityGate 接口。
func (r *Runtime) declareChildFacts(childID string, allow, deny []string) error {
	_ = childID
	_ = allow
	_ = deny
	return nil
}

// revokeChildFacts 撤销父为子声明的工具策略。
//
// ★ 现在它**什么都不用做**：记录消失时策略随之消失。保留函数是为了让
//
//	`child.StopDeps.RevokePolicy` 的调用点语义不变（一处 Remove 覆盖全部）。
func (r *Runtime) revokeChildFacts(childID string) {
	_ = strings.TrimSpace(childID)
}

func clones(s []string) []string {
	if s == nil {
		return nil
	}
	out := make([]string, len(s))
	copy(out, s)
	return out
}

// lookup 取出与主体相关的全部策略（**记录事实** + 每个标签的部署级策略）。
//
// ★ 顺序有意义：记录事实在前（父为子声明的收窄），标签策略在后。
//
//	两者都是"声明"，判定侧不区分来源 —— 它们都只能收窄（全局 deny 先判）。
func (r *Runtime) lookup(p Principal) []PrincipalPolicy {
	if r == nil {
		return nil
	}
	var out []PrincipalPolicy
	// ★ 父为子声明的六档工具授权**不在这里判**（2026-12-07 用户裁定）：
	//   授权表归 device，判定也在 device 的虚拟面（渲染与执行同一把尺）。
	//   security 只管它的本职：全局策略 + 档位 + 部署级标签策略。
	// ② 部署级标签策略（生命周期不跟随执行体）。
	if r.principals == nil {
		return out
	}
	r.principals.mu.RLock()
	defer r.principals.mu.RUnlock()
	for _, tag := range p.Tags {
		if pol, ok := r.principals.byTag[tag]; ok {
			out = append(out, pol)
		}
	}
	return out
}
