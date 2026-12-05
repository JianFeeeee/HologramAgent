package webui

// safemode_page.go —— **安全模式（蓝屏页）**与"继续尝试"端点。
//
// ## 为什么需要它（用户裁定）
//
// 主 agent 连续崩溃后内核进入受限启动（安全模式）：根 agent 是 safemode 类型，
// 只装最小插件集（webui + …）。此时用户打开 webui，不应看到"聊天界面"，
// 而应看到一个**明确的、居中的状态页**（仿 BSOD 样式），说明：
//
//	· 内核处于安全模式 / 正在恢复第 N 轮
//	· 若轮次预算耗尽 ⇒ 显示两个选择：「继续尝试」「重启内核」
//
// ## 边界
//
// 本文件只做"读 Boot 状态 + 渲染 + 写一个 continue 哨兵"。判定"是否耗尽"
// 在上游（guard 写 rounds.json → KernelStatus.Boot.Exhausted），webui 只转发。
// 这与 WebUI 一贯的"只消费内核事实、不复制所有权"一致。

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
)

// bootStatus 读内核启动态快照（未接入状态面 ⇒ normal）。
func (h *Handler) bootStatus() sdk.BootStatus {
	if h.status == nil {
		return sdk.BootStatus{Mode: "normal"}
	}
	ks := h.status.GetKernelStatus()
	if ks == nil {
		return sdk.BootStatus{Mode: "normal"}
	}
	b := ks.Boot
	if b.Mode == "" {
		b.Mode = "normal"
	}
	return b
}

// inSafeMode 报告内核是否处于安全模式。
func (h *Handler) inSafeMode() bool { return h.bootStatus().Mode == "safemode" }

// safeModeAllowedPath 是安全模式**放行**的路径前缀（其余一律渲染蓝屏页）。
//
// 放行项：登录相关（否则用户连登录都进不来）、静态资源（蓝屏页要 CSS/字体）、
// 安全模式自身的端点（继续/状态）、健康探针 /api/v1/status。
func safeModeAllowedPath(p string) bool {
	switch {
	case p == "/login", p == "/api/v1/login", p == "/api/v1/logout", p == "/api/v1/status":
		return true
	case strings.HasPrefix(p, "/api/v1/safemode/"):
		return true
	case strings.HasPrefix(p, "/static/"):
		return true
	}
	return false
}

// safeModeGate 是**最外层业务中间件**：安全模式下把绝大多数请求拦成蓝屏页。
//
// 位置：`proxyDispatch(gzipMW(logged(safeModeGate(mux))))`。放在 proxyDispatch
// 内侧 ⇒ 子域反代（其它插件 UI）不受影响；放在 authmux 外侧 ⇒ 蓝屏页不需要
// 登录即可看到（用户此时最需要知道"系统在安全模式"）。
func (h *Handler) safeModeGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.inSafeMode() || safeModeAllowedPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		// API 路径：回结构化 503，让非浏览器客户端（脚本/IDE）也能识别。
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/v1/") {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"error": "kernel is in safe mode",
				"boot":  h.bootStatus(),
			})
			return
		}
		// 浏览器路径：渲染蓝屏页。
		h.serveSafeModePage(w)
	})
}

// serveSafeModePage 渲染安全模式蓝屏页（自带 3s 自动刷新以获取最新轮次）。
func (h *Handler) serveSafeModePage(w http.ResponseWriter) {
	b := h.bootStatus()
	html := safeModeHTML
	rep := func(k, v string) { html = strings.ReplaceAll(html, k, v) }
	rep("{{STATE}}", safeModeStateText(b))
	rep("{{PERCENT}}", itoa(safeModePercent(b)))
	rep("{{STOPCODE}}", htmlEscape(safeModeStopCode(b)))
	rep("{{CAUSE}}", htmlEscape(defaultStr(b.LastCause, "—")))
	rep("{{ROUND}}", itoa(b.Round))
	rep("{{MAX}}", itoa(b.MaxRounds))
	// 预算耗尽 → 显示「继续尝试 / 重启」按钮；否则只显示「重启」+ 「恢复中」提示。
	if b.Exhausted {
		rep("{{ACTIONS}}", safeModeActionsExhausted)
	} else {
		rep("{{ACTIONS}}", safeModeActionsRecovering)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte(html))
}

