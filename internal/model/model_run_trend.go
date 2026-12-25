/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 00:00:00
 * @FilePath: \go-stress\internal\model\model_run_trend.go
 * @Description: 运行记录转跨运行趋势点
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import (
	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// TrendComparable 能放进跨运行趋势的运行：跑完（完成或达标线改判失败）且有结果摘要
func TrendComparable(rec *proto.RunRecord) bool {
	if rec == nil || rec.Summary == nil || rec.Summary.TotalRequests == 0 {
		return false
	}
	return rec.State == proto.TaskState_TASK_STATE_COMPLETED || rec.State == proto.TaskState_TASK_STATE_FAILED
}

// RunTrendPointOf 一次运行的趋势点；sum 为空时取记录自带的摘要。开始时刻取开始时间，没有时取建档时间
func RunTrendPointOf(rec *proto.RunRecord, sum *proto.RunSummary) statistics.RunTrendPoint {
	if rec == nil {
		return statistics.RunTrendPoint{}
	}
	if sum == nil {
		sum = rec.Summary
	}
	p := statistics.RunTrendPoint{RunID: rec.TaskId}
	if t := rec.GetStartedAt(); t != nil {
		p.At = t.AsTime().Unix()
	} else if t := rec.GetCreatedAt(); t != nil {
		p.At = t.AsTime().Unix()
	}
	if sum != nil {
		p.QPS, p.P95Ms, p.P99Ms = sum.Qps, sum.P95Ms, sum.P99Ms
		if sum.TotalRequests > 0 {
			p.ErrPct = float64(sum.FailedRequests) / float64(sum.TotalRequests) * 100
		}
	}
	return p
}
