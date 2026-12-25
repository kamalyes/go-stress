/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 18:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 18:50:00
 * @FilePath: \go-stress\pkg\statistics\checks_test.go
 * @Description: 断言计数：跳过不计、按身份合并、条数上限、汇总排序
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"fmt"
	"sync"
	"testing"

	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckCounterConcurrent(t *testing.T) {
	var c checkCounter
	ok := types.VerificationResult{Type: "STATUS_CODE", Success: true}
	bad := types.VerificationResult{Type: "JSONPATH", Field: "$.code", Success: false}
	skip := types.VerificationResult{Type: "JSONPATH", Field: "$.code", Skipped: true}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 1000; j++ {
				c.record([]types.VerificationResult{ok, bad, skip})
			}
		}()
	}
	wg.Wait()

	stats := c.stats()
	require.Len(t, stats, 2)
	assert.EqualValues(t, 8000, stats[0].Pass)
	assert.EqualValues(t, 8000, stats[1].Fail, "跳过的断言不计入")
	assert.InDelta(t, 0, stats[1].PassRate, 0.001)
}

func TestCheckCounterLimit(t *testing.T) {
	var c checkCounter
	for i := 0; i < MaxChecksPerAPI+10; i++ {
		c.record([]types.VerificationResult{{Type: "CONTAINS", Field: fmt.Sprint(i), Success: true}})
	}
	assert.Len(t, c.stats(), MaxChecksPerAPI)
}

func TestMergeAndSummarizeChecks(t *testing.T) {
	a := CountChecks(nil, []types.VerificationResult{
		{Type: "STATUS_CODE", Success: true},
		{Type: "JSONPATH", Field: "$.code", Success: false},
	})
	b := CountChecks(nil, []types.VerificationResult{
		{Type: "JSONPATH", Field: "$.code", Success: true},
		{Type: "JSONPATH", Field: "$.code", Success: false},
	})
	merged := MergeChecks(append([]CheckStat(nil), a...), b)
	require.Len(t, merged, 2)
	assert.EqualValues(t, 1, merged[1].Pass)
	assert.EqualValues(t, 2, merged[1].Fail)
	assert.InDelta(t, 33.33, merged[1].PassRate, 0.01)

	sum, failed := SummarizeChecks([]APIStat{
		{Name: "a", Checks: merged},
		{Name: "b", Checks: []CheckStat{{CheckKey: CheckKey{Type: "CONTAINS"}, Pass: 1, Fail: 5}}},
		{Name: "c"},
	})
	require.NotNil(t, sum)
	assert.Equal(t, 3, sum.Rules)
	assert.EqualValues(t, 10, sum.Total)
	assert.EqualValues(t, 7, sum.Fail)
	require.Len(t, failed, 2)
	assert.Equal(t, "b", failed[0].API, "失败次数多的排前面")

	none, _ := SummarizeChecks([]APIStat{{Name: "x"}})
	assert.Nil(t, none)
	assert.Equal(t, "JSONPATH $.code eq", CheckLabel(CheckKey{Type: "JSONPATH", Field: "$.code", Operator: "eq"}))
}
