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
	"github.com/kamalyes/go-stress/internal/model"
	repo "github.com/kamalyes/go-stress/internal/repository"
)

// 计划领域类型统一落在 model，领域与仓储共用同一表示
//
// [EN] Plan domain types live in model so domain and repository share one representation.
type (
	// PlanStage 计划中的一个阶段 | [EN] one plan stage
	PlanStage = model.PlanStage
	// PlanTrigger 计划触发方式 | [EN] plan trigger mode
	PlanTrigger = model.PlanTrigger
	// Plan 压测计划 | [EN] load-test plan
	Plan = model.Plan
	// RunBrief 计划历史任务摘要 | [EN] recent run summary
	RunBrief = model.RunBrief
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

// Update 更新计划定义；运行状态字段不接受外部写入
func (s *PlanStore) Update(id string, in *Plan) (*Plan, error) {
	cur, ok := s.Get(id)
	if !ok {
		return nil, fmt.Errorf("计划不存在: %s", id)
	}
	if in == nil {
		return nil, fmt.Errorf("计划不能为空")
	}
	cur.Name = in.Name
	cur.Description = in.Description
	cur.FolderID = in.FolderID
	cur.Enabled = in.Enabled
	cur.Environment = in.Environment
	cur.ExecutionMode = in.ExecutionMode
	cur.SlaveIDs = in.SlaveIDs
	cur.SlaveRegion = in.SlaveRegion
	cur.Stages = in.Stages
	cur.Trigger = in.Trigger
	cur.UpdatedAt = time.Now()
	if err := s.normalize(cur); err != nil {
		return nil, err
	}
	if err := s.save(cur); err != nil {
		return nil, err
	}
	out := cur.Clone()
	out.NextRunAt = nextRunAt(out)
	return out, nil
}

// Delete 删除计划；运行中的计划必须先停止
func (s *PlanStore) Delete(id string) error {
	cur, ok := s.Get(id)
	if !ok {
		return fmt.Errorf("计划不存在: %s", id)
	}
	if cur.Running {
		return fmt.Errorf("计划正在运行，请先停止: %s", id)
	}
	if err := s.repo.Remove(id); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.plans, id)
	s.mu.Unlock()
	return nil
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
	case planTriggerInterval:
		if p.Trigger.IntervalSeconds < planMinIntervalSecs {
			return fmt.Errorf("定时触发的间隔不能小于 %d 秒", planMinIntervalSecs)
		}
		p.Trigger.Mode = planTriggerInterval
		p.Trigger.Cron = ""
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
	default:
		return fmt.Errorf("不支持的触发方式: %s", p.Trigger.Mode)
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
	default:
		return time.Time{}
	}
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

// execute 按阶段顺序执行计划
func (r *PlanRunner) execute(ctx context.Context, plan *Plan) {
	planID := plan.ID
	r.store.mutate(planID, func(p *Plan) {
		p.Running = true
		p.LastRunAt = time.Now()
		p.LastRunIDs = nil
		p.LastError = ""
		p.CurrentStage = ""
		p.CurrentCase = ""
	})
	defer r.store.mutate(planID, func(p *Plan) {
		p.Running = false
		p.CurrentStage = ""
		p.CurrentCase = ""
	})

	r.logger.InfoKV("计划开始执行",
		"plan_id", planID, "name", plan.Name, "stages", len(plan.Stages), "mode", plan.ExecutionMode)

	if plan.ExecutionMode == planExecParallel {
		r.executeParallel(ctx, plan)
		if ctx.Err() == nil {
			r.logger.InfoKV("计划执行完成", "plan_id", planID, "name", plan.Name)
		}
		return
	}

	for _, stage := range plan.Stages {
		if ctx.Err() != nil {
			return
		}
		if err := r.runStage(ctx, plan, stage); err != nil {
			if ctx.Err() == nil {
				r.logger.WarnKV("计划已中止", "plan_id", planID, "stage", stage.Name)
			}
			return
		}
	}

	if ctx.Err() != nil {
		return
	}
	r.logger.InfoKV("计划执行完成", "plan_id", planID, "name", plan.Name)
}

// executeParallel 阶段并行执行：任一阶段失败且不允许继续时取消其余阶段
func (r *PlanRunner) executeParallel(ctx context.Context, plan *Plan) {
	stageCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var wg sync.WaitGroup
	for _, stage := range plan.Stages {
		stage := stage
		if stageCtx.Err() != nil {
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.runStage(stageCtx, plan, stage); err != nil && stageCtx.Err() == nil {
				cancel()
			}
		}()
	}
	wg.Wait()
}

// runStage 执行一个阶段：阶段内用例按顺序跑完，再按需等待后返回
func (r *PlanRunner) runStage(ctx context.Context, plan *Plan, stage PlanStage) error {
	planID := plan.ID
	r.store.mutate(planID, func(p *Plan) { p.CurrentStage = stage.Name })

	for _, caseID := range stage.Cases {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r.store.mutate(planID, func(p *Plan) { p.CurrentCase = caseID })

		taskID, err := r.runCase(ctx, plan, stage, caseID)
		if taskID != "" {
			r.store.mutate(planID, func(p *Plan) {
				p.LastRunIDs = appendPlanRunID(p.LastRunIDs, taskID)
			})
		}
		if err != nil {
			// 并行阶段被兄弟阶段取消时不覆盖真正的失败原因
			if ctx.Err() == nil {
				r.store.mutate(planID, func(p *Plan) { p.LastError = err.Error() })
			}
			r.logger.WarnKV("计划用例执行失败",
				"plan_id", planID, "stage", stage.Name, "case_id", caseID, "error", err)
			if !stage.ContinueOnError {
				return err
			}
			continue
		}
	}

	if stage.PauseSeconds > 0 && ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(stage.PauseSeconds) * time.Second):
		}
	}
	return nil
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
	if stage.Concurrency > 0 {
		cfg.Concurrency = stage.Concurrency
	}
	if stage.Requests > 0 {
		cfg.Requests = stage.Requests
		cfg.Duration = 0
	} else if stage.DurationSeconds > 0 {
		cfg.Duration = time.Duration(stage.DurationSeconds) * time.Second
		cfg.Requests = 0
	}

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

// waitTask 轮询任务直到终态；计划被停止时顺带停掉在跑的任务
func (r *PlanRunner) waitTask(ctx context.Context, taskID string) error {
	ticker := time.NewTicker(planPollInterval)
	defer ticker.Stop()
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
				return nil
			case proto.TaskState_TASK_STATE_FAILED:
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
