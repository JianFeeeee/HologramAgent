package webui

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"encoding/json"
	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	safeclose "github.com/JianFeeeee/HologramAgent/internal/safeclose"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
	"net/http"
)

// 对话面：聊天消息模型与内存历史、SSE 事件订阅、对话与历史接口。
//
// 持久化在 history.go（独立文件，位置由插件设置 history_file 决定）。

type ChatMsg struct {
	Role             string         `json:"role"`
	Content          string         `json:"content"`
	ReasoningContent string         `json:"reasoning_content,omitempty"`
	ToolCalls        []ChatToolCall `json:"tool_calls,omitempty"`
	Source           string         `json:"source,omitempty"`
	Time             string         `json:"time"`
	// Seq 是服务端分配的**单调递增**序号，作为增量查询游标
	// （GET /chat/history?after=<seq>）与前端列表的稳定 key。
	//
	// 为什么不能用下标：chatHistory 有上限（maxChatHistory=200），超出从头丢，
	// 下标会整体前移 —— 拿它当游标要么重复要么漏消息。seq 只增不减，且随
	// 记录一起落盘，重启后编号不重置。
	Seq int64 `json:"seq"`
	// Attachment 附件输出（output_send__webui type=image/file）：
	// image 前端内联展示，file 渲染下载卡片。nil 表示纯文本消息。
	Attachment *Attachment `json:"attachment,omitempty"`
	// AgentID / AgentType / IsChild 标明**这条消息属于哪个 agent**。
	//
	// 同一内核里主 agent 与子 agent 并发跑，各自的文本与 toolcall 是
	// **不同的现场**。不带这三个字段，历史只能把所有 agent 的输出混成一条流 ——
	// 看起来像一个 agent 在同时干两件事，且无从知道"这句话是谁说的"。
	//
	// 值由基座填（`StageContext.AgentID/AgentType/IsChild`），webui 只转发。
	// 前端据此支持「统一显示」（默认，带 agent 标注）与「按 agent 视图」。
	AgentID   string `json:"agent_id,omitempty"`
	AgentType string `json:"agent_type,omitempty"`
	IsChild   bool   `json:"is_child,omitempty"`

	// Blocks 是**按时序**的内容块序列：正文段与工具调用交替出现。
	//
	// ★ 为何需要它（用户裁定 2026-12-06）：此前渲染固定为「推理卡 + 全部工具卡
	//   + 正文」，于是工具调用全堆在正文之上、彼此聚成一坨，看不出真实执行顺序
	//   （agent 实际是 思考→调工具→看结果→再思考→…）。Blocks 记录每段内容
	//   出现的先后，前端按序渲染即可还原时序。
	//
	// 兼容：旧记录没有 Blocks（空），前端回退到 rc+tcs+content 的老渲染。
	Blocks []ChatBlock `json:"blocks,omitempty"`
}

// ChatBlock 是一条消息内**按时序**的一段内容。
//   - kind="text"：一段正文（Text）
//   - kind="tool"：一次工具调用（CallID 指向 ToolCalls 里的同 id 项）
type ChatBlock struct {
	Kind   string `json:"kind"` // "text" | "tool"
	Text   string `json:"text,omitempty"`
	CallID string `json:"call_id,omitempty"`
}

// Attachment 描述一条附件消息（与 SSE agent_output 事件的 output_type/url/size 对应）。
type Attachment struct {
	Type string `json:"type"`           // "image" | "file"
	URL  string `json:"url"`            // /files/<name> 或远程 http(s) URL
	Size int64  `json:"size,omitempty"` // 字节数（远程 URL 为 0）
	Name string `json:"name,omitempty"` // 展示用文件名
}

type ChatToolCall struct {
	// CallID 是这次工具调用的**唯一标识**（LLM 给的 id）。
	//
	// ★ 为何必须有：on_toolcall（执行前）先追加一条卡，after_toolcall（执行后）
	//   要把结果回填到**同一条**。没它只能按名字找，而同一个工具一轮里可能调
	//   多次（admin_child_help 调两次），按名字回填会串到前一条上。
	CallID string      `json:"call_id,omitempty"`
	Tool   string      `json:"tool"`
	Name   string      `json:"name,omitempty"`
	Args   interface{} `json:"args,omitempty"`
	Result interface{} `json:"result,omitempty"`
	Status string      `json:"status,omitempty"`
	Plugin string      `json:"plugin,omitempty"`
}

// defaultChatHistoryLimit 是 /chat/history 不带 limit 时默认返回的页大小。
const defaultChatHistoryLimit = 40

const maxChatHistory = 200

// ===== client_msg_id 去重（防 GUI 断线重连/超时重试导致的消息重放）=====
// GUI 端每条发送消息带唯一 client_msg_id；服务端按 ID 单飞（singleflight）：
// 首次请求正常注入 agent，同 ID 重放等待首次结果并直接复用，不再重复处理。

const maxChatMsgCache = 256

type chatMsgEntry struct {
	done     chan struct{}
	doneOnce sync.Once // close 纪律：见 internal/safeclose
	resp     *agentIO.OutputEvent
}

func (h *Handler) claimChatMsg(id string) (*chatMsgEntry, bool) {
	h.chatMsgMu.Lock()
	defer h.chatMsgMu.Unlock()
	if e, ok := h.chatMsgCache[id]; ok {
		return e, true
	}
	e := &chatMsgEntry{done: make(chan struct{})}
	h.chatMsgCache[id] = e
	h.chatMsgOrder = append(h.chatMsgOrder, id)
	if len(h.chatMsgOrder) > maxChatMsgCache {
		old := h.chatMsgOrder[0]
		h.chatMsgOrder = h.chatMsgOrder[1:]
		delete(h.chatMsgCache, old)
	}
	return e, false
}

// completeChatMsg 记录首次处理结果并唤醒所有等待的同 ID 重放请求。
func (h *Handler) completeChatMsg(e *chatMsgEntry, resp *agentIO.OutputEvent) {
	e.resp = resp
	// 幂等（本仓 close 纪律）：同一 chat ID 若重复完成（重放/重试），
	// 裸 close 会 panic。e.done 是"等待者被唤醒"的信号，重复唤醒无意义。
	safeclose.Safe(&e.doneOnce, e.done)
}

