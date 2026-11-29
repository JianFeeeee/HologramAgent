package device

// io_ownership_contract_test.go —— **IOManager 的造主是 plghost**（§7.5）。
//
// # 它钉什么
//
// 用户裁定：「IOManager 里的设备与通道全部由插件注册 ⇒ 造主与主人应当是
// plghost」。改造前它是 `kernelio` 独立模块产出的设施，device / stagehost /
// migration 各自 `Requires` 它 —— 而那些模块里 stagehost 与 migration
// **根本没用它**（历史残留："只为了 pluginReg.SetIOManager"）。
//
// 三条：
//
//	① plghost 创建时**自带** IOManager（不是等外部 Set）
//	② 同一个 Registry 上 `IOManager()` 稳定返回同一实例（不是每次新建）
//	③ 装配期自依赖必须为零：plghost 是产出者，不能同时 Require 自己
//
// ③ 是本轮实机抓到的真缺陷：`FacKernelIO` 同时出现在 pluginhost 的
// `Requires` 与 `Provides` 里 ⇒ 装配期报"循环依赖"（内核根本起不来）。

import (
	"testing"

	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	"github.com/JianFeeeee/HologramAgent/internal/plugin"
)

// TestRegistryOwnsIOManager：plghost 创建即自带 IOManager。
func TestRegistryOwnsIOManager(t *testing.T) {
	r := plugin.NewRegistry()
	iom := r.IOManager()
	if iom == nil {
		t.Fatal("★ NewRegistry 之后 IOManager() 仍为 nil —— " +
			"造主不是 plghost（device 装配期会报「IO 是 device 的资源池」却无处可取）")
	}
	// ② 稳定：多次取必须是同一份（通道登记表在里面，换一份等于丢掉全部通道）。
	if again := r.IOManager(); again != iom {
		t.Fatal("★ 两次 IOManager() 返回了不同实例 —— 通道登记表会被换掉（全部通道消失）")
	}
	// 通道登记表必须已经可用（device 的算定表依赖它）。
	if reg := iom.ChannelRegistry(); reg == nil {
		t.Fatal("★ IOManager 没有通道登记表（device 的 InputChannels 无从算定）")
	}
}

// TestSetIOManagerIsRejected：外部**不许**替换已存在的 IOManager。
//
// ★ 为什么这条重要：`SetIOManager` 曾是装配期的注入口。plghost 自己造了
// IO 之后，外部再调它就会把已注册的通道/设备整批换掉 —— 症状是
// "插件注册过的通道莫名消失"，而装配日志一切正常。
func TestSetIOManagerIsRejected(t *testing.T) {
	r := plugin.NewRegistry()
	orig := r.IOManager()
	if orig == nil {
		t.Fatal("前置失败：NewRegistry 未自带 IO")
	}
	other := agentIO.NewIOManager()
	r.SetIOManager(other)
	if r.IOManager() != orig {
		t.Fatal("★ 外部 SetIOManager 替换了 plghost 自带的 IO —— " +
			"已注册的通道/设备会被整批换掉（插件注册的通道莫名消失）")
	}
}
