package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestRemoteConnAsyncSSEStreaming 回归远程 waiter 的核心路径：
// async POST -> SSE 增量/工具帧 -> after_output 后从 history 取最终答复。
func TestRemoteConnAsyncSSEStreaming(t *testing.T) {
	var sawAsync bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "test-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/chat/history":
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("after") == "" {
				_, _ = w.Write([]byte(`{"messages":[],"last_seq":10}`))
				return
			}
			_, _ = w.Write([]byte(`{"messages":[{"role":"assistant","content":"最终答复","agent_id":"main"}],"last_seq":12}`))
		case "/api/v1/chat/events":
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			flusher, ok := w.(http.Flusher)
			if !ok {
				http.Error(w, "no flusher", http.StatusInternalServerError)
				return
			}
			write := func(id, event string, payload interface{}) {
				data, _ := json.Marshal(payload)
				fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n\n", id, event, data)
				flusher.Flush()
			}
			write("1", "content_delta", map[string]interface{}{"type": "content_delta", "content": "最终", "agent_id": "main"})
			write("2", "stage", map[string]interface{}{"type": "stage", "phase": "before_toolcall", "tool": "screensue", "agent_id": "main"})
			write("3", "stage", map[string]interface{}{"type": "stage", "phase": "after_toolcall", "tool": "screensue", "agent_id": "main"})
			write("4", "stage", map[string]interface{}{"type": "stage", "phase": "after_output", "agent_id": "main"})
			<-r.Context().Done()
		case "/api/v1/chat":
			var body map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if async, _ := body["async"].(bool); async {
				sawAsync = true
			}
			if devID, _ := body["device_id"].(string); devID != "cli" {
				http.Error(w, "missing cli device_id: "+devID, http.StatusBadRequest)
				return
			}
			if devName, _ := body["device_name"].(string); devName != "CLI 客户端" {
				http.Error(w, "missing cli device_name: "+devName, http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"status":"accepted"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	conn, err := dialRemote(srv.URL, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.Send("hello"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if !sawAsync {
		t.Fatal("expected async:true POST")
	}

	var lines []respLine
	deadline := time.After(3 * time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			line, err := conn.ReadLine()
			if err != nil {
				return
			}
			rl := parseRespLineStruct(line)
			lines = append(lines, rl)
			if rl.Type == "response" {
				return
			}
		}
	}()
	select {
	case <-done:
	case <-deadline:
		t.Fatal("timed out waiting for response frame")
	}
	if len(lines) != 4 {
		t.Fatalf("want 4 frames (delta, tool running, tool ok, response), got %d: %+v", len(lines), lines)
	}
	if lines[0].Type != "content_delta" || lines[0].Content != "最终" {
		t.Fatalf("frame0 = %+v", lines[0])
	}
	if lines[1].Type != "tool_call" || lines[1].Status != "running" || lines[1].Tool != "screensue" {
		t.Fatalf("frame1 = %+v", lines[1])
	}
	if lines[2].Type != "tool_call" || lines[2].Status != "ok" || lines[2].Tool != "screensue" {
		t.Fatalf("frame2 = %+v", lines[2])
	}
	if lines[3].Type != "response" || !strings.Contains(lines[3].Content, "最终答复") {
		t.Fatalf("frame3 = %+v", lines[3])
	}
}
