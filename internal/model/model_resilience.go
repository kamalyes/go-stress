/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\model\model_resilience.go
 * @Description: 长稳韧性领域模型：策略配置与断点快照
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import "time"

// ResiliencePolicy 长稳策略配置
//
// PauseWindows 用 HH:MM-HH:MM 表示谷时/峰时窗口，落在窗口内暂停压测；
// ResumeOnRestart 开启后，重启时从断点继续剩余量；MaxAttempts 限制原地重启次数
//
// [EN] Long-running resilience policy: pause windows, checkpoint resume and restart attempts.
type ResiliencePolicy struct {
	CheckpointIntervalSeconds int      `json:"checkpoint_interval_seconds,omitempty" yaml:"checkpoint_interval_seconds,omitempty"`
	PauseWindows              []string `json:"pause_windows,omitempty" yaml:"pause_windows,omitempty"`
	ResumeOnRestart           bool     `json:"resume_on_restart,omitempty" yaml:"resume_on_restart,omitempty"`
	MaxAttempts               int      `json:"max_attempts,omitempty" yaml:"max_attempts,omitempty"`
	MaxErrorRate              float64  `json:"max_error_rate,omitempty" yaml:"max_error_rate,omitempty"` // 错误率超过后暂停并等待恢复
}

// ResilienceCheckpoint 断点快照：记录已完成量与已耗时，用于重启后续压
//
// [EN] Checkpoint snapshot recording completed work and elapsed time for resume.
type ResilienceCheckpoint struct {
	TaskID            string    `json:"task_id"`
	PlanID            string    `json:"plan_id,omitempty"`
	TotalRequests     uint64    `json:"total_requests,omitempty"`
	CompletedRequests uint64    `json:"completed_requests"`
	ElapsedMS         int64     `json:"elapsed_ms"`
	Phase             string    `json:"phase"`
	PausedReason      string    `json:"paused_reason,omitempty"`
	Attempts          int       `json:"attempts"`
	StartedAt         time.Time `json:"started_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}
