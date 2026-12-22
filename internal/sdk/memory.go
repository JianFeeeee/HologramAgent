package sdk

import (
	"time"

	pubsdk "github.com/JianFeeeee/hologramagentsdk/sdk"
)

// MemoryBlockView 是块的最小只读视图（供星图轮询端点）。
//
// ★ 不直接用 memory.MemoryBlock：那是内核内部类型，而本包是**插件边界**。
type MemoryBlockView struct {
	ID        string    `json:"id"`
	Modality  string    `json:"modality"`
	Text      string    `json:"text,omitempty"`
	HasData   bool      `json:"has_data"` // 媒体负载在块内（CAS 淘汰后），只报有无不回显内容
	MIME      string    `json:"mime,omitempty"`
	Source    string    `json:"source,omitempty"`
	Tool      string    `json:"tool,omitempty"`
	Scene     string    `json:"scene,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// 纯值类型别名（插件边界上的中立形状，不是内核实现）。
type Entity = pubsdk.Entity
type Relation = pubsdk.Relation
type Triple = pubsdk.Triple
type TextEvent = pubsdk.TextEvent

// MediaAttachment 是记忆附件（媒体）在插件边界上的表示。
// 与公共 SDK 同一类型，内置插件与外部插件用同一套字段。
type MediaAttachment = pubsdk.MediaAttachment

// ★ `DocMemoryAPI` 在公共 SDK 里是**一篇文档的值类型**（字段：id/title/content，
type DocMemoryAPI = pubsdk.DocMemoryAPI
type Doc = pubsdk.Doc
