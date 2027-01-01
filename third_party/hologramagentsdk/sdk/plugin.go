package sdk

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/JianFeeeee/hologramagentsdk/meta"
)

// SDKVersion 是对外暴露的 SDK 版本号。
var SDKVersion = meta.Version

// Plugin is the interface every plugin must implement.
type Plugin interface {
	Name() string
	Start(sdk *PluginSDK) error
	Stop() error
}

// ToolHandler is a function that handles a tool call.
type ToolHandler func(args map[string]interface{}) (interface{}, error)

// ToolHandlerCtx 是**可选**的带取消语义 handler。
// ## 插件作者**不需要**改代码
// 内核超时后要让插件停止执行，这件事由**运行时**接住：proc 模板收到
// call.cancel 就 cancel 对应调用的 ctx。用旧签名的 handler 照旧跑完，
// 行为与今天完全一致；只有**主动想配合取消**的长任务工具才需要这个类型。
// ## 什么时候值得用
// 执行体里有长阻塞（HTTP、等子进程、轮询设备）时，用 Ctx 版可以让取消
// 立即生效，而不是白跑完再丢结果。纯内存计算（毫秒级）没有必要。
// ## 约定
//   - ctx 只在**本次调用**内有效，不要缓存；
//   - 把 ctx 传给下游阻塞调用（http.NewRequestWithContext / exec.CommandContext）；
//   - 返回时用 defer 清理；不要假设调用方还在等结果（它可能已经走了）。
type ToolHandlerCtx func(ctx context.Context, args map[string]interface{}) (interface{}, error)

// AsToolHandler 把带 ctx 的 handler 适配成旧签名（无取消信号）。
func AsToolHandler(h ToolHandlerCtx) ToolHandler {
	if h == nil {
		return nil
	}
	return func(args map[string]interface{}) (interface{}, error) {
		return h(context.Background(), args)
	}
}

// ToolRegistrarCtx 是带 ctx 的注册口（由运行时/宿主注入）。
type ToolRegistrarCtx func(name string, def ToolDef, handler ToolHandlerCtx) error

// StageHandler is a function that handles a pipeline stage event.
type StageHandler func(ctx *StageContext) error

// Stage represents a point in the message processing pipeline.
type Stage string

const (
	StageOnInput    Stage = "on_input"
	StagePreAction  Stage = "pre_action"
	StagePostAction Stage = "post_action"
	// StageOnToolcall 是**内核执行链**驱动的工具阶段：内核在真正执行每个
	// 工具**之前**触发，把「正在执行的工具调用 + 它的参数」推给注册方。
	// ★ 与 before/after_toolcall 的区别：那两个是**围绕执行**的前后钩子
	//   （可以改写、可以拦下）；本阶段推的是**执行事实**——它已经进了内核
	//   执行链（路由/授权/超时/清洗都在跑），注册方看到的是正在发生的事。
	// ★ 为什么由内核驱动而不是 agentloop：工具执行链在内核里
	//   （toolroute → security → device → 清洗）。只有那条链知道自己手里
	//   正握着哪一个工具，agentloop 只提交批请求、拿回结果。
	// StageOnLLMCall 是**内核 LLM 设施**驱动的模型调用阶段：
	// 流式增量与最终响应都推给注册方。
	//	LLM 调用归基座（`StreamLLM` / `CompleteLLM` 是唯二入口，回退链/
	//	同源重试/可用性标记/活动源/错误分类都在设施内部）。所以"模型返回了
	//	什么"这件事，只有那条链在**第一现场**掌握 —— agentloop 拿到的是
	//	类型处理过的副本（类型会改写 `resp.Content`、把 ToolCalls 转来转去）。
	// ★ 为什么必须是**阶段**而不是事件：它要能**拦断**（ctx.Response 非空
	//	⇒ 不采用这次响应）与**改写**（ctx.LLMText）。push-once 的事件语义
	//	会把这两件事丢掉。
	// ★ 覆盖面：`on_input` / `pre_action` / `before_output` / `after_output`
	//	都是**类型自己调 `RunStage`** 的 —— rtchild 与 worker 从不调，
	//	于是它们的阶段事件根本不产生。本阶段挂在设施入口，**所有类型**自动
	//	覆盖，不需要每个类型记得触发。
	// 推送内容（流式时为增量帧，结束时为完整帧）：
	//	ctx.LLMText          当前累计正文（流式）或完整正文（结束）
	//	ctx.ReasoningContent 同理（思维链）
	//	ctx.ToolCalls        仅结束帧带（本轮解析出的工具调用）
	//	ctx.TokenUsage       仅结束帧带
	//	ctx.Extra["streaming"] true=增量帧 / false=结束帧
	//	ctx.Extra["round"]    本轮序号（同一任务内的第几次 LLM 往返）
	StageOnLLMCall      Stage = "on_llm_call"
	StageOnToolcall     Stage = "on_toolcall"
	StageBeforeToolcall Stage = "before_toolcall"
	StageAfterToolcall  Stage = "after_toolcall"
	StageBeforeOutput   Stage = "before_output"
	StageAfterOutput    Stage = "after_output"
)

// 上下文策略：决定一次工具调用/输入/注入是否依据其内容裁剪上下文。
// 默认（空串或 ContextPolicyNone）**不裁剪**：裁剪会归档丢弃低相关事件，
// 必须由工具/通道/注入点显式声明才发生——否则一个只想往上下文里塞内容的
// 插件会在背后把别人的内容挤掉，且看不出是谁干的。
const (
	ContextPolicyNone  = "none"
	ContextPolicyPrune = "prune"
)

// ValidContextPolicy 校验策略取值；空串等价于 ContextPolicyNone。
func ValidContextPolicy(policy string) bool {
	switch policy {
	case "", ContextPolicyNone, ContextPolicyPrune:
		return true
	}
	return false
}

// 召回策略：决定一次工具调用/输入/注入是否据其内容**召回**（注入）相关记忆。
// 与 ContextPolicy **正交**：ContextPolicy 管「裁剪」（把低相关 L0 事件归档），
// RecallPolicy 管「召回」（把 L2/L3 的相关记忆注入本轮）。两者默认值刻意相反——
// 裁剪是破坏性的，默认关（必须显式声明）；召回是只读增量、日常对话本就需要，
// 默认 auto（输入/注入），仅**工具**默认 none（工具输出多为噪声，按需声明）。
const (
	RecallPolicyNone = "none"
	RecallPolicyAuto = "auto"
)

// ValidRecallPolicy 校验召回策略取值；空串按调用面取默认值。
func ValidRecallPolicy(policy string) bool {
	switch policy {
	case "", RecallPolicyNone, RecallPolicyAuto:
		return true
	}
	return false
}

// 场面策略：决定一次输入是否参与**场面识别**（场景式记忆）。
// 与前两项再正交一轴：NoMemory 管「进不进记忆计算」、ContextPolicy 管
// 「裁不裁上下文」、RecallPolicy 管「召不召回记忆」，本项管的是
// 「这条输入算不算一场戏的一部分」——它决定输入会不会产出现场指纹
// （通道/对话对象/工具/话题/时段），进而决定会不会长出、命中、写入场景。
// 默认（空串或 ScenePolicyAuto）**参与**，保持既有行为：场景式记忆自
// 对所有通道无条件生效，没有开关。不默认关有两个原因：
//  1. 场景只**附加**现有记忆的检索路，不改记忆本体，默认关会让存量
//     通道突然失去场景召回；
//  2. 「关」是少数意图（内部信噪通道），少数意图不该是默认——
//     与 ContextPolicy 刻意相反（同为破坏性操作，那里是默认关）。
//
// 该关的典型是纯内部通道：system（内核自循环）、kernel、timer、healthcheck。
const (
	ScenePolicyAuto = "auto"
	ScenePolicyNone = "none"
)

// ValidScenePolicy 校验场面策略取值；空串等价于 ScenePolicyAuto。
func ValidScenePolicy(policy string) bool {
	switch policy {
	case "", ScenePolicyAuto, ScenePolicyNone:
		return true
	}
	return false
}

