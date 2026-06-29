/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\output\influxdb\lineproto_test.go
 * @Description: 行协议编码测试：转义、空标签与各类点的字段
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package influxdb

import (
	"testing"

	"github.com/kamalyes/go-stress/pkg/output"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEncodeWindowLines 窗口编成一行总览加按状态码拆开的行；标签里的空格与逗号要转义
func TestEncodeWindowLines(t *testing.T) {
	lines := windowLines(record(output.TypeWindow, nil), output.WindowRecord{
		Total: 10, Success: 8, Failed: 2, QPS: 12.5, P50Ms: 1.5, P90Ms: 2, P95Ms: 3, P99Ms: 4.25,
		StatusCodes: map[int]int64{500: 2, 200: 8},
	})
	require.Len(t, lines, 3)
	assert.Equal(t,
		`go_stress_window,run_id=run\ 1,node=node-a,source=standalone total=10i,success=8i,failed=2i,error_rate=0.2,qps=12.5,p50_ms=1.5,p90_ms=2,p95_ms=3,p99_ms=4.25 1700000000123000000`,
		lines[0])
	assert.Equal(t, `go_stress_status,run_id=run\ 1,node=node-a,source=standalone,code=200 count=8i 1700000000123000000`, lines[1])
	assert.Equal(t, `go_stress_status,run_id=run\ 1,node=node-a,source=standalone,code=500 count=2i 1700000000123000000`, lines[2])
}

// TestEncodeRequestLine 明细：空标签不写，错误文本按字符串字段转义
func TestEncodeRequestLine(t *testing.T) {
	line := requestLine(record(output.TypeRequest, nil), output.DetailRecord{
		APIName: "login,v2", Method: "POST", StatusCode: 500, Success: false,
		DurationMs: 12.5, Size: 100, Error: `bad "token" \ x`,
	}, 1_700_000_000_500_000_000)
	assert.Equal(t,
		`go_stress_request,run_id=run\ 1,node=node-a,source=standalone,api=login\,v2,method=POST,status=500,success=false duration_ms=12.5,size=100,error="bad \"token\" \\ x" 1700000000500000000`,
		line)
}

// TestEncodeRunLine 结束事件才带 passed
func TestEncodeRunLine(t *testing.T) {
	started := runLine(record(output.TypeRunStarted, nil), output.RunRecord{Protocol: "http", Concurrency: 20})
	assert.Contains(t, started, ",event=started,protocol=http ")
	assert.NotContains(t, started, "passed=")
	finished := runLine(record(output.TypeRunFinished, nil), output.RunRecord{Total: 5, Passed: true})
	assert.Contains(t, finished, ",event=finished ")
	assert.Contains(t, finished, "passed=true")
}
