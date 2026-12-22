package memory

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi/model"
	"github.com/JianFeeeee/HologramAgent/internal/kernelapi/semantic"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// maxKeywordEntities 是单个关键词能取回的实体上限。
//
// 无上限时，一个宽关键词（"QQ"）会命中上百个实体并逐个参与深度扩展，
// 把一次召回变成一次全表扫描。
const maxKeywordEntities = 50

// maxRecallEntities 是**一次召回全局**的实体上限（跨所有关键词）。
//
// 实验结论（internal/memory 内的三方案对比，见 benchmark 记录）：排序不是瓶颈
// —— 目标实体在三种方案里都排#1。缺的是**全局上限**。
const maxRecallEntities = 20

// maxAdjacentRelations 是深度扩展里**每层**读取的关系上限。
const maxAdjacentRelations = 200

// maxFullRecallEntities 是「无关键词全量读取」路径的实体上限。
// 该路径只服务于内部整备（Indexer.Sync / 实体合并检测），并非用户检索；
// 无上限时一张大图会被整表 read 进内存。超限时 GraphDB.Recall 会记日志。
const maxFullRecallEntities = 10000

type GraphDB struct {
	db     *sql.DB
	mu     sync.RWMutex
	dbPath string

	// onAccess 是**图读写钩子**（可为 nil），由 hookMu 保护。
	//
	// ❗为什么埋在图数据库而不是各调用方：图读写散在 26 个方法与 180+ 个
	// db 调用点上，让每个调用方自己上报必然漏发。而**图数据库自己就知道
	// 它碰了哪些块 ID** —— 这正是星图需要的。
	//
	// 钩子只上报**事实**（op / 块 ID / 工具名），不关心消费者是谁；
	// 内核把它接到 events.Bus，CLI 工具不接（nil 即静默跳过）。
	hookMu   sync.RWMutex
	onAccess AccessHook
}

// AccessEvent 描述一次图读写。
//
// 用结构体而非多个参数：字段后续可能增加（如关系 ID），
// 而签名一旦发布就不好改（调用点数量多）。
//
// ❗要求：实现**必须非阻塞**。钩子虽在 GraphDB 的锁外调用，
// 但仍在业务调用的同步路径上 —— 慢钩子会直接拖慢记忆读写。
// 发布到事件总线是内存操作 + 各订阅者回调，实际开销极小。
type AccessEvent struct {
	Op string
	// Blocks 是本次实际读到的块 ID（recall）或写入的块 ID。
	Blocks []string
	// Created 是本次**新建**的块 ID（驱动星图「从小变大」生长动画）。
	Created []string
	Removed []string
	// Merged 是合入对（from → to），驱动「两节点消失又出现」。
	Merged []MergePair
	// Tool 是触发本次访问的工具名（可空）。
	Tool string
}

// MergePair 是一次合入的源与目标块 ID。
type MergePair struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// AccessHook 是钩子函数类型。
type AccessHook func(ev AccessEvent)

// SetAccessHook 安装读写钩子（传 nil 卸载）。
//
// 与 GraphDB 的构造解耦：NewGraphDB 的调用点有 7 处（含 4 个独立 CLI 工具），
// 而只有内核进程需要上报 —— 加构造参数会逼所有调用点改签名。
func (g *GraphDB) SetAccessHook(h AccessHook) {
	g.hookMu.Lock()
	g.onAccess = h
	g.hookMu.Unlock()
}

// emitAccess 上报一次图访问。调用方**必须已释放 g.mu**（见 onAccess 的注释）。
//
// 钩子为 nil 时零开销（一次指针比较），因此 CLI 工具与测试无需任何改动。
func (g *GraphDB) emitAccess(ev AccessEvent) {
	g.hookMu.RLock()
	h := g.onAccess
	g.hookMu.RUnlock()
	if h == nil {
		return
	}
	// 空事件不上报：星图收到空数组只会白白重算一次。
	if len(ev.Blocks) == 0 && len(ev.Created) == 0 && len(ev.Removed) == 0 && len(ev.Merged) == 0 {
		return
	}
	h(ev)
}

func NewGraphDB(dbPath string) (*GraphDB, error) {
	db, err := sql.Open("sqlite3", dbPath+"?_journal_mode=WAL&_foreign_keys=on")
	if err != nil {
		return nil, fmt.Errorf("open graph db: %w", err)
	}

	g := &GraphDB{db: db, dbPath: dbPath}
	if err := g.initSchema(); err != nil {
		return nil, fmt.Errorf("init schema: %w", err)
	}

	return g, nil
}

