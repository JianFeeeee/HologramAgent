package sdk

// 终端 DTO（TerminalStatus / CmdExecStatus）保留：它们只是**线上格式**，
// WebUI 与 CLI 用同一口径返回给前端。终端语义（谁在跑、历史怎么归并）
// 已归属 agentcli 与插件侧视图（internal/pluginview），内核不再有 TerminalAPI。
// TerminalStatus 与 WebUI termState / CLI cliTermState 同一 JSON 口径。
type TerminalStatus struct {
	ID        string `json:"id"`
	Command   string `json:"command"`
	Running   bool   `json:"running"`
	Output    string `json:"output"`
	CreatedAt string `json:"created_at"`
	Uptime    string `json:"uptime"`
	// AgentID 是发起该终端会话的 agent（2026-12-06）。
	// terminal_output 事件本身不带 agent_id（agentcli 发的），归属在
	// terminal_create / cmd_run 工具调用那一刻确定，后续按 terminal_id 继承。
	AgentID string `json:"agent_id"`
}

// CmdExecStatus 与 WebUI CmdExec 同一 JSON 口径。
type CmdExecStatus struct {
	Command  string `json:"command"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exit_code"`
	Status   string `json:"status"`
	Time     string `json:"time"`
	// AgentID 是执行这条命令的 agent（2026-12-06）。
	AgentID string `json:"agent_id"`
}
