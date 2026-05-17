/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\model\model_test.go
 * @Description: 模型契约测试：每个字段都要有 comment 标签、表要有表名与表注释
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// tabler 带表名与表注释的模型
type tabler interface {
	TableName() string
	TableComment() string
}

// TestModelsHaveTableMeta 每个模型都要有非空表名与表注释，且表名互不重复
func TestModelsHaveTableMeta(t *testing.T) {
	seen := make(map[string]string)
	for _, m := range Models() {
		tb, ok := m.(tabler)
		if !ok {
			t.Fatalf("%T 未实现 TableName/TableComment", m)
		}
		if tb.TableName() == "" {
			t.Errorf("%T 表名为空", m)
		}
		if tb.TableComment() == "" {
			t.Errorf("%T 缺少表注释", m)
		}
		if prev, dup := seen[tb.TableName()]; dup {
			t.Errorf("表名重复: %s 与 %T/%T", tb.TableName(), m, prev)
		}
		seen[tb.TableName()] = tb.TableName()
	}
}

// TestModelsFieldComments 每个导出字段的 gorm 标签都要带 comment:，内嵌结构体递归检查
func TestModelsFieldComments(t *testing.T) {
	for _, m := range Models() {
		checkFieldComments(t, reflect.TypeOf(m).Elem(), "")
	}
}

func checkFieldComments(t *testing.T, typ reflect.Type, prefix string) {
	t.Helper()
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.PkgPath != "" { // 未导出
			continue
		}
		if f.Anonymous && f.Type.Kind() == reflect.Struct {
			checkFieldComments(t, f.Type, prefix+f.Name+".")
			continue
		}
		gormTag := f.Tag.Get("gorm")
		if !strings.Contains(gormTag, "comment:") {
			t.Errorf("%s%s 缺少 gorm comment 标签（%s）", prefix, typ.Name(), f.Name)
		}
	}
}

// TestModelFilesHaveLicenseHeader 模型文件都要有统一的文件头，避免复制来源不明的模型
func TestModelFilesHaveLicenseHeader(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "model_") && name != "table_names.go" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(".", name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "@Description:") {
			t.Errorf("%s 缺少文件头说明", name)
		}
	}
}
