/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\pkg\executor\runner_test.go
 * @Description: 测试 runner.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/statistics/deliverable"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runnerTarget 被测服务：按状态码固定回包
func runnerTarget(t *testing.T, status int) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		fmt.Fprint(w, `{"ok":true}`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// runnerConfig 小规模压测配置
func runnerConfig(url string, tune func(*config.Config)) func() *config.Config {
	return func() *config.Config {
		cfg := config.DefaultConfig()
		cfg.URL = url
		cfg.Concurrency = 2
		cfg.Requests = 5
		cfg.Timeout = 3 * time.Second
		cfg.Advanced.DisableRealtime = true
		if tune != nil {
			tune(cfg)
		}
		return cfg
	}
}

// runnerOptions 不打印、不驻留的公共选项
func runnerOptions(cfg func() *config.Config) RunOptions {
	return RunOptions{
		Logger: logger.NewEmptyLogger(), StorageMode: StorageModeMemory,
		NoReport: true, NoPrint: true, NoWait: true, ConfigFunc: cfg,
	}
}

// TestRunTaskEarlyErrors 加载、校验、解析 -out 失败时直接返回错误
func TestRunTaskEarlyErrors(t *testing.T) {
	t.Run("配置文件不存在", func(t *testing.T) {
		opts := runnerOptions(nil)
		opts.ConfigFile = filepath.Join(t.TempDir(), "missing.yaml")
		res := RunTask(opts)
		require.Error(t, res.Error)
		assert.Nil(t, res.Executor)
		assert.Nil(t, res.Report)
	})

	t.Run("校验失败", func(t *testing.T) {
		res := RunTask(runnerOptions(runnerConfig("", func(c *config.Config) { c.Requests, c.Duration = 0, 0 })))
		require.Error(t, res.Error)
		assert.Contains(t, res.Error.Error(), "配置验证失败")
		assert.Nil(t, res.Executor)
	})

	t.Run("-out 非法", func(t *testing.T) {
		opts := runnerOptions(runnerConfig(runnerTarget(t, 200), nil))
		opts.OutputURLs = []string{"nope://x"}
		res := RunTask(opts)
		require.Error(t, res.Error)
		assert.Contains(t, res.Error.Error(), "解析 -out 失败")
		assert.NotNil(t, res.Executor, "执行器已创建")
		assert.Nil(t, res.Report)
	})
}

// TestRunTaskSavesReports 正常跑完：报告带 RunID 与场景，产物落盘
func TestRunTaskSavesReports(t *testing.T) {
	dir := t.TempDir()
	opts := runnerOptions(runnerConfig(runnerTarget(t, 200), nil))
	opts.NoReport = false
	opts.ReportPrefix = dir
	opts.TaskID = "task-42"
	res := RunTask(opts)
	require.NoError(t, res.Error)
	require.NotNil(t, res.Report)
	assert.False(t, res.ThresholdFailed)
	assert.Equal(t, "task-42", res.Report.RunID)
	assert.Equal(t, uint64(10), res.Report.TotalRequests)
	assert.Equal(t, uint64(10), res.Report.SuccessRequests)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	reportDir := filepath.Join(dir, entries[0].Name())
	for _, name := range []string{"index.html", deliverable.ArtifactMarkdown, deliverable.ArtifactDocx, deliverable.ArtifactPDF} {
		info, err := os.Stat(filepath.Join(reportDir, name))
		require.NoError(t, err, "缺少 %s", name)
		assert.Positive(t, info.Size())
	}
	_, err = os.Stat(filepath.Join(reportDir, "junit.xml"))
	assert.True(t, os.IsNotExist(err), "未配置达标线不生成 JUnit")
}

// TestRunTaskSQLiteSharesReportDir sqlite 明细库与报告落在同一运行目录；连跑两次目录不冲突
func TestRunTaskSQLiteSharesReportDir(t *testing.T) {
	prefix := t.TempDir()
	target := runnerTarget(t, 200)
	var runIDs []string
	for i := 0; i < 2; i++ {
		opts := runnerOptions(runnerConfig(target, nil))
		opts.NoReport = false
		opts.StorageMode = StorageModeSQLite
		opts.ReportPrefix = prefix
		res := RunTask(opts)
		require.NoError(t, res.Error)
		runIDs = append(runIDs, res.Report.RunID)
	}
	entries, err := os.ReadDir(prefix)
	require.NoError(t, err)
	require.Len(t, entries, 2, "每次运行各一个目录")
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
		for _, name := range []string{"details.db", "index.html", deliverable.ArtifactMarkdown} {
			_, err := os.Stat(filepath.Join(prefix, e.Name(), name))
			assert.NoError(t, err, "%s 缺少 %s", e.Name(), name)
		}
	}
	assert.ElementsMatch(t, runIDs, names, "未传 TaskID 时目录名即 run_id")
}

