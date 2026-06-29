/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\stress\register.go
 * @Description: 压测能力域注册入口：配置、试跑、报告、落盘与任务清单
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import "github.com/kamalyes/go-stress/internal/mcp/core"

// Register 注册全部压测相关工具
func Register(s *core.Registry) {
	registerTools(s)
	registerQuickConfigTool(s)
	registerTaskPlanTool(s)
	registerAboutTool(s)
	registerReportTools(s)
	registerSaveTool(s)
	registerReadConfigTool(s)
	registerClusterTools(s)
	registerImportRunTool(s)
	registerRecordTools(s)
	registerPetRemindTool(s)
	registerGRPCTools(s)
	registerSwaggerTools(s)
	registerScriptGuideTool(s)
	registerResourceTools(s)
	registerRequirementTools(s)
	registerWorkflowTools(s)
	registerWorkflowMatchTool(s)
	// 压测 Runbook、任务检查点与跨工具记忆桥
	registerRunbookTools(s)
	registerCheckpointTool(s)
	registerMemoryBridgeTools(s)
}
