/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-20 00:00:00
 * @FilePath: \go-stress\distributed\master\plans.go
 * @Description: 压测计划：把用例按阶段串成一条流水线，支持手动与定时触发
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/kamalyes/go-stress/internal/infra/notify"
	"github.com/kamalyes/go-stress/internal/model"
	repo "github.com/kamalyes/go-stress/internal/repository"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// 计划领域类型统一落在 model，领域与仓储共用同一表示
//
// [EN] Plan domain types live in model so domain and repository share one representation.
type (
	// PlanStage 计划中的一个阶段 | [EN] one plan stage
	PlanStage = model.PlanStage
	// PlanStageProgress 阶段执行进度与失败原因 | [EN] stage execution progress and failure reason
	PlanStageProgress = model.PlanStageProgress
	// PlanTrigger 计划触发方式 | [EN] plan trigger mode
	PlanTrigger = model.PlanTrigger
	// PlanRetry 失败重试策略 | [EN] failure retry policy
	PlanRetry = model.PlanRetry
	// Plan 压测计划 | [EN] load-test plan
	Plan = model.Plan
	// PlanGoal 计划目标 | [EN] plan goal
	PlanGoal = model.PlanGoal
	// RunBrief 计划历史任务摘要 | [EN] recent run summary
	RunBrief = model.RunBrief
)

// 阶段执行状态别名：与 model 常量保持一致
const (
	StageStatePending = model.StageStatePending
	StageStateRunning = model.StageStateRunning
	StageStateDone    = model.StageStateDone
	StageStateFailed  = model.StageStateFailed
	StageStateSkipped = model.StageStateSkipped
)

// 计划的目录与容量约定
//
//	plans/<plan_id>.json   单个计划的完整定义与运行状态
//
// 一个计划就是一份 JSON：阶段与用例都是引用（用例存 ID 而不是复制内容），
// 用例更新后计划自动用上新版本，不会出现「计划里留着旧配置」的漂移
const (
	planFileExt         = ".json"
	planMaxRunIDs       = 20 // 只保留最近若干次任务 ID，够回看即可
	planMaxStages       = 50 // 阶段数量上限，防止误填成死循环
	planMinIntervalSecs = 10 // 定时触发最小间隔，避免把 Slave 压成队列积压
	planScheduleTick    = 5  // 调度器检查间隔（秒）
	planPollInterval    = time.Second
)

// 计划触发方式
const (
	planTriggerManual   = "manual"
	planTriggerInterval = "interval"
	planTriggerCron     = "cron"
	planTriggerOnce     = "once"
	planTriggerHourly   = "hourly"
	planTriggerDaily    = "daily"
	planTriggerWeekly   = "weekly"
)

// 计划重试与自动暂停约定
const (
	planAutoPauseFailures    = 3   // 连续失败达到该次数自动暂停定时计划
	planDefaultRetryInterval = 30  // 重试基础间隔默认 30 秒
	planMaxRetryBackoffSecs  = 300 // 重试间隔上限 5 分钟
	planMaxRetries           = 5   // 重试次数上限
)

// 计划阶段执行方式
const (
	planExecSequential = "sequential"
	planExecParallel   = "parallel"
)

// planRepository 计划的持久化出口
//
// 业务侧（校验、调度、运行）只依赖这个接口：控制台默认落在 PostgreSQL，
// 单机试跑与单测用本地 JSON 文件，两边行为一致
type planRepository interface {
	// Load 载入全部计划
	Load() ([]*model.Plan, error)
	// Save 覆盖写入一个计划
	Save(p *model.Plan) error
	// Remove 删除一个计划
	Remove(id string) error
	// Location 存储位置，展示在控制台
	Location() string
}

// PlanStore 计划存储
//
// 内存里保留全量计划：调度器每 5 秒扫一次、运行器频繁读写当前阶段，
// 每次都回库查会白费连接，写入时再同步落库
type PlanStore struct {
	repo         planRepository
	cases        *testcase.Store
	logger       logger.ILogger
	folderExists func(string) bool // 目录是否存在的校验钩子，未接数据库时为 nil

	mu    sync.RWMutex
	plans map[string]*Plan
}

// NewPlanStore 创建文件存储的计划库（单机试跑与单测用）
func NewPlanStore(baseDir string, cases *testcase.Store, log logger.ILogger) *PlanStore {
	return newPlanStore(repo.NewFilePlanRepository(baseDir, log), cases, log)
}

// NewPGPlanStore 创建 PostgreSQL 存储的计划库
//
// [EN] Creates the PostgreSQL-backed plan store.
func NewPGPlanStore(db *repo.DB, cases *testcase.Store, log logger.ILogger) *PlanStore {
	return newPlanStore(repo.NewPGPlanRepository(db), cases, log)
}

// newPlanStore 由具体存储实现构造计划库
func newPlanStore(repository planRepository, cases *testcase.Store, log logger.ILogger) *PlanStore {
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	store := &PlanStore{
		repo:   repository,
		cases:  cases,
		logger: log,
		plans:  make(map[string]*Plan),
	}
	plans, err := repository.Load()
	if err != nil {
		log.WarnKV("载入计划库失败", "location", repository.Location(), "error", err)
	}
	for _, p := range plans {
		if p == nil || p.ID == "" {
			continue
		}
		// 进程重启后不可能还有正在跑的计划，状态归零避免控制台一直显示运行中
		p.Running = false
		p.CurrentStage = ""
		p.CurrentCase = ""
		store.plans[p.ID] = p
	}
	log.InfoKV("计划库已载入", "location", repository.Location(), "count", len(store.plans))
	return store
}

// SetFolderChecker 注入目录存在性校验：挂了 PostgreSQL 才有目录树
func (s *PlanStore) SetFolderChecker(fn func(string) bool) { s.folderExists = fn }

