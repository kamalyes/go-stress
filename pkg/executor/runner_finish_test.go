/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\pkg\executor\runner_finish_test.go
 * @Description: 测试 runner_finish.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/output"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/statistics/deliverable"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newFinishExecutor 内存存储、关闭实时服务的执行器
func newFinishExecutor(t *testing.T) *Executor {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.URL = "http://127.0.0.1:1/x"
	cfg.Advanced.DisableRealtime = true
	exec, err := NewExecutor(cfg, StorageModeMemory, "", logger.NewEmptyLogger())
	require.NoError(t, err)
	return exec
}

// TestReportDirOfUniquePerRun 目录名取运行 ID：同一秒多次运行互不冲突，名字可按时间排序
func TestReportDirOfUniquePerRun(t *testing.T) {
	prefix := filepath.Join(t.TempDir(), "a", "b")
	a := reportDirOf(prefix, output.NewRunID())
	b := reportDirOf(prefix, output.NewRunID())
	assert.NotEqual(t, a, b)
	assert.Equal(t, prefix, filepath.Dir(a))
	assert.Regexp(t, `^\d{8}-\d{6}-[0-9a-f]{8}$`, filepath.Base(a))
}

// TestEnsureReportDir 可重复建目录；前缀是文件时报错
func TestEnsureReportDir(t *testing.T) {
	dir := reportDirOf(filepath.Join(t.TempDir(), "a"), "r1")
	require.NoError(t, ensureReportDir(dir))
	require.NoError(t, ensureReportDir(dir), "重复调用不报错")
	info, err := os.Stat(dir)
	require.NoError(t, err)
	assert.True(t, info.IsDir())

	file := filepath.Join(t.TempDir(), "f")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	err = ensureReportDir(filepath.Join(file, "r1"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "创建报告目录失败")
}

// TestStartMemoryMonitor 阈值格式错误返回错误，合法阈值启动后随 ctx 结束
func TestStartMemoryMonitor(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := startMemoryMonitor(ctx, "lots", cancel, logger.NewEmptyLogger())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "内存阈值格式错误")
	assert.NoError(t, startMemoryMonitor(ctx, "4GB", cancel, logger.NewEmptyLogger()))
}

// TestSaveReports 写进给定目录：HTML、交付报告与 JUnit；目录创建失败时返回错误
func TestSaveReports(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run-1")
	exec := newFinishExecutor(t)
	report := &statistics.Report{
		TotalRequests: 1, TotalTime: time.Second,
		Thresholds: []statistics.ThresholdResult{{Metric: "http_req_failed", Condition: "rate<0.01", Actual: 0, Passed: true}},
	}
	require.NoError(t, saveReports(exec, report, dir, logger.NewEmptyLogger()))
	for _, name := range []string{"index.html", "junit.xml", deliverable.ArtifactMarkdown, deliverable.ArtifactDocx, deliverable.ArtifactPDF} {
		_, err := os.Stat(filepath.Join(dir, name))
		assert.NoError(t, err, "缺少 %s", name)
	}
	junit, err := os.ReadFile(filepath.Join(dir, "junit.xml"))
	require.NoError(t, err)
	assert.Contains(t, string(junit), "http_req_failed")

	// nil 报告只写 HTML
	dir2 := filepath.Join(t.TempDir(), "run-2")
	require.NoError(t, saveReports(newFinishExecutor(t), nil, dir2, logger.NewEmptyLogger()))
	_, err = os.Stat(filepath.Join(dir2, "index.html"))
	assert.NoError(t, err)
	_, err = os.Stat(filepath.Join(dir2, deliverable.ArtifactMarkdown))
	assert.True(t, os.IsNotExist(err))

	file := filepath.Join(t.TempDir(), "f")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	assert.Error(t, saveReports(newFinishExecutor(t), report, filepath.Join(file, "run"), logger.NewEmptyLogger()))
}

