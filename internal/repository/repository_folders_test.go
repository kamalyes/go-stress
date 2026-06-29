/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_folders_test.go
 * @Description: 目录仓储测试：名称校验与空目录查询
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// TestFolderStoreValidation 目录名校验与空 ID 查询不触达数据库
func TestFolderStoreValidation(t *testing.T) {
	store := NewFolderStore(newTestDB(t))
	ctx := context.Background()

	if _, err := store.Create(ctx, "", "   "); err == nil {
		t.Fatal("空目录名应被拒绝")
	}
	if _, err := store.Create(ctx, "", strings.Repeat("a", folderMaxNameChars+1)); err == nil {
		t.Fatal("超长目录名应被拒绝")
	}
	exists, err := store.Exists(ctx, "")
	if err != nil || exists {
		t.Fatalf("空目录 ID 应返回不存在: exists=%v err=%v", exists, err)
	}
}

// TestFileFolderStoreCRUD 本地文件目录：新建 / 自动合并 / 改名带动子树 / 移动 / 删除校验
func TestFileFolderStoreCRUD(t *testing.T) {
	ctx := context.Background()
	store := NewFileFolderStore(NewFileDocument(filepath.Join(t.TempDir(), "folders.json")))

	root, err := store.Create(ctx, "", "对话服务")
	if err != nil || root.Path != "对话服务" || root.Level != 1 {
		t.Fatalf("创建根目录失败: folder=%+v err=%v", root, err)
	}
	if _, err := store.Create(ctx, "", "对话服务"); err == nil {
		t.Fatal("同级同名目录应被拒绝")
	}
	child, err := store.EnsureChild(ctx, root.ID, "登录")
	if err != nil || child.Path != "对话服务/登录" || child.Level != 2 {
		t.Fatalf("创建子目录失败: folder=%+v err=%v", child, err)
	}
	reused, err := store.EnsureChild(ctx, root.ID, "登录")
	if err != nil || reused.ID != child.ID {
		t.Fatalf("EnsureChild 应复用已有目录: folder=%+v err=%v", reused, err)
	}

	renamed, err := store.Update(ctx, child.ID, "鉴权", nil)
	if err != nil || renamed.Path != "对话服务/鉴权" || renamed.Name != "鉴权" {
		t.Fatalf("改名失败: folder=%+v err=%v", renamed, err)
	}
	if _, err := store.Update(ctx, child.ID, "", nil); err != nil {
		t.Fatalf("原地更新失败: %v", err)
	}
	rootRef := ""
	moved, err := store.Update(ctx, child.ID, "", &rootRef)
	if err != nil || moved.Path != "鉴权" || moved.Level != 1 || moved.ParentID != nil {
		t.Fatalf("移动到根目录失败: folder=%+v err=%v", moved, err)
	}

	store.SetPlanCountsProvider(func(context.Context) (map[string]int, error) {
		return map[string]int{root.ID: 1}, nil
	})
	counts, err := store.PlanCounts(ctx)
	if err != nil || counts[root.ID] != 1 {
		t.Fatalf("计划计数异常: counts=%v err=%v", counts, err)
	}
	store.SetReferenceCounter(func(context.Context, string) (int, int, error) { return 1, 0, nil })
	if err := store.Delete(ctx, root.ID); err == nil {
		t.Fatal("目录下还有计划时不应允许删除")
	}
	store.SetReferenceCounter(func(context.Context, string) (int, int, error) { return 0, 0, nil })
	if err := store.Delete(ctx, root.ID); err != nil {
		t.Fatalf("删除空目录失败: %v", err)
	}

	list, err := store.List(ctx)
	if err != nil || len(list) != 1 || list[0].ID != child.ID {
		t.Fatalf("目录清单异常: list=%+v err=%v", list, err)
	}
}
