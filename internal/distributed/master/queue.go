/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 10:00:00
 * @FilePath: \go-stress\distributed\master\queue.go
 * @Description: 任务队列管理
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
	protoc "google.golang.org/protobuf/proto"
)

// ErrTaskNotFoundInRunning 任务在运行中队列里不存在（新主内存态没有它）
// 主备切换后新主不认识旧主派发的任务，完成/失败上报据此宽容处理
var ErrTaskNotFoundInRunning = errors.New("task not found in running queue")

// TaskQueue 任务队列 - 使用分片和优化的并发访问
type TaskQueue struct {
	mu           *syncx.RWLock // 全局锁 - 仅用于关键路径
	pendingQueue []*proto.Task // 循环队列：待执行任务
	pendingHead  int           // 队列头指针
	pendingTail  int           // 队列尾指针
	pendingLen   int           // 当前队列大小
	pendingCap   int           // 队列容量

	running  *syncx.Map[string, *proto.Task] // 运行中任务
	complete *syncx.Map[string, *proto.Task] // 已完成任务
	failed   *syncx.Map[string, *proto.Task] // 失败任务
	stopped  *syncx.Map[string, *proto.Task] // 已停止任务

	allTasks     *syncx.Map[string, *proto.Task] // 所有任务的统一索引 (O(1) 查询)
	completeTime map[string]time.Time            // 已完成任务的时间戳 - 加速清理
	failedTime   map[string]time.Time            // 失败任务的时间戳 - 加速清理
	historyLock  sync.Mutex                      // 保护 completeTime/failedTime
	// 状态机：每个任务维护一个独立的状态机用于验证状态转换
	stateMachines *syncx.Map[string, *syncx.StateMachine[proto.TaskState]]

	// 原子统计字段
	pendingCount  int64
	runningCount  int64
	completeCount int64
	failedCount   int64
	stoppedCount  int64

	splitter TaskSplitter
	logger   logger.ILogger
}

// QueueStats 任务队列统计信息（导出结构体）
type QueueStats struct {
	Pending  int `json:"pending"`  // 待执行任务数
	Running  int `json:"running"`  // 运行中任务数
	Complete int `json:"complete"` // 已完成任务数
	Failed   int `json:"failed"`   // 失败任务数
	Stopped  int `json:"stopped"`  // 已停止任务数
}

// NewTaskQueue 创建任务队列
func NewTaskQueue(splitter TaskSplitter, log logger.ILogger) *TaskQueue {
	return &TaskQueue{
		mu:            syncx.NewRWLock(),
		pendingQueue:  make([]*proto.Task, 10000), // 初始化为正确长度而不是容量
		pendingCap:    10000,
		running:       syncx.NewMap[string, *proto.Task](),
		complete:      syncx.NewMap[string, *proto.Task](),
		failed:        syncx.NewMap[string, *proto.Task](),
		stopped:       syncx.NewMap[string, *proto.Task](),
		allTasks:      syncx.NewMap[string, *proto.Task](),
		completeTime:  make(map[string]time.Time),
		failedTime:    make(map[string]time.Time),
		stateMachines: syncx.NewMap[string, *syncx.StateMachine[proto.TaskState]](),
		splitter:      splitter,
		logger:        log,
	}
}

// newTaskStateMachine 为任务创建状态机
func (tq *TaskQueue) newTaskStateMachine() *syncx.StateMachine[proto.TaskState] {
	// 启用历史记录追踪，最多保留100条历史记录
	sm := syncx.NewStateMachine(proto.TaskState_TASK_STATE_PENDING, syncx.WithTrackHistory[proto.TaskState](100))

	// 配置允许的状态转换
	sm.AllowTransition(proto.TaskState_TASK_STATE_PENDING, proto.TaskState_TASK_STATE_RUNNING)
	sm.AllowTransition(proto.TaskState_TASK_STATE_PENDING, proto.TaskState_TASK_STATE_STOPPED)
	sm.AllowTransition(proto.TaskState_TASK_STATE_RUNNING, proto.TaskState_TASK_STATE_COMPLETED)
	sm.AllowTransition(proto.TaskState_TASK_STATE_RUNNING, proto.TaskState_TASK_STATE_FAILED)
	sm.AllowTransition(proto.TaskState_TASK_STATE_RUNNING, proto.TaskState_TASK_STATE_STOPPED)
	// 执行完成后，Master 用汇总数据判定达标线未通过时改判失败
	sm.AllowTransition(proto.TaskState_TASK_STATE_COMPLETED, proto.TaskState_TASK_STATE_FAILED)

	return sm
}

