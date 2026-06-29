/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 02:56:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 03:22:00
 * @FilePath: \go-stress\internal\mcp\browser\tools_guard.go
 * @Description: 浏览器运行时、地址校验、截图路径与审计
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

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
