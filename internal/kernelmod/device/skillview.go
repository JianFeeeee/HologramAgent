package device

// skillview.go —— 按实例裁剪的**虚拟 skill 视图**（kernelapi.SkillHost）。
//
// 与 virtualHost / DeviceView / VirtualStageHost 同构：
//   - 真实事实：FacSkills（kernelmod/skill 模块，唯一一份）
//   - 视图：按 agentID 派生（Device.SkillViewFor），实例化时不缓存（每次现算，
//     与 virtualHost 一样只持指针 + 判据）
//   - 判定：读按可见性裁；写过身份门禁（只有根/主 agent 可写，且目标须可见）
//
// 可见性（三类来源）：
//   - kernel：恒可见（系统提示词引用，不受实例授权收窄）
//   - plugin：来源插件在本实例插件表可见（device 六档授权表）且未被 deny_skills 命中
//   - global：authz 三档（allowed_skills/add_skills/deny_skills）选择；未声明 = 不裁剪
//
// 写动作（Reload/Unload/SetEnabled/Create/Install/Export）：
//   - isChild 的实例只读；根/主 agent 可写；
//   - 目标不在本实例可见范围内 ⇒ 拒（与 virtualHost.gateWrite 同语义）；
//   - 文件写入一律由 skill 模块执行（device 只做门禁 + 转发）。

import (
	"fmt"
	"sort"
	"strings"

	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
)

type skillView struct {
	d        *Device
	agentID  string
	isChild  bool
	writable bool
}

var (
	_ kernelapi.SkillViewDeriver = (*Device)(nil)
	_ kernelapi.SkillHost        = (*skillView)(nil)
)

// SkillViewFor 返回某实例视角的虚拟 skill 面（kernelapi.SkillViewDeriver）。
// 空 agentID（内核内部/非实例路径）= 完整可见 + 可写（与存量 fail-open 一致）。
func (d *Device) SkillViewFor(agentID string) kernelapi.SkillHost {
	if d == nil {
		return nil
	}
	v := &skillView{d: d, agentID: agentID}
	if agentID == "" {
		v.writable = true
		return v
	}
	// isChild 由 agent 记录表回答（parent 存在即子）；记录表未装配（裁剪版/单测）
	// 时不猜：未知实例按只读处理，避免把写权限发给无法确认身份的调用方。
	v.isChild = true
	if idx := d.agentIndex; idx != nil {
		if idx.Present(agentID) {
			_, hasParent := idx.ParentOf(agentID)
			v.isChild = hasParent
		}
	} else if agentID == "main" {
		v.isChild = false
	}
	v.writable = !v.isChild
	return v
}

// DeclareSkillGrant 登记某 agent 的 skill 三档选择（registry.Instantiate 收口处调用）。
func (d *Device) DeclareSkillGrant(agentID string, allow, add, deny []string) {
	if d == nil || d.toolGrants == nil || agentID == "" {
		return
	}
	d.toolGrants.declareSkill(agentID, allow, add, deny)
	d.publishDevicesChanged(agentID, "skill-grant", "")
}

func (v *skillView) reg() kernelapi.SkillRegistry {
	if v == nil || v.d == nil {
		return nil
	}
	return v.d.skills
}

func (v *skillView) grants() *toolGrantTable {
	if v == nil || v.d == nil {
		return nil
	}
	return v.d.toolGrants
}

// visible 判某条 skill 是否在本实例可见范围内。
func (v *skillView) visible(info kernelapi.SkillInfo) bool {
	switch info.Kind {
	case kernelapi.SkillKindKernel:
		return true
	case kernelapi.SkillKindPlugin:
		if info.Owner == "" {
			return true
		}
		if g := v.grants(); g != nil && !g.pluginVisible(v.agentID, info.Owner) {
			return false
		}
		if g := v.grants(); g != nil && g.skillDenied(v.agentID, info.Name) {
			return false
		}
		return true
	default: // global
		if g := v.grants(); g != nil && !g.globalSkillVisible(v.agentID, info.Name) {
			return false
		}
		return true
	}
}

func (v *skillView) requireWrite() error {
	if v == nil || v.reg() == nil {
		return fmt.Errorf("skill service is not available")
	}
	if !v.writable {
		return fmt.Errorf("skill modification requires main agent privileges (this instance is read-only)")
	}
	return nil
}

// ───────────────────────── 读 ─────────────────────────