// getTaskStateMachine 获取或创建任务的状态机
func (tq *TaskQueue) getTaskStateMachine(taskID string) *syncx.StateMachine[proto.TaskState] {
	sm, exists := tq.stateMachines.Load(taskID)
	if exists {
		return sm
	}

	newSM := tq.newTaskStateMachine()
	actualSM, _ := tq.stateMachines.LoadOrStore(taskID, newSM)
	return actualSM
}

// Submit 提交任务
func (tq *TaskQueue) Submit(task *proto.Task) error {
	return syncx.WithLockReturnValue(tq.mu, func() error {
		task.State = proto.TaskState_TASK_STATE_PENDING
		task.CreatedAt = tsOf(time.Now())

		// 创建状态机（确保在提交时就创建）
		tq.getTaskStateMachine(task.Id)

		// 循环队列：容量不足时扩容
		// ⚠️ 队列可能已回绕（pendingHead > 0），必须按 (head+i)%cap 展开，
		// 直接 copy(newQueue, pendingQueue[:len]) 在回绕后会拷贝错元素
		if tq.pendingLen >= tq.pendingCap {
			newCap := tq.pendingCap * 2
			newQueue := make([]*proto.Task, newCap)
			for i := 0; i < tq.pendingLen; i++ {
				newQueue[i] = tq.pendingQueue[(tq.pendingHead+i)%tq.pendingCap]
			}
			tq.pendingQueue = newQueue
			tq.pendingCap = newCap
			tq.pendingHead = 0
			tq.pendingTail = tq.pendingLen
		}

		tq.pendingQueue[tq.pendingTail] = task
		tq.pendingTail = (tq.pendingTail + 1) % tq.pendingCap
		tq.pendingLen++
		tq.allTasks.Store(task.Id, task)
		atomic.AddInt64(&tq.pendingCount, 1)

		tq.logger.InfoKV("Task submitted", "task_id", task.Id, "workers", task.TotalWorkers)
		return nil
	})
}

// GetPending 获取待处理任务（快速返回列表副本）
func (tq *TaskQueue) GetPending() []*proto.Task {
	return syncx.WithRLockReturnValue(tq.mu, func() []*proto.Task {
		tasks := make([]*proto.Task, 0, tq.pendingLen)
		for i := 0; i < tq.pendingLen; i++ {
			idx := (tq.pendingHead + i) % tq.pendingCap
			tasks = append(tasks, tq.pendingQueue[idx])
		}
		return tasks
	})
}

// PopPending 弹出第一个待处理任务 (O(1) 操作)
func (tq *TaskQueue) PopPending() *proto.Task {
	return syncx.WithLockReturnValue(tq.mu, func() *proto.Task {
		if tq.pendingLen == 0 {
			return nil
		}

		task := tq.pendingQueue[tq.pendingHead]
		tq.pendingQueue[tq.pendingHead] = nil // 释放引用，便于 GC
		tq.pendingHead = (tq.pendingHead + 1) % tq.pendingCap
		tq.pendingLen--
		atomic.AddInt64(&tq.pendingCount, -1)

		return task
	})
}