func (g *GraphDB) initSchema() error {
	g.mu.Lock()
	defer g.mu.Unlock()

	tx, err := g.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// scene_features 是场面指纹的特征集合：场景 = 一组反复共现的可观察特征，
	// 相似度按加权 Jaccard 算（权重由特征种类决定，chan/peer 最强）。
	// situation_evidence 记录一次性指纹的足迹：同类指纹重复出现到
	// minSceneEvidence 次才长出场景。
	schemas := []string{
		`CREATE TABLE IF NOT EXISTS entities (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT UNIQUE NOT NULL,
			type TEXT DEFAULT 'Concept',
			mention_count INTEGER DEFAULT 1,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS sentences (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			text TEXT UNIQUE NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS relations (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			source_id INTEGER NOT NULL,
			target_id INTEGER NOT NULL,
			relation_type TEXT NOT NULL,
			confidence REAL DEFAULT 1.0,
			status TEXT DEFAULT 'active',
			session_id TEXT,
			turn_id INTEGER DEFAULT 0,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			date_bucket TEXT,
			sentence_id INTEGER DEFAULT 0,
			FOREIGN KEY (source_id) REFERENCES entities(id),
			FOREIGN KEY (target_id) REFERENCES entities(id),
			UNIQUE(source_id, target_id, relation_type, session_id)
		)`,
		ddlMemoryBlocks,
		`CREATE TABLE IF NOT EXISTS memory_block_edges (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			source_kind TEXT NOT NULL,
			source_id TEXT NOT NULL,
			target_kind TEXT NOT NULL,
			target_id TEXT NOT NULL,
			edge_type TEXT NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			-- ★ 无 UNIQUE 约束：边是独立单位，同一对节点间可并存多条同类边。
			--   结构边的幂等由 AddMemoryBlockEdge 的先查后写保证。
		)`,
		`CREATE TABLE IF NOT EXISTS documents (
			id         TEXT PRIMARY KEY,
			summary    TEXT DEFAULT '',
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		// 场景引用：给「记忆节点」再赋一层**触发条件**。
		//
		// 为什么需要它：词法/向量召回都靠「字面或语义相似」，而带条件的规则
		// （「回 QQ 消息不要用 Markdown」「老大消息优先」）在措辞不重合时根本
		// 召不回来。场景是这类记忆的**索引键**：节点记住自己「属于哪个场面」，
		// 场面重现（又来一条 QQ 消息）时直接按场景取回，不靠字面命中。
		`CREATE TABLE IF NOT EXISTS scenes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			key TEXT UNIQUE NOT NULL,
			-- strength 是场景被重现的次数：场景不是被声明出来的，是被反复遇到
			-- 长出来的（见 EnterScene / minSceneEvidence）。
			strength INTEGER DEFAULT 1,
			-- origin 区分两条路：'declared' 是主动声明出来的（键由人/插件给，
			-- 召走精确+前缀匹配），'emergent' 是被动涌现的（召走相似度）。
			-- 两者刻意**分开**参与匹配：若让声明场景也吸收整轮指纹，
			-- 它会在相似度上压过一切，被动路就再也长不出更细的场面了。
			origin TEXT NOT NULL DEFAULT 'emergent',
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS scene_features (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			scene_id INTEGER NOT NULL,
			feature TEXT NOT NULL,
			weight REAL DEFAULT 1.0,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(scene_id, feature)
		)`,
		`CREATE TABLE IF NOT EXISTS situation_evidence (
			label TEXT PRIMARY KEY,
			count INTEGER DEFAULT 1,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_scene_features_scene ON scene_features(scene_id)`,
		`CREATE INDEX IF NOT EXISTS idx_scene_features_feature ON scene_features(feature)`,
		// ref_id 的解释由 kind 决定（relation / entity）。这里不用外键：
		// 节点可能先于引用被清理（PurgeNoise/PurgeOrphans），悬空引用由
		// 读取侧的 JOIN 自然过滤掉，而级联删除会把清理变成一个跨表事务。
		`CREATE TABLE IF NOT EXISTS scene_refs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			scene_id INTEGER NOT NULL,
			kind TEXT NOT NULL,
			ref_id INTEGER NOT NULL,
			-- ref_text 承载非数值主键的节点 id（块/文档的 id 是字符串），
			-- 数值型节点（relation/entity）为空串。
			ref_text TEXT NOT NULL DEFAULT '',
			weight REAL DEFAULT 1.0,
			-- decayed_at 是半衰期衰减的计时起点：每个引用至多每 halfLife
			-- 衰减一次（见 DecaySceneRefs）。重复写入/强化会把它刷成当前时刻。
			decayed_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(scene_id, kind, ref_id, ref_text)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_scene_refs_scene ON scene_refs(scene_id, kind)`,
		`CREATE INDEX IF NOT EXISTS idx_scene_refs_ref ON scene_refs(kind, ref_id)`,
		`CREATE INDEX IF NOT EXISTS idx_memory_blocks_modality ON memory_blocks(modality)`,
		`CREATE INDEX IF NOT EXISTS idx_memory_block_edges_source ON memory_block_edges(source_kind, source_id)`,
		`CREATE INDEX IF NOT EXISTS idx_memory_block_edges_target ON memory_block_edges(target_kind, target_id)`,
		`CREATE INDEX IF NOT EXISTS idx_entity_type ON entities(type)`,
		`CREATE INDEX IF NOT EXISTS idx_relation_source ON relations(source_id)`,
		`CREATE INDEX IF NOT EXISTS idx_relation_target ON relations(target_id)`,
		`CREATE INDEX IF NOT EXISTS idx_relation_type ON relations(relation_type)`,
		`CREATE INDEX IF NOT EXISTS idx_relation_status ON relations(status)`,
		`CREATE INDEX IF NOT EXISTS idx_relation_session ON relations(session_id)`,
		// ★ graph_centroid 必须在这里建。
		//
		// 复用 centroid_store.go 的同一个常量，避免两处 DDL 漂移。
		ddlCentroid,
	}

	for _, s := range schemas {
		if _, err := tx.Exec(s); err != nil {
			return fmt.Errorf("schema exec: %w", err)
		}
	}

	tx.Exec(`ALTER TABLE relations ADD COLUMN sentence_ref TEXT DEFAULT ''`)
	// 迁移2：为新表添加 sentence_id 列（必须放在索引创建之前，否则旧表无此列导致索引创建失败）
	tx.Exec(`ALTER TABLE relations ADD COLUMN sentence_id INTEGER DEFAULT 0`)
	// 迁移4：记忆块加场景列（旧表已存在时 CREATE TABLE IF NOT EXISTS 不会补列）
	tx.Exec(`ALTER TABLE memory_blocks ADD COLUMN scene TEXT DEFAULT ''`)
	// 迁移6：旧 scenes 表加 strength 列（涌现侧的强度计数）
	tx.Exec(`ALTER TABLE scenes ADD COLUMN strength INTEGER DEFAULT 1`)
	// ★ 迁移7：记忆块加语义类型列
	tx.Exec(`ALTER TABLE memory_blocks ADD COLUMN semantic_type TEXT DEFAULT ''`)
	// ★★★ 迁移9：媒体负载内联进块
	tx.Exec(`ALTER TABLE memory_blocks ADD COLUMN data BLOB`)

	// ★★★ 迁移8：memory_block_edges 升格为「边是独立单位」
	//
	// 补五列（对应旧 relations 表的同名列）：
	//
	//	confidence   置信度 —— 「值覆盖」维度靠它判断哪条更可信
	//	session_id   来源会话 —— Recall 的 sessionFilter 依赖它
	//	turn_id      来源轮次
	//	status       active/deleted/merged —— 软删除与仲裁依赖它
	//	merged_into  源块被并进哪个块（历史边留在源块上）
	//
	// ★ 建表语句里的 UNIQUE(source_kind,source_id,target_kind,target_id,edge_type) **必须去掉** —— 它让同一对节点间只能存一条同类型边，而「边是独立单位」要求可并存多条（不同 session/confidence 是不同的事实）。
	//
	//   SQLite 不能直接删 UNIQUE 约束 ⇒ 见下方 ensureRelationEdgeUniqueness。
	//   结构边（contains 等）靠 AddMemoryBlockEdge 自己的
	//   「先查后写」保持幂等，不依赖 DB 约束。
	for _, m := range []struct{ table, col, decl string }{
		{"memory_block_edges", "confidence", "REAL DEFAULT 0"},
		{"memory_block_edges", "session_id", "TEXT DEFAULT ''"},
		{"memory_block_edges", "turn_id", "INTEGER DEFAULT 0"},
		// 段页式字段：存量库补列，幂等。
		// 不回填 frame_ts —— 存量块没有真实帧信息，留 NULL 表示"未分帧"，
		// 由 migration 命令按需推断，而不是在这里瞎猜一个时间戳。
		{"memory_blocks", "frame_ts", "TIMESTAMP"},
		{"memory_blocks", "page_seq", "INTEGER DEFAULT 0"},
		{"memory_blocks", "page_kind", "TEXT DEFAULT ''"},
		{"memory_blocks", "block_role", "TEXT DEFAULT ''"},
		{"memory_blocks", "call_id", "TEXT DEFAULT ''"},
		{"memory_blocks", "inactive", "INTEGER DEFAULT 0"},
		// 回收判定用：最近一次被召回的时间。
		//
		// ★ 用「被召回」而不是「被创建」判死活：判断一块记忆是否有用，
		//   看的是它有没有被想起来，不是它什么时候写进来的。
		//   旧块若一直被召回，说明它是活的（不能因为"老"就回收）。
		{"memory_blocks", "last_recalled_at", "TIMESTAMP"},
		{"memory_block_edges", "status", "TEXT DEFAULT ''"},
		{"memory_block_edges", "merged_into", "TEXT DEFAULT ''"},
	} {
		if !columnExists(tx, m.table, m.col) {
			tx.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s",
				m.table, m.col, m.decl))
		}
	}
	ensureRelationEdgeUniqueness(tx)
	// 迁移7：旧 scenes 表加 origin。既有行都是声明/存量引导来的（建表时还没有
	// 涌现机制），标成 declared；新建的涌现场景在 createSceneLocked 里写 emergent。
	if !columnExists(tx, "scenes", "origin") {
		tx.Exec(`ALTER TABLE scenes ADD COLUMN origin TEXT NOT NULL DEFAULT 'emergent'`)
		tx.Exec(`UPDATE scenes SET origin = 'declared'`)
	}
	// 迁移5：场景引用加 ref_text（块/文档的 id 是字符串）。
	//
	// 不能只 `ALTER TABLE ADD COLUMN`：REF_TEXT 同时参与唯一约束
	// （scene_id, kind, ref_id, ref_text），而 ALTER 改不了已有约束。旧约束
	// (scene_id, kind, ref_id) 会让「同一场景下的第 2 个块」直接冲突——
	// 表现是块写不进场景、且只在有多个块时才出现。
	// 因此按需整表重建（表小、操作幂等）：判定依据是 ref_text 列是否存在。
	if !columnExists(tx, "scene_refs", "ref_text") {
		migrate := []string{
			`CREATE TABLE scene_refs_new (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				scene_id INTEGER NOT NULL,
				kind TEXT NOT NULL,
				ref_id INTEGER NOT NULL,
				ref_text TEXT NOT NULL DEFAULT '',
				weight REAL DEFAULT 1.0,
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
				UNIQUE(scene_id, kind, ref_id, ref_text)
			)`,
			`INSERT INTO scene_refs_new (id, scene_id, kind, ref_id, ref_text, weight, created_at)
			 SELECT id, scene_id, kind, ref_id, '', weight, created_at FROM scene_refs`,
			`DROP TABLE scene_refs`,
			`ALTER TABLE scene_refs_new RENAME TO scene_refs`,
			`CREATE INDEX IF NOT EXISTS idx_scene_refs_scene ON scene_refs(scene_id, kind)`,
			`CREATE INDEX IF NOT EXISTS idx_scene_refs_ref ON scene_refs(kind, ref_id)`,
		}
		for _, m := range migrate {
			if _, err := tx.Exec(m); err != nil {
				return fmt.Errorf("migrate scene_refs: %w", err)
			}
		}
	}
	// 迁移8：scene_refs 加 decayed_at（半衰期衰减的计时起点）。
	// ALTER 不接受非常量默认值，先加可空列再用 created_at 回填，
	// 于是既有引用的「上一次衰减」就定在它被写入的时刻，不会被立即清掉。
	if !columnExists(tx, "scene_refs", "decayed_at") {
		tx.Exec(`ALTER TABLE scene_refs ADD COLUMN decayed_at TIMESTAMP`)
		tx.Exec(`UPDATE scene_refs SET decayed_at = created_at WHERE decayed_at IS NULL`)
	}
	// 冗余索引清理：entities.name 与 sentences.text 上的 UNIQUE 已隐含等价索引
	// （sqlite_autoindex_*），再建一个同列索引只增加写放大，查询不会用到。
	tx.Exec(`DROP INDEX IF EXISTS idx_entity_name`)
	tx.Exec(`DROP INDEX IF EXISTS idx_sentences_text`)
	// 迁移3：将现有 sentence_ref 数据迁移到 sentences 表
	tx.Exec(`INSERT OR IGNORE INTO sentences (text) SELECT DISTINCT sentence_ref FROM relations WHERE sentence_ref != ''`)
	tx.Exec(`UPDATE relations SET sentence_id = (SELECT id FROM sentences WHERE text = relations.sentence_ref) WHERE sentence_ref != ''`)

	// sentence_id 索引在迁移后创建，避免旧表缺少该列时失败
	tx.Exec(`CREATE INDEX IF NOT EXISTS idx_relation_sentence ON relations(sentence_id)`)

	if err := g.migrateRelationUnique(tx); err != nil {
		return fmt.Errorf("migrate relations unique: %w", err)
	}

	return tx.Commit()
}

// migrateRelationUnique 检测 relations 表是否带复合唯一约束，缺失则重建去重。
// 必须在 initSchema 的同一个事务内调用（外键/索引均已存在时需先禁用外键再换名）。
func (g *GraphDB) migrateRelationUnique(tx *sql.Tx) error {
	var ddl string
	err := tx.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'relations'`).Scan(&ddl)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil // 表都不存在，无从迁移
		}
		return err
	}
	if strings.Contains(ddl, "UNIQUE") {
		return nil // 已是新 schema
	}

	stmt := []string{
		`ALTER TABLE relations RENAME TO relations_old`,
		`CREATE TABLE relations (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			source_id INTEGER NOT NULL,
			target_id INTEGER NOT NULL,
			relation_type TEXT NOT NULL,
			confidence REAL DEFAULT 1.0,
			status TEXT DEFAULT 'active',
			session_id TEXT,
			turn_id INTEGER DEFAULT 0,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			date_bucket TEXT,
			sentence_id INTEGER DEFAULT 0,
			sentence_ref TEXT DEFAULT '',
			FOREIGN KEY (source_id) REFERENCES entities(id),
			FOREIGN KEY (target_id) REFERENCES entities(id),
			UNIQUE(source_id, target_id, relation_type, session_id)
		)`,
		`INSERT OR IGNORE INTO relations (id, source_id, target_id, relation_type, confidence, status, session_id, turn_id, created_at, updated_at, date_bucket, sentence_id, sentence_ref)
		 SELECT id, source_id, target_id, relation_type, confidence, status, session_id, turn_id, created_at, updated_at, date_bucket, sentence_id, sentence_ref FROM relations_old`,
		`DROP TABLE relations_old`,
	}
	for _, s := range stmt {
		if _, err := tx.Exec(s); err != nil {
			return err
		}
	}
	return nil
}

// Path 返回本库的存储路径（父 agent 用它为驻留子打开**受限句柄**）。
func (g *GraphDB) Path() string { return g.dbPath }

// Commit 把三元组写入图库，返回通过实体名校验并写入/刷新的实体数与**新建**的关系数。
//
// 两个计数的语义刻意不同，因为上游只用它们判断「有没有东西写进去」：
// 实体计数含已存在实体的 mention_count 刷新（见 upsertEntity），
// 关系计数只统计真正新建的关系（已存在则仅刷新 confidence）。
func (g *GraphDB) Commit(triples []Triple, sessionID string, turnID int) (int, int, error) {
	_, ec, rc, err := g.commit(triples, sessionID, turnID, false)
	return ec, rc, err
}

// CommitWithMedia 与 Commit 相同，但额外返回每条句子文本对应的 sentences.id。
//
// 为何单独开一个方法而不改 Commit 的签名：Commit 有十个非测试调用点
// 加二十多个测试调用点，为了一个多数调用方都不需要的返回值去改全部签名
// 不划算。这里让 Commit 内部转调，两者共享同一份落库逻辑。
//
// 返回的 map 只包含本次真正写入了 sentences 表的句子。调用方据此把媒体
// 变成 L3 一等块，并以 sentence --contains--> block 边与句子相连；
// 关系行本身不持有媒体。
// ★ 返回的 map 现在是「原句文本 → **原句块 ID**」（原为 sentences 表行号）。
//
// 变更原因：sentences 表退场后行号不再存在，而媒体桥
// 要靠它挂
// 「原句块 --contains--> 媒体块」这条边。
//
// ⇒ 媒体桥那条边要同步改：source_kind 从 "sentence" 变成 "block"。
func (g *GraphDB) CommitWithMedia(triples []Triple, sessionID string, turnID int) (map[string]string, int, int, error) {
	return g.commit(triples, sessionID, turnID, true)
}

// CommitReady 是**写入条数与媒体桥**的合并形态，供归档路径使用。
//
// 归档需要三样东西：
//  1. sentenceIDs —— 媒体块挂接「原句块 --contains--> 媒体块」边要用；
//  2. written     —— 「这次到底写进去几条」，唯一可靠的信号（见下）；
//  3. 错误。
//
// ec / rc 刻意不返回：旧表停写后它们恒为 0，留着只会让人误当判定标准用。
func (g *GraphDB) CommitReady(triples []Triple, sessionID string, turnID int) (sentenceIDs map[string]string, written int, err error) {
	sentenceIDs, _, _, wIDs, cIDs, cErr := g.commitLocked(triples, sessionID, turnID, true)
	if cErr != nil {
		return nil, 0, cErr
	}
	g.emitAccess(AccessEvent{Op: "commit", Blocks: wIDs, Created: cIDs})
	return sentenceIDs, len(wIDs) / 2, nil
}