// BaseDir 计划存储位置
func (s *PlanStore) BaseDir() string { return s.repo.Location() }

// Cases 返回计划引用的用例库
func (s *PlanStore) Cases() *testcase.Store { return s.cases }

// List 返回全部计划，按名称排序
func (s *PlanStore) List() []*Plan {
	s.mu.RLock()
	out := make([]*Plan, 0, len(s.plans))
	for _, p := range s.plans {
		out = append(out, p.Clone())
	}
	s.mu.RUnlock()

	for _, p := range out {
		p.NextRunAt = nextRunAt(p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Get 查询单个计划
func (s *PlanStore) Get(id string) (*Plan, bool) {
	s.mu.RLock()
	p, ok := s.plans[id]
	s.mu.RUnlock()
	if !ok {
		return nil, false
	}
	cp := p.Clone()
	cp.NextRunAt = nextRunAt(cp)
	return cp, true
}

// Create 新建计划
func (s *PlanStore) Create(in *Plan) (*Plan, error) {
	if in == nil {
		return nil, fmt.Errorf("计划不能为空")
	}
	now := time.Now()
	p := in.Clone()
	p.ID = newID("plan")
	p.CreatedAt = now
	p.UpdatedAt = now
	p.LastRunAt = time.Time{}
	p.LastRunIDs = nil
	p.Running = false
	p.CurrentStage = ""
	p.CurrentCase = ""
	p.LastError = ""
	p.StageProgress = nil
	resetGoalVerdict(p)
	if err := s.normalize(p); err != nil {
		return nil, err
	}
	if err := s.save(p); err != nil {
		return nil, err
	}
	out := p.Clone()
	out.NextRunAt = nextRunAt(out)
	return out, nil
}

// Update 更新计划定义；运行状态字段不接受外部写入，运行中的计划需先停止
//
// 整个读取-校验-落库过程在锁内完成：与运行器 mutate 并发时不会把 Running、
// StageProgress、LastRunIDs 等运行态字段用旧快照覆盖回去
//
// [EN] Updates a plan definition atomically. Runtime fields are never taken from the caller,
// and a running plan must be stopped before editing so progress is not clobbered mid-run.
func (s *PlanStore) Update(id string, in *Plan) (*Plan, error) {
	if in == nil {
		return nil, fmt.Errorf("计划不能为空")
	}
	s.mu.Lock()
	cur, ok := s.plans[id]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("计划不存在: %s", id)
	}
	if cur.Running {
		s.mu.Unlock()
		return nil, fmt.Errorf("计划正在运行，请先停止: %s", id)
	}
	next := cur.Clone()
	next.Name = in.Name
	next.Description = in.Description
	next.FolderID = in.FolderID
	next.Enabled = in.Enabled
	next.Environment = in.Environment
	next.ExecutionMode = in.ExecutionMode
	next.SlaveIDs = in.SlaveIDs
	next.SlaveRegion = in.SlaveRegion
	next.Stages = in.Stages
	next.StageProgress = nil
	next.Trigger = in.Trigger
	next.Goal = in.Goal.Clone()
	resetGoalVerdict(next)
	// 重新启用计划时清零连续失败与暂停原因，避免刚启用就被自动暂停
	if in.Enabled {
		next.ConsecutiveFailures = 0
		next.PausedReason = ""
	}
	next.UpdatedAt = time.Now()
	if err := s.normalize(next); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if err := s.repo.Save(next); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.plans[id] = next.Clone()
	out := next.Clone()
	s.mu.Unlock()
	out.NextRunAt = nextRunAt(out)
	return out, nil
}

// Delete 删除计划；运行中的计划必须先停止
//
// 校验与删除在锁内完成，避免校验通过后运行器刚好启动计划导致删掉在跑任务
//
// [EN] Deletes a plan atomically after verifying it is not running.
func (s *PlanStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.plans[id]
	if !ok {
		return fmt.Errorf("计划不存在: %s", id)
	}
	if cur.Running {
		return fmt.Errorf("计划正在运行，请先停止: %s", id)
	}
	if err := s.repo.Remove(id); err != nil {
		return err
	}
	delete(s.plans, id)
	return nil
}

// resetGoalVerdict 清空目标的上次判定，避免改完目标后仍展示旧结论
//
// [EN] Clears the last goal verdict so edited criteria never show a stale result.
func resetGoalVerdict(p *Plan) {
	if p == nil || p.Goal == nil {
		return
	}
	p.Goal.Status = ""
	p.Goal.Summary = ""
	p.Goal.EvaluatedAt = nil
}

// normalize 校验并补齐计划定义
func (s *PlanStore) normalize(p *Plan) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return fmt.Errorf("计划名称不能为空")
	}
	p.Description = strings.TrimSpace(p.Description)
	p.FolderID = strings.TrimSpace(p.FolderID)
	p.Environment = strings.TrimSpace(p.Environment)
	p.SlaveRegion = strings.TrimSpace(p.SlaveRegion)
	if err := normalizePlanGoal(p); err != nil {
		return err
	}
	p.SlaveIDs = normalizePlanCases(p.SlaveIDs)
	if len(p.SlaveIDs) > 0 {
		// 指定节点优先于区域，避免两个条件同时生效时把可选范围过滤成空
		p.SlaveRegion = ""
	}
	switch strings.ToLower(strings.TrimSpace(p.ExecutionMode)) {
	case "", planExecSequential, "serial":
		p.ExecutionMode = planExecSequential
	case planExecParallel:
		p.ExecutionMode = planExecParallel
	default:
		return fmt.Errorf("不支持的执行方式: %s", p.ExecutionMode)
	}
	if p.FolderID != "" && s.folderExists != nil && !s.folderExists(p.FolderID) {
		return fmt.Errorf("目录不存在，请刷新目录树后重试: %s", p.FolderID)
	}
	if len(p.Stages) == 0 {
		return fmt.Errorf("计划至少需要一个阶段")
	}
	if len(p.Stages) > planMaxStages {
		return fmt.Errorf("阶段数量超过上限 %d", planMaxStages)
	}

	mode := strings.TrimSpace(strings.ToLower(p.Trigger.Mode))
	switch mode {
	case "", planTriggerManual:
		p.Trigger.Mode = planTriggerManual
		p.Trigger.IntervalSeconds = 0
		p.Trigger.Cron = ""
		p.Trigger.RunAt = nil
	case planTriggerInterval:
		if p.Trigger.IntervalSeconds < planMinIntervalSecs {
			return fmt.Errorf("定时触发的间隔不能小于 %d 秒", planMinIntervalSecs)
		}
		p.Trigger.Mode = planTriggerInterval
		p.Trigger.Cron = ""
		p.Trigger.RunAt = nil
	case planTriggerCron:
		p.Trigger.Cron = strings.TrimSpace(p.Trigger.Cron)
		if p.Trigger.Cron == "" {
			return fmt.Errorf("cron 触发需要填写表达式，如 0 2 * * *")
		}
		if err := ValidateCron(p.Trigger.Cron); err != nil {
			return err
		}
		p.Trigger.Mode = planTriggerCron
		p.Trigger.IntervalSeconds = 0
		p.Trigger.RunAt = nil
	case planTriggerOnce:
		if p.Trigger.RunAt == nil || p.Trigger.RunAt.IsZero() {
			return fmt.Errorf("一次性触发需要填写 run_at 时间")
		}
		p.Trigger.Mode = planTriggerOnce
		p.Trigger.IntervalSeconds = 0
		p.Trigger.Cron = ""
	case planTriggerHourly, planTriggerDaily, planTriggerWeekly:
		p.Trigger.Mode = mode
		p.Trigger.IntervalSeconds = 0
		p.Trigger.Cron = ""
	default:
		return fmt.Errorf("不支持的触发方式: %s", p.Trigger.Mode)
	}

	// 重试策略：次数与间隔都在合理范围，避免把重试配成无限循环
	if p.Trigger.Retry.MaxRetries < 0 || p.Trigger.Retry.MaxRetries > planMaxRetries {
		return fmt.Errorf("失败重试次数范围 0-%d", planMaxRetries)
	}
	if p.Trigger.Retry.RetryIntervalSeconds < 0 || p.Trigger.Retry.RetryIntervalSeconds > planMaxRetryBackoffSecs {
		return fmt.Errorf("重试间隔范围 0-%d 秒", planMaxRetryBackoffSecs)
	}

	for i := range p.Stages {
		stage := &p.Stages[i]
		stage.Name = strings.TrimSpace(stage.Name)
		if stage.Name == "" {
			stage.Name = fmt.Sprintf("阶段 %d", i+1)
		}
		if stage.DurationSeconds < 0 {
			return fmt.Errorf("阶段 %q 的时长不能为负数", stage.Name)
		}
		if stage.PauseSeconds < 0 {
			return fmt.Errorf("阶段 %q 的等待时间不能为负数", stage.Name)
		}
		stage.Cases = normalizePlanCases(stage.Cases)
		if len(stage.Cases) == 0 {
			return fmt.Errorf("阶段 %q 没有选择用例", stage.Name)
		}
		if s.cases == nil {
			continue
		}
		for _, caseID := range stage.Cases {
			if !s.cases.HasCase(caseID) {
				return fmt.Errorf("阶段 %q 引用了不存在的用例: %s", stage.Name, caseID)
			}
		}
	}
	return nil
}

