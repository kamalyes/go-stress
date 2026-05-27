/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\distributed\master\metrics.go
 * @Description: master 指标快照：只负责从调度与统计组件取数，文本渲染在 internal/infra/metrics
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"sort"
	"strconv"
	"time"

	"github.com/kamalyes/go-stress/internal/infra/metrics"
)

// MetricsSnapshot 汇集 master 侧当前指标快照
//
// 不自研时序库，也不引入客户端库：采集侧只产出结构化快照，
// 渲染成 Prometheus 文本的职责全部在 internal/infra/metrics
//
// [EN] Collects master-side metrics into a structured snapshot; rendering lives in
// [EN] internal/infra/metrics.
func (m *Master) MetricsSnapshot() metrics.Snapshot {
	snapshot := metrics.Snapshot{}

	// === 集群节点 ===
	slaves := m.slavePool.GetAllSlaves()
	snapshot.Slaves = make([]metrics.Slave, 0, len(slaves))
	for _, slave := range slaves {
		age := -1.0
		if slave.LastHeartbeat != nil {
			age = time.Since(TimeOf(slave.LastHeartbeat)).Seconds()
		}
		snapshot.Slaves = append(snapshot.Slaves, metrics.Slave{
			ID:                  slave.Id,
			Region:              slave.Region,
			State:               string(slave.State),
			HeartbeatAgeSeconds: age,
		})
	}

	// === 任务队列 ===
	qs := m.taskQueue.Stats()
	snapshot.Tasks = metrics.TaskStats{
		Pending:   qs.Pending,
		Running:   qs.Running,
		Completed: qs.Complete,
		Failed:    qs.Failed,
		Stopped:   qs.Stopped,
	}

	// === 每个 run 的统计 ===
	aggs := m.collector.GetAggregator().GetAllAggregations()
	ids := make([]string, 0, len(aggs))
	for id := range aggs {
		ids = append(ids, id)
	}
	sort.Strings(ids) // 输出稳定，便于 diff 与测试

	snapshot.Runs = make([]metrics.RunStats, 0, len(ids))
	snapshot.RunInfos = make([]metrics.RunInfo, 0, len(ids))
	snapshot.ExpectedQPS = make([]metrics.ExpectedQPS, 0, len(ids))
	for _, id := range ids {
		agg := aggs[id]
		snapshot.Runs = append(snapshot.Runs, metrics.RunStats{
			RunID:        id,
			Requests:     agg.TotalRequests,
			Success:      agg.SuccessRequests,
			Failed:       agg.FailedRequests,
			QPS:          agg.TotalQps,
			P50LatencyMs: agg.P50Latency,
			P90LatencyMs: agg.P90Latency,
			P95LatencyMs: agg.P95Latency,
			P99LatencyMs: agg.P99Latency,
		})

		task, ok := m.taskQueue.Get(id)
		if !ok || task == nil {
			continue
		}
		snapshot.RunInfos = append(snapshot.RunInfos, metrics.RunInfo{
			RunID:    id,
			State:    string(task.State),
			Protocol: task.Protocol,
			Target:   task.Target,
			SpecHash: specHash(task.ConfigData),
		})
		// 期望速率（配置目标）与实际到达率的差值，是「压力没打上去」最直接的信号
		if v, ok := parseFloat(task.Metadata["target_qps"]); ok {
			snapshot.ExpectedQPS = append(snapshot.ExpectedQPS, metrics.ExpectedQPS{RunID: id, QPS: v})
		}
	}

	// === 运行时指标：MCP / 模型 / 工具 / 审批 / 知识检索 / 控制面 HTTP ===
	snapshot.Runtime = metrics.RuntimeSnapshot()

	// === 结果投递计数：Dropped 持续增长说明下游跟不上或队列太小 ===
	if sink := m.OutputSink(); sink != nil {
		st := sink.Stats()
		snapshot.Output = &metrics.OutputStats{
			Sink:     sink.Name(),
			Produced: st.Produced,
			Failed:   st.Failed,
			Dropped:  st.Dropped,
		}
	}
	return snapshot
}

// parseFloat 解析数值，失败时 ok=false
func parseFloat(v string) (float64, bool) {
	if v == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return 0, false
	}
	return f, true
}
