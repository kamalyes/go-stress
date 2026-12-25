package statistics

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 被测服务指标关联参数
const (
	targetMaxPoints    = 600              // 单条曲线最多点数：步长随压测时长放大
	targetQueryTimeout = 10 * time.Second // 单条 PromQL 的超时
	targetMinPairs     = 5                // 与 P95 对齐的点少于这个数不算相关度
	targetSuspectCorr  = 0.7              // 相关度达到这个值才点名「嫌疑指标」
	targetMaxBodyBytes = 8 << 20          // Prometheus 响应体上限
)

// TargetMetricQuery 一条要关联的被测服务指标
type TargetMetricQuery struct {
	Name  string
	Query string
	Unit  string
}

// TargetMetricSource 被测服务指标来源（Prometheus HTTP API）
type TargetMetricSource struct {
	URL     string
	Headers map[string]string
	Metrics []TargetMetricQuery
}

// TargetMetricSeries 一条被测服务指标在压测时段内的曲线与关联结论
type TargetMetricSeries struct {
	Name       string       `json:"name"`
	Unit       string       `json:"unit,omitempty"`
	Query      string       `json:"query"`
	Points     [][2]float64 `json:"points,omitempty"` // [Unix 秒, 值]
	Series     int          `json:"series,omitempty"` // PromQL 返回的序列条数（多条时已按时间相加）
	Avg        float64      `json:"avg"`
	Min        float64      `json:"min"`
	Max        float64      `json:"max"`
	CorrP95    *float64     `json:"corr_p95,omitempty"`    // 与每秒 P95 的皮尔逊相关系数（-1~1）
	CorrQPS    *float64     `json:"corr_qps,omitempty"`    // 与每秒 QPS 的相关系数
	KneeChange *float64     `json:"knee_change,omitempty"` // 拐点之后相对之前的变化（百分比）
	Error      string       `json:"error,omitempty"`
}

// TargetMetricsResult 报告里的被测服务指标
type TargetMetricsResult struct {
	Source  string               `json:"source"`            // Prometheus 地址（不含鉴权信息）
	StepSec int64                `json:"step_sec"`          // 查询步长（秒）
	From    int64                `json:"from"`              // 查询起点（Unix 秒）
	To      int64                `json:"to"`                // 查询终点（Unix 秒）
	Suspect string               `json:"suspect,omitempty"` // 与 P95 最相关的指标名（相关度 ≥ 0.7 才给出）
	Series  []TargetMetricSeries `json:"series"`
}

// CollectTargetMetrics 按报告的压测时段拉取被测服务指标并做关联
//
// 报告没有时序（压测太短或旧版数据）时无从对齐，返回 nil；单条指标失败只记在该条的 Error 里
func CollectTargetMetrics(ctx context.Context, src TargetMetricSource, r *Report) *TargetMetricsResult {
	if r == nil || r.Timeseries == nil || len(r.Timeseries.Points) == 0 || len(src.Metrics) == 0 {
		return nil
	}
	pts := r.Timeseries.Points
	interval := max(r.Timeseries.IntervalSec, 1)
	from := pts[0].T
	to := pts[len(pts)-1].T + interval
	step := max(interval, int64(math.Ceil(float64(to-from)/targetMaxPoints)))

	res := &TargetMetricsResult{Source: redactURL(src.URL), StepSec: step, From: from, To: to,
		Series: make([]TargetMetricSeries, len(src.Metrics))}
	client := &http.Client{Timeout: targetQueryTimeout}
	var wg sync.WaitGroup
	for i, m := range src.Metrics {
		wg.Add(1)
		go func(i int, m TargetMetricQuery) {
			defer wg.Done()
			s := TargetMetricSeries{Name: m.Name, Unit: m.Unit, Query: m.Query}
			points, n, err := queryRange(ctx, client, src, m.Query, from, to, step)
			if err != nil {
				s.Error = err.Error()
			} else {
				s.Points, s.Series = points, n
				correlate(&s, r, step)
			}
			res.Series[i] = s
		}(i, m)
	}
	wg.Wait()

	best := 0.0
	for _, s := range res.Series {
		if s.CorrP95 != nil && *s.CorrP95 >= targetSuspectCorr && *s.CorrP95 > best {
			best, res.Suspect = *s.CorrP95, s.Name
		}
	}
	return res
}

// promResponse Prometheus query_range 的响应
type promResponse struct {
	Status    string `json:"status"`
	Error     string `json:"error"`
	ErrorType string `json:"errorType"`
	Data      struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Metric map[string]string `json:"metric"`
			Values [][2]any          `json:"values"`
		} `json:"result"`
	} `json:"data"`
}

