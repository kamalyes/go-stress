/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:22:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 02:22:00
 * @FilePath: \go-stress\bootstrap\probe.go
 * @Description: 选主期间的独立健康端口：备副本没有业务服务时也能通过存活探针
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-logger"
)

// ProbePortEnv 探针端口环境变量，未设置或 <=0 表示不启用
const ProbePortEnv = "GO_STRESS_PROBE_PORT"

// probeServer 选主期间的健康端口
//
// 备副本在等待 Lease 时不会启动业务服务，此时主端口 8080 上没有监听，
// Deployment 配在 /healthz 上的 livenessProbe 每次都会失败，等待中的 pod
// 被反复杀死，滚动更新因此永远无法收敛
//
// 这里在进入选主之前先起一个独立端口：
//   - /livez  进程存活，恒为 200，只回答「进程还在跑」，供 livenessProbe 使用
//   - /readyz 是否已当选 Leader；备副本返回 503，用于人工排查与就绪诊断
//
// 注意：业务就绪仍由 Master 的 /healthz 决定，不放宽到本端口
// 若让备副本也 Ready，Service 会把编排接口和 gRPC 流量打到没有监听的一端
type probeServer struct {
	srv    *http.Server
	leader *atomic.Bool
	port   int
}

// probePortFromEnv 读取探针端口，解析失败按未启用处理
func probePortFromEnv() int {
	raw := strings.TrimSpace(os.Getenv(ProbePortEnv))
	if raw == "" {
		return 0
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port <= 0 || port > 65535 {
		return 0
	}
	return port
}

// startProbeServer 启动探针端口；未配置端口时返回 nil，调用方无需判空即可 Close
func startProbeServer(leader *atomic.Bool, log logger.ILogger) (*probeServer, error) {
	port := probePortFromEnv()
	if port <= 0 {
		return nil, nil
	}

	p := &probeServer{leader: leader, port: port}
	mux := http.NewServeMux()
	mux.HandleFunc("/livez", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if leader != nil && leader.Load() {
			_, _ = w.Write([]byte("leader\n"))
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("standby\n"))
	})

	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return nil, fmt.Errorf("探针端口 %d 监听失败: %w", port, err)
	}

	p.srv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		if err := p.srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.WarnKV("探针端口异常退出", "port", port, "error", err)
		}
	}()

	log.InfoKV("🩺 探针端口已启动", "port", port, "livez", "/livez", "readyz", "/readyz")
	return p, nil
}

// Close 关闭探针端口；nil 接收者安全
func (p *probeServer) Close(ctx context.Context) {
	if p == nil || p.srv == nil {
		return
	}
	if err := p.srv.Shutdown(ctx); err != nil {
		_ = p.srv.Close()
	}
}

// Port 实际监听的端口，未启用时为 0
func (p *probeServer) Port() int {
	if p == nil {
		return 0
	}
	return p.port
}
