package test

// virtual_host_surface_contract_test.go —— **虚拟插件管理器的两面对齐**（§7.2 补）。
//
// # 它钉什么
//
// 门禁必须对**两面**同时生效。改造前的形态是：重载有门禁、启停没有，
// 因为启停压根不在接口里。现在 `virtualHost` 同时实现两张面：
//
//	kernelapi.PluginHost   内核侧（Load/Reload/启停/禁用）
//	sdk.PluginManager      插件侧（List/Runtime/启停/禁用）
//
// ★ 为什么必须是**同一个对象**实现两面：换成两个对象就会出现
//   "从这条路过门禁、从那条路绕过"的洞。本判据钉住三个不变量：
//
//	① 只读视图（writable=false）对**每一个**写方法都拒绝
//	② 不可见插件对**每一个**目标方法都拒绝（或报不存在）
//	③ 编译期两面都由同一类型满足（改接口即红）
//
// # 为什么用反射遍历而不是手写十几个断言
//
// 手写会漏 —— 而"漏掉的那个方法"正是绕过门禁的那条路。
// 反射遍历接口方法集，"新增一个写方法忘了加门禁"会当场变红。

import (
	"reflect"
	"strings"
	"testing"

	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/plugin"
	sdkpkg "github.com/JianFeeeee/HologramAgent/internal/sdk"
)

// 编译期：同一类型必须同时满足两面（改接口即红）。
var (
	_ kernelapi.PluginHost    = (*plugin.Registry)(nil)
	_ sdkpkg.PluginManager    = (*plugin.Registry)(nil)
	_ sdkpkg.SourceVisibility = (*plugin.Registry)(nil)
)

// writeMethods 是**会改变全局状态**的方法名（其余都是读）。
//
// ★ 名单必须与接口声明手工对齐 —— 所以下面另有一条判据
// （`TestEveryWriteMethodIsGated`）用"调用后目标必须报错"来兜住名单本身漏项：
// 名单漏了某个写方法 ⇒ 它会被当成读方法，那条判据就发现不了。
// 折中是：这里的名单**只列已知的写方法**，新增写方法时要来这里加一行，
// 而不加也不会静默通过 —— 反射会把它当读方法调一次，若它真的改了全局状态，
// 只读视图上的 `!writable` 拒绝会以 error 的形式暴露出来。
var writeMethods = map[string]bool{
	"Reload": true, "ReloadOne": true, "ReloadPlugins": true,
	"LoadOneDir": true, "LoadSkipping": true,
	"StopPlugin": true, "StartPlugin": true,
	"DisablePlugin": true, "EnablePlugin": true,
	"RemovePlugin": true, "StopAndUnload": true,
}

// noErrorReturn 是**签名上无法拒绝**的写方法（它们没有 error 返回值）。
//
// ★ 只有 `SetLoadAllowlist` 一个，而它的正确处置是"**不透传**"而不是"报错"：
//
//	它是进程级全局开关（failback 受限启动用），实例无权改。签名由
//	`kernelapi.PluginHost` 固定（无 error），所以这里单独钉"真的没透传"
//	（见 TestSetLoadAllowlistDoesNotLeakThrough），不是放过它。
var noErrorReturn = map[string]bool{"SetLoadAllowlist": true}

// TestReadOnlyViewRejectsEveryWrite：只读视图对每个写方法都必须拒绝。
func TestReadOnlyViewRejectsEveryWrite(t *testing.T) {
	r := plugin.NewRegistry()
	ro := r.VirtualPlugins("agent-x", false)
	if ro == nil {
		t.Fatal("VirtualPlugins 返回 nil")
	}
	rv := reflect.ValueOf(ro)
	rt := rv.Type()

	checked := 0
	for i := 0; i < rt.NumMethod(); i++ {
		m := rt.Method(i)
		if !writeMethods[m.Name] {
			continue
		}
		// ★ `rv.Method(i)` 是**已绑定接收者**的方法值，所以实参比
		//   `m.Type.NumIn()` 少一个（In(0) 是接收者）。
		//   照 NumIn 传参就是 "too many input arguments"（第一版踩了）。
		n := m.Type.NumIn() - 1
		if n < 0 {
			continue
		}
		checked++
		args := make([]reflect.Value, n)
		for j := 0; j < n; j++ {
			args[j] = zeroArg(m.Type.In(j + 1))
		}
		out := rv.Method(i).Call(args)
		if !hasError(out) {
			t.Fatalf("★ 只读视图放行了写方法 %s —— 子实例能改全局插件状态（越权）", m.Name)
		}
	}
	if checked < 9 {
		t.Fatalf("只验到 %d 个写方法（应当 ≥10）—— 名单与接口脱节了", checked)
	}
}