// 为什么「块数差值」不能当写入信号
//
// 没有独立函数是因为没人需要「只要 written 不要 sentenceIDs」：
// 唯一的消费方是归档路径，它两者都要。
func (g *GraphDB) commit(triples []Triple, sessionID string, turnID int, trackSentences bool) (map[string]string, int, int, error) {
	sentenceIDs, ec, rc, written, created, err := g.commitLocked(triples, sessionID, turnID, trackSentences)
	if err == nil {
		g.emitAccess(AccessEvent{Op: "commit", Blocks: written, Created: created})
	}
	return sentenceIDs, ec, rc, err
}

// 拆出原因：外部上报需要在**锁释放后**发生，而 defer g.mu.Unlock()
// 只能在函数返回时生效 —— 把两者拆成两层是最直接的解法。
func (g *GraphDB) commitLocked(triples []Triple, sessionID string, turnID int, trackSentences bool) (map[string]string, int, int, []string, []string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	var sentenceIDs map[string]string
	if trackSentences {
		sentenceIDs = make(map[string]string)
	}

	// writtenIDs / createdIDs 收集本次写入与新建的块 ID，供**锁释放后**
	// 通过 emitAccess 上报给星图（不能在持锁时调钩子，见 GraphDB.onAccess）。
	var writtenIDs []string
	var createdIDs []string

	tx, err := g.db.Begin()
	if err != nil {
		return nil, 0, 0, nil, nil, err
	}
	defer tx.Rollback()

	entitiesCreated := 0
	relationsCreated := 0
	// dateBucket 原供旧表 relations.date_bucket —— 旧表停写后已无去处。
	dateBucket := time.Now().Format("2006-01-02")
	_ = dateBucket

	for _, t := range triples {
		if t.Subject == "" || t.Relation == "" || t.Object == "" {
			continue
		}
		if !validEntityName(t.Subject) || !validEntityName(t.Object) {
			// 只打**被拒的那一侧**与原文，便于直接判断是抽取质量问题
			// 还是校验过严（validEntityName 只要求 2~50 字符且含中文/字母/数字）。
			log.Printf("[graph] reject triple: subject=%q(%s) relation=%q object=%q(%s) "+
				"— failed validEntityName (need 2..50 runes with letter/digit)",
				t.Subject, t.SubjectType, t.Relation, t.Object, t.ObjectType)
			continue
		}

		// ★ 块化写入：三元组 → 「主语块 --关系--> 宾语块」
		//
		// ★ 块 ID 由内容派生 ⇒ 重复提交同一三元组得到同一个块，天然幂等。
		//
		// ★ 旧表写入**暂时保留**：Recall 等 55 处调用方仍读它们
		//   （见 docs/zh/legacy-table-retirement.md），先删会打断在线读取。
		//   退场顺序是「读方先切块 → 再停写旧表 → 最后删表」。
		// ★ 原句块 ID：在原句分支里赋值，场景挂载与 contains 边要用。
		//   （声明提前到循环开头，否则它只在 SentenceText != "" 的分支里可见）
		var sentenceBlockID string

		srcBlockID, dstBlockID, edgeID, tripletCreated, err := putTripleBlocksTx(tx, t, sessionID, turnID)
		if err != nil {
			return nil, 0, 0, nil, nil, fmt.Errorf("block triple %s/%s: %w",
				t.Subject, t.Relation, err)
		}
		writtenIDs = append(writtenIDs, srcBlockID, dstBlockID)
		createdIDs = append(createdIDs, tripletCreated...)

		subjType := t.SubjectType
		if subjType == "" {
			subjType = "Concept"
		}
		objType := t.ObjectType
		if objType == "" {
			objType = "Concept"
		}
		confidence := t.Confidence
		if confidence == 0 {
			confidence = 1.0
		}

		// ★★ 旧表 entities 双写已停
		//
		// 读方已全部切块，而 entities.type / mention_count 已无处可取
		// （块侧改用 semantic_type）。
		//
		// ★ 代价要说清楚：**entitiesCreated 现在恒为 0，没有意义了**。
		//   Commit 的返回签名 (entityCount, relationCount, error) 是
		//   SDK 契约（9 处调用方），改签名会波及一大片 ——
		//   所以保留位置并置 0，而不是改签名。
		//   依赖它做判断的调用方（若存在）应改用块侧计数，
		//   已记入 docs/zh/legacy-table-retirement.md 的待办。
		_ = subjType
		_ = objType

		// ★★ 旧表 entities 的**读取**也已停
		//
		// 这两条 SELECT 只为拿旧表行号（sourceID/targetID），而它们唯一的用途是写旧表 relations。
		//
		// ★ 注意它们**必须**先于句块写入被摘掉：
		//   旧表退场后 `SELECT id FROM entities WHERE name=?`
		//   会返回 no rows ⇒ Commit 直接失败 ⇒ **记忆完全写不进去**。
		//   这是「停双写」时最容易漏的一环：读也要停。

		// 写入/查找句子（★ 现在只建块，不写 sentences 表）
		if t.SentenceText != "" {
			// ★ 原句块：sentences 表退场后，原句由块承载。
			//
			// 它必须在**任何分支之外**建 —— 否则「sentence 行插入失败」
			// 会连带丢掉原句块，而那句原句本身是有效记忆。
			// 判定标准 （无自动守护，靠 review） 的②盯的就是这条。
			// ★ 同样留空时间：原句块的时序由迁移/蒸馏显式指定，
			//   这里写 now 会覆盖既有值。
			//
			// ★ 用返回值区分「新建」与「更新」：只有真正新建的块才驱动星图的
			//   「生长」动画。该句被后续引用时走 UPDATE，不算新块——
			//   若也播生长，同一句话每次被提及都会再长一次，看着像新记忆。
			createdSentenceBlock, err := putBlockTx(tx, NewSentenceBlock(t.SentenceText,
				time.Time{}, time.Time{}))
			if err != nil {
				return nil, 0, 0, nil, nil, fmt.Errorf("put sentence block: %w", err)
			}
			if createdSentenceBlock {
				createdIDs = append(createdIDs, SentenceBlockID(t.SentenceText))
			}
			sentenceBlockID = SentenceBlockID(t.SentenceText)
			if sentenceIDs != nil {
				// ★ 返回原句块 ID 而非 sentences 行号（见 CommitWithMedia 注释）
				sentenceIDs[t.SentenceText] = sentenceBlockID
			}

			// ★★ 旧表 sentences 双写已停
			//
			// 原句改由**原句块**承载（上方 putBlockTx），
			// 场景引用已改用块 ID（13c3292），不再需要 sentences.id。
			// 保留旧表写入只会让它持续增长，退场就永远看不到完成信号。
		}

		// ★★ 旧表 relations 双写已停
		//
		// 关系改由**关系边**承载，场景引用已改用 edge ID。
		// 读方已全部切块（scene / Purge / RecallSorted / Introspect /
		// MergeBlocks / social / sdk / core），旧表只增不减会让
		// ① 退场永远看不到完成信号 ② 迁移报告的「旧表还剩多少」永不归零。
		//
		// ★ 判断依据是**行为**不是语句：判定标准 Test停双写_旧表不再增长
		//   逐表比对 Commit 前后的行数。
		relationsCreated = 0

		// 场景引用：写完关系立即把「关系 + 两端块」挂到**每个**场景上
		// （主动声明的 + 被动涌现的）。同一事务内完成，避免出现「关系写进去了
		// 但场景引用丢了」——那会让这条记忆在后来的场景里永远召不回来，且无声无息。
		//
		// ★★ 端点已改为**块**
		//
		// 现在传块 ID：两端 kind='block'，关系边本身 kind='edge'。
		if srcBlockID != "" || dstBlockID != "" {
			// ★★ 原句回溯：原句块 --contains--> 关系边
			//
			// 旧表靠 relations.sentence_id 外键取原句。sentences 退场后
			// 这个外键没有了 —— 而**带条件的规则本体长在句子里**，
			// 只给关系名等于没召回（判定标准「场景召回必须带原句」盯的就是这条）。
			//
			// ★ 方向：原句块 --contains--> 关系边。
			//   从原句出发能顺着 contains 找到关系，从关系能逆向找到原句
			//   （BFS 是双向的）。反向（原句块→关系）才是对的：
			//   「这句里说了什么」是块→边的方向。
			//
			// ★ 含时间才能做时序仲裁。
			if sentenceBlockID != "" && edgeID != 0 {
				if err := addContainsEdgeTx(tx, sentenceBlockID, edgeID,
					confidence); err != nil {
					return nil, 0, 0, nil, nil, fmt.Errorf("contains %s->%d: %w",
						sentenceBlockID, edgeID, err)
				}
			}
			for _, sc := range effectiveScenes(t) {
				if err := tagSceneTripleTx(tx, sc, srcBlockID, dstBlockID,
					edgeID, confidence); err != nil {
					return nil, 0, 0, nil, nil, err
				}
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, 0, 0, nil, nil, err
	}

	return sentenceIDs, entitiesCreated, relationsCreated, writtenIDs, createdIDs, nil
}

func validEntityName(name string) bool {
	if name == "" {
		return false
	}
	r := []rune(name)
	if len(r) < 2 || len(r) > 50 {
		return false
	}
	// 纯数字串是合法实体值：端口/分机/编号这类属性值的本体就是数字。
	// 但仍禁纯标点/空白串。
	hasLetterOrDigit := false
	for _, ch := range r {
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '\u4e00' && ch <= '\u9fff') || ch == '-' || ch == '_' || (ch >= '0' && ch <= '9') {
			hasLetterOrDigit = true
		}
	}
	return hasLetterOrDigit
}

// upsertEntity 写入/刷新一个实体，返回 1 表示该实体**通过名校验并被写入或刷新**，
// 0 表示名校验未通过。
//
// 注意返回值语义不是「新建数」：`ON CONFLICT DO UPDATE` 在更新时
// RowsAffected 同样为 1，所以返回值等于「通过校验的 upsert 次数」。
// 调用方（Commit）把它当「写入了几个实体」用，不是「新建了几个」。
func (g *GraphDB) upsertEntity(tx *sql.Tx, name string, entityType string) (int, error) {
	if !validEntityName(name) {
		return 0, nil
	}
	result, err := tx.Exec(
		`INSERT INTO entities (name, type) VALUES (?, ?)
		 ON CONFLICT(name) DO UPDATE SET
		 	mention_count = mention_count + 1,
		 	updated_at = CURRENT_TIMESTAMP`,
		name, entityType,
	)
	if err != nil {
		return 0, err
	}
	rows, _ := result.RowsAffected()
	if rows > 0 {
		return 1, nil
	}
	return 0, nil
}

// SortMode 决定召回结果的呈现顺序。

const (
	// SortRelevance：按「实词命中层级 → 提及次数 → 名字长度」排序。
	// 回答「某个具体东西是什么/是多少」用这个 —— 实词精确命中最可信。
	SortRelevance SortMode = "relevance"
	// SortRecent：按更新时间倒序，同时间按提及次数。
	SortRecent = model.SortRecent
)

// ParseSortMode 解析排序模式；空或无法识别时返回默认（相关性）。
//
// 刻意不接受任何"看起来像"的字符串：这里只服务显式入参，
// 认错会让调用方以为自己按时间排序了、实际拿到相关性顺序。
func ParseSortMode(s string) SortMode { return SortMode(semantic.ParseSortMode(s)) }

// Recall 保持原签名（相关性排序），委托给 RecallSorted。
func (g *GraphDB) Recall(keywords []string, seedEntities []string, depth int, sessionFilter string) (*RecallResult, error) {
	// ★ 不传 fingerprint：Recall 是**库层**接口（social / indexer / SDK 都用），
	//   它不知道当前向量空间是什么 —— 那是 core 层的关注点。
	//   需要空间隔离的路径（memory_recall 工具）走 RecallSorted 并显式传。
	return g.RecallSorted(keywords, seedEntities, depth, sessionFilter, "", SortRelevance)
}

// RecallSorted 是可指定呈现顺序的召回。
//
// 截断在**出口**做（深度扩展之后），不是深度扩展之前 —— 扩展会从种子实体
// 带出新的邻居实体，扩展前截断会让总量再次越界。
// ★ fingerprint 是**向量空间隔离键**：
//
//	非空时只返回 fingerprint 匹配的块。
//
//	RecallSorted 是**纯词法**召回（不碰向量），但它不能因此绕过隔离 ——
//	它是 recallByBlocks 失败后的兜底路，一旦 fallback 到它，
//	「换向量空间后旧块不能污染结果」这条约束就被绕过了。
func (g *GraphDB) RecallSorted(keywords []string, seedEntities []string, depth int, sessionFilter, fingerprint string, mode SortMode) (*RecallResult, error) {
	result, err := g.recallSortedLocked(keywords, seedEntities, depth, sessionFilter, fingerprint, mode)
	// ★ 上报必须在锁释放**之后**（见 GraphDB.onAccess 的死锁说明）。
	//   读事件驱动星图的「被查询提亮」：这些块就是本次召回真正取回的。
	if err == nil && result != nil {
		seen := make(map[string]struct{}, len(result.Entities))
		ids := make([]string, 0, len(result.Entities))
		for _, e := range result.Entities {
			if e.BlockKey == "" {
				continue
			}
			if _, dup := seen[e.BlockKey]; dup {
				continue
			}
			seen[e.BlockKey] = struct{}{}
			ids = append(ids, e.BlockKey)
		}
		g.emitAccess(AccessEvent{Op: "recall", Blocks: ids})
	}
	return result, err
}

// recallSortedLocked 是 RecallSorted 的实体（持 g.mu）。
func (g *GraphDB) recallSortedLocked(keywords []string, seedEntities []string, depth int, sessionFilter, fingerprint string, mode SortMode) (*RecallResult, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	result := &RecallResult{}

	if len(keywords) == 0 && len(seedEntities) == 0 {
		// 全量读取仅用于内部整备（Indexer.Sync / 实体合并检测），
		// 必须加限额：无 LIMIT 时大图会被整表读进内存。
		// ★★★ 改走块/边体系
		rows, err := g.db.Query(
			`SELECT `+blockColumns+` FROM memory_blocks
			 WHERE text_content != '' AND (? = '' OR fingerprint = ?)
			 ORDER BY created_at ASC, id ASC LIMIT ?`,
			fingerprint, fingerprint, maxFullRecallEntities,
		)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		var seq int64
		for rows.Next() {
			b, err := scanBlockRow(rows)
			if err != nil {
				return nil, err
			}
			seq++
			result.Entities = append(result.Entities, Entity{
				ID:        seq, // 占位：块 ID 是字符串，Entity.ID 是 int64
				Name:      b.Text,
				Type:      blockSemanticType(b),
				CreatedAt: b.CreatedAt,
				UpdatedAt: b.UpdatedAt,
			})
		}
		if len(result.Entities) >= maxFullRecallEntities {
			log.Printf("[graph] full recall hit the entity cap %d, some entities may be excluded", maxFullRecallEntities)
		}

		relRows, err := g.db.Query(
			`SELECT e.id, e.source_id, e.target_id, sb.text_content, tb.text_content,
					e.edge_type, COALESCE(e.confidence, 0), COALESCE(e.status, ''),
					COALESCE(e.session_id, ''), COALESCE(e.turn_id, 0), e.created_at,
					COALESCE((SELECT b.text_content FROM memory_block_edges c
					          JOIN memory_blocks b ON b.id = c.source_id
					          WHERE c.target_kind = 'edge' AND c.target_id = e.id
					            AND c.edge_type = 'contains'
					          LIMIT 1), '')
			 FROM memory_block_edges e
			 JOIN memory_blocks sb ON sb.id = e.source_id
			 JOIN memory_blocks tb ON tb.id = e.target_id
			 WHERE e.source_kind = 'block' AND e.target_kind = 'block'
				  AND COALESCE(e.status, '') = 'active'
			 ORDER BY e.created_at DESC LIMIT 30`,
		)
		if err != nil {
			return nil, err
		}
		defer relRows.Close()
		for relRows.Next() {
			var rel Relation
			if err := relRows.Scan(&rel.ID, &rel.SourceBlockID, &rel.TargetBlockID,
				&rel.SourceName, &rel.TargetName, &rel.RelationType,
				&rel.Confidence, &rel.Status, &rel.SessionID,
				&rel.TurnID, &rel.CreatedAt, &rel.SentenceText); err != nil {
				return nil, err
			}
			result.Relations = append(result.Relations, rel)
		}

		return result, nil
	}

	//  第二分支：关键词 / 种子实体 —— 已改块/边体系
	//
	//  ★ 这一整块是「int64 实体 ID → 旧表查询」的闭环：
	//      查 entities 拿 ID → 用 ID 查 relations → 再用关系两端 ID 查 entities。
	//    块体系里端点是**字符串块 ID**，所以 entityIDs 换成 map[string]bool，
	//    三处查询全部重写。
	//
	//  ★ 它服务的调用方（全部经由 db.Recall）：
	//      social（人物/特质/关系）  ← 本次改动的直接受害者
	//      indexer（全量，已在前一分支改完）
	//      light_memory（透传）
	//      toolcall（旧路兜底）

	// entityIDs 的键从 int64 变成**块 ID 字符串**。

	entityIDs := make(map[string]bool)
	// entityRank 记「三层精确度」：完全相等 > 前缀命中 > 包含命中。
	entityRank := make(map[string]int)
	seq := 0

	for _, kw := range keywords {
		if kw == "" {
			continue
		}
		// ★ mention_count 已无处可取（旧表才有），用 created_at 兜底排序：
		//   先出现的块更可能是稳定的基础事实。
		// ★ rank 放在 SELECT 的**第一列**，而不是最后。
		//
		//   之前放在 blockColumns 之后 ⇒ scanBlockRow 只吃 15 列，
		//   多出来的那列无人扫 ⇒ 「expected 16 destination arguments in Scan,
		//   not 15」。这类错只在真跑 SQL 时暴露，编译期完全看不出来。
		rows, err := g.db.Query(
			`SELECT CASE
			          WHEN LOWER(text_content) = LOWER(?) THEN 0
			          WHEN LOWER(text_content) LIKE LOWER(?) || '%' THEN 1
			          ELSE 2 END, `+blockColumns+`
			 FROM memory_blocks
			 WHERE text_content != '' AND LOWER(text_content) LIKE ?
			   AND (? = '' OR fingerprint = ?)
			 ORDER BY CASE
			         WHEN LOWER(text_content) = LOWER(?) THEN 0
			         WHEN LOWER(text_content) LIKE LOWER(?) || '%' THEN 1
			         ELSE 2 END,
			       created_at DESC, LENGTH(text_content) ASC
			 LIMIT ?`,
			kw, kw, "%"+strings.ToLower(kw)+"%",
			fingerprint, fingerprint, kw, kw, maxKeywordEntities,
		)
		if err != nil {
			return nil, err
		}

		for rows.Next() {
			// ★★ 不再手写 Scan。
			//
			// 现在改用 rankOf + scanBlockRow：
			//   ① 多出来的 rank 列由 rankOf 单独读，
			//   ② 块列全部交给 scanBlockRow，它和 blockColumns 是同源维护的。
			// 这样下次加列只需改 blockColumns + scanBlockRow 两处（它们本就绑在一起）。
			rank, b, err := scanBlockRowWithRank(rows)
			if err != nil {
				rows.Close()
				return nil, err
			}
			seq++
			e := Entity{
				ID:        int64(seq),
				Name:      b.Text,
				Type:      blockSemanticType(b),
				CreatedAt: b.CreatedAt,
				UpdatedAt: b.UpdatedAt,
			}
			if prev, ok := entityRank[b.ID]; !ok || rank < prev {
				entityRank[b.ID] = rank
			}
			if !entityIDs[b.ID] {
				entityIDs[b.ID] = true
				e.BlockKey = b.ID
				result.Entities = append(result.Entities, e)
			}
		}
		rows.Close()
	}

	for _, se := range seedEntities {
		if se == "" {
			continue
		}
		rows, err := g.db.Query(
			`SELECT `+blockColumns+` FROM memory_blocks
			 WHERE text_content = ? AND (? = '' OR fingerprint = ?) LIMIT 1`,
			se, fingerprint, fingerprint)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			b, err := scanBlockRow(rows)
			if err != nil {
				rows.Close()
				return nil, err
			}
			if !entityIDs[b.ID] {
				seq++
				entityIDs[b.ID] = true
				entityRank[b.ID] = 0
				result.Entities = append(result.Entities, Entity{
					ID:        int64(seq),
					Name:      b.Text,
					Type:      blockSemanticType(b),
					CreatedAt: b.CreatedAt,
					UpdatedAt: b.UpdatedAt,
					BlockKey:  b.ID,
				})
			}
		}
		rows.Close()
	}

	if len(entityIDs) == 0 {
		return result, nil
	}

	// ★ 全局上限：跨关键词累加后按「三层精确度」截断。

	seenRel := make(map[int64]bool)

	// ★★ 深度扩展
	//
	// 现在：frontier = 上一层新发现的块；每层只从 frontier 扩展。
	// prevFrontier 是本层的扩展起点；每轮结束时被 newIDs 替换。
	prevFrontier := entityIDs
	for depthLevel := 0; depthLevel < depth; depthLevel++ {
		if len(prevFrontier) == 0 {
			break
		}
		// ★ 起点集合必须是「**本层之前**新发现的块」，不是 entityIDs 全集。
		//
		// 我先写成 entityIDs（累积集），那等于「每层从所有已知点重新扩一遍」——
		// 深度形同虚设，而且第一层就把 2 跳邻居全拉进来了。
		frontier := prevFrontier

		ids := make([]interface{}, 0, len(frontier))
		for id := range frontier {
			ids = append(ids, id)
		}
		if len(ids) == 0 {
			break
		}

		ph := placeholders(len(ids))
		relQuery := fmt.Sprintf(
			`SELECT e.id, e.source_id, e.target_id, sb.text_content, tb.text_content,
			        e.edge_type, COALESCE(e.confidence,0), COALESCE(e.status,''),
			        COALESCE(e.session_id,''), COALESCE(e.turn_id,0), e.created_at,
			        COALESCE((SELECT b.text_content FROM memory_block_edges c
			                  JOIN memory_blocks b ON b.id = c.source_id
			                  WHERE c.target_kind='edge' AND c.target_id = e.id
			                    AND c.edge_type='contains' LIMIT 1), '')
			 FROM memory_block_edges e
			 JOIN memory_blocks sb ON sb.id = e.source_id
			 JOIN memory_blocks tb ON tb.id = e.target_id
			 WHERE (e.source_id IN (%s) OR e.target_id IN (%s))
			   AND e.source_kind='block' AND e.target_kind='block'
			   AND e.edge_type != 'contains'
			   AND COALESCE(e.status,'') = 'active'`, ph, ph)
		args := append(append([]interface{}{}, ids...), ids...)
		if sessionFilter != "" {
			relQuery += " AND COALESCE(e.session_id,'') = ?"
			args = append(args, sessionFilter)
		}
		// ★★ 排序口径必须交给 sortRecallRelations，不能在 SQL 里预设
		//
		//   我写了 `ORDER BY e.created_at DESC`，看起来无害 ——
		//   实际上它让**两种 SortMode 的结果完全相同**：
		//   sortRecallRelations 对 SortRelevance 直接 return（不排序），
		//   于是「相关性」模式实际拿到的是「时间倒序」。
		//
		// ★★ SortRelevance 需要自己的顺序依据
		//
		//   sortRecallRelations 对 SortRelevance 直接 return —— 前提是
		//   「SQL 已按种子实体的相关性排过」。
		//
		// ★ 那个前提在我改写时不成立：无 ORDER BY 时 SQLite 按 rowid 走，
		//   而 rowid = 插入顺序 = 时间顺序 ⇒
		//   相关性模式实际拿到的是时间倒序，两种 SortMode 完全同序。
		//
		//   判定标准（变异自证）当场抓住：它断言「相关性模式下顺序必须不同于
		//   时间模式」，两者一相同就说明上一个测试的判定标准不可信。
		//
		//   相关性的可用信号只有 confidence（边自带），用它兜底：
		//   同分时保持插入序，于是「高置信在前」可区分于「新的在前」。
		if mode != SortRecent {
			relQuery += " ORDER BY e.confidence DESC, e.id ASC"
		} else {
			relQuery += " ORDER BY e.created_at DESC, e.turn_id DESC, e.id DESC"
		}

		relRows, err := g.db.Query(relQuery, args...)
		if err != nil {
			return nil, err
		}

		newIDs := make(map[string]bool)
		for relRows.Next() {
			var rel Relation
			if err := relRows.Scan(&rel.ID, &rel.SourceBlockID, &rel.TargetBlockID,
				&rel.SourceName, &rel.TargetName, &rel.RelationType,
				&rel.Confidence, &rel.Status, &rel.SessionID,
				&rel.TurnID, &rel.CreatedAt, &rel.SentenceText); err != nil {
				relRows.Close()
				return nil, err
			}
			if !seenRel[rel.ID] {
				seenRel[rel.ID] = true
				result.Relations = append(result.Relations, rel)
			}
			if !entityIDs[rel.SourceBlockID] {
				newIDs[rel.SourceBlockID] = true
			}
			if !entityIDs[rel.TargetBlockID] {
				newIDs[rel.TargetBlockID] = true
			}
		}
		relRows.Close()

		if len(newIDs) == 0 {
			break
		}
		// ★ 下一层从这批新块出发 —— 这是「深度」真正生效的地方。
		prevFrontier = newIDs

		// 取出新实体的块内容 —— 块 ID 就是主键，直接查一次。
		ids2 := make([]interface{}, 0, len(newIDs))
		for id := range newIDs {
			ids2 = append(ids2, id)
		}
		eRows, err := g.db.Query(
			fmt.Sprintf(`SELECT `+blockColumns+` FROM memory_blocks WHERE id IN (%s)`,
				placeholders(len(ids2))),
			ids2...,
		)
		if err != nil {
			return nil, err
		}
		for eRows.Next() {
			b, err := scanBlockRow(eRows)
			if err != nil {
				eRows.Close()
				return nil, err
			}
			if !entityIDs[b.ID] {
				seq++
				entityIDs[b.ID] = true
				entityRank[b.ID] = 3 // 深度扩展来的，精度最低
				result.Entities = append(result.Entities, Entity{
					ID:        int64(seq),
					Name:      b.Text,
					Type:      blockSemanticType(b),
					CreatedAt: b.CreatedAt,
					UpdatedAt: b.UpdatedAt,
					BlockKey:  b.ID,
				})
			}
		}
		eRows.Close()
	}

	// ★ 出口排序 + 全局截断（在深度扩展之后）。
	//
	// 深度扩展会从种子实体带出新的邻居实体，所以上限必须在出口施加。
	// ★ entityRank 的键要从块 ID 映射回 Entity.ID：
	//   sortRecallEntities 按 ents[i].ID 建索引，而 Entity.ID 现在是
	//   「本次召回内的序号」（块 ID 是字符串，放不进 int64）。
	//   序号在本次调用内唯一，所以映射是一一对应的。
	rankBySeq := make(map[int64]int, len(result.Entities))
	for i := range result.Entities {
		if r, ok := entityRank[result.Entities[i].BlockKey]; ok {
			rankBySeq[result.Entities[i].ID] = r
		}
	}
	sortRecallEntities(result.Entities, rankBySeq, keywords, mode)
	if len(result.Entities) > maxRecallEntities {
		dropped := len(result.Entities) - maxRecallEntities
		result.Entities = result.Entities[:maxRecallEntities]
		log.Printf("[graph] recall: truncated %d entities (global cap %d)", dropped, maxRecallEntities)
	}
	sortRecallRelations(result.Relations, mode)

	return result, nil
}

