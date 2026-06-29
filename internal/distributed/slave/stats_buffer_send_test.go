/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\distributed\slave\stats_buffer_send_test.go
 * @Description: 测试 stats_buffer_send.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package slave

import (
	"context"
	"errors"
	"testing"
	"time"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/logger"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

// fakeReportStream 记录发送内容，可按序号注入发送失败
type fakeReportStream struct {
	grpc.ClientStream
	sent     []*pb.ReportStatsRequest
	failAt   map[int]error // 第 n 次 Send（从 0 计）返回错误
	sends    int
	closes   int
	closeErr error
}

func (s *fakeReportStream) Send(req *pb.ReportStatsRequest) error {
	n := s.sends
	s.sends++
	if err := s.failAt[n]; err != nil {
		return err
	}
	s.sent = append(s.sent, req)
	return nil
}

func (s *fakeReportStream) CloseAndRecv() (*pb.ReportStatsResponse, error) {
	s.closes++
	return &pb.ReportStatsResponse{}, s.closeErr
}

// fakeMasterClient 每次 ReportStats 返回同一条流，可注入建流失败
type fakeMasterClient struct {
	pb.MasterServiceClient
	stream    *fakeReportStream
	openErr   error
	openCount int
}

func (c *fakeMasterClient) ReportStats(context.Context, ...grpc.CallOption) (grpc.ClientStreamingClient[pb.ReportStatsRequest, pb.ReportStatsResponse], error) {
	c.openCount++
	if c.openErr != nil {
		return nil, c.openErr
	}
	return c.stream, nil
}

func newSendBuffer() *StatsBuffer {
	return NewStatsBuffer("slave-1", 16, logger.New())
}

func req(ts int64) *pb.ReportStatsRequest { return &pb.ReportStatsRequest{Timestamp: ts} }

func timestamps(list []*pb.ReportStatsRequest) []int64 {
	out := make([]int64, 0, len(list))
	for _, r := range list {
		out = append(out, r.Timestamp)
	}
	return out
}

// TestEnqueueBacklogOverflow 超过上限丢最旧批次并计数
func TestEnqueueBacklogOverflow(t *testing.T) {
	sb := newSendBuffer()
	for i := 0; i < maxStatsBacklog; i++ {
		sb.enqueueBacklog(req(int64(i)))
	}
	assert.Equal(t, maxStatsBacklog, sb.backlogSize())
	assert.Zero(t, sb.droppedBacklog)

	sb.enqueueBacklog(req(int64(maxStatsBacklog)))
	sb.enqueueBacklog(req(int64(maxStatsBacklog + 1)))
	assert.Equal(t, maxStatsBacklog, sb.backlogSize())
	assert.Equal(t, uint64(2), sb.droppedBacklog)
	assert.Equal(t, int64(2), sb.backlog[0].Timestamp, "最旧的两条被丢弃")
	assert.Equal(t, int64(maxStatsBacklog+1), sb.backlog[len(sb.backlog)-1].Timestamp)
}

// TestFlushBacklog 无客户端不处理；全部成功清空；中途失败保留失败及之后的批次并排在新积压之前
func TestFlushBacklog(t *testing.T) {
	sb := newSendBuffer()
	sb.enqueueBacklog(req(1))
	require.NoError(t, sb.flushBacklog())
	assert.Equal(t, 1, sb.backlogSize(), "无客户端时保留积压")

	stream := &fakeReportStream{}
	sb.SetMasterClient(&fakeMasterClient{stream: stream})
	sb.enqueueBacklog(req(2))
	require.NoError(t, sb.flushBacklog())
	assert.Equal(t, []int64{1, 2}, timestamps(stream.sent))
	assert.Zero(t, sb.backlogSize())

	// 空积压直接返回
	require.NoError(t, sb.flushBacklog())

	sendErr := errors.New("broken")
	stream.failAt = map[int]error{3: sendErr} // 第 2 条（序号 3）失败
	for _, ts := range []int64{3, 4, 5} {
		sb.enqueueBacklog(req(ts))
	}
	assert.ErrorIs(t, sb.flushBacklog(), sendErr)
	assert.Equal(t, []int64{1, 2, 3}, timestamps(stream.sent))
	assert.Equal(t, []int64{4, 5}, timestamps(sb.backlog))
}

// TestWindowEndOrNow 正值原样返回，否则取当前时间
func TestWindowEndOrNow(t *testing.T) {
	assert.Equal(t, int64(123), windowEndOrNow(123))
	before := time.Now().UnixMilli()
	for _, in := range []int64{0, -1} {
		got := windowEndOrNow(in)
		assert.GreaterOrEqual(t, got, before)
		assert.LessOrEqual(t, got, time.Now().UnixMilli())
	}
}

// TestBuildStatsDataUsesWindowEnd 时间戳取窗口结束时刻并带上 slaveID
func TestBuildStatsDataUsesWindowEnd(t *testing.T) {
	sb := &StatsBuffer{slaveID: "s9"}
	data := sb.buildStatsData(&pb.SlaveStats{TaskId: "t", WindowEndMs: 777, WindowStartMs: 700,
		StatusCodes: map[int32]int64{200: 3}})
	assert.Equal(t, "s9", data.SlaveId)
	assert.Equal(t, "t", data.TaskId)
	assert.Equal(t, int64(777), data.Timestamp)
	assert.Equal(t, int64(700), data.WindowStartMs)
	assert.NotEmpty(t, data.StatusCodes)
}

// TestSendToMaster 复用已建立的流；发送失败关闭流并在下次重建
func TestSendToMaster(t *testing.T) {
	sb := newSendBuffer()
	assert.EqualError(t, sb.sendToMaster(req(1)), "master client not set")

	openErr := errors.New("dial")
	sb.SetMasterClient(&fakeMasterClient{openErr: openErr})
	assert.ErrorIs(t, sb.sendToMaster(req(1)), openErr)
	assert.Nil(t, sb.reportStream)

	sendErr := errors.New("send")
	stream := &fakeReportStream{failAt: map[int]error{1: sendErr}}
	client := &fakeMasterClient{stream: stream}
	sb.SetMasterClient(client)

	require.NoError(t, sb.sendToMaster(req(1)))
	assert.ErrorIs(t, sb.sendToMaster(req(2)), sendErr)
	assert.Equal(t, 1, stream.closes, "失败后关闭流")
	assert.Nil(t, sb.reportStream)
	require.NoError(t, sb.sendToMaster(req(3)))
	assert.Equal(t, 2, client.openCount, "失败后重建流")
	assert.Equal(t, []int64{1, 3}, timestamps(stream.sent))
}

// TestCloseStream 无流时无操作；关闭失败返回错误且保留流
func TestCloseStream(t *testing.T) {
	sb := newSendBuffer()
	require.NoError(t, sb.CloseStream())

	stream := &fakeReportStream{closeErr: errors.New("close")}
	sb.reportStream = stream
	assert.EqualError(t, sb.CloseStream(), "close")
	assert.NotNil(t, sb.reportStream)

	stream.closeErr = nil
	require.NoError(t, sb.CloseStream())
	assert.Nil(t, sb.reportStream)
	assert.Equal(t, 2, stream.closes)
}

// TestSetTaskIDResetsSlowTop 换任务清空慢请求榜，同任务不清
func TestSetTaskIDResetsSlowTop(t *testing.T) {
	sb := newSendBuffer()
	sb.SetTaskID("t1")
	sb.slowTop().Offer(&types.RequestResult{ID: "r1", Duration: time.Second})
	require.Len(t, sb.slowTop().Snapshot(), 1)

	sb.SetTaskID("t1")
	assert.Len(t, sb.slowTop().Snapshot(), 1, "同任务保留")

	sb.SetTaskID("t2")
	assert.Equal(t, "t2", sb.taskID)
	assert.Empty(t, sb.slowTop().Snapshot(), "换任务清空")
}

// TestClearTaskID 只清除匹配的任务
func TestClearTaskID(t *testing.T) {
	sb := newSendBuffer()
	sb.SetTaskID("t1")
	sb.ClearTaskID("other")
	assert.Equal(t, "t1", sb.taskID)
	sb.ClearTaskID("t1")
	assert.Empty(t, sb.taskID)
}

// TestAggregateEmpty 空窗口只带身份信息
func TestAggregateEmpty(t *testing.T) {
	sb := newSendBuffer()
	stats := sb.aggregate(nil, "t", 1)
	assert.Equal(t, "slave-1", stats.SlaveId)
	assert.Equal(t, "t", stats.TaskId)
	assert.Zero(t, stats.TotalRequests)
	assert.NotNil(t, stats.StatusCodes)
	assert.NotNil(t, stats.ErrorTypes)
	assert.Nil(t, stats.LatencyBuckets)
}

// TestAggregateCountsAndSources 计数、错误归类、状态码、QPS 与外部来源增量
func TestAggregateCountsAndSources(t *testing.T) {
	sb := newSendBuffer()
	sb.SetApdexThreshold(100 * time.Millisecond)
	sb.SetWorkersSource(func() uint64 { return 7 })
	sb.SetPacingSource(func() (statistics.PacingSums, bool) { return statistics.PacingSums{Issued: 4}, true })
	var rx, tx uint64
	sb.SetNetSource(func() (uint64, uint64) { return rx, tx })
	rx, tx = 1000, 200
	sb.SetTxnSource(func() statistics.TxnSums { return statistics.TxnSums{Total: 2, Success: 1} })
	sb.SetRendezvousSource(func() []statistics.RendezvousSums {
		return []statistics.RendezvousSums{{API: "a", Batches: 1}}
	})
	sb.SetCacheSource(func() []statistics.CacheSums { return []statistics.CacheSums{{API: "a", Hits: 3}} })

	boom := errors.New("timeout")
	results := []*types.RequestResult{
		{ID: "1", Success: true, StatusCode: 200, Duration: 50 * time.Millisecond, APIName: "a"},
		{ID: "2", Success: true, StatusCode: 200, Duration: 200 * time.Millisecond, APIName: "a"},
		{ID: "3", Success: false, StatusCode: 500, Duration: 10 * time.Millisecond, Error: boom, APIName: "a"},
		{ID: "4", Success: false, Duration: 10 * time.Millisecond, Error: boom, APIName: "a"},
		{ID: "5", Success: false, Duration: 10 * time.Millisecond, APIName: "a"},
	}
	stats := sb.aggregate(results, "t", 2)

	assert.Equal(t, int64(5), stats.TotalRequests)
	assert.Equal(t, int64(2), stats.SuccessRequests)
	assert.Equal(t, int64(3), stats.FailedRequests)
	assert.Equal(t, map[string]int64{"timeout": 2}, stats.ErrorTypes)
	assert.Equal(t, map[int32]int64{200: 2, 500: 1}, stats.StatusCodes, "状态码 0 不计")
	assert.InDelta(t, 2.5, stats.Qps, 1e-9)
	assert.InDelta(t, 2.5, stats.TotalQps, 1e-9)
	assert.InDelta(t, 40.0, stats.SuccessRate, 1e-9)
	// 50ms 满意，200ms 容忍（≤4T），失败均为失望
	assert.Equal(t, uint64(1), stats.ApdexSatisfied)
	assert.Equal(t, uint64(1), stats.ApdexTolerating)
	assert.Equal(t, uint64(3), stats.ApdexFrustrated)

	assert.Equal(t, uint64(7), stats.ActiveWorkers)
	require.NotNil(t, stats.Pacing)
	assert.Equal(t, uint64(4), stats.Pacing.Issued)
	assert.Equal(t, uint64(1000), stats.RxBytes, "基线为设置来源时的读数 0")
	assert.Equal(t, uint64(200), stats.TxBytes)
	assert.Nil(t, stats.Txn, "事务基线即当前值")
	require.Len(t, stats.Rendezvous, 1)
	assert.Equal(t, uint64(1), stats.Rendezvous[0].Batches)
	require.Len(t, stats.Cache, 1)
	assert.Equal(t, uint64(3), stats.Cache[0].Hits)
	assert.NotEmpty(t, stats.SlowSamples)
	assert.NotEmpty(t, stats.ApiStats)

	// windowSec 为 0 时不计 QPS
	assert.Zero(t, sb.aggregate(results, "t", 0).Qps)
}
