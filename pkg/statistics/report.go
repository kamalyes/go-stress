/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2025-12-30 10:39:00
 * @FilePath: \go-stress\statistics\report.go
 * @Description: 统计报告
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-toolbox/pkg/units"
)

// Report 统计报告 - 统一的数据结构，同时支持静态和实时报告
type Report struct {
	// 基础统计
	TotalRequests   uint64  `json:"total_requests"`
	SuccessRequests uint64  `json:"success_requests"`
	FailedRequests  uint64  `json:"failed_requests"`
	SkippedRequests uint64  `json:"skipped_requests"` // 跳过请求数
	SuccessRate     float64 `json:"success_rate"`     // 百分比 0-100

	// TokenRefreshes 令牌续期次数（长跑时会话过期后自动续上的次数）
	//
	// 不计入请求数：它解释的是「续期接口为什么多打了这些请求」，
	// 而不是又发了一条业务请求
	TokenRefreshes uint64 `json:"token_refreshes,omitempty"`

	// ScriptTicks / ScriptTickFailures 后台保活任务（script.on_tick）的执行与失败次数
	//
	// 同样不计入请求数：它的作用是「会话还没过期就换好了」，
	// 失败次数才是有用的信号 —— 说明压测期间令牌可能已经悄悄过期
	ScriptTicks        uint64 `json:"script_ticks,omitempty"`
	ScriptTickFailures uint64 `json:"script_tick_failures,omitempty"`

	// 时间统计
	TotalTime  time.Duration `json:"total_time"`
	MinLatency time.Duration `json:"min_latency"`
	MaxLatency time.Duration `json:"max_latency"`
	AvgLatency time.Duration `json:"avg_latency"`

	// 百分位统计
	P50Latency time.Duration `json:"p50_latency"`
	P90Latency time.Duration `json:"p90_latency"`
	P95Latency time.Duration `json:"p95_latency"`
	P99Latency time.Duration `json:"p99_latency"`

	// 性能指标
	QPS       float64 `json:"qps"`
	TotalSize float64 `json:"total_size"` // 字节数

	// 错误统计
	Errors map[string]uint64 `json:"errors,omitempty"`

	// ErrorGroups 按归一化消息聚合的错误分组（数字/ID 已抹成占位符）
	//
	// 原始 Errors 按完整消息计数，同一类错误在一百台机器上会散成一百行；
	// 分组视图回答的是「到底有几种问题」
	ErrorGroups []ErrorGroup `json:"error_groups,omitempty"`

	// ErrorTimeline 每类错误的出现时段、峰值与形态（突发、持续、只在开头……），由时序推出
	ErrorTimeline []ErrorTimeline `json:"error_timeline,omitempty"`

	// FailureSamples 最近若干条失败请求样本（默认 20 条，报文已裁剪）
	//
	// 失败率之下的「为什么失败」：状态码、错误消息、一小段请求/响应报文
	FailureSamples []*RequestResult `json:"failure_samples,omitempty"`

	// SlowSamples 整场最慢的若干条请求（带分阶段耗时与报文片段）；SlowVerdict 是它们的共性
	SlowSamples []SlowSample `json:"slow_samples,omitempty"`
	SlowVerdict *SlowVerdict `json:"slow_verdict,omitempty"`

	// RunTrend 同一份配置的历次运行趋势与本次的退化、改善（控制台运行才有）
	RunTrend *RunTrend `json:"run_trend,omitempty"`

	// Baseline 基线对比结果（使用 -baseline 指定基准报告时才非空）
	Baseline *BaselineComparison `json:"baseline,omitempty"`

	// Hook 收尾清理结果：写路径压测留下的数据是否清干净
	//
	// 只做记录与展示，不参与达标线判定：清理失败是运维问题，
	// 但报告里必须看得见，否则「每轮都有一点脏数据」会一直没人发现
	Hook *HookReport `json:"hook,omitempty"`

	// 状态码统计
	StatusCodes map[int]uint64 `json:"status_codes,omitempty"`

	// 请求明细（静态报告用，实时报告不加载）
	RequestDetails []*RequestResult `json:"request_details,omitempty"`

	// === 实时报告专用字段 ===
	Timestamp       int64   `json:"timestamp,omitempty"`        // Unix时间戳
	Elapsed         int64   `json:"elapsed_seconds"`            // 已耗时（秒）- 移除omitempty确保始终输出
	IsCompleted     bool    `json:"is_completed,omitempty"`     // 是否完成
	IsPaused        bool    `json:"is_paused,omitempty"`        // 是否暂停
	IsStopped       bool    `json:"is_stopped,omitempty"`       // 是否停止
	RecentDurations []int64 `json:"recent_durations,omitempty"` // 最近响应时间（毫秒）用于实时图表

	// 运行模式标识
	RunMode RunMode `json:"run_mode,omitempty"`

	// 秒级时序数据（启动了时序记录的压测才有），供报告页画时间轴曲线
	Timeseries *TimeSeriesData  `json:"timeseries,omitempty"`
	Knee       *KneeResult      `json:"knee,omitempty"`      // 性能拐点：由时序推导，没有时序或窗口太少时为空
	Capacity   *CapacityResult  `json:"capacity,omitempty"`  // 容量曲线：逐步加压时由并发与吞吐拟合，档位不够时为空
	Drift      *DriftResult     `json:"drift,omitempty"`     // 稳定性漂移：恒定负载段的趋势检验，不是恒定负载或窗口太少时为空
	Generator  *GeneratorResult `json:"generator,omitempty"` // 压测机负载：采样不足 3 秒时为空
	Net        *NetResult       `json:"net,omitempty"`       // 网络吞吐：HTTP / WebSocket 在连接层计数，其他协议为空
	// Transactions 业务事务：多步依赖链才有，一轮走完算一笔
	Transactions *TransactionResult `json:"transactions,omitempty"`
	// TargetMetrics 被测服务指标：配置了 monitor 才有，与吞吐、延迟同一时间轴
	TargetMetrics *TargetMetricsResult `json:"target_metrics,omitempty"`

	// 按 API 聚合的统计（多接口场景才有），供报告页展示 API 汇总表
	APIStats []APIStat `json:"api_stats,omitempty"`

	// Thresholds 达标线评估结果，未配置 thresholds 时为空
	Thresholds []ThresholdResult `json:"thresholds,omitempty"`

	// Goal 目标闸门判定结果：由 thresholds 收敛为 met / unmet / skipped
	// | [EN] Goal gate result derived from thresholds
	Goal *GoalResult `json:"goal,omitempty"`

	// LatencyDistribution 延迟分布（1-2-3-5 对数分档），用于报告页的分布图
	// | [EN] Latency distribution in 1-2-3-5 log-scale bins
	LatencyDistribution []LatencyBin `json:"latency_distribution,omitempty"`
	// NodeStats 分布式压测各节点的表现与异常标记；单机或只有一个节点时为空
	NodeStats []NodeStat `json:"node_stats,omitempty"`
	// Bimodal 延迟呈双峰时的两个峰；没有明显双峰时为空
	Bimodal *BimodalResult `json:"bimodal,omitempty"`

	// Apdex 满意度评分 | [EN] Apdex score
	Apdex *ApdexResult `json:"apdex,omitempty"`

	// Phases HTTP 分阶段耗时：慢在等连接、建连握手、服务端处理还是下载响应 | [EN] HTTP phase breakdown
	Phases *PhaseBreakdown `json:"phases,omitempty"`

	// Pacing 定速压测的发压达成情况：并发跟不上时请求被推迟发出，测得的延迟偏乐观 | [EN] pacing of rate-limited runs
	Pacing *PacingResult `json:"pacing,omitempty"`

	// Rendezvous 各接口集合点的放行情况：每批是否到齐、集合等了多久 | [EN] rendezvous batches per API
	Rendezvous []RendezvousResult `json:"rendezvous,omitempty"`

	// Cache 各接口的 HTTP 缓存表现：直接复用省掉了多少请求、条件请求有多少得到 304 | [EN] HTTP cache per API
	Cache []CacheResult `json:"cache,omitempty"`

	// Aborted 阈值熔断记录：配置了 abort_on_fail 且运行中达标线未通过时写入
	// | [EN] Abort-on-threshold record, set when the run was stopped by failing thresholds
	Aborted *AbortInfo `json:"aborted,omitempty"`

	// Breakpoint 破坏点测试结论：配置了 breakpoint 时写入 | [EN] breakpoint (stress-to-failure) outcome
	Breakpoint *BreakpointResult `json:"breakpoint,omitempty"`

	// Scenarios 多场景时按场景的结果 | [EN] per-scenario results when scenarios are configured
	Scenarios []ScenarioResult `json:"scenarios,omitempty"`

	// RunID 本轮压测 ID，启用结果投递时用于把报告与 Kafka 明细关联起来
	RunID string `json:"run_id,omitempty"`

	// 配置信息（用于报告显示）
	Protocol    string `json:"protocol,omitempty"`    // 协议类型: http/grpc/websocket/kafka/redis
	Concurrency uint64 `json:"concurrency,omitempty"` // 并发数
	TotalReqs   uint64 `json:"total_reqs,omitempty"`  // 计划请求数

	// Execution 执行拓扑与运行配置快照：交付报告据此说明 Master / Worker 配置
	// [EN] Execution topology and runtime configuration snapshot for deliverable reports
	Execution *ExecutionInfo `json:"execution,omitempty"`

	logger logger.ILogger
}

