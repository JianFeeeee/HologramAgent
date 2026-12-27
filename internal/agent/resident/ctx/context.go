package ctx

import (
	"encoding/json"
	"fmt"
	"github.com/JianFeeeee/HologramAgent/internal/colddoc"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi/model"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/JianFeeeee/HologramAgent/internal/agent/kit"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi/semantic"
	sdk "github.com/JianFeeeee/HologramAgent/internal/sdk"
	"github.com/JianFeeeee/HologramAgent/internal/vector"
)

// ToolResultItem 是一条工具调用结果。

// ToolCallItem 是一次工具调用的**完整记录**（含参数）。
// ★ 为什么必须记录参数
// 参数本身是模型给出的，正常是别名（sec_xxx），但仍可能被直接传明文
// （插件工具），所以落盘前必须过 scrubEventSecrets（与 Input/Response 同一条闸）。
// ToolCallItem 见 aliases.go（本包别名）。

const contextFlushInterval = 5 * time.Second

type RelevanceContext struct {
	mu         sync.Mutex
	events     []*ContextEvent
	embedder   Embedder
	denseSpace vector.MultimodalEmbedder
	savePath   string
	// pendingToolResults 存放"已落盘但事件还没进 L1"的超长工具结果记录。
	// 为什么需要：同一帧可能先落盘、后 append 事件（task.go 的顺序）。
	// 没有它，句柄会在事件进入前悬空，模型读到的就是"未找到"。
	// 事件 append 后由 claimPendingToolResults 认领并清空。
	pendingToolResults map[string][]ToolResultStore
	saveTimer          *time.Timer
	dirty              bool
	toolDefLookup      func(name string) *sdk.ToolDef

	// secretStore 是**变量库**（凭据别名），用于事件落进 L1 前的脱敏。
	// ★ 为什么是注入字段而不是读 security.Global()：包级单例绕开了统一挂载点 —— 本 Context 属于哪个 agent 就该用哪个agent 的变量库。
	// nil 合法：未启用安全模块时脱敏零成本跳过。
	secretStore      kernelapi.SecretStore
	channelDefLookup func(name string) (sdk.ChannelDef, bool)

	// protectedCount 是裁剪时**无条件保留**的最近事件条数。
	// 为何要可调：它决定「近处信息」与「向量检索」的权重 ——
	// 条数大则不容易丢近处，小则更依赖检索准确度。不同窗口/不同用法
	// （如长期助手 vs 短任务）适合的值不同，所以从 core.agent.context.* 传入。
	// 零值 ⇒ kit.DefaultProtectedCount（与历史硬编码 10 一致）。
	// ★ 它现在是**上限**而非固定值：实际保护条数由 effectiveProtectedCount
	// 按预算收紧（见该函数）。原因见那里。
	protectedCount int
}

// effectiveProtectedCount 返回本次裁剪**实际**保护多少条。
// 现在的规则：**保护上限仍由配置给，但不得超过预算能容纳的条数**。
// budgetCap = (ContextTokens 预算) / (单条平均 token)。取min(配置值, budgetCap)。
// 于是：
//   - 小窗口 / 大事件 ⇒ 自动收紧（宁可有取舍，也不让裁剪无解）；
//   - 大窗口（如 1M）或小事件 ⇒ 仍用满配置值 —— 这正是「1M 下这套调度器
//     能更好」的实现方式：预算越大，可保护的近处越多。
// 下限保1：protected=0 会让「最近 N 条一定在候选里」这条保证消失，
// 而 Prune 的 protected 切片是 `events[len-protected:]` —— 0 值会切出空切片
// 后仍走 keep 逻辑，虽不panic，但等于放弃了近处保护的意义。

// 页的相似度取**页内各侧的最大值**：call 侧里往往带着关键实体
// （文件路径、命令、代码），而 result 侧是回显 —— 只看一侧会漏。
func (c *RelevanceContext) PageSimilarity(e *ContextEvent, page int,
	queryDense []float64, queryFP string, queryVec map[string]float64) float64 {
	callText, resText := c.PageTexts(e, page)
	best := math.Inf(-1)

	score := func(text string) {
		if strings.TrimSpace(text) == "" {
			return
		}
		// 与事件评分同构：同一统一空间内才比稠密余弦。
		if len(queryDense) > 0 && queryFP != "" && e.DenseFP == queryFP {
			if v, ok := c.VectorForText(text); ok && len(v) == len(queryDense) {
				if s := c.DenseSimilarity(queryDense, v); s > best {
					best = s
				}
				return
			}
		}
		if s := semantic.Cosine(queryVec, c.VectorizeClean(text)); s > best {
			best = s
		}
	}
	score(callText)
	score(resText)
	if math.IsInf(best, -1) {
		return 0
	}
	return best
}

// vectorForText 尝试为任意文本取稠密向量（缓存优先）。
// 页内文本（工具参数/结果）不是一等块，没有预存向量；
// 这里按需算，失败就返回 false 让调用方退回稀疏余弦。
func (c *RelevanceContext) VectorForText(text string) ([]float64, bool) {
	if c.denseSpace == nil || !c.denseSpace.Loaded() {
		return nil, false
	}
	v, err := c.denseSpace.VectorizeDense(text)
	if err != nil || len(v) == 0 {
		return nil, false
	}
	return v, true
}

// pageTexts 取某页的 call 侧与 result 侧正文（与 docBlocksForEntry 同构）。
func (c *RelevanceContext) PageTexts(e *ContextEvent, page int) (call, result string) {
	if e == nil {
		return "", ""
	}
	if page == 1 {
		return e.Input, e.Response
	}
	idx := page - 2 // 第 1 页是 llm_round
	if idx < 0 || idx >= len(e.ToolCalls) {
		return "", ""
	}
	tc := &e.ToolCalls[idx]
	call = tc.Name
	if len(tc.Arguments) > 0 {
		if b, err := json.Marshal(tc.Arguments); err == nil {
			call = tc.Name + " " + string(b)
		}
	} else if tc.RawArguments != "" {
		call = tc.Name + " " + tc.RawArguments
	}
	// 配对结果
	if tc.CallID != "" {
		for i := range e.ToolResults {
			if e.ToolResults[i].CallID == tc.CallID {
				return call, e.ToolResults[i].Output
			}
		}
	}
	for i := range e.ToolResults {
		if e.ToolResults[i].Name == tc.Name {
			return call, e.ToolResults[i].Output
		}
	}
	return call, ""
}

// PageCount 返回本事件的页数（1 个 llm_round + N 个 tool_round）。
func (c *RelevanceContext) PageCount(e *ContextEvent) int {
	if e == nil {
		return 0
	}
	return 1 + len(e.ToolCalls)
}

