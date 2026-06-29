/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\fsx\register.go
 * @Description: 文件系统能力域注册入口：读写、编辑、列目录、检索与命令执行
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package fsx

import "github.com/kamalyes/go-stress/internal/mcp/core"

// Register 注册全部文件与命令工具
func Register(s *core.Registry) {
	registerWorkspaceTools(s)
	registerGrepTool(s)
}
