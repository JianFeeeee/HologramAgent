package skill

// registry.go —— skill **真实事实**的唯一持有者（内核模块 internal/kernelmod/skill 使用）。
//
// 职责：
//   1. 事实表：三类来源（kernel / plugin / global）的 skill 元信息与正文；
//   2. 文件写入（用户要求"文件写入也是内核做"）：
//      create / install / unload(delete_files) / export / 内置 skill 落盘 / 状态持久化；
//   3. 插件生命周期 hooks：RegisterPluginSkill / RemoveOwner（由 plghost 在插件加载/卸载点调）。
//
// 不负责：按实例裁剪可见性、写权限判定 —— 那是 device 的 SkillView（虚拟面）的事。
// 本文件不 import device / agent，方向是 device → skill。

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/plugin"
)

const (
	// SkillFileName 与 skill.json 是原生 skill 的两个入口文件（与旧 skillmgr 口径一致）。
	SkillFileName = "SKILL.md"
	// MetaFileName 可选元数据文件（覆盖 frontmatter 字段）。
	MetaFileName = "skill.json"
	// PackExt 导出包扩展名。
	PackExt = ".skm"
	// stateFileName 是启停状态落盘文件名（相对 dataDir）。
	stateFileName = "skill_state.json"
	stateVersion  = 1
)

type entry struct {
	info  kernelapi.SkillInfo
	raw   string
	tools []kernelapi.SkillToolInfo
}

// Registry 实现 kernelapi.SkillRegistry。
type Registry struct {
	mu      sync.RWMutex
	dataDir string
	dir     string // <data>/skills
	entries map[string]*entry
	// disabled 是持久化的启停名单（name -> disabled）。true 表示禁用。
	disabled map[string]bool
	// kernelNames 是内核内嵌 skill 名集合（扫描时分类用）。
	kernelNames map[string]bool
	stateFile   string
}

var _ kernelapi.SkillRegistry = (*Registry)(nil)

// New 构造 Registry：落盘内置 skill → 读状态 → 扫描全局池。
func New(dataDir string) (*Registry, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, fmt.Errorf("skill: dataDir is empty")
	}
	dir := filepath.Join(dataDir, "skills")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("skill: create skills dir %s: %w", dir, err)
	}
	r := &Registry{
		dataDir:     dataDir,
		dir:         dir,
		entries:     map[string]*entry{},
		disabled:    map[string]bool{},
		kernelNames: builtinSkillNames(),
		stateFile:   filepath.Join(dataDir, stateFileName),
	}
	r.loadState()
	materializeBuiltinSkills(dir)
	if _, err := r.ScanGlobal(); err != nil {
		return nil, err
	}
	return r, nil
}

// ───────────────────────── 状态持久化 ─────────────────────────

type persistedState struct {
	Version  int      `json:"version"`
	Disabled []string `json:"disabled,omitempty"`
}

func (r *Registry) loadState() {
	raw, err := os.ReadFile(r.stateFile)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("[skill] read state %s: %v", r.stateFile, err)
		}
		return
	}
	var st persistedState
	if err := json.Unmarshal(raw, &st); err != nil {
		log.Printf("[skill] state %s corrupted: %v (running with no disabled entries)", r.stateFile, err)
		return
	}
	if st.Version != stateVersion {
		log.Printf("[skill] state version %d != %d (ignored)", st.Version, stateVersion)
		return
	}
	for _, n := range st.Disabled {
		if n = strings.TrimSpace(n); n != "" {
			r.disabled[n] = true
		}
	}
}

// persistStateLocked 落盘启停名单（原子提交）。错误只记日志：内存已生效。
func (r *Registry) persistStateLocked() {
	names := make([]string, 0, len(r.disabled))
	for n, dis := range r.disabled {
		if dis {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	buf, err := json.MarshalIndent(persistedState{Version: stateVersion, Disabled: names}, "", "  ")
	if err != nil {
		log.Printf("[skill] marshal state: %v", err)
		return
	}
	tmp := r.stateFile + ".tmp"
	if err := os.WriteFile(tmp, buf, 0o600); err != nil {
		log.Printf("[skill] write state tmp: %v", err)
		return
	}
	if err := os.Rename(tmp, r.stateFile); err != nil {
		log.Printf("[skill] rename state: %v", err)
	}
}

// ───────────────────────── 解析 ─────────────────────────

func convertTools(tds []plugin.ToolDef) []kernelapi.SkillToolInfo {
	out := make([]kernelapi.SkillToolInfo, 0, len(tds))
	for _, td := range tds {
		out = append(out, kernelapi.SkillToolInfo{Name: td.Name, Description: td.Description})
	}
	return out
}

func entryFromPlugin(name, path string, sk *plugin.SKILLPlugin) *entry {
	if name == "" {
		name = sk.Name()
	}
	return &entry{
		info: kernelapi.SkillInfo{
			Name:        name,
			Version:     sk.Version(),
			Description: sk.Description(),
			Author:      extractAuthor(sk.RawContent()),
			Path:        path,
		},
		raw:   sk.RawContent(),
		tools: convertTools(sk.Tools()),
	}
}

func extractAuthor(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(t), "author:") {
			v := strings.TrimSpace(t[len("author:"):])
			return strings.Trim(v, "\"'")
		}
	}
	return ""
}