// evictPagesLocked 在单帧超预算时，按相似度剔除页（标注 inactive，不删数据）。
// ⚠️ 调用方**必须已持 c.mu**（它内部会 save/computeVector）。
//
//	召回时对段内每个页计算相似度，单条段超限时，
//	按相似度"剔除"相似度最低的页（toolcall 与其 result），
//	实际标注为 inactive，不渲染为消息
//
// ## 三条不能违反的约束
//  1. **最小单位是页**：call 与 result 同进同出。只剔一侧会让渲染破配对，
//     上游立刻 400（这不是洁癖，是硬协议要求）。
//  2. **llm_round 永不剔除**：第 1 页是"用户说了什么 + 模型答了什么"。
//     剔掉它，这一帧就只剩工具流水，模型无法理解上下文在讲什么。
//  3. **剔除是标注**：数据留在原位，可随时恢复（InactivePages 清空即恢复）。
//
// 返回本次新剔除的页数。
func (c *RelevanceContext) EvictPagesLocked(e *ContextEvent, budgetTokens int, query string) int {
	if e == nil || budgetTokens <= 0 || query == "" {
		return 0
	}
	evicted := 0
	for {
		total := EventTokens(*e)
		if total <= budgetTokens {
			break
		}
		// 候选：所有仍生效的工具页（第 1 页受保护）
		type cand struct {
			page  int
			score float64
		}
		var cands []cand
		for p := 2; p <= c.PageCount(e); p++ {
			if ContainsInt(e.InactivePages, p) {
				continue
			}
			cands = append(cands, cand{p, 0})
		}
		if len(cands) == 0 {
			// 只剩 llm_round 仍超限 —— 不能靠剔页解决，
			// 交给上层（按帧归档 / 超页恢复）。这里明确停手，不空转。
			break
		}

		queryDense, queryFP := c.QueryDenseFor(query)
		queryVec := c.VectorizeClean(query)
		for i := range cands {
			cands[i].score = c.PageSimilarity(e, cands[i].page, queryDense, queryFP, queryVec)
		}
		sort.Slice(cands, func(i, j int) bool { return cands[i].score < cands[j].score })

		victim := cands[0].page
		e.InactivePages = append(e.InactivePages, victim)
		sort.Ints(e.InactivePages)
		evicted++
		log.Printf("[context] frame %s over budget (%d > %d): evicted page %d "+
			"(score=%.3f, %d pages remain active)",
			e.ID, total, budgetTokens, victim, cands[0].score, c.PageCount(e)-len(e.InactivePages))
	}
	if evicted > 0 {
		// 剔除改变了这一帧的渲染内容 ⇒ 向量必须重算。
		// 不重算的话，下一轮召回仍按"整帧含被剔页"的向量打分，
		// 剔除等于没生效（相似度还带着已隐藏内容的分量）。
		c.ComputeVector(e)
		c.save()
	}
	return evicted
}

// 召回期的「先估算、再剔除」

func EstimateColdEventTokens(d *model.ColdDoc) int {
	if d == nil {
		return 0
	}
	if len(d.Events) == 0 {
		return kit.EstimateTokens(d.Content) + 40
	}
	total := 0
	for i := range d.Events {
		ev := &d.Events[i]
		input, response, reasoning, _ := colddoc.InOutWithReasoning(ev)
		n := kit.EstimateTokens(input) + kit.EstimateTokens(response) +
			kit.EstimateTokens(reasoning) + 40
		for _, tr := range ev.ToolResults {
			n += kit.EstimateTokens(tr.Output)
		}
		for _, tc := range ev.ToolCalls {
			n += kit.EstimateTokens(tc.Name)
			if len(tc.Arguments) > 0 {
				if b, err := json.Marshal(tc.Arguments); err == nil {
					n += kit.EstimateTokens(string(b))
				}
			} else if tc.RawArguments != "" {
				n += kit.EstimateTokens(tc.RawArguments)
			}
		}
		total += n
	}
	return total
}

// PlanColdRecall estimates the batch recall cost and trims it to budget:
//  1. evict the globally least similar tool pages first (per event);
//  2. if every tool page is evicted and the batch is still over budget,
//     skip whole least-relevant documents (they remain in L2, never partially
//     restored) until the planned recall fits.
//
// Inactive pages are a render-time mark, not a deletion. Page 1 (llm_round)
// is never evicted: a frame with only tool traffic loses its meaning.
func (c *RelevanceContext) PlanColdRecall(docs []*model.ColdDoc, query string, budget int) ColdRecallPlan {
	plan := ColdRecallPlan{
		Docs:   docs,
		Evict:  map[string]map[int][]int{},
		Skip:   map[string]bool{},
		Budget: budget,
	}
	if len(docs) == 0 {
		return plan
	}

	docNeed := make([]int, len(docs))
	for i, d := range docs {
		docNeed[i] = EstimateColdEventTokens(d)
		plan.Need += docNeed[i]
	}
	plan.OriginalNeed = plan.Need
	if budget <= 0 {
		if plan.Need > 0 {
			plan.Over = true
			for _, d := range docs {
				if d != nil {
					plan.Skip[d.ID] = true
				}
			}
		}
		plan.Need = 0
		return plan
	}
	if plan.Need <= budget {
		return plan
	}

	type pageCand struct {
		docIdx   int
		eventIdx int
		page     int
		tokens   int
		score    float64
	}
	queryDense, queryFP := c.QueryDenseFor(query)
	queryVec := c.VectorizeClean(query)

	var pool []pageCand
	for di, d := range docs {
		if d == nil || len(d.Events) == 0 {
			continue
		}
		for ei := range d.Events {
			ev := &d.Events[ei]
			for page := 2; page <= 1+len(ev.ToolCalls); page++ {
				pool = append(pool, pageCand{
					docIdx:   di,
					eventIdx: ei,
					page:     page,
					tokens:   PageTokens(ev, page),
				})
			}
		}
	}
	for i := range pool {
		d := docs[pool[i].docIdx]
		pool[i].score = ColdPageSimilarity(c, d, pool[i].eventIdx, pool[i].page,
			queryDense, queryFP, queryVec)
	}
	sort.Slice(pool, func(i, j int) bool {
		if pool[i].score != pool[j].score {
			return pool[i].score < pool[j].score
		}
		if pool[i].docIdx != pool[j].docIdx {
			return pool[i].docIdx < pool[j].docIdx
		}
		if pool[i].eventIdx != pool[j].eventIdx {
			return pool[i].eventIdx < pool[j].eventIdx
		}
		return pool[i].page < pool[j].page
	})

	need := plan.Need
	for _, p := range pool {
		if need <= budget {
			break
		}
		d := docs[p.docIdx]
		byEvent := plan.Evict[d.ID]
		if byEvent == nil {
			byEvent = map[int][]int{}
			plan.Evict[d.ID] = byEvent
		}
		byEvent[p.eventIdx] = append(byEvent[p.eventIdx], p.page)
		need -= p.tokens
		docNeed[p.docIdx] -= p.tokens
		if docNeed[p.docIdx] < 0 {
			docNeed[p.docIdx] = 0
		}
		if need < 0 {
			need = 0
		}
		plan.Over = true
	}

	// Still over budget after every token page is gone: drop whole documents
	// from the lowest relevance end and leave them untouched in L2.
	for di := len(docs) - 1; di >= 0 && need > budget; di-- {
		d := docs[di]
		if d == nil || plan.Skip[d.ID] || docNeed[di] <= 0 {
			continue
		}
		plan.Skip[d.ID] = true
		delete(plan.Evict, d.ID)
		need -= docNeed[di]
		if need < 0 {
			need = 0
		}
		plan.Over = true
	}

	for _, byEvent := range plan.Evict {
		for ei := range byEvent {
			sort.Ints(byEvent[ei])
		}
	}
	plan.Need = need
	return plan
}

