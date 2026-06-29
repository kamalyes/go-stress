/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_cases_file.go
 * @Description: 用例库的文件存储实现：单机试跑与单测使用，也是历史资产的迁移来源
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

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/model"
)

// 用例文件存储的目录约定
//
//	cases/<case_id>/meta.json              用例元数据
//	cases/<case_id>/revisions/000001.txt   版本正文
//	cases/<case_id>/revisions.json         版本索引
//	cases/_workspaces/<ws_id>/...          用例文件树
const (
	// CaseMetaFile 用例元数据文件名 | [EN] case metadata file name
	CaseMetaFile = "meta.json"
	// CaseWorkspacesDir 工作区目录名 | [EN] workspace directory name
	CaseWorkspacesDir = "_workspaces"
	// CaseRevisionsDir 版本正文目录名 | [EN] revision content directory name
	CaseRevisionsDir = "revisions"
	// CaseRevisionIndex 版本索引文件名 | [EN] revision index file name
	CaseRevisionIndex = "revisions.json"
)

// FileCaseRepository 用例的本地文件存储
type FileCaseRepository struct {
	baseDir string
	logger  logger.ILogger
}

// NewFileCaseRepository 创建文件存储的用例仓库
//
// [EN] Creates the file-backed case repository.
func NewFileCaseRepository(baseDir string, log logger.ILogger) *FileCaseRepository {
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	return &FileCaseRepository{baseDir: baseDir, logger: log}
}

// Location 存储位置
//
// [EN] Reports the storage location.
func (r *FileCaseRepository) Location() string {
	if r.baseDir == "" {
		return "memory"
	}
	return r.baseDir
}

// FileBacked 文件存储可以整库快照
//
// [EN] Reports whether the whole store can be snapshotted as files.
func (r *FileCaseRepository) FileBacked() bool { return true }

// Load 扫描已落盘的用例元数据并读出正文
//
// [EN] Scans persisted case metadata and loads entry content.
func (r *FileCaseRepository) Load() ([]*model.Case, error) {
	if r.baseDir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(r.baseDir)
	if err != nil {
		return nil, err
	}
	cases := make([]*model.Case, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), "_") {
			continue
		}
		metaPath := filepath.Join(r.baseDir, entry.Name(), CaseMetaFile)
		data, err := os.ReadFile(metaPath)
		if err != nil {
			continue
		}
		var c model.Case
		if err := json.Unmarshal(data, &c); err != nil {
			r.logger.WarnKV("用例元数据损坏，已跳过", "path", metaPath, "error", err)
			continue
		}
		if c.ID == "" {
			c.ID = entry.Name()
		}
		c.Content = r.readContent(&c)
		cases = append(cases, &c)
	}
	return cases, nil
}

// Save 原子写入元数据，并把正文写进工作区入口文件
//
// [EN] Atomically saves metadata and writes content to the workspace entry file.
func (r *FileCaseRepository) Save(c *model.Case) error {
	if r.baseDir == "" {
		return nil
	}
	dir := filepath.Join(r.baseDir, c.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建用例目录失败: %w", err)
	}
	if c.Content != "" {
		wsDir := r.workspaceDir(c.Workspace)
		if wsDir == "" {
			return fmt.Errorf("用例工作区缺失: %s", c.Workspace)
		}
		target := filepath.Join(wsDir, filepath.FromSlash(c.Entry))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("创建工作区目录失败: %w", err)
		}
		if err := os.WriteFile(target, []byte(c.Content), 0o644); err != nil {
			return fmt.Errorf("写入用例失败: %w", err)
		}
	}

	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化用例失败: %w", err)
	}
	tmp := filepath.Join(dir, CaseMetaFile+".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("写入用例元数据失败: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, CaseMetaFile)); err != nil {
		return fmt.Errorf("保存用例元数据失败: %w", err)
	}
	return nil
}

// Remove 删除用例目录
//
// [EN] Removes the case directory.
func (r *FileCaseRepository) Remove(id string) error {
	if r.baseDir == "" {
		return nil
	}
	if !filepath.IsLocal(id) {
		return fmt.Errorf("用例 ID 非法: %s", id)
	}
	return os.RemoveAll(filepath.Join(r.baseDir, id))
}

// Revisions 读取版本索引
//
// [EN] Reads the revision index.
func (r *FileCaseRepository) Revisions(caseID string) ([]model.CaseRevision, error) {
	if r.baseDir == "" {
		return nil, nil
	}
	data, err := os.ReadFile(filepath.Join(r.baseDir, caseID, CaseRevisionIndex))
	if err != nil {
		return nil, nil
	}
	var revisions []model.CaseRevision
	if err := json.Unmarshal(data, &revisions); err != nil {
		return nil, fmt.Errorf("版本索引损坏: %w", err)
	}
	return revisions, nil
}

// AppendRevision 落盘版本正文并更新索引
//
// [EN] Writes revision content and updates the revision index.
func (r *FileCaseRepository) AppendRevision(caseID string, rev model.CaseRevision, content string) error {
	if r.baseDir == "" {
		return nil
	}
	dir := filepath.Join(r.baseDir, caseID, CaseRevisionsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建版本目录失败: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, revisionFileName(rev.Seq)), []byte(content), 0o644); err != nil {
		return fmt.Errorf("写入版本失败: %w", err)
	}

	revisions, err := r.Revisions(caseID)
	if err != nil {
		revisions = nil
	}
	revisions = append(revisions, rev)
	data, err := json.MarshalIndent(revisions, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化版本索引失败: %w", err)
	}
	tmp := filepath.Join(r.baseDir, caseID, CaseRevisionIndex+".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("写入版本索引失败: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(r.baseDir, caseID, CaseRevisionIndex)); err != nil {
		return fmt.Errorf("保存版本索引失败: %w", err)
	}
	return nil
}

// RevisionContent 读取某个版本的正文
//
// [EN] Loads the content of one revision.
func (r *FileCaseRepository) RevisionContent(caseID string, seq int) (string, error) {
	if r.baseDir == "" {
		return "", fmt.Errorf("用例目录未配置")
	}
	data, err := os.ReadFile(filepath.Join(r.baseDir, caseID, CaseRevisionsDir, revisionFileName(seq)))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// readContent 读取用例入口文件正文
func (r *FileCaseRepository) readContent(c *model.Case) string {
	path := r.entryPath(c)
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// entryPath 入口文件路径：与领域工作区目录同一套布局
func (r *FileCaseRepository) entryPath(c *model.Case) string {
	wsDir := r.workspaceDir(c.Workspace)
	if wsDir == "" || c.Entry == "" {
		return ""
	}
	entry := filepath.FromSlash(c.Entry)
	if !filepath.IsLocal(entry) {
		return ""
	}
	return filepath.Join(wsDir, entry)
}

// workspaceDir 工作区绝对路径
func (r *FileCaseRepository) workspaceDir(wsID string) string {
	if r.baseDir == "" || wsID == "" || !filepath.IsLocal(wsID) {
		return ""
	}
	return filepath.Join(r.baseDir, CaseWorkspacesDir, wsID)
}

// revisionFileName 版本正文文件名；快照只用于 diff 与回滚，扩展名固定为 txt
func revisionFileName(seq int) string {
	return fmt.Sprintf("%06d.txt", seq)
}
