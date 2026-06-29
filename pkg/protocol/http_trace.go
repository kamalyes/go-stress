package protocol

import (
	"context"
	"crypto/tls"
	"net/http/httptrace"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-stress/pkg/types"
)

// phaseTrace 采集一次 HTTP 请求各阶段的时间点
//
// 时间点全用原子量：DNS、建连、TLS 的回调跑在拨号协程里，写请求与首字节的回调跑在
// 连接的读写协程里，都可能与 Send 的读取并发；拨号输给空闲连接时，回调甚至会在
// Send 返回后才到。所以每个请求一份，不进对象池，免得迟到的回调写进下一个请求
//
// 时间点存相对 base 的纳秒偏移，0 表示还没发生
//
// [EN] Collects phase timestamps of one HTTP request. Every field is atomic because the hooks run on
// [EN] dial and connection goroutines, possibly after Send has returned; one per request, never pooled.
type phaseTrace struct {
	base time.Time

	getConn, gotConn         atomic.Int64
	dnsStart, dnsDone        atomic.Int64
	connectStart, connectEnd atomic.Int64
	tlsStart, tlsDone        atomic.Int64
	wrote, firstByte         atomic.Int64
	reused                   atomic.Bool

	hooks httptrace.ClientTrace
}

// since 相对 base 的偏移，至少为 1，以便和「未发生」区分
func (t *phaseTrace) since() int64 {
	if d := int64(time.Since(t.base)); d > 0 {
		return d
	}
	return 1
}

// first 只记第一次：并发拨多个地址时以最早的开始为准
func (t *phaseTrace) first(v *atomic.Int64) { v.CompareAndSwap(0, t.since()) }

// newPhaseTrace 创建采集器并把钩子挂进 ctx
func newPhaseTrace(ctx context.Context, base time.Time) (*phaseTrace, context.Context) {
	t := &phaseTrace{base: base}
	t.hooks = httptrace.ClientTrace{
		GetConn: func(string) { t.first(&t.getConn) },
		GotConn: func(info httptrace.GotConnInfo) {
			t.reused.Store(info.Reused)
			t.gotConn.Store(t.since())
		},
		DNSStart:          func(httptrace.DNSStartInfo) { t.first(&t.dnsStart) },
		DNSDone:           func(httptrace.DNSDoneInfo) { t.dnsDone.Store(t.since()) },
		ConnectStart:      func(string, string) { t.first(&t.connectStart) },
		ConnectDone:       func(string, string, error) { t.connectEnd.Store(t.since()) },
		TLSHandshakeStart: func() { t.first(&t.tlsStart) },
		TLSHandshakeDone:  func(tls.ConnectionState, error) { t.tlsDone.Store(t.since()) },
		WroteRequest:      func(httptrace.WroteRequestInfo) { t.wrote.Store(t.since()) },
		GotFirstResponseByte: func() {
			t.firstByte.Store(t.since())
		},
	}
	return t, httptrace.WithClientTrace(ctx, &t.hooks)
}

// span 两个时间点之差；任一端没发生或顺序颠倒时为 0
func span(start, end int64) time.Duration {
	if start == 0 || end <= start {
		return 0
	}
	return time.Duration(end - start)
}

// timing 在响应体读完时调用，total 是从 base 起算的总耗时
//
// 没等到首字节的请求不算采到：失败请求的阶段残缺，混进平均值只会把各段拉偏
func (t *phaseTrace) timing(total time.Duration) types.HTTPTiming {
	got, wrote, fb := t.gotConn.Load(), t.wrote.Load(), t.firstByte.Load()
	if got == 0 || fb == 0 {
		return types.HTTPTiming{}
	}
	// 服务端提前回响应时，写请求的回调可能晚于首字节，此时发送段记到首字节为止
	if wrote == 0 || wrote > fb {
		wrote = fb
	}
	out := types.HTTPTiming{
		Blocked: span(t.getConn.Load(), got),
		Send:    span(got, wrote),
		Wait:    span(wrote, fb),
		Receive: span(fb, int64(total)),
		Reused:  t.reused.Load(),
		Traced:  true,
	}
	// 复用连接没有握手；拿到的连接若不是本请求拨的，迟到的拨号回调也不该算进来
	if !out.Reused {
		out.DNS = span(t.dnsStart.Load(), min(t.dnsDone.Load(), got))
		out.Connect = span(t.connectStart.Load(), min(t.connectEnd.Load(), got))
		out.TLS = span(t.tlsStart.Load(), min(t.tlsDone.Load(), got))
	}
	return out
}
