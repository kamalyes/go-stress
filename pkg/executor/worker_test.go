/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\pkg\executor\worker_test.go
 * @Description: 测试 worker.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// unitCall 被测 Worker 发出的一次请求
type unitCall struct {
	URL     string
	Method  string
	Headers map[string]string
	Body    string
}

// unitRecorder 记录 Worker 发出的请求，并按 URL 返回预设响应
type unitRecorder struct {
	mu    sync.Mutex
	calls []unitCall
	reply func(req *Request) (*Response, error)
}

func (r *unitRecorder) handler(_ context.Context, req *Request) (*Response, error) {
	headers := make(map[string]string, len(req.Headers))
	for k, v := range req.Headers {
		headers[k] = v
	}
	r.mu.Lock()
	r.calls = append(r.calls, unitCall{URL: req.URL, Method: req.Method, Headers: headers, Body: req.Body})
	r.mu.Unlock()
	if r.reply != nil {
		return r.reply(req)
	}
	return &Response{StatusCode: 200, Body: []byte(`{"ok":true}`)}, nil
}

func (r *unitRecorder) urls() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.calls))
	for _, c := range r.calls {
		out = append(out, c.URL)
	}
	return out
}

// newUnitCollector 带内存存储的收集器
func newUnitCollector() *statistics.Collector {
	return statistics.NewCollector(storage.NewMemoryStorage("unit", logger.NewEmptyLogger()), logger.NewEmptyLogger())
}

// newUnitWorker 用真实选择器与收集器构造 Worker；deps 为真时走依赖链
func newUnitWorker(t *testing.T, apis []config.APIConfig, deps bool, rec *unitRecorder, tune func(*WorkerConfig)) (*Worker, *statistics.Collector) {
	t.Helper()
	log := logger.NewEmptyLogger()
	var selector APISelector
	if deps {
		var err error
		selector, err = NewDependencySelector(apis, log)
		require.NoError(t, err)
	} else {
		selector = NewRoundRobinSelector(apis)
	}
	collector := newUnitCollector()
	cfg := WorkerConfig{
		ID: 1, Client: stubClient{}, Handler: rec.handler, Collector: collector,
		ReqCount: 1, APISelector: selector, Logger: log,
	}
	if tune != nil {
		tune(&cfg)
	}
	return NewWorker(cfg, config.NewVariableResolver()), collector
}

// unitConnectErrClient 连接必失败的客户端
type unitConnectErrClient struct{ stubClient }

func (unitConnectErrClient) Connect(context.Context) error { return errors.New("dial refused") }

// unitStoppedController 已停止的控制器
type unitStoppedController struct{}

func (unitStoppedController) IsPaused() bool  { return false }
func (unitStoppedController) IsStopped() bool { return true }

// TestWorkerDependencyContextReset 原地清空，引用不变
func TestWorkerDependencyContextReset(t *testing.T) {
	c := NewWorkerDependencyContext()
	vars := c.extractedVars
	c.extractedVars["a"] = "1"
	c.failedAPIs["x"] = true
	c.reset()
	assert.Empty(t, c.extractedVars)
	assert.Empty(t, c.failedAPIs)
	vars["b"] = "2"
	assert.Equal(t, "2", c.extractedVars["b"], "reset 不应换掉底层 map")
}

// TestNewWorkerDefaults 缺省控制器、回捞器兜底，CSV 开关与思考时间按配置
func TestNewWorkerDefaults(t *testing.T) {
	w := NewWorker(WorkerConfig{ID: 9, Logger: logger.NewEmptyLogger()}, nil)
	assert.IsType(t, &NoOpController{}, w.controller)
	assert.NotNil(t, w.capture)
	assert.Nil(t, w.csv)
	assert.False(t, w.bindRow)
	assert.Zero(t, w.rotateRows)
	assert.Nil(t, w.thinkTime)
	assert.NotNil(t, w.replacer)
	assert.NotNil(t, w.extractorCache)

	src := NewCSVSource(&config.CSVData{Variables: []string{"u"}, Rows: [][]string{{"a"}}, BindRow: true, RotateRows: 2})
	w = NewWorker(WorkerConfig{
		Logger: logger.NewEmptyLogger(), CSVSource: src, Controller: unitStoppedController{},
		ThinkTime: &config.ThinkTimeConfig{Delay: -time.Second},
	}, nil)
	assert.True(t, w.bindRow)
	assert.Equal(t, 2, w.rotateRows)
	assert.NotNil(t, w.csv)
	assert.IsType(t, unitStoppedController{}, w.controller)
	require.NotNil(t, w.thinkTime)
	assert.Equal(t, config.ThinkTimeConstant, w.thinkTime.Type)
	assert.Zero(t, w.thinkTime.Delay, "负延迟归零")
}

// TestWorkerVars 返回内部变量表本身
func TestWorkerVars(t *testing.T) {
	w := NewWorker(WorkerConfig{Logger: logger.NewEmptyLogger()}, nil)
	w.depContext.extractedVars["k"] = "v"
	assert.Equal(t, map[string]string{"k": "v"}, w.Vars())
}