// ExportTriples 导出库中的**活跃**三元组（供父 agent 在回收阶段收割子的 temp）。
//
// 设计 docs/zh/resident-subagent-design.md §9（回收 = 父读 temp → 选记录 → 合入 main）。
// 只导出 `status='active'` 的关系，并把实体名一并带出（Relation 已含 SourceName/TargetName），
// 于是合入侧可以直接复用 Commit —— 它按实体名 upsert、按
// (source, relation, target) 幂等，因此"重复收割"不会造成重复条目。
//
// limit <= 0 表示不限量。
func (g *GraphDB) ExportTriples(limit int) ([]Triple, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	// ★★★ 改走块/边体系
	//
	// （无自动守护，靠 review）
	// 「回收应把选中的 temp 记录合入主记忆」当场变红。
	//
	// ★ 这也说明「零调用点的读方」不等于「不重要的读方」：
	//   ExportTriples 只被 resident.go 用，而 resident 是一条完整产品线。
	q := `SELECT sb.text_content, e.edge_type, tb.text_content,
	             COALESCE(e.confidence, 0),
	             COALESCE((SELECT b.text_content FROM memory_block_edges c
	                         JOIN memory_blocks b ON b.id = c.source_id
	                         WHERE c.target_kind = 'edge' AND c.target_id = e.id
	                           AND c.edge_type = 'contains' LIMIT 1), '')
	      FROM memory_block_edges e
	      JOIN memory_blocks sb ON sb.id = e.source_id
	      JOIN memory_blocks tb ON tb.id = e.target_id
	     WHERE e.source_kind = 'block' AND e.target_kind = 'block'
	       AND e.edge_type != 'contains'
	       AND COALESCE(e.status, '') = 'active'
	     ORDER BY e.id`
	args := []interface{}{}
	if limit > 0 {
		q += " LIMIT ?"
		args = append(args, limit)
	}
	rows, err := g.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Triple
	for rows.Next() {
		var tr Triple
		if err := rows.Scan(&tr.Subject, &tr.Relation, &tr.Object,
			&tr.Confidence, &tr.SentenceText); err != nil {
			return nil, err
		}
		out = append(out, tr)
	}
	return out, rows.Err()
}

