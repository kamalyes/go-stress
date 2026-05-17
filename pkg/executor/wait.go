/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:00:00
 * @FilePath: \go-stress\executor\wait.go
 * @Description: 可取消的定时等待：思考时间、速率限流、ramp-up 与暂停轮询共用
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"time"
)

// waitCtx 等待 d 时长，ctx 提前结束时返回 false
//
// 压测里的每次等待都必须能被打断：思考时间、令牌间隔、ramp-up 启动间隔与暂停轮询
// 原先各写一份 timer + select，取消路径稍有出入就会表现为「按了中断却迟迟不停」
//
// [EN] Waits for d and returns false if ctx ends first. Every wait in a load test must be interruptible; the four call
// sites used to repeat the timer/select dance, and any drift in the cancel path showed up as a slow shutdown.
func waitCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}

	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}
