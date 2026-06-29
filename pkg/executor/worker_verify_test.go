/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\pkg\executor\worker_verify_test.go
 * @Description: 测试 worker_verify.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"errors"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// verifyChainAPIs 三级依赖链：login -> order -> pay（pay 同时依赖 login）
func verifyChainAPIs() []config.APIConfig {
	return []config.APIConfig{
		{Name: "login", URL: "http://svc/login"},
		{Name: "order", URL: "http://svc/order", DependsOn: []string{"login"}},
		{Name: "pay", URL: "http://svc/pay", DependsOn: []string{"order", "login"}},
	}
}

// TestAllContinueOnFailure 全部规则都允许失败才为真
func TestAllContinueOnFailure(t *testing.T) {
	tests := []struct {
		name  string
		rules []VerifyConfig
		want  bool
	}{
		{"空", nil, true},
		{"全部允许", []VerifyConfig{{ContinueOnFailure: true}, {ContinueOnFailure: true}}, true},
		{"有一条不允许", []VerifyConfig{{ContinueOnFailure: true}, {}}, false},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, allContinueOnFailure(tt.rules), tt.name)
	}
}

// TestHandleVerificationAndErrors 传输错误与断言失败都返回错误；continue_on_failure 只决定是否阻断依赖
func TestHandleVerificationAndErrors(t *testing.T) {
	statusRule := VerifyConfig{Type: config.VerifyTypeStatusCode, Expect: 200}
	tests := []struct {
		name       string
		api        APIConfig
		resp       *Response
		err        error
		wantErr    string
		wantMarked bool
	}{
		{"传输错误", APIConfig{Name: "a"}, nil, errors.New("eof"), "eof", true},
		{"无规则", APIConfig{Name: "a"}, &Response{StatusCode: 500}, nil, "", false},
		{"无响应", APIConfig{Name: "a", Verify: []VerifyConfig{statusRule}}, nil, nil, "", false},
		{"断言通过", APIConfig{Name: "a", Verify: []VerifyConfig{statusRule}}, &Response{StatusCode: 200}, nil, "", false},
		{"断言失败阻断", APIConfig{Name: "a", Verify: []VerifyConfig{statusRule}}, &Response{StatusCode: 503}, nil,
			"验证失败: STATUS_CODE（HTTP 503，共 1/1 条未通过）", true},
		{"断言失败不阻断", APIConfig{Name: "a", Verify: []VerifyConfig{{Type: config.VerifyTypeStatusCode, Expect: 200, ContinueOnFailure: true}}},
			&Response{StatusCode: 503}, nil, "验证失败: STATUS_CODE（HTTP 503，共 1/1 条未通过）", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := NewWorker(WorkerConfig{Logger: logger.NewEmptyLogger()}, nil)
			err := w.handleVerificationAndErrors(&tt.api, tt.resp, tt.err)
			if tt.wantErr == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, tt.wantErr)
			}
			assert.Equal(t, tt.wantMarked, w.depContext.failedAPIs["a"])
		})
	}
}

// TestExecuteVerificationsRunsAllRules 首条失败后其余规则照常执行并打标签
func TestExecuteVerificationsRunsAllRules(t *testing.T) {
	w := NewWorker(WorkerConfig{Logger: logger.NewEmptyLogger()}, config.NewVariableResolver())
	w.depContext.extractedVars["login.uid"] = "u-1"
	api := &APIConfig{Name: "me", Verify: []VerifyConfig{
		{Type: config.VerifyTypeContains, Expect: "missing", Description: "含关键字"},
		{Type: config.VerifyTypeJSONPath, JSONPath: "$.uid", Expect: "{{.login.uid}}", Operator: "eq"},
	}}
	resp := &Response{StatusCode: 200, Body: []byte(`{"uid":"u-1"}`)}
	err := w.executeVerifications(api, resp)
	assert.EqualError(t, err, "验证失败: CONTAINS（共 1/2 条未通过）")
	require.Len(t, resp.Verifications, 2)
	assert.Equal(t, "含关键字", resp.Verifications[0].Description)
	assert.True(t, resp.Verifications[1].Success, "期望值里的依赖变量先替换")
	assert.Equal(t, "$.uid", resp.Verifications[1].Field)
	assert.Equal(t, "eq", resp.Verifications[1].Operator)

	resp2 := &Response{StatusCode: 200, Body: []byte(`{"uid":"u-1"}`)}
	assert.NoError(t, w.executeVerifications(&APIConfig{Verify: api.Verify[1:]}, resp2))
}