func (g *GraphDB) Purge(criteria map[string]string, mode string) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	// ★★★ 改走块/边体系
	//
	// 块体系里的等价物：
	//
	//	subject_contains → 按块文本 LIKE 找源块 ID
	//	target_contains  → 按块文本 LIKE 找目标块 ID
	//	relation_type    → edge_type
	//	session_id       → session_id
	//
	// ★ 端点是**块 ID 字符串**，所以 IN 列表的参数类型从 int64 变 string。
	// ★ status 口径：软删写 'deleted'；硬删直接 DELETE。
	//   两者都紧跟 purgeStaleSceneRefsLocked —— 否则场景里会挂一条
	//   永远召不回的幽灵，而 SceneStats 还照样把它算进去。

	if _, ok := criteria["subject_contains"]; !ok {
		if _, ok := criteria["target_contains"]; !ok {
			if _, ok := criteria["relation_type"]; !ok {
				if _, ok := criteria["session_id"]; !ok {
					return 0, fmt.Errorf("no criteria provided")
				}
			}
		}
	}

	// 收集要匹配的端点块 ID（可能同时来自 subject 与 target）
	var endpointConds []string
	var endpointArgs []interface{}

	for _, spec := range []struct{ key, col string }{
		{"subject_contains", "source_id"},
		{"target_contains", "target_id"},
	} {
		v, ok := criteria[spec.key]
		if !ok {
			continue
		}
		blocks, err := g.blocksByTextLikeTx(v)
		if err != nil {
			return 0, err
		}
		if len(blocks) == 0 {
			// ★ 匹配不到块 ⇒ 没有任何边可删。
			//   返回 0 而不是构造恒假条件 —— 后者会让「删 0 条」
			//   与「条件写错了」在返回值上无法区分。
			return 0, nil
		}
		ids := make([]interface{}, 0, len(blocks))
		for _, b := range blocks {
			ids = append(ids, b.ID)
		}
		endpointConds = append(endpointConds,
			fmt.Sprintf("%s IN (%s)", spec.col, placeholders(len(ids))))
		endpointArgs = append(endpointArgs, ids...)
	}

	conds := []string{"source_kind = 'block'", "target_kind = 'block'"}
	args := []interface{}{}
	conds = append(conds, endpointConds...)
	args = append(args, endpointArgs...)

	if v, ok := criteria["relation_type"]; ok {
		conds = append(conds, "edge_type = ?")
		args = append(args, v)
	}
	if v, ok := criteria["session_id"]; ok {
		conds = append(conds, "COALESCE(session_id, '') = ?")
		args = append(args, v)
	}

	// ★ 只有「仅按 session/relation_type 删」时不限定 status；
	//   带端点条件时也限定 active —— 否则重复调用会反复命中已软删的行，
	//   计数虚高而实际什么都没删。
	if _, hasEndpoint := criteria["subject_contains"]; hasEndpoint {
		conds = append(conds, "COALESCE(status, '') != 'deleted'")
	} else if _, hasEndpoint := criteria["target_contains"]; hasEndpoint {
		conds = append(conds, "COALESCE(status, '') != 'deleted'")
	}

	where := strings.Join(conds, " AND ")

	if mode == "hard" {
		result, err := g.db.Exec(
			fmt.Sprintf(`DELETE FROM memory_block_edges WHERE %s`, where), args...)
		if err != nil {
			return 0, err
		}
		n, _ := result.RowsAffected()

		// ★ 这里**不再**顺手全局删孤儿块。
		//
		// 边没了，它的场景引用必须跟着对齐：残留引用会让场景看着很大、
		// 召回却是空的（SceneStats 也跟着说谎）。
		g.purgeStaleSceneRefsLocked()

		return int(n), nil
	}

	// ★ 不能写 updated_at：memory_block_edges **没有**这一列（升格成独立边时只加了 confidence/session/turn/status/merged_into）。
	result, err := g.db.Exec(
		fmt.Sprintf(`UPDATE memory_block_edges SET status = 'deleted' WHERE %s`, where),
		args...,
	)
	if err != nil {
		return 0, err
	}
	n, _ := result.RowsAffected()
	// 软删除也要摘掉场景引用：RecallByScene 只返回 status='active'，
	// 留着引用只会在场景里挂一条永远召不回的幽灵。
	g.purgeStaleSceneRefsLocked()
	return int(n), nil
}

