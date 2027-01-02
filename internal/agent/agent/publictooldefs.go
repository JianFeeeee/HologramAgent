package agent

// publictooldefs.go —— 基座给类型提供**公有工具清单**（已过滤）。
// ## 三类工具，归属各不同
//	公有  基座直接按差异呈现 ← 本文件
//	槽    基座直接按差异呈现（父为子划定的范围）
//	私有  类型自己执行、自己追加（基座不认识）
// ## 为什么必须由基座给
// 公有面的来源不止一处：
//	registry 表      内核族 / admin_child / output_* / llm_* / input_channels
//	IO 设备工具      通道与设备能力
//	插件工具          插件经 ToolRegistry 注册的那些
// 四个类型看得到的公有面因此互不相同 —— 而它们**本该同构**（docs §0.3：
// 类型之间的差异来自声明，不来自各自拼装）。

import (
	"sort"

	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
)

// PublicToolDefs 返回**本 agent 可见的公有工具清单**（已过滤）。
// 顺序固定：内核族声明 → IO 设备工具 → 插件工具 → registry 表。
// 顺序稳定的意义：工具表每轮重建，顺序乱跳会让上游的 prefix cache 失效。
func (a *Agent) PublicToolDefs() []interface{} {
	if a == nil {
		return nil
	}
	if a.SudoStackActive() {
		return a.SudoProviderToolDefs()
	}
	var tools []interface{}

	// ★ 内核族工具的声明**不在这里**：它们在 `registry.Tool` 登记项里（名字 + 声明 + 归属 + 执行体同一处），由 ④ 的 RegistryToolDefs 渲染。

	// ② 设备/通道工具（**经虚拟设备面**，与执行面同一把尺）。
	if df := a.DeviceFaceOf(); df != nil {
		seen := map[string]bool{}
		for _, ch := range df.Channels() {
			for _, td := range ch.Tools {
				if seen[td.Name] {
					continue // 同一工具可能被多个通道声明（去重按工具名）
				}
				seen[td.Name] = true
				tools = append(tools, llmToolSchema(td.Name, td.Description, cleanParamsOf(td.Parameters)))
			}
		}
	}

	// ③ 插件工具：**经虚拟设备面取**（本实例可见的那些）。
	// sudo 授权途径工具只在 sudo 栈活跃时暴露（栈活跃时本函数已提前返回）；
	// ask 回答途径工具只由内核内部调用，永不暴露给模型。
	for _, td := range a.pluginToolDefs() {
		if td.SudoProvider != "" || td.AskProvider != "" {
			continue
		}
		tools = append(tools, llmToolSchema(td.Name, td.Description, cleanParamsOf(td.Parameters)))
	}

	// ④ registry 表（按本 agent 的侧别渲染）。
	tools = append(tools, a.RegistryToolDefs()...)

	// ⑤ `output_send__<通道>` 的工具声明**不在这里**。
	// ★ 它们是通道的投影，由 `declDevice.Tools()` 报出，随 `ch.Tools`
	//   在②段一起渲染。基座再手写一份 schema 就是同一件事的第二个实现 ——
	//   而两份必然漂移（例如通道新增自定义 type 时只有一份会跟）。
	//   断链（11-27 之后 output_send__* 一律 does not exist）的根因正是
	//   "声明在基座、执行在 device"，两侧各自以为对方有。

	// ★ 过滤在这里做**一次**：类型拿到的就是最终可见的公有面。
	return a.FilterToolDefsForRender(tools)
}

// llmToolSchema 拼一条 OpenAI 风格的工具声明。
func llmToolSchema(name, desc string, params map[string]interface{}) map[string]interface{} {
	return map[string]interface{}{
		"type": "function",
		"function": map[string]interface{}{
			"name":        name,
			"description": desc,
			"parameters":  params,
		},
	}
}

