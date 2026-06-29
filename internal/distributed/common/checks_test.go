/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:50:00
 * @FilePath: \go-stress\internal\distributed\common\checks_test.go
 * @Description: 断言计数经节点窗口汇总、proto 往返、Master 合并后与逐条相加一致
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package common

import (
	"testing"

	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChecksAcrossWindows(t *testing.T) {
	window := func(pass, fail int) []*types.RequestResult {
		var out []*types.RequestResult
		for i := 0; i < pass+fail; i++ {
			out = append(out, &types.RequestResult{
				APIName: "pay", Success: i < pass,
				Verifications: []types.VerificationResult{
					{Type: "STATUS_CODE", Success: true},
					{Type: "JSONPATH", Field: "$.code", Operator: "eq", Success: i < pass},
				},
			})
		}
		return out
	}

	acc := map[string]*statistics.APIStat{}
	for _, w := range [][2]int{{9, 1}, {7, 3}, {10, 0}} {
		wire := APIStatsToProto(AggregateAPIStats(window(w[0], w[1]), 1))
		MergeAPIStats(acc, APIStatsFromProto(wire))
	}

	flat := FlattenAPIStats(acc)
	require.Len(t, flat, 1)
	checks := flat[0].Checks
	require.Len(t, checks, 2)
	assert.EqualValues(t, 30, checks[0].Pass)
	assert.EqualValues(t, 26, checks[1].Pass)
	assert.EqualValues(t, 4, checks[1].Fail)
	assert.InDelta(t, 86.67, checks[1].PassRate, 0.01)
	assert.Equal(t, "$.code", checks[1].Field)
}
