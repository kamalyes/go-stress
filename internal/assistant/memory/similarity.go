/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:16:22
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 03:00:17
 * @FilePath: \go-stress\internal\assistant\memory\similarity.go
 * @Description: 记忆检索的分词与相似度计算
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package memory

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
)

// tokenSet 返回分词集合，结果缓存在条目上避免重复分词（调用方需持有写锁）
func (m *Memory) tokenSet() map[string]struct{} {
	if m.tokens != nil {
		return m.tokens
	}
	tokens := tokenize(m.Text)
	set := make(map[string]struct{}, len(tokens))
	for _, token := range tokens {
		set[token] = struct{}{}
	}
	m.tokens = set
	return set
}

// similarity 两个分词集合的 Jaccard 相似度，0~1
func similarity(a, b map[string]struct{}) float64 {
	if len(a) < nearDuplicateMinTokens || len(b) < nearDuplicateMinTokens {
		return 0
	}
	shared := 0
	for token := range a {
		if _, ok := b[token]; ok {
			shared++
		}
	}
	union := len(a) + len(b) - shared
	if union == 0 {
		return 0
	}
	return float64(shared) / float64(union)
}

func newID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

func clipText(text string) string {
	runes := []rune(text)
	if len(runes) <= maxTextRunes {
		return text
	}
	return string(runes[:maxTextRunes]) + "…"
}

// stopwords 召回时忽略的高频虚词：它们几乎出现在每条记忆里，只会稀释得分
var stopwords = map[string]struct{}{
	// 中文单字虚词
	"的": {}, "了": {}, "是": {}, "在": {}, "和": {}, "与": {}, "就": {}, "都": {}, "也": {},
	"还": {}, "要": {}, "有": {}, "不": {}, "这": {}, "那": {}, "个": {}, "上": {}, "下": {},
	"中": {}, "里": {}, "会": {}, "能": {}, "把": {}, "被": {}, "让": {}, "给": {}, "对": {},
	"从": {}, "到": {}, "为": {}, "以": {}, "及": {}, "或": {}, "但": {}, "而": {}, "等": {},
	"之": {}, "其": {}, "此": {}, "我": {}, "你": {}, "他": {}, "她": {}, "它": {}, "们": {},
	"吗": {}, "呢": {}, "啊": {}, "吧": {}, "呀": {}, "么": {}, "着": {}, "过": {}, "很": {},
	"再": {}, "又": {}, "并": {}, "才": {}, "只": {}, "更": {}, "最": {}, "多": {}, "少": {},
	// 中文高频词（按二元组切分会出现的组合）
	"怎么": {}, "如何": {}, "什么": {}, "为什": {}, "么样": {}, "可以": {}, "能否": {},
	"请问": {}, "帮我": {}, "一下": {}, "现在": {}, "然后": {}, "如果": {}, "因为": {},
	"所以": {}, "但是": {}, "以及": {}, "还有": {}, "这个": {}, "那个": {}, "我们": {},
	// 英文虚词
	"the": {}, "a": {}, "an": {}, "is": {}, "are": {}, "was": {}, "were": {}, "be": {},
	"to": {}, "of": {}, "and": {}, "or": {}, "in": {}, "on": {}, "at": {}, "for": {},
	"with": {}, "this": {}, "that": {}, "it": {}, "can": {}, "could": {}, "how": {},
	"what": {}, "why": {}, "do": {}, "does": {}, "i": {}, "you": {}, "we": {}, "my": {},
	"me": {}, "please": {}, "there": {}, "here": {},
}

// tokenize 分词：中文取二元组、英文数字取整词，过滤停用词并去重
//
// 不再按单字切中文：单字命中率极高，「的」「是」会让任何一条记忆都得分
// tokenize keeps CJK bigrams and whole latin words, dropping stopwords and duplicates
func tokenize(text string) []string {
	tokens := make([]string, 0, 16)
	seen := make(map[string]struct{}, 16)
	add := func(token string) {
		if token == "" {
			return
		}
		if _, ok := stopwords[token]; ok {
			return
		}
		if _, ok := seen[token]; ok {
			return
		}
		seen[token] = struct{}{}
		tokens = append(tokens, token)
	}

	var latin strings.Builder
	cjk := make([]rune, 0, 8)
	flushLatin := func() {
		if latin.Len() > 0 {
			add(latin.String())
			latin.Reset()
		}
	}
	flushCJK := func() {
		switch len(cjk) {
		case 0:
		case 1:
			add(string(cjk[0]))
		default:
			for i := 0; i+1 < len(cjk); i++ {
				add(string(cjk[i : i+2]))
			}
		}
		cjk = cjk[:0]
	}

	for _, ch := range strings.ToLower(text) {
		switch {
		case ch >= 'a' && ch <= 'z', ch >= '0' && ch <= '9':
			flushCJK()
			latin.WriteRune(ch)
		case ch > 127 && unicode.IsLetter(ch):
			// 只有汉字/假名这类文字按二元组切分；全角标点必须当分隔符，
			// 否则「压测，上不去」会切出「，上」这种永远匹配不上的词
			flushLatin()
			cjk = append(cjk, ch)
		default:
			flushLatin()
			flushCJK()
		}
	}
	flushLatin()
	flushCJK()
	return tokens
}

// cosine 余弦相似度；维度不同的向量不可比，返回 0（与 Search 只比同维度一致）
func cosine(a, b []float32) float64 {
	if len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}
