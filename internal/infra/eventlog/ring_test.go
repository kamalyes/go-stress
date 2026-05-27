/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\infra\eventlog\ring_test.go
 * @Description: SSE 事件环形缓冲单测：序号递增、游标续传、容量裁剪与流隔离
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package eventlog

import "testing"

func TestAppendAndReplay(t *testing.T) {
	hub := New(3)
	first := hub.Append("scope=all|slave=|task=t1", []byte(`{"n":1}`))
	second := hub.Append("scope=all|slave=|task=t1", []byte(`{"n":2}`))
	third := hub.Append("scope=all|slave=|task=t1", []byte(`{"n":3}`))
	if first.Seq != 1 || second.Seq != 2 || third.Seq != 3 {
		t.Fatalf("序号应递增: %d %d %d", first.Seq, second.Seq, third.Seq)
	}
	replay := hub.Replay("scope=all|slave=|task=t1", 1)
	if len(replay) != 2 || replay[0].Seq != 2 || string(replay[1].Data) != `{"n":3}` {
		t.Fatalf("按游标续传不符: %+v", replay)
	}
	if got := hub.Replay("scope=all|slave=|task=t1", 0); len(got) != 0 {
		t.Fatalf("首次连接不应回放历史: %+v", got)
	}
}

func TestCapacityTrimAndIsolation(t *testing.T) {
	hub := New(2)
	for i := 1; i <= 4; i++ {
		hub.Append("a", []byte{byte('0' + i)})
	}
	hub.Append("b", []byte("other"))
	if got := hub.LatestSeq("a"); got != 4 {
		t.Fatalf("最新序号应为 4，实际 %d", got)
	}
	replay := hub.Replay("a", 1)
	if len(replay) != 2 || replay[0].Seq != 3 || replay[1].Seq != 4 {
		t.Fatalf("容量裁剪后应保留最后两帧: %+v", replay)
	}
	if got := hub.Replay("b", 0); len(got) != 0 {
		t.Fatalf("不同流不应互相影响: %+v", got)
	}
	hub.Reset()
	if got := hub.Replay("a", 1); len(got) != 0 {
		t.Fatalf("重置后应清空: %+v", got)
	}
}
