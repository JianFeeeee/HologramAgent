package device

// notify_internal_test.go —— **变更通知按 agentID 分组**（plan-new §四）。
//
// # 为什么是包内判据
//
// 判据要验的是 `affectedBy / publishDevicesChanged` 这两个**未导出**方法，
// 它们是"底层变化 → 受影响实例 → N 条定向事件"这条换算的实际实现。
//
// 从包外用公开接口根本观察不到它（要真 plghost + 真 Grant + 真工厂派生口，
// 那是 e2e 的事）。包内测换来的是：判据**能红**，而且改动就在被测代码旁边。
//
// # 为什么不用假 DevicFce 而用假插件派生口
//
// 受波及判定只依赖 `VirtualPluginDeriver`（device 自己的窄契约）。
// 假实现一个派生口 = 只替换"哪些实例的表含插件 P"这个**输入**，
// 被测的还是真实的 affectedBy / publishDevicesChanged。

import (
	"testing"

	"github.com/JianFeeeee/HologramAgent/internal/events"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
)

// fakePlugin 是假的虚拟插件管理器：只回答"这个实例可见哪些插件"。
type fakePlugin struct{ visible map[string]bool }

func (f *fakePlugin) PluginOfChannel(string) string                 { return "" }
func (f *fakePlugin) ChannelDecls() []kernelapi.ChannelDecl         { return nil }
func (f *fakePlugin) List() []string                                { return nil }
func (f *fakePlugin) IsBuiltinPlugin(string) bool                   { return false }
func (f *fakePlugin) AutoRestartEnabled(string) bool                { return false }
func (f *fakePlugin) Reload(string) (string, error)                 { return "", nil }
func (f *fakePlugin) ReloadOne(string) error                        { return nil }
func (f *fakePlugin) ListLoadedPlugins() []string                   { return nil }
func (f *fakePlugin) LoadOneDir(string, string) error               { return nil }
func (f *fakePlugin) LoadSkipping(string, map[string]bool) error    { return nil }
func (f *fakePlugin) SetLoadAllowlist([]string)                     {}
func (f *fakePlugin) StopPlugin(string) error                       { return nil }
func (f *fakePlugin) StartPlugin(string) error                      { return nil }
func (f *fakePlugin) IsPluginRuntimeStopped(string) bool            { return false }
func (f *fakePlugin) DisablePlugin(string, string) error            { return nil }
func (f *fakePlugin) EnablePlugin(string) error                     { return nil }
func (f *fakePlugin) IsPluginDisabled(string) bool                  { return false }
func (f *fakePlugin) ListDisabledPlugins() []sdk.DisabledPluginInfo { return nil }
func (f *fakePlugin) RemovePlugin(string) error                     { return nil }
func (f *fakePlugin) StopAndUnload(string) error                    { return nil }
func (f *fakePlugin) ReloadPlugins() (string, error)                { return "", nil }
func (f *fakePlugin) PluginMetas() map[string]sdk.PluginMeta        { return nil }
func (f *fakePlugin) PluginDir() string                             { return "" }
func (f *fakePlugin) PluginRuntime(string) (sdk.PluginRuntimeInfo, bool) {
	return sdk.PluginRuntimeInfo{}, false
}
func (f *fakePlugin) ListPluginRuntimes() []sdk.PluginRuntimeInfo { return nil }
func (f *fakePlugin) Visible(name string) bool                    { return f.visible[name] }

// fakePlugins 按 agentID 返回各自的可见表。
type fakePlugins struct {
	byAgent map[string]map[string]bool
}

func (f *fakePlugins) PluginOfChannel(string) string                 { return "" }
func (f *fakePlugins) ChannelDecls() []kernelapi.ChannelDecl         { return nil }
func (f *fakePlugins) List() []string                                { return nil }
func (f *fakePlugins) IsBuiltinPlugin(string) bool                   { return false }
func (f *fakePlugins) AutoRestartEnabled(string) bool                { return false }
func (f *fakePlugins) Reload(string) (string, error)                 { return "", nil }
func (f *fakePlugins) ReloadOne(string) error                        { return nil }
func (f *fakePlugins) ListLoadedPlugins() []string                   { return nil }
func (f *fakePlugins) LoadOneDir(string, string) error               { return nil }
func (f *fakePlugins) LoadSkipping(string, map[string]bool) error    { return nil }
func (f *fakePlugins) SetLoadAllowlist([]string)                     {}
func (f *fakePlugins) StopPlugin(string) error                       { return nil }
func (f *fakePlugins) StartPlugin(string) error                      { return nil }
func (f *fakePlugins) IsPluginRuntimeStopped(string) bool            { return false }
func (f *fakePlugins) DisablePlugin(string, string) error            { return nil }
func (f *fakePlugins) EnablePlugin(string) error                     { return nil }
func (f *fakePlugins) IsPluginDisabled(string) bool                  { return false }
func (f *fakePlugins) ListDisabledPlugins() []sdk.DisabledPluginInfo { return nil }
func (f *fakePlugins) RemovePlugin(string) error                     { return nil }
func (f *fakePlugins) StopAndUnload(string) error                    { return nil }
func (f *fakePlugins) ReloadPlugins() (string, error)                { return "", nil }
func (f *fakePlugins) PluginMetas() map[string]sdk.PluginMeta        { return nil }
func (f *fakePlugins) PluginDir() string                             { return "" }
func (f *fakePlugins) PluginRuntime(string) (sdk.PluginRuntimeInfo, bool) {
	return sdk.PluginRuntimeInfo{}, false
}
func (f *fakePlugins) ListPluginRuntimes() []sdk.PluginRuntimeInfo { return nil }

