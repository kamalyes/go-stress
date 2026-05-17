/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-15 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-15 00:00:00
 * @FilePath: \go-stress\distributed\master\cases_test.go
 * @Description: 用例库：落盘、导入与预检
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	consolepb "github.com/kamalyes/go-stress/apis/console"
)

const testCaseConfig = `protocol: http
host: https://example.com
concurrency: 2
requests: 1
script:
  engine: lua
  file: ../../scripts/sign.lua
apis:
  - name: ping
    path: /ping
    method: GET
`

// writeZip 构造测试用 zip
func writeZip(t *testing.T, files map[string]string) *os.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cases.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("创建 zip 失败: %v", err)
	}
	zw := zip.NewWriter(f)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("写入 zip 条目失败: %v", err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("写入 zip 内容失败: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip 失败: %v", err)
	}
	return f
}

// TestStoreCRUD 用例新建、更新、读取与删除
func TestStoreCRUD(t *testing.T) {
	store := NewStore(t.TempDir(), logger.NewEmptyLogger())

	c, err := store.createCase(&consolepb.CreateCaseRequest{Name: "ping", Folder: "对话服务", Content: testCaseConfig})
	if err != nil {
		t.Fatalf("新建用例失败: %v", err)
	}
	if c.Format != "yaml" || c.Entry == "" {
		t.Fatalf("用例格式或入口不对: %+v", c)
	}
	if content, err := store.Content(c.ID); err != nil || content != testCaseConfig {
		t.Fatalf("读取用例内容失败: %v", err)
	}

	updated, err := store.Update(&consolepb.UpdateCaseRequest{CaseId: c.ID, Content: testCaseConfig + "\n# 修改\n", Tags: []string{"hot"}})
	if err != nil {
		t.Fatalf("更新用例失败: %v", err)
	}
	if updated.GetCase().GetFolder() != "对话服务" {
		t.Fatalf("只改内容时目录不应被清空: %q", updated.GetCase().GetFolder())
	}
	if tags := updated.GetCase().GetTags(); len(tags) != 1 || tags[0] != "hot" {
		t.Fatalf("标签未更新: %+v", tags)
	}

	if err := store.Delete(c.ID); err != nil {
		t.Fatalf("删除用例失败: %v", err)
	}
	if _, ok := store.Get(c.ID); ok {
		t.Fatal("删除后仍能查到用例")
	}
}

// TestStorePersist 重启后用例仍在（元数据落盘）
func TestStorePersist(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir, logger.NewEmptyLogger())
	c, err := store.createCase(&consolepb.CreateCaseRequest{Name: "持久化", Content: testCaseConfig})
	if err != nil {
		t.Fatalf("新建用例失败: %v", err)
	}

	reloaded := NewStore(dir, logger.NewEmptyLogger())
	if _, ok := reloaded.Get(c.ID); !ok {
		t.Fatal("重启后用例丢失")
	}
	if _, err := reloaded.Validate(c.ID); err != nil {
		t.Fatalf("预检失败: %v", err)
	}
}

// TestStoreImportZip zip 导入保留脚本相对路径，预检能读到脚本
func TestStoreImportZip(t *testing.T) {
	store := NewStore(t.TempDir(), logger.NewEmptyLogger())
	f := writeZip(t, map[string]string{
		"linmi-stress/configs/conversation/chat.yaml":     testCaseConfig,
		"linmi-stress/configs/conversation/misc/note.txt": "ignore",
		"linmi-stress/scripts/sign.lua":                   `req.headers["X-Sign"] = "1"`,
		"linmi-stress/package.json":                       `{"name":"demo"}`,
	})
	defer f.Close()
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatalf("读取 zip 失败: %v", err)
	}

	result, err := store.ImportZip(&consolepb.ImportCasesZipRequest{File: data})
	if err != nil {
		t.Fatalf("导入失败: %v", err)
	}
	if len(result.GetCases()) != 1 {
		t.Fatalf("应导入 1 份配置，实际 %d", len(result.GetCases()))
	}
	c := result.GetCases()[0]
	if c.GetFolder() != "conversation" {
		t.Fatalf("目录应为 conversation，实际 %q", c.GetFolder())
	}

	validation, err := store.Validate(c.GetId())
	if err != nil {
		t.Fatalf("预检失败: %v", err)
	}
	if !validation.OK {
		t.Fatalf("预检未通过: %s", validation.Error)
	}
	if !validation.HasScript {
		t.Fatal("脚本引用没有被解析出来")
	}
	if validation.Target != "https://example.com/ping" {
		t.Fatalf("目标地址不对: %s", validation.Target)
	}
}

// TestStoreFromTask 运行记录转用例
func TestStoreFromTask(t *testing.T) {
	store := NewStore(t.TempDir(), logger.NewEmptyLogger())
	task := &proto.Task{Id: "task-1234567890", ConfigData: []byte(`{"protocol":"http","url":"https://example.com"}`)}

	c, err := store.CreateFromTask(task, "")
	if err != nil {
		t.Fatalf("转用例失败: %v", err)
	}
	if c.Source != "run" || c.Format != "json" {
		t.Fatalf("来源或格式不对: %+v", c)
	}
	if content, err := store.Content(c.ID); err != nil || content == "" {
		t.Fatalf("读取内容失败: %v", err)
	}
}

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

// TestStorePreview 预览给出接口、变量与版本数
func TestStorePreview(t *testing.T) {
	store := NewStore(t.TempDir(), logger.NewEmptyLogger())
	// 预览测试不引用外部脚本文件：单文件用例没有 scripts/ 目录，脚本引用会按预期失败
	content := strings.Replace(testCaseConfig, "script:\n  engine: lua\n  file: ../../scripts/sign.lua\n", "", 1)
	c, err := store.createCase(&consolepb.CreateCaseRequest{Content: content})
	if err != nil {
		t.Fatalf("新建用例失败: %v", err)
	}

	preview, err := store.Preview(c.ID)
	if err != nil {
		t.Fatalf("预览失败: %v", err)
	}
	if !preview.Validation.OK {
		t.Fatalf("预览里的预检未通过: %s", preview.Validation.Error)
	}
	if len(preview.APIs) != 1 || preview.APIs[0].Method != "GET" {
		t.Fatalf("接口清单不对: %+v", preview.APIs)
	}
	if preview.RevisionCount != 1 {
		t.Fatalf("版本数不对: %+v", preview)
	}
}

// TestExtractZipRejectsTraversal 越界路径不会写到工作区之外
func TestExtractZipRejectsTraversal(t *testing.T) {
	dest := t.TempDir()
	f := writeZip(t, map[string]string{
		"../escape.yaml": "protocol: http",
		"ok.yaml":        "protocol: http",
	})
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		t.Fatalf("读取 zip 信息失败: %v", err)
	}
	zr, err := zip.NewReader(f, info.Size())
	if err != nil {
		t.Fatalf("解析 zip 失败: %v", err)
	}
	if err := extractZip(zr, dest); err != nil {
		t.Fatalf("解压失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "ok.yaml")); err != nil {
		t.Fatalf("正常文件应被解出: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "escape.yaml")); err == nil {
		t.Fatal("越界文件不应被写出")
	}
}
