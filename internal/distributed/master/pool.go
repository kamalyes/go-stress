/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 10:00:00
 * @FilePath: \go-stress\distributed\master\pool.go
 * @Description: Slave 连接池管理
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
	protoc "google.golang.org/protobuf/proto"
)

// resourceHistoryLimit 单节点保留的采样点数
//
// 心跳默认 5s 一次，120 个点约等于最近 10 分钟，足够详情页画趋势又不至于
// 让 20 个节点的历史无限增长
const resourceHistoryLimit = 120

// SlavePool Slave 连接池 - 使用 syncx.Map 实现线程安全
type SlavePool struct {
	slaves      *syncx.Map[string, *proto.SlaveInfo] // 使用 syncx.Map 替代 sync.RWMutex + map
	blocked     *syncx.Map[string, time.Time]        // 被强制下线的节点：拒绝再次注册，直到手动恢复
	reserveMu   sync.Mutex                           // 串行化「选点 + 占位」，避免并发任务挑中同一空闲节点
	historyMu   sync.Mutex                           // 保护 history：资源采样点按节点滚动保存
	history     map[string][]*proto.ResourceUsage
	selector    SlaveSelector
	healthCheck *HealthChecker
	logger      logger.ILogger
	// onSlaveFailure Slave 故障回调（Master 注入，用于任务失败处理/重调度）
	// 触发时机：心跳超时被 MarkUnhealthy、主动 Unregister
	onSlaveFailure func(slaveID string)
}

// SetOnSlaveFailure 注册 Slave 故障回调
func (sp *SlavePool) SetOnSlaveFailure(fn func(slaveID string)) {
	sp.onSlaveFailure = fn
}

// notifySlaveFailure 通知 Slave 故障（回调内部自行容错，不影响池状态更新）
func (sp *SlavePool) notifySlaveFailure(slaveID string) {
	if sp.onSlaveFailure == nil {
		return
	}
	syncx.Go().OnError(func(err error) {
		sp.logger.ErrorKV("Slave failure callback error", "slave_id", slaveID, "error", err)
	}).Exec(func() {
		sp.onSlaveFailure(slaveID)
	})
}

// NewSlavePool 创建 Slave 池
func NewSlavePool(selector SlaveSelector, interval, timeout time.Duration, maxFailures int, log logger.ILogger) *SlavePool {
	pool := &SlavePool{
		slaves:   syncx.NewMap[string, *proto.SlaveInfo](),
		blocked:  syncx.NewMap[string, time.Time](),
		history:  make(map[string][]*proto.ResourceUsage),
		selector: selector,
		logger:   log,
	}
	// 使用传入的配置创建健康检查器
	pool.healthCheck = NewHealthChecker(pool, interval, timeout, maxFailures, log)
	return pool
}

// Register 注册 Slave
func (sp *SlavePool) Register(slave *proto.SlaveInfo) error {
	if _, blocked := sp.blocked.Load(slave.Id); blocked {
		return fmt.Errorf("slave %s has been evicted by operator", slave.Id)
	}
	if existing, loaded := sp.slaves.Load(slave.Id); loaded {
		// 进程重启后会用同一个 ID 重新注册：旧条目只是失联（离线 / 故障 /
		// 心跳过期）时让新实例顶掉它，否则固定 ID 的 Slave 一旦被 kill -9
		// 就再也接不回来；真正同时在线的重复注册仍然拒绝
		stale := existing.State == proto.AgentState_AGENT_STATE_OFFLINE ||
			existing.State == proto.AgentState_AGENT_STATE_ERROR ||
			time.Since(TimeOf(existing.LastHeartbeat)) > 30*time.Second
		if !stale {
			return fmt.Errorf("slave %s already registered", slave.Id)
		}
	}

	slave.RegisteredAt = tsOf(time.Now())
	slave.LastHeartbeat = tsOf(time.Now())
	slave.State = proto.AgentState_AGENT_STATE_IDLE
	sp.slaves.Store(slave.Id, slave)

	return nil
}

