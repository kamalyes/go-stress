/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 20:40:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 20:40:00
 * @FilePath: \go-stress\mcp\browser_test.go
 * @Description: 浏览器工具测试：白名单、地址校验、定位表达式与真实 Chrome 联调
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testRuntime 构造运行时并收集它注册的工具，替代原先的 mcp.Server
func testRuntime(t *testing.T, enabled bool) (*Runtime, map[string]*Tool) {
	t.Helper()
	t.Setenv(BrowserEnabledEnv, fmt.Sprintf("%v", enabled))
	t.Setenv(BrowserAuditEnv, "off")
	// 测试不能读写用户真实的永久白名单
	t.Setenv(BrowserAllowFileEnv, "off")

	workDir := t.TempDir()
	tools := make(map[string]*Tool, 8)
	runtime := New(Options{
		Config: ConfigFromEnv(),
		Log:    logger.NewEmptyLogger(),
		WorkDir: func() string {
			return workDir
		},
		ResolvePath: func(path string) (string, error) {
			return filepath.Join(workDir, path), nil
		},
		Register: func(tool Tool) {
			tools[tool.Name] = &tool
		},
	})
	return runtime, tools
}

// callTool 直接调用模块注册的工具，语义与 mcp.Server.CallTool 一致
func callTool(t *testing.T, tools map[string]*Tool, ctx context.Context, name string, args json.RawMessage) (string, bool, error) {
	t.Helper()
	tool, ok := tools[name]
	if !ok {
		return "", false, fmt.Errorf("未知工具: %s", name)
	}
	output, err := tool.Call(ctx, args)
	if err != nil {
		return err.Error(), true, nil
	}
	data, err := json.MarshalIndent(output, "", "  ")
	if err != nil {
		return "结果序列化失败: " + err.Error(), true, nil
	}
	return string(data), false, nil
}

func TestBrowserToolsDisabledByDefault(t *testing.T) {
	_, tools := testRuntime(t, false)
	assert.Empty(t, tools, "默认关闭时不应注册浏览器工具")
}

func TestBrowserToolsRegisteredWhenEnabled(t *testing.T) {
	_, tools := testRuntime(t, true)
	for _, expect := range []string{
		"browser_open", "browser_snapshot", "browser_click",
		"browser_type", "browser_eval", "browser_screenshot", "browser_close",
	} {
		assert.NotNil(t, tools[expect], "缺少浏览器工具: %s", expect)
	}
}

func TestBrowserConfigFromEnv(t *testing.T) {
	t.Setenv(BrowserEnabledEnv, "on")
	t.Setenv(BrowserAllowEnv, " Example.com , *.svc.local ,*")
	t.Setenv(BrowserHeadlessEnv, "false")
	t.Setenv(BrowserTimeoutEnv, "45")
	t.Setenv(BrowserChromeEnv, "/opt/chrome")
	t.Setenv(BrowserProfileEnv, "/tmp/gs-profile")

	cfg := ConfigFromEnv()
	assert.True(t, cfg.Enabled)
	assert.False(t, cfg.Headless)
	assert.Equal(t, 45*time.Second, cfg.Timeout)
	assert.Equal(t, "/opt/chrome", cfg.ChromePath)
	assert.Equal(t, "/tmp/gs-profile", cfg.ProfileDir)
	assert.True(t, cfg.AllowAll)
	assert.Equal(t, []string{"example.com", "*.svc.local"}, cfg.AllowHosts, "* 只置位总开关，不进具体规则")
}

func TestBrowserConfigDefaults(t *testing.T) {
	t.Setenv(BrowserEnabledEnv, "")
	t.Setenv(BrowserAllowEnv, "")
	t.Setenv(BrowserHeadlessEnv, "")
	t.Setenv(BrowserTimeoutEnv, "abc")
	t.Setenv(BrowserChromeEnv, "")
	t.Setenv(BrowserProfileEnv, "")

	cfg := ConfigFromEnv()
	assert.False(t, cfg.Enabled, "默认必须关闭")
	assert.True(t, cfg.Headless, "默认无头运行")
	assert.Equal(t, defaultBrowserTimeout, cfg.Timeout, "非法超时回落到默认值")
	assert.Empty(t, cfg.AllowHosts)
	assert.False(t, cfg.AllowAll)
	assert.Equal(t, defaultBrowserProfile(), cfg.ProfileDir)
}

