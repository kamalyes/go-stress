package statistics

import (
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-stress/pkg/types"
)

// PhaseSums HTTP 分阶段耗时的累加量
//
// 只存计数与各段纳秒之和：跨窗口、跨节点直接相加就是全局值，不必搬运逐条数据
//
// [EN] Additive HTTP phase totals: counts plus per-phase nanosecond sums, mergeable across windows and slaves.
type PhaseSums struct {
	Count    uint64 // 采到完整阶段的请求数
	NewConns uint64 // 其中新建连接的请求数
	Blocked  uint64
	DNS      uint64
	Connect  uint64
	TLS      uint64
	Send     uint64
	Wait     uint64
	Receive  uint64
}

// Record 累加一条请求；没采到阶段的忽略
func (s *PhaseSums) Record(t types.HTTPTiming) {
	if !t.Traced {
		return
	}
	s.Count++
	if !t.Reused {
		s.NewConns++
	}
	s.Blocked += uint64(t.Blocked)
	s.DNS += uint64(t.DNS)
	s.Connect += uint64(t.Connect)
	s.TLS += uint64(t.TLS)
	s.Send += uint64(t.Send)
	s.Wait += uint64(t.Wait)
	s.Receive += uint64(t.Receive)
}

// Add 合并另一份累加量
func (s *PhaseSums) Add(o PhaseSums) {
	s.Count += o.Count
	s.NewConns += o.NewConns
	s.Blocked += o.Blocked
	s.DNS += o.DNS
	s.Connect += o.Connect
	s.TLS += o.TLS
	s.Send += o.Send
	s.Wait += o.Wait
	s.Receive += o.Receive
}

// PhaseBreakdown 报告里的分阶段耗时
//
// 各段均值按全部采样请求平均（与 k6 同口径），各段相加约等于平均延迟；
// 握手类开销另给按新建连接平均的值，看单次建连有多贵
//
// [EN] Report view of HTTP phases: per-phase means over all sampled requests, plus handshake cost per new connection.
type PhaseBreakdown struct {
	Samples       uint64  `json:"samples"`         // 采到阶段的请求数
	NewConns      uint64  `json:"new_conns"`       // 新建连接次数
	ConnReuseRate float64 `json:"conn_reuse_rate"` // 连接复用率（百分比）
	Blocked       float64 `json:"blocked_ms"`      // 等连接
	DNS           float64 `json:"dns_ms"`          // DNS 解析
	Connect       float64 `json:"connect_ms"`      // TCP 建连
	TLS           float64 `json:"tls_ms"`          // TLS 握手
	Send          float64 `json:"send_ms"`         // 发送请求
	Wait          float64 `json:"wait_ms"`         // 等待首字节（TTFB）
	Receive       float64 `json:"receive_ms"`      // 接收响应体
	HandshakeAvg  float64 `json:"handshake_ms"`    // 每次新建连接的 DNS+建连+TLS 平均耗时
}

// Result 转成报告视图；没有采样时返回 nil，报告不画这一块
func (s PhaseSums) Result() *PhaseBreakdown {
	if s.Count == 0 {
		return nil
	}
	avg := func(sum uint64) float64 { return roundMs(float64(sum) / float64(s.Count) / 1e6) }
	b := &PhaseBreakdown{
		Samples:       s.Count,
		NewConns:      s.NewConns,
		ConnReuseRate: RoundPct(float64(s.Count-s.NewConns) / float64(s.Count) * 100),
		Blocked:       avg(s.Blocked),
		DNS:           avg(s.DNS),
		Connect:       avg(s.Connect),
		TLS:           avg(s.TLS),
		Send:          avg(s.Send),
		Wait:          avg(s.Wait),
		Receive:       avg(s.Receive),
	}
	if s.NewConns > 0 {
		b.HandshakeAvg = roundMs(float64(s.DNS+s.Connect+s.TLS) / float64(s.NewConns) / 1e6)
	}
	return b
}

// roundMs 毫秒保留三位小数（到微秒）
func roundMs(v float64) float64 { return float64(int64(v*1000+0.5)) / 1000 }

// RoundPct 百分比保留两位小数
func RoundPct(v float64) float64 { return float64(int64(v*100+0.5)) / 100 }

// phaseCounters 并发累加的 PhaseSums：每请求只做几次原子加，不加锁
type phaseCounters struct {
	count, newConns                                 atomic.Uint64
	blocked, dns, connect, tls, send, wait, receive atomic.Uint64
}

func (c *phaseCounters) record(t types.HTTPTiming) {
	if !t.Traced {
		return
	}
	c.count.Add(1)
	if !t.Reused {
		c.newConns.Add(1)
	}
	addDur := func(v *atomic.Uint64, d time.Duration) {
		if d > 0 {
			v.Add(uint64(d))
		}
	}
	addDur(&c.blocked, t.Blocked)
	addDur(&c.dns, t.DNS)
	addDur(&c.connect, t.Connect)
	addDur(&c.tls, t.TLS)
	addDur(&c.send, t.Send)
	addDur(&c.wait, t.Wait)
	addDur(&c.receive, t.Receive)
}

func (c *phaseCounters) snapshot() PhaseSums {
	return PhaseSums{
		Count:    c.count.Load(),
		NewConns: c.newConns.Load(),
		Blocked:  c.blocked.Load(),
		DNS:      c.dns.Load(),
		Connect:  c.connect.Load(),
		TLS:      c.tls.Load(),
		Send:     c.send.Load(),
		Wait:     c.wait.Load(),
		Receive:  c.receive.Load(),
	}
}