// Unregister 注销 Slave
func (sp *SlavePool) Unregister(slaveID string) error {
	if _, exists := sp.slaves.Load(slaveID); !exists {
		return fmt.Errorf("slave %s not found", slaveID)
	}

	sp.slaves.Delete(slaveID)
	sp.dropResourceHistory(slaveID)
	// 主动下线同样可能带走运行中任务，触发故障回调
	sp.notifySlaveFailure(slaveID)
	return nil
}

// cloneSlaveInfo 复制一份 Slave 信息供读路径使用
//
// 池内的 *SlaveInfo 会被心跳、派发、故障处理等协程通过 Update 就地改写
// （State / LastHeartbeat / RunningTasks / ResourceUsage），而 HTTP 面板拿到
// 后会直接序列化交出去原始指针时，一次 append(RunningTasks) 就可能与
// JSON 编码撞在同一份切片头上
func cloneSlaveInfo(s *proto.SlaveInfo) *proto.SlaveInfo {
	if s == nil {
		return nil
	}
	// pb 消息内含 protoimpl 状态与互斥量，按值拷贝会连锁一起复制；
	// proto.Clone 做完整深拷贝，返回值与原先的原始指针彻底隔离
	return protoc.Clone(s).(*proto.SlaveInfo)
}

// Get 获取指定 Slave
func (sp *SlavePool) Get(slaveID string) (*proto.SlaveInfo, bool) {
	slave, ok := sp.slaves.Load(slaveID)
	if !ok {
		return nil, false
	}
	return cloneSlaveInfo(slave), true
}

// GetAll 获取所有 Slave
func (sp *SlavePool) GetAll() []*proto.SlaveInfo {
	slaves := make([]*proto.SlaveInfo, 0)
	sp.slaves.Range(func(_ string, slave *proto.SlaveInfo) bool {
		slaves = append(slaves, cloneSlaveInfo(slave))
		return true
	})
	return slaves
}

// GetHealthy 获取所有健康的 Slave
//
// 被驱逐的节点即使状态健康也不再返回：调度链路上的所有入口都要经过这里
func (sp *SlavePool) GetHealthy() []*proto.SlaveInfo {
	healthy := sp.slaves.Filter(func(_ string, slave *proto.SlaveInfo) bool {
		return !slave.Draining &&
			slave.State != proto.AgentState_AGENT_STATE_OFFLINE && slave.State != proto.AgentState_AGENT_STATE_ERROR
	})
	for i, slave := range healthy {
		healthy[i] = cloneSlaveInfo(slave)
	}
	return healthy
}

// GetIdle 获取所有空闲的 Slave
func (sp *SlavePool) GetIdle() []*proto.SlaveInfo {
	idle := sp.slaves.Filter(func(_ string, slave *proto.SlaveInfo) bool {
		return slave.State == proto.AgentState_AGENT_STATE_IDLE
	})
	for i, slave := range idle {
		idle[i] = cloneSlaveInfo(slave)
	}
	return idle
}

// Select 选择指定数量的 Slave
func (sp *SlavePool) Select(count int) []*proto.SlaveInfo {
	healthy := sp.GetHealthy()
	if sp.selector != nil {
		return sp.selector.Select(healthy, count)
	}
	// 默认返回前 count 个
	if count >= len(healthy) {
		return healthy
	}
	return healthy[:count]
}

