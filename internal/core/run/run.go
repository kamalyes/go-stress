/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\distributed\master\runs.go
 * @Description: Run 记录与终态报告产物
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package run

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/constants"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	protoc "google.golang.org/protobuf/proto"
)

// RunManifest 写入产物目录的运行清单
//
// 报告要能回答「这是哪份配置、哪个版本、在哪几台机器上跑出来的」，
// 否则两次结果对不上时只能靠猜
type RunManifest struct {
	RunID         string                 `json:"run_id"`
	SpecHash      string                 `json:"spec_hash"`
	BinaryVersion string                 `json:"binary_version"`
	Protocol      string                 `json:"protocol"`
	Target        string                 `json:"target"`
	Concurrency   int                    `json:"concurrency"`
	Slaves        []string               `json:"slaves"`
	State         proto.TaskState        `json:"state"`
	StartedAt     time.Time              `json:"started_at"`
	CompletedAt   time.Time              `json:"completed_at"`
	GeneratedAt   time.Time              `json:"generated_at"`
	Goal          *statistics.GoalResult `json:"goal,omitempty"`
	CaseID        string                 `json:"case_id,omitempty"` // 来源用例：未配置数据库时据此恢复用例执行历史
	CaseName      string                 `json:"case_name,omitempty"`
}

// runRepository 运行记录的持久化出口
//
// 控制台默认落在 PostgreSQL，未配置数据库时由报告产物目录重建（没有产物目录时只保留内存），
// 报告产物目录两者一致，始终留在磁盘上
type runRepository interface {
	// load 载入全部记录
	load() ([]*proto.RunRecord, error)
	// save 覆盖写入一条记录
	save(rec *proto.RunRecord) error
	// remove 删除一批记录
	remove(ids []string) error
	// location 存储位置，展示在控制台
	location() string
}

// RunStore 管理 Run 记录与产物目录
type RunStore struct {
	baseDir   string
	retention time.Duration
	repo      runRepository

	mu      sync.RWMutex
	records map[string]*proto.RunRecord
	// finalizing 正在延迟生成报告的 taskID 集合
	//
	// 「任务完成」与「任务被停止」两条路径都会触发终态报告生成，
	// 二者并发时会给同一个任务起两个 8s 的延迟协程，重复写同一份产物
	finalizing sync.Map

	// factSink 入仓钩子：任务终态时把结果写进维度事实层（未接数据库时为 nil）
	factSink func(task *proto.Task, stats *proto.AggregatedStats, rec *proto.RunRecord)

	// masterConfig 当前 Master 运行配置，用于写入交付报告的 Master 配置信息
	masterConfig *MasterRuntimeConfig

	// histogramSource 按任务取全部节点合并后的累计延迟直方图（未注入时不画分布、不算 Apdex）
	histogramSource func(taskID string) []uint64
	// apdexSource 按任务取各节点累加的 Apdex 精确计数；返回 nil 时由直方图估算
	apdexSource func(taskID string) *statistics.ApdexCounts
	// verdictSink 汇总后的达标线未通过时，把已完成的任务改判失败；返回改判后的任务
	verdictSink func(taskID, reason string) (*proto.Task, bool)
	// phaseSource 按任务取各节点累加的 HTTP 分阶段耗时；未注入或返回 nil 时报告不画这一块
	phaseSource func(taskID string) *statistics.PhaseSums
	// pacingSource 按任务取各节点累加的发压记账；未定速时返回 nil
	pacingSource func(taskID string) *statistics.PacingSums
	// rendezvousSource 按任务取各节点累加的集合点记账；没配集合点时返回 nil
	rendezvousSource func(taskID string) []statistics.RendezvousSums
	cacheSource      func(taskID string) []statistics.CacheSums
	// txnSource 按任务取各节点累加的业务事务
	txnSource func(taskID string) *statistics.TxnSums
	// slowSource 按任务取全部节点里最慢的若干条请求
	slowSource func(taskID string) []statistics.SlowSample
	// generatorSource 按任务取各节点累加的压测机资源采样
	generatorSource func(taskID string) *statistics.GeneratorSums
	// seriesSource 按任务取秒级时序（未注入时终态报告不带趋势数据）
	seriesSource func(taskID string) *proto.TimeSeriesData

	// aborts 被阈值熔断的任务：判定时记下原因，终态报告生成时写入
	aborts sync.Map // taskID -> *statistics.AbortInfo
	// breaks 运行中到达破坏点的任务：判定时记下结论，终态报告生成时写入
	breaks sync.Map // taskID -> *statistics.BreakpointResult
	// abortCfgs 运行中任务解析后的配置缓存：熔断与破坏点每秒判定一次，不必每次反序列化
	abortCfgs sync.Map // taskID -> *config.Config（两者都未开启时存 nil）

	logger logger.ILogger
}