func (h *Handler) loadChatHistory() {
	if h.history == nil {
		return
	}
	msgs := h.history.LoadWithMigration(h.settings)
	if len(msgs) == 0 {
		return
	}
	h.chatMu.Lock()
	h.chatHistory = msgs
	// 老记录没有 seq（本字段是后加的）：补成 1..n 并把计数器顶到最大。
	// 只补缺失的，已有序号原样保留 —— 重启不能重编号，否则客户端的 after 游标
	// 会指向另一条消息。
	var maxSeq int64
	for i := range h.chatHistory {
		if h.chatHistory[i].Seq > maxSeq {
			maxSeq = h.chatHistory[i].Seq
		}
	}
	for i := range h.chatHistory {
		if h.chatHistory[i].Seq == 0 {
			maxSeq++
			h.chatHistory[i].Seq = maxSeq
		}
	}
	h.chatSeq = maxSeq
	h.chatMu.Unlock()
}

// subscribeChatEvents 捕获所有通道（cli/qq/webui 等）的对话轮次，
// 与 handleChat 的注入一起构成完整的全通道对话历史。
func (h *Handler) subscribeChatEvents() {
	if h.sdk == nil {
		return
	}
	// ★ 全通道对话历史改由 **on_input 阶段钩子**捕获（docs §9.2 第 1 行）。
	//
	// 此前订阅 `EventRawInput`：那条事件由内核在输入进队列时发到总线，
	// 而"用户说了什么"是 **agent 的状态**，不是内核事实。现在走 stage ——
	// 所有通道的输入都会经过 on_input（无论哪个 agent 接手）。
	//
	// payload 形状沿用原事件的键（content / source / upload_*），
	// 下面的解析逻辑一行不改。
	h.sdk.RegisterStage(sdk.StageOnInput, func(ctx *sdk.StageContext) error {
		payload := map[string]interface{}{"content": ctx.RawMessage}
		for k, v := range ctx.Extra {
			payload[k] = v
		}
		content, _ := payload["content"].(string)
		source, _ := payload["source"].(string)
		// 用户上传的附件（handleChatFile 注入的 payload 携带 upload_* 字段）
		var att *Attachment
		if url, _ := payload["upload_url"].(string); url != "" {
			ut, _ := payload["upload_type"].(string)
			var size int64
			switch v := payload["upload_size"].(type) {
			case int64:
				size = v
			case float64:
				size = int64(v)
			}
			name, _ := payload["upload_name"].(string)
			att = &Attachment{Type: ut, URL: url, Size: size, Name: name}
		}
		if content == "" {
			return nil
		}
		h.chatMu.Lock()
		h.setPendingIdxAt(ctx.AgentID, -1)
		h.chatMu.Unlock()
		h.addChatMsg(ChatMsg{
			Role:       "user",
			Content:    content,
			Source:     source,
			Time:       time.Now().Format(time.RFC3339),
			Attachment: att,
			AgentID:    ctx.AgentID,
			AgentType:  ctx.AgentType,
			IsChild:    ctx.IsChild,
		})
		// 拓扑动画：只推通道名与来源，不背正文（用户消息可能几 KB）。
		if source != "" {
			h.sendToStreams("channel_input", fmt.Sprintf("ci-%d", time.Now().UnixNano()),
				func() string {
					b, _ := json.Marshal(map[string]interface{}{
						"type":      "channel_input",
						"source":    source,
						"timestamp": time.Now().Unix(),
					})
					return string(b)
				}())
		}
		return nil
	})
	// ★ 工具调用改走 **on_toolcall 阶段**（2026-11-26）：内核执行链握着
	//   "正在执行哪个工具 + 参数"时触发它。原先订阅 `EventToolCall` 总线事件
	//   是**老路径** —— 那条事件早已没有任何发布者，订阅方收的永远是空。
	//
	//   走 stage 的好处与 on_input 同：这里拿到的是执行现场（工具名、参数），
	//   而且只对**经过本 agent 的**工具生效（不需要自己按 channel 过滤）。
	h.sdk.RegisterStage(sdk.StageOnToolcall, func(ctx *sdk.StageContext) error {
		if ctx == nil || len(ctx.ToolCalls) == 0 {
			return nil
		}
		tc0 := ctx.ToolCalls[0]
		if tc0.Name == "" {
			return nil
		}
		if ch, _ := ctx.Extra["output_channel"].(string); ch == "_consolidation_" {
			return nil
		}
		tool := tc0.Name
		log.Printf("[webui][on_toolcall] agent=%q tool=%q callid=%q", ctx.AgentID, tool, tc0.ID)
		// 终端视图归并（cmd_run 历史 / terminal_create 归并）：原先订阅
		// EventToolCall 的那段逻辑搬到这里 —— 数据来源换成 stage ctx。
		h.termView.OnToolCall(map[string]interface{}{
			"tool":     tool,
			"args":     tc0.Arguments,
			"plugin":   tc0.Plugin,
			"agent_id": ctx.AgentID, // 终端/命令按 agent 归属（2026-12-06）
		})
		args := interface{}(tc0.Arguments)
		tc := ChatToolCall{
			CallID: tc0.ID,
			Tool:   tool,
			Name:   tool,
			Args:   args,
			// ★ 执行前阶段没有结果：状态置 "running"（不再谎报 "ok"）。
			// 前端按「无 result && status!="denied"」判“调用中”，真实结果
			// 由 after_toolcall 阶段回填（见下）。
			Status: "running",
			Plugin: tc0.Plugin,
		}
		h.chatMu.Lock()
		// ★ 优先挂到该 agent 的"进行中"消息；若已无进行中消息（正文已落地、
		//   或工具迟迟才来），则回溯**该 agent 最近一条 assistant 消息**追加，
		//   而不是新建一条——否则每个 toolcall 都开一条新消息，卡片被撕成
		//   一列孤立的「调用中」块（正是用户看到的现象）。
		msg := h.pendingAssistantLockedFor(ctx.AgentID)
		if msg == nil {
			// 回溯**本轮**的 assistant：遇到 user（本轮输入边界）就停，
			// 绝不跨过本轮 user 去挂到上一轮的旧 assistant 上（否则工具卡会
			// 被塞进历史深处的旧消息，当前这轮看起来"没有工具调用"）。
			for mi := len(h.chatHistory) - 1; mi >= 0 && mi >= len(h.chatHistory)-30; mi-- {
				m := &h.chatHistory[mi]
				if m.Role == "user" {
					break
				}
				if m.Role == "assistant" && m.AgentID == ctx.AgentID {
					msg = m
					break
				}
			}
		}
		if msg == nil {
			h.chatHistory = append(h.chatHistory, ChatMsg{Role: "assistant", Seq: h.bumpSeqLocked(), Time: time.Now().Format(time.RFC3339), AgentID: ctx.AgentID, AgentType: ctx.AgentType, IsChild: ctx.IsChild})
			h.setPendingIdxAt(ctx.AgentID, len(h.chatHistory)-1)
			msg = &h.chatHistory[len(h.chatHistory)-1]
		}
		msg.ToolCalls = append(msg.ToolCalls, tc)
		// 时序块：追加一个 tool 块（CallID 指向上面这条工具卡）。
		msg.Blocks = append(msg.Blocks, ChatBlock{Kind: "tool", CallID: tc.CallID})
		h.persistChatLocked()
		h.chatMu.Unlock()
		return nil
	})
	// ★ 工具结果回填 **after_toolcall 阶段**（2026-12-06）：on_toolcall 是执行前，
	//   拿不到结果；结果只在 after_toolcall 的 ctx.ToolResults 里。按 call_id
	//   定位同一条卡，写回 result 与终态（ok / error）。这样卡片才会从「调用中」
	//   收尾为「完成/失败」并显示结果。
	h.sdk.RegisterStage(sdk.StageAfterToolcall, func(ctx *sdk.StageContext) error {
		if ctx == nil || len(ctx.ToolCalls) == 0 || len(ctx.ToolResults) == 0 {
			return nil
		}
		tc0 := ctx.ToolCalls[0]
		tr0 := ctx.ToolResults[0]
		if tc0.Name == "" {
			return nil
		}
		if ch, _ := ctx.Extra["output_channel"].(string); ch == "_consolidation_" {
			return nil
		}
		status := "ok"
		if !tr0.Success {
			status = "error"
		}
		h.chatMu.Lock()
		// ★ 按 call_id 在**最近的历史消息里全局查找**回填，不依赖"进行中的
		//   assistant 消息"。
		//
		//   为何不能只用 pendingAssistantLockedFor：正文（output 阶段）一旦
		//   回填 msg.Content，就 setPendingIdxAt("",-1) 把进行中槽清空；而
		//   admin_child 这类工具**耗时长**（要创建子 agent），其 after_toolcall
		//   往往在正文已流式落地之后才回来 ⇒ pending 为空 ⇒ 结果无处回填 ⇒
		//   卡片永远停在「调用中」。多个同名 admin_child 并行时更糟。
		//
		//   在最近 30 条里按 call_id 反查（含已完成消息），命中即回填；无 call_id
		//   的旧路径退化为"按名字找最后一条仍 running 的卡"。
		var target *ChatToolCall
		if tc0.ID != "" {
			for mi := len(h.chatHistory) - 1; mi >= 0 && mi >= len(h.chatHistory)-30; mi-- {
				m := &h.chatHistory[mi]
				for ti := range m.ToolCalls {
					if m.ToolCalls[ti].CallID == tc0.ID {
						target = &m.ToolCalls[ti]
						break
					}
				}
				if target != nil {
					break
				}
			}
		}
		if target != nil {
			target.Result = tr0.Result
			target.Status = status
			h.persistChatLocked()
		} else if tc0.ID == "" {
			// 无 call_id：按名字找最近一条仍 running 的卡回填。
			for mi := len(h.chatHistory) - 1; mi >= 0 && mi >= len(h.chatHistory)-30 && target == nil; mi-- {
				m := &h.chatHistory[mi]
				for ti := len(m.ToolCalls) - 1; ti >= 0; ti-- {
					if (m.ToolCalls[ti].Tool == tc0.Name || m.ToolCalls[ti].Name == tc0.Name) && m.ToolCalls[ti].Status == "running" {
						target = &m.ToolCalls[ti]
						break
					}
				}
			}
			if target != nil {
				target.Result = tr0.Result
				target.Status = status
				h.persistChatLocked()
			}
		}
		h.chatMu.Unlock()
		return nil
	})
	h.sdk.Subscribe(sdk.EventReasoning, func(ev *sdk.Event) {
		content, _ := ev.Payload["content"].(string)
		if content == "" {
			return
		}
		channel, _ := ev.Payload["channel"].(string)
		if channel == "_consolidation_" {
			return
		}
		// reasoning 事件带 agent 身份吗？内核发 EventReasoning 时若带 agent_id
		// 则用它，否则落到默认槽（主 agent）。
		agentID, _ := ev.Payload["agent_id"].(string)
		agentType, _ := ev.Payload["agent_type"].(string)
		isChild, _ := ev.Payload["is_child"].(bool)
		h.chatMu.Lock()
		msg := h.pendingAssistantLockedFor(agentID)
		if msg == nil {
			h.chatHistory = append(h.chatHistory, ChatMsg{Role: "assistant", Seq: h.bumpSeqLocked(), Time: time.Now().Format(time.RFC3339), AgentID: agentID, AgentType: agentType, IsChild: isChild})
			h.setPendingIdxAt(agentID, len(h.chatHistory)-1)
			msg = &h.chatHistory[len(h.chatHistory)-1]
		}
		msg.ReasoningContent += content
		h.persistChatLocked()
		h.chatMu.Unlock()
	})

}

