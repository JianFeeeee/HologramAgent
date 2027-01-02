package agent

// sudo_child.go —— 子 agent 的 sudo 授权请求统一上报给父 agent。
//
// ## 为什么不让子直接走 provider
//
// sudo 栈是**每个 agent 实例**一份的。子 agent 在 auth 模式下触发
// sudo_require 时，如果直接在本实例压栈，它就会把「向用户索要授权」的
// provider 工具暴露给子模型 —— 等于多了一个绕过父决策、直接向外部弹窗
// 的入口，而父 agent 完全不知情。授权必须由父 agent 承接：
//
//	子命中 require → 委托父：把帧压入父的 sudo 栈 + 给父注入一条 L3 请求消息
//	              → 父模型用自己的 provider 工具向用户请求验证
//	              → 父 WaitFrames 批准后把结果回传给子
//	              → 子带内核签发的具体 grant 重跑原调用
//
// 子本体不压自己的栈、不暴露 provider；它只是阻塞等待父的处理结果
// （由工具执行 ctx 的超时/取消兜底，子被停止时也会把父侧帧清掉）。

import (
	"context"
	"fmt"

	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
)

// SudoChildDecision 是父 agent 对子授权请求的处理结果。
type SudoChildDecision struct {
	Approved bool
	Reason   string
	// Err 非空表示请求没有送达/在等待中被取消（与“父/用户拒绝”区分）。
	Err string
}

// SudoChildAskFunc 是**父侧**为子安装的授权请求函数（由 BuildSudoChildAsk 构造）。
// 传入子要挂起的原调用帧，阻塞返回父的处理结果（或 ctx 取消）。
type SudoChildAskFunc func(ctx context.Context, frame kernelapi.SudoFrame) SudoChildDecision

type sudoChildWaiter struct {
	childID string
	ch      chan SudoChildDecision
}

// InstallSudoChildAsk 装入父为子提供的 sudo 授权请求通路（父创建子时调用一次）。
func (a *Agent) InstallSudoChildAsk(fn SudoChildAskFunc) {
	if a != nil {
		a.sudoChildAsk = fn
	}
}

// BuildSudoChildAsk 是**父侧**构造上行授权请求函数的唯一实现（与 BuildCallParent
// 同款：父知道自己要往哪条入站通道投递归请求，子不猜、不拼）。
func BuildSudoChildAsk(parent *Agent, childID, inboundCh string) SudoChildAskFunc {
	if parent == nil {
		return nil
	}
	return func(ctx context.Context, frame kernelapi.SudoFrame) SudoChildDecision {
		if ctx == nil {
			ctx = context.Background()
		}
		svc := parent.sudoService()
		if svc == nil {
			return SudoChildDecision{Err: "sudo 模块未装配"}
		}
		if parent.io == nil || inboundCh == "" {
			return SudoChildDecision{Err: "父 agent 的请求注入通路未就绪"}
		}
		// 帧的 Reason 带上发起子身份：父的模型/provider 面板都需要知道
		// 这不是父自己的调用（SudoRequest 没有独立的 requester 字段）。
		f := frame
		if childID != "" {
			if f.Reason != "" {
				f.Reason = "子 agent " + childID + " 请求授权：" + f.Reason
			} else {
				f.Reason = "子 agent " + childID + " 请求授权"
			}
		}
		pushed, err := svc.PushFrame(string(parent.id), f)
		if err != nil {
			return SudoChildDecision{Err: "压入父 agent 的 sudo 栈失败：" + err.Error()}
		}
		ch := make(chan SudoChildDecision, 1)
		parent.sudoChildMu.Lock()
		if parent.sudoChildWait == nil {
			parent.sudoChildWait = map[string]*sudoChildWaiter{}
		}
		parent.sudoChildWait[pushed.ID] = &sudoChildWaiter{childID: childID, ch: ch}
		parent.sudoChildMu.Unlock()

		providers := parent.sudoProviderToolNames()
		text := fmt.Sprintf("[sudo-child-request] 子 agent %s 请求 sudo 授权：\n%s",
			childID, sudoRequireText(pushed, providers))
		// 复用基座现有的子→父上行通路（BuildCallParent / CallParent 的唯一实现），
		// 不另写一套 InjectInterruptOpts 载荷；父侧因此拿到 callparent_* 元数据。
		notify := BuildCallParent(parent, childID, inboundCh)
		if notify == nil {
			parent.takeChildSudoWaiter(pushed.ID)
			svc.CancelFrame(string(parent.id), pushed.ID)
			return SudoChildDecision{Err: "父 agent 的请求注入通路未就绪"}
		}
		if err := notify(CallLevelInteractive, CallKindAsk, text, map[string]interface{}{"sudo_frame_id": pushed.ID}); err != nil {
			parent.takeChildSudoWaiter(pushed.ID)
			svc.CancelFrame(string(parent.id), pushed.ID)
			return SudoChildDecision{Err: "通知父 agent 失败：" + err.Error()}
		}

		select {
		case res := <-ch:
			return res
		case <-ctx.Done():
			// 子侧超时/被停止：父若还没批准，撤掉父侧等待者并把帧从父栈移除，
			// 避免留下无人处理的挂起帧（父的 provider 工具还会把它报出来）。
			if parent.takeChildSudoWaiter(pushed.ID) != nil {
				svc.CancelFrame(string(parent.id), pushed.ID)
			}
			return SudoChildDecision{Err: "等待父 agent 授权被取消：" + ctx.Err().Error()}
		}
	}
}

func (a *Agent) takeChildSudoWaiter(frameID string) *sudoChildWaiter {
	if a == nil || frameID == "" {
		return nil
	}
	a.sudoChildMu.Lock()
	defer a.sudoChildMu.Unlock()
	w := a.sudoChildWait[frameID]
	if w != nil {
		delete(a.sudoChildWait, frameID)
	}
	return w
}

// drainChildSudoWaiters 取消全部在等父 agent 的子请求（父清栈/停机时）。
func (a *Agent) drainChildSudoWaiters(reason string) {
	if a == nil {
		return
	}
	a.sudoChildMu.Lock()
	waiters := make([]*sudoChildWaiter, 0, len(a.sudoChildWait))
	for id, w := range a.sudoChildWait {
		delete(a.sudoChildWait, id)
		waiters = append(waiters, w)
	}
	a.sudoChildMu.Unlock()
	for _, w := range waiters {
		select {
		case w.ch <- SudoChildDecision{Err: reason}:
		default:
		}
	}
}
