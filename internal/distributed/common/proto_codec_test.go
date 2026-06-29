/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-03-12 18:12:05
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-03-12 18:31:50
 * @FilePath: \go-stress\internal\distributed\common\proto_codec_test.go
 * @Description: 测试 proto_codec.go
 *
 * Copyright (c) 2026 by kamalyes 501893067@qq.com, All Rights Reserved.
 */
package common

import (
	"testing"

	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStatusCodesFromProtoDropsGarbage 状态码键不是数字说明上游已坏，直接丢
func TestStatusCodesFromProtoDropsGarbage(t *testing.T) {
	got := statusCodesFromProto(map[string]int64{"200": 3, "abc": 9})
	assert.Equal(t, map[int]uint64{200: 3}, got, `"abc" 不该变成 0 这一桶`)
}

// TestVerificationsProtoRoundTrip 验证明细过线路不能丢 expect/actual
//
// Master 的下钻靠这两项给出「期望 200，实际 404」这种一眼能懂的原因
func TestVerificationsProtoRoundTrip(t *testing.T) {
	in := []types.VerificationResult{{
		Type:     types.VerifyTypeStatusCode,
		Success:  false,
		Message:  "number comparison failed: actual 404, operator eq, expected 200",
		Expect:   "200",
		Actual:   "404",
		Operator: "eq",
	}}

	out := VerificationsFromProto(VerificationsToProto(in))
	require.Len(t, out, 1)
	assert.Equal(t, in[0], out[0])

	assert.Nil(t, VerificationsToProto(nil))
	assert.Nil(t, VerificationsFromProto(nil))
}
