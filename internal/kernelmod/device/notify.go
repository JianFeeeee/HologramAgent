package device

// notify.go —— **变更通知**：底层事实变化 → 按 agentID 分组通知基座（plan-new §四）。
//
// # 两层事件，各司其职
//
//	plghost 发了 EventPluginsChanged（插件加载/卸载/崩溃/授权变更）
//	       ↓ device 订阅它
//	device 算出"哪些实例的表受波及"，**按 agentID 分组**各发一条
//	       ↓ EventDevicesChanged{agent_id: X}
//	基座只处理 agent_id == 自己 ⇒ 重建那个实例的面
//
// # 为什么必须按 agentID 分组（而不是一条全局广播）
//
// 用户裁定 2026-11-27：「device 找出哪些 agent 的表里含 P（受波及）→ 按 agentID
// 分组发布 EventDevicesChanged（每组一条，payload.agent_id）」。
//
// 若只发一条空 agentID 的广播，N 个实例会各自重算一次"全量影响面"——
// 成本 O(N²)，而且每个实例都无法在事件里得到"这件事跟我有关吗"的答案。
//
// # 为什么 device 能做这个换算
//
// 它持有虚拟插件管理器（`VirtualPlugins(agentID)`），能回答"这个实例的表里
// 含不含插件 P"。而 plghost **不认识 agent 类型**，做不了这个换算 ——
// 这正是把换算放在 device 的原因，也是"device 内化复杂逻辑"的一例。

import (
	"log"

	"github.com/JianFeeeee/HologramAgent/internal/events"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
)

// subscribers 是已登记的实例（agentID → 是否需要重建）。
//
// ★ 为什么 device 要维护它：通知必须**定向**到"需要重算的实例"，
// 而"这台内核有哪些实例"只有记录表知道（device 不持有实例对象）。
// 登记发生在 `VirtualDevice` 构造时（每个实例建面时登记一次），
// 注销发生在记录表 Remove 时（见 `UnsubscribeDevice`）。
type subs struct {
	ids map[string]bool
}

// SubscribePluginsChanged 让 device 开始监听底层插件面变化（装配期一次）。
//
// 返回 unsubscribe。装配方（device 模块 Init）负责调它，并在 CloseAll 时退订。
func (d *Device) SubscribePluginsChanged(bus kernelapi.EventBus) func() {
	if d == nil || bus == nil {
		return func() {}
	}
	return bus.Subscribe(events.EventPluginsChanged, func(evt *events.Event) {
		d.onPluginsChanged(evt)
	})
}

// onPluginsChanged 处理底层插件变化：算受波及实例 → 按 agentID 分组发。
func (d *Device) onPluginsChanged(evt *events.Event) {
	if d == nil || d.bus == nil || evt == nil {
		return
	}
	// ★ 先把**声明**同步进 IO 表（2026-12-03）：plghost 只记声明，
	//   device 经虚拟管理器拉取后自己建表。不先同步就通知面，
	//   各实例重算出来的表仍然是旧的（少掉刚注册的通道）。
	d.SyncChannels()
	reason := "plugins"
	plugin := ""
	// payload.agent_id 若已指名（例如 SetGrant 已经知道是谁），**只通知那一个**。
	//
	// ★ 这是"受波及面"的另一端：授权变更影响谁，plghost 是知道的（它自己改的
	//   那条 grant）；插件加载/卸载影响谁，只有 device 能算（要逐个查表）。
	target := ""
	if evt.Payload != nil {
		if s, _ := evt.Payload["reason"].(string); s != "" {
			reason = s
		}
		if s, _ := evt.Payload["plugin"].(string); s != "" {
			plugin = s
		}
		if s, _ := evt.Payload["agent_id"].(string); s != "" {
			target = s
		}
	}

	// 受波及实例：有 grant 指名 ⇒ 就它；否则逐个查"表里含不含这个插件"。
	//
	// ★ 插件名为空（授权变更以外的全局事件）⇒ 通知**全部已登记实例**：
	//   那种变化（例如插件列表整体重载）没有可判定的"谁都受影响"，
	//   逐个算表也不比全量便宜。
	affected := d.affectedBy(target, plugin)
	for _, id := range affected {
		d.publishDevicesChanged(id, reason, plugin)
	}
	if n := len(affected); n > 0 {
		log.Printf("[device] plugins changed (%s/%s) -> %d instance(s) notified", reason, plugin, n)
	}
}

