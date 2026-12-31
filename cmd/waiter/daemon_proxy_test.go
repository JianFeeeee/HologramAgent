package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDaemonConnMultiplexesFramesAndRPC(t *testing.T) {
	clientSide, serverSide := net.Pipe()
	defer clientSide.Close()
	defer serverSide.Close()

	reqSeen := make(chan daemonRPCRequest, 1)
	go func() {
		fmt.Fprintln(serverSide, `{"kind":"__waiter_daemon_hello","remote":true}`)
		sr := bufio.NewReader(serverSide)
		line, err := sr.ReadString('\n')
		if err != nil {
			return
		}
		var env daemonRPCEnvelope
		if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &env); err != nil || env.RPC == nil {
			return
		}
		reqSeen <- *env.RPC
		// 先发一个聊天帧，再发 RPC 响应：验证 DoAPI 不会偷走聊天帧。
		fmt.Fprintln(serverSide, `{"type":"content_delta","content":"hello"}`)
		resp, _ := json.Marshal(daemonRPCResponse{
			Kind: daemonRPCRespKind,
			ID:   env.RPC.ID,
			OK:   true,
			Data: map[string]interface{}{"ok": true},
		})
		fmt.Fprintln(serverSide, string(resp))
	}()

	r := bufio.NewReader(clientSide)
	hello, err := r.ReadString('\n')
	if err != nil || !strings.Contains(hello, daemonHelloKind) {
		t.Fatalf("hello=%q err=%v", hello, err)
	}
	dc := newDaemonConn(clientSide, r, true)
	defer dc.Close()

	done := make(chan error, 1)
	go func() {
		data, err := dc.DoAPI("GET", "/api/v1/ping", "")
		if err == nil {
			if ok, _ := data["ok"].(bool); !ok {
				err = fmt.Errorf("unexpected data: %+v", data)
			}
		}
		done <- err
	}()
	select {
	case req := <-reqSeen:
		if req.Method != "GET" || req.Path != "/api/v1/ping" {
			t.Fatalf("request = %+v", req)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("daemon did not receive RPC request")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("DoAPI: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("DoAPI timed out")
	}
	line, err := dc.ReadLine()
	if err != nil {
		t.Fatalf("ReadLine: %v", err)
	}
	if !strings.Contains(line, "content_delta") || !strings.Contains(line, "hello") {
		t.Fatalf("chat frame corrupted: %q", line)
	}
}

func TestDaemonRemoteBackendChatAndConcurrentAPI(t *testing.T) {
	chatTrigger := make(chan struct{}, 1)
	apiDone := make(chan struct{})
	var apiHit bool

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
			w.WriteHeader(http.StatusOK)
			flusher.Flush()
			write := func(id, event string, payload interface{}) {
				data, _ := json.Marshal(payload)
				fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n\n", id, event, data)
				flusher.Flush()
			}
			select {
			case <-chatTrigger:
			case <-r.Context().Done():
				return
			}
			write("1", "content_delta", map[string]interface{}{"type": "content_delta", "content": "最终", "agent_id": "main"})
			// 等并发 HTTP API 完成后，再让聊天产生 after_output 终帧。
			select {
			case <-apiDone:
			case <-r.Context().Done():
				return
			}
			write("2", "stage", map[string]interface{}{"type": "stage", "phase": "after_output", "agent_id": "main"})
			<-r.Context().Done()
		case "/api/v1/chat":
			var body map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if async, _ := body["async"].(bool); !async {
				http.Error(w, "want async", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"status":"accepted"}`))
			select {
			case chatTrigger <- struct{}{}:
			default:
			}
		case "/api/v1/ping":
			apiHit = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	h := newDaemonHandler()
	h.remote = newDaemonRemoteBackend(&Config{Remote: srv.URL, APIKey: "test-key"})
	defer h.remote.close()
	if _, err := h.remote.ensure(); err != nil {
		t.Fatalf("ensure backend: %v", err)
	}

	serverConn, clientConn := net.Pipe()
	defer serverConn.Close()
	defer clientConn.Close()
	go h.handleClient(serverConn)

	clientReader := bufio.NewReader(clientConn)
	hello, err := clientReader.ReadString('\n')
	if err != nil || !strings.Contains(hello, daemonHelloKind) {
		t.Fatalf("hello=%q err=%v", hello, err)
	}
	dc := newDaemonConn(clientConn, clientReader, true)
	w := newRemoteClientConn(dc)
	defer w.Close()

	if err := w.Send("hello"); err != nil {
		t.Fatalf("send through daemon: %v", err)
	}

	readFrame := func() string {
		type result struct {
			line string
			err  error
		}
		ch := make(chan result, 1)
		go func() {
			line, err := w.ReadLine()
			ch <- result{line, err}
		}()
		select {
		case res := <-ch:
			if res.err != nil {
				t.Fatalf("read frame through daemon: %v", res.err)
			}
			return res.line
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for frame through daemon")
			return ""
		}
	}

	if f := readFrame(); !strings.Contains(f, "content_delta") {
		t.Fatalf("first frame = %s", f)
	}

	apiResult := make(chan error, 1)
	go func() {
		data, err := h.remote.doAPI("GET", "/api/v1/ping", "")
		if err == nil {
			if ok, _ := data["ok"].(bool); !ok {
				err = fmt.Errorf("unexpected api data: %+v", data)
			}
		}
		apiResult <- err
		close(apiDone)
	}()
	select {
	case err := <-apiResult:
		if err != nil {
			t.Fatalf("concurrent doAPI: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("concurrent API blocked behind chat")
	}
	if !apiHit {
		t.Fatal("mock API was not hit")
	}

	f := readFrame()
	if !strings.Contains(f, `"type":"response"`) || !strings.Contains(f, "最终答复") {
		t.Fatalf("response frame through daemon = %s", f)
	}
}
