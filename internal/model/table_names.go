/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\model\table_names.go
 * @Description: 表名常量：模型、仓储、迁移与测试共用同一份，避免各处手写字符串
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

// 表名常量：都从对应模型的 TableName() 取，表名只在一个地方写死
//
// [EN] Table name constants derived from each model's TableName(), so the literal
// [EN] table name only appears once.
var (
	TableNameAuditLog      = AuditLogModel{}.TableName()
	TableNameCase          = CaseModel{}.TableName()
	TableNameCaseRevision  = CaseRevisionModel{}.TableName()
	TableNameDocument      = DocumentModel{}.TableName()
	TableNameFolder        = FolderModel{}.TableName()
	TableNamePlan          = PlanModel{}.TableName()
	TableNamePlanStage     = PlanStageModel{}.TableName()
	TableNamePlanStageCase = PlanStageCaseModel{}.TableName()
	TableNamePlanRun       = PlanRunModel{}.TableName()
	TableNameRun           = RunModel{}.TableName()
	TableNameDimCase       = DimCaseModel{}.TableName()
	TableNameDimPlan       = DimPlanModel{}.TableName()
	TableNameDimSlave      = DimSlaveModel{}.TableName()
	TableNameFactRun       = FactRunModel{}.TableName()
	TableNameFactRunMinute = FactRunMinuteModel{}.TableName()
	TableNameAggPlanDaily  = AggPlanDailyModel{}.TableName()
)

// Models 返回全部需要建表的模型实例：迁移与模型契约测试共用
//
// [EN] Models returns every model that owns a table; migration and the model
// [EN] contract test share this list.
func Models() []any {
	return []any{
		&AuditLogModel{},
		&CaseModel{},
		&CaseRevisionModel{},
		&DocumentModel{},
		&FolderModel{},
		&PlanModel{},
		&PlanStageModel{},
		&PlanStageCaseModel{},
		&PlanRunModel{},
		&RunModel{},
		&DimCaseModel{},
		&DimPlanModel{},
		&DimSlaveModel{},
		&FactRunModel{},
		&FactRunMinuteModel{},
		&AggPlanDailyModel{},
	}
}