// InjectOptions 声明一次注入行为在记忆层与上下文层的表现。
// 零值 = 记入记忆 + 不裁剪上下文，与历史行为（三参数注入方法）完全一致，
// 因此调用方只有在确实需要改变行为时才需要填它。
// 为什么注入也要这两个标志：注入的内容来源千差万别——轮询到的频道消息
// 属于真实对话（该记），而“任务还在跑”“连接已重连”这类提醒不该污染记忆，
// 也不该把上下文按它的内容裁一遍。按调用点声明比按通道一刀切准确。
// NoMemory:       此次注入不参与记忆计算（向量化/关键词提取/蒸馏），原文仍留在上下文
// ContextPolicy:  此次注入后是否依据（清洗后的）内容裁剪上下文；默认不裁剪。
// RecallPolicy:   此次注入是否依据（清洗后的）内容召回相关记忆；默认 auto（召回）。
//
//	中断注入也允许声明 prune——它同样会携带内容进入上下文。
//
// CleanerName:    此次注入的内容用哪个**已注册的通道 cleaner** 清洗。
//
//	空串 = 按注入的 source 查通道定义（既有行为）。
//	为什么要能显式指定：注入的 source 未必是注册过的输入通道名，
//	而注入内容往往带 ANSI/JSON 包装，需要清洗后才是有效内容；
//	不指定就只能退到「按 source 查不到就不清洗」。
type InjectOptions struct {
	NoMemory      bool
	ContextPolicy string
	// RecallPolicy 声明此次注入是否据其内容召回相关记忆。
	// 空串 = 默认（输入/注入 auto，即保持既有「每条输入都召回」的行为）；
	// RecallPolicyNone 显式关闭（如中断通知的 meta 文本不该据它召回）。
	RecallPolicy string
	// ScenePolicy 声明此次注入是否参与场面识别（场景式记忆）。
	// 空串 = 默认参与（保持既有行为）；ScenePolicyNone 显式关闭，
	// 适用于不产生任何场面指纹的纯内部信号（心跳、自循环、内部状态）。
	ScenePolicy string
	CleanerName string

	// SecurityProfile 选择**本插件自己声明的命名安全限式**（可选）。
	// 例：QQ 声明两个档位
	//	Security().DeclareProfile(sdk.SecurityProfile{
	//	    Name: "qq.owner", Owner: "qq", AllowTools: []string{"*"},
	//	Security().DeclareProfile(sdk.SecurityProfile{
	//	    Name: "qq.guest", Owner: "qq", DenyTools: []string{"cmd_*", "files_write"},
	// 然后按发送者身份在注入时带上 `SecurityProfile: "qq.guest"`。
	// ## 缺省语义（重要）
	//	空串 = **不使用档位**，一切判定沿用内核默认安全策略
	// 也就是说这是**可选**参数：不声明、不传的插件行为与之前完全一致。
	SecurityProfile string

	// TurnHint 是**本轮附加提示**（可选）：插件把"这一轮才成立的事实"
	// 交给内核，由内核以 system 侧说明注入，**不混进用户消息正文**。
	// ## 为什么它属于 SDK 而不是某个插件自己拼字符串
	// 作为 SDK 字段后：提示是**结构化数据**，内核统一注入与审查，
	// 插件只负责陈述事实。
	// ## 该写什么 / 不该写什么（分工）
	//	该写：本轮渠道与回复 meta、群里是否必须 @、可用表情数量与用法、
	//	      本批合并了几条消息 —— **只放这一轮确定成立的事实**
	//	不该写：短句、别用 markdown、别客服腔、语气与黑名单
	//	      —— 那些是**人设**，静态且对所有轮次都成立
	// 多行用 "\n" 分隔；内核按行注入，空行忽略。
	TurnHint string

	// Priority 声明**中断注入**的优先级（仅 InjectInterrupt* 有意义）。
	// 取值 PriorityL1..PriorityL4；空等同 L1（默认级）。
	// L4 只有**内核级插件**能用（见 PriorityL4 注释）；外部插件的 L4 会被夹到 L3。
	// 排队注入（InjectText*/InjectInputSync）没有级别：它们本就是“不需及时处理”
	// 的那一类，可被任何中断打断。
	Priority string

	// Payload 是本次注入要额外并入事件 payload 的字段（**不透明**）。
	// QQ 插件的「对方正在输入中」必须只在**自己引起的** before_output 里发，
	// 而且要知道发给谁。但两条路都断了：
	//	· `on_input` 的 stageCtx 是局部变量（runStage 完就丢）
	//	· `before_output` 的 stageCtx 是内核**新建**的（emitResponse）
	//	⇒ 两者**不共享 Extra**，插件拿不到“这轮是谁引起的”
	// ## 为什么挂在 InjectOptions 而不是新造一个 Meta 字段
	// 但 `IOInjector` 接口全是 `(source, channel, text, opts)`，插件无法直接给 payload 加字段 —— 所以 payload 需要一个扩展口，而不是一个平行的新概念。
	// ## 内核怎么处理
	// 与真 payload 合并（同名键以本字段为准，但**内核保留字不允许覆盖**，
	// 否则插件能伪造 `context_policy`/`content` 等内核语义），
	// 然后在 emitResponse 里把**非内核保留键**原样透传到 `stageCtx.Extra`。
	// 内核不解释其中任何业务字段。
	Payload map[string]interface{}
}

// 中断优先级取值。
// L1..L3 任何插件都可声明；**L4 只有内核级插件**（编译期内置插件，
// 如 cli/webui/timer）才能声明——它用于实现真正的“立即打断”能力，
// 例如 WebUI 的终止按钮。外部插件（走 proc 桥）声明 L4 会被内核夹到 L3。
const (
	PriorityL1 = "L1"
	PriorityL2 = "L2"
	PriorityL3 = "L3"
	// PriorityL4 仅内核级（内置）插件可用；外部插件声明会被夹到 L3。
	PriorityL4 = "L4"
)

// ChannelDef 描述通道在记忆计算层的行为，与 ToolDef.NoMemory/Cleaner 语义一致。
// NoMemory: 此通道输入/输出不参与记忆计算（向量化/关键词提取/蒸馏），但原文保留在上下文中
// Cleaner:  计算层过滤函数，不改原文；仅在向量化/jieba/蒸馏/存档提取关键词时调用
// ContextPolicy: 此通道的输入到达后是否据此裁剪上下文，默认 none（不裁剪）
// RecallPolicy:  此通道的输入到达后是否据此召回相关记忆，默认 auto（召回）
// ScenePolicy:   此通道的输入到达后是否参与场面识别（场景式记忆），默认 auto（参与）
// JSON tag 是必需的：通道定义要跨进程传给内核，而 Cleaner 是函数（必须忽略）。
// 没有 tag 时既无法整体 marshal（func 不支持），又会诱使调用方手写字段白名单——
// 那样新增字段会被静默丢掉。
type ChannelDef struct {
	NoMemory      bool                `json:"no_memory,omitempty"`
	Cleaner       func(string) string `json:"-"`
	ContextPolicy string              `json:"context_policy,omitempty"`
	// RecallPolicy 见 InjectOptions.RecallPolicy；空串等价 auto（保持既有行为）。
	RecallPolicy string `json:"recall_policy,omitempty"`
	// ScenePolicy 见 InjectOptions.ScenePolicy；空串等价 auto（保持既有行为）。
	ScenePolicy string `json:"scene_policy,omitempty"`

	// Realtime 声明**本通道能承载 rt 流**（实时通话）。
	// ## 它是什么、不是什么
	// 它是**通道**侧的能力声明：「我这个通道知道怎么处理『新值作废旧值』的
	// 实时流」。与「目标 agent 是不是 rtchild」是两件事，两侧都要满足才能划拨
	// （内核侧校验见 Agent.AssignRealtime）。
	// ★ 它**不**表示"内核要产出音频"：`outputch(rt)` 只产出**文本**，
	//   怎么展示（含 TTS/播放）是本插件的事。
	// ★ 它**不是**准入门槛：不带本标记的普通通道同样可以划给 rtchild，
	//   只是不能承载 rt 流（计划 §2.3「标签不是准入门槛」）。
	Realtime bool `json:"realtime,omitempty"`
}

