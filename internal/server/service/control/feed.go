/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\control\feed.go
 * @Description: 控制台实时取数：总览、节点、任务与报告页共用同一份组装逻辑
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package control

import (
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	controlpb "github.com/kamalyes/go-stress/apis/control"
	corerun "github.com/kamalyes/go-stress/internal/core/run"
)

// ConsoleStreamInterval 快照推送间隔：与趋势采样对齐，1 秒一帧
const ConsoleStreamInterval = time.Second

// ConsoleFeed 控制台实时数据的唯一取数入口
//
// control 边缘的 WatchConsole 与 master 自带控制台的实时通道喂的是同一份前端，
// 组装逻辑只此一处：一旦各写一份，字段迟早会对不上。
//
// trend 与 events 是采样状态，每条通道各持一份，互不影响窗口与事件游标。
//
// [EN] The single source of console live data. control's WatchConsole and master's own console feed
// [EN] the same frontend, so the assembly lives here only: two copies would drift apart. trend and
// [EN] events are sampling state held per channel, so windows and cursors never interfere.
type ConsoleFeed struct {
	sched  Scheduling
	runs   *corerun.RunStore
	trend  *trendStore
	events *taskEventLog
}

// NewConsoleFeed 创建一条独立的取数通道
//
// [EN] Creates one independent feed channel.
func NewConsoleFeed(sched Scheduling, runs *corerun.RunStore) *ConsoleFeed {
	return &ConsoleFeed{
		sched:  sched,
		runs:   runs,
		trend:  newTrendStore(),
		events: newTaskEventLog(),
	}
}

// RealtimePayloadFor 按 slave_id / task_id 取当下的实时数据
//
// 任务维度的取数规则：显式 task_id 优先；未指定时取正在运行的任务，
// 没有运行中的则取最近启动的那个——直接把所有任务的聚合结果相加，
// 跑过两个任务后报告页显示的其实是历史累计值
//
// [EN] Returns the current live data for the given slave_id / task_id. An explicit task_id wins;
// [EN] otherwise the running task, or the most recently started one, is chosen so reports never show
// [EN] accumulated values across tasks.
func (f *ConsoleFeed) RealtimePayloadFor(slaveID, taskID string) (*proto.RealtimePayload, bool) {
	if f == nil || f.sched == nil {
		return nil, false
	}
	var stats *proto.AggregatedStats
	if taskID == "" {
		if task, ok := f.latestTask(); ok {
			taskID = task.Id
		}
	}
	if taskID != "" {
		if found, ok := f.sched.Aggregation(taskID); ok {
			stats = found
		} else {
			// 任务刚创建、Slave 还没上报：给一份空载荷而不是拿别的任务顶替
			stats = &proto.AggregatedStats{TaskId: taskID}
		}
	}
	if stats == nil {
		stats = f.sched.AggregatedStats()
	}

	task, _ := f.sched.GetTask(taskID)

	// 趋势按「节点/全局 + 任务」分桶，避免同一张图混进上一个任务的历史点
	trendKey := "all"
	if slaveID != "" {
		trendKey = slaveID
	}
	if taskID != "" {
		trendKey += "@" + taskID
	}

	// 有任务时用聚合器在上报入口按秒累加的时序；推帧差分只留给「无任务、全量累计」视图兜底
	//
	// 推帧差分的缺陷见 master.taskSeries：页面打开前的请求丢失、整秒缺点、
	// 延迟是累计值、任务结束后继续补平线
	var series *proto.TimeSeriesData
	if taskID != "" {
		series = f.sched.TimeSeries(taskID, slaveID)
	}

	var payload *proto.RealtimePayload
	if slaveID != "" {
		slaveStats, ok := stats.BySlave[slaveID]
		if !ok {
			return nil, false
		}
		if taskID == "" {
			f.trend.observe(trendKey, slaveStats.TotalRequests, slaveStats.Qps,
				slaveStats.AvgLatency, slaveStats.P50Latency, slaveStats.P95Latency, slaveStats.P99Latency)
		}
		payload = corerun.NewRealtimePayloadFromSlave(slaveStats, slaveID, taskID)
	} else {
		if taskID == "" {
			f.trend.observe(trendKey, stats.TotalRequests, stats.TotalQps,
				stats.AvgLatency, stats.P50Latency, stats.P95Latency, stats.P99Latency)
		}
		payload = corerun.NewRealtimePayloadFromAggregated(stats, taskID)
	}
	if taskID != "" {
		payload.Timeseries = series
	} else {
		payload.Timeseries = f.trend.snapshot(trendKey)
	}

	// 报告页的已用时长与完成态：Slave 侧由 Report 自带，Master 在这里补齐
	payload.ElapsedSeconds = elapsedSecondsOf(task, stats)
	if task != nil {
		payload.IsCompleted = task.State == proto.TaskState_TASK_STATE_COMPLETED
		payload.IsStopped = task.State == proto.TaskState_TASK_STATE_STOPPED
	}

	return payload, true
}