// MasterRuntimeConfig 报告展示所需的 Master 配置快照
//
// 由上层从完整配置转换传入，避免 core 层反向依赖 distributed
type MasterRuntimeConfig struct {
	HTTPPort          int
	GRPCPort          int
	WorkersPerSlave   int
	MinSlaveCount     int
	WorkerID          int
	HeartbeatInterval time.Duration
	HeartbeatTimeout  time.Duration
	MaxFailures       int
}

// SetMasterConfig 记录 Master 配置，供终态报告展示
func (s *RunStore) SetMasterConfig(cfg *MasterRuntimeConfig) {
	s.mu.Lock()
	s.masterConfig = cfg
	s.mu.Unlock()
}

// getMasterConfig 读取 Master 配置快照
func (s *RunStore) getMasterConfig() *MasterRuntimeConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.masterConfig
}

// NewRunStore 创建 Run 存储（未配置数据库时用）
//
// 记录从报告产物目录重建，重启后历史仍在；baseDir 为空时不落盘，只保留内存记录（单机调试或只读容器场景）
func NewRunStore(baseDir string, retention time.Duration, log logger.ILogger) *RunStore {
	if baseDir == "" {
		return newRunStore(baseDir, retention, &memoryRunRepo{}, log)
	}
	return newRunStore(baseDir, retention, &artifactRunRepo{baseDir: baseDir}, log)
}

// newRunStore 由具体存储实现构造 Run 存储
func newRunStore(baseDir string, retention time.Duration, repo runRepository, log logger.ILogger) *RunStore {
	if retention <= 0 {
		retention = 7 * 24 * time.Hour
	}
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	if repo == nil {
		repo = &memoryRunRepo{}
	}
	store := &RunStore{
		baseDir:   baseDir,
		retention: retention,
		repo:      repo,
		records:   make(map[string]*proto.RunRecord),
		logger:    log,
	}
	// 历史运行记录启动即载入：压完一轮重启就查不到结果，是控制台最难受的体验
	records, err := repo.load()
	if err != nil {
		log.WarnKV("载入运行记录失败", "location", repo.location(), "error", err)
	}
	for _, rec := range records {
		if rec == nil || rec.TaskId == "" {
			continue
		}
		store.records[rec.TaskId] = rec
	}
	log.InfoKV("运行记录已载入", "location", repo.location(), "count", len(store.records))
	return store
}

// Location 运行记录的存储位置
func (s *RunStore) Location() string { return s.repo.location() }

// SetFactSink 注入入仓钩子：接上数据库后，终态结果会落进 dw 层
func (s *RunStore) SetFactSink(fn func(task *proto.Task, stats *proto.AggregatedStats, rec *proto.RunRecord)) {
	s.factSink = fn
}

// SetHistogramSource 注入累计延迟直方图来源：终态报告据此绘制延迟分布并计算 Apdex
func (s *RunStore) SetHistogramSource(fn func(taskID string) []uint64) {
	s.histogramSource = fn
}

// SetVerdictSink 注入达标线改判出口
func (s *RunStore) SetVerdictSink(fn func(taskID, reason string) (*proto.Task, bool)) {
	s.verdictSink = fn
}

// SetSlowSource 注入最慢请求样本来源
func (s *RunStore) SetSlowSource(fn func(taskID string) []statistics.SlowSample) {
	s.slowSource = fn
}

// SetTxnSource 注入业务事务来源
func (s *RunStore) SetTxnSource(fn func(taskID string) *statistics.TxnSums) {
	s.txnSource = fn
}

// SetGeneratorSource 注入压测机资源采样来源
func (s *RunStore) SetGeneratorSource(fn func(taskID string) *statistics.GeneratorSums) {
	s.generatorSource = fn
}

// SetPacingSource 注入发压记账来源
func (s *RunStore) SetPacingSource(fn func(taskID string) *statistics.PacingSums) {
	s.pacingSource = fn
}

// SetCacheSource 注入 HTTP 缓存记账来源
func (s *RunStore) SetCacheSource(fn func(taskID string) []statistics.CacheSums) {
	s.cacheSource = fn
}

// SetRendezvousSource 注入集合点记账来源
func (s *RunStore) SetRendezvousSource(fn func(taskID string) []statistics.RendezvousSums) {
	s.rendezvousSource = fn
}

// SetPhaseSource 注入 HTTP 分阶段耗时来源
func (s *RunStore) SetPhaseSource(fn func(taskID string) *statistics.PhaseSums) {
	s.phaseSource = fn
}

// SetApdexSource 注入 Apdex 精确计数来源
func (s *RunStore) SetApdexSource(fn func(taskID string) *statistics.ApdexCounts) {
	s.apdexSource = fn
}

// SetSeriesSource 注入秒级时序来源：终态报告据此绘制趋势图
//
// 不注入时报告页的趋势图只能退化为「最近请求耗时」
func (s *RunStore) SetSeriesSource(fn func(taskID string) *proto.TimeSeriesData) {
	s.seriesSource = fn
}

