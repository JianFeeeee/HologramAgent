package security

// logscrub.go —— **日志脱敏的唯一入口**。
//
// # 为什么归安全模块
//
// 对。
//
// # 与 ScrubInbound 的分工
//
//	ScrubInbound   数据面：外部 → Core 的**内容**（进模型上下文前）
//	ScrubLog       日志面：任何要**落盘**的文本（日志是永久的，比上下文更危险）
//
// 两者共用同一份变量库，但用途不同，所以是两个入口而不是一个。

import "log"

// ScrubLog 清洗要写进日志的文本，并记一笔"这里拦到了什么"。
//
// where 标注拦截位置（如 "tool_result:enc_shell"），便于事后审计
// "哪些工具的输出带凭据"。
func (r *Runtime) ScrubLog(text, where string) string {
	if r == nil || text == "" {
		return text
	}
	st := r.Store()
	if st == nil {
		return text
	}
	out, evts := st.Replace(text, "log:"+where, nil)
	if len(evts) == 0 {
		return text
	}
	// ★ 拦截本身要记一笔（只打模式与长度，**不打印原文**）——
	//   否则运维不知道"这个工具经常吐凭据"，也就不会去修插件。
	for _, e := range evts {
		log.Printf("[security] log block %s <- %s (%d bytes), raw content not written to disk",
			where, e.Kind, e.Len)
	}
	return out
}
