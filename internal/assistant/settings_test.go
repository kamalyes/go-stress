/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 15:40:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 15:40:00
 * @FilePath: \go-stress\assistant\settings_test.go
 * @Description: 模型设置测试：落盘、优先级、热生效、密钥脱敏与校验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSaveStoredAtomicAndPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "llm.json")
	key := "sk-local"
	require.NoError(t, saveStored(path, storedSettings{
		BaseURL:        "https://api.deepseek.com/v1",
		APIKey:         &key,
		Model:          "deepseek-v4.1-flash",
		MaxSteps:       4,
		TimeoutSeconds: 90,
	}))

	info, err := os.Stat(path)
	require.NoError(t, err)
	// Windows 没有 Unix 权限位，Stat 恒为 0666；密钥仍受 ACL 保护，这里只校验类 Unix 平台
	if runtime.GOOS != "windows" {
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "密钥文件不能给同组/其他用户读")
	}

	stored, found, err := loadStored(path)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "deepseek-v4.1-flash", stored.Model)
	require.NotNil(t, stored.APIKey)
	assert.Equal(t, key, *stored.APIKey)
}

func TestMergeStoredPrefersFileButKeepsEnvKey(t *testing.T) {
	base := Settings{BaseURL: "https://env.example.com/v1", APIKey: "env-key", Model: "env-model", MaxSteps: 6}

	// 文件没写 api_key（指针为 nil）→ 继续用环境变量里的密钥
	merged := mergeStored(base, storedSettings{BaseURL: "https://file.example.com/v1", Model: "file-model"})
	assert.Equal(t, "https://file.example.com/v1", merged.BaseURL)
	assert.Equal(t, "file-model", merged.Model)
	assert.Equal(t, "env-key", merged.APIKey)

	// 文件显式写了空密钥 → 视为主动清空
	empty := ""
	merged = mergeStored(base, storedSettings{APIKey: &empty})
	assert.Equal(t, "", merged.APIKey)
}

func TestServiceUpdateSettingsHotSwapAndPersistence(t *testing.T) {
	llm := fakePingLLM(t)
	path := filepath.Join(t.TempDir(), "llm.json")

	service := New(Settings{
		ConfigPath: path,
		MaxSteps:   2,
		Timeout:    5 * time.Second,
	}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	require.False(t, service.Configured())

	recorder := putSettings(t, service, map[string]any{
		"base_url":        llm.URL + "/v1/",
		"model":           "fake-chat",
		"api_key":         "sk-test",
		"max_steps":       4,
		"timeout_seconds": 30,
	})

	var result struct {
		Saved       bool           `json:"saved"`
		Verified    bool           `json:"verified"`
		VerifyError string         `json:"verify_error"`
		Status      map[string]any `json:"status"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &result))
	assert.True(t, result.Saved)
	assert.True(t, result.Verified, "假模型能应答，保存后应立即验证通过: %s", result.VerifyError)
	assert.Equal(t, true, result.Status["configured"])
	assert.Equal(t, "file", result.Status["source"])

	// 保存后立即可用（不需要重启）
	assert.True(t, service.Configured())

	// GET 不回传密钥原文
	view := service.SettingsView()
	assert.Equal(t, true, view["api_key_set"])
	assert.NotContains(t, view, "api_key")
	assert.Equal(t, llm.URL+"/v1", view["base_url"], "尾部斜杠应归一")
	assert.Equal(t, 4, view["max_steps"])

	// 已落盘：重启（新建 Service）后仍然生效
	reboot := New(Settings{ConfigPath: path}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	assert.True(t, reboot.Configured())
	assert.Equal(t, llm.URL+"/v1", reboot.SettingsView()["base_url"])

	// 留空 api_key 表示保持原值
	recorder = putSettings(t, service, map[string]any{
		"base_url": llm.URL + "/v1",
		"model":    "fake-chat",
	})
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, true, service.SettingsView()["api_key_set"])

	// 显式清空
	recorder = putSettings(t, service, map[string]any{
		"base_url":      llm.URL + "/v1",
		"model":         "fake-chat",
		"clear_api_key": true,
	})
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, false, service.SettingsView()["api_key_set"])
}

func TestServiceUpdateSettingsValidation(t *testing.T) {
	service := New(Settings{MaxSteps: 6, Timeout: 60 * time.Second},
		mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())

	cases := []struct {
		name string
		body map[string]any
		want string
	}{
		{"缺少端点", map[string]any{"model": "m"}, "端点地址不能为空"},
		{"协议不合法", map[string]any{"base_url": "api.example.com", "model": "m"}, "http:// 或 https://"},
		{"缺少模型", map[string]any{"base_url": "https://api.example.com/v1"}, "模型名不能为空"},
	}

	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			recorder := putSettings(t, service, item.body)
			assert.Equal(t, http.StatusBadRequest, recorder.Code)
			assert.Contains(t, recorder.Body.String(), item.want)
		})
	}

	// 非法配置不应污染运行时
	assert.False(t, service.Configured())
}

func TestServiceUpdateSettingsVerifyFailureStillSaved(t *testing.T) {
	llm := fakeRejectLLM(t)
	path := filepath.Join(t.TempDir(), "llm.json")

	service := New(Settings{ConfigPath: path, MaxSteps: 6, Timeout: 5 * time.Second},
		mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())

	recorder := putSettings(t, service, map[string]any{
		"base_url": llm.URL + "/v1",
		"model":    "bad-model",
		"api_key":  "sk-wrong",
	})

	var result struct {
		Saved       bool   `json:"saved"`
		Verified    bool   `json:"verified"`
		VerifyError string `json:"verify_error"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &result))
	assert.True(t, result.Saved, "密钥错了也要保存，用户才能接着修")
	assert.False(t, result.Verified)
	assert.Contains(t, result.VerifyError, "401")
}

func putSettings(t *testing.T, service *Service, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := json.Marshal(body)
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPut, "/api/v1/assistant/settings", strings.NewReader(string(payload)))
	service.HandleSettings(recorder, request)
	return recorder
}

// fakePingLLM 任何请求都回一句文本
func fakePingLLM(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"pong\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	return server
}

// fakeRejectLLM 模拟密钥失效：返回 401
func fakeRejectLLM(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"Invalid API key"}}`)
	}))
	t.Cleanup(server.Close)
	return server
}

// TestNormalizeModelList 去空、去重、当前模型置顶
func TestNormalizeModelList(t *testing.T) {
	got := normalizeModelList([]string{" b ", "", "a", "b", "a"}, "c")
	assert.Equal(t, []string{"c", "b", "a"}, got)
}

// TestStoredModelListPersistedAndMerged 模型列表落盘后可读回，当前模型排第一
func TestStoredModelListPersistedAndMerged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "llm.json")
	require.NoError(t, saveStored(path, storedSettings{
		Model:  "model-a",
		Models: []string{"model-b", "model-a"},
	}))

	stored, found, err := loadStored(path)
	require.NoError(t, err)
	require.True(t, found)

	merged := mergeStored(Settings{Model: "env-model", ApprovalMode: ApprovalModeManual}, stored)
	assert.Equal(t, "model-a", merged.Model)
	assert.Equal(t, []string{"model-a", "model-b"}, merged.Models)
}
