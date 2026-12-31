package mainagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/JianFeeeee/HologramAgent/internal/agent/agent"
	mainctx "github.com/JianFeeeee/HologramAgent/internal/agent/mainagent/ctx"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"log"
	"regexp"
	"sort"
	"strings"

	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
)

// continuationPlaceholder 是工具轮之后补的 user 占位内容。
// zen 兼容网关要求请求最后一条必须是 user（thinking 续写模式校验），工具轮
// 产出 assistant/tool 结尾会被 400 拒绝；首轮 system 结尾不补，否则会覆盖
// 真实用户输入。
// 用独立常量 + 精确等值判定，是因为这条消息是**核心自己插入的**、不是用户输入，
// 所以可以安全地按内容识别并在补位前移除上一条，保证至多一条。
const continuationPlaceholder = "请根据以上工具结果继续。"

// replyDeliveredPlaceholder 是「本批工具调用全部是输出通道发送」之后补的占位。
// 为何不能继续用通用的「请继续」：异步通道（qq/wechat）的回复**只能**经output_send__* 交付（纯文本不送达，见 buildSystemPrompt 的输出规则）。
// 于是模型「已经回复完了」的表达形式就是一个工具调用，而紧随其后的「请根据以上工具结果继续。
// 」会被读成「还要再做一步」——能做的「一步」恰好还是再发一条消息。
// 所以这里必须保留「终止许可」，否则发送风暴回来。
// 现在把两件事分开说：
//
//	· 有没做完的操作 → 现在继续做完（继续指**非发送类**工具）
//	· 真的做完了     → 返回纯文本收尾，**不要再发第二条消息**（护栏仍在）
const replyDeliveredPlaceholder = "回复已发送。若还有没做完的操作（需要调用工具才能完成的），" +
	"现在继续做完；若这一轮的工作已经全部完成，直接返回纯文本结束本轮——不要再发第二条消息。"

// continuationFor 选择工具轮之后补位的 user 占位文案。
// replyOnly 表示上一批工具调用全部是输出通道发送（即模型刚交付了回复）。
func continuationFor(replyOnly bool) string {
	if replyOnly {
		return replyDeliveredPlaceholder
	}
	return continuationPlaceholder
}

// isOutputDeliveryTool 判断工具是否是「向输出通道交付内容」。
// output_send__{channel}_help 只是查询用法，不算交付。
func isOutputDeliveryTool(name string) bool {
	return strings.HasPrefix(name, "output_send__") && !strings.HasSuffix(name, "_help")
}

// isContinuationPlaceholder 判断一条 user 消息是否是本机制插入的占位。
// 只按两个常量精确匹配，不碰任何真实用户消息。
func isContinuationPlaceholder(m agentAPI.Message) bool {
	return m.Role == "user" &&
		(m.Content == continuationPlaceholder || m.Content == replyDeliveredPlaceholder)
}

// toolOutputForQuery 返回用于相关性计算的工具输出**有效内容**。
// 为什么要过 Cleaner 而不是直接用原始 result：ContextPolicy=prune 的入参是
// **相关性查询向量**——它决定保留/归档哪些上下文事件。原始工具输出里混着
// ANSI 转义、base64、JSON 包装等噪声，直接拿去向量化会让打分失真。
// 而 ToolDef.Cleaner 的契约本就写着“仅在向量化/jieba/蒸馏时调用”，裁剪正是
// 在向量化，所以这里必须过它。
// Cleaner 未注册或 RPC 失败时回退原文（清洗是计算层优化，不能因此丢内容）；
// 返回空串时也回退——空串会让查询向量退化成零向量，裁剪就失去判定标准。
func (m *Module) toolOutputForQuery(toolName, raw string) string {
	if !m.hasPluginSurface() {
		return raw
	}
	cleaner := m.toolRegNow().ToolDefCleaner(toolName)
	if cleaner == nil {
		// ★ 可见性：cleaner 缺失时必须**说出来**。
		if len(raw) > 0 {
			log.Printf("[agent] recall query for %s has NO cleaner, using raw output (%d bytes, head=%q)",
				toolName, len(raw), headRunes(raw, 40))
		}
		return raw
	}
	cleaned := cleaner(raw)
	if cleaned != "" {
		log.Printf("[agent] recall query for %s cleaned: %d -> %d bytes (head=%q)",
			toolName, len(raw), len(cleaned), headRunes(cleaned, 40))
		return cleaned
	}
	log.Printf("[agent] recall query for %s cleaner returned empty, falling back to raw (%d bytes)", toolName, len(raw))
	return raw
}

