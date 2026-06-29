/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\output\output.go
 * @Description: 结果输出适配器：接口、注册表与通用消息结构
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package output

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// SchemaVersion 投递消息的 schema 版本；下游按它做兼容
const SchemaVersion = "go_stress.v1"

// 消息类型
const (
	TypeRunStarted  = "run_started"
	TypeRunFinished = "run_finished"
	TypeWindow      = "window"
	TypeRequest     = "request"
)

// Envelope 所有投递消息的统一信封
type Envelope struct {
	Schema string    `json:"schema"`
	Type   string    `json:"type"`
	RunID  string    `json:"run_id"`
	NodeID string    `json:"node_id,omitempty"`
	Source string    `json:"source"` // standalone | master | slave
	Time   time.Time `json:"time"`
	Data   any       `json:"data"`
}

// Record 交给适配器的一条记录
type Record struct {
	Schema string
	Type   string
	RunID  string
	NodeID string
	Source string
	Time   time.Time
	Data   any
}

// Stats 投递计数
type Stats struct {
	Produced int64 `json:"produced"`
	Failed   int64 `json:"failed"`
	Dropped  int64 `json:"dropped"`
}

// Sink 输出适配器接口
//
// 新增适配器只需实现这四个方法，并在 init 里调用 Register；调用方只依赖该接口，
// 不感知具体后端（Kafka / ClickHouse / 文件 / HTTP 均可）
type Sink interface {
	// Name 适配器名，用于日志与指标
	Name() string
	// Emit 投递一条记录；实现方应自行决定异步/同步与丢弃策略
	Emit(ctx context.Context, rec Record) error
	// ShouldDetail 是否需要该请求的明细；全部适配器都不需要时可跳过明细构造
	ShouldDetail(r *statistics.RequestResult) bool
	// Close 排空并释放资源
	Close(ctx context.Context) error
	// Stats 返回投递计数
	Stats() Stats
}

// Factory 适配器构造函数
type Factory func(cfg config.OutputConfig, log logger.ILogger) (Sink, error)

var (
	factoriesMu sync.RWMutex
	factories   = make(map[string]Factory)
)

// Register 注册适配器；重复注册同名适配器会覆盖，便于测试替换
func Register(kind string, f Factory) {
	if kind == "" || f == nil {
		return
	}
	factoriesMu.Lock()
	defer factoriesMu.Unlock()
	factories[strings.ToLower(kind)] = f
}

// Registered 返回已注册的适配器名（排序后，便于报错与文档）
func Registered() []string {
	factoriesMu.RLock()
	defer factoriesMu.RUnlock()
	names := make([]string, 0, len(factories))
	for name := range factories {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Open 按配置创建适配器；未配置时返回 nil
//
// 多个输出会包成 Fanout，任一个适配器投递失败不影响其他适配器
func Open(cfgs []config.OutputConfig, log logger.ILogger) (Sink, error) {
	if len(cfgs) == 0 {
		return nil, nil
	}

	opened := make([]Sink, 0, len(cfgs))
	for _, cfg := range cfgs {
		kind := strings.ToLower(cfg.Type)
		factoriesMu.RLock()
		factory, ok := factories[kind]
		factoriesMu.RUnlock()
		if !ok {
			return nil, fmt.Errorf("未注册的输出适配器 %q（已注册: %s）", cfg.Type, strings.Join(Registered(), ", "))
		}
		sink, err := factory(cfg, log)
		if err != nil {
			return nil, fmt.Errorf("创建输出适配器 %s 失败: %w", cfg.Type, err)
		}
		if sink != nil {
			opened = append(opened, sink)
		}
	}

	switch len(opened) {
	case 0:
		return nil, nil
	case 1:
		return opened[0], nil
	default:
		return &Fanout{sinks: opened, logger: log}, nil
	}
}

// Fanout 同时投递到多个适配器
type Fanout struct {
	sinks  []Sink
	logger logger.ILogger
}

// Name 适配器组合名
func (f *Fanout) Name() string {
	names := make([]string, 0, len(f.sinks))
	for _, s := range f.sinks {
		names = append(names, s.Name())
	}
	return strings.Join(names, "+")
}

// Emit 广播一条记录；单个适配器失败只记日志
func (f *Fanout) Emit(ctx context.Context, rec Record) error {
	var errs []error
	for _, s := range f.sinks {
		if err := s.Emit(ctx, rec); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.Name(), err))
			f.logger.WarnKV("输出适配器投递失败", "sink", s.Name(), "error", err)
		}
	}
	return errors.Join(errs...)
}

// ShouldDetail 任一适配器需要明细即返回 true
func (f *Fanout) ShouldDetail(r *statistics.RequestResult) bool {
	for _, s := range f.sinks {
		if s.ShouldDetail(r) {
			return true
		}
	}
	return false
}

// Close 依次关闭全部适配器
func (f *Fanout) Close(ctx context.Context) error {
	var errs []error
	for _, s := range f.sinks {
		if err := s.Close(ctx); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.Name(), err))
		}
	}
	return errors.Join(errs...)
}

