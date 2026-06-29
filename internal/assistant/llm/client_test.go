/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:20:00
 * @FilePath: \go-stress\assistant\llm\client_test.go
 * @Description: 流式解析测试：文本增量、工具调用分片聚合与用量统计
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package llm

import (
	"strings"
	"testing"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConsumeStreamAggregatesTextAndToolCalls(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"choices":[{"delta":{"content":"正在"}}]}`,
		`data: {"choices":[{"delta":{"content":"检查"}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"stress_examples","arguments":"{\"a\":"}}]}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"1}"}}]}}]}`,
		`data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`,
		`data: [DONE]`,
		``,
	}, "\n\n")

	var chunks []*llmx.Chunk
	resp, err := consumeStream(strings.NewReader(stream), func(chunk *llmx.Chunk) error {
		chunks = append(chunks, chunk)
		return nil
	})
	require.NoError(t, err)

	require.Len(t, resp.Choices, 1)
	assert.Equal(t, "正在检查", resp.Choices[0].Text())
	assert.Equal(t, "tool_calls", resp.Choices[0].FinishReason)
	assert.Equal(t, 15, resp.Usage.TotalTokens)

	calls := resp.Choices[0].ToolCalls()
	require.Len(t, calls, 1)
	assert.Equal(t, "call_a", calls[0].ID)
	assert.Equal(t, "stress_examples", calls[0].Name)
	assert.JSONEq(t, `{"a":1}`, calls[0].Arguments)

	assert.NotEmpty(t, chunks)
}
