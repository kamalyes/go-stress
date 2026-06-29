/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\distributed\control\stream_resume_test.go
 * @Description: SSE 续传单测：帧带 id、Last-Event-ID 解析与缓冲补发
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package control

import (
	"net/http/httptest"
	"strings"
	"testing"

	controlpb "github.com/kamalyes/go-stress/apis/control"
	"github.com/kamalyes/go-stress/internal/infra/eventlog"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestParseResumeCursor(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/v1/stream?since=7", nil)
	if got := parseResumeCursor(req); got != 7 {
		t.Fatalf("since 游标解析失败: %d", got)
	}
	req = httptest.NewRequest("GET", "/api/v1/stream?since=7", nil)
	req.Header.Set("Last-Event-ID", "12")
	if got := parseResumeCursor(req); got != 12 {
		t.Fatalf("Last-Event-ID 应优先: %d", got)
	}
	req = httptest.NewRequest("GET", "/api/v1/stream?last_event_id=bad", nil)
	if got := parseResumeCursor(req); got != 0 {
		t.Fatalf("非法游标应回退为 0: %d", got)
	}
}

func TestSSEStreamAssignsIDAndReplays(t *testing.T) {
	hub := eventlog.New(8)
	key := streamKeyOf("all", "", "t1")
	rec := httptest.NewRecorder()
	stream := &sseStream{
		writer:    rec,
		flusher:   rec,
		marshal:   protojson.MarshalOptions{UseProtoNames: true},
		hub:       hub,
		streamKey: key,
		clientOK:  true,
	}
	frame := &controlpb.WatchConsoleResponse{}
	if err := stream.Send(frame); err != nil {
		t.Fatalf("发送帧失败: %v", err)
	}
	if err := stream.Send(frame); err != nil {
		t.Fatalf("发送第二帧失败: %v", err)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "id: 1\ndata: ") || !strings.Contains(body, "id: 2\ndata: ") {
		t.Fatalf("SSE 帧应带递增 id:\n%s", body)
	}

	replayRec := httptest.NewRecorder()
	if err := writeReplayFrames(replayRec, replayRec, hub, key, 1); err != nil {
		t.Fatalf("补发失败: %v", err)
	}
	replay := replayRec.Body.String()
	if strings.Contains(replay, "id: 1") || !strings.Contains(replay, "id: 2") {
		t.Fatalf("补发应只包含游标之后的帧:\n%s", replay)
	}
}
