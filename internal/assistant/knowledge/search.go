/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\knowledge\search.go
 * @Description: 混合检索：向量余弦 + BM25 风格关键词打分，经 RRF 融合排序
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package knowledge

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/infra/metrics"
)

const (
	// rrfK RRF 融合常数：越小越偏向头部结果
	// | [EN] RRF constant; smaller values favor top ranks more strongly
	rrfK = 60
	// minKeywordScore 关键词得分下限，过低的分块不进入候选
	// | [EN] keyword score floor
	minKeywordScore = 0.08
	// minVectorScore 向量相似度下限
	// | [EN] vector similarity floor
	minVectorScore = 0.25
)

// SearchOptions 检索参数
//
// [EN] Search options.
type SearchOptions struct {
	Query string
	// QueryVector 查询向量；为空时退化为纯关键词检索
	// | [EN] query embedding; keyword-only search when empty
	QueryVector []float32
	// Scope 作用域：global 只查全局，case:<id> 同时可见全局与用例文档
	// | [EN] scope filter; case:<id> sees global plus case documents
	Scope string
	TopK  int
}

// Hit 一条检索命中
//
// [EN] One search hit.
type Hit struct {
	DocumentID   string  `json:"document_id"`
	Title        string  `json:"title"`
	Source       string  `json:"source,omitempty"`
	Scope        string  `json:"scope,omitempty"`
	ChunkIndex   int     `json:"chunk_index"`
	Text         string  `json:"text"`
	Score        float64 `json:"score"`
	KeywordScore float64 `json:"keyword_score"`
	VectorScore  float64 `json:"vector_score"`
}

// candidate 检索中间结果
//
// [EN] Intermediate candidate used during fusion.
type candidate struct {
	docID        string
	title        string
	source       string
	scope        string
	chunkIndex   int
	text         string
	keywordScore float64
	vectorScore  float64
}

// Search 混合检索：关键词与向量各自排序后按 RRF 融合
//
// 两路分数不可直接相加（量纲不同），RRF 只用排名融合，避免某一路压过另一路；
// 仅一路可用时也能正常工作
//
// [EN] Hybrid search fusing keyword and vector rankings via Reciprocal Rank Fusion.
func (s *Store) Search(opts SearchOptions) []Hit {
	started := time.Now()
	hits := s.search(opts)
	metrics.DefaultRegistry().RecordKnowledge("search", time.Since(started), nil, len(hits))
	return hits
}

// search 执行实际混合检索：供 Search 包裹指标记录
func (s *Store) search(opts SearchOptions) []Hit {
	query := strings.TrimSpace(opts.Query)
	queryTokens := tokenize(query)
	if query == "" && len(opts.QueryVector) == 0 {
		return nil
	}
	topK := opts.TopK
	if topK <= 0 {
		topK = 5
	}
	scope := normalizeScope(opts.Scope)

	s.mu.RLock()
	docs := make([]Document, 0, len(s.docs))
	for _, doc := range s.docs {
		if scopeVisible(doc.Scope, scope) {
			docs = append(docs, doc)
		}
	}
	s.mu.RUnlock()
	if len(docs) == 0 {
		return nil
	}

	// 文档频率：越少见的词权重越高
	totalChunks := 0
	df := make(map[string]int, len(queryTokens))
	for _, doc := range docs {
		for _, chunk := range doc.Chunks {
			totalChunks++
			tokens := tokenSet(chunk.Text)
			for _, token := range queryTokens {
				if tokens[token] {
					df[token]++
				}
			}
		}
	}
	weights := make(map[string]float64, len(queryTokens))
	weightSum := 0.0
	for _, token := range queryTokens {
		weight := math.Log(1 + float64(totalChunks)/(1+float64(df[token])))
		weights[token] = weight
		weightSum += weight
	}

	candidates := make([]*candidate, 0, totalChunks)
	for _, doc := range docs {
		for _, chunk := range doc.Chunks {
			item := &candidate{
				docID: doc.ID, title: doc.Title, source: doc.Source, scope: doc.Scope,
				chunkIndex: chunk.Index, text: chunk.Text,
			}
			if weightSum > 0 {
				tokens := tokenSet(chunk.Text)
				matched := 0.0
				for token := range tokens {
					if weight, ok := weights[token]; ok {
						matched += weight
					}
				}
				item.keywordScore = matched / weightSum
			}
			if len(opts.QueryVector) > 0 && len(chunk.Vector) == len(opts.QueryVector) {
				item.vectorScore = cosine(opts.QueryVector, chunk.Vector)
			}
			if item.keywordScore >= minKeywordScore || item.vectorScore >= minVectorScore {
				candidates = append(candidates, item)
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}

	// 两路排名
	keywordRank := rankCandidates(candidates, func(c *candidate) float64 { return c.keywordScore }, minKeywordScore)
	vectorRank := rankCandidates(candidates, func(c *candidate) float64 { return c.vectorScore }, minVectorScore)
	fused := make(map[*candidate]float64, len(candidates))
	for rank, item := range keywordRank {
		fused[item] += 1.0 / (rrfK + float64(rank+1))
	}
	for rank, item := range vectorRank {
		fused[item] += 1.0 / (rrfK + float64(rank+1))
	}

	hits := make([]Hit, 0, len(fused))
	for item, score := range fused {
		hits = append(hits, Hit{
			DocumentID: item.docID, Title: item.title, Source: item.source, Scope: item.scope,
			ChunkIndex: item.chunkIndex, Text: item.text, Score: score,
			KeywordScore: item.keywordScore, VectorScore: item.vectorScore,
		})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		if hits[i].DocumentID != hits[j].DocumentID {
			return hits[i].DocumentID < hits[j].DocumentID
		}
		return hits[i].ChunkIndex < hits[j].ChunkIndex
	})
	if len(hits) > topK {
		hits = hits[:topK]
	}
	return hits
}

// rankCandidates 按得分降序过滤并返回排名列表
//
// [EN] Filters by score floor and returns candidates ranked by descending score.
func rankCandidates(items []*candidate, score func(*candidate) float64, floor float64) []*candidate {
	kept := make([]*candidate, 0, len(items))
	for _, item := range items {
		if score(item) >= floor {
			kept = append(kept, item)
		}
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if score(kept[i]) != score(kept[j]) {
			return score(kept[i]) > score(kept[j])
		}
		if kept[i].docID != kept[j].docID {
			return kept[i].docID < kept[j].docID
		}
		return kept[i].chunkIndex < kept[j].chunkIndex
	})
	return kept
}

// scopeVisible 判断文档是否对查询作用域可见
//
// global 文档对所有作用域可见；用例/计划文档只对自身作用域可见
//
// [EN] Global documents are visible to every scope; scoped documents only to their own scope.
func scopeVisible(docScope, queryScope string) bool {
	docScope = normalizeScope(docScope)
	queryScope = normalizeScope(queryScope)
	if docScope == "global" {
		return true
	}
	return docScope == queryScope
}

// tokenSet 文本分词结果集合
//
// [EN] Token set of a text.
func tokenSet(text string) map[string]bool {
	tokens := tokenize(text)
	set := make(map[string]bool, len(tokens))
	for _, token := range tokens {
		set[token] = true
	}
	return set
}

// cosine 余弦相似度
//
// [EN] Cosine similarity between two vectors.
func cosine(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		av := float64(a[i])
		bv := float64(b[i])
		dot += av * bv
		normA += av * av
		normB += bv * bv
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}
