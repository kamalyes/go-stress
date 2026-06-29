/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\run\api_stats.go
 * @Description: 报告聚合结果里的接口级统计转换：proto 还原为 statistics.APIStat
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package run

import (
	"strconv"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
)

// apiStatsFromProto 从 proto 消息还原接口级统计
//
// [EN] Restores per-API statistics from proto messages for report assembly.
func apiStatsFromProto(data []*pb.APIStatsData) []statistics.APIStat {
	if len(data) == 0 {
		return nil
	}
	out := make([]statistics.APIStat, 0, len(data))
	for _, d := range data {
		if d == nil {
			continue
		}
		s := statistics.APIStat{
			Name:        d.Name,
			Method:      d.Method,
			URL:         d.Url,
			Requests:    uint64(d.Requests),
			Success:     uint64(d.Success),
			Failed:      uint64(d.Failed),
			Skipped:     uint64(d.Skipped),
			AvgMs:       d.AvgMs,
			MinMs:       d.MinMs,
			MaxMs:       d.MaxMs,
			P50Ms:       d.P50Ms,
			P90Ms:       d.P90Ms,
			P95Ms:       d.P95Ms,
			P99Ms:       d.P99Ms,
			QPS:         d.Qps,
			StatusCodes: statusCodesFromProto(d.StatusCodes),
			Errors:      countsFromProto(d.Errors),
			SuccessRate: d.SuccessRate,
			Checks:      checksFromProto(d.Checks),
		}
		s.SuccessRate = types.SuccessRatePercent(s.Success, s.Success+s.Failed)
		out = append(out, s)
	}
	return out
}

// checksFromProto 还原逐条断言的通过/失败次数，并重算通过率
func checksFromProto(data []*pb.CheckStatData) []statistics.CheckStat {
	if len(data) == 0 {
		return nil
	}
	out := make([]statistics.CheckStat, 0, len(data))
	for _, d := range data {
		if d == nil {
			continue
		}
		out = append(out, statistics.CheckStat{
			CheckKey: statistics.CheckKey{Type: d.Type, Field: d.Field, Operator: d.Operator, Description: d.Description},
			Pass:     uint64(d.Pass),
			Fail:     uint64(d.Fail),
		})
	}
	statistics.FinalizeChecks(out)
	return out
}

// statusCodesFromProto 字符串状态码键还原成 int 键，非法键直接丢弃
func statusCodesFromProto(m map[string]int64) map[int]uint64 {
	if len(m) == 0 {
		return nil
	}
	out := make(map[int]uint64, len(m))
	for code, n := range m {
		if c, err := strconv.Atoi(code); err == nil {
			out[c] += uint64(n)
		}
	}
	return out
}

// countsFromProto 字符串计数表还原成 uint64 计数表
func countsFromProto(m map[string]int64) map[string]uint64 {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]uint64, len(m))
	for k, n := range m {
		out[k] = uint64(n)
	}
	return out
}
