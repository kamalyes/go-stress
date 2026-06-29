/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_update_file.go
 * @Description: 控制台更新记录文件仓储：追加、倒序读取并保留最近 100 条
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
)

// DefaultUpdateRecordsPath 默认更新记录路径：GO_STRESS_UPDATE_RECORDS 可覆盖
//
// [EN] Default update record path, overridable via GO_STRESS_UPDATE_RECORDS.
func DefaultUpdateRecordsPath() string {
	if path := strings.TrimSpace(os.Getenv("GO_STRESS_UPDATE_RECORDS")); path != "" {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".go-stress", "update-records.json")
}

// UpdateRecordStore 更新记录存储
//
// [EN] File-backed update record store.
type UpdateRecordStore struct {
	mu   sync.Mutex
	path string
}

// NewUpdateRecordStore 创建更新记录存储
//
// [EN] Creates an update record store at the given path.
func NewUpdateRecordStore(path string) *UpdateRecordStore {
	return &UpdateRecordStore{path: path}
}

// Append 追加一条更新记录并落盘
func (s *UpdateRecordStore) Append(record model.UpdateRecord) error {
	if s == nil || s.path == "" {
		return nil
	}
	if record.At.IsZero() {
		record.At = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	records := s.loadLocked()
	records = append(records, record)
	if len(records) > 100 {
		records = records[len(records)-100:]
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0o600)
}

// List 读取更新记录，按时间倒序
func (s *UpdateRecordStore) List() []model.UpdateRecord {
	if s == nil || s.path == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	records := s.loadLocked()
	for i, j := 0, len(records)-1; i < j; i, j = i+1, j-1 {
		records[i], records[j] = records[j], records[i]
	}
	return records
}

// loadLocked 读取记录文件；损坏或不存在时返回空
func (s *UpdateRecordStore) loadLocked() []model.UpdateRecord {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return nil
	}
	var records []model.UpdateRecord
	if json.Unmarshal(data, &records) != nil {
		return nil
	}
	return records
}