// recallMsgMarker 是工具触发召回时注入的 system 消息前缀。
// 用它做去重与替换的识别标（与用户/中断的 system 消息区分开）。
const recallMsgMarker = "【记忆召回】"

// appendOrReplaceRecall 把一段召回文本作为 system 消息挂到消息末尾。
// 同一任务内多次触发（如模型多次调用 qq_get_message）时**替换**上一条召回，
// 而不是累加：否则召回会线性叠进 prompt，把上下文与 token 预算越挤越紧。
// 替换位置固定在末尾，不影响 tool/assistant 消息的配对。
func appendOrReplaceRecall(msgs []agentAPI.Message, recallText string) []agentAPI.Message {
	if recallText == "" {
		return msgs
	}
	full := recallMsgMarker + "\n" + recallText
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "system" && strings.HasPrefix(msgs[i].Content, recallMsgMarker) {
			msgs[i].Content = full
			return msgs
		}
	}
	return append(msgs, agentAPI.Message{Role: "system", Content: full})
}

// 为什么必须移除而不仅仅是“不再追加”：`msgs` 在循环外创建、循环内只增不减，
// 占位是核心自己插的、不是用户说的话。不移除的话，prompt 里就会线性叠上
// N 条一模一样的“继续”，把前缀上下文（含记忆注入）往后挤。
func dropContinuationPlaceholders(msgs []agentAPI.Message) []agentAPI.Message {
	out := msgs[:0]
	for _, m := range msgs {
		if isContinuationPlaceholder(m) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// chatStreamWithFallback 走**基座的流式设施**（`Agent.StreamLLM` → `LLMClient.Stream`）。
// 流式路径：ChatStream 拿到 chunk channel，逐块累积 content/reasoning_content，
// 并发布 EventReasoningDelta / EventContentDelta 增量事件（新订阅者可选订，
// 旧订阅者不认识自然忽略）。流结束后拼出与 Chat() 等价的 CompletionResponse
// 返回——process() 的后续逻辑（stageCtx/聚合事件/工具循环）完全不变。
// 回退条件：ChatStream 返回错误（连接失败、provider 不支持流式）。
// 已收到部分 chunk 后出错则不回退（避免重复生成），直接返回已累积内容。
// 超时收益：首包 ~1-3s 到达即建立活性，后续只要 token 在流动就不会触发
// 空闲超时；总生成时长不再受限於 180s 整体超时。
func chatStreamWithFallback(ctx context.Context, a *agent.Agent, req *agentAPI.CompletionRequest) (*agentAPI.CompletionResponse, error) {
	// ★ 走**设施**（`LLMClient.Stream`）：源解析 / 瞬时重试 / 跨源回退 /
	//   可用性标记 / 错误分类全在它内部。设施自己保证「流建立失败 ⇒ 回落
	//   非流式逐块合成」，所以这里**不再自己回退**（那曾是第二套回退）。
	ch, err := a.StreamLLM(ctx, req)
	if err != nil {
		// 上下文已取消/超时：**绝不能**回退到非流式 Chat。
		// 回退意味着再发一次完整请求，而这时用户已经按了停止（或请求已超时），
		// 结果是“按了停止又跑了一遍”——停止按钮看起来毫无反应的一个真实成因。
		// 判定取 **ctx.Err()** 而不是“错误是不是 context.Canceled”：很多 provider
		// 不支持流式时也回 Canceled 表示“请走非流式”（仓里大量假 provider 即如此），
		// 那种情况必须继续回退，否则会把“不支持流式”误当成“已被取消”。
		if ctx.Err() != nil {
			if err == nil {
				err = ctx.Err()
			}
			return nil, err
		}
		// 设施已经试过「流建立失败 ⇒ 非流式合成」这条回落；
		// 到这里的失败是**类别化**的（`ErrLLMAllFailed` / `ErrLLMAuth` …），
		// 再拿裸 provider 重发一次只会是同一个失败，且绕过回退链。
		return nil, kernelapi.ClassifyLLMError(err)
	}

	resp, accErr := accumulateStream(ctx, ch, a, req.MaxTokens)

	// 中断/超时取消必须保持取消语义传给调用方（与原 Chat() 行为一致：
	// 被 cancel 时丢弃已收内容返回 err），让 process() 的 continue 分支
	// 重启轮次并以 [中断消息] 注入打断内容。绝不能把部分内容当成功返回，
	// 否则用户打断会被无视、继续执行工具/输出。
	if errors.Is(accErr, context.Canceled) || errors.Is(accErr, context.DeadlineExceeded) {
		return resp, accErr
	}

	if accErr == nil {
		return resp, nil
	}

	// 其他错误（网络中断等）：已累积到实质内容则返回部分结果，否则回退非流式。
	if resp != nil && (resp.Content != "" || len(resp.ToolCalls) > 0) {
		log.Printf("[agent] stream interrupted mid-way (%v), returning partial result", accErr)
		return resp, nil
	}
	// 取消类错误不能回退（否则等于再跑一遍完整的非流式请求）。
	// 同样以 ctx.Err() 为准：真取消才拦，provider 探活不算。
	if ctx.Err() != nil {
		return resp, accErr
	}
	// 设施已把「流建立失败」回落到非流式；到这里的失败是中途错误且未累积内容。
	// 再发一次请求没有意义（会重复生成），按类别交回调用方处置。
	return nil, kernelapi.ClassifyLLMError(accErr)
}

// toolCallAcc 累积流式 tool call 的各个分片。OpenAI 风格：每个 index 的
// id/name/arguments 跨多个 chunk 增量到达，arguments 是 JSON 字符串分片。
type toolCallAcc struct {
	id      string
	name    string
	argsRaw strings.Builder
}

// truncatedArgsError 把「参数被 MaxTokens 截断」变成模型能看懂的一句话。
// 背景：core.llm.max_tokens=4096 会在长参数（整段脚本/大 JSON）写到一半时从中间切断，上游回 finish_reason="length"。
// 这里改成**显式报错 + 可执行指引**：告诉模型参数不完整、要拆小或改分批写。
// 调用方（executeToolCallInner）据此短路，不再拿空参数去调工具。
func truncatedArgsError(name string, rawLen, maxTokens int) string {
	return fmt.Sprintf(
		"工具 %s 调用被截断：参数 JSON 不完整（收到 %d 字节），"+
			"原因是本轮流式输出达到了 max_tokens=%d 的上限（上游 finish_reason=length），"+
			"不是网络或工具的问题。请改用更小的参数重试：把长内容拆成多次调用"+
			"（例如先写文件的前半部分，再用追加/编辑的方式补后半部分），"+
			"或先用更少的字段完成本次调用。请勿原样重复上一次的调用。",
		name, rawLen, maxTokens)
}

// malformedArgsError 把「参数 JSON 写坏了」变成模型能自己改对的一句话。
func malformedArgsError(name, raw string) string {
	return fmt.Sprintf(
		"工具 %s 的参数不是合法 JSON，本次调用未执行（这是参数格式问题，不是工具故障）。"+
			"请重新生成完整参数并注意：所有字符串值必须带引号 —— 特别是超时/时长这种"+
			"带单位的值，要写成 \"20s\" 而不是 20s。收到 %d 字节，开头是：%s",
		name, len(raw), agent.TruncateStr(raw, 160))
}

// accumulateStream 消费 chunk channel，累积为完整 CompletionResponse，
// 同时发布增量事件。返回的 response 与非流式 Chat() 的返回等价。
func accumulateStream(ctx context.Context, ch <-chan agentAPI.StreamChunk, a *agent.Agent, maxTokens int) (*agentAPI.CompletionResponse, error) {
	resp := &agentAPI.CompletionResponse{
		ToolCalls: make([]agentAPI.ToolCall, 0),
	}
	accs := make(map[int]*toolCallAcc) // index → 累积中的 tool call
	var lastFinish string

	flushToolCall := func(idx int) {
		acc := accs[idx]
		if acc == nil {
			return
		}
		if acc.name == "" {
			log.Printf("[agent] stream tool_call idx=%d flushed with EMPTY name (args=%q) — dropped", idx, agent.TruncateStr(acc.argsRaw.String(), 120))
			delete(accs, idx)
			return
		}
		args, argsOK := parseToolArgsJSON(acc.argsRaw.String())
		raw := strings.TrimSpace(acc.argsRaw.String())
		// 空参诊断：区分「上游没发分片」(raw="")、「混拼污染」(解析失败) 与「合法空对象」({})。
		if !argsOK {
			log.Printf("[agent] stream tool_call %s (idx=%d) argument fragments invalid JSON: %q", acc.name, idx, agent.TruncateStr(raw, 200))
		} else if raw == "" {
			log.Printf("[agent] stream tool_call %s (idx=%d) received NO argument fragments", acc.name, idx)
		}
		// 参数没法解析时**绝不能**静默降级成空 map：工具只能报 “xxx is required”，
		// 那与真因（参数 JSON 写坏了）毫无关系，模型据此重试只会再撞一次
		// 分两种成因给出可执行的指引：
		//   - finish_reason=length  → 被输出上限截断，需拆小参数
		//   - 其他               → JSON 写坏了（常见：带单位的值忘了引号）
		if !argsOK {
			if lastFinish == "length" {
				log.Printf("[agent] stream tool_call %s (idx=%d) TRUNCATED by max_tokens=%d (%d bytes of args) — surfacing to model",
					acc.name, idx, maxTokens, len(raw))
				args = map[string]interface{}{"__arg_error": truncatedArgsError(acc.name, len(raw), maxTokens)}
			} else {
				log.Printf("[agent] stream tool_call %s (idx=%d) args unparseable (%d bytes) — surfacing to model instead of calling with empty args",
					acc.name, idx, len(raw))
				args = map[string]interface{}{"__arg_error": malformedArgsError(acc.name, raw)}
			}
		}
		tc := agentAPI.ToolCall{
			ID:        acc.id,
			Name:      acc.name,
			Arguments: args,
		}
		resp.ToolCalls = append(resp.ToolCalls, tc)
		delete(accs, idx)
	}

	// flushAll 按 index 升序 flush 所有累积中的 tool call。
	// ❗必须排序，不能直接 `for idx := range accs`：Go 的 map 迭代顺序是**随机化**的，同一批并行 tool_call 因此会以任意顺序进入 resp.ToolCalls。
	// 排序也让行为可观测：stream_flush_order_test 断言输出严格按 index 升序。
	flushAll := func() {
		idxs := make([]int, 0, len(accs))
		for idx := range accs {
			idxs = append(idxs, idx)
		}
		sort.Ints(idxs)
		for _, idx := range idxs {
			flushToolCall(idx)
		}
	}

	for {
		select {
		case ck, ok := <-ch:
			if !ok {
				flushAll()
				if lastFinish != "" {
					resp.FinishReason = lastFinish
				}
				return resp, nil
			}

			// ★ 流式增量由**基座**在 on_llm_call 阶段推送（携带 agent 标识）。
			//   类型这里只做累加 —— 流式与非流式对类型无差别。
			if ck.ReasoningContent != "" {
				resp.ReasoningContent += ck.ReasoningContent
			}
			if ck.Content != "" {
				resp.Content += ck.Content
			}

			// 增量 tool call 分片：OpenAI 风格按 index 字段拼接 id/name/arguments。
			// 注意必须用分片自带的 StreamIndex（上游 JSON "index"），不能用 Go
			// range 序号：每个 SSE chunk 通常只含一个 tool_call 元素，slice 序号
			// 恒为 0，并行多工具调用（index=0,1,2...）的分片会全部污染到同一个桶，
			// 导致 name 相互覆盖、args 碎片混拼解析失败（空参数工具调用）。
			for _, tc := range ck.ToolCalls {
				idx := tc.StreamIndex
				if idx == 0 && tc.Name == "" && tc.RawArguments == "" {
					continue
				}
				acc := accs[idx]
				if acc == nil {
					acc = &toolCallAcc{}
					accs[idx] = acc
				}
				if tc.ID != "" {
					acc.id = tc.ID
				}
				if tc.Name != "" {
					acc.name = tc.Name
				}
				// arguments 以 JSON 字符串分片到达（OpenAI 标准），拼接后最终解析
				if tc.RawArguments != "" {
					acc.argsRaw.WriteString(tc.RawArguments)
				}
			}

			if ck.Done && ck.FinishReason != "" {
				lastFinish = ck.FinishReason
				if lastFinish == "length" {
					log.Printf("[agent] stream finished with finish_reason=length (output hit max_tokens) — tool args may be truncated")
				}
			}
			if ck.Usage != nil {
				// ★ 合并而非覆盖。
				// 合并规则：新帧非零的字段赢，零值视为「本帧没携带」而不当“真的为 0”。
				// CacheReported 用或——它一旦为真就不该被后续帧抹掉。
				u := *ck.Usage
				old := resp.TokenUsage
				if u.Prompt == 0 {
					u.Prompt = old.Prompt
				}
				if u.Completion == 0 {
					u.Completion = old.Completion
				}
				if u.Total == 0 {
					u.Total = old.Total
				}
				if u.CacheRead == 0 {
					u.CacheRead = old.CacheRead
				}
				if u.CacheMiss == 0 {
					u.CacheMiss = old.CacheMiss
				}
				if u.ReasoningTokens == 0 {
					u.ReasoningTokens = old.ReasoningTokens
				}
				u.CacheReported = u.CacheReported || old.CacheReported
				resp.TokenUsage = u
			}

		case <-ctx.Done():
			flushAll()
			return resp, ctx.Err()
		}
	}
}

// stripInternalArgs 删除以 NUL 开头的内部旁路键（递归）。模型参数只能是普通键；
// 内核内部协议键（\x00kernel.*）不允许由模型提供。
func stripInternalArgs(v interface{}) interface{} {
	switch t := v.(type) {
	case map[string]interface{}:
		for k, e := range t {
			if strings.HasPrefix(k, "\x00") {
				delete(t, k)
				continue
			}
			t[k] = stripInternalArgs(e)
		}
		return t
	case []interface{}:
		for i := range t {
			t[i] = stripInternalArgs(t[i])
		}
		return t
	default:
		return v
	}
}

// parseToolArgsJSON 将经过完整拼接的 tool call arguments JSON 字符串解析为 map。
func parseToolArgsJSON(s string) (map[string]interface{}, bool) {
	if strings.TrimSpace(s) == "" {
		return map[string]interface{}{}, true
	}
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(s), &m); err == nil && m != nil {
		stripInternalArgs(m)
		return m, true
	}
	if repaired, ok := repairToolArgsJSON(s); ok {
		stripInternalArgs(repaired)
		return repaired, true
	}
	return map[string]interface{}{}, false
}

// unitNumberRe 匹配**未加引号的带单位数字**，如 20s / 1m / 500ms。
// 这是模型最常见的写法（工具 schema 里 timeout 的示例就是“10s, 1m, 30s”，
// 于是它把值原样写进 JSON，忘了声明里写的是 string 类型）。
var unitNumberRe = regexp.MustCompile(`:\s*(-?\d+(?:\.\d+)?(?:ms|s|m|h|d))\s*([,}])`)

// repairToolArgsJSON 试着修复**单字段值格式错**导致的 JSON 非法。
// 为什么值得修而不是直接报错：11/11 个真 invalid JSON 都是`{"command": "…完好的长命令…", "timeout": 20s}` —— command 一字节没错，只因 timeout 少了引号。
// 修复只做一件很窄的事：给未加引号的带单位数字补上引号。宁可保守也不能猜错：
//   - 只动“值位置”上的 `数字+单位`，且后面紧跟着 `,` 或 `}`
//   - 修完必须真的能解析成功才接受（否则返回 ok=false，行为同旧）
//
// 因此它不会把合法 JSON 改坏，也不会凭空造出字段。
func repairToolArgsJSON(s string) (map[string]interface{}, bool) {
	if !strings.Contains(s, ":") {
		return nil, false
	}
	fixed := unitNumberRe.ReplaceAllString(s, `: "$1"$2`)
	if fixed == s {
		return nil, false
	}
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(fixed), &m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

func convertToolCalls(tcs []agentAPI.ToolCall) []sdk.ToolCall {
	if tcs == nil {
		return nil
	}
	result := make([]sdk.ToolCall, len(tcs))
	for i, tc := range tcs {
		result[i] = sdk.ToolCall{ID: tc.ID, Name: tc.Name, Arguments: tc.Arguments}
	}
	return result
}

func convertBackToolCalls(tcs []sdk.ToolCall) []agentAPI.ToolCall {
	if tcs == nil {
		return nil
	}
	result := make([]agentAPI.ToolCall, len(tcs))
	for i, tc := range tcs {
		result[i] = agentAPI.ToolCall{ID: tc.ID, Name: tc.Name, Arguments: tc.Arguments}
	}
	return result
}

func (m *Module) coldcontextStoreSize() int {
	if m.st.coldcontextStore == nil {
		return 0
	}
	s := m.st.coldcontextStore.Stats()
	if n, ok := s["doc_count"]; ok {
		if ni, ok := n.(int); ok {
			return ni
		}
	}
	return 0
}

// timelineUserText 取这一轮**用户真正说的话**。
// 两个来源：
//  1. 普通轮 → e.Input；
//  2. 中断轮（NoMemory=true，Input 是"来自「X」…先用 qq_get_message 取正文"样板）
//     → 从该事件的聊天工具回执里取正文（qq_get_message 的 content，
//     或 qq_get_history 的 messages 末条）。
//
// 这一条决定了指代消解能否成立：模型必须看到上一句**原话**，
// 而不是"我调用过 qq_get_message"。
// toolResultPageIndex 返回每个 ToolResults 项所属的**页序号**。
// 页序约定：第 1 页是 llm_round（用户输入 ↔ 模型输出），
// 第 i 个 ToolCalls 占第 i+1 页。ToolResults 与 ToolCalls 按 CallID 配对
// （退化到工具名），因此并行调用时位置未必一一对应，必须按配对键判定。
// 长度与 e.ToolResults 对齐；无法配对的项记 0（永不命中 InactivePages，
// 即"配不上页就不剔除"—— 宁可多渲染，不可猜错）。
// ★ 统计侧（overflow.go 的 eventTokens）与渲染侧（renderL1Messages）
// 必须用**同一个**页索引函数：配对规则只能有一份，否则"渲染少了、
// 统计没少"会让裁剪永远裁不动。
func toolResultPageIndex(e *mainctx.ContextEvent) []int {
	if e == nil || len(e.ToolResults) == 0 {
		return nil
	}
	out := make([]int, len(e.ToolResults))
	for i := range e.ToolResults {
		out[i] = 0
		for j := range e.ToolCalls {
			tc := &e.ToolCalls[j]
			hit := false
			if tc.CallID != "" && e.ToolResults[i].CallID != "" {
				hit = tc.CallID == e.ToolResults[i].CallID
			} else {
				hit = tc.Name == e.ToolResults[i].Name
			}
			if hit {
				out[i] = j + 2 // 第 1 页是 llm_round
				break
			}
		}
	}
	return out
}

// oneLine 把历史正文压成单行；原生 L1 消息仍保留 role 边界，
// 这里只处理单条 content 内的换行，不再把多条消息拼成 system 日志。
func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.Join(strings.Fields(s), " ")
}

func timelineUserText(e *mainctx.ContextEvent) string {
	if e == nil {
		return ""
	}
	if !e.NoMemory {
		if t := oneLine(e.Input); t != "" {
			return t
		}
	}
	if t := chatUtteranceFromResults(e.ToolResults); t != "" {
		return t
	}
	return oneLine(e.Input)
}

// chatUtteranceFromResults 从聊天类工具回执里取"人说的话"（最近一条）。
func chatUtteranceFromResults(trs []ToolResultItem) string {
	for i := len(trs) - 1; i >= 0; i-- {
		var one struct {
			Content string `json:"content"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(trs[i].Output)), &one) == nil &&
			strings.TrimSpace(one.Content) != "" {
			return oneLine(strings.TrimSpace(one.Content))
		}
	}
	for i := len(trs) - 1; i >= 0; i-- {
		var hist struct {
			Messages []string `json:"messages"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(trs[i].Output)), &hist) != nil || len(hist.Messages) == 0 {
			continue
		}
		return oneLine(hist.Messages[len(hist.Messages)-1])
	}
	return ""
}