func TestBrowserHostAllowed(t *testing.T) {
	cfg := Config{AllowHosts: []string{"example.com", "*.svc.local"}}
	cases := map[string]bool{
		"example.com":         true,
		"EXAMPLE.com:8443":    true,
		"a.example.com":       false,
		"api.svc.local":       true,
		"svc.local":           true,
		"evil.com":            false,
		"localhost":           true,
		"127.0.0.1":           true,
		"127.0.0.1:19070":     true,
		"::1":                 true,
		"10.0.0.8":            false,
		"example.com.evil.io": false,
		"":                    false,
	}
	for host, expect := range cases {
		assert.Equal(t, expect, cfg.hostAllowed(host), "host=%s", host)
	}

	open := Config{AllowAll: true}
	assert.True(t, open.hostAllowed("any.domain.xyz"), "通配 * 时应放开全部")
}

func TestBrowserAddressAllowed(t *testing.T) {
	runtime, _ := testRuntime(t, true)
	runtime.cfg = Config{AllowHosts: []string{"example.com"}}
	runtime.grants = map[string]bool{}

	for _, raw := range []string{
		"https://example.com/a?b=1",
		"http://127.0.0.1:19070/healthz",
	} {
		parsed, err := browserParseAddress(raw)
		require.NoError(t, err, "raw=%s", raw)
		assert.True(t, runtime.browserHostAllowed(parsed.Host), "raw=%s", raw)
	}

	for _, raw := range []string{
		"https://evil.com",
		"http://10.0.0.8:8080",
	} {
		parsed, err := browserParseAddress(raw)
		require.NoError(t, err, "raw=%s", raw)
		assert.False(t, runtime.browserHostAllowed(parsed.Host), "raw=%s", raw)
	}

	for _, raw := range []string{
		"file:///etc/passwd",
		"javascript:alert(1)",
		"chrome://settings",
		"",
	} {
		_, err := browserParseAddress(raw)
		assert.Error(t, err, "raw=%s", raw)
	}
}

func TestBrowserEnsureHostNeedsApprover(t *testing.T) {
	runtime, _ := testRuntime(t, true)
	runtime.cfg = Config{Enabled: true, AllowFile: ""}
	runtime.grants = map[string]bool{}

	err := runtime.browserEnsureHost(context.Background(), "browser_open", "example.com")
	require.Error(t, err, "没有授权回调时必须直接拒绝")
	assert.Contains(t, err.Error(), "不在白名单内")
}

func TestBrowserEnsureHostSessionGrant(t *testing.T) {
	runtime, _ := testRuntime(t, true)
	runtime.cfg = Config{Enabled: true, AllowFile: ""}
	runtime.grants = map[string]bool{}

	var got ApprovalRequest
	runtime.SetApprover(func(_ context.Context, request ApprovalRequest) ApprovalDecision {
		got = request
		return ApprovalDecision{Allowed: true, Scope: ApprovalScopeSession}
	})

	require.NoError(t, runtime.browserEnsureHost(context.Background(), "browser_open", "Example.COM:8443"))
	assert.Equal(t, ApprovalKindBrowserHost, got.Kind)
	assert.Equal(t, "example.com", got.Host)
	assert.Equal(t, "browser_open", got.Tool)
	assert.True(t, runtime.browserHostAllowed("example.com"))
	assert.Empty(t, runtime.cfg.AllowHosts, "会话授权不应该改动静态配置")
}

