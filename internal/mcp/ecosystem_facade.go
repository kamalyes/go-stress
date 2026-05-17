/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\ecosystem_facade.go
 * @Description: 生态发现门面：对外类型别名与薄委托，终端与控制台无需感知子包
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package mcp

import "github.com/kamalyes/go-stress/internal/mcp/discovery"

// 生态检索与导入的对外类型
type (
	EcosystemItem      = discovery.EcosystemItem
	EcosystemQuery     = discovery.EcosystemQuery
	EcosystemReport    = discovery.EcosystemReport
	SkillImportRequest = discovery.SkillImportRequest
	SkillImportResult  = discovery.SkillImportResult
)

// SourceNames 支持的技能 / MCP 来源
func SourceNames() []string { return discovery.SourceNames() }

// SearchEcosystem 按关键词检索多厂商技能与 MCP 配置
func SearchEcosystem(query EcosystemQuery) EcosystemReport {
	return discovery.SearchEcosystem(query)
}

// ImportSkill 把技能文档导入本地技能目录
func ImportSkill(req SkillImportRequest) SkillImportResult {
	return discovery.ImportSkill(req)
}
