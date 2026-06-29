/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 11:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 11:20:00
 * @FilePath: \go-stress\internal\assistant\http_test.go
 * @Description: 测试 http.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeTurnsDropsTrailingAssistantAndOldTurns(t *testing.T) {
	turns := make([]Turn, 0, maxHistoryTurns+3)
	for i := 0; i < maxHistoryTurns+3; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		turns = append(turns, Turn{Role: role, Content: fmt.Sprintf("t%d", i)})
	}
	turns = append(turns, Turn{Role: "assistant", Content: "多余的回答"})

	out := normalizeTurns(chatRequest{Messages: turns})
	require.Len(t, out, maxHistoryTurns)
	assert.Equal(t, "user", out[len(out)-1].Role)
	assert.NotEqual(t, "多余的回答", out[len(out)-1].Content)
}

func TestCollectToolRecordPairsAndTruncates(t *testing.T) {
	records := make([]session.ToolRecord, 0, 2)
	pending := map[string]string{}
	ok := true

	collectToolRecord(&records, pending, Event{
		Type: "tool_start", ID: "a", Name: "stress_run", Arguments: strings.Repeat("x", 700),
	})
	collectToolRecord(&records, pending, Event{
		Type: "tool_end", ID: "a", Name: "stress_run", OK: &ok,
		Content: strings.Repeat("y", 1300), ElapsedMS: 30,
	})
	require.Len(t, records, 1)
	assert.Equal(t, "stress_run", records[0].Name)
	assert.True(t, records[0].OK)
	assert.True(t, records[0].Truncated)
	assert.Less(t, len([]rune(records[0].Arguments)), 700)
	assert.Less(t, len([]rune(records[0].Content)), 1300)
	assert.EqualValues(t, 30, records[0].ElapsedMS)

	// 没有 ID 的调用靠名字配对；没带 OK 视为失败
	collectToolRecord(&records, pending, Event{Type: "tool_start", Name: "shell_run", Arguments: "{}"})
	collectToolRecord(&records, pending, Event{Type: "tool_end", Name: "shell_run", Content: "boom"})
	require.Len(t, records, 2)
	assert.False(t, records[1].OK)
	assert.Equal(t, "shell_run", records[1].Name)
}
