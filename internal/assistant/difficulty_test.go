/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 09:22:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 09:26:00
 * @FilePath: \go-stress\assistant\difficulty_test.go
 * @Description: 难度识别：简单问答别乱放特效，硬活要能认出来
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAssessDifficultyEasy(t *testing.T) {
	assert.Equal(t, "easy", assessDifficulty("你好").Level)
	assert.Equal(t, "easy", assessDifficulty("你是谁").Level)
}

func TestAssessDifficultyHard(t *testing.T) {
	text := "帮我从 har 录制里导入一个多接口链路：1. 先登录拿 token 2. 再下单 3. 最后支付，" +
		"要参数化用户和商品，设置阶梯并发到 500，压 3 分钟，跑完把报告和上次对比做回归归因，" +
		"如果失败就排查日志并重跑，另外顺带看下仓库里断言配置怎么写"
	result := assessDifficulty(text)
	assert.Equal(t, "hard", result.Level)
	assert.GreaterOrEqual(t, result.Score, 6)
	assert.NotEmpty(t, result.Reasons)
}

func TestAssessDifficultyNormal(t *testing.T) {
	result := assessDifficulty("帮我写一个登录接口的压测配置，并发 50 跑 1 分钟")
	assert.Equal(t, "normal", result.Level)
	assert.GreaterOrEqual(t, result.Score, 2)
	assert.Less(t, result.Score, 6)
}