// Stats 汇总全部适配器计数
func (f *Fanout) Stats() Stats {
	var total Stats
	for _, s := range f.sinks {
		st := s.Stats()
		total.Produced += st.Produced
		total.Failed += st.Failed
		total.Dropped += st.Dropped
	}
	return total
}

// WindowRecord 一个统计窗口（默认 1 秒）的聚合
type WindowRecord struct {
	TaskID      string           `json:"task_id,omitempty"`
	SlaveID     string           `json:"slave_id,omitempty"`
	Total       int64            `json:"total"`
	Success     int64            `json:"success"`
	Failed      int64            `json:"failed"`
	QPS         float64          `json:"qps"`
	P50Ms       float64          `json:"p50_ms"`
	P90Ms       float64          `json:"p90_ms"`
	P95Ms       float64          `json:"p95_ms"`
	P99Ms       float64          `json:"p99_ms"`
	StatusCodes map[int]int64    `json:"status_codes,omitempty"`
	ErrorTypes  map[string]int64 `json:"error_types,omitempty"`
}

// RunRecord 一轮压测的开始/结束事件
type RunRecord struct {
	Protocol    string                       `json:"protocol,omitempty"`
	Target      string                       `json:"target,omitempty"`
	Concurrency uint64                       `json:"concurrency,omitempty"`
	StartedAt   time.Time                    `json:"started_at,omitempty"`
	FinishedAt  time.Time                    `json:"finished_at,omitempty"`
	Total       uint64                       `json:"total,omitempty"`
	Success     uint64                       `json:"success,omitempty"`
	Failed      uint64                       `json:"failed,omitempty"`
	QPS         float64                      `json:"qps,omitempty"`
	P50Ms       float64                      `json:"p50_ms,omitempty"`
	P95Ms       float64                      `json:"p95_ms,omitempty"`
	P99Ms       float64                      `json:"p99_ms,omitempty"`
	Thresholds  []statistics.ThresholdResult `json:"thresholds,omitempty"`
	Passed      bool                         `json:"passed,omitempty"`
}

// DetailRecord 单请求明细（按需投递，默认只投失败）
type DetailRecord struct {
	ID                string    `json:"id"`
	TaskID            string    `json:"task_id,omitempty"`
	NodeID            string    `json:"node_id,omitempty"`
	APIName           string    `json:"api_name,omitempty"`
	Method            string    `json:"method,omitempty"`
	URL               string    `json:"url,omitempty"`
	StatusCode        int       `json:"status_code"`
	Success           bool      `json:"success"`
	Skipped           bool      `json:"skipped,omitempty"`
	SkipReason        string    `json:"skip_reason,omitempty"`
	Error             string    `json:"error,omitempty"`
	DurationMs        float64   `json:"duration_ms"`
	Size              float64   `json:"size"`
	Timestamp         time.Time `json:"timestamp"`
	TraceID           string    `json:"trace_id,omitempty"`
	ServerTraceID     string    `json:"server_trace_id,omitempty"`
	ServerTraceHeader string    `json:"server_trace_header,omitempty"`
	RequestBody       string    `json:"request_body,omitempty"`
	ResponseBody      string    `json:"response_body,omitempty"`
}

// newRecord 构造投递信封：版本、类型、来源与时间戳统一在此填写
func newRecord(kind, runID, nodeID, source string, data any) Record {
	return Record{
		Schema: SchemaVersion,
		Type:   kind,
		RunID:  runID,
		NodeID: nodeID,
		Source: source,
		Time:   time.Now(),
		Data:   data,
	}
}

// EmitRun 投递运行开始/结束事件
func EmitRun(ctx context.Context, s Sink, kind, runID, nodeID, source string, r RunRecord) error {
	if s == nil {
		return nil
	}
	return s.Emit(ctx, newRecord(kind, runID, nodeID, source, r))
}

// EmitWindow 投递统计窗口
func EmitWindow(ctx context.Context, s Sink, runID, nodeID, source string, w WindowRecord) error {
	if s == nil {
		return nil
	}
	return s.Emit(ctx, newRecord(TypeWindow, runID, nodeID, source, w))
}

// EmitDetail 投递请求明细；不需要明细的适配器由自身 ShouldDetail 过滤
func EmitDetail(ctx context.Context, s Sink, source, runID, nodeID string, r *statistics.RequestResult) error {
	if s == nil || r == nil || !s.ShouldDetail(r) {
		return nil
	}
	return s.Emit(ctx, newRecord(TypeRequest, runID, nodeID, source, DetailFromResult(r, nodeID)))
}

