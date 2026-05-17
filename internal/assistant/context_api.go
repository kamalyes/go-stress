/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 12:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 12:00:00
 * @FilePath: \go-stress\assistant\context_api.go
 * @Description: 输入框 @ 上下文候选：列出工作目录内可引用的文件
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// maxContextFiles 候选文件上限，面板一次不需要列出整个仓库
	maxContextFiles = 80
	// maxContextDepth 目录深度上限，避免扫进深层的构建产物
	maxContextDepth = 4
)

// contextSkipDirs 这些目录不参与 @ 候选
var contextSkipDirs = map[string]bool{
	".git": true, "node_modules": true, "dist": true, "vendor": true,
	"runs": true, ".idea": true, ".vscode": true, "__pycache__": true,
}

// HandleContext GET /api/v1/assistant/context?q=keyword：输入框 @ 的候选文件
func (s *Service) HandleContext(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET"})
		return
	}
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	root := ""
	if s.tools != nil {
		root = s.tools.WorkDir()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"root":  root,
		"files": contextFiles(root, query),
	})
}

// contextFiles 按关键词列出工作目录内的文件（相对路径）
//
// 只读文件名不做内容检索：@ 的用途是「引用某个文件」，
// 让模型随后用 workspace_read 自己读，避免把整份内容塞进候选面板
func contextFiles(root, query string) []map[string]any {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	out := make([]map[string]any, 0, maxContextFiles)

	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil || relative == "." {
			return nil
		}

		if entry.IsDir() {
			if contextSkipDirs[entry.Name()] {
				return filepath.SkipDir
			}
			if strings.Count(relative, string(filepath.Separator)) >= maxContextDepth {
				return filepath.SkipDir
			}
			return nil
		}
		if len(out) >= maxContextFiles*4 {
			// 先多收一些，排序过滤后再截断
			return filepath.SkipAll
		}
		if query != "" && !strings.Contains(strings.ToLower(relative), query) {
			return nil
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return nil
		}
		out = append(out, map[string]any{
			"path":  relative,
			"bytes": info.Size(),
		})
		return nil
	})

	sort.Slice(out, func(i, j int) bool {
		return out[i]["path"].(string) < out[j]["path"].(string)
	})
	if len(out) > maxContextFiles {
		out = out[:maxContextFiles]
	}
	return out
}
