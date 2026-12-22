package memory

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"
)

// 存量实体迁移为块节点（entities 退场第 3 步）。
//
// 为什么需要entities 是旧形态：只有 name/type/mention_count，没有向量；而块节点(memory_blocks) 带 vector+fingerprint/modality，是节点的正统形态。
//
// 迁成什么形态
//	sentence(实体名作为一句「陈述」) --contains--> block(实体名, 带向量)
//
// 关系则转成 block 边：
//	block(主语) -[关系类型]-> block(宾语)
//
// 为什么不拆字段：拆（LLM 三元组化）是**提升召回**的动作，与「换存储格式」
// 是两件事。混在一起做会让这次迁移既不可回滚也不可验证 —— 迁完不知道
// 召回变好还是变坏。拆分留给迁移后单独跑（有独立的探针判定标准）。
//
// 回滚
// 全程单事务，任何一步失败整体回滚：半途中断会留下既没有实体也没有块的
// 关系，信息静默消失（与 MigrateLegacyMediaEntities 同款考量）。
// 另：调用方应在迁移前自行快照 graph.db —— 本函数**不删数据**，
// 只在全部成功后由调用方决定是否清理旧表。

// MigrateResult 是存量迁移的统计。
type MigrateResult struct {
	Sentences     int `json:"sentences"`
	Blocks        int `json:"blocks"`
	Edges         int `json:"edges"`
	SkippedOrphan int `json:"skipped_orphan"`
	// DedupedEdges 是**被去重**的边数：relations 表里有完全重复的(source,target,type) 三元组，边表按唯一键存 ⇒ 实际写入少于遍历数。
	DedupedEdges int `json:"deduped_edges"`
	SkippedNoVec int `json:"skipped_no_vector"`
}

// EntityEmbedder 为一个实体名算向量与空间指纹。
//
// 由调用方注入（持有 embedding provider 的一方）。返回 nil 向量表示
// 「这个实体算不出向量」——迁移**继续但不计为成功块**，不编造零向量。
type EntityEmbedder func(entityName string) (vec []float64, fingerprint string)