// removePendingAt 从 pending 环形队列中移除逻辑位置为 idx 的元素并返回它
//
// 删除中间元素要重建切片，删除末尾只需回退尾指针；MoveToRunning 与 Cancel
// 原先各写一遍这段，任一处漏改计数或容量就会让队列状态走散
// 调用方须持有 tq.mu
func (tq *TaskQueue) removePendingAt(idx int) *proto.Task {
	realIdx := (tq.pendingHead + idx) % tq.pendingCap
	task := tq.pendingQueue[realIdx]

	if idx < tq.pendingLen-1 {
		// 需要移除中间的元素，创建新的队列
		newQueue := make([]*proto.Task, tq.pendingLen-1)
		newIdx := 0
		for i := 0; i < tq.pendingLen; i++ {
			if i != idx {
				jdx := (tq.pendingHead + i) % tq.pendingCap
				newQueue[newIdx] = tq.pendingQueue[jdx]
				newIdx++
			}
		}
		tq.pendingQueue = newQueue
		tq.pendingHead = 0
		tq.pendingTail = tq.pendingLen - 1
		tq.pendingCap = len(newQueue)
	} else {
		// 移除末尾，直接回退尾指针
		tq.pendingTail = (tq.pendingTail - 1 + tq.pendingCap) % tq.pendingCap
	}
	tq.pendingLen--
	atomic.AddInt64(&tq.pendingCount, -1)

	return task
}

// isInTerminalState 检查任务是否已经处于终态
func (tq *TaskQueue) isInTerminalState(taskID string) (bool, proto.TaskState) {
	if _, ok := tq.complete.Load(taskID); ok {
		return true, proto.TaskState_TASK_STATE_COMPLETED
	}
	if _, ok := tq.failed.Load(taskID); ok {
		return true, proto.TaskState_TASK_STATE_FAILED
	}
	if _, ok := tq.stopped.Load(taskID); ok {
		return true, proto.TaskState_TASK_STATE_STOPPED
	}
	return false, proto.TaskState_TASK_STATE_PENDING
}

// MoveToRunning 将任务移动到运行中
func (tq *TaskQueue) MoveToRunning(taskID string) error {
	return syncx.WithLockReturnValue(tq.mu, func() error {
		// 检查终态
		if isTerminal, state := tq.isInTerminalState(taskID); isTerminal {
			return fmt.Errorf("task %s is already %s, cannot move to running", taskID, state)
		}

		// 从 pending 队列中查找
		var taskIdx int = -1
		for i := 0; i < tq.pendingLen; i++ {
			idx := (tq.pendingHead + i) % tq.pendingCap
			if tq.pendingQueue[idx].Id == taskID {
				taskIdx = i
				break
			}
		}

		if taskIdx == -1 {
			return fmt.Errorf("task %s not found in pending queue", taskID)
		}

		// 记录开始时间（在状态转换之前）
		startedAt := time.Now()

		// 验证状态转换（使用状态机）
		//
		// 先转换再出队：转换被拒时任务必须仍留在 pending 里
		if err := tq.getTaskStateMachine(taskID).TransitionTo(proto.TaskState_TASK_STATE_RUNNING); err != nil {
			return fmt.Errorf("invalid state transition for task %s: %w", taskID, err)
		}

		task := tq.removePendingAt(taskIdx)

		// 移动到运行中
		task.State = proto.TaskState_TASK_STATE_RUNNING
		task.StartedAt = tsOf(startedAt)
		tq.running.Store(taskID, task)
		atomic.AddInt64(&tq.runningCount, 1)

		tq.logger.InfoKV("Task started", "task_id", taskID)
		return nil
	})
}

// AssignSlaves 记录任务分配到的 Slave 列表
//
// 必须走队列锁：task 指针被派发协程写入、Cancel/查询协程读取，
// 旧实现裸写 task.AssignedSlaves 存在数据竞争（-race 可复现）
func (tq *TaskQueue) AssignSlaves(taskID string, slaveIDs []string) error {
	return syncx.WithLockReturnValue(tq.mu, func() error {
		task, ok := tq.allTasks.Load(taskID)
		if !ok {
			return fmt.Errorf("task %s not found", taskID)
		}
		ids := make([]string, len(slaveIDs))
		copy(ids, slaveIDs)
		task.AssignedSlaves = ids
		return nil
	})
}

