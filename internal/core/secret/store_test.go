/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 00:00:00
 * @FilePath: \go-stress\distributed\master\secrets_test.go
 * @Description: 凭证库：加密落盘与构建任务时注入
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package secret

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
)

// TestSecretStoreEncryptAndApply 值加密落盘，任务配置里能替换成实际值
func TestSecretStoreEncryptAndApply(t *testing.T) {
	dir := t.TempDir()
	key := []byte("0123456789abcdef0123456789abcdef")
	store := NewSecretStore(dir, key, logger.NewEmptyLogger())

	if _, err := store.Set("ACCOUNT_PWD", "s3cret-value", "登录密码"); err != nil {
		t.Fatalf("保存凭证失败: %v", err)
	}

	// 落盘文件里不能出现明文
	data, err := os.ReadFile(filepath.Join(dir, secretsFileName))
	if err != nil {
		t.Fatalf("读取凭证文件失败: %v", err)
	}
	if strings.Contains(string(data), "s3cret-value") {
		t.Fatal("凭证文件里出现了明文")
	}

	if got := store.Values()["ACCOUNT_PWD"]; got != "s3cret-value" {
		t.Fatalf("解密结果不对: %q", got)
	}

	// 重启后仍能解密（同一个 GO_STRESS_CONN_KEY）
	reloaded := NewSecretStore(dir, key, logger.NewEmptyLogger())
	if got := reloaded.Values()["ACCOUNT_PWD"]; got != "s3cret-value" {
		t.Fatalf("重启后解密失败: %q", got)
	}

	cfg := &config.Config{
		Variables: map[string]any{
			"pwd":  `{{env "ACCOUNT_PWD"}}`,
			"host": `{{.Env.ACCOUNT_HOST}}`,
		},
		Host: `https://{{.Env.ACCOUNT_HOST}}`,
	}
	values := reloaded.Values()
	values["ACCOUNT_HOST"] = "api.example.com"

	applied := applySecrets(cfg, values)
	if len(applied) != 2 {
		t.Fatalf("应注入 2 个凭证，实际 %v", applied)
	}
	if cfg.Variables["pwd"] != "s3cret-value" {
		t.Fatalf("env 模板未替换: %v", cfg.Variables["pwd"])
	}
	if cfg.Host != "https://api.example.com" {
		t.Fatalf("Env 命名空间未替换: %q", cfg.Host)
	}

	// 列表不回传明文
	for _, meta := range reloaded.List() {
		if meta.Key == "ACCOUNT_PWD" && !meta.HasValue {
			t.Fatal("列表应标记凭证已配置")
		}
	}
}

// TestSecretStoreRejectsInvalidKey 凭证名必须是环境变量风格
func TestSecretStoreRejectsInvalidKey(t *testing.T) {
	store := NewSecretStore(t.TempDir(), []byte("0123456789abcdef0123456789abcdef"), logger.NewEmptyLogger())
	for _, key := range []string{"1abc", "a-b", "", "中文"} {
		if _, err := store.Set(key, "v", ""); err == nil {
			t.Fatalf("非法凭证名应被拒绝: %q", key)
		}
	}
}