// recallBudget 返回本次召回可用的 token 预算。
// 取 ContextTokens 减去**当前时间线已占用**：
// 召回内容与已有事件要一起渲染进同一个窗口，
// 只看整窗会在"加上原有内容"之后才发现爆了。
// 下限保护：至少给 1/4 的 ContextTokens。
// 否则时间线已接近满窗时，预算变成 0 或负数 ——
// 那样**任何**召回都会被判超预算而全部剔空，等于召不回来。

func CountPlanPages(evict map[string]map[int][]int) int {
	n := 0
	for _, byEvent := range evict {
		for _, pages := range byEvent {
			n += len(pages)
		}
	}
	return n
}

// pageTokens 估算一页渲染后的 token（call 侧 + result 侧）。
func PageTokens(ev *model.ColdEvent, page int) int {
	if page == 1 {
		in, resp, reasoning, _ := colddoc.InOutWithReasoning(ev)
		return kit.EstimateTokens(in) + kit.EstimateTokens(resp) +
			kit.EstimateTokens(reasoning)
	}
	idx := page - 2
	if idx < 0 || idx >= len(ev.ToolCalls) {
		return 0
	}
	tc := &ev.ToolCalls[idx]
	n := kit.EstimateTokens(tc.Name)
	if len(tc.Arguments) > 0 {
		if b, err := json.Marshal(tc.Arguments); err == nil {
			n += kit.EstimateTokens(string(b))
		}
	} else if tc.RawArguments != "" {
		n += kit.EstimateTokens(tc.RawArguments)
	}
	if res, ok := ColdToolResult(ev, tc); ok {
		n += kit.EstimateTokens(res)
	}
	return n
}

// coldToolResult 按 CallID（退化到名字）配对工具结果。
func ColdToolResult(ev *model.ColdEvent, tc *model.ToolCallItem) (string, bool) {
	if tc.CallID != "" {
		for i := range ev.ToolResults {
			if ev.ToolResults[i].CallID == tc.CallID {
				return ev.ToolResults[i].Output, true
			}
		}
	}
	for i := range ev.ToolResults {
		if ev.ToolResults[i].Name == tc.Name {
			return ev.ToolResults[i].Output, true
		}
	}
	return "", false
}

// coldPageSimilarity 算 coldcontext 某一页与查询的相似度（页内两侧取最大值）。
// ★ 页由 (eventIdx, pageSeq) 唯一确定，**不能只用 pageSeq**。
func ColdPageSimilarity(c *RelevanceContext, d *model.ColdDoc, eventIdx, page int,
	queryDense []float64, queryFP string, queryVec map[string]float64) float64 {
	if d == nil || eventIdx < 0 || eventIdx >= len(d.Events) {
		return 0
	}
	ev := &d.Events[eventIdx]
	best := math.Inf(-1)
	score := func(text string) {
		if strings.TrimSpace(text) == "" {
			return
		}
		if len(queryDense) > 0 && queryFP != "" {
			if v, ok := c.VectorForText(text); ok && len(v) == len(queryDense) {
				if s := c.DenseSimilarity(queryDense, v); s > best {
					best = s
				}
				return
			}
		}
		if s := semantic.Cosine(queryVec, c.VectorizeClean(text)); s > best {
			best = s
		}
	}
	if page == 1 {
		in, resp, _ := colddoc.InOut(ev)
		score(in)
		score(resp)
	} else {
		idx := page - 2
		if idx < 0 || idx >= len(ev.ToolCalls) {
			return 0
		}
		tc := &ev.ToolCalls[idx]
		score(tc.Name)
		if len(tc.Arguments) > 0 {
			if b, err := json.Marshal(tc.Arguments); err == nil {
				score(string(b))
			}
		}
		if res, ok := ColdToolResult(ev, tc); ok {
			score(res)
		}
	}
	if math.IsInf(best, -1) {
		return 0
	}
	return best
}

// queryDenseFor 取查询的稠密向量（与 PruneWithProtected 同构）。
func (c *RelevanceContext) QueryDenseFor(query string) ([]float64, string) {
	if c.denseSpace == nil || !c.denseSpace.Loaded() {
		return nil, ""
	}
	dv, err := c.denseSpace.VectorizeDense(query)
	if err != nil || len(dv) == 0 {
		return nil, ""
	}
	return dv, c.denseSpace.Fingerprint()
}

// ProtectedCount 返回配置给的保护条数**上限**（实际值见 effectiveProtectedCount）。
func (c *RelevanceContext) ProtectedCount() int {
	if c == nil || c.protectedCount <= 0 {
		return kit.DefaultProtectedCount
	}
	return c.protectedCount
}

// SetSecretStore 注入变量库（装配期由 Agent 调用）。
func (c *RelevanceContext) SetSecretStore(s kernelapi.SecretStore) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.secretStore = s
	c.mu.Unlock()
}

func NewRelevanceContext(savePath string, embedder Embedder) *RelevanceContext {
	rc := &RelevanceContext{
		embedder:       embedder,
		savePath:       savePath,
		protectedCount: kit.DefaultProtectedCount,
	}
	if savePath != "" {
		rc.load()
	}
	return rc
}

// SetDenseSpace 注入稠密多模态向量空间。配置后 L0 相关性裁剪可用稠密向量
// 余弦（与媒体检索、文档检索共享同一空间），未配置时退化到稀疏词向量。
// 注入时**回填已有事件**的稠密向量。为什么必须回填：NewRelevanceContext 先
// load()、再 SetDenseSpace，载入时 c.denseSpace 还是 nil，旧事件只算了稀疏
// 向量；若这里只赋值不回填，Prune 里旧事件因 DenseFP 为空、长度不符而全部
// 走稀疏余弦，新事件走稠密余弦 —— 同一次排序里两种尺度混排，谁留下谁归档
// 取决于事件新旧而非相关性。对齐 DocStore.BuildDenseIndex 的做法。
// 注意 DenseVec/DenseFP 刻意不持久化（json:"-"）：这是每次启动一次性重算的
// 缓存，不落盘，因此这里也不需要 Save。
func (c *RelevanceContext) SetDenseSpace(ds vector.MultimodalEmbedder) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.denseSpace = ds
	if ds == nil || !ds.Loaded() {
		return
	}
	fp := ds.Fingerprint()
	dim := ds.Dim()
	filled := 0
	for _, evt := range c.events {
		if evt == nil {
			continue
		}
		if evt.DenseFP == fp && len(evt.DenseVec) == dim {
			continue
		}
		c.ComputeVector(evt)
		filled++
	}
	if filled > 0 {
		log.Printf("[agent] context dense backfill: %d events", filled)
	}
}

