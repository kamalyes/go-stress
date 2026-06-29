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
	"net"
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
