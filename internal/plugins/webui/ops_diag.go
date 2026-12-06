package webui

// ops_diag.go —— 运维页诊断端点：Go 堆栈 + 日志目录只读读取。
//
// ## 为什么单独一文件
//
// 运维页原本只有「检查更新 / 重启 / 关机」三个按钮，整页空着。真正排障需要的
// 是**运行时现场**：goroutine 堆栈（谁卡住了）与最新日志（发生了什么）。
// 这两样都不在内核状态段里（堆栈是进程级事实、日志在盘上），所以各开一个只读端点。
//
// ## 只读纪律
//
// 两个端点都**只读**：堆栈用 runtime.Stack 抓当前进程，日志只按行读文件尾部。
// 不写、不删、不 tail -f（前端自己轮询增量）。

import (
	"bufio"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// goroutineDump 抓当前进程的 goroutine 堆栈。
//
// maxBytes 限制返回体积：全量堆栈在大进程里可达数百 KB，前端只用来「看一眼谁在跑」，
// 默认 256KB 足够；需要全量时前端显式传大值。
func goroutineDump(maxBytes int) (string, int) {
	if maxBytes <= 0 {
		maxBytes = 256 * 1024
	}
	buf := make([]byte, maxBytes)
	n := runtime.Stack(buf, true) // all=true：所有 goroutine
	return string(buf[:n]), runtime.NumGoroutine()
}

// handleOpsGoroutines 返回 goroutine 堆栈快照。
func (h *Handler) handleOpsGoroutines(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	maxBytes := 256 * 1024
	if raw := strings.TrimSpace(r.URL.Query().Get("max_bytes")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 && v <= 8*1024*1024 {
			maxBytes = v
		}
	}
	dump, n := goroutineDump(maxBytes)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success":    true,
		"goroutines": n,
		"dump":       dump,
		"truncated":  len(dump) >= maxBytes,
		"at":         time.Now().Format("15:04:05"),
	})
}

// logDirPath 返回日志目录（<data>/log，见 cmd/homed/bootstrap.go）。
func logDirPath(dataDir string) string {
	if dataDir == "" {
		return ""
	}
	return filepath.Join(dataDir, "log")
}

// latestLogFile 找日志目录里**最新的**一个 homed_*.log。
//
// 按修改时间而不是文件名：文件名带启动时间戳，但一次运行可能长时间不新建文件，
// 而运维要看的是「当前这一轮」——那一定是 mtime 最新的那个。
func latestLogFile(dir string) (path string, mod time.Time, ok bool) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return "", time.Time{}, false
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "homed_") || !strings.HasSuffix(e.Name(), ".log") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		if fi.ModTime().After(mod) {
			mod = fi.ModTime()
			path = filepath.Join(dir, e.Name())
			ok = true
		}
	}
	return path, mod, ok
}

// tailLines 从文件尾部读最近 n 行（不把整个文件读进内存）。
//
// 日志文件会一直长（实测单文件数百 MB 不罕见），所以先 seek 到末尾附近再往回扫，
// 只读够 n 行就停。
func tailLines(path string, n int, maxBytes int64) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := fi.Size()
	start := size - maxBytes
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, 0); err != nil {
		return nil, err
	}
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024) // 单行上限 1MB
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if err := sc.Err(); err != nil {
		return lines, err
	}
	// 从中间开始读时，第一行可能被截断 —— 丢掉它（除非本来就从头读的）。
	if start > 0 && len(lines) > 0 {
		lines = lines[1:]
	}
	if n > 0 && len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, nil
}

// handleOpsLogs 返回最新日志文件的尾部行（只读，前端轮询增量）。
//
// 参数：
//
//	lines     返回最近多少行（默认 400，上限 5000）
//	offset    从文件尾部跳过多少行（前端按已显示行数传，实现"只看新增"）
func (h *Handler) handleOpsLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	dir := logDirPath(h.kernelDataDir())
	if dir == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "data dir unknown"})
		return
	}
	path, mod, ok := latestLogFile(dir)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"success": true, "lines": []string{}, "file": "", "note": "no log file",
		})
		return
	}
	n := 400
	if raw := strings.TrimSpace(r.URL.Query().Get("lines")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 && v <= 5000 {
			n = v
		}
	}
	skip := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			skip = v
		}
	}
	// 多读 skip 行，读完再丢掉最老的 —— 这样前端拿到的是「比上次多的那部分」。
	lines, err := tailLines(path, n+skip, 4*1024*1024)
	if err != nil && len(lines) == 0 {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if skip > 0 && len(lines) > skip {
		lines = lines[skip:]
	}
	// 列出目录里所有日志（运维要看"是不是一直在重启"——文件个数就是证据）
	var files []string
	if ents, derr := os.ReadDir(dir); derr == nil {
		for _, e := range ents {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".log") {
				files = append(files, e.Name())
			}
		}
		sort.Strings(files)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success":   true,
		"file":      filepath.Base(path),
		"modified":  mod.Format("2006-01-02 15:04:05"),
		"fileCount": len(files),
		"lines":     lines,
	})
}

// ===== 结构化 goroutine 解析（人类可读）=====
//
// runtime.Stack 的原始输出是给机器看的：一行 "goroutine 42 [chan receive, 3 minutes]:"，
// 后面跟一串 "函数名+偏移 / 文件:行"。运维要的是「谁在跑、卡在哪、等了多久」，
// 所以这里把它拆成结构化列表，前端按卡片渲染，原始文本只作为「展开」兜底。

