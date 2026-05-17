/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\app\server\console_routes.go
 * @Description: 控制台路由装配：所有业务 RPC 直接注册到同一个 grpc-gateway ServeMux
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"context"
	"fmt"
	"net/http"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	controlpb "github.com/kamalyes/go-stress/apis/control"
	"github.com/kamalyes/go-stress/internal/distributed/control"
	"github.com/kamalyes/go-stress/internal/infra/gateway"
)

// buildHandler 构造控制台根处理器
//
// RPC 路由全部由 proto 注解生成的 HandlerServer 注册到同一个 grpc-gateway ServeMux，
// 这里不做任何按服务拆分 mux 或手写前缀分发；未命中 RPC 的请求交给页面 mux 兜底。
//
// [EN] Builds the root handler. Every RPC route comes from the generated HandlerServer on one
// [EN] grpc-gateway ServeMux, with no per-service mux or hand-written prefix dispatch; requests that
// [EN] match no RPC route fall back to the page mux.
func (hs *consoleServer) buildHandler() (http.Handler, error) {
	pages := http.NewServeMux()
	hs.registerAssistantRoutes(pages)
	hs.registerPageRoutes(pages)

	routes := gateway.NewMux(true, runtime.WithRoutingErrorHandler(
		func(ctx context.Context, mux *runtime.ServeMux, marshaler runtime.Marshaler, w http.ResponseWriter, r *http.Request, httpStatus int) {
			if httpStatus == http.StatusNotFound {
				pages.ServeHTTP(w, r)
				return
			}
			runtime.DefaultRoutingErrorHandler(ctx, mux, marshaler, w, r, httpStatus)
		},
	))

	ctx := context.Background()
	if hs.svc != nil {
		registrations := []struct {
			name string
			fn   func() error
		}{
			{"录制", func() error {
				return consolepb.RegisterRecordServiceHandlerServer(ctx, routes, hs.svc)
			}},
			{"用例", func() error {
				return consolepb.RegisterCaseServiceHandlerServer(ctx, routes, hs.svc)
			}},
			{"接口定义", func() error {
				return consolepb.RegisterApiDefServiceHandlerServer(ctx, routes, hs.svc)
			}},
			{"计划", func() error {
				return consolepb.RegisterPlanServiceHandlerServer(ctx, routes, hs.svc)
			}},
			{"数据源", func() error {
				return consolepb.RegisterDataSourceServiceHandlerServer(ctx, routes, hs.svc)
			}},
			{"导入工具箱", func() error {
				return consolepb.RegisterImportServiceHandlerServer(ctx, routes, hs.svc)
			}},
			{"积木流程", func() error {
				return consolepb.RegisterFlowServiceHandlerServer(ctx, routes, hs.svc)
			}},
		}
		for _, registration := range registrations {
			if err := registration.fn(); err != nil {
				return nil, fmt.Errorf("注册%s网关路由失败: %w", registration.name, err)
			}
		}
	}

	controlService := hs.controlSvc
	if controlService != nil {
		if err := controlpb.RegisterControlServiceHandlerServer(ctx, routes, controlService); err != nil {
			return nil, fmt.Errorf("注册控制面网关路由失败: %w", err)
		}
		// SSE 把 server-stream 转成 text/event-stream；后注册优先，覆盖 proto 生成的流式路由
		// [EN] SSE converts the server stream into text/event-stream; registering later overrides
		// [EN] the streaming route generated from the proto.
		if err := routes.HandlePath(http.MethodGet, "/api/v1/stream", func(w http.ResponseWriter, r *http.Request, _ map[string]string) {
			control.StreamHandler(controlService)(w, r)
		}); err != nil {
			return nil, fmt.Errorf("注册控制面 SSE 路由失败: %w", err)
		}
	}
	return routes, nil
}