func loadEntryFromPath(path string) (*entry, error) {
	sk, err := plugin.LoadSKILL(path)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(sk.RawContent()) == "" && sk.Description() == "" {
		// skill.json-only 条目也允许（LoadSKILL 会从 meta 填字段）
		if sk.Name() == "" {
			return nil, fmt.Errorf("empty skill at %s", path)
		}
	}
	ent := entryFromPlugin(sk.Name(), path, sk)
	if ent.info.Name == "" || ent.info.Name == "." {
		return nil, fmt.Errorf("skill at %s has empty name", path)
	}
	return ent, nil
}

func parseDecl(decl kernelapi.SkillDecl) (*entry, error) {
	switch {
	case strings.TrimSpace(decl.Content) != "":
		name := strings.TrimSpace(decl.Name)
		sk := plugin.ParseSKILLContent(name, decl.Content)
		if sk.Name() == "" || sk.Name() == "." {
			return nil, fmt.Errorf("skill declaration has empty name")
		}
		ent := entryFromPlugin(sk.Name(), "", sk)
		return ent, nil
	case strings.TrimSpace(decl.Path) != "":
		ent, err := loadEntryFromPath(decl.Path)
		if err != nil {
			return nil, err
		}
		if n := strings.TrimSpace(decl.Name); n != "" {
			ent.info.Name = n
		}
		return ent, nil
	default:
		return nil, fmt.Errorf("skill declaration has neither content nor path")
	}
}

func validSkillName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return fmt.Errorf("invalid skill name %q", name)
	}
	if strings.ContainsAny(name, "/\\") {
		return fmt.Errorf("invalid skill name %q (contains path separator)", name)
	}
	return nil
}

// ───────────────────────── 扫描（全局池 + 内核内置） ─────────────────────────

func (r *Registry) isKernelName(name string) bool {
	return r != nil && r.kernelNames[name]
}

// ScanGlobal 重扫 <data>/skills/：按来源分类登记（kernel 内置 / global 用户池）。
// 插件类条目不受扫描影响（生命周期归插件）。
func (r *Registry) ScanGlobal() (int, error) {
	if r == nil {
		return 0, fmt.Errorf("skill: registry is nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.scanGlobalLocked(), nil
}

func (r *Registry) scanGlobalLocked() int {
	found := map[string]*entry{}
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("[skill] scan %s: %v", r.dir, err)
		}
	} else {
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" {
				continue
			}
			path := filepath.Join(r.dir, name)
			if !isNativeSkillPath(path) {
				continue
			}
			ent, err := loadEntryFromPath(path)
			if err != nil {
				log.Printf("[skill] scan skip %s: %v", name, err)
				continue
			}
			sn := ent.info.Name
			if _, dup := found[sn]; dup {
				log.Printf("[skill] scan skip %s: duplicate skill name %q", name, sn)
				continue
			}
			if r.isKernelName(sn) || r.isKernelName(name) {
				ent.info.Kind = kernelapi.SkillKindKernel
				ent.info.Owner = ""
			} else {
				ent.info.Kind = kernelapi.SkillKindGlobal
			}
			ent.info.Enabled = !r.disabled[sn]
			found[sn] = ent
		}
	}

	// 移除旧 global/kernel（重建式扫描），保留 plugin 条目。
	for name, e := range r.entries {
		if e.info.Kind == kernelapi.SkillKindGlobal || e.info.Kind == kernelapi.SkillKindKernel {
			delete(r.entries, name)
		}
	}
	n := 0
	for name, e := range found {
		if old, ok := r.entries[name]; ok && old.info.Kind == kernelapi.SkillKindPlugin {
			log.Printf("[skill] scan skip %s: name conflicts with plugin skill (owner %s)", name, old.info.Owner)
			continue
		}
		r.entries[name] = e
		n++
	}
	// 兜底：内嵌 kernel skill 若磁盘写入/读取失败，仍按内嵌正文登记（恒在）。
	for name, body := range embeddedBuiltinSkills() {
		if _, ok := r.entries[name]; ok {
			continue
		}
		sk := plugin.ParseSKILLContent(name, body)
		ent := entryFromPlugin(name, "", sk)
		ent.info.Kind = kernelapi.SkillKindKernel
		ent.info.Enabled = true
		r.entries[name] = ent
		n++
	}
	return n
}

