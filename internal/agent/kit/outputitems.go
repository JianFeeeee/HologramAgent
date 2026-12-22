package kit

// outputitems.go —— output_send__<通道> 的参数原语。
//
// ## 为什么在 kit（叶子包）
//
// 渲染侧（internal/agent/agent/publictooldefs.go）与执行侧
// （internal/kernelmod/device/outchan.go）必须对「payload/type/meta 怎么对齐」
// 用**同一份**判定：两处各写一份必然漂移（"发一半再报错"就是这类分叉的产物）。
// agent 与 device 都已经依赖 kit，放这里不成环，且 kit 不持有任何实例状态。
//
// 从 internal/agent/agent/output.go 原样迁来（注释一并保留，理由见下）。

import (
	"encoding/json"
	"fmt"
	"strings"
)

// OutputItem 是一条待发送的输出项。
//
// 内核只承载三个**插件自定义字段**，不懂它们的语义：
//
//	payload  载荷内容（文本 / URL / 路径…由插件解释）
//	type     载荷类型（插件自定义枚举，内核不校验）
//	meta     发送元数据（JSON 字符串，插件解释）
type OutputItem struct {
	Payload string
	Type    string
	Meta    string
}

// ParseOutputItems 把工具参数解析成 1..N 条待发送项。
//
// ## 一次调用发多条（2026-10-22）
//
// 模型可以传数组来实现"一条回复里发多条、多种类型"：
//
//	payload: ["收到，我看看", "https://.../a.png", "/tmp/report.pdf"]
//	type:    ["text",        "image",                "file"]
//	meta:    "{\"user_id\":123}"          ← 单值：广播给每一条
//	      或 ["{...}", "{...}", "{...}"]     ← 数组：一一对应
//
// ## 对齐规则（用户拍板）
//
//   - payload 与 type 必须等长；type 省略/单值 ⇒ 全部复用该值（缺省 text）
//   - 长度不符 ⇒ **整 call 拒绝，一条都不发**（不能发一半再报错）
//   - meta 允许单值广播
//
// ## 向后兼容
//
// payload 为字符串时走单条路径，行为与改动前逐字相同。
func ParseOutputItems(args map[string]interface{}) ([]OutputItem, error) {
	payloads := StringOrArray(args["payload"])
	types := StringOrArray(args["type"])
	metas := StringOrArray(args["meta"])

	if len(payloads) == 0 {
		return nil, fmt.Errorf("payload 不能为空")
	}
	// ★ 空字符串元素**不在这里拒绝**（2026-10-22 实测踩到）。
	//
	// 内核不知道 payload 的语义：它可能是"要发的内容"，也可能是占位 ——
	// 例如 QQ 的 `type=sticker` + `meta.sticker_index=1`，真实 URL 由插件从
	// 收藏表情里取，模型根本不知道该往 payload 填什么。内核在这里判空，
	// 等于用一个它不理解的字段把插件的合法用法挡掉（实测报
	// "payload 不能为空"，而插件侧的放行分支永远走不到）。
	//
	// 正确边界：**参数是否存在归内核管，参数值是否合法归插件管**。
	// 所以只拒绝"整条数组里没有任何一项"这种结构性错误（上面那条），
	// 逐项内容交给插件判断并返回 error。

	// type 对齐：省略 / 单值 ⇒ 广播；否则必须与 payload 等长
	if len(types) == 0 {
		types = []string{"text"}
	}
	if len(types) == 1 && len(payloads) > 1 {
		broadcast := types[0]
		types = make([]string, len(payloads))
		for i := range types {
			types[i] = broadcast
		}
	}
	if len(types) != len(payloads) {
		return nil, fmt.Errorf("payload 有 %d 条，type 有 %d 条 —— 数量必须一致"+
			"（或只给一个 type 表示全部同类型）", len(payloads), len(types))
	}
	for i, ty := range types {
		if strings.TrimSpace(ty) == "" {
			types[i] = "text"
		}
	}

	// meta 对齐：省略 / 单值 ⇒ 广播
	if len(metas) == 1 && len(payloads) > 1 {
		broadcast := metas[0]
		metas = make([]string, len(payloads))
		for i := range metas {
			metas[i] = broadcast
		}
	}
	if len(metas) == 0 {
		metas = make([]string, len(payloads))
	}
	if len(metas) != len(payloads) {
		return nil, fmt.Errorf("payload 有 %d 条，meta 有 %d 条 —— 数量必须一致"+
			"（或只给一个 meta 表示全部同一目标）", len(payloads), len(metas))
	}

	items := make([]OutputItem, len(payloads))
	for i := range payloads {
		items[i] = OutputItem{Payload: payloads[i], Type: types[i], Meta: metas[i]}
	}
	return items, nil
}

// StringOrArray 把一个 JSON 参数读成 []string。
//
// 同时接受字符串、字符串数组、以及 []interface{}（encoding/json 的默认形态）。
// 空字符串视为"未提供"（返回 nil），与改动前的 `payload == ""` 判定标准一致。
func StringOrArray(v interface{}) []string {
	switch t := v.(type) {
	case string:
		// 空字符串**保留**为一个元素，不当"未提供"处理。
		//
		// 区别很重要：`payload: ""` 是"模型明确给了一个空载荷占位"
		// （插件可能从 meta 里取真实内容，如 QQ 的 sticker_index），
		// 而"没传 payload 这个键"才是真的没提供。前者归插件判断合法性，
		// 后者由 ParseOutputItems 的 len==0 拦下。
		return []string{t}
	case []string:
		return t
	case []interface{}:
		out := make([]string, 0, len(t))
		for _, e := range t {
			out = append(out, coerceString(e))
		}
		return out
	}
	// ★ 模型把结构化值直接传成对象/数字（而非 JSON 字符串）时必须**序列化保留**，
	// 不能返回 nil。
	//
	// 实测代价（2026-10-23 起，QQ 发送失败率 1.3% → 34%，132 次/天）：
	// 模型对 meta 的传参形态不稳定 —— 有时传 `"{\"user_id\":123}"`（字符串），
	// 有时直接传 `{"user_id":123}`（对象）。后者在此返回 nil，而
	// ParseOutputItems 对 len(metas)==0 的处理是**静默填空数组**：
	//
	//	if len(metas) == 0 { metas = make([]string, len(payloads)) }
	//
	// ⇒ 插件收到 meta="" ⇒ 报 "meta 中需要 group_id 或 user_id 字段"。
	// 症状是"agent 答应了却没发到"，而它完全不知道参数被吞了。
	if t, ok := marshalJSONString(v); ok {
		return []string{t}
	}
	return nil
}

// coerceString 把数组元素统一成字符串；结构化元素序列化为 JSON。
//
// 不做的话 `payload: [{"text":"a"}]` 之类会被静默丢弃（元素类型不是 string
// 就不 append），调用方只看到"少了几条"，无从知道原因。
func coerceString(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	if t, ok := marshalJSONString(v); ok {
		return t
	}
	return ""
}

// marshalJSONString 把非字符串值序列化成 JSON 字符串。
//
// 返回 ok=false 表示 nil（即"确实没提供"），由调用方按缺失处理。
func marshalJSONString(v interface{}) (string, bool) {
	if v == nil {
		return "", false
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", false
	}
	return string(b), true
}