func (c *RelevanceContext) SetToolDefLookup(fn func(name string) *sdk.ToolDef) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.toolDefLookup = fn
}

func (c *RelevanceContext) SetChannelDefLookup(fn func(name string) (sdk.ChannelDef, bool)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.channelDefLookup = fn
}

func (c *RelevanceContext) load() {
	data, err := os.ReadFile(c.savePath)
	if err != nil {
		return
	}
	var events []*ContextEvent
	if err := json.Unmarshal(data, &events); err != nil {
		return
	}
	for _, evt := range events {
		c.ComputeVector(evt)
	}
	c.events = events
}

func TextForVector(evt *ContextEvent, toolDefLookup func(name string) *sdk.ToolDef, channelDefLookup func(name string) (sdk.ChannelDef, bool)) string {
	// 事件自带 NoMemory（coldcontext_query 回填的历史事件）：不进计算层。
	// 为什么回填事件不参与计算：它们的内容刚刚在 L2 里被向量化过一次，
	// 再算一次只会让"同一内容"在向量空间里被重复加权。但它们**照常归档**。
	if evt.NoMemory {
		return ""
	}
	var text string
	switch {
	case evt.Source == "agent" && evt.Response != "":
		text = evt.Response
	case evt.Source == "cold_storage":
		text = evt.Input + " " + evt.Response
	default:
		text = evt.Input
	}

	// ★ 思维链参与 L1 相关性打分。
	// 为何应当包含：L1 裁剪是拿**当前输入**给每条历史事件打分，决定哪些
	// 留在窗口里。而关键线索常只在思考里：
	//	用户其实要的是 A 不是 B ⇒ 所以先查 C ⇒ （回复里只说"已查到")。
	// 只看 Response 会把这轮判成"与当前输入无关"而剔掉，下一轮就得重查。
	// 思考内容正是“为什么这条历史相关”的真实依据。
	// ★ 边界（为何这与“思维链不进长期记忆”不矛盾）：
	// 所以思维链可以参与前者，但**不**进后者。冷化时它随事件一起
	// 离开 L1，不会被制成文本块、不被蒸馏成三元组。
	// 放长在 Cleaner **之前**：与 Response 同路也过清理（同是模型产出，
	// 没有理由一个洗一个不洗）。
	if evt.ReasoningContent != "" {
		if text == "" {
			text = evt.ReasoningContent
		} else {
			text = text + "\n" + evt.ReasoningContent
		}
	}

	// 计算层：应用输入通道的 Cleaner（不改原文，仅在计算层清洗）
	if channelDefLookup != nil {
		if chDef, ok := channelDefLookup(evt.Source); ok && chDef.Cleaner != nil {
			text = chDef.Cleaner(text)
		}
		if chDef, ok := channelDefLookup(evt.Source); ok && chDef.NoMemory {
			return ""
		}
	}

	// 计算层：附加工具输出，NoMemory 跳过，其余经 Cleaner 过滤
	{
		noMemory := make(map[string]bool)
		for _, tr := range evt.ToolResults {
			// ① 插件工具（含 proc 桥）：走 StageHost 的 ToolDef 声明
			if toolDefLookup != nil {
				if def := toolDefLookup(tr.Name); def != nil && def.NoMemory {
					noMemory[tr.Name] = true
					continue
				}
			}
			// ② 内置工具（core 自己的 switch 分派）：走包级声明表。
			// ★ coldcontext_query 属于这一类 —— 它的返回值含被召回事件的正文片段，
			//   而那些正文已在记忆体系里（来自 L2/L3）。若返回值再参与向量化
			//   与蒸馏，就是把同一内容重新注入记忆，与「回填事件不再归档」
			//   构成同一个自激回路的两个入口。
			if noMemoryOf(tr.Name) {
				noMemory[tr.Name] = true
			}
		}
		for _, tr := range evt.ToolResults {
			if noMemory[tr.Name] {
				continue
			}
			cleaned := tr.Output
			if toolDefLookup != nil {
				if def := toolDefLookup(tr.Name); def != nil && def.Cleaner != nil {
					cleaned = def.Cleaner(cleaned)
				}
			}
			text += " " + cleaned
		}
	}

	// ★ 文本清洗（原 `memory.CleanText`）在基座内联实现：它是**三行纯字符串
	//   操作**（去首尾逗号与空白），为它开一个注入面是过度设计；
	//   而为它 import `internal/memory`（带 SQLite）才是真问题。
	return cleanVectorText(text)
}

// cleanVectorText 是向量化前的文本清洗（去首尾标点与空白）。
// 与 `internal/memory.CleanText` 的规则**逐字一致**（那边也转调本函数 —— 见下）。
func cleanVectorText(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	text = strings.TrimPrefix(text, "，")
	text = strings.TrimPrefix(text, "，")
	return strings.TrimSpace(text)
}

// toolOutputClean 根据工具定义的 NoMemory/Cleaner 清洗输出，用于计算层。
// 返回 "" 表示跳过（NoMemory），否则返回清洗后文本（Cleaner 或原文）。
func (c *RelevanceContext) toolOutputClean(name, output string) string {
	if c.toolDefLookup == nil {
		return output
	}
	def := c.toolDefLookup(name)
	if def == nil {
		return output
	}
	if def.NoMemory {
		return ""
	}
	if def.Cleaner != nil {
		return def.Cleaner(output)
	}
	return output
}

// inputChannelClean 根据输入通道的 Def 清洗输入文本，用于计算层。
func (c *RelevanceContext) inputChannelClean(source, input string) string {
	if c.channelDefLookup == nil {
		return input
	}
	chDef, ok := c.channelDefLookup(source)
	if !ok {
		return input
	}
	if chDef.Cleaner != nil {
		return chDef.Cleaner(input)
	}
	return input
}

// channelCleanerForDoc 返回 ChannelCleaner，使 document 包在存档时能按来源查找 Cleaner。
func (c *RelevanceContext) channelCleanerForDoc() kernelapi.ChannelCleaner {
	if c.channelDefLookup == nil {
		return nil
	}
	return func(source string) func(string) string {
		chDef, ok := c.channelDefLookup(source)
		if !ok {
			return nil
		}
		return chDef.Cleaner
	}
}

