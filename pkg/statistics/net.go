/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 00:00:00
 * @FilePath: \go-stress\pkg\statistics\net.go
 * @Description: 网络吞吐：连接层收发字节的总量、平均与峰值带宽
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

// NetResult 压测期间的网络吞吐，口径同 k6 的 data_received / data_sent
//
// 字节数在连接上计，包含请求头、响应头与 TLS 开销，和网卡上实际跑的流量一致；
// 带宽打满时 QPS 上不去而延迟跟着涨，看这里就知道是不是网络瓶颈
type NetResult struct {
	RxBytes   uint64  `json:"rx_bytes"`    // 累计接收字节
	TxBytes   uint64  `json:"tx_bytes"`    // 累计发送字节
	RxBps     float64 `json:"rx_bps"`      // 平均接收带宽（字节/秒），分母同 QPS 的施压时长
	TxBps     float64 `json:"tx_bps"`      // 平均发送带宽（字节/秒）
	PeakRxBps float64 `json:"peak_rx_bps"` // 单个窗口的最高接收带宽（字节/秒）
	PeakTxBps float64 `json:"peak_tx_bps"` // 单个窗口的最高发送带宽（字节/秒）
	// AvgRxPerReq 每个请求平均接收字节：同样的 QPS 下响应变大，带宽会先于服务端打满
	AvgRxPerReq float64 `json:"avg_rx_per_req"`
	AvgTxPerReq float64 `json:"avg_tx_per_req"`
}

// NetFromSeries 由时序汇总网络吞吐；没有时序或全程没有计到字节时返回 nil
//
// 总量直接取各窗口之和：时序的每个窗口是连接计数的差分，相加恰好等于全程，
// 与按请求数、QPS 一样不需要再单独上报一份总计
func NetFromSeries(ts *TimeSeriesData, totalRequests uint64, qps float64) *NetResult {
	if ts == nil || len(ts.Points) == 0 {
		return nil
	}
	r := &NetResult{}
	for _, p := range ts.Points {
		r.RxBytes += p.Rx
		r.TxBytes += p.Tx
		sec := windowActiveSeconds(p, ts.IntervalSec)
		r.PeakRxBps = max(r.PeakRxBps, float64(p.Rx)/sec)
		r.PeakTxBps = max(r.PeakTxBps, float64(p.Tx)/sec)
	}
	if r.RxBytes == 0 && r.TxBytes == 0 {
		return nil
	}
	if loadSec := LoadSeconds(totalRequests, qps); loadSec > 0 {
		r.RxBps = float64(r.RxBytes) / loadSec
		r.TxBps = float64(r.TxBytes) / loadSec
	}
	if totalRequests > 0 {
		r.AvgRxPerReq = float64(r.RxBytes) / float64(totalRequests)
		r.AvgTxPerReq = float64(r.TxBytes) / float64(totalRequests)
	}
	return r
}

// windowActiveSeconds 窗口里实际施压的秒数，与该点 QPS 同一个分母
//
// 首尾窗口往往只压了一部分时间，按整秒折算会低估速率，算出的峰值甚至低于全程平均；
// 点上的 QPS 已按实际施压时长折算，Req / QPS 即这个时长
func windowActiveSeconds(p TimeSeriesPoint, interval int64) float64 {
	if p.Req > 0 && p.QPS > 0 {
		return float64(p.Req) / p.QPS
	}
	return float64(max(interval, 1))
}