// pendingAssistantLocked 返回 chatHistory 中当前进行中的 assistant 消息（主/默认槽，已持 chatMu）。
// 仅当最后一条是 assistant 且尚未产出最终内容时视为进行中，避免跨轮次误合并。
func (h *Handler) pendingAssistantLocked() *ChatMsg {
	return h.pendingAssistantLockedFor("")
}

// pendingAssistantLockedFor 按 agentID 返回进行中的 assistant 消息（空 = 主/默认槽）。
func (h *Handler) pendingAssistantLockedFor(agentID string) *ChatMsg {
	idx := h.pendingIdxFor(agentID)
	if idx < 0 || idx >= len(h.chatHistory) {
		return nil
	}
	msg := &h.chatHistory[idx]
	if msg.Role != "assistant" || msg.Content != "" {
		return nil
	}
	return msg
}

// pendingIdxFor 读某 agent 的进行中 assistant 索引（空 = 主/默认槽）。
func (h *Handler) pendingIdxFor(agentID string) int {
	if agentID == "" {
		return h.pendingIdx
	}
	if h.pendingIdxByAgent == nil {
		return -1
	}
	if v, ok := h.pendingIdxByAgent[agentID]; ok {
		return v
	}
	return -1
}

// setPendingIdxAt 写某 agent 的进行中 assistant 索引（-1 = 无；空 = 主/默认槽）。
// 主/默认槽写回 pendingIdx（兼容既有调用），其余进 per-agent map。
func (h *Handler) setPendingIdxAt(agentID string, idx int) {
	if agentID == "" {
		h.pendingIdx = idx
		return
	}
	if h.pendingIdxByAgent == nil {
		h.pendingIdxByAgent = make(map[string]int)
	}
	if idx < 0 {
		delete(h.pendingIdxByAgent, agentID)
		return
	}
	h.pendingIdxByAgent[agentID] = idx
}