// toolSchema 拼一条声明，并把 properties 包成合法 JSON Schema。
// ★ OpenAI 要求 `parameters` 顶层**必须有 `type: object`**：
//
//	{"type":"object","properties":{...}}
//
// 直接把"properties 那一层"当成 parameters 交上去，会得到
//
//	{"payload":{...},"type":{...},"meta":{...}}
//
// —— 顶层没有 type 也没有 properties，上游报
// `Invalid schema for function 'output_send__cli'` 并**拒绝整轮请求**。
// 这不是推测：新旧内核对照时新内核当场撞上（旧内核正常），
// 因为搬运 output_send__* 时把 toolDef 的包装层丢了。
func toolSchemaOf(name, desc string, properties map[string]interface{}) map[string]interface{} {
	params := map[string]interface{}{
		"type":       "object",
		"properties": properties,
	}
	return llmToolSchema(name, desc, params)
}

// cleanParamsOf 归一化一份参数表，保证发给上游的 JSON Schema 合法：
//
//   - 顶层缺 type 且带 properties ⇒ 补 type=object
//   - 顶层 type=object 缺 properties ⇒ 补空对象
//   - required 必须是字符串数组：空/非数组清掉，map 取键名，过滤非字符串项
//   - 递归处理 properties / items / anyOf / oneOf / allOf 里的子 schema
//
// 插件声明的 Parameters 来自外部进程，任何不合法的 required 都会让上游
// 拒绝**整轮请求**（一个插件的 schema 错，所有对话都发不出去）。
func cleanParamsOf(p map[string]interface{}) map[string]interface{} {
	if p == nil {
		return map[string]interface{}{"type": "object", "properties": map[string]interface{}{}}
	}
	out, _ := normalizeSchemaAny(p).(map[string]interface{})
	if out == nil {
		return map[string]interface{}{"type": "object", "properties": map[string]interface{}{}}
	}
	if _, ok := out["type"]; !ok {
		if _, hasProps := out["properties"]; hasProps {
			out["type"] = "object"
		}
	}
	if t, ok := out["type"].(string); ok && t == "object" {
		if _, hasProps := out["properties"]; !hasProps {
			out["properties"] = map[string]interface{}{}
		}
	}
	return out
}

func normalizeSchemaAny(v interface{}) interface{} {
	switch x := v.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(x))
		for k, val := range x {
			if k == "required" {
				continue
			}
			out[k] = normalizeSchemaAny(val)
		}
		if req, ok := x["required"]; ok {
			if names := normalizeRequired(req); len(names) > 0 {
				out["required"] = names
			}
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(x))
		for i, item := range x {
			out[i] = normalizeSchemaAny(item)
		}
		return out
	default:
		return v
	}
}

func normalizeRequired(req interface{}) []string {
	var names []string
	switch v := req.(type) {
	case []string:
		names = append(names, v...)
	case []interface{}:
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				names = append(names, s)
			}
		}
	case map[string]interface{}:
		// 允许插件误把 required 写成对象：取字段名作为必填列表。
		for k := range v {
			if k != "" {
				names = append(names, k)
			}
		}
		sort.Strings(names)
	default:
		return nil
	}
	if len(names) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, n := range names {
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

// 供类型判断"是不是我自己的私有工具"时对照 IO 设备来源用。
var _ = agentIO.ToolDef{}

// outputSendChannels 返回**本 agent 被授权**的主动输出通道。
// 两个条件缺一不可：
//
//	通道类型是输出（DeviceOutput / DeviceIO）
//	父为本 agent 授权了该通道（IsOutputAllowed）
//
// 未授权就不生成工具 —— 模型看不到它，自然不会调（设计与 §4.4/R2 一致）。
func (a *Agent) outputSendChannels() []agentIO.ChannelInfo {
	if a == nil {
		return nil
	}
	var out []agentIO.ChannelInfo
	for _, ch := range a.VisibleChannels() {
		if ch.Type != agentIO.DeviceOutput && ch.Type != agentIO.DeviceIO {
			continue
		}
		if !a.IsOutputAllowed(ch.Name) {
			continue
		}
		out = append(out, ch)
	}
	return out
}