func (c *RelevanceContext) ComputeVector(evt *ContextEvent) {
	text := TextForVector(evt, c.toolDefLookup, c.channelDefLookup)
	// 稀疏向量始终计算（TF-IDF/fastText，退化时仍可用）
	if text != "" {
		evt.Vector = c.Vectorize(text)
	}
	// 稠密向量：文本向量 ⊕ 本事件持有的一等记忆块媒体向量（同一统一空间）。
	// 只有媒体的输入（无文本）也要有可比较的坐标，因此不再按 text=="" 提前返回。
	if c.denseSpace != nil && c.denseSpace.Loaded() {
		fp := c.denseSpace.Fingerprint()
		var parts [][]float64
		if text != "" {
			if dv, err := c.denseSpace.VectorizeDense(text); err == nil && len(dv) > 0 {
				parts = append(parts, dv)
			}
		}
		for _, b := range evt.Blocks {
			// 只融合同指纹的块向量：另一套坐标系的向量混进来会算出
			// 两边都不像的方向。
			if len(b.Vector) > 0 && b.Fingerprint == fp {
				parts = append(parts, b.Vector)
			}
		}
		evt.DenseVec = vector.FuseVectors(parts...)
		evt.DenseFP = fp
	}
}

func (c *RelevanceContext) Save() error {
	if c.savePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(c.savePath), 0755); err != nil {
		return err
	}
	data, err := json.Marshal(c.events)
	if err != nil {
		return err
	}
	return os.WriteFile(c.savePath, data, 0644)
}

// Append 追加一条事件。
// ★ 这里是**持久化记忆的唯一咽喉**：全部 5 处写 context 的调用都经过它（另一处 InsertByTimestamp 同样处理）。
func (c *RelevanceContext) SnapshotEvents() []*ContextEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]*ContextEvent, len(c.events))
	copy(out, c.events)
	return out
}

func (c *RelevanceContext) Append(evt ContextEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.scrubEventSecrets(&evt)
	c.ComputeVector(&evt)
	c.events = append(c.events, &evt)

	// 认领"先落盘、后进 L1"的超长工具结果记录（已在锁内，直接操作）。
	// 为什么挂在 Append 而不是各调用点：Append 是事件进入 L1 的唯一咽喉
	// （task.go 有三处调用），散点调用必然漏一条路径——那一条上的句柄
	// 就永久悬空（模型拿到 event_id 去读得到"未找到"）。
	c.ClaimPendingToolResultsLocked(&evt)

	c.save()
}

// claimPendingToolResultsLocked 是 claimPendingToolResults 的持锁版本，
// 供 Append/InsertByTimestamp 这类已持锁的路径调用。
func (c *RelevanceContext) ClaimPendingToolResultsLocked(evt *ContextEvent) {
	if c == nil || evt == nil || evt.ID == "" || len(c.pendingToolResults) == 0 {
		return
	}
	if sts, ok := c.pendingToolResults[evt.ID]; ok {
		evt.ToolResultStores = append(evt.ToolResultStores, sts...)
		delete(c.pendingToolResults, evt.ID)
		c.dirty = true
	}
}

func (c *RelevanceContext) InsertByTimestamp(evt ContextEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.scrubEventSecrets(&evt) // 同 Append：咽喉处拦截
	c.ComputeVector(&evt)
	c.ClaimPendingToolResultsLocked(&evt) // 同 Append：认领待登记的落盘记录

	idx := sort.Search(len(c.events), func(i int) bool {
		return c.events[i].Timestamp.After(evt.Timestamp)
	})

	c.events = append(c.events, nil)
	copy(c.events[idx+1:], c.events[idx:])
	c.events[idx] = &evt

	c.save()
}

func (c *RelevanceContext) save() error {
	if c.savePath == "" {
		return nil
	}
	if !c.dirty {
		c.dirty = true
		if c.saveTimer == nil {
			c.saveTimer = time.AfterFunc(contextFlushInterval, c.Flush)
		} else {
			c.saveTimer.Reset(contextFlushInterval)
		}
	}
	return nil
}

func (c *RelevanceContext) Flush() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.dirty {
		return
	}
	data, err := json.Marshal(c.events)
	if err != nil {
		return
	}
	if err := os.WriteFile(c.savePath, data, 0644); err != nil {
		return
	}
	c.dirty = false
}

// scoredEvent 是 Prune 里按相关度排序的事件。
// 提为包级类型：Prune 需要把待归档列表传给后续处理。
type scoredEvent struct {
	event *ContextEvent
	score float64
	idx   int
}

// pCount <= 0 时用protectedCount 上限。调用方（pruneByQuery）传
// effectiveProtectedCount，按预算收紧后的值。
func (c *RelevanceContext) Prune(currentInput string, topK int, coldcontextStore kernelapi.DocStore) int {
	return c.PruneWithProtected(currentInput, topK, coldcontextStore, 0)
}

// resetInactivePagesLocked 清空所有事件的剔除标记（调用方须持锁）。
// 剔除是渲染期的临时决定，不是记忆属性 —— 见 ContextEvent.InactivePages 的注释。
func (c *RelevanceContext) ResetInactivePagesLocked() {
	for _, e := range c.events {
		if e != nil && len(e.InactivePages) > 0 {
			e.InactivePages = nil
		}
	}
}