// registerAssistantRoutes AI 助手接口：与 MCP 共用工具集
//
// [EN] AI assistant routes sharing the MCP toolbox.
func (hs *consoleServer) registerAssistantRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/assistant/status", hs.assistant.HandleStatus)
	mux.HandleFunc("/api/v1/assistant/chat", hs.assistant.HandleChat)
	mux.HandleFunc("/api/v1/assistant/context", hs.assistant.HandleContext)
	// Agent Hub：跨会话总览（运行中 / 待审批 / 最近会话）
	mux.HandleFunc("/api/v1/assistant/hub", hs.assistant.HandleHub)
	mux.HandleFunc("/api/v1/assistant/settings", hs.assistant.HandleSettings)
	// 会话列表与单会话：/sessions 更具体的路径要在 /sessions/ 之前注册
	mux.HandleFunc("/api/v1/assistant/sessions", hs.assistant.HandleSessions)
	mux.HandleFunc("/api/v1/assistant/sessions/", hs.assistant.HandleSession)
	mux.HandleFunc("/api/v1/assistant/skills", hs.assistant.HandleSkills)
	// 外部技能导入：复用 MCP 的 skill_import
	mux.HandleFunc("/api/v1/assistant/skills/import", hs.assistant.HandleSkillImport)
	// 工具清单与 MCP 接入信息：「工具与技能」页用
	mux.HandleFunc("/api/v1/assistant/tools", hs.assistant.HandleTools)
	// 子 agent 角色清单：输入框角色选择器据此渲染
	mux.HandleFunc("/api/v1/assistant/agents", hs.assistant.HandleAgents)
	mux.HandleFunc("/api/v1/assistant/memory", hs.assistant.HandleMemory)
	mux.HandleFunc("/api/v1/assistant/approvals/", hs.assistant.HandleApproval)
	mux.HandleFunc("/api/v1/assistant/approval-mode", hs.assistant.HandleApprovalMode)
	mux.HandleFunc("/api/v1/assistant/models", hs.assistant.HandleModels)
	mux.HandleFunc("/api/v1/assistant/model", hs.assistant.HandleModel)
	// 停止单条工具调用：卡住的命令单独停，不必中止整轮对话
	mux.HandleFunc("/api/v1/assistant/tools/", hs.assistant.HandleCancelTool)
	// 实时画面：状态轮询 + 推流 + 真实窗口切换
	mux.HandleFunc("/api/v1/assistant/browser/live", hs.assistant.HandleBrowserLive)
	mux.HandleFunc("/api/v1/assistant/browser/frame", hs.assistant.HandleBrowserFrame)
	mux.HandleFunc("/api/v1/assistant/browser/stream", hs.assistant.HandleBrowserStream)
	mux.HandleFunc("/api/v1/assistant/browser/window", hs.assistant.HandleBrowserWindow)
}

// registerPageRoutes 指标、报告产物与页面路由
//
// [EN] Metrics, run artifacts and page routes.
func (hs *consoleServer) registerPageRoutes(mux *http.ServeMux) {
	// Prometheus 指标
	mux.HandleFunc("/metrics", hs.handleMetrics)

	// 报告产物静态服务：/runs/<run_id>/index.html
	mux.Handle("/runs/", hs.runFilesHandler())

	// 分布式管理页面（React 构建产物，前端路由由 index.html 兜底）
	mux.HandleFunc("/", hs.handleIndex)
	mux.HandleFunc("/distributed", hs.handleConsoleIndex)
	mux.Handle("/distributed/", hs.consoleHandler())

	// 实时报告页面（展示聚合数据），取数同样走控制面 RPC
	mux.HandleFunc("/realtime", hs.handleRealtime)
	// 报告页顶部的暂停/停止按钮打的是这三个固定路径；暂停在分布式模式下不支持
	mux.HandleFunc("/api/stop", hs.handleReportStop)
	mux.HandleFunc("/api/pause", hs.handleReportPauseUnsupported)
	mux.HandleFunc("/api/resume", hs.handleReportPauseUnsupported)
	mux.HandleFunc("/api/details", hs.handleDetails)

	// 静态资源路由（用于实时报告页面）
	mux.HandleFunc("/report.css", hs.handleReportCSS)
	mux.HandleFunc("/report.js", hs.handleReportJS)
	mux.HandleFunc("/report_actions.js", hs.handleReportActionsJS)
}
