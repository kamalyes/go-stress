/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_requirement_file.go
 * @Description: 需求评审文件仓储：按 ID 保存评审结果，支持列表、读取、状态更新与删除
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

const requirementDirName = "requirements"

// DefaultRequirementDir 默认评审目录：GO_STRESS_REQUIREMENT_DIR 可覆盖
//
// [EN] Default requirement review directory, overridable via GO_STRESS_REQUIREMENT_DIR.
func DefaultRequirementDir() string {
	if dir := strings.TrimSpace(os.Getenv("GO_STRESS_REQUIREMENT_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return requirementDirName
	}
	return filepath.Join(home, ".go-stress", requirementDirName)
}

// RequirementStore 需求评审存储：每次评审一个 JSON 文件
//
// [EN] File-backed requirement review store: one JSON file per review.
type RequirementStore struct {
	dir string
	mu  sync.Mutex
}

// NewRequirementStore 创建评审存储；dir 为空时用默认目录
//
// [EN] Creates a requirement store; empty dir falls back to the default directory.
func NewRequirementStore(dir string) *RequirementStore {
	if strings.TrimSpace(dir) == "" {
		dir = DefaultRequirementDir()
	}
	return &RequirementStore{dir: dir}
}

// Dir 存储目录
func (s *RequirementStore) Dir() string { return s.dir }

// validateRequirementID 防止路径穿越
func validateRequirementID(id string) error {
	id = strings.TrimSpace(id)
	if id == "" || strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return fmt.Errorf("非法评审 ID")
	}
	return nil
}

// Save 保存评审结果；同 ID 覆盖
func (s *RequirementStore) Save(review *model.RequirementReview) error {
	if review == nil {
		return fmt.Errorf("评审结果为空")
	}
	if err := validateRequirementID(review.ID); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("创建评审目录失败: %w", err)
	}
	if review.UpdatedAt.IsZero() {
		review.UpdatedAt = time.Now()
	}
	data, err := json.MarshalIndent(review, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化评审结果失败: %w", err)
	}
	path := filepath.Join(s.dir, review.ID+".json")
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return fmt.Errorf("写入评审结果失败: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("保存评审结果失败: %w", err)
	}
	return nil
}

// Get 按 ID 读取评审结果
func (s *RequirementStore) Get(id string) (*model.RequirementReview, error) {
	if err := validateRequirementID(id); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(filepath.Join(s.dir, id+".json"))
	if err != nil {
		return nil, fmt.Errorf("读取评审结果失败: %w", err)
	}
	var review model.RequirementReview
	if err := json.Unmarshal(data, &review); err != nil {
		return nil, fmt.Errorf("解析评审结果失败: %w", err)
	}
	return &review, nil
}

// List 列出评审结果，按更新时间倒序；limit<=0 返回全部
func (s *RequirementStore) List(limit int) ([]model.RequirementReview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []model.RequirementReview{}, nil
		}
		return nil, fmt.Errorf("读取评审目录失败: %w", err)
	}
	list := make([]model.RequirementReview, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(s.dir, entry.Name()))
		if readErr != nil {
			continue
		}
		var review model.RequirementReview
		if json.Unmarshal(data, &review) != nil {
			continue
		}
		list = append(list, review)
	}
	sort.SliceStable(list, func(i, j int) bool {
		return list[i].UpdatedAt.After(list[j].UpdatedAt)
	})
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

// MarkConverted 标记已转正式用例并记录生成的用例 ID
func (s *RequirementStore) MarkConverted(id string, caseIDs []string) (*model.RequirementReview, error) {
	review, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	review.Status = "converted"
	review.ConvertedCases = append(review.ConvertedCases, caseIDs...)
	review.UpdatedAt = time.Now()
	if err := s.Save(review); err != nil {
		return nil, err
	}
	return review, nil
}

// Delete 删除评审结果
func (s *RequirementStore) Delete(id string) error {
	if err := validateRequirementID(id); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	path := filepath.Join(s.dir, id+".json")
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("评审结果不存在: %s", id)
	}
	return os.Remove(path)
}
