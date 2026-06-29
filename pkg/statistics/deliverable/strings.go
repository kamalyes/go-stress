/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\strings.go
 * @Description: 交付报告的多语言文案表
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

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

	// 标点、章节与固定行
	Colon            string // 标签与值之间的冒号
	FieldSep         string // 同一行多个字段之间的分隔
	TOCHeading       string // docx 目录页标题
	NarrativeSection string // 结论速览
	NarrativeFinding string // 结论速览：发现
	NarrativeCause   string // 结论速览：归因
	NarrativeAction  string // 结论速览：建议
	EvidenceLine     string // 格式：状态码、耗时、trace_id
	AssertFailed     string // 断言未通过
	ConcurrencyLabel string // 并发
	SkippedRequests  string // 跳过请求数
	GeneratorTool    string // 生成工具
	NodesMore        string // 格式：前若干节点、节点总数
	ApdexDetail      string // 格式：得分、T（ms）、满意/容忍/失望数
	CapFit           string // 格式：USL 拟合 R²
	TotalWithRate    string // 格式：总请求标签、总数、成功率标签、成功率
	AdviceUnmet      string // 格式：指标、条件、实际值
	Advice5xx        string // 格式：5xx 数
	Advice4xx        string // 格式：4xx 数
	AdviceTimeout    string // 格式：超时次数、错误样例
	AdviceHealthy    string // 无异常
}
