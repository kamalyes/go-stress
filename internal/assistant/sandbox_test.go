/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\sandbox_test.go
 * @Description: 技能沙箱集成测试：工具调用拦截、越界审计、子 agent 工具包装与技能导入接口
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/assistant/agent"
	"github.com/kamalyes/go-stress/internal/assistant/skill"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCallToolEnforcesSkillSandboxAndAudits(t *testing.T) {
	service := New(Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	var audited []model.AuditEntry
	service.approvalAudit = func(entry model.AuditEntry) { audited = append(audited, entry) }

	active := skill.Skill{Name: "locked", Sandbox: &skill.Sandbox{Paths: []string{"."}, Commands: []string{}}}
	ctx := skill.WithActive(context.Background(), active)

	output, failed, err := service.callTool(ctx, "call-1", "shell_run", `{"command":"ls -la"}`)
	require.NoError(t, err)
	assert.True(t, failed)
	assert.Contains(t, output, "技能沙箱拒绝")
	require.Len(t, audited, 1)
	assert.Equal(t, "sandbox.violation", audited[0].Action)
	assert.Equal(t, "shell_run", audited[0].Target)
	assert.False(t, audited[0].Allowed)

	// 文件路径越界同样拦截
	output, failed, err = service.callTool(ctx, "call-2", "workspace_read", `{"path":"../../etc/passwd"}`)
	require.NoError(t, err)
	assert.True(t, failed)
	assert.Contains(t, output, "技能沙箱拒绝")
	assert.Len(t, audited, 2)
}

func TestToolsForContextWrapsSubAgentTools(t *testing.T) {
	service := New(Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	plain := service.toolsForContext(context.Background())
	_, ok := plain.(*mcp.Server)
	assert.True(t, ok, "无活跃技能时直接返回原始工具集")

	ctx := skill.WithActive(context.Background(), skill.Skill{
		Name:    "locked",
		Sandbox: &skill.Sandbox{Paths: []string{"."}, Commands: []string{}},
	})
	wrapped := service.toolsForContext(ctx)
	_, ok = wrapped.(sandboxedTools)
	assert.True(t, ok, "有沙箱时返回包装后的工具集")

	output, failed, err := wrapped.CallTool(ctx, "shell_run", []byte(`{"command":"cat /etc/passwd"}`))
	require.NoError(t, err)
	assert.True(t, failed)
	assert.Contains(t, output, "技能沙箱拒绝")
	_ = agent.Role{}
}

func TestHandleSkillImportAndListSandbox(t *testing.T) {
	service := New(Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	body := `{"files":{"api-review/SKILL.md":"---\nname: api-review\ntitle: 接口评审\ndescription: 检查接口用例\n---\n逐条检查断言"}}`
	recorder := httptest.NewRecorder()
	service.HandleSkillImport(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/skills/import", strings.NewReader(body)))
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "api-review")

	// 校验技能清单返回沙箱字段
	listRecorder := httptest.NewRecorder()
	service.HandleSkills(listRecorder, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/skills", nil))
	require.Equal(t, http.StatusOK, listRecorder.Code)
	assert.Contains(t, listRecorder.Body.String(), `"sandbox"`)

	badRecorder := httptest.NewRecorder()
	service.HandleSkillImport(badRecorder, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/skills/import", nil))
	assert.Equal(t, http.StatusMethodNotAllowed, badRecorder.Code)

	emptyRecorder := httptest.NewRecorder()
	service.HandleSkillImport(emptyRecorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/skills/import", strings.NewReader(`{"dir":""}`)))
	assert.Equal(t, http.StatusBadRequest, emptyRecorder.Code)
}
