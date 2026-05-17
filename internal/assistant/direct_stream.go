/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:56:00
 * @FilePath: \go-stress\assistant\direct_stream.go
 * @Description: 直出文本的流式推送：按小段带间隔下发，长答案也是逐步出现
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"time"
)

// 直出内容的推送节奏
//
// 之前一次 400 字地推，前端一屏直接糊上来，看起来像「没有流式」；
// 拆成小段并留出短间隔后，长答案也是逐段长出来的，内容本身不变
const (
	directChunkRunes = 28
	directChunkDelay = 12 * time.Millisecond
)

// streamDirectText 把直出文本分小段推给前端；ctx 取消时立刻停手
func streamDirectText(ctx context.Context, text string, emit func(Event)) {
	if text == "" {
		return
	}

	timer := time.NewTimer(directChunkDelay)
	defer timer.Stop()

	for index, chunk := range splitRunes(text, directChunkRunes) {
		if index > 0 {
			timer.Reset(directChunkDelay)
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
		}
		emit(Event{Type: "text", Delta: chunk})
	}
}
