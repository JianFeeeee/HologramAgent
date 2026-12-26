package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// CLI 按 agent 视图的数据结构（与 WebUI /api/v1/runtime、/chat/history 同形）。

type uiAgentInfo struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	State    string   `json:"state"`
	Child    bool     `json:"child"`
	Channels []string `json:"channels,omitempty"`
}

type uiAgentsEnvelope struct {
	RootID string        `json:"root_id"`
	Agents []uiAgentInfo `json:"agents"`
}

type uiInputChannel struct {
	Name  string `json:"name"`
	Owner string `json:"owner,omitempty"`
}

type uiAgentsPayload struct {
	AgentID       string           `json:"agent_id"`
	Agents        uiAgentsEnvelope `json:"agents"`
	InputChannels []uiInputChannel `json:"input_channels"`
	RootID        string           `json:"root_id"`
}

type uiHistoryMessage struct {
	Role             string              `json:"role"`
	Content          string              `json:"content"`
	ReasoningContent string              `json:"reasoning_content,omitempty"`
	ToolCalls        []uiHistoryToolCall `json:"tool_calls,omitempty"`
	Source           string              `json:"source,omitempty"`
	AgentID          string              `json:"agent_id,omitempty"`
}

type uiHistoryToolCall struct {
	CallID string      `json:"call_id,omitempty"`
	Tool   string      `json:"tool"`
	Name   string      `json:"name,omitempty"`
	Args   interface{} `json:"args,omitempty"`
	Result interface{} `json:"result,omitempty"`
	Status string      `json:"status,omitempty"`
}

type uiHistoryEnvelope struct {
	Messages []uiHistoryMessage `json:"messages"`
}

type uiAgentsMsg struct {
	payload uiAgentsPayload
	err     error
}

type uiHistoryMsg struct {
	agent string
	data  []byte
	err   error
}

func (m *tuiModel) isRemoteMode() bool {
	return m.state.RemoteConn() != nil
}

func (m *tuiModel) inputChannelName() string {
	if m.isRemoteMode() {
		return "webui"
	}
	return "cli"
}

func (m *tuiModel) canInput() bool {
	return m.selectedAgent != "" && m.selectedAgent == m.inputOwner
}

func (m *tuiModel) sidebarWidth() int {
	if m.width < 72 {
		return 16
	}
	return 24
}

func (m *tuiModel) mainWidth() int {
	w := m.width - m.sidebarWidth() - 3
	if w < 30 {
		w = 30
	}
	return w
}

func (m *tuiModel) syncInputState() {
	m.inputChannel = m.inputChannelName()
	if m.canInput() {
		m.input.Placeholder = "输入消息，/help 查看命令"
		m.input.Focus()
		return
	}
	owner := m.inputOwner
	if owner == "" {
		owner = "main"
	}
	m.input.Placeholder = "只读：仅 " + owner + " 可输入消息（Tab 切换 agent）"
	m.input.Blur()
}

func (m *tuiModel) loadAgentsCmd() tea.Cmd {
	if rc := m.state.RemoteConn(); rc != nil {
		return func() tea.Msg {
			d, err := rc.DoAPI("GET", "/api/v1/runtime", "")
			if err != nil {
				return uiAgentsMsg{err: err}
			}
			b, err := json.Marshal(d)
			if err != nil {
				return uiAgentsMsg{err: err}
			}
			var p uiAgentsPayload
			if err := json.Unmarshal(b, &p); err != nil {
				return uiAgentsMsg{err: err}
			}
			return uiAgentsMsg{payload: p}
		}
	}
	_ = m.state.Send("/_ui/agents")
	return nil
}

func (m *tuiModel) loadHistoryCmd(agent string) tea.Cmd {
	if agent == "" {
		return nil
	}
	if rc := m.state.RemoteConn(); rc != nil {
		ag := agent
		return func() tea.Msg {
			path := "/api/v1/chat/history?limit=40&agent=" + url.QueryEscape(ag)
			d, err := rc.DoAPI("GET", path, "")
			if err != nil {
				return uiHistoryMsg{agent: ag, err: err}
			}
			b, err := json.Marshal(d)
			if err != nil {
				return uiHistoryMsg{agent: ag, err: err}
			}
			return uiHistoryMsg{agent: ag, data: b}
		}
	}
	_ = m.state.Send("/_ui/history " + agent)
	return nil
}

func (m *tuiModel) cycleAgent(delta int) tea.Cmd {
	if len(m.agents) == 0 {
		return nil
	}
	idx := 0
	for i, a := range m.agents {
		if a.ID == m.selectedAgent {
			idx = i
			break
		}
	}
	next := (idx + delta) % len(m.agents)
	if next < 0 {
		next += len(m.agents)
	}
	return m.switchAgent(m.agents[next].ID)
}

func (m *tuiModel) switchAgent(id string) tea.Cmd {
	if id == "" || id == m.selectedAgent {
		return nil
	}
	m.selectedAgent = id
	if m.agentCache == nil {
		m.agentCache = map[string][]chatMsg{}
	}
	m.input.Reset()
	m.historyIdx = -1
	m.messages = append([]chatMsg(nil), m.agentCache[id]...)
	m.syncInputState()
	m.refreshViewport()
	return m.loadHistoryCmd(id)
}

