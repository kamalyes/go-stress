/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 13:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2025-12-30 17:11:06
 * @FilePath: \go-stress\types\statistics.go
 * @Description: 统计相关类型定义
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package types

import (
	"time"

	validator "github.com/kamalyes/go-argus"
)

// SuccessRatePercent 成功率百分比；分母为 0 时返回 0，避免除零
//
// 统计、Slave 缓冲与 Master 汇总都按同一个口径计算，集中一份避免各处四舍五入不一致；
// 计数在单机侧是 uint64、分布式上报侧是 int64，两种都用同一个函数
//
// [EN] Percentage of successful requests, returning 0 when the denominator is 0. Statistics, the slave buffer and the
// master aggregation all use the same rule, so the number never differs by where it was computed. Counts are uint64 on
// the single-node side and int64 in distributed reports, and both go through this one function.
func SuccessRatePercent[T ~int64 | ~uint64](success, total T) float64 {
	if total == 0 {
		return 0
	}
	return float64(success) / float64(total) * 100
}

// Lateness 定速时一个请求晚于计划发出时刻的情况
//
// 限流器落后太多时会跳过一批计划请求不再补发（Missed 个，间隔 Step），
// 它们本该在这段时间里发出、也同样要等到现在；协调遗漏校正按 Delay - k×Step 逐个推算回来，
// 做法同 HdrHistogram 的 recordValueWithExpectedInterval
type Lateness struct {
	Delay  time.Duration // 本请求晚于计划时刻的时长，没晚为 0
	Missed uint64        // 本次领取时跳过的计划请求数
	Step   time.Duration // 被跳过的计划请求之间的间隔
}

// RequestResult 请求结果（用于统计和存储）
type RequestResult struct {
	ID         string        `json:"id"`                    // 唯一ID（Snowflake生成）
	NodeID     string        `json:"node_id,omitempty"`     // 节点ID（分布式模式下标识数据来源，单机模式为"local"）
	TaskID     string        `json:"task_id,omitempty"`     // 任务ID（分布式模式由Master分配，单机模式生成唯一ID）
	Success    bool          `json:"success"`               // 是否成功
	StatusCode int           `json:"status_code"`           // HTTP 状态码
	Duration   time.Duration `json:"duration"`              // 请求耗时
	Timing     HTTPTiming    `json:"-"`                     // HTTP 分阶段耗时（只用于聚合，不进明细存储）
	Lateness   Lateness      `json:"-"`                     // 定速时晚于计划发出时刻的情况（协调遗漏校正用，不进明细存储）
	Size       float64       `json:"size"`                  // 响应大小
	Error      error         `json:"-"`                     // 错误信息（不序列化）
	ErrorMsg   string        `json:"error,omitempty"`       // 错误消息（用于存储和序列化）
	Timestamp  time.Time     `json:"timestamp"`             // 时间戳
	Skipped    bool          `json:"skipped"`               // 是否被跳过（因依赖失败）
	SkipReason string        `json:"skip_reason,omitempty"` // 跳过原因（记录具体哪个依赖API失败）
	GroupID    uint64        `json:"group_id"`              // 分组ID（同一个worker的依赖链共享同一个GroupID）
	APIName    string        `json:"api_name,omitempty"`    // API名称（如 create_ticket, send_message）
	TraceID    string        `json:"trace_id,omitempty"`    // W3C trace-id（随 traceparent 头发往被压服务，用于与服务端链路对齐）

	// ServerTraceID 从响应头里回捞到的、由被压服务自己生成的追踪 ID
	//
	// 与 TraceID 的区别：TraceID 是本工具发出去的，ServerTraceID 是对方发回来的
	// 对端若没接链路中间件、而是自建了一套 ID，就只能靠这个去它的日志里查
	ServerTraceID string `json:"server_trace_id,omitempty"`
	// ServerTraceHeader ServerTraceID 实际来自哪个响应头（保留原始大小写）
	ServerTraceHeader string `json:"server_trace_header,omitempty"`

	// 请求详情
	URL     string            `json:"url,omitempty"`     // 请求URL
	Method  string            `json:"method,omitempty"`  // 请求方法
	Query   string            `json:"query,omitempty"`   // Query参数
	Headers map[string]string `json:"headers,omitempty"` // 请求头
	Body    string            `json:"body,omitempty"`    // 请求体

	// 响应详情
	ResponseBody    string            `json:"response_body,omitempty"`    // 响应体
	ResponseHeaders map[string]string `json:"response_headers,omitempty"` // 响应头

	// 验证信息
	Verifications []VerificationResult `json:"verifications,omitempty"` // 验证结果列表

	// 提取变量
	ExtractedVars map[string]string `json:"extracted_vars,omitempty"` // 提取的变量

	// Curl 可直接粘贴执行的复现命令（敏感请求头已脱敏）
	// | [EN] copy-pasteable reproduction command with sensitive headers redacted
	Curl string `json:"curl,omitempty"`
}

