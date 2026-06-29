/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-03-12 17:05:16
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-03-12 17:28:36
 * @FilePath: \go-stress\internal\distributed\common\proto_codec.go
 * @Description: 统计数据与协议消息的互转
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package common

import (
	"strconv"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
)

func statusCodesToProto(m map[int]uint64) map[string]int64 {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]int64, len(m))
	for code, n := range m {
		out[strconv.Itoa(code)] = int64(n)
	}
	return out
}

func statusCodesFromProto(m map[string]int64) map[int]uint64 {
	if len(m) == 0 {
		return nil
	}
	out := make(map[int]uint64, len(m))
	for code, n := range m {
		// 解析失败的键直接丢弃：状态码不是数字说明上游数据已经坏了，
		// 塞进 0 这一桶只会在报告里多出一行看不懂的 "0"
		if c, err := strconv.Atoi(code); err == nil {
			out[c] += uint64(n)
		}
	}
	return out
}

// StatusCodesToInt32 上报窗口的状态码表（字符串键）转成模型里的 int32 键
//
// Slave 上报用的是 HTTP 报文里的字符串键，内存模型用的是 int32：
// 解析失败的键直接丢弃，塞进 0 只会在报告里多出一行看不懂的 "0"
func StatusCodesToInt32(m map[string]int64) map[int32]int64 {
	if len(m) == 0 {
		return nil
	}
	out := make(map[int32]int64, len(m))
	for code, n := range m {
		if c, err := strconv.Atoi(code); err == nil {
			out[int32(c)] += n
		}
	}
	return out
}

// StatusCodesToWire 内存模型的状态码表（int32 键）转回线格式的十进制字符串键
func StatusCodesToWire(m map[int32]int64) map[string]int64 {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]int64, len(m))
	for code, n := range m {
		out[strconv.Itoa(int(code))] = n
	}
	return out
}

func checksToProto(checks []statistics.CheckStat) []*pb.CheckStatData {
	if len(checks) == 0 {
		return nil
	}
	out := make([]*pb.CheckStatData, 0, len(checks))
	for _, c := range checks {
		out = append(out, &pb.CheckStatData{
			Type:        c.Type,
			Field:       c.Field,
			Operator:    c.Operator,
			Description: c.Description,
			Pass:        int64(c.Pass),
			Fail:        int64(c.Fail),
			PassRate:    c.PassRate,
		})
	}
	return out
}

func checksFromProto(data []*pb.CheckStatData) []statistics.CheckStat {
	if len(data) == 0 {
		return nil
	}
	out := make([]statistics.CheckStat, 0, len(data))
	for _, d := range data {
		if d == nil {
			continue
		}
		out = append(out, statistics.CheckStat{
			CheckKey: statistics.CheckKey{Type: d.Type, Field: d.Field, Operator: d.Operator, Description: d.Description},
			Pass:     uint64(d.Pass),
			Fail:     uint64(d.Fail),
		})
	}
	statistics.FinalizeChecks(out)
	return out
}

func countsToProto(m map[string]uint64) map[string]int64 {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]int64, len(m))
	for k, n := range m {
		out[k] = int64(n)
	}
	return out
}

func countsFromProto(m map[string]int64) map[string]uint64 {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]uint64, len(m))
	for k, n := range m {
		out[k] = uint64(n)
	}
	return out
}

// CopyCountMap 深拷贝计数表，nil 入参返回 nil，与「没有数据」保持同义
//
// 状态码（int 键）与错误文本（string 键）、uint64 与 int64 两张口径此前各有一个
// 复制函数，逻辑完全相同，泛型版一份即可；Master 侧聚合器也复用它
//
// [EN] Deep-copies a count map, returning nil for nil input. The four previous copies (int/string keys,
// uint64/int64 values) were logically identical; the Master aggregator reuses it as well.
func CopyCountMap[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return nil
	}
	out := make(map[K]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// VerificationsToProto 转为 proto 消息（Slave 返回明细用）
func VerificationsToProto(rules []types.VerificationResult) []*pb.VerificationData {
	if len(rules) == 0 {
		return nil
	}
	out := make([]*pb.VerificationData, 0, len(rules))
	for _, v := range rules {
		out = append(out, &pb.VerificationData{
			Type:        string(v.Type),
			Success:     v.Success,
			Skipped:     v.Skipped,
			Message:     v.Message,
			Expect:      v.Expect,
			Actual:      v.Actual,
			Field:       v.Field,
			Operator:    v.Operator,
			Description: v.Description,
		})
	}
	return out
}

// VerificationsFromProto 从 proto 消息还原（Master 透传明细用）
func VerificationsFromProto(data []*pb.VerificationData) []types.VerificationResult {
	if len(data) == 0 {
		return nil
	}
	out := make([]types.VerificationResult, 0, len(data))
	for _, d := range data {
		if d == nil {
			continue
		}
		out = append(out, types.VerificationResult{
			Type:        types.VerifyType(d.Type),
			Success:     d.Success,
			Skipped:     d.Skipped,
			Message:     d.Message,
			Expect:      d.Expect,
			Actual:      d.Actual,
			Field:       d.Field,
			Operator:    d.Operator,
			Description: d.Description,
		})
	}
	return out
}
