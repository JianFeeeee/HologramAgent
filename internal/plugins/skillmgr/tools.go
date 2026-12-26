package skillmgr

// tools.go —— skill_* 工具定义与薄处理器。
// 全部事实与文件写入在内核 skill 模块；本文件只做参数校验与结果格式化。
// 调用方身份经 sdk.CallerAgent(args) 取得并传给内核虚拟视图（可见性/写门禁由内核判）。

import (
	"fmt"
	"strings"

	"github.com/JianFeeeee/HologramAgent/internal/sdk"
)

const tp = "skill_"

// errSkillServiceUnavailable 表示 skill 内核服务未装配（独立/裁剪版）。
// 响亮报错而不是静默降级：没有服务还声称"已加载/已创建"是最坏的形态。
var errSkillServiceUnavailable = fmt.Errorf("skill service is not available (kernel skill module not wired)")

// registerTools 注册 LLM 可调用的 skill 管理工具。
func (p *Plugin) registerTools() {
	p.registerList()
	p.registerInfo()
	p.registerLoad()
	p.registerUnload()
	p.registerEnable()
	p.registerDisable()
	p.registerCreate()
	p.registerExport()
	p.registerInstall()
}

func (p *Plugin) registerList() {
	p.sdk.RegisterTool(tp+"list", sdk.ToolDef{
		Name:        tp + "list",
		Description: "列出所有已加载的原生技能（native skill）：名称、版本、启用状态、描述。",
		Parameters: map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{},
		},
	}, func(args map[string]interface{}) (interface{}, error) {
		api, err := p.skillAPI()
		if err != nil {
			return nil, err
		}
		entries := api.List(sdk.CallerAgent(args))
		if len(entries) == 0 {
			return "当前没有已加载的原生技能。", nil
		}
		var b strings.Builder
		fmt.Fprintf(&b, "原生技能 (%d):\n", len(entries))
		for _, e := range entries {
			state := "启用"
			if !e.Enabled {
				state = "禁用"
			}
			fmt.Fprintf(&b, "  %s v%s [%s] - %s\n", e.Name, e.Version, state, e.Description)
		}
		return b.String(), nil
	})
}

func (p *Plugin) registerInfo() {
	p.sdk.RegisterTool(tp+"info", sdk.ToolDef{
		Name:        tp + "info",
		Description: "查看指定技能的详细信息与 SKILL.md 全文。执行技能前必读：按文档指示操作。",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name": map[string]interface{}{"type": "string", "description": "技能名称"},
				"section": map[string]interface{}{
					"type": "string",
					"description": "可选。只返回某个章节。不传则返回「目录 + 全文概要」，" +
						"长文档应先用目录定位再按需读章节，避免一次吞掉上万 token。" +
						"可用章节标题的任一段（不区分大小写，支持子串匹配）。",
				},
			},
			"required": []string{"name"},
		},
	}, func(args map[string]interface{}) (interface{}, error) {
		api, err := p.skillAPI()
		if err != nil {
			return nil, err
		}
		name, _ := args["name"].(string)
		doc, ok := api.Get(sdk.CallerAgent(args), name)
		if !ok {
			return nil, fmt.Errorf("skill %q not loaded; use skill_list to view available skills", name)
		}
		state := "启用"
		if !doc.Enabled {
			state = "禁用"
		}
		var b strings.Builder
		fmt.Fprintf(&b, "名称: %s\n版本: %s\n状态: %s\n路径: %s\n描述: %s\n",
			doc.Name, doc.Version, state, doc.Path, doc.Description)

		raw := doc.Raw
		sections := parseSections(raw)

		// 带 section：只返回匹配的章节（这是长文档按需读的入口）。
		if want, _ := args["section"].(string); strings.TrimSpace(want) != "" {
			start, end, idx, ok := resolveSection(raw, sections, want)
			if !ok {
				var b2 strings.Builder
				b2.WriteString("没有匹配的章节。可用的章节：\n")
				b2.WriteString(renderTOC(sections, 3))
				return nil, fmt.Errorf("skill %q 没有匹配 %q 的章节\n%s",
					name, want, b2.String())
			}
			lines := strings.Split(raw, "\n")
			body := strings.Join(lines[start:end], "\n")
			fmt.Fprintf(&b, "\n--- %s（第 %d-%d 行）---\n%s\n", sections[idx].Title, start+1, end, body)
			return b.String(), nil
		}

		if len(doc.Tools) > 0 {
			b.WriteString("文档中声明的操作步骤:\n")
			for _, td := range doc.Tools {
				fmt.Fprintf(&b, "  - %s: %s\n", td.Name, td.Description)
			}
		}

		// 短文档（<= shortSkillLines）直接给全文：加一层目录只是噪音。
		lines := strings.Split(raw, "\n")
		if len(lines) <= shortSkillLines {
			fmt.Fprintf(&b, "\n--- SKILL.md ---\n%s", raw)
			return b.String(), nil
		}

		// 长文档：先给目录 + 前若干行，模型据此决定读哪一节。
		fmt.Fprintf(&b, "\n--- 目录（本文 %d 行，请用 section 参数按需读取）---\n", len(lines))
		b.WriteString(renderTOC(sections, 3))
		fmt.Fprintf(&b, "\n--- 开头 %d 行 ---\n%s\n", tocHeadLines,
			strings.Join(lines[:minInt(tocHeadLines, len(lines))], "\n"))
		return b.String(), nil
	})
}

