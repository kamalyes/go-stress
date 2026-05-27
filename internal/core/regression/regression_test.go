/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\core\regression\regression_test.go
 * @Description: 证据回归库测试：证据分级、规格生成去重、重放通过与失败、存储生命周期
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package regression

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClassifyEvidenceAndFromReport(t *testing.T) {
	report := &statistics.Report{
		TotalRequests:  10,
		FailedRequests: 2,
		Errors:         map[string]uint64{"502": 2},
		FailureSamples: []*types.RequestResult{
			{Method: "POST", URL: "https://api.example.com/orders", Query: "a=1", Headers: map[string]string{"X-A": "1"}, Body: `{"x":1}`, StatusCode: 500, ErrorMsg: "期望 200 实际 500"},
			{Method: "POST", URL: "https://api.example.com/orders", Query: "a=1", ErrorMsg: "期望 200 实际 500"},
			{Method: "GET", URL: "", ErrorMsg: "无地址样本"},
		},
	}
	levels := ClassifyEvidence(report)
	assert.Equal(t, 1, levels.L1)
	assert.Equal(t, 1, levels.L2)
	assert.Equal(t, 3, levels.L3)
	assert.Equal(t, 2, levels.L4)

	specs := FromReport(report, "run-1")
	require.Len(t, specs, 1, "同请求同错误应去重")
	spec := specs[0]
	assert.Equal(t, LevelL4, spec.EvidenceLevel)
	assert.Equal(t, "POST", spec.Method)
	assert.Equal(t, "https://api.example.com/orders?a=1", spec.URL)
	assert.Equal(t, 200, spec.ExpectedStatus)
	assert.Equal(t, "run-1", spec.SourceRunID)
	assert.Equal(t, `{"x":1}`, spec.Body)
	assert.Equal(t, "1", spec.Headers["X-A"])
	assert.True(t, len(spec.ID) > 4)

	assert.Nil(t, FromReport(nil, "x"))
	assert.Equal(t, model.EvidenceLevels{}, ClassifyEvidence(nil))
}

func TestReplayPassAndFail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		if r.Header.Get("X-Token") != "ok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	passSpec := model.RegressionSpec{ID: "reg_pass", Method: "GET", URL: server.URL + "/ok", Headers: map[string]string{"X-Token": "ok"}, ExpectedStatus: 200}
	result := Replay(context.Background(), passSpec, 3*time.Second)
	assert.True(t, result.Passed)
	assert.Equal(t, 200, result.StatusCode)
	assert.Equal(t, "ok", result.BodySnippet)

	failSpec := model.RegressionSpec{ID: "reg_fail", Method: "GET", URL: server.URL + "/fail", ExpectedStatus: 200}
	result = Replay(context.Background(), failSpec, 3*time.Second)
	assert.False(t, result.Passed)
	assert.Equal(t, 500, result.StatusCode)
	assert.Empty(t, result.Error)

	authSpec := model.RegressionSpec{ID: "reg_auth", Method: "GET", URL: server.URL + "/ok", ExpectedStatus: 200}
	result = Replay(context.Background(), authSpec, 3*time.Second)
	assert.False(t, result.Passed)
	assert.Equal(t, 401, result.StatusCode)

	// 非法方法或地址
	bad := Replay(context.Background(), model.RegressionSpec{ID: "bad", Method: "GET", URL: "://bad"}, time.Second)
	assert.False(t, bad.Passed)
	assert.NotEmpty(t, bad.Error)

	// 超时
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
	}))
	defer slow.Close()
	timed := Replay(context.Background(), model.RegressionSpec{ID: "slow", Method: "GET", URL: slow.URL, ExpectedStatus: 200}, 20*time.Millisecond)
	assert.False(t, timed.Passed)
	assert.Contains(t, timed.Error, "请求失败")
}
