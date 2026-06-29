/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\model\model_dw.go
 * @Description: 维度事实层模型（dw）：用例/计划/节点维度、运行事实、分钟序列与计划日汇总
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import (
	"time"

	proto "github.com/kamalyes/go-stress/apis"
)

// DimCaseModel 用例维度（dw.dim_case）
//
// 维度只留「分析要用的标签」，用例内容仍在用例库，避免事实表被大字段拖慢
type DimCaseModel struct {
	CaseID     string    `gorm:"column:case_id;type:text;primaryKey;comment:用例ID" json:"case_id"`
	Name       string    `gorm:"column:name;type:text;not null;comment:用例名称" json:"name"`
	FolderPath string    `gorm:"column:folder_path;type:text;comment:目录路径" json:"folder_path"`
	Entry      string    `gorm:"column:entry;type:text;comment:入口脚本路径" json:"entry"`
	UpdatedAt  time.Time `gorm:"column:updated_at;not null;comment:更新时间" json:"updated_at"`
}

// TableName 指定表名 | [EN] Table name
func (DimCaseModel) TableName() string { return SchemaDW + ".dim_case" }

// TableComment 指定表注释 | [EN] Table comment
func (DimCaseModel) TableComment() string { return "用例维度表" }

// DimPlanModel 计划维度（dw.dim_plan）
type DimPlanModel struct {
	PlanID     string    `gorm:"column:plan_id;type:text;primaryKey;comment:计划ID" json:"plan_id"`
	Name       string    `gorm:"column:name;type:text;not null;comment:计划名称" json:"name"`
	FolderPath string    `gorm:"column:folder_path;type:text;comment:目录路径" json:"folder_path"`
	UpdatedAt  time.Time `gorm:"column:updated_at;not null;comment:更新时间" json:"updated_at"`
}

// TableName 指定表名 | [EN] Table name
func (DimPlanModel) TableName() string { return SchemaDW + ".dim_plan" }

// TableComment 指定表注释 | [EN] Table comment
func (DimPlanModel) TableComment() string { return "计划维度表" }

// DimSlaveModel 节点维度（dw.dim_slave）
type DimSlaveModel struct {
	SlaveID   string    `gorm:"column:slave_id;type:text;primaryKey;comment:节点ID" json:"slave_id"`
	Hostname  string    `gorm:"column:hostname;type:text;comment:主机名" json:"hostname"`
	IP        string    `gorm:"column:ip;type:text;comment:IP地址" json:"ip"`
	Region    string    `gorm:"column:region;type:text;comment:区域" json:"region"`
	CPUCores  int       `gorm:"column:cpu_cores;not null;default:0;comment:CPU核数" json:"cpu_cores"`
	Memory    int64     `gorm:"column:memory;not null;default:0;comment:内存容量（字节）" json:"memory"`
	Version   string    `gorm:"column:version;type:text;comment:版本号" json:"version"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null;comment:更新时间" json:"updated_at"`
}

// TableName 指定表名 | [EN] Table name
func (DimSlaveModel) TableName() string { return SchemaDW + ".dim_slave" }

// TableComment 指定表注释 | [EN] Table comment
func (DimSlaveModel) TableComment() string { return "节点维度表" }

// FactRunModel 一次运行的度量（dw.fact_run）：任务跑完写一行，只追加不更新
type FactRunModel struct {
	RunID           string     `gorm:"column:run_id;type:text;primaryKey;comment:运行ID（任务ID）" json:"run_id"`
	PlanID          string     `gorm:"column:plan_id;type:text;index;comment:所属计划ID" json:"plan_id"`
	CaseID          string     `gorm:"column:case_id;type:text;index;comment:用例ID" json:"case_id"`
	Protocol        string     `gorm:"column:protocol;type:text;comment:协议类型" json:"protocol"`
	Target          string     `gorm:"column:target;type:text;comment:压测目标" json:"target"`
	State           string     `gorm:"column:state;type:text;not null;comment:运行状态" json:"state"`
	TotalRequests   int64      `gorm:"column:total_requests;not null;default:0;comment:总请求数" json:"total_requests"`
	SuccessRequests int64      `gorm:"column:success_requests;not null;default:0;comment:成功请求数" json:"success_requests"`
	FailedRequests  int64      `gorm:"column:failed_requests;not null;default:0;comment:失败请求数" json:"failed_requests"`
	QPS             float64    `gorm:"column:qps;not null;default:0;comment:平均QPS" json:"qps"`
	AvgLatency      float64    `gorm:"column:avg_latency;not null;default:0;comment:平均延迟（毫秒）" json:"avg_latency"`
	P95Latency      float64    `gorm:"column:p95_latency;not null;default:0;comment:P95延迟（毫秒）" json:"p95_latency"`
	P99Latency      float64    `gorm:"column:p99_latency;not null;default:0;comment:P99延迟（毫秒）" json:"p99_latency"`
	SlaveCount      int        `gorm:"column:slave_count;not null;default:0;comment:参与节点数" json:"slave_count"`
	StartedAt       *time.Time `gorm:"column:started_at;comment:开始时间" json:"started_at"`
	CompletedAt     *time.Time `gorm:"column:completed_at;comment:结束时间" json:"completed_at"`
	IngestedAt      time.Time  `gorm:"column:ingested_at;not null;comment:入仓时间" json:"ingested_at"`
}

