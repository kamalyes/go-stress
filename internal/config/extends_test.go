/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-01 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-01 00:00:00
 * @FilePath: \go-stress\config\extends_test.go
 * @Description: 配置继承：公共字段收敛到基线，用例只覆盖差异
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeFile 在测试目录里落一份文件
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
}

// TestLoadFromFileExtends 子配置继承基线的 host / 负载 / 脚本，并覆盖差异字段
func TestLoadFromFileExtends(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "_base.yaml"), `
protocol: http
host: https://base.example.com
concurrency: 20
duration: 60s
timeout: 10s
headers:
  Accept: application/json
script:
  engine: go
  file: scripts/sign.go
`)
	writeFile(t, filepath.Join(dir, "scripts", "sign.go"), `// sign
package main
`)
	writeFile(t, filepath.Join(dir, "cases", "hot.yaml"), `
extends: ../_base.yaml
concurrency: 200
apis:
  - name: list
    path: /api/list
    method: GET
`)

	loader := NewLoader()
	cfg, err := loader.LoadFromFile(filepath.Join(dir, "cases", "hot.yaml"))
	if err != nil {
		t.Fatalf("加载失败: %v", err)
	}

	if cfg.Host != "https://base.example.com" {
		t.Fatalf("host 未继承: %q", cfg.Host)
	}
	if cfg.Concurrency != 200 {
		t.Fatalf("子配置的并发应覆盖基线: %d", cfg.Concurrency)
	}
	if cfg.Duration != 60*time.Second {
		t.Fatalf("duration 未继承: %v", cfg.Duration)
	}
	if cfg.Timeout != 10*time.Second {
		t.Fatalf("timeout 未继承: %v", cfg.Timeout)
	}
	if cfg.Headers["Accept"] != "application/json" {
		t.Fatalf("headers 未继承: %v", cfg.Headers)
	}
	if len(cfg.APIs) != 1 || cfg.APIs[0].URL != "https://base.example.com/api/list" {
		t.Fatalf("apis 未按继承的 host 合并: %+v", cfg.APIs)
	}
	// 基线的脚本路径相对基线目录，合并后应能读到源码
	if !strings.Contains(cfg.Script.Request, "package main") {
		t.Fatalf("基线脚本未按基线目录解析: %q", cfg.Script.Request)
	}
	// file 原始引用要保留：报告与预览里用它说明脚本来自哪个文件
	if cfg.Script.File != "scripts/sign.go" {
		t.Fatalf("file 应保留原始引用: %q", cfg.Script.File)
	}
}

// TestLoadFromFileExtendsChain 多级继承逐层覆盖
func TestLoadFromFileExtendsChain(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "_base.yaml"), "host: https://a.example.com\nconcurrency: 10\nduration: 30s\n")
	writeFile(t, filepath.Join(dir, "mid", "_mid.yaml"), "extends: ../_base.yaml\nhost: https://b.example.com\n")
	writeFile(t, filepath.Join(dir, "mid", "case.yaml"), "extends: _mid.yaml\ntimeout: 3s\napis:\n  - name: one\n    url: https://b.example.com/one\n")

	cfg, err := NewLoader().LoadFromFile(filepath.Join(dir, "mid", "case.yaml"))
	if err != nil {
		t.Fatalf("加载失败: %v", err)
	}
	if cfg.Host != "https://b.example.com" {
		t.Fatalf("中间层 host 未生效: %q", cfg.Host)
	}
	if cfg.Concurrency != 10 || cfg.Duration != 30*time.Second || cfg.Timeout != 3*time.Second {
		t.Fatalf("多级继承结果不对: c=%d d=%v t=%v", cfg.Concurrency, cfg.Duration, cfg.Timeout)
	}
}

// TestLoadFromFileExtendsCycle 循环继承必须报错而不是无限递归
func TestLoadFromFileExtendsCycle(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.yaml"), "extends: b.yaml\nhost: https://a.example.com\n")
	writeFile(t, filepath.Join(dir, "b.yaml"), "extends: a.yaml\nhost: https://b.example.com\n")

	_, err := NewLoader().LoadFromFile(filepath.Join(dir, "a.yaml"))
	if err == nil || !strings.Contains(err.Error(), "循环") {
		t.Fatalf("应报循环继承: %v", err)
	}
}

// TestLoadFromFileExtendsKeepsKnownFields 继承不能绕过未知字段校验
func TestLoadFromFileExtendsKeepsKnownFields(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "_base.yaml"), "host: https://a.example.com\nconcurrency: 1\nduration: 1s\n")
	writeFile(t, filepath.Join(dir, "case.yaml"), "extends: _base.yaml\nmax_retry: 3\napis:\n  - name: one\n    url: https://a.example.com/one\n")

	_, err := NewLoader().LoadFromFile(filepath.Join(dir, "case.yaml"))
	if err == nil || !strings.Contains(err.Error(), "max_retry") {
		t.Fatalf("未知字段应报错: %v", err)
	}
}

func TestPrependAPIs(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "shared/login.lua"), "return true")
	writeFile(t, filepath.Join(dir, "shared/base.yaml"), `protocol: http
host: https://example.org
prepend_apis:
  - name: login
    method: POST
    path: /login
    script:
      engine: lua
      file: login.lua
apis:
  - name: replaced
    path: /old
`)
	writeFile(t, filepath.Join(dir, "scenario.yaml"), `extends: shared/base.yaml
apis:
  - name: orders
    path: /orders
    depends_on: [login]
`)
	cfg, err := NewLoader().LoadFromFile(filepath.Join(dir, "scenario.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PrependAPIs != nil || len(cfg.APIs) != 2 || cfg.APIs[0].Name != "login" || cfg.APIs[0].Script.Request != "return true" || cfg.APIs[1].Name != "orders" {
		t.Fatalf("unexpected steps: %+v", cfg.APIs)
	}
	for _, input := range []string{
		`{"prepend_apis":[{"name":"login"}],"apis":[{"name":"login"}]}`,
		`{"prepend_apis":[{"name":"login"},{"name":"login"}]}`,
		`{"prepend_apis":[{"path":"/login"}]}`,
	} {
		if _, err := NewLoader().LoadFromBytes([]byte(input), "json"); err == nil || !strings.Contains(err.Error(), "prepend_apis") {
			t.Errorf("invalid prefix: %s, error: %v", input, err)
		}
	}
}