// persist 落库一条记录；失败只告警，压测流程不能因为一次写库失败中断
func (s *RunStore) persist(rec *proto.RunRecord) {
	if rec == nil || rec.TaskId == "" {
		return
	}
	if err := s.repo.save(rec); err != nil {
		s.logger.WarnKV("保存运行记录失败", "task_id", rec.TaskId, "error", err)
	}
}

// memoryRunRepo 不落库的实现：未配置数据库时使用
type memoryRunRepo struct{}

func (r *memoryRunRepo) load() ([]*proto.RunRecord, error) { return nil, nil }
func (r *memoryRunRepo) save(*proto.RunRecord) error       { return nil }
func (r *memoryRunRepo) remove([]string) error             { return nil }
func (r *memoryRunRepo) location() string                  { return "memory" }

// Observe 记录任务状态变化，任务不存在时建档
func (s *RunStore) Observe(task *proto.Task) *proto.RunRecord {
	if task == nil {
		return nil
	}

	s.mu.Lock()
	rec, ok := s.records[task.Id]
	if !ok {
		rec = &proto.RunRecord{
			TaskId:    task.Id,
			CreatedAt: task.CreatedAt,
			SpecHash:  specHash(task.ConfigData),
		}
		s.records[task.Id] = rec
	}

	rec.State = task.State
	rec.Protocol = task.Protocol
	rec.Target = task.Target
	rec.Concurrency = task.TotalWorkers
	rec.CreatedAt = tsOf(earliest(TimeOf(rec.CreatedAt), TimeOf(task.CreatedAt)))
	rec.StartedAt = tsOf(earliest(TimeOf(rec.StartedAt), TimeOf(task.StartedAt)))
	if task.CompletedAt != nil {
		rec.CompletedAt = task.CompletedAt
	}
	if len(task.AssignedSlaves) > 0 {
		rec.Slaves = append([]string(nil), task.AssignedSlaves...)
	}
	// 用例归属：任务由用例发起时元数据里带着 case_id，写入记录后可按用例查历史
	if id := task.Metadata["case_id"]; id != "" {
		rec.CaseId = id
	}
	if name := task.Metadata["case_name"]; name != "" {
		rec.CaseName = name
	}
	cp := protoc.Clone(rec).(*proto.RunRecord)
	s.mu.Unlock()

	s.persist(cp)
	return cp
}

// FinalizeDelay 任务结束后等待最后一个统计窗口到齐的时长
//
// Slave 默认 5s 上报一个窗口，结束后立刻生成会漏掉最后一秒；等一个周期
// 再生成，产物才是完整的用户此时打开报告页也会走 EnsureFinalized 重新生成
const FinalizeDelay = 8 * time.Second

// FinalizeAsync 延迟生成终态报告，失败只记日志不阻塞调用方
func (s *RunStore) FinalizeAsync(taskID string, getTask func(string) (*proto.Task, bool),
	getStats func(string) (*proto.AggregatedStats, bool)) {
	// 同一任务只排一次：完成通知与停止操作可能几乎同时到达，
	// 两个协程会在同一个目录上重复生成报告
	if _, loaded := s.finalizing.LoadOrStore(taskID, struct{}{}); loaded {
		s.logger.DebugKV("终态报告已在排队，跳过重复调度", "task_id", taskID)
		return
	}

	go func() {
		defer s.finalizing.Delete(taskID)
		time.Sleep(FinalizeDelay)

		task, ok := getTask(taskID)
		if !ok || task == nil {
			return
		}
		s.Observe(task)

		stats, ok := getStats(taskID)
		if !ok || stats == nil || stats.TotalRequests == 0 {
			s.logger.WarnKV("无统计数据，跳过报告生成", "task_id", taskID)
			return
		}
		if _, err := s.Finalize(task, stats); err != nil {
			s.logger.WarnKV("生成终态报告失败", "task_id", taskID, "error", err)
			return
		}
		s.logger.InfoKV("终态报告已生成", "task_id", taskID, "url", "/runs/"+taskID+"/"+statistics.ArtifactHTML)
	}()
}

// FinalizeThrottle 重复生成报告的最小间隔
//
// 报告页可能被多次打开，每次都重算并重写文件既浪费也会与后到的统计竞争；
// 5 秒内的重复请求直接复用上一次产物
const FinalizeThrottle = 5 * time.Second

// EnsureFinalized 在节流窗口外才重新生成，窗口内直接返回已有产物
func (s *RunStore) EnsureFinalized(task *proto.Task, stats *proto.AggregatedStats) (*proto.RunRecord, error) {
	if task == nil {
		return nil, fmt.Errorf("任务为空")
	}
	if rec, ok := s.Get(task.Id); ok && rec.GeneratedAt != nil &&
		time.Since(TimeOf(rec.GeneratedAt)) < FinalizeThrottle {
		return rec, nil
	}
	return s.Finalize(task, stats)
}

