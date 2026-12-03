package agent

// deviceface.go —— 基座持有的 **虚拟设备管理器**（用户裁定 2026-11-27）。
//
// # 它不是"取用口"，是**装配件**
//
// 每个 agent 实例都由无数次"实例化"产生，而实例化分两步：
//
//	① `New(cfg)`        —— 纯数据（身份、父声明、配置读面），不碰任何设施
//	② `MountSurface(…)` —— 装配点把面挂上来（IO / 阶段 / 闸门 / 登记表 / 插件目录 / LLM）
//
// 虚拟设备管理器属于**第 ② 步**：它按本实例的 agentID 裁出来，与这个实例一一对应，
// 所以由装配点在 `MountSurface` 的同一处挂进 `a.deviceFace` 字段 —— 之后基座
// **直接读字段**，不再每次去 kstate 现取。
//
// # 为什么不提供"每次现取"的方法
//
// 曾经这里是一个方法（`DeviceFace()` → `Require(FacDevice)` → 断言派生口 →
// `VirtualDevice(agentID, …)`）。它能跑，但让两件事失去意义：
//
//	· **通知**：设备面若每次现算窗口都是新的，`EventDevicesChanged` 就没有
//	  可失效的对象 —— 订阅它等于订阅一个空动作
//	· **持有关系**：基座因此"知道 FacDevice 这个设施名、知道要传 agentID、
//	  知道派生口叫什么"——三件它本不该知道的事
//
// 现在：装配期挂一次 ⇒ 基座只认一个字段；通知到达时替换该字段，
// 「通知 → 重拉 → 替换」这条链才成立。
//
// # 依赖方向（不变）
//
//	device（持有 plghost 虚拟管理器 + IOManager + 工具表 + 执行链）
//	   │ 暴露 kernelapi.DeviceFace（一个面）
//	   ↓ 装配点调 VirtualDevice(agentID, isChild, allowedOutputs) 挂到实例
//	基座
//	   └ 只认这一个字段
//
// 基座不 import `kernelmod/device`：挂载动作里只做**窄契约断言**
// （`kernelapi.VirtualDeviceDeriver`），断言失败即响亮报错 —— 而不是静默 nil。

import (
	"fmt"

	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	"github.com/JianFeeeee/HologramAgent/internal/events"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
)

// MountDeviceFace 把**本实例视角**的虚拟设备管理器挂到基座（装配期一次）。
//
// 由装配点（实例构造收尾）调用，参数是**内核真实事实的持有者**（满足窄契约即可）。
// 传 nil 或设施不满足契约 ⇒ 保留 nil 并返回错误：让装配缺陷当场暴露，
// 不静默降级成"设备面缺失"（那会表现为"工具少一批"，最难查）。
func (a *Agent) MountDeviceFace(deriver any) error {
	if a == nil {
		return nil
	}
	a.deviceMu.Lock()
	defer a.deviceMu.Unlock()

	if deriver == nil {
		a.deviceFace = nil
		return errDeviceFaceUnwired
	}
	der, ok := deriver.(kernelapi.VirtualDeviceDeriver)
	if !ok {
		a.deviceFace = nil
		return errDeviceFaceWrongContract
	}
	// 「根实例看得见全部通道」由 device 侧按 isChild 推导；
	// 出站授权是本实例的父声明事实。
	a.deviceFace = der.VirtualDevice(string(a.id), a.IsChildAgent(), a.allowedOutputs)
	return nil
}

// DeviceFaceOf 返回本实例的虚拟设备管理器（未装配 ⇒ nil）。
//
// 只读字段，不再触 kstate：装配期已挂好，运行期零开销。
// 变更（插件崩溃/授权变更/通道划转）由 `EventDevicesChanged` 驱动重挂。
func (a *Agent) DeviceFaceOf() kernelapi.DeviceFace {
	if a == nil {
		return nil
	}
	a.deviceMu.RLock()
	defer a.deviceMu.RUnlock()
	return a.deviceFace
}

