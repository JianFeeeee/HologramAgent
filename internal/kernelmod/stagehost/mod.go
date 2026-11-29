// Package stagehost 是 stage-host 模块：**阶段管道** + 插件注册表 + SDK 接线。
//
// ## 工具登记不在这里（2026-11-25 拆分）
//
// 用户裁定：「tool 应该是一个独立的模块，与 stagehost 在内核通过 kstate 协作」。
// 工具登记簿（名字/schema/handler）已搬到 `kernelmod/tool`（`FacToolReg`）；
// 本模块只保留阶段管道。两者在**本模块的 Init 里接线**：插件注册回调
// 分别把这些东西送到各自的家。
//
// ## 依赖
//
// 收 iom/evBus/providerMgr —— **记忆不再由内核分发**（归主 agent 自己装配）
// ⇒ 声明 kernel-io / memory / textmem / docmem / knowledge / llm。
//
// ★ 顺序上它在 llm 之后（providerMgr 是它的参数）—— 这不是"刻意安排"，
// 而是签名直接推出来的。
package stagehost

import (
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"

	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
	"github.com/JianFeeeee/HologramAgent/internal/promptsec"
)

// Module 提供阶段管道与插件注册表。
type Module struct{}

func (Module) Name() string { return "stage-host" }
func (Module) Requires() []string {
	// ★ `FacKernelIO` 已从依赖里删除（§7.5）：plghost 搬走后本模块不再碰 IO
	//   —— 那一条是历史残留（"只为了 pluginReg.SetIOManager"）。
	//   留着它会让本模块平白依赖一个自己用不到的设施，并把装配顺序钉死。
	return []string{kernelmod.FacLLM}
}
func (Module) Provides() []string { return []string{kernelmod.FacStageHost} }

func (Module) Init(ks *kstate.State) error {
	// 依赖的产物从挂载点取（编译期只认 kernelapi 的接口/具名设施，不 import 实现）：
	// 这里的断言是**装配契约**——缺了就响亮失败，不许静默降级。
	stageHost := kit.NewStageHost()
	// 插件声明式系统提示词段的注册表：本模块产出，挂到内核挂载点。
	//
	// ★ 不往下传参：读方（agent 模块、SDK）自己去 ks 取 ——
	// 与 StageHost / PluginRegistry 完全同型。往构造点传指针会让
	// "记得接这一根线"成为每种 agent 类型的义务（那正是之前的老毛病）。
	promptSections := promptsec.NewRegistry()
	ks.Provide(kernelapi.FacPromptSections, promptSections)

	// ★ plghost（`plugin.Registry`）**不在这里创建**（用户裁定 2026-11-27）。
	//
	// 它归 `kernelmod/pluginhost` —— 那是**专管插件**的模块，扫目录、排调度、
	// 拉起插件都在那儿。此前它被本模块顺手创建并注入 11 个依赖，
	// 于是"谁管插件"的答案有两个，而本模块的 `Requires` 里也多了它用不到的
	// `FacKernelIO`（只为了 `pluginReg.SetIOManager`）。
	//
	// 依赖方向因此变成：pluginhost（创建 plghost）← stagehost（只做阶段管道）。
	// 若将来 pluginhost 需要 StageHost，它已经声明了 `FacStageHost`。

	ks.Provide(kernelapi.FacStageHost, stageHost)

	// ★ 插件读的配置**不在这里写**（§7.6）。
	//
	// 改造前这两行是：
	//
	//	cli.DefaultSocket = ks.CLISocket
	//	webui.SetListenOverride(resolveWebUIOverride(ks.CfgReg, ks.HTTPAddr))
	//
	// 它们的代价：本模块必须 import 两个具体插件 ⇒ **内核模块依赖插件**
	// （分层倒挂），而且多实例下包级全局必然串味。
	//
	// 现在由 `kernelmod/pluginhost` 装配期注入
	// （`plugin.Registry.SetKernelConfig`），插件从自己的 factory cfg 读。
	// 内核模块对 `internal/plugins/` 的 import 归零。
	return nil
}

func init() { kernelmod.Register(Module{}) }
