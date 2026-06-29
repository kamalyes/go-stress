/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_cases_file_test.go
 * @Description: 用例文件仓储测试：元数据、正文、版本历史与目录安全
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
)

// TestFileCaseRepositoryCRUD 用例元数据、正文与版本历史的完整生命周期
func TestFileCaseRepositoryCRUD(t *testing.T) {
	dir := t.TempDir()
	repo := NewFileCaseRepository(dir, nil)
	if !repo.FileBacked() || repo.Location() != dir {
		t.Fatalf("文件仓储元信息错误: location=%s", repo.Location())
	}

	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	c := &model.Case{
		ID:        "case-1",
		Name:      "登录用例",
		Workspace: "ws-1",
		Entry:     "config.yaml",
		Content:   "name: login\n",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := repo.Save(c); err != nil {
		t.Fatalf("保存用例失败: %v", err)
	}

	rows, err := repo.Load()
	if err != nil {
		t.Fatalf("载入用例失败: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != c.ID || rows[0].Content != c.Content {
		t.Fatalf("用例载入结果不符: %+v", rows)
	}

	revisions := []model.CaseRevision{
		{Seq: 1, Message: "初始版本", CreatedAt: now, Size: 12},
		{Seq: 2, Message: "调整参数", CreatedAt: now.Add(time.Minute), Size: 14, RevertOf: 0},
	}
	for _, rev := range revisions {
		if err := repo.AppendRevision(c.ID, rev, "content-v"+rev.Message); err != nil {
			t.Fatalf("追加版本失败: %v", err)
		}
	}
	got, err := repo.Revisions(c.ID)
	if err != nil {
		t.Fatalf("读取版本列表失败: %v", err)
	}
	if len(got) != len(revisions) || got[0].Seq != 1 || got[1].Seq != 2 {
		t.Fatalf("版本列表不符: %+v", got)
	}
	content, err := repo.RevisionContent(c.ID, 2)
	if err != nil || content != "content-v调整参数" {
		t.Fatalf("读取版本正文失败: content=%q err=%v", content, err)
	}

	if err := repo.Remove("../escape"); err == nil {
		t.Fatal("非法用例 ID 应被拒绝")
	}
	if err := repo.Remove(c.ID); err != nil {
		t.Fatalf("删除用例失败: %v", err)
	}
	rows, err = repo.Load()
	if err != nil || len(rows) != 0 {
		t.Fatalf("删除后仍能载入用例: %+v err=%v", rows, err)
	}
}

// TestFileCaseRepositoryLocationEmpty 未配置目录时只存内存
func TestFileCaseRepositoryLocationEmpty(t *testing.T) {
	repo := NewFileCaseRepository("", nil)
	if repo.Location() != "memory" {
		t.Fatalf("空目录位置应为 memory，实际: %s", repo.Location())
	}
	if err := repo.Save(&model.Case{ID: "case-1"}); err != nil {
		t.Fatalf("内存模式保存应成功: %v", err)
	}
	rows, err := repo.Load()
	if err != nil || len(rows) != 0 {
		t.Fatalf("内存模式不应落盘: %+v err=%v", rows, err)
	}
}