// mutate 在锁内修改计划并落库；计划已删除时静默返回
//
// 持久化也放在锁内：两次状态更新（例如阶段切换与任务 ID 追加）交错时，
// 若落在锁外，后写的旧快照会把新状态盖回去
func (s *PlanStore) mutate(id string, fn func(*Plan)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.plans[id]
	if !ok {
		return
	}
	fn(p)
	if err := s.repo.Save(p); err != nil {
		s.logger.WarnKV("保存计划状态失败", "plan_id", id, "error", err)
	}
}

// save 持久化计划并更新内存副本
func (s *PlanStore) save(p *Plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.repo.Save(p); err != nil {
		return err
	}
	s.plans[p.ID] = p.Clone()
	return nil
}

// RunBriefs 把最近任务 ID 解析成可点击的运行摘要
func (r *PlanRunner) RunBriefs(taskIDs []string) []RunBrief {
	if len(taskIDs) == 0 || r == nil || r.runtime == nil {
		return nil
	}
	out := make([]RunBrief, 0, len(taskIDs))
	for _, taskID := range taskIDs {
		brief := RunBrief{TaskID: taskID}
		if rec, ok := r.runtime.GetRun(taskID); ok && rec != nil {
			// 状态直接输出 proto 枚举的字面量，与已迁移页面共用同一套前端状态常量
			brief.State = rec.State.String()
			brief.Target = rec.Target
			brief.ReportURL = rec.ReportUrl
		}
		out = append(out, brief)
	}
	return out
}

// ReferencesForCase 列出引用了指定用例的计划阶段
func (s *PlanStore) ReferencesForCase(caseID string) []*consolepb.CaseReference {
	out := make([]*consolepb.CaseReference, 0)
	if s == nil {
		return out
	}
	for _, p := range s.List() {
		if p == nil {
			continue
		}
		for index, stage := range p.Stages {
			for _, id := range stage.Cases {
				if id != caseID {
					continue
				}
				out = append(out, &consolepb.CaseReference{
					PlanId:     p.ID,
					PlanName:   p.Name,
					Enabled:    p.Enabled,
					StageIndex: int32(index + 1),
					StageName:  stage.Name,
				})
				break
			}
		}
	}
	return out
}

