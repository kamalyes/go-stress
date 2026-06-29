package statistics

import (
	"math"
	"sort"
)

// 拐点判定参数
const (
	kneeMinWindows   = 8    // 有请求的窗口少于这个数不做判定：样本太少，抖动就会被当成拐点
	kneeSustain      = 3    // 连续这么多个窗口越线才算拐点，单个毛刺不算
	kneeLatencyRatio = 2.0  // P95 涨到基线的倍数
	kneeLatencyMinMs = 50.0 // 同时至少涨这么多毫秒：基线只有 1ms 时翻倍没有意义
	kneeErrRate      = 5.0  // 窗口错误率比基线高出的百分点
)

// KneeResult 性能拐点：从趋势里找出延迟飙升或错误率上升的起点
//
// 逐步加压时它就是容量上限；恒定负载下出现则说明服务随时间退化（泄漏、堆积、限流生效）
type KneeResult struct {
	Found       bool    `json:"found"`
	AtSec       int64   `json:"at_sec,omitempty"`   // 距压测开始的秒数
	At          int64   `json:"at,omitempty"`       // 拐点窗口起点（Unix 秒）
	Reason      string  `json:"reason,omitempty"`   // latency / errors
	QPS         float64 `json:"qps,omitempty"`      // 拐点前三个窗口的平均吞吐：能稳定承载的速率
	BaselineP95 float64 `json:"baseline_p95"`       // 前段平稳期的 P95（毫秒）
	P95         float64 `json:"p95,omitempty"`      // 拐点后三个窗口的 P95 中位数（毫秒）
	ErrRate     float64 `json:"err_rate,omitempty"` // 拐点后三个窗口的错误率（百分比）
	PeakQPS     float64 `json:"peak_qps"`           // 全程三窗口滑动平均的最高吞吐
	Windows     int     `json:"windows"`            // 参与判定的窗口数
	VU          uint64  `json:"vu,omitempty"`       // 拐点时的活跃并发：容量规划里「多少并发开始劣化」
	// API 拐点前后劣化最明显的接口（多接口压测才有）：延迟拐点比 P95，错误拐点比错误率
	API     string  `json:"api,omitempty"`
	APIFrom float64 `json:"api_from,omitempty"` // 该接口拐点前的取值（毫秒或百分比，随 Reason）
	APITo   float64 `json:"api_to,omitempty"`   // 该接口拐点后的取值
}

// DetectKnee 在时序上找性能拐点；数据不足时返回 nil
//
// 基线取前 1/5（至少 3 个）窗口的 P95 中位数与错误率；之后第一个连续 kneeSustain 个窗口
// 「P95 ≥ 基线 2 倍且多出 50ms」或「错误率高出基线 5 个百分点」的位置即为拐点。
// 最后一个窗口是压测结束时补采的零头，不参与判定
func DetectKnee(ts *TimeSeriesData) *KneeResult {
	if ts == nil {
		return nil
	}
	pts := make([]TimeSeriesPoint, 0, len(ts.Points))
	for _, p := range ts.Points {
		if p.Req > 0 {
			pts = append(pts, p)
		}
	}
	if len(pts) > 0 {
		pts = pts[:len(pts)-1]
	}
	if len(pts) < kneeMinWindows {
		return nil
	}

	baseN := max(3, len(pts)/5)
	base := pts[:baseN]
	baseP95 := medianOf(base, func(p TimeSeriesPoint) float64 { return p.P95 })
	baseErr := errRateOf(base)

	res := &KneeResult{BaselineP95: roundMs(baseP95), PeakQPS: peakQPS(pts), Windows: len(pts)}
	latencyLine := math.Max(baseP95*kneeLatencyRatio, baseP95+kneeLatencyMinMs)
	errLine := baseErr + kneeErrRate

	breach := func(p TimeSeriesPoint) string {
		switch {
		case errRateOf([]TimeSeriesPoint{p}) >= errLine:
			return "errors"
		case p.P95 >= latencyLine:
			return "latency"
		}
		return ""
	}

	for i := baseN; i+kneeSustain <= len(pts); i++ {
		reason := breach(pts[i])
		if reason == "" {
			continue
		}
		sustained := true
		for j := i + 1; j < i+kneeSustain; j++ {
			if breach(pts[j]) == "" {
				sustained = false
				break
			}
		}
		if !sustained {
			continue
		}
		after := pts[i : i+kneeSustain]
		before := pts[max(0, i-kneeSustain):i]
		res.Found = true
		res.At = pts[i].T
		res.AtSec = pts[i].T - ts.Points[0].T
		res.VU = pts[i].VU
		res.Reason = reason
		res.QPS = roundMs(meanQPS(before))
		res.P95 = roundMs(medianOf(after, func(p TimeSeriesPoint) float64 { return p.P95 }))
		res.ErrRate = RoundPct(errRateOf(after))
		res.API, res.APIFrom, res.APITo = worstAPI(base, after, reason)
		return res
	}
	return res
}

