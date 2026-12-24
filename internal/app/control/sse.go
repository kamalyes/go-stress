/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\app\control\sse.go
 * @Description: 控制台实时通道：master 的 server-stream → text/event-stream
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package control

import (
	"fmt"
	"net/http"
	"sync"

	controlpb "github.com/kamalyes/go-stress/apis/control"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/encoding/protojson"
)

// newStreamHandler 把 master 的 WatchConsole 流转成 SSE
//
// 帧格式与旧的 /api/v1/stream 保持一致：每帧一行 data: {json}，字段名 snake_case，
// 空数组与零值同样省略。scope=report 时只下发 realtime 的裸字段，报告页不需要认识外层快照。
//
// [EN] Turns master's WatchConsole stream into SSE. The framing matches the old /api/v1/stream:
// [EN] one data: {json} line per frame with snake_case names, empty lists and zero values omitted.
// [EN] With scope=report only the bare realtime fields are sent, since the report page knows no outer frame.
func newStreamHandler(masterAddr string) http.HandlerFunc {
	marshaler := protojson.MarshalOptions{UseProtoNames: true}
	// 所有订阅共用一条到 master 的连接：ClientConn 并发安全、按流多路复用，master 重启后
	// 会自动重连。此前每条 SSE 都新拨一次号（新 TCP + HTTP/2 握手），断开即关闭，
	// 开着几个实时页、或 EventSource 反复重连时，master 端连接数随之抖动
	var (
		connMu sync.Mutex
		shared *grpc.ClientConn
	)
	masterConn := func() (*grpc.ClientConn, error) {
		connMu.Lock()
		defer connMu.Unlock()
		if shared != nil {
			return shared, nil
		}
		conn, err := grpc.NewClient(masterAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			return nil, err
		}
		shared = conn
		return conn, nil
	}
	return func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		// 关掉反向代理的响应缓冲，否则一帧帧会被攒到最后才吐出来
		w.Header().Set("X-Accel-Buffering", "no")

		query := r.URL.Query()
		scope := query.Get("scope")

		conn, err := masterConn()
		if err != nil {
			http.Error(w, fmt.Sprintf("connect master failed: %v", err), http.StatusBadGateway)
			return
		}

		stream, err := controlpb.NewControlServiceClient(conn).WatchConsole(r.Context(), &controlpb.WatchConsoleRequest{
			SlaveId: query.Get("slave_id"),
			TaskId:  query.Get("task_id"),
			Scope:   scope,
		})
		if err != nil {
			http.Error(w, fmt.Sprintf("watch console failed: %v", err), http.StatusBadGateway)
			return
		}

		for {
			frame, err := stream.Recv()
			if err != nil {
				// 客户端断开与 master 停服都走到这里，直接结束这条流
				return
			}

			var payload []byte
			if scope == "report" && frame.GetRealtime() != nil {
				payload, err = marshaler.Marshal(frame.GetRealtime())
			} else {
				payload, err = marshaler.Marshal(frame)
			}
			if err != nil {
				return
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", payload); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
