/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\legacy.go
 * @Description: 用例历史资产迁移：旧版文件用例入库与存量用例升级为 flow 结构
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"strings"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	coreflow "github.com/kamalyes/go-stress/internal/core/flow"
	repo "github.com/kamalyes/go-stress/internal/repository"
)

// ImportLegacyCases 把旧版 cases/*/meta.json 一次性搬进 PostgreSQL
//
// 只在库里一条用例都没有时执行：升级后首次启动自动完成迁移，
// 之后重启不会再碰文件，也不会把用户后来删掉的用例又导回来
//
// [EN] Imports legacy file-backed cases into PostgreSQL once, only when the database is empty.
func ImportLegacyCases(store *Store, baseDir string, log logger.ILogger) {
	if store == nil || baseDir == "" {
		return
	}
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	if len(store.List()) > 0 {
		return
	}

	legacy := repo.NewFileCaseRepository(baseDir, log)
	cases, err := legacy.Load()
	if err != nil || len(cases) == 0 {
		return
	}

	imported := 0
	for _, c := range cases {
		if c == nil || c.ID == "" {
			continue
		}
		// 旧用例直接升级为带 flow 段的新结构，避免入库后还要再迁移一次
		if migrated, changed, err := coreflow.MigrateLegacy([]byte(c.Content)); err == nil && changed {
			c.Content = string(migrated)
			c.Size = int64(len(migrated))
		}
		if err := store.save(c); err != nil {
			log.WarnKV("旧用例导入失败", "case_id", c.ID, "error", err)
			continue
		}
		// 版本历史一并搬过去：迁移后仍能看 diff 与回滚
		revisions, _ := legacy.Revisions(c.ID)
		for _, rev := range revisions {
			content, readErr := legacy.RevisionContent(c.ID, rev.Seq)
			if readErr != nil {
				continue
			}
			if err := store.repo.AppendRevision(c.ID, rev, content); err != nil {
				log.WarnKV("旧用例版本导入失败", "case_id", c.ID, "seq", rev.Seq, "error", err)
			}
		}
		imported++
	}
	if imported > 0 {
		log.InfoKV("旧用例已导入 PostgreSQL", "count", imported, "dir", baseDir)
	}
}

// migrateLegacyFlows 存量用例升级：把没有 flow 扩展段的旧正文迁移为统一积木结构
//
// 只改写缺少 flow 段的用例，每条生成一个新版本留存旧内容；解析失败的用例跳过不阻断启动。
//
// [EN] Upgrades existing cases lacking a `flow` section into the unified flow structure,
// [EN] creating one revision per migrated case and skipping unparsable bodies.
func (s *Store) migrateLegacyFlows() int {
	if s == nil {
		return 0
	}
	migrated := 0
	for _, item := range s.List() {
		if item == nil || item.ID == "" {
			continue
		}
		content, err := s.Content(item.ID)
		if err != nil || strings.TrimSpace(content) == "" {
			continue
		}
		next, changed, err := coreflow.MigrateLegacy([]byte(content))
		if err != nil || !changed {
			continue
		}
		if _, _, err := s.commit(&consolepb.CommitCaseRequest{
			CaseId:   item.ID,
			FolderId: item.FolderID,
			Content:  string(next),
			Message:  "积木流程：旧用例迁移为 flow 结构",
		}, 0); err != nil {
			s.logger.WarnKV("旧用例流程结构迁移失败", "case_id", item.ID, "error", err)
			continue
		}
		migrated++
	}
	if migrated > 0 && s.logger != nil {
		s.logger.InfoKV("旧用例已迁移为积木流程结构", "count", migrated)
	}
	return migrated
}
