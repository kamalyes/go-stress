/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 12:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 12:00:00
 * @FilePath: \go-stress\bootstrap\signal.go
 * @Description: Master / Slave 共用的中断信号监听
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/kamalyes/go-logger"
)

// watchStopSignal 监听 SIGINT/SIGTERM，收到信号后调用 stop
//
// Master 与 Slave 都要在 Ctrl+C / SIGTERM 时取消上下文；这段此前各写一遍，
// 提示语与监听集合很容易只改一边
//
// [EN] Watches SIGINT/SIGTERM and calls stop once. Both Master and Slave need it on Ctrl+C / SIGTERM, and the two
// copies could drift in wording or in the set of signals they watch.
func watchStopSignal(log logger.ILogger, stop func()) {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	go func() {
		<-sigCh
		log.Warn("⚠️  收到中断信号，正在停止...")
		stop()
	}()
}