// TestFileURL 相对路径转绝对 file URL，空格转义
func TestFileURL(t *testing.T) {
	wd, err := os.Getwd()
	require.NoError(t, err)
	got := fileURL(filepath.Join("my report", "index.html"))
	assert.True(t, strings.HasPrefix(got, "file:///"))
	assert.True(t, strings.HasSuffix(got, "/my%20report/index.html"))
	assert.Contains(t, got, filepath.ToSlash(wd))

	// 绝对路径：Unix 为 file:///tmp/...，Windows 盘符路径为 file:///C:/...，都不能带反斜杠
	abs := filepath.Join(t.TempDir(), "a.html")
	want := filepath.ToSlash(abs)
	if !strings.HasPrefix(want, "/") {
		want = "/" + want
	}
	got = fileURL(abs)
	assert.Equal(t, (&url.URL{Scheme: "file", Path: want}).String(), got)
	assert.NotContains(t, got, `\`)
}

// TestWaitForExit 未启用实时服务时等到 ctx 结束返回
func TestWaitForExit(t *testing.T) {
	exec := newFinishExecutor(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	waitForExit(exec, ctx, logger.NewEmptyLogger())
	assert.GreaterOrEqual(t, time.Since(start), 25*time.Millisecond)
	assert.Error(t, ctx.Err())
}

// TestBuildNotifyMessage 标题随结果变化，正文含指标、达标线、错误与目标
func TestBuildNotifyMessage(t *testing.T) {
	report := &statistics.Report{
		TotalRequests: 10, SuccessRequests: 8, FailedRequests: 1, SkippedRequests: 1,
		SuccessRate: 80, QPS: 12.345, P95Latency: 30 * time.Millisecond, TotalTime: 2 * time.Second, RunID: "r-1",
		Thresholds: []statistics.ThresholdResult{{Metric: "http_req_failed", Condition: "rate<0.01", Actual: 0.1}},
	}
	cfg := &config.Config{APIs: []config.APIConfig{{URL: "http://api/first"}}}
	title, body := buildNotifyMessage(cfg, report, errors.New("boom"))
	assert.Equal(t, "❌ go-stress 压测未通过", title)
	assert.True(t, strings.HasPrefix(body, "### ❌ go-stress 压测未通过\n\n"))
	assert.Contains(t, body, "- 请求数：10（成功 8 / 失败 1 / 跳过 1）\n")
	assert.Contains(t, body, "- 成功率：80.00%\n")
	assert.Contains(t, body, "- QPS：12.35\n")
	assert.Contains(t, body, "- P95：30ms　总耗时：2s\n")
	assert.Contains(t, body, "- Run ID：r-1\n")
	assert.Contains(t, body, "- ❌ http_req_failed rate<0.01（实际 0.100）\n")
	assert.Contains(t, body, "\n> 错误：boom\n")
	assert.Contains(t, body, "\n> 目标：http://api/first\n")

	title, body = buildNotifyMessage(&config.Config{URL: "http://top"}, nil, nil)
	assert.Equal(t, "✅ go-stress 压测完成", title)
	assert.Equal(t, "### ✅ go-stress 压测完成\n\n\n> 目标：http://top\n", body)

	_, body = buildNotifyMessage(&config.Config{}, &statistics.Report{}, nil)
	assert.NotContains(t, body, "Run ID")
	assert.NotContains(t, body, "目标")
}

// TestNotifyRun 按策略推送到 webhook，失败只告警
func TestNotifyRun(t *testing.T) {
	var hits atomic.Int64
	var last atomic.Value
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		b, _ := io.ReadAll(r.Body)
		last.Store(string(b))
		fmt.Fprint(w, `{"errcode":0}`)
	}))
	defer hook.Close()
	log := logger.NewEmptyLogger()

	notifyRun(nil, nil, nil, log)
	notifyRun(&config.Config{}, nil, nil, log)
	notifyRun(&config.Config{Notify: &config.NotifyConfig{URL: hook.URL, On: "failure"}}, nil, nil, log)
	assert.Zero(t, hits.Load(), "未配置或仅失败时推送")

	notifyRun(&config.Config{URL: "http://t", Notify: &config.NotifyConfig{URL: hook.URL}}, &statistics.Report{RunID: "x"}, nil, log)
	require.Equal(t, int64(1), hits.Load())
	var payload struct {
		MsgType  string            `json:"msgtype"`
		Markdown map[string]string `json:"markdown"`
	}
	require.NoError(t, json.Unmarshal([]byte(last.Load().(string)), &payload))
	assert.Equal(t, "markdown", payload.MsgType)
	assert.Equal(t, "✅ go-stress 压测完成", payload.Markdown["title"])
	assert.Contains(t, payload.Markdown["text"], "Run ID：x")

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer bad.Close()
	assert.NotPanics(t, func() {
		notifyRun(&config.Config{Notify: &config.NotifyConfig{URL: bad.URL, Timeout: time.Second}}, nil, errors.New("x"), log)
	})
}

// TestWatchAbort 达标线不通过时写入熔断记录并取消；ctx 结束时直接返回
func TestWatchAbort(t *testing.T) {
	old := abortCheckInterval
	abortCheckInterval = 10 * time.Millisecond
	t.Cleanup(func() { abortCheckInterval = old })

	collector := newUnitCollector()
	for i := 0; i < 5; i++ {
		collector.Collect(&RequestResult{Success: false, Error: errors.New("x"), Duration: time.Millisecond})
	}
	cfg := &config.Config{
		Thresholds:  map[string][]string{"http_req_failed": {"rate<0.01"}},
		AbortOnFail: &config.AbortOnFailConfig{Enabled: true, Delay: time.Millisecond, MinRequests: 1},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var out atomic.Pointer[statistics.AbortInfo]
	var cancelled atomic.Bool
	watchAbort(ctx, cfg, collector, func() { cancelled.Store(true) }, &out, logger.NewEmptyLogger())
	assert.True(t, cancelled.Load())
	info := out.Load()
	require.NotNil(t, info)
	assert.Equal(t, uint64(5), info.Requests)
	require.Len(t, info.Failed, 1)
	assert.Equal(t, "http_req_failed", info.Failed[0].Metric)

	// 达标时持续观察直到 ctx 结束
	ok := newUnitCollector()
	ok.Collect(&RequestResult{Success: true, Duration: time.Millisecond})
	short, cancelShort := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancelShort()
	var out2 atomic.Pointer[statistics.AbortInfo]
	watchAbort(short, cfg, ok, func() { t.Error("不应熔断") }, &out2, logger.NewEmptyLogger())
	assert.Nil(t, out2.Load())
}

// TestWatchBreakpointNoSeries 没有时序数据时不判定，ctx 结束即返回
func TestWatchBreakpointNoSeries(t *testing.T) {
	old := abortCheckInterval
	abortCheckInterval = 10 * time.Millisecond
	t.Cleanup(func() { abortCheckInterval = old })

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	var out atomic.Pointer[statistics.BreakpointResult]
	watchBreakpoint(ctx, statistics.BreakpointSpec{}, newUnitCollector(), func() { t.Error("不应触发") }, &out, logger.NewEmptyLogger())
	assert.Nil(t, out.Load())
}