// TableName 指定表名 | [EN] Table name
func (FactRunModel) TableName() string { return SchemaDW + ".fact_run" }

// TableComment 指定表注释 | [EN] Table comment
func (FactRunModel) TableComment() string { return "运行事实表" }

// FactRunFromRun 由任务、聚合结果与运行记录构造运行事实
func FactRunFromRun(task *proto.Task, stats *proto.AggregatedStats, rec *proto.RunRecord) FactRunModel {
	return FactRunModel{
		RunID:           task.GetId(),
		PlanID:          task.GetMetadata()["plan_id"],
		CaseID:          task.GetMetadata()["case_id"],
		Protocol:        task.GetProtocol(),
		Target:          task.GetTarget(),
		State:           task.GetState().String(),
		TotalRequests:   stats.GetTotalRequests(),
		SuccessRequests: stats.GetSuccessRequests(),
		FailedRequests:  stats.GetFailedRequests(),
		QPS:             stats.GetTotalQps(),
		AvgLatency:      stats.GetAvgLatency(),
		P95Latency:      stats.GetP95Latency(),
		P99Latency:      stats.GetP99Latency(),
		SlaveCount:      len(rec.GetSlaves()),
		StartedAt:       TimePtr(ProtoTimeToTime(rec.GetStartedAt())),
		CompletedAt:     TimePtr(ProtoTimeToTime(rec.GetCompletedAt())),
	}
}

// FactRunMinuteModel 运行内的分钟级时间序列（dw.fact_run_minute）
//
// 趋势图只需要分钟粒度：更细的采样点在 Slave 侧就地聚合，
// 事实表按 bucket 排序即可画出曲线，不必扫原始采样
type FactRunMinuteModel struct {
	RunID      string    `gorm:"column:run_id;type:text;primaryKey;comment:运行ID（任务ID）" json:"run_id"`
	Bucket     time.Time `gorm:"column:bucket;type:timestamptz;primaryKey;comment:时间桶（分钟）" json:"bucket"`
	Requests   int64     `gorm:"column:requests;not null;default:0;comment:桶内请求数" json:"requests"`
	Errors     int64     `gorm:"column:errors;not null;default:0;comment:桶内失败数" json:"errors"`
	QPS        float64   `gorm:"column:qps;not null;default:0;comment:桶内QPS" json:"qps"`
	AvgLatency float64   `gorm:"column:avg_latency;not null;default:0;comment:桶内平均延迟（毫秒）" json:"avg_latency"`
	P95Latency float64   `gorm:"column:p95_latency;not null;default:0;comment:桶内P95延迟（毫秒）" json:"p95_latency"`
	P99Latency float64   `gorm:"column:p99_latency;not null;default:0;comment:桶内P99延迟（毫秒）" json:"p99_latency"`
}

// TableName 指定表名 | [EN] Table name
func (FactRunMinuteModel) TableName() string { return SchemaDW + ".fact_run_minute" }

// TableComment 指定表注释 | [EN] Table comment
func (FactRunMinuteModel) TableComment() string { return "运行分钟级事实表" }

// AggPlanDailyModel 计划日汇总（dw.agg_plan_daily）
type AggPlanDailyModel struct {
	StatDate   time.Time `gorm:"column:stat_date;type:date;primaryKey;comment:统计日期" json:"stat_date"`
	PlanID     string    `gorm:"column:plan_id;type:text;primaryKey;comment:计划ID" json:"plan_id"`
	Runs       int64     `gorm:"column:runs;not null;default:0;comment:运行次数" json:"runs"`
	FailedRuns int64     `gorm:"column:failed_runs;not null;default:0;comment:失败运行次数" json:"failed_runs"`
	TotalReqs  int64     `gorm:"column:total_requests;not null;default:0;comment:总请求数" json:"total_requests"`
	FailedReqs int64     `gorm:"column:failed_requests;not null;default:0;comment:失败请求数" json:"failed_requests"`
	AvgQPS     float64   `gorm:"column:avg_qps;not null;default:0;comment:平均QPS" json:"avg_qps"`
	AvgLatency float64   `gorm:"column:avg_latency;not null;default:0;comment:平均延迟（毫秒）" json:"avg_latency"`
	MaxP99     float64   `gorm:"column:max_p99;not null;default:0;comment:P99延迟峰值（毫秒）" json:"max_p99"`
}

// TableName 指定表名 | [EN] Table name
func (AggPlanDailyModel) TableName() string { return SchemaDW + ".agg_plan_daily" }

// TableComment 指定表注释 | [EN] Table comment
func (AggPlanDailyModel) TableComment() string { return "计划日汇总表" }