// MigrateLegacyTextEntities 把文本类实体迁移成块节点。
//
// embed 为 nil 时仍迁移（块不带向量，只是不参与向量召回）—— 这是可接受的
// 中间态：结构对了，向量可以后续回填（RecallBlocks 对无向量的块直接跳过）。// MigrateLegacyTextEntities 把文本类实体迁移成块节点。
//
// embed 为 nil 时仍迁移（块不带向量，只是不参与向量召回）—— 这是可接受的
// 中间态：结构对了，向量可以后续回填（RecallBlocks 对无向量的块直接跳过）。
//
// ★ 三个阶段，慢操作不进事务
//
//	阶段一 读快照（RLock，短）    取出全部实体与关系到内存
//	阶段二 算向量（无锁）          embed 回调可能很慢
//	阶段三 写事务落库（Lock）      句子 + 块 + 边
func (g *GraphDB) MigrateLegacyTextEntities(embed EntityEmbedder) (MigrateResult, error) {
	var res MigrateResult

	ents, rels, err := g.readLegacySnapshot()
	if err != nil {
		return res, err
	}

	// ── 阶段二：锁外算向量 ──
	vectors := make(map[int64][]float64, len(ents))
	fps := make(map[int64]string, len(ents))
	if embed != nil {
		for _, e := range ents {
			if vec, fp := embed(e.name); len(vec) > 0 {
				vectors[e.id] = vec
				fps[e.id] = fp
			} else {
				res.SkippedNoVec++
			}
		}
	} else {
		res.SkippedNoVec = len(ents)
	}

	// ── 阶段三：写事务落库 ──
	g.mu.Lock()
	defer g.mu.Unlock()

	tx, err := g.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	entToBlock := make(map[int64]string, len(ents))
	for _, e := range ents {
		// 实体名同时充当「句子」（陈述）与「块文本」：迁移期 1:1 对应，
		// 不做内容改写 —— 改写属于拆分，不属于迁移。
		// ★ 不再建 sentences 行（方案 A 退场）。
		//
		// 现在：原句块（blk_src_<hash>）--contains--> 迁移块
		// 与蒸馏路径（0586f6b）用同一套原句块形态。
		blockID := legacyEntityBlockID(e.id, e.name)
		src := NewSentenceBlock(e.name, e.createdAt, e.updatedAt)
		srcBlockID := src.ID
		if _, err := putBlockTx(tx, src); err != nil {
			return res, fmt.Errorf("put sentence block for entity %d: %w", e.id, err)
		}
		if _, err := putBlockTx(tx, MemoryBlock{
			ID:          blockID,
			Modality:    BlockText,
			Text:        e.name,
			Vector:      vectors[e.id],
			Fingerprint: fps[e.id],
			Source:      "legacy-entity",
			CreatedAt:   e.createdAt,
			UpdatedAt:   e.updatedAt,
		}); err != nil {
			return res, fmt.Errorf("put block for entity %d: %w", e.id, err)
		}
		if err, _ := addBlockEdgeTx(tx, "block", srcBlockID,
			"block", blockID, "contains"); err != nil {
			return res, fmt.Errorf("link block %s: %w", blockID, err)
		}
		entToBlock[e.id] = blockID
		// 注意：res.Sentences 不再递增 —— 统计口径改为「原句块」
		res.Blocks++
	}

	for _, r := range rels {
		src, ok1 := entToBlock[r.src]
		tgt, ok2 := entToBlock[r.tgt]
		if !ok1 || !ok2 {
			res.SkippedOrphan++
			continue
		}
		edgeType := strings.TrimSpace(r.typ)
		if edgeType == "" {
			// 空类型会被 addBlockEdgeTx 拒绝（端点与类型都必填）。
			// 用明确占位名而不是跳过 —— 关系的**存在**本身是信息。
			edgeType = "related_to"
		}
		// ★ 只在**真的新增**时计数 —— 否则报告会多算被去重的那些。
		//
		// ★★ 用 addMigratedRelationTx 而不是 addBlockEdgeTx：后者是**结构边**写入器，去重条件带 `session_id=''`⇒ 每一条带 session 的要迁移的关系都会被判成「已存在」而跳过。
		//
		// 读侧切块之后 Purge 只改块侧，旧 relations 行**仍停在 active**。
		//
		// ⇒ 迁移时额外查一次块侧：块侧已 deleted 的旧行不迁成 active。
		// ★★ 判定标准：**精确**匹配块侧那条边
		effectiveStatus := r.status
		if effectiveStatus == "" || effectiveStatus == "active" {
			var blockDeleted int
			if err := tx.QueryRow(`
				SELECT COUNT(*) FROM memory_block_edges e
				JOIN memory_blocks sb ON sb.id = e.source_id
				JOIN memory_blocks tb ON tb.id = e.target_id
				WHERE e.source_kind='block' AND e.target_kind='block'
				  AND e.edge_type = ?
				  AND COALESCE(sb.text_content,'') = (SELECT name FROM entities WHERE id = ?)
				  AND COALESCE(tb.text_content,'') = (SELECT name FROM entities WHERE id = ?)
				  AND COALESCE(e.session_id,'') = ?
				  AND COALESCE(e.status,'') = 'deleted'`,
				edgeType, r.src, r.tgt, r.sessionID).Scan(&blockDeleted); err != nil {
				return res, fmt.Errorf("check block-side status: %w", err)
			}
			if blockDeleted > 0 {
				effectiveStatus = EdgeDeleted
			}
		}
		err, added := addMigratedRelationTx(tx, src, tgt, edgeType,
			r.confidence, r.sessionID, r.turnID, effectiveStatus)
		if err != nil {
			return res, fmt.Errorf("migrate relation %d: %w", r.id, err)
		}
		if !added {
			res.DedupedEdges++
			continue
		}
		res.Edges++
	}

	// ★ 为 sentences 表的原文补建原句块。
	//
	// 形态与迁移块的父节点一致：blk_src_<sha256(Text[:12])>，无向量。
	// 已有原句块（entities 迁移建的）会被 putBlockTx 的 ON CONFLICT 跳过，
	// 所以重复跑是幂等的。
	sentRows, err := tx.Query(`SELECT text FROM sentences
		WHERE text IS NOT NULL AND TRIM(text) != ''`)
	if err != nil {
		return res, fmt.Errorf("read sentences for migration: %w", err)
	}
	for sentRows.Next() {
		var text string
		if err := sentRows.Scan(&text); err != nil {
			_ = sentRows.Close()
			return res, err
		}
		sb := NewSentenceBlock(text, time.Time{}, time.Time{})
		if _, err := putBlockTx(tx, sb); err != nil {
			_ = sentRows.Close()
			return res, fmt.Errorf("put sentence block: %w", err)
		}
		res.Sentences++
	}
	if err := sentRows.Err(); err != nil {
		_ = sentRows.Close()
		return res, err
	}
	_ = sentRows.Close()

	if err := tx.Commit(); err != nil {
		return res, err
	}
	log.Printf("[graph] legacy entity migration complete: %d sentences, %d blocks, %d edges "+
		"(skipped orphan relations %d, deduped edges %d, no vector %d)",
		res.Sentences, res.Blocks, res.Edges,
		res.SkippedOrphan, res.DedupedEdges, res.SkippedNoVec)
	return res, nil
}

