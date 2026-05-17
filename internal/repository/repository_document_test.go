/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_document_test.go
 * @Description: 配置文档仓储测试：文件实现的读写、原子保存与权限
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestFileDocumentCRUD 文件文档读取、覆盖写入与权限
func TestFileDocumentCRUD(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config", "secrets.json")
	doc := NewFileDocument(path)
	ctx := context.Background()

	if doc.Location() != path {
		t.Fatalf("文档位置不符: %s", doc.Location())
	}
	payload, err := doc.Load(ctx)
	if err != nil || payload != "" {
		t.Fatalf("不存在的文档应返回空串: payload=%q err=%v", payload, err)
	}
	if err := doc.Save(ctx, `{"token":"v1"}`); err != nil {
		t.Fatalf("保存文档失败: %v", err)
	}
	payload, err = doc.Load(ctx)
	if err != nil || payload != `{"token":"v1"}` {
		t.Fatalf("文档读取不符: payload=%q err=%v", payload, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("查看文档权限失败: %v", err)
	}
	// Windows 不遵循 Unix 权限位，文件权限统一表现为 0666，只在类 Unix 平台校验
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("文档权限应为 0600，实际: %o", info.Mode().Perm())
	}
	if err := doc.Save(ctx, `{"token":"v2"}`); err != nil {
		t.Fatalf("覆盖文档失败: %v", err)
	}
	payload, _ = doc.Load(ctx)
	if payload != `{"token":"v2"}` {
		t.Fatalf("覆盖后内容不符: %q", payload)
	}
}

// TestFileDocumentMemory 空路径时只存内存
func TestFileDocumentMemory(t *testing.T) {
	doc := NewFileDocument("")
	ctx := context.Background()
	if doc.Location() != "memory" {
		t.Fatalf("空路径位置应为 memory，实际: %s", doc.Location())
	}
	if err := doc.Save(ctx, "payload"); err != nil {
		t.Fatalf("内存保存应成功: %v", err)
	}
	if payload, err := doc.Load(ctx); err != nil || payload != "" {
		t.Fatalf("内存模式不应持久化: payload=%q err=%v", payload, err)
	}
}
