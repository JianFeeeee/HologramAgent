package device

// outchan.go —— output_send__<通道> 的**唯一执行体**，住在 device。
//
// # 为什么执行体在 device，不在基座
//
// output_send__<ch> 不是基座的工具：它的名字来自 device 持有的通道表，
// 执行要读真实设备表（scope.IO）、跑实例可见的阶段管道（scope.Stages）、
// 过安全闸门做密钥回填（scope.Gate）——三样都是 device 的事实。基座只拿
// 一个虚拟 device 对象（DeviceFace），看不到这些，也不该看到。
//
// 通道划分亦同：基座以 agentID 调 VirtualDevice(...) 拿到算定好的通道表，
// 表里的每条输出通道自带 Tools()（declDevice.Tools 报出 output_send__<ch>），
// 基座只把它原样渲染给模型、把调用交回 DeviceFace.Execute。
//
// # 七步顺序（不可改，理由逐条抄自原 agent/agent/output.go:sendOneOutput）
//
//	① 授权：scope.io.OutputAllowed(ch) —— 唯一判定点；未授权文案必须说"未授权"，绝不能说"不存在"
//	② 存在性：scope.io.GetDevice(ch)==nil ⇒ "不存在或不可用"
//	③ 参数解析：payload/type/meta（数组多发、type 与 payload 对齐）——整 call 拒绝，不发一半
//	④ StageBeforeOutput：Extra 必带 output_channel/output_meta/output_type 三键
//	⑤ 密钥回填 scope.gate.Store().Fill —— 必须在 ④ 之后、⑥ 之前：
//	     放 stage 之前 ⇒ 插件看到明文（插件在信任边界外）
//	     放 Execute 之后 ⇒ 设备收到带别名的载荷（功能坏了）
//	⑥ 真设备 Execute("output", args)
//	⑦ StageAfterOutput：通道回报 status=unconfirmed/queued ⇒ 不能对模型谎报"已发送"

import (
	"fmt"
	"log"
	"strings"

	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
)

// ── 参数原语（从 agent 侧整体搬来，只有 device 认识它们）──

// outputItem / parseOutputItems 已下沉到 internal/agent/kit（outputitems.go）：
// 渲染侧与执行侧必须对「payload/type/meta 怎么对齐」用同一份判定，
// 两处各写一份必然漂移（"发一半再报错"就是这类分叉的产物）。
// 这里只保留 device 自己的类型别名与调用。
type outputItem = kit.OutputItem

func parseOutputItems(args map[string]interface{}) ([]outputItem, error) {
	return kit.ParseOutputItems(args)
}

// ── 通道表的工具投影（declDevice.Tools 用）──

// outputSendToolName / outputSendHelpToolName 是通道投影出的工具名。
func outputSendToolName(ch string) string     { return "output_send__" + ch }
func outputSendHelpToolName(ch string) string { return "output_send__" + ch + "_help" }
func channelOfOutputSendTool(name string) (string, bool) {
	if strings.HasPrefix(name, "output_send__") {
		return strings.TrimPrefix(name, "output_send__"), true
	}
	return "", false
}

// outputSendTools 返回一条输出通道声明对应的工具定义（含完整 Parameters schema）。
// ★ 这是 output_send__<ch> 的**唯一声明源**：基座通过 Channels().Tools 原样渲染，
//
//	不再自己拼 schema（publictooldefs 第⑤段已删）。
func outputSendTools(declName, desc string, caps agentIO.OutputCapability) []agentIO.ToolDef {
	capStr := caps.String()
	if desc == "" {
		desc = declName + " 输出通道"
	}
	sendDesc := desc + "。能力: " + capStr + "。\n" +
		"payload 是消息载荷，可以是**一条字符串**，也可以是**数组**（一次发多条）。\n" +
		"type 是载荷类型，meta 是发送元数据 —— 两者的格式与取值由该通道定义，" +
		"用 output_send__" + declName + "_help 或对应 skill 查看。\n" +
		"type/meta 只给一个值时，会应用到 payload 的每一条。"
	params := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"payload": map[string]interface{}{
				"description": "消息载荷。字符串=发一条；数组=一次发多条（按数组顺序送达）",
				"oneOf": []interface{}{
					map[string]interface{}{"type": "string"},
					map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}},
				},
			},
			"type": map[string]interface{}{
				"description": "载荷类型。字符串=全部同类型；数组=与 payload 一一对应（数量必须相等）。缺省按通道默认",
				"oneOf": []interface{}{
					map[string]interface{}{"type": "string"},
					map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}},
				},
			},
			"meta": map[string]interface{}{
				"description": "发送元数据（JSON 字符串）。只给一个值时广播给所有条；数组则一一对应。格式见 _help 或对应 skill",
				"oneOf": []interface{}{
					map[string]interface{}{"type": "string"},
					map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}},
				},
			},
		},
	}
	return []agentIO.ToolDef{
		{Name: outputSendToolName(declName), Description: sendDesc, Parameters: params},
		{
			Name:        outputSendHelpToolName(declName),
			Description: "查看 " + declName + " 输出通道的 meta 格式说明和 type 枚举",
			Parameters: map[string]interface{}{
				"type": "object", "properties": map[string]interface{}{},
			},
		},
	}
}