// TestLabelVerifications 只补空字段，已有字段不覆盖
func TestLabelVerifications(t *testing.T) {
	results := []VerificationResult{{}, {Field: "own", Operator: "ne", Description: "d0"}}
	labelVerifications(results, &VerifyConfig{JSONPath: "$.a", Operator: "eq", Description: "desc"})
	assert.Equal(t, "$.a", results[0].Field)
	assert.Equal(t, "eq", results[0].Operator)
	assert.Equal(t, "desc", results[0].Description)
	assert.Equal(t, "own", results[1].Field)
	assert.Equal(t, "ne", results[1].Operator)
	assert.Equal(t, "d0", results[1].Description)
}

// TestReplaceVars 替换已知占位符，未知占位符保留
func TestReplaceVars(t *testing.T) {
	vars := map[string]string{"a.b": "1", "c": "x"}
	assert.Equal(t, "1-x-{{.d}}", replaceVars("{{.a.b}}-{{.c}}-{{.d}}", vars))
	assert.Equal(t, "plain", replaceVars("plain", nil))
}

// TestResolveTemplateValueOrder 依赖变量先于模板引擎替换，非字符串原样返回
func TestResolveTemplateValueOrder(t *testing.T) {
	w := &Worker{depContext: NewWorkerDependencyContext(), varResolver: config.NewVariableResolver()}
	w.depContext.extractedVars["create.session_id"] = "s-9"
	assert.Equal(t, "s-9", w.resolveTemplateValue("{{.create.session_id}}"))
	assert.Equal(t, "no-template", w.resolveTemplateValue("no-template"))
	assert.Equal(t, 3.5, w.resolveTemplateValue(3.5))
	assert.Nil(t, w.resolveTemplateValue(nil))

	noResolver := &Worker{depContext: NewWorkerDependencyContext()}
	assert.Equal(t, "{{.x}}", noResolver.resolveTemplateValue("{{.x}}"))
}

// TestWorkerDependencyQueries 依赖列表、跳过判定与失败依赖列表
func TestWorkerDependencyQueries(t *testing.T) {
	rec := &unitRecorder{}
	w, _ := newUnitWorker(t, verifyChainAPIs(), true, rec, nil)
	assert.Equal(t, []string{"order", "login"}, w.dependenciesOf("pay"))
	assert.Nil(t, w.dependenciesOf("login"))
	assert.Nil(t, w.dependenciesOf("ghost"))

	assert.False(t, w.shouldSkipAPI("pay"))
	w.markAPIFailedLocal("login")
	assert.True(t, w.shouldSkipAPI("order"))
	assert.True(t, w.shouldSkipAPI("pay"))
	assert.Equal(t, []string{"login"}, w.getFailedDependencies("pay"))
	w.markAPIFailedLocal("order")
	assert.Equal(t, []string{"order", "login"}, w.getFailedDependencies("pay"))
	assert.Nil(t, w.getFailedDependencies("login"))

	// 非依赖链模式一律不跳过
	plain, _ := newUnitWorker(t, verifyChainAPIs(), false, &unitRecorder{}, nil)
	plain.markAPIFailedLocal("login")
	assert.Nil(t, plain.dependenciesOf("pay"))
	assert.False(t, plain.shouldSkipAPI("pay"))
	assert.Nil(t, (&Worker{}).dependenciesOf("pay"))
}