// DetailFromResult 请求结果 -> 明细记录（正文截断由具体适配器负责）
func DetailFromResult(r *statistics.RequestResult, nodeID string) DetailRecord {
	if r == nil {
		return DetailRecord{}
	}
	return DetailRecord{
		ID:                r.ID,
		TaskID:            r.TaskID,
		NodeID:            nodeID,
		APIName:           r.APIName,
		Method:            r.Method,
		URL:               r.URL,
		StatusCode:        r.StatusCode,
		Success:           r.Success,
		Skipped:           r.Skipped,
		SkipReason:        r.SkipReason,
		Error:             r.ErrorMsg,
		DurationMs:        statistics.DurationMillis(r.Duration),
		Size:              r.Size,
		Timestamp:         r.Timestamp,
		TraceID:           r.TraceID,
		ServerTraceID:     r.ServerTraceID,
		ServerTraceHeader: r.ServerTraceHeader,
		RequestBody:       r.Body,
		ResponseBody:      r.ResponseBody,
	}
}

// WindowFromReport 单机报告 -> 窗口记录
func WindowFromReport(r *statistics.Report) WindowRecord {
	if r == nil {
		return WindowRecord{}
	}
	codes := make(map[int]int64, len(r.StatusCodes))
	for code, n := range r.StatusCodes {
		codes[code] = int64(n)
	}
	return WindowRecord{
		Total:       int64(r.TotalRequests),
		Success:     int64(r.SuccessRequests),
		Failed:      int64(r.FailedRequests),
		QPS:         r.QPS,
		P50Ms:       statistics.DurationMillis(r.P50Latency),
		P90Ms:       statistics.DurationMillis(r.P90Latency),
		P95Ms:       statistics.DurationMillis(r.P95Latency),
		P99Ms:       statistics.DurationMillis(r.P99Latency),
		StatusCodes: codes,
	}
}

// WindowFromSlaveStats 分布式窗口 -> 窗口记录
func WindowFromSlaveStats(s *proto.SlaveStats) WindowRecord {
	if s == nil {
		return WindowRecord{}
	}
	codes := make(map[int]int64, len(s.StatusCodes))
	for code, n := range s.StatusCodes {
		codes[int(code)] = n
	}
	return WindowRecord{
		TaskID:      s.TaskId,
		SlaveID:     s.SlaveId,
		Total:       s.TotalRequests,
		Success:     s.SuccessRequests,
		Failed:      s.FailedRequests,
		QPS:         s.Qps,
		P50Ms:       s.P50Latency,
		P90Ms:       s.P90Latency,
		P95Ms:       s.P95Latency,
		P99Ms:       s.P99Latency,
		StatusCodes: codes,
		ErrorTypes:  s.ErrorTypes,
	}
}

// RunFromReport 报告 -> 运行结束事件
func RunFromReport(r *statistics.Report) RunRecord {
	if r == nil {
		return RunRecord{}
	}
	// 报告只带总耗时，用它反推开始时刻，避免 run_finished 里 started_at 是零值
	startedAt := time.Time{}
	if r.TotalTime > 0 {
		startedAt = time.Now().Add(-r.TotalTime)
	}
	return RunRecord{
		Protocol:   r.Protocol,
		StartedAt:  startedAt,
		Total:      r.TotalRequests,
		Success:    r.SuccessRequests,
		Failed:     r.FailedRequests,
		QPS:        r.QPS,
		P50Ms:      statistics.DurationMillis(r.P50Latency),
		P95Ms:      statistics.DurationMillis(r.P95Latency),
		P99Ms:      statistics.DurationMillis(r.P99Latency),
		Thresholds: r.Thresholds,
		Passed:     statistics.ThresholdsPassed(r.Thresholds),
		FinishedAt: time.Now(),
	}
}

// RunFromConfig 配置 -> 运行开始事件
func RunFromConfig(cfg *config.Config) RunRecord {
	if cfg == nil {
		return RunRecord{StartedAt: time.Now()}
	}
	return RunRecord{
		Protocol:    string(cfg.Protocol),
		Target:      cfg.URL,
		Concurrency: cfg.Concurrency,
		StartedAt:   time.Now(),
	}
}

// NewRunID 生成一轮压测的 ID
func NewRunID() string {
	return time.Now().Format("20060102-150405") + "-" + uuid.NewString()[:8]
}

// NodeID 默认节点标识：主机名
func NodeID() string {
	if host, err := os.Hostname(); err == nil && host != "" {
		return host
	}
	return "unknown"
}

// DetailWanted 按明细投递策略判断这条请求要不要投：all 全投、sample 按比例、none 不投、failed（默认）只投失败与跳过
func DetailWanted(policy string, sampleRate float64, success, skipped bool) bool {
	switch policy {
	case "all":
		return true
	case "sample":
		return rand.Float64() < sampleRate //nolint:gosec // 抽样不需要密码学随机
	case "none":
		return false
	default:
		return !success || skipped
	}
}

// Truncate 按字符截断正文，避免把多字节字符切坏；适配器可复用
func Truncate(s string, max int) string {
	if max <= 0 || s == "" {
		return ""
	}
	// 快路径：UTF-8 的字符数必然不超过字节数，字节长度没超上限就不必转 []rune
	// 明细投递是按请求走的，为每条正文都复制一份 rune 切片在压测规模下很可观
	if len(s) <= max {
		return s
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "...(truncated)"
}
