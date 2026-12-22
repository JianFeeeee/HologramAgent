package resident

// 驻留子的**工具面**（对照设计 §7 控制面与 §8 处理表）。
//
//	父 → 子   admin_child(type, action, meta, arg) + admin_child_help + admin_child_list
//	子 → 父   CallParent(level, kind, text, meta)

import (
	"github.com/JianFeeeee/HologramAgent/internal/agent/agent"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi/model"
	"path/filepath"
	"strings"

	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
)

func strArg(tc agentAPI.ToolCall, key string) string {
	s, _ := tc.Arguments[key].(string)
	return strings.TrimSpace(s)
}

func splitArg(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// reclaimKeepAll 是回收时的默认策略：把子 temp 的活跃记录全部纳入主记忆
// （"哪些纳入"由父的模型决定——这里给的是"全要"这一档）。
func reclaimKeepAll(_ []InputchRecord, triples []model.Triple) []model.Triple {
	return triples
}

// residualPolicyOf 从工具参数读残余任务的处置策略（keep/drop）。
//
// 默认 keep：父没明确说丢时，一律转回自己而不是丢弃。
// "宁可多做一件，不可默默丢一条"——吞掉一条输入比多处理一条更糟。
func residualPolicyOf(tc agentAPI.ToolCall) ResidualPolicy {
	switch strings.ToLower(strArg(tc, "residual")) {
	case "drop", "discard":
		return ResidualDrop
	case "stash", "park":
		// 暂存到原通道，等通道被接回时放出。
		return ResidualStash
	case "takeover", "take_over", "take":
		return ResidualTakeover
	default:
		return ResidualKeep
	}
}

// channelDispositionOf 从工具参数读**通道**的处置方式。
//
// 但它们现在与 orphan 完全同义，不再声称有额外语义。
func channelDispositionOf(tc agentAPI.ToolCall) ChannelDisposition {
	switch strings.ToLower(strArg(tc, "channels")) {
	case "handover", "takeover", "take_over", "take":
		return ChannelHandover
	default:
		// orphan / suspend / park / 空 —— 都是悬空。
		return ChannelOrphan
	}
}

// handoverTargetOf 读交接目标（空 = 父自己）。
//
// 为什么单独一个字段：`channels` 是**处置方式**，目标 agent 是另一件事。
// 塞进同一个字符串（"handover:res_1"）会让参数解析变成字符串切片游戏，
// 且模型很容易写错分隔符。分开更不容易错。
func handoverTargetOf(tc agentAPI.ToolCall) string {
	return strings.TrimSpace(strArg(tc, "channel_target"))
}

func intArg(tc agentAPI.ToolCall, key string) int {
	switch v := tc.Arguments[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return 0
}

// childInboundChannelHint 是给子看的"父会怎么把消息投给你"的提示（不参与调度）。
func childInboundChannelHint(a *agent.Agent) string { return "sub/" + string(a.ID()) }

// residentTempDir 返回某个驻留子 temp 存储所在目录（销毁时连同目录丢弃）。
func residentTempDir(tempPath string) string { return filepath.Dir(tempPath) }

var _ = agentIO.InputChannel{} // 保持 agentIO 依赖（工具面未来会用通道登记）