// ExecutionInfo 压测执行环境、Master 配置与 Worker 拓扑快照
//
// [EN] Snapshot of the execution environment, Master configuration and worker topology.
type ExecutionInfo struct {
	Mode          string `json:"mode,omitempty"`           // standalone / master
	BinaryVersion string `json:"binary_version,omitempty"` // 当前二进制版本

	// Master 配置（分布式模式）
	MasterVersion     string        `json:"master_version,omitempty"`
	MasterHTTPPort    int           `json:"master_http_port,omitempty"`
	MasterGRPCPort    int           `json:"master_grpc_port,omitempty"`
	WorkersPerSlave   int           `json:"workers_per_slave,omitempty"`
	MinSlaveCount     int           `json:"min_slave_count,omitempty"`
	WorkerID          int           `json:"worker_id,omitempty"`
	HeartbeatInterval time.Duration `json:"heartbeat_interval,omitempty"`
	HeartbeatTimeout  time.Duration `json:"heartbeat_timeout,omitempty"`
	MaxFailures       int           `json:"max_failures,omitempty"`

	// Worker 拓扑
	WorkerCount    uint64   `json:"worker_count,omitempty"`     // 总 Worker 数（并发）
	NodeCount      int      `json:"node_count,omitempty"`       // 参与节点数
	WorkersPerNode uint64   `json:"workers_per_node,omitempty"` // 均分到每节点的 Worker 数
	Nodes          []string `json:"nodes,omitempty"`            // 节点标识列表

	// 目标与运行参数
	Target      string        `json:"target,omitempty"`
	APICount    int           `json:"api_count,omitempty"`
	RampUp      time.Duration `json:"ramp_up,omitempty"`
	Timeout     time.Duration `json:"timeout,omitempty"`
	StartedAt   time.Time     `json:"started_at,omitempty"`
	CompletedAt time.Time     `json:"completed_at,omitempty"`

	// Network 网络环境模拟与源 IP：延迟里含有刻意加上的时延和限速，读报告的人必须知道
	Network *NetworkInfo `json:"network,omitempty"`
}