func (m *tuiModel) applyAgentsPayload(p uiAgentsPayload) tea.Cmd {
	root := strings.TrimSpace(p.Agents.RootID)
	if root == "" {
		root = strings.TrimSpace(p.AgentID)
	}
	if root == "" {
		root = "main"
	}
	m.rootAgent = root
	m.agents = append([]uiAgentInfo(nil), p.Agents.Agents...)
	if len(m.agents) == 0 {
		m.agents = []uiAgentInfo{{ID: root, Type: "main", State: "running"}}
	}
	// 解析当前输入通道的归属；未分配（空或 00000000）归根 agent。
	channel := m.inputChannelName()
	m.inputChannel = channel
	owner := root
	for _, ic := range p.InputChannels {
		if ic.Name != channel {
			continue
		}
		o := strings.TrimSpace(ic.Owner)
		if o != "" && o != "00000000" {
			owner = o
		}
		break
	}
	m.inputOwner = owner

	firstLoad := !m.agentsLoaded
	oldSelected := m.selectedAgent
	selected := oldSelected
	if firstLoad || selected == "" {
		// 首次加载默认落在持有输入通道的 agent 上（其余 agent 可切换为只读查看）。
		selected = owner
	}
	m.agentsLoaded = true
	found := false
	for _, a := range m.agents {
		if a.ID == selected {
			found = true
			break
		}
	}
	if !found {
		selected = owner
		found = false
		for _, a := range m.agents {
			if a.ID == selected {
				found = true
				break
			}
		}
		if !found {
			selected = m.agents[0].ID
		}
	}
	selectedChanged := selected != oldSelected || m.selectedAgent == ""
	m.selectedAgent = selected
	if selectedChanged {
		m.input.Reset()
		m.historyIdx = -1
		m.messages = append([]chatMsg(nil), m.agentCache[selected]...)
	}
	m.syncInputState()
	m.refreshViewport()
	if firstLoad || selectedChanged || len(m.messages) == 0 {
		return m.loadHistoryCmd(selected)
	}
	return nil
}

func (m *tuiModel) applyHistoryPayload(agent string, data []byte) tea.Cmd {
	if agent != "" && m.selectedAgent != "" && agent != m.selectedAgent {
		return nil
	}
	var resp uiHistoryEnvelope
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil
	}
	msgs := make([]chatMsg, 0, len(resp.Messages)*2)
	for _, hm := range resp.Messages {
		switch strings.ToLower(hm.Role) {
		case "user":
			if hm.Content != "" {
				msgs = append(msgs, chatMsg{kind: msgUser, text: hm.Content})
			}
		case "assistant":
			if hm.ReasoningContent != "" {
				msgs = append(msgs, chatMsg{kind: msgReasoning, text: hm.ReasoningContent})
			}
			for _, tc := range hm.ToolCalls {
				tool := tc.Tool
				if tool == "" {
					tool = tc.Name
				}
				status := tc.Status
				if status == "" {
					status = "ok"
				}
				msgs = append(msgs, chatMsg{kind: msgTool, tool: tool, status: status, result: historyResultText(tc.Result)})
			}
			if hm.Content != "" {
				msgs = append(msgs, chatMsg{kind: msgAgent, text: hm.Content, final: true})
			}
		case "system":
			if hm.Content != "" {
				msgs = append(msgs, chatMsg{kind: msgSystem, text: hm.Content})
			}
		}
	}
	m.messages = msgs
	m.refreshViewport()
	return nil
}

func historyResultText(v interface{}) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	if b, err := json.Marshal(v); err == nil {
		return string(b)
	}
	return fmt.Sprint(v)
}

func (m *tuiModel) refreshAgentsAfterTurn() {
	if m.isRemoteMode() {
		return
	}
	_ = m.state.Send("/_ui/agents")
}

func (m tuiModel) sidebarView() string {
	width := m.sidebarWidth()
	innerH := m.height - headerRows - gapRows - 2 // 扣除顶栏/空行与边框
	maxAgents := (innerH - 4) / 2                 // 标题 + 空行 + 两行底部提示
	if maxAgents < 1 {
		maxAgents = 1
	}
	selectedIdx := 0
	for i, a := range m.agents {
		if a.ID == m.selectedAgent {
			selectedIdx = i
			break
		}
	}
	start, end := 0, len(m.agents)
	if end > maxAgents {
		start = selectedIdx - maxAgents/2
		if start < 0 {
			start = 0
		}
		if start+maxAgents > end {
			start = end - maxAgents
		}
		end = start + maxAgents
	}
	var lines []string
	title := "Agents"
	if len(m.agents) > 0 {
		title = fmt.Sprintf("Agents %d/%d", selectedIdx+1, len(m.agents))
	}
	lines = append(lines, styleTitle.Render(title))
	if len(m.agents) == 0 {
		lines = append(lines, styleDim.Render("loading..."))
	}
	for _, a := range m.agents[start:end] {
		id := a.ID
		if lipgloss.Width(id) > width-5 {
			id = truncateTail(id, width-5)
		}
		mark := "  "
		if a.ID == m.selectedAgent {
			mark = "▸ "
		}
		suffix := ""
		if a.ID == m.inputOwner {
			suffix = " ●"
		}
		label := mark + id + suffix
		if a.ID == m.selectedAgent {
			lines = append(lines, styleTitle.Render(label))
		} else {
			lines = append(lines, label)
		}
		sub := a.Type
		if a.State != "" && a.State != "running" {
			sub += " · " + a.State
		}
		if lipgloss.Width(sub) > width-4 {
			sub = truncateTail(sub, width-4)
		}
		lines = append(lines, styleDim.Render("    "+sub))
	}
	lines = append(lines, "", styleDim.Render("Tab 切换 · ● 归属"))
	return styleSidebarBox.Width(width).Render(strings.Join(lines, "\n"))
}
