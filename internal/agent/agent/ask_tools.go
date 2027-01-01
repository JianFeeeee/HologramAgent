package agent

import (
	agentAPI "github.com/JianFeeeee/HologramAgent/internal/agent/api"
	"github.com/JianFeeeee/HologramAgent/internal/agent/registry"
)

func init() {
	registerAskTools()
}

func registerAskTools() {
	if err := registry.RegisterTool(registry.Tool{
		Name:        "askuser",
		Description: "向用户提问并等待回答（走 ask 栈：通过 webui 等 ask provider 展示问题，用户回答后把答案返回给你）。用于缺少用户输入就无法继续的情况。",
		Side:        registry.SideParent,
		Owner:       "",
		Properties: map[string]interface{}{
			"question": map[string]interface{}{
				"type":        "string",
				"description": "要问用户的问题（写清楚需要什么信息）",
			},
		},
		Required: []string{"question"},
		Timeout:  "10m",
		Handle: func(c registry.ToolCtx, tc agentAPI.ToolCall) string {
			a, _ := c.Host.(*Agent)
			if a == nil {
				return "askuser: 执行宿主不是 agent（装配错误）"
			}
			return a.ExecuteAskUser(c.Ctx, tc)
		},
	}); err != nil {
		panic("agent/ask: " + err.Error())
	}

	if err := registry.RegisterTool(registry.Tool{
		Name:        "answer_child",
		Description: "回答子 agent 的 askparent 提问：传 ask_id（子请求消息里给出）和 answer。",
		Side:        registry.SideParent,
		Owner:       "",
		Properties: map[string]interface{}{
			"ask_id": map[string]interface{}{
				"type":        "string",
				"description": "子 agent 提问的 ask_id（见 [ask-child-request] 消息）",
			},
			"answer": map[string]interface{}{
				"type":        "string",
				"description": "给子 agent 的回答正文",
			},
		},
		Required: []string{"ask_id", "answer"},
		Handle: func(c registry.ToolCtx, tc agentAPI.ToolCall) string {
			a, _ := c.Host.(*Agent)
			if a == nil {
				return "answer_child: 执行宿主不是 agent（装配错误）"
			}
			return a.ExecuteAnswerChild(tc)
		},
	}); err != nil {
		panic("agent/ask: " + err.Error())
	}
}
