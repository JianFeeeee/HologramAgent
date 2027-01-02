package agent

import (
	"context"
	"fmt"
	"strings"

	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kstate"
	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// ask.go —— 基座的 ask 栈接入：每 agent 挂起提问帧、provider 内部调用、
// 等待回答与结果回填。与 sudo.go 分开：ask 回答是数据，不产生权限凭据。

func (a *Agent) mountAskFromKernel() {
	if a == nil {
		return
	}
	ks := kstate.Get()
	if ks == nil {
		return
	}
	impl, ok := ks.Require(kernelapi.FacAsk)
	if !ok || impl == nil {
		return
	}
	svc, _ := impl.(kernelapi.AskService)
	if svc == nil {
		return
	}
	a.askMu.Lock()
	a.ask = svc
	a.askMu.Unlock()
}

func (a *Agent) askService() kernelapi.AskService {
	if a == nil {
		return nil
	}
	a.askMu.RLock()
	svc := a.ask
	a.askMu.RUnlock()
	if svc != nil {
		return svc
	}
	if ks := kstate.Get(); ks != nil {
		if impl, ok := ks.Require(kernelapi.FacAsk); ok && impl != nil {
			if s, _ := impl.(kernelapi.AskService); s != nil {
				a.askMu.Lock()
				a.ask = s
				a.askMu.Unlock()
				return s
			}
		}
	}
	return nil
}

// ClearAskStack 丢弃本实例整个 ask 栈（LLM 源错误/停机等终止路径）。
func (a *Agent) ClearAskStack() {
	if a == nil {
		return
	}
	if svc := a.askService(); svc != nil {
		svc.ClearStack(string(a.id), "cleared")
	}
}

// AskStackActive 报告本实例当前是否有挂起的 ask 栈帧。
func (a *Agent) AskStackActive() bool {
	if a == nil {
		return false
	}
	svc := a.askService()
	return svc != nil && svc.StackLen(string(a.id)) > 0
}

func (a *Agent) askProviderOf(tool string) (providerID, plugin string, ok bool) {
	td := a.pluginToolDef(tool)
	if td == nil || td.AskProvider == "" {
		return "", "", false
	}
	return td.AskProvider, a.pluginOwnerOf(tool), true
}

// IsAskProviderTool 报告某工具是否为已注册的 ask 回答途径工具。
func (a *Agent) IsAskProviderTool(name string) bool {
	_, _, ok := a.askProviderOf(name)
	return ok
}

func (a *Agent) askProviderToolDefs() []agentIO.ToolDef {
	if a == nil {
		return nil
	}
	var out []agentIO.ToolDef
	for _, td := range a.pluginToolDefs() {
		if td.AskProvider == "" {
			continue
		}
		out = append(out, td)
	}
	return out
}

func (a *Agent) askProviderToolNames() []string {
	if a == nil {
		return nil
	}
	var names []string
	for _, td := range a.pluginToolDefs() {
		if td.AskProvider != "" {
			names = append(names, td.Name)
		}
	}
	return names
}

func askTimeoutText(timeout interface{ String() string }) string {
	return fmt.Sprintf("等待回答超时（%s）", timeout.String())
}

func (a *Agent) ExecuteAskUser(ctx context.Context, tc agentAPI.ToolCall) string {
	question, _ := tc.Arguments["question"].(string)
	question = strings.TrimSpace(question)
	if question == "" {
		return "askuser: question 不能为空"
	}
	svc := a.askService()
	if svc == nil {
		return "askuser: ask 模块未装配"
	}
	if ctx == nil {
		ctx = a.Ctx()
	}
	frame := kernelapi.AskFrame{
		RequesterID: string(a.id),
		Kind:        pubsdk.AskKindUser,
		Target:      pubsdk.AskKindUser,
		CallID:      tc.ID,
		Tool:        "askuser",
		Question:    question,
		Timeout:     svc.Timeout(),
	}
	pushed, err := svc.PushFrame(string(a.id), frame)
	if err != nil {
		return "askuser: 压栈失败：" + err.Error()
	}
	providers := a.askProviderToolDefs()
	if len(providers) == 0 {
		svc.CancelFrame(string(a.id), pushed.ID)
		return "askuser: 没有可用的用户回答途径（需要注册 ask provider，如 webui）"
	}
	started := 0
	for _, td := range providers {
		providerID, providerPlugin, ok := a.askProviderOf(td.Name)
		if !ok {
			continue
		}
		reqs, created, err := svc.EnsureRequests(string(a.id), providerPlugin, providerID, td.Name, []kernelapi.AskFrame{pushed})
		if err != nil {
			continue
		}
		if created {
			args := withArg(map[string]interface{}{}, pubsdk.AskRequestArgKey, &pubsdk.AskRequestBatch{Requests: reqs})
			call := agentAPI.ToolCall{ID: tc.ID + "_ask_" + providerID, Name: td.Name, Arguments: args}
			res := a.runCallsRaw(ctx, []agentAPI.ToolCall{call}, nil)
			if len(res) == 0 || res[0].Denied {
				for _, r := range reqs {
					svc.CancelRequests(string(a.id), []string{r.ID})
				}
				continue
			}
		}
		started++
	}
	if started == 0 {
		svc.CancelFrame(string(a.id), pushed.ID)
		return "askuser: 没有可用的用户回答途径（ask provider 调用失败）"
	}
	wait := svc.WaitFrame(ctx, string(a.id), pushed.ID, pushed.Timeout)
	if wait.State == kernelapi.AskFramePending {
		svc.CancelFrame(string(a.id), pushed.ID)
		if wait.TimedOut {
			return "askuser: " + askTimeoutText(pushed.Timeout)
		}
		if wait.Reason != "" {
			return "askuser: 等待用户回答被取消：" + wait.Reason
		}
		return "askuser: 等待用户回答失败"
	}
	svc.PopFrame(string(a.id), pushed.ID)
	if wait.State == kernelapi.AskFrameCanceled || wait.Answer.Canceled {
		msg := "用户取消了回答"
		if wait.Answer.Reason != "" {
			msg += "：" + wait.Answer.Reason
		}
		return msg
	}
	return wait.Answer.Text
}

func (a *Agent) ExecuteAskParent(ctx context.Context, tc agentAPI.ToolCall) string {
	if !a.IsChildAgent() {
		return "askparent: 你是根 agent，没有上级可提问"
	}
	question, _ := tc.Arguments["text"].(string)
	if strings.TrimSpace(question) == "" {
		question, _ = tc.Arguments["question"].(string)
	}
	question = strings.TrimSpace(question)
	if question == "" {
		return "askparent: question/text 不能为空"
	}
	svc := a.askService()
	if svc == nil {
		return "askparent: ask 模块未装配"
	}
	if ctx == nil {
		ctx = a.Ctx()
	}
	frame := kernelapi.AskFrame{
		RequesterID: string(a.id),
		ParentID:    a.cfg.ParentID,
		Kind:        pubsdk.AskKindParent,
		Target:      pubsdk.AskKindParent,
		CallID:      tc.ID,
		Tool:        "askparent",
		Question:    question,
		Timeout:     svc.Timeout(),
	}
	pushed, err := svc.PushFrame(string(a.id), frame)
	if err != nil {
		return "askparent: 压栈失败：" + err.Error()
	}
	// 复用基座现有的子→父上行通路（CallParent / BuildCallParent / 父侧入站 channel），
	// 不另造一套注入回调；ask_id 放 meta 与正文里，父用 answer_child 按 id 回填。
	text := fmt.Sprintf("[ask-child-request] 子 agent %s 提问（ask_id=%s）：\n%s\n请用 answer_child 回答（ask_id=%s）",
		string(a.id), pushed.ID, question, pushed.ID)
	if err := a.CallParent(CallLevelInteractive, CallKindAsk, text, map[string]interface{}{"ask_id": pushed.ID}); err != nil {
		svc.CancelFrame(string(a.id), pushed.ID)
		return "askparent: 投递失败：" + err.Error()
	}
	wait := svc.WaitFrame(ctx, string(a.id), pushed.ID, pushed.Timeout)
	if wait.State == kernelapi.AskFramePending {
		svc.CancelFrame(string(a.id), pushed.ID)
		if wait.TimedOut {
			return "askparent: " + askTimeoutText(pushed.Timeout)
		}
		if wait.Reason != "" {
			return "askparent: 等待父 agent 回答被取消：" + wait.Reason
		}
		return "askparent: 等待父 agent 回答失败"
	}
	svc.PopFrame(string(a.id), pushed.ID)
	if wait.State == kernelapi.AskFrameCanceled || wait.Answer.Canceled {
		msg := "父 agent 取消了回答"
		if wait.Answer.Reason != "" {
			msg += "：" + wait.Answer.Reason
		}
		return msg
	}
	return wait.Answer.Text
}

func (a *Agent) ExecuteAnswerChild(tc agentAPI.ToolCall) string {
	askID, _ := tc.Arguments["ask_id"].(string)
	answer, _ := tc.Arguments["answer"].(string)
	askID = strings.TrimSpace(askID)
	answer = strings.TrimSpace(answer)
	if askID == "" || answer == "" {
		return "answer_child: ask_id 与 answer 不能为空"
	}
	svc := a.askService()
	if svc == nil {
		return "answer_child: ask 模块未装配"
	}
	if err := svc.ResolveParent(string(a.id), askID, kernelapi.AskAnswer{Text: answer, Source: "parent"}); err != nil {
		return "answer_child: " + err.Error()
	}
	return "已回复子 agent 的提问（ask_id=" + askID + "）"
}