// handleSafeModeContinue 处理「继续尝试」：写 continue.request 哨兵。
//
// 哨兵由 worker 的恢复循环（runFailbackResident）轮询消费：检测到即删除、
// 重置轮次预算、再跑一轮。**worker 自己推进**而不是这里直接跑 —— 因为恢复
// 是 worker 侧的进程内动作，HTTP handler 只负责表达"用户想继续"。
func (h *Handler) handleSafeModeContinue(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "只接受 POST")
		return
	}
	if webDataDir == "" {
		writeJSONError(w, http.StatusServiceUnavailable, "数据目录未知，无法下发继续请求")
		return
	}
	dir := filepath.Join(webDataDir, "recovery")
	if err := os.MkdirAll(dir, 0755); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "创建 recovery 目录失败: "+err.Error())
		return
	}
	payload := []byte("continue\n")
	if err := os.WriteFile(filepath.Join(dir, "continue.request"), payload, 0600); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "写继续请求失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":  "ok",
		"message": "已请求继续尝试恢复。恢复循环会在数秒内重置轮次预算并重跑一轮。",
	})
}

// handleSafeModeStatus 返回当前 Boot 状态（供蓝屏页做细粒度轮询/调试）。
func (h *Handler) handleSafeModeStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.bootStatus())
}

// ── 小工具 ──

func safeModeStateText(b sdk.BootStatus) string {
	if b.Exhausted {
		return "恢复轮次预算已耗尽"
	}
	if b.Recovering {
		if b.MaxRounds > 0 {
			return "正在尝试恢复"
		}
		return "正在尝试恢复"
	}
	return "安全模式（等待恢复）"
}