// ReserveIdle 原子挑选并占用空闲 Slave，供任务启动与自动派发共用
//
// 选点与占位必须在同一把锁里完成：并发启动的任务（如并行计划的多个阶段）
// 若各自读取快照后再占位，会同时看到同一个 IDLE 节点，后下发的任务必然撞上
// Slave 的单任务限制并返回 slave is already executing task
//
// 只接受 IDLE 且未驱逐的节点；指定 slave_ids / slave_region 时返回全部匹配节点，
// 未指定筛选条件时按 count 上限交给配置的选择器挑选
//
// [EN] Atomically selects and claims idle slaves so concurrent task starts never pick the same node.
func (sp *SlavePool) ReserveIdle(taskID string, count int, options *TaskStartOptions) []*proto.SlaveInfo {
	sp.reserveMu.Lock()
	defer sp.reserveMu.Unlock()

	filterByID := options != nil && len(options.SlaveIDs) > 0
	filterByRegion := options != nil && !filterByID && options.SlaveRegion != ""
	var idSet map[string]bool
	if filterByID {
		idSet = make(map[string]bool, len(options.SlaveIDs))
		for _, id := range options.SlaveIDs {
			idSet[id] = true
		}
	}

	candidates := make([]*proto.SlaveInfo, 0)
	for _, slave := range sp.GetAll() {
		// 同时校验 State 与 RunningTasks：心跳回写状态与占位并发时，
		// 可能出现 State 仍被旧心跳改回 IDLE 但运行队列已非空，不能仅凭 State 判定空闲
		// [EN] Check both state and running tasks: a stale heartbeat may flip State back to IDLE
		// after the task was already reserved.
		if slave.Draining || slave.State != proto.AgentState_AGENT_STATE_IDLE || len(slave.RunningTasks) > 0 {
			continue
		}
		if filterByID && !idSet[slave.Id] {
			continue
		}
		if filterByRegion && slave.Region != options.SlaveRegion {
			continue
		}
		candidates = append(candidates, slave)
	}

	selected := candidates
	if !filterByID && !filterByRegion {
		if sp.selector != nil {
			selected = sp.selector.Select(candidates, count)
		} else if count >= 0 && count < len(candidates) {
			selected = candidates[:count]
		}
	}

	claimed := make([]*proto.SlaveInfo, 0, len(selected))
	for _, slave := range selected {
		if err := sp.AddTask(slave.Id, taskID); err != nil {
			continue
		}
		if updated, ok := sp.Get(slave.Id); ok {
			claimed = append(claimed, updated)
		} else {
			claimed = append(claimed, slave)
		}
	}
	return claimed
}

// SelectWithFilter 根据筛选条件选择 Slave
func (sp *SlavePool) SelectWithFilter(count int, filter *common.SlaveFilter) []*proto.SlaveInfo {
	// 如果没有筛选条件，使用默认选择
	if filter == nil {
		return sp.Select(count)
	}

	// 先获取所有 Slave
	allSlaves := make([]*proto.SlaveInfo, 0)
	sp.slaves.Range(func(_ string, slave *proto.SlaveInfo) bool {
		allSlaves = append(allSlaves, cloneSlaveInfo(slave))
		return true
	})

	// 应用筛选条件
	filtered := make([]*proto.SlaveInfo, 0)
	for _, slave := range allSlaves {
		// 这里绕过了 GetHealthy，必须自己再做一次可调度性判断
		if slave.Draining || slave.State == proto.AgentState_AGENT_STATE_OFFLINE || slave.State == proto.AgentState_AGENT_STATE_ERROR {
			continue
		}
		if filter.IsSlaveValid(slave) {
			filtered = append(filtered, slave)
		}
	}

	// 如果设置了优先空闲，先按状态排序
	if filter.PreferIdle {
		idle := make([]*proto.SlaveInfo, 0)
		busy := make([]*proto.SlaveInfo, 0)
		for _, slave := range filtered {
			if slave.State == proto.AgentState_AGENT_STATE_IDLE || len(slave.RunningTasks) == 0 {
				idle = append(idle, slave)
			} else {
				busy = append(busy, slave)
			}
		}
		// 优先返回空闲的
		filtered = append(idle, busy...)
	}

	// 使用选择器选择
	if sp.selector != nil {
		return sp.selector.Select(filtered, count)
	}

	// 默认返回前 count 个
	if count >= len(filtered) {
		return filtered
	}
	return filtered[:count]
}