// ── help 正文（从 agent/agent/output.go 搬来，纯字符串拼装，无实例依赖）──

func outputSendHelpText(channel string, dev agentIO.Device, caps agentIO.OutputCapability) string {
	capStr := "无"
	if caps != 0 {
		capStr = caps.String()
	}
	desc := ""
	if dev != nil {
		desc = dev.Description()
	}
	if desc == "" {
		desc = channel + " 输出通道"
	}
	return fmt.Sprintf(`通道 [%s]
描述: %s
能力: %s

【参数说明】
payload — 消息载荷（必填）。type=text 时直接填文字，type=file/image 时填 URL 或路径
meta    — JSON 对象，发送所需的元数据（可选，取决于通道是否需要路由信息）
type    — 载荷类型（必填），枚举值见下方

【type 枚举】
- text    — 文本消息
- voice   — 语音消息
- image   — 图片
- file    — 文件

【meta JSON 格式】
由通道描述定义，通常包含：
- "group_id"  群号（群聊时必填）
- "user_id"   目标用户 QQ 号（私聊时必填）
- "reply_to"  回复某条消息 ID（可选）

示例: output_send__%s(payload="你好", meta="{\"group_id\": 123456789}", type="text")`, channel, desc, capStr, channel)
}

// ── scope 传递（args 私有键，与 io.bindExecCtx 同款手法）──
//
// dispatch 只负责把实例作用域送到设备链，**不做 output_send 前缀判定**：
// 是否 output_send 由 declDevice.Execute 一处决定（避免两份前缀判定）。
const execScopeArgKey = "\x00kernel.exec_scope\x00"

// bindExecScope 复制一份 args 并附上实例作用域（不原地写：设备调用在
// 自己的 goroutine 里跑，超时/取消路径下调用方仍会读同一份 args）。
func bindExecScope(args map[string]interface{}, scope ExecScope) map[string]interface{} {
	out := make(map[string]interface{}, len(args)+1)
	for k, v := range args {
		out[k] = v
	}
	out[execScopeArgKey] = scope
	return out
}

// execScopeFromArgs 取出实例作用域（不在内核执行链里调用 ⇒ ok=false）。
func execScopeFromArgs(args map[string]interface{}) (ExecScope, bool) {
	if args == nil {
		return ExecScope{}, false
	}
	v, ok := args[execScopeArgKey]
	if !ok {
		return ExecScope{}, false
	}
	s, ok := v.(ExecScope)
	return s, ok
}

// stripExecScope 别除私有键（下发给插件 handler 前必须去，否则严格校验参数的
// 插件会报未知参数）。
func stripExecScope(args map[string]interface{}) map[string]interface{} {
	if args == nil {
		return args
	}
	if _, ok := args[execScopeArgKey]; !ok {
		return args
	}
	out := make(map[string]interface{}, len(args))
	for k, v := range args {
		if k == execScopeArgKey {
			continue
		}
		out[k] = v
	}
	return out
}

// ── 执行路径 ──

