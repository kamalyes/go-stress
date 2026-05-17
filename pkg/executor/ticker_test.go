/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-22 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-22 00:00:00
 * @FilePath: \go-stress\executor\ticker_test.go
 * @Description: 后台保活任务与共享变量表的测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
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

// TestSharedVarsSyncByGeneration 请求侧按「代」判断是否要合并，且合并是整表覆盖
func TestSharedVarsSyncByGeneration(t *testing.T) {
	shared := NewSharedVars(map[string]string{"seed": "1"})

	local := map[string]string{}
	gen := shared.Sync(local, 0)
	assert.Equal(t, "1", local["seed"], "初始值也要能被合并，否则 Worker 永远看不到种子变量")

	// 代数没变：不覆盖本地已有的值（本地可能是刚提取出来的新值）
	local["token"] = "local"
	assert.Equal(t, gen, shared.Sync(local, gen))
	assert.Equal(t, "local", local["token"])

	shared.Commit(map[string]string{"token": "fresh"})
	shared.Sync(local, gen)
	assert.Equal(t, "fresh", local["token"])

	// 共享表本身是整表替换：下一轮请求按新代合并时只会看到脚本写过的键
	fresh := map[string]string{}
	shared.Sync(fresh, 0)
	assert.Equal(t, map[string]string{"token": "fresh"}, fresh,
		"脚本删掉的键不应继续留在共享表里")

	// nil 安全：没配保活任务时 Worker 仍然照常工作
	var nilShared *SharedVars
	assert.Equal(t, uint64(7), nilShared.Sync(local, 7))
	assert.Empty(t, nilShared.Snapshot())
	assert.NotPanics(t, func() { nilShared.Commit(nil) })
}

// keepaliveServer 模拟「登录换令牌 + 只认新令牌」的服务端
func keepaliveServer(t *testing.T) (*httptest.Server, *atomic.Int64, *atomic.Int64) {
	t.Helper()
	var logins, probes atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			issued := logins.Add(1)
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"access_token":"t%d"}`, issued)
		case "/whoami":
			probes.Add(1)
			if r.Header.Get("Authorization") != "Bearer t1" {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"error":"unauthorized"}`)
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

// TestScriptTickerRefreshesSharedVars 保活脚本按间隔执行，结果写进共享变量表
func TestScriptTickerRefreshesSharedVars(t *testing.T) {
	srv, logins, _ := keepaliveServer(t)

	cfg := config.DefaultConfig()
	cfg.Script = &config.ScriptConfig{
		Engine: "lua",
		Tick:   20 * time.Millisecond,
		OnTick: fmt.Sprintf(`
local status, body, err = http("POST", %q, {["Content-Type"] = "application/json"}, "{}")
if err ~= nil then error(err) end
if status ~= 200 then error("登录失败: " .. tostring(status)) end
vars["session.token"] = jsonPath(body, "$.access_token")
`, srv.URL+"/login"),
	}
	cfg.VarResolver = nil

	log := logger.NewEmptyLogger()
	runner, err := NewScriptRunner(cfg, log)
	require.NoError(t, err)
	require.NotNil(t, runner.GlobalTickHooks())

	shared := NewSharedVars(runner.Statics())
	collector := statistics.NewCollector(nil, log)
	ticker := NewScriptTicker(runner, shared, collector, log)
	require.NotNil(t, ticker)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := ticker.Start(ctx)

	// 首轮在 Start 内同步完成：返回时共享表里就该有令牌
	assert.Equal(t, "t1", shared.Snapshot()["session.token"])

	// 再等一个间隔，确认后台协程确实在按 tick 循环
	require.Eventually(t, func() bool {
		return collector.ScriptTicks() >= 2
	}, 2*time.Second, 10*time.Millisecond)
	stop()

	assert.GreaterOrEqual(t, logins.Load(), int64(2), "除首轮外还应至少再刷新一次")
	assert.Zero(t, collector.ScriptTickFailures())
}

// TestScriptTickerStopsOnMissingTickEntry Go 脚本没写 func Tick 时任务应自己停下
func TestScriptTickerStopsOnMissingTickEntry(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Script = &config.ScriptConfig{
		Engine: "go",
		Tick:   10 * time.Millisecond,
		OnTick: `
package script

import (
	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error { return nil }
`,
	}
	cfg.VarResolver = nil

	log := logger.NewEmptyLogger()
	runner, err := NewScriptRunner(cfg, log)
	require.NoError(t, err)

	collector := statistics.NewCollector(nil, log)
	ticker := NewScriptTicker(runner, NewSharedVars(nil), collector, log)
	require.NotNil(t, ticker)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := ticker.Start(ctx)
	// 停止函数必须能正常返回：说明循环已经自己退出，而不是一直按间隔空转
	done := make(chan struct{})
	go func() {
		defer close(done)
		time.Sleep(100 * time.Millisecond)
		stop()
	}()
	<-done

	assert.EqualValues(t, 1, collector.ScriptTicks(), "只记录一次失败，不按间隔反复刷")
	assert.EqualValues(t, 1, collector.ScriptTickFailures())
}

// keepaliveConfig 会话由后台保活脚本准备，业务请求只负责使用它
func keepaliveConfig(srvURL string) func() *config.Config {
	return func() *config.Config {
		cfg := config.DefaultConfig()
		cfg.Host = srvURL
		cfg.Concurrency = 2
		cfg.Requests = 3
		cfg.Timeout = 5 * time.Second
		cfg.Advanced.DisableRealtime = true
		cfg.Script = &config.ScriptConfig{
			Engine: "lua",
			Tick:   5 * time.Second,
			OnTick: fmt.Sprintf(`
local status, body, err = http("POST", %q, {["Content-Type"] = "application/json"}, "{}")
if err ~= nil then error(err) end
if status ~= 200 then error("登录失败: " .. tostring(status)) end
vars["session.token"] = jsonPath(body, "$.access_token")
`, srvURL+"/login"),
			// 请求侧只做一件事：会话没准备好就直接报错，避免「安静地发空令牌」
			Request: `
if vars["session.token"] == nil or vars["session.token"] == "" then
  error("会话尚未就绪")
end
`,
		}
		cfg.APIs = []config.APIConfig{{
			Name:    "whoami",
			URL:     srvURL + "/whoami",
			Method:  http.MethodGet,
			Headers: map[string]string{"Authorization": "Bearer {{.session.token}}"},
			Verify:  []config.VerifyConfig{{Type: config.VerifyTypeStatusCode, Expect: 200}},
		}}
		return cfg
	}
}

// TestKeepaliveTokenFeedsRequests 端到端：后台换来的令牌让全部业务请求都通过
func TestKeepaliveTokenFeedsRequests(t *testing.T) {
	srv, logins, probes := keepaliveServer(t)

	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc:  keepaliveConfig(srv.URL),
	})
	require.NoError(t, result.Error)
	require.NotNil(t, result.Report)

	assert.EqualValues(t, 1, logins.Load(), "保活任务全局只跑一份，不该每个 Worker 各登录一次")
	assert.EqualValues(t, 6, probes.Load())
	assert.Zero(t, result.Report.FailedRequests, "令牌在压测开始前就已备好，不应出现 401")
	assert.EqualValues(t, 1, result.Report.ScriptTicks)
	assert.Zero(t, result.Report.ScriptTickFailures)
}
