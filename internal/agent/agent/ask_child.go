package agent

import (
	"fmt"

	agentIO "github.com/JianFeeeee/HologramAgent/internal/agent/io"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// ask_child.go —— 子 agent 的 askparent 上行通路。
// 父在创建子时用 BuildAskParentInject 构造投递函数并 InstallAskParentInject；
// 子把提问压进自己的 ask 栈，父收到带 ask_id 的请求消息，用 answer_child 回答，
// 内核按 ask_id 把回答回填给子（不靠聊天文本猜对应关系）。

// AskParentInjectFunc 是父侧安装的上行提问投递函数（子只持有）。
type AskParentInjectFunc func(frame kernelapi.AskFrame) error

// InstallAskParentInject 装入父为子提供的上行提问投递通路（父创建子时调用一次）。
func (a *Agent) InstallAskParentInject(fn AskParentInjectFunc) {
	if a != nil {
		a.askParentInject = fn
	}
}

// BuildAskParentInject 是父侧构造上行提问投递函数的唯一实现（与 BuildCallParent 同款）。
func BuildAskParentInject(parent *Agent, childID, inboundCh string) AskParentInjectFunc {
	if parent == nil {
		return nil
	}
	return func(frame kernelapi.AskFrame) error {
		if parent.io == nil || inboundCh == "" {
			return fmt.Errorf("askparent: 父 agent 的请求注入通路未就绪")
		}
		text := fmt.Sprintf("[ask-child-request] 子 agent %s 提问（ask_id=%s）：\n%s\n请用 answer_child 回答（ask_id=%s）",
			childID, frame.ID, frame.Question, frame.ID)
		parent.io.InjectInterruptOpts(childID, inboundCh, map[string]interface{}{
			"type":    "text",
			"content": text,
		}, agentIO.InjectOptions{
			Priority:     string(CallLevelInteractive),
			RecallPolicy: pubsdk.RecallPolicyNone,
			ScenePolicy:  pubsdk.ScenePolicyNone,
		})
		return nil
	}
}