// Finalize 生成终态报告产物
//
// 可重复调用：任务结束时自动生成一次，之后打开报告链接时若发现数据更完整
// （例如最后一个 Slave 的窗口晚到），会再生成一次覆盖旧产物
func (s *RunStore) Finalize(task *proto.Task, stats *proto.AggregatedStats) (*proto.RunRecord, error) {
	rec := s.Observe(task)
	if rec == nil {
		return nil, fmt.Errorf("任务为空")
	}
	// 熔断配置缓存只在运行期有用，无论报告是否生成成功都清掉
	defer s.abortCfgs.Delete(task.Id)
	if stats == nil || stats.TotalRequests == 0 {
		return rec, fmt.Errorf("暂无统计数据，无法生成报告")
	}

	report := buildReportFromStats(stats, task)
	if s.seriesSource != nil {
		report.Timeseries = timeSeriesFromProto(s.seriesSource(task.Id))
	}
	report.Knee = statistics.DetectKnee(report.Timeseries)
	report.Capacity = statistics.DetectCapacity(report.Timeseries)
	report.Drift = statistics.DetectDrift(report.Timeseries)
	report.ErrorTimeline = statistics.BuildErrorTimeline(report.Timeseries, report.ErrorGroups)
	if s.slowSource != nil {
		report.SetSlowSamples(s.slowSource(task.Id))
	}
	report.Net = statistics.NetFromSeries(report.Timeseries, report.TotalRequests, report.QPS)
	if s.txnSource != nil {
		if sums := s.txnSource(task.Id); sums != nil {
			report.Transactions = sums.Result(statistics.LoadSeconds(report.TotalRequests, report.QPS))
		}
	}
	applyMasterConfig(report, s.getMasterConfig())
	cfg := taskConfigOf(task)
	s.applyDistribution(report, task.Id, cfg)
	if cfg != nil && cfg.Monitor != nil {
		// 关联被测服务指标：放在达标线判定之前，报告页与交付文档都带上
		mctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		report.TargetMetrics = statistics.CollectTargetMetrics(mctx, cfg.Monitor.Source(), report)
		cancel()
	}
	if cfg != nil {
		report.Thresholds = statistics.EvaluateThresholds(cfg.Thresholds, report)
	}
	report.Goal = statistics.BuildGoalResult(report.Thresholds)
	// 达标线只有 Master 看得到全量数据：执行正常结束但汇总不达标，任务改判失败
	if failed := statistics.FailedThresholds(report.Thresholds); len(failed) > 0 &&
		task.State == proto.TaskState_TASK_STATE_COMPLETED && s.verdictSink != nil {
		reason := "达标线未通过：" + statistics.ThresholdFailureDetail(failed)
		if updated, ok := s.verdictSink(task.Id, reason); ok {
			task = updated
			rec = s.Observe(task)
		}
	}
	if info, ok := s.aborts.LoadAndDelete(task.Id); ok {
		report.Aborted = info.(*statistics.AbortInfo)
	}
	if cfg.BreakpointActive() {
		var live *statistics.BreakpointResult
		if v, ok := s.breaks.LoadAndDelete(task.Id); ok {
			live = v.(*statistics.BreakpointResult)
		}
		report.SetBreakpoint(cfg.Breakpoint.Spec(), live)
	}
	report.Scenarios = statistics.BuildScenarioResults(cfg.ScenarioSpecs(), report.APIStats, report.TotalTime.Seconds())
	// 被熔断、按破坏点停下的运行只跑了一部分，不拿去和完整运行比
	if report.Aborted == nil && (report.Breakpoint == nil || !report.Breakpoint.Stopped) {
		report.RunTrend = statistics.BuildRunTrend(s.trendHistory(rec), model.RunTrendPointOf(rec, summarize(report)))
	}

	// 产物目录按 taskID 划分：同一个 run 的所有文件都在一处，便于整体打包/清理
	dir := s.Dir(task.Id)
	if err := statistics.ExportStaticReport(report, dir); err != nil {
		return rec, err
	}
	// 交付级报告（Markdown + docx）随产物一起落盘：运行详情页可直接下载
	if _, _, err := statistics.ExportDeliverable(report, dir, statistics.DeliverableOptions{}); err != nil {
		s.logger.WarnKV("生成交付级报告失败", "task_id", task.Id, "error", err)
	}

	if len(report.Thresholds) > 0 {
		if err := statistics.WriteJUnit(filepath.Join(dir, statistics.ArtifactJUnit), report.Thresholds); err != nil {
			s.logger.WarnKV("写入 JUnit 失败", "task_id", task.Id, "error", err)
		}
	}

	now := time.Now()
	manifest := &RunManifest{
		RunID:         task.Id,
		SpecHash:      rec.SpecHash,
		BinaryVersion: constants.BuildVersion(),
		Protocol:      task.Protocol,
		Target:        task.Target,
		Concurrency:   int(task.TotalWorkers),
		Slaves:        rec.Slaves,
		State:         task.State,
		StartedAt:     firstNonZero(TimeOf(task.StartedAt), TimeOf(stats.TimeRange.GetStart())),
		CompletedAt:   firstNonZero(TimeOf(task.CompletedAt), TimeOf(stats.TimeRange.GetEnd())),
		GeneratedAt:   now,
		Goal:          report.Goal,
		CaseID:        rec.CaseId,
		CaseName:      rec.CaseName,
	}
	if data, err := json.MarshalIndent(manifest, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(dir, statistics.ArtifactManif), data, 0o644); err != nil {
			s.logger.WarnKV("写入 manifest 失败", "task_id", task.Id, "error", err)
		}
	}

	s.mu.Lock()
	// Observe 返回的是副本，终态字段必须写回存储中的记录，否则运行列表拿不到 report_url
	stored := s.records[task.Id]
	if stored == nil {
		stored = rec
		s.records[task.Id] = stored
	}
	stored.GeneratedAt = tsOf(now)
	stored.ArtifactDir = dir
	stored.ReportUrl = "/runs/" + task.Id + "/" + statistics.ArtifactHTML
	stored.Summary = summarize(report)
	if task.StartedAt != nil {
		stored.StartedAt = task.StartedAt
	}
	if task.CompletedAt != nil {
		stored.CompletedAt = task.CompletedAt
	}
	cp := protoc.Clone(stored).(*proto.RunRecord)
	s.mu.Unlock()

	s.persist(cp)
	// 入仓在落记录之后：明细先可见，报表随后补齐
	if s.factSink != nil {
		s.factSink(task, stats, cp)
	}
	return cp, nil
}