// MoveToComplete 将任务移动到完成
func (tq *TaskQueue) MoveToComplete(taskID string) error {
	return syncx.WithLockReturnValue(tq.mu, func() error {
		task, ok := tq.running.Load(taskID)
		if !ok {
			return fmt.Errorf("%w: task %s", ErrTaskNotFoundInRunning, taskID)
		}

		// 检查终态（不需要锁，因为 syncx.Map 是并发安全的）
		if _, ok := tq.complete.Load(taskID); ok {
			tq.logger.WarnKV("Task is already completed", "task_id", taskID)
			return nil
		}
		if _, ok := tq.failed.Load(taskID); ok {
			return fmt.Errorf("task %s is already failed, cannot mark as completed", taskID)
		}
		if _, ok := tq.stopped.Load(taskID); ok {
			return fmt.Errorf("task %s is already stopped, cannot mark as complete", taskID)
		}

		// 记录完成时间（在状态转换之前）
		completedAt := time.Now()

		// 验证状态转换（使用状态机）
		if err := tq.getTaskStateMachine(taskID).TransitionTo(proto.TaskState_TASK_STATE_COMPLETED); err != nil {
			return fmt.Errorf("invalid state transition for task %s: %w", taskID, err)
		}

		t := task
		t.State = proto.TaskState_TASK_STATE_COMPLETED
		t.CompletedAt = tsOf(completedAt)
		tq.complete.Store(taskID, t)
		tq.running.Delete(taskID)
		atomic.AddInt64(&tq.runningCount, -1)
		atomic.AddInt64(&tq.completeCount, 1)

		// 记录完成时间戳用于清理
		tq.historyLock.Lock()
		tq.completeTime[taskID] = TimeOf(t.CompletedAt)
		tq.historyLock.Unlock()

		tq.logger.InfoKV("Task completed",
			"task_id", taskID,
			"duration", TimeOf(t.CompletedAt).Sub(TimeOf(t.StartedAt)))
		return nil
	})
}

// MoveToFailed 将任务移动到失败
func (tq *TaskQueue) MoveToFailed(taskID string, reason string) error {
	return syncx.WithLockReturnValue(tq.mu, func() error {
		task, ok := tq.running.Load(taskID)
		if !ok {
			return fmt.Errorf("%w: task %s", ErrTaskNotFoundInRunning, taskID)
		}

		// 检查终态
		if _, ok := tq.complete.Load(taskID); ok {
			return fmt.Errorf("task %s is already completed, cannot mark as failed", taskID)
		}
		if _, ok := tq.failed.Load(taskID); ok {
			tq.logger.WarnKV("Task is already failed", "task_id", taskID, "reason", reason)
			return nil
		}
		if _, ok := tq.stopped.Load(taskID); ok {
			return fmt.Errorf("task %s is already stopped, cannot mark as failed", taskID)
		}

		// 记录失败时间（在状态转换之前）
		failedAt := time.Now()

		// 验证状态转换（使用状态机）
		if err := tq.getTaskStateMachine(taskID).TransitionTo(proto.TaskState_TASK_STATE_FAILED); err != nil {
			return fmt.Errorf("invalid state transition for task %s: %w", taskID, err)
		}

		t := task
		t.State = proto.TaskState_TASK_STATE_FAILED
		t.CompletedAt = tsOf(failedAt)
		// Metadata 是 map：写入必须与「HTTP 面板序列化」互斥，
		// 否则就是 fatal 的 concurrent map read and map write
		if t.Metadata == nil {
			t.Metadata = make(map[string]string)
		}
		t.Metadata["failure_reason"] = reason
		tq.failed.Store(taskID, t)
		tq.running.Delete(taskID)
		atomic.AddInt64(&tq.runningCount, -1)
		atomic.AddInt64(&tq.failedCount, 1)

		// 记录失败时间戳用于清理
		tq.historyLock.Lock()
		tq.failedTime[taskID] = TimeOf(t.CompletedAt)
		tq.historyLock.Unlock()

		tq.logger.ErrorKV("Task failed", "task_id", taskID, "reason", reason)
		return nil
	})
}

