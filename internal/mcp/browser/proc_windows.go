//go:build windows

/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 02:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 02:10:00
 * @FilePath: \go-stress\mcp\browser_proc_windows.go
 * @Description: Windows 平台：只杀浏览器主进程
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import "os/exec"

// setChildProcessGroup Windows 无进程组语义，保持默认
func setChildProcessGroup(_ *exec.Cmd) {}

// killChromeProcess 结束浏览器主进程
func killChromeProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
}

// terminateProfileProcesses Windows 下不做进程级清理，交给 Chrome 自己的单例逻辑
func terminateProfileProcesses(_ string) {}
