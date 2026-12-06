package device

// syncchannels.go —— 从**虚拟插件管理器**拉通道声明，自己往 IOManager 建表
// （2026-12-03 用户裁定）。
//
// # 为什么是"拉"而不是 plghost "推"
//
// 用户原话：
//
//	「把 iomanager 持有的插件相关逻辑还给 plghost，iomanager 只是面向
//	  plghost 的虚拟插件管理器的部分高层抽象（由 device 负责）」
//
// 所以：
//
//	plghost 只记"插件注册了什么"（`ChannelDecl`），不碰 IOManager
//	device  经虚拟插件管理器**拉**声明，自己建设备表 / 通道表
//
// 此前 plghost 的 regOutput 直接 `iom.RegisterDevice(...)` —— 那是越权操作
// device 持有的表，而且 IOManager 里因此混进了插件概念（`Plugin` 归属、
// 插件 handler 包装）。现在归属清楚：声明归 plghost，表归 device。

import (
	"log"

	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
)

// SyncChannels 按虚拟插件管理器的声明重建 IO 表（幂等）。
//
// 语义：**声明是事实，表是它的投影**。调用后 IOManager 里的设备与入站通道
// 与 `decls` 一一对应（多出来的被摘除）。
//
// ★ 调用时机**只有一处**：`EventPluginsChanged` 到达时（`onPluginsChanged`）。
//
//	device 持有虚拟插件管理器对象 —— 平时需要通道表就**直接读那个对象**，
//	不需要"拉取"。只有对象内容变了（插件注册/卸载/授权变更）才重建投影。
//
//	在装配期额外调一次是错的：那时对象还没有任何声明，同步是空转；
//	而真正的时机由通知保证（plghost 的 noteDecl 会发一条）。
func (d *Device) SyncChannels() {
	if d == nil || d.io == nil || d.plugins == nil {
		return
	}
	decls := d.channelDecls()
	if decls == nil {
		return
	}
	// 目标集合：出站通道 → Device；入站通道 → inputch。
	wantOut := map[string]kernelapi.ChannelDecl{}
	wantIn := map[string]kernelapi.ChannelDecl{}
	for _, dl := range decls {
		if dl.Output {
			wantOut[dl.Name] = dl
		} else {
			wantIn[dl.Name] = dl
		}
	}

	// ① 出站：缺的建。
	for name, dl := range wantOut {
		if d.io.GetDevice(name) != nil {
			continue
		}
		// ★ 声明里带了**完整设备对象**（`RegisterChannel` 交出的）⇒ 直接注册它；
		//   否则按名/能力位/handler 造一个 declDevice。
		dev := agentIO.Device(&declDevice{decl: dl})
		if dl.Dev != nil {
			dev = dl.Dev
		}
		if err := d.io.RegisterDevice(dev); err != nil {
			log.Printf("[device] register output channel %q (plugin %s) failed: %v", name, dl.Plugin, err)
		}
	}
	// ② 入站：缺的建。
	for name, dl := range wantIn {
		if _, ok := d.io.LookupInputChannel(name); ok {
			continue
		}
		if err := d.io.RegisterInputChannel(name, dl.Def); err != nil {
			log.Printf("[device] register input channel %q (plugin %s) failed: %v", name, dl.Plugin, err)
		}
	}
	// ③ **多的摘**：声明里没有的，说明插件卸载/注销了 —— 表里的投影必须一起消失。
	//
	//    不摘的后果（本仓实测过同类）：插件崩溃后它的 output device 仍在表里，
	//    模型依旧看到 output_send__<ch> 并调用，只能拿到 ErrProcessExited；
	//    插件重启时 RegisterDevice 又因同名已存在而报 already registered。
	//
	//    ★ 只摘"由声明投影而来"的那些：`declDevice` 是我们的类型，
	//      别的实现（remotedevice 等自己注册的设备）不归这里管。
	//
	// ★ 判定标准是"**声明里没有它**"而不是"它是不是 declDevice"：
	//   经 `RegisterChannel` 交出完整设备对象的，类型是插件自己的 ——
	//   只认 declDevice 会漏摘（真内核实测：禁用 remotedevice 后 devicectl
	//   通道仍留在表里）。
	for _, dev := range d.io.ListDevices() {
		if _, want := wantOut[dev.Name()]; want {
			continue
		}
		d.io.UnregisterDevice(dev.Name())
		log.Printf("[device] output channel %q removed (declaration gone)", dev.Name())
	}
	// 入站通道没有"投影标记"，只能按声明集合裁：
	// 未在声明里的通道若已**悬空/未分配**，说明它是被注销的插件通道。
	for _, ch := range d.io.InputChannels() {
		if _, want := wantIn[ch.Name]; want {
			continue
		}
		if ch.Owner != "" {
			continue // 已划给某个实例：归属是父的决定，不因插件注销而抹掉
		}
		d.io.UnregisterInputChannel(ch.Name)
		log.Printf("[device] input channel %q removed (declaration gone)", ch.Name)
	}
}