// PruneWithProtected 是带显式保护条数的 Prune。
func (c *RelevanceContext) PruneWithProtected(currentInput string, topK int, coldcontextStore kernelapi.DocStore, pCount int) int {
	c.mu.Lock()
	defer c.mu.Unlock()

	// ★ 每次 Prune 都重置剔除标记。
	// 放在函数最前面（包括提前返回的那条路径之前）：只要 Prune 被调用，
	// 就说明窗口被重新规划过，旧标记一律失效。
	c.ResetInactivePagesLocked()

	if len(c.events) <= topK {
		return 0
	}

	if pCount <= 0 {
		pCount = c.ProtectedCount()
	}
	if pCount > len(c.events) {
		pCount = len(c.events)
	}
	protected := c.events[len(c.events)-pCount:]
	candidates := c.events[:len(c.events)-pCount]

	if len(candidates) == 0 {
		return 0
	}

	// 优先使用稠密向量余弦（与媒体/文档共享空间）；退化到稀疏词向量。
	var queryDense []float64
	useDense := false
	queryFP := ""
	if c.denseSpace != nil && c.denseSpace.Loaded() {
		if dv, err := c.denseSpace.VectorizeDense(currentInput); err == nil {
			queryDense = dv
			queryFP = c.denseSpace.Fingerprint()
			useDense = true
		}
	}
	queryVec := c.VectorizeClean(currentInput)

	scoredEvents := make([]scoredEvent, len(candidates))
	for i, evt := range candidates {
		var score float64
		// 只在同一统一空间内比稠密余弦：换了模型/维度后旧事件的向量
		// 属于另一个坐标系，拿来比会得到无意义的分数。
		if useDense && evt.DenseFP == queryFP && len(evt.DenseVec) == len(queryDense) {
			score = c.DenseSimilarity(queryDense, evt.DenseVec)
		} else {
			score = semantic.Cosine(queryVec, evt.Vector)
		}
		scoredEvents[i] = scoredEvent{event: evt, score: score, idx: i}
	}

	sort.Slice(scoredEvents, func(i, j int) bool {
		return scoredEvents[i].score > scoredEvents[j].score
	})

	keepCount := topK - len(protected)
	if keepCount < 0 {
		keepCount = 0
	}
	keep := scoredEvents
	if len(keep) > keepCount {
		keep = keep[:keepCount]
	}
	archive := scoredEvents[keepCount:]

	c.events = make([]*ContextEvent, 0, len(keep)+len(protected))
	for _, s := range keep {
		c.events = append(c.events, s.event)
	}
	c.events = append(c.events, protected...)

	sort.Slice(c.events, func(i, j int) bool {
		return c.events[i].Timestamp.Before(c.events[j].Timestamp)
	})

	archived := 0
	// ★ 回填事件（NoMemory）**照常归档** —— 这是数据不丢的关键。
	// 自激的入口不在"归档"这一侧，而在"重新计算向量"那一侧 ——
	// 那已经由 textForVector 里 `if evt.NoMemory { return "" }` 挡住。
	if coldcontextStore != nil && len(archive) > 0 {
		entries := make([]model.ContextEntry, len(archive))
		for i, s := range archive {
			entries[i] = model.ContextEntry{
				Timestamp: s.event.Timestamp,
				Source:    s.event.Source,
				Content:   s.event.Input,
				Response:  s.event.Response,
				// ★ NoMemory 声明必须一路带到 L2。
				//   声明说的是「不参与记忆计算」，而 L3 蒸馏会拿 L2 的原文
				//   重新跑一遍三元组抽取。声明在 L2 边界断掉 ⇒ 同一段内容
				//   第一次蒸馏被挡、第二次被放行 ⇒ 声明等于失效。
				NoMemory: s.event.NoMemory,
				// ★ 思考内容必须随事件进 L2。
				ReasoningContent: s.event.ReasoningContent,
				ToolResults:      convertToolResults(s.event.ToolResults),
				ToolCalls:        toolCallItemsToDoc(s.event.ToolCalls),
				Blocks:           append([]model.MemoryBlock(nil), s.event.Blocks...),
			}
		}
		doc, err := coldcontextStore.ContextToColdContext("context_archived", entries, c.embedder, nil, c.toolOutputClean, c.channelCleanerForDoc())
		if err == nil && doc != nil {
			archived = len(entries)
			// 一等记忆块的迁移：块随归档事件离开 L0、进入 L2。
			// 迁移的是块本身（ID 不变、只换持有层），不是复制也不是保活引用；
			// 因此归档后清空源事件的块，确保同一块不同时留在两层。
			for _, s := range archive {
				if s.event != nil {
					s.event.Blocks = nil
				}
			}
			// 超长工具结果全文同样**跟随事件**离开 L1，不单独过期。
			// 与 Blocks 一致：块迁移到 L2（块本身进 doc），而全文是纯现场物料、不进 doc，所以这里直接删目录。
			for _, s := range archive {
				if s.event != nil && s.event.ID != "" && len(s.event.ToolResultStores) > 0 {
					c.purgeToolResultDir(s.event.ID)
					s.event.ToolResultStores = nil
				}
			}
		}
	}

	c.save()

	return archived
}

func (c *RelevanceContext) Format() string {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.events) == 0 {
		return ""
	}

	var sb strings.Builder
	sb.WriteString("【近期事件】\n")
	for _, e := range c.events {
		sb.WriteString(fmt.Sprintf("[%s] %s: %s", e.Timestamp.Format("15:04:05"), e.Source, e.Input))
		if e.Response != "" {
			sb.WriteString(fmt.Sprintf(" → %s", truncateStr(e.Response, 80)))
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

func (c *RelevanceContext) Recent(n int) []ContextEvent {
	c.mu.Lock()
	defer c.mu.Unlock()

	if n <= 0 || n > len(c.events) {
		n = len(c.events)
	}
	result := make([]ContextEvent, n)
	for i, evt := range c.events[len(c.events)-n:] {
		result[i] = *evt
	}
	return result
}

// Blocks 返回当前上下文持有的一等记忆块（供跨层存活判定）。
// 迁移后源事件已被清空，因此这里只会拿到真正属于 L0 的块。
func (c *RelevanceContext) Blocks() []model.MemoryBlock {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []model.MemoryBlock
	for _, e := range c.events {
		out = append(out, e.Blocks...)
	}
	return out
}

// 这是**压缩上下文**（保留语义）的机械原语：不归档、不写任何记忆，直接丢弃旧事件。
// 用于轻量内核（驻留子）：它没有 doc 记忆与记忆整理流水线，压缩只能是"保留最近的"。
func (c *RelevanceContext) TrimKeepRecent(n int) int {
	c.mu.Lock()
	if n < 1 {
		n = 1
	}
	if len(c.events) <= n {
		c.mu.Unlock()
		return 0
	}
	dropped := len(c.events) - n
	kept := make([]*ContextEvent, n)
	copy(kept, c.events[dropped:])
	c.events = kept
	c.dirty = true
	c.mu.Unlock()
	c.save()
	return dropped
}

func (c *RelevanceContext) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.events)
}

// tokenAt 返回第 i 条事件的 token 成本（O(1)：只算那一条，不复制整窗）。
// ★ 对外只经 Agent.TokenOf 暴露：类型侧策略要逐条成本，但不该拿上下文句柄。
func (c *RelevanceContext) TokenAt(i int) (int, bool) {
	c.mu.Lock()
	if i < 0 || i >= len(c.events) {
		c.mu.Unlock()
		return 0, false
	}
	evt := *c.events[i]
	c.mu.Unlock()
	return EventTokens(evt), true
}

// toolCallItemsToDoc 把 L1 的工具调用记录转成 L2 类型。
// ★ 名字刻意不与 process.go 的 convertToolCalls 冲突：那个是
// api.ToolCall → sdk.ToolCall（跨进程边界），本函数是 L1 → L2（跨记忆层）。
// 两者语义不同，共用名字会让调用点看错。
// 必须逐字段搬运（而不是忽略）：L2 缺参数的话，回灌后「这一页的 call 侧
// 是空的」，段页式的配对校验与页化都失效。
func toolCallItemsToDoc(in []ToolCallItem) []model.ToolCallItem {
	if len(in) == 0 {
		return nil
	}
	out := make([]model.ToolCallItem, len(in))
	for i, tc := range in {
		out[i] = model.ToolCallItem{
			CallID:       tc.CallID,
			Name:         tc.Name,
			Arguments:    tc.Arguments,
			RawArguments: tc.RawArguments,
		}
	}
	return out
}