// shiftPendingLocked 在历史被裁剪 drop 条后，把所有 pending 索引前移。
// 调用方须持 chatMu。
func (h *Handler) shiftPendingLocked(drop int) {
	if h.pendingIdx >= 0 {
		h.pendingIdx -= drop
		if h.pendingIdx < 0 {
			h.pendingIdx = -1
		}
	}
	for k, v := range h.pendingIdxByAgent {
		v -= drop
		if v < 0 {
			delete(h.pendingIdxByAgent, k)
		} else {
			h.pendingIdxByAgent[k] = v
		}
	}
}

// chatSaveThrottle 控制写盘频率：变更后延迟这么久落盘，合并连续更新。
const chatSaveThrottle = 3 * time.Second

// chatSaveMaxDelay 是连续写入时的强制落盘上限：聊天再密也不超过这么久。
const chatSaveMaxDelay = 10 * time.Second

// persistChatLocked 标记聊天记录待写盘（调用方已持 chatMu）。
//
// 真正的写盘在 chatPersistLoop 里做，并带节流：原先这里是**每条消息都整段
// 重写一次记录文件**，而一轮对话会触发多次（用户消息、每个工具事件、收尾消息）——
// 200 条上限下文件可达数 MB，于是单轮就放大出几十 MB 写。
func (h *Handler) persistChatLocked() {
	if h.history == nil {
		return
	}
	if !h.chatDirty {
		h.chatDirtySince = time.Now()
	}
	h.chatDirty = true
	select {
	case h.chatSaveWake <- struct{}{}:
	default: // 已有待处理信号，合并即可
	}
}

// chatPersistLoop 把聊天记录按节流节奏落盘，直到 Close。
func (h *Handler) chatPersistLoop() {
	// 幂等（本仓 close 纪律）：本循环理论上只跑一次，但循环可能在
	// 重载/重建 handler 时被再次启动 ⇒ 裸 close 会 panic。
	var loopDoneOnce sync.Once
	defer safeclose.Safe(&loopDoneOnce, h.chatLoopDone)
	timer := time.NewTimer(chatSaveThrottle)
	timer.Stop()
	defer timer.Stop()
	for {
		select {
		case <-h.chatStop:
			h.flushChat() // 关停前把最后一次变更写下去
			return
		case <-h.chatSaveWake:
			delay := chatSaveThrottle
			h.chatMu.Lock()
			if !h.chatDirtySince.IsZero() {
				if left := chatSaveMaxDelay - time.Since(h.chatDirtySince); left < delay {
					if left < 0 {
						left = 0
					}
					delay = left
				}
			}
			h.chatMu.Unlock()
			timer.Reset(delay)
		case <-timer.C:
			h.flushChat()
		}
	}
}

// flushChat 把当前聊天记录快照写盘。文件 IO 不持 chatMu（快照拷出来再写），
// 写失败则重新标脏，等下一轮重试。
func (h *Handler) flushChat() {
	if h.history == nil {
		return
	}
	h.chatMu.Lock()
	if !h.chatDirty {
		h.chatMu.Unlock()
		return
	}
	h.chatDirty = false
	h.chatDirtySince = time.Time{}
	msgs := make([]ChatMsg, len(h.chatHistory))
	copy(msgs, h.chatHistory)
	h.chatMu.Unlock()

	if err := h.history.Save(msgs); err != nil {
		log.Printf("[webui] writing chat history %s failed (will retry later): %v", h.history.Path(), err)
		h.chatMu.Lock()
		h.chatDirty = true
		if h.chatDirtySince.IsZero() {
			h.chatDirtySince = time.Now()
		}
		h.chatMu.Unlock()
	}
}

// Close 停掉写盘协程并把最后一次变更落盘（幂等）。
// 由插件 Stop 调用；不这样做会丢掉最后一轮对话。
func (h *Handler) Close() {
	h.chatCloseOnce.Do(func() {
		// 先退订事件总线：插件被 disable/reload 时必须解绑，
		// 否则闭包继续持有 Handler（泄漏）并往已关闭的视图里写。
		for _, unsub := range h.termUnsubs {
			if unsub != nil {
				unsub()
			}
		}
		h.termUnsubs = nil

		safeclose.Safe(&h.chatStopOnce2, h.chatStop)
		<-h.chatLoopDone
	})
}

func (h *Handler) bumpSeqLocked() int64 {
	h.chatSeq++
	return h.chatSeq
}

func (h *Handler) addChatMsg(msg ChatMsg) {
	h.chatMu.Lock()
	msg.Seq = h.bumpSeqLocked()
	h.chatHistory = append(h.chatHistory, msg)
	if len(h.chatHistory) > maxChatHistory {
		drop := len(h.chatHistory) - maxChatHistory
		h.chatHistory = h.chatHistory[drop:]
		h.shiftPendingLocked(drop)
	}
	h.persistChatLocked()
	h.chatMu.Unlock()
}

