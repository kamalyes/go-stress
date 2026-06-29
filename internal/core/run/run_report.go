/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\internal\core\run\run_report.go
 * @Description: 由节点统计组装运行报告与执行信息
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package run

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/constants"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
)

// buildReportFromStats 把分布式聚合结果转换为统一报告结构
//
// 转换而不是另建一套：报告前端只认 statistics.Report，分布式与单机共用同一份
// 模板，指标口径才不会各说各话
func buildReportFromStats(stats *proto.AggregatedStats, task *proto.Task) *statistics.Report {
	start := firstNonZero(TimeOf(task.StartedAt), TimeOf(stats.TimeRange.GetStart()))
	end := firstNonZero(TimeOf(task.CompletedAt), TimeOf(stats.TimeRange.GetEnd()))
	if end.IsZero() {
		end = TimeOf(stats.TimeRange.GetEnd())
	}
	total := end.Sub(start)
	if total < 0 {
		total = 0
	}

	statusCodes := make(map[int]uint64, len(stats.StatusCodes))
	for code, count := range stats.StatusCodes {
		statusCodes[int(code)] = uint64(count)
	}
	errs := make(map[string]uint64, len(stats.ErrorTypes))
	for msg, count := range stats.ErrorTypes {
		errs[msg] = uint64(count)
	}

	report := &statistics.Report{
		RunID:           task.Id,
		TotalRequests:   uint64(max(stats.TotalRequests, 0)),
		SuccessRequests: uint64(max(stats.SuccessRequests, 0)),
		FailedRequests:  uint64(max(stats.FailedRequests, 0)),
		SuccessRate:     stats.SuccessRate,
		TotalTime:       total,
		MinLatency:      msToDuration(stats.MinLatency),
		MaxLatency:      msToDuration(stats.MaxLatency),
		AvgLatency:      msToDuration(stats.AvgLatency),
		P50Latency:      msToDuration(stats.P50Latency),
		P90Latency:      msToDuration(stats.P90Latency),
		P95Latency:      msToDuration(stats.P95Latency),
		P99Latency:      msToDuration(stats.P99Latency),
		QPS:             stats.TotalQps,
		Errors:          errs,
		ErrorGroups:     statistics.BuildErrorGroups(errs),
		StatusCodes:     statusCodes,
		IsCompleted:     task.State == proto.TaskState_TASK_STATE_COMPLETED,
		Elapsed:         int64(total.Seconds()),
		RunMode:         types.RunModeMaster,
		Protocol:        task.Protocol,
		Concurrency:     uint64(max(int(task.TotalWorkers), 0)),
		APIStats:        apiStatsFromProto(stats.ApiStats),
		Execution:       buildTaskExecutionInfo(task, start, end),
		NodeStats:       nodeStatsFromProto(stats.BySlave),
	}
	return report
}

// nodeStatsFromProto 各节点的累计统计转成报告里的节点对比
func nodeStatsFromProto(bySlave map[string]*proto.SlaveStats) []statistics.NodeStat {
	nodes := make([]statistics.NodeStat, 0, len(bySlave))
	for id, s := range bySlave {
		if s == nil {
			continue
		}
		n := statistics.NodeStat{
			ID:          id,
			Requests:    uint64(max(s.TotalRequests, 0)),
			Failed:      uint64(max(s.FailedRequests, 0)),
			SuccessRate: s.SuccessRate,
			AvgMs:       s.AvgLatency,
			P50Ms:       s.P50Latency,
			P95Ms:       s.P95Latency,
			P99Ms:       s.P99Latency,
			QPS:         s.Qps,
		}
		if g := s.Generator; g != nil {
			sums := statistics.GeneratorSums{Samples: g.Samples, Hot: g.Hot, CPUSum: g.CpuSum, CPUMax: g.CpuMax, MemMax: g.MemMax}
			if r := sums.Result(); r != nil {
				n.CPUAvg, n.CPUMax, n.MemMax, n.Overloaded = r.CPUAvg, r.CPUMax, r.MemMax, r.Overloaded
			}
		}
		nodes = append(nodes, n)
	}
	return statistics.FinalizeNodes(nodes)
}

