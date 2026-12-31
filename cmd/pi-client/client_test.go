package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCleanDisplayAndWrapWidth(t *testing.T) {
	in := "\x1b[31m红\x1b[0m\tA\x07\r\nB"
	got := cleanDisplay(in, true)
	want := "红    A\nB"
	if got != want {
		t.Fatalf("cleanDisplay(true)=%q, want %q", got, want)
	}
	if got := cleanDisplay(in, false); got != "红    A B" {
		t.Fatalf("cleanDisplay(false)=%q", got)
	}
	if lines := wrapWidth("abcdefghij", 4); strings.Join(lines, "|") != "abcd|efgh|ij" {
		t.Fatalf("wrapWidth ASCII=%v", lines)
	}
	lines := wrapWidth("你好世界", 4)
	for _, line := range lines {
		if displayWidth(line) > 4 {
			t.Fatalf("CJK line over width: %q (%d)", line, displayWidth(line))
		}
	}
	if strings.Join(lines, "|") != "你好|世界" {
		t.Fatalf("wrapWidth CJK=%v", lines)
	}
}

func TestHTMLToTextAndScreensueArgs(t *testing.T) {
	if !looksLikeHTML("<div>hi</div>") || looksLikeHTML("普通 < 文本") {
		t.Fatalf("looksLikeHTML detection wrong")
	}
	got := htmlToText("<!doctype html><html><body><div>你好<br><b>世界</b></div><script>alert(1)</script><p>A&amp;B</p></body></html>")
	if strings.Contains(got, "alert") || !strings.Contains(got, "你好") || !strings.Contains(got, "世界") || !strings.Contains(got, "A&B") {
		t.Fatalf("htmlToText=%q", got)
	}
	cases := []struct {
		args string
		def  int
		text string
		dur  int
		bad  bool
	}{
		{"hello world", 10, "hello world", 10, false},
		{"5 你好 <b>HTML</b>", 10, "你好 <b>HTML</b>", 5, false},
		{"0 常驻内容", 10, "常驻内容", 0, false},
		{"5", 10, "5", 10, false},
		{"", 10, "", 0, true},
		{"3601 x", 10, "", 0, true},
	}
	for _, c := range cases {
		text, dur, err := parseScreensueArgs(c.args, c.def)
		if c.bad {
			if err == nil {
				t.Fatalf("expected error for %q", c.args)
			}
			continue
		}
		if err != nil || text != c.text || dur != c.dur {
			t.Fatalf("parseScreensueArgs(%q)=(%q,%d,%v), want (%q,%d,nil)", c.args, text, dur, err, c.text, c.dur)
		}
	}
}

func TestClipboardStorePersistenceAndLimit(t *testing.T) {
	dir := t.TempDir()
	store := NewClipboardStore(dir, 8)
	store.Load()
	if store.Get() != "" || store.Len() != 0 {
		t.Fatalf("new clipboard should be empty")
	}
	if err := store.Set("你好"); err != nil { // 6 bytes
		t.Fatalf("Set valid: %v", err)
	}
	if store.Get() != "你好" || store.Len() != len("你好") {
		t.Fatalf("clipboard state mismatch: %q len=%d", store.Get(), store.Len())
	}
	store2 := NewClipboardStore(dir, 8)
	store2.Load()
	if store2.Get() != "你好" {
		t.Fatalf("clipboard not persisted: %q", store2.Get())
	}
	if err := store2.Set(strings.Repeat("a", 9)); err == nil {
		t.Fatalf("expected limit error")
	}
	if store2.Get() != "你好" {
		t.Fatalf("oversized Set should not alter clipboard")
	}
}

