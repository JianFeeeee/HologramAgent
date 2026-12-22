package agent

import (
	"log"
)

// cancelCurrentLLM 取消正在进行的 LLM 请求（若有）。
//
// 边界：它只停 LLM 流，**不停工具**。
func (a *Agent) CancelCurrentLLM() {
	a.llmMu.Lock()
	cancel := a.cancelLLM
	a.llmMu.Unlock()
	if cancel != nil {
		cancel()
		log.Printf("[agent] LLM request cancelled by preemption")
	}
}
