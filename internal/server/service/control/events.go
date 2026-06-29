/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-15 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\control\events.go
 * @Description: 任务终态事件环：实时通道按游标下发增量，重连不重播历史
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package control

import (
	"sync"

	proto "github.com/kamalyes/go-stress/apis"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// taskEventRingSize 终态事件保留条数，连接断开重连后仍能补回最近的通知
const taskEventRingSize = 256

// taskEventLog 记录任务状态推进，并把终态事件放进环形缓冲
//
// 按秒扫描一次任务队列：状态从未知到终态时补发事件，避免「连接建立前
// 已经结束的任务」在首帧被当成新完成而误弹通知
type taskEventLog struct {
	mu   sync.Mutex
	seen map[string]proto.TaskState
	seq  int64
	ring []*proto.TaskEvent
}

func newTaskEventLog() *taskEventLog {
	return &taskEventLog{seen: make(map[string]proto.TaskState)}
}

// observe 扫描任务列表并生成新事件
//
// 返回本次新产生的终态事件：控制台的实时通道与通知机器人共用这一份判断，
// 避免「页面弹了完成、机器人没收到」这种两套逻辑各算一次的分叉
func (l *taskEventLog) observe(tasks []*proto.Task) []*proto.TaskEvent {
	l.mu.Lock()
	defer l.mu.Unlock()

	fresh := make([]*proto.TaskEvent, 0, 4)
	for _, task := range tasks {
		if task == nil {
			continue
		}

		previous, known := l.seen[task.Id]
		l.seen[task.Id] = task.State
		// 第一次见到只记基线：历史终态由快照体现，不再补弹通知
		if !known || previous == task.State || !isTerminalState(task.State) {
			continue
		}

		at := task.CompletedAt
		if at == nil {
			at = timestamppb.Now()
		}

		l.seq++
		event := &proto.TaskEvent{
			Seq:           l.seq,
			TaskId:        task.Id,
			State:         task.State,
			PreviousState: previous,
			Protocol:      task.Protocol,
			Target:        task.Target,
			At:            at,
		}
		l.ring = append(l.ring, event)
		fresh = append(fresh, event)
	}

	if len(l.ring) > taskEventRingSize {
		l.ring = append([]*proto.TaskEvent(nil), l.ring[len(l.ring)-taskEventRingSize:]...)
	}
	return fresh
}

// cursor 当前事件游标：连接建立时以它为准，只接收之后产生的事件
func (l *taskEventLog) cursor() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.seq
}

// since 返回游标之后的事件与新的游标
func (l *taskEventLog) since(after int64) ([]*proto.TaskEvent, int64) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.ring) == 0 || after >= l.seq {
		return nil, l.seq
	}

	events := make([]*proto.TaskEvent, 0, len(l.ring))
	for _, event := range l.ring {
		if event.Seq > after {
			events = append(events, event)
		}
	}
	return events, l.seq
}

// isTerminalState 任务是否已经结束
func isTerminalState(state proto.TaskState) bool {
	switch state {
	case proto.TaskState_TASK_STATE_COMPLETED, proto.TaskState_TASK_STATE_FAILED, proto.TaskState_TASK_STATE_STOPPED:
		return true
	default:
		return false
	}
}
