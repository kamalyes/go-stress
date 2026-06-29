/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\discovery\register.go
 * @Description: 生态发现能力域注册入口：技能清单/创建、多厂商技能与 MCP 检索、导入
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package discovery

import "github.com/kamalyes/go-stress/internal/mcp/core"

// Register 注册技能与生态检索工具
func Register(s *core.Registry) {
	registerSkillTools(s)
	registerEcosystemTools(s)
}