func (v *skillView) List() []kernelapi.SkillInfo {
	rm := v.reg()
	if rm == nil {
		return nil
	}
	all := rm.ListAll()
	out := make([]kernelapi.SkillInfo, 0, len(all))
	for _, it := range all {
		if v.visible(it) {
			out = append(out, it)
		}
	}
	return out
}

func (v *skillView) Get(name string) (kernelapi.SkillDoc, bool) {
	rm := v.reg()
	if rm == nil {
		return kernelapi.SkillDoc{}, false
	}
	doc, ok := rm.Get(name)
	if !ok || !v.visible(doc.SkillInfo) {
		return kernelapi.SkillDoc{}, false
	}
	return doc, true
}

func (v *skillView) IndexText() string {
	return formatSkillIndex(v.List())
}

func (v *skillView) SkillsDir() string {
	if rm := v.reg(); rm != nil {
		return rm.SkillsDir()
	}
	return ""
}

// ───────────────────────── 写（门禁 + 转发） ─────────────────────────

func (v *skillView) Reload(name string) (kernelapi.SkillInfo, error) {
	if err := v.requireWrite(); err != nil {
		return kernelapi.SkillInfo{}, err
	}
	// 已存在的条目必须在可见范围内；尚不存在的（从 skillsDir 新加载）放行。
	if doc, ok := v.reg().Get(name); ok && !v.visible(doc.SkillInfo) {
		return kernelapi.SkillInfo{}, fmt.Errorf("skill %q is not visible to this instance", name)
	}
	return v.reg().ReloadGlobal(name)
}

func (v *skillView) Unload(name string, deleteFiles bool) (kernelapi.SkillInfo, error) {
	if err := v.requireWrite(); err != nil {
		return kernelapi.SkillInfo{}, err
	}
	if doc, ok := v.reg().Get(name); ok && !v.visible(doc.SkillInfo) {
		return kernelapi.SkillInfo{}, fmt.Errorf("skill %q is not visible to this instance", name)
	}
	return v.reg().Unregister(name, deleteFiles)
}

func (v *skillView) SetEnabled(name string, enabled bool) error {
	if err := v.requireWrite(); err != nil {
		return err
	}
	if doc, ok := v.reg().Get(name); ok && !v.visible(doc.SkillInfo) {
		return fmt.Errorf("skill %q is not visible to this instance", name)
	}
	return v.reg().SetEnabled(name, enabled)
}

func (v *skillView) Create(req kernelapi.SkillCreateReq) (kernelapi.SkillCreateResult, error) {
	if err := v.requireWrite(); err != nil {
		return kernelapi.SkillCreateResult{}, err
	}
	return v.reg().Create(req)
}

func (v *skillView) Install(source string, overwrite bool) (kernelapi.SkillInstallResult, error) {
	if err := v.requireWrite(); err != nil {
		return kernelapi.SkillInstallResult{}, err
	}
	return v.reg().Install(source, overwrite)
}

func (v *skillView) Export(name, outPath string) (kernelapi.SkillExportResult, error) {
	if err := v.requireWrite(); err != nil {
		return kernelapi.SkillExportResult{}, err
	}
	if doc, ok := v.reg().Get(name); !ok || !v.visible(doc.SkillInfo) {
		return kernelapi.SkillExportResult{}, fmt.Errorf("skill %q not loaded; use skill_list first", name)
	}
	return v.reg().Export(name, outPath)
}

// formatSkillIndex 生成技能索引段正文（只含启用且可见的条目，按名字排序）。
func formatSkillIndex(infos []kernelapi.SkillInfo) string {
	names := make([]string, 0, len(infos))
	byName := make(map[string]kernelapi.SkillInfo, len(infos))
	for _, it := range infos {
		if !it.Enabled {
			continue
		}
		names = append(names, it.Name)
		byName[it.Name] = it
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString(kernelapi.SkillIndexHeader)
	b.WriteString("\n\n")
	for _, n := range names {
		it := byName[n]
		desc := it.Description
		if desc == "" || desc == "---" {
			desc = "(no description)"
		}
		if len([]rune(desc)) > 200 {
			desc = string([]rune(desc)[:200]) + "..."
		}
		fmt.Fprintf(&b, "%s v%s - %s\n", it.Name, it.Version, desc)
	}
	return strings.TrimRight(b.String(), "\n")
}
