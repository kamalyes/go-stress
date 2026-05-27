/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\infra\eventlog\ring.go
 * @Description: 轻量 SSE 事件环形缓冲：按订阅键记录最近帧并支持游标续传
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package eventlog

import "sync"

// Frame 一帧可续传事件：Seq 在同一订阅键内单调递增
//
// [EN] One resumable event frame; Seq increases monotonically within a subscription key.
type Frame struct {
	Seq  uint64
	Data []byte
}

// Hub 按订阅键分组的固定容量环形缓冲
//
// [EN] Fixed-capacity ring buffer grouped by subscription key.
type Hub struct {
	mu      sync.Mutex
	max     int
	streams map[string][]Frame
	seqs    map[string]uint64
}

var defaultHub = New(512)

// Default 返回进程级事件缓冲：SSE 重连时按 Last-Event-ID 从这里补发
//
// [EN] Returns the process-wide event buffer used for Last-Event-ID replay.
func Default() *Hub { return defaultHub }

// New 创建指定容量的事件缓冲；容量 <=0 时使用 256
//
// [EN] Creates a hub with the given capacity; non-positive falls back to 256.
func New(max int) *Hub {
	if max <= 0 {
		max = 256
	}
	return &Hub{
		max:     max,
		streams: make(map[string][]Frame),
		seqs:    make(map[string]uint64),
	}
}

// Append 追加一帧并返回分配好的序号；超出容量时丢弃最旧的帧
//
// [EN] Appends a frame, assigns its sequence and drops the oldest frames past capacity.
func (h *Hub) Append(stream string, data []byte) Frame {
	if h == nil {
		return Frame{Data: append([]byte(nil), data...)}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seqs[stream]++
	frame := Frame{
		Seq:  h.seqs[stream],
		Data: append([]byte(nil), data...),
	}
	frames := append(h.streams[stream], frame)
	if len(frames) > h.max {
		frames = append([]Frame(nil), frames[len(frames)-h.max:]...)
	}
	h.streams[stream] = frames
	return Frame{Seq: frame.Seq, Data: append([]byte(nil), frame.Data...)}
}

// Replay 返回序号大于 afterSeq 的帧；客户端首次连接传 0 时不会回放旧帧
//
// [EN] Returns frames with Seq greater than afterSeq; first-time clients pass 0 to skip history.
func (h *Hub) Replay(stream string, afterSeq uint64) []Frame {
	if h == nil || afterSeq == 0 {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	frames := h.streams[stream]
	if len(frames) == 0 {
		return nil
	}
	out := make([]Frame, 0, len(frames))
	for _, frame := range frames {
		if frame.Seq > afterSeq {
			out = append(out, Frame{Seq: frame.Seq, Data: append([]byte(nil), frame.Data...)})
		}
	}
	return out
}

// LatestSeq 返回某个订阅键当前最新序号，用于客户端记录游标
//
// [EN] Returns the latest sequence for a stream key.
func (h *Hub) LatestSeq(stream string) uint64 {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.seqs[stream]
}

// Reset 清空缓冲，测试隔离用
//
// [EN] Clears buffered frames for test isolation.
func (h *Hub) Reset() {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.streams = make(map[string][]Frame)
	h.seqs = make(map[string]uint64)
}
