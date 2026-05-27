/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\internal\assistant\llm\router_test.go
 * @Description: 多通道模型路由单测：故障转移、熔断、角色路由与流式安全切换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package llm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeChannelServer 构造一个 OpenAI 兼容假端点：fail=true 返回 500，否则输出一段流
//
// [EN] Builds a fake OpenAI-compatible endpoint: 500 when fail is true, otherwise a short stream.
func fakeChannelServer(t *testing.T, text string, fail *bool, hits *int) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			*hits++
		}
		if fail != nil && *fail {
			http.Error(w, "upstream exploded", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", text)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"total_tokens\":15}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	return server
}

// TestRouterFailsOverToSecondary 主通道失败时自动切到备用通道
func TestRouterFailsOverToSecondary(t *testing.T) {
	failPrimary := true
	primaryHits, secondaryHits := 0, 0
	primary := fakeChannelServer(t, "primary", &failPrimary, &primaryHits)
	secondary := fakeChannelServer(t, "secondary", nil, &secondaryHits)

	router := NewRouter([]Channel{
		{ID: "primary", BaseURL: primary.URL, Model: "m1", Enabled: true, Priority: 10},
		{ID: "secondary", BaseURL: secondary.URL, Model: "m2", Enabled: true, Priority: 1},
	})
	require.NotNil(t, router)

	var got string
	resp, err := router.StreamGenerateContent(context.Background(), []llmx.Message{llmx.User("hi")}, func(chunk *llmx.Chunk) error {
		got += chunk.Content
		return nil
	})
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, "secondary", got)
	assert.Equal(t, 1, primaryHits)
	assert.Equal(t, 1, secondaryHits)

	stats := router.Stats()
	require.Len(t, stats, 2)
	assert.Equal(t, "primary", stats[0].ID)
	assert.Equal(t, int64(1), stats[0].Failures)
	assert.Contains(t, stats[0].LastError, "500")
	assert.Equal(t, "secondary", stats[1].ID)
	assert.Equal(t, int64(1), stats[1].Requests)
	assert.Equal(t, int64(15), stats[1].TotalTokens)
}

// TestRouterCircuitBreaker 连续失败达到阈值后打开熔断，冷却期内跳过该通道
func TestRouterCircuitBreaker(t *testing.T) {
	failPrimary := true
	primaryHits, secondaryHits := 0, 0
	primary := fakeChannelServer(t, "primary", &failPrimary, &primaryHits)
	secondary := fakeChannelServer(t, "secondary", nil, &secondaryHits)

	router := NewRouter([]Channel{
		{ID: "primary", BaseURL: primary.URL, Model: "m1", Enabled: true, Priority: 10,
			FailureThreshold: 2, CooldownSeconds: 30},
		{ID: "secondary", BaseURL: secondary.URL, Model: "m2", Enabled: true, Priority: 1},
	})
	require.NotNil(t, router)
	now := time.Now()
	router.now = func() time.Time { return now }

	for i := 0; i < 3; i++ {
		_, err := router.GenerateContent(context.Background(), []llmx.Message{llmx.User("hi")})
		require.NoError(t, err)
	}
	// 前两次尝试主通道并失败，第三次熔断生效直接跳过
	assert.Equal(t, 2, primaryHits)
	assert.Equal(t, 3, secondaryHits)
	stats := router.Stats()
	assert.True(t, stats[0].CircuitOpen)
	assert.Equal(t, int64(1), stats[0].CircuitOpens)

	// 冷却结束后恢复尝试主通道
	now = now.Add(31 * time.Second)
	failPrimary = false
	_, err := router.GenerateContent(context.Background(), []llmx.Message{llmx.User("hi")})
	require.NoError(t, err)
	assert.Equal(t, 3, primaryHits)
	assert.False(t, router.Stats()[0].CircuitOpen)
}

// TestRouterRoleRouting 按角色选择通道，角色缺失时回落到 main
func TestRouterRoleRouting(t *testing.T) {
	mainHits, agentHits := 0, 0
	mainServer := fakeChannelServer(t, "main", nil, &mainHits)
	agentServer := fakeChannelServer(t, "agent", nil, &agentHits)

	router := NewRouter([]Channel{
		{ID: "main", BaseURL: mainServer.URL, Model: "m-main", Enabled: true, Roles: []string{RoleMain}},
		{ID: "agent", BaseURL: agentServer.URL, Model: "m-agent", Enabled: true, Roles: []string{RoleAgent}},
	})
	require.NotNil(t, router)

	var got string
	_, err := router.StreamGenerateContent(context.Background(), []llmx.Message{llmx.User("hi")}, func(chunk *llmx.Chunk) error {
		got += chunk.Content
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, "main", got)

	got = ""
	_, err = router.StreamGenerateContent(WithRole(context.Background(), RoleAgent), []llmx.Message{llmx.User("hi")}, func(chunk *llmx.Chunk) error {
		got += chunk.Content
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, "agent", got)
	assert.Equal(t, 1, mainHits)
	assert.Equal(t, 1, agentHits)

	// embedding 角色没有专属通道时回落到 main
	got = ""
	_, err = router.StreamGenerateContent(WithRole(context.Background(), RoleEmbedding), []llmx.Message{llmx.User("hi")}, func(chunk *llmx.Chunk) error {
		got += chunk.Content
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, "main", got)
}

// TestRouterStreamNoFailoverAfterEmitted 已经输出内容后失败不再切换，避免文本错乱
func TestRouterStreamNoFailoverAfterEmitted(t *testing.T) {
	partial := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"半截\"}}]}\n\n")
		// 中途断开：客户端会拿到流解析错误
	}))
	t.Cleanup(partial.Close)
	secondaryHits := 0
	secondary := fakeChannelServer(t, "secondary", nil, &secondaryHits)

	router := NewRouter([]Channel{
		{ID: "primary", BaseURL: partial.URL, Model: "m1", Enabled: true, Priority: 10},
		{ID: "secondary", BaseURL: secondary.URL, Model: "m2", Enabled: true, Priority: 1},
	})
	require.NotNil(t, router)

	var got string
	_, err := router.StreamGenerateContent(context.Background(), []llmx.Message{llmx.User("hi")}, func(chunk *llmx.Chunk) error {
		got += chunk.Content
		return nil
	})
	// 流提前结束不一定是错误；只要没有切到备用通道即可
	assert.Equal(t, "半截", got)
	assert.Equal(t, 0, secondaryHits)
	_ = err
}

// TestRouterNoChannels 没有可用通道时返回 nil 与明确错误
func TestRouterNoChannels(t *testing.T) {
	router := NewRouter([]Channel{{ID: "disabled", BaseURL: "http://localhost", Model: "m", Enabled: false}})
	assert.Nil(t, router)

	var nilRouter *Router
	_, err := nilRouter.StreamGenerateContent(context.Background(), nil, nil)
	assert.ErrorIs(t, err, ErrNoChannel)
	_, err = nilRouter.GenerateContent(context.Background(), nil)
	assert.ErrorIs(t, err, ErrNoChannel)
}
