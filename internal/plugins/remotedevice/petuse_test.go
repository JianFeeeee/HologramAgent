package remotedevice

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

func TestPetuseCapabilityMapping(t *testing.T) {
	if !deviceSupportsTool([]string{"petuse"}, "petuse") {
		t.Fatal("声明 petuse 的设备应支持 petuse 工具")
	}
	if deviceSupportsTool([]string{"computeruse"}, "petuse") {
		t.Fatal("只声明 computeruse 的设备不应被判定支持 petuse")
	}
	// GUI 的设备声明同时含多个已知能力：petuse 必须在映射表里显式登记。
	guiCaps := []string{"status", "cmdrun", "computeruse", "screensue", "petuse"}
	if !deviceSupportsTool(guiCaps, "petuse") {
		t.Fatal("含常见 GUI caps 的设备应支持 petuse")
	}
}

func TestPetuseToolDeclared(t *testing.T) {
	d := &devicectlDevice{reg: NewRegistry()}
	var found bool
	for _, tool := range d.Tools() {
		if tool.Name != "petuse" {
			continue
		}
		found = true
		props, _ := tool.Parameters["properties"].(map[string]interface{})
		for _, k := range []string{"device_id", "action", "state", "duration_ms", "x", "y", "physical"} {
			if _, ok := props[k]; !ok {
				t.Fatalf("petuse 工具缺少参数 %s", k)
			}
		}
	}
	if !found {
		t.Fatal("devicectl Device Tools() 未声明 petuse 工具")
	}
}

func TestPetuseValidationBeforePush(t *testing.T) {
	reg := NewRegistry()
	reg.devices["online1"] = &DeviceMeta{
		DeviceID: "online1", Online: true, Caps: []string{"petuse"},
	}
	reg.devices["offline1"] = &DeviceMeta{
		DeviceID: "offline1", Online: false, Caps: []string{"petuse"},
	}
	d := &devicectlDevice{reg: reg}

	cases := []struct {
		name string
		args map[string]interface{}
		want string
	}{
		{
			name: "missing device",
			args: map[string]interface{}{"device_id": "nope", "action": "status"},
			want: "不存在",
		},
		{
			name: "offline device",
			args: map[string]interface{}{"device_id": "offline1", "action": "status"},
			want: "不在线",
		},
		{
			name: "invalid state",
			args: map[string]interface{}{"device_id": "online1", "action": "state", "state": "dance"},
			want: "state=dance",
		},
		{
			name: "click only x",
			args: map[string]interface{}{"device_id": "online1", "action": "click", "x": float64(10)},
			want: "x/y 必须同时提供",
		},
		{
			name: "move missing coords",
			args: map[string]interface{}{"device_id": "online1", "action": "move"},
			want: "需要 x/y",
		},
		{
			name: "unknown action",
			args: map[string]interface{}{"device_id": "online1", "action": "fly"},
			want: "不支持的操作类型",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := d.Execute("petuse", tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got err=%v, want contains %q", err, tc.want)
			}
		})
	}
}

func TestPetuseRoundTripCommandAndResult(t *testing.T) {
	reg := NewRegistry()
	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()
	reg.devices["dev1"] = &DeviceMeta{
		DeviceID: "dev1", Online: true, Caps: []string{"petuse"},
	}
	reg.conns["dev1"] = &wconn{deviceID: "dev1", w: bufio.NewWriter(pw)}
	d := &devicectlDevice{reg: reg}

	gotCmd := make(chan map[string]interface{}, 1)
	go func() {
		br := bufio.NewReader(pr)
		hdr := make([]byte, 2)
		if _, err := io.ReadFull(br, hdr); err != nil {
			gotCmd <- map[string]interface{}{"_read_err": err.Error()}
			return
		}
		if hdr[0]&0x0f != 0x1 {
			gotCmd <- map[string]interface{}{"_read_err": "不是文本帧"}
			return
		}
		n := int(hdr[1] & 0x7f)
		if n == 126 {
			ext := make([]byte, 2)
			if _, err := io.ReadFull(br, ext); err != nil {
				gotCmd <- map[string]interface{}{"_read_err": err.Error()}
				return
			}
			n = int(ext[0])<<8 | int(ext[1])
		}
		line := make([]byte, n)
		if _, err := io.ReadFull(br, line); err != nil {
			gotCmd <- map[string]interface{}{"_read_err": err.Error()}
			return
		}
		var push map[string]interface{}
		if err := json.Unmarshal(line, &push); err != nil {
			gotCmd <- map[string]interface{}{"_parse_err": err.Error()}
			return
		}
		reqID, _ := push["req_id"].(string)
		gotCmd <- push
		reg.deliverResult(reqID, map[string]interface{}{
			"status": "ok",
			"output": "{\"ok\":true,\"active\":true,\"state\":\"waving\",\"states\":[\"idle\",\"waving\"]}",
		})
	}()

	type outcome struct {
		out interface{}
		err error
	}
	resCh := make(chan outcome, 1)
	go func() {
		out, err := d.Execute("petuse", map[string]interface{}{
			"device_id":   "dev1",
			"action":      "state",
			"state":       "waving",
			"duration_ms": float64(1200),
		})
		resCh <- outcome{out: out, err: err}
	}()

	var push map[string]interface{}
	select {
	case push = <-gotCmd:
	case r := <-resCh:
		t.Fatalf("Execute(petuse) 提前失败: err=%v out=%#v", r.err, r.out)
	case <-time.After(2 * time.Second):
		t.Fatal("未在超时内收到下发命令")
	}
	if e, ok := push["_read_err"]; ok {
		t.Fatalf("读取下发命令失败: %v", e)
	}
	if e, ok := push["_parse_err"]; ok {
		t.Fatalf("解析下发命令失败: %v", e)
	}
	if push["op"] != "cmd" || push["cmd_type"] != "homeagent" {
		t.Fatalf("下发帧不符合 device cmd 协议: %v", push)
	}
	command, _ := push["command"].(string)
	if !strings.HasPrefix(command, "petuse ") {
		t.Fatalf("命令应以 petuse 开头，实际=%q", command)
	}
	var params map[string]interface{}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(command, "petuse ")), &params); err != nil {
		t.Fatalf("petuse 参数不是合法 JSON: %v (%q)", err, command)
	}
	if params["action"] != "state" || params["state"] != "waving" || params["duration_ms"] != float64(1200) {
		t.Fatalf("petuse 参数序列化错误: %v", params)
	}

	select {
	case r := <-resCh:
		if r.err != nil {
			t.Fatalf("Execute(petuse) 失败: %v", r.err)
		}
		out, ok := r.out.(map[string]interface{})
		if !ok {
			t.Fatalf("返回值不是 map: %#v", r.out)
		}
		result, ok := out["result"].(map[string]interface{})
		if !ok || result["state"] != "waving" || result["active"] != true {
			t.Fatalf("回执 JSON 未正确解析: %#v", out)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("petuse 未在超时内返回")
	}
}
