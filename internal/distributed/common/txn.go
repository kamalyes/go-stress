/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 00:00:00
 * @FilePath: \go-stress\internal\distributed\common\txn.go
 * @Description: 业务事务窗口与 proto 的互转
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package common

import (
	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// TxnSumsToProto 窗口增量转 proto；窗口内没有完成的事务时返回 nil，不占上报体积
func TxnSumsToProto(s statistics.TxnSums) *pb.TxnWindow {
	if s.Total == 0 {
		return nil
	}
	idx, counts := encodeSparseHistogram(s.Hist)
	return &pb.TxnWindow{
		Total:     s.Total,
		Success:   s.Success,
		Nanos:     s.Nanos,
		Steps:     int32(s.Steps),
		Histogram: &pb.SparseLatencyHistogram{Indices: idx, Counts: counts},
	}
}

// TxnSumsFromProto proto 转累计量；nil 为零值
func TxnSumsFromProto(w *pb.TxnWindow) statistics.TxnSums {
	if w == nil {
		return statistics.TxnSums{}
	}
	return statistics.TxnSums{
		Total:   w.Total,
		Success: w.Success,
		Nanos:   w.Nanos,
		Steps:   int(w.Steps),
		Hist:    decodeSparseHistogram(w.Histogram),
	}
}
