package test

// stage_filter_contract_test.go —— **阶段条目按实例插件表过滤**（plan-new §二）。
//
// # 它钉什么
//
// 用户裁定 2026-11-27：「stagehost 也要像 plghost 一样进行虚拟化改造」。
//
// 这条判据只钉**过滤语义本身**（三档），不钉"基座怎么把视图接上"。
// 后者由 e2e 钉（真内核 + 真插件），因为那需要装配链路。
//
// 三档（plan-new §二）：
//
//	条目 plugin = ""  ⇒ 内核自身注册，**不受任何实例授权收窄**，恒跑
//	条目 plugin = P   ⇒ P ∈ 该实例插件表 ⇒ 跑
//	条目 plugin = P   ⇒ P ∉ 该实例插件表 ⇒ **不跑**（这就是"禁用插件后钩子不触发"）
//
// # 为什么必须能红
//
// 改造前 `RunStage` 直接跑全量条目 —— 于是 deny 了某插件的实例，
// 它的 on_input 依然被调起。若本判据的第三档写错成"总是跑"，
// 那个缺口就会静默回归（而 e2e 里不一定每次都触发该阶段）。

import (
	"sync"
	"testing"

	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
)

// recorder 记录哪些 handler 被执行过（并发安全：RunStage 并行跑）。
type recorder struct {
	mu   sync.Mutex
	seen map[string]int
}

func newRecorder() *recorder { return &recorder{seen: map[string]int{}} }

func (r *recorder) mark(tag string) {
	r.mu.Lock()
	r.seen[tag]++
	r.mu.Unlock()
}

func (r *recorder) count(tag string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seen[tag]
}

// TestStageRunsOnlyAllowedPlugins 钉三档语义。
func TestStageRunsOnlyAllowedPlugins(t *testing.T) {
	h := kit.NewStageHost()
	rec := newRecorder()

	// 内核自身注册（plugin=""）——必须恒跑
	h.RegisterStage(sdk.StageOnInput, func(*sdk.StageContext) error {
		rec.mark("kernel")
		return nil
	})
	// 插件 cli 注册
	h.RegisterStageFor("cli", sdk.StageOnInput, func(*sdk.StageContext) error {
		rec.mark("cli")
		return nil
	})
	// 插件 qq 注册
	h.RegisterStageFor("qq", sdk.StageOnInput, func(*sdk.StageContext) error {
		rec.mark("qq")
		return nil
	})

	// ── 场景一：该实例只有 cli（qq 被禁）──
	h.RunStageFiltered(sdk.StageOnInput, &sdk.StageContext{}, func(p string) bool {
		return p == "cli"
	})
	if rec.count("kernel") != 1 {
		t.Fatalf("内核自身注册的 handler 必须恒跑，实际调用次数=%d", rec.count("kernel"))
	}
	if rec.count("cli") != 1 {
		t.Fatalf("cli 在该实例的插件表里，必须跑，实际=%d", rec.count("cli"))
	}
	if rec.count("qq") != 0 {
		t.Fatalf("★ qq 被禁却仍被调起 %d 次 —— 「禁用插件 ⇒ 它的阶段钩子不触发」不成立",
			rec.count("qq"))
	}

	// ── 场景二：换成只有 qq（cli 被禁）——证明过滤是**按实例**的，不是一次性 ──
	rec2 := newRecorder()
	h2 := kit.NewStageHost()
	h2.RegisterStageFor("cli", sdk.StageOnInput, func(*sdk.StageContext) error { rec2.mark("cli"); return nil })
	h2.RegisterStageFor("qq", sdk.StageOnInput, func(*sdk.StageContext) error { rec2.mark("qq"); return nil })
	h2.RunStageFiltered(sdk.StageOnInput, &sdk.StageContext{}, func(p string) bool {
		return p == "qq"
	})
	if rec2.count("cli") != 0 || rec2.count("qq") != 1 {
		t.Fatalf("换实例后过滤失效：cli=%d（期望0）qq=%d（期望1）",
			rec2.count("cli"), rec2.count("qq"))
	}

	// ── 场景三：allow == nil ⇒ 全量（管理面/诊断面的存量语义）──
	rec3 := newRecorder()
	h3 := kit.NewStageHost()
	h3.RegisterStageFor("cli", sdk.StageOnInput, func(*sdk.StageContext) error { rec3.mark("cli"); return nil })
	h3.RunStageFiltered(sdk.StageOnInput, &sdk.StageContext{}, nil)
	if rec3.count("cli") != 1 {
		t.Fatalf("allow==nil 必须跑全量（Heap/管理面语义），cli=%d", rec3.count("cli"))
	}

	// ── 场景四：UnregisterPluginStages 后它彻底消失（崩溃/卸载路径）──
	rec4 := newRecorder()
	h4 := kit.NewStageHost()
	h4.RegisterStageFor("cli", sdk.StageOnInput, func(*sdk.StageContext) error { rec4.mark("cli"); return nil })
	if n := h4.UnregisterPluginStages("cli"); n != 1 {
		t.Fatalf("摘除数量应为 1，实际 %d", n)
	}
	h4.RunStageFiltered(sdk.StageOnInput, &sdk.StageContext{}, nil)
	if rec4.count("cli") != 0 {
		t.Fatalf("★ 插件已摘除却仍被调起 %d 次 —— 崩溃后 handler 残留", rec4.count("cli"))
	}
}

// TestStagePluginsAtReportsOwners 钉 PluginsAt 的归属上报（通知分组要用它）。
func TestStagePluginsAtReportsOwners(t *testing.T) {
	h := kit.NewStageHost()
	h.RegisterStage(sdk.StageOnInput, func(*sdk.StageContext) error { return nil }) // 内核自身
	h.RegisterStageFor("cli", sdk.StageOnInput, func(*sdk.StageContext) error { return nil })
	h.RegisterStageFor("cli", sdk.StageOnInput, func(*sdk.StageContext) error { return nil }) // 同插件两条
	h.RegisterStageFor("qq", sdk.StageOnInput, func(*sdk.StageContext) error { return nil })

	got := h.PluginsAt(sdk.StageOnInput)
	if len(got) != 2 {
		t.Fatalf("PluginsAt 应去重后返回 2 个插件，实际 %v", got)
	}
	for _, name := range got {
		if name == "" {
			t.Fatal("PluginsAt 不该把内核自身注册（plugin=\"\"）算作插件")
		}
	}
}
