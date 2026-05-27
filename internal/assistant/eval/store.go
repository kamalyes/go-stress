/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\eval\store.go
 * @Description: 评测结果落盘：按 run ID 保存，支持列表、读取与最近一次查询
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package eval

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// dirName 评测结果目录名，与 llm.json 同放在 ~/.go-stress/ 下
const dirName = "evals"

// defaultDir 评测目录：GO_STRESS_EVAL_DIR 可覆盖
func defaultDir() string {
	if dir := strings.TrimSpace(os.Getenv("GO_STRESS_EVAL_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return dirName
	}
	return filepath.Join(home, ".go-stress", dirName)
}

// Store 评测结果存储：每个 run 一个 JSON 文件
type Store struct {
	dir string
}

// NewStore 创建评测存储；dir 为空时用默认目录
func NewStore(dir string) *Store {
	if strings.TrimSpace(dir) == "" {
		dir = defaultDir()
	}
	return &Store{dir: dir}
}

// Dir 存储目录
func (s *Store) Dir() string { return s.dir }

// Save 保存一次评测结果；同 ID 覆盖写入
func (s *Store) Save(run *Run) error {
	if run == nil || strings.TrimSpace(run.ID) == "" {
		return fmt.Errorf("评测结果缺少 ID")
	}
	if strings.ContainsAny(run.ID, `/\`) || strings.Contains(run.ID, "..") {
		return fmt.Errorf("非法评测 ID")
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("创建评测目录失败: %w", err)
	}
	data, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化评测结果失败: %w", err)
	}
	path := filepath.Join(s.dir, run.ID+".json")
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return fmt.Errorf("写入评测结果失败: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("保存评测结果失败: %w", err)
	}
	return nil
}

// Get 按 ID 读取评测结果
func (s *Store) Get(id string) (*Run, error) {
	id = strings.TrimSpace(id)
	if id == "" || strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return nil, fmt.Errorf("非法评测 ID")
	}
	data, err := os.ReadFile(filepath.Join(s.dir, id+".json"))
	if err != nil {
		return nil, fmt.Errorf("读取评测结果失败: %w", err)
	}
	var run Run
	if err := json.Unmarshal(data, &run); err != nil {
		return nil, fmt.Errorf("解析评测结果失败: %w", err)
	}
	return &run, nil
}

// List 列出评测结果，按创建时间倒序；limit<=0 返回全部
func (s *Store) List(limit int) ([]Run, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []Run{}, nil
		}
		return nil, fmt.Errorf("读取评测目录失败: %w", err)
	}
	runs := make([]Run, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(s.dir, entry.Name()))
		if readErr != nil {
			continue
		}
		var run Run
		if json.Unmarshal(data, &run) != nil {
			continue
		}
		runs = append(runs, run)
	}
	sort.SliceStable(runs, func(i, j int) bool {
		return runs[i].CreatedAt.After(runs[j].CreatedAt)
	})
	if limit > 0 && len(runs) > limit {
		runs = runs[:limit]
	}
	return runs, nil
}

// Latest 取最近一次评测结果；没有时返回 nil
func (s *Store) Latest() *Run {
	runs, err := s.List(1)
	if err != nil || len(runs) == 0 {
		return nil
	}
	return &runs[0]
}