// StageContext provides context for stage handlers.
type StageContext struct {
	mu sync.RWMutex
	// AgentID / AgentType / IsChild 标明**这次阶段属于哪个 agent**。
	// ## 为什么必须在 ctx 里，而不是让插件自己推断
	// 同一个内核里**多个 agent 并发跑**（主 agent、驻留子、rt 子）。插件收到
	// 一次阶段调用时，靠 ctx 里现有的字段（LLMText / ToolCalls / Response）
	// 分不出“地是哪个 agent 的现场”—— 而那个现场是该 agent 私有的。
	// 具体后果：cli 广播 `tool_call` 时只能报工具名，不晓这一步是谁执行的；
	// 排查时无法回答「这个工具是主 agent 调的还是驻留子调的」。
	// 这与 `child.LogIdentity` 是同一类问题（包一层身份），但日志落在类型侧，
	// 而 stage 是所有类型共用的入口 ⇒ 身份必须由**基座**填，不能由类型各自拼。
	// ## 谁填
	// 基座在创建**任何** StageContext 时填（`RunStage` / `RunKernelDrivenStage`
	// 是唯一两个入口，它们先填再交给钩子与插件）。即使调用方自己建了 ctx，
	// 进入入口时也会被覆写为真实值 —— 调用点不需要记得填。
	AgentID   string
	AgentType string // 主 agent 的类型名（如 "main" / "resident" / "rt" / "worker"）
	IsChild   bool   // 是否为子 agent（主 agent 为 false）

	RawMessage       string
	UserID           string
	GroupID          string
	ContextMsgs      []map[string]interface{}
	LLMText          string
	ReasoningContent string
	TokenUsage       map[string]int
	ToolCalls        []ToolCall
	ToolResults      []ToolResult
	FinalText        string
	Response         *string
	Phase            Stage
	Memory           []MemItem
	NoMemory         bool
	Extra            map[string]interface{}
	Errors           []string // 阶段处理过程中的错误信息
}

func (c *StageContext) RLock()   { c.mu.RLock() }
func (c *StageContext) RUnlock() { c.mu.RUnlock() }
func (c *StageContext) Lock()    { c.mu.Lock() }
func (c *StageContext) Unlock()  { c.mu.Unlock() }
func (c *StageContext) IsResponded() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Response != nil
}

// MemItem represents a memory item in stage context.
type MemItem struct {
	Role    string  `json:"role"`
	Content string  `json:"content"`
	Score   float64 `json:"score"`
}

// ToolCall represents a model's request to call a tool.
type ToolCall struct {
	ID        string                 `json:"id"`
	Name      string                 `json:"name"`
	Plugin    string                 `json:"plugin,omitempty"`
	Arguments map[string]interface{} `json:"arguments"`
}

// ToolResult represents the result of a tool call.
type ToolResult struct {
	CallID  string      `json:"call_id"`
	Name    string      `json:"name"`
	Plugin  string      `json:"plugin,omitempty"`
	Success bool        `json:"success"`
	Result  interface{} `json:"result"`
}

// ToolError 描述一次工具调用的失败原因。
// 存在的理由：失败若只表达为文本，模型无法定位到字段，只能原样重试
// （参数被截断或 JSON 写坏，工具却只回报 "command is required" 这类与真因无关的错）。
// ⚠️ 零值语义：插件**不必**改用本类型。内核的失败识别同时兼容既有三种约定
// （{"error":…}、{"isError":true,…}、显式 error 返回），见 core.isToolError。
// 本类型是给**新写**的工具用的可选项，不是迁移要求。
type ToolError struct {
	// Field 是出错的参数字段名（参数校验失败时填）。
	Field string `json:"field,omitempty"`
	// Reason 是机器可读的原因码：required / type / unauthorized / timeout / not_found。
	Reason string `json:"reason"`
	// Detail 是人类可读的补充说明。
	Detail string `json:"detail,omitempty"`
	// Hint 是给模型的可执行指引（该改什么、不要重试什么）。
	Hint string `json:"hint,omitempty"`
}

// Error 实现 error，便于工具同时走 (ToolError, error) 通道。
func (e *ToolError) Error() string {
	if e == nil {
		return ""
	}
	s := e.Reason
	if e.Field != "" {
		s = e.Field + ": " + s
	}
	if e.Detail != "" {
		s += " (" + e.Detail + ")"
	}
	return s
}

// ToolDef describes a tool that the plugin exposes.
type ToolDef struct {
	Name        string                 `json:"name"`
	Plugin      string                 `json:"plugin,omitempty"`
	Description string                 `json:"description"`
	Parameters  map[string]interface{} `json:"parameters"`
	// SudoProvider 非空表示该工具是一个 sudo 授权请求途径（provider ID），
	// 由 PluginSDK.RegisterSudoProvider 自动填写；sudo 栈激活时只暴露此类工具。
	SudoProvider string `json:"sudo_provider,omitempty"`
	// AskProvider 非空表示该工具是一个 ask 回答途径（provider ID），
	// 由 PluginSDK.RegisterAskProvider 自动填写；只由内核在 ask 栈等待时内部调用，
	// 不暴露给模型工具表。
	AskProvider   string              `json:"ask_provider,omitempty"`
	NoMemory      bool                `json:"no_memory,omitempty"`      // 此工具输出不参与记忆计算，但原文保留
	Cleaner       func(string) string `json:"-"`                        // 计算层过滤函数，不改原文；仅在向量化/jieba/蒸馏时调用
	ContextPolicy string              `json:"context_policy,omitempty"` // 上下文策略：""(默认，不裁剪) / ContextPolicyNone / ContextPolicyPrune
	// RecallPolicy 声明此工具输出是否触发一次记忆召回（注入）。
	// ""(默认 none) / RecallPolicyNone / RecallPolicyAuto。
	// 默认 none：多数工具输出是噪声；需要「取回真实内容后据它召回」的工具（如 qq_get_message）应显式声明 auto。
	RecallPolicy string `json:"recall_policy,omitempty"`
	// ParallelSafe 声明此工具**可以被并发执行**（同一批多个 tool_call 同时跑）。
	// ⚠️ 零值 false 是刻意的：存量插件不改一行就得到**保守**行为
	//（整批串行），不会因升级被意外并发。声明它是**责任**而非特权。
	// 判据（三者皆满足才可并发）：
	//   · handler 自身线程安全（不持有跨调用的可变状态）
	//   · 不与同批其它工具争抢同一资源（SQLite 写、设备、同一输出通道）
	//   · 执行顺序无关（顺序敏感的工具应留 false，由内核保序）
	ParallelSafe bool `json:"parallel_safe,omitempty"`
	// NetworkArgs 声明本工具的参数里**哪些是网络地址**（参数名列表）。
	// 内核据此在**执行前**判 `core.security.sandbox.allow_network`：
	// 被禁时拒绝执行并把理由回给模型。与 PathArgs 同一套声明式边界
	// （插件只写"哪个参数是地址"，判定规则全在内核一处）。
	// ★ 为什么必须声明而不是"扫所有像 URL 的字符串"：
	// `command` 里可能内嵌 curl、`text` 里可能贴了个链接 —— 按模式扫描会
	// 把"描述一个 URL"误判成"访问这个 URL"，直接拒掉正常对话。
	// ★ 不声明 = 不判（存量插件零改动）。
	NetworkArgs []string `json:"network_args,omitempty"`

	// PathArgs 声明本工具的参数里**哪些是文件系统路径**（参数名列表）。
	// 内核据此在**执行前**做两件事（插件完全无感知，不需要自己判断）：
	//	① 沙箱判定（core.security.sandbox.read_roots / write_roots）
	//	   —— 路径落在允许根之外 ⇒ 拒绝执行，理由回给模型
	//	② L0 写前留档（受保护路径如 /etc/ 被覆盖前，原文存档供 guard 还原）
	// ★ 为什么由**内核**做而不是插件自己判：
	//	· 插件各写一套 = 被约束者决定约束（拒绝语义散落、插件崩了策略就没了）
	//	· 外部插件（独立 plugin.bin 子进程）根本拿不到内核的文件系统策略
	//	· 声明式：插件只写「哪个参数是路径」，判定规则全在内核一处
	// ★ 不声明 = 不做路径判定（存量插件不改一行，行为与升级前逐字一致）。
	// ⚠️ 别把它写成"所有字符串参数"：`command` / `text` 里的路径要按
	// 命令语法解析才知道，**瞎猜会误拒**（future-plan §1.3 明确否决了那种做法）。
	PathArgs []string `json:"path_args,omitempty"`

	// Serial 声明本工具**必须**串行 —— ParallelSafe 的反向标记。
	// 为什么需要它：ParallelSafe 的零值 false 已经表达"安全/串行"，
	// 插件无法区分"我没想过"和"我确认过必须串行"。一旦工具作者需要
	// 把"这里**故意**串行，是有原因的"写进代码（而不只是没填），
	// 这个区分就是必需的 —— 否则只能靠命名约定传递意图。
	// 适用场景：读操作但有隐含顺序约束（终端 read/resize 这类共享会话
	// 状态）、或写操作虽已加锁但需要串行以获得可预测的交错顺序。
	// 判据优先级：**Serial 胜出**。显式声明"必须串行"不允许被
	// ParallelSafe 或任何默认值覆盖。
	Serial bool `json:"serial,omitempty"`
	// Timeout 声明本工具单次执行允许的最长时间（如 "2m"、"90s"）。
	// 为零值时的行为：留空 = 用内核默认（60s）。存量插件不改一行，
	// 行为与改动前逐字一致。声明它是**责任**：写长了要确保工具真能收敛，
	// 否则会把"卡死"拖得更久。
	// 内核会取 min(声明值, 内核硬上限 10m)：防止插件声明成 0（无限）
	// 或荒唐的大值把队列堵死。
	Timeout string `json:"timeout,omitempty"`
}