// latestTask 选出实时视图默认关注的任务
//
// 优先正在运行的任务；没有运行中的则取最近启动的那个，让任务结束后
// 报告页停留在本次结果上，而不是掉回「所有任务累计」
func (f *ConsoleFeed) latestTask() (*proto.Task, bool) {
	running := f.sched.RunningTasks()
	if len(running) > 0 {
		latest := running[0]
		for _, task := range running[1:] {
			if corerun.TimeOf(task.StartedAt).After(corerun.TimeOf(latest.StartedAt)) {
				latest = task
			}
		}
		return latest, true
	}

	var latest *proto.Task
	for _, task := range f.sched.Tasks() {
		if task.StartedAt == nil {
			continue
		}
		if latest == nil || corerun.TimeOf(task.StartedAt).After(corerun.TimeOf(latest.StartedAt)) {
			latest = task
		}
	}
	if latest == nil {
		return nil, false
	}
	return latest, true
}

// BuildFrame 组装一帧控制台快照
//
// eventsOnly 为真时只带事件，供全站通知使用：助手页这类不关心集群指标
// 的页面没必要每秒收一份完整节点与任务列表。
//
// 帧里的字段全是 stress.v1 的领域模型，这里只做装配，不再转换第二层结构。
//
// [EN] Assembles one console snapshot frame. With eventsOnly it carries events only, which suits pages
// [EN] such as the assistant that do not care about cluster metrics. Every field is a stress.v1 domain
// [EN] model, so this only assembles them instead of converting into a second structure.
func (f *ConsoleFeed) BuildFrame(slaveID, taskID string, eventsOnly bool) *controlpb.WatchConsoleResponse {
	frame := &controlpb.WatchConsoleResponse{ServerTime: time.Now().Unix()}
	if eventsOnly {
		return frame
	}

	if realtime, ok := f.RealtimePayloadFor(slaveID, taskID); ok {
		frame.Realtime = realtime
	} else {
		frame.Realtime = &proto.RealtimePayload{SlaveId: slaveID, TaskId: taskID}
	}

	slaves := f.sched.Slaves()
	frame.Slaves = slaves
	frame.SlaveStats = toPBStateCounts(summarizeSlaves(slaves))
	frame.Blocked = f.sched.BlockedSlaves()

	// 节点详情页要单节点信息与资源采样；全局快照不带这一项
	if slaveID != "" {
		frame.Slave = f.sched.GetSlave(slaveID)
		frame.History = f.sched.ResourceHistory(slaveID, 120)
	}

	frame.Tasks = f.sched.Tasks()
	if f.runs != nil {
		frame.Runs = f.runs.List()
	}

	if taskID != "" {
		if task, ok := f.sched.GetTask(taskID); ok {
			frame.Task = task
		}
	}

	return frame
}

// EventsCursor 当前终态事件游标
//
// 连接建立时记下这个位置，之后只下发增量：重连不会把历史事件重播一遍。
//
// [EN] Current terminal-event cursor. A connection records it on open and then receives increments only,
// [EN] so a reconnect never replays the whole history.
func (f *ConsoleFeed) EventsCursor() int64 { return f.events.cursor() }

// EventsSince 取游标之后的新事件，并返回推进后的游标
// [EN] Returns the events after the cursor together with the advanced cursor
func (f *ConsoleFeed) EventsSince(cursor int64) ([]*proto.TaskEvent, int64) {
	return f.events.since(cursor)
}

// ObserveTaskEvents 扫描任务队列并产出新的终态事件
//
// 每条 WatchConsole 连接各自持有一份事件游标，推送前先调用这里把队列里的
// 状态推进记进自己的事件环，否则那条通道永远拿不到事件。
//
// [EN] Scans the task queue and yields the newly terminal events. Each WatchConsole connection keeps its
// [EN] own cursor, so it calls this before pushing; without it that channel would never see an event.
func (f *ConsoleFeed) ObserveTaskEvents(tasks []*proto.Task) []*proto.TaskEvent {
	return f.events.observe(tasks)
}

// elapsedSecondsOf 已用时：优先任务本身的起止时间，缺失时退回聚合时间窗
func elapsedSecondsOf(task *proto.Task, stats *proto.AggregatedStats) int64 {
	if task != nil && task.StartedAt != nil {
		end := time.Now()
		if task.CompletedAt != nil {
			end = corerun.TimeOf(task.CompletedAt)
		}
		if elapsed := end.Sub(corerun.TimeOf(task.StartedAt)); elapsed > 0 {
			return int64(elapsed.Seconds())
		}
	}
	if stats != nil && stats.GetTimeRange().GetStart() != nil && stats.GetTimeRange().GetEnd() != nil {
		if elapsed := corerun.TimeOf(stats.TimeRange.End).Sub(corerun.TimeOf(stats.TimeRange.Start)); elapsed > 0 {
			return int64(elapsed.Seconds())
		}
	}
	return 0
}

// summarizeSlaves 按状态汇总节点数量，节点列表与快照帧共用
//
// [EN] Summarizes slave counts by state for the slave list and snapshot frames.
func summarizeSlaves(slaves []*proto.SlaveInfo) map[string]int {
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
			stats["idle"]++
		}
	}
	stats["online"] = stats["idle"] + stats["running"]
	return stats
}
