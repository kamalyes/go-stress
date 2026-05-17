/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\config\output_test.go
 * @Description: -out 简写解析测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParseOutputURL 校验 broker、topic、明细策略与抽样比例
func TestParseOutputURL(t *testing.T) {
	cfg, err := ParseOutputURL("kafka://a:9092,b:9092/go-stress-events?detail=sample&sample=0.01&max_body=1024")
	require.NoError(t, err)

	assert.Equal(t, "kafka", cfg.Type)
	assert.Equal(t, []string{"a:9092", "b:9092"}, cfg.Brokers)
	assert.Equal(t, "go-stress-events", cfg.Topic)
	assert.Equal(t, "sample", cfg.Detail)
	assert.InDelta(t, 0.01, cfg.SampleRate, 0.0001)
	assert.Equal(t, 1024, cfg.MaxBodyBytes)
}

// TestParseOutputURLInvalid 缺 topic / 非法 scheme 必须报错
func TestParseOutputURLInvalid(t *testing.T) {
	_, err := ParseOutputURL("kafka://a:9092")
	require.Error(t, err)

	_, err = ParseOutputURL("http://a:9092/topic")
	require.Error(t, err)
}
