package skillmgr

// Package skillmgr 是 skill 的**工具层插件**（降级后）。
//
// 职责：
//   - 只注册 skill_* 工具（列表/查看/加载/卸载/启停/创建/导出/安装）；
//   - 所有事实与管理动作经 SDK 的 SkillAPI 调内核 skill 模块；
//   - 文件写入（create/install/export/unload 删除/内置落盘）全部在内核执行；
//   - 自己不再持有 skill 表、不做可见性裁剪、不订阅 skill_detected、不声明提示词段。
//
// 事实与判定归属：kernelmod/skill（真实事实 + 文件操作）+ device（每实例虚拟视图 + 写门禁）。

import (
	"github.com/JianFeeeee/HologramAgent/internal/plugin"
	"github.com/JianFeeeee/HologramAgent/internal/sdk"
)

func init() {
	plugin.RegisterPluginMeta("skillmgr", "技能管理器", "Skill Manager")
	plugin.RegisterFactory("skillmgr", func(name string, cfg map[string]interface{}) (sdk.Plugin, error) {
		return New(name), nil
	})
}

// Plugin 是 skillmgr 插件实例（只保留 SDK 句柄）。
type Plugin struct {
	name string
	sdk  *sdk.PluginSDK
}

func New(name string) *Plugin { return &Plugin{name: name} }

func (p *Plugin) Name() string { return p.name }

func (p *Plugin) Start(s *sdk.PluginSDK) error {
	p.sdk = s
	p.registerTools()
	return nil
}

func (p *Plugin) Stop() error {
	p.sdk = nil
	return nil
}

// skillAPI 取内核 skill 服务面（未装配 ⇒ 响亮报错）。
func (p *Plugin) skillAPI() (sdk.SkillAPI, error) {
	if p.sdk == nil || p.sdk.Skills() == nil {
		return nil, errSkillServiceUnavailable
	}
	return p.sdk.Skills(), nil
}
