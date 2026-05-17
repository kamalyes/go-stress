/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\app\worker\signal.go
 * @Description: Worker 进程信号监听：收到 SIGINT/SIGTERM 后触发优雅退出
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package worker

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/kamalyes/go-logger"
)

// watchStopSignal 监听 SIGINT/SIGTERM，收到信号后调用 stop
//
// 收到第一次信号只做优雅退出；连按两次直接由系统默认处理强杀，
// 避免退出流程卡住时无法终止进程。
//
// [EN] Watches SIGINT/SIGTERM and invokes stop once; a second signal falls back to the default
// [EN] handler so a stuck shutdown can still be killed.
func watchStopSignal(log logger.ILogger, stop func()) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-ch
		log.InfoKV("收到退出信号，开始优雅退出", "signal", sig.String())
		signal.Stop(ch)
		stop()
	}()
}
