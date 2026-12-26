package config

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// ConfigWarningReport 是内核汇总给 UI/CLI 的配置警告项。
type ConfigWarningReport struct {
	Key      string                    `json:"key"`
	Scope    string                    `json:"scope,omitempty"`
	LocalKey string                    `json:"local_key,omitempty"`
	Level    pubsdk.ConfigWarningLevel `json:"level"`
	Message  string                    `json:"message,omitempty"`
}

// splitConfigKey 把全限定键拆成作用域与局部键。
func splitConfigKey(key string) (scope, localKey string) {
	if strings.HasPrefix(key, "plugin.") {
		rest := strings.TrimPrefix(key, "plugin.")
		if i := strings.Index(rest, "."); i > 0 {
			return rest[:i], rest[i+1:]
		}
		return rest, ""
	}
	return "core", key
}

// RegisterWarning 注册/取消某条配置的警告 handler（key 为全限定键）。
// handler 传 nil 表示取消。
func (r *ConfigRegistry) RegisterWarning(key string, handler pubsdk.ConfigWarningHandler) {
	if r == nil {
		return
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.warnings == nil {
		r.warnings = map[string]pubsdk.ConfigWarningHandler{}
	}
	if handler == nil {
		delete(r.warnings, key)
		return
	}
	r.warnings[key] = handler
}

// registerWarningLocked 是已持锁路径用的登记入口。
func (r *ConfigRegistry) registerWarningLocked(key string, handler pubsdk.ConfigWarningHandler) {
	if handler == nil {
		return
	}
	if r.warnings == nil {
		r.warnings = map[string]pubsdk.ConfigWarningHandler{}
	}
	r.warnings[key] = handler
}

// normalizeWarningLevel 归一化 handler 返回的 level；空值按 OK 处理。
func normalizeWarningLevel(raw string) (pubsdk.ConfigWarningLevel, bool) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "", "OK":
		return pubsdk.ConfigWarningOK, true
	case "WARN", "WARNING":
		return pubsdk.ConfigWarningWarn, true
	case "ERROR", "ERR":
		return pubsdk.ConfigWarningError, true
	default:
		return pubsdk.ConfigWarningOK, false
	}
}

// evalWarningHandler 调用单个 handler，并将 panic/未知 level 转成可见的 WARN。
func evalWarningHandler(key string, h pubsdk.ConfigWarningHandler, req pubsdk.ConfigWarningRequest) (rep ConfigWarningReport) {
	rep = ConfigWarningReport{Key: key, Scope: req.Scope, LocalKey: req.LocalKey, Level: pubsdk.ConfigWarningOK}
	defer func() {
		if p := recover(); p != nil {
			rep.Level = pubsdk.ConfigWarningWarn
			rep.Message = fmt.Sprintf("配置警告处理器异常: %v", p)
		}
	}()
	res := h(req)
	lv, ok := normalizeWarningLevel(string(res.Level))
	if !ok {
		rep.Level = pubsdk.ConfigWarningWarn
		msg := strings.TrimSpace(res.Message)
		if msg == "" {
			msg = fmt.Sprintf("配置警告处理器返回未知级别 %q", res.Level)
		}
		rep.Message = msg
		return rep
	}
	rep.Level = lv
	if lv == pubsdk.ConfigWarningOK {
		rep.Message = ""
	} else {
		rep.Message = strings.TrimSpace(res.Message)
	}
	return rep
}

// currentValueLocked 读取当前值（已持 RLock）；不存在时回退到 ConfigDef.Default。
func (r *ConfigRegistry) currentValueLocked(key string) string {
	var val string
	var err error
	if strings.HasPrefix(key, "plugin.") {
		scope, local := splitConfigKey(key)
		if scope != "" && local != "" {
			table := r.pluginTableName(scope)
			err = r.db.QueryRow(fmt.Sprintf(`SELECT value FROM %s WHERE key = ?`, table), local).Scan(&val)
			if err == nil {
				if plain, oerr := r.openFromStorage(key, val); oerr == nil {
					return plain
				} else {
					return ""
				}
			}
		}
	} else {
		err = r.db.QueryRow(`SELECT value FROM config WHERE key = ?`, key).Scan(&val)
		if err == nil {
			if plain, oerr := r.openFromStorage(key, val); oerr == nil {
				return plain
			} else {
				return ""
			}
		}
	}
	if def := r.defs[key]; def != nil {
		return def.Default
	}
	return ""
}

