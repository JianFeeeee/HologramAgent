package webui

import "testing"

// §7.6：监听地址的优先级必须被钉住（覆盖值 > 插件设置 > 内置默认）。
//
// 这一条不是装饰：`kernel.webui_addr` 注入是本次改动的核心，
// 如果 override 被静默忽略，CLI --webui 与 webui.listen_addr 就回到
// "死配置"状态（历史上正是如此）。
func TestListenAddrPrecedence(t *testing.T) {
	cases := []struct {
		name     string
		setting  string
		override string
		want     string
	}{
		{"全空 ⇒ 内置默认", "", "", ":8080"},
		{"只有插件设置", "127.0.0.1:9000", "", "127.0.0.1:9000"},
		{"只覆盖", "", "127.0.0.1:7000", "127.0.0.1:7000"},
		{"覆盖 > 插件设置（核心断言）", "127.0.0.1:9000", "127.0.0.1:7000", "127.0.0.1:7000"},
		{"覆盖值带空白也要生效", "", "  127.0.0.1:7000  ", "127.0.0.1:7000"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := resolveListenAddr(c.setting, c.override); got != c.want {
				t.Fatalf("resolveListenAddr(%q, %q) = %q，要 %q",
					c.setting, c.override, got, c.want)
			}
		})
	}
}

// §7.6：覆盖值是**实例字段**（来自工厂 cfg），不是包级全局。
//
// 判据要点：两个插件实例各自持有自己的 override —— 若退回包级全局，
// 后创建的那个会把前一个的值顶掉（多实例互相污染）。
func TestListenOverrideIsPerInstance(t *testing.T) {
	a := New("webui")
	a.listenOverride = "127.0.0.1:7001"
	b := New("webui")
	b.listenOverride = "127.0.0.1:7002"

	// ★ 必须走**生产路径** p.resolveAddr（而不是直接读字段）：
	// 直接读字段时，实现退回包级全局判据仍会绿 —— 实测确认过，那是假判据。
	if got := a.resolveAddr(""); got != "127.0.0.1:7001" {
		t.Fatalf("实例 a 用了 %q，要 127.0.0.1:7001（多实例互相污染？）", got)
	}
	if got := b.resolveAddr(""); got != "127.0.0.1:7002" {
		t.Fatalf("实例 b 用了 %q，要 127.0.0.1:7002（多实例互相污染？）", got)
	}
}
