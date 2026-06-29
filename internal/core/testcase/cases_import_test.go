/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-15 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-15 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\cases_import_test.go
 * @Description: 测试 cases_import.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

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