// UpdateSlaveState 更新 Slave 状态
func (sp *SlavePool) UpdateSlaveState(slaveID string, state proto.AgentState) error {
	if !sp.slaves.Update(slaveID, func(slave *proto.SlaveInfo) *proto.SlaveInfo {
		slave.State = state
		return slave
	}) {
		return fmt.Errorf("slave %s not found", slaveID)
	}
	return nil
}

// UpdateRuntime 更新 Slave 的运行时视图：资源用量、累计请求数与当前负载
//
// 不在这里推导 State：Slave 心跳里带了自己的状态，Master 侧再按阈值猜一次
// 会用本地估算覆盖真实状态（例如空闲判定会把「刚被调度到」的节点打回 idle）
func (sp *SlavePool) UpdateRuntime(slaveID string, usage *proto.ResourceUsage, totalRequests int64) error {
	if !sp.slaves.Update(slaveID, func(slave *proto.SlaveInfo) *proto.SlaveInfo {
		slave.ResourceUsage = usage
		slave.TotalRequests = totalRequests
		slave.CurrentLoad = computeLoad(usage, int(slave.MaxConcurrency))
		return slave
	}) {
		return fmt.Errorf("slave %s not found", slaveID)
	}

	// 采样点单独存一份滚动历史，供详情页画 CPU / 内存趋势
	if usage != nil {
		sp.appendResourceHistory(slaveID, usage)
	}
	return nil
}

// appendResourceHistory 追加一条资源采样，超出上限时丢掉最旧的
func (sp *SlavePool) appendResourceHistory(slaveID string, usage *proto.ResourceUsage) {
	sp.historyMu.Lock()
	defer sp.historyMu.Unlock()

	points := append(sp.history[slaveID], usage)
	if len(points) > resourceHistoryLimit {
		points = points[len(points)-resourceHistoryLimit:]
	}
	sp.history[slaveID] = points
}

// ResourceHistory 返回节点最近的资源采样（时间正序，limit<=0 表示全部）
func (sp *SlavePool) ResourceHistory(slaveID string, limit int) []*proto.ResourceUsage {
	sp.historyMu.Lock()
	defer sp.historyMu.Unlock()

	points := sp.history[slaveID]
	if limit > 0 && len(points) > limit {
		points = points[len(points)-limit:]
	}
	out := make([]*proto.ResourceUsage, len(points))
	copy(out, points)
	return out
}

// dropResourceHistory 节点注销 / 被下线时一并清掉历史，避免 ID 复用时串数据
func (sp *SlavePool) dropResourceHistory(slaveID string) {
	sp.historyMu.Lock()
	defer sp.historyMu.Unlock()
	delete(sp.history, slaveID)
}

// computeLoad 计算 0-1 的节点压力
//
// 有并发上限时以任务占用为主，否则退回 CPU 使用率，保证面板上的「负载」
// 是一个会动的真实指标，而不是恒为 0 的死字段
func computeLoad(usage *proto.ResourceUsage, maxConcurrency int) float64 {
	if usage == nil {
		return 0
	}
	load := usage.CpuPercent / 100
	if maxConcurrency > 0 {
		taskLoad := float64(usage.ActiveTasks) / float64(maxConcurrency)
		if taskLoad > load {
			load = taskLoad
		}
	}
	if load > 1 {
		return 1
	}
	if load < 0 {
		return 0
	}
	return load
}

// SetDraining 设置/取消驱逐标记
//
// 驱逐只影响调度（GetHealthy / SelectWithFilter 会跳过），已有任务继续执行，
// 心跳也照常接收，避免一驱逐就把正在跑的压测打断
func (sp *SlavePool) SetDraining(slaveID string, draining bool) error {
	if !sp.slaves.Update(slaveID, func(slave *proto.SlaveInfo) *proto.SlaveInfo {
		slave.Draining = draining
		if draining {
			slave.DrainingAt = tsOf(time.Now())
		} else {
			slave.DrainingAt = nil
		}
		return slave
	}) {
		return fmt.Errorf("slave %s not found", slaveID)
	}
	return nil
}

