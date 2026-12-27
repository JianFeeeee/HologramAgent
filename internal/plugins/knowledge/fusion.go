package knowledgeplugin

// fuseLexPrimary returns lexical BM25 hits when any exist; dense is only a
// fallback for queries with no lexical match. This avoids diluting precise
// lexical results with weak Chinese-CLIP text neighbors.
func fuseLexPrimary(lex, dense []scoreHit) []scoreHit {
	if len(lex) > 0 {
		return lex
	}
	return dense
}

// lexHits returns BM25 lexical candidates sorted by descending score.
func (s *Store) lexHits(query string) []scoreHit {
	if s == nil || s.lex == nil || s.lex.size() == 0 {
		return nil
	}
	return s.lex.search(query)
}

// searchLexOnly 是**只有词法路**时的检索入口。
// 用在稠密路向量化为空/失败的场合（空查询、模型未就绪）：此时词法路不依赖模型，
// 仍能按字面命中。它不取 s.mu —— 唯一调用方 SearchIn 已持读锁。
func (s *Store) searchLexOnly(query string, inScope func(string) bool, topK int) []*Knowledge {
	hits := s.lexHits(query)
	if len(hits) == 0 {
		return nil
	}
	out := make([]*Knowledge, 0, topK)
	for _, h := range hits {
		if !inScope(h.id) {
			continue
		}
		if k, ok := s.items[h.id]; ok {
			out = append(out, k)
		}
		if len(out) >= topK {
			break
		}
	}
	return out
}