// PlanCaseRunner 执行计划中的单个用例并等待任务进入终态
//
// 抽成函数类型是为了单测能替换成假执行器，验证阶段顺序与失败中断，
// 不必为了跑一个计划去起 Slave
type PlanCaseRunner func(ctx context.Context, plan *Plan, stage PlanStage, caseID string) (taskID string, err error)

// PlanRunner 计划执行器
type PlanRunner struct {
	store   *PlanStore
	runtime TaskRuntime
	logger  logger.ILogger
	runCase PlanCaseRunner

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
	baseCtx context.Context
}

// NewPlanRunner 创建计划执行器
func NewPlanRunner(runtime TaskRuntime, store *PlanStore, log logger.ILogger) *PlanRunner {
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	r := &PlanRunner{
		store:   store,
		runtime: runtime,
		logger:  log,
		cancels: make(map[string]context.CancelFunc),
	}
	r.runCase = r.runCaseDefault
	return r
}

// StartScheduler 启动定时调度
//
// 只做「到点触发」这一件事：间隔判断放在 tick 里按 LastRunAt 计算，
// 因此 Master 重启后同一计划不会因为进程生命周期重置而漏跑或连跑
//
// 基上下文在这里同步记录：HTTP 手动触发要在调度循环启动前也能拿到
// 同一个可取消上下文，否则 Master 关停时那些计划停不下来
func (r *PlanRunner) StartScheduler(ctx context.Context) {
	r.mu.Lock()
	r.baseCtx = ctx
	r.mu.Unlock()

	go r.scheduleLoop(ctx)
}

// scheduleLoop 周期性检查定时计划
func (r *PlanRunner) scheduleLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Duration(planScheduleTick) * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			r.tickSchedule(now)
		}
	}
}

// nextRunAt 计算计划的下次触发时刻（manual 返回零值）
//
// 起点统一取「上次运行时间，没有则创建时间」：这样 Master 重启、
// 调度器漏 tick 都不会改变下一次的触发点，也避免计划刚建好就立刻跑一轮
func nextRunAt(p *Plan) time.Time {
	if p == nil {
		return time.Time{}
	}
	base := p.LastRunAt
	if base.IsZero() {
		base = p.CreatedAt
	}
	if base.IsZero() {
		base = time.Now()
	}

	switch p.Trigger.Mode {
	case planTriggerInterval:
		if p.Trigger.IntervalSeconds <= 0 {
			return time.Time{}
		}
		return base.Add(time.Duration(p.Trigger.IntervalSeconds) * time.Second)
	case planTriggerCron:
		sched, err := parseCron(p.Trigger.Cron)
		if err != nil {
			return time.Time{}
		}
		return sched.Next(base)
	case planTriggerOnce:
		if p.Trigger.RunAt == nil || p.Trigger.RunAt.IsZero() {
			return time.Time{}
		}
		// 已触发过（LastRunAt 不早于计划时刻）则不再触发
		if !p.LastRunAt.IsZero() && !p.LastRunAt.Before(*p.Trigger.RunAt) {
			return time.Time{}
		}
		return *p.Trigger.RunAt
	case planTriggerHourly:
		return base.Truncate(time.Hour).Add(time.Hour)
	case planTriggerDaily:
		return nextFixedSlot(base, p.Trigger.RunAt, 24*time.Hour)
	case planTriggerWeekly:
		return nextFixedSlot(base, p.Trigger.RunAt, 7*24*time.Hour)
	default:
		return time.Time{}
	}
}

// nextFixedSlot 计算每天 / 每周固定时刻的下一次触发
//
// slot 指定时分（空则按 00:00）；先对齐到当天/本周的触发点，已过则顺延一个周期
func nextFixedSlot(base time.Time, slot *time.Time, period time.Duration) time.Time {
	hour, minute := 0, 0
	if slot != nil {
		hour, minute = slot.Hour(), slot.Minute()
	}
	loc := base.Location()
	candidate := time.Date(base.Year(), base.Month(), base.Day(), hour, minute, 0, 0, loc)
	if period == 7*24*time.Hour {
		// 对齐到周一：Go 里 Sunday=0，换算成「距周一的天数」
		offset := (int(base.Weekday()) + 6) % 7
		monday := candidate.AddDate(0, 0, -offset)
		if !monday.After(base) {
			monday = monday.AddDate(0, 0, 7)
		}
		return monday
	}
	if !candidate.After(base) {
		candidate = candidate.AddDate(0, 0, 1)
	}
	return candidate
}

// tickSchedule 检查一次所有定时计划
func (r *PlanRunner) tickSchedule(now time.Time) {
	for _, p := range r.store.List() {
		if p.Trigger.Mode == planTriggerManual || p.Running {
			continue
		}
		// 停用只约束自动调度：手动触发始终可用
		if !p.Enabled {
			continue
		}
		next := nextRunAt(p)
		if next.IsZero() || now.Before(next) {
			continue
		}
		if err := r.Run(p.ID); err != nil {
			r.logger.WarnKV("定时计划触发失败", "plan_id", p.ID, "error", err)
			continue
		}
		r.logger.InfoKV("定时计划已触发", "plan_id", p.ID, "name", p.Name, "mode", p.Trigger.Mode)
	}
}