// IOInjector provides methods for injecting input and interrupts into the agent pipeline.
// All methods accept (source, channel) where channel is the target output channel
// for routing the agent's response.
type IOInjector interface {
	InjectInterruptText(source, channel, text string)
	InjectText(source, channel, text string)
	InjectTextNoMemory(source, channel, text string)
	// InjectInputSync 注入输入事件并同步等待 agent 回复，返回回复文本（无回复时返回空串）。
	// 用于通道消息的完整闭环：收到入站 → agent 处理 → 回复取回 → 送回通道。
	InjectInputSync(source, channel, text string) string
	// SetToolBlocks 插件工具注入多模态内容块（image_url/audio_url），内核在下一条
	// tool message 的 content 数组里带上这些块，让模型在后续轮次看到图/听到音频。
	SetToolBlocks(blocks []ContentBlock)
	InjectInputMedia(source, channel, text string, blocks []ContentBlock)
	InjectInputMediaSync(source, channel, text string, blocks []ContentBlock) string
	InjectInterruptMedia(source, channel, text string, blocks []ContentBlock)

	// 以下 Opts 变体让调用点在**这一次注入**上声明记忆与裁剪行为。
	// 上面那些不带 opts 的方法等价于传零值 InjectOptions（记入记忆 + 不裁剪），
	// 保留它们是为了不破坏已有插件；新代码应当用 Opts 变体把意图写清楚。
	InjectTextOpts(source, channel, text string, opts InjectOptions)
	InjectInterruptTextOpts(source, channel, text string, opts InjectOptions)
	InjectInputSyncOpts(source, channel, text string, opts InjectOptions) string
	InjectInputMediaOpts(source, channel, text string, blocks []ContentBlock, opts InjectOptions)
	InjectInputMediaSyncOpts(source, channel, text string, blocks []ContentBlock, opts InjectOptions) string
	InjectInterruptMediaOpts(source, channel, text string, blocks []ContentBlock, opts InjectOptions)
}

// EventType identifies the kind of system event.
type EventType string

const (
	EventRawInput      EventType = "raw_input"
	EventAgentOutput   EventType = "agent_output"
	EventAgentLLMChain EventType = "agent_llm_chain"
	EventToolCall      EventType = "tool_call"
	EventReasoning     EventType = "reasoning"
	EventStage         EventType = "stage"
	EventSystem        EventType = "system"

	// 流式增量事件（token 级）：核心 process() 流式化后每收到一个增量块发布。
	// 客户端可选订做真逐 token 渲染；聚合事件仍照常发布，旧订阅者不受影响。
	EventReasoningDelta EventType = "reasoning_delta"
	EventContentDelta   EventType = "content_delta"
)

// Event represents a system event published by the kernel.
type Event struct {
	Type      EventType              `json:"type"`
	Source    string                 `json:"source"`
	Payload   map[string]interface{} `json:"payload"`
	Timestamp int64                  `json:"timestamp"`
}

// EventHandler processes a system event.
type EventHandler func(evt *Event)

// EventSubscriber allows plugins to subscribe to kernel events.
// This is a restricted interface: plugins can subscribe but the kernel
// controls which events are delivered.
type EventSubscriber interface {
	Subscribe(eventType EventType, handler EventHandler) func()
}

// PluginMgrAPI 提供插件管理能力（外部插件可调用）。
// 由 bridge 注入 dispatch 实现，走 C ABI CORE_PLUGIN_RELOAD_ONE 等。
type PluginMgrAPI interface {
	// ReloadOne 重载单个插件（停止后重新加载）。
	ReloadOne(name string) error
	// ListLoadedPlugins 列出已加载插件。
	ListLoadedPlugins() []string
	// IsPluginDisabled 查询插件是否被**持久**禁用。
	IsPluginDisabled(name string) bool

	// ---- 运行态启停（设计 docs/zh/kernel-modularization-design.md §2.6.7）----
	// ★ 与 DisablePlugin/EnablePlugin 的区别（这是这两个方法存在的全部理由）：
	//	DisablePlugin/EnablePlugin ⇒ 改**持久**状态（disabled_plugins 配置）
	//	StopPlugin/StartPlugin     ⇒ 只改**运行**状态，不写任何配置
	// 心智模型：插件是 agent 的应用程序。
	//   · disabled_plugins = 系统里"禁止运行这个程序"（持久决定）
	//   · runtimeStopped   = 用户"现在关掉这个窗口"（运行决定，重启复位）

	// StopPlugin 运行态关闭：现在停掉，**不改持久状态**。重启后按
	// auto_start + disabled_plugins 正常决定。
	// 拒绝作用于 pluginmgr 自身与 webui（自锁/失联，内核层面拦死）。
	StopPlugin(name string) error
	// StartPlugin 运行态启动：现在拉起，**不解除持久禁用**。
	// 被持久禁用的插件会被拒绝（提示先用 EnablePlugin）——
	// 持久禁用是用户的明确决定，运行态操作不该绕过它。
	StartPlugin(name string) error
	// IsPluginRuntimeStopped 查询插件是否处于运行态关闭。
	IsPluginRuntimeStopped(name string) bool
}

// StageScope controls which events a stage handler receives.
type StageScope int

const (
	// StageScopeGlobal receives all stage events (default).
	StageScopeGlobal StageScope = 0
	// StageScopeOwnTools only receives events for this plugin's own tool calls
	// (before_toolcall / after_toolcall only). Other stages degrade to global.
	StageScopeOwnTools StageScope = 1
)

// ToolRegistrar registers a tool dynamically.
type ToolRegistrar func(name string, def ToolDef, handler ToolHandler) error

// StageRegistrar registers a stage handler.
type StageRegistrar func(stage Stage, handler StageHandler)

// APIRegistrar registers a plugin API for external access.
type APIRegistrar func(name string) error

// InputChannelRegistrar registers an input channel with its memory behavior.
type InputChannelRegistrar func(name string, def ChannelDef) error

// OutputChannelRegistrar registers an output channel that the output_send tool can use.
type OutputChannelRegistrar func(name string, caps int, desc string, def ChannelDef, handler ToolHandler) error

// OutputChannelUnregistrar 注销一个输出通道。
// 为什么需要它：输出通道不止有"启动时注册一次"的静态通道，还有**随外部资源生灭**的
// 动态通道 —— 典型是远程设备：`device/<id>` 只在设备在线期间存在，设备掉线后
// 必须注销，否则 output_list_channels 会一直列着它、模型会往一个死通道发消息。
type OutputChannelUnregistrar func(name string) error

// Output capability flags
const (
	CapText       = 1
	CapFile       = 2
	CapImage      = 4
	CapAudio      = 8
	CapStructured = 16
)

