/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\distributed\master\swagger_store.go
 * @Description: Swagger 定时导入任务：任务持久化与到点同步用例正文
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package swagger

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/model"
)

const (
	// SwaggerFetchTimeout 拉取文档 URL 的超时：文档站偶尔慢，但不该把请求挂住
	SwaggerFetchTimeout = 20 * time.Second
	// swaggerScheduleMinInterval 定时导入的最小间隔，避免误填成 0 后打成死循环
	swaggerScheduleMinInterval = 5
	// swaggerScheduleFile 定时导入任务落盘文件名（与用例库同目录）
	swaggerScheduleFile = "swagger-schedules.json"
)

// StorePath 返回定时任务的落盘路径（与用例库同目录）
//
// [EN] Returns the snapshot path of schedules, placed beside the case library.
func StorePath(casesDir string) string {
	return filepath.Join(casesDir, swaggerScheduleFile)
}

// SwaggerScheduleStore 定时导入任务存储
//
// 任务数量少、读写都在 Master 进程内，用一个 JSON 文件足够；
// 与用例库放在同一目录，备份/迁移时任务跟着用例一起走
type SwaggerScheduleStore struct {
	path   string
	logger logger.ILogger

	mu    sync.RWMutex
	items map[string]*model.SwaggerSchedule
}

// NewSwaggerScheduleStore 创建定时导入任务存储
func NewSwaggerScheduleStore(path string, log logger.ILogger) *SwaggerScheduleStore {
	s := &SwaggerScheduleStore{
		path:   path,
		logger: log,
		items:  make(map[string]*model.SwaggerSchedule),
	}
	s.load()
	return s
}

// load 启动时载入任务
func (s *SwaggerScheduleStore) load() {
	if s.path == "" {
		return
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		if !os.IsNotExist(err) {
			s.logger.WarnKV("定时导入任务载入失败", "path", s.path, "error", err)
		}
		return
	}
	var items []*model.SwaggerSchedule
	if err := json.Unmarshal(data, &items); err != nil {
		s.logger.WarnKV("定时导入任务解析失败", "path", s.path, "error", err)
		return
	}
	for _, item := range items {
		if item == nil || item.ID == "" {
			continue
		}
		s.items[item.ID] = item
	}
	s.logger.InfoKV("定时导入任务已载入", "count", len(s.items))
}

// flush 覆盖写入任务列表
func (s *SwaggerScheduleStore) flush() {
	if s.path == "" {
		return
	}
	items := make([]*model.SwaggerSchedule, 0, len(s.items))
	for _, item := range s.items {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].CreatedAt.Before(items[j].CreatedAt) })
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		s.logger.WarnKV("定时导入任务序列化失败", "error", err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		s.logger.WarnKV("创建定时导入任务目录失败", "path", s.path, "error", err)
		return
	}
	if err := os.WriteFile(s.path, data, 0o644); err != nil {
		s.logger.WarnKV("定时导入任务落盘失败", "path", s.path, "error", err)
	}
}

// List 返回全部任务，按创建时间排序
func (s *SwaggerScheduleStore) List() []*model.SwaggerSchedule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*model.SwaggerSchedule, 0, len(s.items))
	for _, item := range s.items {
		cp := *item
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// Get 查询单个任务
func (s *SwaggerScheduleStore) Get(id string) (*model.SwaggerSchedule, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.items[id]
	if !ok {
		return nil, false
	}
	cp := *item
	return &cp, true
}

// Create 新建任务
func (s *SwaggerScheduleStore) Create(req *consolepb.CreateSwaggerScheduleRequest) (*consolepb.SwaggerSchedule, error) {
	sourceURL := strings.TrimSpace(req.GetSourceUrl())
	caseID := strings.TrimSpace(req.GetCaseId())
	if sourceURL == "" {
		return nil, fmt.Errorf("文档地址不能为空")
	}
	if caseID == "" {
		return nil, fmt.Errorf("目标用例不能为空")
	}
	interval := int(req.GetIntervalMinutes())
	if interval < swaggerScheduleMinInterval {
		interval = swaggerScheduleMinInterval
	}
	now := time.Now()
	item := &model.SwaggerSchedule{
		ID:              newID("swsched"),
		Name:            strings.TrimSpace(req.GetName()),
		SourceURL:       sourceURL,
		BaseURL:         strings.TrimSpace(req.GetBaseUrl()),
		Filter:          strings.TrimSpace(req.GetFilter()),
		CaseID:          caseID,
		IntervalMinutes: interval,
		Enabled:         true,
		LastRunAt:       now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if item.Name == "" {
		item.Name = item.SourceURL
	}

	s.mu.Lock()
	s.items[item.ID] = item
	s.flush()
	cp := *item
	s.mu.Unlock()
	return cp.ToPB(), nil
}

// Delete 删除任务
func (s *SwaggerScheduleStore) Delete(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items[id]; !ok {
		return false
	}
	delete(s.items, id)
	s.flush()
	return true
}

// MarkRun 记录本次同步结果
func (s *SwaggerScheduleStore) MarkRun(id string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[id]
	if !ok {
		return
	}
	item.LastRunAt = time.Now()
	item.UpdatedAt = item.LastRunAt
	if err != nil {
		item.LastError = err.Error()
	} else {
		item.LastError = ""
	}
	s.flush()
}
