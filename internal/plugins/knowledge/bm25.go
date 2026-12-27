package knowledgeplugin

import (
	"math"
	"sort"
)

const (
	bm25K1 = 1.2
	bm25B  = 0.75
)

type bm25Doc struct {
	tf     map[string]int
	length int
}

type bm25Index struct {
	docs      map[string]*bm25Doc
	df        map[string]int
	totalDocs int
	totalLen  int
}

func newBM25Index() *bm25Index {
	return &bm25Index{docs: map[string]*bm25Doc{}, df: map[string]int{}}
}

func (b *bm25Index) size() int {
	if b == nil {
		return 0
	}
	return len(b.docs)
}

func (b *bm25Index) add(id, text string) {
	if b == nil || id == "" {
		return
	}
	b.remove(id)
	tokens := identifierTokenizer(text)
	tf := make(map[string]int, len(tokens))
	for _, t := range tokens {
		tf[t]++
	}
	b.docs[id] = &bm25Doc{tf: tf, length: len(tokens)}
	for t := range tf {
		b.df[t]++
	}
	b.totalDocs++
	b.totalLen += len(tokens)
}

func (b *bm25Index) remove(id string) {
	if b == nil {
		return
	}
	doc := b.docs[id]
	if doc == nil {
		return
	}
	for t := range doc.tf {
		if b.df[t] > 0 {
			b.df[t]--
			if b.df[t] == 0 {
				delete(b.df, t)
			}
		}
	}
	b.totalLen -= doc.length
	b.totalDocs--
	delete(b.docs, id)
}

func (b *bm25Index) rebuild(items map[string]*Knowledge, textOf func(id, content string) string) {
	if b == nil {
		return
	}
	b.docs = map[string]*bm25Doc{}
	b.df = map[string]int{}
	b.totalDocs = 0
	b.totalLen = 0
	for id, k := range items {
		if k == nil {
			continue
		}
		text := k.Content
		if textOf != nil {
			text = textOf(id, text)
		}
		b.add(id, text)
	}
}

func (b *bm25Index) search(query string) []scoreHit {
	if b == nil || len(b.docs) == 0 || b.totalDocs == 0 {
		return nil
	}
	qTokens := identifierTokenizer(query)
	if len(qTokens) == 0 {
		return nil
	}
	qtf := make(map[string]int, len(qTokens))
	for _, t := range qTokens {
		qtf[t]++
	}
	avgdl := float64(b.totalLen) / float64(b.totalDocs)
	if avgdl <= 0 {
		return nil
	}
	out := make([]scoreHit, 0, len(b.docs))
	for id, doc := range b.docs {
		dl := float64(doc.length)
		score := 0.0
		for t, qn := range qtf {
			f := doc.tf[t]
			if f <= 0 {
				continue
			}
			df := b.df[t]
			idf := math.Log((float64(b.totalDocs-df)+0.5)/(float64(df)+0.5) + 1)
			denom := float64(f) + bm25K1*(1-bm25B+bm25B*dl/avgdl)
			score += float64(qn) * idf * (float64(f) * (bm25K1 + 1)) / denom
		}
		if score > 0 {
			out = append(out, scoreHit{id: id, score: score})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].score != out[j].score {
			return out[i].score > out[j].score
		}
		return out[i].id < out[j].id
	})
	return out
}
