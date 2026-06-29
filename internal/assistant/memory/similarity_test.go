/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\assistant\memory\similarity_test.go
 * @Description: 测试 similarity.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package memory

import (
	"encoding/hex"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tokenSetOf 由词表构造分词集合
func tokenSetOf(tokens ...string) map[string]struct{} {
	out := make(map[string]struct{}, len(tokens))
	for _, token := range tokens {
		out[token] = struct{}{}
	}
	return out
}

func TestSimilarityTokenSetCached(t *testing.T) {
	item := &Memory{Text: "压测 网关 qps"}
	first := item.tokenSet()
	assert.Equal(t, tokenSetOf("压测", "网关", "qps"), first)

	// 结果缓存在条目上：改了文案也返回缓存
	item.Text = "完全不同"
	second := item.tokenSet()
	assert.Equal(t, first, second)
}

func TestSimilarityJaccard(t *testing.T) {
	cases := []struct {
		name string
		a, b map[string]struct{}
		want float64
	}{
		{"词数不足返回零", tokenSetOf("a", "b"), tokenSetOf("a", "b"), 0},
		{"一侧不足返回零", tokenSetOf("a", "b", "c"), tokenSetOf("a"), 0},
		{"完全相同", tokenSetOf("a", "b", "c"), tokenSetOf("a", "b", "c"), 1},
		{"完全不同", tokenSetOf("a", "b", "c"), tokenSetOf("x", "y", "z"), 0},
		{"部分重叠", tokenSetOf("a", "b", "c", "d"), tokenSetOf("a", "b", "c", "e"), 3.0 / 5.0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.InDelta(t, tc.want, similarity(tc.a, tc.b), 1e-9)
			// 对称
			assert.InDelta(t, similarity(tc.a, tc.b), similarity(tc.b, tc.a), 1e-9)
		})
	}
}

func TestSimilarityNewID(t *testing.T) {
	seen := make(map[string]bool, 50)
	for i := 0; i < 50; i++ {
		id := newID()
		require.Len(t, id, 16)
		_, err := hex.DecodeString(id)
		require.NoError(t, err)
		assert.False(t, seen[id])
		seen[id] = true
	}
}

func TestSimilarityClipText(t *testing.T) {
	exact := strings.Repeat("记", maxTextRunes)
	assert.Equal(t, "", clipText(""))
	assert.Equal(t, exact, clipText(exact))
	assert.Equal(t, exact+"…", clipText(exact+"多"))
}

func TestSimilarityTokenize(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"空串", "", []string{}},
		{"中文二元组", "压测网关", []string{"压测", "测网", "网关"}},
		{"单个汉字保留", "猫", []string{"猫"}},
		{"单字停用词丢弃", "的", []string{}},
		{"二元停用词丢弃", "怎么压测", []string{"么压", "压测"}},
		{"英文小写整词并去停用词", "The QPS Is High", []string{"qps", "high"}},
		{"中英混排", "p99延迟abc", []string{"p99", "延迟", "abc"}},
		{"去重", "qps qps 压测 压测", []string{"qps", "压测"}},
		{"标点分隔", "a-b_c", []string{"b", "c"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tokenize(tc.in))
		})
	}
}

func TestSimilarityCosine(t *testing.T) {
	cases := []struct {
		name string
		a, b []float32
		want float64
	}{
		{"相同向量", []float32{1, 2, 3}, []float32{1, 2, 3}, 1},
		{"同向不同长度", []float32{1, 1}, []float32{3, 3}, 1},
		{"正交", []float32{1, 0}, []float32{0, 1}, 0},
		{"反向", []float32{1, 0}, []float32{-1, 0}, -1},
		{"零向量", []float32{0, 0}, []float32{1, 1}, 0},
		{"空向量", nil, nil, 0},
		{"a 更长", []float32{1, 2, 3}, []float32{1, 2}, 0},
		{"b 更长", []float32{1, 2}, []float32{1, 2, 3}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.InDelta(t, tc.want, cosine(tc.a, tc.b), 1e-6)
		})
	}
}
