package webui

// knowledge_ro.go —— WebUI 只读读取知识库索引（跨进程事实兜底）。
//
// ## 为什么 webui 要自己读文件
//
// knowledge 是**独立插件进程**（proc 隔离）。它在自己进程里调用
// `s.Status().RegisterSection("knowledge", ...)` 注册的状态段落在**它自己**
// 的进程内全局表里；主内核 `GetKernelStatus` 的 `CollectPluginStatusSections()`
// 只看得到同进程的段 ⇒ `/kernel` 里根本没有 knowledge 段。
// 同理 webui 插件进程拿到的 `s.Knowledge()` 也不指向知识库插件（跨进程未接线）。
//
// 结论：知识库的条目统计**不能**依赖状态段或 KnowledgeAPI，只能读它落盘的
// 索引文件（docs §12：路径规则公开，面板是只读观察者）。
//
// 路径规则：`<data>/knowledge/.index.json`，形状为树
// `{name, children: {子名: 节点...}, items: [...]}`（children 是 map，不是数组）。

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// knowledgeIndexPath 返回知识库索引路径。
//
// ★ 知识库已是**插件**（knowledgeplugin，非内核模块）：它的 root 默认落在
//
//	**插件自己的数据目录** `<data>/plugin_data/knowledge/knowledge`
//	（sdk.Settings().DataDir() + "/knowledge"），除非配置了 root_dir。
//	早期版本（内核模块时期）的数据在 `<data>/knowledge`。
//
//	两个位置都试：先插件目录（新架构），再回落到旧目录（未迁移的老部署）。
//	第一个存在的胜出 —— 这样老实例不必为了显示计数而被迫迁移数据。
func knowledgeIndexPath(dataDir string) string {
	if dataDir == "" {
		return ""
	}
	for _, p := range []string{
		filepath.Join(dataDir, "plugin_data", "knowledge", "knowledge", ".index.json"),
		filepath.Join(dataDir, "knowledge", ".index.json"),
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// knowledgeNode 是索引树的一个节点（只解析统计需要的字段）。
type knowledgeNode struct {
	Name     string                    `json:"name"`
	Items    []json.RawMessage         `json:"items"`
	Children map[string]*knowledgeNode `json:"children"`
}

// countKnowledgeItems 递归统计节点下的条目总数（items 数 + 所有子树）。
func countKnowledgeItems(n *knowledgeNode) int {
	if n == nil {
		return 0
	}
	c := len(n.Items)
	for _, ch := range n.Children {
		c += countKnowledgeItems(ch)
	}
	return c
}

// knowledgeCountFromIndex 读知识库索引，返回条目数与分类数（不含根）。
//
// 读不到（文件不存在/损坏）返回 (0,0,false)；调用方据此显示「未初始化」，
// 而不是把「读不到」当成「0 条」——那会让"知识库明明有内容却显示 0"更难排查。
func knowledgeCountFromIndex(dataDir string) (items, cats int, ok bool) {
	p := knowledgeIndexPath(dataDir)
	if p == "" {
		return 0, 0, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return 0, 0, false
	}
	var root knowledgeNode
	if err := json.Unmarshal(data, &root); err != nil {
		return 0, 0, false
	}
	return countKnowledgeItems(&root), len(root.Children), true
}