// Evict 强制下线：从池中移除并拉黑，拒绝该 Slave 后续再注册
func (sp *SlavePool) Evict(slaveID string) error {
	if _, ok := sp.slaves.LoadAndDelete(slaveID); !ok {
		return fmt.Errorf("slave %s not found", slaveID)
	}
	sp.blocked.Store(slaveID, time.Now())
	sp.dropResourceHistory(slaveID)
	// 强制下线会带走正在运行的任务，交给 Master 的故障回调做失败闭环
	sp.notifySlaveFailure(slaveID)
	return nil
}

// Unblock 解除拉黑，Slave 下一次心跳注册即可重新接入
func (sp *SlavePool) Unblock(slaveID string) error {
	if _, ok := sp.blocked.LoadAndDelete(slaveID); !ok {
		return fmt.Errorf("slave %s is not blocked", slaveID)
	}
	return nil
}

// BlockedSlaves 返回被强制下线的节点（供控制台恢复接入）
func (sp *SlavePool) BlockedSlaves() []*proto.BlockedSlave {
	blocked := make([]*proto.BlockedSlave, 0)
	sp.blocked.Range(func(id string, at time.Time) bool {
		blocked = append(blocked, &proto.BlockedSlave{Id: id, BlockedAt: tsOf(at)})
		return true
	})
	sort.Slice(blocked, func(i, j int) bool { return blocked[i].Id < blocked[j].Id })
	return blocked
}

// AddTask 为 Slave 添加任务
func (sp *SlavePool) AddTask(slaveID string, taskID string) error {
	if !sp.slaves.Update(slaveID, func(slave *proto.SlaveInfo) *proto.SlaveInfo {
		// 检查是否已存在
		for _, id := range slave.RunningTasks {
			if id == taskID {
				return slave // 已存在,不重复添加
			}
		}

		slave.RunningTasks = append(slave.RunningTasks, taskID)
		slave.CurrentTaskId = taskID

		// 更新状态
		if len(slave.RunningTasks) > 0 {
			if slave.MaxConcurrency > 0 && len(slave.RunningTasks) >= int(slave.MaxConcurrency) {
				slave.State = proto.AgentState_AGENT_STATE_OVERLOADED
			} else {
				slave.State = proto.AgentState_AGENT_STATE_BUSY
			}
		}
		return slave
	}) {
		return fmt.Errorf("slave %s not found", slaveID)
	}
	return nil
}

// RemoveTask 从 Slave 移除任务
func (sp *SlavePool) RemoveTask(slaveID string, taskID string) error {
	if !sp.slaves.Update(slaveID, func(slave *proto.SlaveInfo) *proto.SlaveInfo {
		// 移除任务
		tasks := make([]string, 0)
		for _, id := range slave.RunningTasks {
			if id != taskID {
				tasks = append(tasks, id)
			}
		}
		slave.RunningTasks = tasks

		// 更新当前任务 ID
		if slave.CurrentTaskId == taskID {
			if len(slave.RunningTasks) > 0 {
				slave.CurrentTaskId = slave.RunningTasks[0]
			} else {
				slave.CurrentTaskId = ""
			}
		}

		// 更新状态：与 AddTask 同一套判定，剩余任务仍满额时保持 OVERLOADED
		// [EN] Mirrors AddTask: remaining tasks at capacity stay OVERLOADED.
		if len(slave.RunningTasks) == 0 {
			slave.State = proto.AgentState_AGENT_STATE_IDLE
		} else if slave.MaxConcurrency > 0 && len(slave.RunningTasks) >= int(slave.MaxConcurrency) {
			slave.State = proto.AgentState_AGENT_STATE_OVERLOADED
		} else {
			slave.State = proto.AgentState_AGENT_STATE_BUSY
		}
		return slave
	}) {
		return fmt.Errorf("slave %s not found", slaveID)
	}
	return nil
}

