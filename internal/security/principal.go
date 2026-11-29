package security

// 主体（principal）授权模型：**声明式**能力授予。
//
// ## 为什么需要它（用户 2026-10-26 指出的现状）
//
// QQ 插件现在用 stage 管道自己实现了一套权限模型（`beforeToolcall`）：
// 判身份 → 查用户白名单 → 查"硬私有"工具 → 内部委派放行 → 写拒绝消息。
// 那是**在插件里执行安全策略**，后果实测有三类：
//
//	① 每个插件各写一套，判定必然漂移（QQ 拦了、其他入口没拦）
//	② 策略与被约束者在同一个进程里 —— 插件崩了/被替换，策略就没了
//	③ 拒绝语义散落（写 denial / 返回 error 各有各的写法）
//
// 正确形态：插件**声明**策略（谁可以调什么），内核**执行**策略。
//
// ## 与本文件已有内容的关系
//
//	Policy        全局静态策略（黑名单/白名单/沙箱）
//	ScopeOptions  轮次作用域（临时收紧）
//	PrincipalPolicy（本文件）**按主体**授予的能力集合
//
// 判定顺序始终是：全局 deny → 主体 deny → 轮次 deny → 白名单 → 放行。

import (
	"strings"
	"sync"

	"github.com/JianFeeeee/HologramAgent/internal/authz"
)

// PrincipalKind 是主体**类别**。内核侧固定枚举，不接受自由字符串。
//
// ## 为什么必须是枚举而不是 string（2026-10-31 收敛）
//
// 原先 `Principal.Kind` 是裸 `string`，而实际填充点只有一处：
// `agent/core/security_profile.go` 里写死的 `Kind: "resident"`。
// 那意味着：
//
//	① **判定逻辑散在两侧**：`IsInternal()` 在 security 里靠字符串比较，
//	   而“我该算哪一类”由调用方（agent）决定 —— 调用方说自己是内部，
//	   就享受内部主体的豁免（不过 HardPrivateTools）。那是提权口子。
//	② **拼错不报错**：写成 "residnet" ⇒ IsInternal 为 false ⇒
//	   静默升级成用户主体语义（反方向）或静默降级。
//
// 收敛后：类别由**security 自己根据可信事实决定**（谁在调、有没有父），
// 调用方只能传事实，不能传结论。
type PrincipalKind string

const (
	// KindUnset 表示未分类。**不要**用它做任何判定 —— 它是零值，
	// 只用于“调用方没给”这一情形，由 security 自己补全。
	KindUnset PrincipalKind = ""
	// KindInternal 是内核自身发起的调用（模块、内置定时任务）。
	KindInternal PrincipalKind = "internal"
	// KindSubAgent 是内核派出的子执行体（驻留子 / rtchild / 工作式子）。
	//
	// ★ 与 KindInternal 的区别：子执行体**是**内部委派（不该被
	// HardPrivateTools 拦），但它们是长期自主运行的 —— 父可以在创建时
	// 为它们**收窄**权限（AllowTools / DenyTools），而内核自身不受收窄。
	KindSubAgent PrincipalKind = "subagent"
	// KindUser 是终端用户（通过插件通道进来的真实用户）。
	KindUser PrincipalKind = "user"
	// KindGroup 是群/频道类主体。
	KindGroup PrincipalKind = "group"
)

// Principal 是一次调用的**主体**：谁在请求。
type Principal struct {
	// ID 是主体标识（QQ 用户 id、群 id、驻留子 id、内部标记）。
	ID string
	// Kind 是主体类别（固定枚举，见上方常量）。
	//
	// ★ 为何不只看 ID：内部委派与用户请求的 ID 可能相同
	//（驻留子继承父的输入事件），但**权限模型完全不同**。
	Kind PrincipalKind
	// Tags 是附加标签（如 "admin"、"trusted"），策略可按标签授予。
	Tags []string
}

// IsInternal 报告是否内部主体（内核自身或内核派出的子执行体）。
//
// 语义：内部主体**不受** HardPrivateTools 限制 —— 那条规则防的是
// “用户偷看私人数据”，而内部委派本就有完整权限（QQ 的实测教训：
// 再拦一次等于“机器人自己派出去的活被自己拦住”）。
func (p Principal) IsInternal() bool {
	return p.Kind == KindInternal || p.Kind == KindSubAgent
}

