/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 10:00:00
 * @FilePath: \go-stress\internal\distributed\master\task_completion.go
 * @Description: 任务完成跟踪、中止巡检与运行数据清理
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"context"
	"time"

	pb "github.com/kamalyes/go-stress/apis"
	_ "github.com/kamalyes/go-stress/pkg/output/all"
)

// taskCompletion 多节点任务的完成等待状态
//
// [EN] Completion barrier state for a multi-slave task.
type taskCompletion struct {
	pending   map[string]struct{} // 尚未上报结果的已派发 Slave | [EN] dispatched slaves not reported yet
	succeeded map[string]struct{} // 已成功完成的 Slave | [EN] slaves that reported success
	failed    bool                // 是否有 Slave 上报失败 | [EN] whether any slave reported failure
}

// expectTaskSlaves 登记任务需要等待完成上报的 Slave 列表
//
// 必须在派发之前登记：短任务可能在派发返回前就上报完成
//
// [EN] Registers the slaves a task must hear from before archiving; call before dispatch.
func (m *Master) expectTaskSlaves(taskID string, slaveIDs []string) {
	m.completionMu.Lock()
	defer m.completionMu.Unlock()
	if m.completions == nil {
		m.completions = make(map[string]*taskCompletion)
	}
	state := &taskCompletion{
		pending:   make(map[string]struct{}, len(slaveIDs)),
		succeeded: make(map[string]struct{}, len(slaveIDs)),
	}
	for _, id := range slaveIDs {
		state.pending[id] = struct{}{}
	}
	m.completions[taskID] = state
}

// resolveTaskSlave 记录 Slave 离开完成等待集合（完成上报 / 派发失败 / 节点故障）
//
// outcome：1 成功完成，-1 失败，0 未上报结果（派发失败或节点失联，按降级继续处理）。
// 返回终态决策：0 继续等待，1 全部成功可完成，-1 任务应标记失败；
// tracked 表示任务是否登记过等待（未登记时调用方走兼容路径）
//
// [EN] Marks a slave as resolved (success, failure, or dropped). Returns the terminal decision:
// 0 keep waiting, 1 complete, -1 fail; tracked=false when the task was never registered.
func (m *Master) resolveTaskSlave(taskID, slaveID string, outcome int) (decision int, tracked bool) {
	m.completionMu.Lock()
	defer m.completionMu.Unlock()
	state, ok := m.completions[taskID]
	if !ok {
		return 0, false
	}
	delete(state.pending, slaveID)
	switch {
	case outcome < 0:
		state.failed = true
	case outcome > 0:
		state.succeeded[slaveID] = struct{}{}
	}
	if state.failed {
		delete(m.completions, taskID)
		return -1, true
	}
	if len(state.pending) == 0 {
		delete(m.completions, taskID)
		if len(state.succeeded) > 0 {
			return 1, true
		}
		return 0, true
	}
	return 0, true
}

// forgetTaskCompletion 清理任务的完成等待登记，避免停止/失败的任务残留状态
func (m *Master) forgetTaskCompletion(taskID string) {
	m.completionMu.Lock()
	delete(m.completions, taskID)
	m.completionMu.Unlock()
}

// finalizeTaskReport 延迟生成终态报告（RPC 与内部派发路径共用）
func (m *Master) finalizeTaskReport(taskID string) {
	if m.runRecorder == nil {
		return
	}
	m.runRecorder.FinalizeAsync(taskID,
		func(id string) (*pb.Task, bool) { return m.taskQueue.Get(id) },
		func(id string) (*pb.AggregatedStats, bool) {
			return m.collector.GetAggregator().GetAggregation(id)
		})
}

// abortWatchInterval 熔断巡检间隔
var abortWatchInterval = time.Second

// startAbortWatch 每秒巡检运行中的任务，达标线未通过且开启了熔断时停止任务
//
// 停止走与人工停止相同的路径（通知全部 Slave、取消队列状态、生成终态报告），
// 报告里额外写明熔断原因
func (m *Master) startAbortWatch(ctx context.Context) {
	if m.abortJudge == nil {
		return
	}
	ticker := time.NewTicker(abortWatchInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.checkAbort()
		}
	}
}

// checkAbort 对每个运行中的任务做一次熔断判定
func (m *Master) checkAbort() {
	for _, task := range m.taskQueue.GetRunning() {
		stats, ok := m.collector.GetAggregator().GetAggregation(task.Id)
		if !ok {
			continue
		}
		reason, abort := m.abortJudge(task, stats)
		if !abort {
			continue
		}
		m.logger.WarnKV("🧯 运行中判定停止任务", "task_id", task.Id, "reason", reason)
		if err := m.StopTask(task.Id); err != nil {
			m.logger.ErrorKV("判定后停止任务失败", "task_id", task.Id, "error", err)
		}
	}
}

// startRunCleanup 周期性清理过期报告产物
//
// 报告是幂等的静态文件，但无限累积会吃满磁盘；按保留期回收即可，
// 历史 Run 的对比需求由保留期覆盖
func (m *Master) startRunCleanup(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if m.runRecorder != nil {
				m.runRecorder.Cleanup()
			}
			// 聚合数据与报告产物同周期回收：只删产物不清内存，
			// Master 常驻时聚合 map 会随任务数一直涨
			if removed := m.collector.GetAggregator().Cleanup(time.Now().Add(-m.aggregationRetention())); removed > 0 {
				m.logger.InfoKV("已清理过期任务聚合", "count", removed, "retention", m.aggregationRetention())
			}
		}
	}
}

// aggregationRetention 聚合数据的保留期
//
// 与报告产物保持一致；retention 未配置时按 24h 兜底，避免完全不回收
func (m *Master) aggregationRetention() time.Duration {
	retention := m.config.ReportRetention
	if retention <= 0 {
		retention = 24 * time.Hour
	}
	return retention
}