// convertToolResults 把 L1 的工具结果转成 L2 类型。
// ★ CallID 必须搬。
// 这类错误的共同点是「加字段时只改结构、不改搬运函数」——
// 结构体里字段看起来都在，真跑一遍才发现在某一段路上被丢了。
func convertToolResults(items []ToolResultItem) []model.ToolResultItem {
	if items == nil {
		return nil
	}
	result := make([]model.ToolResultItem, len(items))
	for i, item := range items {
		result[i] = model.ToolResultItem{
			CallID: item.CallID,
			Name:   item.Name,
			Output: item.Output,
		}
	}
	return result
}

// ── 超长工具结果全文的持久化（记忆面 IO 的合法落点）──────────────────
// 放这里而不是 toolresult_store.go：本包有架构守卫
// 相关行为，内核除「记忆面持久化」（本文件）外不得
// 做本地文件读。工具结果全文落盘本质是"记住一份东西"，属同一职责。

// persistToolResult 把正文写入事件目录，返回元信息。
func (c *RelevanceContext) PersistToolResult(evtID, tool, text string) (*ToolResultStore, error) {
	if c == nil {
		return nil, fmt.Errorf("toolresult: context 为空")
	}
	if evtID == "" {
		return nil, fmt.Errorf("toolresult: evtID 为空（调用方须先分配事件 ID）")
	}
	base := filepath.Join(filepath.Dir(c.savePath), toolResultDirName, evtID)
	if err := os.MkdirAll(base, 0755); err != nil {
		return nil, fmt.Errorf("toolresult: 建目录 %s: %w", base, err)
	}

	name := fmt.Sprintf("tool_%d.txt", nextToolResultSeq(base))

	body := text
	truncated := 0
	if len(body) > toolResultStoreHardCap {
		truncated = len(body) - toolResultStoreHardCap
		body = body[:toolResultStoreHardCap]
	}
	if err := os.WriteFile(filepath.Join(base, name), []byte(body), 0644); err != nil {
		return nil, fmt.Errorf("toolresult: 写正文: %w", err)
	}

	return &ToolResultStore{
		Tool:           tool,
		File:           name,
		TotalBytes:     len(text),
		TotalLines:     strings.Count(body, "\n") + 1,
		TruncatedBytes: truncated,
	}, nil
}

// nextToolResultSeq 数出事件目录里已有的 tool_*.txt，返回下一个序号。
// 不用内存计数器：进程重启后计数器归零会覆盖旧文件。数目录是幂等的。
func nextToolResultSeq(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		var idx int
		if _, err := fmt.Sscanf(e.Name(), "tool_%d.txt", &idx); err == nil && idx >= n {
			n = idx + 1
		}
	}
	return n
}

// readToolResultBody 按字节区间读取正文。
// offset 从 0 开始；limit<=0 表示读到结尾。返回内容与「是否已到末尾」。
func (c *RelevanceContext) ReadToolResultBody(evtID string, st *ToolResultStore, offset, limit int) (string, bool, error) {
	if c == nil || st == nil {
		return "", true, fmt.Errorf("toolresult: 无记录")
	}
	if offset < 0 {
		offset = 0
	}
	p := filepath.Join(filepath.Dir(c.savePath), toolResultDirName, evtID, st.File)
	f, err := os.Open(p)
	if err != nil {
		if os.IsNotExist(err) {
			return "", true, fmt.Errorf("toolresult: 该结果已随事件淘汰（%s）", st.File)
		}
		return "", true, fmt.Errorf("toolresult: 打开正文: %w", err)
	}
	defer f.Close()

	if offset > 0 {
		if _, err := f.Seek(int64(offset), 0); err != nil {
			return "", true, fmt.Errorf("toolresult: 定位 %d: %w", offset, err)
		}
	}
	if limit <= 0 {
		limit = st.TotalBytes - offset
	}
	if limit < 0 {
		limit = 0
	}
	buf := make([]byte, limit)
	n, rerr := io.ReadFull(f, buf)
	if rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF {
		return "", true, fmt.Errorf("toolresult: 读取: %w", rerr)
	}
	out := string(buf[:n])
	atEnd := offset+n >= st.TotalBytes
	return out, atEnd, nil
}

// purgeToolResultDir 删除某事件的全文目录。
// 由 Prune 在事件离开 L1 时调用：全文跟随事件生命周期，不单独过期。
func (c *RelevanceContext) purgeToolResultDir(evtID string) {
	if c == nil || c.savePath == "" || evtID == "" {
		return
	}
	p := filepath.Join(filepath.Dir(c.savePath), toolResultDirName, evtID)
	if err := os.RemoveAll(p); err != nil {
		log.Printf("[agent] purge toolresult dir %s: %v", p, err)
	}
}

// ── 压缩支持（resident 的「压缩」= 摘要替换，不是截断丢弃） ──

// PlanCompaction 生成压缩计划：保留最近 keepRecent 条，其余进 Old。
// 注意它**不改动任何状态**——调用方拿到计划后可以安全地去做慢操作（调 LLM），
// 失败了就当没发生过。
func (c *RelevanceContext) PlanCompaction(keepRecent int) CompactPlan {
	if keepRecent < 1 {
		keepRecent = 1
	}
	evts := c.SnapshotEvents()
	plan := CompactPlan{Keep: keepRecent, Total: len(evts)}
	if len(evts) <= keepRecent {
		return plan
	}
	cut := len(evts) - keepRecent
	plan.Old = evts[:cut]
	plan.PrefixText = renderEventsForSummary(plan.Old)
	return plan
}

// ApplyCompaction 用一条**摘要事件**替换 Old 那一段。
// 语义（design §9「压成摘要 → 清处理表 → 子续用」）：
//   - 被压掉的 N 条不再存在于上下文（它们的**语义**留在摘要里）
//   - 摘要作为一条 system 事件排在保留段的**前面**，子下一轮就能看到
//
// 为什么按"时间戳 + 事件指针"定位而不是按下标：摘要生成期间（可能几十秒）上下文可能被 Append 追加新事件，下标会移。
func (c *RelevanceContext) ApplyCompaction(plan CompactPlan, summary string) int {
	if len(plan.Old) == 0 {
		return 0
	}
	dropSet := make(map[*ContextEvent]bool, len(plan.Old))
	for _, e := range plan.Old {
		dropSet[e] = true
	}

	// ★ 这里**不能**用 defer Unlock：本函数在中途（向量计算前）必须主动解锁，
	// 而 defer 会在返回时再解一次 ⇒ "unlock of unlocked mutex"。
	c.mu.Lock()

	kept := make([]*ContextEvent, 0, len(c.events)+1)
	removed := 0
	inserted := false
	for _, e := range c.events {
		if dropSet[e] {
			// 第一次遇到被压掉的事件时，就在这个位置插入摘要 —— 保持时间顺序
			// （摘要代表"那段被压掉的内容"，位置应在保留段之前）。
			if !inserted && summary != "" {
				kept = append(kept, newCompactionEvent(plan, summary))
				inserted = true
			}
			removed++
			continue
		}
		kept = append(kept, e)
	}
	if removed == 0 {
		c.mu.Unlock()
		return 0 // 期间上下文被别处改动过（如 Prune 已把它归档）—— 不重复处理
	}
	c.events = kept
	c.dirty = true
	// 把要算向量的那条事件带出锁外 —— 不能在这里算：
	// c.mu 是**不可重入**的 sync.Mutex，而 computeVector 依赖 c.toolDefLookup
	// 等字段（读锁内状态），在锁内再进出会死锁。
	// 向量计算还会调嵌入模型，持锁会拖住所有读者。
	var toVector *ContextEvent
	if inserted {
		for _, e := range c.events {
			if e.Source == compactionSource {
				toVector = e
				break
			}
		}
	}
	c.mu.Unlock()

	if toVector != nil {
		c.ComputeVector(toVector)
	}
	c.save()
	return removed
}