func TestAPIHistoryChatAndUpload(t *testing.T) {
	var gotChat map[string]interface{}
	var gotUploadFields map[string]string
	var gotUploadFile string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "secret" {
			t.Errorf("missing/wrong API key: %q", r.Header.Get("X-API-Key"))
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/chat":
			if r.Method != http.MethodPost {
				t.Errorf("chat method=%s", r.Method)
			}
			_ = json.NewDecoder(r.Body).Decode(&gotChat)
			_, _ = w.Write([]byte(`{"status":"accepted"}`))
		case "/api/v1/chat/history":
			if r.URL.Query().Get("agent") != "main" || r.URL.Query().Get("limit") != "5" {
				t.Errorf("history query=%s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"messages":[{"role":"assistant","content":"ok","time":"2026-01-01T00:00:00Z"}],"total":1,"last_seq":7,"has_more":false}`))
		case "/api/v1/chat/file":
			if err := r.ParseMultipartForm(4 << 20); err != nil {
				t.Errorf("multipart parse: %v", err)
				http.Error(w, "bad form", http.StatusBadRequest)
				return
			}
			gotUploadFields = map[string]string{
				"message":       r.FormValue("message"),
				"device_id":     r.FormValue("device_id"),
				"device_name":   r.FormValue("device_name"),
				"client_msg_id": r.FormValue("client_msg_id"),
			}
			f, hdr, err := r.FormFile("file")
			if err != nil {
				t.Errorf("FormFile: %v", err)
			} else {
				b, _ := io.ReadAll(f)
				_ = f.Close()
				gotUploadFile = hdr.Filename + ":" + string(b)
			}
			_, _ = w.Write([]byte(`{"status":"ok","file":{"url":"/f/x","name":"hello.txt","size":5,"path":"/tmp/x","type":"text/plain"},"response":"已收到"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	api := NewAPI(srv.URL+"/", " secret ")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := api.ChatAsync(ctx, "你好", "cmid-1", "pi-1", "Pi"); err != nil {
		t.Fatalf("ChatAsync: %v", err)
	}
	if gotChat["message"] != "你好" || gotChat["client_msg_id"] != "cmid-1" ||
		gotChat["device_id"] != "pi-1" || gotChat["device_name"] != "Pi" || gotChat["async"] != true {
		t.Fatalf("chat payload=%v", gotChat)
	}
	page, err := api.History(ctx, "main", 0, false, 5)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(page.Messages) != 1 || page.Messages[0].Content != "ok" || page.LastSeq != 7 {
		t.Fatalf("history page=%+v", page)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "hello.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := api.Upload(ctx, path, "说明", "cmid-2", "pi-1", "Pi")
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if res.Response != "已收到" || res.File.URL != "/f/x" || res.File.Size != 5 {
		t.Fatalf("upload result=%+v", res)
	}
	if gotUploadFields["message"] != "说明" || gotUploadFields["device_id"] != "pi-1" ||
		gotUploadFields["device_name"] != "Pi" || gotUploadFields["client_msg_id"] != "cmid-2" {
		t.Fatalf("upload fields=%v", gotUploadFields)
	}
	if gotUploadFile != "hello.txt:hello" {
		t.Fatalf("upload file=%q", gotUploadFile)
	}
}

func TestAPIErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
	}))
	defer srv.Close()
	err := NewAPI(srv.URL, "bad").ChatAsync(context.Background(), "hi", "", "", "")
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 error, got %v", err)
	}
}

func TestHandleSSEStreamAccumulationAndToolStage(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()
	go func() { _, _ = io.Copy(io.Discard, c2) }()
	cfg := &Config{ServerURL: "http://127.0.0.1:1", ChatAgent: "main", HistoryLimit: 20}
	m := newTUIModel(cfg, "", c1)
	defer m.close()

	m.handleSSE("content_delta", `{"payload":{"agent_id":"main","content":"你好"}}`)
	m.handleSSE("content_delta", `{"payload":{"agent_id":"other","content":"忽略"}}`)
	m.handleSSE("reasoning_delta", `{"payload":{"agent_id":"main","content":"思考"}}`)
	if m.streamText != "你好" || m.streamReasoning != "思考" || !m.busy {
		t.Fatalf("stream state text=%q reason=%q busy=%v", m.streamText, m.streamReasoning, m.busy)
	}
	m.handleSSE("stage", `{"payload":{"agent_id":"main","phase":"before_toolcall","tool":"screensue"}}`)
	if len(m.toolLines) != 1 || m.toolLines[0] != "→ screensue" || len(m.streamTools) != 1 {
		t.Fatalf("tool stage lines=%v calls=%v", m.toolLines, m.streamTools)
	}
	m.promoteStreamToMsg()
	if m.streamText != "" || len(m.msgs) != 1 || m.msgs[0].Content != "你好" || len(m.msgs[0].ToolCalls) != 1 {
		t.Fatalf("promoted msgs=%+v stream=%q", m.msgs, m.streamText)
	}
}

func TestUnwrapSSEPayloadVariants(t *testing.T) {
	raw := map[string]interface{}{"payload": map[string]interface{}{"content": "x"}}
	if unwrapSSEPayload(raw)["content"] != "x" {
		t.Fatalf("payload unwrap failed")
	}
	raw2 := map[string]interface{}{"data": `{"content":"y"}`}
	if unwrapSSEPayload(raw2)["content"] != "y" {
		t.Fatalf("data string unwrap failed")
	}
}

func TestInstallServiceWritesUnitAndBinary(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	unitDir := filepath.Join(dir, "systemd")
	binDir := filepath.Join(dir, "bin")
	if err := SaveConfig(cfgPath, &Config{ServerURL: "https://example.test", APIKey: "k", ChatAgent: "main", DeviceEnabled: true, DeviceID: "pi-test"}); err != nil {
		t.Fatal(err)
	}
	err := installService("", []string{"-config", cfgPath, "-init", "systemd", "-unit-dir", unitDir, "-install-dir", binDir, "-user", "pi"})
	if err != nil {
		t.Fatalf("installService: %v", err)
	}
	unit, err := os.ReadFile(filepath.Join(unitDir, serviceName+".service"))
	if err != nil {
		t.Fatal(err)
	}
	unitText := string(unit)
	for _, want := range []string{
		"User=pi",
		"Restart=always",
		"WantedBy=multi-user.target",
		"-config " + cfgPath + " daemon",
		filepath.Join(binDir, serviceName),
	} {
		if !strings.Contains(unitText, want) {
			t.Fatalf("unit missing %q:\n%s", want, unitText)
		}
	}
	st, err := os.Stat(filepath.Join(binDir, serviceName))
	if err != nil {
		t.Fatalf("installed binary: %v", err)
	}
	if st.Mode().Perm()&0o111 == 0 {
		t.Fatalf("installed binary not executable: %v", st.Mode())
	}
	if info, err := os.Stat(cfgPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config permission=%v err=%v", info.Mode(), err)
	}
}

func TestInstallServiceOpenRC(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	unitDir := filepath.Join(dir, "initd")
	binDir := filepath.Join(dir, "bin")
	if err := SaveConfig(cfgPath, DefaultConfig()); err != nil {
		t.Fatal(err)
	}
	err := installService("", []string{"-config", cfgPath, "-init", "openrc", "-unit-dir", unitDir, "-install-dir", binDir, "-user", ""})
	if err != nil {
		t.Fatalf("installService openrc: %v", err)
	}
	scriptPath := filepath.Join(unitDir, serviceName)
	st, err := os.Stat(scriptPath)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm()&0o111 == 0 {
		t.Fatalf("openrc script not executable: %v", st.Mode())
	}
	b, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, want := range []string{
		"#!/sbin/openrc-run",
		"command_user=root",
		"supervisor=\"supervise-daemon\"",
		"-config " + cfgPath + " daemon",
		filepath.Join(binDir, serviceName),
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("openrc script missing %q:\n%s", want, text)
		}
	}
}

func TestInstallServiceRejectsUnitInjection(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := SaveConfig(cfgPath, DefaultConfig()); err != nil {
		t.Fatal(err)
	}
	err := installService("", []string{"-config", cfgPath, "-init", "systemd", "-unit-dir", filepath.Join(dir, "u"), "-install-dir", filepath.Join(dir, "b"), "-user", "pi\nExecStart=/bin/sh"})
	if err == nil {
		t.Fatalf("expected invalid service user rejection")
	}
	if q := systemdQuoteArg("a b\"c"); !strings.Contains(q, "\\\"") {
		t.Fatalf("systemdQuoteArg=%q", q)
	}
}
