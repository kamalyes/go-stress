/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 02:56:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 03:22:00
 * @FilePath: \go-stress\mcp\browser.go
 * @Description: 浏览器工具：内置 CDP 驱动本地 Chrome，默认关闭且只放开白名单域名
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// 浏览器工具的全部开关都走环境变量，不落配置文件，避免白名单被误改成放开全部
const (
	// BrowserEnabledEnv 总开关：默认关闭，需要显式设成 true
	BrowserEnabledEnv = "GO_STRESS_BROWSER_ENABLED"
	// BrowserAllowEnv 域名白名单，逗号分隔；支持 *.example.com 与 *（放开全部）
	BrowserAllowEnv = "GO_STRESS_BROWSER_ALLOW"
	// BrowserHeadlessEnv 是否无头运行，默认 true；设成 false 会弹出真实窗口
	BrowserHeadlessEnv = "GO_STRESS_BROWSER_HEADLESS"
	// BrowserChromeEnv 浏览器可执行文件路径，为空时自动探测常见安装位置
	BrowserChromeEnv = "GO_STRESS_BROWSER_CHROME"
	// BrowserTimeoutEnv 单次操作超时秒数，默认 25
	BrowserTimeoutEnv = "GO_STRESS_BROWSER_TIMEOUT_SECONDS"
	// BrowserAuditEnv 审计日志路径；off/none/false/0 关闭审计
	BrowserAuditEnv = "GO_STRESS_BROWSER_AUDIT"
	// BrowserProfileEnv 浏览器用户目录，默认 ~/.go-stress/browser-profile
	BrowserProfileEnv = "GO_STRESS_BROWSER_PROFILE"
)

const (
	// defaultBrowserTimeout 单次操作默认超时
	defaultBrowserTimeout = 25 * time.Second
	// maxBrowserSnapshotElements 单次快照返回的元素上限
	maxBrowserSnapshotElements = 120
	// maxBrowserTextRunes 单次快照返回的正文上限（字符）
	maxBrowserTextRunes = 6000
	// maxBrowserAuditDetail 审计日志里单条详情上限
	maxBrowserAuditDetail = 240
	// browserSettleAfterAction 点击/输入后等待跳转与渲染的时间
	browserSettleAfterAction = 800 * time.Millisecond
)

// Config 浏览器工具配置
type Config struct {
	// Enabled 总开关
	Enabled bool
	// AllowAll 白名单里的 * 表示放开全部域名
	AllowAll bool
	// AllowHosts 白名单域名（已小写）
	AllowHosts []string
	// Headless 是否无头运行
	Headless bool
	// ChromePath 浏览器可执行文件
	ChromePath string
	// Timeout 单次操作超时
	Timeout time.Duration
	// AuditPath 审计日志；空串表示不落审计
	AuditPath string
	// ProfileDir 浏览器用户目录
	ProfileDir string
	// AllowFile 永久白名单文件；空串表示不落盘（只做进程内授权）
	AllowFile string
}

// ConfigFromEnv 读取浏览器工具配置
func ConfigFromEnv() Config {
	cfg := Config{
		Enabled:    envFlag(BrowserEnabledEnv, false),
		Headless:   envFlag(BrowserHeadlessEnv, true),
		ChromePath: strings.TrimSpace(os.Getenv(BrowserChromeEnv)),
		Timeout:    defaultBrowserTimeout,
		AuditPath:  browserAuditPathFromEnv(),
		ProfileDir: strings.TrimSpace(os.Getenv(BrowserProfileEnv)),
		AllowFile:  browserAllowFileFromEnv(),
	}
	if cfg.ProfileDir == "" {
		cfg.ProfileDir = defaultBrowserProfile()
	}
	if seconds, err := strconv.Atoi(strings.TrimSpace(os.Getenv(BrowserTimeoutEnv))); err == nil && seconds > 0 && seconds <= 600 {
		cfg.Timeout = time.Duration(seconds) * time.Second
	}
	for _, item := range strings.Split(os.Getenv(BrowserAllowEnv), ",") {
		host := strings.ToLower(strings.TrimSpace(item))
		if host == "" {
			continue
		}
		if host == "*" {
			cfg.AllowAll = true
			continue
		}
		cfg.AllowHosts = append(cfg.AllowHosts, host)
	}
	return cfg
}