// GoroutineFrame 是栈里的一帧。
type GoroutineFrame struct {
	Func string `json:"func"` // 函数名（去掉包路径前缀的短名另算）
	Full string `json:"full"` // 完整包路径函数名
	File string `json:"file"` // 文件:行
}

// GoroutineInfo 是一条 goroutine 的可读摘要。
type GoroutineInfo struct {
	ID      int              `json:"id"`
	State   string           `json:"state"`   // chan receive / IO wait / running / select …
	Wait    string           `json:"wait"`    // 括号里的等待时长（如 "3 minutes"），没有则空
	Top     string           `json:"top"`     // 栈顶函数短名
	TopFile string           `json:"topFile"` // 栈顶位置
	Frames  []GoroutineFrame `json:"frames"`
	Raw     string           `json:"raw"` // 原始文本，前端「展开」用
}

// shortFunc 去掉包路径：github.com/x/y/pkg.(*T).Method → (*T).Method
func shortFunc(full string) string {
	// 最后一个 "/" 之后是 "包名.函数"；包名里不会有 "."
	i := strings.LastIndex(full, "/")
	if i < 0 {
		return full
	}
	rest := full[i+1:]
	if j := strings.Index(rest, "."); j >= 0 {
		return rest[j+1:]
	}
	return rest
}

// parseGoroutines 把 runtime.Stack(all=true) 的输出拆成结构化列表。
//
// 格式（Go 标准库）：
//
//	goroutine 1 [running]:
//	main.main()
//		/path/to/main.go:42 +0x1d
//
//	goroutine 18 [chan receive, 3 minutes]:
//	...
func parseGoroutines(dump string) []GoroutineInfo {
	var out []GoroutineInfo
	var cur *GoroutineInfo
	var rawLines []string

	flush := func() {
		if cur != nil {
			cur.Raw = strings.Join(rawLines, "\n")
			out = append(out, *cur)
		}
		cur = nil
		rawLines = nil
	}

	for _, line := range strings.Split(dump, "\n") {
		rawLines = append(rawLines, line)
		if strings.HasPrefix(line, "goroutine ") {
			flush()
			// "goroutine 18 [chan receive, 3 minutes]:"
			head := strings.TrimSuffix(strings.TrimPrefix(line, "goroutine "), ":")
			idStr, rest, _ := strings.Cut(head, " ")
			id, _ := strconv.Atoi(strings.TrimSpace(idStr))
			state, wait := rest, ""
			if s := strings.Index(rest, "["); s >= 0 {
				if e := strings.LastIndex(rest, "]"); e > s {
					inner := rest[s+1 : e]
					if c := strings.Index(inner, ","); c >= 0 {
						state = strings.TrimSpace(inner[:c])
						wait = strings.TrimSpace(inner[c+1:])
					} else {
						state = strings.TrimSpace(inner)
					}
				}
			}
			cur = &GoroutineInfo{ID: id, State: state, Wait: wait}
			continue
		}
		if cur == nil {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		// 位置行：以制表符开头，形如 "\t/path/file.go:42 +0x1d"
		if strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "    ") {
			if n := len(cur.Frames); n > 0 {
				loc := trimmed
				if i := strings.LastIndex(loc, " +0x"); i > 0 {
					loc = loc[:i]
				}
				cur.Frames[n-1].File = loc
				if n == 1 {
					cur.TopFile = loc
				}
			}
			continue
		}
		// 函数行：形如 "github.com/x/y/pkg.(*T).Method(0x1, ...)"
		fn := trimmed
		if i := strings.Index(fn, "("); i > 0 {
			fn = fn[:i]
		}
		cur.Frames = append(cur.Frames, GoroutineFrame{Func: shortFunc(fn), Full: fn})
		if cur.Top == "" {
			cur.Top = shortFunc(fn)
		}
	}
	flush()
	return out
}

// goroutineSummary 按状态聚合，给运维一眼看「谁在等什么」。
type goroutineSummary struct {
	State string `json:"state"`
	Count int    `json:"count"`
}

// handleOpsGoroutinesV2 返回**结构化** goroutine 列表 + 状态聚合。
//
// 原始 dump 仍然带上（前端「查看原始」折叠区），但默认展示的是解析后的卡片。
func (h *Handler) handleOpsGoroutinesV2(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	maxBytes := 512 * 1024
	if raw := strings.TrimSpace(r.URL.Query().Get("max_bytes")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 && v <= 8*1024*1024 {
			maxBytes = v
		}
	}
	dump, n := goroutineDump(maxBytes)
	list := parseGoroutines(dump)
	byState := map[string]int{}
	for _, g := range list {
		byState[g.State]++
	}
	var summary []goroutineSummary
	for st, c := range byState {
		summary = append(summary, goroutineSummary{State: st, Count: c})
	}
	sort.Slice(summary, func(i, j int) bool { return summary[i].Count > summary[j].Count })
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success":    true,
		"goroutines": n,
		"list":       list,
		"summary":    summary,
		"dump":       dump,
		"truncated":  len(dump) >= maxBytes,
		"at":         time.Now().Format("15:04:05"),
	})
}
