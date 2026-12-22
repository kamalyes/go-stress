/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\run.go
 * @Description: 用例试跑：加载配置、覆盖参数、建任务并可选立即启动
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"fmt"
	"strings"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
)

// Run 用用例配置创建任务，可选立即启动
//
// 覆盖参数不改用例本身；「只压一个接口」会连同它的 depends_on 依赖链一起保留。
//
// [EN] Creates a task from the case config with optional immediate start. Overrides never modify
// [EN] the stored case, and apiName keeps only that API together with its depends_on chain.
func (s *Store) Run(req *consolepb.RunCaseRequest, runtime TaskRuntime) (*consolepb.RunCaseResponse, error) {
	if runtime == nil {
		return nil, fmt.Errorf("调度器不可用")
	}
	id := req.GetCaseId()
	c, ok := s.Get(id)
	if !ok {
		return nil, fmt.Errorf("用例不存在: %s", id)
	}
	entry, err := s.EntryPath(id)
	if err != nil {
		return nil, err
	}
	cfg, err := config.NewLoader().WithLogger(s.logger).LoadFromFile(entry)
	if err != nil {
		return nil, fmt.Errorf("用例预检失败: %w", err)
	}
	// 试跑覆盖：用例里的并发/时长是常用值，临时调参不该改用例本身
	// 覆盖时长/请求数时同步处理 advanced.stages，避免执行器按用例阶梯时长重新折算
	// [EN] Apply run overrides; duration/requests also adjust advanced.stages so the
	// executor does not recompute the case's original staged duration.
	config.ApplyStageOverride(cfg, uint64(req.GetConcurrency()), int(req.GetDurationSeconds()), uint64(req.GetRequests()))
	if name := strings.TrimSpace(req.GetApiName()); name != "" {
		if err := FilterAPIsByName(cfg, name); err != nil {
			return nil, err
		}
	}

	task, err := runtime.BuildTask(cfg)
	if err != nil {
		return nil, fmt.Errorf("生成任务失败: %w", err)
	}
	if task.Metadata == nil {
		task.Metadata = map[string]string{}
	}
	task.Metadata["case_id"] = c.ID
	task.Metadata["case_name"] = c.Name

	if err := runtime.SubmitTask(task); err != nil {
		return nil, fmt.Errorf("创建任务失败: %w", err)
	}
	runtime.ObserveRun(task)
	s.MarkRun(c.ID, task.Id)

	result := &consolepb.RunCaseResponse{CaseId: c.ID, TaskId: task.Id}
	if req.GetStart() {
		if err := runtime.StartTask(task.Id, req.GetSlaveIds(), req.GetSlaveRegion()); err != nil {
			// 任务已提交到队列但没启动成功：保留任务并回传提示，由调用方决定是否重试
			result.Warning = fmt.Sprintf("任务已创建，但启动失败: %v", err)
			return result, nil
		}
		result.Started = true
	}
	return result, nil
}
