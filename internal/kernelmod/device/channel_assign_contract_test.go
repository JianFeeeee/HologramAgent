package device

// channel_assign_contract_test.go —— **通道划分入口在 device**（§7.7）。
//
// # 它钉什么
//
// 改造前 `Assign` / `Orphan` / `AssignAndDrainStash` 散在 rtchild(6) /
// resident(4) / 基座(8) 里直连 `ChannelRegistry`：
//
//	· 划分改的是**全局状态（Owner）**，却没有一个实例门禁
//	· 任何实例都能把**别人的**通道打成悬空 —— 对方仍在收输入，
//	  却突然发现 Owner 没了（症状：消息时有时无）
//
// 现在入口在 `DeviceView`（通道的正式管理者），语义与插件启停同构：
// **入口在 device，状态仍在 ChannelRegistry**。
//
// # 为什么是包内判据
//
// 要直接构造 `DeviceView`（算定视图 + IOView），而它不经公开装配就能造出来。
// 这是"判据能红"与"不造第二套假器"的折中：验的是真实 `DeviceView` 方法。
//
// # 落盘与通知
//
// 由登记表的 `SetOnChange` 钩子完成（device/mod.go），**不由调用方做**。
// 判据不重复验那条链（它已有 `TestNoSaveBeforeRestore` 等）。

import (
	"errors"
	"testing"

	"github.com/JianFeeeee/HologramAgent/internal/agent/agentreg"
	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi/model"
)

// newAssignableView 造一个带通道登记表的 DeviceView（只装通道这一面）。
func newAssignableView(t *testing.T, agentID string, channels ...agentIO.InputChannel) *DeviceView {
	t.Helper()
	iom := agentIO.NewIOManager()
	reg := iom.ChannelRegistry()
	if reg == nil {
		t.Fatal("IOManager 没有通道登记表")
	}
	for _, ch := range channels {
		if err := reg.Register(ch); err != nil {
			t.Fatalf("Register %q: %v", ch.Name, err)
		}
	}
	// 算定 inputs：本实例看得见的通道（这里等同于已注册的全部）。
	inputs := reg.List()
	// ★ 必须经**真实的 Device**派生视图，不能手搓一个 `&DeviceView{}`。
	//
	//   手搓的视图没有 `owner`，而判定"目标是不是我的子"要问
	//   `v.owner.agentIndex`（生产上由 agent 模块推注）—— 手搓版永远拿不到
	//   记录表，判据就会在"父划给子"这条上假红，或（更糟）假绿。
	owner := &Device{io: iom}
	return &DeviceView{
		io:      iom.VirtualIO(agentID, false, nil),
		agentID: agentID,
		inputs:  inputs,
		owner:   owner,
	}
}

// TestAssignChannelRejectsForeignTarget：不能把通道划给**陌生实例**。
//
// ★ 这是本轮补的门禁：改造前任何实例都能把通道划给任何 agentID，
// 包括它根本管辖不到的实例。
func TestAssignChannelRejectsForeignTarget(t *testing.T) {
	view := newAssignableView(t, "agent-a",
		agentIO.InputChannel{Name: "cli", Plugin: "cli"})

	// 划给自己：可以。
	if _, err := view.AssignChannel("cli", "agent-a", 0); err != nil {
		t.Fatalf("划给自己被拒: %v", err)
	}
	// 划给一个陌生实例：必须拒。
	if _, err := view.AssignChannel("cli", "stranger", 0); err == nil {
		t.Fatal("★ 通道被划给了一个本实例管辖不到的实例 —— 门禁没生效")
	}
}

// TestOrphanChannelRejectsForeignOwner：不能把**别人持有的**通道打成悬空。
//
// ★ 这条是本轮最重要的：改造前任何实例都能残掉别人的通道。
func TestOrphanChannelRejectsForeignOwner(t *testing.T) {
	view := newAssignableView(t, "agent-a",
		agentIO.InputChannel{Name: "cli", Plugin: "cli", Owner: "agent-b"})

	err := view.OrphanChannel("cli")
	if err == nil {
		t.Fatal("★ 别人持有的通道被本实例打成悬空了 —— " +
			"对方仍在收输入却突然失去归属（消息时有时无）")
	}

	// 对照：自己的通道可以释放。
	own := newAssignableView(t, "agent-a",
		agentIO.InputChannel{Name: "cli2", Plugin: "cli", Owner: "agent-a"})
	if err := own.OrphanChannel("cli2"); err != nil {
		t.Fatalf("释放自己持有的通道被拒: %v", err)
	}
}