type legacyEnt struct {
	id                   int64
	name                 string
	createdAt, updatedAt time.Time
}

// MemoryBlock 的时间戳来自源实体 —— 值覆盖维度（同一属性先后给两个值）靠的就是时序。
type legacyRel struct {
	id, src, tgt int64
	typ          string
	createdAt    time.Time
	confidence   float64
	sessionID    string
	turnID       int
	status       string
}

// readLegacySnapshot 在短读锁内取全部实体与关系。
func (g *GraphDB) readLegacySnapshot() ([]legacyEnt, []legacyRel, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	rows, err := g.db.Query(`SELECT id, name,
		COALESCE(created_at, ''),
		COALESCE(updated_at, '')
		FROM entities
		WHERE name IS NOT NULL AND TRIM(name) != '' ORDER BY id`)
	if err != nil {
		return nil, nil, err
	}
	var ents []legacyEnt
	for rows.Next() {
		var e legacyEnt
		var created, updated string
		if err := rows.Scan(&e.id, &e.name, &created, &updated); err != nil {
			rows.Close()
			return nil, nil, err
		}
		e.createdAt = parseLegacyTime(created)
		e.updatedAt = parseLegacyTime(updated)
		ents = append(ents, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	relRows, err := g.db.Query(`SELECT id, source_id, target_id,
		COALESCE(relation_type, ''),
		COALESCE(confidence, 0), COALESCE(session_id, ''),
		COALESCE(turn_id, 0), COALESCE(status, '')
		FROM relations ORDER BY id`)
	if err != nil {
		return nil, nil, err
	}
	var rels []legacyRel
	for relRows.Next() {
		var r legacyRel
		if err := relRows.Scan(&r.id, &r.src, &r.tgt, &r.typ,
			&r.confidence, &r.sessionID, &r.turnID, &r.status); err != nil {
			relRows.Close()
			return nil, nil, err
		}
		rels = append(rels, r)
	}
	relRows.Close()
	return ents, rels, relRows.Err()
}

// legacyEntityBlockID 由**实体 id**派生块 id。
//
// 用 id 而非内容：实体的 name 是 UNIQUE 的，但迁移期同一句话可能既是实体
// 又是句子（下面第 3 步会把关系句子也建成块），用内容派生会撞。
// 实体 id 保证块 id 稳定且可重复迁移（幂等）。
func legacyEntityBlockID(entityID int64, name string) string {
	return fmt.Sprintf("blk_ent_%d_%s", entityID, shortHash(name))
}

func shortHash(s string) string {
	var h uint64 = 14695981039346656037
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return fmt.Sprintf("%08x", uint32(h))
}

// legacyTimeLayouts 是旧库里时间列出现过的格式。
//
// entities.created_at 声明为 TIMESTAMP 但 SQLite 是弱类型：经由COALESCE 或历史写入路径存进去的可能是裸字符串，driver 会把它作为string 返回（直接扫进 time.Time 会报 unsupported Scan）。
var legacyTimeLayouts = []string{
	"2006-01-02 15:04:05.999999999-07:00",
	"2006-01-02 15:04:05-07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05.999999999Z07:00",
	"2006-01-02T15:04:05Z07:00",
	"2006-01-02T15:04:05",
	"2006-01-02",
}

// parseLegacyTime 解析旧库时间列；空值或无法识别时返回零值，
// 由 putBlockTx 兜底成 NOW()（宁可丢时序，也不能编造一个错的时刻）。
func parseLegacyTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	for _, layout := range legacyTimeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	log.Printf("[graph] legacy timestamp %q format unrecognized, block will use current time (temporal ordering lost)", s)
	return time.Time{}
}

// ── 事务内工具（与 block.go 的公开方法同款语义，但共用同一个 tx）──

func ensureSentenceTx(tx *sql.Tx, text string) (int64, error) {
	if _, err := tx.Exec(`INSERT OR IGNORE INTO sentences (text) VALUES (?)`, text); err != nil {
		return 0, err
	}
	var id int64
	if err := tx.QueryRow(`SELECT id FROM sentences WHERE text = ?`, text).Scan(&id); err != nil {
		return 0, err
	}
	return id, nil
}

// ★ 返回值：第一个是**是否真的新建了行**（供星图「生长」动画区分新建/更新），
// 第二个是 error。
//
// 为何要区分：星图的「生长」动画只该在**真·新块**上播。若把「写过了」
// 也算新建，重复提交同一事实（LLM 高频重试）会让旧块反复长出来 ——
// 看着像新记忆，实际是同一个东西。
func putBlockTx(tx *sql.Tx, b MemoryBlock) (bool, error) {
	vectorJSON := ""
	if len(b.Vector) > 0 {
		raw, err := json.Marshal(b.Vector)
		if err != nil {
			return false, err
		}
		vectorJSON = string(raw)
	}
	// 时间戳显式写入（COALESCE 兜底 NOW()）：值覆盖维度依赖块间先后，
	// 全部落成同一时刻就等于把时序抹平。
	//
	// ★★ 但「零值」要区分两种语义
	//
	//	① 迁移/蒸馏显式指定时间  → 用它
	//	② 调用方未指定（零值）    → 填 now，但**绝不覆盖已有时间**
	//
	// 而时序是**仲裁的前提**（arbitration.go 靠 CreatedAt 判断谁取代谁）。
	// ⇒ 零值时 UPDATE 分支**不碰时间列**。
	created := b.CreatedAt
	updated := b.UpdatedAt
	explicitTime := !created.IsZero()
	if !explicitTime {
		created = time.Now()
	}
	if updated.IsZero() {
		if explicitTime {
			updated = created
		} else {
			updated = created
		}
	}
	// 只有显式指定时间时才在 UPDATE 分支写时间列
	tsUpdate := "created_at = excluded.created_at, updated_at = excluded.updated_at"
	if !explicitTime {
		tsUpdate = "updated_at = memory_blocks.updated_at"
	}
	// ★ 先用 SELECT 判定「是否已存在」，而不是靠 RETURNING (xmax = 0)。
	//
	// 代价：多一次主键查找。这是索引点查，开销可忽略；
	// 而它换来的是可靠的「新建 vs 更新」判定标准 —— 星图的生长动画依赖它，
	// 报错就等于整个记忆写入失败（比多一次点查贵得多）。
	var existed int
	switch err := tx.QueryRow(`SELECT 1 FROM memory_blocks WHERE id = ?`, b.ID).Scan(&existed); err {
	case nil:
		// 已存在 ⇒ 本次是更新，不算新建。
	case sql.ErrNoRows:
		// 不存在 ⇒ 本次会新建。
	default:
		return false, err
	}

	_, err := tx.Exec(`INSERT INTO memory_blocks
		(id, modality, text_content, data, mime, size, width, height,
		 vector, fingerprint, source, tool, scene, semantic_type, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			modality = excluded.modality,
			text_content = excluded.text_content,
			vector = excluded.vector,
			fingerprint = excluded.fingerprint,
			source = excluded.source,
			semantic_type = CASE WHEN excluded.semantic_type != ''
				THEN excluded.semantic_type ELSE memory_blocks.semantic_type END,
			`+tsUpdate,
		b.ID, b.Modality, b.Text, b.Data, b.MIME, b.Size, b.Width, b.Height,
		vectorJSON, b.Fingerprint, b.Source, b.Tool, b.Scene, b.SemanticType,
		created, updated)
	if err != nil {
		return false, err
	}
	return existed == 0, nil
}

// ★ 返回 (error, 是否真的新增了一行)。第二个返回值是给报告口径用的 ——
//
//	`INSERT OR IGNORE` 静默去重时它为 false。
func addBlockEdgeTx(tx *sql.Tx, sourceKind, sourceID, targetKind, targetID, edgeType string) (error, bool) {
	for _, ep := range []struct{ kind, id string }{
		{sourceKind, sourceID}, {targetKind, targetID}} {
		var n int
		var err error
		switch ep.kind {
		case "block":
			err = tx.QueryRow(`SELECT COUNT(*) FROM memory_blocks WHERE id = ?`, ep.id).Scan(&n)
		case "sentence":
			err = tx.QueryRow(`SELECT COUNT(*) FROM sentences WHERE CAST(id AS TEXT) = ?`, ep.id).Scan(&n)
		default:
			err = fmt.Errorf("invalid graph node kind %q", ep.kind)
		}
		if err != nil {
			return err, false
		}
		if n == 0 {
			return fmt.Errorf("%s graph node %s does not exist", ep.kind, ep.id), false
		}
	}
	// ★ 显式查重：边表升格去掉了 UNIQUE 约束（关系边要能并存多条），
	// 而 INSERT OR IGNORE 的去重正是靠那个 UNIQUE 实现的。
	// 不查重的话迁移跑第二遍会插出重复的 contains 边
	var existing int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM memory_block_edges
		WHERE source_kind=? AND source_id=? AND target_kind=? AND target_id=?
		  AND edge_type=? AND COALESCE(session_id,'')=''`,
		sourceKind, sourceID, targetKind, targetID, edgeType).Scan(&existing); err != nil {
		return err, false
	}
	if existing > 0 {
		return nil, false // 已存在：结构边幂等（不算新增）
	}

	res, err := tx.Exec(`INSERT INTO memory_block_edges
		(source_kind, source_id, target_kind, target_id, edge_type)
		VALUES (?, ?, ?, ?, ?)`, sourceKind, sourceID, targetKind, targetID, edgeType)
	if err != nil {
		return err, false
	}
	// ★ 返回「是否真的新增了一行」。
	n, err := res.RowsAffected()
	if err != nil {
		return err, false
	}
	return nil, n > 0
}

// LegacyEntity 是存量实体的一条只读快照。
type LegacyEntity struct {
	ID   int64
	Name string
}

// LegacyEntities 读出存量实体，供拆分/迁移命令使用。
//
// 只读，不删任何东西 —— 方案 A 里旧表的清理由调用方在验证通过后
// 单独执行（见 cmd/homed-graph-migrate 的说明）。
//
// limit <= 0 表示不限。分批是为了让拆分能增量推进（CPU 上 1.7b 模型
// 每条约 1~2 秒，全量 188 条要 3~6 分钟）。
func (g *GraphDB) LegacyEntities(limit, minLen int) ([]LegacyEntity, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	query := `SELECT id, name FROM entities
		WHERE name IS NOT NULL AND TRIM(name) != ''`
	args := []any{}
	if minLen > 0 {
		query += ` AND LENGTH(name) >= ?`
		args = append(args, minLen)
	}
	query += ` ORDER BY id`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := g.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LegacyEntity
	for rows.Next() {
		var e LegacyEntity
		if err := rows.Scan(&e.ID, &e.Name); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// CountLegacyEntitiesByType 统计旧表 entities 里某类型的行数。
//
// ★ 用途：判定标准「迁移后旧表不该残留 X」。
//
// 读侧切块之后，Recall 返回的东西既可能是块也可能是旧表行，
// 而两者 Name/Type 可能完全一样 —— 光看召回结果分不出来。
// 于是判定标准必须**直查旧表**，而那是本包的私有 db。
//
// ★ 只读，无副作用。minLen=0 表示不限名长。
//
// ★ 它存在的另一理由：`LegacyEntity` 只带 ID/Name（不含 Type），
//
//	所以拿它做「按类型核查」并不够用。
func (g *GraphDB) CountLegacyEntitiesByType(entityType string) (int, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	var n int
	if err := g.db.QueryRow(
		`SELECT COUNT(*) FROM entities WHERE type = ?`, entityType).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// LegacyRowCount 执行一条**只读**的 COUNT 查询并返回行数。
//
// ★ 为什么需要它
//
//	Introspect 的 entity_count / relation_count 在读侧切块之后
//	数的是**块侧**。而迁移报告要的是「旧表还剩多少没迁走」——
//	用 Introspect 的数会得到「关系 0」这种**假的结论**，
//	进而让运维以为「早就迁完了」而跳过迁移。
//
// ★ 风险控制：query 必须是完整的 SELECT COUNT(*) 语句。
//
//	这不是「内部函数所以可以放心拼接」—— 迁移命令会接收用户给的
//	-db 路径，而这类拼接口子在出错时很难定位。
//	所以：只允许 COUNT、只允许单表、表名白名单在调用方校验。
//	违反任一条直接拒绝，而不是执行。
func (g *GraphDB) LegacyRowCount(query string) (int, error) {
	q := strings.TrimSpace(query)
	upper := strings.ToUpper(q)
	if !strings.HasPrefix(upper, "SELECT COUNT(*) FROM ") {
		return 0, fmt.Errorf("LegacyRowCount: 只允许 SELECT COUNT(*) FROM <table>")
	}
	rest := q[len("SELECT COUNT(*) FROM "):]
	up := strings.ToUpper(rest)
	// ★ 关键字一律按「子串」判定，不要按「前缀/后缀长度」判定。
	for _, banned := range []string{" JOIN ", " GROUP BY ", " UNION ", ";"} {
		if strings.Contains(up, banned) || strings.HasPrefix(up, strings.TrimSpace(banned)) {
			return 0, fmt.Errorf("LegacyRowCount: 不允许 %q", strings.TrimSpace(banned))
		}
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	var n int
	if err := g.db.QueryRow(q).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// addMigratedRelationTx 迁移一条**旧 relations 行**到独立关系边。
//
// ★★ 为什么不复用 addBlockEdgeTx
//
//	addBlockEdgeTx 是**结构边**写入器：去重条件里带
//	`COALESCE(session_id,'')=''`（结构边无 session），
//	而且它只写 5 列，不带 confidence / session / turn / status。
//
//	而迁移的关系边**恰恰要带 session_id** —— 于是那个去重条件
//	会让**每一条**要迁移的边都被判成「已存在」而跳过。
//
// ★ 去重口径：同 (source, target, edge_type, session_id) 视为同一条。
//
//	生产 relations 里有 21 组完全重复的三元组——
//	它们是**迁移期历史重复**（同一事实被记了两次，同一会话内），
//	按 session 收敛掉是对的；而**跨会话**的重复是真实的多次陈述，
//	必须各存一条（关系边按设计允许并存多条）。
//
// ★ status：旧表有 deleted/archived 的关系不应迁成 active ——
func addMigratedRelationTx(tx *sql.Tx, src, tgt, edgeType string,
	confidence float64, sessionID string, turnID int, status string) (error, bool) {
	if src == "" || tgt == "" || edgeType == "" {
		return fmt.Errorf("migrate relation: endpoints and type required"), false
	}
	var existing int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM memory_block_edges
		WHERE source_kind='block' AND source_id=?
		  AND target_kind='block' AND target_id=?
		  AND edge_type=? AND COALESCE(session_id,'')=?`,
		src, tgt, edgeType, sessionID).Scan(&existing); err != nil {
		return err, false
	}
	if existing > 0 {
		return nil, false
	}

	// ★ 非 active 的旧关系迁成 deleted，不迁成 active。
	if status != "" && status != "active" {
		status = EdgeDeleted
	}
	if status == "" {
		status = EdgeActive
	}
	res, err := tx.Exec(`INSERT INTO memory_block_edges
		(source_kind, source_id, target_kind, target_id, edge_type,
		 confidence, status, session_id, turn_id, created_at)
		VALUES ('block', ?, 'block', ?, ?, ?, ?, ?, ?, ?)`,
		src, tgt, edgeType, confidence, status, sessionID, turnID,
		time.Now())
	if err != nil {
		return err, false
	}
	n, _ := res.RowsAffected()
	return nil, n > 0
}