// executeOutputSend 执行一次 output_send__<ch>（或它的 _help 变体）。
//
// scope 携带实例作用域；name 是完整工具名；dev 是已按实例授权取到的通道设备
// （未授权 ⇒ nil，由调用方先做 ①② 判定）。
func executeOutputSend(scope ExecScope, name string, args map[string]interface{}) (string, bool) {
	channel, isOutput := channelOfOutputSendTool(name)
	if !isOutput || channel == "" {
		return "工具名称格式: output_send__{channel}", false
	}

	// _help：查用法，不算发送（无需 ①～⑦）。
	if strings.HasSuffix(channel, "_help") {
		ch := strings.TrimSuffix(channel, "_help")
		if ch == "" {
			return "工具名称格式: output_send__{channel}_help", false
		}
		dev := scope.IO.GetDevice(ch) // 视图已注闸门：未授权 ⇒ nil
		if dev == nil {
			return fmt.Sprintf("通道 [%s] 不存在或不可用", ch), false
		}
		return outputSendHelpText(ch, dev, scope.IO.GetChannelCapabilities(ch)), true
	}

	// ① 授权：视图已注 OutputAllowed 闸门闭包；未授权绝不能说"不存在"。
	if !scope.IO.OutputAllowed(channel) {
		return fmt.Sprintf("通道 [%s] 未授权给本 agent。可用通道见 output_list_channels", channel), false
	}
	// ② 存在性（与授权分两条路径，文案必须可区分）。
	dev := scope.IO.GetDevice(channel)
	if dev == nil {
		return fmt.Sprintf("通道 [%s] 不存在或不可用。可用输出工具列表见 output_list_channels", channel), false
	}

	// ③ 参数解析：整 call 拒绝，一条都不发。
	items, err := parseOutputItems(args)
	if err != nil {
		return fmt.Sprintf("output_send__%s 参数有误，未发送任何内容：%v", channel, err), false
	}

	type sendResult struct {
		ok  bool
		msg string
	}
	results := make([]sendResult, len(items))
	for i := range items {
		results[i].ok, results[i].msg = sendOneViaChannel(scope, channel, dev, items[i])
	}

	// 单条成功 ⇒ "ok"（与改动前逐字一致）；多条如实逐项汇报。
	if len(items) == 1 {
		if results[0].ok {
			return "ok", true
		}
		return results[0].msg, false
	}
	okCount := 0
	for _, r := range results {
		if r.ok {
			okCount++
		}
	}
	if okCount == len(items) {
		return fmt.Sprintf("已通过 [%s] 通道发送 %d 条", channel, len(items)), true
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("已通过 [%s] 通道发送 %d/%d 条：\n", channel, okCount, len(items)))
	for i, r := range results {
		if r.ok {
			b.WriteString(fmt.Sprintf("  [%d] %s ok\n", i+1, items[i].Type))
		} else {
			b.WriteString(fmt.Sprintf("  [%d] %s 失败：%s\n", i+1, items[i].Type, r.msg))
		}
	}
	b.WriteString("失败的条目请单独重发。")
	return b.String(), okCount > 0
}

// sendOneViaChannel 发送一条，完整走 ④～⑦。
func sendOneViaChannel(scope ExecScope, channel string, dev agentIO.Device, item outputItem) (bool, string) {
	args := map[string]interface{}{
		"payload": item.Payload,
		"type":    item.Type,
	}
	if item.Meta != "" {
		args["meta"] = item.Meta
	}

	// ④ StageBeforeOutput。Extra 三个键缺一不可：插件据此判断"是不是发给我的"、
	//   目标是谁（QQ 的 user_id/group_id 在 meta 里）。
	//   ★ 不在这里判空 payload：空串可能是占位（type=sticker + meta.sticker_index），
	//     真实 URL 由插件自己取；拿内核不理解的字段判空会挡掉合法用法。
	stageCtx := &sdk.StageContext{
		FinalText: item.Payload,
		Phase:     sdk.StageBeforeOutput,
		Extra: map[string]interface{}{
			"output_channel": channel,
			"output_meta":    item.Meta,
			"output_type":    item.Type,
		},
	}
	// 身份由 device 填（基座不参与）——VirtualStageHost 只按插件表过滤，
	// 不 stamp 身份；插件（如 cli 广播 tool_call）靠这三个字段分现场。
	stageCtx.AgentID = scope.AgentID
	stageCtx.IsChild = scope.IsChild
	scope.Stages.RunStage(sdk.StageBeforeOutput, stageCtx)
	if stageCtx.Response != nil {
		return false, fmt.Sprintf("输出被插件拦截: %s", *stageCtx.Response)
	}
	if item.Payload != "" && stageCtx.FinalText == "" {
		return false, "输出被插件清空"
	}
	args["payload"] = stageCtx.FinalText

	// ⑤ 密钥回填：夹在 stage 之后、Execute 之前（理由见文件头）。
	if args["payload"] != nil {
		if sc := scope.gateStore(); sc != nil {
			if filled, n, used := sc.Fill(fmt.Sprint(args["payload"])); n > 0 {
				args["payload"] = filled
				log.Printf("[security] channel %s payload backfilled %d place(s) (aliases %v)", channel, n, used)
			}
		}
	}

	// ⑥ 真设备执行。剥掉 scope 私有键 —— 插件 handler 不该看见内核执行作用域。
	result, err := dev.Execute("output", stripExecScope(args))
	// ⑦ StageAfterOutput：消息真正送达后触发（同一份 Extra）。
	stageCtx.Phase = sdk.StageAfterOutput
	scope.Stages.RunStage(sdk.StageAfterOutput, stageCtx)
	if err != nil {
		return false, fmt.Sprintf("通过 [%s] 通道发送失败: %v", channel, err)
	}
	// 通道回报未确认 ⇒ 不能谎报"已发送"，否则模型不会重试/核实。
	if m, ok := result.(map[string]interface{}); ok {
		if status, _ := m["status"].(string); status == "unconfirmed" || status == "queued" {
			note, _ := m["note"].(string)
			if note == "" {
				note = "发送已提交但未收到通道确认，结果未知"
			}
			return false, fmt.Sprintf("[%s] 通道发送结果未确认：%s", channel, note)
		}
	}
	return true, "ok"
}
