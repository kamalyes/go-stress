/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-22 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-22 00:00:00
 * @FilePath: \go-stress\executor\hook_test.go
 * @Description: 收尾清理钩子：结束后真的发清理请求，且不影响压测结论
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
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// hookTestServer 压测接口与清理接口分开计数
func hookTestServer(t *testing.T, cleanupStatus int) (*httptest.Server, *atomic.Int64, *atomic.Int64) {
	t.Helper()
	var loads, cleanups atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cleanup":
			cleanups.Add(1)
			w.WriteHeader(cleanupStatus)
			fmt.Fprint(w, `{"ok":true}`)
		default:
			loads.Add(1)
			fmt.Fprint(w, `{"ok":true}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &loads, &cleanups
}

// TestRunHookCleansUpAfterRun 压测跑完后必须执行清理链
func TestRunHookCleansUpAfterRun(t *testing.T) {
	srv, loads, cleanups := hookTestServer(t, http.StatusOK)

	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc: func() *config.Config {
			cfg := config.DefaultConfig()
			cfg.Host = srv.URL
			cfg.URL = srv.URL + "/load"
			cfg.Method = http.MethodGet
			cfg.Concurrency = 2
			cfg.Requests = 2
			cfg.Timeout = 5 * time.Second
			cfg.Advanced.DisableRealtime = true
			cfg.Hook = &config.HookConfig{
				Timeout: 5 * time.Second,
				APIs: []config.APIConfig{
					{Name: "cleanup", Path: "/cleanup", Method: http.MethodPost, Body: `{}`},
				},
			}
			return cfg
		},
	})

	require.NoError(t, result.Error)
	assert.Greater(t, loads.Load(), int64(0), "主压测应真的发出请求")
	assert.EqualValues(t, 1, cleanups.Load(), "清理链应执行且只执行一次")

	// 清理结果必须进报告，而不是只留一行日志
	require.NotNil(t, result.Report)
	require.NotNil(t, result.Report.Hook, "报告里应带清理结果")
	assert.Equal(t, statistics.HookStatusPassed, result.Report.Hook.Status)
	assert.EqualValues(t, 1, result.Report.Hook.Requests, "清理链应发出 1 个请求")
	assert.Zero(t, result.Report.Hook.Failed)
	assert.Contains(t, result.Report.Hook.APIs, "cleanup")
}

// TestRunHookFailureDoesNotFailRun 清理失败只告警，不改变本轮压测结论
//
// 清理是运维动作：把它算进性能结果，会让达标的一轮因为「删数据接口 500」被判失败
func TestRunHookFailureDoesNotFailRun(t *testing.T) {
	srv, _, cleanups := hookTestServer(t, http.StatusInternalServerError)

	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc: func() *config.Config {
			cfg := config.DefaultConfig()
			cfg.Host = srv.URL
			cfg.URL = srv.URL + "/load"
			cfg.Method = http.MethodGet
			cfg.Concurrency = 1
			cfg.Requests = 1
			cfg.Timeout = 5 * time.Second
			cfg.Advanced.DisableRealtime = true
			// 只给公共断言：清理链必须继承它，否则「删了但不知道删没删掉」
			cfg.Verify = &config.VerifyConfig{Type: "STATUS_CODE", Expect: "200"}
			cfg.Hook = &config.HookConfig{
				APIs: []config.APIConfig{
					{Name: "cleanup", Path: "/cleanup", Method: http.MethodPost, Body: `{}`},
				},
			}
			return cfg
		},
	})

	assert.NoError(t, result.Error, "清理失败不该把压测判为失败")
	assert.EqualValues(t, 1, cleanups.Load(), "清理请求仍应发出")
	require.NotNil(t, result.Report)
	require.NotNil(t, result.Report.Hook)
	assert.Equal(t, statistics.HookStatusFailed, result.Report.Hook.Status, "断言未通过应体现在报告里")
	assert.EqualValues(t, 1, result.Report.Hook.Failed)
}

// TestRunHookSkipsWithoutConfig 没配 hook 时不应多发任何请求
func TestRunHookSkipsWithoutConfig(t *testing.T) {
	ex := &Executor{config: config.DefaultConfig(), logger: logger.NewEmptyLogger()}
	ex.RunHook(t.Context())
}
