package skill

// builtin_names.go —— 内嵌 kernel skill 的名字/正文清单（供事实表分类与兜底登记）。

import "io/fs"

// builtinSkillNames 返回内嵌 kernel skill 的名字集合（目录名）。
func builtinSkillNames() map[string]bool {
	out := map[string]bool{}
	entries, err := builtinSkills.ReadDir(builtinSkillDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() {
			out[e.Name()] = true
		}
	}
	return out
}

// embeddedBuiltinSkills 返回内嵌 kernel skill 的 名字 → SKILL.md 正文。
func embeddedBuiltinSkills() map[string]string {
	out := map[string]string{}
	entries, err := builtinSkills.ReadDir(builtinSkillDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		data, err := fs.ReadFile(builtinSkills, builtinSkillDir+"/"+name+"/"+skillFileName)
		if err != nil {
			continue
		}
		out[name] = string(data)
	}
	return out
}