// IsSubAgent 报告是否内核派出的子执行体。
//
// 与 IsInternal 分开的理由：子执行体**可以**被父收窄（Allow/Deny），
// 而内核自身不受收窄。两者共用 HardPrivateTools 豁免，但不共用收窄语义。
func (p Principal) IsSubAgent() bool { return p.Kind == KindSubAgent }

// PrincipalPolicy 是某个主体的能力策略。
type PrincipalPolicy struct {
	// AllowTools 是该主体**可用**的工具模式（空 = 不额外限制）。
	AllowTools []string
	// AddTools 是**跳出 AllowTools 收窄**的追加档（§7.1）。
	//
	// ★ 为什么需要它：AllowTools 非空即"白名单模式"，此后任何没列进去的
	//   工具都被拒。而"父给子一组工具，再补几个"是常见需求 —— 没有 Add
	//   就只能把子集全重写一遍，且与建表运算（plghost 的 authz.Table）
	//   语义不一致（那边是 `(all ∩ allow) ∪ add − deny`）。
	AddTools []string
	// DenyTools 是该主体**禁用**的工具模式（优先于 AllowTools 与 AddTools）。
	DenyTools []string
	// HardPrivateTools 是**永不外借**的工具模式（如 calendar_ / email_ / memory_）。
	//
	// ★ 与 DenyTools 的区别：DenyTools 是"这个主体不能用"，
	// HardPrivateTools 是"没有任何用户主体能用" —— 它防的是
	// 用户偷看私人数据，而内部执行体（父的委派）本就有完整权限。
	HardPrivateTools []string
}

// principalRegistry 持有**部署级**主体策略（进程级，内核持有）。
//
// ★ 2026-11-18（§3.2.2）：`byID` 表**已删** —— 按 ID 的声明（父为子声明的
//
//	工具策略）现在住在 `AgentRecord.Facts`，与输出授权、长期档位同一条记录。
//
// `byTag` 保留：它是**部署级**声明（插件事先声明 "external" 这类标签的策略），
// 生命周期不跟随任何具体执行体 —— 撤销只能由声明方自己做，所以它不该跟着
// 某个 agent 的注册/注销走。这是它与"父为子声明"的本质区别。
type principalRegistry struct {
	mu    sync.RWMutex
	byTag map[string]PrincipalPolicy
}

func newPrincipalRegistry() *principalRegistry {
	return &principalRegistry{byTag: map[string]PrincipalPolicy{}}
}

// SetByTag 按标签声明策略（比逐 ID 声明更好维护）。
func (r *principalRegistry) SetByTag(tag string, p PrincipalPolicy) {
	if r == nil || strings.TrimSpace(tag) == "" {
		return
	}
	r.mu.Lock()
	r.byTag[tag] = p
	r.mu.Unlock()
}

// DeclarePrincipalPolicy 是**插件声明主体策略**的入口（SDK 转发到这里）。
//
// scope 语义：
//
//	"id"  → 按主体 ID（一个具体的人/群/子 agent）
//	"tag" → 按标签（一类主体，如 "external"）
func (r *Runtime) DeclarePrincipalPolicy(scope, key string, p PrincipalPolicy) error {
	if r == nil || r.principals == nil {
		return errNoRuntime
	}
	switch scope {
	case "id":
		// ★ 按 ID 的声明已归 **agent 记录表**（`Facts.AllowedTools/DenyTools`）。
		//   这里响亮报错而不是静默接受：静默会让调用方以为策略生效了。
		return &policyErr{"security: scope=\"id\" 已归 agent 记录表 —— " +
			"用 DeclareChildPolicy 声明（它写 AgentRegistry），本入口只处理部署级 tag 策略"}
	case "tag":
		r.principals.SetByTag(key, p)
	default:
		return &policyErr{"security: principal scope must be \"tag\" (\"id\" 已归 agent 记录表), got " + scope}
	}
	return nil
}

// RevokePrincipalPolicy 撤销主体策略（**只支持 tag**，见 principalRegistry 的注释）。
//
// scope="id" 的撤销已不需要：按 ID 的声明随 `AgentRegistry.Remove(id)` 消失。
func (r *Runtime) RevokePrincipalPolicy(scope, key string) error {
	if r == nil || r.principals == nil {
		return errNoRuntime
	}
	if scope != "tag" {
		return &policyErr{"security: revoke only supports scope=\"tag\" " +
			"(按 ID 的声明随 agent 记录消失), got " + scope}
	}
	r.principals.RemoveByTag(key)
	return nil
}