// affectedBy 返回受某次插件变化波及的实例（按 agentID 去重排序）。
func (d *Device) affectedBy(target, plugin string) []string {
	if d == nil {
		return nil
	}
	// ① plghost 已指名 ⇒ 只它。
	if target != "" {
		return []string{target}
	}
	// ② 无插件名（全局变化）⇒ 全部已登记实例。
	if plugin == "" {
		return d.registeredIDs()
	}
	// ③ 有插件名 ⇒ 逐个查该实例的插件表含不含它。
	out := make([]string, 0, len(d.subs.ids))
	for _, id := range d.registeredIDs() {
		pv := d.virtualPlugins(id)
		if pv == nil {
			out = append(out, id) // 无视图（未装配）⇒ 保守通知
			continue
		}
		if gate, ok := pv.(kernelapi.PluginVisibleGate); ok && gate.Visible(plugin) {
			out = append(out, id)
		}
	}
	return out
}

// virtualPlugins 取某实例的虚拟插件管理器（未装配 ⇒ nil）。
func (d *Device) virtualPlugins(agentID string) kernelapi.PluginHost {
	if d == nil || d.plugins == nil || agentID == "" {
		return nil
	}
	if der, ok := d.plugins.(kernelapi.VirtualPluginDeriver); ok {
		return der.VirtualPlugins(agentID, false)
	}
	if h, ok := d.plugins.(kernelapi.PluginHost); ok {
		return h
	}
	return nil
}

// publishDevicesChanged 发一条**只服务一个实例**的重建通知。
func (d *Device) publishDevicesChanged(agentID, reason, plugin string) {
	if d == nil || d.bus == nil || agentID == "" {
		return
	}
	payload := map[string]interface{}{
		"agent_id": agentID,
		"reason":   reason,
	}
	if plugin != "" {
		payload["plugin"] = plugin
	}
	d.bus.Publish(&events.Event{
		Type:    events.EventDevicesChanged,
		Source:  "kernelmod/device",
		Payload: payload,
	})
}

// registeredIDs 返回已登记实例的快照（排过序，事件顺序可复现）。
func (d *Device) registeredIDs() []string {
	if d == nil || d.subs == nil {
		return nil
	}
	d.subsMu.RLock()
	defer d.subsMu.RUnlock()
	out := make([]string, 0, len(d.subs.ids))
	for id := range d.subs.ids {
		out = append(out, id)
	}
	// 稳定顺序：事件顺序可复现，判据才能比对。
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// registerSub 登记一个实例（`VirtualDevice` 里调）。幂等。
func (d *Device) registerSub(agentID string) {
	if d == nil || agentID == "" {
		return
	}
	d.subsMu.Lock()
	if d.subs == nil {
		d.subs = &subs{ids: map[string]bool{}}
	}
	d.subs.ids[agentID] = true
	d.subsMu.Unlock()
}

// UnregisterDeviceSub 注销一个实例（实例销毁时调）。
//
// ★ 不注销的后果：已消失实例仍会被通知 ⇒ 每条通知都在为一个不存在的面
// 算表（浪费），而订阅方（基座）收到后找不到对应实例只能丢弃（噪声）。
func UnregisterDeviceSub(d kernelapi.DeviceFace, agentID string) {
	if dv, ok := d.(*DeviceView); ok && dv != nil && dv.owner != nil {
		dv.owner.unregisterSub(agentID)
	}
}

func (d *Device) unregisterSub(agentID string) {
	if d == nil || agentID == "" {
		return
	}
	d.subsMu.Lock()
	if d.subs != nil {
		delete(d.subs.ids, agentID)
	}
	d.subsMu.Unlock()
}

// SetEventBus 注入通知出口（装配期一次；未注入 ⇒ 不发事件）。
func (d *Device) SetEventBus(bus kernelapi.EventBus) {
	if d == nil {
		return
	}
	d.bus = bus
}

// publishChannelsChanged 通知"通道归属变了，需要重建面"（先落盘后调本函数）。
//
// ★ 通道变化影响谁：所有实例 —— 判据是"这条通道可能划给任何实例"。
//
//	与插件变化不同，这里没有"表里含不含 P"可算，所以全量定向通知
//	（仍按 agentID 逐条发，不是空广播）。
func (d *Device) publishChannelsChanged() {
	if d == nil || d.bus == nil {
		return
	}
	for _, id := range d.registeredIDs() {
		d.publishDevicesChanged(id, "channels", "")
	}
}