func (m *Module) BuildMessages(sysPrompt, input string, ctxTokens int) []agentAPI.Message {
	msgs := []agentAPI.Message{{Role: "system", Content: sysPrompt}}

	// L1 必须保持 provider 原生的消息序列：历史 user/assistant/tool
	// 各自使用真实 role，而不是把整段对话拼成一条 system 日志。
	// 这对指代消解尤其重要：模型能直接看到上一条 user，而不是从
	// "[时间] 用户:" 这样的文本标签里猜说话人。
	msgs = append(msgs, m.renderL1Messages(ctxTokens)...)
	msgs = append(msgs, agentAPI.Message{Role: "user", Content: input})
	return msgs
}

// renderL1Messages 把 L1 事件渲染成传统的 provider 消息序列。
// 一个事件按协议展开为：
//
//	user(input) → assistant(response/tool_calls) → tool(result...)
//
// tool_call 与 tool_result 按 CallID 配对；InactivePages 只隐藏完整的
// tool page，不会留下半个 assistant/tool 对，避免上游 400。
// 现在的顺序：
// 组内完整性由 buildEventGroup 保证（要么全有要么全无），因此任何顺序
// 都不会产生「有 tool_calls 无配对结果」的非法序列。
func (m *Module) renderL1Messages(maxTokens int) []agentAPI.Message {
	if m == nil || m.a == nil || m.ctx == nil {
		return nil
	}
	events := m.ctx.EventsCopy()

	// 先把每个事件组装成一个「消息组」，再决定哪些组进上下文。
	// 组装与取舍分开，取舍逻辑才能只看预算，不看消息形态。
	type l1Group struct {
		msgs []agentAPI.Message
		cost int
	}
	groups := make([]l1Group, 0, len(events))
	for _, e := range events {
		if e == nil {
			continue
		}
		msgs, ok := m.buildEventGroup(e)
		if !ok {
			continue
		}
		cost := 0
		for _, m := range msgs {
			cost += kit.EstimateTokens(m.Content)
			for _, tc := range m.ToolCalls {
				cost += kit.EstimateTokens(tc.Name) + kit.EstimateTokens(tc.RawArguments)
			}
		}
		groups = append(groups, l1Group{msgs: msgs, cost: cost})
	}

	pCount := m.EffectiveProtectedCount()
	if pCount > len(groups) {
		pCount = len(groups)
	}

	// kept 按「新的在前」累积，最后反转成时间序。
	var kept []l1Group
	used := 0
	for pos := len(groups) - 1; pos >= 0; pos-- {
		g := groups[pos]
		protected := pos >= len(groups)-pCount
		if !protected && maxTokens > 0 && used+g.cost > maxTokens {
			if g.cost*4 <= maxTokens {
				break
			}
			log.Printf("[agent] skip oversized frame (cost=%d > budget/4=%d) — "+
				"keeping %d newer frames, continuing with older ones",
				g.cost, maxTokens/4, len(kept))
			continue
		}
		kept = append(kept, g)
		used += g.cost
	}

	out := make([]agentAPI.Message, 0, len(kept)*2)
	for i := len(kept) - 1; i >= 0; i-- {
		out = append(out, kept[i].msgs...)
	}
	return out
}

