/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\core\requirement\review_test.go
 * @Description: 需求评审测试：六维评分、测试点与草稿生成、落盘与状态流转
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package requirement

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sampleRequirement = `需求：登录后查询订单列表
1. 用户 POST /api/login 提交账号密码，返回 token，状态码 200
2. 携带 token 调用 GET /api/orders 查询订单列表，返回订单数组与分页信息
3. 权限：未登录返回 401，越权查看他人订单返回 403
4. 性能：并发 100、QPS 500，p95 延迟小于 300ms，成功率 99.9%
5. 边界：空列表、超长备注、重复提交需要正确处理，依赖前置登录接口`

func TestAnalyzeScoresSixDimensions(t *testing.T) {
	review := Analyze("订单查询需求", sampleRequirement)
	require.NotNil(t, review)
	require.Len(t, review.Dimensions, 6)
	assert.Equal(t, "订单查询需求", review.Title)
	assert.Greater(t, review.TotalScore, 55)
	assert.NotEmpty(t, review.Grade)

	keys := map[string]bool{}
	for _, dim := range review.Dimensions {
		keys[dim.Key] = true
		assert.GreaterOrEqual(t, dim.Score, 0)
		assert.LessOrEqual(t, dim.Score, 100)
	}
	for _, want := range []string{DimClarity, DimTestability, DimBoundary, DimDependency, DimPerformance, DimSecurity} {
		assert.True(t, keys[want], "缺少维度 %s", want)
	}

	// 完整需求：可测性/边界/性能/安全都应达到及格以上
	scoreOf := func(key string) int {
		for _, dim := range review.Dimensions {
			if dim.Key == key {
				return dim.Score
			}
		}
		return 0
	}
	assert.GreaterOrEqual(t, scoreOf(DimTestability), 70)
	assert.GreaterOrEqual(t, scoreOf(DimBoundary), 50)
	assert.GreaterOrEqual(t, scoreOf(DimPerformance), 70)
	assert.GreaterOrEqual(t, scoreOf(DimSecurity), 60)
}

func TestAnalyzeSparseRequirementGivesSuggestions(t *testing.T) {
	review := Analyze("", "做一个登录功能")
	assert.NotEmpty(t, review.Title)
	for _, dim := range review.Dimensions {
		assert.Less(t, dim.Score, 70, dim.Key)
		assert.NotEmpty(t, dim.Suggestion, "低分维度应给出建议: %s", dim.Key)
	}
	assert.Less(t, review.TotalScore, 60)
	assert.Contains(t, []string{"A", "B", "C", "D"}, review.Grade)
}

func TestAnalyzeGeneratesTestPointsAndDrafts(t *testing.T) {
	review := Analyze("订单查询", sampleRequirement)
	require.NotEmpty(t, review.TestPoints)
	require.Equal(t, len(review.TestPoints), len(review.Drafts))
	types := map[string]bool{}
	for _, point := range review.TestPoints {
		types[point.Type] = true
		assert.NotEmpty(t, point.ID)
		assert.NotEmpty(t, point.Expected)
		assert.Contains(t, []string{"P0", "P1", "P2", "P3"}, point.Priority)
	}
	assert.True(t, types[PointPositive])
	assert.True(t, types[PointNegative])
	assert.True(t, types[PointBoundary])
	assert.True(t, types[PointPerformance])
	assert.True(t, types[PointSecurity])

	for _, draft := range review.Drafts {
		assert.NotEmpty(t, draft.Name)
		assert.NotEmpty(t, draft.TestType)
		assert.NotEmpty(t, draft.Suite)
		assert.NotEmpty(t, draft.Steps)
		assert.Equal(t, ReviewDraft, draft.ReviewStatus)
	}
	// 接口型需求应生成可运行的配置骨架
	foundConfig := false
	for _, draft := range review.Drafts {
		if draft.Config != "" {
			foundConfig = true
			assert.Contains(t, draft.Config, "/api/login")
		}
	}
	assert.True(t, foundConfig)
}

func TestValidReviewStatus(t *testing.T) {
	assert.True(t, ValidReviewStatus(ReviewDraft))
	assert.True(t, ValidReviewStatus(ReviewApproved))
	assert.False(t, ValidReviewStatus("unknown"))
}