// PluginSDK is the main API surface provided to plugins at runtime.
// It wraps tool registration, settings, memory, knowledge, LLM, and IO injection.
type PluginSDK struct {
	name           string
	regTool        ToolRegistrar
	regToolCtx     ToolRegistrarCtx
	regStage       StageRegistrar
	regAPI         APIRegistrar
	regOutput      OutputChannelRegistrar
	regOutputUnreg OutputChannelUnregistrar
	regInput       InputChannelRegistrar
	regSudoRequire SudoRequireRegistrar
	sudo           SudoAPI
	ask            AskAPI
	io             IOInjector
	mem            MemoryAPI
	textMem        TextMemoryAPI
	docMem         DocMemoryAPI
	know           KnowledgeAPI
	llm            LLMAPI
	sett           SettingsAPI
	social         SocialAPI
	secrets        SecretsAPI
	security       SecurityAPI
	sysPrompt      SystemPromptAPI
	rawFiles       RawFilesAPI
	skills         SkillAPI
	events         EventSubscriber
	regAgentType   AgentTypeRegistrar
	unregAgentType AgentTypeUnregistrar
	plgMgr         PluginMgrAPI
	kernelCtl      KernelControlAPI

	// proxyReg 是反代声明的注册回调（内置插件经 RegisterProxy 声明服务）。
	// 与上面的 API 字段同受 apiMu 保护——写方是内核注入，读方是插件 Start
	// 起的 goroutine。
	proxyReg ProxyRegistrar

	// proxyWarn 是「RegisterProxy 调用但无注册回调」时的告警钩子。
	// 外部插件（子进程）就是这种情况 —— 见 RegisterProxy 的说明。
	// 未注入时为 nil（工具链/单测保持安静）。
	proxyWarn ProxyRegistrarMissing

	// updateReg 是自更新实现的注册回调，由内核注入（见 SetUpdateRegistrar）。
	// 与上面的 API 字段同受 apiMu 保护——写方是内核注入，读方是插件入口。
	updateReg UpdateRegistrar

	// updateHandlerReg 是按 op 注册回调的注册面（见 SetUpdateHandlerRegistrar）。
	//
	// 外部插件（子进程）走这条：Go 接口过不了 ABI，拆成三个 request→response
	// 回调，内核经 update.invoke 反向调用。内置插件进程内用 updateReg。
	updateHandlerReg UpdateHandlerRegistrar

	// apiMu 保护上面这些由内核注入的 API 字段，以及 autoRestart。
	// 这些字段的写方与读方天然跨 goroutine：
	//   - 写方是内核（加载/重载插件时注入 API）与插件自己（SetAutoRestart）；
	//   - 读方是插件在 Start() 里起的后台 goroutine（轮询、监听、定时器
	//     都要拿 injector 往管道里注消息），以及内核 registry —— 它在
	//     另一个 goroutine 读 AutoRestart() 决定崩溃后是否重启。
	// SetAutoRestart 的文档用法本身就是「连接建立后再决定能否自动重启」，
	// 而连接建立通常发生在后台 goroutine 里，于是这对读写必然并发。
	// 约定：只在持锁期间取字段值，取完立刻释放再调用。
	// 持锁调用会把 InjectInputSync 这类阻塞到 agent 回复（可达数分钟）的
	// 方法与 SetIOInjector 串到一起，让插件重载卡死。
	apiMu sync.RWMutex

	autoRestart bool

	stopMu       sync.Mutex
	stopHandlers []func()

	removeMu       sync.Mutex
	removeHandlers []func()
}

// New creates a PluginSDK with the given dependencies.
func New(name string, sett SettingsAPI, regTool ToolRegistrar, regStage StageRegistrar, regAPI APIRegistrar, regOutput OutputChannelRegistrar) *PluginSDK {
	return &PluginSDK{
		name:        name,
		sett:        sett,
		regTool:     regTool,
		regStage:    regStage,
		regAPI:      regAPI,
		regOutput:   regOutput,
		autoRestart: true,
	}
}

// PluginName returns the name of the plugin.
func (s *PluginSDK) PluginName() string { return s.name }

// SetUpdateRegistrar injects the update-registration callback.
//
// 由内核在加载插件时调用；未注入时 RegisterUpdate 会 panic
// （注册了更新实现却没有接收方，属于接线错误，应当立刻暴露）。
func (s *PluginSDK) SetUpdateRegistrar(reg UpdateRegistrar) {
	s.apiMu.Lock()
	defer s.apiMu.Unlock()
	s.updateReg = reg
}

// registerUpdate hands the provider to the kernel-injected registrar.
func (s *PluginSDK) registerUpdate(provider UpdateProvider) {
	s.apiMu.RLock()
	reg := s.updateReg
	s.apiMu.RUnlock()
	if reg == nil {
		panic("sdk: RegisterUpdate called but no UpdateRegistrar injected (kernel must call SetUpdateRegistrar)")
	}
	reg.RegisterUpdate(provider)
}

// SetUpdateHandlerRegistrar injects the per-op handler registration surface.
//
// 由 hmapdev 生成的插件侧运行时（proc_main.go.tmpl）在 buildPluginSDK 里调用；
// handler 存在插件进程内，内核经 update.invoke 反向调用。
func (s *PluginSDK) SetUpdateHandlerRegistrar(reg UpdateHandlerRegistrar) {
	s.apiMu.Lock()
	defer s.apiMu.Unlock()
	s.updateHandlerReg = reg
}

// RegisterUpdateHandler registers the handler for one update op.
//
// op 取 sdk.UpdateOpCheck / UpdateOpDryRun / UpdateOpApply；handler 为 nil 表示注销。
// 外部插件（子进程）的入口；内置插件请用 RegisterUpdate。
func (s *PluginSDK) RegisterUpdateHandler(op string, handler UpdateHandler) error {
	s.apiMu.RLock()
	reg := s.updateHandlerReg
	s.apiMu.RUnlock()
	if reg == nil {
		return fmt.Errorf("sdk: RegisterUpdateHandler called but no UpdateHandlerRegistrar injected " +
			"(hmapdev-generated runtime must call SetUpdateHandlerRegistrar)")
	}
	return reg.RegisterUpdateHandler(op, handler)
}

// Settings returns the settings API for reading/writing plugin configuration.
// sett 在 New 时一次性写入且无 setter，故不需要加锁。
func (s *PluginSDK) Settings() SettingsAPI { return s.sett }

// Memory returns the graph memory API (may be nil if not available).
func (s *PluginSDK) Memory() MemoryAPI {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.mem
}

// TextMemory returns the text memory API (may be nil if not available).
func (s *PluginSDK) TextMemory() TextMemoryAPI {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.textMem
}

// DocMemory returns the document memory API (may be nil if not available).
func (s *PluginSDK) DocMemory() DocMemoryAPI {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.docMem
}

// Knowledge returns the knowledge store API (may be nil if not available).
func (s *PluginSDK) Knowledge() KnowledgeAPI {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.know
}

// LLM returns the LLM provider API (may be nil if not available).
func (s *PluginSDK) LLM() LLMAPI {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.llm
}

// Social returns the social graph API (may be nil if not available).
// Skills returns the kernel skill service API (may be nil if not available).
func (s *PluginSDK) Skills() SkillAPI {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.skills
}

// Secrets returns the kernel secret vault API.
// ★ 内核未启用安全模块时它**不是 nil**，而是 Available() 返回 false 的
// 实现 —— 这样插件可以统一地"先问 Available 再决定"，不必到处判空。
func (s *PluginSDK) Secrets() SecretsAPI {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.secrets
}

// Security 返回**策略声明面**（插件声明安全档位；判定由内核执行）。
// ★ 只声明、不判定：本接口没有 CheckTool 之类的方法 —— 那属于内核。
// 插件自判会让策略分散到每个插件、且插件崩溃即策略失效。
func (s *PluginSDK) Security() SecurityAPI {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.security
}

// SystemPrompt 返回**系统提示词声明面**（插件声明自己的段；渲染由内核做）。
// ★ 只声明、不渲染：本接口没有"设置整个 system prompt"的方法。
// 插件能改的只有自己那段（段名以插件名开头，内核强制），
// 否则任一插件都能改写别人的人格/安全说明。
func (s *PluginSDK) SystemPrompt() SystemPromptAPI {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.sysPrompt
}

// SetSystemPromptAPI 由内核注入声明面的实现（插件不调用）。
func (s *PluginSDK) SetSystemPromptAPI(v SystemPromptAPI) {
	s.apiMu.Lock()
	defer s.apiMu.Unlock()
	s.sysPrompt = v
}

func (s *PluginSDK) Social() SocialAPI {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.social
}

// Events returns the event subscriber for listening to kernel events (may be nil if not available).
// AgentTypes 返回**子 agent 类型注册面**（内置插件专用）。
// ★ 只有内置插件（线程化、同地址空间）能真正注册成功：
//
//	载荷要携带真正的 Go 函数值，跨进程插件结构上送不进。
//	内核侧还会再查一次 IsBuiltinPlugin（运行期事实，静态策略表表达不了）。
func (s *PluginSDK) AgentTypes() AgentTypeAPI {
	return agentTypeAPI{s: s}
}

// SetAgentTypeRegistrar 由**运行时**注入注册口（插件业务代码不用调它）。
func (s *PluginSDK) SetAgentTypeRegistrar(r AgentTypeRegistrar, u AgentTypeUnregistrar) {
	s.apiMu.Lock()
	s.regAgentType = r
	s.unregAgentType = u
	s.apiMu.Unlock()
}

// AgentTypeAPI 是 s.AgentTypes() 返回的注册面。
type AgentTypeAPI interface {
	// Register 登记一个子 agent 类型（含特化的 agentloop）。
	Register(def AgentTypeDef) error
	// Unregister 撤销（仍有存活实例 ⇒ 拒绝并列出 id）。
	Unregister(typeName string) error
}