// handleChatHistory 返回对话历史，支持分段懒加载。
//
// 查询参数（全部可选，省略时保持旧行为=返回全量，向后兼容旧客户端）：
//   - limit:  返回条数上限（1..maxChatHistory）。带 limit 时默认取「最新的 limit 条」。
//   - before: 游标，只返回下标 < before 的消息（配合 limit 向上翻页取更早历史）。
//
// 响应额外返回 total / offset / has_more，供前端判断是否继续向上加载。
// 注意：不对 tool_calls / reasoning_content 做任何裁剪——工具调用详情是排查与
// 上下文还原的关键信息，必须完整下发；瘦身只通过分页控制条数。
func (h *Handler) handleChatHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	// 默认只给**一页**，不是整段历史。
	//
	// 原先缺省值 0 = 不限制，于是任何不带 limit 的客户端每次都会拿到完整聊天记录
	// （生产实例上 ~5MB；本地 126 条实测 635KB）。WebUI/GUI 都显式带 limit，
	// 所以把默认收到一页不会影响它们；想整取的调用方显式传 limit=0。
	limit := parseIntDefault(q.Get("limit"), defaultChatHistoryLimit)
	if limit < 0 {
		limit = defaultChatHistoryLimit
	}
	if limit > maxChatHistory {
		limit = maxChatHistory
	}
	// agent 过滤（E3）：`?agent=<id>` 只返回该 agent 的消息（按 agent 视图）；
	// 空 = 全量（兼容旧前端）。子 agent 用其 id，主/未知用 "main"。
	agentFilter := strings.TrimSpace(q.Get("agent"))
	agentMatch := func(m ChatMsg) bool {
		if agentFilter == "" {
			return true
		}
		if agentFilter == "main" {
			return m.AgentID == "" || m.AgentID == "main"
		}
		return m.AgentID == agentFilter
	}

	// after：**增量游标**。只返回 seq > after 的消息，按 seq 升序。
	//
	// 这是给「轮询查询数据再更新视图」用的：客户端存下 last_seq，下次带回来，
	// 只拿新增/变化的部分去 patch 视图，不做整块重建（重建的闪烁消不掉）。
	// 与 before（向上翻页）互斥，after 优先。
	//
	// 返回的是新增里**最旧的一批**（最多 limit 条），last_seq 是这批最后一条 ——
	// 客户端据此继续追下一批。若改成返回最新一批，被挤掉的旧的那几条就永远
	// 追不回来了。
	if raw := strings.TrimSpace(q.Get("after")); raw != "" {
		after, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || after < 0 {
			http.Error(w, "invalid after", http.StatusBadRequest)
			return
		}
		h.chatMu.Lock()
		total := len(h.chatHistory)
		out := make([]ChatMsg, 0, 16)
		for i := range h.chatHistory {
			if h.chatHistory[i].Seq > after && agentMatch(h.chatHistory[i]) {
				out = append(out, h.chatHistory[i])
			}
		}
		h.chatMu.Unlock()
		if limit > 0 && len(out) > limit {
			out = out[:limit]
		}
		lastSeq := after
		if len(out) > 0 {
			lastSeq = out[len(out)-1].Seq
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"messages": out,
			"total":    total,
			"after":    after,
			"last_seq": lastSeq,
		})
		return
	}

	h.chatMu.Lock()
	total := len(h.chatHistory)
	// before 游标：默认取到末尾（最新）
	end := parseIntDefault(q.Get("before"), total)
	if end < 0 || end > total {
		end = total
	}
	start := 0
	if limit > 0 && end-limit > 0 {
		start = end - limit
	}
	result := make([]ChatMsg, end-start)
	copy(result, h.chatHistory[start:end])
	// agent 过滤（带 ?agent 时）：从窗口内再筛一次。
	if agentFilter != "" {
		filtered := result[:0]
		for _, m := range result {
			if agentMatch(m) {
				filtered = append(filtered, m)
			}
		}
		result = filtered
	}
	// last_seq 在锁内取：放锁后再读 h.chatHistory 是数据竞争。
	var lastSeq int64
	if total > 0 {
		lastSeq = h.chatHistory[total-1].Seq
	}
	h.chatMu.Unlock()

	// last_seq 一并下发：客户端首次全量加载后据此初始化增量游标。
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"messages": result,
		"total":    total,
		"offset":   start,
		"has_more": start > 0,
		"last_seq": lastSeq,
	})
}

