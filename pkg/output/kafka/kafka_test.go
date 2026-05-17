/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\output\kafka\kafka_test.go
 * @Description: Kafka 适配器明细策略测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package kafka

import (
	"testing"

	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
)

// TestShouldDetail 校验四种明细策略
func TestShouldDetail(t *testing.T) {
	success := &statistics.RequestResult{Success: true}
	failed := &statistics.RequestResult{Success: false}
	skipped := &statistics.RequestResult{Success: false, Skipped: true}

	assert.False(t, (&Sink{detail: "none"}).ShouldDetail(failed))
	assert.True(t, (&Sink{detail: "all"}).ShouldDetail(success))

	failedOnly := &Sink{detail: "failed"}
	assert.False(t, failedOnly.ShouldDetail(success))
	assert.True(t, failedOnly.ShouldDetail(failed))
	assert.True(t, failedOnly.ShouldDetail(skipped))

	noneSample := &Sink{detail: "sample", sample: 0}
	assert.False(t, noneSample.ShouldDetail(success))
	allSample := &Sink{detail: "sample", sample: 1}
	assert.True(t, allSample.ShouldDetail(success))
}
