/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\output\output_test.go
 * @Description: 输出适配器注册表与消息转换测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package output

import (
	"context"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeSink 记录收到的消息，用于验证注册表与 Fanout
type fakeSink struct {
	name     string
	records  []Record
	closed   bool
	detail   bool
	produced int64
}

func (f *fakeSink) Name() string { return f.name }
func (f *fakeSink) Emit(_ context.Context, rec Record) error {
	f.records = append(f.records, rec)
	f.produced++
	return nil
}
func (f *fakeSink) ShouldDetail(*statistics.RequestResult) bool { return f.detail }
func (f *fakeSink) Close(context.Context) error                 { f.closed = true; return nil }
func (f *fakeSink) Stats() Stats                                { return Stats{Produced: f.produced} }

// TestRegistryOpenAndFanout 校验注册、打开与多适配器广播
func TestRegistryOpenAndFanout(t *testing.T) {
	first := &fakeSink{name: "fake-a", detail: true}
	second := &fakeSink{name: "fake-b", detail: false}
	Register("fake-a", func(config.OutputConfig, logger.ILogger) (Sink, error) { return first, nil })
	Register("fake-b", func(config.OutputConfig, logger.ILogger) (Sink, error) { return second, nil })
	require.Contains(t, Registered(), "fake-a")

	sink, err := Open([]config.OutputConfig{
		{Type: "fake-a"},
		{Type: "fake-b"},
	}, logger.New())
	require.NoError(t, err)
	require.NotNil(t, sink)

	assert.Equal(t, "fake-a+fake-b", sink.Name())
	assert.True(t, sink.ShouldDetail(&statistics.RequestResult{}))

	require.NoError(t, EmitWindow(context.Background(), sink, "run-1", "node", "standalone", WindowRecord{Total: 1}))
	assert.Len(t, first.records, 1)
	assert.Len(t, second.records, 1)

	require.NoError(t, sink.Close(context.Background()))
	assert.True(t, first.closed)
	assert.True(t, second.closed)
}

// TestOpenUnknownAdapter 未注册的适配器必须报错，不能静默丢结果
func TestOpenUnknownAdapter(t *testing.T) {
	_, err := Open([]config.OutputConfig{{Type: "not-exists"}}, logger.New())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "未注册")
}

// TestWindowFromReport 校验毫秒换算与状态码转换
func TestWindowFromReport(t *testing.T) {
	report := &statistics.Report{
		TotalRequests:   10,
		SuccessRequests: 9,
		FailedRequests:  1,
		QPS:             100,
		P95Latency:      120 * time.Millisecond,
		P99Latency:      500 * time.Millisecond,
		StatusCodes:     map[int]uint64{200: 9, 500: 1},
	}
	w := WindowFromReport(report)
	assert.Equal(t, int64(10), w.Total)
	assert.Equal(t, 100.0, w.QPS)
	assert.InDelta(t, 120, w.P95Ms, 0.001)
	assert.Equal(t, int64(1), w.StatusCodes[500])
}

// TestDetailFromResult 校验明细映射与错误字段
func TestDetailFromResult(t *testing.T) {
	r := &statistics.RequestResult{
		ID:         "req-1",
		Success:    false,
		StatusCode: 500,
		Duration:   150 * time.Millisecond,
		ErrorMsg:   "boom",
		Body:       `{"a":1}`,
	}
	d := DetailFromResult(r, "node-1")
	assert.Equal(t, "req-1", d.ID)
	assert.Equal(t, 500, d.StatusCode)
	assert.InDelta(t, 150, d.DurationMs, 0.001)
	assert.Equal(t, "boom", d.Error)
	assert.Equal(t, "node-1", d.NodeID)
}