// Get 查询单个 Run
func (s *RunStore) Get(taskID string) (*proto.RunRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.records[taskID]
	if !ok {
		return nil, false
	}
	return protoc.Clone(rec).(*proto.RunRecord), true
}

// List 返回全部 Run，按开始时间倒序
func (s *RunStore) List() []*proto.RunRecord {
	s.mu.RLock()
	out := make([]*proto.RunRecord, 0, len(s.records))
	for _, rec := range s.records {
		out = append(out, protoc.Clone(rec).(*proto.RunRecord))
	}
	s.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		return firstNonZero(TimeOf(out[i].StartedAt), TimeOf(out[i].CreatedAt)).After(
			firstNonZero(TimeOf(out[j].StartedAt), TimeOf(out[j].CreatedAt)))
	})
	return out
}

// Dir 返回某轮压测的产物目录
func (s *RunStore) Dir(taskID string) string {
	if s.baseDir == "" {
		return ""
	}
	return filepath.Join(s.baseDir, taskID)
}

// BaseDir 返回产物根目录
func (s *RunStore) BaseDir() string { return s.baseDir }

// Cleanup 删除超过保留期的记录与目录
func (s *RunStore) Cleanup() {
	if s.retention <= 0 {
		return
	}
	deadline := time.Now().Add(-s.retention)

	s.mu.Lock()
	stale := make([]string, 0)
	for id, rec := range s.records {
		if firstNonZero(TimeOf(rec.CompletedAt), TimeOf(rec.CreatedAt)).Before(deadline) {
			stale = append(stale, id)
			delete(s.records, id)
		}
	}
	s.mu.Unlock()

	for _, id := range stale {
		if dir := s.Dir(id); dir != "" {
			if err := os.RemoveAll(dir); err != nil {
				s.logger.WarnKV("清理报告产物失败", "task_id", id, "error", err)
			}
		}
	}
	if err := s.repo.remove(stale); err != nil {
		s.logger.WarnKV("清理运行记录失败", "error", err)
	}
	if len(stale) > 0 {
		s.logger.InfoKV("已清理过期报告产物", "count", len(stale), "retention", s.retention)
	}
}

// buildReportFromStats 把分布式聚合结果转换为统一报告结构
//
// 转换而不是另建一套：报告前端只认 statistics.Report，分布式与单机共用同一份
// 模板，指标口径才不会各说各话
func buildReportFromStats(stats *proto.AggregatedStats, task *proto.Task) *statistics.Report {
	start := firstNonZero(TimeOf(task.StartedAt), TimeOf(stats.TimeRange.GetStart()))
	end := firstNonZero(TimeOf(task.CompletedAt), TimeOf(stats.TimeRange.GetEnd()))
	if end.IsZero() {
		end = TimeOf(stats.TimeRange.GetEnd())
	}
	total := end.Sub(start)
	if total < 0 {
		total = 0
	}

	statusCodes := make(map[int]uint64, len(stats.StatusCodes))
	for code, count := range stats.StatusCodes {
		statusCodes[int(code)] = uint64(count)
	}
	errs := make(map[string]uint64, len(stats.ErrorTypes))
	for msg, count := range stats.ErrorTypes {
		errs[msg] = uint64(count)
	}

	report := &statistics.Report{
		RunID:           task.Id,
		TotalRequests:   uint64(max(stats.TotalRequests, 0)),
		SuccessRequests: uint64(max(stats.SuccessRequests, 0)),
		FailedRequests:  uint64(max(stats.FailedRequests, 0)),
		SuccessRate:     stats.SuccessRate,
		TotalTime:       total,
		MinLatency:      msToDuration(stats.MinLatency),
		MaxLatency:      msToDuration(stats.MaxLatency),
		AvgLatency:      msToDuration(stats.AvgLatency),
		P50Latency:      msToDuration(stats.P50Latency),
		P90Latency:      msToDuration(stats.P90Latency),
		P95Latency:      msToDuration(stats.P95Latency),
		P99Latency:      msToDuration(stats.P99Latency),
		QPS:             stats.TotalQps,
		Errors:          errs,
		ErrorGroups:     statistics.BuildErrorGroups(errs),
		StatusCodes:     statusCodes,
		IsCompleted:     task.State == proto.TaskState_TASK_STATE_COMPLETED,
		Elapsed:         int64(total.Seconds()),
		RunMode:         types.RunModeMaster,
		Protocol:        task.Protocol,
		Concurrency:     uint64(max(int(task.TotalWorkers), 0)),
		APIStats:        apiStatsFromProto(stats.ApiStats),
		Execution:       buildTaskExecutionInfo(task, start, end),
		NodeStats:       nodeStatsFromProto(stats.BySlave),
	}
	return report
}

