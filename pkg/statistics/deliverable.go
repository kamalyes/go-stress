/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable.go
 * @Description: 交付级报告导出：Markdown 与 docx（纯 Go 生成 OOXML，不引入外部运行时）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kamalyes/go-toolbox/pkg/units"
)

// 报告语言
//
// [EN] Supported report languages.
const (
	ReportLangZhCN = "zh-CN"
	ReportLangZhTW = "zh-TW"
	ReportLangEn   = "en"
)

// 交付产物文件名
//
// [EN] Deliverable artifact names.
const (
	ArtifactMarkdown = "report.md"
	ArtifactDocx     = "report.docx"
	ArtifactPDF      = "report.pdf"
)

// DeliverableOptions 交付级报告参数
//
// [EN] Options for deliverable reports.
type DeliverableOptions struct {
	Language string // zh-CN / zh-TW / en
	Project  string // 项目名 | [EN] project name
	Issuer   string // 出具方 | [EN] issuer
	Operator string // 执行人 | [EN] operator
	Logo     string // 预留字段：Logo 文本说明 | [EN] reserved logo label
}

// reportStrings 一份报告的语言文案
//
// [EN] Localized labels of one report.
type reportStrings struct {
	Title          string
	Project        string
	Issuer         string
	Operator       string
	GeneratedAt    string
	Summary        string
	GoalSection    string
	GoalMet        string
	GoalUnmet      string
	GoalSkipped    string
	Metric         string
	Condition      string
	Actual         string
	Verdict        string
	Passed         string
	Failed         string
	MetricsSection string
	TotalRequests  string
	SuccessRate    string
	FailedRequests string
	AvgLatency     string
	P95            string
	P99            string
	QPS            string
	Duration       string
	ErrorsSection  string
	Error          string
	Count          string
	Example        string
	Evidence       string
	ReproCommand   string
	Advice         string
	Appendix       string
	PageFooter     string
	UpdateTOC      string
	NoData         string

	// 交付报告的扩展版式与执行信息标签
	CoverSubtitle    string
	ExecutionSection string
	ModeLabel        string
	ModeStandalone   string
	ModeMaster       string
	BinaryVersion    string
	WorkersLabel     string
	NodesLabel       string
	NodesListLabel   string
	WorkersPerNode   string
	TargetLabel      string
	ProtocolLabel    string
	APICountLabel    string
	RampUpLabel      string
	TimeoutLabel     string
	StartedLabel     string
	CompletedLabel   string
	MasterLabel      string
	MasterVersion    string
	MasterListen     string
	WorkersPerSlave  string
	MinSlaveLabel    string
	HeartbeatLabel   string
	MaxFailuresLabel string
	LatencySection   string
	MinLatency       string
	MaxLatency       string
	P50Label         string
	P90Label         string
	APISection       string
	APIName          string
	MethodLabel      string
	RequestsLabel    string
	SkippedLabel     string
	StatusSection    string
	StatusCodeLabel  string
	ShareLabel       string
	VerdictPass      string
	VerdictFail      string
	VerdictSkipped   string
	VerdictAborted   string
	VerdictPacing    string
	PacingDetail     string // 格式：少发数、迟发占比
	PacingScaled     string // 格式：自动追加的 worker 数
	OmissionLabel    string
	OmissionDetail   string // 格式：校正后 P99、实测 P99、多出的部分（毫秒）
	RendezvousLabel  string
	RendezvousOK     string // 格式：接口、每批人数、批数、平均集合毫秒
	RendezvousWeak   string // 格式：接口、到齐率、超时批数
	RendezvousSep    string
	CacheLabel       string
	CacheLine        string // 格式：访问次数、直接复用次数、复用占比、304 次数
	NetworkLabel     string
	NetworkShaped    string // 格式：下行、上行、往返附加毫秒
	NetworkIPs       string // 格式：出口 IP 数
	NetworkUnlimited string
	VerdictGenerator string
	GeneratorDetail  string // 格式：平均 CPU、CPU 峰值、过热占比、内存峰值
	ServerMetrics    string
	TargetSuspect    string // 格式：指标名、相关度
	TargetNone       string
	KneeLabel        string
	NetLabel         string            // 网络吞吐
	TxnLabel         string            // 业务事务
	TxnDetail        string            // 格式：步数、完成数、成功率、TPS、平均、P95、P99
	ChecksLabel      string            // 断言
	ChecksDetail     string            // 格式：规则数、执行次数、通过率
	ChecksWorst      string            // 格式：接口、断言、失败次数
	CodesLabel       string            // 错误状态码
	CodesDetail      string            // 格式：状态码、首次出现秒、累计次数、峰值每秒
	CodesSep         string            // 多个状态码之间的分隔
	BimodalLabel     string            // 延迟双峰
	BimodalDetail    string            // 格式：快峰占比、快峰区间、慢峰占比、慢峰区间
	NodeIssueLabel   string            // 压测节点异常
	CapLabel         string            // 容量
	CapRetrograde    string            // 格式：峰值并发、峰值 QPS、实测最高并发
	CapExtrapolated  string            // 格式：实测最高并发、实测最高 QPS、外推上限 QPS
	CapNearPeak      string            // 格式：峰值并发、峰值 QPS
	DriftLabel       string            // 稳定性
	DriftStable      string            // 格式：分钟数
	DriftP95         string            // 格式：起、止（ms）、变化百分比
	DriftQPS         string            // 格式：起、止、变化百分比
	DriftErr         string            // 格式：起、止（%）
	DriftAdvice      string            // 漂移时的排查建议
	ErrTimeLabel     string            // 错误时段
	ErrTimeDetail    string            // 格式：错误模式、形态、首秒、末秒、峰值每秒
	ErrTimeVU        string            // 格式：首次出现时的并发
	ErrKinds         map[string]string // 错误形态的文字，键见 ErrorKind*
	SlowLabel        string            // 最慢请求
	SlowTop          string            // 格式：耗时、接口、追踪 ID 说明
	SlowTrace        string            // 格式：追踪 ID
	SlowPhase        string            // 格式：条数、总条数、阶段名
	SlowAPI          string            // 格式：条数、总条数、接口
	SlowPhases       map[string]string // 慢请求主耗阶段的文字，键见 SlowPhase*
	TrendLabel       string            // 历次对比
	BpLabel          string            // 破坏点
	ScnLabel         string            // 场景
	ScnItem          string            // 格式：场景名、实际 QPS、请求数、失败率（%）
	ScnTarget        string            // 格式：目标 QPS、达成率（%）
	ScnShort         string            // 格式：未达目标的场景（没压到目标速率）
	BpBroke          string            // 格式：秒数、并发、越线描述
	BpP95            string            // 格式：P95（ms）
	BpErr            string            // 格式：错误率（%）
	BpStall          string            // 有并发但没有请求完成
	BpLastGood       string            // 格式：并发、QPS、P95（ms）
	BpStopped        string            // 已自动停止
	BpNone           string            // 格式：最高健康 QPS、并发
	TrendNone        string            // 格式：基线次数（没有明显变化）
	TrendWorse       string            // 格式：基线次数、变化项（退化）
	TrendBetter      string            // 格式：基线次数、变化项（只有改善）
	TrendP95         string            // 格式：基线、本次（ms）、变化百分比
	TrendQPS         string            // 格式：基线、本次、变化百分比
	TrendErr         string            // 格式：基线、本次（%）
	NodesDetail      string            // 格式：节点、异常描述
	NodesSep         string            // 多个节点之间的分隔
	NodeIssues       map[string]string // 节点异常类别的文字，键见 NodeIssue*
	NetDetail        string            // 格式：接收总量、接收峰值 Mbps、发送总量、发送峰值 Mbps
	KneeLatency      string            // 格式：秒数、基线 P95、拐点后 P95、承载 QPS
	KneeErrors       string            // 格式：秒数、错误率、承载 QPS
	KneeVU           string            // 格式：拐点时的活跃并发
	KneeAPILatency   string            // 格式：延迟拐点时劣化最多的接口及其 P95 前后值
	KneeAPIErrors    string            // 格式：错误拐点时劣化最多的接口及其错误率前后值
	KneeNone         string            // 格式：基线 P95、峰值 QPS
}

