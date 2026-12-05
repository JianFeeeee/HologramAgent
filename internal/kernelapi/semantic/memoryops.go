package semantic

// memoryops.go —— **记忆算子的纯计算实现 + MemoryOps 契约适配**。
//
// ## 为什么住在这里
//
// 用户裁定（2026-12-05）：「内核提供的是存算子，是纯计算能力，通过基座
// 暴露给类型，任何类型都可以使用」。
//
// 此前这些住在 `internal/agent/mainagent/memory`（带 SQLite 的记忆实现包），
// 于是装配点为了拿到它们必须 import mainagent —— 把"内核能力"绑成了
// "某个 agent 类型的私有物"。搬家后职责分明：
//
//	内核（本包）  纯计算：块 ID 派生 / 排序模式 / 情景签名 / 实体名判定 / 场景归一
//	mainagent     基于这些能力实现**图记忆的存储与召回策略**（它的私有物）
//
// 与 `pure_compute.go` 已确立的方向一致（CleanText/Tokenize 早前已搬入）。

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"unicode"

	"github.com/JianFeeeee/HologramAgent/internal/artifacts"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi/model"
)

// ───────────────────────── 块 ID 派生（内容寻址）─────────────────────────

// SentenceBlockID 是原句块的派生 ID（同文本 ⇒ 同 ID）。
func SentenceBlockID(text string) string {
	h := sha256.Sum256([]byte(strings.TrimSpace(text)))
	return "blk_src_" + hex.EncodeToString(h[:12])
}

// MediaBlockID 是媒体块的内容派生 ID（同内容 ⇒ 同 ID）。
func MediaBlockID(mime string, data []byte) string {
	h := sha256.New()
	h.Write([]byte(strings.TrimSpace(mime)))
	h.Write([]byte{0})
	h.Write(data)
	return "blk_media_" + hex.EncodeToString(h.Sum(nil)[:12])
}

// ───────────────────────── 排序模式 ─────────────────────────

// ParseSortMode 解析排序模式（无法识别 ⇒ 默认 relevance）。
//
// 刻意不接受"看起来像"的字符串：认错会让调用方以为自己按时间排序了、
// 实际拿到相关性顺序。
func ParseSortMode(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "recent", "time", "newest":
		return string(model.SortRecent)
	default:
		return string(model.SortRelevance)
	}
}

// ───────────────────────── 场景键归一化 ─────────────────────────

// MaxKeyLen 是场景键的长度上限（进索引、参与前缀比较）。
const MaxKeyLen = 96

// Normalize 归一场景键：小写、非法字符压成 `_`、按 `/` 分段拼接、截断。
func Normalize(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	key = strings.ToLower(key)
	parts := strings.Split(key, "/")
	segs := make([]string, 0, len(parts))
	for _, p := range parts {
		if seg := normalizeSegment(p); seg != "" {
			segs = append(segs, seg)
		}
	}
	out := strings.Join(segs, "/")
	if len(out) > MaxKeyLen {
		out = strings.TrimRight(out[:MaxKeyLen], "/")
	}
	return out
}

// normalizeSegment 归一单层场景：小写、空白与非法字符 → `_`（压缩连续）。
func normalizeSegment(seg string) string {
	var b strings.Builder
	lastUnderscore := false
	for _, r := range seg {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r >= '\u4e00' && r <= '\u9fff',
			r == ':' || r == '-' || r == '.':
			b.WriteRune(r)
			lastUnderscore = false
		case r == '_' || unicode.IsSpace(r):
			if !lastUnderscore && b.Len() > 0 {
				b.WriteRune('_')
				lastUnderscore = true
			}
		default:
			// 标点/表情归一成 `_` 而非静默丢弃：「A/B」与「A_B」不能塌成一个。
			if !lastUnderscore && b.Len() > 0 {
				b.WriteRune('_')
				lastUnderscore = true
			}
		}
	}
	return strings.Trim(b.String(), "_")
}

// Channel 由输入/输出通道名构造场景键（`qq` → `chan:qq`）。
func Channel(source string) string {
	if s := Normalize(source); s != "" {
		return "chan:" + s
	}
	return ""
}

// Tool 由工具名构造场景键（`qq_get_message` → `tool:qq_get_message`）。
func Tool(tool string) string {
	if s := Normalize(tool); s != "" {
		return "tool:" + s
	}
	return ""
}

// ───────────────────────── 情景签名 ─────────────────────────

// 情景特征权重（按 Kind）。
const (
	wFeatChan  = 1.0
	wFeatPeer  = 1.0
	wFeatTool  = 0.8
	wFeatTopic = 0.4
	wFeatPart  = 0.2
	// maxSituationFeatures 是单轮指纹的特征上限（防长输入把相似度算糊涂）。
	maxSituationFeatures = 24
)

// FeatureKey 返回规范化的特征串（Kind 与 Value 都过场景键归一化）。
func FeatureKey(f model.SituationFeature) string {
	kind := Normalize(f.Kind)
	val := Normalize(f.Value)
	if kind == "" || val == "" {
		return ""
	}
	return kind + ":" + val
}

