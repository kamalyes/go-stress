/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\internal\distributed\common\slow_samples.go
 * @Description: 慢请求样本与线格式互转
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package common

import (
	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// SlowSamplesToProto 慢请求样本转线格式
func SlowSamplesToProto(samples []statistics.SlowSample) []*pb.SlowSample {
	if len(samples) == 0 {
		return nil
	}
	out := make([]*pb.SlowSample, 0, len(samples))
	for _, s := range samples {
		out = append(out, &pb.SlowSample{
			Id: s.ID, Api: s.API, Method: s.Method, Url: s.URL, Status: int32(s.Status), Success: s.Success,
			DurationMs: s.DurationMs, AtMs: s.AtMs, Node: s.Node, TraceId: s.TraceID, ServerTraceId: s.ServerTraceID,
			Traced: s.Traced, Reused: s.Reused, BlockedMs: s.BlockedMs, DnsMs: s.DNSMs, ConnectMs: s.ConnectMs,
			TlsMs: s.TLSMs, SendMs: s.SendMs, WaitMs: s.WaitMs, ReceiveMs: s.ReceiveMs,
			Size: s.Size, Error: s.Error, Response: s.Response, Curl: s.Curl,
		})
	}
	return out
}

// SlowSamplesFromProto 线格式转慢请求样本
func SlowSamplesFromProto(samples []*pb.SlowSample) []statistics.SlowSample {
	if len(samples) == 0 {
		return nil
	}
	out := make([]statistics.SlowSample, 0, len(samples))
	for _, s := range samples {
		if s == nil {
			continue
		}
		out = append(out, statistics.SlowSample{
			ID: s.Id, API: s.Api, Method: s.Method, URL: s.Url, Status: int(s.Status), Success: s.Success,
			DurationMs: s.DurationMs, AtMs: s.AtMs, Node: s.Node, TraceID: s.TraceId, ServerTraceID: s.ServerTraceId,
			Traced: s.Traced, Reused: s.Reused, BlockedMs: s.BlockedMs, DNSMs: s.DnsMs, ConnectMs: s.ConnectMs,
			TLSMs: s.TlsMs, SendMs: s.SendMs, WaitMs: s.WaitMs, ReceiveMs: s.ReceiveMs,
			Size: s.Size, Error: s.Error, Response: s.Response, Curl: s.Curl,
		})
	}
	return out
}