// timeSeriesFromProto 把聚合器的时序转成报告结构
func timeSeriesFromProto(ts *proto.TimeSeriesData) *statistics.TimeSeriesData {
	if ts == nil || len(ts.Points) == 0 {
		return nil
	}
	out := &statistics.TimeSeriesData{IntervalSec: ts.IntervalSec, Points: make([]statistics.TimeSeriesPoint, 0, len(ts.Points)), HeatEdges: ts.HeatEdges}
	for _, p := range ts.Points {
		if p == nil {
			continue
		}
		point := statistics.TimeSeriesPoint{
			T: p.T, Req: p.Req, Err: p.Err, QPS: p.Qps,
			Avg: p.Avg, P50: p.P50, P95: p.P95, P99: p.P99, VU: p.Vu, Rx: p.Rx, Tx: p.Tx, Txn: p.Txn,
		}
		for _, a := range p.Api {
			point.API = append(point.API, statistics.APIPoint{Name: a.Name, Req: a.Req, Err: a.Err, Avg: a.Avg, P95: a.P95})
		}
		for k, n := range p.Heat {
			if point.Heat == nil {
				point.Heat = make(map[int]uint64, len(p.Heat))
			}
			point.Heat[int(k)] += n
		}
		if len(p.Errs) > 0 {
			point.Errs = make(map[string]uint64, len(p.Errs))
			for msg, n := range p.Errs {
				point.Errs[msg] = n
			}
		}
		for code, n := range p.Codes {
			if c, err := strconv.Atoi(code); err == nil && n > 0 {
				if point.Codes == nil {
					point.Codes = make(map[int]uint64, len(p.Codes))
				}
				point.Codes[c] += n
			}
		}
		out.Points = append(out.Points, point)
	}
	return out
}

// buildTaskExecutionInfo 汇总分布式任务的 Worker 拓扑与运行参数
//
// [EN] Summarizes distributed worker topology and runtime parameters for reports.
func buildTaskExecutionInfo(task *proto.Task, start, end time.Time) *statistics.ExecutionInfo {
	if task == nil {
		return nil
	}
	info := &statistics.ExecutionInfo{
		Mode:          string(types.RunModeMaster),
		BinaryVersion: constants.BuildVersion(),
		MasterVersion: constants.BuildVersion(),
		WorkerCount:   uint64(max(int(task.TotalWorkers), 0)),
		NodeCount:     len(task.AssignedSlaves),
		Nodes:         append([]string(nil), task.AssignedSlaves...),
		Target:        task.Target,
		APICount:      1,
		StartedAt:     start,
		CompletedAt:   end,
	}
	if info.WorkerCount > 0 && info.NodeCount > 0 {
		info.WorkersPerNode = info.WorkerCount / uint64(info.NodeCount)
	}
	if task.RampUp > 0 {
		info.RampUp = time.Duration(task.RampUp) * time.Second
	}
	if len(task.ConfigData) > 0 {
		var cfg config.Config
		if err := json.Unmarshal(task.ConfigData, &cfg); err == nil {
			if n := len(cfg.APIs); n > 0 {
				info.APICount = n
			}
			info.Timeout = cfg.Timeout
			info.Network = cfg.NetworkInfo()
			if cfg.Advanced != nil && cfg.Advanced.RampUp > 0 {
				info.RampUp = cfg.Advanced.RampUp
			}
			if info.Target == "" {
				info.Target = cfg.URL
			}
		}
	}
	return info
}

// applyMasterConfig 把 Master 运行配置补进报告执行信息
//
// [EN] Enriches report execution info with the active Master configuration.
func applyMasterConfig(report *statistics.Report, cfg *MasterRuntimeConfig) {
	if report == nil || report.Execution == nil || cfg == nil {
		return
	}
	report.Execution.MasterVersion = constants.BuildVersion()
	report.Execution.MasterHTTPPort = cfg.HTTPPort
	report.Execution.MasterGRPCPort = cfg.GRPCPort
	report.Execution.WorkersPerSlave = cfg.WorkersPerSlave
	report.Execution.MinSlaveCount = cfg.MinSlaveCount
	report.Execution.WorkerID = cfg.WorkerID
	report.Execution.HeartbeatInterval = cfg.HeartbeatInterval
	report.Execution.HeartbeatTimeout = cfg.HeartbeatTimeout
	report.Execution.MaxFailures = cfg.MaxFailures
}