func medianOf(pts []TimeSeriesPoint, val func(TimeSeriesPoint) float64) float64 {
	vs := make([]float64, len(pts))
	for i, p := range pts {
		vs[i] = val(p)
	}
	sort.Float64s(vs)
	n := len(vs)
	if n%2 == 1 {
		return vs[n/2]
	}
	return (vs[n/2-1] + vs[n/2]) / 2
}

// errRateOf 一组窗口的错误率（百分比）
func errRateOf(pts []TimeSeriesPoint) float64 {
	var req, errs uint64
	for _, p := range pts {
		req += p.Req
		errs += p.Err
	}
	if req == 0 {
		return 0
	}
	return float64(errs) / float64(req) * 100
}

func meanQPS(pts []TimeSeriesPoint) float64 {
	if len(pts) == 0 {
		return 0
	}
	sum := 0.0
	for _, p := range pts {
		sum += p.QPS
	}
	return sum / float64(len(pts))
}

// peakQPS 三窗口滑动平均的最大值：单秒尖峰不代表能持续承载
func peakQPS(pts []TimeSeriesPoint) float64 {
	best := 0.0
	for i := 0; i+kneeSustain <= len(pts); i++ {
		best = math.Max(best, meanQPS(pts[i:i+kneeSustain]))
	}
	return roundMs(best)
}

// worstAPI 找出拐点前后劣化最多的接口
//
// 基线取前段平稳期、对照取拐点后的几个窗口，与整体判定同口径；
// 延迟拐点比各接口 P95 中位数的涨幅，错误拐点比错误率的涨幅
func worstAPI(base, after []TimeSeriesPoint, reason string) (name string, from, to float64) {
	type acc struct {
		p95      []float64
		req, err uint64
	}
	collect := func(pts []TimeSeriesPoint) map[string]*acc {
		m := make(map[string]*acc)
		for _, p := range pts {
			for _, a := range p.API {
				x := m[a.Name]
				if x == nil {
					x = &acc{}
					m[a.Name] = x
				}
				x.p95 = append(x.p95, a.P95)
				x.req += a.Req
				x.err += a.Err
			}
		}
		return m
	}
	value := func(x *acc) float64 {
		if reason == "errors" {
			if x.req == 0 {
				return 0
			}
			return float64(x.err) / float64(x.req) * 100
		}
		sort.Float64s(x.p95)
		n := len(x.p95)
		if n%2 == 1 {
			return x.p95[n/2]
		}
		return (x.p95[n/2-1] + x.p95[n/2]) / 2
	}
	before, later := collect(base), collect(after)
	if len(later) < 2 {
		return "", 0, 0
	}
	best := 0.0
	names := make([]string, 0, len(later))
	for n := range later {
		names = append(names, n)
	}
	sort.Strings(names) // 涨幅相同时取名字靠前的，结果稳定
	for _, n := range names {
		b, ok := before[n]
		if !ok {
			continue
		}
		f, t := value(b), value(later[n])
		if t-f > best {
			best, name, from, to = t-f, n, f, t
		}
	}
	if name == "" {
		return "", 0, 0
	}
	if reason == "errors" {
		return name, RoundPct(from), RoundPct(to)
	}
	return name, roundMs(from), roundMs(to)
}
