package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestStreamRenderMultilineAppendsWithoutDuplication(t *testing.T) {
	oldColors := colors
	colors = false
	defer func() { colors = oldColors }()

	var buf bytes.Buffer
	sr := streamRender{out: &buf}
	chunks := []respLine{
		{Type: "reasoning_delta", Content: "The user says\n\n"},
		{Type: "reasoning_delta", Content: "I'm on webui"},
		{Type: "content_delta", Content: "状态挺好。\n\n"},
		{Type: "content_delta", Content: "完成"},
	}
	for _, rl := range chunks {
		if !sr.handleDelta(rl) {
			t.Fatalf("delta %q was not consumed", rl.Type)
		}
	}
	sr.finishLine()

	got := buf.String()
	want := "[思考] The user says\n\nI'm on webui\n状态挺好。\n\n完成\n"
	if got != want {
		t.Fatalf("stream output mismatch\n got: %q\nwant: %q", got, want)
	}
	if strings.Count(got, "The user says") != 1 {
		t.Fatalf("reasoning text duplicated: %q", got)
	}
	if strings.Contains(got, clearLine) || strings.Contains(got, "\r") {
		t.Fatalf("output must not rely on in-place redraw: %q", got)
	}
}

func TestStreamRenderResetFinishesLineAndClearsBuffers(t *testing.T) {
	oldColors := colors
	colors = false
	defer func() { colors = oldColors }()

	var buf bytes.Buffer
	sr := streamRender{out: &buf}
	sr.handleDelta(respLine{Type: "content_delta", Content: "第一段"})
	sr.reset()
	sr.handleDelta(respLine{Type: "content_delta", Content: "第二段"})
	sr.finishLine()

	want := "第一段\n第二段\n"
	if got := buf.String(); got != want {
		t.Fatalf("reset output = %q, want %q", got, want)
	}
	if sr.content.String() != "第二段" {
		t.Fatalf("content buffer = %q, want %q", sr.content.String(), "第二段")
	}
}