func (p *Plugin) registerLoad() {
	p.sdk.RegisterTool(tp+"load", sdk.ToolDef{
		Name:        tp + "load",
		Description: "从 skills 目录热加载指定技能（目录名或单 .md 文件名），加载后立即可用。skill_create 填充完内容后调用此工具生效。",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name": map[string]interface{}{"type": "string", "description": "skills 目录下的条目名（不含路径）"},
			},
			"required": []string{"name"},
		},
	}, func(args map[string]interface{}) (interface{}, error) {
		api, err := p.skillAPI()
		if err != nil {
			return nil, err
		}
		name, _ := args["name"].(string)
		info, err := api.Reload(sdk.CallerAgent(args), name)
		if err != nil {
			return nil, err
		}
		return fmt.Sprintf("已加载技能 %s v%s", info.Name, info.Version), nil
	})
}

func (p *Plugin) registerUnload() {
	name := tp + "unload"
	p.sdk.RegisterTool(name, sdk.ToolDef{
		Name:        name,
		Description: "卸载指定技能（仅从内存移除；磁盘文件保留。需删除文件用参数 delete_files）。",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name":         map[string]interface{}{"type": "string", "description": "技能名称"},
				"delete_files": map[string]interface{}{"type": "boolean", "description": "是否同时删除磁盘文件（默认 false）"},
			},
			"required": []string{"name"},
		},
	}, func(args map[string]interface{}) (interface{}, error) {
		api, err := p.skillAPI()
		if err != nil {
			return nil, err
		}
		skillName, _ := args["name"].(string)
		delFiles, _ := args["delete_files"].(bool)
		info, err := api.Unload(sdk.CallerAgent(args), skillName, delFiles)
		if err != nil {
			return nil, err
		}
		msg := fmt.Sprintf("已卸载技能 %s（内存）", info.Name)
		if delFiles {
			msg += "，磁盘文件已删除"
		}
		return msg, nil
	})
}

func (p *Plugin) registerEnable() { p.registerSetEnabled(true) }
func (p *Plugin) registerDisable() {
	p.registerSetEnabled(false)
}

func (p *Plugin) registerSetEnabled(v bool) {
	action := "disable"
	word := "禁用"
	if v {
		action = "enable"
		word = "启用"
	}
	name := tp + action
	desc := word + "指定技能。禁用后 agent 不再使用该技能（保留在列表中标记为禁用）。"
	p.sdk.RegisterTool(name, sdk.ToolDef{
		Name:        name,
		Description: desc,
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name": map[string]interface{}{"type": "string", "description": "技能名称"},
			},
			"required": []string{"name"},
		},
	}, func(args map[string]interface{}) (interface{}, error) {
		api, err := p.skillAPI()
		if err != nil {
			return nil, err
		}
		skillName, _ := args["name"].(string)
		if err := api.SetEnabled(sdk.CallerAgent(args), skillName, v); err != nil {
			return nil, err
		}
		return fmt.Sprintf("已%s技能 %s", word, skillName), nil
	})
}