// FailCompleted 已完成的任务改判为失败：执行正常结束，但汇总后的达标线没有通过
//
// 只对 COMPLETED 生效；已失败或已停止的任务保持原状。返回改判后的任务
func (tq *TaskQueue) FailCompleted(taskID, reason string) (*proto.Task, bool) {
	var out *proto.Task
	syncx.WithLock(tq.mu, func() {
		task, ok := tq.complete.Load(taskID)
		if !ok {
			return
		}
		if err := tq.getTaskStateMachine(taskID).TransitionTo(proto.TaskState_TASK_STATE_FAILED); err != nil {
			tq.logger.WarnKV("Task verdict transition rejected", "task_id", taskID, "error", err)
			return
		}
		t := task
		t.State = proto.TaskState_TASK_STATE_FAILED
		if t.Metadata == nil {
			t.Metadata = make(map[string]string)
		}
		t.Metadata["failure_reason"] = reason
		tq.failed.Store(taskID, t)
		tq.complete.Delete(taskID)
		atomic.AddInt64(&tq.completeCount, -1)
		atomic.AddInt64(&tq.failedCount, 1)

		tq.historyLock.Lock()
		tq.failedTime[taskID] = tq.completeTime[taskID]
		delete(tq.completeTime, taskID)
		tq.historyLock.Unlock()

		tq.logger.WarnKV("Task failed by thresholds", "task_id", taskID, "reason", reason)
		out = t
	})
	return out, out != nil
}

// Get 获取任务 (O(1))
func (tq *TaskQueue) Get(taskID string) (*proto.Task, bool) {
	task, ok := tq.allTasks.Load(taskID)
	if !ok {
		return nil, false
	}
	return cloneTask(task), true
}

// cloneTask 复制一份任务供调用方使用
//
// 队列内的 *Task 会被派发/完成/取消等协程改写（State、CompletedAt、
// Metadata、AssignedSlaves），而 HTTP 面板拿到任务后会直接序列化成 JSON
// 共享同一个指针时，一次 MoveToFailed 写 Metadata 就可能与序列化撞车，
// 那是 fatal 的 concurrent map read and map write，不是能靠重试绕过的错误
//
// ConfigData 是提交后不再变动的字节切片，按引用共享即可
func cloneTask(t *proto.Task) *proto.Task {
	if t == nil {
		return nil
	}
	// 与 cloneSlaveInfo 同理：pb 消息必须深拷贝，按值赋值会连内部状态一起复制
	return protoc.Clone(t).(*proto.Task)
}

// collectTasks 把任务 map 摊平成切片（O(n)，只遍历一次）
//
// GetRunning 与 GetAllTasks 只是数据源不同，摊平逻辑留一份；
// 返回的是副本，调用方可安全序列化
func collectTasks(m *syncx.Map[string, *proto.Task]) []*proto.Task {
	var tasks []*proto.Task
	m.Range(func(_ string, task *proto.Task) bool {
		tasks = append(tasks, cloneTask(task))
		return true
	})
	return tasks
}

// GetRunning 获取所有运行中的任务
func (tq *TaskQueue) GetRunning() []*proto.Task {
	return collectTasks(tq.running)
}

// GetAllTasks 获取所有任务（O(n) 复制但只遍历一次）
func (tq *TaskQueue) GetAllTasks() []*proto.Task {
	return collectTasks(tq.allTasks)
}

// Split 分片任务
func (tq *TaskQueue) Split(task *proto.Task, slaves []*proto.SlaveInfo) ([]*proto.SubTask, error) {
	if tq.splitter == nil {
		return nil, fmt.Errorf("task splitter not set")
	}
	return tq.splitter.Split(task, slaves)
}

