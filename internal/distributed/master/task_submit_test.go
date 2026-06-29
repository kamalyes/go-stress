/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 16:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 16:10:00
 * @FilePath: \go-stress\internal\distributed\master\task_submit_test.go
 * @Description: 测试 task_submit.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
)

// TestTaskDurationSeconds 任务时长优先取显式 duration，其次 stages 总时长，最后按请求数估算
func TestTaskDurationSeconds(t *testing.T) {
	stages := &config.AdvancedConfig{Stages: []config.Stage{
		{Duration: 2 * time.Minute, TargetQPS: 100},
		{Duration: 5 * time.Minute, TargetQPS: 1000},
	}}
	assert.Equal(t, 420, taskDurationSeconds(&config.Config{
		Concurrency: 10,
		Advanced:    stages,
	}), "仅 stages 时应取各有效阶段之和")

	assert.Equal(t, 30, taskDurationSeconds(&config.Config{
		Duration: 30 * time.Second,
		Advanced: stages,
	}), "显式 duration 优先于 stages")

	assert.Equal(t, 5, taskDurationSeconds(&config.Config{
		Concurrency: 10,
		Requests:    50,
	}), "按请求数估算时长")

	assert.Equal(t, 0, taskDurationSeconds(nil))
}
