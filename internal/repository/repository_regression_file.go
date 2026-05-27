/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_regression_file.go
 * @Description: 证据回归库文件仓储：每个回归规格一个 JSON 文件
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
)

const regressionDirName = "regressions"

// DefaultRegressionDir 默认回归库目录：GO_STRESS_REGRESSION_DIR 可覆盖
//
// [EN] Default regression library directory, overridable via GO_STRESS_REGRESSION_DIR.
func DefaultRegressionDir() string {
	if dir := strings.TrimSpace(os.Getenv("GO_STRESS_REGRESSION_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return regressionDirName
	}
	return filepath.Join(home, ".go-stress", regressionDirName)
}

// RegressionStore 回归库存储：每个规格一个 JSON 文件
//
// [EN] File-backed regression store: one JSON file per spec.
type RegressionStore struct {
	dir string
	mu  sync.Mutex
}

// NewRegressionStore 创建回归库存储；dir 为空时用默认目录
//
// [EN] Creates a regression store; empty dir falls back to the default directory.
func NewRegressionStore(dir string) *RegressionStore {
	if strings.TrimSpace(dir) == "" {
		dir = DefaultRegressionDir()
	}
	return &RegressionStore{dir: dir}
}

// validateRegressionID 防止路径穿越
func validateRegressionID(id string) error {
	id = strings.TrimSpace(id)
	if id == "" || strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return fmt.Errorf("非法回归规格 ID")
	}
	return nil
}

// Save 保存回归规格；同 ID 覆盖
func (s *RegressionStore) Save(spec model.RegressionSpec) (model.RegressionSpec, error) {
	if err := validateRegressionID(spec.ID); err != nil {
		return model.RegressionSpec{}, err
	}
	if strings.TrimSpace(spec.URL) == "" {
		return model.RegressionSpec{}, fmt.Errorf("回归规格缺少 URL")
	}
	if spec.CreatedAt.IsZero() {
		spec.CreatedAt = time.Now()
	}
	if spec.ExpectedStatus <= 0 {
		spec.ExpectedStatus = http.StatusOK
	}
	if spec.EvidenceLevel == "" {
		spec.EvidenceLevel = "L4"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return model.RegressionSpec{}, fmt.Errorf("创建回归库目录失败: %w", err)
	}
	data, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return model.RegressionSpec{}, fmt.Errorf("序列化回归规格失败: %w", err)
	}
	path := filepath.Join(s.dir, spec.ID+".json")
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return model.RegressionSpec{}, fmt.Errorf("写入回归规格失败: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return model.RegressionSpec{}, fmt.Errorf("保存回归规格失败: %w", err)
	}
	return spec, nil
}

// SaveAll 批量保存并返回保存后的规格
func (s *RegressionStore) SaveAll(specs []model.RegressionSpec) ([]model.RegressionSpec, error) {
	out := make([]model.RegressionSpec, 0, len(specs))
	for _, spec := range specs {
		saved, err := s.Save(spec)
		if err != nil {
			return out, err
		}
		out = append(out, saved)
	}
	return out, nil
}

// Get 读取单个规格
func (s *RegressionStore) Get(id string) (model.RegressionSpec, error) {
	if err := validateRegressionID(id); err != nil {
		return model.RegressionSpec{}, err
	}
	data, err := os.ReadFile(filepath.Join(s.dir, id+".json"))
	if err != nil {
		return model.RegressionSpec{}, fmt.Errorf("回归规格不存在: %s", id)
	}
	var spec model.RegressionSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		return model.RegressionSpec{}, fmt.Errorf("解析回归规格失败: %w", err)
	}
	return spec, nil
}

// List 列出全部规格，按创建时间倒序
func (s *RegressionStore) List() ([]model.RegressionSpec, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []model.RegressionSpec{}, nil
		}
		return nil, fmt.Errorf("读取回归库失败: %w", err)
	}
	out := make([]model.RegressionSpec, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(s.dir, entry.Name()))
		if readErr != nil {
			continue
		}
		var spec model.RegressionSpec
		if json.Unmarshal(data, &spec) != nil {
			continue
		}
		out = append(out, spec)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// Delete 删除规格
func (s *RegressionStore) Delete(id string) error {
	if err := validateRegressionID(id); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	path := filepath.Join(s.dir, id+".json")
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("回归规格不存在: %s", id)
	}
	return os.Remove(path)
}