// agentTypeAPI 是 AgentTypeAPI 的实现（转发到注入的 registrar）。
type agentTypeAPI struct{ s *PluginSDK }

func (a agentTypeAPI) Register(def AgentTypeDef) error {
	a.s.apiMu.RLock()
	reg := a.s.regAgentType
	a.s.apiMu.RUnlock()
	if reg == nil {
		// 未注入 = 宿主不支持（外部插件 / 裁剪版内核）。响亮失败，不静默。
		return errAgentTypeUnavailable
	}
	// 声明者身份由**运行时**补（插件不该能冒充别的插件）。
	return reg(def)
}

func (a agentTypeAPI) Unregister(typeName string) error {
	a.s.apiMu.RLock()
	unreg := a.s.unregAgentType
	a.s.apiMu.RUnlock()
	if unreg == nil {
		return errAgentTypeUnavailable
	}
	return unreg(typeName)
}

// errAgentTypeUnavailable 表示宿主不提供类型注册面。
var errAgentTypeUnavailable = errTypeUnavailable("子 agent 类型注册不可用：宿主未注入注册面" +
	"（外部插件结构上无法注册类型 —— 载荷需要携带 Go 函数值）")

type errTypeUnavailable string

func (e errTypeUnavailable) Error() string { return string(e) }

func (s *PluginSDK) Events() EventSubscriber {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.events
}

// Sudo 返回插件使用的 sudo 运行时面（Require / Requests / Resolve）。
func (s *PluginSDK) Sudo() SudoAPI {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.sudo
}

// SetSudoAPI 由内核/桥接运行时注入 SudoAPI 实现。
func (s *PluginSDK) SetSudoAPI(api SudoAPI) {
	s.apiMu.Lock()
	s.sudo = api
	s.apiMu.Unlock()
}

// SetSudoRequireRegistrar 由内核/桥接运行时注入 sudo_require 注册回调。
func (s *PluginSDK) SetSudoRequireRegistrar(r SudoRequireRegistrar) {
	s.apiMu.Lock()
	s.regSudoRequire = r
	s.apiMu.Unlock()
}

// Ask 返回插件使用的 ask 运行时面（Requests / Resolve）。
func (s *PluginSDK) Ask() AskAPI {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.ask
}

// SetAskAPI 由内核/桥接运行时注入 AskAPI 实现。
func (s *PluginSDK) SetAskAPI(api AskAPI) {
	s.apiMu.Lock()
	s.ask = api
	s.apiMu.Unlock()
}

// RegisterAskProvider 注册本插件的一条 ask 回答途径（默认工具名 ask_reply_<name>）。
// 该工具不进入模型工具表，只由内核在 ask 栈等待期间内部调用。
func (s *PluginSDK) RegisterAskProvider(name string, def AskProviderDef, handler ToolHandler) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("ask: provider name must not be empty")
	}
	if !validSudoProviderName(name) {
		return fmt.Errorf("ask: invalid provider name %q (allowed: letters, digits, . _ -)", name)
	}
	toolName := strings.TrimSpace(def.ToolName)
	if toolName == "" {
		toolName = "ask_reply_" + name
	}
	if !validSudoToolName(toolName) {
		return fmt.Errorf("ask: invalid provider tool name %q", toolName)
	}
	params := def.Parameters
	if params == nil {
		params = map[string]interface{}{"type": "object", "properties": map[string]interface{}{}}
	}
	td := ToolDef{
		Name:        toolName,
		Description: def.Description,
		Parameters:  params,
		AskProvider: name,
	}
	return s.RegisterTool(toolName, td, handler)
}

// RegisterSudoRequire 注册本插件的一个 sudo_require 触发项（如 "cmd_run"）。
// 完整授权项标识为 <plugin>.<item>，用于按插件/项的启停配置。
func (s *PluginSDK) RegisterSudoRequire(item string, def SudoRequireDef) error {
	item = strings.TrimSpace(item)
	if item == "" {
		return fmt.Errorf("sudo: require item must not be empty")
	}
	s.apiMu.RLock()
	reg := s.regSudoRequire
	s.apiMu.RUnlock()
	if reg == nil {
		return fmt.Errorf("sudo: require registrar is not available")
	}
	return reg(item, def)
}

// RegisterSudoProvider 像 RegisterOutputChannel 一样注册本插件的一条 sudo
// 授权请求途径：name 是 provider 标识（默认对外工具名 sudo_request_<name>），
// handler 是收到待处理请求后发起/完成验证的工具处理体。
// 该工具在普通工具表中受既有插件/工具授权过滤；压栈后仅这类工具可见。
func (s *PluginSDK) RegisterSudoProvider(name string, def SudoProviderDef, handler ToolHandler) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("sudo: provider name must not be empty")
	}
	if !validSudoProviderName(name) {
		return fmt.Errorf("sudo: invalid provider name %q (allowed: letters, digits, . _ -)", name)
	}
	toolName := strings.TrimSpace(def.ToolName)
	if toolName == "" {
		toolName = "sudo_request_" + name
	}
	if !validSudoToolName(toolName) {
		return fmt.Errorf("sudo: invalid provider tool name %q", toolName)
	}
	params := def.Parameters
	if params == nil {
		params = map[string]interface{}{"type": "object", "properties": map[string]interface{}{}}
	}
	td := ToolDef{
		Name:         toolName,
		Description:  def.Description,
		Parameters:   params,
		SudoProvider: name,
	}
	return s.RegisterTool(toolName, td, handler)
}