// browserAuditPathFromEnv 审计日志路径；默认落在 ~/.go-stress/browser-audit.log
func browserAuditPathFromEnv() string {
	raw := strings.TrimSpace(os.Getenv(BrowserAuditEnv))
	switch strings.ToLower(raw) {
	case "off", "none", "false", "0":
		return ""
	}
	if raw == "" {
		return filepath.Join(goStressHomeDir(), "browser-audit.log")
	}
	if abs, err := filepath.Abs(raw); err == nil {
		return abs
	}
	return raw
}

// defaultBrowserProfile 默认浏览器用户目录
func defaultBrowserProfile() string {
	return filepath.Join(goStressHomeDir(), "browser-profile")
}

// goStressHomeDir 本工具的本地数据根目录
func goStressHomeDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(os.TempDir(), "go-stress")
	}
	return filepath.Join(home, ".go-stress")
}

// envFlag 解析布尔型环境变量；未设置时返回默认值
func envFlag(key string, fallback bool) bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch raw {
	case "":
		return fallback
	case "1", "true", "yes", "on", "y":
		return true
	case "0", "false", "no", "off", "n":
		return false
	default:
		return fallback
	}
}

// hostAllowed 判断主机是否在白名单内；回环地址始终放行，方便本地联调
func (c Config) hostAllowed(host string) bool {
	host = normalizeBrowserHost(host)
	if host == "" {
		return false
	}
	if c.AllowAll {
		return true
	}
	if isLoopbackHost(host) {
		return true
	}
	for _, rule := range c.AllowHosts {
		if matchBrowserHost(rule, host) {
			return true
		}
	}
	return false
}

// normalizeBrowserHost 小写、去端口、去 IPv6 方括号与末尾点
func normalizeBrowserHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	host = strings.TrimSuffix(host, ".")
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	return strings.Trim(host, "[]")
}

// matchBrowserHost 精确匹配，或 *.example.com 匹配子域与其本身
func matchBrowserHost(rule, host string) bool {
	rule = normalizeBrowserHost(rule)
	if rule == "" {
		return false
	}
	if rule == host {
		return true
	}
	if strings.HasPrefix(rule, "*.") {
		suffix := rule[1:]
		return strings.HasSuffix(host, suffix) || host == rule[2:]
	}
	return false
}

// isLoopbackHost 判断是否本机地址
func isLoopbackHost(host string) bool {
	if host == "localhost" || host == "::1" {
		return true
	}
	return strings.HasPrefix(host, "127.")
}

