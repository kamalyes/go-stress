/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\cmd\go-stress\tui.go
 * @Description: 完整二进制里的 TUI / watch 子命令入口，实际实现位于 internal/terminal
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package main

import (
	"flag"
	"time"

	"github.com/kamalyes/go-stress/internal/terminal"
)

var (
	tuiURL      = "http://127.0.0.1:8080"
	tuiToken    = ""
	tuiInterval = 2 * time.Second

	watchURL   = "http://127.0.0.1:8080"
	watchToken = ""
	watchScope = ""
	watchTask  = ""
	watchSlave = ""
	watchSince = ""
)

func registerTuiFlags() {
	flag.StringVar(&tuiURL, "tui-url", tuiURL, "Master 控制台地址（默认 http://127.0.0.1:8080）")
	flag.StringVar(&tuiToken, "tui-token", tuiToken, "访问令牌，默认读取 GO_STRESS_API_TOKEN")
	flag.DurationVar(&tuiInterval, "tui-interval", tuiInterval, "TUI 刷新间隔")
	flag.StringVar(&watchURL, "watch-url", watchURL, "Master 控制台地址（默认 http://127.0.0.1:8080）")
	flag.StringVar(&watchToken, "watch-token", watchToken, "访问令牌，默认读取 GO_STRESS_API_TOKEN")
	flag.StringVar(&watchScope, "watch-scope", watchScope, "事件范围（如 report / all）")
	flag.StringVar(&watchTask, "watch-task", watchTask, "只订阅指定任务事件")
	flag.StringVar(&watchSlave, "watch-slave", watchSlave, "只订阅指定节点事件")
	flag.StringVar(&watchSince, "watch-since", watchSince, "从指定事件序号续传（Last-Event-ID）")
}

func runTUI() {
	terminal.RunTUI(terminal.Options{URL: tuiURL, Token: tuiToken, Interval: tuiInterval})
}

func runWatch() {
	terminal.RunWatch(terminal.WatchOptions{
		URL: watchURL, Token: watchToken, Scope: watchScope, Task: watchTask, Slave: watchSlave, Since: watchSince,
	})
}
