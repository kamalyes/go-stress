/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 09:40:00
 * @FilePath: \go-stress\executor\scenario_test.go
 * @Description: 场景控制器（循环 / 仅一次 / 条件）执行语义测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// scenarioTestServer 按路径计数，用来断言每个步骤实际执行了几次
func scenarioTestServer(t *testing.T) (*httptest.Server, func(string) int) {
	t.Helper()
	var mu sync.Mutex
	hits := make(map[string]int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	}))
	t.Cleanup(srv.Close)
	return srv, func(path string) int {
		mu.Lock()
		defer mu.Unlock()
		return hits[path]
	}
}

// TestScenarioControllers 场景里三种控制器的执行次数
//
// 一轮场景 = concurrency 个 Worker 各跑一遍步骤序列；这里固定 1 个 Worker、3 轮，
// 断言：循环 2 次 → 6 次、仅一次 → 1 次、条件不成立 → 0 次、条件成立 → 3 次
func TestScenarioControllers(t *testing.T) {
	srv, hits := scenarioTestServer(t)

	cfg := config.DefaultConfig()
	cfg.Host = srv.URL
	cfg.Concurrency = 1
	cfg.Requests = 3
	cfg.Timeout = 5 * time.Second
	cfg.Advanced.DisableRealtime = true
	cfg.APIs = []config.APIConfig{
		{
			Name:   "循环步骤",
			URL:    srv.URL + "/loop",
			Method: http.MethodGet,
			Repeat: 2,
		},
		{
			Name:      "仅一次步骤",
			URL:       srv.URL + "/once",
			Method:    http.MethodGet,
			DependsOn: []string{"循环步骤"},
			Once:      true,
		},
		{
			Name:      "条件不成立",
			URL:       srv.URL + "/skip",
			Method:    http.MethodGet,
			DependsOn: []string{"仅一次步骤"},
			// 变量没取到：渲染后仍是 {{...}}，按「不执行」处理
			Condition: "{{.missing_flag}}",
		},
		{
			Name:      "条件成立",
			URL:       srv.URL + "/run",
			Method:    http.MethodGet,
			DependsOn: []string{"条件不成立"},
			Condition: "yes",
		},
	}

	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc:  func() *config.Config { return cfg },
	})
	require.NoError(t, result.Error)

	assert.Equal(t, 6, hits("/loop"), "循环 2 次 × 3 轮")
	assert.Equal(t, 1, hits("/once"), "仅一次控制器整个 Worker 生命周期只跑一次")
	assert.Equal(t, 0, hits("/skip"), "条件变量取不到时不执行")
	assert.Equal(t, 3, hits("/run"), "条件为真时每轮都执行")
}

// TestScenarioConditionFalseValues 条件为假值时不执行
func TestScenarioConditionFalseValues(t *testing.T) {
	for _, condition := range []string{"false", "0", "no", "off", "null"} {
		t.Run(condition, func(t *testing.T) {
			srv, hits := scenarioTestServer(t)
			cfg := config.DefaultConfig()
			cfg.Host = srv.URL
			cfg.Concurrency = 1
			cfg.Requests = 2
			cfg.Timeout = 5 * time.Second
			cfg.Advanced.DisableRealtime = true
			cfg.APIs = []config.APIConfig{
				{Name: "前置步骤", URL: srv.URL + "/base", Method: http.MethodGet},
				{
					Name:      "条件步骤",
					URL:       srv.URL + "/cond",
					Method:    http.MethodGet,
					DependsOn: []string{"前置步骤"},
					Condition: condition,
				},
			}

			result := RunTask(RunOptions{
				Logger:      logger.NewEmptyLogger(),
				StorageMode: StorageModeMemory,
				NoReport:    true,
				NoPrint:     true,
				NoWait:      true,
				ConfigFunc:  func() *config.Config { return cfg },
			})
			require.NoError(t, result.Error)
			assert.Equal(t, 2, hits("/base"))
			assert.Zero(t, hits("/cond"), "条件 %q 视为假", condition)
		})
	}
}
