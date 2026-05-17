/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_plans_file.go
 * @Description: 计划的本地 JSON 存储实现（单机试跑与单测用）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/model"
)

// planFileExt 计划文件扩展名
//
// [EN] Plan file extension.
const planFileExt = ".json"

// FilePlanRepository 一条计划一个 JSON 文件，写入走临时文件 + rename 原子替换
type FilePlanRepository struct {
	dir    string
	logger logger.ILogger
}

// NewFilePlanRepository 创建文件存储
//
// [EN] Creates the file-backed plan repository.
func NewFilePlanRepository(dir string, log logger.ILogger) *FilePlanRepository {
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	if dir == "" {
		return &FilePlanRepository{logger: log}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.WarnKV("创建计划目录失败，计划库不可用", "dir", dir, "error", err)
	}
	return &FilePlanRepository{dir: dir, logger: log}
}

// Location 计划根目录
//
// [EN] Reports the storage location.
func (r *FilePlanRepository) Location() string {
	if r.dir == "" {
		return "内存"
	}
	return r.dir
}

// Load 扫描目录载入全部计划
//
// [EN] Scans the directory and loads every plan.
func (r *FilePlanRepository) Load() ([]*model.Plan, error) {
	if r.dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]*model.Plan, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), planFileExt) {
			continue
		}
		path := filepath.Join(r.dir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var p model.Plan
		if err := json.Unmarshal(data, &p); err != nil {
			r.logger.WarnKV("计划文件损坏，已跳过", "path", path, "error", err)
			continue
		}
		if p.ID == "" {
			p.ID = strings.TrimSuffix(entry.Name(), planFileExt)
		}
		out = append(out, &p)
	}
	return out, nil
}

// Save 原子写入单个计划文件
//
// [EN] Atomically saves one plan file.
func (r *FilePlanRepository) Save(p *model.Plan) error {
	if r.dir == "" {
		return nil
	}
	// NextRunAt 是派生值：按当前时钟算出来的结果落盘，读回来只会是过期时间
	snapshot := p.Clone()
	snapshot.NextRunAt = time.Time{}
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化计划失败: %w", err)
	}
	if err := os.MkdirAll(r.dir, 0o755); err != nil {
		return fmt.Errorf("创建计划目录失败: %w", err)
	}
	target := filepath.Join(r.dir, p.ID+planFileExt)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("写入计划失败: %w", err)
	}
	if err := os.Rename(tmp, target); err != nil {
		return fmt.Errorf("保存计划失败: %w", err)
	}
	return nil
}

// Remove 删除单个计划文件
//
// [EN] Removes one plan file.
func (r *FilePlanRepository) Remove(id string) error {
	if r.dir == "" {
		return nil
	}
	if err := os.Remove(filepath.Join(r.dir, id+planFileExt)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("删除计划文件失败: %w", err)
	}
	return nil
}
