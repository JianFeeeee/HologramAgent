package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Telemetry 是守护进程采集并经 unix socket 共享给 TUI 的宿主遥测快照。
type Telemetry struct {
	Time      int64   `json:"time"`
	Hostname  string  `json:"hostname,omitempty"`
	UptimeSec float64 `json:"uptime_sec,omitempty"`
	Model     string  `json:"model,omitempty"`
	Kernel    string  `json:"kernel,omitempty"`

	CPUPercent float64 `json:"cpu_percent"`
	Cores      int     `json:"cores"`
	Load1      float64 `json:"load1"`
	Load5      float64 `json:"load5"`
	Load15     float64 `json:"load15"`
	TempC      float64 `json:"temp_c,omitempty"`

	MemTotal  uint64 `json:"mem_total"`
	MemAvail  uint64 `json:"mem_avail"`
	SwapTotal uint64 `json:"swap_total,omitempty"`
	SwapFree  uint64 `json:"swap_free,omitempty"`

	DiskTotal uint64 `json:"disk_total,omitempty"`
	DiskUsed  uint64 `json:"disk_used,omitempty"`

	NvmeTotal uint64  `json:"nvme_total,omitempty"`
	NvmeUsed  uint64  `json:"nvme_used,omitempty"`
	NvmeTempC float64 `json:"nvme_temp_c,omitempty"`

	NetRxRate  float64 `json:"net_rx_rate"`
	NetTxRate  float64 `json:"net_tx_rate"`
	NetRxTotal uint64  `json:"net_rx_total,omitempty"`
	NetTxTotal uint64  `json:"net_tx_total,omitempty"`
}

// TelemetrySampler 保存瞬时采样所需的上一帧计数；不是并发安全的 "只读快照"，
// 因此内部用锁保护，允许 TUI 回退采样器在后台 command 中调用。
type TelemetrySampler struct {
	mu          sync.Mutex
	prevIdle    uint64
	prevTotal   uint64
	prevRx      uint64
	prevTx      uint64
	prevNetAt   time.Time
	initialized bool
}

func NewTelemetrySampler() *TelemetrySampler { return &TelemetrySampler{} }

// Collect 采集一次遥测快照。读不到的项保持零值，不因单项失败整体报错。
func (s *TelemetrySampler) Collect() Telemetry {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	t := Telemetry{Time: now.UnixMilli()}
	t.Hostname, _ = os.Hostname()
	t.Cores = numCPU()
	t.Model = readTrimmed("/proc/device-tree/model", 128)
	t.Kernel = readTrimmed("/proc/sys/kernel/osrelease", 64)

	// /proc/uptime
	if fields := readFields("/proc/uptime"); len(fields) >= 1 {
		t.UptimeSec, _ = strconv.ParseFloat(fields[0], 64)
	}
	// /proc/loadavg
	if fields := readFields("/proc/loadavg"); len(fields) >= 3 {
		t.Load1, _ = strconv.ParseFloat(fields[0], 64)
		t.Load5, _ = strconv.ParseFloat(fields[1], 64)
		t.Load15, _ = strconv.ParseFloat(fields[2], 64)
	}

	// CPU: 用相邻两次采样的 jiffies 差值计算利用率（首帧为 0）
	if idle, total, ok := readCPUTimes(); ok {
		if s.initialized && total > s.prevTotal {
			dt := total - s.prevTotal
			didle := uint64(0)
			if idle > s.prevIdle {
				didle = idle - s.prevIdle
			}
			if dt > 0 {
				pct := 100.0 * (1.0 - float64(didle)/float64(dt))
				if pct < 0 {
					pct = 0
				} else if pct > 100 {
					pct = 100
				}
				t.CPUPercent = pct
			}
		}
		s.prevIdle, s.prevTotal = idle, total
	}

	// 温度：优先取 thermal_zone，范围合理才采用
	if v, ok := readTempThermal(); ok {
		t.TempC = v
	}
	// 内存 / swap
	mem := readMemInfo()
	t.MemTotal = mem["MemTotal"]
	t.MemAvail = mem["MemAvailable"]
	if t.MemAvail == 0 {
		t.MemAvail = mem["MemFree"] + mem["Buffers"] + mem["Cached"] + mem["SReclaimable"]
	}
	if t.MemAvail > t.MemTotal {
		t.MemAvail = t.MemTotal
	}
	t.SwapTotal = mem["SwapTotal"]
	t.SwapFree = mem["SwapFree"]

	// 根分区
	t.DiskTotal, t.DiskUsed = statfsUsage("/")
	// 额外的 NVMe 挂载点（非根）与温度
	t.NvmeTotal, t.NvmeUsed = extraNvmeUsage()
	t.NvmeTempC = readHwmonTemp("nvme")

	// 网络：排除回环和常见虚拟接口，避免重复计数
	rx, tx := readNetCounters()
	if s.initialized && !s.prevNetAt.IsZero() {
		dt := now.Sub(s.prevNetAt).Seconds()
		if dt > 0 {
			if rx >= s.prevRx {
				t.NetRxRate = float64(rx-s.prevRx) / dt
			}
			if tx >= s.prevTx {
				t.NetTxRate = float64(tx-s.prevTx) / dt
			}
		}
	}
	s.prevRx, s.prevTx = rx, tx
	s.prevNetAt = now
	s.initialized = true
	t.NetRxTotal = rx
	t.NetTxTotal = tx
	return t
}

