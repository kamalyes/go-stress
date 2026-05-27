/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\infra\gateway\gateway.go
 * @Description: 极简 HTTP 边缘封装：grpc-gateway v2 的 ServeMux + 代理注册 + 优雅关停
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"github.com/kamalyes/go-logger"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"
)

// ProxyRegisterFunc 与 protoc-gen-grpc-gateway 生成的 RegisterXxxHandlerFromEndpoint 同签名
//
// [EN] Same signature as the generated RegisterXxxHandlerFromEndpoint
type ProxyRegisterFunc func(context.Context, *runtime.ServeMux, string, []grpc.DialOption) error

// Options 边缘启动参数
//
// [EN] Edge startup options
type Options struct {
	// Addr 监听地址，如 :8180
	// [EN] Listen address such as :8180
	Addr   string
	Logger logger.ILogger
}

// Gateway 只做三件事：把 REST 代理到 gRPC、挂手写路由、优雅关停
//
// 这里刻意不引入任何私有网关框架：路由来自 proto 的 google.api.http 注解，
// JSON 由 protojson 按 protobuf 的既定约定输出，不额外加转换层。
//
// [EN] The gateway does three things only: proxy REST to gRPC, mount hand-written routes and shut down
// [EN] gracefully. No private framework is involved: routes come from the google.api.http annotations and
// [EN] JSON follows the protobuf conventions produced by protojson without an extra conversion layer.
type Gateway struct {
	mux    *runtime.ServeMux
	server *http.Server
	logger logger.ILogger
}

// NewMux 创建与生成代码配套的网关多路复用器
//
// 唯一的一处约定：字段名用 proto 里的 snake_case，与既有控制台 JSON 一致；
// emitUnpopulated 为 true 时零值与空列表也输出，给沿用旧 JSON 形状的内置控制台路由用。
//
// [EN] Creates the ServeMux paired with the generated handlers. The one convention applied is
// [EN] snake_case proto field names, matching the existing console JSON; emitUnpopulated also emits
// [EN] zero values and empty lists for built-in console routes that keep the previous JSON shape.
func NewMux(emitUnpopulated bool, opts ...runtime.ServeMuxOption) *runtime.ServeMux {
	muxOpts := []runtime.ServeMuxOption{
		runtime.WithMarshalerOption(runtime.MIMEWildcard, &runtime.HTTPBodyMarshaler{
			Marshaler: &runtime.JSONPb{
				MarshalOptions:   protojson.MarshalOptions{UseProtoNames: true, EmitUnpopulated: emitUnpopulated},
				UnmarshalOptions: protojson.UnmarshalOptions{DiscardUnknown: true},
			},
		}),
	}
	return runtime.NewServeMux(append(muxOpts, opts...)...)
}

// New 创建边缘
// [EN] Creates the edge
func New(opts Options) *Gateway {
	mux := NewMux(false)

	g := &Gateway{mux: mux, logger: opts.Logger}
	// /healthz 不再单独实现：它已经是 proto 里的 GetHealth，边缘只做代理，
	// 这样一个健康检查结果里就能看到 master 的节点数，而不是一句写死的 ok
	// [EN] /healthz is no longer hand-written: it is GetHealth from the proto, so the edge only proxies and
	// [EN] the reply carries master's slave count instead of a hard-coded ok
	g.server = &http.Server{Addr: opts.Addr, Handler: mux}
	return g
}

// RegisterProxy 把某个服务的 REST 路由代理到远端 gRPC
//
// [EN] Proxies one service's REST routes to a remote gRPC endpoint
func (g *Gateway) RegisterProxy(register ProxyRegisterFunc, endpoint string, dialOpts ...grpc.DialOption) error {
	if err := register(context.Background(), g.mux, endpoint, dialOpts); err != nil {
		return fmt.Errorf("注册代理失败: %w", err)
	}
	g.logger.InfoKV("已注册 gRPC 代理", "endpoint", endpoint)
	return nil
}

// Handle 挂一条手写路由
//
// 后注册的优先：grpc-gateway 的 ServeMux.HandlePath 会把新处理器插到最前面，
// 所以 /api/v1/stream 这条手写 SSE 能盖住 proto 生成的流式路由。
//
// [EN] Mounts a hand-written route. Later registrations win, because ServeMux.HandlePath inserts at the
// [EN] front, which lets the SSE handler cover the streaming route generated from the proto.
func (g *Gateway) Handle(pattern string, handler http.HandlerFunc) {
	g.mux.HandlePath("GET", pattern, func(w http.ResponseWriter, r *http.Request, _ map[string]string) {
		handler(w, r)
	})
}

// HandlePrefix 挂一条前缀路由（静态资源这类需要自己处理剩余路径的场景）
//
// [EN] Mounts a prefix route for handlers that resolve the remaining path themselves, e.g. static files
func (g *Gateway) HandlePrefix(prefix string, handler http.Handler) {
	mux := http.NewServeMux()
	mux.Handle(prefix, handler)
	g.mux.HandlePath("GET", prefix+"{rest=**}", func(w http.ResponseWriter, r *http.Request, _ map[string]string) {
		mux.ServeHTTP(w, r)
	})
}

// Start 启动监听
// [EN] Starts listening
func (g *Gateway) Start() error {
	g.logger.InfoKV("HTTP 边缘开始监听", "addr", g.server.Addr)

	go func() {
		if err := g.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			g.logger.ErrorKV("HTTP 边缘异常退出", "error", err)
		}
	}()
	return nil
}

// Run 启动并阻塞到收到 SIGINT / SIGTERM，再做优雅关停
//
// [EN] Starts and blocks until SIGINT / SIGTERM, then shuts down gracefully
func (g *Gateway) Run() error {
	if err := g.Start(); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return g.Shutdown(shutdownCtx)
}

// Shutdown 停止接收新连接并等待存量请求结束
// [EN] Stops accepting new connections and drains in-flight requests
func (g *Gateway) Shutdown(ctx context.Context) error {
	g.logger.Info("HTTP 边缘开始关停")
	return g.server.Shutdown(ctx)
}