// stringsFor 取语言文案；未知语言回落到简体中文
//
// [EN] Returns labels for the given language, falling back to zh-CN.
func stringsFor(lang string) (string, reportStrings) {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "en", "en-us", "en-gb":
		return ReportLangEn, reportStrings{
			Title: "Load Test Report", Project: "Project", Issuer: "Issuer", Operator: "Operator",
			GeneratedAt: "Generated At", Summary: "Executive Summary",
			GoalSection: "Goal Gate", GoalMet: "Goal Met", GoalUnmet: "Goal Unmet", GoalSkipped: "Goal Skipped",
			Metric: "Metric", Condition: "Condition", Actual: "Actual", Verdict: "Verdict",
			Passed: "Passed", Failed: "Failed", MetricsSection: "Key Metrics",
			TotalRequests: "Total Requests", SuccessRate: "Success Rate", FailedRequests: "Failed Requests",
			AvgLatency: "Avg Latency", P95: "P95 Latency", P99: "P99 Latency", QPS: "QPS", Duration: "Duration",
			ErrorsSection: "Errors", Error: "Error", Count: "Count", Example: "Example",
			Evidence: "Failure Evidence", ReproCommand: "Reproduction Command",
			Advice: "Recommendations", Appendix: "Appendix", PageFooter: "Load Test Report",
			UpdateTOC: "Right-click to update table of contents", NoData: "No data",

			CoverSubtitle:    "Performance Test Delivery Report",
			ExecutionSection: "Execution Environment & Configuration", ModeLabel: "Run Mode",
			ModeStandalone: "Standalone", ModeMaster: "Distributed Master", BinaryVersion: "Binary Version",
			WorkersLabel: "Total Workers", NodesLabel: "Nodes", NodesListLabel: "Node List", WorkersPerNode: "Workers / Node",
			TargetLabel: "Target", ProtocolLabel: "Protocol", APICountLabel: "APIs",
			RampUpLabel: "Ramp Up", TimeoutLabel: "Request Timeout",
			StartedLabel: "Started At", CompletedLabel: "Completed At",
			MasterLabel: "Master Configuration", MasterVersion: "Master Version",
			MasterListen: "Master Listen Ports", WorkersPerSlave: "Workers / Slave",
			MinSlaveLabel: "Min Slaves", HeartbeatLabel: "Heartbeat (Interval / Timeout)",
			MaxFailuresLabel: "Max Failures", LatencySection: "Latency Distribution",
			MinLatency: "Min Latency", MaxLatency: "Max Latency", P50Label: "P50 Latency", P90Label: "P90 Latency",
			APISection: "Per-API Breakdown", APIName: "API", MethodLabel: "Method",
			RequestsLabel: "Requests", SkippedLabel: "Skipped",
			StatusSection: "Status Code Distribution", StatusCodeLabel: "Status Code", ShareLabel: "Share",
			VerdictPass: "PASSED", VerdictFail: "FAILED", VerdictSkipped: "NO GATE", VerdictAborted: "ABORTED",
			VerdictPacing: "UNDER-PACED", PacingDetail: "%d planned requests dropped, %.1f%% released late; client-side queueing makes the measured latency optimistic",
			PacingScaled:     "; still behind after auto-adding %d workers, raise advanced.max_concurrency",
			OmissionLabel:    "Coordinated omission",
			OmissionDetail:   "measured from the intended send time P99 is %.2fms vs %.2fms measured (+%.2fms); time requests spent queued before sending is missing from the measured latency, use the corrected figure",
			RendezvousLabel:  "Rendezvous",
			RendezvousOK:     "%s released %d VUs together in %d batches (avg gather %.0fms)",
			RendezvousWeak:   "%s filled only %.0f%% of batches (%d timed out): concurrency too low or upstream APIs too slow, the spike stayed below the configured size",
			RendezvousSep:    "; ",
			CacheLabel:       "HTTP cache",
			CacheLine:        "%d visits: %d served from cache without a request (%.1f%%), %d revalidated with 304; request counts and QPS include only requests actually sent",
			NetworkLabel:     "Network emulation",
			NetworkShaped:    "down %s / up %s per connection, +%.0fms round trip; latency includes the emulated part, not just server time",
			NetworkIPs:       "%d source IPs configured, rotated per connection",
			NetworkUnlimited: "unlimited",
			VerdictGenerator: "GENERATOR OVERLOADED", GeneratorDetail: "CPU avg %.1f%%, peak %.1f%%, above 85%% for %.1f%% of the time, memory peak %.1f%%; queueing on the load generator inflates latency",
			ServerMetrics: "Server-side metrics", TargetSuspect: "%s moves with latency (correlation %.2f); investigate it first", TargetNone: "no metric moves with latency (all correlations below 0.7)",
			KneeLabel:      "Performance knee",
			NetLabel:       "Network throughput",
			TxnLabel:       "Business transactions",
			TxnDetail:      "%d steps each, %d completed, %.2f%% succeeded, %.2f per second; avg %.0fms, P95 %.0fms, P99 %.0fms (think time excluded)",
			ChecksLabel:    "Assertions",
			ChecksDetail:   "%d rules run %d times, %.2f%% passed",
			ChecksWorst:    "; most failures: %s · %s (%d failed)",
			CodesLabel:     "Error status codes",
			CodesDetail:    "%d from second %d, %d in total, peak %.1f/s",
			CodesSep:       "; ",
			NodeIssueLabel: "Load generator issues",
			TrendLabel:     "Versus earlier runs",
			BpLabel:        "Breakpoint",
			ScnLabel:       "Scenarios",
			ScnItem:        "%s %.1f QPS, %d requests, %.2f%% errors",
			ScnTarget:      " (target %.1f, %.0f%%)",
			ScnShort:       "; below target rate: %s",
			BpBroke:        "broke at second %.0f with %d VUs: %s",
			BpP95:          "P95 rose to %.0fms",
			BpErr:          "error rate rose to %.1f%%",
			BpStall:        "VUs were active but no request completed",
			BpLastGood:     "; last healthy load: %d VUs, %.0f QPS, P95 %.0fms",
			BpStopped:      "; stopped automatically",
			BpNone:         "did not break before the end; peak healthy throughput %.0f QPS (%d VUs), load can go higher",
			TrendNone:      "no clear change against the median of the last %d runs with the same config",
			TrendWorse:     "regressed against the median of the last %d runs with the same config: %s",
			TrendBetter:    "improved against the median of the last %d runs with the same config: %s",
			TrendP95:       "P95 %.0fms → %.0fms (%+.0f%%)",
			TrendQPS:       "QPS %.0f → %.0f (%+.0f%%)",
			TrendErr:       "error rate %.2f%% → %.2f%%",
			SlowLabel:      "Slowest requests",
			SlowTop:        "the slowest took %s (%s%s)",
			SlowTrace:      ", trace %s",
			SlowPhase:      "%d of %d spent most time in %s",
			SlowAPI:        "%d of %d came from %s",
			SlowPhases: map[string]string{
				string(SlowPhaseQueue): "waiting for a connection", string(SlowPhaseDNS): "DNS lookup",
				string(SlowPhaseConnect): "TCP connect", string(SlowPhaseTLS): "TLS handshake",
				string(SlowPhaseSend): "sending", string(SlowPhaseWait): "waiting for the first byte (server side)",
				string(SlowPhaseReceive): "receiving",
			},
			ErrTimeLabel:  "Error timeline",
			ErrTimeDetail: "%s: %s, seconds %d-%d, peak %.1f/s",
			ErrTimeVU:     ", first seen at %d concurrent users",
			ErrKinds: map[string]string{
				string(ErrorKindContinuous):   "most of the run",
				string(ErrorKindStartup):      "start-up only",
				string(ErrorKindLate):         "began mid-run and lasted to the end",
				string(ErrorKindBurst):        "a short burst",
				string(ErrorKindIntermittent): "on and off",
			},
			DriftLabel:      "Stability",
			DriftStable:     "no sustained drift in latency, throughput or errors over %d minutes of constant load",
			DriftP95:        "P95 rose from %.0fms to %.0fms (%+.0f%%)",
			DriftQPS:        "QPS fell from %.0f to %.0f (%+.0f%%)",
			DriftErr:        "error rate rose from %.2f%% to %.2f%%",
			DriftAdvice:     "; the load was constant while metrics kept worsening, typical of memory leaks, connection or queue build-up and cache growth",
			CapLabel:        "Capacity",
			CapRetrograde:   "about %.0f concurrent users give the highest throughput (about %.0f QPS); throughput dropped after raising load to %d, adding more only slows things down",
			CapExtrapolated: "still rising at %d concurrent users and %.0f QPS; extrapolated limit about %.0f QPS (beyond the tested range, for reference only)",
			CapNearPeak:     "throughput tops out at about %.0f concurrent users (about %.0f QPS); more load yields little gain",
			NodesDetail:     "%s (%s)",
			NodesSep:        "; ",
			NodeIssues:      map[string]string{NodeIssueSlow: "latency well above other nodes", NodeIssueErrors: "failure rate well above other nodes", NodeIssueOverloaded: "generator CPU or memory saturated", NodeIssueLight: "sent far fewer requests than average"},
			BimodalLabel:    "Bimodal latency",
			BimodalDetail:   "%.1f%% of requests at %s, %.1f%% at %s; requests take two different paths (cache hit vs. miss, retries, slow dependency), so the average and P95 describe neither group",
			NetDetail:       "received %s (peak %.1f Mbps), sent %s (peak %.1f Mbps)",
			KneeLatency:     "at %ds P95 rose from %.0fms to %.0fms; sustained about %.2f QPS before it",
			KneeErrors:      "at %ds error rate rose to %.2f%%; sustained about %.2f QPS before it",
			KneeVU:          "; %d workers were active at that point",
			KneeAPILatency:  "; %s degraded most (P95 %.0fms → %.0fms)",
			KneeAPIErrors:   "; %s degraded most (error rate %.2f%% → %.2f%%)",
			KneeNone:        "none; P95 stayed around %.0fms, peak 3-second throughput %.2f QPS",
		}
	case "zh-tw", "zh-hant", "zh-hk":
		return ReportLangZhTW, reportStrings{
			Title: "壓測交付報告", Project: "專案", Issuer: "出具方", Operator: "執行人員",
			GeneratedAt: "產生時間", Summary: "摘要結論",
			GoalSection: "目標閘門", GoalMet: "目標達成", GoalUnmet: "目標未達成", GoalSkipped: "未設定目標",
			Metric: "指標", Condition: "條件", Actual: "實際值", Verdict: "結論",
			Passed: "通過", Failed: "未通過", MetricsSection: "核心指標",
			TotalRequests: "總請求數", SuccessRate: "成功率", FailedRequests: "失敗請求數",
			AvgLatency: "平均耗時", P95: "P95 耗時", P99: "P99 耗時", QPS: "QPS", Duration: "測試時長",
			ErrorsSection: "錯誤統計", Error: "錯誤", Count: "次數", Example: "範例",
			Evidence: "失敗證據", ReproCommand: "重現命令",
			Advice: "修復建議", Appendix: "附錄", PageFooter: "壓測交付報告",
			UpdateTOC: "右鍵更新目錄", NoData: "無資料",

			CoverSubtitle:    "效能測試交付報告",
			ExecutionSection: "執行環境與配置", ModeLabel: "執行模式",
			ModeStandalone: "單機模式", ModeMaster: "分散式 Master", BinaryVersion: "程式版本",
			WorkersLabel: "Worker 總數", NodesLabel: "節點數", NodesListLabel: "節點列表", WorkersPerNode: "每節點 Worker",
			TargetLabel: "目標位址", ProtocolLabel: "協定", APICountLabel: "介面數量",
			RampUpLabel: "加壓時長", TimeoutLabel: "單請求逾時",
			StartedLabel: "開始時間", CompletedLabel: "結束時間",
			MasterLabel: "Master 配置", MasterVersion: "Master 版本",
			MasterListen: "Master 監聽埠", WorkersPerSlave: "每 Slave Worker",
			MinSlaveLabel: "最小 Slave 數", HeartbeatLabel: "心跳（間隔 / 逾時）",
			MaxFailuresLabel: "最大失敗數", LatencySection: "延遲分佈",
			MinLatency: "最小耗時", MaxLatency: "最大耗時", P50Label: "P50 耗時", P90Label: "P90 耗時",
			APISection: "介面統計明細", APIName: "介面", MethodLabel: "方法",
			RequestsLabel: "請求數", SkippedLabel: "跳過數",
			StatusSection: "狀態碼分佈", StatusCodeLabel: "狀態碼", ShareLabel: "佔比",
			VerdictPass: "已通過", VerdictFail: "未通過", VerdictSkipped: "未設定閘門", VerdictAborted: "已熔斷",
			VerdictPacing: "發壓不足", PacingDetail: "少發 %d 個請求，%.1f%% 的請求晚於計畫發出；請求在客戶端排隊，測得的延遲偏低",
			PacingScaled:     "；已自動加併發 %d 個仍未追上，請調高 advanced.max_concurrency",
			OmissionLabel:    "協調遺漏",
			OmissionDetail:   "按計畫發出時刻計 P99 為 %.2fms，實測 %.2fms（多 %.2fms）；請求排隊等待發出的時間沒算進實測延遲，應以校正後為準",
			RendezvousLabel:  "集合點",
			RendezvousOK:     "%s 每批 %d 人同時放行，共 %d 批（平均集合 %.0fms）",
			RendezvousWeak:   "%s 只有 %.0f%% 的批次湊齊（%d 批超時放行）：併發不夠或前面的介面太慢，尖峰沒壓到配置人數",
			RendezvousSep:    "；",
			CacheLabel:       "HTTP 快取",
			CacheLine:        "共 %d 次存取：%d 次直接用快取沒有發出（%.1f%%），%d 次條件請求得到 304；請求數與 QPS 只算實際發出的",
			NetworkLabel:     "網路環境",
			NetworkShaped:    "每條連線下行 %s / 上行 %s，往返另加 %.0fms；延遲含模擬部分，不只是服務端耗時",
			NetworkIPs:       "設定出口 IP %d 個，按連線輪流",
			NetworkUnlimited: "不限",
			VerdictGenerator: "壓測機過載", GeneratorDetail: "平均 CPU %.1f%%，峰值 %.1f%%，%.1f%% 的時間高於 85%%，記憶體峰值 %.1f%%；請求在壓測機上排隊，測得的延遲偏高",
			ServerMetrics: "服務端指標", TargetSuspect: "「%s」與延遲同漲同落（相關度 %.2f），優先排查", TargetNone: "沒有指標與延遲明顯同步變化（相關度均低於 0.7）",
			KneeLabel:      "效能拐點",
			NetLabel:       "網路吞吐",
			TxnLabel:       "業務交易",
			TxnDetail:      "每筆 %d 步，完成 %d 筆，成功率 %.2f%%，每秒 %.2f 筆；平均 %.0fms，P95 %.0fms，P99 %.0fms（不含思考時間）",
			ChecksLabel:    "斷言",
			ChecksDetail:   "%d 條規則共執行 %d 次，通過率 %.2f%%",
			ChecksWorst:    "；失敗最多：%s · %s（失敗 %d 次）",
			CodesLabel:     "錯誤狀態碼",
			CodesDetail:    "%d 自第 %d 秒起出現，共 %d 次，峰值 %.1f/秒",
			CodesSep:       "；",
			NodeIssueLabel: "壓測節點異常",
			TrendLabel:     "歷次對比",
			BpLabel:        "破壞點",
			ScnLabel:       "場景",
			ScnItem:        "%s %.1f QPS、%d 個請求、錯誤率 %.2f%%",
			ScnTarget:      "（目標 %.1f，達成 %.0f%%）",
			ScnShort:       "；未壓到目標速率：%s",
			BpBroke:        "第 %.0f 秒、併發 %d 時撐不住：%s",
			BpP95:          "P95 升到 %.0fms",
			BpErr:          "錯誤率升到 %.1f%%",
			BpStall:        "有併發但沒有請求完成",
			BpLastGood:     "；此前最後健康負載：併發 %d、%.0f QPS、P95 %.0fms",
			BpStopped:      "，已自動停止",
			BpNone:         "壓到結束也沒有撐不住，最高健康吞吐 %.0f QPS（併發 %d），可繼續加大負載",
			TrendNone:      "與同配置近 %d 次執行的中位數相比沒有明顯變化",
			TrendWorse:     "與同配置近 %d 次執行的中位數相比退化：%s",
			TrendBetter:    "與同配置近 %d 次執行的中位數相比改善：%s",
			TrendP95:       "P95 %.0fms → %.0fms（%+.0f%%）",
			TrendQPS:       "QPS %.0f → %.0f（%+.0f%%）",
			TrendErr:       "失敗率 %.2f%% → %.2f%%",
			SlowLabel:      "最慢請求",
			SlowTop:        "最慢一條 %s（%s%s）",
			SlowTrace:      "，追蹤 ID %s",
			SlowPhase:      "%d/%d 條主要耗在%s",
			SlowAPI:        "%d/%d 條來自介面 %s",
			SlowPhases: map[string]string{
				string(SlowPhaseQueue): "等連線", string(SlowPhaseDNS): "DNS 解析",
				string(SlowPhaseConnect): "TCP 建連", string(SlowPhaseTLS): "TLS 握手",
				string(SlowPhaseSend): "發送請求", string(SlowPhaseWait): "等待首位元組（服務端處理）",
				string(SlowPhaseReceive): "接收回應",
			},
			ErrTimeLabel:  "錯誤時段",
			ErrTimeDetail: "%s：%s，第 %d～%d 秒，峰值 %.1f/秒",
			ErrTimeVU:     "，首次出現時併發 %d",
			ErrKinds: map[string]string{
				string(ErrorKindContinuous):   "大部分時間都在出",
				string(ErrorKindStartup):      "只在開頭",
				string(ErrorKindLate):         "中途出現後持續到結束",
				string(ErrorKindBurst):        "集中突發",
				string(ErrorKindIntermittent): "斷續出現",
			},
			DriftLabel:      "穩定性",
			DriftStable:     "恆定負載 %d 分鐘內延遲、吞吐、錯誤率都沒有持續漂移",
			DriftP95:        "P95 從 %.0fms 爬到 %.0fms（%+.0f%%）",
			DriftQPS:        "QPS 從 %.0f 降到 %.0f（%+.0f%%）",
			DriftErr:        "錯誤率從 %.2f%% 升到 %.2f%%",
			DriftAdvice:     "；負載不變而指標單調變差，常見於記憶體洩漏、連線或佇列堆積、快取膨脹",
			CapLabel:        "容量",
			CapRetrograde:   "約 %.0f 併發時吞吐最高（約 %.0f QPS），加到 %d 併發後吞吐反而下降，再加併發只會更慢",
			CapExtrapolated: "實測最高 %d 併發、%.0f QPS 仍在上升段；外推上限約 %.0f QPS（超出實測範圍，僅供參考）",
			CapNearPeak:     "約 %.0f 併發時吞吐到頂（約 %.0f QPS），再加併發收益很小",
			NodesDetail:     "%s（%s）",
			NodesSep:        "；",
			NodeIssues:      map[string]string{NodeIssueSlow: "延遲明顯高於其他節點", NodeIssueErrors: "失敗率明顯高於其他節點", NodeIssueOverloaded: "壓測機 CPU 或記憶體打滿", NodeIssueLight: "發出的請求明顯少於平均"},
			BimodalLabel:    "延遲雙峰",
			BimodalDetail:   "%.1f%% 的請求在 %s，%.1f%% 在 %s；請求走了兩條不同的路徑（快取命中與回源、重試、慢依賴），平均值與 P95 描述的是兩群都不存在的請求",
			NetDetail:       "接收 %s（峰值 %.1f Mbps），發送 %s（峰值 %.1f Mbps）",
			KneeLatency:     "第 %d 秒 P95 從 %.0fms 升到 %.0fms，拐點前穩定承載約 %.2f QPS",
			KneeErrors:      "第 %d 秒錯誤率升到 %.2f%%，拐點前穩定承載約 %.2f QPS",
			KneeVU:          "，拐點時 %d 併發",
			KneeAPILatency:  "；劣化最明顯的介面是 %s（P95 %.0fms → %.0fms）",
			KneeAPIErrors:   "；劣化最明顯的介面是 %s（錯誤率 %.2f%% → %.2f%%）",
			KneeNone:        "全程未出現；P95 穩定在 %.0fms 附近，三秒平均峰值吞吐 %.2f QPS",
		}
	default:
		return ReportLangZhCN, reportStrings{
			Title: "压测交付报告", Project: "项目", Issuer: "出具方", Operator: "执行人",
			GeneratedAt: "生成时间", Summary: "摘要结论",
			GoalSection: "目标闸门", GoalMet: "目标达成", GoalUnmet: "目标未达成", GoalSkipped: "未配置目标",
			Metric: "指标", Condition: "条件", Actual: "实际值", Verdict: "结论",
			Passed: "通过", Failed: "未通过", MetricsSection: "核心指标",
			TotalRequests: "总请求数", SuccessRate: "成功率", FailedRequests: "失败请求数",
			AvgLatency: "平均耗时", P95: "P95 耗时", P99: "P99 耗时", QPS: "QPS", Duration: "测试时长",
			ErrorsSection: "错误统计", Error: "错误", Count: "次数", Example: "示例",
			Evidence: "失败证据", ReproCommand: "复现命令",
			Advice: "修复建议", Appendix: "附录", PageFooter: "压测交付报告",
			UpdateTOC: "右键更新目录", NoData: "暂无数据",

			CoverSubtitle:    "性能压测交付报告 · 执行拓扑与指标分析",
			ExecutionSection: "执行环境与配置", ModeLabel: "运行模式",
			ModeStandalone: "单机模式", ModeMaster: "分布式 Master", BinaryVersion: "程序版本",
			WorkersLabel: "Worker 总数", NodesLabel: "节点数", NodesListLabel: "节点列表", WorkersPerNode: "每节点 Worker",
			TargetLabel: "目标地址", ProtocolLabel: "协议", APICountLabel: "接口数量",
			RampUpLabel: "加压时长", TimeoutLabel: "单请求超时",
			StartedLabel: "开始时间", CompletedLabel: "结束时间",
			MasterLabel: "Master 配置", MasterVersion: "Master 版本",
			MasterListen: "Master 监听端口", WorkersPerSlave: "每 Slave Worker",
			MinSlaveLabel: "最小 Slave 数", HeartbeatLabel: "心跳（间隔 / 超时）",
			MaxFailuresLabel: "最大失败数", LatencySection: "延迟分布",
			MinLatency: "最小耗时", MaxLatency: "最大耗时", P50Label: "P50 耗时", P90Label: "P90 耗时",
			APISection: "接口统计明细", APIName: "接口", MethodLabel: "方法",
			RequestsLabel: "请求数", SkippedLabel: "跳过数",
			StatusSection: "状态码分布", StatusCodeLabel: "状态码", ShareLabel: "占比",
			VerdictPass: "已通过", VerdictFail: "未通过", VerdictSkipped: "未配置闸门", VerdictAborted: "已熔断",
			VerdictPacing: "发压不足", PacingDetail: "少发 %d 个请求，%.1f%% 的请求晚于计划发出；请求在客户端排队，测得的延迟偏低",
			PacingScaled:     "；已自动加并发 %d 个仍未追上，请调高 advanced.max_concurrency",
			OmissionLabel:    "协调遗漏",
			OmissionDetail:   "按计划发出时刻计 P99 为 %.2fms，实测 %.2fms（多 %.2fms）；请求排队等待发出的时间没算进实测延迟，应以校正后为准",
			RendezvousLabel:  "集合点",
			RendezvousOK:     "%s 每批 %d 人同时放行，共 %d 批（平均集合 %.0fms）",
			RendezvousWeak:   "%s 只有 %.0f%% 的批次凑齐（%d 批超时放行）：并发不够或前面的接口太慢，尖峰没压到配置人数",
			RendezvousSep:    "；",
			CacheLabel:       "HTTP 缓存",
			CacheLine:        "共 %d 次访问：%d 次直接用缓存没有发出（%.1f%%），%d 次条件请求得到 304；请求数与 QPS 只算实际发出的",
			NetworkLabel:     "网络环境",
			NetworkShaped:    "每条连接下行 %s / 上行 %s，往返另加 %.0fms；延迟含模拟部分，不只是服务端耗时",
			NetworkIPs:       "配置出口 IP %d 个，按连接轮流",
			NetworkUnlimited: "不限",
			VerdictGenerator: "压测机过载", GeneratorDetail: "平均 CPU %.1f%%，峰值 %.1f%%，%.1f%% 的时间高于 85%%，内存峰值 %.1f%%；请求在压测机上排队，测得的延迟偏高",
			ServerMetrics: "服务端指标", TargetSuspect: "「%s」与延迟同涨同落（相关度 %.2f），优先排查", TargetNone: "没有指标与延迟明显同步变化（相关度均低于 0.7）",
			KneeLabel:      "性能拐点",
			NetLabel:       "网络吞吐",
			TxnLabel:       "业务事务",
			TxnDetail:      "每笔 %d 步，完成 %d 笔，成功率 %.2f%%，每秒 %.2f 笔；平均 %.0fms，P95 %.0fms，P99 %.0fms（不含思考时间）",
			ChecksLabel:    "断言",
			ChecksDetail:   "%d 条规则共执行 %d 次，通过率 %.2f%%",
			ChecksWorst:    "；失败最多：%s · %s（失败 %d 次）",
			CodesLabel:     "错误状态码",
			CodesDetail:    "%d 自第 %d 秒起出现，共 %d 次，峰值 %.1f/秒",
			CodesSep:       "；",
			NodeIssueLabel: "压测节点异常",
			TrendLabel:     "历次对比",
			BpLabel:        "破坏点",
			ScnLabel:       "场景",
			ScnItem:        "%s %.1f QPS、%d 个请求、错误率 %.2f%%",
			ScnTarget:      "（目标 %.1f，达成 %.0f%%）",
			ScnShort:       "；未压到目标速率：%s",
			BpBroke:        "第 %.0f 秒、并发 %d 时撑不住：%s",
			BpP95:          "P95 升到 %.0fms",
			BpErr:          "错误率升到 %.1f%%",
			BpStall:        "有并发但没有请求完成",
			BpLastGood:     "；此前最后健康负载：并发 %d、%.0f QPS、P95 %.0fms",
			BpStopped:      "，已自动停止",
			BpNone:         "压到结束也没有撑不住，最高健康吞吐 %.0f QPS（并发 %d），可继续加大负载",
			TrendNone:      "与同配置近 %d 次运行的中位数相比没有明显变化",
			TrendWorse:     "与同配置近 %d 次运行的中位数相比退化：%s",
			TrendBetter:    "与同配置近 %d 次运行的中位数相比改善：%s",
			TrendP95:       "P95 %.0fms → %.0fms（%+.0f%%）",
			TrendQPS:       "QPS %.0f → %.0f（%+.0f%%）",
			TrendErr:       "失败率 %.2f%% → %.2f%%",
			SlowLabel:      "最慢请求",
			SlowTop:        "最慢一条 %s（%s%s）",
			SlowTrace:      "，追踪 ID %s",
			SlowPhase:      "%d/%d 条主要耗在%s",
			SlowAPI:        "%d/%d 条来自接口 %s",
			SlowPhases: map[string]string{
				string(SlowPhaseQueue): "等连接", string(SlowPhaseDNS): "DNS 解析",
				string(SlowPhaseConnect): "TCP 建连", string(SlowPhaseTLS): "TLS 握手",
				string(SlowPhaseSend): "发送请求", string(SlowPhaseWait): "等待首字节（服务端处理）",
				string(SlowPhaseReceive): "接收响应",
			},
			ErrTimeLabel:  "错误时段",
			ErrTimeDetail: "%s：%s，第 %d～%d 秒，峰值 %.1f/秒",
			ErrTimeVU:     "，首次出现时并发 %d",
			ErrKinds: map[string]string{
				string(ErrorKindContinuous):   "大部分时间都在出",
				string(ErrorKindStartup):      "只在开头",
				string(ErrorKindLate):         "中途出现后持续到结束",
				string(ErrorKindBurst):        "集中突发",
				string(ErrorKindIntermittent): "断续出现",
			},
			DriftLabel:      "稳定性",
			DriftStable:     "恒定负载 %d 分钟内延迟、吞吐、错误率都没有持续漂移",
			DriftP95:        "P95 从 %.0fms 爬到 %.0fms（%+.0f%%）",
			DriftQPS:        "QPS 从 %.0f 降到 %.0f（%+.0f%%）",
			DriftErr:        "错误率从 %.2f%% 升到 %.2f%%",
			DriftAdvice:     "；负载不变而指标单调变差，常见于内存泄漏、连接或队列堆积、缓存膨胀",
			CapLabel:        "容量",
			CapRetrograde:   "约 %.0f 并发时吞吐最高（约 %.0f QPS），加到 %d 并发后吞吐反而下降，再加并发只会更慢",
			CapExtrapolated: "实测最高 %d 并发、%.0f QPS 仍在上升段；外推上限约 %.0f QPS（超出实测范围，仅供参考）",
			CapNearPeak:     "约 %.0f 并发时吞吐到顶（约 %.0f QPS），再加并发收益很小",
			NodesDetail:     "%s（%s）",
			NodesSep:        "；",
			NodeIssues:      map[string]string{NodeIssueSlow: "延迟明显高于其他节点", NodeIssueErrors: "失败率明显高于其他节点", NodeIssueOverloaded: "压测机 CPU 或内存打满", NodeIssueLight: "发出的请求明显少于平均"},
			BimodalLabel:    "延迟双峰",
			BimodalDetail:   "%.1f%% 的请求在 %s，%.1f%% 在 %s；请求走了两条不同的路径（缓存命中与回源、重试、慢依赖），平均值与 P95 描述的是两群都不存在的请求",
			NetDetail:       "接收 %s（峰值 %.1f Mbps），发送 %s（峰值 %.1f Mbps）",
			KneeLatency:     "第 %d 秒 P95 从 %.0fms 升到 %.0fms，拐点前稳定承载约 %.2f QPS",
			KneeErrors:      "第 %d 秒错误率升到 %.2f%%，拐点前稳定承载约 %.2f QPS",
			KneeVU:          "，拐点时 %d 并发",
			KneeAPILatency:  "；劣化最明显的接口是 %s（P95 %.0fms → %.0fms）",
			KneeAPIErrors:   "；劣化最明显的接口是 %s（错误率 %.2f%% → %.2f%%）",
			KneeNone:        "全程未出现；P95 稳定在 %.0fms 附近，三秒平均峰值吞吐 %.2f QPS",
		}
	}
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

