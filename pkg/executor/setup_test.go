/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-06 00:00:00
 * @FilePath: \go-stress\executor\setup_test.go
 * @Description: 准备阶段：主压测前跑一遍造数链，产物交给全部 Worker
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setupTestServer 造数接口返回自增 ID，消费接口要求带上造出来的 ID
func setupTestServer(t *testing.T, failCreate bool) (*httptest.Server, *atomic.Int64, *atomic.Int64) {
	t.Helper()
	var creates, uses atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/create":
			creates.Add(1)
			if failCreate {
				w.WriteHeader(http.StatusInternalServerError)
				fmt.Fprint(w, `{"error":"boom"}`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":"obj-%d"}`, creates.Load())
		case "/use":
			uses.Add(1)
			if r.URL.Query().Get("obj") == "" {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error":"missing obj"}`)
				return
			}
			fmt.Fprint(w, `{"ok":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &creates, &uses
}

// setupTestConfig 准备阶段造一个对象，主压测消费它
func setupTestConfig(srvURL string, continueOnError bool) func() *config.Config {
	return func() *config.Config {
		cfg := config.DefaultConfig()
		cfg.Host = srvURL
		cfg.Concurrency = 2
		cfg.Requests = 2
		cfg.Timeout = 5 * time.Second
		cfg.Advanced.DisableRealtime = true
		cfg.APIs = []config.APIConfig{{
			Name: "use",
			// 提取变量按「API 名.变量名」命名，与依赖链里的写法完全一致
			URL:    srvURL + "/use?obj={{.create.obj_id}}",
			Method: http.MethodGet,
			Verify: []config.VerifyConfig{{Type: config.VerifyTypeStatusCode, Expect: 200}},
		}}
		cfg.Setup = &config.SetupConfig{
			Timeout:         5 * time.Second,
			ContinueOnError: continueOnError,
			APIs: []config.APIConfig{{
				Name:   "create",
				URL:    srvURL + "/create",
				Method: http.MethodPost,
				Extractors: []config.ExtractorConfig{
					{Name: "obj_id", Type: "jsonpath", JSONPath: "$.id"},
				},
				Verify: []config.VerifyConfig{{Type: config.VerifyTypeStatusCode, Expect: 200}},
			}},
		}
		return cfg
	}
}

// TestSetupProducesVarsForMainRun 准备阶段造出的变量应能被主压测直接引用
func TestSetupProducesVarsForMainRun(t *testing.T) {
	srv, creates, uses := setupTestServer(t, false)

	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc:  setupTestConfig(srv.URL, false),
	})
	require.NoError(t, result.Error)
	require.NotNil(t, result.Report)

	assert.EqualValues(t, 1, creates.Load(), "准备阶段只该造一次")
	assert.EqualValues(t, 4, uses.Load(), "2 并发 × 2 轮主压测")
	assert.EqualValues(t, 4, result.Report.TotalRequests,
		"准备阶段的请求单独统计，不该混进主压测结论")
	assert.Zero(t, result.Report.FailedRequests, "产物交给了主压测，不该出现缺参数的请求")
}

// TestSetupFailureAbortsRun 准备阶段失败默认中断，避免主压测跑出一堆无意义的失败
func TestSetupFailureAbortsRun(t *testing.T) {
	srv, creates, uses := setupTestServer(t, true)

	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc:  setupTestConfig(srv.URL, false),
	})
	require.Error(t, result.Error)
	assert.Contains(t, result.Error.Error(), "准备阶段")
	assert.EqualValues(t, 1, creates.Load())
	assert.Zero(t, uses.Load(), "准备失败就不该开始主压测")
}

// TestSetupFailureContinuesWhenAllowed 显式允许时带着告警继续压测
func TestSetupFailureContinuesWhenAllowed(t *testing.T) {
	srv, creates, uses := setupTestServer(t, true)

	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc:  setupTestConfig(srv.URL, true),
	})
	require.NoError(t, result.Error)
	require.NotNil(t, result.Report)

	assert.EqualValues(t, 1, creates.Load())
	assert.Zero(t, uses.Load(), "产物没造出来，主压测的请求连参数都填不上")
	assert.EqualValues(t, 4, result.Report.FailedRequests, "允许继续时主压测照常执行，失败如实记录")
}
