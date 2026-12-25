package statistics

import "time"

// PacingSums 定速压测的发压记账：按计划该发、实际晚发与没发出去的请求
//
// 只存计数与和/最大值：跨窗口、跨节点相加（最大值取大）就是全局值
//
// [EN] Pacing ledger of a rate-limited run: issued, late and dropped requests; additive across slaves.
type PacingSums struct {
	Issued   uint64 // 按计划放行的请求数
	Late     uint64 // 其中实际放行比计划时刻晚出容忍度的请求数
	Dropped  uint64 // 落后太多被跳过、没有补发的计划请求数
	LagSumNs uint64 // 迟发请求的晚到时长之和（纳秒）
	LagMaxNs uint64 // 最大晚到时长（纳秒）
	Scaled   uint64 // 自动追加的 worker 数（worker 只增不减，累加即总追加量）

	// Warm* 最后一次自动加并发时的累计放行、迟发、少发
	//
	// 加并发之前的追赶期必然迟发；判定只看之后的稳定期，否则追上了也被判发压不足
	// 它们是单调递增的累计值的快照，同样可以按增量跨窗口、跨节点相加
	WarmIssued  uint64
	WarmLate    uint64
	WarmDropped uint64

	// Hist 按计划发出时刻计的延迟直方图（耗时 + 晚于计划的时长），与请求延迟同布局
	//
	// 定速压测里前面的请求慢了，后面的就会被推迟发出；从实际发出时刻计时漏掉了这段等待，
	// 即协调遗漏这份直方图把它加回来，口径同 wrk2 与 Gatling
	Hist []uint64
}

// Add 合并另一份记账
func (s *PacingSums) Add(o PacingSums) {
	s.Issued += o.Issued
	s.Late += o.Late
	s.Dropped += o.Dropped
	s.LagSumNs += o.LagSumNs
	s.Scaled += o.Scaled
	s.WarmIssued += o.WarmIssued
	s.WarmLate += o.WarmLate
	s.WarmDropped += o.WarmDropped
	if o.LagMaxNs > s.LagMaxNs {
		s.LagMaxNs = o.LagMaxNs
	}
	if len(o.Hist) > 0 {
		if s.Hist == nil {
			s.Hist = make([]uint64, len(o.Hist))
		}
		MergeHistogramSnapshots(s.Hist, o.Hist)
	}
}

// Sub 相对上一份快照的增量；最大值无法求差，沿用当前值
func (s PacingSums) Sub(prev PacingSums) PacingSums {
	return PacingSums{
		Issued:   s.Issued - prev.Issued,
		Late:     s.Late - prev.Late,
		Dropped:  s.Dropped - prev.Dropped,
		LagSumNs: s.LagSumNs - prev.LagSumNs,
		LagMaxNs: s.LagMaxNs,
		Scaled:   s.Scaled - prev.Scaled,

		WarmIssued:  s.WarmIssued - prev.WarmIssued,
		WarmLate:    s.WarmLate - prev.WarmLate,
		WarmDropped: s.WarmDropped - prev.WarmDropped,

		Hist: subHistogram(s.Hist, prev.Hist),
	}
}

// PacingResult 报告里的发压达成情况
//
// [EN] Report view of pacing: target vs achieved rate, late and dropped requests.
type PacingResult struct {
	TargetQPS      float64 `json:"target_qps"`       // 目标速率（分阶段时为峰值）
	AchievedQPS    float64 `json:"achieved_qps"`     // 实际速率
	Achievement    float64 `json:"achievement"`      // 达成率（百分比，仅固定速率有意义）
	Staged         bool    `json:"staged"`           // 是否分阶段爬坡
	Issued         uint64  `json:"issued"`           // 按计划放行的请求数
	Late           uint64  `json:"late"`             // 迟发请求数
	LateRate       float64 `json:"late_rate"`        // 迟发占比（百分比）
	Dropped        uint64  `json:"dropped"`          // 少发的请求数
	AvgLagMs       float64 `json:"avg_lag_ms"`       // 迟发请求平均晚到（毫秒）
	MaxLagMs       float64 `json:"max_lag_ms"`       // 最大晚到（毫秒）
	Scaled         uint64  `json:"scaled"`           // 自动追加的 worker 数
	WarmLate       uint64  `json:"warm_late"`        // 其中发生在最后一次加并发之前（追赶期）的迟发
	WarmDropped    uint64  `json:"warm_dropped"`     // 其中发生在追赶期的少发
	SteadyLateRate float64 `json:"steady_late_rate"` // 追赶期之后的迟发占比（百分比）；未自动加并发时等于 late_rate
	Insufficient   bool    `json:"insufficient"`     // 发压不足：延迟被低估，结论需谨慎

	// 协调遗漏校正：按计划发出时刻计的百分位（毫秒）
	IntendedP50Ms float64 `json:"intended_p50_ms"`
	IntendedP90Ms float64 `json:"intended_p90_ms"`
	IntendedP95Ms float64 `json:"intended_p95_ms"`
	IntendedP99Ms float64 `json:"intended_p99_ms"`
	HiddenP99Ms   float64 `json:"hidden_p99_ms"` // 校正后 P99 比实测 P99 多出的部分（毫秒）
	Omission      bool    `json:"omission"`      // 协调遗漏明显：实测延迟偏乐观，应以校正后的为准
}