// blocksByTextLikeTx 按文本子串取块（调用方已持锁）。
//
// 与 BlockTextsLike 同语义，供**已持锁**的删除路径复用 ——
// 持锁路径不能调 BlockTextsLike（它自己要拿锁）。
func (g *GraphDB) blocksByTextLikeTx(fragment string) ([]MemoryBlock, error) {
	fragment = strings.TrimSpace(fragment)
	if fragment == "" {
		return nil, nil
	}
	rows, err := g.db.Query(
		`SELECT `+blockColumns+` FROM memory_blocks
		 WHERE text_content LIKE ? ESCAPE '\' ORDER BY id`,
		"%"+escapeLike(fragment)+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MemoryBlock
	for rows.Next() {
		b, err := scanBlockRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (g *GraphDB) GraphData() (map[string]interface{}, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	rows, err := g.db.Query(`SELECT id, name, type, mention_count, created_at, updated_at FROM entities ORDER BY mention_count DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type graphEntity struct {
		ID           int64     `json:"id"`
		Name         string    `json:"name"`
		Type         string    `json:"type"`
		MentionCount int       `json:"mention_count"`
		CreatedAt    time.Time `json:"created_at"`
		UpdatedAt    time.Time `json:"updated_at"`
	}
	var entities []graphEntity
	for rows.Next() {
		var e graphEntity
		if err := rows.Scan(&e.ID, &e.Name, &e.Type, &e.MentionCount, &e.CreatedAt, &e.UpdatedAt); err != nil {
			return nil, err
		}
		entities = append(entities, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rrows, err := g.db.Query(`SELECT r.id, r.source_id, r.target_id, r.relation_type, r.confidence, r.status, r.created_at, COALESCE(r.sentence_id, 0), COALESCE(s.text, '') FROM relations r LEFT JOIN sentences s ON r.sentence_id = s.id WHERE r.status = 'active' ORDER BY r.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rrows.Close()

	type graphRelation struct {
		ID           int64     `json:"id"`
		SourceID     int64     `json:"source_id"`
		TargetID     int64     `json:"target_id"`
		RelationType string    `json:"relation_type"`
		Confidence   float64   `json:"confidence"`
		Status       string    `json:"status"`
		CreatedAt    time.Time `json:"created_at"`
		SentenceID   int64     `json:"sentence_id,omitempty"`
		SentenceText string    `json:"sentence_text,omitempty"`
	}
	var relations []graphRelation
	for rrows.Next() {
		var r graphRelation
		if err := rrows.Scan(&r.ID, &r.SourceID, &r.TargetID, &r.RelationType, &r.Confidence, &r.Status, &r.CreatedAt, &r.SentenceID, &r.SentenceText); err != nil {
			return nil, err
		}
		relations = append(relations, r)
	}
	if err := rrows.Err(); err != nil {
		return nil, err
	}

	brows, err := g.db.Query(`SELECT ` + blockColumns + `
		FROM memory_blocks ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer brows.Close()
	var blocks []MemoryBlock
	for brows.Next() {
		// ★ 改为复用 scanBlockRow。
		//
		// 这条 Scan 历史上**第三次**栽在同一件事上：SELECT 用 blockColumns改了，手写 Scan 却没跟上（注释原话「历史上就少扫了 scene」，报错形如 expected 16 destination arguments in Scan, not 14）。
		//
		// 根因不是粗心，而是**两份平行清单**：列清单在一处、Scan 目标在另一处，
		// 加列必然漏改其中一处，且只在真跑 SQL 时暴露。
		// 现在只保留 blockColumns + scanBlockRow 这一对，不再手写。
		block, err := scanBlockRow(brows)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, block)
	}
	if err := brows.Err(); err != nil {
		return nil, err
	}

	berows, err := g.db.Query(`SELECT id, source_kind, source_id, target_kind, target_id,
		edge_type, created_at FROM memory_block_edges ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer berows.Close()
	var blockEdges []MemoryBlockEdge
	for berows.Next() {
		var edge MemoryBlockEdge
		if err := berows.Scan(&edge.ID, &edge.SourceKind, &edge.SourceID,
			&edge.TargetKind, &edge.TargetID, &edge.Type, &edge.CreatedAt); err != nil {
			return nil, err
		}
		blockEdges = append(blockEdges, edge)
	}
	if err := berows.Err(); err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"nodes":              entities,
		"edges":              relations,
		"memory_blocks":      blocks,
		"memory_block_edges": blockEdges,
	}, nil
}

// CountSentences 返回 sentences 表的行数（只读）。
//
// ★ 用途：方案 A 的退场判定标准
// 蒸馏已不写该表（WritePayload 改用原句块承载原句），
// 而迁移仍会写它（MigrateLegacyTextEntities 建 sentence→block 边）。
// 所以「sentences 是否清零」是判断退场是否完成的可观察信号 ——
// 给它一个明确的只读接口，而不是让调用方猜 SQL 或翻 schema。
func (g *GraphDB) CountSentences() (int, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	var n int
	err := g.db.QueryRow(`SELECT COUNT(*) FROM sentences`).Scan(&n)
	return n, err
}

func (g *GraphDB) Introspect() (map[string]interface{}, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	var entityCount, relationCount int
	// ★★★ entity_count 必须数**块**而不是旧表 entities
	//
	// 旧表停双写 ⇒ 这句恒为 0 ⇒ Introspect 报告「库里没有记忆」而实际有几千条。
	//
	//	记忆统计: map[entity_count:0 memory_hotspots:[map[count:15 name:order-gw ...]]
	//
	// ★ 同一个输出里 entity_count=0 而 hotspots 有真实度数 ——
	//   **半个旧表半个块表**，模型看到的是自相矛盾的统计，
	//   于是会得出「记忆是空的」而放弃写入。
	//
	// ★ 口径对齐下面两处（relation_count / hotspots 都已数块）。
	//
	// ★ 为什么不数全表块：块表含**原句块**（blk_src_*）与媒体块，
	//   它们不是「实体」。entity_count 的语义是端点块数
	//   （即三元组的主语/宾语），所以排除原句块与 contains 结构边。
	g.db.QueryRow(
		`SELECT COUNT(*) FROM memory_blocks
		 WHERE text_content != ''
		   AND COALESCE(modality,'') = 'text'`).Scan(&entityCount)
	// ★ relation_count 保持**活跃数**语义（status='active'）。
	//
	// 旧表退场后这两句恒为 0 ⇒ Introspect 报告「库里没有记忆」
	// 而实际有几千条。它是 healthcheck 与 WebUI 状态页的数据源 ——
	// **报告说谎比报错更坏**（没人会去查）。
	//
	// ★ 口径对齐：
	//   relation_count  = 活跃关系边（status='active'，不含 contains 结构边）
	//   relations_total = 全部关系边（含 soft-deleted）
	//
	// ★ 排除 contains：那是结构边（原句块 → 关系边），
	//   计数它会让「关系数」随原句数量翻倍。
	g.db.QueryRow(
		`SELECT COUNT(*) FROM memory_block_edges
		 WHERE source_kind='block' AND target_kind='block'
		   AND edge_type != 'contains' AND COALESCE(status,'')='active'`).Scan(&relationCount)
	// relations_total 是**全表**关系数（不过滤 status）——
	// 迁移报告用它，因为 MigrateLegacyTextEntities 会转换全表。
	var relationsTotal int
	g.db.QueryRow(
		`SELECT COUNT(*) FROM memory_block_edges
		 WHERE source_kind='block' AND target_kind='block'
		   AND edge_type != 'contains'`).Scan(&relationsTotal)

	// ★★ hotspots 改数**块**
	//
	// ★ 排序口径换成**关系边度数**：一个块被越多关系边指向，
	//   它在图里越重要 —— 这正是 hotspots 想回答的问题。
	//   mention_count 已无处可取（旧表专有）。
	//
	// ★★★ 查询形态：一次聚合，不是相关子查询
	//
	// 即 3364 × 2829 ≈ **950 万次行扫描**，且排序前必须算完全部块的度数。
	//
	//	Introspect 总耗时 507ms，其中这一个查询就是绝大部分
	//
	// 改法：先把边表按端点拆开聚合一次（UNION ALL + GROUP BY），
	// 再 LEFT JOIN 回块表。语义完全等价（都是用同一套 status 过滤数度），
	// 但边表只扫**两遍**而不是 3364 遍。
	//
	// 为何不建索引就了事：`source_id=b.id OR target_id=b.id` 是**双向**条件，
	// 单列索引各只能覆盖一半，SQLite 仍要走全扫或两边各自索引再合并；
	// 而聚合形态天然要扫全边表一遍，JOIN 回块表时走 id 主键。
	hotspots := []map[string]interface{}{}
	rows, err := g.db.Query(
		`SELECT b.text_content,
		        COALESCE(d.deg, 0) AS deg,
		        COALESCE(b.semantic_type, '') AS typ
		 FROM memory_blocks b
		 LEFT JOIN (
		     SELECT id, COUNT(*) AS deg FROM (
		         SELECT source_id AS id FROM memory_block_edges
		          WHERE COALESCE(status,'') != 'deleted'
		         UNION ALL
		         SELECT target_id AS id FROM memory_block_edges
		          WHERE COALESCE(status,'') != 'deleted'
		     ) GROUP BY id
		 ) d ON d.id = b.id
		 WHERE b.text_content != ''
		 ORDER BY deg DESC, b.created_at ASC
		 LIMIT 10`,
	)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var name, etype string
			var count int
			if err := rows.Scan(&name, &count, &etype); err == nil {
				hotspots = append(hotspots, map[string]interface{}{
					"name": name, "count": count, "type": etype,
				})
			}
		}
	}

	return map[string]interface{}{
		"entity_count":   entityCount,
		"relation_count": relationCount,
		// relations_total 不过滤 status。★ 迁移报告必须用它 ——
		// MigrateLegacyTextEntities 转换全表，用 active 会少报。
		"relations_total": relationsTotal,
		"memory_hotspots": hotspots,
	}, nil
}

// RecentRelations 返回最近的关系边（不含实体），供只关心关系的调用方使用。
//
// ★ 为何需要它：
//
//	ListPersons 需要「人物 = 关系边两端 ∪ trait 边源」，但它走的是
//	Recall(nil, nil, 1, "") —— 那条路为了填 result.Entities 会加载
//
// t	**全部块（blockColumns 含稠密向量）**。
//
// t	Recall 全程 130ms：实体 3266 个、关系 30 条
//
//	即为了拿 30 条关系而反序列化了 3266 个块的向量。而 ListPersons
//	**只看 result.Relations**，那些实体完全是白付的。
//
// 注意 trait 边**在内**（只过滤 status），因为 ListPersons 要靠
// trait 前缀判定「源是人物」—— 过滤掉它会让特质主体漏出人物表。
func (g *GraphDB) RecentRelations(limit int) ([]Relation, error) {
	if limit <= 0 {
		limit = 30
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	rows, err := g.db.Query(
		`SELECT e.id, e.source_id, e.target_id, sb.text_content, tb.text_content,
				e.edge_type, COALESCE(e.confidence, 0), COALESCE(e.status, ''),
				COALESCE(e.session_id, ''), COALESCE(e.turn_id, 0), e.created_at,
				COALESCE((SELECT b.text_content FROM memory_block_edges c
				          JOIN memory_blocks b ON b.id = c.source_id
				          WHERE c.target_kind = 'edge' AND c.target_id = e.id
				            AND c.edge_type = 'contains'
				          LIMIT 1), '')
			 FROM memory_block_edges e
			 JOIN memory_blocks sb ON sb.id = e.source_id
			 JOIN memory_blocks tb ON tb.id = e.target_id
			 WHERE e.source_kind = 'block' AND e.target_kind = 'block'
				  AND COALESCE(e.status, '') = 'active'
			 ORDER BY e.created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var rels []Relation
	for rows.Next() {
		var rel Relation
		if err := rows.Scan(&rel.ID, &rel.SourceBlockID, &rel.TargetBlockID,
			&rel.SourceName, &rel.TargetName, &rel.RelationType,
			&rel.Confidence, &rel.Status, &rel.SessionID,
			&rel.TurnID, &rel.CreatedAt, &rel.SentenceText); err != nil {
			return nil, err
		}
		rels = append(rels, rel)
	}
	return rels, rows.Err()
}

// MergeEntities 合并两个实体：将 sourceName 的所有信息合并到 targetName
// 1. sourceName 的所有关系重新指向 targetName
// 2. targetName 的 mention_count 增加 sourceName 的计数
// 3. sourceName 彻底删除（不再残留 @merged_ 实体）
// 返回 (关系的重定向数, error)
func (g *GraphDB) MergeEntities(sourceName, targetName string) (int, error) {
	// ★ 委托给 MergeBlocks
	//
	// ★ 对外签名保持不变（source, target string）→ (int, error)：
	//   它是 SDK 公开接口（sdk/memory.go 的 Memory 接口），
	//   有 5 个调用方（sdk / toolcall / lua / proc / mocksdk）。
	//   改名会连带改 SDK 契约，那是另一次变更。
	//
	// ★ 返回值语义也保持：重定向的边数。
	return g.MergeBlocks(sourceName, targetName)
}

// ★★★ 改走块/边体系
//
//	SELECT id FROM entities WHERE name = ?
//	DELETE FROM relations WHERE source_id = ? OR target_id = ?
//	DELETE FROM entities WHERE id = ?
//
// 而旧表在停双写（c2bf963）后**不再增长** —— 于是这个函数是**纯空转**：
//
//	memory_blocks      Δ0
//	memory_block_edges Δ0
//
// ★ 危害不是「删不干净」，是**谎报**：工具层回「已彻底删除实体…及其所有关联关系」，
//
//	模型据此认为内容已消失（不再提及、或重新写入），
//	而 40+ 条关联边还在，后续召回继续命中它。
//	这比留残迹严重一级：残迹只是脏，谎报会让模型的行为跟着错。
//
// ★ 删块口径（用户明定「删除块」）：按**块文本精确匹配**定位，
//
// ★ 为什么按文本而不按 legacy entities.id：
//
// 旧表只是历史对照，不再是权威源；块才是活图谱的节点。
func (g *GraphDB) DeleteEntity(name string) (DeleteResult, error) {
	res, removed, err := g.deleteEntityLocked(name)
	// ★ 上报必须在锁释放后（见 GraphDB.onAccess 的死锁说明）。
	if err == nil {
		g.emitAccess(AccessEvent{Op: "delete", Removed: removed})
	}
	return res, err
}

func (g *GraphDB) deleteEntityLocked(name string) (DeleteResult, []string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	tx, err := g.db.Begin()
	if err != nil {
		return DeleteResult{}, nil, err
	}
	defer tx.Rollback()

	name = strings.TrimSpace(name)
	if name == "" {
		return DeleteResult{}, nil, fmt.Errorf("name 不能为空")
	}

	rows, err := tx.Query(
		`SELECT id FROM memory_blocks WHERE text_content = ? ORDER BY id`, name)
	if err != nil {
		return DeleteResult{}, nil, err
	}
	var blockIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return DeleteResult{}, nil, err
		}
		blockIDs = append(blockIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return DeleteResult{}, nil, err
	}
	rows.Close()

	if len(blockIDs) == 0 {
		// ★ 明确报「找不到」，不静默返回成功。
		//
		// 现在以块为准：块里没有就是没有。
		return DeleteResult{}, nil, fmt.Errorf("块 %q 不存在，删除未执行（可能已删除，或这个名字是关系文本而非端点块）", name)
	}

	ph := placeholders(len(blockIDs))
	args := make([]interface{}, len(blockIDs))
	for i, id := range blockIDs {
		args[i] = id
	}

	// ① 删全部关联边（关系边 + 指向这些块的 contains 结构边）。
	endpointCond := fmt.Sprintf(
		`(source_kind = 'block' AND source_id IN (%s)) OR (target_kind = 'block' AND target_id IN (%s))`,
		ph, ph)
	edgeArgs := append(append([]interface{}{}, args...), args...)
	edgeRes, err := tx.Exec(
		`DELETE FROM memory_block_edges WHERE `+endpointCond, edgeArgs...)
	if err != nil {
		return DeleteResult{}, nil, err
	}
	edgesDeleted, _ := edgeRes.RowsAffected()

	// ② 删块本身。
	blockRes, err := tx.Exec(
		`DELETE FROM memory_blocks WHERE id IN (`+ph+`)`, args...)
	if err != nil {
		return DeleteResult{}, nil, err
	}
	blocksDeleted, _ := blockRes.RowsAffected()

	// ③ 旧表同步删（若那一行还在）。
	if _, err := tx.Exec(
		`DELETE FROM relations WHERE source_id IN (SELECT id FROM entities WHERE name = ?)
		    OR target_id IN (SELECT id FROM entities WHERE name = ?)`, name, name); err != nil {
		return DeleteResult{}, nil, err
	}
	if _, err := tx.Exec(`DELETE FROM entities WHERE name = ?`, name); err != nil {
		return DeleteResult{}, nil, err
	}

	if err := tx.Commit(); err != nil {
		return DeleteResult{}, nil, err
	}

	// ④ 摘场景引用。必须在 Commit 之后 —— purgeStaleSceneRefsLocked 走 g.db，
	//   而这里的事务还没提交。
	g.purgeStaleSceneRefsLocked()

	return DeleteResult{Blocks: int(blocksDeleted), Edges: int(edgesDeleted)}, blockIDs, nil
}

// ★ 不返回单一数字，是因为「删了 1 个块」和「删了 0 个块 40 条边」

// Archive 把 days 天前的**关系边**标记为 archived。
//
// ★★★ 改走块/边体系
//
// ★ archived 与 deleted 的区别：archived 保留在库里（可回溯），
//
//	但不参与召回（读路径按 status='active' 过滤）。
func (g *GraphDB) Archive(days int) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	result, err := g.db.Exec(
		`UPDATE memory_block_edges
		 SET status = 'archived'
		 WHERE COALESCE(status, '') = 'active'
		   AND edge_type != 'contains'
		   AND created_at < datetime('now', ?)`,
		fmt.Sprintf("-%d days", days),
	)
	if err != nil {
		return 0, err
	}
	n, _ := result.RowsAffected()
	return int(n), nil
}

// ClearSentenceID 解除「关系 → 原句」的引用（LLM 复审后不再信任那句话）。
//
// ★★★ 改走块/边体系
//
// ⇒ ★★ 也就是说：它一直在清理**错误的行**。
//
//	旧表那一行的 sentence_id 纹丝不动，而边侧什么都没发生。
//	而这**没有任何报错** —— UPDATE 影响 0 行也是成功。
//
// ★ 幂等：边不存在时返回 nil（复审流程会重复调用）。
func (g *GraphDB) ClearSentenceID(edgeID int64) error {
	if edgeID == 0 {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	_, err := g.db.Exec(
		`DELETE FROM memory_block_edges
		 WHERE target_kind = 'edge' AND target_id = ? AND edge_type = 'contains'`,
		edgeID)
	return err
}

// CleanupOrphanedSentences 删除既无关系引用、也无媒体块边的句子，返回删除数。
//
// 两个条件都必须看：旧媒体实体被迁移成原生块后，那些句子可能只靠
// sentence --contains--> block 存活，若只看 relations 引用就会被误删，
// 连带把块边变成悬空引用。
func (g *GraphDB) CleanupOrphanedSentences() (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cleanupOrphanedSentencesLocked()
}

// cleanupOrphanedSentencesLocked 是 CleanupOrphanedSentences 的加锁内联版，
// 供已在写锁内的调用方（PurgeNoise）复用，避免自锁死。
func (g *GraphDB) cleanupOrphanedSentencesLocked() (int, error) {
	tx, err := g.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM memory_block_edges
		WHERE source_kind = 'sentence' AND source_id NOT IN (
			SELECT CAST(id AS TEXT) FROM sentences
			WHERE id IN (SELECT DISTINCT sentence_id FROM relations WHERE sentence_id != 0)
			   OR id IN (SELECT CAST(source_id AS INTEGER) FROM memory_block_edges WHERE source_kind = 'sentence')
		)`); err != nil {
		return 0, err
	}

	res, err := tx.Exec(`DELETE FROM sentences WHERE id NOT IN (
			SELECT DISTINCT sentence_id FROM relations WHERE sentence_id != 0
		) AND id NOT IN (
			SELECT CAST(source_id AS INTEGER) FROM memory_block_edges WHERE source_kind = 'sentence'
		)`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int(n), nil
}

func (g *GraphDB) Close() error {
	return g.db.Close()
}

func placeholders(n int) string {
	if n <= 0 {
		return "NULL"
	}
	b := make([]byte, 0, n*2-1)
	for i := 0; i < n; i++ {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, '?')
	}
	return string(b)
}

// FindRelations 按实体名与关系类型**精确**查找活跃关系（带原句）。
//
// 为什么需要精确查找：memory_edit 走的是「按包含匹配 Purge + 写入新三元组」，中间那一步会把旧关系的附加信息（置信度、场景、原句）一起丢掉。
func (g *GraphDB) FindRelations(subject, relationType, object string) ([]Relation, error) {
	// ★★★ 改走块/边体系
	//
	// 按**块文本**精确匹配两端块 —— 语义与旧表的 name = ? 一致。
	rows, err := g.db.Query(
		`SELECT e.id, e.source_id, e.target_id, sb.text_content, tb.text_content,
		        e.edge_type, COALESCE(e.confidence,0), COALESCE(e.status,''),
		        COALESCE(e.session_id,''), COALESCE(e.turn_id,0), e.created_at,
		        COALESCE((SELECT b.text_content FROM memory_block_edges c
		                  JOIN memory_blocks b ON b.id = c.source_id
		                  WHERE c.target_kind='edge' AND c.target_id = e.id
		                    AND c.edge_type='contains' LIMIT 1), '')
		 FROM memory_block_edges e
		 JOIN memory_blocks sb ON sb.id = e.source_id
		 JOIN memory_blocks tb ON tb.id = e.target_id
		 WHERE e.source_kind='block' AND e.target_kind='block'
		   AND e.edge_type != 'contains'
		   AND COALESCE(e.status,'') = 'active'
		   AND sb.text_content = ? AND e.edge_type = ? AND tb.text_content = ?`,
		subject, relationType, object)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Relation
	for rows.Next() {
		var rel Relation
		if err := rows.Scan(&rel.ID, &rel.SourceBlockID, &rel.TargetBlockID,
			&rel.SourceName, &rel.TargetName, &rel.RelationType,
			&rel.Confidence, &rel.Status, &rel.SessionID,
			&rel.TurnID, &rel.CreatedAt, &rel.SentenceText); err != nil {
			return nil, err
		}
		if rel.DateBucket == "" && !rel.CreatedAt.IsZero() {
			rel.DateBucket = rel.CreatedAt.Format("2006-01-02")
		}
		out = append(out, rel)
	}
	return out, rows.Err()
}

// columnExists 判断表里是否已有某列（SQLite 的 ALTER 无法改约束，只能按列探测后重建）。
func columnExists(tx *sql.Tx, table, column string) bool {
	rows, err := tx.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return false
		}
		if name == column {
			return true
		}
	}
	return false
}

// effectiveScenes 合并一条三元组的场景键（Scenes 多值 + Scene 单值），去重且保序。
func effectiveScenes(t Triple) []string {
	if len(t.Scenes) == 0 && t.Scene == "" {
		return nil
	}
	seen := make(map[string]bool, len(t.Scenes)+1)
	out := make([]string, 0, len(t.Scenes)+1)
	add := func(k string) {
		k = NormalizeSceneKey(k)
		if k == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, k)
	}
	for _, k := range t.Scenes {
		add(k)
	}
	add(t.Scene)
	return out
}