// TestWorkerRunSingleAPI 单接口模式按请求数发送并全部计入收集器
func TestWorkerRunSingleAPI(t *testing.T) {
	rec := &unitRecorder{}
	w, collector := newUnitWorker(t, []config.APIConfig{{Name: "ping", URL: "http://svc/ping", Method: "GET"}}, false, rec,
		func(c *WorkerConfig) { c.ReqCount = 3 })
	require.NoError(t, w.Run(context.Background()))
	assert.Equal(t, []string{"http://svc/ping", "http://svc/ping", "http://svc/ping"}, rec.urls())
	m := collector.GetMetrics()
	assert.Equal(t, uint64(3), m.TotalRequests)
	assert.Equal(t, uint64(3), m.SuccessRequests)
}

// TestWorkerRunEarlyExit 已取消、连接失败、控制器已停止时都不发请求
func TestWorkerRunEarlyExit(t *testing.T) {
	apis := []config.APIConfig{{Name: "ping", URL: "http://svc/ping"}}

	t.Run("ctx 已取消", func(t *testing.T) {
		rec := &unitRecorder{}
		w, _ := newUnitWorker(t, apis, false, rec, nil)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		assert.ErrorIs(t, w.Run(ctx), context.Canceled)
		assert.Empty(t, rec.urls())
	})

	t.Run("连接失败", func(t *testing.T) {
		rec := &unitRecorder{}
		w, _ := newUnitWorker(t, apis, false, rec, func(c *WorkerConfig) { c.Client = unitConnectErrClient{} })
		assert.EqualError(t, w.Run(context.Background()), "dial refused")
		assert.Empty(t, rec.urls())
	})

	t.Run("控制器已停止", func(t *testing.T) {
		rec := &unitRecorder{}
		w, _ := newUnitWorker(t, apis, false, rec, func(c *WorkerConfig) { c.Controller = unitStoppedController{} })
		assert.NoError(t, w.Run(context.Background()))
		assert.Empty(t, rec.urls())
	})
}

// TestWorkerRunDependencyChain 依赖链按序执行：once 只跑一次、条件不成立跳过、repeat 重复
func TestWorkerRunDependencyChain(t *testing.T) {
	rec := &unitRecorder{}
	apis := []config.APIConfig{
		{Name: "login", URL: "http://svc/login", Once: true},
		{Name: "list", URL: "http://svc/list", DependsOn: []string{"login"}, Repeat: 2},
		{Name: "audit", URL: "http://svc/audit", DependsOn: []string{"list"}, Condition: "{{.flag}}"},
	}
	w, collector := newUnitWorker(t, apis, true, rec, func(c *WorkerConfig) { c.ReqCount = 2 })
	require.NoError(t, w.Run(context.Background()))
	assert.Equal(t, []string{
		"http://svc/login", "http://svc/list", "http://svc/list",
		"http://svc/list", "http://svc/list",
	}, rec.urls())
	assert.Equal(t, uint64(5), collector.GetMetrics().TotalRequests)
	assert.True(t, w.onceDone["login"])
}

// TestWorkerRunRotatesRowOnEntryFailure 入口接口失败时换下一行重跑，跑通后绑定该行
func TestWorkerRunRotatesRowOnEntryFailure(t *testing.T) {
	rec := &unitRecorder{reply: func(req *Request) (*Response, error) {
		if req.Body == "user=bad" {
			return nil, errors.New("login refused")
		}
		return &Response{StatusCode: 200}, nil
	}}
	apis := []config.APIConfig{
		{Name: "login", URL: "http://svc/login", Body: "user={{.user}}"},
		{Name: "me", URL: "http://svc/me", DependsOn: []string{"login"}},
	}
	src := NewCSVSource(&config.CSVData{Variables: []string{"user"}, Rows: [][]string{{"bad"}, {"good"}}, BindRow: true, RotateRows: 1})
	w, _ := newUnitWorker(t, apis, true, rec, func(c *WorkerConfig) {
		c.CSVSource = src
		c.ReqCount = 2
	})
	require.NoError(t, w.Run(context.Background()))
	bodies := make([]string, 0, len(rec.calls))
	for _, c := range rec.calls {
		bodies = append(bodies, c.URL+" "+c.Body)
	}
	assert.Equal(t, []string{
		"http://svc/login user=bad",
		"http://svc/login user=good", "http://svc/me ",
		"http://svc/login user=good", "http://svc/me ",
	}, bodies)
	assert.True(t, w.rowBound)
	assert.Equal(t, uint64(2), w.rowSeq)
}