// 校正后 P99 比实测多出 omissionRatio 且至少 omissionMinMs 毫秒，判协调遗漏明显
const (
	omissionRatio = 0.1
	omissionMinMs = 5.0
)

// pacingLateTolerance 迟发占比超过它即判发压不足
const pacingLateTolerance = 1.0

// PacingReport 由记账与速率生成报告视图；没有放行记录时返回 nil
//
// measuredP99 是整场实测 P99，与校正直方图来自同一批请求，两者之差就是被藏起来的等待
func PacingReport(s PacingSums, targetQPS, achievedQPS float64, staged bool, measuredP99 time.Duration) *PacingResult {
	if s.Issued == 0 || targetQPS <= 0 {
		return nil
	}
	r := &PacingResult{
		TargetQPS:   targetQPS,
		AchievedQPS: achievedQPS,
		Staged:      staged,
		Issued:      s.Issued,
		Late:        s.Late,
		Dropped:     s.Dropped,
		LateRate:    roundPct(float64(s.Late) / float64(s.Issued) * 100),
		MaxLagMs:    roundMs(float64(s.LagMaxNs) / float64(time.Millisecond)),
		Scaled:      s.Scaled,
	}
	if s.Late > 0 {
		r.AvgLagMs = roundMs(float64(s.LagSumNs) / float64(s.Late) / float64(time.Millisecond))
	}
	if !staged {
		r.Achievement = roundPct(achievedQPS / targetQPS * 100)
	}
	// 达成率只展示不参与判定：整场 QPS 含预热与收尾，天然低于目标；
	// 并发跟不上时请求必然晚于计划时刻放行，迟发与少发才是直接证据
	// 自动加过并发时只看最后一次加并发之后：追赶期的迟发是扩容前必然付出的代价
	steadyIssued, steadyLate, steadyDropped := s.Issued, s.Late, s.Dropped
	if s.Scaled > 0 {
		r.WarmLate, r.WarmDropped = s.WarmLate, s.WarmDropped
		steadyIssued -= s.WarmIssued
		steadyLate -= s.WarmLate
		steadyDropped -= s.WarmDropped
	}
	if steadyIssued > 0 {
		r.SteadyLateRate = roundPct(float64(steadyLate) / float64(steadyIssued) * 100)
	}
	r.Insufficient = steadyDropped > 0 || r.SteadyLateRate > pacingLateTolerance
	r.applyIntended(s.Hist, measuredP99)
	return r
}

// applyIntended 填协调遗漏校正后的百分位，并与实测 P99 比较
func (r *PacingResult) applyIntended(hist []uint64, measuredP99 time.Duration) {
	if len(hist) == 0 {
		return
	}
	ps := HistogramPercentiles(hist, 50, 90, 95, 99)
	r.IntendedP50Ms, r.IntendedP90Ms = roundMs(DurationMillis(ps[0])), roundMs(DurationMillis(ps[1]))
	r.IntendedP95Ms, r.IntendedP99Ms = roundMs(DurationMillis(ps[2])), roundMs(DurationMillis(ps[3]))
	measured := DurationMillis(measuredP99)
	r.HiddenP99Ms = roundMs(max(r.IntendedP99Ms-measured, 0))
	r.Omission = r.HiddenP99Ms >= omissionMinMs && r.HiddenP99Ms >= measured*omissionRatio
}
