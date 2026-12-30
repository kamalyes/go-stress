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
	"strings"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	controlpb "github.com/kamalyes/go-stress/apis/control"
	"github.com/kamalyes/go-stress/internal/distributed/control"
	"github.com/kamalyes/go-stress/internal/infra/gateway"
	"github.com/kamalyes/go-stress/internal/server/service/common"
	"github.com/kamalyes/go-stress/web"
	"google.golang.org/grpc/metadata"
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

	routes := gateway.NewMux(true,
		runtime.WithRoutingErrorHandler(
			func(ctx context.Context, mux *runtime.ServeMux, marshaler runtime.Marshaler, w http.ResponseWriter, r *http.Request, httpStatus int) {
				if httpStatus == http.StatusNotFound {
					pages.ServeHTTP(w, r)
					return
				}
				if httpStatus == http.StatusMethodNotAllowed {
					// 方法不匹配按 HTTP 语义返回 405，而不是默认路由错误的 501
					// [EN] Method mismatch returns 405 per HTTP semantics instead of the default 501.
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusMethodNotAllowed)
					_, _ = w.Write([]byte(`{"code":12, "message":"Method Not Allowed", "details":[]}`))
					return
				}
				runtime.DefaultRoutingErrorHandler(ctx, mux, marshaler, w, r, httpStatus)
			},
		),
		// 鉴权与审计需要原始请求信息：令牌、方法、路径、来源地址与是否 TLS
		// [EN] Auth and audit need the original request details: token, method, path, remote address and TLS.
		runtime.WithMetadata(func(_ context.Context, r *http.Request) metadata.MD {
			md := metadata.Pairs(
				common.MetadataAuthToken, extractToken(r),
				common.MetadataRequestMethod, r.Method,
				common.MetadataRequestPath, r.URL.Path,
				common.MetadataRemoteAddr, r.RemoteAddr,
			)
			if r.TLS != nil {
				md.Set(common.MetadataTLS, "1")
			}
			return md
		}),
		// 登录 Cookie 与文件下载头直接透传，其余元数据头保持默认前缀
		// [EN] Pass login cookies and download headers through directly; other metadata keeps the default prefix.
		runtime.WithOutgoingHeaderMatcher(func(key string) (string, bool) {
			switch strings.ToLower(key) {
			case "set-cookie":
				return "Set-Cookie", true
			case "content-disposition":
				return "Content-Disposition", true
			default:
				return runtime.MetadataHeaderPrefix + key, true
			}
		}),
	)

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
			{"鉴权", func() error {
				return consolepb.RegisterAuthServiceHandlerServer(ctx, routes, hs.svc)
			}},
			{"报告交付", func() error {
				return consolepb.RegisterReportServiceHandlerServer(ctx, routes, hs.svc)
			}},
			{"需求评审", func() error {
				return consolepb.RegisterRequirementServiceHandlerServer(ctx, routes, hs.svc)
			}},
			{"证据回归", func() error {
				return consolepb.RegisterRegressionServiceHandlerServer(ctx, routes, hs.svc)
			}},
			{"出口治理", func() error {
				return consolepb.RegisterEgressServiceHandlerServer(ctx, routes, hs.svc)
			}},
			{"资产图", func() error {
				return consolepb.RegisterGraphServiceHandlerServer(ctx, routes, hs.svc)
			}},
			{"长稳韧性", func() error {
				return consolepb.RegisterResilienceServiceHandlerServer(ctx, routes, hs.svc)
			}},
			{"控制台更新", func() error {
				return consolepb.RegisterUpdateServiceHandlerServer(ctx, routes, hs.svc)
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
	mux.HandleFunc("/api/v1/assistant/report-summary", hs.assistant.HandleReportSummary)
	mux.HandleFunc("/api/v1/assistant/context", hs.assistant.HandleContext)
	// Agent Hub：跨会话总览（运行中 / 待审批 / 最近会话）
	mux.HandleFunc("/api/v1/assistant/hub", hs.assistant.HandleHub)
	mux.HandleFunc("/api/v1/assistant/settings", hs.assistant.HandleSettings)
	// 会话列表与单会话：/sessions 更具体的路径要在 /sessions/ 之前注册
	mux.HandleFunc("/api/v1/assistant/sessions", hs.assistant.HandleSessions)
	mux.HandleFunc("/api/v1/assistant/sessions/", hs.assistant.HandleSession)
	mux.HandleFunc("/api/v1/assistant/skills", hs.assistant.HandleSkills)
	// 技能导入：含 dir/files 走技能包平铺注册并套用默认沙箱，其余复用 MCP skill_import
	mux.HandleFunc("/api/v1/assistant/skills/import", hs.assistant.HandleSkillImport)
	// 工具清单与 MCP 接入信息：「工具与技能」页用
	mux.HandleFunc("/api/v1/assistant/tools", hs.assistant.HandleTools)
	// 子 agent 角色清单：输入框角色选择器据此渲染
	mux.HandleFunc("/api/v1/assistant/agents", hs.assistant.HandleAgents)
	// 工具路由统计与权重：按意图裁剪工具子集后仍可查看每个工具的调用表现
	mux.HandleFunc("/api/v1/assistant/tool-router", hs.assistant.HandleToolRouter)
	mux.HandleFunc("/api/v1/assistant/memory", hs.assistant.HandleMemory)
	// 记忆体检清理：标记过期、合并重复
	mux.HandleFunc("/api/v1/assistant/memory/cleanup", hs.assistant.HandleMemoryCleanup)
	// 内置压测门禁清单：默认生效的通用压测纪律
	mux.HandleFunc("/api/v1/assistant/gates", hs.assistant.HandleGates)
	// 压测 Runbook/SOP：内置闭环 + 经验自动草稿
	mux.HandleFunc("/api/v1/assistant/runbooks", hs.assistant.HandleRunbooks)
	// 压测任务检查点：跨会话续接
	mux.HandleFunc("/api/v1/assistant/checkpoints", hs.assistant.HandleCheckpoints)
	mux.HandleFunc("/api/v1/assistant/approvals/", hs.assistant.HandleApproval)
	mux.HandleFunc("/api/v1/assistant/approval-mode", hs.assistant.HandleApprovalMode)
	// 规则化审批策略：按工具、命令、路径、域名与风险级别决定 allow / deny / ask
	mux.HandleFunc("/api/v1/assistant/approval-policies", hs.assistant.HandleApprovalPolicies)
	// 试跑失败自愈：查看诊断、应用补丁复跑与回滚
	mux.HandleFunc("/api/v1/assistant/heals/", hs.assistant.HandleHeal)
	// 控制台直接暴露 MCP Streamable HTTP 端点：与「工具与技能」页展示的 /mcp 一致，
	// 外部客户端不必再额外用 -mcp-port 拉起独立进程
	if hs.toolbox != nil {
		mux.Handle("/mcp", hs.toolbox.Handler())
		mux.Handle("/mcp/", hs.toolbox.Handler())
		mux.HandleFunc("/api/v1/mcp/remote", hs.toolbox.HandleRemoteMCP)
		mux.HandleFunc("/api/v1/mcp/remote/test", hs.toolbox.HandleRemoteMCPTest)
	}
	// Token 用量统计：按模型、今日与用量最高的会话聚合
	mux.HandleFunc("/api/v1/assistant/usage", hs.assistant.HandleUsage)
	// 多模型通道管理与运行统计
	mux.HandleFunc("/api/v1/assistant/channels", hs.assistant.HandleChannels)
	// 文档级知识库：上传/导入、列表、检索测试与删除
	mux.HandleFunc("/api/v1/assistant/knowledge", hs.assistant.HandleKnowledge)
	mux.HandleFunc("/api/v1/assistant/models", hs.assistant.HandleModels)
	mux.HandleFunc("/api/v1/assistant/model", hs.assistant.HandleModel)
	// 模型目录：内置 Provider / 模型 / 别名 / 角色回退链与用户覆盖合并结果
	mux.HandleFunc("/api/v1/assistant/model-catalog", hs.assistant.HandleModelCatalog)
	// 通知中心：任务、更新、审批等事件的内置通知列表与已读/删除操作
	mux.HandleFunc("/api/v1/assistant/notifications", hs.assistant.HandleNotifications)
	// 定时任务与 IM 推送：到点派发提示词，结果进会话并推送钉钉/企业微信
	mux.HandleFunc("/api/v1/assistant/automations", hs.assistant.HandleAutomations)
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
	// 运行时指标 JSON：控制台可观测页读取，与 Prometheus 文本共用同一份注册表
	mux.HandleFunc("/api/v1/observability/runtime", hs.handleObservabilityRuntime)
	// 自定义函数在线调试：填参数试跑模板/脚本，返回输出与报错
	mux.HandleFunc("/api/v1/functions/debug", hs.handleFunctionDebug)

	// 报告产物静态服务：/runs/<run_id>/index.html
	mux.Handle("/runs/", hs.runFilesHandler())
	// 操作审计：登录、配置、用例、计划、密钥、审批与更新的最近记录
	mux.HandleFunc("/api/v1/audit", hs.handleAudit)

	// 分布式管理页面（React 构建产物，前端路由由 index.html 兜底）
	mux.HandleFunc("/{$}", web.RedirectConsole)
	mux.HandleFunc("/distributed", web.RedirectConsole)
	mux.Handle("/distributed/", web.ConsoleHandler())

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
