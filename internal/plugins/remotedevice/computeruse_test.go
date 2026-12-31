package remotedevice

import (
	"reflect"
	"testing"
)

func TestComputeruseToolSchemaExposesAdvancedActions(t *testing.T) {
	d := &devicectlDevice{}
	var toolParams map[string]interface{}
	for _, tool := range d.Tools() {
		if tool.Name == "computeruse" {
			toolParams = tool.Parameters
			break
		}
	}
	if toolParams == nil {
		t.Fatal("未注册 computeruse 工具")
	}
	props := toolParams["properties"].(map[string]interface{})
	action := props["action"].(map[string]interface{})
	rawEnum := action["enum"].([]interface{})
	enum := map[string]bool{}
	for _, v := range rawEnum {
		enum[v.(string)] = true
	}
	for _, want := range []string{
		"click", "doubleclick", "rightclick", "middleclick", "tripleclick",
		"move", "hover", "drag", "mousedown", "mouseup",
		"scroll", "keypress", "hotkey", "combo", "type", "wait", "sleep", "display",
	} {
		if !enum[want] {
			t.Errorf("computeruse schema 缺少高级动作 %q", want)
		}
	}
	for _, prop := range []string{"tox", "toy", "steps", "keys", "ms"} {
		if _, ok := props[prop]; !ok {
			t.Errorf("computeruse schema 缺少参数 %q", prop)
		}
	}
}

func TestBuildComputeruseParams(t *testing.T) {
	cases := []struct {
		name   string
		action string
		args   map[string]interface{}
		want   map[string]interface{}
	}{
		{
			name:   "click with right button",
			action: "click",
			args:   map[string]interface{}{"x": float64(12), "y": float64(34), "button": "right"},
			want:   map[string]interface{}{"action": "click", "x": 12, "y": 34, "button": "right"},
		},
		{
			name:   "hover",
			action: "hover",
			args:   map[string]interface{}{"x": float64(5), "y": float64(6)},
			want:   map[string]interface{}{"action": "hover", "x": 5, "y": 6},
		},
		{
			name:   "drag absolute coordinates",
			action: "drag",
			args:   map[string]interface{}{"x": float64(1), "y": float64(2), "tox": float64(30), "toy": float64(40), "steps": float64(8)},
			want:   map[string]interface{}{"action": "drag", "x": 1, "y": 2, "tox": 30, "toy": 40, "steps": 8},
		},
		{
			name:   "drag tx ty alias",
			action: "drag",
			args:   map[string]interface{}{"x": float64(1), "y": float64(2), "tx": float64(3), "ty": float64(4), "button": "right"},
			want:   map[string]interface{}{"action": "drag", "x": 1, "y": 2, "tox": 3, "toy": 4, "button": "right"},
		},
		{
			name:   "mousedown middle",
			action: "mousedown",
			args:   map[string]interface{}{"x": float64(7), "y": float64(8), "button": "middle"},
			want:   map[string]interface{}{"action": "mousedown", "x": 7, "y": 8, "button": "middle"},
		},
		{
			name:   "mouseup without button",
			action: "mouseup",
			args:   map[string]interface{}{"x": float64(7), "y": float64(8)},
			want:   map[string]interface{}{"action": "mouseup", "x": 7, "y": 8},
		},
		{
			name:   "hotkey keys alias",
			action: "hotkey",
			args:   map[string]interface{}{"keys": "ctrl+a"},
			want:   map[string]interface{}{"action": "hotkey", "key": "ctrl+a"},
		},
		{
			name:   "keypress",
			action: "keypress",
			args:   map[string]interface{}{"key": "Return"},
			want:   map[string]interface{}{"action": "keypress", "key": "Return"},
		},
		{
			name:   "wait explicit ms",
			action: "wait",
			args:   map[string]interface{}{"ms": float64(120)},
			want:   map[string]interface{}{"action": "wait", "ms": 120},
		},
		{
			name:   "wait default ms",
			action: "wait",
			args:   map[string]interface{}{},
			want:   map[string]interface{}{"action": "wait", "ms": 500},
		},
		{
			name:   "display",
			action: "display",
			args:   map[string]interface{}{},
			want:   map[string]interface{}{"action": "display"},
		},
		{
			name:   "scroll at coordinates",
			action: "scroll",
			args:   map[string]interface{}{"x": float64(300), "y": float64(500), "dy": float64(-3)},
			want:   map[string]interface{}{"action": "scroll", "x": 300, "y": 500, "dy": -3, "dx": 0},
		},
		{
			name:   "scroll without coordinates",
			action: "scroll",
			args:   map[string]interface{}{"dy": float64(5), "dx": float64(2)},
			want:   map[string]interface{}{"action": "scroll", "dy": 5, "dx": 2},
		},
		{
			name:   "type",
			action: "type",
			args:   map[string]interface{}{"text": "hello"},
			want:   map[string]interface{}{"action": "type", "text": "hello"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := buildComputeruseParams(tc.action, tc.args)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("params = %#v, want %#v", got, tc.want)
			}
		})
	}

	errCases := []struct {
		action string
		args   map[string]interface{}
	}{
		{"click", map[string]interface{}{"x": float64(1)}},
		{"drag", map[string]interface{}{"x": float64(1), "y": float64(2), "tox": float64(3)}},
		{"hotkey", map[string]interface{}{}},
		{"scroll", map[string]interface{}{}},
		{"type", map[string]interface{}{}},
		{"unknown", map[string]interface{}{}},
	}
	for _, tc := range errCases {
		if _, err := buildComputeruseParams(tc.action, tc.args); err == nil {
			t.Errorf("action=%s should error on args=%v", tc.action, tc.args)
		}
	}
}