// taskConfigOf 解析任务下发的压测配置；没有或解析失败返回 nil
//
// 配置随任务一起下发，Master 侧手中始终有原始 spec；解析失败不阻塞报告生成，
// 只是没有门禁结论
func taskConfigOf(task *proto.Task) *config.Config {
	if task == nil || len(task.ConfigData) == 0 {
		return nil
	}
	var cfg config.Config
	if err := json.Unmarshal(task.ConfigData, &cfg); err != nil {
		return nil
	}
	return &cfg
}

// applyDistribution 用合并直方图补上延迟分布与 Apdex（须在阈值判定之前，apdex 阈值依赖它）
func (s *RunStore) applyDistribution(report *statistics.Report, taskID string, cfg *config.Config) {
	var hist []uint64
	if s.histogramSource != nil {
		hist = s.histogramSource(taskID)
	}
	var exact *statistics.ApdexCounts
	if s.apdexSource != nil {
		exact = s.apdexSource(taskID)
	}
	var apdexT time.Duration
	if cfg != nil {
		apdexT = cfg.ApdexT
	}
	report.ApplyDistribution(hist, apdexT, exact)
	if s.phaseSource != nil {
		if sums := s.phaseSource(taskID); sums != nil {
			report.Phases = sums.Result()
		}
	}
	if s.generatorSource != nil {
		if sums := s.generatorSource(taskID); sums != nil {
			report.Generator = sums.Result()
		}
	}
	if s.pacingSource != nil && cfg != nil {
		if sums := s.pacingSource(taskID); sums != nil {
			target, staged := cfg.PacingTarget()
			report.Pacing = statistics.PacingReport(*sums, target, report.QPS, staged, report.P99Latency)
		}
	}
	if s.rendezvousSource != nil && cfg != nil {
		if sums := s.rendezvousSource(taskID); len(sums) > 0 {
			report.Rendezvous = statistics.RendezvousReport(cfg.RendezvousSizes(sums))
		}
	}
	if s.cacheSource != nil {
		if sums := s.cacheSource(taskID); len(sums) > 0 {
			report.Cache = statistics.CacheReport(sums, statistics.APIRequestCounts(report.APIStats))
		}
	}
}

// summarize 从报告提取列表页需要的摘要
func summarize(report *statistics.Report) *proto.RunSummary {
	if report == nil {
		return nil
	}
	return &proto.RunSummary{
		TotalRequests:   int64(report.TotalRequests),
		SuccessRequests: int64(report.SuccessRequests),
		FailedRequests:  int64(report.FailedRequests),
		SuccessRate:     report.SuccessRate,
		Qps:             report.QPS,
		P50Ms:           statistics.DurationMillis(report.P50Latency),
		P95Ms:           statistics.DurationMillis(report.P95Latency),
		P99Ms:           statistics.DurationMillis(report.P99Latency),
		Thresholds:      thresholdsToProto(report.Thresholds),
		Passed:          statistics.ThresholdsPassed(report.Thresholds),
	}
}

// trendHistory 同一份配置之前跑完的运行
func (s *RunStore) trendHistory(cur *proto.RunRecord) []statistics.RunTrendPoint {
	if cur == nil || cur.SpecHash == "" {
		return nil
	}
	var out []statistics.RunTrendPoint
	for _, rec := range s.List() {
		if rec.TaskId != cur.TaskId && rec.SpecHash == cur.SpecHash && model.TrendComparable(rec) {
			out = append(out, model.RunTrendPointOf(rec, rec.Summary))
		}
	}
	return out
}

// specHash 配置指纹：同样的配置得到同样的哈希，便于跨 run 对齐与复现
func specHash(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:16]
}

func msToDuration(ms float64) time.Duration {
	return time.Duration(ms * float64(time.Millisecond))
}

func earliest(a, b time.Time) time.Time {
	switch {
	case a.IsZero():
		return b
	case b.IsZero():
		return a
	case b.Before(a):
		return b
	default:
		return a
	}
}

func firstNonZero(values ...time.Time) time.Time {
	for _, v := range values {
		if !v.IsZero() {
			return v
		}
	}
	return time.Time{}
}

// thresholdsToProto 达标线结果 → proto 消息
func thresholdsToProto(in []statistics.ThresholdResult) []*proto.ThresholdResult {
	if len(in) == 0 {
		return nil
	}
	out := make([]*proto.ThresholdResult, 0, len(in))
	for _, item := range in {
		out = append(out, &proto.ThresholdResult{
			Metric:    item.Metric,
			Condition: item.Condition,
			Actual:    item.Actual,
			Passed:    item.Passed,
		})
	}
	return out
}
