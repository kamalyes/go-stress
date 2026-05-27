/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\knowledge\chunk.go
 * @Description: 文本分块与中英文分词：为知识库检索提供统一粒度
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package knowledge

import (
	"strings"
	"unicode"
)

// ChunkText 把长文本切成带重叠的分块
//
// 先按段落聚合到目标长度；单个段落超长时再按字符硬切，
// 相邻分块保留 overlap 个字符，避免答案刚好被切在边界上
//
// [EN] Splits text into overlapping chunks, aggregating paragraphs first and hard-splitting
// [EN] oversized paragraphs while keeping an overlap window.
func ChunkText(text string, maxRunes, overlap int) []string {
	if maxRunes <= 0 {
		maxRunes = defaultChunkRunes
	}
	if overlap < 0 || overlap >= maxRunes {
		overlap = defaultChunkOverlap
		if overlap >= maxRunes {
			overlap = 0
		}
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	paragraphs := splitParagraphs(text)
	chunks := make([]string, 0, 4)
	current := make([]rune, 0, maxRunes)

	flush := func() {
		if len(current) == 0 {
			return
		}
		chunk := strings.TrimSpace(string(current))
		if chunk != "" {
			chunks = append(chunks, chunk)
		}
		// 保留尾部重叠，作为下一块的开头
		if overlap > 0 && len(current) > overlap {
			kept := make([]rune, overlap)
			copy(kept, current[len(current)-overlap:])
			current = kept
		} else {
			current = current[:0]
		}
	}

	for _, paragraph := range paragraphs {
		runes := []rune(paragraph)
		if len(runes) > maxRunes {
			flush()
			current = current[:0]
			for start := 0; start < len(runes); start += maxRunes - overlap {
				end := start + maxRunes
				if end > len(runes) {
					end = len(runes)
				}
				chunk := strings.TrimSpace(string(runes[start:end]))
				if chunk != "" {
					chunks = append(chunks, chunk)
				}
				if end == len(runes) {
					break
				}
			}
			current = current[:0]
			continue
		}
		// 段落之间补换行，保持语义分隔
		if len(current) > 0 {
			current = append(current, '\n')
		}
		if len(current)+len(runes) > maxRunes {
			flush()
		}
		current = append(current, runes...)
	}
	// 收尾：flush 会保留重叠尾巴，这里只取新内容
	if tail := strings.TrimSpace(string(current)); tail != "" {
		if len(chunks) == 0 || !strings.HasSuffix(chunks[len(chunks)-1], tail) {
			chunks = append(chunks, tail)
		}
	}
	if len(chunks) == 0 {
		return nil
	}
	return chunks
}

// splitParagraphs 按空行或单行切段
//
// [EN] Splits text into paragraphs on blank lines or single lines.
func splitParagraphs(text string) []string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	var current []string
	flush := func() {
		if len(current) == 0 {
			return
		}
		paragraph := strings.TrimSpace(strings.Join(current, "\n"))
		if paragraph != "" {
			out = append(out, paragraph)
		}
		current = current[:0]
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			flush()
			continue
		}
		current = append(current, trimmed)
	}
	flush()
	return out
}

// tokenize 中英文混合分词
//
// 英文按非字母数字切词并转小写；中文按相邻二元组切分（单字成词时保留单字），
// 二元组比单字更有区分度，能避免「的」「是」这类高频字污染匹配
//
// [EN] Tokenizes mixed Chinese/English text: lowercase words for Latin runs,
// [EN] bigrams for CJK runs (unigrams for single-character runs).
func tokenize(text string) []string {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return nil
	}
	tokens := make([]string, 0, 32)
	var word []rune
	var cjk []rune

	flushWord := func() {
		if len(word) > 0 {
			tokens = append(tokens, string(word))
			word = word[:0]
		}
	}
	flushCJK := func() {
		if len(cjk) == 0 {
			return
		}
		if len(cjk) == 1 {
			tokens = append(tokens, string(cjk))
		} else {
			for i := 0; i+1 < len(cjk); i++ {
				tokens = append(tokens, string(cjk[i:i+2]))
			}
		}
		cjk = cjk[:0]
	}

	for _, r := range text {
		switch {
		case unicode.Is(unicode.Han, r):
			flushWord()
			cjk = append(cjk, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushCJK()
			word = append(word, r)
		default:
			flushWord()
			flushCJK()
		}
	}
	flushWord()
	flushCJK()
	return tokens
}