// VerificationResult 验证结果
type VerificationResult struct {
	Type        VerifyType `json:"type"`                  // 验证类型：STATUS_CODE, JSONPATH, CONTAINS等
	Success     bool       `json:"success"`               // 验证是否成功
	Skipped     bool       `json:"skipped"`               // 是否被跳过（未执行）
	Message     string     `json:"message"`               // 验证消息（成功或失败原因）
	Expect      string     `json:"expect"`                // 期望值
	Actual      string     `json:"actual"`                // 实际值
	Field       string     `json:"field,omitempty"`       // 验证的字段（JSONPath路径、Header名称等）
	Operator    string     `json:"operator,omitempty"`    // 操作符（eq, ne, contains等）
	Description string     `json:"description,omitempty"` // 验证描述
}

// NewVerificationResultFromCompare 从 validator.CompareResult 创建 VerificationResult
// 用于将 go-toolbox/validator 的结果转换为 go-stress 的结果类型
func NewVerificationResultFromCompare(verifyType VerifyType, cr validator.CompareResult) VerificationResult {
	return VerificationResult{
		Type:    verifyType,
		Success: cr.Success,
		Message: cr.Message,
		Expect:  cr.Expect,
		Actual:  cr.Actual,
		Skipped: false,
	}
}

// Statistics 统计数据
type Statistics struct {
	TotalRequests   uint64        // 总请求数
	SuccessRequests uint64        // 成功请求数
	FailedRequests  uint64        // 失败请求数
	TotalDuration   time.Duration // 总耗时
	MinLatency      time.Duration // 最小延迟
	MaxLatency      time.Duration // 最大延迟
	AvgLatency      time.Duration // 平均延迟
}

// ReportMode 报告模式
type ReportMode string

const (
	ReportModeStatic   ReportMode = "static"   // 静态HTML报告
	ReportModeRealtime ReportMode = "realtime" // 实时报告
)

// ReportData 统一的报告数据结构（所有字段都是原始类型）
type ReportData struct {
	Mode         ReportMode `json:"mode"`          // 报告模式
	GenerateTime time.Time  `json:"generate_time"` // 生成时间

	// 基础统计
	TotalRequests   uint64  `json:"total_requests"`   // 总请求数
	SuccessRequests uint64  `json:"success_requests"` // 成功请求数
	FailedRequests  uint64  `json:"failed_requests"`  // 失败请求数
	SuccessRate     float64 `json:"success_rate"`     // 成功率（0-100）

	// 性能指标
	QPS        float64       `json:"qps"`         // 每秒请求数
	MinLatency time.Duration `json:"min_latency"` // 最小延迟
	MaxLatency time.Duration `json:"max_latency"` // 最大延迟
	AvgLatency time.Duration `json:"avg_latency"` // 平均延迟
	P50Latency time.Duration `json:"p50_latency"` // P50延迟
	P90Latency time.Duration `json:"p90_latency"` // P90延迟
	P95Latency time.Duration `json:"p95_latency"` // P95延迟
	P99Latency time.Duration `json:"p99_latency"` // P99延迟

	// 数据量
	TotalSize float64 `json:"total_size"` // 总数据量（字节）

	// 统计详情
	ErrorStats      []ErrorStat      `json:"error_stats"`       // 错误统计
	StatusCodeStats []StatusCodeStat `json:"status_code_stats"` // 状态码统计
	RequestDetails  []RequestDetail  `json:"request_details"`   // 请求明细

	// 测试配置（可选）
	Config *TestConfig `json:"config,omitempty"` // 测试配置
}

// ErrorStat 错误统计
type ErrorStat struct {
	Error      string  `json:"error"`      // 错误信息
	Count      uint64  `json:"count"`      // 出现次数
	Percentage float64 `json:"percentage"` // 占比（0-100）
}

// StatusCodeStat 状态码统计
type StatusCodeStat struct {
	StatusCode int     `json:"status_code"` // 状态码
	Count      uint64  `json:"count"`       // 出现次数
	Percentage float64 `json:"percentage"`  // 占比（0-100）
}

// RequestDetail 请求明细
type RequestDetail struct {
	Timestamp  time.Time     `json:"timestamp"`   // 时间戳
	Method     string        `json:"method"`      // 请求方法
	URL        string        `json:"url"`         // 请求URL
	StatusCode int           `json:"status_code"` // 状态码
	Duration   time.Duration `json:"duration"`    // 耗时
	Size       float64       `json:"size"`        // 响应大小
	Success    bool          `json:"success"`     // 是否成功
	Error      string        `json:"error"`       // 错误信息
}

// TestConfig 测试配置
type TestConfig struct {
	Concurrency uint64        `json:"concurrency"` // 并发数
	Requests    uint64        `json:"requests"`    // 总请求数
	Duration    time.Duration `json:"duration"`    // 测试时长
	URL         string        `json:"url"`         // 测试URL
}
