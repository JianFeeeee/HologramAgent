package security

// outputs.go —— **中断级别**的授权夹取（归安全模块）。
//
// ## 输出/设备通道授权已搬走（2026-12-07 用户裁定）
//
// 输出通道的授权**表与判定**都归 device（它与"有哪些通道"同层，表与
// inputch 归属表同构）。此前它在 security + agent 记录表之间来回搬，
// 造成"worker 未声明 ⇒ 静默全开"的事故。
//
// 本文件现在只剩 `ClampPriority` —— 它是**注入侧**的授权判定
//（L4 只能内置插件/父声明），与工具/通道无关，属于安全模块的本职。

import (
	"strings"
)

// ───────────────────── 中断级别的授权夹取 ─────────────────────

// ClampPriority 把注入方声明的中断级别收到允许的范围（**授权**判定）。
//
// ## 为什么在安全模块，而不在 agent 的投递路径
//
// L4（"立即打断"）只有编译期内置插件与父 agent 可以声明。外部插件若拿到它，
// 就能抢占全部执行，而被打断方**无从分辨来源**。所以夹取必须是**注入侧的
// 授权**，与工具/通道授权同一层；放在每个 agent 的投递路径上会变成
// "每个实现各夹一次"，漏一处就是一个提权面。
//
// ## 语义
//
//	privileged=true  原样返回（内置插件 / 父 agent）
//	privileged=false 夹到 L3；L1/L2/L3 原样
//	未知字符串        返回 fallback "L1"（拼错不该被静默当成高级别）
func (r *Runtime) ClampPriority(declared string, privileged bool) string {
	if privileged {
		return declared
	}
	switch strings.ToUpper(strings.TrimSpace(declared)) {
	case "", "L1":
		return "L1"
	case "L2":
		return "L2"
	case "L3":
		return "L3"
	case "L4":
		// ★ 外部来源声明的 L4 一律夹到 L3：这不是"降级执行"，而是
		//   "它本来就没有 L4 这个能力"。
		return "L3"
	default:
		return "L1"
	}
}
