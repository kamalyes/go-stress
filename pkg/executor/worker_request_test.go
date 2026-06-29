/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\pkg\executor\worker_request_test.go
 * @Description: 测试 worker_request.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// allDetails 取收集器里的全部明细（最新在前）
func allDetails(c *statistics.Collector) []*RequestResult {
	return c.GetRequestDetails(0, 100, statistics.StatusFilterAll, "", "")
}

// TestRenderRequestVariablesAndTrace 渲染变量，注入 traceparent 与请求 ID 头
func TestRenderRequestVariablesAndTrace(t *testing.T) {
	w := NewWorker(WorkerConfig{Logger: logger.NewEmptyLogger(), InjectTraceHeader: true, RequestIDHeader: "X-Req"}, config.NewVariableResolver())
	w.depContext.extractedVars["login.token"] = "t-1"
	api := &APIConfig{
		Name: "me", Method: "POST", URL: "http://svc/u/{{.login.token}}",
		Body: `{"t":"{{.login.token}}"}`,
	}
	rendered, err := w.renderRequest(context.Background(), api, nil, "trace-x", "00-parent")
	require.NoError(t, err)
	assert.Equal(t, "http://svc/u/t-1", rendered.URL)
	assert.Equal(t, "http://svc/u/t-1", w.requestBuf.URL)
	assert.Equal(t, `{"t":"t-1"}`, w.requestBuf.Body)
	assert.Equal(t, "POST", w.requestBuf.Method)
	assert.Equal(t, "00-parent", w.requestBuf.Headers[HeaderTraceparent])
	assert.Equal(t, "trace-x", w.requestBuf.Headers["X-Req"])
	assert.Equal(t, "http://svc/u/{{.login.token}}", api.URL, "原始配置不被改写")

	plain := NewWorker(WorkerConfig{Logger: logger.NewEmptyLogger()}, config.NewVariableResolver())
	_, err = plain.renderRequest(context.Background(), &APIConfig{URL: "http://svc"}, nil, "t", "p")
	require.NoError(t, err)
	assert.NotContains(t, plain.requestBuf.Headers, HeaderTraceparent)
}

// TestExecuteRequestUnifiedOverHTTP 真实 HTTP：服务端收到渲染后的请求，结果带追踪 ID 与回捞头
func TestExecuteRequestUnifiedOverHTTP(t *testing.T) {
	var gotAuth, gotParent atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth.Store(r.Header.Get("Authorization"))
		gotParent.Store(r.Header.Get(HeaderTraceparent))
		w.Header().Set("X-Request-Id", "srv-42")
		fmt.Fprint(w, `{"id":"o-1"}`)
	}))
	defer srv.Close()

	httpHandler := func(ctx context.Context, req *Request) (*Response, error) {
		hr, err := http.NewRequestWithContext(ctx, req.Method, req.URL, strings.NewReader(req.Body))
		if err != nil {
			return nil, err
		}
		for k, v := range req.Headers {
			hr.Header.Set(k, v)
		}
		res, err := srv.Client().Do(hr)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		headers := map[string]string{}
		for k := range res.Header {
			headers[k] = res.Header.Get(k)
		}
		return &Response{StatusCode: res.StatusCode, Body: body, Headers: headers, RequestURL: req.URL, RequestMethod: req.Method}, nil
	}

	collector := newUnitCollector()
	w := NewWorker(WorkerConfig{
		ID: 2, Client: stubClient{}, Handler: httpHandler, Collector: collector,
		Logger: logger.NewEmptyLogger(), InjectTraceHeader: true,
	}, config.NewVariableResolver())
	w.depContext.extractedVars["token"] = "abc"
	api := &APIConfig{
		Name: "order", Method: http.MethodGet, URL: srv.URL + "/order",
		Headers:    map[string]string{"Authorization": "Bearer {{.token}}"},
		Extractors: []config.ExtractorConfig{{Name: "id", Type: "jsonpath", JSONPath: "$.id"}},
		Verify:     []config.VerifyConfig{{Type: config.VerifyTypeStatusCode, Expect: 200}},
	}
	w.executeRequestUnified(context.Background(), api, 11)

	assert.Equal(t, "Bearer abc", gotAuth.Load())
	parent, _ := gotParent.Load().(string)
	assert.True(t, strings.HasPrefix(parent, "00-"))

	details := allDetails(collector)
	require.Len(t, details, 1)
	r := details[0]
	assert.True(t, r.Success)
	assert.Equal(t, 200, r.StatusCode)
	assert.Equal(t, "order", r.APIName)
	assert.Equal(t, uint64(11), r.GroupID)
	assert.NotEmpty(t, r.TraceID)
	assert.Contains(t, parent, r.TraceID)
	assert.Equal(t, "srv-42", r.ServerTraceID)
	assert.Equal(t, map[string]string{"id": "o-1"}, r.ExtractedVars)
	assert.Equal(t, "o-1", w.Vars()["order.id"])
}

