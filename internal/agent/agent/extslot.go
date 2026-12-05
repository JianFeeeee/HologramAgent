package agent

// extslot.go —— **通用扩展槽**（docs §6）。
//
// ## 它是什么
//
//	内核持有【槽】—— 通用，不是某个能力专用
//	      ↑
//	被选中为主 agent 的类型，在 Initialize 里注册：
//	   · 一批**工具**（名字 / schema / 标记）
//	   · 它们的**处理钩子**（注册时逻辑即交出）
//	      ↓
//	这些工具进工具面，**任何 agent 都能调用**
//	      ↓
//	内核一视同仁处理：同路由 / 同安全闸 / 同并发判定标准 / 同超时 / 同脱敏
//	      ↓
//	调那个已交出的钩子 → 返回 map
//
// ## 三条硬规则（docs §6.2）
//
//  1. **只有被选中为主 agent 的那个类型才注册** —— 其他类型根本不注册
//  2. **处理逻辑在注册时交出**（钩子交出去，不回主 agent 的 agentloop）
//  3. 主 agent 在 `admin_child` 创建子 agent 时用参数**划定暴露哪些槽内工具**
//
// ## 为什么钩子交出去就不越界
//
// 「读谁的私有状态，就归谁执行」仍然成立 —— 槽内工具能被内核执行，
// 是因为钩子在注册时已经交出去了。内核只按统一的执行链调它，
// 不知道它背后读的是谁的图库。

import (
	"fmt"
	"strings"

	"github.com/JianFeeeee/HologramAgent/internal/agent/registry"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
)

// RegisterExtSlot 把一组槽内工具交给内核（主 agent 的 Initialize 调它）。
//
// ★ 基座**不写表**：写入口只有一个 —— `DeviceFace.RegisterExtSlot`
//
//	（2026-11-30，用户裁定"槽工具移入 device 管理"）。
//
// 此前这里自己调 `registry.RegisterToolReplace`，于是"谁持有工具表"又
// 变成两个答案（基座 + device），而 device 那份算定快照根本不知道表变了
// —— 症状是"槽工具注册成功，但对外清单里没有它"。
//
// 归属由**本实例 id** 给（device 不持有"谁是主 agent"的层级事实）。
func (a *Agent) RegisterExtSlot(tools []registry.Tool) error {
	if a == nil {
		return fmt.Errorf("agent: RegisterExtSlot 需要非 nil 的 agent")
	}
	for _, t := range tools {
		if strings.TrimSpace(t.Name) == "" {
			return fmt.Errorf("agent %s: 槽内工具缺名字", a.id)
		}
		if t.Handle == nil {
			return fmt.Errorf("agent %s: 槽内工具 %q 缺处理钩子（注册时必须交出逻辑）", a.id, t.Name)
		}
	}
	// ★ 槽工具注册是**全局写**（改真实工具表），不是"改我这个实例的看法"，
	//   所以它不需要**实例面** —— 需要的是 device 本体（FacDevice 设施）。
	//
	//   此前它经面写入，于是"Initialize 早于 MountSurface 挂面"这个装配顺序
	//   逼出一个 pendingExtSlots 缓冲（打补丁）。现在直接问设施，顺序无关。
	reg, err := a.slotRegistrar()
	if err != nil {
		return err
	}
	if reg == nil {
		// 无内核（单测/独立工具）：没有表可写，明确定义的状态。
		a.Logf("RegisterExtSlot: 无内核设施，%d 个槽工具未进表（独立使用可忽略）", len(tools))
		return nil
	}
	if err := reg.RegisterExtSlot(string(a.id), tools); err != nil {
		return fmt.Errorf("agent %s: 槽内工具注册失败: %w", a.id, err)
	}
	a.Logf("registered %d extension slot tool(s)", len(tools))
	return nil
}

// slotRegistrar 取 device 本体的槽工具写入口（未装配 ⇒ nil）。
//
// ★ 它是**内核设施**（FacDevice），与实例身份无关 —— 槽工具是全局能力。
func (a *Agent) slotRegistrar() (interface {
	RegisterExtSlot(ownerAgentID string, tools []registry.Tool) error
}, error) {
	ks := kstate.Get()
	if ks == nil {
		return nil, nil
	}
	impl, ok := ks.Require(kernelapi.FacDevice)
	if !ok || impl == nil {
		return nil, errDeviceFaceUnwired
	}
	reg, ok := impl.(interface {
		RegisterExtSlot(ownerAgentID string, tools []registry.Tool) error
	})
	if !ok {
		return nil, errDeviceFaceWrongContract
	}
	return reg, nil
}
