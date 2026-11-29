package mainagent

// promptsection_visibility_test.go —— **渲染面按实例插件表裁剪插件段**（§7.2）。
//
// # 它钉什么
//
// skillmgr 把技能索引**按来源分段**声明（`SourcePlugins`），而内核渲染
// 系统提示词时必须按**本实例**的插件表剔除不可见来源的段。
//
// 若这一步不存在：
//
//	禁了 cli ⇒ cli 的 skill 不出现在 skill_list（工具侧裁了）
//	         ⇒ 但**提示词里还在**（渲染侧没裁）
//	         ⇒ 模型看到"用 skill_info 读 cli-tools"，调了却报"不存在"
//
// 这正是本仓最典型的"机制存在、接线没生效"：过滤写了，但没人验证它生效。
//
// # 为什么判据在这里（而不是只测 skillmgr）
//
// 裁剪发生在**渲染方**（本类型），不在声明方。只测 skillmgr 只能证明
// "段声明对了"，证明不了"渲染时真的剔了"。
//
// # 为什么可测
//
// `sectionVisibleForInstance` 是纯判定（输入段 + 本实例插件视图 ⇒ 保留/剔除），
// 用真实的 `PluginVisibleGate` 实现即可观察结果，不需要造内核。

import (
	"testing"

	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi/model"
)

// fakeVisibility 是一个**窄**的 PluginVisibleGate（唯一方法的实现）。
//
// 用真实接口形状而不是 mock 框架：内核只依赖这一个方法，判据也只钉它。
type fakeVisibility struct{ hidden map[string]bool }

func (f fakeVisibility) Visible(name string) bool { return !f.hidden[name] }

// 编译期钉住：本判据用的就是内核那个窄契约本身。
var _ kernelapi.PluginVisibleGate = fakeVisibility{}

// TestSectionHiddenWhenSourcePluginInvisible：§7.2 渲染侧的主验收。
func TestSectionHiddenWhenSourcePluginInvisible(t *testing.T) {
	gate := fakeVisibility{hidden: map[string]bool{"cli": true}}

	cliSection := model.PromptSection{
		Section:       "skillmgr.skills.cli",
		Owner:         "skillmgr",
		Content:       "cli-tools v1 - cli 的用法",
		SourcePlugins: []string{"cli"},
	}
	if len(mergePluginSections([]model.PromptSection{cliSection}, gate)) != 0 {
		t.Fatal("★ 禁了 cli，它的技能段仍进渲染 —— " +
			"模型会看到 cli 的 skill 说明，调 skill_info 却报\"不存在\"" +
			"（§7.2 的渲染侧缺口）")
	}

	// 对照组：可见的来源必须保留（不能因为裁一个就把别的也裁掉）。
	seqSection := model.PromptSection{
		Section:       "skillmgr.skills.seq",
		Owner:         "skillmgr",
		Content:       "seq-tools v1 - seq 的用法",
		SourcePlugins: []string{"seq"},
	}
	if len(mergePluginSections([]model.PromptSection{seqSection}, gate)) != 1 {
		t.Fatal("★ 可见来源的段被误裁 —— 禁一个插件会连带别的插件的说明一起消失")
	}
}

// TestSectionWithoutSourcesAlwaysRendered：无来源声明的段不受裁剪。
//
// 内核自身说明、声明者自己的说明、用户直接放的 skill —— 都不属于任何插件。
func TestSectionWithoutSourcesAlwaysRendered(t *testing.T) {
	gate := fakeVisibility{hidden: map[string]bool{"cli": true}}

	kernelSection := model.PromptSection{
		Section: "kernel.base",
		Owner:   "kernel",
		Content: "You are HologramAgent.",
	}
	if len(mergePluginSections([]model.PromptSection{kernelSection}, gate)) != 1 {
		t.Fatal("★ 无来源声明的段被裁掉了 —— 内核自身说明会整块消失")
	}

	unownedSkill := model.PromptSection{
		Section: "skillmgr.skills",
		Owner:   "skillmgr",
		Content: "my-own v1 - 用户自己的流程",
	}
	if len(mergePluginSections([]model.PromptSection{unownedSkill}, gate)) != 1 {
		t.Fatal("★ 无归属（用户直接放的）skill 段被裁掉了")
	}
}

// TestSectionHiddenWhenAnySourceInvisible：一段含多个来源时，任一不可见即剔除。
//
// ★ 语义选择（刻意的）：段是**最小可裁单位**，混合来源的段无法部分保留
// （内核不解析插件文本格式）。所以声明者必须每段只讲一个来源 ——
// skillmgr 就是这么做的（`TestSkillIndexSplitsBySourcePlugin` 钉它）。
func TestSectionHiddenWhenAnySourceInvisible(t *testing.T) {
	gate := fakeVisibility{hidden: map[string]bool{"cli": true}}

	mixed := model.PromptSection{
		Section:       "skillmgr.skills.mixed",
		Owner:         "skillmgr",
		Content:       "cli 与 seq 的说明混在一段",
		SourcePlugins: []string{"cli", "seq"},
	}
	if len(mergePluginSections([]model.PromptSection{mixed}, gate)) != 0 {
		t.Fatal("★ 混合来源的段里含不可见来源，却仍被渲染 —— " +
			"泄露了被禁插件的能力说明")
	}
}

// TestSectionDroppedWhenGateMissing：插件视图存在但不回答可见性 ⇒ 保守剔除。
//
// ★ 这是**装配缺陷**的形态（插件面在、但实现没有 Visible 方法）。
// 选择保守剔除而不是放行：放行的后果正是本轮要消灭的缺口
// （"禁了插件但它的说明还在"）。宁可少一段说明（可观测），
// 也不能让被禁插件的能力说明继续出现在模型面前。
func TestSectionDroppedWhenGateMissing(t *testing.T) {
	// 无来源的段在 nil 闸门下仍要保留（不算装配缺陷）。
	if len(mergePluginSections([]model.PromptSection{{Section: "x.y", Owner: "x", Content: "c"}}, nil)) != 1 {
		t.Fatal("★ 无来源的段在未装配闸门时被裁掉了")
	}

	sec := model.PromptSection{
		Section:       "skillmgr.skills.cli",
		Owner:         "skillmgr",
		Content:       "cli 的用法",
		SourcePlugins: []string{"cli"},
	}
	if len(mergePluginSections([]model.PromptSection{sec}, nil)) != 0 {
		t.Fatal("★ 插件视图不回答可见性时放行了 —— " +
			"这是\"装配缺陷静默降级成不裁剪\"的形态")
	}
}