// queryRange 执行一次区间查询；多条序列按时间相加
func queryRange(ctx context.Context, client *http.Client, src TargetMetricSource, query string, from, to, step int64) ([][2]float64, int, error) {
	q := url.Values{}
	q.Set("query", query)
	q.Set("start", strconv.FormatInt(from, 10))
	q.Set("end", strconv.FormatInt(to, 10))
	q.Set("step", strconv.FormatInt(step, 10)+"s")
	endpoint := strings.TrimRight(src.URL, "/") + "/api/v1/query_range?" + q.Encode()

	ctx, cancel := context.WithTimeout(ctx, targetQueryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("构造请求失败: %w", err)
	}
	for k, v := range src.Headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("查询 Prometheus 失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, targetMaxBodyBytes))
	if err != nil {
		return nil, 0, fmt.Errorf("读取响应失败: %w", err)
	}
	var pr promResponse
	if err := json.Unmarshal(body, &pr); err != nil {
		return nil, 0, fmt.Errorf("HTTP %d，响应不是 Prometheus 格式", resp.StatusCode)
	}
	if pr.Status != "success" {
		return nil, 0, fmt.Errorf("Prometheus 返回错误（%s）: %s", pr.ErrorType, pr.Error)
	}
	if pr.Data.ResultType != "matrix" {
		return nil, 0, fmt.Errorf("查询结果类型是 %s，需要返回区间向量的表达式", pr.Data.ResultType)
	}
	if len(pr.Data.Result) == 0 {
		return nil, 0, fmt.Errorf("压测时段内没有数据：检查标签选择器是否匹配")
	}

	sum := map[int64]float64{}
	for _, series := range pr.Data.Result {
		for _, v := range series.Values {
			ts, ok1 := v[0].(float64)
			raw, ok2 := v[1].(string)
			if !ok1 || !ok2 {
				continue
			}
			val, err := strconv.ParseFloat(raw, 64)
			if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
				continue
			}
			sum[int64(ts)] += val
		}
	}
	out := make([][2]float64, 0, len(sum))
	for ts, v := range sum {
		out = append(out, [2]float64{float64(ts), v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out, len(pr.Data.Result), nil
}

// correlate 计算统计值、与 P95/QPS 的相关度和拐点前后的变化
func correlate(s *TargetMetricSeries, r *Report, step int64) {
	if len(s.Points) == 0 {
		return
	}
	s.Min, s.Max = math.Inf(1), math.Inf(-1)
	total := 0.0
	for _, p := range s.Points {
		total += p[1]
		s.Min = math.Min(s.Min, p[1])
		s.Max = math.Max(s.Max, p[1])
	}
	s.Avg = roundMs(total / float64(len(s.Points)))
	s.Min, s.Max = roundMs(s.Min), roundMs(s.Max)

	// 压测时序按查询步长分桶，与指标点一一对齐；最后一个窗口是结束时补采的零头，与拐点判定一样不参与
	type bucket struct {
		p95, qps float64
		n        int
	}
	buckets := map[int64]*bucket{}
	tsPoints := r.Timeseries.Points
	if len(tsPoints) > 1 {
		tsPoints = tsPoints[:len(tsPoints)-1]
	}
	for _, p := range tsPoints {
		if p.Req == 0 {
			continue
		}
		k := p.T - (p.T-r.Timeseries.Points[0].T)%step
		b := buckets[k]
		if b == nil {
			b = &bucket{}
			buckets[k] = b
		}
		b.p95 = math.Max(b.p95, p.P95)
		b.qps += p.QPS
		b.n++
	}
	var xs, p95s, qpss []float64
	for _, p := range s.Points {
		if b := buckets[int64(p[0])]; b != nil {
			xs = append(xs, p[1])
			p95s = append(p95s, b.p95)
			qpss = append(qpss, b.qps/float64(b.n))
		}
	}
	if len(xs) >= targetMinPairs {
		s.CorrP95 = pearson(xs, p95s)
		s.CorrQPS = pearson(xs, qpss)
	}

	if k := r.Knee; k != nil && k.Found {
		var before, after []float64
		for _, p := range s.Points {
			if int64(p[0]) < k.At {
				before = append(before, p[1])
			} else {
				after = append(after, p[1])
			}
		}
		if len(before) > 0 && len(after) > 0 {
			b, a := mean(before), mean(after)
			if b != 0 {
				v := roundPct((a - b) / math.Abs(b) * 100)
				s.KneeChange = &v
			}
		}
	}
}

func mean(xs []float64) float64 {
	t := 0.0
	for _, x := range xs {
		t += x
	}
	return t / float64(len(xs))
}

// pearson 皮尔逊相关系数；任一侧恒定（方差为 0）时没有意义，返回 nil
func pearson(xs, ys []float64) *float64 {
	mx, my := mean(xs), mean(ys)
	var sxy, sxx, syy float64
	for i := range xs {
		dx, dy := xs[i]-mx, ys[i]-my
		sxy += dx * dy
		sxx += dx * dx
		syy += dy * dy
	}
	if sxx == 0 || syy == 0 {
		return nil
	}
	v := math.Round(sxy/math.Sqrt(sxx*syy)*100) / 100
	return &v
}

// redactURL 去掉地址里的用户名密码，报告会被分享出去
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.User = nil
	u.RawQuery = ""
	return u.String()
}
