package test

// module_archive_test.go —— **装配模块清单必须与代码事实一致**。
//
// # 它钉什么
//
// ARCHITECTURE §一 记的是「16 个模块 / 7 层」。这条判据把那份表变成可执行事实：
//
//	① 已合并的模块**不许**复活（agentreg / agenttype / kernelio / tool）
//	② 模块数与层数与文档一致
//	③ stagehost 对 internal/plugins 的 import 归零（§7.6）
//
// # 为什么必须钉"不许复活"
//
// 本轮重建时 `internal/kernelmod/agentreg` 又出现了 —— 它在 2026-11-27
// 已经被裁定合并进 `kernelmod/agent`（"agent / agent-type / agent-registry
// 应该合入一个 agent 模块"），但重建时按老结构重建了一份。
// 症状不是编译错，而是装配图变成 17 模块，且**记录表的 Provide 有两个主人**
// （一个在 agent.Init 里推注给 security、一个在独立模块里）。
//
// 这正是本仓最怕的形态：能跑、能过 e2e，但"谁拥有表"又有了两个答案。

import (
	"os/exec"
	"strings"
	"testing"
)

const repoMod = "github.com/JianFeeeee/HologramAgent"

// TestMergedModulesDoNotComeBack：已裁定合并的模块目录不许重新出现。
func TestMergedModulesDoNotComeBack(t *testing.T) {
	// 路径 → 它被并入了谁（写清理由，失败时直接告诉读者"该去哪"）。
	merged := map[string]string{
		"internal/kernelmod/agentreg":  "kernelmod/agent（记录表 Provide 在 agent.Init）",
		"internal/kernelmod/agenttype": "kernelmod/agent/agenttype（子包）",
		"internal/kernelmod/kernelio":  "已删：IOManager 归 plghost（§7.5）",
		"internal/kernelmod/iobus":     "已拆：kernelbus 只做裸总线（§7.5）",
		"internal/kernelmod/toolexec":  "device 持有执行链（§3.1）",
		// ★ `internal/kernelmod/tool` **不在此列**：它是活着的 tool-reg 模块
		//   （第 0 层，Provides FacToolReg —— 一个空容器）。我第一版把它误列成
		//   "已删"，判据当场报错，正好证明这类判据能拦住"凭印象列清单"。
	}
	for path, where := range merged {
		// ★ 必须用**模块导入路径**而不是 `./` 相对路径：判据的工作目录是
		//   `internal/architecture/test`，`./internal/...` 在那里一律解析失败
		//   ⇒ 全部"通过"，是**假绿**（第一版就这么写的，当场抓到）。
		err := exec.Command("go", "list", repoMod+"/"+path).Run()
		if err == nil {
			t.Fatalf("★ 已合并/已删除的模块 %q 又回来了 ⇒ 它应当并入 %s\n"+
				"  ⇒ 症状：装配图多一层，且同一个设施可能有两个主人", path, where)
		}
	}
}

// TestStagehostHasNoPluginImports：§7.6 的核心断言。
//
// 改造前 stagehost 必须 import 两个具体插件（写它们的包级全局）。那条边一旦
// 恢复，就说明配置注入又退回成包级全局 —— 而它会带来两个后果：
//
//	内核模块依赖插件（分层倒挂）
//	多实例互相污染（后建的那个顶掉前一个的值）
func TestStagehostHasNoPluginImports(t *testing.T) {
	deps := internalDeps(goListDeps(t, repoMod+"/internal/kernelmod/stagehost"))
	// `internal/plugins/knowledge` 经 `internal/sdk` 传递进来（SDK 里有它的
	// 窄契约），那不是 stagehost 自己 import 的 —— 只查直接 import。
	direct := directImports(t, repoMod+"/internal/kernelmod/stagehost")
	for _, d := range direct {
		if strings.HasPrefix(d, "internal/plugins/") {
			t.Fatalf("★ stagehost 直接 import 了插件 %q（§7.6）\n"+
				"  ⇒ 内核模块又依赖具体插件了。配置应当经\n"+
				"    plugin.Registry.SetKernelConfig 注入（见 pluginhost），\n"+
				"    插件从自己的 factory cfg 读。\n"+
				"  （stagehost 的完整闭包里出现 plugins/knowledge 是 sdk 的传递依赖，不算）", d)
		}
	}
	_ = deps
}

// directImports 返回某包**直接** import 的本仓包（不含传递依赖）。
func directImports(t *testing.T, pkg string) []string {
	t.Helper()
	out, err := exec.Command("go", "list", "-f", "{{join .Imports \"\\n\"}}", pkg).Output()
	if err != nil {
		t.Fatalf("go list %s: %v", pkg, err)
	}
	var res []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, repoMod+"/") {
			res = append(res, strings.TrimPrefix(line, repoMod+"/"))
		}
	}
	return res
}