func TestBrowserEnsureHostAlwaysPersists(t *testing.T) {
	runtime, _ := testRuntime(t, true)
	allowFile := filepath.Join(t.TempDir(), "browser-allow.json")
	runtime.cfg = Config{Enabled: true, AllowFile: allowFile}
	runtime.grants = map[string]bool{}
	runtime.SetApprover(func(_ context.Context, _ ApprovalRequest) ApprovalDecision {
		return ApprovalDecision{Allowed: true, Scope: ApprovalScopeAlways}
	})

	require.NoError(t, runtime.browserEnsureHost(context.Background(), "browser_open", "*.example.com"))
	hosts, err := loadBrowserAllowFile(allowFile)
	require.NoError(t, err)
	assert.Equal(t, []string{"*.example.com"}, hosts)

	// 重复授权同一域名不应写重复项
	require.NoError(t, runtime.browserEnsureHost(context.Background(), "browser_open", "*.example.com"))
	hosts, err = loadBrowserAllowFile(allowFile)
	require.NoError(t, err)
	assert.Len(t, hosts, 1)
}

func TestBrowserEnsureHostDenied(t *testing.T) {
	runtime, _ := testRuntime(t, true)
	runtime.cfg = Config{Enabled: true, AllowFile: ""}
	runtime.grants = map[string]bool{}
	runtime.SetApprover(func(_ context.Context, _ ApprovalRequest) ApprovalDecision {
		return ApprovalDecision{}
	})

	err := runtime.browserEnsureHost(context.Background(), "browser_open", "example.com")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "未授权")
	assert.False(t, runtime.browserHostAllowed("example.com"), "拒绝后不能留下放行记录")
}

func TestBrowserElementExpression(t *testing.T) {
	expression, err := browserElementExpression(3, "")
	require.NoError(t, err)
	assert.Contains(t, expression, `data-gs-ref="3"`)

	expression, err = browserElementExpression(0, `a[href="/x"]`)
	require.NoError(t, err)
	assert.Equal(t, `document.querySelector("a[href=\"/x\"]")`, expression)

	_, err = browserElementExpression(0, "")
	assert.Error(t, err, "既没有 ref 也没有 selector 时必须报错")
}

func TestBrowserSnapshotTemplateRenders(t *testing.T) {
	rendered := fmt.Sprintf(browserSnapshotTemplate, 12, 800)
	assert.Contains(t, rendered, "const maxElements = 12;")
	assert.Contains(t, rendered, "const maxText = 800;")
	assert.NotContains(t, rendered, "%!d", "模板占位符数量必须匹配")
}

func TestBrowserAuditTruncates(t *testing.T) {
	assert.Equal(t, "a b c", truncateAudit("a\tb\nc"))

	long := strings.Repeat("字", maxBrowserAuditDetail+10)
	trimmed := truncateAudit(long)
	assert.Equal(t, maxBrowserAuditDetail+1, len([]rune(trimmed)))
}

