package test

// tool_exec_facility_gone_test.go —— **执行链没有第二个入口**（2026-11-30 去名）。
//
// # 它钉什么
//
// 曾有 `FacToolExec` 与 `FacDevice` 两个设施名，都由 `device` 模块产出：
//
//	FacDevice    → VirtualDeviceDeriver（按 agentID 派生视图）
//	FacToolExec  → *Executor（无状态执行链）
//
// 的问题不是"名字重复"，而是**第二条执行路径**：`FacToolExec` 拿到的是
// 进程级无状态执行链，它既不知道是哪个实例、也拿不到该实例的插件表 ⇒
//
//	渲染侧按实例裁了 → 执行侧照跑
//
// 也就是"禁了插件但它的工具调得了"（本轮实测缺陷）。
//
// 现在执行入口只有 `DeviceFace.Execute`（面是按 agentID 算定的）。
// 本判据钉住三件事：
//
//	① `FacToolExec` 常量不许复活（复活即第二条路径回来了）
//	② device 不再 Provides 它
//	③ 基座里没有按名取执行链的入口（`ToolExecOf` 之类）
//
// # 为什么这条必须存在
//
// 去掉一个设施名是"减法"，而减法没有编译错可依托 —— 只要有人图方便
// 再加一个 `Require("tool-exec")`，两条路径就悄悄回来了，而且**能跑通**。
// 那种回归只会在"授权本该拦住却放行"时才被发现，而那正是最难查的形态。

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goneFacility = "FacToolExec"

// TestToolExecFacilityDoesNotComeBack：常量与 Provides 都不许复活。
func TestToolExecFacilityDoesNotComeBack(t *testing.T) {
	// ① kernelapi 里不许再定义它（定义在 = 名字回来了）。
	src := readGoFiles(t, filepath.Join(repoRoot(t), "internal/kernelapi"))
	if strings.Contains(src, goneFacility+" =") {
		t.Fatalf("★ kernelapi 又定义了 %s —— 第二条执行路径回来了\n"+
			"  ⇒ 执行入口只该有 `DeviceFace.Execute`（面按 agentID 算定，\n"+
			"    才能判'这个插件在本实例可见吗'）。", goneFacility)
	}

	// ② device 不许 Provides 它（提供在 = 有人能按名取到全局执行链）。
	dev := readGoFiles(t, filepath.Join(repoRoot(t), "internal/kernelmod/device"))
	if strings.Contains(dev, "FacToolExec") {
		t.Fatalf("★ device 又提到 %s —— 它不该被产出也不该被消费\n"+
			"  （执行是 device 的能力，入口是 DeviceFace.Execute）", goneFacility)
	}
}

// TestAgentHasNoByNameToolExecLookup：基座不许有"按设施名取执行链"的入口。
//
// ★ 这是最关键的一条：只要存在 `ToolExecOf()` 这样的静态取用口，
//
//	就必然有人拿它绕开实例面 —— 它不接收 agentID，结构上无法裁剪。
func TestAgentHasNoByNameToolExecLookup(t *testing.T) {
	dir := filepath.Join(repoRoot(t), "internal/agent/agent")
	fset := token.NewFileSet()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir %s: %v", dir, err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") ||
			strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", e.Name(), err)
		}
		// 找顶层函数 ToolExecOf 之类的名字（按名取全局执行链的形态）。
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			name := fn.Name.Name
			if strings.HasPrefix(name, "ToolExec") {
				t.Fatalf("★ 基座又有了顶层函数 %s（%s）—— 按名取全局执行链的口子\n"+
					"  ⇒ 它不接收 agentID，结构上无法按实例裁插件/通道授权。\n"+
					"    执行只该走 `DeviceFace.Execute`（每实例一份面）。", name, e.Name())
			}
		}
	}
}

// TestBatchExecutionGoesThroughFace：批执行必须经面（源码级事实）。
//
// ★ 判法：`RunToolBatch` 的体内必须出现 `DeviceFaceOf()` 与 `.Execute(`。
//
//	只断言"能执行"是不够的 —— 走全局执行链同样能执行（那正是被删的形态）。
func TestBatchExecutionGoesThroughFace(t *testing.T) {
	path := filepath.Join(repoRoot(t), "internal/agent/agent", "toolbatch.go")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile %s: %v", path, err)
	}
	s := string(data)
	for _, want := range []string{"DeviceFaceOf()", ".Execute("} {
		if !strings.Contains(s, want) {
			t.Fatalf("★ RunToolBatch 里没有 %q —— 批执行没走本实例的面\n"+
				"  ⇒ 要么是死代码，要么绕过了实例插件门禁", want)
		}
	}
}

// readGoFiles 把某目录下全部非测试 .go 的原文拼起来。
func readGoFiles(t *testing.T, dir string) string {
	t.Helper()
	if dir == "" {
		t.Fatalf("目录不存在")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir %s: %v", dir, err)
	}
	var b strings.Builder
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") ||
			strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		b.Write(data)
	}
	return b.String()
}
