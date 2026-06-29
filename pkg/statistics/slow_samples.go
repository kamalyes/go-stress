/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\pkg\statistics\slow_samples.go
 * @Description: 最慢请求样本：整场压测里耗时最长的几条请求，带分阶段耗时与报文片段
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"sort"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/kamalyes/go-stress/pkg/types"
)

const (
	// SlowSampleCapacity 保留的最慢请求条数
	SlowSampleCapacity = 10
	// slowSampleBodyLimit 样本里响应片段的长度（字节）
	slowSampleBodyLimit = 256
)

// SlowSample 一条慢请求：P99 只说明有多慢，样本回答「慢的是哪条、慢在哪一段」
type SlowSample struct {
	ID            string  `json:"id"`
	API           string  `json:"api,omitempty"`
	Method        string  `json:"method,omitempty"`
	URL           string  `json:"url,omitempty"`
	Status        int     `json:"status,omitempty"`
	Success       bool    `json:"success"`
	DurationMs    float64 `json:"duration_ms"`
	AtMs          int64   `json:"at_ms"` // 完成时刻（Unix 毫秒）
	Node          string  `json:"node,omitempty"`
	TraceID       string  `json:"trace_id,omitempty"`
	ServerTraceID string  `json:"server_trace_id,omitempty"`
	// 分阶段耗时（毫秒）；Traced 为 false 时协议不支持分阶段，各项为 0
	Traced    bool    `json:"traced,omitempty"`
	Reused    bool    `json:"reused,omitempty"` // 复用了已有连接
	BlockedMs float64 `json:"blocked_ms,omitempty"`
	DNSMs     float64 `json:"dns_ms,omitempty"`
	ConnectMs float64 `json:"connect_ms,omitempty"`
	TLSMs     float64 `json:"tls_ms,omitempty"`
	SendMs    float64 `json:"send_ms,omitempty"`
	WaitMs    float64 `json:"wait_ms,omitempty"`
	ReceiveMs float64 `json:"receive_ms,omitempty"`
	Size      float64 `json:"size,omitempty"`
	Error     string  `json:"error,omitempty"`
	Response  string  `json:"response,omitempty"` // 响应开头一段
	Curl      string  `json:"curl,omitempty"`
}

// SlowPhase 慢请求主要耗在的阶段
type SlowPhase string

const (
	SlowPhaseQueue    SlowPhase = "blocked" // 等连接池
	SlowPhaseDNS      SlowPhase = "dns"
	SlowPhaseConnect  SlowPhase = "connect"
	SlowPhaseTLS      SlowPhase = "tls"
	SlowPhaseSend     SlowPhase = "send"
	SlowPhaseWait     SlowPhase = "wait" // 服务端处理（首字节等待）
	SlowPhaseReceive  SlowPhase = "receive"
	SlowPhaseUnknown  SlowPhase = ""
	slowPhaseMinShare           = 0.5 // 某阶段占耗时过半才算「慢在这一段」
)

// Phase 这条请求耗时最多的阶段；该阶段不足一半或没有分阶段数据时返回空
//
// 等连接本身包含新建连接的 DNS、建连、TLS 握手（与耗时拆解同一口径），所以先在
// 等连接、发送、等首字节、接收四段里比；等连接胜出且主要是握手时，再细分到握手的哪一步
func (s SlowSample) Phase() SlowPhase {
	if !s.Traced || s.DurationMs <= 0 {
		return SlowPhaseUnknown
	}
	best, bestMs := maxPhase(
		phaseMs{SlowPhaseQueue, s.BlockedMs}, phaseMs{SlowPhaseSend, s.SendMs},
		phaseMs{SlowPhaseWait, s.WaitMs}, phaseMs{SlowPhaseReceive, s.ReceiveMs},
	)
	if bestMs < slowPhaseMinShare*s.DurationMs {
		return SlowPhaseUnknown
	}
	if best == SlowPhaseQueue && s.DNSMs+s.ConnectMs+s.TLSMs >= slowPhaseMinShare*s.BlockedMs {
		best, _ = maxPhase(phaseMs{SlowPhaseDNS, s.DNSMs}, phaseMs{SlowPhaseConnect, s.ConnectMs}, phaseMs{SlowPhaseTLS, s.TLSMs})
	}
	return best
}