// WeightOf 返回该特征的权重（按 Kind）。
func WeightOf(f model.SituationFeature) float64 {
	switch Normalize(f.Kind) {
	case "chan":
		return wFeatChan
	case "peer", "peer_group":
		return wFeatPeer
	case "tool":
		return wFeatTool
	case "topic":
		return wFeatTopic
	case "part":
		return wFeatPart
	default:
		return wFeatTopic
	}
}

// NewSituation 由若干特征构造指纹：去重、按权重降序、裁剪到上限。
func NewSituation(features ...model.SituationFeature) model.Situation {
	seen := make(map[string]bool, len(features))
	out := make([]model.SituationFeature, 0, len(features))
	for _, f := range features {
		k := FeatureKey(f)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool { return WeightOf(out[i]) > WeightOf(out[j]) })
	if len(out) > maxSituationFeatures {
		out = out[:maxSituationFeatures]
	}
	return model.Situation{Features: out}
}

// SituationKeys 返回指纹的特征串列表。
func SituationKeys(s model.Situation) []string {
	out := make([]string, 0, len(s.Features))
	for _, f := range s.Features {
		out = append(out, FeatureKey(f))
	}
	return out
}

// ───────────────────────── 实体名判定 ─────────────────────────

// 模板摘要串的标记（summarizeEntries 产出，不是真实体）。
const (
	templateSummaryPrefix = "来自 "
	templateSummaryMarker = "条对话"
	// ArchivedContextSource 是归档上下文文档写死的 source 标记。
	ArchivedContextSource = "context_archived"
)

// IsTemplateSummaryName 判断实体名是否为模板摘要串。
func IsTemplateSummaryName(name string) bool {
	n := strings.TrimSpace(name)
	return strings.HasPrefix(n, templateSummaryPrefix) && strings.Contains(n, templateSummaryMarker)
}

// IsNoiseEntity 判定实体名是否属于「不该进图记忆的噪音」。
//
// 刻意保守：只覆盖三类**客观**噪音（停用词 / 归档标记 / 模板摘要串），
// 不做"这个词有没有信息量"的价值判断。
func IsNoiseEntity(name string) bool {
	n := strings.TrimSpace(name)
	if n == "" {
		return true
	}
	if IsStopWord(n) {
		return true
	}
	if n == ArchivedContextSource {
		return true
	}
	return IsTemplateSummaryName(n)
}

// IsValidEntityName 判名字能否落库（长度 2~50 + 至少一个有效字符）。
//
// ★ 纯数字串是合法实体值（端口/分机/编号）：此前拒掉导致 commit 静默丢弃。
func IsValidEntityName(name string) bool {
	if name == "" {
		return false
	}
	r := []rune(name)
	if len(r) < 2 || len(r) > 50 {
		return false
	}
	for _, ch := range r {
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') ||
			(ch >= '\u4e00' && ch <= '\u9fff') || ch == '-' || ch == '_' ||
			(ch >= '0' && ch <= '9') {
			return true
		}
	}
	return false
}

// ───────────────────────── MemoryOps 契约实现 ─────────────────────────

// MemoryOps 实现 kernelapi.MemoryOps（零状态，可全局共用一实例）。
//
// ★ 它是**内核能力**，不是某个 agent 类型的私有物：任何类型经基座
// （`Agent.CleanText` / `ExtractKeywords` / ...）使用同一份实现。
type MemoryOps struct{}

// NewMemoryOps 构造能力面（装配点 Provide 一次）。
func NewMemoryOps() MemoryOps { return MemoryOps{} }

var _ kernelapi.MemoryOps = MemoryOps{}

func (MemoryOps) CleanText(text string) string                             { return CleanText(text) }
func (MemoryOps) ExtractKeywords(text string) []string                     { return ExtractKeywords(text) }
func (MemoryOps) MediaBlockID(mime string, data []byte) string             { return MediaBlockID(mime, data) }
func (MemoryOps) SentenceBlockID(text string) string                       { return SentenceBlockID(text) }
func (MemoryOps) ParseSortMode(s string) string                            { return ParseSortMode(s) }
func (MemoryOps) SortRecent() string                                       { return string(model.SortRecent) }
func (MemoryOps) SituationKeys(s model.Situation) []string                 { return SituationKeys(s) }
func (MemoryOps) NewSituation(f ...model.SituationFeature) model.Situation { return NewSituation(f...) }

// ───────────────────────── artifacts.Norm 归属判定 ─────────────────────────

// ArtifactsNorm 返回归一化判定（`internal/artifacts.Norm` 的实现）。
//
// 基座（`agent/distill.go` 的 `coldDocToTriples`）要判"这个名字能不能落库"
// 与"这个名字是不是噪声"，而判定属于内核纯计算能力 —— 任何类型共用同一份。
//
// ★ 零值语义（`artifacts.Norm` 的注释）：未装配 ⇒ 放行。
//
//	所以这里一定返回**已填满**的 Norm（不能让它退化成零值）。
func ArtifactsNorm() artifacts.Norm {
	return artifacts.Norm{
		ValidName:     IsValidEntityName,
		IsNoiseEntity: IsNoiseEntity,
	}
}
