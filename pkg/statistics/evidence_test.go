/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\evidence_test.go
 * @Description: 证据链单测：复现命令拼装、敏感头脱敏、断言过滤与样本落证据
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"strings"
	"testing"

	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBuildCurl 拼装可执行命令并对敏感请求头脱敏
func TestBuildCurl(t *testing.T) {
	result := &types.RequestResult{
		Method: "post",
		URL:    "https://api.example.com/v1/orders",
		Query:  "dry=1",
		Headers: map[string]string{
			"Content-Type":  "application/json",
			"Authorization": "Bearer secret-token",
			"Cookie":        "sid=abc",
			"X-Trace":       "t-1",
		},
		Body: `{"name":"o'k"}`,
	}
	cmd := BuildCurl(result)
	assert.True(t, strings.HasPrefix(cmd, "curl -X POST "))
	assert.Contains(t, cmd, "https://api.example.com/v1/orders?dry=1")
	assert.Contains(t, cmd, "-H 'Content-Type: application/json'")
	assert.Contains(t, cmd, "-H 'Authorization: ***'")
	assert.Contains(t, cmd, "-H 'Cookie: ***'")
	assert.Contains(t, cmd, "-H 'X-Trace: t-1'")
	assert.NotContains(t, cmd, "secret-token")
	assert.NotContains(t, cmd, "sid=abc")
	assert.Contains(t, cmd, `--data-raw '{"name":"o'\''k"}'`)

	// 已有查询串时不重复拼接；缺方法默认 GET
	cmd = BuildCurl(&types.RequestResult{URL: "https://a.example.com/x?a=1", Query: "b=2"})
	assert.True(t, strings.HasPrefix(cmd, "curl -X GET "))
	assert.Contains(t, cmd, "https://a.example.com/x?a=1")
	assert.NotContains(t, cmd, "?a=1?b=2")

	assert.Equal(t, "", BuildCurl(nil))
	assert.Equal(t, "", BuildCurl(&types.RequestResult{Method: "GET"}))
}

// TestFailedVerifications 只返回未通过且未跳过的断言
func TestFailedVerifications(t *testing.T) {
	result := &types.RequestResult{Verifications: []types.VerificationResult{
		{Type: "STATUS_CODE", Success: true},
		{Type: "JSONPATH", Success: false, Message: "字段不匹配"},
		{Type: "CONTAINS", Skipped: true},
		{Type: "CONTAINS", Success: false, Message: "缺少关键字"},
	}}
	failed := FailedVerifications(result)
	require.Len(t, failed, 2)
	assert.Equal(t, "字段不匹配", failed[0].Message)
	assert.Equal(t, "缺少关键字", failed[1].Message)

	assert.Nil(t, FailedVerifications(nil))
	assert.Nil(t, FailedVerifications(&types.RequestResult{}))
}

// TestEvidenceSummary 摘要带出失败断言与错误信息
func TestEvidenceSummary(t *testing.T) {
	assert.Equal(t, "", EvidenceSummary(nil))

	withAssertion := EvidenceSummary(&types.RequestResult{
		Method: "GET", URL: "https://a.example.com", StatusCode: 200,
		Verifications: []types.VerificationResult{{Type: "JSONPATH", Success: false, Message: "id 不匹配"}},
	})
	assert.Contains(t, withAssertion, "GET https://a.example.com -> 200")
	assert.Contains(t, withAssertion, "1 项断言未通过")
	assert.Contains(t, withAssertion, "id 不匹配")

	plain := EvidenceSummary(&types.RequestResult{Method: "POST", URL: "https://a.example.com", StatusCode: 500, ErrorMsg: "boom"})
	assert.Contains(t, plain, "boom")
}

// TestFailureSamplesIncludeCurl 失败样本落证据：带复现命令且原始报文截断
func TestFailureSamplesIncludeCurl(t *testing.T) {
	samples := newFailureSamples(2)
	longBody := strings.Repeat("x", failureSampleBodyLimit+100)
	samples.record(&types.RequestResult{
		Method: "POST", URL: "https://api.example.com/pay", StatusCode: 500,
		Headers: map[string]string{"Authorization": "Bearer secret"},
		Body:    `{"amount":100}`, ResponseBody: longBody,
		ErrorMsg: "server error",
	})
	out := samples.snapshot()
	require.Len(t, out, 1)
	assert.Contains(t, out[0].Curl, "curl -X POST")
	assert.Contains(t, out[0].Curl, `--data-raw '{"amount":100}'`)
	assert.NotContains(t, out[0].Curl, "secret")
	assert.True(t, len(out[0].ResponseBody) > failureSampleBodyLimit)
	assert.True(t, strings.HasSuffix(out[0].ResponseBody, "..."))
}