// Run 异步执行计划；同一计划同时只允许一个实例
//
// 手动触发不受 Enabled 影响：Enabled 只约束定时调度，
// 停掉定时任务不代表不能再手动跑一次
func (r *PlanRunner) Run(planID string) error {
	plan, ok := r.store.Get(planID)
	if !ok {
		return fmt.Errorf("计划不存在: %s", planID)
	}

	r.mu.Lock()
	if _, running := r.cancels[planID]; running {
		r.mu.Unlock()
		return fmt.Errorf("计划正在运行中: %s", planID)
	}
	base := r.baseCtx
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithCancel(base)
	r.cancels[planID] = cancel
	r.mu.Unlock()

	// 先同步置为运行中：Run 返回后控制台与删除校验应立即看到状态，
	// 不必等后台协程被调度
	r.store.mutate(planID, func(p *Plan) {
		p.Running = true
		p.LastError = ""
		p.CurrentStage = ""
		p.CurrentCase = ""
	})
	// 置位后再取一次定义：期间若计划被删除则中止，若被更新则以最新定义为执行快照
	// [EN] Re-read after marking running: abort if deleted, otherwise use the latest definition.
	current, ok := r.store.Get(planID)
	if !ok {
		r.mu.Lock()
		delete(r.cancels, planID)
		r.mu.Unlock()
		cancel()
		return fmt.Errorf("计划不存在: %s", planID)
	}
	plan = current

	go func() {
		defer func() {
			r.mu.Lock()
			delete(r.cancels, planID)
			r.mu.Unlock()
			cancel()
		}()
		r.execute(ctx, plan)
	}()
	return nil
}

// Execute 同步执行计划（供单测与需要阻塞等待的调用方使用）
func (r *PlanRunner) Execute(ctx context.Context, planID string) error {
	plan, ok := r.store.Get(planID)
	if !ok {
		return fmt.Errorf("计划不存在: %s", planID)
	}
	r.execute(ctx, plan)
	return nil
}

// Stop 停止正在运行的计划
func (r *PlanRunner) Stop(planID string) error {
	r.mu.Lock()
	cancel, ok := r.cancels[planID]
	r.mu.Unlock()
	if !ok {
		return fmt.Errorf("计划未在运行: %s", planID)
	}
	cancel()
	return nil
}

