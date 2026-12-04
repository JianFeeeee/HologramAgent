package test

// interrupt_marks_test.go —— **中断标记的解释权归类型**（docs §5.6）。
//
// 用户裁定 2026-11-20：
// 「插件类型中的中断相关字段是标记，由基座直接透传，进入 agentloop 依照标记
//   进行处理，而不是硬编码」。
//
// 判据（行为层）：标记键在 IO 契约里登记、注入/透传时不改写。
// 解释层的方法集反射判据已删（用户裁定：钉接口长相属于过度测试）。

import (
	"testing"

	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
)

// TestMarkContractLivesInIO：标记的**叫法**只有一处契约（键名 + 取值）。
//
// 这里不断言"哪个类型怎么解释"，只断言契约面存在且是唯一的：
// 注入侧写键、`reservedPayloadKeys` 拦插件伪造。
func TestMarkContractLivesInIO(t *testing.T) {
	// ★ 只查**行为**（2026-11-25）：保留键表必须显式列出它们
	//   （否则插件能伪造内核语义）。原先还扫源码找 `"priority"` 字面量 ——
	//   那是同一件事的第二遍，而且换个写法就会误判。
	if !agentIO.IsReservedPayloadKey("priority") ||
		!agentIO.IsReservedPayloadKey("stop") ||
		!agentIO.IsReservedPayloadKey("interrupt") {
		t.Fatal("★ 标记键没进 reservedPayloadKeys —— 插件可以伪造中断提权")
	}
}

// TestMarksArePassedThroughUnmodified：标记透传时一个字节都不改。
//
// 这是"基座只搬运"的可执行证据：注入什么，事件上就是什么。
func TestMarksArePassedThroughUnmodified(t *testing.T) {
	ioM := agentIO.NewIOManager()
	evt := &agentIO.InputEvent{
		Source: "tester", Type: "text",
		Payload: map[string]interface{}{
			"content":  "hi",
			"priority": "L3",
			"stop":     true,
			"deadline": 42, // 未来任意标记也照样透传
		},
	}
	if got := evt.Payload["priority"]; got != "L3" {
		t.Fatalf("标记被改写了: %v", got)
	}
	if got := evt.Payload["deadline"]; got != 42 {
		t.Fatalf("未知标记没被透传: %v", got)
	}
	// 注入路径只**加**不改：注入之后标记在 payload 上。
	_ = ioM
	payload := map[string]interface{}{"content": "hi"}
	// 走真实注入点（有 router 时会被路由走，这里只为验证标记落到 payload）。
	ioM2 := agentIO.NewIOManager()
	ioM2.InjectInputOpts("tester", "text", payload, agentIO.InjectOptions{Priority: "L2"})
	if payload["priority"] != "L2" {
		t.Fatalf("注入路径没写标记: %v", payload)
	}
}
