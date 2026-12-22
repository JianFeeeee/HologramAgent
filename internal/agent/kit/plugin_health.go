package kit

import (
	"log"
	"sync"
	"time"
)

const (
	maxPluginCrashes = 3
	crashWindow      = 5 * time.Minute
	reloadCooldown   = 30 * time.Second
)

type PluginHealthTracker struct {
	mu      sync.Mutex
	records map[string]*PluginHealthRecord
}

type PluginHealthRecord struct {
	CrashCount int
	LastCrash  time.Time
	Unhealthy  bool
	LastReload time.Time
}

func NewPluginHealthTracker() *PluginHealthTracker {
	return &PluginHealthTracker{
		records: make(map[string]*PluginHealthRecord),
	}
}

// RecordCrash 记录一次崩溃，返回 true 表示需要触发重载
func (t *PluginHealthTracker) RecordCrash(plugin string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now()
	r, ok := t.records[plugin]
	if !ok {
		r = &PluginHealthRecord{}
		t.records[plugin] = r
	}

	if now.Sub(r.LastCrash) > crashWindow {
		r.CrashCount = 0
	}

	r.CrashCount++
	r.LastCrash = now

	if r.CrashCount >= maxPluginCrashes {
		r.Unhealthy = true
		log.Printf("[plugin] %s: %d crashes within %v, marking unhealthy", plugin, r.CrashCount, crashWindow)
		return true
	}

	log.Printf("[plugin] %s: crash #%d", plugin, r.CrashCount)
	return false
}

// IsHealthy 检查插件是否健康。
func (t *PluginHealthTracker) IsHealthy(plugin string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	r, ok := t.records[plugin]
	if !ok {
		return true
	}
	if !r.Unhealthy {
		return true
	}
	if time.Since(r.LastCrash) > reloadCooldown {
		r.Unhealthy = false
		r.CrashCount = 0
		log.Printf("[plugin] %s: cooldown passed (%v since last crash), restored to healthy",
			plugin, reloadCooldown)
		return true
	}
	return false
}

// MarkReloaded 标记插件已重载
func (t *PluginHealthTracker) MarkReloaded(plugin string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	r, ok := t.records[plugin]
	if ok {
		r.Unhealthy = false
		r.CrashCount = 0
		r.LastReload = time.Now()
	}
}

// PendingReloads 返回已过冷却期、需要重载的插件列表
func (t *PluginHealthTracker) PendingReloads() []string {
	t.mu.Lock()
	defer t.mu.Unlock()

	var result []string
	now := time.Now()
	for name, r := range t.records {
		if !r.Unhealthy {
			continue
		}
		// 与 IsHealthy 同一锚点（LastCrash）：刚崩完先等冷却，再尝试重载。
		if now.Sub(r.LastCrash) > reloadCooldown {
			result = append(result, name)
		}
	}
	return result
}
