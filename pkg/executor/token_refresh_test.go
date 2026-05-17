/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-20 00:00:00
 * @FilePath: \go-stress\executor\token_refresh_test.go
 * @Description: 令牌续期：401 后重跑令牌链并重放，失败率不替会话寿命背锅
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tokenTestServer 模拟「首版令牌已过期」的服务端
//
// 每次登录换发 t<N>，只接受 N >= 2 的令牌：首轮登录拿到的 t1 必然 401，
// 续期链重新登录拿到 t2 后即可通过 —— 与真实环境里「令牌过期后刷新」一致
func tokenTestServer(t *testing.T, alwaysReject bool) (*httptest.Server, *atomic.Int64, *atomic.Int64) {
	t.Helper()
	var logins, probes atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			issued := logins.Add(1)
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"token":"t%d"}`, issued)
		case "/me":
			probes.Add(1)
			token := r.Header.Get("Authorization")
			// 令牌编号写进 bearer：t1 视为已过期，t2 之后才是有效会话
			ok := !alwaysReject && token != "" && token != "Bearer t1" && token != "Bearer "
			if !ok {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"error":"token expired"}`)
				return
			}
			fmt.Fprint(w, `{"ok":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &logins, &probes
}

// tokenTestConfig 登录 → 取当前身份，命中 401 时重跑登录链
func tokenTestConfig(srvURL string, maxRefresh int) func() *config.Config {
	return func() *config.Config {
		cfg := config.DefaultConfig()
		cfg.Host = srvURL
		cfg.Concurrency = 1
		cfg.Requests = 2
		cfg.Timeout = 5 * time.Second
		cfg.Advanced.DisableRealtime = true
		cfg.Headers = map[string]string{"Authorization": "Bearer {{.login.token}}"}
		cfg.APIs = []config.APIConfig{
			{
				Name:   "login",
				URL:    srvURL + "/login",
				Method: http.MethodPost,
				Body:   `{"account":"go-stress"}`,
				Extractors: []config.ExtractorConfig{
					{Name: "token", Type: "jsonpath", JSONPath: "$.token"},
				},
				Verify: []config.VerifyConfig{{Type: config.VerifyTypeStatusCode, Expect: 200}},
			},
			{
				Name:      "me",
				URL:       srvURL + "/me",
				Method:    http.MethodGet,
				DependsOn: []string{"login"},
				// 由 loader 加载时公共 headers 会合并进来；这里直接构造配置，
				// 需要自己带上，否则请求根本没有令牌可过期
				Headers: map[string]string{"Authorization": "Bearer {{.login.token}}"},
				Verify:  []config.VerifyConfig{{Type: config.VerifyTypeStatusCode, Expect: 200}},
			},
		}
		cfg.Token = &config.TokenConfig{
			APIs:       []string{"login"},
			MaxRefresh: maxRefresh,
		}
		return cfg
	}
}

// TestTokenRefreshSingleFlightAcrossWorkers 多个 Worker 同时 401 只该换一次令牌
//
// 服务端只认最后一次登录发出的令牌（refresh_token 一次性轮换的典型行为）：
// 没有单飞时 -c 个 Worker 各换一次，每换一次都把别人刚拿到的令牌作废，
// 于是「续期→重放→又被作废」循环；有单飞时整场只多出一次登录
func TestTokenRefreshSingleFlightAcrossWorkers(t *testing.T) {
	const workers = 32

	var logins, probes atomic.Int64
	var loginsDone sync.Once
	barrier := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			issued := logins.Add(1)
			if issued == workers {
				loginsDone.Do(func() { close(barrier) })
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"token":"t%d"}`, issued)
		case "/me":
			probes.Add(1)
			// 全部登录完成后再放行探测：否则个别 Worker 早到的 401 会把
			// 仍在进行的登录打断，测试变成时序竞赛
			<-barrier
			if r.Header.Get("Authorization") != fmt.Sprintf("Bearer t%d", workers) &&
				!acceptedAfterRefresh(r.Header.Get("Authorization"), workers) {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"error":"token replaced"}`)
				return
			}
			fmt.Fprint(w, `{"ok":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	cfg := tokenTestConfig(srv.URL, 1)
	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc: func() *config.Config {
			c := cfg()
			c.Concurrency = workers
			c.Requests = 1
			c.Timeout = 10 * time.Second
			return c
		},
	})
	require.NoError(t, result.Error)
	require.NotNil(t, result.Report)

	assert.Zero(t, result.Report.FailedRequests, "续期成功后不应留下失败请求")
	assert.EqualValues(t, 1, result.Report.TokenRefreshes,
		"%d 个 Worker 同时 401 只该有一次真正跑续期链", workers)
	assert.EqualValues(t, workers+1, logins.Load(), "首轮各登录一次，外加续期一次")
}

// acceptedAfterRefresh 续期后的令牌（t<workers+1> 起）视为有效
func acceptedAfterRefresh(authorization string, workers int) bool {
	var issued int
	if _, err := fmt.Sscanf(authorization, "Bearer t%d", &issued); err != nil {
		return false
	}
	return issued > workers
}

// TestTokenRefreshReplaysExpiredRequest 401 后应重登并重放，最终一条失败都没有
func TestTokenRefreshReplaysExpiredRequest(t *testing.T) {
	srv, logins, probes := tokenTestServer(t, false)

	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc:  tokenTestConfig(srv.URL, 1),
	})
	require.NoError(t, result.Error)
	require.NotNil(t, result.Report)

	// 首轮的 401 被续期 + 重放吸收：与会话过期相关的失败不该出现在报告里
	assert.Zero(t, result.Report.FailedRequests, "续期成功后不应留下失败请求")
	assert.EqualValues(t, 1, result.Report.TokenRefreshes, "应发生且只发生一次续期")

	// 续期本身是真流量：登录多打了一次，这就是 TokenRefreshes 存在的意义
	assert.EqualValues(t, 3, logins.Load(), "两次迭代各登录一次，外加续期一次登录")
	assert.EqualValues(t, 3, probes.Load(), "首轮 401 + 重放 1 次 + 第二轮 1 次")
}

// TestTokenRefreshBoundedWhenChainCannotFix 续期修不好时必须停下，而不是无限重登
func TestTokenRefreshBoundedWhenChainCannotFix(t *testing.T) {
	srv, logins, probes := tokenTestServer(t, true)

	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc:  tokenTestConfig(srv.URL, 1),
	})
	require.NoError(t, result.Error)
	require.NotNil(t, result.Report)

	// 每条目标请求最多「续期一次 + 重放一次」：2 次迭代 = 4 个探测请求封顶
	assert.LessOrEqual(t, probes.Load(), int64(4), "续期必须有上限，不能把流量翻倍再翻倍")
	assert.Greater(t, result.Report.FailedRequests, uint64(0), "续期失败时 401 应如实计入失败")
	assert.EqualValues(t, 2, result.Report.TokenRefreshes, "每轮迭代各续期一次")
	assert.EqualValues(t, 4, logins.Load())
}

// TestTokenRefreshSkippedForChainAPI 续期链自身返回 401 时不再触发续期
func TestTokenRefreshSkippedForChainAPI(t *testing.T) {
	var logins atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logins.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)

	cfg := tokenTestConfig(srv.URL, 1)
	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc:  cfg,
	})
	require.NoError(t, result.Error)
	require.NotNil(t, result.Report)
	assert.Zero(t, result.Report.TokenRefreshes, "续期链自己 401 时不能续期自己")
	assert.EqualValues(t, 2, logins.Load(), "两次迭代各登录一次，没有额外的续期登录")
}
