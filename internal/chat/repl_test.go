/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 16:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 16:30:00
 * @FilePath: \go-stress\chat\repl_test.go
 * @Description: 终端会话测试：一键会话跑通、未配置提示、代码块渲染
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/assistant"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunWithPipedInput(t *testing.T) {
	llm := fakeTextLLM(t)

	var out bytes.Buffer
	err := Run(Options{
		Version: "test",
		RunsDir: t.TempDir(),
		Settings: assistant.Settings{
			BaseURL:  llm.URL + "/v1",
			Model:    "fake-chat",
			MaxSteps: 2,
			Timeout:  5 * time.Second,
		},
		In:  strings.NewReader("/help\n你好\n/exit\n"),
		Out: &out,
	})
	require.NoError(t, err)

	text := out.String()
	assert.Contains(t, text, "go-stress chat")
	assert.Contains(t, text, "/tools")
	assert.Contains(t, text, "pong")
	assert.Contains(t, text, "1 步")
	assert.Contains(t, text, "会话结束")
}

func TestRunRequiresModelConfiguration(t *testing.T) {
	var out bytes.Buffer
	err := Run(Options{
		Version:  "test",
		Settings: assistant.Settings{},
		In:       strings.NewReader(""),
		Out:      &out,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "未配置模型")
}

func TestStreamRendererFramesCodeBlock(t *testing.T) {
	var out bytes.Buffer
	renderer := newStreamRenderer(&out, false)

	renderer.write("说明\n```yaml\nname: demo\n```\n结尾")
	renderer.closeParagraph()

	text := out.String()
	assert.Contains(t, text, "  说明")
	assert.Contains(t, text, "┌─ yaml")
	assert.Contains(t, text, "│ name: demo")
	assert.Contains(t, text, "└─")
	assert.Contains(t, text, "  结尾")
}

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

// fakeTextLLM 任何请求都回一句 pong
func fakeTextLLM(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"pong\"},\"finish_reason\":\"stop\"}],\"usage\":{\"total_tokens\":4}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	return server
}

// TestThemeDisabledEmitsNoANSI 管道/NO_COLOR 下不得混入转义序列
//
// 会话输出常被重定向进日志，一个漏网的 \x1b 就会让日志里出现乱码
func TestThemeDisabledEmitsNoANSI(t *testing.T) {
	var out bytes.Buffer
	r := &repl{out: &out, color: false, theme: newTheme(false)}
	r.printf("  %s\n", r.theme.accent("橙色"))
	assert.Contains(t, out.String(), "橙色")
	assert.NotContains(t, out.String(), "\x1b[")
}

// TestSpinnerRendersFramesAndClearsLine 等待动效按帧重绘，并在停止时清掉该行
func TestSpinnerRendersFramesAndClearsLine(t *testing.T) {
	var out bytes.Buffer
	var mu sync.Mutex
	r := &repl{out: &lockedWriter{mu: &mu, w: &out}, color: true, theme: newTheme(true), anim: true}

	r.spinStart(thinkingStages[0].label, "esc 中断")
	time.Sleep(3 * spinnerInterval) // 至少画过两帧
	r.spinStop()

	text := out.String()
	assert.Contains(t, text, "\r\x1b[2K", "每帧都要回到行首清行")
	// 扫光会逐字上色，先去掉转义序列再断言可见文本
	plain := plainANSI(text)
	assert.Contains(t, plain, "思考中")
	assert.Contains(t, plain, "esc 中断")
	assert.Contains(t, plain, "▁", "行尾心跳波形")
	// 停止后必须清掉动效行，否则后续正文会接在残影后面
	assert.True(t, strings.HasSuffix(text, "\r\x1b[2K"), "停止时应清掉动效行")

	// 真实输出前会把动效行清掉，不会出现「正文盖在动效上」
	out.Reset()
	r.spinStart("执行中", "esc 中断")
	time.Sleep(2 * spinnerInterval)
	r.printf("  结果行\n")
	r.spinStop()
	assert.Contains(t, out.String(), "结果行")
}

// TestStreamRendererReasoningThenText 推理片段与正文分段显示
func TestStreamRendererReasoningThenText(t *testing.T) {
	var out bytes.Buffer
	renderer := newStreamRenderer(&out, false)
	renderer.reasoning("先看配置…")
	renderer.write("结论：可以跑\n")
	renderer.closeParagraph()

	text := out.String()
	assert.Contains(t, text, "先看配置…")
	assert.Contains(t, text, "结论：可以跑")
	// 推理与正文之间要有一个空行，避免两种内容黏在一起
	assert.Contains(t, text, "先看配置…\n\n")
}

// ansiPattern 匹配 ANSI 转义序列（颜色、清行等）
var ansiPattern = regexp.MustCompile("\x1b\\[[0-9;?]*[a-zA-Z]")

// plainANSI 去掉转义序列，便于断言可见文本
func plainANSI(text string) string {
	return ansiPattern.ReplaceAllString(text, "")
}

// TestPrintDetailResult 文件与命令类工具输出结构化明细
func TestPrintDetailResult(t *testing.T) {
	var out bytes.Buffer
	r := &repl{out: &out, color: false, theme: newTheme(false)}

	ok := r.printDetailResult(assistant.Event{
		Type: "tool_end",
		Name: "workspace_edit",
		Content: `{"ok":true,"path":"a.go","replacements":1,"lines_before":2,"lines_after":2,` +
			`"diff":"@@\n-old line\n+new line"}`,
	})
	assert.True(t, ok)
	assert.Contains(t, out.String(), "a.go")
	assert.Contains(t, out.String(), "-old line")
	assert.Contains(t, out.String(), "+new line")

	out.Reset()
	ok = r.printDetailResult(assistant.Event{
		Type:    "tool_end",
		Name:    "shell_run",
		Content: `{"ok":true,"command":"go test ./...","exit_code":0,"stdout":"ok  pkg","stderr":"","elapsed_ms":12}`,
	})
	assert.True(t, ok)
	assert.Contains(t, out.String(), "go test ./...")
	assert.Contains(t, out.String(), "退出码 0")
	assert.Contains(t, out.String(), "ok  pkg")

	// 普通工具不接管，交给通用摘要
	assert.False(t, r.printDetailResult(assistant.Event{Type: "tool_end", Name: "stress_run", Content: "{}"}))
}

// TestFormatToolArgs 文件类工具只显示关键字段，其它工具放宽到 240 字
func TestFormatToolArgs(t *testing.T) {
	assert.Equal(t, "cases/login.yaml",
		formatToolArgs("workspace_write", `{"path":"cases/login.yaml","content":"a: 1"}`))
	assert.Equal(t, "go test ./...",
		formatToolArgs("shell_run", `{"command":"go test ./..."}`))
	assert.Empty(t, formatToolArgs("stress_capabilities", `{}`))
	assert.LessOrEqual(t, len([]rune(formatToolArgs("stress_run", `{"config":"`+strings.Repeat("x", 400)+`"}`))), 241)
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

// lockedWriter 串行化并发写，配合 -race 校验动效与正文不会交错写坏
type lockedWriter struct {
	mu *sync.Mutex
	w  *bytes.Buffer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