// TestExecuteRequestUnifiedFailureAccounting 传输错误计失败；轮次取消的在途请求不记；断言失败计失败
func TestExecuteRequestUnifiedFailureAccounting(t *testing.T) {
	api := &APIConfig{Name: "a", URL: "http://svc/a"}

	t.Run("传输错误", func(t *testing.T) {
		rec := &unitRecorder{reply: func(*Request) (*Response, error) { return nil, errors.New("connection reset") }}
		w, collector := newUnitWorker(t, nil, false, rec, nil)
		w.executeRequestUnified(context.Background(), api, 1)
		details := allDetails(collector)
		require.Len(t, details, 1)
		assert.False(t, details[0].Success)
		assert.Equal(t, "connection reset", details[0].ErrorMsg)
		assert.True(t, w.depContext.failedAPIs["a"])
		assert.True(t, w.iterFailed)
	})

	t.Run("轮次取消不记", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		rec := &unitRecorder{reply: func(*Request) (*Response, error) {
			cancel()
			return nil, context.Canceled
		}}
		w, collector := newUnitWorker(t, nil, false, rec, nil)
		w.executeRequestUnified(ctx, api, 1)
		assert.Len(t, rec.urls(), 1)
		assert.Zero(t, collector.GetMetrics().TotalRequests)
	})

	t.Run("ctx 已结束不发请求", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		rec := &unitRecorder{}
		w, collector := newUnitWorker(t, nil, false, rec, nil)
		w.executeRequestUnified(ctx, api, 1)
		assert.Empty(t, rec.urls())
		assert.Zero(t, collector.GetMetrics().TotalRequests)
	})

	t.Run("断言失败", func(t *testing.T) {
		rec := &unitRecorder{reply: func(*Request) (*Response, error) { return &Response{StatusCode: 500}, nil }}
		w, collector := newUnitWorker(t, nil, false, rec, nil)
		withVerify := &APIConfig{Name: "a", URL: "http://svc/a", Verify: []config.VerifyConfig{{Type: config.VerifyTypeStatusCode, Expect: 200}}}
		w.executeRequestUnified(context.Background(), withVerify, 1)
		details := allDetails(collector)
		require.Len(t, details, 1)
		assert.False(t, details[0].Success)
		assert.Equal(t, 500, details[0].StatusCode)
		assert.Contains(t, details[0].ErrorMsg, "HTTP 500")
	})
}