func (h *Handler) handleChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Message     string `json:"message"`
		DeviceID    string `json:"device_id"`     // 消息来源设备（GUI/受控设备），可选
		DeviceName  string `json:"device_name"`   // 设备显示名，可选
		ClientMsgID string `json:"client_msg_id"` // 客户端唯一消息 ID（防断线重放/超时重试）
		// Async 为 true 时「受理即返回」：只把输入投递给 agent 就回 202，
		// 回复完全靠 SSE 流式渲染。WebUI 前端用这条路径——否则复杂任务的
		// 同步等待会撞上反向代理的超时（实测 nginx 26s 切 504，而 agent 跑 102s）。
		// 老客户端（GUI/clawhub 等）不传此字段，保持同步语义。
		Async bool `json:"async"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if body.Message == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "message is required"})
		return
	}

	if h.sdk == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "agent unavailable"})
		return
	}

	// client_msg_id 去重：同 ID 重放等待首次结果直接复用，不重复注入 agent。
	// 无 ID 的旧客户端走原路径（agent 核心层另有内容级短窗口去重兑底）。
	var entry *chatMsgEntry
	if body.ClientMsgID != "" {
		var replay bool
		entry, replay = h.claimChatMsg(body.ClientMsgID)
		if replay {
			log.Printf("[webui] duplicate chat msg %s: waiting for first request result", body.ClientMsgID)
			select {
			case <-entry.done:
				resp := entry.resp
				if resp == nil {
					writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "agent unavailable"})
					return
				}
				content, _ := resp.Payload["content"].(string)
				reasoning, _ := resp.Payload["reasoning_content"].(string)
				result := map[string]interface{}{"response": content, "deduplicated": true}
				if reasoning != "" {
					result["reasoning_content"] = reasoning
				}
				writeJSON(w, http.StatusOK, result)
			case <-r.Context().Done():
				return
			}
			return
		}
	}

	// 来源编码：带设备身份时用 webui/{device_id}（agent 经 injectSourceContext 可见来源）；
	// 无设备时保持 webui（兼容旧调用）。device_name 一并注入便于 agent 识别。
	source := "webui"
	if body.DeviceID != "" {
		source = "webui/" + body.DeviceID
	}
	payload := map[string]interface{}{"content": body.Message}
	if body.DeviceID != "" {
		payload["device_id"] = body.DeviceID
		payload["device_name"] = body.DeviceName
	}
	if body.ClientMsgID != "" {
		payload["client_msg_id"] = body.ClientMsgID
	}
	// ★ 异步受理（WebUI 前端用）：投递即返回 202，不等 agent 完成。
	//   回复经 SSE（content_delta / agent_output / stage）实时渲染。
	//   这样 POST 不再受反代超时约束，长任务（多工具/102s）也不会 504。
	if body.Async {
		h.sdk.InjectInput(source, "webui", "text", payload)
		if entry != nil {
			// 去重登记：标记"已投递"，让重放请求拿到 202 而不是空等。
			h.completeChatMsg(entry, &agentIO.OutputEvent{Payload: map[string]interface{}{}})
		}
		writeJSON(w, http.StatusAccepted, map[string]interface{}{
			"status": "accepted", "async": true,
		})
		return
	}

	// 带超时的上下文，防止 InjectInputSync 长时间阻塞 HTTP 请求。
	// 注意：ctx 派生自 r.Context()，客户端提前断开（前端 15s ackTimer abort）时
	// 立即取消，不会真等满 300s；300s 只约束"连接保持 + agent 排队/长生成"场景
	// （agent 串行处理，后发消息的排队时间也计入，60s 曾导致连发第 3 条必超时）。
	ctx, cancel := context.WithTimeout(r.Context(), 300*time.Second)
	defer cancel()

	respCh := make(chan *agentIO.OutputEvent, 1)
	go func() {
		respCh <- h.sdk.InjectInputSync(source, "webui", "text", payload)
	}()

	var resp *agentIO.OutputEvent
	select {
	case resp = <-respCh:
	case <-ctx.Done():
		if entry != nil {
			h.completeChatMsg(entry, nil)
		}
		writeJSON(w, http.StatusGatewayTimeout, map[string]string{"error": "agent timeout (60s)"})
		return
	}

	if entry != nil {
		h.completeChatMsg(entry, resp)
	}

	if resp == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "agent unavailable"})
		return
	}
	content, _ := resp.Payload["content"].(string)
	reasoning, _ := resp.Payload["reasoning_content"].(string)
	result := map[string]interface{}{
		"response": content,
	}
	if reasoning != "" {
		result["reasoning_content"] = reasoning
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleChatEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	done := r.Context().Done()
	if h.sdk == nil {
		fmt.Fprintf(w, "event: error\ndata: {\"msg\":\"event bus unavailable\"}\n\n")
		flusher.Flush()
		return
	}

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	// writeCh 不 close：Subscribe 回调闭包持有它，handler 退出后回调仍可能被
	// 总线异步触发，close 后再发送会 panic（send on closed channel，生产日志中
	// 单日数千次）。writer goroutine 通过 done 退出；发送侧 select on done 防泄漏。
	// 缓冲 2048：reasoning/content 增量是高频小包（LLM token 级），
	// 512 时连续 tool_call + reasoning + delta 密集期会溢出导致前端丢帧。
	// 写入侧用短超时(50ms)兜底，比立即丢弃更友好。
	// ★ 连接登记在插件自己的表里（不是订阅总线）：输出通道 handler 与
	//   stage handler 通过 `sendToStreams` 扇出到这些 writeCh。
	// agent 过滤（E2）：`?agent=<id>` 只接收该 agent 的事件；空 = 全量（兼容旧前端）。
	agentFilter := r.URL.Query().Get("agent")
	writeCh, unregisterStream := h.addStream(agentFilter)
	defer unregisterStream()
	writerDone := make(chan struct{})
	var writerDoneOnce sync.Once
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[SSE] writer panic: %v", r)
			}
			safeclose.Safe(&writerDoneOnce, writerDone)
		}()
		// 批量合并窗口：16ms 内收集的增量一次性 flush，降 flush 次数、
		// 避免高频小包拖慢 socket 写导致 writeCh 积压丢 delta。
		pending := make([]string, 0, 64)
		flushPending := func() {
			if len(pending) == 0 {
				return
			}
			for _, line := range pending {
				fmt.Fprintf(w, "%s\n", line)
			}
			flusher.Flush()
			pending = pending[:0]
		}
		flushTicker := time.NewTicker(16 * time.Millisecond)
		defer flushTicker.Stop()
		for {
			select {
			case line := <-writeCh:
				pending = append(pending, line)
				// 大批量一次性 flush：阈值从 64 提高，利用批量减少 syscall 开销
				if len(pending) >= 128 {
					flushPending()
				}
			case <-flushTicker.C:
				flushPending()
			case <-done:
				flushPending()
				return
			}
		}
	}()

	log.Printf("[SSE] handler started, subscribing to events")

	// 解析 Last-Event-ID（断线重连时客户端携带），重放期间内遗漏的事件。
	// 注意：本 handler 的 Last-Event-ID 重放仅为 GUI (cmd/gui/renderer/app.js) 服务。
	// 浏览器原生 EventSource (webui/dashboard.html 使用) 由浏览器自动处理 Last-Event-ID 重连。
	if lastEventID := r.Header.Get("Last-Event-ID"); lastEventID != "" {
		log.Printf("[SSE] client reported Last-Event-ID: %s", lastEventID)
		if h.sseEvents != nil {
			replayed := h.sseEvents.After(lastEventID)
			if len(replayed) == 0 {
				log.Printf("[SSE] replay: nothing after id %s (id not in ring or already at tip)", lastEventID)
				// ID 不在 ring：说明最后一帧是 delta（delta 不进 ring）或已到最新。
				// 显式通知前端补拉历史，避免其空等后续聚合事件（表现为消息同步不及时）。
				fmt.Fprintf(w, "event: sync_required\ndata: {}\n\n")
				flusher.Flush()
			} else {
				log.Printf("[SSE] replay: sending %d events after id %s", len(replayed), lastEventID)
				for _, rec := range replayed {
					fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n", rec.id, rec.eventType, string(rec.data))
					flusher.Flush()
				}
				log.Printf("[SSE] replay complete, wrote %d events", len(replayed))
			}
		}
	}

	// scheduler：输入调度器的状态变更（抢占 / 挂起 / 恢复）。
	//
	// 为何必须转发：内核里 suspend/resume 只发事件（见 core/scheduler.go 的
	// executeNewTask/resumeTask），而 `scheduler` 曾既不在本列表里、也没有任何
	// 订阅方—— 事件发出来就掉地上。后果是「我的任务被谁打断了」对内对外都
	// 不可见，排查时只能按时序猜。这里补上对外那一半。
	//
	// ★★ 2026-10-13 协议审计：这份字面量清单必须与 internal/events 的事件常量对齐。
	//    审计发现两处不一致，均已在此修正：
	//      ① "agent_error" 是**幽灵类型** —— 全仓无任何发布者（events 包无此常量、
	//         SDK 无此常量、生产日志 0 次），而鸿蒙客户端为它写了处理分支
	//         （ChatSse.ets:116 显示「本轮处理失败」）⇒ 那是一段不可达代码。
	//         真正的失败走 `error` 帧（HTTP 层）与 `system` 事件。已删除该字面量。
	//      ② "system"（插件崩溃通知）被 dynamic_proc.go 发布，注释写明
	//         「webui/诊断插件可订阅」，却不在本清单里 ⇒ 事件发出来就掉地上、
	//         客户端永远看不到插件崩溃。已补上。
	//
	//    （无自动守护，靠 review）。（两份清单必须互为子集）。
	// ★ 已删两个死订阅（2026-12-04）：
	//   "agent_llm_chain" —— 全仓零发布者（events.EventAgentLLMChain 已删）
	//   "memory_access"   —— events.EventMemoryAccess 早已删除（星图已不存在）
	//   订阅一个永不发布的事件只会让人以为"这里能收到东西"。
	subTypes := []string{"agent_output", "reasoning", "stage", "terminal_output", "scheduler", "system",
		// update_check / update_progress / update_result：更新子系统的三个事件。
		//
		// ★ 为什么必须进 SSE：升级是**长耗时且会让进程消失**的动作。
		//   WebUI 若只能轮询 /kernel/update，重启瞬间必然断线 —— 而断线那一刻
		//   用户最需要知道"升到哪一步/失败了/已回滚"。事件是唯一能穿越重启的
		//   通知通道（SSE 客户端会按 Last-Event-ID 重连补发）。
		//
		// 三者都进 sseEventRing（不只是实时推送）：断线重连要能补到最终结论
		// （update_result），否则用户重连后只看到"开始升级"而没有结局。
		"update_check", "update_progress", "update_result"}
	// token 级流式增量事件：实时转发给浏览器做逐 token 渲染。
	// 不进 sseEventRing —— 断线重连只重放聚合事件（最终真相），
	// 避免重放 delta 与聚合内容重复追加。
	var unsubs []func()
	var seq int64
	// ★ token 级流式增量**不在这里订阅**（docs §9.2 第 5 行）：
	// 它们由输出通道调用触发，插件自己扇出到上面登记的 writeCh。
	// 本文件的 unsubs 只处理**内核事件**（tool_call / raw_input / 更新进度…）。

	for _, t := range subTypes {
		t2 := t
		unsub := h.sdk.Subscribe(sdk.EventType(t2), func(evt *sdk.Event) {
			data, _ := json.Marshal(evt)
			seq++
			id := fmt.Sprintf("%d-%d", evt.Timestamp, seq)
			// 写入环状缓冲区，供断线重连重放
			if h.sseEvents != nil {
				h.sseEvents.Append(id, string(evt.Type), data)
			}
			sendSSE(writeCh, id, string(evt.Type), string(data))
		})
		unsubs = append(unsubs, unsub)
	}

	// channel_input：把「哪条输入通道刚进来一条消息、由哪个 agent 接手」单独推一条
	// **轻量**事件，供总览页拓扑画「光点进入 agent」的动画。
	//
	// 为什么不直接把 raw_input 放进 subTypes：那条事件的 payload 带整条输入正文
	// （用户消息，可能几 KB），而拓扑只需要 `source`（通道名）与发出者的 agent id。
	// 全量转发会让每次用户说话都在 SSE 上多背一份正文。
	// ★ channel_input 也改由 **on_input stage** 推（拓扑动画只需要 source
	//   与时间戳 —— 正文不进 SSE）。这条由 `subscribeChatEvents` 里同一个
	//   stage 处理器负责，见该函数末尾的 `channel_input` 推送。
	_ = seq
	_ = writeCh
	defer func() {
		for _, unsub := range unsubs {
			unsub()
		}
		<-writerDone // 等 writer 退出，保证 handler 返回后无残余写入
	}()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			// 心跳直接写 w 并 flush（绕过 writeCh，事件密集/队列满时也能保活长连接，
			// 避免远程 nginx 网关因长时间无字节而 504/半开）。
			if _, err := fmt.Fprintf(w, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// recordFinalReply 把 agent 的**最终文本回复**写进聊天历史（after_output 阶段）。
//
// 背景：agent 普通回复只经 LLM 流式增量到前端，后端没有落库路径 ——
// 刷新/重连后回复全丢。本函数在 after_output 落库 ctx.FinalText。
//
// 去重：若该 agent 最近一条 assistant 消息已有非空 Content（说明已由
// output_send__webui / 其他路径写过），则不重复写；否则写入（含 text 块）。
func (h *Handler) recordFinalReply(ctx *sdk.StageContext) {
	if h == nil || ctx == nil {
		return
	}
	text := strings.TrimSpace(ctx.FinalText)
	log.Printf("[webui][recordFinalReply] agent=%q finalTextLen=%d", ctx.AgentID, len(text))
	if text == "" {
		return
	}
	agentID := ctx.AgentID
	h.chatMu.Lock()
	defer h.chatMu.Unlock()
	// ★ 只回填「最后一条消息**本身就是** assistant」（本轮已在 on_toolcall 建好的
	//   那张工具卡消息）。若最后一条是 user（本轮无工具、或工具卡没建），必须
	//   **新建** assistant —— 否则会回溯到很久以前的一条旧 assistant，把本轮
	//   正文写进那条老消息（用户看到"回复丢失"的真实原因：新回复被塞进历史
	//   深处的旧消息里，尾部 user 之后依然什么都没有）。
	var target *ChatMsg
	if n := len(h.chatHistory); n > 0 {
		last := &h.chatHistory[n-1]
		if last.Role == "assistant" && last.AgentID == agentID {
			target = last
		}
	}
	if target != nil && strings.TrimSpace(target.Content) != "" {
		// 已有正文（channel_output 等已写）——不重复。
		return
	}
	if target == nil {
		h.chatHistory = append(h.chatHistory, ChatMsg{
			Role: "assistant", Seq: h.bumpSeqLocked(),
			Time:    time.Now().Format(time.RFC3339),
			AgentID: agentID, AgentType: ctx.AgentType, IsChild: ctx.IsChild,
		})
		target = &h.chatHistory[len(h.chatHistory)-1]
	}
	target.Content = text
	target.Blocks = append(target.Blocks, ChatBlock{Kind: "text", Text: text})
	h.persistChatLocked()
}

// recordChannelOutput 把**输出通道的一次完整输出**写进聊天历史。
//
// ★ 由输出通道 handler 直接调用（docs §9.2）：通道调用本身就是载体，
// 不需要"通道发事件 → 自己再订阅回来"两圈。
//
// payload 形状与原事件的 payload **逐字一致**（content / channel / kind /
// output_type / url / size），所以下面的判定逻辑与迁移前相同。
func (h *Handler) RecordChannelOutput(payload map[string]interface{}) {
	if h == nil || payload == nil {
		return
	}

	content, _ := payload["content"].(string)
	channel, _ := payload["channel"].(string)
	kind, _ := payload["kind"].(string)
	h.chatMu.Lock()
	// 输出通道主动输出(output_send__{通道})作为独立气泡,不并入最终回复
	if kind == "channel_output" {
		h.pendingIdx = -1
		// 附件输出（output_type=image/file）：存 attachment 字段供前端渲染，
		// content 保留原始 payload 作为备选文案（历史兼容旧数据）。
		var att *Attachment
		if ot, _ := payload["output_type"].(string); ot == "image" || ot == "file" {
			url, _ := payload["url"].(string)
			size, _ := payload["size"].(int64)
			if f, ok := payload["size"].(float64); ok && size == 0 {
				size = int64(f)
			}
			name := url
			if i := strings.LastIndexByte(url, '/'); i >= 0 {
				name = url[i+1:]
			}
			att = &Attachment{Type: ot, URL: url, Size: size, Name: name}
		}
		if content == "" && att == nil {
			h.chatMu.Unlock()
			return
		}
		m := ChatMsg{
			Role:       "assistant",
			Seq:        h.bumpSeqLocked(),
			Source:     channel,
			Time:       time.Now().Format(time.RFC3339),
			Attachment: att,
		}
		// 附件消息不把本地路径当正文展示（如 "/tmp/homeagent.png"），置空
		if att != nil {
			m.Content = ""
		} else {
			m.Content = content
		}
		// 已持 chatMu：直接操作 chatHistory + persist，不可调 addChatMsg
		//（内部会重入加锁导致死锁——output_send__webui 发图 60s 超时的根因）
		h.chatHistory = append(h.chatHistory, m)
		if len(h.chatHistory) > maxChatHistory {
			drop := len(h.chatHistory) - maxChatHistory
			h.chatHistory = h.chatHistory[drop:]
			h.shiftPendingLocked(drop)
		}
		h.persistChatLocked()
		h.chatMu.Unlock()
		return
	}
	// ★ 回填正文：不能只用主槽 pendingAssistantLocked()。
	//   工具调用阶段把消息索引写进 pendingIdxByAgent[agentID]（如 "main"），
	//   而主槽 pendingIdx 仍是 -1；只查主槽会返回 nil ⇒ 正文既回填不到
	//   已存在的助手消息、又因 content 为空被直接丢弃（助手回复"没保存"的
	//   真实原因）。这里：
	//   1) 先查主槽；
	//   2) 再查各 per-agent 槽；
	//   3) 都没有就回溯最近一条 assistant 消息追加 text 块。
	var target *ChatMsg
	if m := h.pendingAssistantLocked(); m != nil {
		target = m
	} else if h.pendingIdxByAgent != nil {
		for _, idx := range h.pendingIdxByAgent {
			if idx >= 0 && idx < len(h.chatHistory) {
				m := &h.chatHistory[idx]
				if m.Role == "assistant" {
					target = m
					break
				}
			}
		}
	}
	if target == nil {
		for mi := len(h.chatHistory) - 1; mi >= 0 && mi >= len(h.chatHistory)-30; mi-- {
			if h.chatHistory[mi].Role == "assistant" {
				target = &h.chatHistory[mi]
				break
			}
		}
	}
	if target != nil && content != "" {
		target.Content = content
		target.Blocks = append(target.Blocks, ChatBlock{Kind: "text", Text: content})
		if channel != "" {
			target.Source = channel
		}
		h.setPendingIdxAt("", -1)
		if h.pendingIdxByAgent != nil {
			for k := range h.pendingIdxByAgent {
				h.pendingIdxByAgent[k] = -1
			}
		}
		h.persistChatLocked()
		h.chatMu.Unlock()
		return
	}
	h.setPendingIdxAt("", -1)
	h.chatMu.Unlock()
	if content == "" {
		return
	}
	h.addChatMsg(ChatMsg{
		Role:    "assistant",
		Content: content,
		Source:  channel,
		Time:    time.Now().Format(time.RFC3339),
	})
}
