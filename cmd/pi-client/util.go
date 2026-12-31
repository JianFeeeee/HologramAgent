package main

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

func formatRate(bps float64) string {
	if bps < 0 || math.IsNaN(bps) || math.IsInf(bps, 0) {
		bps = 0
	}
	if bps < 1024 {
		return fmt.Sprintf("%.0f B/s", bps)
	}
	if bps < 1024*1024 {
		return fmt.Sprintf("%.1f KB/s", bps/1024)
	}
	return fmt.Sprintf("%.2f MB/s", bps/1024/1024)
}

func formatDuration(sec float64) string {
	if sec < 0 || math.IsNaN(sec) || math.IsInf(sec, 0) {
		sec = 0
	}
	s := int64(sec)
	d := s / 86400
	h := (s % 86400) / 3600
	m := (s % 3600) / 60
	ss := s % 60
	switch {
	case d > 0:
		return fmt.Sprintf("%dd %dh", d, h)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	case m > 0:
		return fmt.Sprintf("%dm %ds", m, ss)
	default:
		return fmt.Sprintf("%ds", ss)
	}
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	if max == 1 {
		return "…"
	}
	return string(r[:max-1]) + "…"
}

func truncateBytesRunes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	// 按字节截断后再裁掉尾部不完整 rune
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func sanitizeFilename(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '/', '\\', 0, '\n', '\r', '\t', ':', '*', '?', '"', '<', '>', '|':
			b.WriteByte('_')
		default:
			if r >= 32 {
				b.WriteRune(r)
			}
		}
	}
	out := strings.TrimSpace(strings.Trim(b.String(), ". "))
	if out == "" {
		out = "file.bin"
	}
	if len(out) > 80 {
		ext := ""
		if i := strings.LastIndex(out, "."); i > 0 && len(out)-i <= 12 {
			ext = out[i:]
		}
		out = truncateBytesRunes(out, 80-len(ext)) + ext
	}
	return out
}

func jsonShort(v interface{}, max int) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		s = strings.ReplaceAll(s, "\r", "")
		return truncateRunes(s, max)
	}
	raw, err := jsonMarshalNoEscape(v)
	if err != nil {
		return truncateRunes(fmt.Sprint(v), max)
	}
	s := strings.Join(strings.Fields(string(raw)), " ")
	return truncateRunes(s, max)
}

func jsonMarshalNoEscape(v interface{}) ([]byte, error) {
	return json.Marshal(v)
}

func parseOptionInt(s string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	return n
}
