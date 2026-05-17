/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\control\convert.go
 * @Description: 传输层转换：只有控制面自己的消息在这里转换，领域模型一律直接用 proto
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package control

import (
	controlpb "github.com/kamalyes/go-stress/apis/control"
)

// 领域模型（stress.v1）在 master 内存里就是 proto 消息，控制面把它们原样放进
// 响应里，不做第二层结构转换；这里只保留 control.v1 独有的消息映射。
//
// [EN] Domain models (stress.v1) already are proto messages inside master and are placed into responses
// [EN] as-is, with no second structure; only control.v1-specific messages are mapped here.

// toPBStateCounts 状态计数 → 类型化消息
//
// 上游是 master 的 map 汇总，转换只在这层发生：传输层不暴露 map 的键名。
//
// [EN] State counters to the typed message. The upstream is master's map summary; the mapping happens only
// [EN] here so the transport never exposes the map keys.
func toPBStateCounts(in map[string]int) *controlpb.SlaveStateCounts {
	if len(in) == 0 {
		return nil
	}
	return &controlpb.SlaveStateCounts{
		Idle:    int32(in["idle"]),
		Running: int32(in["running"]),
		Offline: int32(in["offline"]),
		Error:   int32(in["error"]),
		Online:  int32(in["online"]),
	}
}