// registerTools 注册浏览器工具；未开启时不注册，模型也就看不到这些能力
func (r *Runtime) registerTools() {
	if !r.Enabled() {
		return
	}

	r.registerTool(&Tool{
		Name: "browser_open",
		Description: "用本机 Chrome 打开一个网页（只允许白名单域名，默认仅本机地址）" +
			"返回标题、正文摘要与可交互元素列表（带 ref）；后续点击/输入用 ref 定位",
		InputSchema: objectSchema(map[string]any{
			"url":          prop("string", "要打开的 http/https 地址"),
			"wait_seconds": prop("integer", "等待加载的秒数，默认 25"),
		}, "url"),
		Call: r.browserOpenTool,
	})

	r.registerTool(&Tool{
		Name: "browser_snapshot",
		Description: "读取当前页面的标题、地址、正文摘要与可交互元素列表ref 只在下一次快照前有效，" +
			"点击或输入前先取一次快照",
		InputSchema: objectSchema(map[string]any{
			"max_elements": prop("integer", "最多返回多少个可交互元素，默认 120"),
			"max_chars":    prop("integer", "正文摘要最大字符数，默认 6000"),
		}),
		Call: r.browserSnapshotTool,
	})

	r.registerTool(&Tool{
		Name: "browser_click",
		Description: "点击页面元素优先用 snapshot 返回的 ref，也可直接给 CSS selector" +
			"点击后若跳转到白名单外域名会被拦下并回到空白页",
		InputSchema: objectSchema(map[string]any{
			"ref":      prop("integer", "browser_snapshot 返回的元素 ref"),
			"selector": prop("string", "CSS 选择器，给定时优先于 ref"),
		}),
		Call: r.browserClickTool,
	})

	r.registerTool(&Tool{
		Name: "browser_type",
		Description: "在输入框/文本域中填写内容（自动触发 input/change 事件，兼容受控组件），" +
			"submit=true 时提交所在表单或按回车",
		InputSchema: objectSchema(map[string]any{
			"ref":      prop("integer", "browser_snapshot 返回的元素 ref"),
			"selector": prop("string", "CSS 选择器，给定时优先于 ref"),
			"text":     prop("string", "要填入的文本"),
			"submit":   prop("boolean", "填完后是否提交，默认 false"),
		}, "text"),
		Call: r.browserTypeTool,
	})

	r.registerTool(&Tool{
		Name: "browser_eval",
		Description: "在当前页面执行一段 JavaScript 并返回结果（需 JSON 可序列化）" +
			"适合取页面里的数据、读 localStorage、做复杂断言；不要用它绕过白名单",
		InputSchema: objectSchema(map[string]any{
			"expression": prop("string", "JS 表达式或自执行函数，如 document.querySelectorAll('a').length"),
		}, "expression"),
		Call: r.browserEvalTool,
	})

	r.registerTool(&Tool{
		Name: "browser_screenshot",
		Description: "截图并保存到工作目录（默认 browser-shots/ 下），返回文件路径" +
			"截图给人看，模型自己看不到图像内容",
		InputSchema: objectSchema(map[string]any{
			"path":      prop("string", "保存路径（相对工作目录），默认自动命名"),
			"full_page": prop("boolean", "是否整页截图，默认 false（只截视口）"),
		}),
		Call: r.browserScreenshotTool,
	})

	r.registerTool(&Tool{
		Name:        "browser_close",
		Description: "关闭浏览器并释放进程长时间不用时调用，避免本机残留窗口",
		InputSchema: objectSchema(nil),
		Call:        r.browserCloseTool,
	})
}

// browserSnapshot 页面快照
type browserSnapshot struct {
	Title    string           `json:"title"`
	URL      string           `json:"url"`
	Text     string           `json:"text"`
	Elements []browserElement `json:"elements"`
}

// browserElement 可交互元素
type browserElement struct {
	Ref   int    `json:"ref"`
	Tag   string `json:"tag"`
	Type  string `json:"type,omitempty"`
	Name  string `json:"name,omitempty"`
	ID    string `json:"id,omitempty"`
	Label string `json:"label,omitempty"`
	Href  string `json:"href,omitempty"`
}

