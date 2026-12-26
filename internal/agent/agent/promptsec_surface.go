package agent

// promptsec_surface.go —— 基座暴露**插件声明的系统提示词段**读取面。
// 段注册表是内核设施（`FacPromptSections`，plugin-host 模块提供）。
// 所以由基座转一次：类型问基座要，基座问内核要。

import (
	"sort"
	"strings"

	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi/model"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
)

// PromptSections 返回**本实例可见**的插件提示词段（已按插件可见性裁剪）。
// ★ 裁剪在**基座**：被禁插件的段不该出现在模型面前
// （工具侧已裁，渲染侧不裁就成了"看得见、调不了"）。
// 语义（三条）：
//
//	段无 SourcePlugins   ⇒ 恒渲染（内核/用户声明的段不受实例授权影响）
//	段有来源且任一不可见  ⇒ 剔除（段是最小可裁单位）
//	无 device 面但有来源  ⇒ 保守剔除
func (a *Agent) PromptSections() []model.PromptSection {
	var out []model.PromptSection
	if ks := kstate.Get(); ks != nil {
		if impl, ok := ks.Require(kernelapi.FacPromptSections); ok {
			if sections, _ := impl.(kernelapi.PromptSections); sections != nil {
				out = a.mergePluginSections(sections.Snapshot())
			}
		}
	}
	// ★ 技能索引由**本实例虚拟 skill 视图**直接生成（内核事实，不由插件声明）。
	// Order 100 与 SDK PromptSection 约定一致（工具与技能使用说明区段）。
	if sv := a.SkillView(); sv != nil {
		if txt := strings.TrimSpace(sv.IndexText()); txt != "" {
			out = append(out, model.PromptSection{
				Section:  "kernel.skills",
				Order:    100,
				Content:  txt,
				Volatile: true,
			})
		}
	}
	return out
}

// SkillView 返回本实例视角的虚拟 skill 视图。
// ★ 与工具/插件/通道同一个按 agentID 派生入口：有面走面，无面尝试现场派生；
//
//	独立使用（未装内核）⇒ nil，调用方按"无 skill 服务"处理。
func (a *Agent) SkillView() kernelapi.SkillHost {
	if a == nil {
		return nil
	}
	if df := a.DeviceFaceOf(); df != nil {
		if sv := df.SkillView(); sv != nil {
			return sv
		}
	}
	if df := a.deriveDeviceFaceFromKernel(); df != nil {
		return df.SkillView()
	}
	return nil
}

// SystemPromptWithSections 返回"基础提示词 + 本实例可见的插件段"。
// ★ 子类型（resident/rtchild/worker）用它，而不是裸 `SystemPrompt()`：
//
//	插件段里装着 skill 索引等实例该看到的内容。基座已按插件可见性裁好，
//	类型只负责拼 —— 不自己判、也不各写一份裁剪。
func (a *Agent) SystemPromptWithSections() string {
	base := strings.TrimSpace(a.SystemPrompt())
	sections := a.PromptSections()
	parts := make([]string, 0, len(sections)+1)
	if base != "" {
		parts = append(parts, base)
	}
	// 段按 Order 稳定排序（同 Order 按段名），与 mainagent 的合并语义一致。
	sorted := make([]model.PromptSection, 0, len(sections))
	for _, s := range sections {
		if strings.TrimSpace(s.Content) != "" {
			sorted = append(sorted, s)
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Order != sorted[j].Order {
			return sorted[i].Order < sorted[j].Order
		}
		return sorted[i].Section < sorted[j].Section
	})
	for _, s := range sorted {
		parts = append(parts, s.Content)
	}
	return strings.Join(parts, "\n\n")
}

// mergePluginSections 按本实例插件可见性剔除插件段（**唯一裁剪入口**）。
func (a *Agent) mergePluginSections(sections []model.PromptSection) []model.PromptSection {
	if a == nil {
		return nil
	}
	var gate kernelapi.PluginVisibleGate
	if df := a.DeviceFaceOf(); df != nil {
		gate, _ = df.(kernelapi.PluginVisibleGate)
	}
	out := make([]model.PromptSection, 0, len(sections))
	for _, s := range sections {
		if len(s.SourcePlugins) == 0 {
			out = append(out, s)
			continue
		}
		if gate == nil {
			continue // 无面但有来源 ⇒ 保守剔除
		}
		visible := true
		for _, p := range s.SourcePlugins {
			if !gate.Visible(p) {
				visible = false
				break
			}
		}
		if visible {
			out = append(out, s)
		}
	}
	return out
}