// TestExecuteRequestUnifiedSkipsOnFailedDependency 上游失败时记一条跳过，不发请求
func TestExecuteRequestUnifiedSkipsOnFailedDependency(t *testing.T) {
	rec := &unitRecorder{}
	apis := []config.APIConfig{
		{Name: "login", URL: "http://svc/login"},
		{
			Name: "me", URL: "http://svc/me/{{.uid}}", Method: "PUT", DependsOn: []string{"login"},
			Headers: map[string]string{"X-U": "{{.uid}}"}, Body: "b={{.uid}}",
			Verify: []config.VerifyConfig{{Type: config.VerifyTypeStatusCode, Expect: 200}},
		},
	}
	w, collector := newUnitWorker(t, apis, true, rec, nil)
	w.depContext.extractedVars["uid"] = "7"
	w.markAPIFailedLocal("login")
	w.executeRequestByName(context.Background(), "me", w.apiSelector.GetDependencyResolver(), 3)

	assert.Empty(t, rec.urls())
	details := allDetails(collector)
	require.Len(t, details, 1)
	r := details[0]
	assert.True(t, r.Skipped)
	assert.False(t, r.Success)
	assert.Equal(t, "依赖的API失败: login", r.SkipReason)
	assert.Equal(t, "依赖的API失败: login", r.ErrorMsg)
	assert.Equal(t, "http://svc/me/7", r.URL)
	assert.Equal(t, "PUT", r.Method)
	assert.Equal(t, "7", r.Headers["X-U"])
	assert.Equal(t, "b=7", r.Body)
	assert.Equal(t, uint64(3), r.GroupID)
	require.Len(t, r.Verifications, 1)
	assert.True(t, r.Verifications[0].Skipped)
	assert.True(t, w.iterFailed)
}

// TestNewFailedResultAndProcessorFailure 未发出的请求带接口信息与计划验证；处理器失败标记接口失败
func TestNewFailedResultAndProcessorFailure(t *testing.T) {
	w := NewWorker(WorkerConfig{Logger: logger.NewEmptyLogger(), Collector: newUnitCollector()}, nil)
	api := &APIConfig{Name: "q", URL: "http://svc/q", Method: "GET", Verify: []config.VerifyConfig{{Type: config.VerifyTypeContains, Expect: "x"}}}
	r := w.newFailedResult(api, 5)
	assert.False(t, r.Success)
	assert.Equal(t, uint64(5), r.GroupID)
	assert.Equal(t, "q", r.APIName)
	assert.Equal(t, "http://svc/q", r.URL)
	assert.Equal(t, "GET", r.Method)
	assert.False(t, r.Timestamp.IsZero())
	assert.Len(t, r.Verifications, 1)

	w.recordProcessorFailure(api, 6, errors.New("db down"))
	assert.True(t, w.depContext.failedAPIs["q"])
	details := allDetails(w.collector)
	require.Len(t, details, 1)
	assert.Equal(t, "db down", details[0].ErrorMsg)
	assert.False(t, details[0].Skipped)
	assert.Equal(t, uint64(6), details[0].GroupID)
}

// TestShouldRefreshToken 配置、状态码、是否续期链自身与重放额度缺一不可
func TestShouldRefreshToken(t *testing.T) {
	token := &config.TokenConfig{APIs: []string{"login"}, MaxRefresh: 2}
	resp401 := &Response{StatusCode: 401}
	tests := []struct {
		name       string
		token      *config.TokenConfig
		refreshing bool
		api        string
		resp       *Response
		attempt    int
		want       bool
	}{
		{"命中", token, false, "me", resp401, 0, true},
		{"第二次仍有额度", token, false, "me", resp401, 1, true},
		{"额度用尽", token, false, "me", resp401, 2, false},
		{"未配置", nil, false, "me", resp401, 0, false},
		{"无响应", token, false, "me", nil, 0, false},
		{"非触发码", token, false, "me", &Response{StatusCode: 403}, 0, false},
		{"续期链自身", token, false, "login", resp401, 0, false},
		{"续期中", token, true, "me", resp401, 0, false},
		{"自定义触发码", &config.TokenConfig{APIs: []string{"login"}, TriggerStatus: []int{419}}, false, "me", &Response{StatusCode: 419}, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := &Worker{token: tt.token, tokenRefreshing: tt.refreshing}
			assert.Equal(t, tt.want, w.shouldRefreshToken(tt.api, tt.resp, tt.attempt))
		})
	}
}

