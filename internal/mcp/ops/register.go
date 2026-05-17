/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\ops\register.go
 * @Description: 运维能力域注册入口：k3s/Kubernetes、网络诊断与系统监控
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package ops

import "github.com/kamalyes/go-stress/internal/mcp/core"

// Register 注册全部运维工具
func Register(s *core.Registry) {
	registerClusterTools(s)
	registerNetworkTools(s)
	registerMonitorTools(s)
}