// sortRecallEntities 按模式给实体排序（原地），并回填 MatchRank。
//
// 相关性模式的三层键（从强到弱）：
//  1. 实词命中层级：完全相等(0) > 前缀(1) > 包含(2)。**最关键的一层**——
//     问 metrics 时「metrics服务端口8328」是前缀命中，而「metrics服务端口」类
//     实体只是包含命中，前者必须在前。
//  2. 提及次数降序：提及多的更可能是常用实体。
//  3. 名字长度升序：短名更可能是实体本身而非长描述（沿用 SQL 原口径）。
//
// 时间模式：UpdatedAt 倒序 → 提及次数降序 → 名字长度升序。
func sortRecallEntities(ents []Entity, rank map[int64]int, keywords []string, mode SortMode) {
	spec := make(map[int64]int, len(ents))
	for i := range ents {
		// 先算实词层级：只命中泛词时退回整体 rank（仍应召回，只是靠后）。
		spec[ents[i].ID] = bestSpecificRank(rank[ents[i].ID], ents[i].Name, keywords)
	}
	// 回填 MatchRank，供上层展示「为什么这条相关」。
	for i := range ents {
		ents[i].MatchRank = spec[ents[i].ID]
	}

	sort.SliceStable(ents, func(i, j int) bool {
		if mode == SortRecent {
			// Seq 优先：严格单调，不受秒级精度影响。
			if ents[i].Seq != ents[j].Seq {
				return ents[i].Seq > ents[j].Seq
			}
			if !ents[i].UpdatedAt.Equal(ents[j].UpdatedAt) {
				return ents[i].UpdatedAt.After(ents[j].UpdatedAt)
			}
		} else if spec[ents[i].ID] != spec[ents[j].ID] {
			return spec[ents[i].ID] < spec[ents[j].ID]
		}
		if ents[i].MentionCount != ents[j].MentionCount {
			return ents[i].MentionCount > ents[j].MentionCount
		}
		return len(ents[i].Name) < len(ents[j].Name)
	})
}