// execute 执行计划并按重试策略重试；最终失败累计连续失败次数，达到阈值自动暂停定时计划
//
// 被用户停止不计入连续失败；重试间隔按 Backoff 决定是否指数退避，上限 5 分钟
//
// [EN] Executes a plan with the configured retry policy and tracks consecutive failures.
func (r *PlanRunner) execute(ctx context.Context, plan *Plan) {
	retry := plan.Trigger.Retry
	attempts := 1
	if retry.MaxRetries > 0 {
		attempts += retry.MaxRetries
	}
	for attempt := 0; attempt < attempts; attempt++ {
		failed, stopped := r.executeOnce(ctx, plan)
		if !failed || stopped || ctx.Err() != nil {
			if !failed && !stopped {
				// 成功：清零连续失败与暂停原因
				r.store.mutate(plan.ID, func(p *Plan) {
					p.ConsecutiveFailures = 0
					p.PausedReason = ""
				})
			}
			return
		}
		if attempt >= attempts-1 {
			break
		}
		delay := planRetryDelay(retry, attempt)
		r.store.mutate(plan.ID, func(p *Plan) {
			p.LastError = fmt.Sprintf("第 %d 次执行失败，%s 后重试", attempt+1, delay)
		})
		r.logger.WarnKV("计划执行失败，准备重试",
			"plan_id", plan.ID, "attempt", attempt+1, "delay", delay.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
	// 最终失败：累计连续失败，定时计划达到阈值后自动暂停并写明原因
	r.store.mutate(plan.ID, func(p *Plan) {
		p.ConsecutiveFailures++
		if p.Trigger.Mode != planTriggerManual && p.ConsecutiveFailures >= planAutoPauseFailures {
			p.Enabled = false
			p.PausedReason = fmt.Sprintf("连续失败 %d 次，已自动暂停", p.ConsecutiveFailures)
		}
	})
}

// planRetryDelay 计算重试等待时长：基础间隔默认 30 秒，开启退避时逐次翻倍并封顶
func planRetryDelay(retry PlanRetry, attempt int) time.Duration {
	base := retry.RetryIntervalSeconds
	if base <= 0 {
		base = planDefaultRetryInterval
	}
	seconds := base
	if retry.Backoff {
		for i := 0; i < attempt; i++ {
			seconds *= 2
			if seconds >= planMaxRetryBackoffSecs {
				seconds = planMaxRetryBackoffSecs
				break
			}
		}
	}
	if seconds > planMaxRetryBackoffSecs {
		seconds = planMaxRetryBackoffSecs
	}
	return time.Duration(seconds) * time.Second
}

// executeOnce 按阶段顺序执行一次计划，返回是否失败与是否被停止
func (r *PlanRunner) executeOnce(ctx context.Context, plan *Plan) (bool, bool) {
	planID := plan.ID
	r.store.mutate(planID, func(p *Plan) {
		p.Running = true
		p.LastRunAt = time.Now()
		p.LastRunIDs = nil
		p.LastError = ""
		p.CurrentStage = ""
		p.CurrentCase = ""
		initStageProgress(p)
	})
	failed := false
	stopped := false
	defer func() {
		stopped = stopped || ctx.Err() != nil
		lastErr := ""
		r.store.mutate(planID, func(p *Plan) {
			p.Running = false
			p.CurrentStage = ""
			p.CurrentCase = ""
			finalizeStageProgress(p, stopped)
			applyGoalVerdict(p, failed, stopped)
			lastErr = p.LastError
		})
		notifyPlanResult(planID, plan.Name, failed, stopped, lastErr)
	}()

	r.logger.InfoKV("计划开始执行",
		"plan_id", planID, "name", plan.Name, "stages", len(plan.Stages), "mode", plan.ExecutionMode)

	if plan.ExecutionMode == planExecParallel {
		failed = r.executeParallel(ctx, plan)
		stopped = ctx.Err() != nil
		if !stopped && !failed {
			r.logger.InfoKV("计划执行完成", "plan_id", planID, "name", plan.Name)
		}
		return failed, stopped
	}

	for index, stage := range plan.Stages {
		if ctx.Err() != nil {
			return false, true
		}
		if err := r.runStage(ctx, plan, stage, index); err != nil {
			if ctx.Err() != nil {
				return false, true
			}
			failed = true
			// continue_on_error 只是不中断后续阶段，失败仍要向上传导到目标闸门、重试与连续失败统计
			// [EN] continue_on_error only keeps later stages running; the failure still propagates upward.
			var stageErr *stageFailureError
			if errors.As(err, &stageErr) {
				r.logger.WarnKV("阶段有用例失败，继续执行后续阶段",
					"plan_id", planID, "stage", stage.Name, "failed", stageErr.Failed)
				continue
			}
			r.logger.WarnKV("计划已中止", "plan_id", planID, "stage", stage.Name)
			return failed, false
		}
	}

	if ctx.Err() != nil {
		return failed, true
	}
	if !failed {
		r.logger.InfoKV("计划执行完成", "plan_id", planID, "name", plan.Name)
	}
	return failed, false
}

// executeParallel 阶段并行执行：任一阶段失败且不允许继续时取消其余阶段
//
// 返回是否出现过阶段失败，供目标闸门判定
//
// [EN] Runs stages in parallel and reports whether any stage failed.
func (r *PlanRunner) executeParallel(ctx context.Context, plan *Plan) bool {
	stageCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	failed := false
	var failMu sync.Mutex
	var wg sync.WaitGroup
	for index, stage := range plan.Stages {
		stage := stage
		stageIndex := index
		if stageCtx.Err() != nil {
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.runStage(stageCtx, plan, stage, stageIndex); err != nil && stageCtx.Err() == nil {
				failMu.Lock()
				failed = true
				failMu.Unlock()
				// continue_on_error 的阶段已跑完自身用例，不取消并行执行的兄弟阶段
				// [EN] A continue_on_error stage finished its own cases; don't cancel sibling stages.
				var stageErr *stageFailureError
				if !errors.As(err, &stageErr) {
					cancel()
				}
			}
		}()
	}
	wg.Wait()
	return failed
}

// applyGoalVerdict 按本次执行结果写入计划目标判定
//
// 未配置目标时不写任何字段；被停止的计划记为未达成，避免「中途停掉也算达标」
//
// [EN] Writes the goal verdict after execution; stopped runs are marked unmet instead of met.
func applyGoalVerdict(p *Plan, failed, stopped bool) {
	if p == nil || p.Goal == nil || len(p.Goal.Criteria) == 0 {
		return
	}
	now := time.Now()
	p.Goal.EvaluatedAt = &now
	switch {
	case stopped:
		p.Goal.Status = string(statistics.GoalStatusUnmet)
		p.Goal.Summary = "计划已停止，目标未完成"
	case failed:
		p.Goal.Status = string(statistics.GoalStatusUnmet)
		p.Goal.Summary = "计划执行未通过目标闸门"
	default:
		p.Goal.Status = string(statistics.GoalStatusMet)
		p.Goal.Summary = "全部目标达成"
	}
}

// mergePlanGoalCriteria 把计划目标并入用例达标线
//
// 目标不是独立指标，而是加在每条用例上的验收标准：用例跑完即按达标线判定，
// 失败会沿任务状态向上传导，计划层无需重复计算指标
//
// [EN] Merges plan goal criteria into the case thresholds so task verdicts propagate upward.
func mergePlanGoalCriteria(cfg *config.Config, goal *PlanGoal) {
	if cfg == nil || goal == nil || len(goal.Criteria) == 0 {
		return
	}
	if cfg.Thresholds == nil {
		cfg.Thresholds = make(map[string][]string, len(goal.Criteria))
	}
	for metric, exprs := range goal.Criteria {
		if len(exprs) == 0 {
			continue
		}
		cfg.Thresholds[metric] = append(cfg.Thresholds[metric], exprs...)
	}
}

// stageFailureError 阶段内有用例失败，但已按 continue_on_error 跑完本阶段
//
// 调用方据此把本次计划记为失败（目标闸门、重试与连续失败统计），同时继续后续阶段
//
// [EN] Marks a stage that finished with failed cases under continue_on_error: the plan run still
// counts as failed while later stages keep running.
type stageFailureError struct {
	Stage  string
	Failed int
}

func (e *stageFailureError) Error() string {
	return fmt.Sprintf("阶段 %s 有 %d 个用例失败", e.Stage, e.Failed)
}

// runStage 执行一个阶段：阶段内用例按顺序跑完，再按需等待后返回
//
// 同步写入阶段进度与失败原因，前端阶段状态条与失败卡片直接读取
//
// [EN] Runs one stage in order, updating stage progress and failure reasons as it goes.
func (r *PlanRunner) runStage(ctx context.Context, plan *Plan, stage PlanStage, stageIndex int) error {
	planID := plan.ID
	r.store.mutate(planID, func(p *Plan) {
		p.CurrentStage = stage.Name
		now := time.Now()
		updateStageProgress(p, stageIndex, func(item *PlanStageProgress) {
			item.Name = stage.Name
			item.State = StageStateRunning
			item.CaseTotal = len(stage.Cases)
			item.CaseDone = 0
			item.CaseFailed = 0
			item.CurrentCase = ""
			item.Error = ""
			item.TaskIDs = nil
			item.StartedAt = &now
			item.FinishedAt = nil
		})
	})

	failedCount := 0
	for _, caseID := range stage.Cases {
		if ctx.Err() != nil {
			r.store.mutate(planID, func(p *Plan) {
				updateStageProgress(p, stageIndex, func(item *PlanStageProgress) {
					item.State = StageStateSkipped
					item.Error = "计划已停止"
					item.CurrentCase = ""
					now := time.Now()
					item.FinishedAt = &now
				})
			})
			return ctx.Err()
		}
		r.store.mutate(planID, func(p *Plan) {
			p.CurrentCase = caseID
			updateStageProgress(p, stageIndex, func(item *PlanStageProgress) {
				item.CurrentCase = caseID
			})
		})

		taskID, err := r.runCase(ctx, plan, stage, caseID)
		if taskID != "" {
			r.store.mutate(planID, func(p *Plan) {
				p.LastRunIDs = appendPlanRunID(p.LastRunIDs, taskID)
				updateStageProgress(p, stageIndex, func(item *PlanStageProgress) {
					item.TaskIDs = append(item.TaskIDs, taskID)
				})
			})
		}
		if err != nil {
			// 并行阶段被兄弟阶段取消时不覆盖真正的失败原因
			if ctx.Err() == nil {
				failedCount++
				r.store.mutate(planID, func(p *Plan) {
					p.LastError = err.Error()
					updateStageProgress(p, stageIndex, func(item *PlanStageProgress) {
						item.CaseFailed++
						item.Error = err.Error()
						item.CurrentCase = ""
						if !stage.ContinueOnError {
							item.State = StageStateFailed
							now := time.Now()
							item.FinishedAt = &now
						}
					})
				})
			}
			r.logger.WarnKV("计划用例执行失败",
				"plan_id", planID, "stage", stage.Name, "case_id", caseID, "error", err)
			if !stage.ContinueOnError {
				return err
			}
			continue
		}
		r.store.mutate(planID, func(p *Plan) {
			updateStageProgress(p, stageIndex, func(item *PlanStageProgress) {
				item.CaseDone++
				item.CurrentCase = ""
			})
		})
	}

	r.store.mutate(planID, func(p *Plan) {
		updateStageProgress(p, stageIndex, func(item *PlanStageProgress) {
			item.CurrentCase = ""
			if item.CaseFailed > 0 {
				item.State = StageStateFailed
			} else {
				item.State = StageStateDone
			}
			now := time.Now()
			item.FinishedAt = &now
		})
	})

	// 阶段间隔只在串行模式且后面还有阶段时生效：并行模式没有先后关系，
	// 最后一个阶段结束后也不需要再等待
	// [EN] Inter-stage pause applies only to sequential plans with a following stage.
	if stage.PauseSeconds > 0 && ctx.Err() == nil &&
		plan.ExecutionMode != planExecParallel && stageIndex < len(plan.Stages)-1 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(stage.PauseSeconds) * time.Second):
		}
	}
	if failedCount > 0 {
		return &stageFailureError{Stage: stage.Name, Failed: failedCount}
	}
	return nil
}