// MountDeviceFaceFromKernel 从**内核设施**取派生口并挂到本实例（子实例装配用）。
//
// # 为什么需要这个入口
//
// 根实例由 `kernelmod/agent` 装配（那里直接拿得到 FacDevice）。而子实例
// （resident / rtchild / worker / 插件类型）由**父**在构造收尾时挂面，
// 而类型包**不许碰 kstate**（docs §1.2 判据 2）。
//
// 所以由父调本方法，基座自己去挂载点取 —— 基座本来就是内核模块，取设施是它的本职。
// 这不是"从父派生"（已被否定的形态）：子拿到的是**按自己的 agentID 算的视图**，
// 不是父的面；来源仍是内核唯一事实。
//
// ★ 返回错误而不是静默跳过：装配缺陷必须当场暴露。静默跳过会让
//
//	`DeviceFaceOf()` 恒 nil ⇒ 阶段退回全量、工具走全量表，而没有任何报错。
func (a *Agent) MountDeviceFaceFromKernel() error {
	if a == nil {
		return nil
	}
	// ### 两种"没有设备面"必须区分开
	//
	//	ks == nil          ⇒ **独立使用**（单测 / 独立工具 / 裁剪版内核）。
	//	                     "没有内核就没有虚拟设备管理器这个概念"，
	//	                     nil 是**明确定义的状态**，不是装配缺陷。
	//	                     取用处已有两条存量行为兜底（阶段退回全量、
	//	                     工具走全量表），与既有行为一致。
	//
	//	ks != nil 但缺设施 ⇒ **装配缺陷**。响亮报错，不静默。
	//	                     静默的后果是 `DeviceFaceOf()` 恒 nil 而无人察觉 ——
	//	                     正是"机制存在、接线没生效"那个本仓头号缺陷形态。
	ks := kstate.Get()
	if ks == nil {
		return nil
	}
	impl, ok := ks.Require(kernelapi.FacDevice)
	if !ok || impl == nil {
		return errDeviceFaceUnwired
	}
	return a.MountDeviceFace(impl)
}

// PluginVisible 实现 agentAPI.AgentHandle：某插件对本实例是否可见。
//
// ★ 这是**执行面**的同一把尺（渲染面用 `computePluginTools`）：
//
//	渲染   DeviceView.computePluginTools → pluginAllowed(归属)
//	执行   device.dispatch              → h.PluginVisible(归属)
//
// 两处必须同源（都问 plghost 的实例插件表），否则会出现
// "看得见调不了"或"看不见调得了"。后者是本轮修掉的形态。
//
// ★ 三级回退（每一级的语义都不同，不能合并）：
//
//	① 有面        问面（面的插件视图已按本实例裁过）
//	② 无面但有内核  **直接问 plghost**（用本实例自己的 agentID）
//	③ 连内核都没有  true（独立使用 / 单测）
//
// ② 是必须的：面是**装配件**（要人挂），而"面没挂"不该让授权门禁静默失效。
// 本轮实测就是这个形态 —— `MountDeviceFace` 生产零调用 ⇒ 面恒 nil ⇒
// 执行面门禁恒放行，而判据（自己挂面）全绿。
func (a *Agent) PluginVisible(plugin string) bool {
	if a == nil || plugin == "" {
		return true
	}
	// ① 有面：问面。
	if df := a.DeviceFaceOf(); df != nil {
		return pluginVisibleVia(df.Plugins(), plugin)
	}
	// ② 无面但有内核：**现场派生**一份按本实例裁的插件视图再问。
	//
	// ★ 为什么不"直接问 Registry"：Registry 是进程级（全量），
	//   问它等于问"这台内核装了啥"，而不是"我这个实例看得见啥"。
	//   实例裁剪的唯一来源是 `VirtualPlugins(agentID, writable)`。
	if df := a.deriveDeviceFaceFromKernel(); df != nil {
		return pluginVisibleVia(df.Plugins(), plugin)
	}
	// ③ 独立使用：无内核即无"实例授权"这个概念。
	return true
}

// deriveDeviceFaceFromKernel 现场派生本实例的设备面（**不缓存**，只做判定用）。
//
// ★ 与 `MountDeviceFaceFromKernel` 的分工：
//
//	那个   装配期**挂到字段**（之后所有查询读字段，零开销）
//	这个   判定期**临时派生**（面没挂时的一次性回退）
//
// 为什么需要它：面是装配件，而"装配点漏挂"不该让授权门禁静默失效 ——
// 那会退化成"看得见裁了、执行面放行"（本轮实测的形态）。
// 派生的代价可接受：它只在"没挂面"这条路径上发生，而正常生产路径有面。
func (a *Agent) deriveDeviceFaceFromKernel() kernelapi.DeviceFace {
	ks := kstate.Get()
	if ks == nil {
		return nil
	}
	impl, ok := ks.Require(kernelapi.FacDevice)
	if !ok || impl == nil {
		return nil
	}
	der, ok := impl.(kernelapi.VirtualDeviceDeriver)
	if !ok {
		return nil
	}
	return der.VirtualDevice(string(a.id), a.IsChildAgent(), a.allowedOutputs)
}

