/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 23:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 23:20:00
 * @FilePath: \go-stress\mcp\browser_stream.go
 * @Description: 浏览器实时画面推流：CDP screencast 帧广播给控制台
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

const (
	// screencastQuality 推流 JPEG 质量：够看清文字，又不会把带宽打满
	screencastQuality = 50
	// screencastMaxWidth / screencastMaxHeight 推流分辨率上限（等比缩放）
	screencastMaxWidth  = 960
	screencastMaxHeight = 600
	// screencastEveryNthFrame 必须为 1：实测 Chrome 158 下设 2 会完全不推帧
	screencastEveryNthFrame = 1
	// screencastMinInterval 控制台最多 ~14fps，再快人也看不出差别
	screencastMinInterval = 70 * time.Millisecond
)

// screencastHub 把 CDP 推来的画面广播给所有订阅者
//
// 多个控制台同时打开时共用一条 screencast；每个订阅者只保留最新一帧，
// 慢客户端不会拖累别人
type screencastHub struct {
	mu      sync.Mutex
	subs    map[chan []byte]struct{}
	started bool
	ackCh   chan int64
	done    chan struct{}
	// lastBroadcast 上次广播时间，用来限速
	lastBroadcast time.Time
	// lastFrame 最近一帧：新订阅者立刻能拿到画面，不用等页面下次变化
	lastFrame []byte
	// lastFrameAt 最近一帧的时间，供 /browser/live 诊断用
	lastFrameAt time.Time
}

// stats 返回订阅者数量与最近一帧时间，用于排查「看不到画面」
func (h *screencastHub) stats() (int, *time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.lastFrameAt.IsZero() {
		return len(h.subs), nil
	}
	at := h.lastFrameAt
	return len(h.subs), &at
}

func newScreencastHub() *screencastHub {
	return &screencastHub{subs: make(map[chan []byte]struct{}, 2)}
}

// subscribe 注册一个订阅者，返回取消函数
func (h *screencastHub) subscribe(frames chan []byte) func() {
	h.mu.Lock()
	h.subs[frames] = struct{}{}
	cached := h.lastFrame
	h.mu.Unlock()

	// 静态页面可能很久都不再变化，先把上一帧补给它
	if len(cached) > 0 {
		select {
		case frames <- cached:
		default:
		}
	}

	var once sync.Once
	return func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.subs, frames)
			h.mu.Unlock()
		})
	}
}

// start 在指定实例上开启 screencast；重复调用只生效一次
func (h *screencastHub) start(rt *chromeRuntime) error {
	h.mu.Lock()
	if h.started {
		h.mu.Unlock()
		return nil
	}
	h.started = true
	h.ackCh = make(chan int64, 8)
	h.done = make(chan struct{})
	ackCh, done := h.ackCh, h.done
	h.mu.Unlock()

	rt.setEventHandler(func(method string, params json.RawMessage) {
		h.handleEvent(method, params, ackCh)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := rt.call(ctx, rt.session, "Page.startScreencast", map[string]any{
		"format":        "jpeg",
		"quality":       screencastQuality,
		"maxWidth":      screencastMaxWidth,
		"maxHeight":     screencastMaxHeight,
		"everyNthFrame": screencastEveryNthFrame,
	}); err != nil {
		rt.setEventHandler(nil)
		h.mu.Lock()
		h.started = false
		close(h.done)
		h.ackCh, h.done = nil, nil
		h.mu.Unlock()
		return fmt.Errorf("启动实时画面失败: %w", err)
	}

	// ack 必须异步发：读循环正在派发事件，同步调用会互锁
	go h.ackLoop(rt, ackCh, done)
	return nil
}

// ackLoop 逐帧回执；Chrome 收不到 ack 就不再推帧
func (h *screencastHub) ackLoop(rt *chromeRuntime, ackCh <-chan int64, done <-chan struct{}) {
	for {
		select {
		case <-done:
			return
		case sessionID := <-ackCh:
			ackCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_, _ = rt.call(ackCtx, rt.session, "Page.screencastFrameAck", map[string]any{"sessionId": sessionID})
			cancel()
		}
	}
}

// handleEvent 在读循环里被调用：解出帧、广播、回执
func (h *screencastHub) handleEvent(method string, params json.RawMessage, ackCh chan int64) {
	if method != "Page.screencastFrame" {
		return
	}

	var frame struct {
		Data      string `json:"data"`
		SessionID int64  `json:"sessionId"`
	}
	if err := json.Unmarshal(params, &frame); err != nil || frame.Data == "" {
		return
	}

	// 回执先入队，保证即使后面解码失败 Chrome 也会继续推
	select {
	case ackCh <- frame.SessionID:
	default:
	}

	// 帧率限速：ack 照常回，但没必要每帧都推给前端
	h.mu.Lock()
	if time.Since(h.lastBroadcast) < screencastMinInterval {
		h.mu.Unlock()
		return
	}
	h.lastBroadcast = time.Now()
	h.mu.Unlock()

	data, err := base64.StdEncoding.DecodeString(frame.Data)
	if err != nil {
		return
	}

	h.mu.Lock()
	h.lastFrame = data
	h.lastFrameAt = time.Now()
	for subscriber := range h.subs {
		select {
		case subscriber <- data:
		default:
			// 丢掉旧帧，让订阅者始终拿到最新画面
			select {
			case <-subscriber:
			default:
			}
			select {
			case subscriber <- data:
			default:
			}
		}
	}
	h.mu.Unlock()
}

// reset 浏览器实例变化时清空状态，下次订阅重新开启
func (h *screencastHub) reset() {
	h.mu.Lock()
	if h.done != nil {
		close(h.done)
		h.done = nil
	}
	h.started = false
	h.ackCh = nil
	h.lastBroadcast = time.Time{}
	h.lastFrame = nil
	h.mu.Unlock()
}

// Stream 订阅实时画面；返回的通道只保留最新一帧
//
// 浏览器未启动时直接返回错误，不会为了看画面而悄悄拉起一个浏览器
func (r *Runtime) Stream() (<-chan []byte, func(), error) {
	rt := r.currentBrowser()
	if rt == nil {
		return nil, nil, ErrBrowserNotRunning
	}

	frames := make(chan []byte, 1)
	unsubscribe := r.cast.subscribe(frames)
	if err := r.cast.start(rt); err != nil {
		unsubscribe()
		return nil, nil, err
	}
	return frames, unsubscribe, nil
}
