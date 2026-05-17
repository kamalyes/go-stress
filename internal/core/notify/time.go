/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\notify\time.go
 * @Description: 通知消息里的模型时间与 time.Time 互转
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package notify

import (
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"
)

// tsOf 把 time.Time 转成模型里的时间字段，零值转成 nil
//
// [EN] Converts time.Time into the model timestamp field; zero becomes nil.
func tsOf(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

// TimeOf 把模型里的时间字段还原成 time.Time，nil 视为零值
//
// [EN] Converts a model timestamp back into time.Time; nil means the zero time.
func TimeOf(ts *timestamppb.Timestamp) time.Time {
	if ts == nil {
		return time.Time{}
	}
	return ts.AsTime()
}
