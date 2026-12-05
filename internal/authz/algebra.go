// Package authz 是 per-agent 授权三档的**唯一表运算实现**（叶子包，零本仓依赖）。
//
// # 为什么它单独成包（2026-11-27）
//
// 表运算原本只住在 `internal/plugin/grant.go`，而**判定**读它的人有两个世界：
//
//	plghost    Grant.ToolTable / PluginTable   ← 设备面、阶段面（虚拟视图）
//	security   per-agent 工具判定               ← 执行面
//
// §7.1 的实测缺口正是这处分岔：security 自己实现了一份"逐项 allow/deny"链，
// 而那份实现**没有 add**。于是 `add_tools:["cmd_*"]` 在 plghost 的表里是对的、
// 在 security 的判定里根本不存在 ⇒ "表里看得见、执行被拒"（或反过来）。
//
// 本仓反复栽在"两处各算一次，必然漂移"上。所以现在只有这一份实现：
//
//	表 = (全量 ∩ allow) ∪ add − deny
//
// 三方（plghost / security / 渲染侧）都调它，谁也不许再写第二份。
//
// # 为什么不用 Grant 做参数类型
//
// Grant 是 plghost 的实现结构；security 与渲染侧不能 import 它（方向反了）。
// 而三档本身就是**三个字符串切片**，没有比这更合适的签名。
package authz

import (
	"sort"
	"strings"
)

// Table 计算 `(all ∩ allow) ∪ add − deny`。
//
// ## 实现要点
//
//   - `allow` 空 ⇒ 起点是**全量**（不是空集）；否则起点是 `all ∩ allow`
//   - `add` 并进去（add 里的名字即使不在 all 里也保留：它可能是运行期才
//     注册的，或者是通配形如 `cmd_*`，all 里查不到不代表无效）
//   - `deny` 最后减，作用于当前结果 ⇒ 它天然既能撤 allow 里的，也能撤 add 里的
//
// ★ 为什么 add 不做 `all ∩ add`：`all` 是**当前快照**（插件可能还没加载完、
// 工具可能按需注册），把 add 项与快照取交会让"先授权、后注册"变成静默失效。
// 授权是**意图**，不依赖当下刚好有什么。
func Table(all, allow, add, deny []string) []string {
	// ① 起点
	var cur []string
	if len(allow) == 0 {
		cur = append(cur, all...)
	} else {
		// ★ allow 也要支持通配（`cmd_*`）：它与 deny/add 是同一套名字模式，
		//   只做精确集合匹配会让 `allowed_tools=["cmd_*"]` 静默变空。
		for _, n := range all {
			if AnyHit(allow, n) {
				cur = append(cur, n)
			}
		}
	}

	// ② 并入 add（去重）
	seen := make(map[string]bool, len(cur)+len(add))
	out := make([]string, 0, len(cur)+len(add))
	for _, n := range cur {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	for _, n := range add {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			continue
		}
		// add 支持通配：带 `*` 的项不是具体名字，展开成 all 里的命中项。
		if strings.HasSuffix(n, "*") {
			for _, cand := range all {
				if !seen[cand] && wildcardHit(n, cand) {
					seen[cand] = true
					out = append(out, cand)
				}
			}
			continue
		}
		seen[n] = true
		out = append(out, n)
	}

	// ③ 减去 deny
	if len(deny) == 0 {
		sort.Strings(out)
		return out
	}
	final := out[:0]
	for _, n := range out {
		if !AnyHit(deny, n) {
			final = append(final, n)
		}
	}
	sort.Strings(final)
	return final
}

// Visible 回答单个名字是否在表运算结果里（不需要构造整张表）。
//
// 与 Table 必须**逐字等价** —— 两处判定标准漂移会出现"渲染看得见、执行被拒"
// 或反过来。所以它的逻辑与 Table 严格对应：
//
//	deny 命中        ⇒ 不在
//	allow 空         ⇒ 在（除非被 deny）
//	allow 非空且未命中：
//	    add 命中     ⇒ 在
//	    否则         ⇒ 不在
func Visible(name string, allow, add, deny []string) bool {
	if name == "" {
		return false
	}
	if AnyHit(deny, name) {
		return false
	}
	if len(allow) == 0 {
		return true
	}
	if AnyHit(allow, name) {
		return true
	}
	return AnyHit(add, name)
}

// AnyHit 报告名字是否命中任一模式（支持尾部 `*`）。
func AnyHit(patterns []string, name string) bool {
	for _, p := range patterns {
		if wildcardHit(p, name) {
			return true
		}
	}
	return false
}

// wildcardHit 匹配一个名字模式：精确，或尾部 `*` 前缀。
//
// ★ 只支持尾部 `*`：中间的 `*` 会诱导写出难以推理的规则，而授权规则必须
// 一眼可判。与 `security.matchTool` / `agent.matchToolPattern` 同一约定。
func wildcardHit(pattern, name string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return false
	}
	if strings.HasSuffix(pattern, "*") {
		return strings.HasPrefix(name, strings.TrimSuffix(pattern, "*"))
	}
	return pattern == name
}