// ───────────────────────── 插件注册 / 生命周期 ─────────────────────────

// RegisterPluginSkill 登记插件自带 skill（owner 由 SDK/内核填，插件不可冒名）。
func (r *Registry) RegisterPluginSkill(owner string, decl kernelapi.SkillDecl) error {
	if r == nil {
		return fmt.Errorf("skill: registry is nil")
	}
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return fmt.Errorf("skill: plugin skill requires non-empty owner")
	}
	ent, err := parseDecl(decl)
	if err != nil {
		return err
	}
	name := ent.info.Name
	if err := validSkillName(name); err != nil {
		return err
	}
	if r.isKernelName(name) {
		return fmt.Errorf("skill %q is a kernel built-in and cannot be overridden by plugin %q", name, owner)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if old, ok := r.entries[name]; ok {
		switch old.info.Kind {
		case kernelapi.SkillKindKernel:
			return fmt.Errorf("skill %q is a kernel built-in and cannot be overridden by plugin %q", name, owner)
		case kernelapi.SkillKindPlugin:
			if old.info.Owner != owner {
				return fmt.Errorf("skill name conflict: %q already registered by plugin %q", name, old.info.Owner)
			}
		default:
			return fmt.Errorf("skill name conflict: %q already exists in global pool (%s)", name, old.info.Path)
		}
	}
	ent.info.Kind = kernelapi.SkillKindPlugin
	ent.info.Owner = owner
	ent.info.Enabled = !r.disabled[name]
	r.entries[name] = ent
	return nil
}

// RemoveOwner 摘除某插件登记的全部 skill（插件卸载/停用/崩溃清理点调）。
func (r *Registry) RemoveOwner(owner string) {
	if r == nil || strings.TrimSpace(owner) == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for name, e := range r.entries {
		if e.info.Kind == kernelapi.SkillKindPlugin && e.info.Owner == owner {
			delete(r.entries, name)
		}
	}
}

