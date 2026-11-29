package test

// kernelcfg_injection_test.go —— **§7.6 的注入链必须只有一条**。
//
// # 它钉什么
//
// 改造前：`stagehost.Init` 直接写两个插件的**包级全局**：
//
//	cli.DefaultSocket = ks.CLISocket
//	webui.SetListenOverride(resolveWebUIOverride(...))
//
// 现在：`pluginhost.Init` 调 `pluginReg.SetKernelConfig(...)`，插件从
// factory cfg 读。两条边的守卫：
//
//	① 包级全局**不许复活**（`cli.DefaultSocket` / `webui.SetListenOverride`）
//	② 注入点必须在 pluginhost（不是 stagehost，也不是 main）
//
// # 为什么 ① 必须用编译器事实而不是读源码
//
// "全局变量还存在但没人用"是**可编译**的，读源码只能看到它还在。
// 所以判据用 `go doc`/`go list` 之外的手段：检查**符号能否被外部引用**。
// 具体做法：`go doc` 包级标识符清单 —— 被删掉的标识符不会再出现在清单里。
//
// ★ 第一版想用 `go build` 一个引用了它的临时文件来判"能不能引用"，
//   那要写盘 + 起编译器，在判据里太重。用 `go doc` 等价且快。

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoPluginPackageGlobals：两个被删掉的包级全局不许复活。
//
// 症状（若复活）：内核模块必须 import 插件才能写它们 ⇒ 分层倒挂；
// 且多实例下后写者顶掉前写者（互相污染）。
func TestNoPluginPackageGlobals(t *testing.T) {
	// 包 → 已被删除的导出标识符。
	gone := map[string]string{
		"internal/plugins/cli":   "DefaultSocket",
		"internal/plugins/webui": "SetListenOverride",
	}
	for pkg, sym := range gone {
		out, err := exec.Command("go", "doc", repoMod+"/"+pkg).Output()
		if err != nil {
			t.Fatalf("go doc %s: %v", pkg, err)
		}
		// go doc 的包级清单里出现 `func SetListenOverride(` 或 `var DefaultSocket`
		// 就说明标识符回来了。
		if strings.Contains(string(out), sym+"(") || strings.Contains(string(out), "var "+sym) {
			t.Fatalf("★ 包级全局 %s.%s 复活了（§7.6）\n"+
				"  ⇒ 内核模块要写它就得 import 这个插件（分层倒挂），\n"+
				"    且多实例会互相污染。配置应当经\n"+
				"    plugin.Registry.SetKernelConfig 注入、由插件从 factory cfg 读。", pkg, sym)
		}
	}
}

// TestKernelConfigInjectedByPluginHost：注入点必须在 plghost 的创建者那里。
//
// ★ 为什么是**静态**判据而不是行为判据：真验需要整个 kstate 装配
//
//	（config + llm + stage-host …），那是 e2e 的活。这里只钉"注入这件事
//	有且只有一个位置"，防止它悄悄裂成两处（两处各注一部分 = 谁覆盖谁说不清）。
func TestKernelConfigInjectedByPluginHost(t *testing.T) {
	// 允许调用 SetKernelConfig 的包（只有 plghost 的创建者）。
	const owner = "internal/kernelmod/pluginhost"

	hits := countCalls(t, owner, "SetKernelConfig")
	if hits == 0 {
		t.Fatalf("★ %s 没有调用 SetKernelConfig —— 内核配置注入链断了（§7.6）\n"+
			"  ⇒ CLI --cli-socket 与 --webui 会退回死配置状态（历史缺陷）", owner)
	}

	// 其他内核模块**不许**也调它（裂成两处就说不清谁覆盖谁）。
	for _, pkg := range []string{
		"internal/kernelmod/stagehost",
		"internal/kernelmod/device",
		"internal/kernelmod/agent",
	} {
		if n := countCalls(t, pkg, "SetKernelConfig"); n != 0 {
			t.Fatalf("★ %s 也在调 SetKernelConfig —— 注入点裂成两处了\n"+
				"  ⇒ 谁覆盖谁说不清。注入只该在 %s（plghost 的创建者）。", pkg, owner)
		}
	}
}

// countCalls 数某包里**真实的调用表达式**个数（不含注释与字符串）。
//
// ★ 为什么必须走 AST：第一版用 grep 数文本，结果把
//
//	stagehost 里那句**历史注释**（"改造前这里是 cli.DefaultSocket = …"）
//	算成了一次调用 ⇒ 判据假红。文本判据分不清"提到"和"调用"，
//	这正是本仓反复踩的"用 grep 得到片段当事实"的形态。
func countCalls(t *testing.T, pkg, fn string) int {
	t.Helper()
	out, err := exec.Command("go", "list", "-f", "{{.Dir}}", repoMod+"/"+pkg).Output()
	if err != nil {
		t.Fatalf("go list %s: %v", pkg, err)
	}
	dir := strings.TrimSpace(string(out))
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir %s: %v", dir, err)
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") ||
			strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", e.Name(), err)
		}
		ast.Inspect(f, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			// 形如 x.SetKernelConfig(...) / pkg.SetKernelConfig(...)
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == fn {
				n++
			}
			return true
		})
	}
	return n
}