// phaseMs 一个阶段与它的耗时
type phaseMs struct {
	phase SlowPhase
	ms    float64
}

// maxPhase 耗时最多的阶段
func maxPhase(ps ...phaseMs) (SlowPhase, float64) {
	best := phaseMs{SlowPhaseUnknown, 0}
	for _, p := range ps {
		if p.ms > best.ms {
			best = p
		}
	}
	return best.phase, best.ms
}

// SlowSampleOf 把一条请求结果裁成样本
func SlowSampleOf(r *types.RequestResult) SlowSample {
	ms := DurationMillis
	s := SlowSample{
		ID:            r.ID,
		API:           r.APIName,
		Method:        r.Method,
		URL:           r.URL,
		Status:        r.StatusCode,
		Success:       r.Success,
		DurationMs:    ms(r.Duration),
		AtMs:          r.Timestamp.UnixMilli(),
		Node:          r.NodeID,
		TraceID:       r.TraceID,
		ServerTraceID: r.ServerTraceID,
		Traced:        r.Timing.Traced,
		Reused:        r.Timing.Reused,
		Size:          r.Size,
		Error:         r.ErrorMsg,
		Response:      truncateBytes(r.ResponseBody, slowSampleBodyLimit),
		Curl:          BuildCurl(r),
	}
	if s.Error == "" && r.Error != nil {
		s.Error = r.Error.Error()
	}
	if r.Timestamp.IsZero() {
		s.AtMs = 0
	}
	if t := r.Timing; t.Traced {
		s.BlockedMs, s.DNSMs, s.ConnectMs, s.TLSMs = ms(t.Blocked), ms(t.DNS), ms(t.Connect), ms(t.TLS)
		s.SendMs, s.WaitMs, s.ReceiveMs = ms(t.Send), ms(t.Wait), ms(t.Receive)
	}
	return s
}

// SlowTop 耗时最长的若干条请求
//
// 热路径只做一次原子读：耗时不超过当前第 N 名的请求直接返回，不碰锁；
// 只有挤进前 N 的请求才加锁、复制裁剪，压测稳定后几乎不再发生
type SlowTop struct {
	threshold atomic.Int64 // 当前第 N 名的耗时（纳秒）；没满时为 0
	mu        sync.Mutex
	items     []SlowSample // 按耗时降序
	// pending 上次 Drain 之后新挤进来的样本 ID：Slave 只把这些发给 Master
	pending map[string]struct{}
	track   bool
}

// NewSlowTop 创建最慢请求集合；trackPending 为 true 时记下新进榜的样本，供增量上报
func NewSlowTop(trackPending bool) *SlowTop {
	return &SlowTop{track: trackPending}
}

// Offer 递交一条请求结果，够慢才进榜
func (t *SlowTop) Offer(r *types.RequestResult) {
	if t == nil || r == nil || r.Skipped {
		return
	}
	if r.Duration.Nanoseconds() <= t.threshold.Load() {
		return
	}
	t.add(SlowSampleOf(r))
}

// Merge 并入别处的样本（Master 合并各节点的增量）
func (t *SlowTop) Merge(samples []SlowSample) {
	if t == nil {
		return
	}
	for _, s := range samples {
		if int64(s.DurationMs*1e6) <= t.threshold.Load() {
			continue
		}
		t.add(s)
	}
}

