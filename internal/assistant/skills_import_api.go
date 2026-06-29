/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\skills_import_api.go
 * @Description: 技能包导入接口：支持服务端目录与前端上传文件两种来源，导入结果带跳过与错误明细
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/kamalyes/go-stress/internal/assistant/skill"
	"github.com/kamalyes/go-stress/internal/assistant/skillguard"
)

// handleSkillPackageImport 处理目录 / 文件包导入：嵌套目录会平铺注册并套用默认沙箱
//
// 由 HandleSkillImport 在请求体含 dir 或 files 时调用；其它请求体仍走 MCP skill_import 工具
// 导入前先经 skillguard 校验来源、文件包结构与体积，并在响应里附带摘要与来源
//
// [EN] Handles directory or uploaded-file skill package imports with provenance.
func (s *Service) handleSkillPackageImport(w http.ResponseWriter, raw json.RawMessage) {
	var input struct {
		Dir       string            `json:"dir"`
		Files     map[string]string `json:"files"`
		Overwrite bool              `json:"overwrite"`
		Source    string            `json:"source"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败: " + err.Error()})
		return
	}
	dir := strings.TrimSpace(input.Dir)
	var (
		result   skill.ImportResult
		err      error
		manifest skillguard.Manifest
		source   string
	)
	switch {
	case dir != "":
		if err := skillguard.ValidateSource(dir); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		files, readErr := readSkillPackageDir(dir)
		if readErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": readErr.Error()})
			return
		}
		manifest, err = skillguard.ValidatePackage(files)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "技能包校验失败: " + err.Error()})
			return
		}
		source = dir
		result, err = skill.ImportDir(dir, s.skills.Dir(), input.Overwrite)
	case len(input.Files) > 0:
		source = strings.TrimSpace(input.Source)
		if source != "" {
			if err := skillguard.ValidateSource(source); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
		} else {
			source = "upload"
		}
		packageFiles := make(map[string][]byte, len(input.Files))
		for name, content := range input.Files {
			packageFiles[name] = []byte(content)
		}
		manifest, err = skillguard.ValidatePackage(packageFiles)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "技能包校验失败: " + err.Error()})
			return
		}
		result, err = skill.ImportFiles(input.Files, s.skills.Dir(), input.Overwrite)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请提供 dir 或 files"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.log.InfoKV("技能包导入完成", "imported", len(result.Imported), "skipped", len(result.Skipped), "errors", len(result.Errors), "digest", manifest.Digest)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"imported": result.Imported,
		"skipped":  result.Skipped,
		"errors":   result.Errors,
		"dir":      s.skills.Dir(),
		"provenance": map[string]any{
			"source":      source,
			"name":        manifest.Name,
			"digest":      manifest.Digest,
			"file_count":  manifest.FileCount,
			"total_bytes": manifest.TotalBytes,
			"warnings":    manifest.Warnings,
		},
	})
}

// readSkillPackageDir 读取目录内的技能包文件（跳过隐藏文件与目录，与 ImportDir 口径一致）
func readSkillPackageDir(sourceDir string) (map[string][]byte, error) {
	info, err := os.Stat(sourceDir)
	if err != nil {
		return nil, fmt.Errorf("读取技能包目录失败: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("技能包路径不是目录: %s", sourceDir)
	}
	files := make(map[string][]byte)
	totalBytes := int64(0)
	walkErr := filepath.WalkDir(sourceDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := entry.Name()
		if entry.IsDir() {
			if path != sourceDir && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") {
			return nil
		}
		if len(files) >= skillguard.MaxPackageFiles {
			return fmt.Errorf("技能包文件数超过上限 %d", skillguard.MaxPackageFiles)
		}
		fileInfo, err := entry.Info()
		if err != nil {
			return err
		}
		totalBytes += fileInfo.Size()
		if totalBytes > skillguard.MaxPackageBytes {
			return fmt.Errorf("技能包总大小超过上限 %d 字节", skillguard.MaxPackageBytes)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(sourceDir, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = data
		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("读取技能包失败: %w", walkErr)
	}
	return files, nil
}