// pluginVisibleVia 在某个插件面上问"这个插件可见吗"。
//
// 视图存在但不回答可见性 ⇒ **保守拒绝**（与渲染侧 mergePluginSections 一致）。
func pluginVisibleVia(pv kernelapi.PluginHost, plugin string) bool {
	if pv == nil {
		return true
	}
	gate, ok := pv.(kernelapi.PluginVisibleGate)
	if !ok {
		return false
	}
	return gate.Visible(plugin)
}

// remountDeviceFace 按当前事实重新挂一次（通知驱动的"重拉"动作）。
//
// 入参是**设施实现**（由订阅方在装配期留住），不是 agentID —— 视图按本实例
// 身份重算，本函数不需要知道 pa​yload 里的 agent_id。
func (a *Agent) remountDeviceFace(deriver any) error {
	return a.MountDeviceFace(deriver)
}

// 装配期契约错误（响亮失败，不静默降级成"设备面缺失"）。
var (
	errDeviceFaceUnwired       = fmt.Errorf("agent: 设备面未装配（装配点必须调 MountDeviceFace）")
	errDeviceFaceWrongContract = fmt.Errorf("agent: 设备面实现不满足 kernelapi.VirtualDeviceDeriver")
)

// pluginToolDefs 返回本实例可见的插件工具声明。
//
// ★ 有虚拟面 ⇒ 用面（已按本实例插件表裁过）。
//
//	没有面（单测 / 裸实例 / 未装配）⇒ 退回 `ToolRegistry` 全量。
//
//	为什么必须有这条兜底：`DeviceFaceOf() == nil` 是**明确定义的状态**
//	（独立使用，见 MountDeviceFaceFromKernel 的注释），不是缺陷。
//	若那条路径下插件工具整块消失，单测与独立工具会看到"插件工具全没了"——
//	那是本仓最怕的静默降级形态（实测：工具表从 104 掉到 44 而无任何报错）。
func (a *Agent) pluginToolDefs() []agentIO.ToolDef {
	if a == nil {
		return nil
	}
	if df := a.DeviceFaceOf(); df != nil {
		return df.PluginTools()
	}
	tr := ToolRegistryOf()
	if tr == nil {
		return nil
	}
	all := tr.GetToolDefs()
	out := make([]agentIO.ToolDef, 0, len(all))
	for _, td := range all {
		out = append(out, agentIO.ToolDef{
			Name: td.Name, Description: td.Description,
			Parameters: td.Parameters, ParallelSafe: td.ParallelSafe,
		})
	}
	return out
}

// pluginToolDef 取单个插件工具声明（有面走面，没面走存量）。
func (a *Agent) pluginToolDef(name string) *agentIO.ToolDef {
	if a == nil || name == "" {
		return nil
	}
	if df := a.DeviceFaceOf(); df != nil {
		return df.ToolDefOf(name)
	}
	tr := ToolRegistryOf()
	if tr == nil {
		return nil
	}
	d := tr.ToolDef(name)
	if d == nil {
		return nil
	}
	return &agentIO.ToolDef{
		Name: d.Name, Description: d.Description,
		Parameters: d.Parameters, ParallelSafe: d.ParallelSafe,
	}
}

// pluginOwnerOf 取某插件工具的**归属插件名**（经面；不可见 / 无归属 ⇒ 空）。
//
// ★ 走面而不是读全量表：面的 `ToolOwnerOf` 先判可见性再报归属。
//
//	直接问全量表会把被禁插件的归属答出来 —— 那等于确认"它存在"。
func (a *Agent) pluginOwnerOf(name string) string {
	if a == nil || name == "" {
		return ""
	}
	if df := a.DeviceFaceOf(); df != nil {
		return df.ToolOwnerOf(name)
	}
	return ""
}

// pluginToolParallelSafe 报插件工具能否并发（有面走面，没面走存量）。
func (a *Agent) pluginToolParallelSafe(name string) (bool, bool) {
	if a == nil {
		return false, false
	}
	if df := a.DeviceFaceOf(); df != nil {
		return df.PluginToolParallelSafe(name)
	}
	tr := ToolRegistryOf()
	if tr == nil {
		return false, false
	}
	return tr.ConcurrencySafeOf(name)
}