// driftStableSec 恒定负载段至少这么长，没有漂移才写一句「稳定」，与报告页 DRIFT_STABLE_SEC 一致
const driftStableSec = 300

// trendLine 与同配置历次运行对比的一行结论；历史不足 3 次时返回空串
//
// 有退化时只写退化项（改善放在一起会冲淡问题），没有退化时再写改善
func trendLine(s reportStrings, t *RunTrend) string {
	if t == nil || t.BaselineRuns < runTrendMinBaseline {
		return ""
	}
	var worse, better []string
	for _, f := range t.Findings {
		var text string
		switch f.Metric {
		case RunMetricP95:
			text = fmt.Sprintf(s.TrendP95, f.Baseline, f.Current, f.ChangePct)
		case RunMetricQPS:
			text = fmt.Sprintf(s.TrendQPS, f.Baseline, f.Current, f.ChangePct)
		default:
			text = fmt.Sprintf(s.TrendErr, f.Baseline, f.Current)
		}
		if f.Worse {
			worse = append(worse, text)
		} else {
			better = append(better, text)
		}
	}
	switch {
	case len(worse) > 0:
		return fmt.Sprintf(s.TrendWorse, t.BaselineRuns, strings.Join(worse, s.CodesSep))
	case len(better) > 0:
		return fmt.Sprintf(s.TrendBetter, t.BaselineRuns, strings.Join(better, s.CodesSep))
	default:
		return fmt.Sprintf(s.TrendNone, t.BaselineRuns)
	}
}

// scenarioShortPct 固定速率场景实际不到目标的这个比例算没压到，与报告页 SCENARIO_SHORT_PCT 一致
const scenarioShortPct = 90

// scenarioLine 多场景的一行结论：各场景的实际速率、请求与失败率，没压到目标的点名
func scenarioLine(s reportStrings, list []ScenarioResult) string {
	if len(list) == 0 {
		return ""
	}
	items := make([]string, 0, len(list))
	var short []string
	for _, r := range list {
		item := fmt.Sprintf(s.ScnItem, r.Name, r.QPS, r.Requests, r.ErrPct)
		if r.Achieved > 0 {
			item += fmt.Sprintf(s.ScnTarget, r.TargetQPS, r.Achieved)
			if r.Achieved < scenarioShortPct {
				short = append(short, r.Name)
			}
		}
		items = append(items, item)
	}
	line := strings.Join(items, s.CodesSep)
	if len(short) > 0 {
		line += fmt.Sprintf(s.ScnShort, strings.Join(short, s.CodesSep))
	}
	return line
}

// rendezvousLine 集合点的一行结论：凑不齐的点名，否则说明每批多少人同时放行
func rendezvousLine(s reportStrings, list []RendezvousResult) string {
	parts := make([]string, 0, len(list))
	for _, r := range list {
		if r.Weak {
			parts = append(parts, fmt.Sprintf(s.RendezvousWeak, r.API, r.FullRate, r.TimedOut))
		} else {
			parts = append(parts, fmt.Sprintf(s.RendezvousOK, r.API, r.Size, r.Batches, r.AvgGatherMs))
		}
	}
	return strings.Join(parts, s.RendezvousSep)
}

// cacheLine HTTP 缓存的一行结论：整场省掉了多少请求、多少次 304；没有缓存活动时为空
func cacheLine(s reportStrings, list []CacheResult) string {
	var hits, reqs, notModified uint64
	for _, r := range list {
		hits += r.Hits
		reqs += r.Requests
		notModified += r.NotModified
	}
	visits := hits + reqs
	if visits == 0 {
		return ""
	}
	return fmt.Sprintf(s.CacheLine, visits, hits, roundPct(float64(hits)/float64(visits)*100), notModified)
}

// networkLine 网络环境的一行说明：限速与附加时延、出口 IP 数；都没配时为空
func networkLine(s reportStrings, n *NetworkInfo) string {
	if n == nil {
		return ""
	}
	kbps := func(v int) string {
		switch {
		case v <= 0:
			return s.NetworkUnlimited
		case v >= 1000 && v%1000 == 0:
			return fmt.Sprintf("%d Mbps", v/1000)
		case v >= 1000:
			return fmt.Sprintf("%.1f Mbps", float64(v)/1000)
		default:
			return fmt.Sprintf("%d kbps", v)
		}
	}
	parts := make([]string, 0, 2)
	if n.DownloadKbps > 0 || n.UploadKbps > 0 || n.LatencyMs > 0 {
		line := fmt.Sprintf(s.NetworkShaped, kbps(n.DownloadKbps), kbps(n.UploadKbps), n.LatencyMs)
		if n.Profile != "" {
			line = strings.ToUpper(n.Profile) + " · " + line
		}
		parts = append(parts, line)
	}
	if n.SourceIPs > 0 {
		parts = append(parts, fmt.Sprintf(s.NetworkIPs, n.SourceIPs))
	}
	return strings.Join(parts, s.RendezvousSep)
}

// breakpointLine 破坏点测试的一行结论：崩在多大负载、此前最后健康负载；没崩时给最高健康吞吐
func breakpointLine(s reportStrings, bp *BreakpointResult) string {
	if bp == nil {
		return ""
	}
	if !bp.Broke {
		if bp.PeakGood == nil {
			return ""
		}
		return fmt.Sprintf(s.BpNone, bp.PeakGood.QPS, bp.PeakGood.VU)
	}
	var what string
	switch bp.Metric {
	case BreakpointMetricError:
		what = fmt.Sprintf(s.BpErr, bp.At.ErrRate*100)
	case BreakpointMetricP95:
		what = fmt.Sprintf(s.BpP95, bp.At.P95)
	default:
		what = s.BpStall
	}
	line := fmt.Sprintf(s.BpBroke, bp.At.Sec, bp.At.VU, what)
	if g := bp.LastGood; g != nil {
		line += fmt.Sprintf(s.BpLastGood, g.VU, g.QPS, g.P95)
	}
	if bp.Stopped {
		line += s.BpStopped
	}
	return line
}

// slowLine 最慢请求的一行结论：最慢那条是谁、多数慢在哪一段、是否集中在一个接口；没有样本时返回空串
func slowLine(s reportStrings, samples []SlowSample, v *SlowVerdict) string {
	if len(samples) == 0 {
		return ""
	}
	top := samples[0]
	name := top.API
	if name == "" {
		name = top.URL
	}
	trace := ""
	if top.TraceID != "" {
		trace = fmt.Sprintf(s.SlowTrace, top.TraceID)
	}
	parts := []string{fmt.Sprintf(s.SlowTop, slowMs(top.DurationMs), truncateRunes(name, 60), trace)}
	if v != nil && v.Phase != SlowPhaseUnknown {
		parts = append(parts, fmt.Sprintf(s.SlowPhase, v.PhaseCount, v.Total, s.SlowPhases[string(v.Phase)]))
	}
	if v != nil && v.API != "" {
		parts = append(parts, fmt.Sprintf(s.SlowAPI, v.APICount, v.Total, v.API))
	}
	return strings.Join(parts, s.CodesSep)
}

// errTimeMax 交付文档里最多列出的错误类型数
const errTimeMax = 3

// errTimeLine 错误时段的一行结论：前几类错误各自的形态、时段与峰值；没有时返回空串
func errTimeLine(s reportStrings, lanes []ErrorTimeline) string {
	parts := make([]string, 0, min(len(lanes), errTimeMax))
	for _, l := range lanes {
		if len(parts) == errTimeMax {
			break
		}
		kind := s.ErrKinds[string(l.Kind)]
		if kind == "" {
			continue
		}
		line := fmt.Sprintf(s.ErrTimeDetail, truncateRunes(l.Label(), 60), kind, l.FirstSec, l.LastSec, l.PeakPerSec)
		if l.FirstVU > 0 && l.Kind == ErrorKindLate {
			line += fmt.Sprintf(s.ErrTimeVU, l.FirstVU)
		}
		parts = append(parts, line)
	}
	return strings.Join(parts, s.CodesSep)
}