// NetworkInfo 压测时启用的网络环境
type NetworkInfo struct {
	Profile      string  `json:"profile,omitempty"`       // 预设档位名，自定义时为空
	DownloadKbps int     `json:"download_kbps,omitempty"` // 每条连接下行带宽，0 为不限
	UploadKbps   int     `json:"upload_kbps,omitempty"`   // 每条连接上行带宽，0 为不限
	LatencyMs    float64 `json:"latency_ms,omitempty"`    // 附加往返时延
	SourceIPs    int     `json:"source_ips,omitempty"`    // 配置的出口 IP 数（各节点只用本机网卡上有的）
}

// Print 打印报告（使用单个多列表格）
func (r *Report) Print() {
	r.logger.Info("📊 压测统计报告")

	// 表格用 [][]string 而非 []map：ConsoleTable 从 map 切片取表头时是 range map，
	// 列序每次运行都不同（曾出现"值2"排到首列）；[][]string 的首行即表头，列序确定
	reportData := [][]string{
		{"分类", "指标", "值", "分类", "指标", "值"},
		{"📈 基础统计", "总请求数", fmt.Sprintf("%d", r.TotalRequests), "⏱️  响应时间", "最小耗时", r.MinLatency.String()},
		{"📈 基础统计", "成功请求", fmt.Sprintf("%d", r.SuccessRequests), "⏱️  响应时间", "最大耗时", r.MaxLatency.String()},
		{"📈 基础统计", "失败请求", fmt.Sprintf("%d", r.FailedRequests), "⏱️  响应时间", "平均耗时", r.AvgLatency.String()},
		{"📈 基础统计", "成功率", fmt.Sprintf("%.2f%%", r.SuccessRate), "⏱️  响应时间", "P50", r.P50Latency.String()},
		{"⚡ 性能指标", "总耗时", r.TotalTime.String(), "⏱️  响应时间", "P90", r.P90Latency.String()},
		{"⚡ 性能指标", "QPS", fmt.Sprintf("%.2f", r.QPS), "⏱️  响应时间", "P95", r.P95Latency.String()},
		{"⚡ 性能指标", "传输数据", units.BytesSize(float64(r.TotalSize)), "⏱️  响应时间", "P99", r.P99Latency.String()},
	}
	// 令牌续期只在发生时出现：没有续期就不该占一行，免得读者去猜这一项是什么
	if r.TokenRefreshes > 0 {
		reportData = append(reportData, []string{
			"🔁 会话", "令牌续期", fmt.Sprintf("%d 次", r.TokenRefreshes), "", "", "",
		})
	}
	// 后台保活任务同理：没配 on_tick 时一项都不出现
	if r.ScriptTicks > 0 {
		reportData = append(reportData, []string{
			"🫀 会话", "后台保活", fmt.Sprintf("%d 次（失败 %d 次）", r.ScriptTicks, r.ScriptTickFailures), "", "", "",
		})
	}

	r.logger.ConsoleTable(reportData)

	// 错误统计（如果有）
	if len(r.Errors) > 0 {
		r.logger.ConsoleTable(r.errorTable())
	}

	// 错误分组：只有归一化真的合并出了更少的类目时才打印，
	// 否则两页表格说的是同一件事
	if len(r.ErrorGroups) > 0 && len(r.ErrorGroups) < len(r.Errors) {
		r.logger.ConsoleTable(r.errorGroupTable())
	}

	// 失败样本：失败的「现场」，不打印就无法从报告直接判断是服务问题还是用例问题
	if len(r.FailureSamples) > 0 {
		r.logger.ConsoleTable(r.failureSampleTable())
	}

	// 收尾清理结果：写路径压测必须让人一眼看到「数据有没有清干净」
	if r.Hook != nil {
		r.logger.ConsoleTable(r.hookTable())
	}

	// 基线对比：指定了 -baseline 才有，放在最后是因为它是对整份报告的评价
	r.PrintBaseline()
}

