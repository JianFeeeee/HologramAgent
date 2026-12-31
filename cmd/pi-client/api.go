package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ===== 服务端聊天 API 数据模型（对应 internal/plugins/webui/handler_chat.go）=====

type ChatMsg struct {
	Role             string         `json:"role"`
	Content          string         `json:"content"`
	ReasoningContent string         `json:"reasoning_content,omitempty"`
	ToolCalls        []ChatToolCall `json:"tool_calls,omitempty"`
	Source           string         `json:"source,omitempty"`
	Time             string         `json:"time"`
	Seq              int64          `json:"seq"`
	Attachment       *Attachment    `json:"attachment,omitempty"`
	AgentID          string         `json:"agent_id,omitempty"`
	AgentType        string         `json:"agent_type,omitempty"`
	IsChild          bool           `json:"is_child,omitempty"`
	Blocks           []ChatBlock    `json:"blocks,omitempty"`
}

type ChatBlock struct {
	Kind   string `json:"kind"`
	Text   string `json:"text,omitempty"`
	CallID string `json:"call_id,omitempty"`
}

type Attachment struct {
	Type string `json:"type"`
	URL  string `json:"url"`
	Size int64  `json:"size,omitempty"`
	Name string `json:"name,omitempty"`
}

type ChatToolCall struct {
	CallID string      `json:"call_id,omitempty"`
	Tool   string      `json:"tool"`
	Name   string      `json:"name,omitempty"`
	Args   interface{} `json:"args,omitempty"`
	Result interface{} `json:"result,omitempty"`
	Status string      `json:"status,omitempty"`
	Plugin string      `json:"plugin,omitempty"`
}

type HistoryPage struct {
	Messages []ChatMsg `json:"messages"`
	Total    int       `json:"total"`
	LastSeq  int64     `json:"last_seq"`
	HasMore  bool      `json:"has_more"`
}

type UploadResult struct {
	Status string `json:"status"`
	File   struct {
		URL  string `json:"url"`
		Name string `json:"name"`
		Size int64  `json:"size"`
		Path string `json:"path"`
		Type string `json:"type"`
	} `json:"file"`
	Response string `json:"response"`
}

type AgentSummary struct {
	ID      string      `json:"id"`
	AgentID string      `json:"agent_id"`
	Name    string      `json:"name"`
	Type    string      `json:"type"`
	State   interface{} `json:"state"`
	Status  string      `json:"status"`
}

// apiError 保留 HTTP 状态，便于 TUI 展示清晰错误。
type apiError struct {
	Status int
	Body   string
}

func (e *apiError) Error() string {
	if e.Body != "" {
		return fmt.Sprintf("HTTP %d: %s", e.Status, e.Body)
	}
	return fmt.Sprintf("HTTP %d", e.Status)
}

// API 是服务端 HTTP 客户端。SSE 使用无全局超时的 client，由 context 控制。
type API struct {
	base   string
	apiKey string
	http   *http.Client
	sse    *http.Client
}

func NewAPI(base, apiKey string) *API {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          8,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 0,
	}
	return &API{
		base:   base,
		apiKey: strings.TrimSpace(apiKey),
		http:   &http.Client{Timeout: 25 * time.Second, Transport: tr},
		sse:    &http.Client{Timeout: 0, Transport: tr},
	}
}

func (a *API) newRequest(ctx context.Context, method, path string, body io.Reader, contentType string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, body)
	if err != nil {
		return nil, err
	}
	if a.apiKey != "" {
		req.Header.Set("X-API-Key", a.apiKey)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	return req, nil
}

func (a *API) doJSON(ctx context.Context, method, path string, payload interface{}) ([]byte, int, error) {
	var reader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := a.newRequest(ctx, method, path, reader, func() string {
		if payload != nil {
			return "application/json"
		}
		return ""
	}())
	if err != nil {
		return nil, 0, err
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return raw, resp.StatusCode, &apiError{Status: resp.StatusCode, Body: extractAPIError(raw, resp.Status)}
	}
	return raw, resp.StatusCode, nil
}

func formatBytes(n uint64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := uint64(unit), 0
	for x := n / unit; x >= unit; x /= unit {
		div *= unit
		exp++
	}
	units := []string{"KB", "MB", "GB", "TB"}
	if exp >= len(units) {
		exp = len(units) - 1
	}
	val := float64(n) / float64(div)
	return fmt.Sprintf("%.1f %s", val, units[exp])
}

