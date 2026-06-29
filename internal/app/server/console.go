/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\app\server\console.go
 * @Description: 控制台 HTTP 服务器生命周期：路由、中间件与启停
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/assistant"
	coreaudit "github.com/kamalyes/go-stress/internal/core/audit"
	"github.com/kamalyes/go-stress/internal/distributed/master"
	"github.com/kamalyes/go-stress/internal/infra/observability"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/kamalyes/go-stress/internal/server/service"
)

// consoleServer 分布式管理 HTTP 服务器
//
// [EN] Distributed console HTTP server.
type consoleServer struct {
	master     *master.Master
	server     *http.Server
	logger     logger.ILogger
	svc        *service.Service
	controlSvc *service.ControlService
	audit      *coreaudit.AuditLog
	runsDir    string
	assistant  *assistant.Service
	toolbox    *mcp.Server // 与助手共用的 MCP 工具集；退出时需要回收浏览器进程
}

// newConsole 创建控制台 HTTP 服务器
//
// [EN] Creates the console HTTP server and wires all routes and middleware.
func newConsole(m *master.Master, port int, log logger.ILogger, svc *service.Service,
	controlSvc *service.ControlService, audit *coreaudit.AuditLog, runsDir string,
	assistantSvc *assistant.Service, toolbox *mcp.Server) (*consoleServer, error) {
	hs := &consoleServer{
		master:     m,
		logger:     log,
		svc:        svc,
		controlSvc: controlSvc,
		audit:      audit,
		runsDir:    runsDir,
		assistant:  assistantSvc,
		toolbox:    toolbox,
	}
	if hs.assistant == nil {
		hs.toolbox = mcp.NewServer(log, master.BuildVersion())
		hs.toolbox.SetRunsDir(runsDir)
		hs.assistant = assistant.New(assistant.SettingsFromEnv(), hs.toolbox, log)
		// 控制台有授权入口：白名单外域名先问用户，而不是直接拒绝
		hs.assistant.EnableApprovals()
	}

	// 远程 MCP 工具发现：异步执行，单个服务不可用不影响控制台启动
	if hs.toolbox != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			hs.toolbox.ReloadRemoteTools(ctx)
		}()
	}

	handler, err := hs.buildHandler()
	if err != nil {
		return nil, err
	}
	hs.server = &http.Server{
		Addr:    fmt.Sprintf(":%d", port),
		Handler: hs.corsMiddleware(observability.HTTPMiddleware(hs.authMiddleware(hs.logMiddleware(hs.bodyLimitMiddleware(handler))))),
	}
	return hs, nil
}

// Start 启动 HTTP 服务器
//
// [EN] Starts the console HTTP server asynchronously.
func (hs *consoleServer) Start() error {
	hs.logger.InfoKV("Starting HTTP server", "addr", hs.server.Addr)
	// 定时任务调度跟随控制台启动：到点派发提示词并推送结果
	if hs.assistant != nil {
		hs.assistant.StartAutomations()
	}

	go func() {
		if err := hs.server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			hs.logger.ErrorKV("HTTP server error", "error", err)
		}
	}()
	return nil
}

// Stop 停止 HTTP 服务器
//
// [EN] Stops the console HTTP server and releases MCP browser processes.
func (hs *consoleServer) Stop() error {
	if hs.assistant != nil {
		hs.assistant.StopAutomations()
	}
	if hs.toolbox != nil {
		if err := hs.toolbox.Close(); err != nil {
			hs.logger.WarnKV("回收浏览器进程失败", "error", err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return hs.server.Shutdown(ctx)
}
