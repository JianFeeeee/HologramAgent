package main

// providecheck.go —— 编译期查账：Module.Provides() 声明的每个设施，
// 必须能在该模块 Init 里找到对应的 ks.Provide(...) 调用。
//
// 这是「机制存在 ≠ 接线生效」的编译期硬门（用户裁定：不写 _test.go）：
// homed-depgraph 在产图时顺带跑一遍，缺一个 ⇒ 退出非零 ⇒ 构建失败。
//
// 用 AST 而非运行期 ks.Has：多模态这类"可空设施"在 provider 为空时
// Provide(nil) 会被 kstate 静默忽略，运行期 Has 会误判；AST 只看源码里
// 有没有写 Provide 调用，不受运行时值影响。

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"

	"github.com/JianFeeeee/HologramAgent/internal/kernelboot"
	"github.com/JianFeeeee/HologramAgent/internal/kernelmod"
)

// provideReport 校验单模块：返回"声明了但 Init 里没 Provide"的设施名（标识符末段）。
func provideReport(m kernelboot.Module) (declaredButNotProvided []string, err error) {
	dir := kernelmod.ModuleDir(m.Name())
	if dir == "" {
		return nil, fmt.Errorf("模块 %q 的源码目录未知（Register 时 runtime.Caller 未记录）", m.Name())
	}
	declared := map[string]bool{}
	for _, p := range m.Provides() {
		declared[p] = true
	}
	if len(declared) == 0 {
		return nil, nil
	}
	// 扫该目录下所有 .go（非 _test），找出 Init 里所有 Provide 调用的第一参标识符末段。
	provided := map[string]bool{}    // 标识符末段
	providedVal := map[string]bool{} // 无法静态求值时用：整体文本指纹（保守）
	fset := token.NewFileSet()
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, perr := parser.ParseFile(fset, f, nil, 0)
		if perr != nil {
			return nil, perr
		}
		ast.Inspect(af, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Provide" {
				return true
			}
			if len(call.Args) == 0 {
				return true
			}
			// 第一参可能是 pkg.Const 或 "string"
			switch a := call.Args[0].(type) {
			case *ast.SelectorExpr:
				provided[a.Sel.Name] = true
			case *ast.BasicLit:
				providedVal[strings.Trim(a.Value, `"`)] = true
			}
			return true
		})
	}
	// 声明的设施名（值）→ 需要有对应的 Provide：
	// 我们不能把 declared 的值直接和 provided 的标识符名比（值 "config" vs 名 FacConfig）。
	// ⇒ 收集 Provides() 返回值的**标识符末段**：从 Provides 方法源码解析。
	declaredIdents, err := declaredIdentNames(dir, fset)
	if err != nil {
		return nil, err
	}
	for _, ident := range declaredIdents {
		if provided[ident] || providedVal[ident] {
			continue
		}
		declaredButNotProvided = append(declaredButNotProvided, ident)
	}
	sort.Strings(declaredButNotProvided)
	return declaredButNotProvided, nil
}

// declaredIdentNames 解析该目录里 Provides() 返回的标识符末段名集合。
func declaredIdentNames(dir string, fset *token.FileSet) ([]string, error) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	seen := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			return nil, err
		}
		ast.Inspect(af, func(n ast.Node) bool {
			fn, ok := n.(*ast.FuncDecl)
			if !ok || fn.Name.Name != "Provides" || fn.Recv == nil {
				return true
			}
			ast.Inspect(fn.Body, func(x ast.Node) bool {
				switch e := x.(type) {
				case *ast.SelectorExpr:
					seen[e.Sel.Name] = true
				case *ast.BasicLit:
					seen[strings.Trim(e.Value, `"`)] = true
				}
				return true
			})
			return false
		})
	}
	var out []string
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out, nil
}

// sdkFacilityValues 从公开 SDK 的 facilities.go 解析所有 Facility* 常量的**字符串值**。
//
// ★ 为什么用 AST 而不是 import：SDK 是独立 module（go.mod replace），
//
//	但 homed-depgraph 只依赖 kernelmod，不直接 import pubsdk；AST 解析
//	源码既避免加依赖，也保证比对的是"插件作者实际看到的字面量"。
func sdkFacilityValues(sdkRoot string) (map[string]string, error) {
	path := filepath.Join(sdkRoot, "sdk", "facilities.go")
	fset := token.NewFileSet()
	af, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	ast.Inspect(af, func(n ast.Node) bool {
		gd, ok := n.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			return true
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok || len(vs.Values) == 0 || len(vs.Names) == 0 {
				continue
			}
			lit, ok := vs.Values[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				continue
			}
			name := vs.Names[0].Name
			if strings.HasPrefix(name, "Facility") {
				out[name] = strings.Trim(lit.Value, `"`)
			}
		}
		return false
	})
	return out, nil
}

// checkSDKFacilities 校验：SDK 每个 Facility 值都有内核模块 Provide。
// 返回"SDK 声明了但内核无人提供"的常量名列表。
func checkSDKFacilities(sdkRoot string, mods []kernelboot.Module) ([]string, error) {
	sdkFacils, err := sdkFacilityValues(sdkRoot)
	if err != nil {
		return nil, err
	}
	provided := map[string]bool{}
	for _, m := range mods {
		for _, p := range m.Provides() {
			provided[p] = true
		}
	}
	var orphan []string
	for name, val := range sdkFacils {
		if !provided[val] {
			orphan = append(orphan, fmt.Sprintf("%s(=%q)", name, val))
		}
	}
	sort.Strings(orphan)
	return orphan, nil
}