// TestWorkerInjectAndPinRow 无数据源恒为真；数据用尽返回假；绑定后复用同一行
func TestWorkerInjectAndPinRow(t *testing.T) {
	w := NewWorker(WorkerConfig{Logger: logger.NewEmptyLogger()}, nil)
	assert.True(t, w.injectRow())
	w.pinRow()
	assert.False(t, w.rowBound, "无数据行不绑定")

	src := NewCSVSource(&config.CSVData{Variables: []string{"u"}, Rows: [][]string{{"r1"}, {"r2"}}, BindRow: true})
	w = NewWorker(WorkerConfig{Logger: logger.NewEmptyLogger(), CSVSource: src}, nil)
	require.True(t, w.injectRow())
	assert.Equal(t, "r1", w.Vars()["u"])
	w.pinRow()
	assert.True(t, w.rowBound)
	w.depContext.reset()
	require.True(t, w.injectRow())
	assert.Equal(t, "r1", w.Vars()["u"], "绑定后沿用同一行")
	assert.Equal(t, uint64(1), w.rowSeq)

	w.rowBound = false
	require.True(t, w.injectRow())
	assert.Equal(t, "r2", w.Vars()["u"])
	assert.False(t, w.injectRow(), "不回绕时数据用尽")

	noBind := NewWorker(WorkerConfig{Logger: logger.NewEmptyLogger(), CSVSource: NewCSVSource(&config.CSVData{Variables: []string{"u"}, Rows: [][]string{{"x"}}})}, nil)
	require.True(t, noBind.injectRow())
	noBind.pinRow()
	assert.False(t, noBind.rowBound, "未开 bind_row 不绑定")
}

// TestWorkerCanRotateRow 只有配置了数据源与 rotate_rows 才能换行
func TestWorkerCanRotateRow(t *testing.T) {
	w := &Worker{}
	assert.False(t, w.canRotateRow(0))
	w.csv = &csvCursor{}
	assert.False(t, w.canRotateRow(0), "rotate_rows 为 0 不换行")
	w.rotateRows = 2
	assert.True(t, w.canRotateRow(0))
	assert.True(t, w.canRotateRow(1))
	assert.False(t, w.canRotateRow(2))
}

// TestWorkerConditionMet 条件渲染后判真假，未取到变量按不执行
func TestWorkerConditionMet(t *testing.T) {
	w := NewWorker(WorkerConfig{Logger: logger.NewEmptyLogger()}, config.NewVariableResolver())
	w.depContext.extractedVars["on"] = "yes"
	w.depContext.extractedVars["off"] = "OFF"
	tests := []struct {
		cond string
		want bool
	}{
		{"", true},
		{"   ", true},
		{"true", true},
		{"1", true},
		{"{{.on}}", true},
		{"{{.off}}", false},
		{"{{.missing}}", false},
		{"false", false},
		{"0", false},
		{"No", false},
		{"null", false},
		{"<nil>", false},
		{" off ", false},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, w.conditionMet(&APIConfig{Condition: tt.cond}), "条件 %q", tt.cond)
	}
	assert.True(t, w.conditionMet(nil))
}

// TestWorkerThinkTimeFor API 级思考时间优先，零值回落全局
func TestWorkerThinkTimeFor(t *testing.T) {
	global := (&config.ThinkTimeConfig{Delay: time.Millisecond}).Normalize()
	w := &Worker{thinkTime: global}
	assert.Same(t, global, w.thinkTimeFor(nil))
	assert.Same(t, global, w.thinkTimeFor(&APIConfig{}))
	assert.Same(t, global, w.thinkTimeFor(&APIConfig{ThinkTime: &config.ThinkTimeConfig{}}))
	own := &config.ThinkTimeConfig{Delay: 5 * time.Millisecond}
	got := w.thinkTimeFor(&APIConfig{ThinkTime: own})
	assert.Same(t, own, got)
	assert.Equal(t, config.ThinkTimeConstant, got.Type)
}

// TestWorkerCollectAndPause 失败结果标记本轮事务失败，思考时间计入本轮
func TestWorkerCollectAndPause(t *testing.T) {
	w := NewWorker(WorkerConfig{Logger: logger.NewEmptyLogger(), Collector: newUnitCollector()}, nil)
	w.collect(&RequestResult{Success: true})
	assert.False(t, w.iterFailed)
	w.collect(&RequestResult{Success: false})
	assert.True(t, w.iterFailed)
	assert.Equal(t, uint64(2), w.collector.GetMetrics().TotalRequests)

	assert.True(t, w.pause(context.Background(), (&config.ThinkTimeConfig{Delay: 20 * time.Millisecond}).Normalize()))
	assert.GreaterOrEqual(t, w.iterThink, 20*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.False(t, w.pause(ctx, (&config.ThinkTimeConfig{Delay: time.Second}).Normalize()))
}

// TestWorkerCheckControlStateAndCloseScripts 控制状态判定；无脚本运行态时关闭安全
func TestWorkerCheckControlStateAndCloseScripts(t *testing.T) {
	w := &Worker{controller: &NoOpController{}}
	assert.False(t, w.checkControlState(context.Background()))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.True(t, w.checkControlState(ctx))
	w.controller = unitStoppedController{}
	assert.True(t, w.checkControlState(context.Background()))

	assert.NotPanics(t, w.closeScripts)
	assert.Empty(t, w.scriptSessions)
}
