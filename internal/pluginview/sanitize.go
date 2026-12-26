package pluginview

// sanitize.go —— 终端输出的人读化与有界返回。
// 终端后端是原始 PTY 字节流：包含 ANSI/OSC 控制序列、回显重绘（\r / \b）、
// 以及可能高达 128KB 的滚屏历史。直接给模型或 WebUI 会变成不可读噪声并
// 撑爆上下文，所以统一在这里清洗 + 截断，agentcli 与插件侧终端视图共用。

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// MaxTerminalReadBytes 是单次 terminal_read / terminal_output 返回的字节上限。
const MaxTerminalReadBytes = 16 * 1024

// SanitizeTerminalOutput 去除终端控制序列与不可打印控制字符，并按回车覆盖语义
// 折叠行内重绘；保留换行、制表符与普通可读文本。
func SanitizeTerminalOutput(s string) string {
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	out := make([]byte, 0, len(s))
	lineStart := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c == 0x1b {
			i = skipTerminalEscape(s, i)
			continue
		}
		if c == '\r' {
			// 回车 = 回到当前行首重写；丢弃当前行已有内容，后续字符覆盖它。
			out = out[:lineStart]
			i++
			continue
		}
		if c == '\b' {
			if len(out) > lineStart {
				j := len(out) - 1
				for j > lineStart && !utf8.RuneStart(out[j]) {
					j--
				}
				out = out[:j]
			}
			i++
			continue
		}
		if c == 0x7f {
			i++
			continue
		}
		if c < 0x20 && c != '\n' && c != '\t' {
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			i++
			continue
		}
		i += size
		if r == '\u200b' || r == '\u200c' || r == '\u200d' || r == '\ufeff' {
			continue
		}
		if r == '\n' {
			out = append(out, '\n')
			lineStart = len(out)
			continue
		}
		if r == '\t' {
			out = append(out, '\t')
			continue
		}
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			continue
		}
		out = append(out, s[i-size:i]...)
	}
	return string(out)
}

// skipTerminalEscape 跳过从 i（ESC）开始的 ANSI 转义序列，返回序列后的下标。
func skipTerminalEscape(s string, i int) int {
	i++ // ESC
	if i >= len(s) {
		return i
	}
	switch s[i] {
	case '[': // CSI: ESC [ params intermediates final
		i++
		for i < len(s) {
			c := s[i]
			i++
			if c >= 0x40 && c <= 0x7e {
				break
			}
		}
		return i
	case ']', 'P', 'X', '^', '_': // OSC / DCS / SOS / PM / APC
		i++
		for i < len(s) {
			if s[i] == 0x07 {
				return i + 1
			}
			if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
				return i + 2
			}
			i++
		}
		return i
	default:
		// 字符集指定等二字节序列：ESC ( B / ESC ) 0 等。
		if s[i] == '(' || s[i] == ')' || s[i] == '*' || s[i] == '+' || s[i] == '-' {
			if i+1 < len(s) {
				return i + 2
			}
		}
		return i + 1
	}
}

// ClipTerminalOutputTail 截取末尾 maxBytes 字节（按 UTF-8 边界），并附带截断说明。
func ClipTerminalOutputTail(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := len(s) - maxBytes
	for cut < len(s) && !utf8.RuneStart(s[cut]) {
		cut++
	}
	tail := s[cut:]
	return fmt.Sprintf("[终端输出过长：共 %d 字节，仅显示末尾 %d 字节]\n%s",
		len(s), len(tail), tail)
}

// TerminalScreenTail 返回终端末尾 rows 行（用于 terminal_read mode=now）。
// 不模拟完整 VT 屏幕，只把滚屏缓冲裁剪为末尾可见行，避免把 128KB 历史全量返回。
func TerminalScreenTail(s string, rows int) string {
	s = SanitizeTerminalOutput(s)
	if rows <= 0 {
		rows = 24
	}
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > rows {
		lines = lines[len(lines)-rows:]
		s = fmt.Sprintf("[终端输出过长：仅显示末尾 %d 行]\n%s", rows, strings.Join(lines, "\n"))
	} else {
		s = strings.Join(lines, "\n")
	}
	return ClipTerminalOutputTail(s, MaxTerminalReadBytes)
}

// ClipTerminalOutput 清洗后按上限截取末尾。
func ClipTerminalOutput(s string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = MaxTerminalReadBytes
	}
	return ClipTerminalOutputTail(SanitizeTerminalOutput(s), maxBytes)
}