// channelDecls 经虚拟插件管理器拉全部声明（未装配 ⇒ nil）。
func (d *Device) channelDecls() []kernelapi.ChannelDecl {
	if d == nil || d.plugins == nil {
		return nil
	}
	return d.plugins.ChannelDecls()
}

// declDevice 是"一条出站通道声明"在 IO 层的投影。
//
// ★ 它是 **device 包**的类型（不是 plugin 包）：IOManager 收的是设备，
//
//	而"这条设备由哪个插件声明"是 device 从虚拟管理器拉来的数据。
type declDevice struct {
	decl kernelapi.ChannelDecl
}

func (x *declDevice) Name() string                                 { return x.decl.Name }
func (x *declDevice) Type() agentIO.DeviceType                     { return agentIO.DeviceOutput }
func (x *declDevice) Description() string                          { return x.decl.Desc }
func (x *declDevice) Start() error                                 { return nil }
func (x *declDevice) Stop() error                                  { return nil }
func (x *declDevice) OutputCapabilities() agentIO.OutputCapability { return x.decl.Caps }

// Tools 报出**通道自身的工具投影** output_send__<ch> 与 _help。
//
// ★ 这是断链的根因修复：declDevice.Tools() 曾返回 nil ⇒ IOManager.ExecuteToolCtx
//
//	遍历 dev.Tools() 找 output_send__<ch> 永不命中 ⇒ 模型看得见（基座手写 schema）
//	却调不到，只能拿到 "does not exist"。
//	devicectl 系列一直正常，因为 devicectlDevice.Tools() 报出了自己 —— 差的就是
//	"通道该不该报出自己的工具"这个设计决定。
//	★ 工具 schema 也在这里定义：基座不再写 output_send 专属 schema，
//	Channels().Tools 是唯一声明源。
func (x *declDevice) Tools() []agentIO.ToolDef {
	return outputSendTools(x.decl.Name, x.decl.Desc, x.decl.Caps)
}
func (x *declDevice) ChannelDef() agentIO.ChannelDef { return x.decl.Def }

// Execute 按工具名分派：_help 返回用法正文，其余走 sendViaChannel。
//
// scope 由执行链经 args 私有键下传（bindExecScope）；取不到时退回直接调
// 通道 handler —— 保证无内核的独立调用（SDK 侧）仍可用。
func (x *declDevice) Execute(tool string, args map[string]interface{}) (interface{}, error) {
	if scope, ok := execScopeFromArgs(args); ok {
		result, _ := executeOutputSend(scope, tool, args)
		return result, nil
	}
	// 无 scope：直接调声明时的 handler（与改造前一致）。
	if x.decl.Handler == nil {
		return nil, nil
	}
	return x.decl.Handler(args)
}
