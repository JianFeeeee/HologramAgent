package log

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var rawLogRe = regexp.MustCompile(`^homed_(\d{4}-\d{2}-\d{2})_\d{2}-\d{2}-\d{2}\.log$`)
var weekRe = regexp.MustCompile(`^week_(\d{4})-W(\d{2})\.tar\.gz$`)
var monthRe = regexp.MustCompile(`^month_(\d{4}-\d{2})\.tar\.gz$`)

type fileGroup struct {
	name  string
	files []string
}

func compressWeekly(logDir string) error {
	entries, err := os.ReadDir(logDir)
	if err != nil {
		return err
	}

	groups := make(map[string][]string)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		m := rawLogRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		t, err := time.Parse("2006-01-02", m[1])
		if err != nil {
			continue
		}
		y, w := t.ISOWeek()
		key := fmt.Sprintf("%04d-W%02d", y, w)
		groups[key] = append(groups[key], e.Name())
	}

	for key, files := range groups {
		dst := filepath.Join(logDir, fmt.Sprintf("week_%s.tar.gz", key))
		sort.Strings(files)
		// ★ 已存在同名归档 ⇒ **追加**，不 continue（2026-12-04 修）。
		//
		// 旧实现是 `if fileExists(dst) { continue }` —— 于是该周后续产生的
		// 裸日志永远不会被收纳（future-plan §4.2 的「week_2026-W43 只含 1 个
		// 文件，应为 22 个」就是这个）。裸日志从此既不在归档里、也不被保留
		// 策略清（策略刻意不碰裸日志，见 retention.go 的注释），只能永远堆着。
		if err := appendTarGzFiles(logDir, dst, files); err != nil {
			return fmt.Errorf("compress week %s: %w", key, err)
		}
		for _, f := range files {
			os.Remove(filepath.Join(logDir, f))
		}
	}
	return nil
}

func compressMonthly(logDir string) error {
	entries, err := os.ReadDir(logDir)
	if err != nil {
		return err
	}

	groups := make(map[string][]string)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		m := weekRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		// ★ 月份必须**从日期算出**，不能用 ISO 周号截断（2026-11-15 修）。
		//
		// 原实现是 `key := "<年>-<周号前两位>"` —— 把 **ISO 周号的前两位
		// 当月份**。产出形如 `month_2026-27`（"27" 是第 27 周，不是 7 月），
		// 而 `cleanupBeforeMonths` 用 `time.Parse("2006-01", ...)` 解析
		// ⇒ **month out of range ⇒ 解析失败 ⇒ 一个都不会被删**。
		//
		// 生产实测：17 个 `month_2026-27…43` 从 2026-08-01 起一直在，且因
		// `fileExists` 判重而**永远不会被重建或清理**（磁盘只增不减）。
		//
		// 判定月的口径：取该 ISO 周**周一所在月**。跨月的周（如 06-29 周一
		// 到 07-05 周日）归到前一个月 —— 这只是命名约定，关键是它必须是
		// 一个能被 `2006-01` 解析的真月份。
		weekStart, parseErr := parseWeekKey(m[1] + "-W" + m[2])
		if parseErr != nil {
			// 解析不出就不动它：宁可留在 week_ 层，也不要造一个非法名。
			continue
		}
		monthKey := weekStart.Format("2006-01")
		groups[monthKey] = append(groups[monthKey], e.Name())
	}

	for monthKey, files := range groups {
		dst := filepath.Join(logDir, fmt.Sprintf("month_%s.tar.gz", monthKey))
		sort.Strings(files)
		// ★ 与 compressWeekly 同一条修复（2026-12-04）：已存在归档时**追加**，
		//   不 continue —— 否则该月后续产生的裸日志永远不会被收纳。
		if err := appendTarGzFiles(logDir, dst, files); err != nil {
			return fmt.Errorf("compress month %s: %w", monthKey, err)
		}
		for _, f := range files {
			os.Remove(filepath.Join(logDir, f))
		}
	}
	return nil
}