// nodeStatsFromProto 各节点的累计统计转成报告里的节点对比
func nodeStatsFromProto(bySlave map[string]*proto.SlaveStats) []statistics.NodeStat {
	nodes := make([]statistics.NodeStat, 0, len(bySlave))
	for id, s := range bySlave {
		if s == nil {
			continue
		}
		n := statistics.NodeStat{
			ID:          id,
			Requests:    uint64(max(s.TotalRequests, 0)),
			Failed:      uint64(max(s.FailedRequests, 0)),
			SuccessRate: s.SuccessRate,
			AvgMs:       s.AvgLatency,
			P50Ms:       s.P50Latency,
			P95Ms:       s.P95Latency,
			P99Ms:       s.P99Latency,
			QPS:         s.Qps,
		}
		if g := s.Generator; g != nil {
			sums := statistics.GeneratorSums{Samples: g.Samples, Hot: g.Hot, CPUSum: g.CpuSum, CPUMax: g.CpuMax, MemMax: g.MemMax}
			if r := sums.Result(); r != nil {
				n.CPUAvg, n.CPUMax, n.MemMax, n.Overloaded = r.CPUAvg, r.CPUMax, r.MemMax, r.Overloaded
			}
		}
		nodes = append(nodes, n)
	}
	return statistics.FinalizeNodes(nodes)
}

// timeSeriesFromProto 把聚合器的时序转成报告结构
func timeSeriesFromProto(ts *proto.TimeSeriesData) *statistics.TimeSeriesData {
	if ts == nil || len(ts.Points) == 0 {
		return nil
	}
	out := &statistics.TimeSeriesData{IntervalSec: ts.IntervalSec, Points: make([]statistics.TimeSeriesPoint, 0, len(ts.Points)), HeatEdges: ts.HeatEdges}
	for _, p := range ts.Points {
		if p == nil {
			continue
		}
		point := statistics.TimeSeriesPoint{
			T: p.T, Req: p.Req, Err: p.Err, QPS: p.Qps,
			Avg: p.Avg, P50: p.P50, P95: p.P95, P99: p.P99, VU: p.Vu, Rx: p.Rx, Tx: p.Tx, Txn: p.Txn,
		}
		for _, a := range p.Api {
			point.API = append(point.API, statistics.APIPoint{Name: a.Name, Req: a.Req, Err: a.Err, Avg: a.Avg, P95: a.P95})
		}
		for k, n := range p.Heat {
			if point.Heat == nil {
				point.Heat = make(map[int]uint64, len(p.Heat))
			}
			point.Heat[int(k)] += n
		}
		if len(p.Errs) > 0 {
			point.Errs = make(map[string]uint64, len(p.Errs))
			for msg, n := range p.Errs {
				point.Errs[msg] = n
			}
		}
		for code, n := range p.Codes {
			if c, err := strconv.Atoi(code); err == nil && n > 0 {
				if point.Codes == nil {
					point.Codes = make(map[int]uint64, len(p.Codes))
				}
				point.Codes[c] += n
			}
		}
		out.Points = append(out.Points, point)
	}
	return out
}

