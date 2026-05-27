/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\server\service\plan\service_trend.go
 * @Description: 计划运行趋势 RPC：按最近任务读取报告，输出成功率、QPS、p95 与失败原因趋势
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
	"github.com/kamalyes/go-stress/internal/server/service/common"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// GetPlanTrend 计划运行趋势：按最近任务读取 report.json，时间正序返回趋势点与汇总
//
// [EN] Returns recent run trend points and summary for a plan.
func (s *Service) GetPlanTrend(_ context.Context, req *consolepb.GetPlanTrendRequest) (*consolepb.GetPlanTrendResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	planID := strings.TrimSpace(req.GetPlanId())
	if planID == "" {
		return nil, common.Argument("缺少 plan_id")
	}
	plan, ok := s.store.Get(planID)
	if !ok {
		return nil, common.NotFound("计划不存在: " + planID)
	}
	limit := int(req.GetLimit())
	if limit <= 0 {
		limit = 20
	}
	// LastRunIDs 按先后追加：取最近 limit 条，趋势保持时间正序
	// [EN] LastRunIDs appends chronologically: take the latest limit entries so the trend stays in time order.
	ids := append([]string(nil), plan.LastRunIDs...)
	if len(ids) > limit {
		ids = ids[len(ids)-limit:]
	}
	points := make([]*consolepb.PlanTrendPoint, 0, len(ids))
	errorCounts := map[string]uint64{}
	for _, taskID := range ids {
		point, report, found := s.loadTrendPoint(taskID)
		if !found {
			continue
		}
		points = append(points, point)
		for message, count := range report.Errors {
			errorCounts[message] += count
		}
	}
	summary := &consolepb.PlanTrendSummary{Points: int32(len(points))}
	if len(points) > 0 {
		for _, point := range points {
			summary.AvgSuccessRate += point.SuccessRate
			summary.AvgQps += point.Qps
			summary.AvgP95Ms += point.P95Ms
			if point.FailedRequests > 0 || point.SuccessRate < 100 {
				summary.FailedRuns++
			}
		}
		count := float64(len(points))
		summary.AvgSuccessRate /= count
		summary.AvgQps /= count
		summary.AvgP95Ms /= count
	}
	summary.TopErrors = topErrorMessages(errorCounts, 5)

	return &consolepb.GetPlanTrendResponse{
		PlanId:              plan.ID,
		PlanName:            plan.Name,
		Enabled:             plan.Enabled,
		NextRunAt:           common.TimeOrNil(plan.NextRunAt),
		LastRunAt:           common.TimeOrNil(plan.LastRunAt),
		LastError:           plan.LastError,
		ConsecutiveFailures: int32(plan.ConsecutiveFailures),
		PausedReason:        plan.PausedReason,
		Points:              points,
		Summary:             summary,
	}, nil
}

// loadTrendPoint 读取单个任务报告并转成趋势点；报告不存在时跳过
//
// [EN] Loads one task report into a trend point; missing reports are skipped.
func (s *Service) loadTrendPoint(taskID string) (*consolepb.PlanTrendPoint, *statistics.Report, bool) {
	path := filepath.Join(s.runsDir, taskID, statistics.ArtifactJSON)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, false
	}
	var report statistics.Report
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, nil, false
	}
	point := &consolepb.PlanTrendPoint{
		TaskId:         taskID,
		State:          consolepb.PlanTrendPointState_PLAN_TREND_POINT_STATE_COMPLETED,
		TotalRequests:  report.TotalRequests,
		FailedRequests: report.FailedRequests,
		SuccessRate:    report.SuccessRate,
		Qps:            report.QPS,
		P95Ms:          durationMS(report.P95Latency),
		P99Ms:          durationMS(report.P99Latency),
		GoalStatus:     goalStatusToPB(report.Goal),
	}
	if info, err := os.Stat(path); err == nil {
		point.At = common.TimeOrNil(info.ModTime())
	}
	if report.FailedRequests > 0 || report.SuccessRate < 100 {
		point.State = consolepb.PlanTrendPointState_PLAN_TREND_POINT_STATE_FAILED
	}
	point.TopErrors = topErrorMessages(report.Errors, 3)
	return point, &report, true
}

// goalStatusToPB 目标闸门状态转枚举
//
// [EN] Converts the goal gate status into its enum.
func goalStatusToPB(goal *statistics.GoalResult) consolepb.GoalStatus {
	if goal == nil {
		return consolepb.GoalStatus_GOAL_STATUS_UNSPECIFIED
	}
	switch goal.Status {
	case statistics.GoalStatusMet:
		return consolepb.GoalStatus_GOAL_STATUS_MET
	case statistics.GoalStatusUnmet:
		return consolepb.GoalStatus_GOAL_STATUS_UNMET
	case statistics.GoalStatusSkipped:
		return consolepb.GoalStatus_GOAL_STATUS_SKIPPED
	default:
		return consolepb.GoalStatus_GOAL_STATUS_UNSPECIFIED
	}
}

// durationMS 纳秒时长转毫秒
//
// [EN] Converts a duration into milliseconds.
func durationMS(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}

// topErrorMessages 取计数最高的错误消息
//
// [EN] Returns the most frequent error messages.
func topErrorMessages(counts map[string]uint64, limit int) []string {
	if len(counts) == 0 {
		return nil
	}
	type pair struct {
		message string
		count   uint64
	}
	pairs := make([]pair, 0, len(counts))
	for message, count := range counts {
		pairs = append(pairs, pair{message: message, count: count})
	}
	sort.SliceStable(pairs, func(i, j int) bool {
		if pairs[i].count != pairs[j].count {
			return pairs[i].count > pairs[j].count
		}
		return pairs[i].message < pairs[j].message
	})
	if limit > 0 && len(pairs) > limit {
		pairs = pairs[:limit]
	}
	out := make([]string, 0, len(pairs))
	for _, item := range pairs {
		out = append(out, item.message)
	}
	return out
}