// browserOpenTool 打开页面并返回首屏快照
func (r *Runtime) browserOpenTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		URL         string `json:"url"`
		WaitSeconds int    `json:"wait_seconds"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	started := time.Now()

	target, err := r.browserCheckAddress(ctx, "browser_open", in.URL)
	if err != nil {
		r.auditBrowser("browser_open", in.URL, false, err.Error(), time.Since(started))
		return nil, err
	}

	timeout := r.browserOpTimeout(in.WaitSeconds)

	rt, err := r.browserRuntime()
	if err != nil {
		r.auditBrowser("browser_open", target, false, err.Error(), time.Since(started))
		return nil, err
	}
	if err := rt.navigate(ctx, target, timeout); err != nil {
		r.auditBrowser("browser_open", target, true, "打开失败: "+err.Error(), time.Since(started))
		return nil, err
	}
	if err := r.browserGuardCurrent(ctx, rt, "browser_open"); err != nil {
		// 不再把页面导航到空白页：跳转是站点行为，抹掉现场反而让用户失去上下文
		r.auditBrowser("browser_open", target, false, "跳转后越界: "+err.Error(), time.Since(started))
		return nil, err
	}

	snap, err := r.takeSnapshot(ctx, rt, maxBrowserSnapshotElements, maxBrowserTextRunes)
	if err != nil {
		r.auditBrowser("browser_open", target, true, "快照失败: "+err.Error(), time.Since(started))
		return nil, err
	}
	r.auditBrowser("browser_open", snap.URL, true, snap.Title, time.Since(started))
	return map[string]any{
		"ok":       true,
		"url":      snap.URL,
		"title":    snap.Title,
		"text":     snap.Text,
		"elements": snap.Elements,
		"summary":  fmt.Sprintf("已打开 %s（%d 个可交互元素）", snap.URL, len(snap.Elements)),
	}, nil
}

// browserSnapshotTool 读取当前页面快照
func (r *Runtime) browserSnapshotTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		MaxElements int `json:"max_elements"`
		MaxChars    int `json:"max_chars"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, fmt.Errorf("参数解析失败: %w", err)
		}
	}
	started := time.Now()

	rt, err := r.browserRuntime()
	if err != nil {
		r.auditBrowser("browser_snapshot", "", false, err.Error(), time.Since(started))
		return nil, err
	}
	if err := r.browserGuardCurrent(ctx, rt, "browser_snapshot"); err != nil {
		r.auditBrowser("browser_snapshot", "", false, err.Error(), time.Since(started))
		return nil, err
	}

	elements := in.MaxElements
	if elements <= 0 || elements > maxBrowserSnapshotElements {
		elements = maxBrowserSnapshotElements
	}
	chars := in.MaxChars
	if chars <= 0 || chars > maxBrowserTextRunes {
		chars = maxBrowserTextRunes
	}

	snap, err := r.takeSnapshot(ctx, rt, elements, chars)
	if err != nil {
		r.auditBrowser("browser_snapshot", "", true, "失败: "+err.Error(), time.Since(started))
		return nil, err
	}
	r.auditBrowser("browser_snapshot", snap.URL, true, snap.Title, time.Since(started))
	return map[string]any{
		"ok":       true,
		"url":      snap.URL,
		"title":    snap.Title,
		"text":     snap.Text,
		"elements": snap.Elements,
		"summary":  fmt.Sprintf("%s（%d 个可交互元素）", snap.Title, len(snap.Elements)),
	}, nil
}

// browserClickTool 点击元素
func (r *Runtime) browserClickTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in browserTargetInput
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	expression, err := browserElementExpression(in.Ref, in.Selector)
	if err != nil {
		return nil, err
	}
	return r.runBrowserAction(ctx, "browser_click", in.Label(), fmt.Sprintf(browserClickTemplate, expression))
}

// browserTypeTool 填写文本并可提交
func (r *Runtime) browserTypeTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		browserTargetInput
		Text   string `json:"text"`
		Submit bool   `json:"submit"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	expression, err := browserElementExpression(in.Ref, in.Selector)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(in.Text)
	if err != nil {
		return nil, fmt.Errorf("文本序列化失败: %w", err)
	}
	return r.runBrowserAction(ctx, "browser_type", in.Label(),
		fmt.Sprintf(browserTypeTemplate, expression, string(encoded), in.Submit, in.Submit))
}

// browserEvalTool 在页面执行 JS
func (r *Runtime) browserEvalTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Expression string `json:"expression"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	expression := strings.TrimSpace(in.Expression)
	if expression == "" {
		return nil, errors.New("expression 不能为空")
	}
	return r.runBrowserAction(ctx, "browser_eval", "", expression)
}

