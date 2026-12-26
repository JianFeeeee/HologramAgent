package registry

// grantarg.go —— `admin_child` arg 里**授权七档**的**唯一**读写点。
// # 七个键（两组三档 + 输出白名单）
//	插件组   allowed_plugins / add_plugins / deny_plugins
//	工具组   allowed_tools   / add_tools   / deny_tools
//	输出     allowed_outputs
// # 为什么必须集中在这里
// 三种创建路径（驻留子 / rt / 插件类型）各自手抄这几个键，各抄一份就各漏一份。
// 于是 `add_tools:["cmd_*"]` 在记录表里恒为空，渲染与判定都看不到它。
// 现在：解析一处（`ParseGrantArg`）、回写一处（`WriteTo`）。新增一档只改本文件，
// 三种创建路径自动跟上 —— "漏抄一个键"在结构上不再可能。
// # 为什么值允许逗号串**与**数组两种形态
// 模型写 `allowed_tools: "cmd_run,read_*"` 与 `allowed_tools: ["cmd_run"]`
// 都自然；而落盘与 `toAdminArg` 回写用的是逗号串（历史格式）。
// 两种都认，避免"模型换个写法就静默失效"。

import (
	"fmt"
	"sort"
	"strings"
)

// 授权七档的 arg 键名（**唯一**字面量来源）。
const (
	ArgAllowedPlugins = "allowed_plugins"
	ArgAddPlugins     = "add_plugins"
	ArgDenyPlugins    = "deny_plugins"
	ArgAllowedTools   = "allowed_tools"
	ArgAddTools       = "add_tools"
	ArgDenyTools      = "deny_tools"
	ArgAllowedOutputs = "allowed_outputs"
	ArgAllowedSkills  = "allowed_skills"
	ArgAddSkills      = "add_skills"
	ArgDenySkills     = "deny_skills"
)

// GrantArg 是 `admin_child` arg 里的授权声明（规范化后的形态）。
// 零值合法：七档全空 = 父不给额外限制（存量 fail-open 契约）。
type GrantArg struct {
	AllowedPlugins []string
	AddPlugins     []string
	DenyPlugins    []string

	AllowedTools []string
	AddTools     []string
	DenyTools    []string

	AllowedOutputs []string

	// skill 三档（全局 skill 选择：allowed/add 为全局池白名单+追加，deny 对所有非 kernel 生效）。
	AllowedSkills []string
	AddSkills     []string
	DenySkills    []string
}

// ParseGrantArg 从 arg 读出七档（缺键 = nil，不裁剪）。
// ★ 这是**唯一**解析点：三种创建路径都调它，不各自手抄键名。
func ParseGrantArg(arg map[string]interface{}) GrantArg {
	return GrantArg{
		AllowedPlugins: splitArgList(arg, ArgAllowedPlugins),
		AddPlugins:     splitArgList(arg, ArgAddPlugins),
		DenyPlugins:    splitArgList(arg, ArgDenyPlugins),
		AllowedTools:   splitArgList(arg, ArgAllowedTools),
		AddTools:       splitArgList(arg, ArgAddTools),
		DenyTools:      splitArgList(arg, ArgDenyTools),
		AllowedOutputs: splitArgList(arg, ArgAllowedOutputs),
		AllowedSkills:  splitArgList(arg, ArgAllowedSkills),
		AddSkills:      splitArgList(arg, ArgAddSkills),
		DenySkills:     splitArgList(arg, ArgDenySkills),
	}
}

// WriteTo 把七档写回 arg（**空档不写**，保持落盘紧凑且"缺键 = 不裁剪"）。
// ★ 这是**唯一**回写点：持久化与软重启共用同一份创建参数，
// 三种路径都用它，避免"落盘丢了一档 ⇒ 重启后收窄消失"。
func (g GrantArg) WriteTo(arg map[string]interface{}) {
	if arg == nil {
		return
	}
	put := func(key string, v []string) {
		if len(v) > 0 {
			arg[key] = strings.Join(v, ",")
		}
	}
	put(ArgAllowedPlugins, g.AllowedPlugins)
	put(ArgAddPlugins, g.AddPlugins)
	put(ArgDenyPlugins, g.DenyPlugins)
	put(ArgAllowedTools, g.AllowedTools)
	put(ArgAddTools, g.AddTools)
	put(ArgDenyTools, g.DenyTools)
	put(ArgAllowedOutputs, g.AllowedOutputs)
	put(ArgAllowedSkills, g.AllowedSkills)
	put(ArgAddSkills, g.AddSkills)
	put(ArgDenySkills, g.DenySkills)
}