// VirtualPlugins 实现 kernelapi.VirtualPluginDeriver。
func (f *fakePlugins) VirtualPlugins(agentID string, _ bool) kernelapi.PluginHost {
	return &fakePlugin{visible: f.byAgent[agentID]}
}

// recBus 记录发出的事件。
type recBus struct{ evts []*events.Event }

func (b *recBus) Publish(evt *events.Event) { b.evts = append(b.evts, evt) }
func (b *recBus) PublishAs(_ events.Publisher, evt *events.Event) error {
	b.evts = append(b.evts, evt)
	return nil
}
func (b *recBus) Subscribe(events.EventType, events.Handler) func() { return func() {} }
func (b *recBus) SubscribeAs(events.Publisher, events.EventType, events.Handler) (func(), error) {
	return func() {}, nil
}

var _ kernelapi.EventBus = (*recBus)(nil)

// TestPluginsChangedGroupsByAgentID 钉"N 个受波及实例 ⇒ N 条事件"。
func TestPluginsChangedGroupsByAgentID(t *testing.T) {
	bus := &recBus{}
	d := &Device{
		plugins: &fakePlugins{byAgent: map[string]map[string]bool{
			"a": {"cli": true},             // 含 cli ⇒ 受波及
			"b": {"qq": true},              // 不含 cli ⇒ **不该**收到
			"c": {"cli": true, "qq": true}, // 含 cli ⇒ 受波及
		}},
		bus:  bus,
		subs: &subs{ids: map[string]bool{"a": true, "b": true, "c": true}},
	}

	d.onPluginsChanged(&events.Event{
		Type:    events.EventPluginsChanged,
		Payload: map[string]interface{}{"reason": "plugin", "plugin": "cli"},
	})

	if len(bus.evts) != 2 {
		t.Fatalf("★ 应发出 2 条（a 与 c 受波及），实际 %d 条 —— "+
			"退化成全局广播或漏算都会反映在这里", len(bus.evts))
	}
	got := map[string]bool{}
	for _, e := range bus.evts {
		if e.Type != events.EventDevicesChanged {
			t.Fatalf("事件类型是 %q，期望 devices_changed", e.Type)
		}
		id, _ := e.Payload["agent_id"].(string)
		if id == "" {
			t.Fatal("★ payload 缺 agent_id —— 那就退化成全局广播，分组发布失去意义")
		}
		got[id] = true
	}
	if !got["a"] || !got["c"] {
		t.Fatalf("受波及的实例不全：%v", got)
	}
	if got["b"] {
		t.Fatal("★ b 的表里没有 cli，却被通知了 —— 分组判据错了，会做无谓重建")
	}
	// 每条事件只服务一个实例（不是把多个 id 塞进一条事件）。
	for _, e := range bus.evts {
		if _, multi := e.Payload["agent_ids"]; multi {
			t.Fatal("事件里出现 agent_ids 复数键 —— 那是批量形态，订阅方无法按 id 过滤")
		}
	}
}

// TestPluginsChangedRespectsExplicitTarget 钉"plghost 已指名 ⇒ 只通知它"。
func TestPluginsChangedRespectsExplicitTarget(t *testing.T) {
	bus := &recBus{}
	d := &Device{
		plugins: &fakePlugins{byAgent: map[string]map[string]bool{}},
		bus:     bus,
		subs:    &subs{ids: map[string]bool{"a": true, "b": true}},
	}
	d.onPluginsChanged(&events.Event{
		Type:    events.EventPluginsChanged,
		Payload: map[string]interface{}{"reason": "grant", "agent_id": "b"},
	})
	if len(bus.evts) != 1 {
		t.Fatalf("指名 b 时应只发 1 条，实际 %d", len(bus.evts))
	}
	if id, _ := bus.evts[0].Payload["agent_id"].(string); id != "b" {
		t.Fatalf("指名的应是 b，实际 %q", id)
	}
}

// TestPluginsChangedWithoutBusIsNoop 钉"未装配总线 ⇒ 不发、不 panic"。
func TestPluginsChangedWithoutBusIsNoop(t *testing.T) {
	d := &Device{subs: &subs{ids: map[string]bool{"a": true}}}
	d.onPluginsChanged(&events.Event{Type: events.EventPluginsChanged})
	d.publishDevicesChanged("a", "plugins", "x") // 不应 panic
}