// UnregisterPluginSkill 摘除某插件的一条 skill（仅属主可摘）。
func (r *Registry) UnregisterPluginSkill(owner, name string) error {
	if r == nil {
		return fmt.Errorf("skill: registry is nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[name]
	if !ok {
		return fmt.Errorf("skill %q not loaded", name)
	}
	if e.info.Kind != kernelapi.SkillKindPlugin || e.info.Owner != owner {
		return fmt.Errorf("skill %q is not registered by plugin %q", name, owner)
	}
	delete(r.entries, name)
	return nil
}

// ───────────────────────── 全局池：热加载 / 卸载 / 启停 ─────────────────────────

// ReloadGlobal 重新读取/登记一条全局 skill（skill_load / create / install 后调）。
func (r *Registry) ReloadGlobal(name string) (kernelapi.SkillInfo, error) {
	if r == nil {
		return kernelapi.SkillInfo{}, fmt.Errorf("skill: registry is nil")
	}
	name = strings.TrimSpace(name)
	if err := validSkillName(name); err != nil {
		return kernelapi.SkillInfo{}, err
	}
	path := filepath.Join(r.dir, name)
	if _, err := os.Stat(path); err != nil {
		return kernelapi.SkillInfo{}, fmt.Errorf("not found in skills dir: %s", path)
	}
	ent, err := loadEntryFromPath(path)
	if err != nil {
		return kernelapi.SkillInfo{}, err
	}
	sn := ent.info.Name
	if err := validSkillName(sn); err != nil {
		return kernelapi.SkillInfo{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if old, ok := r.entries[sn]; ok {
		switch old.info.Kind {
		case kernelapi.SkillKindPlugin:
			return kernelapi.SkillInfo{}, fmt.Errorf("skill %q belongs to plugin %q; cannot reload as global", sn, old.info.Owner)
		case kernelapi.SkillKindKernel:
			ent.info.Kind = kernelapi.SkillKindKernel
		default:
			ent.info.Kind = kernelapi.SkillKindGlobal
		}
	} else if r.isKernelName(sn) {
		ent.info.Kind = kernelapi.SkillKindKernel
	} else {
		ent.info.Kind = kernelapi.SkillKindGlobal
	}
	ent.info.Owner = ""
	ent.info.Enabled = !r.disabled[sn]
	r.entries[sn] = ent
	return ent.info, nil
}

// Unregister 卸载一条 global skill；deleteFiles 时同步删磁盘。kernel/plugin 类拒绝。
func (r *Registry) Unregister(name string, deleteFiles bool) (kernelapi.SkillInfo, error) {
	if r == nil {
		return kernelapi.SkillInfo{}, fmt.Errorf("skill: registry is nil")
	}
	r.mu.Lock()
	e, ok := r.entries[name]
	if !ok {
		r.mu.Unlock()
		return kernelapi.SkillInfo{}, fmt.Errorf("skill %q not loaded", name)
	}
	if e.info.Kind == kernelapi.SkillKindKernel {
		r.mu.Unlock()
		return kernelapi.SkillInfo{}, fmt.Errorf("kernel built-in skill %q cannot be unloaded", name)
	}
	if e.info.Kind == kernelapi.SkillKindPlugin {
		r.mu.Unlock()
		return kernelapi.SkillInfo{}, fmt.Errorf("skill %q belongs to plugin %q and follows the plugin lifecycle", name, e.info.Owner)
	}
	info := e.info
	path := e.info.Path
	delete(r.entries, name)
	r.persistStateLocked()
	r.mu.Unlock()

	if deleteFiles && strings.TrimSpace(path) != "" && strings.HasPrefix(filepath.Clean(path), filepath.Clean(r.dir)) {
		if err := os.RemoveAll(path); err != nil {
			return info, fmt.Errorf("skill %q removed from registry but deleting files failed: %w", name, err)
		}
	}
	return info, nil
}

// SetEnabled 启停一条 skill 并持久化 disabled 名单。
func (r *Registry) SetEnabled(name string, enabled bool) error {
	if r == nil {
		return fmt.Errorf("skill: registry is nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[name]
	if !ok {
		return fmt.Errorf("skill %q not loaded", name)
	}
	if e.info.Kind == kernelapi.SkillKindKernel {
		return fmt.Errorf("kernel built-in skill %q cannot be disabled", name)
	}
	e.info.Enabled = enabled
	if enabled {
		delete(r.disabled, name)
	} else {
		r.disabled[name] = true
	}
	r.persistStateLocked()
	return nil
}

// ───────────────────────── 读 ─────────────────────────

// ListAll 返回全部事实条目（元信息，按名字排序）。
func (r *Registry) ListAll() []kernelapi.SkillInfo {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.entries))
	for n := range r.entries {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]kernelapi.SkillInfo, 0, len(names))
	for _, n := range names {
		out = append(out, r.entries[n].info)
	}
	return out
}

// Get 取一条完整文档（不按实例裁剪）。
func (r *Registry) Get(name string) (kernelapi.SkillDoc, bool) {
	if r == nil {
		return kernelapi.SkillDoc{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[name]
	if !ok {
		return kernelapi.SkillDoc{}, false
	}
	tools := make([]kernelapi.SkillToolInfo, len(e.tools))
	copy(tools, e.tools)
	return kernelapi.SkillDoc{SkillInfo: e.info, Raw: e.raw, Tools: tools}, true
}

// SkillsDir 返回全局 skills 目录。
func (r *Registry) SkillsDir() string {
	if r == nil {
		return ""
	}
	return r.dir
}

// ───────────────────────── 文件写入（内核独占） ─────────────────────────

// Create 创建 skill 骨架或正文并落盘；content 非空时校验并立即登记生效。
func (r *Registry) Create(req kernelapi.SkillCreateReq) (kernelapi.SkillCreateResult, error) {
	if r == nil {
		return kernelapi.SkillCreateResult{}, fmt.Errorf("skill: registry is nil")
	}
	if err := validateSkillName(req.Name); err != nil {
		return kernelapi.SkillCreateResult{}, err
	}
	dir := filepath.Join(r.dir, req.Name)

	if strings.TrimSpace(req.Content) != "" {
		if err := plugin.ValidateSKILLContent(req.Content); err != nil {
			return kernelapi.SkillCreateResult{}, fmt.Errorf("content 校验失败: %w", err)
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return kernelapi.SkillCreateResult{}, err
		}
		if err := os.WriteFile(filepath.Join(dir, SkillFileName), []byte(req.Content), 0o644); err != nil {
			return kernelapi.SkillCreateResult{}, err
		}
		info, err := r.ReloadGlobal(req.Name)
		if err != nil {
			return kernelapi.SkillCreateResult{}, err
		}
		return kernelapi.SkillCreateResult{Template: false, Path: dir, Info: info}, nil
	}

	// 模板模式：只生成骨架，不登记（等正文补全后再写/加载）。
	if fileExists(filepath.Join(dir, SkillFileName)) {
		return kernelapi.SkillCreateResult{}, fmt.Errorf("skill %s already exists at %s; use a different name or edit the file directly", req.Name, dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return kernelapi.SkillCreateResult{}, err
	}
	if req.Scripts {
		_ = os.MkdirAll(filepath.Join(dir, "scripts"), 0o755)
	}
	path := filepath.Join(dir, SkillFileName)
	tpl := renderTemplate(req.Name, req.Description)
	if err := os.WriteFile(path, []byte(tpl), 0o644); err != nil {
		return kernelapi.SkillCreateResult{}, err
	}
	return kernelapi.SkillCreateResult{Template: true, Path: path}, nil
}

// Install 安装 .skm 包或 local:<dir> 到全局 skills 目录并登记生效。
func (r *Registry) Install(source string, overwrite bool) (kernelapi.SkillInstallResult, error) {
	if r == nil {
		return kernelapi.SkillInstallResult{}, fmt.Errorf("skill: registry is nil")
	}
	source = strings.TrimSpace(source)
	switch {
	case strings.HasPrefix(source, "local:"):
		srcDir := strings.TrimPrefix(source, "local:")
		info, err := os.Stat(srcDir)
		if err != nil || !info.IsDir() {
			return kernelapi.SkillInstallResult{}, fmt.Errorf("local dir not found: %s", srcDir)
		}
		dstName := filepath.Base(srcDir)
		if err := validateSkillName(dstName); err != nil {
			return kernelapi.SkillInstallResult{}, err
		}
		dst := filepath.Join(r.dir, dstName)
		over, err := r.prepareSkillDir(dst, overwrite)
		if err != nil {
			return kernelapi.SkillInstallResult{}, err
		}
		if err := copyDir(srcDir, dst); err != nil {
			_ = os.RemoveAll(dst)
			return kernelapi.SkillInstallResult{}, fmt.Errorf("copy failed: %w", err)
		}
		si, err := r.ReloadGlobal(dstName)
		if err != nil {
			_ = os.RemoveAll(dst)
			return kernelapi.SkillInstallResult{}, fmt.Errorf("installed but load failed: %w", err)
		}
		return kernelapi.SkillInstallResult{Info: si, Overwritten: over}, nil

	case strings.HasSuffix(strings.ToLower(source), PackExt):
		if _, err := os.Stat(source); err != nil {
			return kernelapi.SkillInstallResult{}, fmt.Errorf("pack not found: %s", source)
		}
		dstName := strings.TrimSuffix(filepath.Base(source), PackExt)
		if err := validateSkillName(dstName); err != nil {
			return kernelapi.SkillInstallResult{}, err
		}
		dst := filepath.Join(r.dir, dstName)
		over, err := r.prepareSkillDir(dst, overwrite)
		if err != nil {
			return kernelapi.SkillInstallResult{}, err
		}
		n, err := unpackSkill(source, dst)
		if err != nil {
			_ = os.RemoveAll(dst)
			return kernelapi.SkillInstallResult{}, fmt.Errorf("unpack failed: %w", err)
		}
		si, err := r.ReloadGlobal(dstName)
		if err != nil {
			_ = os.RemoveAll(dst)
			return kernelapi.SkillInstallResult{}, fmt.Errorf("unpacked %d files but load failed: %w", n, err)
		}
		return kernelapi.SkillInstallResult{Info: si, Files: n, Overwritten: over}, nil

	default:
		return kernelapi.SkillInstallResult{}, fmt.Errorf("unsupported source: %q (use <path>.skm or local:<dir>)", source)
	}
}

// prepareSkillDir 安装前处理同名目录：不存在放行；overwrite=true 时清掉旧目录与旧条目。
// 返回是否覆盖了已存在的目录。
func (r *Registry) prepareSkillDir(dst string, overwrite bool) (bool, error) {
	if _, err := os.Stat(dst); err != nil {
		return false, nil
	}
	if !overwrite {
		return false, fmt.Errorf("skill dir already exists: %s (传 overwrite=true 覆盖更新)", dst)
	}
	base := filepath.Base(dst)
	r.mu.Lock()
	if e, ok := r.entries[base]; ok {
		if e.info.Kind == kernelapi.SkillKindKernel {
			r.mu.Unlock()
			return false, fmt.Errorf("kernel built-in skill %q cannot be overwritten", base)
		}
		if e.info.Kind == kernelapi.SkillKindPlugin {
			r.mu.Unlock()
			return false, fmt.Errorf("skill %q belongs to plugin %q; cannot install over it", base, e.info.Owner)
		}
		delete(r.entries, base)
	}
	r.mu.Unlock()
	if err := os.RemoveAll(dst); err != nil {
		return false, fmt.Errorf("remove old skill dir: %w", err)
	}
	return true, nil
}

// Export 把一条 skill 打包为 .skm（文件写入由内核执行）。
func (r *Registry) Export(name, outPath string) (kernelapi.SkillExportResult, error) {
	if r == nil {
		return kernelapi.SkillExportResult{}, fmt.Errorf("skill: registry is nil")
	}
	r.mu.RLock()
	e, ok := r.entries[name]
	var path string
	if ok {
		path = e.info.Path
	}
	r.mu.RUnlock()
	if !ok {
		return kernelapi.SkillExportResult{}, fmt.Errorf("skill %q not loaded; use skill_list first", name)
	}
	if strings.TrimSpace(path) == "" {
		return kernelapi.SkillExportResult{}, fmt.Errorf("skill %q has no on-disk path to export", name)
	}
	out := strings.TrimSpace(outPath)
	if out == "" {
		exportsDir := filepath.Join(r.dataDir, "exports")
		if err := os.MkdirAll(exportsDir, 0o755); err != nil {
			return kernelapi.SkillExportResult{}, err
		}
		out = filepath.Join(exportsDir, name+PackExt)
	}
	n, err := packSkill(path, out)
	if err != nil {
		return kernelapi.SkillExportResult{}, err
	}
	return kernelapi.SkillExportResult{Files: n, Path: out}, nil
}

// ───────────────────────── 目录判定 / 模板（原 skillmgr 逻辑迁入） ─────────────────────────

// isNativeSkillPath 判断路径是否为纯 SKILL 类型（非 sidecar / 非 OC plugin）。
func isNativeSkillPath(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	if !info.IsDir() {
		return strings.HasSuffix(strings.ToLower(path), ".md")
	}
	for _, flag := range []string{"main.js", "main.py", "openclaw.plugin.json"} {
		if fileExists(filepath.Join(path, flag)) {
			return false
		}
	}
	if hasOCExtensions(filepath.Join(path, "package.json")) {
		return false
	}
	return fileExists(filepath.Join(path, SkillFileName)) ||
		fileExists(filepath.Join(path, MetaFileName))
}

func hasOCExtensions(pkgPath string) bool {
	data, err := os.ReadFile(pkgPath)
	if err != nil {
		return false
	}
	var pkg struct {
		Openclaw json.RawMessage `json:"openclaw"`
	}
	return json.Unmarshal(data, &pkg) == nil && len(pkg.Openclaw) > 0
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// validateSkillName 校验技能名：小写字母/数字/连字符/下划线/点，1-64 字符，不以点开头。
func validateSkillName(name string) error {
	if name == "" || len(name) > 64 {
		return fmt.Errorf("invalid skill name length")
	}
	for _, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.'
		if !ok {
			return fmt.Errorf("invalid character %q in skill name %q (allow lowercase/digits/-/_/.)", r, name)
		}
	}
	if strings.HasPrefix(name, ".") {
		return fmt.Errorf("skill name cannot start with dot")
	}
	return nil
}

func renderTemplate(name, description string) string {
	if description == "" {
		description = "(TODO: 一句话描述本技能的用途)"
	}
	return fmt.Sprintf(`---
name: %s
version: 0.1.0
author: homeagent
---

# %s

%s

## 使用时机

(TODO: 描述什么场景下 agent 应当使用本技能)

## 操作步骤

### step-1

(TODO: 第一步做什么。首行非标题文本会作为该步骤的描述)

- param1: 参数1说明
- param2: 参数2说明

执行示例：

`+"```"+`bash
echo "hello from %s"
`+"```"+`

## 注意事项

- (TODO: 安全提示、失败重试策略)
`, name, name, description, name)
}
