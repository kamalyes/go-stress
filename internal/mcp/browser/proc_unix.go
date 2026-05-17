//go:build !windows

/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 02:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 02:10:00
 * @FilePath: \go-stress\mcp\browser_proc_unix.go
 * @Description: 非 Windows 平台：浏览器进程放进独立进程组，便于整体回收
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// setChildProcessGroup 让浏览器单独成组，退出时能连带回收子进程
func setChildProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killChromeProcess 杀掉整个进程组；Chrome 的渲染进程都是同组子进程
func killChromeProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		_ = cmd.Process.Kill()
	}
}

// terminateProfileProcesses 结束还占着同一用户目录的残留浏览器
//
// 用户目录是本工具专用的：Master 被强杀后 Chrome 单例锁没释放，
// 新进程会直接退出，表现为调试端口永远不就绪
func terminateProfileProcesses(profile string) {
	if strings.TrimSpace(profile) == "" {
		return
	}
	output, err := exec.Command("pgrep", "-f", "user-data-dir="+profile).Output()
	if err != nil {
		return
	}
	for _, field := range strings.Fields(string(output)) {
		pid, convErr := strconv.Atoi(field)
		if convErr != nil || pid <= 0 || pid == os.Getpid() {
			continue
		}
		if process, findErr := os.FindProcess(pid); findErr == nil {
			_ = process.Kill()
		}
	}
	// 等单例锁释放，否则新进程仍可能被顶掉
	time.Sleep(300 * time.Millisecond)
}
