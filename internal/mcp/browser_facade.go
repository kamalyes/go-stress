/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:35:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:35:00
 * @FilePath: \go-stress\mcp\browser_facade.go
 * @Description: 浏览器模块门面：对外类型别名与薄委托，调用方无需感知内部包
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package mcp

import (
	"context"

	"github.com/kamalyes/go-stress/internal/mcp/browser"
)

// 授权相关类型别名：助手与终端直接使用 mcp 包名即可
type (
	ApprovalRequest   = browser.ApprovalRequest
	ApprovalDecision  = browser.ApprovalDecision
	Approver          = browser.Approver
	BrowserLive       = browser.Live
	BrowserActionView = browser.ActionView
)

// 授权范围与动作类型
const (
	ApprovalKindBrowserHost = browser.ApprovalKindBrowserHost
	ApprovalKindTool        = browser.ApprovalKindTool
	ApprovalScopeSession    = browser.ApprovalScopeSession
	ApprovalScopeAlways     = browser.ApprovalScopeAlways
)

// 浏览器相关环境变量（文档与测试用）
const (
	BrowserEnabledEnv   = browser.BrowserEnabledEnv
	BrowserAllowEnv     = browser.BrowserAllowEnv
	BrowserHeadlessEnv  = browser.BrowserHeadlessEnv
	BrowserChromeEnv    = browser.BrowserChromeEnv
	BrowserTimeoutEnv   = browser.BrowserTimeoutEnv
	BrowserAuditEnv     = browser.BrowserAuditEnv
	BrowserProfileEnv   = browser.BrowserProfileEnv
	BrowserAllowFileEnv = browser.BrowserAllowFileEnv
)

// ErrBrowserNotRunning 浏览器尚未启动
var ErrBrowserNotRunning = browser.ErrBrowserNotRunning

// enableBrowser 组装浏览器模块并注册它的工具
func (s *Server) enableBrowser() {
	s.browserRT = browser.New(browser.Options{
		Config:      browser.ConfigFromEnv(),
		Log:         s.log,
		WorkDir:     s.reg.WorkDir,
		ResolvePath: s.reg.ResolvePath,
		Register: func(tool browser.Tool) {
			s.addTool(&Tool{
				Name:        tool.Name,
				Description: tool.Description,
				InputSchema: tool.InputSchema,
				Call:        tool.Call,
			})
		},
	})
}

// SetApprover 挂载人工授权回调；浏览器域名与高风险工具都会先问用户
func (s *Server) SetApprover(approver Approver) {
	// 工具级授权与浏览器共用同一个回调：由 assistant 按审批模式统一裁决
	s.toolApproverMu.Lock()
	s.toolApprover = approver
	s.toolApproverMu.Unlock()

	if s.browserRT == nil {
		return
	}
	s.browserRT.SetApprover(approver)
}

// BrowserLive 读浏览器实时状态（地址、标题、动作时间线、推流订阅数）
func (s *Server) BrowserLive(ctx context.Context) BrowserLive {
	if s.browserRT == nil {
		return BrowserLive{}
	}
	return s.browserRT.Live(ctx)
}

// BrowserFrame 抓一帧视口 JPEG
func (s *Server) BrowserFrame(ctx context.Context) ([]byte, error) {
	if s.browserRT == nil {
		return nil, ErrBrowserNotRunning
	}
	return s.browserRT.Frame(ctx)
}

// BrowserStream 订阅实时画面（CDP screencast）
func (s *Server) BrowserStream() (<-chan []byte, func(), error) {
	if s.browserRT == nil {
		return nil, nil, ErrBrowserNotRunning
	}
	return s.browserRT.Stream()
}

// SetBrowserHeadless 切换无头 / 真实窗口；返回重启后恢复的地址
func (s *Server) SetBrowserHeadless(ctx context.Context, headless bool) (string, error) {
	if s.browserRT == nil {
		return "", ErrBrowserNotRunning
	}
	return s.browserRT.SetHeadless(ctx, headless)
}

// Close 释放浏览器进程（Master 退出时调用）
func (s *Server) Close() error {
	if s.browserRT == nil {
		return nil
	}
	return s.browserRT.Close()
}
