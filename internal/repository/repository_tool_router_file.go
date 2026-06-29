/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_tool_router_file.go
 * @Description: 工具路由统计文件仓储：按名称排序落盘，读取时忽略损坏文件
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kamalyes/go-stress/internal/model"
)

// DefaultToolRouterPath 默认统计落盘路径：GO_STRESS_TOOL_ROUTER 可覆盖
//
// [EN] Default tool router stats path, overridable via GO_STRESS_TOOL_ROUTER.
func DefaultToolRouterPath() string {
	if path := strings.TrimSpace(os.Getenv("GO_STRESS_TOOL_ROUTER")); path != "" {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".go-stress", "tool-router.json")
}

// ToolRouterStore 工具路由统计文件仓储；path 为空时只保存在内存
//
// [EN] File-backed tool router stats store; empty path keeps stats in memory only.
type ToolRouterStore struct {
	path string
}

// NewToolRouterStore 创建工具路由统计仓储
//
// [EN] Creates a tool router stats store.
func NewToolRouterStore(path string) *ToolRouterStore {
	return &ToolRouterStore{path: path}
}

// Load 从磁盘加载统计；文件不存在或损坏时返回空
//
// [EN] Loads stats from disk; missing or corrupt files yield an empty map.
func (s *ToolRouterStore) Load() map[string]*model.ToolStat {
	out := map[string]*model.ToolStat{}
	if s == nil || s.path == "" {
		return out
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return out
	}
	var items []*model.ToolStat
	if json.Unmarshal(data, &items) != nil {
		return out
	}
	for _, item := range items {
		if item == nil || item.Name == "" {
			continue
		}
		out[item.Name] = item
	}
	return out
}

// Save 落盘统计；写失败不影响主流程
//
// [EN] Persists stats to disk; write failures do not block the main flow.
func (s *ToolRouterStore) Save(stats map[string]*model.ToolStat) {
	if s == nil || s.path == "" {
		return
	}
	items := make([]*model.ToolStat, 0, len(stats))
	for _, stat := range stats {
		items = append(items, stat)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return
	}
	_ = os.WriteFile(s.path, data, 0o600)
}
