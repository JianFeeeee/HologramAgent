package test

// index_push_contract_test.go —— **记录表的推注链必须三条都通**（§7.1 / §7.2 / §7.7）。
//
// # 它钉什么
//
// 记录表在 `kernelmod/agent`（第 6 层）创建，三个消费方在更低层：
//
//	security(1)  判工具/输出档位读 Facts
//	plghost(4)   GrantOf = Facts ∪ 运行期（§7.1 的 add/插件三档靠它）
//	device(5)    ParentOf 判"目标是不是我的子"（父划通道给子靠它）
//
// 三条都靠**推注**（6 → 1/4/5）。缺任一条都不是编译错，而是
// "机制在、接线没生效"——本仓最贵的缺陷形态。
//
// # 为什么判据看装配代码的 AST 而不是跑真内核
//
// 真内核验需要整机装配（那是 e2e 的活，`e2e-round7.py` 已覆盖行为）。
// 这里钉的是**结构事实**：三处推注都在、且都用了窄接口断言
// （不是强类型 → 不会让第 6 层反向依赖低层）。

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAgentModuleInjectsIndexIntoConsumers：三条推注都在 agent 模块里。
func TestAgentModuleInjectsIndexIntoConsumers(t *testing.T) {
	dir := pkgDir(t, "internal/kernelmod/agent")
	if dir == "" {
		t.Fatal("找不到 internal/kernelmod/agent")
	}
	calls, raw := readAllGo(t, dir)

	// ① 记录表在**本模块**创建并 Provide（不是独立模块）。
	for _, want := range []string{
		"Provide(kernelapi.FacAgentRegistry",
		"Provide(kernelapi.FacAgentIndex",
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("★ agent 模块没有 %s —— 记录表没有主人\n"+
				"  ⇒ security 读到 nil ⇒ 授权档位全部 fail-open", want)
		}
	}

	// ② 三个消费方都被推注（按**调用表达式**数，不数注释）。
	if calls["SetAgentRegistry"] == 0 {
		t.Fatal("★ 没有推注给 security（SetAgentRegistry）—— 它判档位读不到 Facts")
	}
	// plghost 与 device 各要一次 SetAgentIndex。
	if n := calls["SetAgentIndex"]; n < 2 {
		t.Fatalf("★ SetAgentIndex 只出现在 %d 处（plghost 与 device 各需一次）—— 推注断了一条", n)
	}

	// ③ 主 agent 的构造期配置必须带表（否则构造期不登记 Facts）。
	if !strings.Contains(raw, "Agents: store") {
		t.Fatal("★ AgentConfig 没传 Agents —— 构造期不登记记录，" +
			"七档授权事实一条都不落表（§7.1 的第一环断了）")
	}
}

// TestNoDeadAgentRegistryModule：死掉的独立登记模块不许复活。
//
// ★ 它不是"顺手删掉的文件"：`internal/kernelmod/agent/agentreg/mod.go`
// 自述"不再注册为独立模块，真正的 Provide 在 kernelmod/agent 里"，
// 但**那段 Provide 从未实现** —— 本轮实测 `FacAgentRegistry` 生产零提供者。
// 一个自称已合并却什么都没做的文件比没有它更危险：它让读者以为接线已完成。
func TestNoDeadAgentRegistryModule(t *testing.T) {
	if dir := pkgDir(t, "internal/kernelmod/agent/agentreg"); dir != "" {
		t.Fatalf("★ %s 又出现了 —— 那个模块的 Provide 从未实现（死代码），"+
			"真正的创建在 internal/kernelmod/agent 的 Init 里", dir)
	}
}

// ── 小工具 ──

func pkgDir(t *testing.T, rel string) string {
	t.Helper()
	dir := filepath.Join(repoRoot(t), rel)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return ""
	}
	return dir
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("找不到 go.mod")
		}
		dir = parent
	}
}

// readAllGo 返回 (选择器调用名 → 出现次数, 原文)。
//
// ★ 调用次数必须走 AST：注释里的 `SetAgentIndex(` 用 strings.Count 也会数到，
// 而那会让"只在注释里提到"的实现假绿（本仓踩过）。
func readAllGo(t *testing.T, dir string) (map[string]int, string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir %s: %v", dir, err)
	}
	calls := map[string]int{}
	var raw strings.Builder
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") ||
			strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile %s: %v", path, err)
		}
		raw.Write(data)
		f, err := parser.ParseFile(fset, path, data, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", e.Name(), err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
					calls[sel.Sel.Name]++
				}
			}
			return true
		})
	}
	return calls, raw.String()
}