// buildTaskExecutionInfo 汇总分布式任务的 Worker 拓扑与运行参数
//
// [EN] Summarizes distributed worker topology and runtime parameters for reports.
func buildTaskExecutionInfo(task *proto.Task, start, end time.Time) *statistics.ExecutionInfo {
	if task == nil {
		return nil
	}
	info := &statistics.ExecutionInfo{
		Mode:          string(types.RunModeMaster),
		BinaryVersion: constants.BuildVersion(),
		MasterVersion: constants.BuildVersion(),
		WorkerCount:   uint64(max(int(task.TotalWorkers), 0)),
		NodeCount:     len(task.AssignedSlaves),
		Nodes:         append([]string(nil), task.AssignedSlaves...),
		Target:        task.Target,
		APICount:      1,
		StartedAt:     start,
		CompletedAt:   end,
	}
	if info.WorkerCount > 0 && info.NodeCount > 0 {
		info.WorkersPerNode = info.WorkerCount / uint64(info.NodeCount)
	}
	if task.RampUp > 0 {
		info.RampUp = time.Duration(task.RampUp) * time.Second
	}
	if len(task.ConfigData) > 0 {
		var cfg config.Config
		if err := json.Unmarshal(task.ConfigData, &cfg); err == nil {
			if n := len(cfg.APIs); n > 0 {
				info.APICount = n
			}
			info.Timeout = cfg.Timeout
			info.Network = cfg.NetworkInfo()
			if cfg.Advanced != nil && cfg.Advanced.RampUp > 0 {
				info.RampUp = cfg.Advanced.RampUp
			}
			if info.Target == "" {
				info.Target = cfg.URL
			}
		}
	}
	return info
}

// applyMasterConfig 把 Master 运行配置补进报告执行信息
//
// [EN] Enriches report execution info with the active Master configuration.
func applyMasterConfig(report *statistics.Report, cfg *MasterRuntimeConfig) {
	if report == nil || report.Execution == nil || cfg == nil {
		return
	}
	report.Execution.MasterVersion = constants.BuildVersion()
	report.Execution.MasterHTTPPort = cfg.HTTPPort
	report.Execution.MasterGRPCPort = cfg.GRPCPort
	report.Execution.WorkersPerSlave = cfg.WorkersPerSlave
	report.Execution.MinSlaveCount = cfg.MinSlaveCount
	report.Execution.WorkerID = cfg.WorkerID
	report.Execution.HeartbeatInterval = cfg.HeartbeatInterval
	report.Execution.HeartbeatTimeout = cfg.HeartbeatTimeout
	report.Execution.MaxFailures = cfg.MaxFailures
}

// taskConfigOf 解析任务下发的压测配置；没有或解析失败返回 nil
//
// 配置随任务一起下发，Master 侧手中始终有原始 spec；解析失败不阻塞报告生成，
// 只是没有门禁结论
func taskConfigOf(task *proto.Task) *config.Config {
	if task == nil || len(task.ConfigData) == 0 {
		return nil
	}
	var cfg config.Config
	if err := json.Unmarshal(task.ConfigData, &cfg); err != nil {
		return nil
	}
	return &cfg
}

// applyDistribution 用合并直方图补上延迟分布与 Apdex（须在阈值判定之前，apdex 阈值依赖它）
func (s *RunStore) applyDistribution(report *statistics.Report, taskID string, cfg *config.Config) {
	var hist []uint64
	if s.histogramSource != nil {
		hist = s.histogramSource(taskID)
	}
	var exact *statistics.ApdexCounts
	if s.apdexSource != nil {
		exact = s.apdexSource(taskID)
	}
	var apdexT time.Duration
	if cfg != nil {
		apdexT = cfg.ApdexT
	}
	report.ApplyDistribution(hist, apdexT, exact)
	if s.phaseSource != nil {
		if sums := s.phaseSource(taskID); sums != nil {
			report.Phases = sums.Result()
		}
	}
	if s.generatorSource != nil {
		if sums := s.generatorSource(taskID); sums != nil {
			report.Generator = sums.Result()
		}
	}
	if s.pacingSource != nil && cfg != nil {
		if sums := s.pacingSource(taskID); sums != nil {
			target, staged := cfg.PacingTarget()
			report.Pacing = statistics.PacingReport(*sums, target, report.QPS, staged, report.P99Latency)
		}
	}
	if s.rendezvousSource != nil && cfg != nil {
		if sums := s.rendezvousSource(taskID); len(sums) > 0 {
			report.Rendezvous = statistics.RendezvousReport(cfg.RendezvousSizes(sums))
		}
	}
	if s.cacheSource != nil {
		if sums := s.cacheSource(taskID); len(sums) > 0 {
			report.Cache = statistics.CacheReport(sums, statistics.APIRequestCounts(report.APIStats))
		}
	}
}

// summarize 从报告提取列表页需要的摘要
func summarize(report *statistics.Report) *proto.RunSummary {
	if report == nil {
		return nil
	}
	return &proto.RunSummary{
		TotalRequests:   int64(report.TotalRequests),
		SuccessRequests: int64(report.SuccessRequests),
		FailedRequests:  int64(report.FailedRequests),
		SuccessRate:     report.SuccessRate,
		Qps:             report.QPS,
		P50Ms:           statistics.DurationMillis(report.P50Latency),
		P95Ms:           statistics.DurationMillis(report.P95Latency),
		P99Ms:           statistics.DurationMillis(report.P99Latency),
		Thresholds:      thresholdsToProto(report.Thresholds),
		Passed:          statistics.ThresholdsPassed(report.Thresholds),
	}
}