// SeedLegacyMediaEntity 为**测试**在旧表造一条媒体实体。
//
// ★★ 为什么需要它
//
// 迁移的输入是旧表 `entities WHERE type='Media'`。
//
// ★ 这比直接失败更糟：它让「迁移还对不对」这个问题**无法回答**。
//
// ★ 所以把「旧表长什么样」显式化：测试直接写旧表，
//
//	迁移动作与被迁数据彼此独立。
//
// ⚠ 仅供测试使用 —— 生产代码不应有这条路径。
//
//	真正的迁移只读旧表，从不写。
func (g *GraphDB) SeedLegacyMediaEntity(name, entityType string) (int64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	res, err := g.db.Exec(`INSERT INTO entities (name, type) VALUES (?, ?)`,
		name, entityType)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// SeedLegacySentenceRow 为**测试**在旧表造一条原句行。
//
// ⚠ 仅供测试。与 SeedLegacyMediaEntity 同理 ——
// 迁移的输入是旧表，测试必须能直接构造它
// （Commit 已不写旧表，见那个函数的注释）。
func (g *GraphDB) SeedLegacySentenceRow(text string) (int64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	res, err := g.db.Exec(`INSERT OR IGNORE INTO sentences (text) VALUES (?)`, text)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// LinkLegacyEntityToSentence 为**测试**造一条旧 relations 行，
// 把媒体实体与原句关联起来（迁移靠它找到「该挂到哪句上」）。
func (g *GraphDB) LinkLegacyEntityToSentence(entityID, sentenceID int64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, err := g.db.Exec(
		`INSERT INTO relations (source_id, target_id, relation_type, confidence,
		                        session_id, turn_id, date_bucket, sentence_id)
		 VALUES (?, ?, '内容', 1.0, 'legacy', 0, '', ?)`,
		entityID, sentenceID, sentenceID)
	return err
}

// SeedLegacyEntity 为**测试**在旧表 entities 造一行。
//
// ⚠ 仅供测试。迁移的输入是旧表，而旧表双写已停
//
//	⇒ Commit 不再产生这份数据 ⇒ 测试必须能直接构造它。
//	否则「迁移输入为空 ⇒ 迁出 0 条」会假通过。
//
// 见 seedLegacy（无自动守护，靠 review）。
func (g *GraphDB) SeedLegacyEntity(name, entityType string) (int64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var id int64
	err := g.db.QueryRow(`SELECT id FROM entities WHERE name = ?`, name).Scan(&id)
	if err == nil {
		return id, nil
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	res, err := g.db.Exec(`INSERT INTO entities (name, type) VALUES (?, ?)`,
		name, entityType)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// SeedLegacyRelation 为**测试**在旧表 relations 造一行（按实体名）。
//
// ⚠ 仅供测试，见 SeedLegacyEntity。
func (g *GraphDB) SeedLegacyRelation(subject, object, relType string,
	confidence float64, sessionID string, turnID int) (int64, int64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	sid, err := g.seedLegacyEntityID(subject)
	if err != nil {
		return 0, 0, err
	}
	tid, err := g.seedLegacyEntityID(object)
	if err != nil {
		return 0, 0, err
	}
	res, err := g.db.Exec(
		`INSERT INTO relations (source_id, target_id, relation_type, confidence,
		                        session_id, turn_id, date_bucket, sentence_id)
		 VALUES (?, ?, ?, ?, ?, ?, '', 0)`,
		sid, tid, relType, confidence, sessionID, turnID)
	if err != nil {
		return 0, 0, err
	}
	if _, err := res.LastInsertId(); err != nil {
		return 0, 0, err
	}
	return sid, tid, nil
}

func (g *GraphDB) seedLegacyEntityID(name string) (int64, error) {
	var id int64
	err := g.db.QueryRow(`SELECT id FROM entities WHERE name = ?`, name).Scan(&id)
	if err == nil {
		return id, nil
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	res, err := g.db.Exec(`INSERT INTO entities (name, type) VALUES (?, 'Concept')`, name)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// LinkLegacyTripleToSentence 为**测试**把某条三元组的原句关联上。
//
// ⚠ 仅供测试。迁移靠 relations.sentence_id 找到
// 「原句要建块」与「关系该挂到哪句上」。
func (g *GraphDB) LinkLegacyTripleToSentence(subject, object, relType string, sentenceID int64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	sid, err := g.seedLegacyEntityID(subject)
	if err != nil {
		return err
	}
	tid, err := g.seedLegacyEntityID(object)
	if err != nil {
		return err
	}
	_, err = g.db.Exec(
		`UPDATE relations SET sentence_id = ?
		 WHERE source_id = ? AND target_id = ? AND relation_type = ?`,
		sentenceID, sid, tid, relType)
	return err
}