// TestBrowserDrivesLocalPage 真实启动本机 Chrome 验证打开、快照、点击与输入
//
// 依赖图形环境与 Chrome 安装，默认跳过：GO_STRESS_BROWSER_TEST=1 go test ./mcp -run TestBrowserDrivesLocalPage
func TestBrowserDrivesLocalPage(t *testing.T) {
	if os.Getenv("GO_STRESS_BROWSER_TEST") == "" {
		t.Skip("需要本机 Chrome：设置 GO_STRESS_BROWSER_TEST=1 开启")
	}

	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head><title>联调页</title></head><body>
<h1 id="title">原始标题</h1>
<button id="inc" onclick="document.getElementById('title').textContent='已点击'">点我</button>
<input id="name" placeholder="姓名">
</body></html>`))
	}))
	defer page.Close()

	runtime, tools := testRuntime(t, true)
	t.Setenv(BrowserHeadlessEnv, "true")
	t.Setenv(BrowserProfileEnv, t.TempDir())
	runtime.cfg = ConfigFromEnv()
	require.True(t, runtime.cfg.Enabled)
	// 截图与工作目录工具都不许写到仓库里

	defer func() { require.NoError(t, runtime.Close()) }()

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	openArgs, _ := json.Marshal(map[string]any{"url": page.URL})
	text, isErr, err := callTool(t, tools, ctx, "browser_open", openArgs)
	require.NoError(t, err)
	require.False(t, isErr, "打开页面失败: %s", text)
	assert.Contains(t, text, "原始标题")

	var snapshot struct {
		URL      string           `json:"url"`
		Elements []browserElement `json:"elements"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &snapshot))
	assert.True(t, strings.HasPrefix(snapshot.URL, page.URL), "落地地址应为 %s，实际 %s", page.URL, snapshot.URL)

	var buttonRef, inputRef int
	for _, element := range snapshot.Elements {
		switch element.Tag {
		case "button":
			buttonRef = element.Ref
		case "input":
			inputRef = element.Ref
		}
	}
	require.NotZero(t, buttonRef, "快照里应能定位到按钮")
	require.NotZero(t, inputRef, "快照里应能定位到输入框")

	clickArgs, _ := json.Marshal(map[string]any{"ref": buttonRef})
	clickOut, isErr, err := callTool(t, tools, ctx, "browser_click", clickArgs)
	require.NoError(t, err)
	require.False(t, isErr, "点击失败: %s", clickOut)

	typeArgs, _ := json.Marshal(map[string]any{"ref": inputRef, "text": "压测同学"})
	typeOut, isErr, err := callTool(t, tools, ctx, "browser_type", typeArgs)
	require.NoError(t, err)
	require.False(t, isErr, "输入失败: %s", typeOut)

	evalArgs, _ := json.Marshal(map[string]any{
		"expression": `({title: document.getElementById('title').textContent, name: document.getElementById('name').value})`,
	})
	evalOut, isErr, err := callTool(t, tools, ctx, "browser_eval", evalArgs)
	require.NoError(t, err)
	require.False(t, isErr, "求值失败: %s", evalOut)
	assert.Contains(t, evalOut, "已点击")
	assert.Contains(t, evalOut, "压测同学")

	shotArgs, _ := json.Marshal(map[string]any{"path": "shots/page.png", "full_page": true})
	shotOut, isErr, err := callTool(t, tools, ctx, "browser_screenshot", shotArgs)
	require.NoError(t, err)
	require.False(t, isErr, "截图失败: %s", shotOut)
	assert.Contains(t, shotOut, "shots/page.png")

	closeOut, isErr, err := callTool(t, tools, ctx, "browser_close", json.RawMessage(`{}`))
	require.NoError(t, err)
	require.False(t, isErr, "关闭失败: %s", closeOut)
	assert.Contains(t, closeOut, "已关闭")
}

