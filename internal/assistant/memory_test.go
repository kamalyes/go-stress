/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 22:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 22:20:00
 * @FilePath: \go-stress\assistant\memory_test.go
 * @Description: 自动记忆测试：模型输出解析、开关与长度校验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"strings"
	"testing"

	"github.com/kamalyes/go-stress/internal/assistant/memory"
	"github.com/stretchr/testify/assert"
)

func TestParseAutoMemories(t *testing.T) {
	raw := "```json\n" +
		`[{"kind":"preference","text":"本环境的压测脚本统一放在 cases/ 目录下"},` +
		`{"kind":"fact","text":"测试环境网关地址是 https://dev.stress.com"},` +
		`{"kind":"conclusion","text":"下单接口在并发 200 时 p95 稳定在 180ms 左右"}]` +
		"\n```"

	memories := parseAutoMemories(raw)
	assert.Len(t, memories, autoMemoryMax)
	assert.Equal(t, memory.KindPreference, memories[0].Kind)
	assert.Equal(t, "auto", memories[0].Source)
	assert.Contains(t, memories[0].Text, "cases/")
}

func TestParseAutoMemoriesFallsBackToFact(t *testing.T) {
	memories := parseAutoMemories(`[{"kind":"unknown-kind","text":"这是一条没有合法 kind 的记忆"}]`)
	assert.Len(t, memories, 1)
	assert.Equal(t, memory.KindFact, memories[0].Kind)
}

func TestParseAutoMemoriesIgnoresInvalidOutput(t *testing.T) {
	assert.Empty(t, parseAutoMemories("这轮没有值得记住的内容"))
	assert.Empty(t, parseAutoMemories("[]"))
	assert.Empty(t, parseAutoMemories(`[{"kind":"fact","text":"短"}]`), "过短的条目要丢弃")
}

func TestParseAutoMemoriesCapsLength(t *testing.T) {
	long := strings.Repeat("字", autoMemoryTextRunes+50)
	memories := parseAutoMemories(`[{"kind":"fact","text":"` + long + `"}]`)
	assert.Len(t, memories, 1)
	assert.Equal(t, autoMemoryTextRunes+1, len([]rune(memories[0].Text)), "截断后带省略号")
}

func TestAutoMemoryEnabledByEnv(t *testing.T) {
	t.Setenv("GO_STRESS_MEMORY_AUTO", "")
	assert.True(t, autoMemoryEnabled(), "默认开启")

	t.Setenv("GO_STRESS_MEMORY_AUTO", "off")
	assert.False(t, autoMemoryEnabled())
}

func TestExtractJSONArray(t *testing.T) {
	raw := `这轮值得记住的是：[{"kind":"fact","text":"测试环境网关是 \"https://dev.stress.com\""}] 以上`
	assert.JSONEq(t, `[{"kind":"fact","text":"测试环境网关是 \"https://dev.stress.com\""}]`, extractJSONArray(raw))

	assert.Empty(t, extractJSONArray("这轮没有值得记住的内容"))
	assert.Empty(t, extractJSONArray("[不完整的数组"))
}

func TestNormalizeKind(t *testing.T) {
	assert.Equal(t, memory.KindPreference, normalizeKind(" Preference "))
	assert.Equal(t, memory.KindConclusion, normalizeKind("conclusion"))
	assert.Equal(t, memory.KindFact, normalizeKind("unknown"))
	assert.Equal(t, memory.KindFact, normalizeKind(""))
}

func TestRecallQueryKeepsLastTwoUserTurns(t *testing.T) {
	turns := []Turn{
		{Role: "user", Content: "压测怎么起"},
		{Role: "assistant", Content: "用 go-stress run"},
		{Role: "user", Content: "那这个并发呢"},
	}
	// 追问省略主语时，召回查询词要带上上一轮，否则查不到上文
	assert.Equal(t, "压测怎么起\n那这个并发呢", recallQuery(turns))
	assert.Empty(t, recallQuery([]Turn{{Role: "assistant", Content: "只有回答"}}))
}
