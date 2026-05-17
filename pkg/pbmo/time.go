/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\pkg\pbmo\time.go
 * @Description: 时间字段与 protobuf Timestamp 的互转，以及转换过程中的时间字段识别
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package pbmo

import (
	"reflect"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"
)

var (
	timeType             = reflect.TypeOf(time.Time{})
	timePtrType          = reflect.TypeOf((*time.Time)(nil))
	timestampPtrType     = reflect.TypeOf((*timestamppb.Timestamp)(nil))
	timestamppbTimestamp = reflect.TypeOf(timestamppb.Timestamp{})
)

// TimeToProtoTimestamp 零值时间转成 nil：未设置的时间在 JSON 里应该是缺省，不是 1970-01-01
//
// [EN] A zero time becomes nil, so unset times serialize as absent instead of 1970-01-01.
func TimeToProtoTimestamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

// TimePointerToProtoTimestamp 可空时间转 Timestamp
// [EN] Nullable time to Timestamp
func TimePointerToProtoTimestamp(t *time.Time) *timestamppb.Timestamp {
	if t == nil || t.IsZero() {
		return nil
	}
	return timestamppb.New(*t)
}

// ProtoTimestampToTime Timestamp 转时间，nil 视为零值
// [EN] Timestamp to time; nil means the zero time
func ProtoTimestampToTime(ts *timestamppb.Timestamp) time.Time {
	if ts == nil {
		return time.Time{}
	}
	return ts.AsTime()
}

// ProtoTimestampToTimePointer Timestamp 转可空时间，nil 视为未设置
// [EN] Timestamp to nullable time; nil means unset
func ProtoTimestampToTimePointer(ts *timestamppb.Timestamp) *time.Time {
	if ts == nil {
		return nil
	}
	t := ts.AsTime()
	return &t
}

// ProtoTimestampIsZero Timestamp 是否为零值或未设置
// [EN] Whether the Timestamp is unset or zero
func ProtoTimestampIsZero(ts *timestamppb.Timestamp) bool {
	return ts == nil || ts.AsTime().IsZero()
}

// convertTime 处理时间字段；返回 handled=true 表示已处理（含错误）
func convertTime(dst, src reflect.Value) (bool, error) {
	switch src.Type() {
	case timeType:
		if dst.Type() != timestampPtrType {
			return false, nil
		}
		t := src.Interface().(time.Time)
		if t.IsZero() {
			return true, nil
		}
		dst.Set(reflect.ValueOf(timestamppb.New(t)))
		return true, nil

	case timePtrType:
		if dst.Type() != timestampPtrType {
			return false, nil
		}
		ptr := src.Interface().(*time.Time)
		if ptr == nil || ptr.IsZero() {
			return true, nil
		}
		dst.Set(reflect.ValueOf(timestamppb.New(*ptr)))
		return true, nil

	case timestampPtrType:
		ts := src.Interface().(*timestamppb.Timestamp)
		switch dst.Type() {
		case timeType:
			if ts == nil {
				return true, nil
			}
			dst.Set(reflect.ValueOf(ts.AsTime()))
			return true, nil
		case timePtrType:
			if ts == nil {
				return true, nil
			}
			t := ts.AsTime()
			dst.Set(reflect.ValueOf(&t))
			return true, nil
		}
	}
	return false, nil
}