// UpdateHeartbeat 更新心跳时间
func (sp *SlavePool) UpdateHeartbeat(slaveID string) error {
	if !sp.slaves.Update(slaveID, func(slave *proto.SlaveInfo) *proto.SlaveInfo {
		slave.LastHeartbeat = tsOf(time.Now())
		slave.HealthCheckFail = 0
		return slave
	}) {
		return fmt.Errorf("slave %s not found", slaveID)
	}
	return nil
}

// UpdateState 更新 Slave 状态（已废弃，请使用 UpdateSlaveState）
func (sp *SlavePool) UpdateState(slaveID string, state proto.AgentState) error {
	return sp.UpdateSlaveState(slaveID, state)
}

// MarkHealthy 标记 Slave 为健康
func (sp *SlavePool) MarkHealthy(slaveID string) error {
	if !sp.slaves.Update(slaveID, func(slave *proto.SlaveInfo) *proto.SlaveInfo {
		if slave.State == proto.AgentState_AGENT_STATE_OFFLINE || slave.State == proto.AgentState_AGENT_STATE_ERROR {
			slave.State = proto.AgentState_AGENT_STATE_IDLE
		}
		slave.HealthCheckFail = 0
		return slave
	}) {
		return fmt.Errorf("slave %s not found", slaveID)
	}
	return nil
}

// MarkUnhealthy 标记 Slave 为不健康
func (sp *SlavePool) MarkUnhealthy(slaveID string) error {
	transitioned := false
	if !sp.slaves.Update(slaveID, func(slave *proto.SlaveInfo) *proto.SlaveInfo {
		if slave.State != proto.AgentState_AGENT_STATE_ERROR && slave.State != proto.AgentState_AGENT_STATE_OFFLINE {
			slave.State = proto.AgentState_AGENT_STATE_ERROR
			transitioned = true
		}
		return slave
	}) {
		return fmt.Errorf("slave %s not found", slaveID)
	}

	// 首次进入故障态时触发回调：Master 侧对受影响的运行中任务
	// 做失败闭环/降级，避免任务永远卡在 Running
	if transitioned {
		sp.notifySlaveFailure(slaveID)
	}
	return nil
}

// Count 获取 Slave 总数
func (sp *SlavePool) Count() int {
	return sp.slaves.Size()
}

// GetAllSlaves 获取所有 Slave 信息（供 HTTP API 使用）
//
// 与 GetAll 的差别只在名字：HTTP 层按这个语义调用，内部复用同一份实现
func (sp *SlavePool) GetAllSlaves() []*proto.SlaveInfo {
	return sp.GetAll()
}

// GetSlave 获取单个 Slave 信息（供 HTTP API 使用）
func (sp *SlavePool) GetSlave(slaveID string) *proto.SlaveInfo {
	slave, ok := sp.Get(slaveID)
	if !ok {
		return nil
	}
	return slave
}

// StartHealthCheck 启动健康检查
func (sp *SlavePool) StartHealthCheck(ctx context.Context) {
	sp.healthCheck.Start(ctx)
}

// SummarizeSlaves 按状态汇总节点数量，/api/v1/slaves 与 control 的节点列表共用
func SummarizeSlaves(slaves []*proto.SlaveInfo) map[string]int {
	stats := map[string]int{"idle": 0, "running": 0, "offline": 0, "error": 0, "online": 0}
	for _, slave := range slaves {
		switch slave.State {
		case proto.AgentState_AGENT_STATE_IDLE:
			stats["idle"]++
		case proto.AgentState_AGENT_STATE_RUNNING, proto.AgentState_AGENT_STATE_BUSY:
			stats["running"]++
		case proto.AgentState_AGENT_STATE_OFFLINE, proto.AgentState_AGENT_STATE_UNREACHABLE:
			stats["offline"]++
		case proto.AgentState_AGENT_STATE_ERROR:
			stats["error"]++
		default:
			// 其他状态归为在线
			stats["idle"]++
		}
	}
	stats["online"] = stats["idle"] + stats["running"]
	return stats
}

// SlaveSelector Slave 选择器接口
type SlaveSelector interface {
	Select(slaves []*proto.SlaveInfo, count int) []*proto.SlaveInfo
}
