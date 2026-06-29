/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\control\stream.go
 * @Description: 控制面 RPC 的 HTTP 出口：同进程把 ControlService 挂成 REST / SSE
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package control

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	controlpb "github.com/kamalyes/go-stress/apis/control"
	"github.com/kamalyes/go-stress/internal/infra/eventlog"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
)

// 这一层只处理传输：把控制面 RPC 的返回值序列化成 HTTP 响应，取数与领域规则都在
// control 里。master 自带控制台与 control 边缘因此喂的是同一份数据，
// 不会出现「两个入口各算一套字段」。
//
// [EN] Transport only: serializes control-plane RPC results into HTTP responses. Data assembly and
// [EN] domain rules stay in control, so master's built-in console and the control edge serve one and
// [EN] the same data instead of computing fields twice.

// StreamHandler 把 WatchConsole 挂成 text/event-stream
//
// 帧格式与前端既有约定一致：每帧一行 data: {json}，字段名 snake_case，空数组与零值省略；
// scope=report 时只下发 realtime 的裸字段，报告页不需要认识外层快照。
//
// [EN] Mounts WatchConsole as text/event-stream. Framing matches the frontend's existing contract:
// [EN] one data: {json} line per frame, snake_case names, empty lists and zero values omitted. With
// [EN] scope=report only the bare realtime fields are sent.
func StreamHandler(svc controlpb.ControlServiceServer) http.HandlerFunc {
	marshaler := protojson.MarshalOptions{UseProtoNames: true}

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
		slaveID := query.Get("slave_id")
		taskID := query.Get("task_id")
		streamKey := streamKeyOf(scope, slaveID, taskID)
		cursor := parseResumeCursor(r)
		// 断线重连：先按 Last-Event-ID / since 补发缓冲帧，再接入实时流
		if err := writeReplayFrames(w, flusher, eventlog.Default(), streamKey, cursor); err != nil {
			return
		}

		stream := &sseStream{
			ctx:       r.Context(),
			writer:    w,
			flusher:   flusher,
			marshal:   marshaler,
			report:    scope == "report",
			clientOK:  true,
			hub:       eventlog.Default(),
			streamKey: streamKey,
		}
		// 客户端断开与内部错误都只结束这条流：响应头已经发出，无法再改状态码
		_ = svc.WatchConsole(&controlpb.WatchConsoleRequest{
			SlaveId: slaveID,
			TaskId:  taskID,
			Scope:   scope,
		}, stream)
	}
}

// RealtimeStatsHandler 把 GetRealtimeStats 挂成普通 JSON 接口
//
//	GET /api/realtime/stats?slave_id=&task_id=
//
// 报告页首屏走这里，之后交给实时通道，两者取的是同一份 ConsoleFeed。
//
// [EN] Mounts GetRealtimeStats as a plain JSON endpoint used by the report page's first paint; the live
// [EN] channel takes over afterwards and both read the same ConsoleFeed.
func RealtimeStatsHandler(svc controlpb.ControlServiceServer) http.HandlerFunc {
	marshaler := protojson.MarshalOptions{UseProtoNames: true}

	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		resp, err := svc.GetRealtimeStats(r.Context(), &controlpb.GetRealtimeStatsRequest{
			SlaveId: query.Get("slave_id"),
			TaskId:  query.Get("task_id"),
		})
		if err != nil {
			writeRPCError(w, err)
			return
		}

		payload, err := marshaler.Marshal(resp.GetRealtime())
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(payload)
	}
}

// writeRPCError 把 RPC 状态码映射成 HTTP 状态码与 {"error": "..."} 报文
func writeRPCError(w http.ResponseWriter, err error) {
	code := status.Code(err)
	httpStatus := http.StatusInternalServerError
	switch code {
	case codes.NotFound:
		httpStatus = http.StatusNotFound
	case codes.InvalidArgument:
		httpStatus = http.StatusBadRequest
	case codes.FailedPrecondition:
		httpStatus = http.StatusPreconditionFailed
	case codes.Unavailable:
		httpStatus = http.StatusServiceUnavailable
	}
	http.Error(w, fmt.Sprintf(`{"error":%q}`, status.Convert(err).Message()), httpStatus)
}

