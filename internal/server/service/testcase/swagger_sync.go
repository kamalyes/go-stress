/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\testcase\swagger_sync.go
 * @Description: Swagger 定时导入的同步执行与调度循环
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"context"
	"fmt"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/internal/server/service/swagger"
	"gopkg.in/yaml.v3"
)

const swaggerScheduleTick = 30 * time.Second

// StartSwaggerScheduler 启动定时同步循环（阻塞，由调用方放进 goroutine）
func (s *Service) StartSwaggerScheduler(ctx context.Context) {
	ticker := time.NewTicker(swaggerScheduleTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.runDueSwaggerSchedules(ctx)
		}
	}
}

// runDueSwaggerSchedules 执行到期的定时导入任务
func (s *Service) runDueSwaggerSchedules(ctx context.Context) {
	if s.swaggerSchedules == nil || s.store == nil {
		return
	}
	for _, item := range s.swaggerSchedules.List() {
		if !item.Enabled || item.IntervalMinutes <= 0 {
			continue
		}
		if time.Since(item.LastRunAt) < time.Duration(item.IntervalMinutes)*time.Minute {
			continue
		}
		if _, running := s.swaggerSyncs.LoadOrStore(item.ID, true); running {
			continue
		}
		go func(task model.SwaggerSchedule) {
			defer s.swaggerSyncs.Delete(task.ID)
			if err := s.syncSwaggerSchedule(ctx, task.ID); err != nil && s.logger != nil {
				s.logger.WarnKV("定时导入失败", "schedule", task.ID, "url", task.SourceURL, "error", err)
			}
		}(*item)
	}
}

// syncSwaggerSchedule 立即同步一次：重新拉取文档并覆盖目标用例正文
func (s *Service) syncSwaggerSchedule(ctx context.Context, id string) error {
	if s.swaggerSchedules == nil || s.store == nil {
		return fmt.Errorf("用例库不可用")
	}
	item, ok := s.swaggerSchedules.Get(id)
	if !ok {
		return fmt.Errorf("定时导入任务不存在: %s", id)
	}
	data, err := config.LoadSwaggerSource(item.SourceURL, swagger.SwaggerFetchTimeout)
	if err == nil {
		err = s.syncSwaggerContent(item, data)
	}
	s.swaggerSchedules.MarkRun(id, err)
	return err
}

// syncSwaggerContent 解析文档并写回用例
func (s *Service) syncSwaggerContent(item *model.SwaggerSchedule, data []byte) error {
	result, err := config.ImportSwagger(data, config.SwaggerImportOptions{
		BaseURL:   item.BaseURL,
		Filter:    item.Filter,
		SourceURL: item.SourceURL,
	})
	if err != nil {
		return fmt.Errorf("解析接口文档失败: %w", err)
	}
	text, err := yaml.Marshal(result.Config)
	if err != nil {
		return fmt.Errorf("生成用例失败: %w", err)
	}
	name, folder, folderID, tags, description, ok := s.store.CaseMetaForSync(item.CaseID)
	if !ok {
		return fmt.Errorf("目标用例不存在: %s", item.CaseID)
	}
	// 沿用原用例的目录与元数据，只替换正文
	return s.store.UpdateCaseContent(item.CaseID, name, folder, folderID, tags, description, string(text))
}
