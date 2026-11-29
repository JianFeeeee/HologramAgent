package test

// device_base_independence_test.go —— **device 与基座互不依赖**
//（用户裁定 2026-11-27：「device 不该依赖 agent 类型」）。
//
// # 为什么这条判据是这套改造的核心
//
// 用户的目标形态是一句话：
//
//	内核设施之间只经 kernelapi 契约 + kstate 挂载点 + eventbus 协作。
//
// 而「device 是 tool + ch 的执行者，基座按 agentID 拉它的虚拟视图」这个
// 设计一旦成立，两条边就**必须同时为零**：
//
//	device → internal/agent/agent     （device 依赖 agent 类型 = 倒挂）
//	agent  → kernelmod/device         （基座依赖 device 实现 = 反向倒挂）
//
// 任何一条非零，都会让"契约在叶子、实现各自持有"退化成"两个包互相认识"。
// 本轮之前两条边的真实情况是：device → agent 主包**存在**（因为执行契约
// `AgentHandle`、`ToolCall`、`BatchResult` 住在基座），于是 `FacDevice`
// 只能被断言成 `*device.Device` 而无法被基座取用 —— 设施名有了、接口没有。
//
// 修法：契约下沉到叶子 `internal/agent/api`（零 Host 仓依赖）。
//
// # 判据为什么用 `go list -deps` 而不是扫源码
//
// 依赖闭包是**编译器**算出来的事实。扫源码只能看到"有没有这行 import"，
// 而真正决定隔离的是"闭包里有没有那个包"（间接 import 一样破坏隔离）。
// 本仓既有教训：用正则扫 `func LevelOf(` 换个换行就绕过。

import (
	"os/exec"
	"strings"
	"testing"
)

// TestDeviceDoesNotDependOnAgentBase：device 的依赖闭包里不许出现 agent 主包。
//
// 允许 device 依赖的 agent 侧包只有**叶子**：
//
//	internal/agent/api   契约（ToolCall / BatchResult / AgentHandle / ToolExecutor）
//	internal/agent/io    设备与通道的数据形态（零依赖叶子）
//	internal/agent/kit   工具执行的安全值与渲染（会连带 provider，但不是基座）
//
// 不允许的是 `internal/agent/agent` —— 那是**基座**（内核空间最上层 +
// syscall 提供者）。device 一旦依赖它，就成了"设备设施认识某个 agent 类型"，
// 而 device 服务全部实例、不该认识任何一个是哪种类型。
func TestDeviceDoesNotDependOnAgentBase(t *testing.T) {
	const devicePkg = "github.com/JianFeeeee/HologramAgent/internal/kernelmod/device"
	const forbidden = "github.com/JianFeeeee/HologramAgent/internal/agent/agent"

	out, err := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", devicePkg).Output()
	if err != nil {
		t.Fatalf("go list -deps %s: %v", devicePkg, err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(line) == forbidden {
			t.Fatalf("★ device 的依赖闭包里出现了基座 %s\n"+
				"  ⇒ 执行契约又回到基座了。ToolCall / BatchResult / AgentHandle /\n"+
				"    ToolExecutor 必须住在 internal/agent/api（零内部依赖叶子）。",
				forbidden)
		}
	}
}

// TestAgentBaseDoesNotDependOnDeviceModule：基座的依赖闭包里不许出现 device。
//
// ★ 这条与上一条是**同一个设计的两个方向**，但反例的后果不同：
//
//	device → agent   ⇒ device 成了某个 agent 类型的设备，服务全部实例不可能
//	agent  → device  ⇒ 基座必须 import 实现包才能用 `FacDevice`，
//	                   于是"设施经 kstate 取用"退化成"编译期写死实现"
//
// 基座取虚拟 device 的唯一合法方式：`Require(FacDevice)` 后断言成
// **窄契约** `kernelapi.VirtualDeviceDeriver` / `kernelapi.DeviceFace`。
func TestAgentBaseDoesNotDependOnDeviceModule(t *testing.T) {
	const agentPkg = "github.com/JianFeeeee/HologramAgent/internal/agent/agent"
	const forbidden = "github.com/JianFeeeee/HologramAgent/internal/kernelmod/device"

	out, err := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", agentPkg).Output()
	if err != nil {
		t.Fatalf("go list -deps %s: %v", agentPkg, err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(line) == forbidden {
			t.Fatalf("★ 基座的依赖闭包里出现了 %s\n"+
				"  ⇒ 基座绕过 kstate 直接用了 device 实现。取用口必须只有\n"+
				"    Require(FacDevice) + 断言 kernelapi.VirtualDeviceDeriver。",
				forbidden)
		}
	}
}

// TestExecContractLivesInLeafPackage：执行契约必须住在叶子包里。
//
// 判据是"叶子性"，不是"文件存在"：`internal/agent/api` 的依赖闭包里
// **不许有任何本仓 internal/**（pubsdk 是公开 SDK，不属于本仓）。
//
// ★ 为什么钉这一条：契约能下沉的前提就是它不依赖任何人。若将来有人往
// `agent/api` 里加一个 import 指向 `internal/sdk` 或 `internal/kit`，
// 依赖链会绕回基座/内核，device → agent 那条边会**悄悄复活** ——
// 而上面两条判据那时仍然绿（因为闭包里出现的是中间包，不是基座本身）。
func TestExecContractLivesInLeafPackage(t *testing.T) {
	const contractPkg = "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	const selfModule = "github.com/JianFeeeee/HologramAgent/internal/"

	out, err := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", contractPkg).Output()
	if err != nil {
		t.Fatalf("go list -deps %s: %v", contractPkg, err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == contractPkg {
			continue
		}
		if strings.HasPrefix(line, selfModule) {
			t.Fatalf("★ 执行契约包 %s 依赖了本仓内部包 %s\n"+
				"  ⇒ 它不再是叶子，device 与基座之间的独立通道被打破。\n"+
				"    契约包只许依赖 stdlib + 公开 SDK（pubsdk）。",
				contractPkg, line)
		}
	}
}