// IsZero 报告七档是否全空（调用方可据此跳过写 arg）。
func (g GrantArg) IsZero() bool {
	return len(g.AllowedPlugins) == 0 && len(g.AddPlugins) == 0 && len(g.DenyPlugins) == 0 &&
		len(g.AllowedTools) == 0 && len(g.AddTools) == 0 && len(g.DenyTools) == 0 &&
		len(g.AllowedOutputs) == 0 && len(g.AllowedSkills) == 0 &&
		len(g.AddSkills) == 0 && len(g.DenySkills) == 0
}

// ValidationError 报告七档里的通配用法问题（如中间 `*`）。
// ★ 为什么只在声明侧校验：授权规则必须**一眼可判**（与 security.matchTool
// 同一约定：只支持尾部 `*`）。中间的 `*` 会让规则难以推理，而声明侧是
// 唯一能给出可执行提示的地方（运行期只说"被拒"查不出是规则写错了）。
func (g GrantArg) ValidationError() error {
	check := func(tier string, pats []string) error {
		for _, p := range pats {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			// 去掉尾部一个 `*` 后仍含 `*` ⇒ 中间还有通配。
			if strings.Contains(strings.TrimSuffix(p, "*"), "*") {
				return fmt.Errorf("授权档 %s 的模式 %q 含中间 `*`：只支持**尾部**前缀通配（如 cmd_*）", tier, p)
			}
		}
		return nil
	}
	for _, t := range []struct {
		name string
		pats []string
	}{
		{ArgAllowedPlugins, g.AllowedPlugins},
		{ArgAddPlugins, g.AddPlugins},
		{ArgDenyPlugins, g.DenyPlugins},
		{ArgAllowedTools, g.AllowedTools},
		{ArgAddTools, g.AddTools},
		{ArgDenyTools, g.DenyTools},
		{ArgAllowedOutputs, g.AllowedOutputs},
		{ArgAllowedSkills, g.AllowedSkills},
		{ArgAddSkills, g.AddSkills},
		{ArgDenySkills, g.DenySkills},
	} {
		if err := check(t.name, t.pats); err != nil {
			return err
		}
	}
	return nil
}

// sortedKeys 仅为诊断/日志提供稳定输出（不参与判定）。
func (g GrantArg) sortedKeys() []string {
	out := make([]string, 0, 7)
	add := func(key string, v []string) {
		if len(v) > 0 {
			out = append(out, key)
		}
	}
	add(ArgAllowedPlugins, g.AllowedPlugins)
	add(ArgAddPlugins, g.AddPlugins)
	add(ArgDenyPlugins, g.DenyPlugins)
	add(ArgAllowedTools, g.AllowedTools)
	add(ArgAddTools, g.AddTools)
	add(ArgDenyTools, g.DenyTools)
	add(ArgAllowedOutputs, g.AllowedOutputs)
	add(ArgAllowedSkills, g.AllowedSkills)
	add(ArgAddSkills, g.AddSkills)
	add(ArgDenySkills, g.DenySkills)
	sort.Strings(out)
	return out
}

// splitArgList 读一个"列表形态或逗号串"的参数。
// 支持三种输入（模型与落盘各用一种，都必须认）：
//
//	[]string            落盘/内部
//	[]interface{}       模型给的 JSON 数组
//	"a,b,c"             模型给的逗号串（历史形态）
func splitArgList(arg map[string]interface{}, key string) []string {
	if arg == nil {
		return nil
	}
	raw, ok := arg[key]
	if !ok {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		return normalizeList(v)
	case []interface{}:
		out := make([]string, 0, len(v))
		for _, item := range v {
			s, _ := item.(string)
			out = append(out, s)
		}
		return normalizeList(out)
	case string:
		return splitCommaList(v)
	}
	return nil
}

// normalizeList 去空白、丢空串（不改顺序）。
func normalizeList(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// splitCommaList 把逗号串拆成列表。
func splitCommaList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return normalizeList(strings.Split(s, ","))
}
