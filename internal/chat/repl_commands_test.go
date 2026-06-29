/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 16:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 16:30:00
 * @FilePath: \go-stress\internal\chat\repl_commands_test.go
 * @Description: 测试 repl_commands.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/assistant"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCommandExitAndUnknown(t *testing.T) {
	var out bytes.Buffer
	session := &repl{out: &out}

	handled, quit := session.command("/exit")
	assert.True(t, handled)
	assert.True(t, quit)

	handled, quit = session.command("/nope")
	assert.True(t, handled)
	assert.False(t, quit)
	assert.Contains(t, out.String(), "未知命令")

	handled, quit = session.command("你好")
	assert.False(t, handled)
	assert.False(t, quit)
}

// TestSkillAndRememberCommands 终端与 Web 共用技能注册表、记忆存储与手动启用语义
func TestSkillAndRememberCommands(t *testing.T) {
	skillsDir := t.TempDir()
	memoryDir := t.TempDir()
	t.Setenv("GO_STRESS_SKILLS_DIR", skillsDir)
	t.Setenv("GO_STRESS_MEMORY_DIR", memoryDir)
	t.Setenv("GO_STRESS_MEMORY", "true")
	t.Setenv("GO_STRESS_MEMORY_AUTO", "false")

	content := "name: api-case\ntitle: 接口用例\ndescription: 根据接口描述生成可运行压测用例\n" +
		"triggers: [写用例]\ninstructions: 先用 stress_quick_config 拼配置，再 stress_validate_config 校验\n"
	require.NoError(t, os.WriteFile(filepath.Join(skillsDir, "api-case.yaml"), []byte(content), 0o644))

	service := assistant.New(assistant.Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	var out bytes.Buffer
	r := &repl{service: service, out: &out, theme: newTheme(false)}

	// /技能名 [提问]：命中技能就启用，并把剩余正文交回本轮
	question, ok := r.resolveSkillCommand("/api-case 帮我写个下单用例")
	require.True(t, ok)
	assert.Equal(t, "帮我写个下单用例", question)
	assert.Equal(t, "api-case", r.activeSkill)

	// 单独的 /技能名 只启用，不产生提问
	question, ok = r.resolveSkillCommand("/api-case")
	require.True(t, ok)
	assert.Empty(t, question)

	// 未知斜杠命令继续交给 command 报错
	line, ok := r.resolveSkillCommand("/nope")
	assert.False(t, ok)
	assert.Equal(t, "/nope", line)

	// /skills 列出与 Web 斜杠面板同源的技能
	r.activeSkill = ""
	handled, _ := r.command("/skills")
	assert.True(t, handled)
	assert.Contains(t, out.String(), "api-case")
	assert.Contains(t, out.String(), "接口用例")

	// /skill 手动开关
	r.switchSkill("api-case")
	assert.Equal(t, "api-case", r.activeSkill)
	r.switchSkill("off")
	assert.Empty(t, r.activeSkill)
	out.Reset()
	r.switchSkill("missing")
	assert.Contains(t, out.String(), "没有技能")

	// /remember 与 Web 的 /remember 写同一份长期记忆，/memory 能读回来
	out.Reset()
	handled, _ = r.command("/remember 这个团队偏好用 p95 作为门槛")
	assert.True(t, handled)
	assert.Contains(t, out.String(), "已记住")
	out.Reset()
	handled, _ = r.command("/memory")
	assert.True(t, handled)
	assert.Contains(t, out.String(), "p95")

	// /help 与 Web 命令面板保持可见
	out.Reset()
	handled, _ = r.command("/help")
	assert.True(t, handled)
	assert.Contains(t, out.String(), "/skills")
	assert.Contains(t, out.String(), "/remember")
}