// tokenUnitAPIs 登录取令牌 → 带令牌访问
func tokenUnitAPIs() []config.APIConfig {
	return []config.APIConfig{
		{Name: "login", URL: "http://svc/login", Extractors: []config.ExtractorConfig{{Name: "token", Type: "jsonpath", JSONPath: "$.token"}}},
		{Name: "me", URL: "http://svc/me", DependsOn: []string{"login"}, Headers: map[string]string{"Authorization": "Bearer {{.login.token}}"}},
	}
}

// TestRefreshTokenChainReplay 401 时重跑登录链、广播新令牌并重放成功
func TestRefreshTokenChainReplay(t *testing.T) {
	var logins atomic.Int64
	rec := &unitRecorder{reply: func(req *Request) (*Response, error) {
		if strings.HasSuffix(req.URL, "/login") {
			return &Response{StatusCode: 200, Body: []byte(fmt.Sprintf(`{"token":"t%d"}`, logins.Add(1)))}, nil
		}
		if req.Headers["Authorization"] == "Bearer t1" {
			return &Response{StatusCode: 401}, nil
		}
		return &Response{StatusCode: 200}, nil
	}}
	shared := NewSharedVars(nil)
	w, collector := newUnitWorker(t, tokenUnitAPIs(), true, rec, func(c *WorkerConfig) {
		c.Token = &config.TokenConfig{APIs: []string{"login"}}
		c.Shared = shared
	})
	resolver := w.apiSelector.GetDependencyResolver()
	w.executeRequestByName(context.Background(), "login", resolver, 1)
	w.executeRequestByName(context.Background(), "me", resolver, 1)

	assert.Equal(t, []string{"http://svc/login", "http://svc/me", "http://svc/login", "http://svc/me"}, rec.urls())
	assert.Equal(t, "Bearer t2", rec.calls[3].Headers["Authorization"])
	assert.Equal(t, uint64(1), collector.TokenRefreshes())
	assert.Equal(t, "t2", shared.Snapshot()["login.token"])
	m := collector.GetMetrics()
	assert.Equal(t, uint64(3), m.TotalRequests, "被重放的 401 不单独记一条")
	assert.Equal(t, uint64(3), m.SuccessRequests)
	assert.True(t, w.tokenRefreshed)
	assert.False(t, w.tokenRefreshing)
}

// TestRefreshTokenChainFailures 无依赖链时不续期；续期链失败时不提交共享表
func TestRefreshTokenChainFailures(t *testing.T) {
	plain, collector := newUnitWorker(t, []config.APIConfig{{Name: "me", URL: "http://svc/me"}}, false, &unitRecorder{}, func(c *WorkerConfig) {
		c.Token = &config.TokenConfig{APIs: []string{"login"}}
	})
	plain.refreshTokenChain(context.Background(), "me", 401, 0, 1)
	assert.Zero(t, collector.TokenRefreshes())

	rec := &unitRecorder{reply: func(req *Request) (*Response, error) {
		if strings.HasSuffix(req.URL, "/login") {
			return nil, errors.New("auth down")
		}
		return &Response{StatusCode: 401}, nil
	}}
	shared := NewSharedVars(nil)
	w, collector := newUnitWorker(t, tokenUnitAPIs(), true, rec, func(c *WorkerConfig) {
		c.Token = &config.TokenConfig{APIs: []string{"login"}}
		c.Shared = shared
	})
	w.executeRequestByName(context.Background(), "me", w.apiSelector.GetDependencyResolver(), 1)
	// me(401) → 续期链 login 失败 → 重放 me 仍 401，额度用尽后照常记录（未配断言不算失败）
	assert.Equal(t, []string{"http://svc/me", "http://svc/login", "http://svc/me"}, rec.urls())
	assert.Equal(t, uint64(1), collector.TokenRefreshes(), "跑过链就计一次")
	assert.NotContains(t, shared.Snapshot(), "login.token")
	assert.True(t, w.depContext.failedAPIs["login"])
	m := collector.GetMetrics()
	assert.Equal(t, uint64(2), m.TotalRequests)
	assert.Equal(t, uint64(1), m.FailedRequests, "只有续期链 login 失败")
	assert.Equal(t, map[int]uint64{401: 1}, collector.GetStatusCodes())
}
