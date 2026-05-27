/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_resilience_file.go
 * @Description: 长稳断点文件仓储：每个任务一个 JSON 快照，支持保存、读取、列表与删除
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
)

const checkpointDirName = "checkpoints"

// DefaultCheckpointDir 默认断点目录：GO_STRESS_CHECKPOINT_DIR 可覆盖
//
// [EN] Default checkpoint directory, overridable via GO_STRESS_CHECKPOINT_DIR.
func DefaultCheckpointDir() string {
	if dir := strings.TrimSpace(os.Getenv("GO_STRESS_CHECKPOINT_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return checkpointDirName
	}
	return filepath.Join(home, ".go-stress", checkpointDirName)
}

// ResilienceCheckpointStore 断点存储：每个任务一个 JSON 文件
//
// [EN] File-backed checkpoint store: one JSON file per task.
type ResilienceCheckpointStore struct {
	dir string
	mu  sync.Mutex
}

// NewResilienceCheckpointStore 创建断点存储；dir 为空时使用默认目录
//
// [EN] Creates a checkpoint store; empty dir falls back to the default directory.
func NewResilienceCheckpointStore(dir string) *ResilienceCheckpointStore {
	if strings.TrimSpace(dir) == "" {
		dir = DefaultCheckpointDir()
	}
	return &ResilienceCheckpointStore{dir: dir}
}

// validateCheckpointTaskID 防止路径穿越
func validateCheckpointTaskID(taskID string) error {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" || strings.ContainsAny(taskID, `/\`) || strings.Contains(taskID, "..") {
		return fmt.Errorf("非法任务 ID")
	}
	return nil
}

// Save 保存断点快照；保留已记录的 Attempts 与 StartedAt
func (s *ResilienceCheckpointStore) Save(checkpoint model.ResilienceCheckpoint) (model.ResilienceCheckpoint, error) {
	if err := validateCheckpointTaskID(checkpoint.TaskID); err != nil {
		return model.ResilienceCheckpoint{}, err
	}
	if checkpoint.Phase == "" {
		checkpoint.Phase = "running"
	}
	now := time.Now()
	if checkpoint.StartedAt.IsZero() {
		checkpoint.StartedAt = now
	}
	checkpoint.UpdatedAt = now
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return model.ResilienceCheckpoint{}, fmt.Errorf("创建断点目录失败: %w", err)
	}
	data, err := json.MarshalIndent(checkpoint, "", "  ")
	if err != nil {
		return model.ResilienceCheckpoint{}, fmt.Errorf("序列化断点失败: %w", err)
	}
	path := filepath.Join(s.dir, checkpoint.TaskID+".json")
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return model.ResilienceCheckpoint{}, fmt.Errorf("写入断点失败: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return model.ResilienceCheckpoint{}, fmt.Errorf("保存断点失败: %w", err)
	}
	return checkpoint, nil
}

// Get 读取断点
func (s *ResilienceCheckpointStore) Get(taskID string) (model.ResilienceCheckpoint, error) {
	if err := validateCheckpointTaskID(taskID); err != nil {
		return model.ResilienceCheckpoint{}, err
	}
	data, err := os.ReadFile(filepath.Join(s.dir, taskID+".json"))
	if err != nil {
		return model.ResilienceCheckpoint{}, fmt.Errorf("断点不存在: %s", taskID)
	}
	var checkpoint model.ResilienceCheckpoint
	if err := json.Unmarshal(data, &checkpoint); err != nil {
		return model.ResilienceCheckpoint{}, fmt.Errorf("解析断点失败: %w", err)
	}
	return checkpoint, nil
}

// List 列出全部断点，按更新时间倒序
func (s *ResilienceCheckpointStore) List() ([]model.ResilienceCheckpoint, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []model.ResilienceCheckpoint{}, nil
		}
		return nil, fmt.Errorf("读取断点目录失败: %w", err)
	}
	out := make([]model.ResilienceCheckpoint, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(s.dir, entry.Name()))
		if readErr != nil {
			continue
		}
		var checkpoint model.ResilienceCheckpoint
		if json.Unmarshal(data, &checkpoint) != nil {
			continue
		}
		out = append(out, checkpoint)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

// Delete 删除断点
func (s *ResilienceCheckpointStore) Delete(taskID string) error {
	if err := validateCheckpointTaskID(taskID); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	path := filepath.Join(s.dir, taskID+".json")
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("断点不存在: %s", taskID)
	}
	return os.Remove(path)
}
