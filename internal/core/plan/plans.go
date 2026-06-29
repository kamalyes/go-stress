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
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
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
	// 持锁克隆：运行器 mutate 会原地修改内存计划
	s.mu.RLock()
	p, ok := s.plans[id]
	var cp *Plan
	if ok {
		cp = p.Clone()
	}
	s.mu.RUnlock()
	if !ok {
		return nil, false
	}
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