// driftLine 稳定性漂移的一行结论；没有可说的返回空串
func driftLine(s reportStrings, d *DriftResult) string {
	if d == nil {
		return ""
	}
	if len(d.Findings) == 0 {
		if d.ToSec-d.FromSec < driftStableSec {
			return ""
		}
		return fmt.Sprintf(s.DriftStable, (d.ToSec-d.FromSec+30)/60)
	}
	parts := make([]string, 0, len(d.Findings))
	for _, f := range d.Findings {
		switch f.Metric {
		case DriftMetricP95:
			parts = append(parts, fmt.Sprintf(s.DriftP95, f.From, f.To, f.ChangePct))
		case DriftMetricQPS:
			parts = append(parts, fmt.Sprintf(s.DriftQPS, f.From, f.To, f.ChangePct))
		default:
			parts = append(parts, fmt.Sprintf(s.DriftErr, f.From, f.To))
		}
	}
	return strings.Join(parts, s.CodesSep) + s.DriftAdvice
}

// goalStatusLabel 目标状态文案
//
// [EN] Localized goal status label.
func goalStatusLabel(goal *GoalResult, s reportStrings) string {
	if goal == nil {
		return s.GoalSkipped
	}
	switch goal.Status {
	case GoalStatusMet:
		return s.GoalMet
	case GoalStatusUnmet:
		return s.GoalUnmet
	default:
		return s.GoalSkipped
	}
}

// recommendations 由报告数据推导修复建议
//
// 建议来自可观测事实（未达标项、5xx、4xx、超时），不是泛泛而谈的模板话术
//
// [EN] Derives recommendations from observable facts: unmet criteria, 5xx/4xx and timeouts.
func recommendations(report *Report) []string {
	if report == nil {
		return nil
	}
	out := make([]string, 0, 4)
	if report.Goal != nil && report.Goal.Status == GoalStatusUnmet {
		for _, item := range report.Goal.Criteria {
			if !item.Passed {
				out = append(out, fmt.Sprintf("未达标项 %s %s（实际 %.2f）：优先排查该指标对应的瓶颈并回归验证",
					item.Metric, item.Condition, item.Actual))
			}
		}
	}
	serverErrors := uint64(0)
	clientErrors := uint64(0)
	for code, count := range report.StatusCodes {
		switch {
		case code >= 500:
			serverErrors += count
		case code >= 400:
			clientErrors += count
		}
	}
	if serverErrors > 0 {
		out = append(out, fmt.Sprintf("存在 %d 个 5xx 响应：检查服务端错误日志、资源水位与依赖超时", serverErrors))
	}
	if clientErrors > 0 {
		out = append(out, fmt.Sprintf("存在 %d 个 4xx 响应：核对用例参数、鉴权令牌与业务前置数据", clientErrors))
	}
	if len(report.Errors) > 0 {
		for msg, count := range report.Errors {
			lower := strings.ToLower(msg)
			if strings.Contains(lower, "timeout") || strings.Contains(msg, "超时") || strings.Contains(lower, "deadline") {
				out = append(out, fmt.Sprintf("出现 %d 次超时（%s）：检查连接池、超时配置与下游延迟", count, truncateRunes(msg, 60)))
				break
			}
		}
	}
	if len(out) == 0 {
		out = append(out, "本次压测未发现需要处理的异常，可保持当前配置并持续观测")
	}
	return out
}

