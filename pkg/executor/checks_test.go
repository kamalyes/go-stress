/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 18:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 18:50:00
 * @FilePath: \go-stress\pkg\executor\checks_test.go
 * @Description: 断言通过率：每条规则各自计数，同一接口上的两条 JSONPATH 规则分开成行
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

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChecksPassRatePerRule(t *testing.T) {
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 每 4 次有 1 次 code 不为 0：状态码断言全过，code 断言 75% 通过
		code := 0
		if n.Add(1)%4 == 0 {
			code = 1
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"code":%d,"data":{"id":"x"}}`, code)
	}))
	t.Cleanup(srv.Close)

	report := runWithAPIs(t, []config.APIConfig{{
		Name: "api", URL: srv.URL, Method: http.MethodGet,
		Verify: []config.VerifyConfig{
			{Type: config.VerifyTypeStatusCode, Expect: 200},
			{Type: config.VerifyTypeJSONPath, JSONPath: "$.code", Operator: "eq", Expect: 0, ContinueOnFailure: true},
			{Type: config.VerifyTypeJSONPath, JSONPath: "$.data.id", Operator: "eq", Expect: "x", Description: "返回 id"},
		},
	}}, 8).result.Report

	require.Len(t, report.APIStats, 1)
	checks := report.APIStats[0].Checks
	require.Len(t, checks, 3, "三条规则各占一行")

	assert.EqualValues(t, 8, checks[0].Pass)
	assert.Zero(t, checks[0].Fail)

	assert.Equal(t, "$.code", checks[1].Field)
	assert.Equal(t, "eq", checks[1].Operator)
	assert.EqualValues(t, 6, checks[1].Pass)
	assert.EqualValues(t, 2, checks[1].Fail)
	assert.InDelta(t, 75, checks[1].PassRate, 0.01)

	assert.Equal(t, "返回 id", statistics.CheckLabel(checks[2].CheckKey))
	assert.EqualValues(t, 8, checks[2].Pass+checks[2].Fail)

	sum, failed := statistics.SummarizeChecks(report.APIStats)
	require.NotNil(t, sum)
	assert.Equal(t, 3, sum.Rules)
	assert.EqualValues(t, 24, sum.Total)
	require.NotEmpty(t, failed)
	assert.Equal(t, "$.code", failed[0].Field)
}
