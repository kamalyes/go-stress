/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\runtime.go
 * @Description: 跨模块只读/受限访问用例库的窄接口实现：计划调度与 Swagger 同步用
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import consolepb "github.com/kamalyes/go-stress/apis/console"

// HasCase 判断用例是否存在（计划校验用）
//
// [EN] Reports whether a case exists, used by plan validation.
func (s *Store) HasCase(id string) bool {
	if s == nil {
		return false
	}
	_, ok := s.Get(id)
	return ok
}

// CaseName 取用例名称（计划执行日志与任务元数据用）
//
// [EN] Returns the case name for scheduling logs and task metadata.
func (s *Store) CaseName(id string) (string, bool) {
	if s == nil {
		return "", false
	}
	c, ok := s.Get(id)
	if !ok {
		return "", false
	}
	return c.Name, true
}

// CaseEntryPath 取用例入口文件路径（计划执行加载配置用）
//
// [EN] Returns the entry file path of a case for plan execution.
func (s *Store) CaseEntryPath(id string) (string, error) {
	return s.EntryPath(id)
}

// MarkCaseRun 记录用例最近一次运行的任务（计划执行完成后回写）
//
// [EN] Records the latest task that ran a case after plan execution.
func (s *Store) MarkCaseRun(id, taskID string) {
	s.MarkRun(id, taskID)
}

// CaseMetaForSync 取 Swagger 定时同步所需的用例元数据
//
// [EN] Returns the case metadata needed by scheduled Swagger sync.
func (s *Store) CaseMetaForSync(id string) (name, folder, folderID string, tags []string, description string, ok bool) {
	if s == nil {
		return "", "", "", nil, "", false
	}
	c, ok := s.Get(id)
	if !ok {
		return "", "", "", nil, "", false
	}
	return c.Name, c.Folder, c.FolderID, append([]string(nil), c.Tags...), c.Description, true
}

// UpdateCaseContent 只替换用例正文并保留元数据（Swagger 定时同步用）
//
// [EN] Replaces only the case content while keeping metadata intact for Swagger sync.
func (s *Store) UpdateCaseContent(id, name, folder, folderID string, tags []string, description, content string) error {
	_, err := s.Update(&consolepb.UpdateCaseRequest{
		CaseId:      id,
		Name:        name,
		Folder:      folder,
		FolderId:    folderID,
		Tags:        tags,
		Description: description,
		Content:     content,
	})
	return err
}
