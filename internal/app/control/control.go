/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\app\control\control.go
 * @Description: control 进程：HTTP / SSE 边缘，全部状态与调度都在 master
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package control

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	controlpb "github.com/kamalyes/go-stress/apis/control"
	"github.com/kamalyes/go-stress/internal/infra/gateway"
	"github.com/kamalyes/go-stress/web"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// defaultHTTPPort control 默认对外端口
//
// 与 master 的 8180 区分开：两个进程同时在本机起时不能抢同一个端口
//
// [EN] Default public port of control, kept apart from master's 8180 so both can run locally
const defaultHTTPPort = 8280

// Options control 启动参数
//
// [EN] Startup options of the control process
type Options struct {
	// MasterAddr master 的 gRPC 地址，如 127.0.0.1:19090
	// [EN] gRPC address of master, e.g. 127.0.0.1:19090
	MasterAddr string
	// HTTPPort 对外 HTTP 端口，0 时用 defaultHTTPPort
	// [EN] Public HTTP port; zero falls back to defaultHTTPPort
	HTTPPort int
	Logger   logger.ILogger
}

// Run 启动 control 边缘
//
// 职责边界：这里不碰 PG、不碰用例库、不持有任何任务状态。一元路由由 proto 注解生成，直接代理到 master；
// SSE 与静态控制台是两条手写路由；没在 proto 里声明的路径一律按标准 404 返回。
//
// [EN] Starts the control edge. It touches no database, no case store and holds no task state. Unary
// [EN] routes come from the proto annotations and are proxied to master; SSE and the static console are
// [EN] hand-written routes; anything not declared in the proto is a plain 404.
func Run(opts Options) error {
	if opts.MasterAddr == "" {
		return fmt.Errorf("control 需要 master 地址（GO_STRESS_CONTROL_MASTER_ADDR）")
	}

	port := opts.HTTPPort
	if port == 0 {
		port = defaultHTTPPort
	}

	gw := gateway.New(gateway.Options{
		Addr:   fmt.Sprintf(":%d", port),
		Logger: opts.Logger,
	})

	// 1) 一元接口：生成的 *.pb.gw.go 直接把 REST 代理到 master，control 不写 handler
	// [EN] Unary endpoints: the generated *.pb.gw.go proxies REST straight to master, no handler here
	if err := gw.RegisterProxy(
		controlpb.RegisterControlServiceHandlerFromEndpoint,
		opts.MasterAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	); err != nil {
		return fmt.Errorf("注册 master 代理失败: %w", err)
	}
	if err := gw.RegisterProxy(
		consolepb.RegisterRecordServiceHandlerFromEndpoint,
		opts.MasterAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	); err != nil {
		return fmt.Errorf("注册录制服务代理失败: %w", err)
	}

	// 2) SSE：把 master 的 server-stream 转成 text/event-stream，前端 EventSource 不用改
	// 后注册优先，因此这条手写路由会盖住 proto 生成的流式路由
	// [EN] SSE: converts master's server stream into text/event-stream so the frontend needs no change.
	// [EN] Later registrations win, so this covers the streaming route generated from the proto.
	gw.Handle("/api/v1/stream", newStreamHandler(opts.MasterAddr))

	// 3) 静态控制台：web/dist 随二进制内嵌，前端路由回退到 index.html
	// [EN] Static console: web/dist is embedded in the binary, frontend routes fall back to index.html
	gw.Handle("/distributed", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/distributed/", http.StatusFound)
	})
	gw.HandlePrefix("/distributed/", consoleHandler())

	opts.Logger.InfoKV("control 已启动", "master", opts.MasterAddr, "http_port", port)
	return gw.Run()
}

// consoleHandler 托管 web/dist 构建产物
//
// 命中真实文件时直接下发；其余路径（/distributed/tasks/<id> 这类前端路由）
// 回退到 index.html，保证刷新详情页不会 404
//
// [EN] Serves the built console. Real files are returned as-is; other paths (frontend routes such as
// [EN] /distributed/tasks/<id>) fall back to index.html so a refresh never 404s.
func consoleHandler() http.HandlerFunc {
	dist := web.Dist()
	if dist == nil {
		return func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "控制台产物缺失：请先在 web/ 下执行 pnpm build", http.StatusNotFound)
		}
	}

	fileServer := http.StripPrefix("/distributed/", http.FileServer(http.FS(dist)))
	return func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/distributed/")
		if path == "" {
			path = "index.html"
		}
		if file, err := dist.Open(path); err == nil {
			_ = file.Close()
			fileServer.ServeHTTP(w, r)
			return
		}

		clone := r.Clone(r.Context())
		clone.URL.Path = "/distributed/index.html"
		fileServer.ServeHTTP(w, clone)
	}
}