func defaultStr(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// safeModePercent 给出「恢复进度」百分比（仿 Win10 "XX% complete"）：
// 恢复中按已用轮次占预算的比例，耗尽则 100。
func safeModePercent(b sdk.BootStatus) int {
	if b.Exhausted {
		return 100
	}
	if b.MaxRounds > 0 {
		p := b.Round * 100 / b.MaxRounds
		if p < 0 {
			p = 0
		}
		if p > 99 {
			p = 99
		}
		return p
	}
	return 0
}

// safeModeStopCode 给出仿 BSOD 的 stop code（大写、下划线风格）。
func safeModeStopCode(b sdk.BootStatus) string {
	if b.Exhausted {
		return "AGENT_SAFEMODE_BUDGET_EXHAUSTED"
	}
	if b.Recovering {
		return "AGENT_SAFEMODE_RECOVERING"
	}
	return "AGENT_SAFEMODE"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// htmlEscape 是极简 HTML 转义（只覆盖 & < > " '，够用于状态文案）。
func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")
	return r.Replace(s)
}

// safeModeActionsRecovering：恢复中，只给「重启」。
const safeModeActionsRecovering = `
    <div class="actions">
      <button class="btn" onclick="restartKernel()">立即重启</button>
    </div>`

// safeModeActionsExhausted：预算耗尽，给「继续尝试 / 重启」两个选择。
const safeModeActionsExhausted = `
    <div class="actions">
      <button class="btn btn-primary" onclick="continueRecovery()">继续尝试恢复</button>
      <button class="btn" onclick="restartKernel()">重启内核</button>
    </div>`

// safeModeHTML 是仿 **Windows 10 蓝屏（BSOD）** 的自包含状态页（3s 自动刷新轮次）。
//
// 视觉参照 Win10 BSOD：纯蓝 #0078D7 全屏、Segoe UI 无衬线、左对齐、
// 左上巨大 `:(`、主文案 "Your agent ran into a problem and needs to restart."、
// "XX% complete" 进度、底部 Stop code + ⧉ 一键复制。
const safeModeHTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="refresh" content="3">
<title>安全模式 · HologramAgent</title>
<style>
  :root { color-scheme: dark; }
  * { box-sizing: border-box; }
  html,body { margin:0; padding:0; }
  body {
    background:#0078D7; color:#fff;
    font-family:"Segoe UI",-apple-system,BlinkMacSystemFont,"Helvetica Neue",Arial,"PingFang SC","Microsoft YaHei",sans-serif;
    -webkit-font-smoothing:antialiased;
    min-height:100vh; display:flex; align-items:center;
  }
  .wrap { width:100%; max-width:860px; margin:0 auto; padding:48px 56px; }
  .face { font-size:96px; line-height:1; font-weight:200; margin:0 0 26px; letter-spacing:2px; }
  .lead { font-size:27px; font-weight:300; line-height:1.38; margin:0 0 22px; }
  .state { font-size:27px; font-weight:300; line-height:1.38; margin:0 0 20px; }
  .percent { font-size:27px; font-weight:300; margin:0 0 30px; }
  .info { font-size:15px; font-weight:300; line-height:1.7; color:#eaf2fb; }
  .info .lbl { color:#cfe2f7; }
  .stop { font-size:15px; font-weight:300; line-height:1.7; margin-top:22px; color:#eaf2fb; }
  .stop .code { font-weight:600; letter-spacing:.02em; }
  .copy { display:inline-flex; align-items:center; justify-content:center; margin-left:8px; cursor:pointer;
          border:1px solid rgba(255,255,255,.5); border-radius:3px; padding:3px; line-height:0;
          color:#fff; background:transparent; transition:background .15s ease; vertical-align:middle; }
  .copy:hover { background:rgba(255,255,255,.2); }
  .actions { display:flex; gap:14px; flex-wrap:wrap; margin-top:30px; }
  .btn { background:rgba(255,255,255,.12); border:1px solid rgba(255,255,255,.6); color:#fff;
         padding:10px 22px; font-size:15px; border-radius:2px; cursor:pointer; font-family:inherit;
         transition:background .15s ease; }
  .btn:hover { background:rgba(255,255,255,.24); }
  .btn-primary { background:#fff; color:#0078D7; font-weight:600; border-color:#fff; }
  .btn-primary:hover { background:#eaf2fb; }
  .toast { position:fixed; left:50%; bottom:28px; transform:translateX(-50%);
           background:rgba(0,0,0,.72); color:#fff; font-size:13px; padding:8px 16px; border-radius:4px;
           opacity:0; transition:opacity .2s ease; pointer-events:none; }
  .toast.show { opacity:1; }
</style>
</head>
<body>
  <div class="wrap">
    <div class="face">:(</div>
    <p class="lead">Your agent ran into a problem and needs to restart.</p>
    <div class="state">{{STATE}}</div>
    <div class="percent">{{PERCENT}}% complete</div>
    <div class="info">
      <span class="lbl">最近失败原因</span> · {{CAUSE}}　　<span class="lbl">当前轮次</span> · {{ROUND}} / {{MAX}}
    </div>
    {{ACTIONS}}
    <div class="stop">
      For more information, contact your administrator.<br>
      Stop code: <span class="code">{{STOPCODE}}</span><span class="copy" onclick="copyCode('{{STOPCODE}}')" title="复制错误码" aria-label="复制错误码"><svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15V5a2 2 0 0 1 2-2h10"/></svg></span>
    </div>
  </div>
  <div class="toast" id="toast">已复制错误码</div>
<script>
function toast(msg){var t=document.getElementById('toast');if(!t)return;t.textContent=msg;t.classList.add('show');setTimeout(function(){t.classList.remove('show');},1400);}
function copyCode(code){
  try{
    if(navigator.clipboard&&navigator.clipboard.writeText){navigator.clipboard.writeText(code).then(function(){toast('已复制错误码');});return;}
  }catch(e){}
  try{var ta=document.createElement('textarea');ta.value=code;document.body.appendChild(ta);ta.select();document.execCommand('copy');document.body.removeChild(ta);toast('已复制错误码');}catch(e){}
}
async function continueRecovery(){
  try{ await fetch('/api/v1/safemode/continue',{method:'POST',credentials:'same-origin'}); }catch(e){}
  location.reload();
}
async function restartKernel(){
  try{ await fetch('/api/v1/kernel/restart',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:'{"reason":"safemode ui"}'}); }catch(e){}
}
</script>
</body>
</html>`

// agentIDOfPayload 从一条 SSE 事件的 JSON data 里提取 agent_id（E2 按 agent 过滤用）。
//
// 顶层与嵌套 `payload` 都查：stage / agent_output 帧的 agent_id 在顶层
// （push.go 的 addStageAgent/pushDeltaFrame 写 frame["agent_id"]），
// 而内核事件（reasoning 等）可能把它放在 payload 里。取到即止，取不到返回 ""。
func agentIDOfPayload(data string) string {
	if data == "" {
		return ""
	}
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(data), &m); err != nil {
		return ""
	}
	if s, _ := m["agent_id"].(string); s != "" {
		return s
	}
	if p, ok := m["payload"].(map[string]interface{}); ok {
		if s, _ := p["agent_id"].(string); s != "" {
			return s
		}
	}
	return ""
}