// initStageProgress 按当前阶段清单重置进度
func initStageProgress(p *Plan) {
	if p == nil {
		return
	}
	p.StageProgress = make([]PlanStageProgress, 0, len(p.Stages))
	for index, stage := range p.Stages {
		p.StageProgress = append(p.StageProgress, PlanStageProgress{
			Index:     index,
			Name:      stage.Name,
			State:     StageStatePending,
			CaseTotal: len(stage.Cases),
		})
	}
}

// updateStageProgress 按阶段下标更新进度；缺失时补齐
func updateStageProgress(p *Plan, index int, fn func(*PlanStageProgress)) {
	if p == nil || fn == nil || index < 0 {
		return
	}
	for len(p.StageProgress) <= index {
		p.StageProgress = append(p.StageProgress, PlanStageProgress{
			Index: len(p.StageProgress),
			State: StageStatePending,
		})
	}
	fn(&p.StageProgress[index])
}

// finalizeStageProgress 计划结束时收尾：仍未结束的阶段按停止标记
func finalizeStageProgress(p *Plan, stopped bool) {
	if p == nil {
		return
	}
	now := time.Now()
	for i := range p.StageProgress {
		item := &p.StageProgress[i]
		if item.State != StageStateRunning {
			continue
		}
		item.CurrentCase = ""
		item.FinishedAt = &now
		if stopped {
			item.State = StageStateSkipped
			if item.Error == "" {
				item.Error = "计划已停止"
			}
		} else if item.CaseFailed > 0 {
			item.State = StageStateFailed
		} else {
			item.State = StageStateDone
		}
	}
}

// runCaseDefault 加载用例、应用阶段覆盖、建任务并等待结束
func (r *PlanRunner) runCaseDefault(ctx context.Context, plan *Plan, stage PlanStage, caseID string) (string, error) {
	store := r.store.Cases()
	if store == nil {
		return "", fmt.Errorf("用例库不可用")
	}
	caseName, ok := store.CaseName(caseID)
	if !ok {
		return "", fmt.Errorf("用例不存在: %s", caseID)
	}
	entry, err := store.CaseEntryPath(caseID)
	if err != nil {
		return "", err
	}
	cfg, err := config.NewLoader().WithLogger(r.logger).LoadFromFile(entry)
	if err != nil {
		return "", fmt.Errorf("用例 %s 加载失败: %w", caseName, err)
	}
	// 计划指定的环境覆盖用例默认环境：本地环境优先，其次读取全局环境配置
	if plan.Environment != "" {
		if err := config.ApplyEnvironment(cfg, plan.Environment); err != nil {
			return "", fmt.Errorf("用例 %s 套用环境 %s 失败: %w", caseName, plan.Environment, err)
		}
	}

	// 阶段覆盖：请求数优先，其次时长；两者都没填就沿用用例自身配置
	// 覆盖时长/请求数时同步处理 advanced.stages，避免执行器按用例阶梯时长重新折算
	// [EN] Apply stage overrides; duration/requests also adjust advanced.stages so the
	// executor does not recompute the case's original staged duration.
	config.ApplyStageOverride(cfg, stage.Concurrency, stage.DurationSeconds, stage.Requests)
	// 计划目标并入用例达标线：用例层判定、计划层汇总
	mergePlanGoalCriteria(cfg, plan.Goal)

	if r.runtime == nil {
		return "", fmt.Errorf("调度器不可用")
	}
	task, err := r.runtime.BuildTask(cfg)
	if err != nil {
		return "", err
	}
	if task.Metadata == nil {
		task.Metadata = map[string]string{}
	}
	task.Metadata["case_id"] = caseID
	task.Metadata["case_name"] = caseName
	task.Metadata["plan_id"] = plan.ID
	task.Metadata["plan_name"] = plan.Name
	task.Metadata["plan_stage"] = stage.Name

	if err := r.runtime.SubmitTask(task); err != nil {
		return "", fmt.Errorf("创建任务失败: %w", err)
	}
	r.runtime.ObserveRun(task)
	store.MarkCaseRun(caseID, task.Id)

	if err := r.runtime.StartTask(task.Id, plan.SlaveIDs, plan.SlaveRegion); err != nil {
		// 启动失败的任务留在队列里只会变成永远待执行的僵尸，直接取消
		_ = r.runtime.CancelTask(task.Id)
		return task.Id, fmt.Errorf("启动任务失败: %w", err)
	}
	r.logger.InfoKV("计划用例已启动",
		"plan_id", plan.ID, "stage", stage.Name, "case_id", caseID, "task_id", task.Id)

	return task.Id, r.waitTask(ctx, task.Id)
}

