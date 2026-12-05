package agent

// registrytooldefs.go —— 把 registry 里登记的工具**渲染成 schema**。
//
// ★ 为什么在基座：工具表是**内核统一入口**（谁注册谁拥有，基座按侧别取表渲染）。
//   类型只调用它，不重复实现 —— 否则"模型看得到什么"会有第二份事实来源。

import (
	"strings"

	"github.com/JianFeeeee/HologramAgent/internal/agent/registry"
)

// RegistryToolDefs 渲染本实例可见的工具 schema（**经虚拟设备面取**）。
//
// # 为什么必须经面（plan-new §三 的"逃逸"收口）
//
// 改造前这里直接调全局 `registry.ToolsFor(side)`，只按"我是父还是子"一个
// 维度过滤 —— 于是内核族工具成了逃逸口：表是静态全局的，"本实例该不该看到它"
// 由基座临时判。而 device 是**唯一内化层**（持有 tool+ch 的真实表），
// 三张算定表都在它那里。
//
// 现在：
//
//	pluginTools  ← 面向工具表（`PluginTools`，已按插件归属 ∩ 实例插件表裁）
//	kernelTools  ← 内核族工具（`KernelToolDefs`，按 side 算定 + admin 现算 schema）
//	slotTools    ← 槽内工具（`SlotTools`，owner 是 agent id，细筛在渲染出口）
//
// 无面 ⇒ 退回全局表（`DeviceFaceOf() == nil` 是**明确定义的状态**：
// 单测 / 独立工具 / 裁剪版内核）。这条兜底必须保留，否则那些路径下
// 内核族工具整块消失（本仓实测过"工具表从 104 掉到 44 而无任何报错"）。
func (a *Agent) RegistryToolDefs() []interface{} {
	if a == nil {
		return nil
	}
	side := registry.SideParent
	if a.IsChildAgent() {
		side = registry.SideChild
	}

	out := make([]interface{}, 0, 64)
	seen := make(map[string]bool, 64)

	df := a.DeviceFaceOf()
	if df != nil {
		// ① 内核族工具（面已按 side 算定，admin 三件套的 schema 也在面里现算）。
		for _, t := range df.KernelToolDefs() {
			if seen[t.Name] || !a.toolGateAllows(t.Name) {
				continue
			}
			seen[t.Name] = true
			out = append(out, schemaOf(t.Name, t.Description, t.Properties, t.Required))
		}
		// ② 槽内工具（owner 是 agent id，这里不按 owner 裁 —— 细筛在渲染出口）。
		for _, st := range df.SlotTools() {
			if seen[st.Name] || !a.toolGateAllows(st.Name) {
				continue
			}
			seen[st.Name] = true
			out = append(out, schemaOf(st.Name, st.Description, st.Properties, st.Required))
		}
	} else {
		// 兜底：全局静态表（含每轮现算的 admin 三件套 schema）。
		freshAdmin := map[string]registry.ToolDef{}
		if side == registry.SideParent {
			for _, d := range ChildAdminToolDefs() {
				freshAdmin[d.Name] = d
			}
		}
		for _, t := range registry.ToolsFor(side) {
			if seen[t.Name] || !a.toolGateAllows(t.Name) {
				continue
			}
			seen[t.Name] = true
			if fd, ok := freshAdmin[t.Name]; ok {
				t.Description, t.Properties, t.Required = fd.Description, fd.Properties, fd.Required
			}
			out = append(out, schemaOf(t.Name, t.Description, t.Properties, t.Required))
		}
	}
	return out
}

// schemaOf 把一份工具声明渲染成 OpenAI 的 function schema。
func schemaOf(name, desc string, props map[string]interface{}, required []string) interface{} {
	return map[string]interface{}{
		"type": "function",
		"function": map[string]interface{}{
			"name":        name,
			"description": desc,
			"parameters": map[string]interface{}{
				"type":       "object",
				"properties": props,
				"required":   required,
			},
		},
	}
}

// toolGateAllows 是内核族工具的**运行期门控**（能力是否已装配的事实）。
//
//	llm_*            需要 LLM 句柄（裸实例/未装配 ⇒ 不该出现）
//	plgreload/get_*  需要插件登记表
//	secret_*         需要变量库
//
// ★ 为什么这门控留在基座而不是面：device 不持有"本实例有没有 llm 句柄"
//
//	这类**基座层级**的设施事实。分工是：面按 side 算"有哪些"，
//	基座按设施算"这一条能不能用"。两处判的维度不同，不是两次同判。
func (a *Agent) toolGateAllows(name string) bool {
	if a == nil {
		return false
	}
	switch name {
	case "llm_list_sources", "llm_set_source":
		return a.llm != nil
	case "plgreload", "get_plugin_tools":
		return a.pluginRegForStatus() != nil
	case "secret_submit", "secret_list", "secret_forget":
		return a.SecretStore() != nil
	}
	return true
}

// outputSendPrefix 是动态生成的输出门工具名前缀。
//
// ★ 它**只在一处**（本函数下方）：`output_send__<通道>` 是按通道动态生成的，
//
//	没有登记点可以打标记，所以这是唯一必须靠前缀判定的地方 —— 也是唯一允许有的。
const outputSendPrefix = "output_send__"

// IsOutputGateTool 是「这个工具属于主动输出门吗」的**唯一判定标准**。
//
// rtchild / worker 需要剥掉它们（输出走别的管线），主 agent 需要保留它们。
// 判定标准 = 注册表标记（`registry.Tool.OutputGate`）+ 动态生成的那一族。
//
// ★ 为什么集中在这里：原先 rtchild 自己写 `strings.HasPrefix(name, "output_send__")
//
//	|| name == "output_list_channels"`，worker 写另一份禁令表 —— 两个类型
//	两份前缀判定，改名时各漏各的。
func IsOutputGateTool(name string) bool {
	if name == "" {
		return false
	}
	if strings.HasPrefix(name, outputSendPrefix) {
		return true
	}
	for _, t := range registry.ToolsFor(registry.SideAny) {
		if t.Name == name && t.OutputGate {
			return true
		}
	}
	for _, t := range registry.ToolsFor(registry.SideParent) {
		if t.Name == name && t.OutputGate {
			return true
		}
	}
	for _, t := range registry.ToolsFor(registry.SideChild) {
		if t.Name == name && t.OutputGate {
			return true
		}
	}
	return false
}