// HasPrincipalPolicy 报告某 ID 是否有**记录表**声明（诊断/状态面用）。
func (r *Runtime) HasPrincipalPolicy(id string) bool {
	if _, ok := r.agentFacts(id); ok {
		return true
	}
	return false
}

// CheckToolFor 按**主体**判定工具是否可用。
//
// ★ 这是替代"插件在 stage 里自己拦"的入口：插件只声明策略，
// 判定与拒绝文案由内核统一产出（模型看到一致的拒绝语义）。
func (r *Runtime) CheckToolFor(p Principal, tool string) Decision {
	if r == nil {
		return allowed()
	}
	// 用进程级档位（旧路径）。per-agent 视图走 checkToolForWithProfile。
	return r.checkToolForWithProfile(p, r.ActiveProfile(), tool)
}

// checkToolForWithProfile 是**主体判定 + 指定档位**的组合实现。
//
// ★ 为什么必须与档位一起传（2026-10-31）：
// per-agent 视图的档位是**它自己的**（session/longtime）。若这里回头
// 调 `r.CheckTool(tool)`（读进程级 active），per-agent 的档位就被丢了 ——
// 表现为「档位设了但不生效」，而全局 active 恰好为空时看不出问题。
func (r *Runtime) checkToolForWithProfile(p Principal, profileName, tool string) Decision {
	if r == nil {
		return allowed()
	}
	// ① 全局策略 + 档位（deny 优先）。
	if d := r.checkToolWithProfile(p, profileName, tool); !d.Allowed {
		return d
	}
	pols := r.lookup(p)
	if len(pols) == 0 {
		return allowed()
	}

	// ② 硬私有：任何**非内部**主体都不能用。
	// 内部执行体（父的委派）本就有完整权限 —— 再拦一次等于
	// "机器人自己派出去的活被自己拦住"（QQ 的实测教训）。
	for _, pol := range pols {
		if p.IsInternal() {
			break
		}
		for _, pat := range pol.HardPrivateTools {
			if matchTool(pat, tool) {
				return deny("tool %q is hard-private and unavailable to %s principals", tool, p.Kind)
			}
		}
	}

	// ③ 主体 deny。
	for _, pol := range pols {
		for _, pat := range pol.DenyTools {
			if matchTool(pat, tool) {
				return deny("tool %q is not permitted for this principal (deny %q)", tool, pat)
			}
		}
	}

	// ④ 主体 allow / add：`allow` 是白名单模式，`add` 跳出它。
	//
	// ★ 语义必须与 plghost 的表运算**逐字一致**（`(all ∩ allow) ∪ add − deny`），
	//   否则"渲染时看得见、执行时被拒"或反之 —— 两处各算一次必然漂移，
	//   所以两边都走 `internal/authz`。
	anyAllowDeclared := false
	for _, pol := range pols {
		if len(pol.AllowTools) == 0 {
			continue
		}
		anyAllowDeclared = true
	}
	if anyAllowDeclared {
		// 逐条策略问 authz.Visible：任一策略可见即通过（与并集语义一致）。
		visible := false
		for _, pol := range pols {
			if authz.Visible(tool, pol.AllowTools, pol.AddTools, nil) {
				visible = true
				break
			}
		}
		if !visible {
			return deny("tool %q is outside this principal's allowed set", tool)
		}
	}
	return allowed()
}

// PrincipalPolicies 返回已声明的**部署级**策略数量（状态面用）。
func (r *Runtime) PrincipalPolicies() int {
	if r == nil || r.principals == nil {
		return 0
	}
	r.principals.mu.RLock()
	defer r.principals.mu.RUnlock()
	return len(r.principals.byTag)
}

// errNoRuntime 表示安全运行时未装配。
var errNoRuntime = &policyErr{"security: runtime is not initialized"}

type policyErr struct{ msg string }

func (e *policyErr) Error() string { return e.msg }

// RemoveByTag 撤销某个标签的部署级策略（幂等）。
func (r *principalRegistry) RemoveByTag(tag string) {
	if r == nil || strings.TrimSpace(tag) == "" {
		return
	}
	r.mu.Lock()
	delete(r.byTag, tag)
	r.mu.Unlock()
}