// buildEventGroup 把一个 L1 事件展开成一条或多条 provider 消息。
// 返回 ok=false 表示该事件没有任何可渲染内容。
// **组内完整性在这里保证**：tool_call 与其 tool 结果按 CallID 配对，
// InactivePages 只整体隐藏一页，因此调用方无论怎么取舍都不会造出
// 「assistant 带 tool_calls 却缺配对 tool 消息」的非法序列。
func (m *Module) buildEventGroup(e *mainctx.ContextEvent) ([]agentAPI.Message, bool) {
	input := timelineUserText(e)
	if input == "" && e.Input == "" && len(e.ToolCalls) == 0 && e.Response == "" {
		return nil, false
	}
	calls := make([]agentAPI.ToolCall, 0, len(e.ToolCalls))
	activeCallIDs := make(map[string]bool)
	for i, tc := range e.ToolCalls {
		page := i + 2
		if mainctx.ContainsInt(e.InactivePages, page) {
			continue
		}
		calls = append(calls, agentAPI.ToolCall{ID: tc.CallID, Name: tc.Name, Arguments: tc.Arguments, RawArguments: tc.RawArguments})
		if tc.CallID != "" {
			activeCallIDs[tc.CallID] = true
		}
	}
	msgs := make([]agentAPI.Message, 0, 2+len(calls))
	if input != "" {
		msgs = append(msgs, agentAPI.Message{Role: "user", Content: input})
	}
	if e.Response != "" || len(calls) > 0 {
		// ★ ReasoningContent 必须跟着 assistant 消息一起回传。
		// DeepSeek thinking 模式：请求**带 tools** 时，所有历史轮的
		// reasoning_content 都必须传回，否则 400（官方指南 thinking_mode）。
		// 内核每轮都带工具定义，所以这里漏一个字段就会让会话永久不可用。
		// omitempty 在 agentAPI.Message 上：空串不发该字段 ——
		// 存量事件（本次修复前写入的 context.json）自然无该字段，
		// 那种情况交给适配器兜底（见 deepseek.lua 的 transform_request）。
		msgs = append(msgs, agentAPI.Message{
			Role:             "assistant",
			Content:          e.Response,
			ReasoningContent: e.ReasoningContent,
			ToolCalls:        calls,
		})
	}
	for _, tr := range e.ToolResults {
		if tr.CallID != "" && !activeCallIDs[tr.CallID] {
			continue
		}
		if st, ok := m.toolResultStoreFor(e, tr.Name); ok {
			msgs = append(msgs, agentAPI.Message{Role: "tool", ToolCallID: tr.CallID,
				Content: fmt.Sprintf("[stored %d bytes / %d lines — read with toolresult_read(event_id=%q)]", st.TotalBytes, st.TotalLines, e.ID)})
		} else {
			msgs = append(msgs, agentAPI.Message{Role: "tool", ToolCallID: tr.CallID, Content: tr.Output})
		}
	}
	return msgs, true
}

func (m *Module) toolResultStoreFor(e *mainctx.ContextEvent, tool string) (mainctx.ToolResultStore, bool) {
	if e == nil {
		return mainctx.ToolResultStore{}, false
	}
	for _, st := range e.ToolResultStores {
		if st.Tool == tool {
			return st, true
		}
	}
	return mainctx.ToolResultStore{}, false
}

// headRunes 取前 n 个 rune 用于日志（避免把整段回执打进 journal）。
func headRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}
