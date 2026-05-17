/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\model\model_plan_domain.go
 * @Description: 计划领域投影：阶段、触发方式与最近运行摘要（仓储与领域共用同一表示）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import "time"

// PlanStage 计划中的一个阶段
//
// 阶段内的用例按顺序串行执行；并发、时长、请求数是这一阶段的覆盖值，
// 留空表示沿用用例自身的配置
type PlanStage struct {
	Name            string   `json:"name"`
	Cases           []string `json:"cases"`                       // case_id 列表，按顺序执行
	Concurrency     uint64   `json:"concurrency,omitempty"`       // 覆盖用例并发
	DurationSeconds int      `json:"duration_seconds,omitempty"`  // 覆盖用例时长（秒）
	Requests        uint64   `json:"requests,omitempty"`          // 覆盖用例请求数，优先于时长
	ContinueOnError bool     `json:"continue_on_error,omitempty"` // 用例失败后是否继续
	PauseSeconds    int      `json:"pause_seconds,omitempty"`     // 阶段结束后等待多久再进入下一阶段
}

// PlanTrigger 计划触发方式
type PlanTrigger struct {
	Mode            string `json:"mode"`                       // manual / interval / cron
	IntervalSeconds int    `json:"interval_seconds,omitempty"` // interval 模式的间隔（秒）
	Cron            string `json:"cron,omitempty"`             // cron 模式的 5 段表达式（分 时 日 月 周）
}

// Plan 压测计划领域投影
type Plan struct {
	ID            string      `json:"id"`
	Name          string      `json:"name"`
	Description   string      `json:"description,omitempty"`
	FolderID      string      `json:"folder_id,omitempty"` // 所属目录：空串表示未分组
	Enabled       bool        `json:"enabled"`
	Environment   string      `json:"environment,omitempty"`    // 执行时套用的环境名（全局环境或用例内环境）
	ExecutionMode string      `json:"execution_mode,omitempty"` // sequential（阶段串行，默认）/ parallel（阶段并行）
	SlaveIDs      []string    `json:"slave_ids,omitempty"`      // 指定执行节点
	SlaveRegion   string      `json:"slave_region,omitempty"`   // 指定区域节点
	Stages        []PlanStage `json:"stages"`
	Trigger       PlanTrigger `json:"trigger"`
	CreatedAt     time.Time   `json:"created_at"`
	UpdatedAt     time.Time   `json:"updated_at"`
	LastRunAt     time.Time   `json:"last_run_at,omitempty"`
	NextRunAt     time.Time   `json:"next_run_at,omitempty"`
	LastRunIDs    []string    `json:"last_run_ids,omitempty"`
	Running       bool        `json:"running"`
	CurrentStage  string      `json:"current_stage,omitempty"`
	CurrentCase   string      `json:"current_case,omitempty"`
	LastError     string      `json:"last_error,omitempty"`
}

// Clone 复制一份计划，避免把内部状态直接交给调用方
func (p *Plan) Clone() *Plan {
	if p == nil {
		return nil
	}
	cp := *p
	cp.Stages = make([]PlanStage, len(p.Stages))
	for i, stage := range p.Stages {
		cp.Stages[i] = stage
		if len(stage.Cases) > 0 {
			cp.Stages[i].Cases = append([]string(nil), stage.Cases...)
		}
	}
	if len(p.LastRunIDs) > 0 {
		cp.LastRunIDs = append([]string(nil), p.LastRunIDs...)
	}
	if len(p.SlaveIDs) > 0 {
		cp.SlaveIDs = append([]string(nil), p.SlaveIDs...)
	}
	return &cp
}

// RunBrief 计划历史任务摘要
type RunBrief struct {
	TaskID    string `json:"task_id"`
	State     string `json:"state"`
	Target    string `json:"target,omitempty"`
	ReportURL string `json:"report_url,omitempty"`
}