// TestBuildPlannedVerifications 每条规则一条未执行记录
func TestBuildPlannedVerifications(t *testing.T) {
	w := &Worker{}
	assert.Nil(t, w.buildPlannedVerifications(&APIConfig{}))
	got := w.buildPlannedVerifications(&APIConfig{Verify: []VerifyConfig{
		{Type: config.VerifyTypeStatusCode, Expect: 200},
		{Type: config.VerifyTypeContains, Expect: "ok"},
	}})
	require.Len(t, got, 2)
	for _, v := range got {
		assert.False(t, v.Success)
		assert.True(t, v.Skipped)
		assert.Equal(t, "未执行（请求被跳过）", v.Message)
		assert.Equal(t, "-", v.Actual)
	}
	assert.Equal(t, "200", got[0].Expect)
	assert.Equal(t, "ok", got[1].Expect)
	assert.Equal(t, config.VerifyTypeContains, got[1].Type)
}

// TestExtractAndStoreVarsLocal 提取结果按 api.var 存入变量表，失败用默认值，管理器按名缓存
func TestExtractAndStoreVarsLocal(t *testing.T) {
	w := NewWorker(WorkerConfig{Logger: logger.NewEmptyLogger()}, nil)
	api := &APIConfig{Name: "login", Extractors: []config.ExtractorConfig{
		{Name: "token", Type: "jsonpath", JSONPath: "$.token"},
		{Name: "role", Type: "jsonpath", JSONPath: "$.role", Default: "guest"},
	}}
	got := w.extractAndStoreVarsLocal(api, &Request{}, &Response{Body: []byte(`{"token":"t-1"}`)})
	assert.Equal(t, map[string]string{"token": "t-1", "role": "guest"}, got)
	assert.Equal(t, "t-1", w.Vars()["login.token"])
	assert.Equal(t, "guest", w.Vars()["login.role"])
	assert.True(t, w.extractLogged)

	first, err := w.extractorManagerFor(api)
	require.NoError(t, err)
	second, err := w.extractorManagerFor(api)
	require.NoError(t, err)
	assert.Same(t, first, second)

	bad := &APIConfig{Name: "bad", Extractors: []config.ExtractorConfig{{Name: "x", Type: "regex", Regex: "("}}}
	assert.Nil(t, w.extractAndStoreVarsLocal(bad, &Request{}, &Response{Body: []byte("x")}))
	assert.NotContains(t, w.extractorCache, "bad")
}

// TestExecuteRequestEntrypoints 缺选择器、选择器为空、按名执行的各分支
func TestExecuteRequestEntrypoints(t *testing.T) {
	w := NewWorker(WorkerConfig{Logger: logger.NewEmptyLogger()}, nil)
	assert.NotPanics(t, func() { w.executeRequest(context.Background()) })

	empty, _ := newUnitWorker(t, nil, false, &unitRecorder{}, nil)
	assert.NotPanics(t, func() { empty.executeRequest(context.Background()) })

	rec := &unitRecorder{}
	dep, collector := newUnitWorker(t, verifyChainAPIs(), true, rec, nil)
	resolver := dep.apiSelector.GetDependencyResolver()
	dep.executeRequestByName(context.Background(), "order", nil, 7)
	dep.executeRequestByName(context.Background(), "ghost", resolver, 7)
	assert.Empty(t, rec.urls())
	dep.executeRequestByName(context.Background(), "order", resolver, 7)
	assert.Equal(t, []string{"http://svc/order"}, rec.urls())
	details := collector.GetRequestDetails(0, 10, 0, "", "")
	require.Len(t, details, 1)
	assert.Equal(t, uint64(7), details[0].GroupID)
	assert.Equal(t, "order", details[0].APIName)

	single, _ := newUnitWorker(t, []config.APIConfig{{Name: "ping", URL: "http://svc/ping"}}, false, rec, nil)
	single.executeRequest(context.Background())
	assert.Equal(t, "http://svc/ping", rec.urls()[1])
}