// add 加锁插入并维持降序与容量，同步更新门槛
func (t *SlowTop) add(s SlowSample) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.items) == SlowSampleCapacity && s.DurationMs <= t.items[len(t.items)-1].DurationMs {
		return // 等锁期间别人已经抬高了门槛
	}
	i := sort.Search(len(t.items), func(i int) bool { return t.items[i].DurationMs < s.DurationMs })
	t.items = append(t.items, SlowSample{})
	copy(t.items[i+1:], t.items[i:])
	t.items[i] = s
	if len(t.items) > SlowSampleCapacity {
		evicted := t.items[SlowSampleCapacity]
		t.items = t.items[:SlowSampleCapacity]
		if t.pending != nil {
			delete(t.pending, evicted.ID)
		}
	}
	if t.track {
		if t.pending == nil {
			t.pending = make(map[string]struct{}, SlowSampleCapacity)
		}
		t.pending[s.ID] = struct{}{}
	}
	if len(t.items) == SlowSampleCapacity {
		t.threshold.Store(int64(t.items[len(t.items)-1].DurationMs * 1e6))
	}
}

// Snapshot 当前榜单副本，耗时降序
func (t *SlowTop) Snapshot() []SlowSample {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.items) == 0 {
		return nil
	}
	return append([]SlowSample(nil), t.items...)
}

// Drain 取出上次之后新进榜且仍在榜上的样本，并清空待发记录
func (t *SlowTop) Drain() []SlowSample {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.pending) == 0 {
		return nil
	}
	out := make([]SlowSample, 0, len(t.pending))
	for _, s := range t.items {
		if _, ok := t.pending[s.ID]; ok {
			out = append(out, s)
		}
	}
	clear(t.pending)
	return out
}

// Reset 清空榜单（Slave 换任务时）
func (t *SlowTop) Reset() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.items = nil
	clear(t.pending)
	t.threshold.Store(0)
	t.mu.Unlock()
}

// SlowVerdict 慢请求的共性：多数慢在哪个阶段、集中在哪个接口
type SlowVerdict struct {
	Phase      SlowPhase `json:"phase,omitempty"`       // 过半样本共同的主耗阶段
	PhaseCount int       `json:"phase_count,omitempty"` // 主耗阶段是它的样本数
	API        string    `json:"api,omitempty"`         // 过半样本来自的接口
	APICount   int       `json:"api_count,omitempty"`
	Failed     int       `json:"failed,omitempty"` // 样本里失败的条数（超时多半在这里）
	Total      int       `json:"total"`
}

// SlowVerdictOf 归纳样本共性；样本少于 3 条时不下结论
func SlowVerdictOf(samples []SlowSample) *SlowVerdict {
	if len(samples) < 3 {
		return nil
	}
	v := &SlowVerdict{Total: len(samples)}
	phases := map[SlowPhase]int{}
	apis := map[string]int{}
	for _, s := range samples {
		if p := s.Phase(); p != SlowPhaseUnknown {
			phases[p]++
		}
		if s.API != "" {
			apis[s.API]++
		}
		if !s.Success {
			v.Failed++
		}
	}
	for p, n := range phases {
		if 2*n > len(samples) && n > v.PhaseCount {
			v.Phase, v.PhaseCount = p, n
		}
	}
	if len(apis) > 1 { // 只有一个接口时「集中在它」是废话
		for a, n := range apis {
			if 2*n > len(samples) && n > v.APICount {
				v.API, v.APICount = a, n
			}
		}
	}
	return v
}

// SetSlowSamples 填入最慢请求样本并归纳共性
func (r *Report) SetSlowSamples(samples []SlowSample) {
	r.SlowSamples = samples
	r.SlowVerdict = SlowVerdictOf(samples)
}

// SlowMs 慢请求耗时的写法：一秒以下写毫秒，以上写秒
func SlowMs(ms float64) string {
	if ms >= 1000 {
		return strconv.FormatFloat(ms/1000, 'f', 2, 64) + "s"
	}
	return strconv.FormatFloat(ms, 'f', 0, 64) + "ms"
}