// TestRunTaskThresholdFailedNotifies 达标线未通过：标记失败、返回哨兵错误并推送通知
func TestRunTaskThresholdFailedNotifies(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		fmt.Fprint(w, `{"errcode":0}`)
	}))
	defer hook.Close()

	res := RunTask(runnerOptions(runnerConfig(runnerTarget(t, 500), func(c *config.Config) {
		c.Verify = &config.VerifyConfig{Type: config.VerifyTypeStatusCode, Expect: 200}
		c.Thresholds = map[string][]string{"http_req_failed": {"rate<0.01"}}
		c.Notify = &config.NotifyConfig{URL: hook.URL, On: "failure"}
	})))
	require.Error(t, res.Error)
	assert.True(t, errors.Is(res.Error, statistics.ErrThresholdFailed))
	assert.True(t, res.ThresholdFailed)
	require.NotNil(t, res.Report)
	require.NotNil(t, res.Report.Goal)
	assert.Equal(t, statistics.GoalStatusUnmet, res.Report.Goal.Status)
	require.Len(t, res.Report.Thresholds, 1)
	assert.False(t, res.Report.Thresholds[0].Passed)

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, bodies, 1)
	assert.Contains(t, bodies[0], "go-stress 压测未通过")
}

// TestRunTaskThresholdPassed 达标线通过：不报错，failure 策略下不推送
func TestRunTaskThresholdPassed(t *testing.T) {
	var hits atomic.Int64
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits.Add(1) }))
	defer hook.Close()

	res := RunTask(runnerOptions(runnerConfig(runnerTarget(t, 200), func(c *config.Config) {
		c.Thresholds = map[string][]string{"http_req_failed": {"rate<0.01"}}
		c.Notify = &config.NotifyConfig{URL: hook.URL, On: "failure"}
	})))
	require.NoError(t, res.Error)
	assert.False(t, res.ThresholdFailed)
	require.NotNil(t, res.Report.Goal)
	assert.Equal(t, statistics.GoalStatusMet, res.Report.Goal.Status)
	assert.Zero(t, hits.Load())
}

// TestRunTaskAbortOnFail 运行中达标线未通过即熔断，报告带熔断记录
func TestRunTaskAbortOnFail(t *testing.T) {
	old := abortCheckInterval
	abortCheckInterval = 20 * time.Millisecond
	t.Cleanup(func() { abortCheckInterval = old })

	start := time.Now()
	res := RunTask(runnerOptions(runnerConfig(runnerTarget(t, 500), func(c *config.Config) {
		c.Requests = 0
		c.Duration = 3 * time.Second
		c.Verify = &config.VerifyConfig{Type: config.VerifyTypeStatusCode, Expect: 200}
		c.Thresholds = map[string][]string{"http_req_failed": {"rate<0.01"}}
		c.AbortOnFail = &config.AbortOnFailConfig{Enabled: true, Delay: time.Millisecond, MinRequests: 1}
	})))
	assert.Less(t, time.Since(start), 2500*time.Millisecond, "应提前熔断")
	require.NotNil(t, res.Report)
	require.NotNil(t, res.Report.Aborted)
	assert.Contains(t, res.Report.Aborted.Reason, "已熔断中止")
	assert.True(t, res.ThresholdFailed)
	assert.ErrorIs(t, res.Error, statistics.ErrThresholdFailed)
}