func numCPU() int {
	raw, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return 1
	}
	n := 0
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "processor") {
			n++
		}
	}
	if n == 0 {
		return 1
	}
	return n
}

func readTrimmed(path string, max int) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	out := strings.TrimSpace(strings.TrimRight(string(raw), "\x00"))
	out = strings.ReplaceAll(out, "\x00", "")
	if len(out) > max {
		out = out[:max]
	}
	return strings.TrimSpace(out)
}

func readFields(path string) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return strings.Fields(string(raw))
}

func readCPUTimes() (idle, total uint64, ok bool) {
	raw, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return 0, 0, false
		}
		// user nice system idle iowait irq softirq steal guest guest_nice
		vals := make([]uint64, 0, len(fields)-1)
		for _, f := range fields[1:] {
			v, _ := strconv.ParseUint(f, 10, 64)
			vals = append(vals, v)
		}
		idle = vals[3]
		if len(vals) > 4 {
			idle += vals[4] // iowait 视作空闲
		}
		for _, v := range vals {
			total += v
		}
		// guest/guest_nice 已计入 user/nice，不应重复加；Linux /proc/stat 前 8 列为准。
		if len(vals) > 8 {
			for _, v := range vals[8:] {
				total -= v
			}
		}
		return idle, total, true
	}
	return 0, 0, false
}

func readTempThermal() (float64, bool) {
	paths, _ := filepath.Glob("/sys/class/thermal/thermal_zone*/temp")
	best := 0.0
	found := false
	for _, p := range paths {
		v, ok := readMilliCelsius(p)
		if !ok {
			continue
		}
		if v > 0 && v < 150 {
			if !found || v > best {
				best = v
				found = true
			}
		}
	}
	return best, found
}

func readMilliCelsius(path string) (float64, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
	if err != nil {
		return 0, false
	}
	if n > 1000 {
		n /= 1000
	}
	return n, true
}

func readHwmonTemp(name string) float64 {
	dirs, _ := filepath.Glob("/sys/class/hwmon/hwmon*")
	for _, d := range dirs {
		n := strings.ToLower(readTrimmed(filepath.Join(d, "name"), 64))
		if n == "" || !strings.Contains(n, name) {
			continue
		}
		if v, ok := readMilliCelsius(filepath.Join(d, "temp1_input")); ok && v > 0 && v < 150 {
			return v
		}
	}
	return 0
}

func readMemInfo() map[string]uint64 {
	out := make(map[string]uint64)
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(raw), "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		fields := strings.Fields(parts[1])
		if len(fields) == 0 {
			continue
		}
		v, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		unit := uint64(1024)
		if len(fields) > 1 && strings.EqualFold(fields[1], "kB") {
			unit = 1024
		}
		out[strings.TrimSpace(parts[0])] = v * unit
	}
	return out
}

func statfsUsage(path string) (total, used uint64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0
	}
	bsize := uint64(st.Bsize)
	total = st.Blocks * bsize
	free := st.Bfree * bsize
	if total >= free {
		used = total - free
	}
	return total, used
}

// extraNvmeUsage 在 /proc/mounts 中找独立的 NVMe 挂载（根分区若是 NVMe 不重复统计）。
func extraNvmeUsage() (total, used uint64) {
	f, err := os.Open("/proc/mounts")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		src, mp := fields[0], fields[1]
		if mp == "/" || !strings.Contains(src, "nvme") {
			continue
		}
		t, u := statfsUsage(mp)
		if t > total {
			total, used = t, u
		}
	}
	return total, used
}

func readNetCounters() (rx, tx uint64) {
	raw, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		idx := strings.Index(line, ":")
		if idx <= 0 {
			continue
		}
		iface := strings.TrimSpace(line[:idx])
		if iface == "" || skipNetInterface(iface) {
			continue
		}
		fields := strings.Fields(line[idx+1:])
		if len(fields) < 9 {
			continue
		}
		r, _ := strconv.ParseUint(fields[0], 10, 64)
		t, _ := strconv.ParseUint(fields[8], 10, 64)
		rx += r
		tx += t
	}
	return rx, tx
}

func skipNetInterface(name string) bool {
	if name == "lo" {
		return true
	}
	for _, p := range []string{"docker", "veth", "br-", "virbr", "tun", "tap", "wg", "tailscale", "zt", "dummy"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}
