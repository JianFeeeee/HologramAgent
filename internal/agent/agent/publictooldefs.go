package agent

// publictooldefs.go —— 基座给类型提供**公有工具清单**（已过滤）。
//
// ## 三类工具，归属各不同
//
//	公有  基座直接按差异呈现 ← 本文件
//	槽    基座直接按差异呈现（父为子划定的范围）
//	私有  类型自己执行、自己追加（基座不认识）
//
// 类型渲染本轮工具表 = `a.PublicToolDefs()` + 自己的私有表。
//
// ## 为什么必须由基座给
//
// 公有面的来源不止一处：
//
//	registry 表      内核族 / admin_child / output_* / llm_* / input_channels
//	IO 设备工具      通道与设备能力
//	插件工具          插件经 ToolRegistry 注册的那些
//
// 此前**每个类型自己拼**这几处，结果各不相同：
//
//	mainagent  四处全取（789 行 buildToolDefs）
//	resident   只取 registry（连 IO 设备工具都看不到）
//	worker     取 registry 后自己再筛一遍
//	插件类型   一处都不取
//
// 四个类型看得到的公有面因此互不相同 —— 而它们**本该同构**（docs §0.3：
// 类型之间的差异来自声明，不来自各自拼装）。
//
// ## 过滤在这里，不在类型的出口
//
// 本函数返回的就是**已按 Side + allow/deny 过滤过**的清单（用户裁定
// 2026-11-25：「基座给类型提供的是直接过滤后的清单」）。类型拿到之后
// 只对自己的私有工具再判一次 —— 公有面不再经第二遍过滤。

import (
	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
)

// PublicToolDefs 返回**本 agent 可见的公有工具清单**（已过滤）。
//
// 顺序固定：内核族声明 → IO 设备工具 → 插件工具 → registry 表。
// 顺序稳定的意义：工具表每轮重建，顺序乱跳会让上游的 prefix cache 失效。
func (a *Agent) PublicToolDefs() []interface{} {
	if a == nil {
		return nil
	}
	var tools []interface{}

	// ★ 内核族工具的声明**不在这里**：它们在 `registry.Tool` 登记项里
	//   （名字 + 声明 + 归属 + 执行体同一处），由 ④ 的 RegistryToolDefs 渲染。
	//   此前这里另有一份 `KernelToolDefs(a)` ⇒ 同一工具名出现两次 ⇒
	//   上游 400（`Tool names must be unique`）。真内核实测 112 条里 7 个重复。

	// ② 设备/通道工具（**经虚拟设备面**，与执行面同一把尺）。
	//
	// ★ 这里曾经读 `a.IOView()` —— 那是基座自己去 kstate 取**全局 io** 再
	//   `VirtualIO` 派生一份视图。它等于"基座持有通道表"，与
	//   `output_send__<ch>` 的执行体在 device 这一事实**分成两份答案**。
	//
	//   现在只认 `DeviceFace.Channels()`：通道表（含每条通道自带的 Tools）
	//   是 device 按 agentID 算定的，基座只渲染它、不自己裁。
	//
	// ★ `output_send__<ch>` 与 `_help` 就在 `ch.Tools` 里（declDevice.Tools 报出），
	//   所以第⑤段的手写 schema 循环已删 —— 它是同一件事的第二个实现。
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
	//
	// ★ 这里曾经读 `a.ToolRegistry()`（全量表）—— 于是 `deny_plugins:["cli"]`
	//   的实例渲染出来的清单里照样有 cli 的工具：模型看得见、调一次被拒一次。
	//   面已按"工具归属 ∩ 本实例插件表"算定过，是唯一该用的来源。
	for _, td := range a.pluginToolDefs() {
		tools = append(tools, llmToolSchema(td.Name, td.Description, cleanParamsOf(td.Parameters)))
	}

	// ④ registry 表（按本 agent 的侧别渲染）。
	tools = append(tools, a.RegistryToolDefs()...)

	// ⑤ `output_send__<通道>` 的工具声明**不在这里**（本轮删）。
	//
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
//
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

// cleanParamsOf 归一化一份参数表（互斥形态补 type=object）。
//
// ★ 与 mainagent 的 `cleanParams` 同一语义：空表要写成
// `{"type":"object"}`，否则部分上游拒收。
func cleanParamsOf(p map[string]interface{}) map[string]interface{} {
	if p == nil {
		return map[string]interface{}{"type": "object", "properties": map[string]interface{}{}}
	}
	if _, ok := p["type"]; !ok {
		if _, hasProps := p["properties"]; hasProps {
			p["type"] = "object"
		}
	}
	return p
}

// 供类型判断"是不是我自己的私有工具"时对照 IO 设备来源用。
var _ = agentIO.ToolDef{}

// outputSendChannels 返回**本 agent 被授权**的主动输出通道。
//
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