// browserScreenshotTool 截图落盘
func (r *Runtime) browserScreenshotTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Path     string `json:"path"`
		FullPage bool   `json:"full_page"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, fmt.Errorf("参数解析失败: %w", err)
		}
	}
	started := time.Now()

	target, err := r.resolveScreenshotPath(in.Path)
	if err != nil {
		return nil, err
	}

	rt, err := r.browserRuntime()
	if err != nil {
		r.auditBrowser("browser_screenshot", "", false, err.Error(), time.Since(started))
		return nil, err
	}
	if err := r.browserGuardCurrent(ctx, rt, "browser_screenshot"); err != nil {
		r.auditBrowser("browser_screenshot", "", false, err.Error(), time.Since(started))
		return nil, err
	}

	result, err := rt.call(ctx, rt.session, "Page.captureScreenshot", map[string]any{
		"format":                "png",
		"captureBeyondViewport": in.FullPage,
		"fromSurface":           true,
	})
	if err != nil {
		r.auditBrowser("browser_screenshot", "", true, "截图失败: "+err.Error(), time.Since(started))
		return nil, fmt.Errorf("截图失败: %w", err)
	}
	var shot struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(result, &shot); err != nil {
		return nil, fmt.Errorf("解析截图结果失败: %w", err)
	}
	image, err := base64.StdEncoding.DecodeString(shot.Data)
	if err != nil {
		return nil, fmt.Errorf("解码截图失败: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return nil, fmt.Errorf("创建截图目录失败: %w", err)
	}
	if err := os.WriteFile(target, image, 0o644); err != nil {
		return nil, fmt.Errorf("写入截图失败: %w", err)
	}

	relative, _ := filepath.Rel(r.opts.WorkDir(), target)
	r.auditBrowser("browser_screenshot", relative, true, fmt.Sprintf("%d bytes", len(image)), time.Since(started))
	return map[string]any{
		"ok":       true,
		"path":     relative,
		"absolute": target,
		"bytes":    len(image),
		"summary":  fmt.Sprintf("截图已保存到 %s", relative),
	}, nil
}

// browserCloseTool 关闭浏览器
func (r *Runtime) browserCloseTool(_ context.Context, _ json.RawMessage) (any, error) {
	started := time.Now()
	r.rtMu.Lock()
	rt := r.rt
	r.rt = nil
	r.rtMu.Unlock()

	if rt == nil {
		return map[string]any{"ok": true, "summary": "浏览器未启动，无需关闭"}, nil
	}
	rt.Close()
	r.auditBrowser("browser_close", "", true, "已关闭", time.Since(started))
	return map[string]any{"ok": true, "summary": "浏览器已关闭"}, nil
}

// browserTargetInput 元素定位参数
type browserTargetInput struct {
	Ref      int    `json:"ref"`
	Selector string `json:"selector"`
}

// Label 审计日志里的目标描述
func (in browserTargetInput) Label() string {
	if selector := strings.TrimSpace(in.Selector); selector != "" {
		return "selector=" + selector
	}
	if in.Ref > 0 {
		return fmt.Sprintf("ref=%d", in.Ref)
	}
	return ""
}

// runBrowserAction 统一执行点击/输入/求值：先校验域名，执行后再校验一次
func (r *Runtime) runBrowserAction(ctx context.Context, tool, label, expression string) (any, error) {
	started := time.Now()

	rt, err := r.browserRuntime()
	if err != nil {
		r.auditBrowser(tool, label, false, err.Error(), time.Since(started))
		return nil, err
	}
	if err := r.browserGuardCurrent(ctx, rt, tool); err != nil {
		r.auditBrowser(tool, label, false, err.Error(), time.Since(started))
		return nil, err
	}

	// 点击/输入前先保证页面里有操作光标，用户能在实时画面里看到落点
	if tool == "browser_click" || tool == "browser_type" {
		r.ensureBrowserOverlay(ctx, rt)
	}

	raw, err := rt.evaluate(ctx, expression)
	if err != nil {
		r.auditBrowser(tool, label, true, "失败: "+err.Error(), time.Since(started))
		return nil, err
	}

	if tool != "browser_eval" {
		// 点击可能触发跳转或异步渲染，等页面稳定后再判断落地页
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(browserSettleAfterAction):
		}
	}

	current := rt.locationHref(ctx)
	if err := r.browserEnsureHref(ctx, tool, current); err != nil {
		// 保留现场：后续动作仍会先过白名单校验，不会悄悄在越界页面继续操作
		r.auditBrowser(tool, label, false, "动作后越界: "+err.Error(), time.Since(started))
		return nil, err
	}

	// 页面脚本返回 {ok:false} 时按失败处理，模型能立刻纠正定位方式
	var scriptResult map[string]any
	if json.Unmarshal(raw, &scriptResult) == nil {
		if ok, exists := scriptResult["ok"]; exists {
			if succeeded, isBool := ok.(bool); isBool && !succeeded {
				message, _ := scriptResult["error"].(string)
				if message == "" {
					message = "页面脚本执行失败"
				}
				r.auditBrowser(tool, label, true, message, time.Since(started))
				return map[string]any{"ok": false, "error": message, "url": current}, nil
			}
		}
	}

	// 把脚本结果还原成 JSON 值再回传，避免中文被转义成 \uXXXX 影响可读性
	var result any = string(raw)
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err == nil {
		result = decoded
	}

	r.auditBrowser(tool, label, true, current, time.Since(started))
	return map[string]any{
		"ok":      true,
		"url":     current,
		"result":  result,
		"summary": fmt.Sprintf("%s 执行完成，当前页面 %s", tool, current),
	}, nil
}

// takeSnapshot 注入脚本采集页面结构与正文
func (r *Runtime) takeSnapshot(ctx context.Context, rt *chromeRuntime, maxElements, maxChars int) (*browserSnapshot, error) {
	expression := fmt.Sprintf(browserSnapshotTemplate, maxElements, maxChars)
	raw, err := rt.evaluate(ctx, expression)
	if err != nil {
		return nil, err
	}
	var snap browserSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, fmt.Errorf("解析页面快照失败: %w", err)
	}
	return &snap, nil
}

// browserRuntime 取当前浏览器实例，没有就按需启动
func (r *Runtime) browserRuntime() (*chromeRuntime, error) {
	r.rtMu.Lock()
	defer r.rtMu.Unlock()

	if r.rt != nil {
		return r.rt, nil
	}
	rt, err := launchChrome(r.cfg)
	if err != nil {
		return nil, err
	}
	r.cast.reset()
	r.rt = rt
	r.log.InfoKV("🌐 浏览器工具已启动", "chrome", r.cfg.ChromePath, "headless", r.cfg.Headless)
	return rt, nil
}

// Close 释放浏览器进程（Master 退出时调用）
func (r *Runtime) Close() error {
	r.rtMu.Lock()
	rt := r.rt
	r.rt = nil
	r.rtMu.Unlock()
	if rt != nil {
		rt.Close()
	}
	r.cast.reset()
	return nil
}

// browserOpTimeout 把秒参数换算成超时并收敛到合理区间
func (r *Runtime) browserOpTimeout(seconds int) time.Duration {
	if seconds <= 0 {
		return r.cfg.Timeout
	}
	timeout := time.Duration(seconds) * time.Second
	if timeout < 5*time.Second {
		return 5 * time.Second
	}
	if timeout > 120*time.Second {
		return 120 * time.Second
	}
	return timeout
}

// browserParseAddress 校验地址协议与主机名格式，不判断白名单
func browserParseAddress(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, errors.New("url 不能为空")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("地址解析失败: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("只支持 http / https 地址，收到: %s", scheme)
	}
	if normalizeBrowserHost(parsed.Host) == "" {
		return nil, errors.New("地址缺少主机名")
	}
	return parsed, nil
}

// browserCheckAddress 校验地址并在需要时走人工授权，返回规范化后的地址
func (r *Runtime) browserCheckAddress(ctx context.Context, tool, rawURL string) (string, error) {
	parsed, err := browserParseAddress(rawURL)
	if err != nil {
		return "", err
	}
	if err := r.browserEnsureHost(ctx, tool, normalizeBrowserHost(parsed.Host)); err != nil {
		return "", err
	}
	return parsed.String(), nil
}

// browserGuardCurrent 读取当前页地址并校验；越界时走人工授权
func (r *Runtime) browserGuardCurrent(ctx context.Context, rt *chromeRuntime, tool string) error {
	return r.browserEnsureHref(ctx, tool, rt.locationHref(ctx))
}

// browserEnsureHref 校验给定地址；越界时走人工授权
func (r *Runtime) browserEnsureHref(ctx context.Context, tool, href string) error {
	trimmed := strings.TrimSpace(href)
	if trimmed == "" || trimmed == "about:blank" {
		return nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("当前页面地址异常: %w", err)
	}
	// Chrome 打不开页面时会跳自己的错误页，别把它当成「白名单外域名」去要授权
	if parsed.Scheme == "chrome-error" || normalizeBrowserHost(parsed.Host) == "chromewebdata" {
		return errors.New("页面没有加载成功（连接失败或超时），先确认目标地址可访问")
	}
	host := normalizeBrowserHost(parsed.Host)
	if host == "" {
		return errors.New("当前页面没有有效主机名")
	}
	return r.browserEnsureHost(ctx, tool, host)
}

// resolveScreenshotPath 计算截图落盘路径，必须落在工作目录内
func (r *Runtime) resolveScreenshotPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		name := fmt.Sprintf("shot-%s.png", time.Now().Format("20060102-150405"))
		return filepath.Join(r.opts.WorkDir(), "browser-shots", name), nil
	}
	resolved, err := r.opts.ResolvePath(trimmed)
	if err != nil {
		return "", err
	}
	if filepath.Ext(resolved) == "" {
		resolved += ".png"
	}
	return resolved, nil
}

// auditBrowser 每次浏览器动作落一行审计；无法写日志只告警，不挡功能
func (r *Runtime) auditBrowser(tool, target string, allowed bool, detail string, elapsed time.Duration) {
	// 实时面板不依赖审计文件，先记一次最近动作
	r.recordBrowserAction(tool, target, allowed, detail)

	if r.cfg.AuditPath == "" {
		return
	}
	status := "deny"
	if allowed {
		status = "allow"
	}
	line := fmt.Sprintf("%s\t%s\t%s\t%s\t%s\t%dms\n",
		time.Now().Format(time.RFC3339), tool, status,
		truncateAudit(target), truncateAudit(detail), elapsed.Milliseconds())

	path := r.cfg.AuditPath
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		r.log.WarnKV("浏览器审计目录不可用", "path", path, "error", err)
		return
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		r.log.WarnKV("浏览器审计日志写入失败", "path", path, "error", err)
		return
	}
	defer func() { _ = file.Close() }()
	if _, err := file.WriteString(line); err != nil {
		r.log.WarnKV("浏览器审计日志写入失败", "path", path, "error", err)
	}
}

// truncateAudit 去掉换行与制表符，避免把审计格式打散
func truncateAudit(raw string) string {
	replaced := strings.NewReplacer("\n", " ", "\r", " ", "\t", " ").Replace(raw)
	replaced = strings.TrimSpace(replaced)
	runes := []rune(replaced)
	if len(runes) > maxBrowserAuditDetail {
		return string(runes[:maxBrowserAuditDetail]) + "…"
	}
	return replaced
}

// browserElementExpression 生成定位表达式：selector 优先，其次 data-gs-ref
func browserElementExpression(ref int, selector string) (string, error) {
	if trimmed := strings.TrimSpace(selector); trimmed != "" {
		encoded, err := json.Marshal(trimmed)
		if err != nil {
			return "", fmt.Errorf("选择器序列化失败: %w", err)
		}
		return "document.querySelector(" + string(encoded) + ")", nil
	}
	if ref <= 0 {
		return "", errors.New("需要提供 ref（来自 browser_snapshot）或 selector")
	}
	return fmt.Sprintf("document.querySelector('[data-gs-ref=\"%d\"]')", ref), nil
}

// browserSnapshotTemplate 页面快照脚本：标记可交互元素并返回正文
const browserSnapshotTemplate = `(() => {
  const maxElements = %d;
  const maxText = %d;
  document.querySelectorAll('[data-gs-ref]').forEach((node) => node.removeAttribute('data-gs-ref'));
  const selector = 'a[href],button,input,select,textarea,[role="button"],[role="link"],[role="tab"],[role="menuitem"],[contenteditable="true"],[onclick]';
  const elements = [];
  let index = 0;
  for (const el of Array.from(document.querySelectorAll(selector))) {
    const rect = el.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) continue;
    const style = window.getComputedStyle(el);
    if (style.visibility === 'hidden' || style.display === 'none' || style.opacity === '0') continue;
    index += 1;
    el.setAttribute('data-gs-ref', String(index));
    const tag = el.tagName.toLowerCase();
    const raw = el.innerText || el.value || el.getAttribute('aria-label') || el.getAttribute('placeholder') || el.getAttribute('title') || el.getAttribute('alt') || '';
    elements.push({
      ref: index,
      tag: tag,
      type: (el.getAttribute('type') || '').toLowerCase(),
      name: el.getAttribute('name') || '',
      id: el.id || '',
      label: String(raw).replace(/\s+/g, ' ').trim().slice(0, 120),
      href: tag === 'a' ? el.href : ''
    });
    if (elements.length >= maxElements) break;
  }
  const body = document.body ? document.body.innerText : '';
  return {
    title: document.title,
    url: location.href,
    text: String(body).replace(/\n{3,}/g, '\n\n').slice(0, maxText),
    elements: elements
  };
})()`

// browserClickTemplate 点击脚本
const browserClickTemplate = `(() => {
  const el = %s;
  if (!el) return { ok: false, error: '未找到目标元素，请先 browser_snapshot 获取 ref' };
  el.scrollIntoView({ block: 'center', inline: 'center' });
  try { el.focus({ preventScroll: true }); } catch (err) {}
  const rect = el.getBoundingClientRect();
  if (window.__gsOverlay) {
    window.__gsOverlay.click(rect.left + rect.width / 2, rect.top + rect.height / 2);
  }
  el.click();
  return { ok: true, tag: el.tagName.toLowerCase(), label: String(el.innerText || el.value || '').replace(/\s+/g, ' ').trim().slice(0, 80) };
})()`

// browserTypeTemplate 输入脚本：走原生 setter 并派发事件，兼容 React 受控组件
const browserTypeTemplate = `(() => {
  const el = %s;
  if (!el) return { ok: false, error: '未找到目标元素，请先 browser_snapshot 获取 ref' };
  const text = %s;
  el.scrollIntoView({ block: 'center', inline: 'center' });
  try { el.focus(); } catch (err) {}
  if (window.__gsOverlay) {
    window.__gsOverlay.focus(el.getBoundingClientRect(), '输入：' + String(text).slice(0, 24));
  }
  if (el.isContentEditable) {
    el.textContent = text;
  } else {
    const proto = Object.getPrototypeOf(el);
    const descriptor = Object.getOwnPropertyDescriptor(proto, 'value');
    if (descriptor && descriptor.set) { descriptor.set.call(el, text); } else { el.value = text; }
  }
  el.dispatchEvent(new Event('input', { bubbles: true }));
  el.dispatchEvent(new Event('change', { bubbles: true }));
  if (%t) {
    const form = el.form;
    if (form && typeof form.requestSubmit === 'function') { form.requestSubmit(); }
    else if (form) { form.submit(); }
    else { el.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', code: 'Enter', keyCode: 13, which: 13, bubbles: true })); }
  }
  return { ok: true, submitted: %t, value: String(el.value || el.textContent || '').slice(0, 200) };
})()`
