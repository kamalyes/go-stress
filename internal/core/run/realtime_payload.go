/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-03-12 17:33:50
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-03-12 18:02:19
 * @FilePath: \go-stress\distributed\master\realtime_payload.go
 * @Description: 实时报告载荷的构造入口（模型本身是 stress.v1.RealtimePayload）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package run

import (
	proto "github.com/kamalyes/go-stress/apis"
)

// proto.RealtimePayload /api/realtime/stats 与 report 通道共用的响应体
//
// 结构定义在 stress.proto 里：Master 的 /realtime 页面、单机报告与 Slave
// 实时报告都是同一份 report.js 在消费，字段只定义一处，不可能再出现
// 「report.js 新增了 api_stats，分布式这侧整块静默消失」这种两套结构的问题。
//
// 下面两个构造函数只是把聚合结果搬进该消息，字段名与 JSON 契约由 proto 决定。
//
// [EN] The payload consumed by /realtime, the standalone report and the slave live report. The structure
// [EN] lives in stress.proto, so the fields exist only once and the frontend contract cannot drift apart
// [EN] between two hand-written structs.

// NewRealtimePayloadFromSlave 单个 Slave 的视图
func NewRealtimePayloadFromSlave(s *proto.SlaveStats, slaveID, taskID string) *proto.RealtimePayload {
	return &proto.RealtimePayload{
		TotalRequests:   s.TotalRequests,
		SuccessRequests: s.SuccessRequests,
		FailedRequests:  s.FailedRequests,
		SuccessRate:     s.SuccessRate,
		Qps:             s.Qps,
		AvgLatency:      s.AvgLatency,
		MinLatency:      s.MinLatency,
		MaxLatency:      s.MaxLatency,
		P50Latency:      s.P50Latency,
		P90Latency:      s.P90Latency,
		P95Latency:      s.P95Latency,
		P99Latency:      s.P99Latency,
		StatusCodes:     s.StatusCodes,
		Errors:          s.ErrorTypes,
		ApiStats:        s.ApiStats,
		TotalAgents:     1,
		SlaveId:         slaveID,
		TaskId:          taskID,
	}
}

// NewRealtimePayloadFromAggregated 全部 Slave 的聚合视图
//
// QPS 取 TotalQps：聚合视图里这一项是各 Slave 之和，而 report.js
// 读的键统一叫 qps，差异在这里一次性抹平，不留给调用方记
func NewRealtimePayloadFromAggregated(a *proto.AggregatedStats, taskID string) *proto.RealtimePayload {
	return &proto.RealtimePayload{
		TotalRequests:   a.TotalRequests,
		SuccessRequests: a.SuccessRequests,
		FailedRequests:  a.FailedRequests,
		SuccessRate:     a.SuccessRate,
		Qps:             a.TotalQps,
		AvgLatency:      a.AvgLatency,
		MinLatency:      a.MinLatency,
		MaxLatency:      a.MaxLatency,
		P50Latency:      a.P50Latency,
		P90Latency:      a.P90Latency,
		P95Latency:      a.P95Latency,
		P99Latency:      a.P99Latency,
		StatusCodes:     a.StatusCodes,
		Errors:          a.ErrorTypes,
		ApiStats:        a.ApiStats,
		TotalAgents:     a.TotalAgents,
		BySlave:         a.BySlave,
		TaskId:          taskID,
	}
}