// TestAssignChannelDrainsStash：划分必须**交出**悬空期间积压的事件。
//
// ★ 为什么单列：悬空期间输入写 stash、不丢。交接时把它们丢掉
// 等于"消息静默消失"（本仓实测过的形态）。返回值就是重投的依据。
func TestAssignChannelDrainsStash(t *testing.T) {
	view := newAssignableView(t, "agent-a",
		agentIO.InputChannel{Name: "cli", Plugin: "cli"})
	reg := view.io.Real().ChannelRegistry()

	// 悬空 → 灌两条进 stash。
	if err := reg.Orphan("cli"); err != nil {
		t.Fatalf("Orphan: %v", err)
	}
	if err := reg.Stash("cli", []*agentIO.InputEvent{{}, {}}); err != nil {
		t.Fatalf("Stash: %v", err)
	}

	drained, err := view.AssignChannel("cli", "agent-a", 0)
	if err != nil {
		t.Fatalf("AssignChannel: %v", err)
	}
	if len(drained) != 2 {
		t.Fatalf("★ 悬空期间积压的 %d 条事件没被交出（实得 %d）—— "+
			"交接时它们会静默消失", 2, len(drained))
	}
}

// TestAssignChannelWithCapabilityRejectsWrongCap：带能力校验的划分仍然生效。
//
// ★ 能力位由**调用方**给（device 不持有 agent 能力面）—— 这条钉住
// "把能力校验留在调用方"这个取舍没有把校验弄丢。
func TestAssignChannelWithCapabilityRejectsWrongCap(t *testing.T) {
	// 通道只声明 CapText，却要划成 rt 流 ⇒ 通道侧能力不足。
	view := newAssignableView(t, "agent-a",
		agentIO.InputChannel{
			Name: "plain", Plugin: "cli",
			Capabilities: agentIO.CapText,
		})

	err := view.AssignChannelWithCapability("plain", "agent-a", 0,
		agentIO.CapRT, agentIO.CapRT)
	if err == nil {
		t.Fatal("★ 通道缺 CapRT 却划成功了 —— 能力校验丢了")
	}
	if !errors.Is(err, agentIO.ErrChannelLacksCapability) {
		t.Fatalf("错误类型不对（应为 ErrChannelLacksCapability）: %v", err)
	}
}

// TestAssignChannelAllowsOwnChild：父把通道划给**自己的子**必须允许。
//
// ★ 这条是必须有的对照：本轮判据抓到的真实缺陷就是"门禁太严 ⇒
//
//	父划给子被拒 ⇒ resident/rtchild 创建全部失败"。
//
// 判据用**记录表的 ParentOf** 作为事实源（用户裁定 A），
// 而不是让 device 猜、也不是让调用方声明。
func TestAssignChannelAllowsOwnChild(t *testing.T) {
	// 记录表：kid 的父是 parent。
	reg := agentreg.New()
	if err := reg.Register(model.AgentRecord{ID: "kid", ParentID: "parent"}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	view := newAssignableView(t, "parent",
		agentIO.InputChannel{Name: "cli", Plugin: "cli"})
	// ★ 经 **owner** 注入（生产路径就是这样推注的：`SetAgentIndex` 写在 Device 上，
	//   判定时 `v.owner.agentIndex` 现取）。
	//   直接写视图字段是**错误的判据**：那个字段已不存在 —— 拷贝会让
	//   "推注晚于视图派生"的情况永远拿到 nil（真内核上就是这么坏的）。
	if view.owner == nil {
		t.Fatal("视图没有 owner（装配缺陷）")
	}
	view.owner.SetAgentIndex(reg)

	// 父划给子：允许（子尚未持有该通道 —— 这是创建期的常规路径）。
	if _, err := view.AssignChannel("cli", "kid", 0); err != nil {
		t.Fatalf("★ 父把通道划给自己的子被拒 —— resident/rtchild 创建会全部失败: %v", err)
	}

	// 对照：陌生人仍然被拒（否则门禁等于没有）。
	if _, err := view.AssignChannel("cli", "stranger", 0); err == nil {
		t.Fatal("★ 陌生实例被放行 —— 任何实例都能把通道甩给它管辖不到的对象")
	}
}