// trendHistory 同一份配置之前跑完的运行
func (s *RunStore) trendHistory(cur *proto.RunRecord) []statistics.RunTrendPoint {
	if cur == nil || cur.SpecHash == "" {
		return nil
	}
	var out []statistics.RunTrendPoint
	for _, rec := range s.List() {
		if rec.TaskId != cur.TaskId && rec.SpecHash == cur.SpecHash && model.TrendComparable(rec) {
			out = append(out, model.RunTrendPointOf(rec, rec.Summary))
		}
	}
	return out
}

// specHash 配置指纹：同样的配置得到同样的哈希，便于跨 run 对齐与复现
func specHash(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:16]
}

func msToDuration(ms float64) time.Duration {
	return time.Duration(ms * float64(time.Millisecond))
}

func earliest(a, b time.Time) time.Time {
	switch {
	case a.IsZero():
		return b
	case b.IsZero():
		return a
	case b.Before(a):
		return b
	default:
		return a
	}
}

func firstNonZero(values ...time.Time) time.Time {
	for _, v := range values {
		if !v.IsZero() {
			return v
		}
	}
	return time.Time{}
}

// thresholdsToProto 达标线结果 → proto 消息
func thresholdsToProto(in []statistics.ThresholdResult) []*proto.ThresholdResult {
	if len(in) == 0 {
		return nil
	}
	out := make([]*proto.ThresholdResult, 0, len(in))
	for _, item := range in {
		out = append(out, &proto.ThresholdResult{
			Metric:    item.Metric,
			Condition: item.Condition,
			Actual:    item.Actual,
			Passed:    item.Passed,
		})
	}
	return out
}

// JudgeAbort 运行中停止判定：阈值熔断与破坏点，Master 对每个运行中的任务每秒调用一次
//
// 用全局聚合数据判定，而不是让每个 Slave 各看自己那一份：各节点数据量不同，
// 各自判定会出现一部分节点停了、另一部分还在压的情况
// 触发时记下原因，终态报告据此写入 aborted / breakpoint；返回的原因供 Master 打日志与停任务
//
// [EN] Stop judge (abort-on-threshold and breakpoint) called by the master once per second per running task.
func (s *RunStore) JudgeAbort(task *proto.Task, stats *proto.AggregatedStats) (string, bool) {
	if task == nil || stats == nil {
		return "", false
	}
	cfg := s.abortConfigOf(task)
	if cfg == nil {
		return "", false
	}
	if reason, stop := s.judgeBreakpoint(task, cfg); stop {
		return reason, true
	}
	if !cfg.AbortActive() {
		return "", false
	}
	if _, done := s.aborts.Load(task.Id); done {
		return "", false
	}
	started := TimeOf(task.StartedAt)
	if started.IsZero() {
		return "", false
	}
	elapsed := time.Since(started)
	report := buildReportFromStats(stats, task)
	s.applyDistribution(report, task.Id, cfg)
	info := statistics.CheckAbort(cfg.Thresholds, report, elapsed,
		statistics.AbortPolicy{Delay: cfg.AbortOnFail.Delay, MinRequests: cfg.AbortOnFail.MinRequests})
	if info == nil {
		return "", false
	}
	if _, loaded := s.aborts.LoadOrStore(task.Id, info); loaded {
		return "", false
	}
	return "阈值熔断：" + info.Reason, true
}

// judgeBreakpoint 按全部节点汇总的秒级时序判定破坏点
//
// 最后一个窗口还在等各节点上报，不完整，不参与判定
func (s *RunStore) judgeBreakpoint(task *proto.Task, cfg *config.Config) (string, bool) {
	if !cfg.BreakpointActive() || s.seriesSource == nil {
		return "", false
	}
	if _, done := s.breaks.Load(task.Id); done {
		return "", false
	}
	ts := s.seriesSource(task.Id)
	if ts == nil || len(ts.Points) < 2 {
		return "", false
	}
	points := make([]statistics.TimeSeriesPoint, 0, len(ts.Points)-1)
	for _, p := range ts.Points[:len(ts.Points)-1] {
		if p != nil {
			points = append(points, statistics.TimeSeriesPoint{T: p.T, Req: p.Req, Err: p.Err, QPS: p.Qps, P95: p.P95, VU: p.Vu})
		}
	}
	res := statistics.JudgeBreakpoint(points, ts.IntervalSec, 0, cfg.Breakpoint.Spec())
	if !res.Broke {
		return "", false
	}
	if _, loaded := s.breaks.LoadOrStore(task.Id, res); loaded {
		return "", false
	}
	return "已到破坏点：" + res.Reason, true
}

// abortConfigOf 取任务配置（带缓存）；未开启熔断返回 nil
func (s *RunStore) abortConfigOf(task *proto.Task) *config.Config {
	if v, ok := s.abortCfgs.Load(task.Id); ok {
		cfg, _ := v.(*config.Config)
		return cfg
	}
	cfg := taskConfigOf(task)
	if cfg != nil && !cfg.AbortActive() && !cfg.BreakpointActive() {
		cfg = nil
	}
	s.abortCfgs.Store(task.Id, cfg)
	return cfg
}
