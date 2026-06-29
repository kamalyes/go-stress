/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-15 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-15 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\cases_snapshot.go
 * @Description: 用例库快照与恢复
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"fmt"

	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/pkg/snapshot"
)

// autoSnapshot 写操作前自动留快照；失败只告警，不阻断本次写入
func (s *Store) autoSnapshot(note string) {
	if s.snapshots == nil || s.baseDir == "" {
		return
	}
	manifest, changed, err := s.snapshots.SaveIfChanged(s.baseDir, note, caseSnapshotKeep)
	if err != nil {
		s.logger.WarnKV("用例自动快照失败，本次操作继续", "error", err)
		return
	}
	if changed {
		s.logger.InfoKV("已自动保存用例快照", "snapshot", manifest.ID, "note", note)
	}
}

// snapshotUnavailable 文件快照不可用时的提示：数据库模式下元数据在库里，
// 文件快照回滚不会带走数据库，宁可明确拒绝也不要给出「回滚成功」的假象
func (s *Store) snapshotUnavailable() error {
	if s.repo != nil && !s.repo.FileBacked() {
		return fmt.Errorf("用例已切换 PostgreSQL 存储，整库快照请使用数据库备份（pg_dump），文件快照仅文件模式可用")
	}
	return fmt.Errorf("用例库未启用快照")
}

// Snapshots 列出用例库的自动快照（按时间倒序）
func (s *Store) Snapshots() ([]*snapshot.Manifest, error) {
	if s.snapshots == nil {
		return nil, s.snapshotUnavailable()
	}
	return s.snapshots.List(s.baseDir)
}

// SnapshotDiff 对比某份快照与当前用例库
func (s *Store) SnapshotDiff(id string) ([]snapshot.Change, error) {
	if s.snapshots == nil {
		return nil, s.snapshotUnavailable()
	}
	return s.snapshots.Diff(id)
}

// RestoreSnapshot 整库回滚到某份快照
//
// prune=true：快照之后新导入的用例与工作区一并删除，整库回到快照那一刻；
// 回滚前 snapshot.Restore 会先把当前状态存成安全快照，误回滚还能退回来
func (s *Store) RestoreSnapshot(id string) (*snapshot.RestoreResult, error) {
	if s.snapshots == nil {
		return nil, s.snapshotUnavailable()
	}
	result, err := s.snapshots.Restore(id, true)
	if err != nil {
		return nil, err
	}
	// 文件已被整批覆盖，内存里的元数据必须重新扫描，否则列表还是回滚前的内容
	s.reload()
	return result, nil
}

// reload 清空并重新载入用例元数据
func (s *Store) reload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cases = make(map[string]*model.Case)
	s.load()
}
