/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\language_test.go
 * @Description: 助手回复语言单测：语言规范化、提示词指令与配置合并
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeLanguage(t *testing.T) {
	assert.Equal(t, LanguageZhCN, normalizeLanguage(""))
	assert.Equal(t, LanguageZhCN, normalizeLanguage("zh-Hans"))
	assert.Equal(t, LanguageZhTW, normalizeLanguage("zh-HK"))
	assert.Equal(t, LanguageEn, normalizeLanguage("en-US"))
	assert.Equal(t, LanguageZhCN, normalizeLanguage("fr"))
	_, ok := parseLanguage("fr")
	assert.False(t, ok)
}

func TestBuildSystemPromptForLanguage(t *testing.T) {
	zh := buildSystemPromptForLanguage([]string{"stress_run"}, "/tmp/runs", time.Now(), "", LanguageZhCN)
	assert.Contains(t, zh, "始终使用简体中文回复")
	en := buildSystemPromptForLanguage([]string{"stress_run"}, "/tmp/runs", time.Now(), "", LanguageEn)
	assert.Contains(t, en, "Always reply in English")
	tw := buildSystemPromptForLanguage([]string{"stress_run"}, "/tmp/runs", time.Now(), "", LanguageZhTW)
	assert.Contains(t, tw, "繁體中文")
	assert.NotContains(t, buildSystemPrompt([]string{"stress_run"}, "/tmp/runs", time.Now(), ""), "始终使用简体中文回复")
}

func TestMergeStoredLanguage(t *testing.T) {
	merged := mergeStored(Settings{}, storedSettings{Language: "en"})
	assert.Equal(t, LanguageEn, merged.Language)
	merged = mergeStored(Settings{Language: LanguageZhCN}, storedSettings{Language: "zh-TW"})
	assert.Equal(t, LanguageZhTW, merged.Language)
	merged = mergeStored(Settings{Language: LanguageEn}, storedSettings{Language: "xx"})
	assert.Equal(t, LanguageZhCN, merged.Language)
	require.NotEmpty(t, languageDirective(LanguageZhCN))
}
