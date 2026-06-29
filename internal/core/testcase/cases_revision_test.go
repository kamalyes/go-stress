/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-15 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-15 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\cases_revision_test.go
 * @Description: 测试 cases_revision.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"strings"
	"testing"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
)

// TestStoreCommitHistory 提交生成版本，diff 能看出改动，回滚后可读回旧内容
func TestStoreCommitHistory(t *testing.T) {
	store := NewStore(t.TempDir(), logger.NewEmptyLogger())
	c, err := store.createCase(&consolepb.CreateCaseRequest{Name: "版本", Content: testCaseConfig})
	if err != nil {
		t.Fatalf("新建用例失败: %v", err)
	}

	revisions, err := store.Revisions(c.ID)
	if err != nil || len(revisions) != 1 || revisions[0].Message != "初始版本" {
		t.Fatalf("初始版本不对: %+v, err=%v", revisions, err)
	}

	modified := testCaseConfig + "\n# 追加一行\n"
	if out, err := store.Commit(&consolepb.CommitCaseRequest{CaseId: c.ID, Message: "追加注释", Content: modified}); err != nil || out.GetRevision().GetSeq() != 2 {
		t.Fatalf("提交失败: %+v, err=%v", out, err)
	}

	diff, err := store.Diff(c.ID, 1, 2)
	if err != nil {
		t.Fatalf("生成 diff 失败: %v", err)
	}
	if !strings.Contains(diff, "+# 追加一行") {
		t.Fatalf("diff 缺少新增行:\n%s", diff)
	}

	if _, err := store.Revert(&consolepb.RevertCaseRequest{CaseId: c.ID, Seq: 1}); err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	content, err := store.Content(c.ID)
	if err != nil || content != testCaseConfig {
		t.Fatalf("回滚后内容不对: %v", err)
	}

	revisions, _ = store.Revisions(c.ID)
	if len(revisions) != 3 || revisions[2].RevertOf != 1 {
		t.Fatalf("回滚应生成一个指向 v1 的新版本: %+v", revisions)
	}
}