// BuildMarkdownReport 生成交付级 Markdown 报告
//
// [EN] Builds a deliverable Markdown report.
func BuildMarkdownReport(report *Report, opts DeliverableOptions) string {
	lang, s := stringsFor(opts.Language)
	_ = lang
	if report == nil {
		report = &Report{}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", s.Title)
	fmt.Fprintf(&b, "| %s | %s |\n|---|---|\n", s.Project, fallbackText(opts.Project, "-"))
	fmt.Fprintf(&b, "| %s | %s |\n", s.Issuer, fallbackText(opts.Issuer, "-"))
	fmt.Fprintf(&b, "| %s | %s |\n", s.Operator, fallbackText(opts.Operator, "-"))
	fmt.Fprintf(&b, "| %s | %s |\n\n", s.GeneratedAt, time.Now().Format("2006-01-02 15:04:05"))

	// 执行环境与配置：说明本轮压测的 Worker 拓扑与 Master 配置
	fmt.Fprintf(&b, "## %s\n\n", s.ExecutionSection)
	fmt.Fprintf(&b, "| %s | %s |\n|---|---|\n", s.Metric, s.Actual)
	for _, row := range executionRows(report, s) {
		fmt.Fprintf(&b, "| %s | %s |\n", escapeMarkdown(row.Label), escapeMarkdown(row.Value))
	}
	b.WriteString("\n")

	// 摘要结论
	fmt.Fprintf(&b, "## %s\n\n", s.Summary)
	goalText := goalStatusLabel(report.Goal, s)
	if report.Goal != nil && report.Goal.Summary != "" {
		goalText += "：" + report.Goal.Summary
	}
	fmt.Fprintf(&b, "- %s：%s\n", s.GoalSection, goalText)
	if report.Aborted != nil {
		fmt.Fprintf(&b, "- %s：%s\n", s.VerdictAborted, report.Aborted.Reason)
	}
	if p := report.Pacing; p != nil && p.Insufficient {
		detail := fmt.Sprintf(s.PacingDetail, p.Dropped-p.WarmDropped, p.SteadyLateRate)
		if p.Scaled > 0 {
			detail += fmt.Sprintf(s.PacingScaled, p.Scaled)
		}
		fmt.Fprintf(&b, "- %s：%s\n", s.VerdictPacing, detail)
	}
	if line := rendezvousLine(s, report.Rendezvous); line != "" {
		fmt.Fprintf(&b, "- %s：%s\n", s.RendezvousLabel, line)
	}
	if line := cacheLine(s, report.Cache); line != "" {
		fmt.Fprintf(&b, "- %s：%s\n", s.CacheLabel, line)
	}
	if report.Execution != nil {
		if line := networkLine(s, report.Execution.Network); line != "" {
			fmt.Fprintf(&b, "- %s：%s\n", s.NetworkLabel, line)
		}
	}
	if p := report.Pacing; p != nil && p.Omission {
		fmt.Fprintf(&b, "- %s：%s\n", s.OmissionLabel,
			fmt.Sprintf(s.OmissionDetail, p.IntendedP99Ms, DurationMillis(report.P99Latency), p.HiddenP99Ms))
	}
	if g := report.Generator; g != nil && g.Overloaded {
		fmt.Fprintf(&b, "- %s：%s\n", s.VerdictGenerator, fmt.Sprintf(s.GeneratorDetail, g.CPUAvg, g.CPUMax, g.HotRate, g.MemMax))
	}
	if k := report.Knee; k != nil {
		fmt.Fprintf(&b, "- %s：%s\n", s.KneeLabel, kneeLine(s, k))
	}
	if line := targetLine(s, report.TargetMetrics); line != "" {
		fmt.Fprintf(&b, "- %s：%s\n", s.ServerMetrics, line)
	}
	if t := report.Transactions; t != nil {
		fmt.Fprintf(&b, "- %s：%s\n", s.TxnLabel, fmt.Sprintf(s.TxnDetail,
			t.Steps, t.Total, t.SuccessRate, t.TPS, t.AvgMs, t.P95Ms, t.P99Ms))
	}
	if sum, failed := SummarizeChecks(report.APIStats); sum != nil {
		line := fmt.Sprintf(s.ChecksDetail, sum.Rules, sum.Total, sum.PassRate)
		if len(failed) > 0 {
			line += fmt.Sprintf(s.ChecksWorst, failed[0].API, CheckLabel(failed[0].CheckKey), failed[0].Fail)
		}
		fmt.Fprintf(&b, "- %s：%s\n", s.ChecksLabel, line)
	}
	if c := report.Capacity; c != nil {
		var line string
		switch {
		case c.Retrograde:
			line = fmt.Sprintf(s.CapRetrograde, c.PeakVU, c.PeakQPS, c.MaxVU)
		case c.Extrapolated:
			line = fmt.Sprintf(s.CapExtrapolated, c.MaxVU, c.MaxQPS, c.PeakQPS)
		default:
			line = fmt.Sprintf(s.CapNearPeak, c.PeakVU, c.PeakQPS)
		}
		fmt.Fprintf(&b, "- %s：%s（USL R² %.2f）\n", s.CapLabel, line, c.R2)
	}
	if line := driftLine(s, report.Drift); line != "" {
		fmt.Fprintf(&b, "- %s：%s\n", s.DriftLabel, line)
	}
	if line := errTimeLine(s, report.ErrorTimeline); line != "" {
		fmt.Fprintf(&b, "- %s：%s\n", s.ErrTimeLabel, line)
	}
	if line := scenarioLine(s, report.Scenarios); line != "" {
		fmt.Fprintf(&b, "- %s：%s\n", s.ScnLabel, line)
	}
	if line := breakpointLine(s, report.Breakpoint); line != "" {
		fmt.Fprintf(&b, "- %s：%s\n", s.BpLabel, line)
	}
	if line := trendLine(s, report.RunTrend); line != "" {
		fmt.Fprintf(&b, "- %s：%s\n", s.TrendLabel, line)
	}
	if line := slowLine(s, report.SlowSamples, report.SlowVerdict); line != "" {
		fmt.Fprintf(&b, "- %s：%s\n", s.SlowLabel, line)
	}
	if bad := NodeIssuesOf(report.NodeStats); len(bad) > 0 {
		parts := make([]string, 0, len(bad))
		for _, n := range bad {
			issues := make([]string, 0, len(n.Issues))
			for _, i := range n.Issues {
				issues = append(issues, s.NodeIssues[i])
			}
			parts = append(parts, fmt.Sprintf(s.NodesDetail, n.ID, strings.Join(issues, s.CodesSep)))
		}
		fmt.Fprintf(&b, "- %s：%s\n", s.NodeIssueLabel, strings.Join(parts, s.NodesSep))
	}
	if bm := report.Bimodal; bm != nil {
		fmt.Fprintf(&b, "- %s：%s\n", s.BimodalLabel, fmt.Sprintf(s.BimodalDetail,
			bm.LowShare, BimodalRange(bm.LowFromMs, bm.LowToMs), bm.HighShare, BimodalRange(bm.HighFromMs, bm.HighToMs)))
	}
	if onsets := CodeOnsets(report.Timeseries); len(onsets) > 0 {
		parts := make([]string, 0, min(len(onsets), 5))
		for _, o := range onsets[:min(len(onsets), 5)] {
			parts = append(parts, fmt.Sprintf(s.CodesDetail, o.Code, o.AtSec, o.Total, o.PeakPerSec))
		}
		fmt.Fprintf(&b, "- %s：%s\n", s.CodesLabel, strings.Join(parts, s.CodesSep))
	}
	if n := report.Net; n != nil {
		fmt.Fprintf(&b, "- %s：%s\n", s.NetLabel, fmt.Sprintf(s.NetDetail,
			units.BytesSize(float64(n.RxBytes)), n.PeakRxBps*8/1e6, units.BytesSize(float64(n.TxBytes)), n.PeakTxBps*8/1e6))
	}
	fmt.Fprintf(&b, "- %s：%d\n", s.TotalRequests, report.TotalRequests)
	fmt.Fprintf(&b, "- %s：%.2f%%\n", s.SuccessRate, report.SuccessRate)
	fmt.Fprintf(&b, "- %s：%.2f\n", s.QPS, report.QPS)
	fmt.Fprintf(&b, "- %s：%s\n\n", s.P95, report.P95Latency)

	// 结论速览：人话版结论，先给判断与数字，再给归因与动作
	if narrative := HumanizeReport(report); narrative != nil && narrative.Headline != "" {
		b.WriteString("## 结论速览\n\n")
		fmt.Fprintf(&b, "- %s\n", narrative.Headline)
		for _, item := range narrative.Findings {
			fmt.Fprintf(&b, "- 发现：%s\n", item)
		}
		for _, item := range narrative.Attribution {
			fmt.Fprintf(&b, "- 归因：%s\n", item)
		}
		for _, item := range narrative.Actions {
			fmt.Fprintf(&b, "- 建议：%s\n", item)
		}
		b.WriteString("\n")
	}

	// 目标闸门
	if report.Goal != nil && len(report.Goal.Criteria) > 0 {
		fmt.Fprintf(&b, "## %s\n\n", s.GoalSection)
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n|---|---|---|---|\n", s.Metric, s.Condition, s.Actual, s.Verdict)
		for _, item := range report.Goal.Criteria {
			verdict := s.Passed
			if !item.Passed {
				verdict = s.Failed
			}
			fmt.Fprintf(&b, "| %s | %s | %.2f | %s |\n", item.Metric, item.Condition, item.Actual, verdict)
		}
		b.WriteString("\n")
	}

	// 核心指标
	fmt.Fprintf(&b, "## %s\n\n", s.MetricsSection)
	fmt.Fprintf(&b, "| %s | %s |\n|---|---|\n", s.Metric, s.Actual)
	fmt.Fprintf(&b, "| %s | %d |\n", s.TotalRequests, report.TotalRequests)
	fmt.Fprintf(&b, "| %s | %d |\n", s.FailedRequests, report.FailedRequests)
	fmt.Fprintf(&b, "| %s | %.2f%% |\n", s.SuccessRate, report.SuccessRate)
	fmt.Fprintf(&b, "| %s | %s |\n", s.AvgLatency, report.AvgLatency)
	fmt.Fprintf(&b, "| %s | %s |\n", s.P95, report.P95Latency)
	fmt.Fprintf(&b, "| %s | %s |\n", s.P99, report.P99Latency)
	for _, row := range apdexRows(report) {
		fmt.Fprintf(&b, "| %s | %s |\n", row.Label, escapeMarkdown(row.Value))
	}
	fmt.Fprintf(&b, "| %s | %.2f |\n", s.QPS, report.QPS)
	fmt.Fprintf(&b, "| %s | %s |\n\n", s.Duration, report.TotalTime)

	// 延迟分布
	fmt.Fprintf(&b, "## %s\n\n", s.LatencySection)
	fmt.Fprintf(&b, "| %s | %s |\n|---|---|\n", s.Metric, s.Actual)
	for _, row := range latencyRows(report, s) {
		fmt.Fprintf(&b, "| %s | %s |\n", row.Label, row.Value)
	}
	b.WriteString("\n")

	// 接口统计明细
	if len(report.APIStats) > 0 {
		fmt.Fprintf(&b, "## %s\n\n", s.APISection)
		headers := apiStatHeaders(s)
		fmt.Fprintf(&b, "| %s |\n", strings.Join(headers, " | "))
		fmt.Fprintf(&b, "|%s\n", strings.Repeat("---|", len(headers)))
		for _, row := range apiStatRows(report, s, 50) {
			escaped := make([]string, len(row))
			for i, cell := range row {
				escaped[i] = escapeMarkdown(cell)
			}
			fmt.Fprintf(&b, "| %s |\n", strings.Join(escaped, " | "))
		}
		b.WriteString("\n")
	}

	// 状态码分布
	if rows := statusCodeRows(report, s); len(rows) > 0 {
		fmt.Fprintf(&b, "## %s\n\n", s.StatusSection)
		fmt.Fprintf(&b, "| %s | %s | %s |\n|---|---|---|\n", s.StatusCodeLabel, s.Count, s.ShareLabel)
		for _, row := range rows {
			fmt.Fprintf(&b, "| %s | %s | %s |\n", row[0], row[1], row[2])
		}
		b.WriteString("\n")
	}

	// 错误统计
	if len(report.ErrorGroups) > 0 || len(report.Errors) > 0 {
		fmt.Fprintf(&b, "## %s\n\n", s.ErrorsSection)
		fmt.Fprintf(&b, "| %s | %s | %s |\n|---|---|---|\n", s.Error, s.Count, s.Example)
		if len(report.ErrorGroups) > 0 {
			for _, group := range report.ErrorGroups {
				fmt.Fprintf(&b, "| %s | %d | %s |\n", escapeMarkdown(group.Pattern), group.Count, escapeMarkdown(truncateRunes(group.Example, 80)))
			}
		} else {
			for msg, count := range report.Errors {
				fmt.Fprintf(&b, "| %s | %d | - |\n", escapeMarkdown(truncateRunes(msg, 80)), count)
			}
		}
		b.WriteString("\n")
	}

	// 失败证据
	if len(report.FailureSamples) > 0 {
		fmt.Fprintf(&b, "## %s\n\n", s.Evidence)
		limit := len(report.FailureSamples)
		if limit > 5 {
			limit = 5
		}
		for index := 0; index < limit; index++ {
			sample := report.FailureSamples[index]
			fmt.Fprintf(&b, "### #%d %s %s\n\n", index+1, sample.Method, sample.URL)
			fmt.Fprintf(&b, "- 状态码：%d；耗时：%s；trace_id：%s\n", sample.StatusCode, sample.Duration, fallbackText(sample.TraceID, "-"))
			if sample.ErrorMsg != "" {
				fmt.Fprintf(&b, "- 错误：%s\n", escapeMarkdown(sample.ErrorMsg))
			}
			if failed := FailedVerifications(sample); len(failed) > 0 {
				fmt.Fprintf(&b, "- 断言未通过：%s\n", escapeMarkdown(failed[0].Message))
			}
			if sample.Curl != "" {
				fmt.Fprintf(&b, "- %s：\n\n```bash\n%s\n```\n\n", s.ReproCommand, sample.Curl)
			}
		}
	}

	// 修复建议
	fmt.Fprintf(&b, "## %s\n\n", s.Advice)
	for _, item := range recommendations(report) {
		fmt.Fprintf(&b, "- %s\n", item)
	}
	b.WriteString("\n")

	// 附录
	fmt.Fprintf(&b, "## %s\n\n", s.Appendix)
	fmt.Fprintf(&b, "- RunID：%s\n", fallbackText(report.RunID, "-"))
	fmt.Fprintf(&b, "- 协议：%s；并发：%d\n", fallbackText(report.Protocol, "-"), report.Concurrency)
	fmt.Fprintf(&b, "- 跳过请求数：%d；生成时间：%s\n", report.SkippedRequests, time.Now().Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, "- 运行模式：%s\n", modeDisplay(report, s))
	return b.String()
}

// ExportDeliverable 导出交付级报告到目录，返回 Markdown 与 docx 路径
//
// [EN] Exports deliverable reports into dir and returns the Markdown and docx paths.
func ExportDeliverable(report *Report, dir string, opts DeliverableOptions) (string, string, error) {
	if report == nil {
		return "", "", fmt.Errorf("报告为空")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", fmt.Errorf("创建报告目录失败: %w", err)
	}
	mdPath := filepath.Join(dir, ArtifactMarkdown)
	if err := os.WriteFile(mdPath, []byte(BuildMarkdownReport(report, opts)), 0o644); err != nil {
		return "", "", fmt.Errorf("写入 Markdown 报告失败: %w", err)
	}
	docx, err := BuildDocxReport(report, opts)
	if err != nil {
		return "", "", err
	}
	docxPath := filepath.Join(dir, ArtifactDocx)
	if err := os.WriteFile(docxPath, docx, 0o644); err != nil {
		return "", "", fmt.Errorf("写入 docx 报告失败: %w", err)
	}
	pdf, err := BuildPDFReport(report, opts)
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(filepath.Join(dir, ArtifactPDF), pdf, 0o644); err != nil {
		return "", "", fmt.Errorf("写入 PDF 报告失败: %w", err)
	}
	return mdPath, docxPath, nil
}

// fallbackText 空值兜底
//
// [EN] Returns fallback when value is blank.
func fallbackText(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

// escapeMarkdown 转义表格里的竖线与换行
//
// [EN] Escapes pipes and newlines for Markdown tables.
func escapeMarkdown(value string) string {
	value = strings.ReplaceAll(value, "|", "\\|")
	value = strings.ReplaceAll(value, "\r", " ")
	return strings.ReplaceAll(value, "\n", " ")
}

// ============ 交付报告公共章节数据 ============

// kvPair 报告键值行
type kvPair struct {
	Label string
	Value string
}

// modeDisplay 运行模式可读文案
func modeDisplay(report *Report, s reportStrings) string {
	mode := string(report.RunMode)
	if report.Execution != nil && strings.TrimSpace(report.Execution.Mode) != "" {
		mode = report.Execution.Mode
	}
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "master":
		return s.ModeMaster
	case "cli", "file", "standalone", "":
		return s.ModeStandalone
	default:
		return mode
	}
}

// reportVerdict 报告闸门结论：文案与状态
func reportVerdict(report *Report, s reportStrings) (string, string) {
	if report == nil {
		return s.VerdictSkipped, "skipped"
	}
	// 熔断中止优先：压测没跑完，任何达标结论都不成立
	if report.Aborted != nil {
		return s.VerdictAborted, "fail"
	}
	if report.Goal != nil && report.Goal.Status == GoalStatusUnmet {
		return s.VerdictFail, "fail"
	}
	// 发压不足时达标结论不可信：延迟是在没压到目标速率的情况下测的
	if report.Pacing != nil && report.Pacing.Insufficient {
		return s.VerdictPacing, "fail"
	}
	// 压测机过载同理：延迟里混着压测机自身的排队
	if report.Generator != nil && report.Generator.Overloaded {
		return s.VerdictGenerator, "fail"
	}
	if report.Goal != nil && report.Goal.Status == GoalStatusMet {
		return s.VerdictPass, "pass"
	}
	return s.VerdictSkipped, "skipped"
}

// apdexRows Apdex 一行（报告带直方图时才有）
func apdexRows(report *Report) []kvPair {
	if report == nil || report.Apdex == nil {
		return nil
	}
	a := report.Apdex
	return []kvPair{{
		Label: "Apdex",
		Value: fmt.Sprintf("%.2f（T=%gms，%d/%d/%d）", a.Score, a.TMs, a.Satisfied, a.Tolerating, a.Frustrated),
	}}
}

// formatExecTime 执行时间格式化
func formatExecTime(value time.Time) string {
	if value.IsZero() {
		return "-"
	}
	return value.Format("2006-01-02 15:04:05")
}

// formatExecDuration 时长格式化，零值输出占位符
func formatExecDuration(value time.Duration) string {
	if value <= 0 {
		return "-"
	}
	return value.String()
}

// formatNodes 节点列表展示，过长时截断
func formatNodes(nodes []string) string {
	if len(nodes) == 0 {
		return "-"
	}
	limit := len(nodes)
	if limit > 12 {
		limit = 12
	}
	text := strings.Join(nodes[:limit], ", ")
	if len(nodes) > limit {
		text = fmt.Sprintf("%s 等共 %d 个节点", text, len(nodes))
	}
	return text
}

// executionRows 执行环境与 Master / Worker 配置行
func executionRows(report *Report, s reportStrings) []kvPair {
	rows := []kvPair{
		{Label: s.ModeLabel, Value: modeDisplay(report, s)},
	}
	exec := report.Execution
	if exec == nil {
		workers := report.Concurrency
		rows = append(rows,
			kvPair{Label: s.WorkersLabel, Value: fmt.Sprintf("%d", workers)},
			kvPair{Label: s.NodesLabel, Value: "1"},
			kvPair{Label: s.TargetLabel, Value: fallbackText(report.Protocol, "-")},
		)
		return rows
	}
	if exec.BinaryVersion != "" {
		rows = append(rows, kvPair{Label: s.BinaryVersion, Value: exec.BinaryVersion})
	}
	workers := exec.WorkerCount
	if workers == 0 {
		workers = report.Concurrency
	}
	rows = append(rows, kvPair{Label: s.WorkersLabel, Value: fmt.Sprintf("%d", workers)})
	if exec.NodeCount > 0 {
		rows = append(rows, kvPair{Label: s.NodesLabel, Value: fmt.Sprintf("%d", exec.NodeCount)})
	}
	if exec.WorkersPerNode > 0 {
		rows = append(rows, kvPair{Label: s.WorkersPerNode, Value: fmt.Sprintf("%d", exec.WorkersPerNode)})
	}
	if len(exec.Nodes) > 0 {
		rows = append(rows, kvPair{Label: s.NodesListLabel, Value: formatNodes(exec.Nodes)})
	}
	if exec.Target != "" || report.Protocol != "" {
		rows = append(rows, kvPair{Label: s.TargetLabel, Value: fallbackText(exec.Target, "-")})
	}
	if report.Protocol != "" {
		rows = append(rows, kvPair{Label: s.ProtocolLabel, Value: report.Protocol})
	}
	if exec.APICount > 0 {
		rows = append(rows, kvPair{Label: s.APICountLabel, Value: fmt.Sprintf("%d", exec.APICount)})
	}
	if exec.RampUp > 0 {
		rows = append(rows, kvPair{Label: s.RampUpLabel, Value: formatExecDuration(exec.RampUp)})
	}
	if exec.Timeout > 0 {
		rows = append(rows, kvPair{Label: s.TimeoutLabel, Value: formatExecDuration(exec.Timeout)})
	}
	if !exec.StartedAt.IsZero() {
		rows = append(rows, kvPair{Label: s.StartedLabel, Value: formatExecTime(exec.StartedAt)})
	}
	if !exec.CompletedAt.IsZero() {
		rows = append(rows, kvPair{Label: s.CompletedLabel, Value: formatExecTime(exec.CompletedAt)})
	}
	// 分布式 Master 配置项
	if exec.MasterHTTPPort > 0 || exec.MasterGRPCPort > 0 || exec.WorkersPerSlave > 0 || exec.MinSlaveCount > 0 || exec.MasterVersion != "" || exec.WorkerID > 0 {
		if exec.MasterVersion != "" {
			rows = append(rows, kvPair{Label: s.MasterVersion, Value: exec.MasterVersion})
		}
		if exec.MasterHTTPPort > 0 || exec.MasterGRPCPort > 0 {
			rows = append(rows, kvPair{Label: s.MasterListen, Value: fmt.Sprintf("HTTP :%d / gRPC :%d", exec.MasterHTTPPort, exec.MasterGRPCPort)})
		}
		if exec.WorkersPerSlave > 0 {
			rows = append(rows, kvPair{Label: s.WorkersPerSlave, Value: fmt.Sprintf("%d", exec.WorkersPerSlave)})
		}
		if exec.MinSlaveCount > 0 {
			rows = append(rows, kvPair{Label: s.MinSlaveLabel, Value: fmt.Sprintf("%d", exec.MinSlaveCount)})
		}
		if exec.WorkerID > 0 {
			rows = append(rows, kvPair{Label: "Worker ID", Value: fmt.Sprintf("%d", exec.WorkerID)})
		}
		if exec.HeartbeatInterval > 0 || exec.HeartbeatTimeout > 0 {
			rows = append(rows, kvPair{Label: s.HeartbeatLabel, Value: fmt.Sprintf("%s / %s",
				formatExecDuration(exec.HeartbeatInterval), formatExecDuration(exec.HeartbeatTimeout))})
		}
		if exec.MaxFailures > 0 {
			rows = append(rows, kvPair{Label: s.MaxFailuresLabel, Value: fmt.Sprintf("%d", exec.MaxFailures)})
		}
	}
	return rows
}

// pickNonEmpty 返回第一个非空字符串
func pickNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// latencyRows 延迟分布行
func latencyRows(report *Report, s reportStrings) []kvPair {
	return []kvPair{
		{Label: s.MinLatency, Value: report.MinLatency.String()},
		{Label: s.P50Label, Value: report.P50Latency.String()},
		{Label: s.P90Label, Value: report.P90Latency.String()},
		{Label: s.P95, Value: report.P95Latency.String()},
		{Label: s.P99, Value: report.P99Latency.String()},
		{Label: s.MaxLatency, Value: report.MaxLatency.String()},
		{Label: s.AvgLatency, Value: report.AvgLatency.String()},
	}
}

// apiStatHeaders 接口统计表头
func apiStatHeaders(s reportStrings) []string {
	return []string{s.APIName, s.MethodLabel, s.RequestsLabel, s.FailedRequests, s.SuccessRate, s.QPS, s.AvgLatency, s.P95, s.P99}
}

// apiStatRows 接口统计行，最多保留前 limit 条
func apiStatRows(report *Report, s reportStrings, limit int) [][]string {
	if report == nil || len(report.APIStats) == 0 {
		return nil
	}
	stats := append([]APIStat(nil), report.APIStats...)
	sort.SliceStable(stats, func(i, j int) bool { return stats[i].Requests > stats[j].Requests })
	if limit > 0 && len(stats) > limit {
		stats = stats[:limit]
	}
	rows := make([][]string, 0, len(stats))
	for _, item := range stats {
		name := pickNonEmpty(item.Name, item.URL, "-")
		rows = append(rows, []string{
			name,
			fallbackText(item.Method, "-"),
			fmt.Sprintf("%d", item.Requests),
			fmt.Sprintf("%d", item.Failed),
			fmt.Sprintf("%.2f%%", item.SuccessRate),
			fmt.Sprintf("%.2f", item.QPS),
			fmt.Sprintf("%.2f ms", item.AvgMs),
			fmt.Sprintf("%.2f ms", item.P95Ms),
			fmt.Sprintf("%.2f ms", item.P99Ms),
		})
	}
	return rows
}

// statusCodeRows 状态码分布行，按码值升序
func statusCodeRows(report *Report, s reportStrings) [][]string {
	if report == nil || len(report.StatusCodes) == 0 {
		return nil
	}
	codes := make([]int, 0, len(report.StatusCodes))
	for code := range report.StatusCodes {
		codes = append(codes, code)
	}
	sort.Ints(codes)
	rows := make([][]string, 0, len(codes))
	for _, code := range codes {
		count := report.StatusCodes[code]
		share := 0.0
		if report.TotalRequests > 0 {
			share = float64(count) * 100 / float64(report.TotalRequests)
		}
		rows = append(rows, []string{fmt.Sprintf("%d", code), fmt.Sprintf("%d", count), fmt.Sprintf("%.2f%%", share)})
	}
	return rows
}

// ============ docx（OOXML）生成 ============

// docxBuilder 最小可用的 OOXML 文档构建器
//
// 只依赖 archive/zip 与字符串模板：不引入第三方文档库，保持 CGO_ENABLED=0 可构建
//
// [EN] Minimal OOXML builder using only archive/zip and string templates.
type docxBuilder struct {
	body    strings.Builder
	strings reportStrings
	title   string
}

// addParagraph 追加普通段落（支持换行）
//
// [EN] Appends a normal paragraph, splitting on newlines.
func (d *docxBuilder) addParagraph(text string) {
	d.body.WriteString("<w:p>")
	for index, line := range strings.Split(text, "\n") {
		if index > 0 {
			d.body.WriteString("<w:r><w:br/></w:r>")
		}
		d.body.WriteString(`<w:r><w:t xml:space="preserve">` + xmlEscape(line) + `</w:t></w:r>`)
	}
	d.body.WriteString("</w:p>")
}

// addStyled 追加带样式的段落
//
// [EN] Appends a paragraph with a style id.
func (d *docxBuilder) addStyled(style, text string) {
	d.body.WriteString(`<w:p><w:pPr><w:pStyle w:val="` + style + `"/></w:pPr>` +
		`<w:r><w:t xml:space="preserve">` + xmlEscape(text) + `</w:t></w:r></w:p>`)
}

// addPageBreak 追加分页符
//
// [EN] Appends a page break.
func (d *docxBuilder) addPageBreak() {
	d.body.WriteString(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`)
}

// addTOC 追加目录域（Word 打开后右键更新即可生成页码）
//
// [EN] Appends a TOC field; Word updates page numbers on demand.
func (d *docxBuilder) addTOC() {
	d.body.WriteString(`<w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r>` +
		`<w:r><w:instrText xml:space="preserve">TOC \o "1-3" \h \z \u</w:instrText></w:r>` +
		`<w:r><w:fldChar w:fldCharType="separate"/></w:r>` +
		`<w:r><w:t xml:space="preserve">` + xmlEscape(d.strings.UpdateTOC) + `</w:t></w:r>` +
		`<w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`)
}

// addTable 追加表格：第一行为表头，带底色与边框
//
// [EN] Appends a table whose first row is a shaded header.
func (d *docxBuilder) addTable(rows [][]string) {
	d.addTableStyled(rows, true, "")
}

// addMetaTable 追加键值信息表：首列浅色底
//
// [EN] Appends a key/value metadata table with a shaded label column.
func (d *docxBuilder) addMetaTable(rows [][]string) {
	d.addTableStyled(rows, false, "F1F5F9")
}

// addTableStyled 追加表格实现
//
// [EN] Shared table renderer with header shading and cell padding.
func (d *docxBuilder) addTableStyled(rows [][]string, header bool, firstColFill string) {
	if len(rows) == 0 {
		return
	}
	columns := 0
	for _, row := range rows {
		if len(row) > columns {
			columns = len(row)
		}
	}
	if columns == 0 {
		columns = 1
	}
	colWidths := make([]int, columns)
	if columns == 2 && !header && firstColFill != "" {
		// 键值表：标签列窄、内容列宽
		colWidths[0], colWidths[1] = 2600, 6400
	} else {
		colWidth := 9000 / columns
		for i := range colWidths {
			colWidths[i] = colWidth
		}
	}
	d.body.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="9000" w:type="dxa"/>` +
		`<w:tblBorders><w:top w:val="single" w:sz="4" w:color="CBD5E1"/>` +
		`<w:left w:val="single" w:sz="4" w:color="CBD5E1"/>` +
		`<w:bottom w:val="single" w:sz="4" w:color="CBD5E1"/>` +
		`<w:right w:val="single" w:sz="4" w:color="CBD5E1"/>` +
		`<w:insideH w:val="single" w:sz="4" w:color="CBD5E1"/>` +
		`<w:insideV w:val="single" w:sz="4" w:color="CBD5E1"/></w:tblBorders>` +
		`<w:tblLayout w:type="fixed"/>` +
		`<w:tblCellMar><w:top w:w="90" w:type="dxa"/><w:left w:w="120" w:type="dxa"/>` +
		`<w:bottom w:w="90" w:type="dxa"/><w:right w:w="120" w:type="dxa"/></w:tblCellMar></w:tblPr>`)
	d.body.WriteString("<w:tblGrid>")
	for i := 0; i < columns; i++ {
		d.body.WriteString(`<w:gridCol w:w="` + fmt.Sprintf("%d", colWidths[i]) + `"/>`)
	}
	d.body.WriteString("</w:tblGrid>")
	for rowIndex, row := range rows {
		isHeader := header && rowIndex == 0
		d.body.WriteString("<w:tr>")
		if isHeader {
			d.body.WriteString("<w:trPr><w:tblHeader/><w:cantSplit/></w:trPr>")
		}
		for col := 0; col < columns; col++ {
			cell := ""
			if col < len(row) {
				cell = row[col]
			}
			fill := ""
			if isHeader {
				fill = "DCE6F1"
			} else if col == 0 && firstColFill != "" {
				fill = firstColFill
			}
			d.body.WriteString(`<w:tc><w:tcPr><w:tcW w:w="` + fmt.Sprintf("%d", colWidths[col]) + `" w:type="dxa"/>`)
			if fill != "" {
				d.body.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="` + fill + `"/>`)
			}
			d.body.WriteString("</w:tcPr><w:p><w:pPr><w:spacing w:before=\"30\" w:after=\"30\"/></w:pPr>")
			if isHeader {
				d.body.WriteString(`<w:r><w:rPr><w:b/><w:color w:val="16324F"/><w:sz w:val="19"/></w:rPr><w:t xml:space="preserve">` + xmlEscape(cell) + `</w:t></w:r>`)
			} else if col == 0 && firstColFill != "" {
				d.body.WriteString(`<w:r><w:rPr><w:b/><w:color w:val="334155"/><w:sz w:val="19"/></w:rPr><w:t xml:space="preserve">` + xmlEscape(cell) + `</w:t></w:r>`)
			} else {
				d.body.WriteString(`<w:r><w:rPr><w:sz w:val="19"/></w:rPr><w:t xml:space="preserve">` + xmlEscape(cell) + `</w:t></w:r>`)
			}
			d.body.WriteString("</w:p></w:tc>")
		}
		d.body.WriteString("</w:tr>")
	}
	d.body.WriteString("</w:tbl>")
	// 表格后补一个空段落，避免两张表粘连
	d.body.WriteString("<w:p/>")
}

// addBanner 追加结论横幅：通过/未通过用不同底色
//
// [EN] Appends a verdict banner with status-specific fill color.
func (d *docxBuilder) addBanner(text, status string) {
	fill, color := "F1F5F9", "334155"
	switch status {
	case "pass":
		fill, color = "DCFCE7", "166534"
	case "fail":
		fill, color = "FEE2E2", "991B1B"
	}
	d.body.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="9000" w:type="dxa"/>` +
		`<w:tblBorders><w:top w:val="single" w:sz="4" w:color="` + color + `"/>` +
		`<w:left w:val="single" w:sz="4" w:color="` + color + `"/>` +
		`<w:bottom w:val="single" w:sz="4" w:color="` + color + `"/>` +
		`<w:right w:val="single" w:sz="4" w:color="` + color + `"/></w:tblBorders>` +
		`<w:tblLayout w:type="fixed"/>` +
		`<w:tblCellMar><w:top w:w="160" w:type="dxa"/><w:left w:w="200" w:type="dxa"/>` +
		`<w:bottom w:w="160" w:type="dxa"/><w:right w:w="200" w:type="dxa"/></w:tblCellMar></w:tblPr>` +
		`<w:tblGrid><w:gridCol w:w="9000"/></w:tblGrid><w:tr><w:tc><w:tcPr><w:tcW w:w="9000" w:type="dxa"/>` +
		`<w:shd w:val="clear" w:color="auto" w:fill="` + fill + `"/></w:tcPr><w:p>` +
		`<w:pPr><w:spacing w:before="40" w:after="40"/></w:pPr>` +
		`<w:r><w:rPr><w:b/><w:color w:val="` + color + `"/><w:sz w:val="22"/></w:rPr>` +
		`<w:t xml:space="preserve">` + xmlEscape(text) + `</w:t></w:r></w:p></w:tc></w:tr></w:tbl><w:p/>`)
}

// BuildDocxReport 生成 docx 报告字节
//
// 结构：封面 → 目录 → 摘要 → 目标闸门 → 核心指标 → 错误统计 → 失败证据 → 修复建议 → 附录；
// 页脚带页码域
//
// [EN] Builds the docx bytes: cover, TOC, summary, goal, metrics, errors, evidence, advice, appendix.
func BuildDocxReport(report *Report, opts DeliverableOptions) ([]byte, error) {
	if report == nil {
		return nil, fmt.Errorf("报告为空")
	}
	_, s := stringsFor(opts.Language)
	title := s.Title
	d := &docxBuilder{strings: s, title: title}

	// 封面
	d.addStyled("Title", title)
	d.addStyled("Subtitle", s.CoverSubtitle)
	d.addParagraph("")
	verdictText, verdictStatus := reportVerdict(report, s)
	goalText := goalStatusLabel(report.Goal, s)
	if report.Goal != nil && report.Goal.Summary != "" {
		goalText += "：" + report.Goal.Summary
	}
	d.addBanner(verdictText+" · "+goalText, verdictStatus)
	d.addMetaTable([][]string{
		{s.Project, fallbackText(opts.Project, "-")},
		{s.Issuer, fallbackText(opts.Issuer, "-")},
		{s.Operator, fallbackText(opts.Operator, "-")},
		{s.GeneratedAt, time.Now().Format("2006-01-02 15:04:05")},
		{"RunID", fallbackText(report.RunID, "-")},
		{s.ModeLabel, modeDisplay(report, s)},
	})
	d.addPageBreak()
	d.addStyled("Heading1", s.Summary+" / 目录")
	d.addTOC()
	d.addPageBreak()

	// 摘要结论
	d.addStyled("Heading1", s.Summary)
	d.addParagraph(fmt.Sprintf("%s：%s", s.GoalSection, goalText))
	d.addParagraph(fmt.Sprintf("%s：%d    %s：%.2f%%    %s：%.2f    %s：%s",
		s.TotalRequests, report.TotalRequests, s.SuccessRate, report.SuccessRate,
		s.QPS, report.QPS, s.P95, report.P95Latency))

	// 执行环境与配置
	d.addStyled("Heading1", s.ExecutionSection)
	execRows := make([][]string, 0)
	for _, row := range executionRows(report, s) {
		execRows = append(execRows, []string{row.Label, row.Value})
	}
	d.addMetaTable(execRows)

	// 目标闸门
	if report.Goal != nil && len(report.Goal.Criteria) > 0 {
		d.addStyled("Heading1", s.GoalSection)
		rows := [][]string{{s.Metric, s.Condition, s.Actual, s.Verdict}}
		for _, item := range report.Goal.Criteria {
			verdict := s.Passed
			if !item.Passed {
				verdict = s.Failed
			}
			rows = append(rows, []string{item.Metric, item.Condition, fmt.Sprintf("%.2f", item.Actual), verdict})
		}
		d.addTable(rows)
	}

	// 核心指标
	d.addStyled("Heading1", s.MetricsSection)
	metricRows := [][]string{
		{s.Metric, s.Actual},
		{s.TotalRequests, fmt.Sprintf("%d", report.TotalRequests)},
		{s.FailedRequests, fmt.Sprintf("%d", report.FailedRequests)},
		{s.SuccessRate, fmt.Sprintf("%.2f%%", report.SuccessRate)},
		{s.AvgLatency, report.AvgLatency.String()},
		{s.P95, report.P95Latency.String()},
		{s.P99, report.P99Latency.String()},
		{s.QPS, fmt.Sprintf("%.2f", report.QPS)},
		{s.Duration, report.TotalTime.String()},
	}
	for _, row := range apdexRows(report) {
		metricRows = append(metricRows, []string{row.Label, row.Value})
	}
	d.addTable(metricRows)

	// 延迟分布
	d.addStyled("Heading1", s.LatencySection)
	latRows := make([][]string, 0)
	for _, row := range latencyRows(report, s) {
		latRows = append(latRows, []string{row.Label, row.Value})
	}
	d.addMetaTable(latRows)

	// 接口统计明细
	if len(report.APIStats) > 0 {
		d.addStyled("Heading1", s.APISection)
		rows := [][]string{apiStatHeaders(s)}
		rows = append(rows, apiStatRows(report, s, 50)...)
		d.addTable(rows)
	}

	// 状态码分布
	if rows := statusCodeRows(report, s); len(rows) > 0 {
		d.addStyled("Heading1", s.StatusSection)
		table := [][]string{{s.StatusCodeLabel, s.Count, s.ShareLabel}}
		table = append(table, rows...)
		d.addTable(table)
	}

	// 错误统计
	if len(report.ErrorGroups) > 0 || len(report.Errors) > 0 {
		d.addStyled("Heading1", s.ErrorsSection)
		rows := [][]string{{s.Error, s.Count, s.Example}}
		if len(report.ErrorGroups) > 0 {
			for _, group := range report.ErrorGroups {
				rows = append(rows, []string{group.Pattern, fmt.Sprintf("%d", group.Count), truncateRunes(group.Example, 80)})
			}
		} else {
			for msg, count := range report.Errors {
				rows = append(rows, []string{truncateRunes(msg, 80), fmt.Sprintf("%d", count), "-"})
			}
		}
		d.addTable(rows)
	}

	// 失败证据
	if len(report.FailureSamples) > 0 {
		d.addStyled("Heading1", s.Evidence)
		limit := len(report.FailureSamples)
		if limit > 5 {
			limit = 5
		}
		for index := 0; index < limit; index++ {
			sample := report.FailureSamples[index]
			d.addStyled("Heading2", fmt.Sprintf("#%d %s %s", index+1, sample.Method, sample.URL))
			d.addParagraph(fmt.Sprintf("状态码：%d；耗时：%s；trace_id：%s",
				sample.StatusCode, sample.Duration, fallbackText(sample.TraceID, "-")))
			if sample.ErrorMsg != "" {
				d.addParagraph("错误：" + sample.ErrorMsg)
			}
			if failed := FailedVerifications(sample); len(failed) > 0 {
				d.addParagraph("断言未通过：" + failed[0].Message)
			}
			if sample.Curl != "" {
				d.addParagraph(s.ReproCommand + "：")
				d.addParagraph(sample.Curl)
			}
		}
	}

	// 修复建议
	d.addStyled("Heading1", s.Advice)
	for _, item := range recommendations(report) {
		d.addParagraph("• " + item)
	}

	// 附录
	d.addStyled("Heading1", s.Appendix)
	d.addParagraph(fmt.Sprintf("RunID：%s；协议：%s；并发：%d",
		fallbackText(report.RunID, "-"), fallbackText(report.Protocol, "-"), report.Concurrency))

	documentXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" ` +
		`xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><w:body>` +
		d.body.String() +
		`<w:sectPr><w:footerReference w:type="default" r:id="rId2"/>` +
		`<w:pgSz w:w="11906" w:h="16838"/>` +
		`<w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440"/></w:sectPr>` +
		`</w:body></w:document>`

	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>` +
			`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>` +
			`<Override PartName="/word/footer1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/>` +
			`<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/>` +
			`<Override PartName="/docProps/app.xml" ContentType="application/vnd.openxmlformats-officedocument.extended-properties+xml"/>` +
			`</Types>`,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>` +
			`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/>` +
			`<Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/extended-properties" Target="docProps/app.xml"/>` +
			`</Relationships>`,
		"word/_rels/document.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>` +
			`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer" Target="footer1.xml"/>` +
			`</Relationships>`,
		"word/document.xml": documentXML,
		"word/styles.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
			`<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:eastAsia="Microsoft YaHei"/><w:color w:val="1F2937"/><w:sz w:val="21"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="100" w:line="276" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>` +
			`<w:style w:type="paragraph" w:styleId="Normal" w:default="1"><w:name w:val="Normal"/></w:style>` +
			`<w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/><w:pPr><w:jc w:val="center"/><w:spacing w:before="1800" w:after="180"/></w:pPr><w:rPr><w:b/><w:color w:val="16324F"/><w:sz w:val="56"/></w:rPr></w:style>` +
			`<w:style w:type="paragraph" w:styleId="Subtitle"><w:name w:val="Subtitle"/><w:pPr><w:jc w:val="center"/><w:spacing w:after="480"/></w:pPr><w:rPr><w:color w:val="64748B"/><w:sz w:val="24"/></w:rPr></w:style>` +
			`<w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:pPr><w:spacing w:before="420" w:after="180"/><w:pBdr><w:bottom w:val="single" w:sz="8" w:space="4" w:color="16324F"/></w:pBdr><w:outlineLvl w:val="0"/></w:pPr><w:rPr><w:b/><w:color w:val="16324F"/><w:sz w:val="30"/></w:rPr></w:style>` +
			`<w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/><w:pPr><w:spacing w:before="260" w:after="120"/><w:outlineLvl w:val="1"/></w:pPr><w:rPr><w:b/><w:color w:val="1D4E89"/><w:sz w:val="24"/></w:rPr></w:style>` +
			`</w:styles>`,
		"word/footer1.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<w:ftr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
			`<w:p><w:pPr><w:jc w:val="center"/></w:pPr>` +
			`<w:r><w:rPr><w:color w:val="64748B"/></w:rPr><w:t xml:space="preserve">` + xmlEscape(s.PageFooter) + ` · </w:t></w:r>` +
			`<w:r><w:fldChar w:fldCharType="begin"/></w:r>` +
			`<w:r><w:instrText xml:space="preserve">PAGE</w:instrText></w:r>` +
			`<w:r><w:fldChar w:fldCharType="end"/></w:r>` +
			`<w:r><w:rPr><w:color w:val="64748B"/></w:rPr><w:t xml:space="preserve"> / </w:t></w:r>` +
			`<w:r><w:fldChar w:fldCharType="begin"/></w:r>` +
			`<w:r><w:instrText xml:space="preserve">NUMPAGES</w:instrText></w:r>` +
			`<w:r><w:fldChar w:fldCharType="end"/></w:r></w:p></w:ftr>`,
		"docProps/core.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" ` +
			`xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" ` +
			`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
			`<dc:title>` + xmlEscape(title) + `</dc:title>` +
			`<dc:creator>` + xmlEscape(fallbackText(opts.Operator, "go-stress")) + `</dc:creator>` +
			`</cp:coreProperties>`,
		"docProps/app.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties">` +
			`<Application>go-stress</Application></Properties>`,
	}

	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	order := []string{
		"[Content_Types].xml", "_rels/.rels", "word/_rels/document.xml.rels",
		"word/document.xml", "word/styles.xml", "word/footer1.xml",
		"docProps/core.xml", "docProps/app.xml",
	}
	for _, name := range order {
		writer, err := archive.Create(name)
		if err != nil {
			return nil, fmt.Errorf("写入 docx 失败: %w", err)
		}
		if _, err := writer.Write([]byte(files[name])); err != nil {
			return nil, fmt.Errorf("写入 docx 内容失败: %w", err)
		}
	}
	if err := archive.Close(); err != nil {
		return nil, fmt.Errorf("打包 docx 失败: %w", err)
	}
	return buf.Bytes(), nil
}

// ============ PDF 生成（纯 Go，无 CGO / 第三方库） ============

// PDF 版面与配色常量
const (
	pdfPageWidth    = 595.28
	pdfPageHeight   = 841.89
	pdfMarginX      = 42.0
	pdfMarginTop    = 56.0
	pdfMarginBottom = 52.0
)

// pdfColor PDF 颜色（0-1 浮点）
type pdfColor struct {
	r, g, b float64
}

var (
	pdfNavy      = pdfColor{0.086, 0.196, 0.310}
	pdfBlue      = pdfColor{0.114, 0.306, 0.537}
	pdfAccent    = pdfColor{0.851, 0.620, 0.239}
	pdfInk       = pdfColor{0.122, 0.161, 0.212}
	pdfMuted     = pdfColor{0.392, 0.455, 0.545}
	pdfLineColor = pdfColor{0.804, 0.835, 0.875}
	pdfLightFill = pdfColor{0.945, 0.961, 0.980}
	pdfHeadFill  = pdfColor{0.863, 0.902, 0.945}
	pdfZebraFill = pdfColor{0.976, 0.980, 0.988}
	pdfWhite     = pdfColor{1, 1, 1}
	pdfCoverSub  = pdfColor{0.835, 0.882, 0.925}
	pdfGreen     = pdfColor{0.086, 0.396, 0.204}
	pdfGreenBg   = pdfColor{0.863, 0.988, 0.906}
	pdfRed       = pdfColor{0.600, 0.106, 0.106}
	pdfRedBg     = pdfColor{0.996, 0.886, 0.886}
)

func (c pdfColor) fill() string {
	return fmt.Sprintf("%.3f %.3f %.3f rg", c.r, c.g, c.b)
}

func (c pdfColor) stroke() string {
	return fmt.Sprintf("%.3f %.3f %.3f RG", c.r, c.g, c.b)
}

// pdfPage 单页内容流
type pdfPage struct {
	content strings.Builder
}

// pdfDoc PDF 文档构建器：以 top-down 坐标排版，输出时转换为 PDF 坐标
type pdfDoc struct {
	pages        []*pdfPage
	page         *pdfPage
	width        float64
	height       float64
	marginX      float64
	marginTop    float64
	marginBottom float64
	y            float64
	s            reportStrings
	report       *Report
	opts         DeliverableOptions
}

func (d *pdfDoc) contentWidth() float64 {
	return d.width - 2*d.marginX
}

func (d *pdfDoc) emit(format string, args ...any) {
	fmt.Fprintf(&d.page.content, format, args...)
	d.page.content.WriteByte('\n')
}

// newPage 新建页面并重置光标
func (d *pdfDoc) newPage() {
	page := &pdfPage{}
	d.pages = append(d.pages, page)
	d.page = page
	d.y = d.marginTop
}

// ensureSpace 剩余空间不足时自动换页
func (d *pdfDoc) ensureSpace(height float64) {
	if d.page == nil {
		d.newPage()
		return
	}
	if d.y+height > d.height-d.marginBottom {
		d.newPage()
	}
}

// rect 绘制矩形（可填充、可描边）
func (d *pdfDoc) rect(x, top, w, h float64, fill, stroke *pdfColor) {
	if w <= 0 || h <= 0 {
		return
	}
	y := d.height - top - h
	d.emit("q")
	if fill != nil {
		d.emit("%s", fill.fill())
		d.emit("%.2f %.2f %.2f %.2f re f", x, y, w, h)
	}
	if stroke != nil {
		d.emit("%s 0.6 w %.2f %.2f %.2f %.2f re S", stroke.stroke(), x, y, w, h)
	}
	d.emit("Q")
}

// line 绘制线段
func (d *pdfDoc) line(x1, top1, x2, top2 float64, color pdfColor, width float64) {
	y1 := d.height - top1
	y2 := d.height - top2
	d.emit("q %s %.2f w %.2f %.2f m %.2f %.2f l S Q", color.stroke(), width, x1, y1, x2, y2)
}

// pdfHex UTF-16BE 十六进制字符串，配合 UniGB-UCS2-H 编码输出中文
func pdfHex(text string) string {
	var b strings.Builder
	for _, r := range text {
		if r > 0xFFFF {
			r -= 0x10000
			hi := 0xD800 + (r >> 10)
			lo := 0xDC00 + (r & 0x3FF)
			fmt.Fprintf(&b, "%04X%04X", hi, lo)
			continue
		}
		fmt.Fprintf(&b, "%04X", r)
	}
	return b.String()
}

// pdfGlyphReplacer 替换标准中文字体里易缺字的符号
var pdfGlyphReplacer = strings.NewReplacer(
	"·", " | ",
	"•", "-",
	"–", "-",
	"—", "-",
	"→", "->",
)

// pdfSafeText 输出前替换缺字字符
func pdfSafeText(text string) string {
	return pdfGlyphReplacer.Replace(text)
}

// pdfRuneAdvance 单字符宽度估算（单位 em）
func pdfRuneAdvance(r rune) float64 {
	switch {
	case r == '\t':
		return 2
	case r >= 0x2E80:
		return 1
	case r == ' ':
		return 0.32
	case strings.ContainsRune("ilI.,:;'|!()[]{}/\\", r):
		return 0.32
	default:
		return 0.56
	}
}

func pdfTextWidth(text string, size float64) float64 {
	width := 0.0
	for _, r := range pdfSafeText(text) {
		width += pdfRuneAdvance(r) * size
	}
	return width
}

// wrapPDFText 按宽度折行（中英文混排按字符宽度估算）
func wrapPDFText(text string, maxWidth, size float64, maxLines int) []string {
	text = pdfSafeText(strings.ReplaceAll(text, "\r", ""))
	var lines []string
	for _, para := range strings.Split(text, "\n") {
		if para == "" {
			lines = append(lines, "")
			continue
		}
		var cur strings.Builder
		curWidth := 0.0
		for _, r := range para {
			advance := pdfRuneAdvance(r) * size
			if curWidth+advance > maxWidth && cur.Len() > 0 {
				lines = append(lines, cur.String())
				cur.Reset()
				curWidth = 0
			}
			cur.WriteRune(r)
			curWidth += advance
		}
		lines = append(lines, cur.String())
	}
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = fitPDFLine(lines[maxLines-1]+"…", maxWidth, size)
	}
	return lines
}

// fitPDFLine 截断单行并追加省略号
func fitPDFLine(line string, maxWidth, size float64) string {
	ellipsis := "…"
	if pdfTextWidth(line, size) <= maxWidth {
		return line
	}
	runes := []rune(line)
	for len(runes) > 0 {
		runes = runes[:len(runes)-1]
		candidate := string(runes) + ellipsis
		if pdfTextWidth(candidate, size) <= maxWidth {
			return candidate
		}
	}
	return ellipsis
}

// text 在指定位置绘制文本（top 为文字顶部）
func (d *pdfDoc) text(x, top, size float64, color pdfColor, text string) {
	if text == "" {
		return
	}
	text = pdfSafeText(text)
	baseline := d.height - (top + size*0.82)
	d.emit("BT /F1 %.2f Tf %s 1 0 0 1 %.2f %.2f Tm <%s> Tj ET", size, color.fill(), x, baseline, pdfHex(text))
}

func (d *pdfDoc) textRight(xRight, top, size float64, color pdfColor, text string) {
	d.text(xRight-pdfTextWidth(text, size), top, size, color, text)
}

// heading 一级标题：左侧色条 + 下划线
func (d *pdfDoc) heading(text string) {
	if d.y > d.marginTop {
		d.y += 10
	}
	// 预留标题 + 表头 + 首行的空间，避免标题孤立在页尾
	d.ensureSpace(96)
	d.rect(d.marginX, d.y+2, 4, 16, &pdfNavy, nil)
	d.text(d.marginX+12, d.y, 14.5, pdfNavy, text)
	d.line(d.marginX, d.y+26, d.width-d.marginX, d.y+26, pdfLineColor, 0.7)
	d.y += 38
}

// subheading 二级标题
func (d *pdfDoc) subheading(text string) {
	d.ensureSpace(26)
	d.text(d.marginX, d.y, 10.2, pdfBlue, text)
	d.y += 17
}

// paragraph 正文段落，自动折行与分页
func (d *pdfDoc) paragraph(text, colorName string) {
	color := pdfInk
	if colorName == "muted" {
		color = pdfMuted
	}
	for _, line := range wrapPDFText(text, d.contentWidth(), 9.5, 0) {
		d.ensureSpace(14)
		d.text(d.marginX, d.y, 9.5, color, line)
		d.y += 14.5
	}
	d.y += 4
}

// bullets 项目符号列表
func (d *pdfDoc) bullets(items []string) {
	const indent = 14.0
	for _, item := range items {
		lines := wrapPDFText(item, d.contentWidth()-indent, 9.5, 0)
		for i, line := range lines {
			d.ensureSpace(14)
			if i == 0 {
				// 用矢量小方块代替项目符号，避免标准中文字体缺字
				d.rect(d.marginX+2, d.y+4.2, 3.2, 3.2, &pdfBlue, nil)
			}
			d.text(d.marginX+indent, d.y, 9.5, pdfInk, line)
			d.y += 14.5
		}
	}
	d.y += 4
}

// normalizeWeights 归一化列宽权重
func normalizeWeights(weights []float64, columns int) []float64 {
	out := make([]float64, columns)
	sum := 0.0
	for i := 0; i < columns; i++ {
		weight := 1.0
		if i < len(weights) && weights[i] > 0 {
			weight = weights[i]
		}
		out[i] = weight
		sum += weight
	}
	for i := range out {
		out[i] /= sum
	}
	return out
}

// table 通用表格：支持表头、斑马纹、首列底色与自动分页重复表头
func (d *pdfDoc) table(headers []string, rows [][]string, weights []float64, header bool, labelCol bool, fontSize float64) {
	if len(rows) == 0 && len(headers) == 0 {
		return
	}
	columns := len(headers)
	for _, row := range rows {
		if len(row) > columns {
			columns = len(row)
		}
	}
	if columns == 0 {
		return
	}
	ratio := normalizeWeights(weights, columns)
	widths := make([]float64, columns)
	for i, r := range ratio {
		widths[i] = d.contentWidth() * r
	}
	lineH := fontSize * 1.4
	padX, padY := 5.0, 4.5
	maxCellLines := 7
	wrapRow := func(row []string) ([][]string, float64) {
		cells := make([][]string, columns)
		maxLines := 1
		for c := 0; c < columns; c++ {
			value := ""
			if c < len(row) {
				value = row[c]
			}
			lines := wrapPDFText(value, widths[c]-2*padX, fontSize, maxCellLines)
			if len(lines) == 0 {
				lines = []string{""}
			}
			cells[c] = lines
			if len(lines) > maxLines {
				maxLines = len(lines)
			}
		}
		return cells, float64(maxLines)*lineH + 2*padY
	}
	drawRow := func(cells [][]string, height float64, fill *pdfColor, labelFill *pdfColor, textColor pdfColor) {
		d.rect(d.marginX, d.y, d.contentWidth(), height, fill, nil)
		if labelFill != nil {
			d.rect(d.marginX, d.y, widths[0], height, labelFill, nil)
		}
		x := d.marginX
		for c, lines := range cells {
			for li, line := range lines {
				d.text(x+padX, d.y+padY+float64(li)*lineH, fontSize, textColor, line)
			}
			x += widths[c]
		}
		d.line(d.marginX, d.y, d.marginX+d.contentWidth(), d.y, pdfLineColor, 0.5)
		d.line(d.marginX, d.y+height, d.marginX+d.contentWidth(), d.y+height, pdfLineColor, 0.5)
		x = d.marginX
		d.line(x, d.y, x, d.y+height, pdfLineColor, 0.5)
		for c := 0; c < columns; c++ {
			x += widths[c]
			d.line(x, d.y, x, d.y+height, pdfLineColor, 0.5)
		}
		d.y += height
	}
	var headCells [][]string
	headHeight := 0.0
	if header && len(headers) > 0 {
		headCells, headHeight = wrapRow(headers)
		d.ensureSpace(headHeight + lineH*2 + 2*padY)
		drawRow(headCells, headHeight, &pdfHeadFill, nil, pdfNavy)
	}
	d.ensureSpace(lineH + 2*padY)
	for index, row := range rows {
		cells, height := wrapRow(row)
		if d.y+height > d.height-d.marginBottom {
			d.newPage()
			if headCells != nil {
				drawRow(headCells, headHeight, &pdfHeadFill, nil, pdfNavy)
			}
		}
		fill := pdfWhite
		if index%2 == 1 {
			fill = pdfZebraFill
		}
		var labelFill *pdfColor
		if labelCol {
			labelFill = &pdfLightFill
		}
		drawRow(cells, height, &fill, labelFill, pdfInk)
	}
	d.y += 12
}

// kvTable 键值对表格
func (d *pdfDoc) kvTable(rows []kvPair) {
	if len(rows) == 0 {
		return
	}
	data := make([][]string, 0, len(rows))
	for _, row := range rows {
		data = append(data, []string{row.Label, row.Value})
	}
	d.table(nil, data, []float64{0.28, 0.72}, false, true, 8.8)
}

// cover 封面：深色页头、结论横幅、核心指标卡片与报告信息
func (d *pdfDoc) cover(report *Report, opts DeliverableOptions) {
	d.newPage()
	d.rect(0, 0, d.width, 252, &pdfNavy, nil)
	d.rect(0, 252, d.width, 5, &pdfAccent, nil)
	d.text(48, 62, 8.2, pdfCoverSub, "GO-STRESS  ·  PERFORMANCE TEST REPORT")
	d.text(48, 104, 27, pdfWhite, d.s.Title)
	d.text(48, 154, 11.5, pdfCoverSub, d.s.CoverSubtitle)
	d.text(48, 204, 8.5, pdfCoverSub, fmt.Sprintf("RunID  %s", fallbackText(report.RunID, "-")))
	d.text(340, 204, 8.5, pdfCoverSub, "Generated  "+time.Now().Format("2006-01-02 15:04"))

	d.y = 288
	verdict, status := reportVerdict(report, d.s)
	fg, bg := pdfMuted, pdfLightFill
	switch status {
	case "pass":
		fg, bg = pdfGreen, pdfGreenBg
	case "fail":
		fg, bg = pdfRed, pdfRedBg
	}
	bannerText := verdict
	if report.Goal != nil && report.Goal.Summary != "" {
		bannerText += "  ·  " + report.Goal.Summary
	}
	d.rect(d.marginX, d.y, d.contentWidth(), 40, &bg, nil)
	d.rect(d.marginX, d.y, 4, 40, &fg, nil)
	d.text(d.marginX+16, d.y+11, 12.5, fg, bannerText)
	d.y += 56

	workers := report.Concurrency
	if report.Execution != nil && report.Execution.WorkerCount > 0 {
		workers = report.Execution.WorkerCount
	}
	cards := []struct{ label, value string }{
		{d.s.TotalRequests, fmt.Sprintf("%d", report.TotalRequests)},
		{d.s.SuccessRate, fmt.Sprintf("%.2f%%", report.SuccessRate)},
		{d.s.QPS, fmt.Sprintf("%.2f", report.QPS)},
		{d.s.P95, report.P95Latency.String()},
		{d.s.FailedRequests, fmt.Sprintf("%d", report.FailedRequests)},
		{d.s.AvgLatency, report.AvgLatency.String()},
		{d.s.P99, report.P99Latency.String()},
		{d.s.WorkersLabel, fmt.Sprintf("%d", workers)},
	}
	const gap = 10.0
	cardW := (d.contentWidth() - 3*gap) / 4
	const cardH = 64.0
	for i, card := range cards {
		col := i % 4
		row := i / 4
		x := d.marginX + float64(col)*(cardW+gap)
		top := d.y + float64(row)*(cardH+gap)
		d.rect(x, top, cardW, cardH, &pdfWhite, &pdfLineColor)
		d.rect(x, top, cardW, 2.5, &pdfBlue, nil)
		d.text(x+10, top+12, 7.2, pdfMuted, card.label)
		valueSize := 14.0
		if pdfTextWidth(card.value, valueSize) > cardW-20 {
			valueSize = 10.5
		}
		d.text(x+10, top+30, valueSize, pdfNavy, card.value)
	}
	d.y += 2*(cardH+gap) + 14

	d.kvTable([]kvPair{
		{Label: d.s.Project, Value: fallbackText(opts.Project, "-")},
		{Label: d.s.Issuer, Value: fallbackText(opts.Issuer, "-")},
		{Label: d.s.Operator, Value: fallbackText(opts.Operator, "-")},
		{Label: d.s.GeneratedAt, Value: time.Now().Format("2006-01-02 15:04:05")},
		{Label: d.s.ModeLabel, Value: modeDisplay(report, d.s)},
	})
	d.newPage()
}

// finishFrames 为除封面外的页面绘制页眉页脚与页码
func (d *pdfDoc) finishFrames() {
	total := len(d.pages)
	for index, page := range d.pages {
		d.page = page
		if index == 0 {
			continue
		}
		d.line(d.marginX, 34, d.width-d.marginX, 34, pdfLineColor, 0.5)
		d.text(d.marginX, 20, 7.5, pdfMuted, d.s.Title)
		runID := fallbackText(d.report.RunID, "")
		right := fmt.Sprintf("%s · %s", d.s.PageFooter, runID)
		d.textRight(d.width-d.marginX, 20, 7.5, pdfMuted, right)
		d.line(d.marginX, d.height-36, d.width-d.marginX, d.height-36, pdfLineColor, 0.5)
		d.text(d.marginX, d.height-27, 7.5, pdfMuted, time.Now().Format("2006-01-02 15:04"))
		d.textRight(d.width-d.marginX, d.height-27, 7.5, pdfMuted, fmt.Sprintf("%d / %d", index+1, total))
	}
}

// render 组装 PDF 对象、交叉引用表与 trailer
func (d *pdfDoc) render() []byte {
	pageObjectID := func(index int) int { return 7 + index*2 }
	kids := make([]string, 0, len(d.pages))
	for i := range d.pages {
		kids = append(kids, fmt.Sprintf("%d 0 R", pageObjectID(i)))
	}
	now := time.Now()
	creation := now.Format("D:20060102150405+08'00'")
	titleHex := "<FEFF" + pdfHex(d.s.Title) + ">"
	creatorHex := "<FEFF" + pdfHex(fallbackText(d.opts.Operator, "go-stress")) + ">"

	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(d.pages)),
		"<< /Type /Font /Subtype /Type0 /BaseFont /STSong-Light /Encoding /UniGB-UCS2-H /DescendantFonts [4 0 R] >>",
		"<< /Type /Font /Subtype /CIDFontType0 /BaseFont /STSong-Light " +
			"/CIDSystemInfo << /Registry (Adobe) /Ordering (GB1) /Supplement 2 >> " +
			"/FontDescriptor 5 0 R /DW 1000 /W [1 95 500] >>",
		"<< /Type /FontDescriptor /FontName /STSong-Light /Flags 6 " +
			"/FontBBox [-25 -254 1000 880] /ItalicAngle 0 /Ascent 880 /Descent -120 /CapHeight 880 /StemV 80 >>",
		fmt.Sprintf("<< /Title %s /Creator %s /Producer (go-stress) /CreationDate (%s) >>", titleHex, creatorHex, creation),
	}
	for index, page := range d.pages {
		content := page.content.String()
		contentID := pageObjectID(index) + 1
		objects = append(objects,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>",
				d.width, d.height, contentID),
			fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		)
	}

	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")
	offsets := make([]int, len(objects)+1)
	for i, body := range objects {
		offsets[i+1] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xrefOffset := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for i := 1; i <= len(objects); i++ {
		fmt.Fprintf(&out, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R /Info 6 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xrefOffset)
	return out.Bytes()
}

// BuildPDFReport 生成专业排版的 PDF 交付报告
//
// [EN] Builds a professionally laid out PDF deliverable report.
func BuildPDFReport(report *Report, opts DeliverableOptions) ([]byte, error) {
	if report == nil {
		return nil, fmt.Errorf("报告为空")
	}
	_, s := stringsFor(opts.Language)
	d := &pdfDoc{
		width:        pdfPageWidth,
		height:       pdfPageHeight,
		marginX:      pdfMarginX,
		marginTop:    pdfMarginTop,
		marginBottom: pdfMarginBottom,
		s:            s,
		report:       report,
		opts:         opts,
	}
	d.cover(report, opts)

	// 摘要结论
	d.heading(s.Summary)
	verdict, _ := reportVerdict(report, s)
	goalText := goalStatusLabel(report.Goal, s)
	if report.Goal != nil && report.Goal.Summary != "" {
		goalText += "：" + report.Goal.Summary
	}
	d.paragraph(fmt.Sprintf("%s：%s", s.GoalSection, goalText), "")
	d.bullets([]string{
		fmt.Sprintf("%s：%d（%s %.2f%%）", s.TotalRequests, report.TotalRequests, s.SuccessRate, report.SuccessRate),
		fmt.Sprintf("%s：%.2f  ·  %s：%s  ·  %s：%s  ·  %s：%s", s.QPS, report.QPS, s.P95, report.P95Latency, s.P99, report.P99Latency, s.Duration, report.TotalTime),
		fmt.Sprintf("%s：%s", s.Verdict, verdict),
	})
	if narrative := HumanizeReport(report); narrative != nil && narrative.Headline != "" {
		d.subheading("结论速览")
		d.paragraph(narrative.Headline, "")
		items := make([]string, 0, len(narrative.Findings)+len(narrative.Actions))
		for _, item := range narrative.Findings {
			items = append(items, "发现："+item)
		}
		for _, item := range narrative.Actions {
			items = append(items, "建议："+item)
		}
		if len(items) > 0 {
			d.bullets(items)
		}
	}

	// 执行环境与配置
	d.heading(s.ExecutionSection)
	d.kvTable(executionRows(report, s))

	// 目标闸门
	if report.Goal != nil && len(report.Goal.Criteria) > 0 {
		d.heading(s.GoalSection)
		rows := make([][]string, 0, len(report.Goal.Criteria))
		for _, item := range report.Goal.Criteria {
			verdictText := s.Passed
			if !item.Passed {
				verdictText = s.Failed
			}
			rows = append(rows, []string{item.Metric, item.Condition, fmt.Sprintf("%.2f", item.Actual), verdictText})
		}
		d.table([]string{s.Metric, s.Condition, s.Actual, s.Verdict}, rows, []float64{0.36, 0.28, 0.16, 0.20}, true, false, 8.6)
	}

	// 核心指标
	d.heading(s.MetricsSection)
	d.kvTable(append([]kvPair{
		{Label: s.TotalRequests, Value: fmt.Sprintf("%d", report.TotalRequests)},
		{Label: s.FailedRequests, Value: fmt.Sprintf("%d", report.FailedRequests)},
		{Label: s.SuccessRate, Value: fmt.Sprintf("%.2f%%", report.SuccessRate)},
		{Label: s.AvgLatency, Value: report.AvgLatency.String()},
		{Label: s.P95, Value: report.P95Latency.String()},
		{Label: s.P99, Value: report.P99Latency.String()},
		{Label: s.QPS, Value: fmt.Sprintf("%.2f", report.QPS)},
		{Label: s.Duration, Value: report.TotalTime.String()},
	}, apdexRows(report)...))

	// 延迟分布
	d.heading(s.LatencySection)
	d.kvTable(latencyRows(report, s))

	// 接口统计明细
	if len(report.APIStats) > 0 {
		d.heading(s.APISection)
		d.table(apiStatHeaders(s), apiStatRows(report, s, 50),
			[]float64{0.27, 0.08, 0.10, 0.08, 0.10, 0.09, 0.10, 0.09, 0.09}, true, false, 7.2)
	}

	// 状态码分布
	if rows := statusCodeRows(report, s); len(rows) > 0 {
		d.heading(s.StatusSection)
		d.table([]string{s.StatusCodeLabel, s.Count, s.ShareLabel}, rows, []float64{0.4, 0.3, 0.3}, true, false, 8.6)
	}

	// 错误统计
	if len(report.ErrorGroups) > 0 || len(report.Errors) > 0 {
		d.heading(s.ErrorsSection)
		rows := make([][]string, 0, 16)
		if len(report.ErrorGroups) > 0 {
			for _, group := range report.ErrorGroups {
				rows = append(rows, []string{group.Pattern, fmt.Sprintf("%d", group.Count), truncateRunes(group.Example, 80)})
				if len(rows) >= 20 {
					break
				}
			}
		} else {
			keys := make([]string, 0, len(report.Errors))
			for msg := range report.Errors {
				keys = append(keys, msg)
			}
			sort.SliceStable(keys, func(i, j int) bool { return report.Errors[keys[i]] > report.Errors[keys[j]] })
			for _, msg := range keys {
				rows = append(rows, []string{truncateRunes(msg, 80), fmt.Sprintf("%d", report.Errors[msg]), "-"})
				if len(rows) >= 20 {
					break
				}
			}
		}
		d.table([]string{s.Error, s.Count, s.Example}, rows, []float64{0.5, 0.14, 0.36}, true, false, 8.2)
	}

	// 失败证据
	if len(report.FailureSamples) > 0 {
		d.heading(s.Evidence)
		limit := len(report.FailureSamples)
		if limit > 3 {
			limit = 3
		}
		for index := 0; index < limit; index++ {
			sample := report.FailureSamples[index]
			d.subheading(fmt.Sprintf("#%d  %s %s", index+1, sample.Method, sample.URL))
			d.paragraph(fmt.Sprintf("状态码：%d；耗时：%s；trace_id：%s",
				sample.StatusCode, sample.Duration, fallbackText(sample.TraceID, "-")), "")
			if sample.ErrorMsg != "" {
				d.paragraph("错误："+sample.ErrorMsg, "")
			}
			if failed := FailedVerifications(sample); len(failed) > 0 {
				d.paragraph("断言未通过："+failed[0].Message, "")
			}
			if sample.Curl != "" {
				d.paragraph(s.ReproCommand+"：", "muted")
				for _, line := range wrapPDFText(sample.Curl, d.contentWidth()-12, 7.4, 5) {
					d.ensureSpace(13)
					d.rect(d.marginX, d.y-1, d.contentWidth(), 11.5, &pdfLightFill, nil)
					d.text(d.marginX+6, d.y, 7.4, pdfInk, line)
					d.y += 12
				}
				d.y += 4
			}
		}
	}

	// 修复建议
	d.heading(s.Advice)
	d.bullets(recommendations(report))

	// 附录
	d.heading(s.Appendix)
	appendix := []string{
		fmt.Sprintf("RunID：%s", fallbackText(report.RunID, "-")),
		fmt.Sprintf("协议：%s；并发：%d；跳过请求数：%d", fallbackText(report.Protocol, "-"), report.Concurrency, report.SkippedRequests),
		fmt.Sprintf("生成时间：%s；生成工具：go-stress", time.Now().Format("2006-01-02 15:04:05")),
	}
	d.bullets(appendix)

	d.finishFrames()
	return d.render(), nil
}

// kneeLine 交付文档里的拐点一句话
func kneeLine(s reportStrings, k *KneeResult) string {
	var line string
	switch {
	case !k.Found:
		return fmt.Sprintf(s.KneeNone, k.BaselineP95, k.PeakQPS)
	case k.Reason == "errors":
		line = fmt.Sprintf(s.KneeErrors, k.AtSec, k.ErrRate, k.QPS)
	default:
		line = fmt.Sprintf(s.KneeLatency, k.AtSec, k.BaselineP95, k.P95, k.QPS)
	}
	if k.VU > 0 {
		line += fmt.Sprintf(s.KneeVU, k.VU)
	}
	if k.API != "" {
		format := s.KneeAPILatency
		if k.Reason == "errors" {
			format = s.KneeAPIErrors
		}
		line += fmt.Sprintf(format, k.API, k.APIFrom, k.APITo)
	}
	return line
}

// targetLine 交付文档里的服务端指标一句话；没有可用数据时为空
func targetLine(s reportStrings, tm *TargetMetricsResult) string {
	if tm == nil {
		return ""
	}
	for _, m := range tm.Series {
		if m.Name == tm.Suspect && m.CorrP95 != nil {
			return fmt.Sprintf(s.TargetSuspect, m.Name, *m.CorrP95)
		}
	}
	for _, m := range tm.Series {
		if m.Error == "" {
			return s.TargetNone
		}
	}
	return ""
}