// TestBrowserOverlayMarksClick 真实浏览器里验证点击会画光标与涟漪
//
// GO_STRESS_BROWSER_TEST=1 go test ./mcp -run TestBrowserOverlayMarksClick
func TestBrowserOverlayMarksClick(t *testing.T) {
	if os.Getenv("GO_STRESS_BROWSER_TEST") == "" {
		t.Skip("需要本机 Chrome：设置 GO_STRESS_BROWSER_TEST=1 开启")
	}

	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head><title>光标测试</title></head><body>
<button id="go" onclick="document.title='clicked'">点我</button>
</body></html>`))
	}))
	defer page.Close()

	runtime, tools := testRuntime(t, true)
	t.Setenv(BrowserHeadlessEnv, "true")
	t.Setenv(BrowserProfileEnv, t.TempDir())
	runtime.cfg = ConfigFromEnv()
	defer func() { require.NoError(t, runtime.Close()) }()

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	openArgs, _ := json.Marshal(map[string]any{"url": page.URL})
	text, isErr, err := callTool(t, tools, ctx, "browser_open", openArgs)
	require.NoError(t, err)
	require.False(t, isErr, "打开页面失败: %s", text)

	snapshot, isErr, err := callTool(t, tools, ctx, "browser_snapshot", json.RawMessage(`{}`))
	require.NoError(t, err)
	require.False(t, isErr, "快照失败: %s", snapshot)

	var parsed struct {
		Elements []browserElement `json:"elements"`
	}
	require.NoError(t, json.Unmarshal([]byte(snapshot), &parsed))
	require.NotEmpty(t, parsed.Elements, "页面上应能找到按钮")

	clickArgs, _ := json.Marshal(map[string]any{"ref": parsed.Elements[0].Ref})
	clickOut, isErr, err := callTool(t, tools, ctx, "browser_click", clickArgs)
	require.NoError(t, err)
	require.False(t, isErr, "点击失败: %s", clickOut)

	// overlay 应存在于页面里，且光标已定位到按钮中心
	evalArgs, _ := json.Marshal(map[string]any{
		"expression": `(() => {
			const cursor = document.getElementById('gs-cursor');
			const overlay = window.__gsOverlay;
			return {
				ready: !!overlay,
				display: cursor ? getComputedStyle(cursor).display : 'missing',
				transform: cursor ? cursor.style.transform : '',
				title: document.title
			};
		})()`,
	})
	evalOut, isErr, err := callTool(t, tools, ctx, "browser_eval", evalArgs)
	require.NoError(t, err)
	require.False(t, isErr, "求值失败: %s", evalOut)
	assert.Contains(t, evalOut, `"ready": true`)
	assert.Contains(t, evalOut, `"display": "block"`)
	assert.Contains(t, evalOut, `"title": "clicked"`)
}

// TestBrowserStreamPushesFrames 真实浏览器里验证 screencast 推流
//
// GO_STRESS_BROWSER_TEST=1 go test ./mcp -run TestBrowserStreamPushesFrames
func TestBrowserStreamPushesFrames(t *testing.T) {
	if os.Getenv("GO_STRESS_BROWSER_TEST") == "" {
		t.Skip("需要本机 Chrome：设置 GO_STRESS_BROWSER_TEST=1 开启")
	}

	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><body><h1>推流测试</h1></body></html>`))
	}))
	defer page.Close()

	runtime, tools := testRuntime(t, true)
	t.Setenv(BrowserHeadlessEnv, "true")
	t.Setenv(BrowserProfileEnv, t.TempDir())
	runtime.cfg = ConfigFromEnv()
	defer func() { require.NoError(t, runtime.Close()) }()

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	// 浏览器没启动时不允许为了看画面而拉起实例
	_, _, err := runtime.Stream()
	require.ErrorIs(t, err, ErrBrowserNotRunning)

	openArgs, _ := json.Marshal(map[string]any{"url": page.URL})
	_, isErr, err := callTool(t, tools, ctx, "browser_open", openArgs)
	require.NoError(t, err)
	require.False(t, isErr)

	frames, stop, err := runtime.Stream()
	require.NoError(t, err)
	defer stop()

	select {
	case frame := <-frames:
		require.NotEmpty(t, frame)
		assert.Equal(t, byte(0xFF), frame[0], "JPEG 应以 0xFF 开头")
		assert.Equal(t, byte(0xD8), frame[1], "JPEG 应以 0xFFD8 开头")
	case <-time.After(10 * time.Second):
		t.Fatal("10 秒内没有收到推流帧")
	}
}

// TestBrowserBlocksForeignHost 白名单外地址即使工具被调用也必须拒绝
func TestBrowserBlocksForeignHost(t *testing.T) {
	runtime, tools := testRuntime(t, true)
	runtime.cfg = Config{Enabled: true, Timeout: 10 * time.Second}

	args, _ := json.Marshal(map[string]any{"url": "https://example.com"})
	text, isErr, err := callTool(t, tools, context.Background(), "browser_open", args)
	require.NoError(t, err)
	assert.True(t, isErr, "白名单外地址必须被拒绝")
	assert.Contains(t, text, "不在白名单内")
}