// planVerdictWait 任务完成后等终态报告判定达标线的最长时间（报告在完成后约 8 秒生成）
const planVerdictWait = 40 * time.Second

// waitTask 轮询任务直到终态；计划被停止时顺带停掉在跑的任务
func (r *PlanRunner) waitTask(ctx context.Context, taskID string) error {
	ticker := time.NewTicker(planPollInterval)
	defer ticker.Stop()
	// 执行完成后还要等终态报告：达标线由 Master 汇总后判定，不达标会把任务改判失败
	var completedAt time.Time
	for {
		select {
		case <-ctx.Done():
			if err := r.runtime.StopTask(taskID); err != nil {
				r.logger.WarnKV("停止计划内任务失败", "task_id", taskID, "error", err)
			}
			return fmt.Errorf("计划已停止")
		case <-ticker.C:
			task, ok := r.runtime.GetTask(taskID)
			if !ok || task == nil {
				return fmt.Errorf("任务状态丢失: %s", taskID)
			}
			switch task.State {
			case proto.TaskState_TASK_STATE_COMPLETED:
				if completedAt.IsZero() {
					completedAt = time.Now()
				}
				// 没有运行记录（未启用记录）就没有终态报告可等
				if rec, ok := r.runtime.GetRun(taskID); !ok || rec.GetGeneratedAt() != nil || time.Since(completedAt) > planVerdictWait {
					return nil
				}
			case proto.TaskState_TASK_STATE_FAILED:
				if reason := task.Metadata["failure_reason"]; reason != "" {
					return fmt.Errorf("任务执行失败: %s（%s）", taskID, reason)
				}
				return fmt.Errorf("任务执行失败: %s", taskID)
			case proto.TaskState_TASK_STATE_STOPPED:
				return fmt.Errorf("任务已停止: %s", taskID)
			}
		}
	}
}

// appendPlanRunID 追加任务 ID 并保留最近 planMaxRunIDs 条
func appendPlanRunID(ids []string, taskID string) []string {
	ids = append(ids, taskID)
	if len(ids) > planMaxRunIDs {
		ids = ids[len(ids)-planMaxRunIDs:]
	}
	return ids
}

// normalizePlanGoal 校验并归一计划目标
//
// 表达式在保存阶段就按达标线语法校验，写错的阈值不会等到跑完才判红；
// 空标准整体视为未配置目标，避免留下一个永远 skipped 的空壳
//
// [EN] Validates plan goal criteria with the threshold dialect at save time; empty criteria clear the goal.
func normalizePlanGoal(p *Plan) error {
	if p == nil || p.Goal == nil {
		return nil
	}
	goal := p.Goal
	goal.Description = strings.TrimSpace(goal.Description)
	cleaned := make(map[string][]string, len(goal.Criteria))
	for metric, exprs := range goal.Criteria {
		metric = strings.TrimSpace(metric)
		if metric == "" {
			continue
		}
		for _, expr := range exprs {
			expr = strings.TrimSpace(expr)
			if expr == "" {
				continue
			}
			if err := statistics.ValidateThresholdCondition(metric, expr); err != nil {
				return fmt.Errorf("计划目标校验失败: %w", err)
			}
			cleaned[metric] = append(cleaned[metric], expr)
		}
	}
	if len(cleaned) == 0 {
		p.Goal = nil
		return nil
	}
	goal.Criteria = cleaned
	return nil
}

// normalizePlanCases 去重并去掉空白的用例 ID
func normalizePlanCases(cases []string) []string {
	if len(cases) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(cases))
	out := make([]string, 0, len(cases))
	for _, id := range cases {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// notifyPlanResult 计划执行结束后写入通知中心：成功 / 停止 / 失败带失败原因
//
// [EN] Publishes a plan terminal notification with failure reason when applicable.
func notifyPlanResult(planID, name string, failed, stopped bool, lastErr string) {
	level, title, message := notify.LevelSuccess, "计划执行完成", name
	switch {
	case stopped:
		level, title, message = notify.LevelWarn, "计划已停止", name
	case failed:
		level, title = notify.LevelError, "计划执行失败"
		message = name
		if lastErr != "" {
			message += "：" + lastErr
		}
	}
	notify.Default().Publish(notify.Notification{
		Level:   level,
		Source:  "plan",
		Title:   title,
		Message: message,
		Link:    "/plans/" + planID,
	})
}
