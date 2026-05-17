/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\constants\metrics.go
 * @Description: Prometheus 指标名与标签名常量：采集与渲染共用同一份口径
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package constants

// Prometheus 指标前缀与通用标签
//
// [EN] Prometheus metric prefix and shared label names.
const (
	MetricPrefix = "go_stress_"

	LabelState     = "state"
	LabelSlaveID   = "slave_id"
	LabelRegion    = "region"
	LabelRunID     = "run_id"
	LabelQuantile  = "quantile"
	LabelProtocol  = "protocol"
	LabelTarget    = "target"
	LabelSpecHash  = "spec_hash"
	LabelSink      = "sink"
	LabelStatus    = "status"
	LabelPlanID    = "plan_id"
	LabelStage     = "stage"
	LabelCaseID    = "case_id"
	LabelTaskID    = "task_id"
	LabelOperation = "operation"
)

// Master 侧指标名
//
// [EN] Metric names rendered by master.
const (
	MetricSlavesTotal              = MetricPrefix + "slaves_total"
	MetricSlaveHeartbeatAgeSeconds = MetricPrefix + "slave_heartbeat_age_seconds"
	MetricTasksTotal               = MetricPrefix + "tasks_total"
	MetricRunRequestsTotal         = MetricPrefix + "run_requests_total"
	MetricRunSuccessTotal          = MetricPrefix + "run_success_total"
	MetricRunFailedTotal           = MetricPrefix + "run_failed_total"
	MetricRunQPS                   = MetricPrefix + "run_qps"
	MetricRunLatencySeconds        = MetricPrefix + "run_latency_seconds"
	MetricRunInfo                  = MetricPrefix + "run_info"
	MetricRunExpectedQPS           = MetricPrefix + "run_expected_qps"
	MetricOutputProducedTotal      = MetricPrefix + "output_produced_total"
	MetricOutputFailedTotal        = MetricPrefix + "output_failed_total"
	MetricOutputDroppedTotal       = MetricPrefix + "output_dropped_total"
)