func validSudoProviderName(name string) bool {
	if name == "" || len(name) > 48 {
		return false
	}
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func validSudoToolName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

// SetToolRegistrarCtx 由**运行时**注入带 ctx 的注册口。
// 插件业务代码不需要调用它：proc 模板在自己的初始化里注入，
// 之后插件用 RegisterToolCtx 注册的工具就会进入可取消路径。
func (s *PluginSDK) SetToolRegistrarCtx(r ToolRegistrarCtx) {
	s.apiMu.Lock()
	s.regToolCtx = r
	s.apiMu.Unlock()
}

// RegisterToolCtx 注册一个**可取消**的工具（可选，长任务推荐）。
// 宿主不支持时自动降级到 RegisterTool 并包一层 context.Background()：
// 功能不丢，只是拿不到取消。插件不必为此写两套代码。
func (s *PluginSDK) RegisterToolCtx(name string, def ToolDef, handler ToolHandlerCtx) error {
	if def.Plugin == "" {
		def.Plugin = s.name
	}
	s.apiMu.RLock()
	regCtx, regLegacy := s.regToolCtx, s.regTool
	s.apiMu.RUnlock()

	if regCtx != nil {
		return regCtx(name, def, handler)
	}
	if regLegacy != nil {
		return regLegacy(name, def, AsToolHandler(handler))
	}
	return nil
}

// RegisterTool registers a tool that the LLM can call.
func (s *PluginSDK) RegisterTool(name string, def ToolDef, handler ToolHandler) error {
	if def.Plugin == "" {
		def.Plugin = s.name
	}
	if s.regTool != nil {
		return s.regTool(name, def, handler)
	}
	return nil
}

// RegisterStage registers a handler for a pipeline stage.
//
//	scope: StageScopeGlobal (default) — receives all stage events.
//	       StageScopeOwnTools — only before_toolcall/after_toolcall for this plugin's tools.
func (s *PluginSDK) RegisterStage(stage Stage, handler StageHandler, scope ...StageScope) {
	if s.regStage == nil {
		return
	}
	sc := StageScopeGlobal
	if len(scope) > 0 {
		sc = scope[0]
	}
	if sc == StageScopeGlobal {
		s.regStage(stage, handler)
		return
	}
	// OwnTools scope — only for before_toolcall / after_toolcall
	if stage != StageBeforeToolcall && stage != StageAfterToolcall {
		s.regStage(stage, handler)
		return
	}
	s.regStage(stage, func(ctx *StageContext) error {
		ctx.RLock()
		match := false
		switch stage {
		case StageBeforeToolcall:
			match = len(ctx.ToolCalls) > 0 && ctx.ToolCalls[0].Plugin == s.name
		case StageAfterToolcall:
			match = len(ctx.ToolResults) > 0 && ctx.ToolResults[0].Plugin == s.name
		}
		ctx.RUnlock()
		if !match {
			return nil
		}
		return handler(ctx)
	})
}

// RegisterPluginAPI registers this plugin's API for access by other plugins.
func (s *PluginSDK) RegisterPluginAPI(name string) error {
	if s.regAPI != nil {
		return s.regAPI(name)
	}
	return nil
}

// RegisterOutputChannel registers an output channel that the output_send tool can route to.
// 与 RegisterInputChannel 的分工：本函数声明**出站**（output_send__<name> 的回复发给谁）；
// 入站（谁会往 <name> 注入输入）是另一件事，用 RegisterInputChannel 声明。
// 若该通道同时也是你的注入入口，两个都要登记。
// name: channel name (e.g. "qq", "webui")。
// ❗**命名约束**：内核会把通道名拼进 LLM 的函数名（`output_send__<name>`），
// 而上游对函数名的规范是 `^[a-zA-Z0-9_-]{1,64}$`。违反的后果不是"这个工具不可用"，
// 而是**整条请求被上游 400 拒绝**（`Invalid 'tools[N].function.name'`），
// 网关的 auto tier 会全链条失败 —— 表现成"整个 agent 不说话了"。
// 所以通道名只能用 `[A-Za-z0-9_-]`，且总长要留出 `output_send__`（13 字符）的余量。
// 若通道名来自外部输入（设备自报 id 之类），请**在插件侧派生一个合规且唯一的名字**，
// 而不是把原始值直接当通道名。
// caps: bitmask of supported output capabilities (CapText, CapFile, etc.)
// desc: description of the channel, expected meta format, and type enum
// def:  通道在记忆计算层的行为（NoMemory/Cleaner）
// handler: receives args map with keys: payload (string), type (string), meta (string|optional)
func (s *PluginSDK) RegisterOutputChannel(name string, caps int, desc string, def ChannelDef, handler ToolHandler) error {
	s.apiMu.RLock()
	reg := s.regOutput
	s.apiMu.RUnlock()
	if reg != nil {
		return reg(name, caps, desc, def, handler)
	}
	return nil
}

// UnregisterOutputChannel 注销一个输出通道（动态通道随资源生灭时必须调用）。
func (s *PluginSDK) UnregisterOutputChannel(name string) error {
	s.apiMu.RLock()
	reg := s.regOutputUnreg
	s.apiMu.RUnlock()
	if reg != nil {
		return reg(name)
	}
	return nil
}

// RegisterInputChannel registers an input channel with its memory behavior.
// 契约：**凡是用 InjectText*/InjectInput*/InjectInterrupt*(source, "<name>", ...)
// 注入的通道名，都应当在这里登记**。inputch 是内核里最基本的**输入路由单位**：
// 只有登记过的通道才能在 inputch 登记表里出现，父 agent 才能"把某个 inputch 划给驻留子"；
// 没登记就划分会直接失败（`inputch 未注册`）。
// 只登记输出通道（RegisterOutputChannel）而没登记输入通道时，内核会兜底登记同名
// inputch 并打告警日志 —— 兜底只为兼容老插件，新插件请显式登记。
// def.NoMemory: 此通道输入不参与记忆计算
// def.Cleaner:  计算层对输入文本清洗后（不改原文）再向量化/提关键词
func (s *PluginSDK) RegisterInputChannel(name string, def ChannelDef) error {
	s.apiMu.RLock()
	reg := s.regInput
	s.apiMu.RUnlock()
	if reg != nil {
		return reg(name, def)
	}
	return nil
}

// 以下 setter 由内核在启动/重载时调用，与插件后台 goroutine 的读并发，故加锁。

// SetOutputChannelRegistrar sets the output channel registrar (called by the core at startup).
func (s *PluginSDK) SetOutputChannelRegistrar(r OutputChannelRegistrar) {
	s.apiMu.Lock()
	s.regOutput = r
	s.apiMu.Unlock()
}

// SetOutputChannelUnregistrar sets the output channel unregistrar (called by the core at startup).
func (s *PluginSDK) SetOutputChannelUnregistrar(r OutputChannelUnregistrar) {
	s.apiMu.Lock()
	s.regOutputUnreg = r
	s.apiMu.Unlock()
}

// SetInputChannelRegistrar sets the input channel registrar (called by the core at startup).
func (s *PluginSDK) SetInputChannelRegistrar(r InputChannelRegistrar) {
	s.apiMu.Lock()
	s.regInput = r
	s.apiMu.Unlock()
}

// SetIOInjector sets the IO injector (called by the core at startup).
func (s *PluginSDK) SetIOInjector(io IOInjector) {
	s.apiMu.Lock()
	s.io = io
	s.apiMu.Unlock()
}

// SetMemoryAPI sets the memory API (called by the core at startup).
// RawFiles 返回随包分发资源的读取接口（内核装配时注入）。
// 未注入时返回 nil —— 那是旧内核或测试环境。插件应判空后**响亮失败**，
// 而不是拿一个空实现继续（会表现为"资源读出来是空的"，与"资源不存在"难区分）。
func (s *PluginSDK) RawFiles() RawFilesAPI {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.rawFiles
}

// SetRawFilesAPI 由内核装配时注入（插件不调用它）。
func (s *PluginSDK) SetRawFilesAPI(v RawFilesAPI) {
	s.apiMu.Lock()
	s.rawFiles = v
	s.apiMu.Unlock()
}

// SetSecretsAPI 由内核装配时注入（插件不调用它）。
func (s *PluginSDK) SetSecretsAPI(v SecretsAPI) {
	s.apiMu.Lock()
	s.secrets = v
	s.apiMu.Unlock()
}

// SetSkillsAPI 由内核/桥接运行时注入 skill 服务实现（插件业务代码不调用）。
func (s *PluginSDK) SetSkillsAPI(v SkillAPI) {
	s.apiMu.Lock()
	s.skills = v
	s.apiMu.Unlock()
}

// SetSecurityAPI 由内核注入策略声明面的实现（插件不调用）。
func (s *PluginSDK) SetSecurityAPI(v SecurityAPI) {
	s.apiMu.Lock()
	s.security = v
	s.apiMu.Unlock()
}

func (s *PluginSDK) SetMemoryAPI(mem MemoryAPI) {
	s.apiMu.Lock()
	s.mem = mem
	s.apiMu.Unlock()
}

func (s *PluginSDK) SetTextMemoryAPI(tm TextMemoryAPI) {
	s.apiMu.Lock()
	s.textMem = tm
	s.apiMu.Unlock()
}

func (s *PluginSDK) SetDocMemoryAPI(dm DocMemoryAPI) {
	s.apiMu.Lock()
	s.docMem = dm
	s.apiMu.Unlock()
}

func (s *PluginSDK) SetKnowledgeAPI(kn KnowledgeAPI) {
	s.apiMu.Lock()
	s.know = kn
	s.apiMu.Unlock()
}

func (s *PluginSDK) SetLLMAPI(llm LLMAPI) {
	s.apiMu.Lock()
	s.llm = llm
	s.apiMu.Unlock()
}

func (s *PluginSDK) SetSocialAPI(social SocialAPI) {
	s.apiMu.Lock()
	s.social = social
	s.apiMu.Unlock()
}

func (s *PluginSDK) SetEventSubscriber(es EventSubscriber) {
	s.apiMu.Lock()
	s.events = es
	s.apiMu.Unlock()
}

// SetPluginMgrAPI sets the plugin manager API (called by the bridge at startup).
func (s *PluginSDK) SetPluginMgrAPI(pm PluginMgrAPI) {
	s.apiMu.Lock()
	s.plgMgr = pm
	s.apiMu.Unlock()
}

// PluginMgr returns the plugin manager API (ReloadOne / ReloadPlugins / list).
// May be nil if the host did not wire it.
func (s *PluginSDK) PluginMgr() PluginMgrAPI {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.plgMgr
}

// SetKernelControlAPI sets the kernel control API (restart/shutdown).
// Called by the bridge at startup; nil means "not available".
func (s *PluginSDK) SetKernelControlAPI(k KernelControlAPI) {
	s.apiMu.Lock()
	s.kernelCtl = k
	s.apiMu.Unlock()
}

// KernelControl returns the kernel control API (restart / shutdown).
// 可能为 nil（宿主没接这条通道，或插件没有 kernel-control 能力组）。
// 调用方必须判 nil —— 拿到 nil 时应当如实告知用户"当前环境不支持"，
// 而不是假装点了没反应的按钮还能用。
func (s *PluginSDK) KernelControl() KernelControlAPI {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.kernelCtl
}

// ---- IO Convenience Methods ----

// injector 取当前 injector 的快照。
// 取完即释放锁再调用：InjectInputSync 会阻塞到 agent 回复（可达数分钟），
// 若持锁调用，插件重载时的 SetIOInjector 会一起卡住。
func (s *PluginSDK) injector() IOInjector {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.io
}

// InjectInterruptText injects a text interrupt that can preempt current LLM processing.
// 等价于 InjectInterruptTextOpts(..., InjectOptions{})：记入记忆、不裁剪。
func (s *PluginSDK) InjectInterruptText(source, channel, text string) {
	s.InjectInterruptTextOpts(source, channel, text, InjectOptions{})
}

// InjectText injects a text message into the agent pipeline.
// 等价于 InjectTextOpts(..., InjectOptions{})：记入记忆、不裁剪。
func (s *PluginSDK) InjectText(source, channel, text string) {
	s.InjectTextOpts(source, channel, text, InjectOptions{})
}

// InjectTextNoMemory injects a text message without generating memory.
// 等价于 InjectTextOpts(..., InjectOptions{NoMemory: true})。
func (s *PluginSDK) InjectTextNoMemory(source, channel, text string) {
	s.InjectTextOpts(source, channel, text, InjectOptions{NoMemory: true})
}

// InjectInputSync injects a text message and synchronously waits for the agent reply,
// returning the reply text (empty string if none). Replies must be dispatched back
// to the source channel by the caller.
func (s *PluginSDK) InjectInputSync(source, channel, text string) string {
	return s.InjectInputSyncOpts(source, channel, text, InjectOptions{})
}

// InjectInputMedia 注入带媒体内容块（image_url/audio_url）的输入。
// blocks 会落进媒体存储被记忆引用捕获，同时作为当前轮 content 数组
// 发给 LLM，让模型在「本轮」就看到图/听到音频——区别于 SetToolBlocks
// 的「下一轮 tool message」语义。
// 等价于 InjectInputMediaOpts(..., InjectOptions{})。
func (s *PluginSDK) InjectInputMedia(source, channel, text string, blocks []ContentBlock) {
	s.InjectInputMediaOpts(source, channel, text, blocks, InjectOptions{})
}

// InjectInputMediaSync 注入带媒体内容块的输入并同步等待 agent 回复。
// 等价于 InjectInputMediaSyncOpts(..., InjectOptions{})。
func (s *PluginSDK) InjectInputMediaSync(source, channel, text string, blocks []ContentBlock) string {
	return s.InjectInputMediaSyncOpts(source, channel, text, blocks, InjectOptions{})
}

// ---- 带 InjectOptions 的注入（声明记忆/裁剪行为）----

// InjectTextOpts 注入文本到 agent，并在这一次注入上声明记忆与裁剪行为。
func (s *PluginSDK) InjectTextOpts(source, channel, text string, opts InjectOptions) {
	if io := s.injector(); io != nil {
		io.InjectTextOpts(source, channel, text, opts)
	}
}

// InjectInterruptTextOpts 注入可抢占当前处理的中断文本。
// 中断也允许声明 ContextPolicyPrune：中断同样携带内容进入上下文，
// 是否需要据此裁剪由调用方决定（默认不裁剪）。
func (s *PluginSDK) InjectInterruptTextOpts(source, channel, text string, opts InjectOptions) {
	if io := s.injector(); io != nil {
		io.InjectInterruptTextOpts(source, channel, text, opts)
	}
}

// InjectInputSyncOpts 注入输入并同步等待回复，同时在这次注入上声明记忆/裁剪行为。
func (s *PluginSDK) InjectInputSyncOpts(source, channel, text string, opts InjectOptions) string {
	io := s.injector()
	if io == nil {
		return ""
	}
	return io.InjectInputSyncOpts(source, channel, text, opts)
}

// InjectInputMediaOpts 注入带媒体块的输入，并声明记忆/裁剪行为。
func (s *PluginSDK) InjectInputMediaOpts(source, channel, text string, blocks []ContentBlock, opts InjectOptions) {
	if io := s.injector(); io != nil {
		io.InjectInputMediaOpts(source, channel, text, blocks, opts)
	}
}

// InjectInputMediaSyncOpts 注入带媒体块的输入并同步等待回复，同时声明记忆/裁剪行为。
func (s *PluginSDK) InjectInputMediaSyncOpts(source, channel, text string, blocks []ContentBlock, opts InjectOptions) string {
	io := s.injector()
	if io == nil {
		return ""
	}
	return io.InjectInputMediaSyncOpts(source, channel, text, blocks, opts)
}

// InjectInterruptMediaOpts 注入带媒体块的中断，并声明记忆/裁剪行为。
func (s *PluginSDK) InjectInterruptMediaOpts(source, channel, text string, blocks []ContentBlock, opts InjectOptions) {
	if io := s.injector(); io != nil {
		io.InjectInterruptMediaOpts(source, channel, text, blocks, opts)
	}
}

// InjectInterruptMedia 注入带媒体内容块的中断，可抢占当前 LLM 处理。
// blocks 随中断消息一起发给模型。
func (s *PluginSDK) InjectInterruptMedia(source, channel, text string, blocks []ContentBlock) {
	if io := s.injector(); io != nil {
		io.InjectInterruptMedia(source, channel, text, blocks)
	}
}

// SetToolBlocks 在工具处理函数内注入多模态内容块，内核在下一条 tool message
// 的 content 数组里带上它们。需要「本轮就让模型看到」时用 InjectInputMedia。
func (s *PluginSDK) SetToolBlocks(blocks []ContentBlock) {
	if io := s.injector(); io != nil {
		io.SetToolBlocks(blocks)
	}
}

// SetAutoRestart 设置插件崩溃后内核是否自动重启它。
// 默认 true。如果插件有无法恢复的状态（如外部连接），应设为 false。
// 重启是有限度的：线性退避（第 n 次等 n×1s，即 1s→2s→3s），
// 且同一 5 分钟窗口内第 4 次崩溃就停下不再拉起（详见 README）。
// 注意这与「重载」（换 plugin.bin 后重新加载）是两回事。
func (s *PluginSDK) SetAutoRestart(enabled bool) {
	s.apiMu.Lock()
	s.autoRestart = enabled
	s.apiMu.Unlock()
}

// AutoRestart 返回插件是否允许自动重启。
func (s *PluginSDK) AutoRestart() bool {
	s.apiMu.RLock()
	defer s.apiMu.RUnlock()
	return s.autoRestart
}

// RegisterStopHandler 注册插件停止阶段的清理回调。
// 注册的 handler 会在插件 Stop() 之前按"后注册先执行"的顺序调用，
// 适用于释放资源、落盘状态、关闭子进程等停止时清理操作。
// 可注册多个；执行后清空（进程停止前只执行一次）。
func (s *PluginSDK) RegisterStopHandler(fn func()) {
	if fn == nil {
		return
	}
	s.stopMu.Lock()
	s.stopHandlers = append(s.stopHandlers, fn)
	s.stopMu.Unlock()
}

// RunStopHandlers 执行全部已注册的 stop handler（后注册先执行，执行后清空，幂等）。
// 由内核（内置插件）或插件桥接层（外部插件 z_bridge 的 StopPlugin）在调用插件 Stop() 前执行。
func (s *PluginSDK) RunStopHandlers() {
	s.stopMu.Lock()
	handlers := append([]func(){}, s.stopHandlers...)
	s.stopHandlers = nil
	s.stopMu.Unlock()
	for i := len(handlers) - 1; i >= 0; i-- {
		handlers[i]()
	}
}

func (s *PluginSDK) RegisterOnRemoveHandler(fn func()) {
	if fn == nil {
		return
	}
	s.removeMu.Lock()
	s.removeHandlers = append(s.removeHandlers, fn)
	s.removeMu.Unlock()
}

// RunOnRemoveHandlers 执行全部已注册的 onRemove handler（后注册先执行，执行后清空，幂等）。
// 由内核在卸载插件（registry.RemovePlugin）时、插件 Stop() 之后执行。
func (s *PluginSDK) RunOnRemoveHandlers() {
	s.removeMu.Lock()
	handlers := append([]func(){}, s.removeHandlers...)
	s.removeHandlers = nil
	s.removeMu.Unlock()
	for i := len(handlers) - 1; i >= 0; i-- {
		handlers[i]()
	}
}

// ContentBlock 是多模态内容块（OpenAI 格式：text/image_url/audio_url）。
// 插件工具返回结果时可用 PluginSDK.SetToolBlocks 注入，让下一轮 LLM
// 请求在 tool message 的 content 数组里带上图片/音频，实现"模型看图/听音频"。
type ContentBlock struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *ImageURL `json:"image_url,omitempty"`
	AudioURL *AudioURL `json:"audio_url,omitempty"`
}

type ImageURL struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"`
}

type AudioURL struct {
	URL string `json:"url"`
}