// errorGroupTable 归一化错误分组表格
func (r *Report) errorGroupTable() [][]string {
	table := make([][]string, 0, len(r.ErrorGroups)+1)
	table = append(table, []string{"错误模式（数字/ID 已归一化）", "次数", "示例"})
	for _, g := range r.ErrorGroups {
		table = append(table, []string{
			TruncateRunes(g.Pattern, maxErrorMsgRunes),
			strconv.FormatUint(g.Count, 10),
			TruncateRunes(g.Example, maxErrorMsgRunes),
		})
	}
	return table
}

// maxFailureSampleRows 终端里最多展示的失败样本条数
//
// 报告里保留 20 条供导出查看，终端只展示最近 10 条：
// 表格太长会把真正重要的汇总指标挤出屏幕
const maxFailureSampleRows = 10

// failureSampleTable 失败样本表格
func (r *Report) failureSampleTable() [][]string {
	samples := r.FailureSamples
	if len(samples) > maxFailureSampleRows {
		samples = samples[len(samples)-maxFailureSampleRows:]
	}

	table := make([][]string, 0, len(samples)+1)
	table = append(table, []string{"🩺 失败样本", "API", "状态", "耗时", "错误信息", "请求"})
	for _, s := range samples {
		at := ""
		if !s.Timestamp.IsZero() {
			at = s.Timestamp.Format("15:04:05")
		}
		errMsg := s.ErrorMsg
		if errMsg == "" && s.Error != nil {
			errMsg = s.Error.Error()
		}
		table = append(table, []string{
			at,
			s.APIName,
			strconv.Itoa(s.StatusCode),
			formatSampleDuration(s.Duration),
			TruncateRunes(errMsg, maxErrorMsgRunes),
			TruncateRunes(strings.TrimSpace(s.Method+" "+s.URL), 60),
		})
	}
	return table
}