// PluginToolDef / PluginToolParallelSafe 是给**类型包**用的导出包装。
//
// 类型不碰 kstate，也不该知道"面"的存在；它们只需要"这个工具在本实例能不能用、
// 参数 schema 是什么"。两个方法就是那条 read-only 通道。
func (a *Agent) PluginToolDef(name string) *agentIO.ToolDef { return a.pluginToolDef(name) }

func (a *Agent) PluginToolParallelSafe(name string) (bool, bool) {
	return a.pluginToolParallelSafe(name)
}

// SubscribeDeviceFace 让本实例开始监听"我的设备面需要重建"（装配期一次）。
//
// # 为什么基座要订阅
//
// 面是**算定的快照**（plan-new §四）。底层变了（插件崩溃/卸载/授权变更），
// 快照就过期。重建的触发只有一条路径：device 按 agentID 分组发的
// `EventDevicesChanged`。
//
// # 为什么必须按 agent_id 过滤
//
// 一条底层变化会波及多个实例，device 会给**每个**受影响实例各发一条。
// 若基座收到就重建，N 个实例会为一条事件各重建 N 次 —— 分组就白做了。
//
// 返回 unsubscribe（内核关停时退订）。
func (a *Agent) SubscribeDeviceFace(bus kernelapi.EventBus) func() {
	if a == nil || bus == nil {
		return func() {}
	}
	myID := string(a.id)
	unsub := bus.Subscribe(events.EventDevicesChanged, func(evt *events.Event) {
		if evt == nil || evt.Payload == nil {
			return
		}
		if s, _ := evt.Payload["agent_id"].(string); s != myID {
			return // 不是我的面 ⇒ 忽略（这才是成组发布的意义）
		}
		if err := a.MountDeviceFaceFromKernel(); err != nil {
			// 重建失败必须留痕：面过期比"看起来没变"更危险（会继续按旧表渲染/执行）。
			a.Logf("rebuild device face failed: %v", err)
		}
	})

	// ★ 订阅后**立刻**重算一次（2026-11-28，§7.7 实测缺陷）。
	//
	// 为什么必须有这一步：面是**算定快照**，而"底层变了"的通知只有**订阅之后**
	// 才收得到。本函数在 `agent.Start` 里调用，而插件（如 cli）注册 inputch
	// 发生在**插件加载期**、比 `Start` 更早 —— 那一次 `Register` 触发的
	// `publishChannelsChanged` 只会发给**已经订阅的**实例（`registeredIDs`），
	// 于是本实例永远收不到"cli 通道出现了"这条通知。
	//
	// 实测症状（真内核，非推演）：
	//   admin_child 失败：划入 inputch cli: 通道 "cli" 不能由本实例划给 "x"
	//   （不在授权范围）
	//
	//   根因不是身份门禁，而是**通道不在本实例的算定输入表**里
	//   （`computeInputs` 走 IOView，而 IOView 的快照是空的）——
	//   身份判定 `ParentOf` 其实是通的（诊断日志确认 identityOK=true）。
	//
	// 等价说法：订阅即"我现在需要最新"，而不是"等下一次变化"。
	// 这里补的是**订阅前的间隙**，不是消费方记性问题 —— 间隙由装配顺序造成，
	// 单靠"谁错了谁补"无法覆盖（插件与 agent 的相对顺序不固定）。
	if err := a.MountDeviceFaceFromKernel(); err != nil {
		a.Logf("initial device face build failed: %v", err)
	}
	return unsub
}

// VisibleChannels 返回本实例可见的出站设备清单（经面；无面 ⇒ 空）。
//
// ★ 导出是因为类型侧也要它（选默认输出通道），而类型不许持有 IO 句柄。
//
// ★ 不许退回 `a.IO().ListChannels()`：那份是**全局**设备表，
//
//	于是父收窄了子的输出授权、模型照样看见一堆必然被拒的通道。
func (a *Agent) VisibleChannels() []agentIO.ChannelInfo {
	if a == nil {
		return nil
	}
	if df := a.DeviceFaceOf(); df != nil {
		return df.Channels()
	}
	return nil
}