// scopeValuesLocked 收集作用域内全部配置值（已持 RLock，敏感项按明文读取）。
func (r *ConfigRegistry) scopeValuesLocked(scope string) map[string]string {
	out := map[string]string{}
	if scope == "" {
		return out
	}
	if scope == "core" {
		rows, err := r.db.Query(`SELECT key, value FROM config`)
		if err != nil {
			return out
		}
		defer rows.Close()
		for rows.Next() {
			var k, val string
			if rows.Scan(&k, &val) != nil {
				continue
			}
			if plain, oerr := r.openFromStorage(k, val); oerr == nil {
				out[k] = plain
			} else {
				out[k] = val
			}
		}
		return out
	}
	table := r.pluginTableName(scope)
	rows, err := r.db.Query(fmt.Sprintf(`SELECT key, value FROM %s`, table))
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, val string
		if rows.Scan(&k, &val) != nil {
			continue
		}
		if plain, oerr := r.openFromStorage("plugin."+scope+"."+k, val); oerr == nil {
			out[k] = plain
		} else {
			out[k] = val
		}
	}
	return out
}

// buildWarningRequestLocked 组装一次 handler 请求（已持 RLock）。
func (r *ConfigRegistry) buildWarningRequestLocked(key string, proposed *string, previous string, changed bool) pubsdk.ConfigWarningRequest {
	scope, local := splitConfigKey(key)
	val := ""
	if proposed != nil {
		val = *proposed
	} else {
		val = r.currentValueLocked(key)
	}
	vals := r.scopeValuesLocked(scope)
	if scope != "core" && local != "" {
		vals[local] = val
	}
	if scope == "core" && proposed != nil {
		vals[key] = val
	}
	return pubsdk.ConfigWarningRequest{
		Key:      key,
		Scope:    scope,
		LocalKey: local,
		Value:    val,
		Previous: previous,
		Changed:  changed,
		Values:   vals,
	}
}

// EvaluateConfigWarning 以显式拟保存值评估单条配置的警告（保存前用）。
// 无注册 handler 返回 nil；handler 返回 OK 也会返回报告（Level=OK）。
func (r *ConfigRegistry) EvaluateConfigWarning(key, value, previous string, changed bool) *ConfigWarningReport {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	h := r.warnings[key]
	if h == nil {
		r.mu.RUnlock()
		return nil
	}
	req := r.buildWarningRequestLocked(key, &value, previous, changed)
	r.mu.RUnlock()
	rep := evalWarningHandler(key, h, req)
	return &rep
}

// ConfigWarnings 评估 prefix 下所有已注册警告项（prefix 为空表示全部），
// 只返回 WARN/ERROR 项，按 key 排序。
func (r *ConfigRegistry) ConfigWarnings(prefix string) []ConfigWarningReport {
	if r == nil {
		return nil
	}
	type item struct {
		key string
		h   pubsdk.ConfigWarningHandler
		req pubsdk.ConfigWarningRequest
	}
	r.mu.RLock()
	items := make([]item, 0, len(r.warnings))
	for key, h := range r.warnings {
		if prefix != "" && !strings.HasPrefix(key, prefix) {
			continue
		}
		items = append(items, item{key: key, h: h, req: r.buildWarningRequestLocked(key, nil, "", false)})
	}
	r.mu.RUnlock()
	out := make([]ConfigWarningReport, 0, len(items))
	for _, it := range items {
		rep := evalWarningHandler(it.key, it.h, it.req)
		if rep.Level == pubsdk.ConfigWarningOK {
			continue
		}
		out = append(out, rep)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// registerCoreSourceWarningsLocked 为某个 LLM 源登记内置配置警告（调用方已持锁）。
func (r *ConfigRegistry) registerCoreSourceWarningsLocked(name string) {
	if name == "" {
		return
	}
	key := "core.llm.sources." + name + ".context_window"
	if _, exists := r.warnings[key]; exists {
		return
	}
	r.registerWarningLocked(key, func(req pubsdk.ConfigWarningRequest) pubsdk.ConfigWarning {
		raw := strings.TrimSpace(req.Value)
		if raw == "" {
			return pubsdk.ConfigWarning{
				Level: pubsdk.ConfigWarningWarn,
				Message: "context_window 留空会按模型名推断；无法推断时回退为 32768 token，" +
					"长上下文任务可能因超页而终止。请填写模型的真实窗口（如 600000）",
			}
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return pubsdk.ConfigWarning{
				Level:   pubsdk.ConfigWarningError,
				Message: "context_window 必须是正整数（token 数）；留空会回退推断值 32768",
			}
		}
		if n < 1024 {
			return pubsdk.ConfigWarning{
				Level:   pubsdk.ConfigWarningWarn,
				Message: fmt.Sprintf("context_window=%d 极小，模型上下文几乎立即耗尽；请确认单位是 token", n),
			}
		}
		return pubsdk.ConfigWarning{Level: pubsdk.ConfigWarningOK}
	})
}
