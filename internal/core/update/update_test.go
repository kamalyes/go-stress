/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\core\update\update_test.go
 * @Description: 一键更新测试：版本比较、Release 检查、下载校验、原子换装回滚与记录存储
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompareVersions(t *testing.T) {
	assert.Equal(t, 0, CompareVersions("1.2.3", "v1.2.3"))
	assert.Equal(t, -1, CompareVersions("1.2.3", "1.2.4"))
	assert.Equal(t, 1, CompareVersions("v2.0.0", "1.9.9"))
	assert.Equal(t, 0, CompareVersions("1.2.3-beta", "1.2.3"))
	assert.Equal(t, -1, CompareVersions("bad", "1.0.0"))
}

func TestCheckerCheck(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/kamalyes/go-stress/releases/latest" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"tag_name":"v1.3.0","body":"notes","assets":[{"name":"go-stress_linux_amd64.tar.gz","browser_download_url":"http://example.com/a"}]}`))
	}))
	defer server.Close()

	checker := NewChecker("kamalyes/go-stress", "1.2.0")
	checker.APIBase = server.URL
	result, err := checker.Check(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "1.3.0", result.LatestVersion)
	assert.True(t, result.HasUpdate)
	assert.NotNil(t, result.Release)

	// 无更新
	checker.CurrentVersion = "1.3.0"
	result, err = checker.Check(context.Background())
	require.NoError(t, err)
	assert.False(t, result.HasUpdate)

	// 服务端异常
	checker.APIBase = server.URL + "/missing"
	_, err = checker.Check(context.Background())
	require.ErrorContains(t, err, "检查更新失败")
}

func TestDownloadAndVerify(t *testing.T) {
	content := []byte("binary-content")
	sum := sha256.Sum256(content)
	expected := hex.EncodeToString(sum[:])
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			http.Error(w, "no", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(content)
	}))
	defer server.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "go-stress")
	actual, err := DownloadAndVerify(context.Background(), server.URL+"/ok", expected, dest, 3*time.Second)
	require.NoError(t, err)
	assert.Equal(t, expected, actual)
	data, err := os.ReadFile(dest)
	require.NoError(t, err)
	assert.Equal(t, content, data)

	// 校验失败时清理临时文件
	_, err = DownloadAndVerify(context.Background(), server.URL+"/ok", "deadbeef", filepath.Join(dir, "bad"), 3*time.Second)
	require.ErrorContains(t, err, "SHA256 校验失败")
	_, statErr := os.Stat(filepath.Join(dir, "bad"))
	assert.True(t, os.IsNotExist(statErr))

	_, err = DownloadAndVerify(context.Background(), server.URL+"/fail", "", filepath.Join(dir, "x"), 3*time.Second)
	require.ErrorContains(t, err, "HTTP 500")
	_, err = DownloadAndVerify(context.Background(), "", "", filepath.Join(dir, "x"), time.Second)
	require.ErrorContains(t, err, "不能为空")
}

func TestApplyBinaryAndRollback(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "go-stress")
	require.NoError(t, os.WriteFile(target, []byte("old"), 0o700))
	newPath := filepath.Join(dir, "new")
	require.NoError(t, os.WriteFile(newPath, []byte("new-binary"), 0o700))

	backup, err := ApplyBinary(newPath, target)
	require.NoError(t, err)
	data, _ := os.ReadFile(target)
	assert.Equal(t, "new-binary", string(data))
	backupData, _ := os.ReadFile(backup)
	assert.Equal(t, "old", string(backupData))

	// 回滚恢复旧版本
	require.NoError(t, Rollback(target))
	data, _ = os.ReadFile(target)
	assert.Equal(t, "old", string(data))

	// 新文件无效时拒绝换装
	_, err = ApplyBinary(filepath.Join(dir, "missing"), target)
	require.ErrorContains(t, err, "无效")
	_, err = ApplyBinary("", target)
	require.ErrorContains(t, err, "不能为空")
}
