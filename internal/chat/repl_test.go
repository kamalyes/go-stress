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
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant"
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

// ansiPattern 匹配 ANSI 转义序列（颜色、清行等）
var ansiPattern = regexp.MustCompile("\x1b\\[[0-9;?]*[a-zA-Z]")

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

func TestTypeAhead(t *testing.T) {
	r := &repl{}
	r.appendTypeAhead("再跑")
	r.appendTypeAhead("一次x")
	r.trimTypeAhead()
	assert.Equal(t, "再跑一次", r.takeTypeAhead())
	assert.Equal(t, "", r.takeTypeAhead(), "取走后清空")
}