func extractAPIError(raw []byte, fallback string) string {
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return fallback
	}
	var obj map[string]interface{}
	if json.Unmarshal(raw, &obj) == nil {
		for _, k := range []string{"error", "message", "msg"} {
			if v, ok := obj[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

// History 拉取聊天历史。
// after >= 0 且 useAfter=true 时走增量游标；否则按 limit 取最新一页返回。
func (a *API) History(ctx context.Context, agent string, after int64, useAfter bool, limit int) (*HistoryPage, error) {
	q := url.Values{}
	if strings.TrimSpace(agent) != "" {
		q.Set("agent", strings.TrimSpace(agent))
	}
	if useAfter {
		q.Set("after", strconv.FormatInt(after, 10))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := "/api/v1/chat/history"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	raw, _, err := a.doJSON(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var page HistoryPage
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, fmt.Errorf("解析历史响应失败: %w", err)
	}
	return &page, nil
}

// ChatAsync 异步投递一条消息（受理即返回，回复走 SSE）。
func (a *API) ChatAsync(ctx context.Context, message, clientMsgID, deviceID, deviceName string) error {
	body := map[string]interface{}{
		"message":       message,
		"client_msg_id": clientMsgID,
		"async":         true,
	}
	if deviceID != "" {
		body["device_id"] = deviceID
		body["device_name"] = deviceName
	}
	_, _, err := a.doJSON(ctx, http.MethodPost, "/api/v1/chat", body)
	return err
}

// ChatSync 同步投递一条消息并等待最终回复（一次性 CLI 用；TUI 走异步 SSE）。
func (a *API) ChatSync(ctx context.Context, message, clientMsgID, deviceID, deviceName string) (string, error) {
	body := map[string]interface{}{
		"message": message,
		"async":   false,
	}
	if clientMsgID != "" {
		body["client_msg_id"] = clientMsgID
	}
	if deviceID != "" {
		body["device_id"] = deviceID
		body["device_name"] = deviceName
	}
	rawBody, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := a.newRequest(ctx, http.MethodPost, "/api/v1/chat", bytes.NewReader(rawBody), "application/json")
	if err != nil {
		return "", err
	}
	cctx, cancel := context.WithTimeout(ctx, 300*time.Second)
	defer cancel()
	req = req.WithContext(cctx)
	resp, err := a.sse.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", &apiError{Status: resp.StatusCode, Body: extractAPIError(raw, resp.Status)}
	}
	var out struct {
		Response string `json:"response"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("解析回复失败: %w", err)
	}
	return out.Response, nil
}

// Interrupt 请求停止当前推理/任务（空 message = 停止）。
func (a *API) Interrupt(ctx context.Context, deviceID string) error {
	body := map[string]interface{}{"message": "", "device_id": deviceID}
	_, _, err := a.doJSON(ctx, http.MethodPost, "/api/v1/chat/interrupt", body)
	return err
}

// Upload 上传本地文件；message 非空时会作为附言一起注入 agent。
func (a *API) Upload(ctx context.Context, filePath, message, clientMsgID, deviceID, deviceName string) (*UploadResult, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, fmt.Errorf("不能上传目录: %s", filePath)
	}
	if st.Size() > 64<<20 {
		return nil, fmt.Errorf("文件超过 64MB 上限: %s", formatBytes(uint64(st.Size())))
	}

	ext := strings.ToLower(filepath.Ext(filePath))
	ctype := mime.TypeByExtension(ext)
	if ctype == "" {
		ctype = "application/octet-stream"
	}

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	copyErr := make(chan error, 1)
	go func() {
		var err error
		defer func() {
			_ = mw.Close()
			_ = pw.CloseWithError(err)
			copyErr <- err
		}()
		if message != "" {
			if err = mw.WriteField("message", message); err != nil {
				return
			}
		}
		if deviceID != "" {
			if err = mw.WriteField("device_id", deviceID); err != nil {
				return
			}
			if err = mw.WriteField("device_name", deviceName); err != nil {
				return
			}
		}
		if clientMsgID != "" {
			if err = mw.WriteField("client_msg_id", clientMsgID); err != nil {
				return
			}
		}
		h := make(textproto.MIMEHeader)
		escaped := strings.ReplaceAll(strings.ReplaceAll(filepath.Base(filePath), "\\", "\\\\"), "\"", "\\\"")
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, escaped))
		h.Set("Content-Type", ctype)
		part, e := mw.CreatePart(h)
		if e != nil {
			err = e
			return
		}
		if _, e = io.Copy(part, f); e != nil {
			err = e
			return
		}
	}()

	req, err := a.newRequest(ctx, http.MethodPost, "/api/v1/chat/file", pr, mw.FormDataContentType())
	if err != nil {
		_ = pr.Close()
		return nil, err
	}
	// 上传大文件给更长超时；注意复制 client 避免改共享 http.Client 超时。
	uploadClient := &http.Client{Timeout: 180 * time.Second, Transport: a.http.Transport}
	resp, err := uploadClient.Do(req)
	if err != nil {
		_ = pr.Close()
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &apiError{Status: resp.StatusCode, Body: extractAPIError(raw, resp.Status)}
	}
	// 确认写侧 goroutine 已收尾
	if e := <-copyErr; e != nil {
		return nil, e
	}
	var out UploadResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析上传响应失败: %w", err)
	}
	return &out, nil
}

// Agents 获取代理列表（用于 /agent 列表展示）。
func (a *API) Agents(ctx context.Context) ([]AgentSummary, error) {
	raw, _, err := a.doJSON(ctx, http.MethodGet, "/api/v1/agents", nil)
	if err != nil {
		return nil, err
	}
	var wrap struct {
		Agents []json.RawMessage `json:"agents"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return nil, err
	}
	out := make([]AgentSummary, 0, len(wrap.Agents))
	for _, r := range wrap.Agents {
		var ag map[string]interface{}
		if json.Unmarshal(r, &ag) != nil {
			continue
		}
		s := AgentSummary{}
		s.ID = firstString(ag, "id", "agent_id", "ID")
		s.AgentID = firstString(ag, "agent_id")
		s.Name = firstString(ag, "name")
		s.Type = firstString(ag, "type", "agent_type")
		s.Status = firstString(ag, "status", "state")
		if s.ID == "" {
			s.ID = s.AgentID
		}
		if s.ID == "" && len(r) < 200 {
			s.ID = strings.TrimSpace(string(r))
		}
		if s.ID != "" {
			out = append(out, s)
		}
	}
	return out, nil
}

func firstString(m map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// StreamSSE 连接 SSE 端点，逐帧调用 onEvent。
// 返回时返回错误；调用方负责按 Last-Event-ID 重连。
func (a *API) StreamSSE(ctx context.Context, agent, lastEventID string, onEvent func(event, data, id string)) error {
	return a.streamSSE(ctx, agent, lastEventID, nil, onEvent)
}

// StreamSSEWithReady 与 StreamSSE 相同，但 HTTP 200 建连成功时先回调 onReady。
func (a *API) StreamSSEWithReady(ctx context.Context, agent, lastEventID string, onReady func(), onEvent func(event, data, id string)) error {
	return a.streamSSE(ctx, agent, lastEventID, onReady, onEvent)
}

func (a *API) streamSSE(ctx context.Context, agent, lastEventID string, onReady func(), onEvent func(event, data, id string)) error {
	q := url.Values{}
	if strings.TrimSpace(agent) != "" {
		q.Set("agent", strings.TrimSpace(agent))
	}
	path := "/api/v1/chat/events"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	req, err := a.newRequest(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return err
	}
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}
	resp, err := a.sse.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return &apiError{Status: resp.StatusCode, Body: extractAPIError(raw, resp.Status)}
	}
	if onReady != nil {
		onReady()
	}
	sc := bufio.NewScanner(resp.Body)
	// screensue 或大事件可能超 64KB；放大单行上限到 4MB。
	sc.Buffer(make([]byte, 16*1024), 4<<20)
	var eventType string
	var dataLines []string
	var eventID string
	flush := func() {
		if len(dataLines) == 0 && eventType == "" {
			return
		}
		data := strings.Join(dataLines, "\n")
		onEvent(eventType, data, eventID)
		eventType = ""
		dataLines = dataLines[:0]
		eventID = ""
	}
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue // comment/heartbeat
		}
		if strings.HasPrefix(line, "event:") {
			eventType = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			continue
		}
		if strings.HasPrefix(line, "id:") {
			eventID = strings.TrimSpace(strings.TrimPrefix(line, "id:"))
			continue
		}
	}
	flush()
	if err := sc.Err(); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return io.EOF
}