// formatSampleDuration 样本耗时按量级选择单位
//
// 连接失败往往在微秒级，统一四舍五入到毫秒会显示成 0s，
// 看起来像「根本没花时间」
func formatSampleDuration(d time.Duration) string {
	if d < time.Millisecond {
		return d.Round(time.Microsecond).String()
	}
	return d.Round(time.Millisecond).String()
}

// hookTable 收尾清理结果表格
func (r *Report) hookTable() [][]string {
	status := r.Hook.Status
	switch r.Hook.Status {
	case HookStatusPassed:
		status = "✅ 通过"
	case HookStatusFailed:
		status = "❌ 失败"
	case HookStatusError:
		status = "⚠️  未执行"
	}

	table := [][]string{
		{"🧹 收尾清理", "值"},
		{"状态", status},
		{"清理请求", strconv.FormatUint(r.Hook.Requests, 10)},
		{"失败请求", strconv.FormatUint(r.Hook.Failed, 10)},
		{"耗时", r.Hook.Duration.String()},
	}
	if len(r.Hook.APIs) > 0 {
		table = append(table, []string{"清理链", strings.Join(r.Hook.APIs, " → ")})
	}
	if r.Hook.Error != "" {
		table = append(table, []string{"原因", r.Hook.Error})
	}
	return table
}

// errorTable 构建错误统计表格，按出现次数降序排列
// 排序而非直接 range map：同一批结果重复打印时行序应当一致，且高频错误要排在最前
func (r *Report) errorTable() [][]string {
	type errorStat struct {
		msg   string
		count uint64
	}

	stats := make([]errorStat, 0, len(r.Errors))
	for msg, count := range r.Errors {
		stats = append(stats, errorStat{msg: msg, count: count})
	}
	sort.Slice(stats, func(i, j int) bool {
		if stats[i].count != stats[j].count {
			return stats[i].count > stats[j].count
		}
		return stats[i].msg < stats[j].msg // 次数相同时按消息排，保证完全确定
	})

	table := make([][]string, 0, len(stats)+1)
	table = append(table, []string{"错误信息", "次数"})
	for _, s := range stats {
		table = append(table, []string{TruncateRunes(s.msg, maxErrorMsgRunes), strconv.FormatUint(s.count, 10)})
	}
	return table
}

// maxErrorMsgRunes 错误信息在表格中保留的最大字符数
const maxErrorMsgRunes = 80

// TruncateRunes 按字符（而非字节）截断字符串
// 按字节截断会把多字节字符切成半个，中文错误信息会在表格里显示成乱码替换符
func TruncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-3]) + "..."
}

// Summary 返回简短摘要
func (r *Report) Summary() string {
	return fmt.Sprintf(
		"请求: %d | 成功率: %.2f%% | QPS: %.2f | 平均耗时: %s",
		r.TotalRequests,
		r.SuccessRate,
		r.QPS,
		r.AvgLatency,
	)
}

// MarshalJSON 自定义JSON序列化，将time.Duration转换为毫秒
func (r *Report) MarshalJSON() ([]byte, error) {
	type Alias Report
	return json.Marshal(&struct {
		*Alias
		// 添加毫秒格式的字段供前端使用
		AvgLatency  float64 `json:"avg_latency"`
		MinLatency  float64 `json:"min_latency"`
		MaxLatency  float64 `json:"max_latency"`
		P50Latency  float64 `json:"p50_latency"`
		P90Latency  float64 `json:"p90_latency"`
		P95Latency  float64 `json:"p95_latency"`
		P99Latency  float64 `json:"p99_latency"`
		TotalTimeMs float64 `json:"total_time_ms"`
	}{
		Alias:       (*Alias)(r),
		AvgLatency:  DurationMillis(r.AvgLatency),
		MinLatency:  DurationMillis(r.MinLatency),
		MaxLatency:  DurationMillis(r.MaxLatency),
		P50Latency:  DurationMillis(r.P50Latency),
		P90Latency:  DurationMillis(r.P90Latency),
		P95Latency:  DurationMillis(r.P95Latency),
		P99Latency:  DurationMillis(r.P99Latency),
		TotalTimeMs: DurationMillis(r.TotalTime),
	})
}

