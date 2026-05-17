/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 10:00:00
 * @FilePath: \go-stress\assistant\sessions_export_test.go
 * @Description: 助手对外能力出口测试：技能、记忆、会话落盘与提示词内容
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSkillExportsShareRegistry 终端 /skills、/skill 与控制台斜杠面板必须读同一份注册表
func TestSkillExportsShareRegistry(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GO_STRESS_SKILLS_DIR", dir)

	content := "name: card-case\ntitle: 卡片用例\ndescription: 根据接口描述生成可运行压测用例\n" +
		"triggers: [写用例, 压测用例]\ninstructions: 先用 stress_quick_config 拼配置，再 stress_validate_config 校验\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "card-case.yaml"), []byte(content), 0o644))

	service := New(Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())

	items := service.ListSkills()
	require.NotEmpty(t, items)
	var found SkillSummary
	for _, item := range items {
		if item.Name == "card-case" {
			found = item
			break
		}
	}
	require.Equal(t, "卡片用例", found.Title)
	assert.False(t, found.Builtin)
	assert.Equal(t, "卡片用例", found.Title)

	summary, ok := service.FindSkill("card-case")
	require.True(t, ok)
	assert.Equal(t, "card-case", summary.Name)
	assert.Contains(t, summary.Triggers, "写用例")

	_, ok = service.FindSkill("not-exists")
	assert.False(t, ok)
}

// TestRememberSharedWithWeb 手动记忆出口与 Web 的 /remember 落同一份存储
func TestRememberSharedWithWeb(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GO_STRESS_MEMORY_DIR", dir)
	t.Setenv("GO_STRESS_MEMORY", "true")

	service := New(Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	saved, err := service.Remember("这个团队偏好用 p95 作为门槛", "preference")
	require.NoError(t, err)
	assert.Equal(t, "preference", saved.Kind)
	assert.Equal(t, "这个团队偏好用 p95 作为门槛", saved.Text)

	_, err = service.Remember("   ", "")
	require.Error(t, err)
}

// TestAppendSessionResultKeepsRichTurn 终端落盘的一轮要与 Web 一样保留图片、耗时、用量与工具过程
func TestAppendSessionResultKeepsRichTurn(t *testing.T) {
	service := New(Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	service.sessions = session.NewStore(t.TempDir())
	saved, err := service.AppendSessionResult("", SessionTurnInput{
		Question:  "帮我看下这个报错",
		Images:    []string{"data:image/png;base64,abc"},
		Answer:    "原因在断言类型",
		Steps:     3,
		ToolCalls: 2,
		ElapsedMS: 1234,
		Usage:     &Usage{PromptTokens: 10, CompletionTokens: 20, TotalTokens: 30},
		Direct:    false,
		Tools: []ToolRecord{{
			ID:        "t1",
			Name:      "stress_validate_config",
			Arguments: `{"config":"x"}`,
			OK:        true,
			Content:   "配置验证通过",
			ElapsedMS: 15,
		}},
	})
	require.NoError(t, err)
	require.NotEmpty(t, saved.ID)

	turns, err := service.SessionTurns(saved.ID)
	require.NoError(t, err)
	require.Len(t, turns, 2)
	assert.Equal(t, []string{"data:image/png;base64,abc"}, turns[0].Images)
	assert.Equal(t, "原因在断言类型", turns[1].Content)

	raw, err := service.sessions.Get(saved.ID)
	require.NoError(t, err)
	require.Len(t, raw.Turns, 2)
	assert.Equal(t, 3, raw.Turns[1].Steps)
	assert.Equal(t, 2, raw.Turns[1].ToolCalls)
	assert.Equal(t, int64(1234), raw.Turns[1].ElapsedMS)
	require.NotNil(t, raw.Turns[1].Usage)
	assert.Equal(t, 30, raw.Turns[1].Usage.TotalTokens)
	require.Len(t, raw.Turns[1].Tools, 1)
	assert.Equal(t, "stress_validate_config", raw.Turns[1].Tools[0].Name)

	metas, err := service.ListSessions()
	require.NoError(t, err)
	assert.NotEmpty(t, metas)
	assert.NoError(t, service.DeleteSession(saved.ID))
}

// TestSystemPromptIsRichAndSurfaceNeutral 系统提示词要覆盖两端共用能力、工具地图、场景配方与排障手册
func TestSystemPromptIsRichAndSurfaceNeutral(t *testing.T) {
	prompt := buildSystemPrompt([]string{"stress_quick_config", "stress_plan"}, "/tmp/runs", time.Now(), "")

	assert.Contains(t, prompt, "Web 控制台与终端")
	assert.NotContains(t, prompt, "嵌在 Web 控制台里")
	for _, section := range []string{
		"身份与能力边界",
		"核心工作原则",
		"意图识别与路由",
		"标准工作流",
		"写配置的硬规则",
		"常见场景配方",
		"排障手册",
		"工具选择纪律",
		"技能沉淀与生态",
		"输出纪律",
	} {
		assert.Contains(t, prompt, section)
	}
	assert.Contains(t, prompt, "stress_quick_config")
	assert.Contains(t, prompt, "stress_plan")
	assert.Contains(t, prompt, "stress_csv_inspect")
	assert.Contains(t, prompt, "stress_template_render")
	assert.Contains(t, prompt, "GO_STRESS_BROWSER_ENABLED=1")
	assert.Contains(t, prompt, "stress_quick_config, stress_plan")
}
