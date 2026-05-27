/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\cmd\go-stress-tui\main.go
 * @Description: 终端精简二进制：只含 TUI 与 SSE 订阅，不打包 Web 资源与压测引擎，体积更小
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/kamalyes/go-stress/internal/terminal"
)

var (
	url      = "http://127.0.0.1:8080"
	token    = ""
	interval = 2 * time.Second
	watch    = false
	scope    = ""
	task     = ""
	slave    = ""
	since    = ""
)

func main() {
	flag.StringVar(&url, "url", url, "Master 控制台地址（默认 http://127.0.0.1:8080）")
	flag.StringVar(&token, "token", token, "访问令牌，默认读取 GO_STRESS_API_TOKEN")
	flag.DurationVar(&interval, "interval", interval, "TUI 刷新间隔")
	flag.BoolVar(&watch, "watch", false, "以 SSE 流式订阅事件而不是打开 TUI")
	flag.StringVar(&scope, "scope", scope, "订阅事件范围（如 report / all）")
	flag.StringVar(&task, "task", task, "只订阅指定任务事件")
	flag.StringVar(&slave, "slave", slave, "只订阅指定节点事件")
	flag.StringVar(&since, "since", since, "从指定事件序号续传（Last-Event-ID）")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "go-stress-tui 终端精简版：会话 / 任务 / 计划 / 节点 / 通知 / 模型 / 角色仪表盘与 SSE 订阅")
		fmt.Fprintln(os.Stderr, "TUI 内按 / 输入命令切换视图（/session /task /plan /node /notify /model /agent），←/→ 切换会话或视图")
		flag.PrintDefaults()
	}
	flag.Parse()

	if watch {
		terminal.RunWatch(terminal.WatchOptions{URL: url, Token: token, Scope: scope, Task: task, Slave: slave, Since: since})
		return
	}
	terminal.RunTUI(terminal.Options{URL: url, Token: token, Interval: interval})
}