// sortRecallRelations 按同一模式给关系排序（原地）。
//
// 时间模式：CreatedAt 倒序 → TurnID 倒序 → ID 倒序。
//
// ★ 为什么必须带 TurnID/ID 两级兜底：SQLite 的 CURRENT_TIMESTAMP **只到秒**。
//
// 相关性模式下关系**保持召回顺序**（源头已按种子实体的相关性排过），
// 刻意不打乱 —— 邻接扩展的顺序本身带语义（从种子实体出发由近及远）。
func sortRecallRelations(rels []Relation, mode SortMode) {
	if mode != SortRecent {
		return
	}
	sort.SliceStable(rels, func(i, j int) bool {
		a, b := rels[i], rels[j]
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.After(b.CreatedAt)
		}
		if a.TurnID != b.TurnID {
			return a.TurnID > b.TurnID
		}
		return a.ID > b.ID
	})
}

// rankEntity 按「精确度层级 → 提及次数 → 名字长度」给实体排序（原地）。
//
// 为什么需要跨关键词归并：SQL 里已经算出了三层精确度（完全相等 > 前缀命中 > 包含命中），但那只是**单个关键词内**的排序。
//
// 排序键（从强到弱）：
//  1. rank：完全相等(0) > 前缀(1) > 包含(2)。**这是最关键的一层**——
//     问 metrics 时，「metrics服务端口8328」是前缀命中，而「metrics服务端口」
//     类实体是包含命中，前者必须在前。
//  2. mention_count 降序：提及多的更可能是常用实体。
//  3. 名字长度升序：短名更可能是实体本身而非长描述（沿用 SQL 的口径）。
//
// 稳定排序：rank 相同的实体保持原顺序（SQL 已在各关键词内排过），
// 避免同层内因合并而随机跳动 —— 那会让「第一次调用结果」与「第二次」不一致。
func rankEntity(ents []Entity, rank map[int64]int, keywords []string) {
	// specificity 为每个实体算「最有区分度的那个关键词」上的命中层级。
	//
	// ★ 为什么要区分「泛词」与「实词」：关键词里有「端口」「服务」
	// 这类泛词，实体名恰好就叫「端口」时它对泛词是**完全相等命中（rank=0）**，
	// 于是把真正的答案「metrics服务端口8328」（前缀命中 rank=1）压到了第二。
	// 「完全相等」只在**实词**上才算强信号。
	spec := make(map[int64]int, len(ents))
	for _, e := range ents {
		spec[e.ID] = bestSpecificRank(rank[e.ID], e.Name, keywords)
	}
	sort.SliceStable(ents, func(i, j int) bool {
		ri, rj := spec[ents[i].ID], spec[ents[j].ID]
		if ri != rj {
			return ri < rj
		}
		if ents[i].MentionCount != ents[j].MentionCount {
			return ents[i].MentionCount > ents[j].MentionCount
		}
		return len(ents[i].Name) < len(ents[j].Name)
	})
}

// rankOf 取实体的精确度层级；未记录时按最差处理（包含命中）。
func rankOf(rank map[int64]int, e Entity) int {
	if r, ok := rank[e.ID]; ok {
		return r
	}
	return 2
}

// genericKeywords 是区分不出实体的泛词：对它们做「完全相等」匹配没有意义。
//
// 判定标准：出现在大量实体名里的短词。
var genericKeywords = map[string]bool{
	"端口": true, "服务": true, "版本": true, "接口": true, "任务": true,
	"状态": true, "类型": true, "时间": true, "配置": true, "数量": true,
	"名称": true, "结果": true, "内容": true, "问题": true, "记录": true,
	"数据": true, "信息": true, "文件": true, "系统": true, "功能": true,
}

// bestSpecificRank 返回实体在**实词**关键词上的最佳命中层级。
//
// 若实体只命中泛词（全都不算实词），退回用整体 rank —— 它仍然该被召回，
// 只是排在命中实词的实体之后。
func bestSpecificRank(rank int, name string, keywords []string) int {
	best := -1
	lower := strings.ToLower(name)
	for _, kw := range keywords {
		if genericKeywords[strings.ToLower(kw)] {
			continue
		}
		lkw := strings.ToLower(kw)
		var r int
		switch {
		case lower == lkw:
			r = 0
		case strings.HasPrefix(lower, lkw):
			r = 1
		default:
			r = 2
		}
		if best < 0 || r < best {
			best = r
		}
	}
	if best < 0 {
		return rank // 只命中泛词
	}
	return best
}

// scanBlockRowWithRank 读「首列 int + 其余同 blockColumns」的行。
//
// 用于那些在块列**前面**多带一列的查询（如关键词精确度的 0/1/2 排序键）。
//
// 存在的唯一目的：让这类查询**不必手写 20+ 个 Scan 目标**。
// 手写清单与 blockColumns 是两份平行事实来源，加列时必漏一处 ——
// 本仓为此在同一处栽过两次（见调用点注释）。
func scanBlockRowWithRank(rows *sql.Rows) (int, MemoryBlock, error) {
	var b MemoryBlock
	var rank int
	var vectorJSON string
	var scene sql.NullString
	var frameTS sql.NullTime
	var pageSeq, inactive sql.NullInt64
	var pageKind, blockRole, callID sql.NullString
	var lastRecalled sql.NullTime
	if err := rows.Scan(&rank, &b.ID, &b.Modality, &b.Text,
		&b.MIME, &b.Size, &b.Width, &b.Height, &vectorJSON,
		&b.Fingerprint, &b.Source, &b.Tool, &scene, &b.SemanticType,
		&b.CreatedAt, &b.UpdatedAt,
		&frameTS, &pageSeq, &pageKind, &blockRole, &callID, &inactive,
		&lastRecalled); err != nil {
		return rank, b, err
	}
	if lastRecalled.Valid {
		b.LastRecalledAt = lastRecalled.Time
	}
	b.Scene = scene.String
	if frameTS.Valid {
		b.FrameTS = frameTS.Time
	}
	b.PageSeq = int(pageSeq.Int64)
	b.PageKind = PageKind(pageKind.String)
	b.BlockRole = BlockRole(blockRole.String)
	b.CallID = callID.String
	b.Inactive = inactive.Int64 != 0
	if vectorJSON != "" && vectorJSON != "null" {
		if err := json.Unmarshal([]byte(vectorJSON), &b.Vector); err != nil {
			return rank, b, fmt.Errorf("decode memory block %s vector: %w", b.ID, err)
		}
	}
	return rank, b, nil
}

// ddlMemoryBlocks 是 memory_blocks 表的**唯一 DDL 定义**。
//
// 现在生产 DDL 与测试重建都用这一份，加列只需改这里。
const ddlMemoryBlocks = `CREATE TABLE IF NOT EXISTS memory_blocks (
			id TEXT PRIMARY KEY,
			modality TEXT NOT NULL,
			text_content TEXT DEFAULT '',
			-- data 是媒体块的负载（union 的另一半）：文本块用 text_content，
			-- 媒体块用 data。字节随块同生同灭，块外不存在独立的字节存储层。
			data BLOB,
			mime TEXT DEFAULT '',
			size INTEGER DEFAULT 0,
			width INTEGER DEFAULT 0,
			height INTEGER DEFAULT 0,
			vector TEXT DEFAULT '',
			fingerprint TEXT DEFAULT '',
			source TEXT DEFAULT '',
			tool TEXT DEFAULT '',
			scene TEXT DEFAULT '',
			-- semantic_type 是实体的语义类别（Person / Animal / Concept），
			-- 对应旧 entities.type。2026-10-04 加入：social 层靠它
			-- 区分人物与特质，检索层靠它区分「谁」与「什么」。
			semantic_type TEXT DEFAULT '',
			-- ─── 段页式身份（2026-10-29）───
			-- frame_ts 是「帧号」，直接用时间戳（用户裁定：不另造自增编号）。
			-- 同一 frame_ts 的块必须整批待在同一层（不跨帧），见 MemoryBlock 的说明。
			frame_ts TIMESTAMP,
			-- page_seq 是帧内页序号（1..n）；与 frame_ts 一起构成页身份。
			page_seq INTEGER DEFAULT 0,
			-- page_kind: llm_round | tool_round
			page_kind TEXT DEFAULT '',
			-- block_role: request | response
			block_role TEXT DEFAULT '',
			-- call_id 是 tool_round 的配对键（tool_call ↔ tool_result）
			call_id TEXT DEFAULT '',
			-- inactive=1 表示该页不参与渲染（但仍可回读、仍在原层）
			inactive INTEGER DEFAULT 0,
			last_recalled_at TIMESTAMP,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`
