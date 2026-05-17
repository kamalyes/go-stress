/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:00:00
 * @FilePath: \go-stress\assistant\run_test.go
 * @Description: 会话运行测试：事件合并、重连重放、停止传播与无运行时的 204
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestService 只用于不碰模型的运行态测试
func newTestService() *Service {
	return New(Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
}

func TestSessionRunMergesTextAndReplays(t *testing.T) {
	run := &sessionRun{subs: make(map[int64]chan runEvent)}
	run.publish("text", Event{Type: "text", Delta: "你"})
	run.publish("text", Event{Type: "text", Delta: "好"})
	run.publish("tool_start", Event{Type: "tool_start", Name: "shell_run"})

	events, sub, done, detach := run.attach()
	defer detach()
	require.False(t, done)
	// 连续文本增量合并成一条，工具事件单独保留
	require.Len(t, events, 2)
	assert.Equal(t, "text", events[0].Type)
	assert.Equal(t, "你好", events[0].Payload.Delta)
	assert.Equal(t, "tool_start", events[1].Type)

	// 订阅之后发布的事件实时送达
	run.publish("text", Event{Type: "text", Delta: "！"})
	run.finish()

	received := make([]runEvent, 0, 2)
	for event := range sub {
		received = append(received, event)
	}
	require.Len(t, received, 1)
	assert.Equal(t, "！", received[0].Payload.Delta)
}

func TestSessionRunAttachAfterFinish(t *testing.T) {
	run := &sessionRun{subs: make(map[int64]chan runEvent)}
	run.publish("text", Event{Type: "text", Delta: "完成"})
	run.finish()

	events, sub, done, detach := run.attach()
	defer detach()
	require.True(t, done)
	assert.Nil(t, sub)
	require.Len(t, events, 1)
	assert.Equal(t, "完成", events[0].Payload.Delta)
}

func TestServiceStopRunCancelsOnlyActiveSession(t *testing.T) {
	service := newTestService()
	ctx, cancel := context.WithCancel(context.Background())
	run := &sessionRun{key: "s1", sessionID: "s1", cancel: cancel, subs: make(map[int64]chan runEvent)}
	service.runMu.Lock()
	service.runs = map[string]*sessionRun{"s1": run}
	service.runMu.Unlock()

	assert.False(t, service.stopRun("other"))
	require.True(t, service.stopRun("s1"))
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("停止没有传播到运行 context")
	}
}

// TestSessionStreamIdleHoldsConnection 空闲会话不再立即 204，而是挂起等其它端发起新一轮
func TestSessionStreamIdleHoldsConnection(t *testing.T) {
	service := newTestService()
	previous := sessionWatchHold
	sessionWatchHold = 30 * time.Millisecond
	t.Cleanup(func() { sessionWatchHold = previous })

	recorder := httptest.NewRecorder()
	service.HandleSession(recorder, httptest.NewRequest(
		http.MethodGet, "/api/v1/assistant/sessions/abc/stream", nil,
	))
	// 挂起到超时：连接已建立但没有事件，前端会重新挂起
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Empty(t, recorder.Body.String())
}

func TestSessionStopWithoutRunIsNoop(t *testing.T) {
	service := newTestService()
	recorder := httptest.NewRecorder()
	service.HandleSession(recorder, httptest.NewRequest(
		http.MethodPost, "/api/v1/assistant/sessions/abc/stop", nil,
	))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"stopped":false`)
}

// TestSessionRunBroadcastToAllSubscribers 同一轮运行要同时推给多个端
func TestSessionRunBroadcastToAllSubscribers(t *testing.T) {
	run := &sessionRun{subs: make(map[int64]chan runEvent)}

	_, subA, _, detachA := run.attach()
	defer detachA()
	_, subB, _, detachB := run.attach()
	defer detachB()

	run.publish("text", Event{Type: "text", Delta: "多端"})

	for name, sub := range map[string]chan runEvent{"A": subA, "B": subB} {
		select {
		case event := <-sub:
			assert.Equal(t, "多端", event.Payload.Delta, "端 %s 应收到同一份增量", name)
		case <-time.After(time.Second):
			t.Fatalf("端 %s 未收到事件", name)
		}
	}
}

// TestWatchSessionNotifyAll 会话级观察者：新一轮开始时所有挂起连接都要收到
func TestWatchSessionNotifyAll(t *testing.T) {
	service := newTestService()
	chA, detachA := service.watchSession("s1")
	defer detachA()
	chB, detachB := service.watchSession("s1")
	defer detachB()

	service.notifyRunStart("s1", Event{Type: "run_state", SessionID: "s1", Question: "hi"})

	for name, ch := range map[string]chan Event{"A": chA, "B": chB} {
		select {
		case event := <-ch:
			assert.Equal(t, "run_state", event.Type)
			assert.Equal(t, "hi", event.Question)
		case <-time.After(time.Second):
			t.Fatalf("观察者 %s 未收到新一轮通知", name)
		}
	}
}

// TestWatchSessionDetach 取消订阅后不再收到通知
func TestWatchSessionDetach(t *testing.T) {
	service := newTestService()
	ch, detach := service.watchSession("s1")
	detach()

	assert.NotPanics(t, func() {
		service.notifyRunStart("s1", Event{Type: "run_state"})
	})
	select {
	case event := <-ch:
		t.Fatalf("取消订阅后不应收到事件: %+v", event)
	case <-time.After(50 * time.Millisecond):
	}
}

// TestSessionStreamBroadcastsToMultipleClients 两个端同时订阅同一会话，都要收到实时输出
func TestSessionStreamBroadcastsToMultipleClients(t *testing.T) {
	service := newTestService()
	run := &sessionRun{
		key:       "s1",
		sessionID: "s1",
		subs:      make(map[int64]chan runEvent),
	}
	service.runMu.Lock()
	service.runs = map[string]*sessionRun{"s1": run}
	service.runMu.Unlock()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		service.HandleSession(w, r)
	}))
	defer server.Close()

	url := server.URL + "/api/v1/assistant/sessions/s1/stream"
	bodies := make([]string, 2)
	done := make([]chan struct{}, 2)
	for i := range bodies {
		done[i] = make(chan struct{})
		go func(index int) {
			defer close(done[index])
			resp, err := http.Get(url)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			bodies[index] = string(body)
		}(i)
	}

	// 等两个端都完成订阅后再发事件
	require.Eventually(t, func() bool {
		run.mu.Lock()
		defer run.mu.Unlock()
		return len(run.subs) == 2
	}, time.Second, 10*time.Millisecond)

	run.publish("text", Event{Type: "text", Delta: "多端实时"})
	run.finish()

	for i, channel := range done {
		select {
		case <-channel:
		case <-time.After(2 * time.Second):
			t.Fatalf("端 %d 未在预期时间内结束", i)
		}
		assert.Contains(t, bodies[i], "多端实时", "端 %d 应收到同一份增量", i)
	}
}