// UnmarshalJSON 自定义JSON反序列化，兼容毫秒浮点与旧的纳秒整数格式
//
// MarshalJSON 把耗时字段写成毫秒（前端图表直接使用），默认反序列化会按
// time.Duration（纳秒整数）解析导致小数报错；这里统一转回 time.Duration
//
// [EN] Unmarshals latency fields written in milliseconds by MarshalJSON, while
// staying compatible with legacy nanosecond integer values.
func (r *Report) UnmarshalJSON(data []byte) error {
	type Alias Report
	aux := struct {
		*Alias
		AvgLatency  json.RawMessage `json:"avg_latency"`
		MinLatency  json.RawMessage `json:"min_latency"`
		MaxLatency  json.RawMessage `json:"max_latency"`
		P50Latency  json.RawMessage `json:"p50_latency"`
		P90Latency  json.RawMessage `json:"p90_latency"`
		P95Latency  json.RawMessage `json:"p95_latency"`
		P99Latency  json.RawMessage `json:"p99_latency"`
		TotalTimeMs json.RawMessage `json:"total_time_ms"`
	}{
		Alias: (*Alias)(r),
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	assignLatency := func(raw json.RawMessage, target *time.Duration) {
		if value, ok := parseLatencyJSON(raw); ok {
			*target = value
		}
	}
	assignLatency(aux.AvgLatency, &r.AvgLatency)
	assignLatency(aux.MinLatency, &r.MinLatency)
	assignLatency(aux.MaxLatency, &r.MaxLatency)
	assignLatency(aux.P50Latency, &r.P50Latency)
	assignLatency(aux.P90Latency, &r.P90Latency)
	assignLatency(aux.P95Latency, &r.P95Latency)
	assignLatency(aux.P99Latency, &r.P99Latency)
	// total_time 本身按纳秒整数输出；若只有 total_time_ms 则回填
	if r.TotalTime == 0 {
		assignLatency(aux.TotalTimeMs, &r.TotalTime)
	}
	return nil
}

// parseLatencyJSON 解析耗时字段：带小数按毫秒，大整数按旧版纳秒兼容
func parseLatencyJSON(raw json.RawMessage) (time.Duration, bool) {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		return 0, false
	}
	var number float64
	if err := json.Unmarshal(raw, &number); err != nil {
		var durationText string
		if json.Unmarshal(raw, &durationText) == nil {
			if parsed, parseErr := time.ParseDuration(durationText); parseErr == nil {
				return parsed, true
			}
		}
		return 0, false
	}
	// 整数字面量且绝对值很大时视为旧版纳秒值（50ms = 50,000,000ns）
	if !strings.ContainsAny(text, ".eE") && (number >= 1e6 || number <= -1e6) {
		return time.Duration(number), true
	}
	return time.Duration(number * float64(time.Millisecond)), true
}

// LoadReportFile 从 report.json 读取报告
//
// [EN] Loads a report from report.json.
func LoadReportFile(path string) (*Report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取报告失败: %w", err)
	}
	var report Report
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, fmt.Errorf("解析报告失败: %w", err)
	}
	return &report, nil
}

// 报告产物标准文件名
const (
	ArtifactHTML  = "index.html"
	ArtifactJSON  = "report.json"
	ArtifactJUnit = "junit.xml"
	ArtifactManif = "manifest.json"
)

// WriteReportJSON 把报告紧凑序列化后写入 path
//
// 单机导出与分布式产物导出都要落一份同样的 report.json，序列化口径只留一份
func WriteReportJSON(report *Report, path string) error {
	data, err := json.Marshal(report)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}
