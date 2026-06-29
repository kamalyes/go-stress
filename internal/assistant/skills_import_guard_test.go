/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\skills_import_guard_test.go
 * @Description: 技能包导入安全校验测试：摘要 provenance、缺 SKILL.md、路径越界与非法来源
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newSkillImportTestService(t *testing.T) *Service {
	t.Helper()
	t.Setenv("GO_STRESS_SKILLS_DIR", filepath.Join(t.TempDir(), "skills"))
	return New(Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
}

func TestHandleSkillImportIncludesProvenance(t *testing.T) {
	service := newSkillImportTestService(t)
	body := `{"files":{"api-review/SKILL.md":"---\nname: api-review\ntitle: 接口评审\n---\n逐条检查断言"}}`
	recorder := httptest.NewRecorder()
	service.HandleSkillImport(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/skills/import", strings.NewReader(body)))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var resp struct {
		OK         bool     `json:"ok"`
		Imported   []string `json:"imported"`
		Provenance struct {
			Source     string   `json:"source"`
			Name       string   `json:"name"`
			Digest     string   `json:"digest"`
			FileCount  int      `json:"file_count"`
			TotalBytes int      `json:"total_bytes"`
			Warnings   []string `json:"warnings"`
		} `json:"provenance"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &resp))
	assert.True(t, resp.OK)
	assert.Equal(t, []string{"api-review"}, resp.Imported)
	assert.Equal(t, "upload", resp.Provenance.Source)
	assert.Equal(t, "api-review", resp.Provenance.Name)
	assert.Len(t, resp.Provenance.Digest, 64)
	assert.Equal(t, 1, resp.Provenance.FileCount)
	assert.Positive(t, resp.Provenance.TotalBytes)
}

func TestHandleSkillImportRejectsInvalidPackage(t *testing.T) {
	service := newSkillImportTestService(t)
	cases := []struct {
		name string
		body string
		want string
	}{
		{name: "missing skill md", body: `{"files":{"README.md":"hello"}}`, want: "SKILL.md"},
		{name: "traversal", body: `{"files":{"../escape/SKILL.md":"x"}}`, want: "穿越"},
		{name: "invalid source", body: `{"files":{"pkg/SKILL.md":"x"},"source":"http://example.com/a"}`, want: "https"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			service.HandleSkillImport(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/skills/import", strings.NewReader(item.body)))
			require.Equal(t, http.StatusBadRequest, recorder.Code)
			assert.Contains(t, recorder.Body.String(), item.want)
		})
	}
}

func TestHandleSkillImportDirValidatesPackageAndSource(t *testing.T) {
	service := newSkillImportTestService(t)
	sourceDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(sourceDir, "SKILL.md"), []byte("---\nname: dir-skill\n---\n正文"), 0o600))

	body, err := json.Marshal(map[string]any{"dir": sourceDir})
	require.NoError(t, err)
	recorder := httptest.NewRecorder()
	service.HandleSkillImport(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/skills/import", strings.NewReader(string(body))))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), `"digest"`)
	assert.Contains(t, recorder.Body.String(), "dir-skill")

	// 目录缺少 SKILL.md 时拒绝
	emptyDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(emptyDir, "note.md"), []byte("x"), 0o600))
	badBody, err := json.Marshal(map[string]any{"dir": emptyDir})
	require.NoError(t, err)
	badRecorder := httptest.NewRecorder()
	service.HandleSkillImport(badRecorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/skills/import", strings.NewReader(string(badBody))))
	assert.Equal(t, http.StatusBadRequest, badRecorder.Code)
	assert.Contains(t, badRecorder.Body.String(), "SKILL.md")

	// 目录来源不允许路径穿越
	traversalBody, err := json.Marshal(map[string]any{"dir": "../skills"})
	require.NoError(t, err)
	traversalRecorder := httptest.NewRecorder()
	service.HandleSkillImport(traversalRecorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/skills/import", strings.NewReader(string(traversalBody))))
	assert.Equal(t, http.StatusBadRequest, traversalRecorder.Code)
	assert.Contains(t, traversalRecorder.Body.String(), "穿越")
}