func (p *Plugin) registerCreate() {
	name := tp + "create"
	p.sdk.RegisterTool(name, sdk.ToolDef{
		Name:        name,
		Description: "创建新技能骨架：生成标准 SKILL.md 模板写入 skills/<name>/。创建后在 content 参数填入完整文档内容并再次调用以落盘生效（两步式），或直接传 content 一步完成。",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name":        map[string]interface{}{"type": "string", "description": "技能名（小写字母/数字/连字符，如 weather-notify）"},
				"description": map[string]interface{}{"type": "string", "description": "一句话描述技能用途（模板模式的 frontmatter description）"},
				"content":     map[string]interface{}{"type": "string", "description": "可选。完整 SKILL.md 内容；提供时直接校验并写入，否则生成骨架模板"},
				"scripts":     map[string]interface{}{"type": "boolean", "description": "模板模式是否创建 scripts/ 目录占位（默认 true）"},
			},
			"required": []string{"name"},
		},
	}, func(args map[string]interface{}) (interface{}, error) {
		api, err := p.skillAPI()
		if err != nil {
			return nil, err
		}
		req := sdk.SkillCreateReq{
			Name:        strArg(args, "name"),
			Description: strArg(args, "description"),
			Content:     strArg(args, "content"),
			Scripts:     true,
		}
		if ws, ok := args["scripts"].(bool); ok {
			req.Scripts = ws
		}
		res, err := api.Create(sdk.CallerAgent(args), req)
		if err != nil {
			return nil, err
		}
		if !res.Template {
			return fmt.Sprintf("技能 %s 已写入并加载生效（v%s）。用 skill_info 可查看全文。", res.Info.Name, res.Info.Version), nil
		}
		return fmt.Sprintf(
			"骨架已生成: %s\n下一步：读取该文件，按实际用途补全正文与操作步骤（## 步骤小节会被解析为技能动作说明），\n然后调用 skill_create 并传入完整 content 覆盖写入，最后自动加载生效。",
			res.Path), nil
	})
}

func (p *Plugin) registerExport() {
	p.sdk.RegisterTool(tp+"export", sdk.ToolDef{
		Name:        tp + "export",
		Description: "导出指定技能为 .skm 分发包（tar.gz 格式），输出到 output 路径或默认 data/exports/ 下。",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name":   map[string]interface{}{"type": "string", "description": "技能名称"},
				"output": map[string]interface{}{"type": "string", "description": "输出 .skm 文件完整路径（可选，默认 data/exports/<name>.skm）"},
			},
			"required": []string{"name"},
		},
	}, func(args map[string]interface{}) (interface{}, error) {
		api, err := p.skillAPI()
		if err != nil {
			return nil, err
		}
		name := strArg(args, "name")
		output := strArg(args, "output")
		res, err := api.Export(sdk.CallerAgent(args), name, output)
		if err != nil {
			return nil, err
		}
		return fmt.Sprintf("已导出 %d 个文件到 %s", res.Files, res.Path), nil
	})
}

func (p *Plugin) registerInstall() {
	p.sdk.RegisterTool(tp+"install", sdk.ToolDef{
		Name:        tp + "install",
		Description: "安装技能包：支持 .skm 包路径或 local:<skills目录路径> 本地目录。同名技能已存在时传 overwrite=true 原地覆盖（保留无持久配置，直接替换文件）。安装后立即加载生效。",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"source":    map[string]interface{}{"type": "string", "description": "安装来源：<path>.skm 或 local:<dir>"},
				"overwrite": map[string]interface{}{"type": "boolean", "description": "同名技能存在时覆盖更新（默认 false）"},
			},
			"required": []string{"source"},
		},
	}, func(args map[string]interface{}) (interface{}, error) {
		api, err := p.skillAPI()
		if err != nil {
			return nil, err
		}
		source := strings.TrimSpace(strArg(args, "source"))
		overwrite, _ := args["overwrite"].(bool)
		res, err := api.Install(sdk.CallerAgent(args), source, overwrite)
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(source, "local:") {
			return fmt.Sprintf("已从本地目录安装技能 %s v%s", res.Info.Name, res.Info.Version), nil
		}
		return fmt.Sprintf("已安装 %d 个文件，技能 %s v%s 生效", res.Files, res.Info.Name, res.Info.Version), nil
	})
}

func strArg(args map[string]interface{}, key string) string {
	if args == nil {
		return ""
	}
	v, _ := args[key].(string)
	return v
}
