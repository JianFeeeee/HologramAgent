package agent

// output.go —— 输出通道的**只读列表**工具（执行体已搬走）。
//
// ## 本文件为什么只剩这一个函数
//
// `output_send__<通道>` 的**声明与执行全部归 device**（见
// `internal/kernelmod/device/outchan.go`）：
//
//	声明  declDevice.Tools() → ch.Tools → 基座渲染（publictooldefs ②段）
//	执行  DeviceFace.Execute → dispatch → IOView.ExecuteToolCtx → declDevice.Execute
//
// 此前这里还躺着 `ExecuteOutputSendTool` / `sendOneOutput` /
// `ExecuteOutputSendHelp` / `parseOutputItems` 等 —— 它们是"基座替 device
// 干活"的形态：要读真实设备表、要跑实例阶段、要做密钥回填，三样都是 device
// 的事实。2026-12-06 全部删除（只留列表）。
//
// ★ 为什么保留列表：`output_list_channels` 是**诊断面**（模型问"我有哪些通道"），
//   它读 `VisibleChannels()`（经虚拟设备面、已按实例授权裁），不需要 device
//   的设备表/阶段/闸门，所以留在基座不构成倒挂。

import (
	"fmt"
	"strings"
)

// ExecuteOutputListChannels 列出**本实例可见**的输出通道（经虚拟设备面）。
func (a *Agent) ExecuteOutputListChannels() string {
	// ★ 经**面**列本实例可见的通道：`a.io.ListChannels()` 是全局表 ——
	//   子/受限实例会看见它用不了的通道。面的 `Channels()` 已按输出授权裁过，
	//   与本实例"能发出什么"是同一份答案。
	channels := a.VisibleChannels()
	if len(channels) == 0 {
		return "没有可用通道"
	}
	var parts []string
	parts = append(parts, "可用通道:")
	for _, ch := range channels {
		if ch.OutputCaps == 0 {
			continue
		}
		line := fmt.Sprintf("  - %s: [%s] %s", ch.Name, ch.OutputCaps.String(), ch.Description)
		if t, ok := a.ResolveOutputTarget(ch.Name); ok {
			line += fmt.Sprintf("（目标: %s / inputch %s）", orDash(t.AgentID), orDash(t.InputCh))
		}
		parts = append(parts, line)
		for _, t := range ch.Tools {
			parts = append(parts, fmt.Sprintf("     工具: %s - %s", t.Name, t.Description))
		}
	}
	return strings.Join(parts, "\n")
}