// sseStream 把 WatchConsole 的 Send 直接写成 SSE 帧
//
// 服务端流接口在这里由 HTTP 连接本地实现：控制台走的是 master 进程内的同一次调用，
// 不需要再绕一圈 gRPC 回环。
//
// [EN] Writes WatchConsole frames as SSE. The server-stream interface is implemented by the HTTP
// [EN] connection here, so the built-in console reaches the same in-process call without a gRPC loopback.
type sseStream struct {
	ctx       context.Context
	writer    http.ResponseWriter
	flusher   http.Flusher
	marshal   protojson.MarshalOptions
	report    bool
	clientOK  bool
	hub       *eventlog.Hub
	streamKey string
}

// streamKeyOf 订阅键：scope + slave + task 相同才允许续传同一路事件
func streamKeyOf(scope, slaveID, taskID string) string {
	return scope + "|" + slaveID + "|" + taskID
}

// parseResumeCursor 读取续传游标：优先 Last-Event-ID，其次 query 的 last_event_id / since
func parseResumeCursor(r *http.Request) uint64 {
	raw := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("last_event_id"))
	}
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("since"))
	}
	if raw == "" {
		return 0
	}
	cursor, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0
	}
	return cursor
}

// writeReplayFrames 补发游标之后的历史帧：帧格式与实时帧一致，都带 id
func writeReplayFrames(w http.ResponseWriter, flusher http.Flusher, hub *eventlog.Hub, key string, afterSeq uint64) error {
	for _, frame := range hub.Replay(key, afterSeq) {
		if _, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", frame.Seq, frame.Data); err != nil {
			return err
		}
	}
	if afterSeq > 0 {
		flusher.Flush()
	}
	return nil
}

// Send 序列化一帧并写出；写失败后记为客户端已断开
func (s *sseStream) Send(frame *controlpb.WatchConsoleResponse) error {
	if !s.clientOK {
		return io.ErrClosedPipe
	}

	var payload []byte
	var err error
	if s.report && frame.GetRealtime() != nil {
		payload, err = s.marshal.Marshal(frame.GetRealtime())
	} else {
		payload, err = s.marshal.Marshal(frame)
	}
	if err != nil {
		return err
	}

	frameSeq := uint64(0)
	if s.hub != nil {
		frameSeq = s.hub.Append(s.streamKey, payload).Seq
	}
	var writeErr error
	if frameSeq > 0 {
		_, writeErr = fmt.Fprintf(s.writer, "id: %d\ndata: %s\n\n", frameSeq, payload)
	} else {
		_, writeErr = fmt.Fprintf(s.writer, "data: %s\n\n", payload)
	}
	if writeErr != nil {
		s.clientOK = false
		return writeErr
	}
	s.flusher.Flush()
	return nil
}

// SetHeader 一元响应头在 SSE 场景没有意义，保持空实现
func (s *sseStream) SetHeader(metadata.MD) error { return nil }

// SendHeader 同上
func (s *sseStream) SendHeader(metadata.MD) error { return nil }

// SetTrailer 同上
func (s *sseStream) SetTrailer(metadata.MD) {}

// Context 返回 HTTP 请求上下文：客户端断开时 WatchConsole 随之退出
func (s *sseStream) Context() context.Context { return s.ctx }

// SendMsg 供 grpc 内部按 any 调用，转到类型化的 Send
func (s *sseStream) SendMsg(m any) error {
	frame, ok := m.(*controlpb.WatchConsoleResponse)
	if !ok {
		return fmt.Errorf("unexpected console frame %T", m)
	}
	return s.Send(frame)
}

// RecvMsg 服务端流不会收到客户端消息
func (s *sseStream) RecvMsg(any) error { return io.EOF }
