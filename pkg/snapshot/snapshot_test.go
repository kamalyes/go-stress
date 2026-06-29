/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-01 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-01 00:00:00
 * @FilePath: \go-stress\snapshot\snapshot_test.go
 * @Description: 配置快照：保存、对比、回滚
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package snapshot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setupConfigs 准备一个待快照的配置目录
func setupConfigs(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "configs")
	if err := os.MkdirAll(filepath.Join(root, "billing"), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	write := func(rel, content string) {
		if err := os.WriteFile(filepath.Join(root, rel), []byte(content), 0o644); err != nil {
			t.Fatalf("写入失败: %v", err)
		}
	}
	write("_base.yaml", "host: https://a.example.com\nconcurrency: 20\n")
	write("billing/read.yaml", "extends: ../_base.yaml\nconcurrency: 50\n")
	return root
}

// TestSnapshotSaveAndDiff 保存后修改、新增、删除都能在 diff 里体现
func TestSnapshotSaveAndDiff(t *testing.T) {
	root := setupConfigs(t)
	store := NewStore(t.TempDir())

	manifest, err := store.Save(root, "迁移前")
	if err != nil {
		t.Fatalf("保存快照失败: %v", err)
	}
	if len(manifest.Files) != 2 {
		t.Fatalf("应快照 2 个文件，实际 %d", len(manifest.Files))
	}

	items, err := store.List(root)
	if err != nil || len(items) != 1 {
		t.Fatalf("列表异常: %v %d", err, len(items))
	}
	if items[0].Note != "迁移前" {
		t.Fatalf("说明未保存: %q", items[0].Note)
	}

	// 修改 + 新增 + 删除
	if err := os.WriteFile(filepath.Join(root, "billing/read.yaml"), []byte("extends: ../_base.yaml\nconcurrency: 200\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "billing/new.yaml"), []byte("host: https://b.example.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "_base.yaml")); err != nil {
		t.Fatal(err)
	}

	changes, err := store.Diff(manifest.ID)
	if err != nil {
		t.Fatalf("对比失败: %v", err)
	}
	kinds := map[string]string{}
	for _, change := range changes {
		kinds[change.Path] = change.Type
	}
	if kinds["billing/read.yaml"] != "modified" || kinds["billing/new.yaml"] != "added" || kinds["_base.yaml"] != "removed" {
		t.Fatalf("差异类型不对: %+v", kinds)
	}
	for _, change := range changes {
		if change.Path == "billing/read.yaml" {
			if !strings.Contains(change.Diff, "- concurrency: 50") || !strings.Contains(change.Diff, "+ concurrency: 200") {
				t.Fatalf("行级差异不对:\n%s", change.Diff)
			}
		}
	}
}

// TestSnapshotRestore 回滚恢复内容，并留下回滚前的安全快照
func TestSnapshotRestore(t *testing.T) {
	root := setupConfigs(t)
	store := NewStore(t.TempDir())

	manifest, err := store.Save(root, "基线")
	if err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "billing/read.yaml"), []byte("broken: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "billing/extra.yaml"), []byte("x: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := store.Restore(manifest.ID, false)
	if err != nil {
		t.Fatalf("恢复失败: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(root, "billing/read.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "concurrency: 50") {
		t.Fatalf("内容未恢复: %s", data)
	}
	if result.SafeBackup == "" {
		t.Fatal("回滚前应自动生成安全快照")
	}
	if len(result.Extras) != 1 || result.Extras[0] != "billing/extra.yaml" {
		t.Fatalf("多余文件应被提示: %v", result.Extras)
	}
	if _, err := os.Stat(filepath.Join(root, "billing/extra.yaml")); err != nil {
		t.Fatal("默认不应删除多余文件")
	}

	// 再回滚一次并启用 -prune：快照里没有的文件应被删除
	// （安全快照记录的是「回滚前」的状态，本身就包含 extra，不能拿它验证 prune）
	if _, err := store.Restore(manifest.ID, true); err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "billing/extra.yaml")); !os.IsNotExist(err) {
		t.Fatal("-prune 应删除快照中不存在的文件")
	}
}

// TestSnapshotIgnoresNoise 版本库、渲染临时文件与超大文件不进快照
func TestSnapshotIgnoresNoise(t *testing.T) {
	root := setupConfigs(t)
	store := NewStore(t.TempDir())

	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git/HEAD"), []byte("ref"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "billing/.stress-read.yaml"), []byte("host: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	manifest, err := store.Save(root, "")
	if err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	for _, entry := range manifest.Files {
		if strings.Contains(entry.Path, ".git") || strings.HasPrefix(filepath.Base(entry.Path), ".stress-") {
			t.Fatalf("噪声文件不应进快照: %s", entry.Path)
		}
	}
}