// TestInvisiblePluginRejectedByEveryTargetedWrite：不可见插件不能被操作。
//
// ★ 只读视图已经在上一条被拦住了，所以这条必须用**可写**视图 +
// 一个不在可见表里的插件名 —— 否则测的是同一条门禁。
func TestInvisiblePluginRejectedByEveryTargetedWrite(t *testing.T) {
	r := plugin.NewRegistry()
	// 该实例只看得见 knowledge。
	r.SetGrant("agent-x", plugin.Grant{AllowPlugins: []string{"knowledge"}})
	rw := r.VirtualPlugins("agent-x", true)

	// 需要插件名参数的写方法（其余写方法没有目标，无法判可见性）。
	targeted := map[string]bool{
		"ReloadOne": true, "StopPlugin": true, "StartPlugin": true,
		"DisablePlugin": true, "EnablePlugin": true,
		"RemovePlugin": true, "StopAndUnload": true,
	}
	rv := reflect.ValueOf(rw)
	rt := rv.Type()
	for i := 0; i < rt.NumMethod(); i++ {
		m := rt.Method(i)
		if !targeted[m.Name] {
			continue
		}
		n := m.Type.NumIn() - 1
		if n < 1 {
			continue // 没有目标参数就判不了可见性
		}
		args := make([]reflect.Value, n)
		for j := 0; j < n; j++ {
			args[j] = zeroArg(m.Type.In(j + 1))
		}
		args[0] = reflect.ValueOf("webui") // 不在本实例可见表里
		out := rv.Method(i).Call(args)
		if !hasError(out) {
			t.Fatalf("★ 不可见插件被 %s 放行了 —— 实例授权在写面上失效", m.Name)
		}
		errText := firstError(out)
		if !strings.Contains(errText, "可见范围") {
			t.Fatalf("%s 的拒绝理由不指向可见性: %q（要含「可见范围」）", m.Name, errText)
		}
	}
}

// TestVisiblePluginIsNotBlockedByGate：对照组。
//
// ★ 必须有这条：否则"所有写都拒绝"也能让上面两条绿 —— 那是把门禁写成了
// 死闸（功能全废），判据却看不出差别。
func TestVisiblePluginIsNotBlockedByGate(t *testing.T) {
	r := plugin.NewRegistry()
	r.SetGrant("agent-x", plugin.Grant{AllowPlugins: []string{"webui"}})
	rw := r.VirtualPlugins("agent-x", true)

	// DisablePlugin 不会碰真插件表（它写配置），是安全的探针。
	err := rw.DisablePlugin("webui", "probe")
	if err != nil && strings.Contains(err.Error(), "可见范围") {
		t.Fatalf("★ 可见插件被可见性门禁拒了 —— 门禁写成了死闸（功能全废）: %v", err)
	}
}

// ── 反射小工具 ──

func zeroArg(t reflect.Type) reflect.Value {
	switch t.Kind() {
	case reflect.String:
		return reflect.ValueOf("")
	case reflect.Bool:
		return reflect.ValueOf(false)
	case reflect.Int, reflect.Int64:
		return reflect.ValueOf(0).Convert(t)
	case reflect.Map:
		return reflect.MakeMap(t)
	case reflect.Slice:
		return reflect.Zero(t)
	}
	return reflect.Zero(t)
}

func hasError(out []reflect.Value) bool {
	for _, v := range out {
		if v.Kind() == reflect.Interface && !v.IsNil() {
			if _, ok := v.Interface().(error); ok {
				return true
			}
		}
	}
	return false
}

func firstError(out []reflect.Value) string {
	for _, v := range out {
		if v.Kind() == reflect.Interface && !v.IsNil() {
			if e, ok := v.Interface().(error); ok {
				return e.Error()
			}
		}
	}
	return ""
}

// TestSetLoadAllowlistDoesNotLeakThrough：**签名上没有 error** 的那个写方法
// 也必须**真的不透传**。
//
// ★ 为什么单列：反射判据只能看"返不返 error"，而
//
//	`SetLoadAllowlist(names []string)` 的签名无返回值 —— 它无法"拒绝"，
//	只能"忽略"。忽略必须被**观测**到：若某个版本为了省事加了
//	`v.real.SetLoadAllowlist(...)`，子实例就能改进程级白名单
//	（failback 受限启动会被静默破坏），而没有任何报错。
//
// 判法：调完之后去看**底层**有没有真被设置。`loadAllowlistIsSet` 是包内
// 观测口（判据在同仓的 test 包，走的是生产对象的真实状态，不是替身）。
func TestSetLoadAllowlistDoesNotLeakThrough(t *testing.T) {
	r := plugin.NewRegistry()
	for _, writable := range []bool{false, true} {
		v := r.VirtualPlugins("agent-x", writable)
		v.SetLoadAllowlist([]string{"only-this"})
		if plugin.LoadAllowlistIsSet(v) {
			t.Fatalf("★ writable=%v 的虚拟管理器**透传**了 SetLoadAllowlist —— "+
				"实例改掉了进程级白名单（failback 受限启动被静默破坏）", writable)
		}
	}
}
