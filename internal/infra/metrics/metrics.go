/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\infra\metrics\metrics.go
 * @Description: Prometheus 文本指标渲染：只消费调用方提供的快照数据，不反向依赖 master
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package metrics

import (
	"fmt"
	"sort"
	"strings"

	"github.com/kamalyes/go-stress/internal/constants"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// 节点状态字面量：与 proto.AgentState 的 String() 保持一致
//
// [EN] Slave state literals matching proto.AgentState.String().
const (
	slaveStateIdle    = "AGENT_STATE_IDLE"
	slaveStateRunning = "AGENT_STATE_RUNNING"
	slaveStateBusy    = "AGENT_STATE_BUSY"
	slaveStateError   = "AGENT_STATE_ERROR"
	slaveStateOffline = "AGENT_STATE_OFFLINE"
)

// Slave 单个压测节点的指标快照
type Slave struct {
	ID                  string
	Region              string
	State               string
	HeartbeatAgeSeconds float64
}

// TaskStats 任务队列状态计数
type TaskStats struct {
	Pending   int
	Running   int
	Completed int
	Failed    int
	Stopped   int
}

// RunStats 单次运行的聚合统计
type RunStats struct {
	RunID        string
	Requests     int64
	Success      int64
	Failed       int64
	QPS          float64
	P50LatencyMs float64
	P90LatencyMs float64
	P95LatencyMs float64
	P99LatencyMs float64
}

// RunInfo 单次运行的元信息
type RunInfo struct {
	RunID    string
	State    string
	Protocol string
	Target   string
	SpecHash string
}

// ExpectedQPS 单次运行配置的目标速率
type ExpectedQPS struct {
	RunID string
	QPS   float64
}

// OutputStats 输出适配器投递计数
type OutputStats struct {
	Sink     string
	Produced int64
	Failed   int64
	Dropped  int64
}

// Snapshot 一次指标渲染所需的全部数据
type Snapshot struct {
	Slaves      []Slave
	Tasks       TaskStats
	Runs        []RunStats
	RunInfos    []RunInfo
	ExpectedQPS []ExpectedQPS
	Output      *OutputStats
}

// Render 把快照渲染为 Prometheus 文本格式
//
// [EN] Renders a snapshot into the Prometheus text exposition format.
func Render(snapshot Snapshot) string {
	var b strings.Builder

	renderSlaves(&b, snapshot.Slaves)
	renderTasks(&b, snapshot.Tasks)
	renderRuns(&b, snapshot.Runs)
	renderRunInfos(&b, snapshot.RunInfos)
	renderExpectedQPS(&b, snapshot.ExpectedQPS)
	renderOutput(&b, snapshot.Output)
	return b.String()
}

// renderSlaves 渲染节点数与心跳时延
func renderSlaves(b *strings.Builder, slaves []Slave) {
	states := map[string]int64{
		slaveStateIdle:    0,
		slaveStateRunning: 0,
		slaveStateOffline: 0,
		slaveStateError:   0,
	}
	for _, slave := range slaves {
		switch slave.State {
		case slaveStateIdle:
			states[slaveStateIdle]++
		case slaveStateRunning, slaveStateBusy:
			states[slaveStateRunning]++
		case slaveStateError:
			states[slaveStateError]++
		default:
			states[slaveStateOffline]++
		}
	}

	b.WriteString("# HELP " + constants.MetricSlavesTotal + " 按状态统计的压测节点数\n")
	b.WriteString("# TYPE " + constants.MetricSlavesTotal + " gauge\n")
	for _, state := range []string{slaveStateIdle, slaveStateRunning, slaveStateOffline, slaveStateError} {
		fmt.Fprintf(b, constants.MetricSlavesTotal+"{"+constants.LabelState+"=%q} %d\n", state, states[state])
	}

	b.WriteString("# HELP " + constants.MetricSlaveHeartbeatAgeSeconds + " 距该节点上次心跳的秒数\n")
	b.WriteString("# TYPE " + constants.MetricSlaveHeartbeatAgeSeconds + " gauge\n")
	for _, slave := range slaves {
		fmt.Fprintf(b, constants.MetricSlaveHeartbeatAgeSeconds+"{"+constants.LabelSlaveID+"=%q,"+constants.LabelRegion+"=%q} %.3f\n",
			escapeLabel(slave.ID), escapeLabel(slave.Region), slave.HeartbeatAgeSeconds)
	}
}

// renderTasks 渲染任务队列各状态数量
func renderTasks(b *strings.Builder, tasks TaskStats) {
	b.WriteString("# HELP " + constants.MetricTasksTotal + " 按状态统计的任务数\n")
	b.WriteString("# TYPE " + constants.MetricTasksTotal + " gauge\n")
	fmt.Fprintf(b, constants.MetricTasksTotal+"{state=\"pending\"} %d\n", tasks.Pending)
	fmt.Fprintf(b, constants.MetricTasksTotal+"{state=\"running\"} %d\n", tasks.Running)
	fmt.Fprintf(b, constants.MetricTasksTotal+"{state=\"completed\"} %d\n", tasks.Completed)
	fmt.Fprintf(b, constants.MetricTasksTotal+"{state=\"failed\"} %d\n", tasks.Failed)
	fmt.Fprintf(b, constants.MetricTasksTotal+"{state=\"stopped\"} %d\n", tasks.Stopped)
}

// sortedRuns 按 run_id 排序，输出稳定便于 diff 与测试
func sortedRuns(runs []RunStats) []RunStats {
	out := append([]RunStats(nil), runs...)
	sort.Slice(out, func(i, j int) bool { return out[i].RunID < out[j].RunID })
	return out
}

// renderRuns 渲染每个 run 的计数、到达率与延迟分位
func renderRuns(b *strings.Builder, runs []RunStats) {
	runs = sortedRuns(runs)

	b.WriteString("# HELP " + constants.MetricRunRequestsTotal + " 该 run 的累计请求数\n")
	b.WriteString("# TYPE " + constants.MetricRunRequestsTotal + " counter\n")
	for _, run := range runs {
		fmt.Fprintf(b, constants.MetricRunRequestsTotal+"{"+constants.LabelRunID+"=%q} %d\n", escapeLabel(run.RunID), run.Requests)
	}

	b.WriteString("# HELP " + constants.MetricRunSuccessTotal + " 该 run 的成功请求数\n")
	b.WriteString("# TYPE " + constants.MetricRunSuccessTotal + " counter\n")
	for _, run := range runs {
		fmt.Fprintf(b, constants.MetricRunSuccessTotal+"{"+constants.LabelRunID+"=%q} %d\n", escapeLabel(run.RunID), run.Success)
	}

	b.WriteString("# HELP " + constants.MetricRunFailedTotal + " 该 run 的失败请求数\n")
	b.WriteString("# TYPE " + constants.MetricRunFailedTotal + " counter\n")
	for _, run := range runs {
		fmt.Fprintf(b, constants.MetricRunFailedTotal+"{"+constants.LabelRunID+"=%q} %d\n", escapeLabel(run.RunID), run.Failed)
	}

	b.WriteString("# HELP " + constants.MetricRunQPS + " 该 run 的平均到达率\n")
	b.WriteString("# TYPE " + constants.MetricRunQPS + " gauge\n")
	for _, run := range runs {
		fmt.Fprintf(b, constants.MetricRunQPS+"{"+constants.LabelRunID+"=%q} %.3f\n", escapeLabel(run.RunID), run.QPS)
	}

	// 延迟用 quantile 标签表达，单位秒，与 PromQL 习惯一致
	b.WriteString("# HELP " + constants.MetricRunLatencySeconds + " 该 run 的延迟分位（秒）\n")
	b.WriteString("# TYPE " + constants.MetricRunLatencySeconds + " gauge\n")
	for _, run := range runs {
		id := escapeLabel(run.RunID)
		fmt.Fprintf(b, constants.MetricRunLatencySeconds+"{"+constants.LabelRunID+"=%q,"+constants.LabelQuantile+"=\"0.5\"} %.6f\n", id, run.P50LatencyMs/1000)
		fmt.Fprintf(b, constants.MetricRunLatencySeconds+"{"+constants.LabelRunID+"=%q,"+constants.LabelQuantile+"=\"0.9\"} %.6f\n", id, run.P90LatencyMs/1000)
		fmt.Fprintf(b, constants.MetricRunLatencySeconds+"{"+constants.LabelRunID+"=%q,"+constants.LabelQuantile+"=\"0.95\"} %.6f\n", id, run.P95LatencyMs/1000)
		fmt.Fprintf(b, constants.MetricRunLatencySeconds+"{"+constants.LabelRunID+"=%q,"+constants.LabelQuantile+"=\"0.99\"} %.6f\n", id, run.P99LatencyMs/1000)
	}
}

// renderRunInfos 渲染 run 元信息（恒为 1，用于 Grafana join）
func renderRunInfos(b *strings.Builder, infos []RunInfo) {
	infos = append([]RunInfo(nil), infos...)
	sort.Slice(infos, func(i, j int) bool { return infos[i].RunID < infos[j].RunID })

	b.WriteString("# HELP " + constants.MetricRunInfo + " 该 run 的元信息，恒为 1\n")
	b.WriteString("# TYPE " + constants.MetricRunInfo + " gauge\n")
	for _, info := range infos {
		fmt.Fprintf(b, constants.MetricRunInfo+"{"+constants.LabelRunID+"=%q,"+constants.LabelState+"=%q,"+constants.LabelProtocol+"=%q,"+constants.LabelTarget+"=%q,"+constants.LabelSpecHash+"=%q} 1\n",
			escapeLabel(info.RunID), escapeLabel(info.State), escapeLabel(info.Protocol),
			escapeLabel(info.Target), escapeLabel(info.SpecHash))
	}
}

// renderExpectedQPS 渲染配置的目标速率
func renderExpectedQPS(b *strings.Builder, items []ExpectedQPS) {
	items = append([]ExpectedQPS(nil), items...)
	sort.Slice(items, func(i, j int) bool { return items[i].RunID < items[j].RunID })

	b.WriteString("# HELP " + constants.MetricRunExpectedQPS + " 该 run 配置的目标速率\n")
	b.WriteString("# TYPE " + constants.MetricRunExpectedQPS + " gauge\n")
	for _, item := range items {
		fmt.Fprintf(b, constants.MetricRunExpectedQPS+"{"+constants.LabelRunID+"=%q} %.3f\n", escapeLabel(item.RunID), item.QPS)
	}
}

// renderOutput 渲染输出适配器投递计数
func renderOutput(b *strings.Builder, output *OutputStats) {
	if output == nil {
		return
	}
	fmt.Fprintf(b, "# HELP %s 成功投递到输出适配器的消息数\n", constants.MetricOutputProducedTotal)
	fmt.Fprintf(b, "# TYPE %s counter\n", constants.MetricOutputProducedTotal)
	fmt.Fprintf(b, constants.MetricOutputProducedTotal+"{"+constants.LabelSink+"=%q} %d\n", escapeLabel(output.Sink), output.Produced)

	fmt.Fprintf(b, "# HELP %s 投递失败的消息数\n", constants.MetricOutputFailedTotal)
	fmt.Fprintf(b, "# TYPE %s counter\n", constants.MetricOutputFailedTotal)
	fmt.Fprintf(b, constants.MetricOutputFailedTotal+"{"+constants.LabelSink+"=%q} %d\n", escapeLabel(output.Sink), output.Failed)

	fmt.Fprintf(b, "# HELP %s 队列满被丢弃的消息数\n", constants.MetricOutputDroppedTotal)
	fmt.Fprintf(b, "# TYPE %s counter\n", constants.MetricOutputDroppedTotal)
	fmt.Fprintf(b, constants.MetricOutputDroppedTotal+"{"+constants.LabelSink+"=%q} %d\n", escapeLabel(output.Sink), output.Dropped)
}

// escapeLabel 转义 Prometheus 标签值（与单机指标出口共用同一份实现）
func escapeLabel(v string) string {
	return statistics.EscapePromLabel(v)
}