func compressYearly(logDir string) error {
	entries, err := os.ReadDir(logDir)
	if err != nil {
		return err
	}

	groups := make(map[string][]string)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		m := monthRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		yearKey := m[1][:4]
		groups[yearKey] = append(groups[yearKey], e.Name())
	}

	for yearKey, files := range groups {
		dst := filepath.Join(logDir, fmt.Sprintf("year_%s.tar.gz", yearKey))
		sort.Strings(files)
		// ★ 同 weekly/monthly 的追加修复（2026-12-04）。
		if err := appendTarGzFiles(logDir, dst, files); err != nil {
			return fmt.Errorf("compress year %s: %w", yearKey, err)
		}
		for _, f := range files {
			os.Remove(filepath.Join(logDir, f))
		}
	}
	return nil
}

func tarGzFiles(baseDir, dst string, filenames []string) error {
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()

	gw := gzip.NewWriter(f)
	defer gw.Close()

	tw := tar.NewWriter(gw)
	defer tw.Close()

	for _, fn := range filenames {
		path := filepath.Join(baseDir, fn)
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			continue
		}
		header.Name = fn
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		r, err := os.Open(path)
		if err != nil {
			return err
		}
		if _, err := io.Copy(tw, r); err != nil {
			r.Close()
			return err
		}
		r.Close()
	}
	return nil
}

// appendTarGzFiles 把 filenames 追加进已存在的 tar.gz（不存在则新建）。
//
// 实现：解出已有条目的**原始字节**→与目录里的新文件一起写进临时文件
// →`os.Rename` 原子替换。不复制旧条目到内存字符串，避免大归档爆内存：
// 逐条 `io.Copy` 到新 tar。
//
// ★ 为什么必须真追加而不是"覆盖重建"：已归档的那批裸日志早已被删，
//
//	它们只存在于归档里；覆盖重建会把它们连同归档一起丢掉。
func appendTarGzFiles(baseDir, dst string, filenames []string) error {
	if !fileExists(dst) {
		return tarGzFiles(baseDir, dst, filenames)
	}
	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	fail := func(e error) error {
		tw.Close()
		gw.Close()
		f.Close()
		os.Remove(tmp)
		return e
	}
	// ① 复制旧归档里的全部条目。
	if err := copyTarGzEntries(dst, tw); err != nil {
		return fail(err)
	}
	// ② 追加新文件（同名条目只写一次：先收集旧名字）。
	existing, err := tarGzEntryNames(dst)
	if err != nil {
		return fail(err)
	}
	for _, fn := range filenames {
		if existing[fn] {
			continue
		}
		path := filepath.Join(baseDir, fn)
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			continue
		}
		header.Name = fn
		if err := tw.WriteHeader(header); err != nil {
			return fail(err)
		}
		r, err := os.Open(path)
		if err != nil {
			return fail(err)
		}
		if _, err := io.Copy(tw, r); err != nil {
			r.Close()
			return fail(err)
		}
		r.Close()
	}
	if err := tw.Close(); err != nil {
		gw.Close()
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := gw.Close(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// tarGzEntryNames 返回归档里已有的条目名集合。
func tarGzEntryNames(path string) (map[string]bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gr.Close()
	out := map[string]bool{}
	tr := tar.NewReader(gr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		out[h.Name] = true
	}
	return out, nil
}

// copyTarGzEntries 把 src 归档的全部条目原样写进 tw。
func copyTarGzEntries(src string, tw *tar.Writer) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := io.Copy(tw, tr); err != nil {
			return err
		}
	}
	return nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func lastWeekKey(t time.Time) string {
	y, w := t.ISOWeek()
	return fmt.Sprintf("%04d-W%02d", y, w)
}

func lastMonthKey(t time.Time) string {
	return t.Format("2006-01")
}

func lastYearKey(t time.Time) string {
	return t.Format("2006")
}

func parseWeekKey(key string) (time.Time, error) {
	var y, w int
	if _, err := fmt.Sscanf(key, "%04d-W%02d", &y, &w); err != nil {
		return time.Time{}, err
	}
	return firstDayOfISOWeek(y, w), nil
}

func firstDayOfISOWeek(year, week int) time.Time {
	jan1 := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	_, jan1Week := jan1.ISOWeek()
	daysOffset := (week - jan1Week) * 7
	t := jan1.AddDate(0, 0, daysOffset)
	for t.Weekday() != time.Monday {
		t = t.AddDate(0, 0, -1)
	}
	return t
}

func listArchives(logDir, prefix string) []string {
	entries, err := os.ReadDir(logDir)
	if err != nil {
		return nil
	}
	var result []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			result = append(result, e.Name())
		}
	}
	return result
}