// channelCapabilitiesOf 取某通道的能力位（经面；无面 ⇒ 0）。
func (a *Agent) channelCapabilitiesOf(name string) agentIO.OutputCapability {
	if a == nil || name == "" {
		return 0
	}
	if df := a.DeviceFaceOf(); df != nil {
		return df.GetChannelCapabilities(name)
	}
	return 0
}

// DeviceTools 返回本实例可见的**设备工具**（经面；无面 ⇒ nil）。
func (a *Agent) DeviceTools() []agentIO.ToolDef {
	if df := a.DeviceFaceOf(); df != nil {
		return df.Tools()
	}
	return nil
}

// visibleDevices 返回本实例可见的设备（经面取单个）。
func (a *Agent) visibleDevice(name string) agentIO.Device {
	if a == nil || name == "" {
		return nil
	}
	if df := a.DeviceFaceOf(); df != nil {
		return df.GetDevice(name)
	}
	return nil
}

// ── 实例本地队列的取用（唯一来源是 `a.io`，**不**经面）──
//
// ★ 这五样**不**走设备面，理由见 `device/virtual.go` 的注释：
//   队列是每实例一份（`NewIOManager()` 各自 inputCh/outputCh），
//   而面持有的是**共享**登记表与设备表。把队列塞进面会让子读到内核那条队列，
//   也就是读到父的输入。
//
// 所以它们是基座对 `a.io` 的取用 —— 但**类型不许**直接 `a.IO()`：
// 那会把整份 IOManager（含设备表、通道登记表）交出去。这里只开放五个窄动作。

// InputQueue 返回本实例的输入队列（未装配 ⇒ nil，读 nil 通道永远阻塞）。
func (a *Agent) InputQueue() <-chan *agentIO.InputEvent {
	if a == nil || a.io == nil {
		return nil
	}
	return a.io.InputChan()
}

// SelfInputChan 见 agent.go（与输入队列并列的第二条来源）。

// PendingInputCount 返回本实例待处理输入条数（未装配 ⇒ 0）。
func (a *Agent) PendingInputCount() int {
	if a == nil || a.io == nil {
		return 0
	}
	return a.io.PendingInputs()
}

// ChannelDefOf 取本实例可见入站通道的策略（不可见 / 未装配 ⇒ ok=false）。
func (a *Agent) ChannelDefOf(name string) (agentIO.ChannelDef, bool) {
	if a == nil {
		return agentIO.ChannelDef{}, false
	}
	if df := a.DeviceFaceOf(); df != nil {
		return df.InputChannelDef(name)
	}
	if a.io == nil {
		return agentIO.ChannelDef{}, false
	}
	return a.io.GetInputChannelDef(name)
}

// TakeToolBlocks 取走本实例上一批工具执行留下的原始内容块（未装配 ⇒ nil）。
func (a *Agent) TakeToolBlocks() []interface{} {
	if a == nil || a.io == nil {
		return nil
	}
	return a.io.ConsumeToolBlocks()
}

// InjectInput 向本实例队列注入一条输入（未装配 ⇒ 静默不注入）。
func (a *Agent) InjectInput(source, outputChannel, eventType string, payload map[string]interface{}) {
	if a == nil || a.io == nil {
		return
	}
	a.io.InjectInputTo(source, outputChannel, eventType, payload)
}

// InjectInterrupt 注入一条中断文本（未装配 ⇒ 静默不注入）。
func (a *Agent) InjectInterrupt(source, channel, text string, opts agentIO.InjectOptions) {
	if a == nil || a.io == nil {
		return
	}
	a.io.InjectInterruptTextOpts(source, channel, text, opts)
}

// ChannelOf 取本实例可见的**入站通道**（经面；不可见 / 无面 ⇒ ok=false）。
//
// ★ 不可见时返回 false 而不是"去问全局表"：对看不见的通道报告任何属性，
//
//	等于把"它存在、归谁"泄露给不该看见它的实例。
func (a *Agent) ChannelOf(name string) (agentIO.InputChannel, bool) {
	if a == nil || name == "" {
		return agentIO.InputChannel{}, false
	}
	if df := a.DeviceFaceOf(); df != nil {
		return df.InputChannel(name)
	}
	return agentIO.InputChannel{}, false
}

// InputChannelsOf 返回本实例可见的入站通道（经面算定；无面 ⇒ nil）。
func (a *Agent) InputChannelsOf() []agentIO.InputChannel {
	if a == nil {
		return nil
	}
	if df := a.DeviceFaceOf(); df != nil {
		return df.InputChannels()
	}
	return nil
}
