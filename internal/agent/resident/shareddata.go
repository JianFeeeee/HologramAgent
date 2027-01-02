package resident

// shareddata.go —— 驻留子类型的自描述共享数据（状态面 `"resident"` 段）。
// ★ 归属：驻留子的运行状态属于本类型，resident 包自己注册 provider；
// mainagent/基座都不 import resident，也不解释这段 payload。
// 基座只把它封进共享数据段（固定头：类型名/版本/长度/CRC），同时把 JSON payload
// 作为 `sections["resident"]` 兼容暴露给现有状态消费方。

import (
	"encoding/json"
	"time"

	"github.com/JianFeeeee/HologramAgent/internal/agent/agent"
)

func init() {
	if err := agent.RegisterSharedData(kindResident, agent.SharedDataFormatJSON, 1, residentSharedData); err != nil {
		panic("agent/resident: " + err.Error())
	}
}

// residentSharedData 返回根 agent 下全部驻留子的运行时视图。
// 无驻留子时返回空数组而不是 null（消费方直接按数组解码）。
func residentSharedData(root *agent.Agent) ([]byte, error) {
	if root == nil {
		return []byte("[]"), nil
	}
	infos := Wrap(root).Residents()
	out := make([]agent.ResidentStatus, 0, len(infos))
	for _, info := range infos {
		rs := agent.ResidentStatus{
			ID:                info.ID,
			State:             info.State,
			Rounds:            info.Rounds,
			ContextFull:       info.ContextFull,
			InputChs:          append([]string(nil), info.InputChs...),
			AllowedOutputs:    append([]string(nil), info.AllowedOutputs...),
			InputChTable:      info.TableSize,
			OffloadOwned:      info.OffloadOwned,
			ReadyQueueDepth:   info.SchedReady,
			PendingInterrupts: info.SchedPending,
			SuspendStack:      info.SchedStack,
			InterruptQueues:   info.SchedQueues,
		}
		if !info.CreatedAt.IsZero() {
			rs.CreatedAt = info.CreatedAt.Format(time.RFC3339)
		}
		out = append(out, rs)
	}
	return json.Marshal(out)
}
