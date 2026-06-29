/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\distributed\master\pb_time.go
 * @Description: 模型时间字段（google.protobuf.Timestamp）与 time.Time 的互转
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"
)

// tsOf 把 time.Time 转成模型里的时间字段
//
// 零值转成 nil 而不是 1970-01-01：未开始 / 未结束的任务在 JSON 里应该
// 是「没有这个字段」，不是一个看起来像真时间的假值
//
// [EN] Converts time.Time into the model's timestamp field. A zero time becomes nil so unset fields
// [EN] serialize as absent instead of 1970-01-01.
func tsOf(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

// TimeOf 把模型里的时间字段还原成 time.Time，nil 视为零值
// [EN] Converts a model timestamp back into time.Time; nil means the zero time
func TimeOf(ts *timestamppb.Timestamp) time.Time {
	if ts == nil {
		return time.Time{}
	}
	return ts.AsTime()
}