// compactionSource 是压缩摘要事件的来源标识（判定标准与渲染据此识别它）。
const compactionSource = "system/compaction"

// newCompactionEvent 构造摘要事件。调用方须持锁（append 到 c.events）。
func newCompactionEvent(plan CompactPlan, summary string) *ContextEvent {
	return &ContextEvent{
		Timestamp: time.Now(),
		Source:    compactionSource,
		Input:     fmt.Sprintf("[压缩摘要] 以下是此前 %d 条对话的摘要（原文已不在上下文中）：\n%s", len(plan.Old), summary),
		// 摘要本身是"背景说明"，不是用户说的话 ⇒ 不参与记忆写入，
		// 否则每次压缩都会往图库里灌一条假对话。
		NoMemory: true,
	}
}

// renderEventsForSummary 把一批事件渲染成供 LLM 摘要的纯文本。
// 口径：**尽量保留事实**（谁说了什么、调用了什么工具得到什么结论），
// 但工具结果只留摘要（它们是体积大头，且摘要不需要原始 HTML/JSON）。
func renderEventsForSummary(evts []*ContextEvent) string {
	var sb strings.Builder
	for _, e := range evts {
		if e == nil {
			continue
		}
		if t := strings.TrimSpace(e.Input); t != "" {
			fmt.Fprintf(&sb, "[用户] %s\n", truncateStr(t, compactionToolResultMaxRunes))
		}
		for _, tc := range e.ToolCalls {
			fmt.Fprintf(&sb, "[工具调用] %s\n", tc.Name)
		}
		if len(e.ToolResults) > 0 {
			parts := make([]string, 0, len(e.ToolResults))
			for _, tr := range e.ToolResults {
				parts = append(parts, fmt.Sprintf("%s→%s",
					tr.Name, truncateStr(strings.TrimSpace(tr.Output), compactionToolResultMaxRunes)))
			}
			fmt.Fprintf(&sb, "[工具结果] %s\n", strings.Join(parts, "；"))
		}
		if r := strings.TrimSpace(e.Response); r != "" {
			fmt.Fprintf(&sb, "[助手] %s\n", truncateStr(r, compactionToolResultMaxRunes))
		}
	}
	return sb.String()
}

// compactionToolResultMaxRunes 是喂给摘要器时单条工具结果的字符上限。
const compactionToolResultMaxRunes = 400

// vectorize / vectorizeClean 是**空安全的**词向量入口。
// ★ 为什么需要它们：共享词嵌入是可选装配（未注入时 `c.embedder == nil`）。
func (c *RelevanceContext) Vectorize(text string) map[string]float64 {
	return c.VectorizeBatch([]string{text})[0]
}

// VectorizeClean 是"先清洗再向量化"（向量化前的清洗规则与基座逐字一致）。
func (c *RelevanceContext) VectorizeClean(text string) map[string]float64 {
	return c.VectorizeBatch([]string{cleanVectorText(text)})[0]
}

// VectorizeBatch 一次算多句的稀疏向量（docs §3.4：批量是形状不是优化）。
// ★ 这是本包**唯一**与语义计算打交道的入口：
// 上层把候选文本收集起来、一次 call 拿到全部向量，再在自己这边做打分与
// 排序。逐条 in-loop 调用会把"计算"混进"业务循环"里，批量接口就被浪费了。
func (c *RelevanceContext) VectorizeBatch(texts []string) []map[string]float64 {
	if c == nil || c.embedder == nil || len(texts) == 0 {
		return make([]map[string]float64, len(texts))
	}
	return c.embedder.EmbedTexts(texts)
}

// EvictOversizedPages 是**页级剔除原语**：把「单条事件自己就超预算」的那些帧
// 按页标注剔除，返回剔除的页数与是否有缩减。
// ★ 为什么它是本包的方法而不是基座的函数：它要对 `events` 逐个持锁改
//
//	`InactivePages`，那是**实现的内部状态**。基座经本方法调用，
//	不直接碰字段。
func (c *RelevanceContext) EvictOversizedPages(budget int, query string) (evicted int, reduced bool) {
	if c == nil || budget <= 0 || query == "" {
		return 0, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.events {
		if e == nil {
			continue
		}
		if EventTokens(*e) <= budget {
			continue
		}
		n := c.EvictPagesLocked(e, budget, query)
		evicted += n
		if n > 0 {
			reduced = true
		}
	}
	return evicted, reduced
}

// EventsCopy 返回事件切片的**浅拷贝**（基座只读遍历用）。
func (c *RelevanceContext) EventsCopy() []*ContextEvent {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]*ContextEvent, len(c.events))
	copy(out, c.events)
	return out
}

// WithProtected 设置本帧现场的保护条数（构造期一次）。
func (c *RelevanceContext) WithProtected(n int) *RelevanceContext {
	if c != nil && n > 0 {
		c.protectedCount = n
	}
	return c
}

// SavePath 返回落盘目录（基座只读）。
func (c *RelevanceContext) SavePath() string {
	if c == nil {
		return ""
	}
	return c.savePath
}

// DenseSimilarity 计算两个稠密向量的余弦相似度。
// ★ 这个判定标准必须走**注入的适配器**，而不是包级函数：
// 度量口径属于"字在算"，而算的人是基座（`semantic.DenseCosine` 是它的
// 实现细节）。将来换度量（去中心化 / 归一化方式变化）时，类型不该跟着改。
func (c *RelevanceContext) DenseSimilarity(a, b []float64) float64 {
	if c == nil || c.embedder == nil {
		// 未装配 ⇒ 0（"算不出相似度"）。**不**退回包级函数：那会让
		// 类型重新认识度量的实现细节，而度量口径归基座。
		return 0
	}
	return c.embedder.DenseSimilarity(a, b)
}