// Cancel 取消任务
func (tq *TaskQueue) Cancel(taskID string) error {
	return syncx.WithLockReturnValue(tq.mu, func() error {
		// 检查任务是否已经处于终态（不允许再停止）
		if _, exists := tq.complete.Load(taskID); exists {
			return fmt.Errorf("task %s is already completed, cannot stop", taskID)
		}
		if _, exists := tq.failed.Load(taskID); exists {
			return fmt.Errorf("task %s is already failed, cannot stop", taskID)
		}
		if _, exists := tq.stopped.Load(taskID); exists {
			return fmt.Errorf("task %s is already stopped", taskID)
		}

		// 从 pending 中查找并移除
		for i := 0; i < tq.pendingLen; i++ {
			idx := (tq.pendingHead + i) % tq.pendingCap
			if tq.pendingQueue[idx].Id != taskID {
				continue
			}

			// 验证状态转换
			//
			// 先转换再出队：转换被拒时任务必须仍留在 pending 里
			if err := tq.getTaskStateMachine(taskID).TransitionTo(proto.TaskState_TASK_STATE_STOPPED); err != nil {
				return fmt.Errorf("invalid state transition for task %s: %w", taskID, err)
			}

			// 记录停止时间（在出队之前）
			stoppedAt := time.Now()
			task := tq.removePendingAt(i)

			task.State = proto.TaskState_TASK_STATE_STOPPED
			task.CompletedAt = tsOf(stoppedAt)

			// 移动到 stopped 队列
			tq.stopped.Store(taskID, task)
			atomic.AddInt64(&tq.stoppedCount, 1)

			tq.logger.InfoKV("Task cancelled from pending", "task_id", taskID)
			return nil
		}

		// 从 running 中移除
		if task, ok := tq.running.Load(taskID); ok {
			t := task

			// 记录停止时间（在状态转换之前）
			stoppedAt := time.Now()

			// 验证状态转换
			if err := tq.getTaskStateMachine(taskID).TransitionTo(proto.TaskState_TASK_STATE_STOPPED); err != nil {
				return fmt.Errorf("invalid state transition for task %s: %w", taskID, err)
			}

			t.State = proto.TaskState_TASK_STATE_STOPPED
			t.CompletedAt = tsOf(stoppedAt)

			// 移动到 stopped 队列
			tq.stopped.Store(taskID, t)
			tq.running.Delete(taskID)
			atomic.AddInt64(&tq.runningCount, -1)
			atomic.AddInt64(&tq.stoppedCount, 1)

			tq.logger.InfoKV("Task stopped from running", "task_id", taskID)
			return nil
		}

		return fmt.Errorf("task %s not found in pending or running", taskID)
	})
}

// Stats 获取队列统计
func (tq *TaskQueue) Stats() *QueueStats {
	return &QueueStats{
		Pending:  int(atomic.LoadInt64(&tq.pendingCount)),
		Running:  int(atomic.LoadInt64(&tq.runningCount)),
		Complete: int(atomic.LoadInt64(&tq.completeCount)),
		Failed:   int(atomic.LoadInt64(&tq.failedCount)),
		Stopped:  int(atomic.LoadInt64(&tq.stoppedCount)),
	}
}

// Clean 清理已完成的任务 - 使用时间戳索引加速
func (tq *TaskQueue) Clean(maxAge time.Duration) {
	now := time.Now()
	deadline := now.Add(-maxAge)

	tq.historyLock.Lock()

	// 清理已完成任务
	var toDeleteComplete []string
	for id, completedAt := range tq.completeTime {
		if !completedAt.After(deadline) {
			tq.complete.Delete(id)
			tq.allTasks.Delete(id)
			// 状态机同样按任务各存一份，不跟着回收的话每跑一个任务就留一份历史，
			// 常驻 Master 的历史记录会一直涨
			tq.stateMachines.Delete(id)
			toDeleteComplete = append(toDeleteComplete, id)
			atomic.AddInt64(&tq.completeCount, -1) // 更新计数器
		}
	}
	for _, id := range toDeleteComplete {
		delete(tq.completeTime, id)
	}

	// 清理已失败任务
	var toDeleteFailed []string
	for id, completedAt := range tq.failedTime {
		if !completedAt.After(deadline) {
			tq.failed.Delete(id)
			tq.allTasks.Delete(id)
			tq.stateMachines.Delete(id)
			toDeleteFailed = append(toDeleteFailed, id)
			atomic.AddInt64(&tq.failedCount, -1) // 更新计数器
		}
	}
	for _, id := range toDeleteFailed {
		delete(tq.failedTime, id)
	}

	tq.historyLock.Unlock()
}

// StartCleaner 启动清理器 - 使用周期性任务管理器
func (tq *TaskQueue) StartCleaner(ctx context.Context, interval, maxAge time.Duration) {
	ptm := syncx.NewPeriodicTaskManager()

	// 创建清理任务
	cleanTask := syncx.NewPeriodicTask("queue-cleaner", interval, func(taskCtx context.Context) error {
		tq.Clean(maxAge)
		return nil
	})

	// 添加任务到管理器
	ptm.AddTask(cleanTask)

	// 启动任务管理器（使用传入的 context）
	ptm.StartWithContext(ctx)
}
