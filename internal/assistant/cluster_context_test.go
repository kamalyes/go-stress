/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 03:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 03:20:00
 * @FilePath: \go-stress\assistant\cluster_context_test.go
 * @Description: 系统提示词里的集群现状：探测成功带节点与任务，失败不影响对话
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
)

// 探测成功：摘要里要有在线节点数与在跑任务
func TestClusterContextSummary(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/slaves":
			_, _ = w.Write([]byte(`{"slaves":[{"id":"n1","state":"idle"},{"id":"n2","state":"busy"},{"id":"n3","state":"offline"}]}`))
		case "/api/v1/tasks":
			_, _ = w.Write([]byte(`{"tasks":[{"id":"t-run","state":"running"},{"id":"t-done","state":"completed"}]}`))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	t.Setenv("GO_STRESS_MASTER_URL", server.URL)

	service := New(Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	text := service.clusterContext(context.Background())

	assert.Contains(t, text, "在线 2/3")
	assert.Contains(t, text, "运行中任务 1")
	assert.Contains(t, text, "t-run")

	// 缓存生效：Master 下线后仍用上一次快照，不重新探测
	server.Close()
	assert.Equal(t, text, service.clusterContext(context.Background()))
}

// 探测失败：返回空串，提示词里不出现集群段
func TestClusterContextUnavailable(t *testing.T) {
	t.Setenv("GO_STRESS_MASTER_URL", "http://127.0.0.1:1")
	service := New(Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	assert.Equal(t, "", service.clusterContext(context.Background()))
}
