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
	"net/http"
	"os"
	"path/filepath"
	"strings"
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

// knowledgeContentPath 返回某条知识正文的落盘路径。
//
// 知识条目落盘形态（见 internal/plugins/knowledge/knowledge.go 的 Add）：
//
//	<root>/<name 各段作为目录>/content.md
//
// name 本身用 "/" 分层（如 "cangjie/central-repo/agreement/privacy"），
// 所以目录树就是分类树。
func knowledgeContentPath(dataDir, name string) string {
	root := knowledgeRootDir(dataDir)
	if root == "" || name == "" {
		return ""
	}
	// 防目录穿越：name 里不允许出现 ".." 段。
	for _, seg := range strings.Split(filepath.ToSlash(name), "/") {
		if seg == ".." || seg == "." || seg == "" {
			return ""
		}
	}
	return filepath.Join(root, filepath.FromSlash(name), "content.md")
}

// knowledgeRootDir 返回知识库 root（插件目录优先，回落旧目录）。
func knowledgeRootDir(dataDir string) string {
	if dataDir == "" {
		return ""
	}
	for _, p := range []string{
		filepath.Join(dataDir, "plugin_data", "knowledge", "knowledge"),
		filepath.Join(dataDir, "knowledge"),
	} {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			return p
		}
	}
	return ""
}

// handleKnowledgeContent 按名称返回一条知识的完整正文。
//
// 为什么需要它：SDK 的 KnowledgeAPI 只有 Search/Add/List/Remove，没有单条读取；
// 而分类树（/knowledge/tree）的条目只带 preview（预览），看不了全文。
// 正文就在盘上（<root>/<name>/content.md），所以直接读文件。
func (h *Handler) handleKnowledgeContent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name is required"})
		return
	}
	path := knowledgeContentPath(h.kernelDataDir(), name)
	if path == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid name"})
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "content not found: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"name":    name,
		"content": string(data),
		"size":    len(data),
	})
}
