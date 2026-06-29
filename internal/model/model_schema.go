/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\model\model_schema.go
 * @Description: 控制台数据库的分层 schema 名称：模型、仓储与迁移共用同一份常量
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */

// Package model 收纳控制台资产的 GORM 模型
//
// 只放「表结构 + 表名」，不放查询与业务：仓储层负责读写，服务层负责编排，
// 这样模型可以被仓储、ETL 与测试同时引用而不引入任何 IO 依赖
//
// [EN] Package model holds the GORM models of console assets. It carries table
// [EN] structure and table names only — no queries, no business rules — so the
// [EN] repository, the ETL and tests can all share it without any IO dependency.
package model

// 分层 schema 名称：按数仓思路组织，三层职责不混
//
//	ops —— 明细层：控制台直接读写的业务实体（目录、用例、计划、运行记录）
//	dw  —— 维度/事实层：运行结束后由 ETL 落库，只追加不修改
//	ads —— 应用层：视图形式给控制台出 KPI 与趋势，不落地原始数据
const (
	SchemaOps = "ops" // 明细层
	SchemaDW  = "dw"  // 维度与事实层
	SchemaADS = "ads" // 应用层
)
