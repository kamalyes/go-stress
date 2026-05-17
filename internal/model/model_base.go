/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\model\model_base.go
 * @Description: 模型公共字段与表级约定
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import "time"

// AuditFields 审计字段：创建时间与更新时间
//
// 各业务表按需内嵌（`gorm:"embedded"`），库里列名与注释只在这一处定义，
// 避免每张表各写一遍 created_at / updated_at 出现口径漂移
//
// [EN] Audit columns embedded by business tables, defined once so every table
// [EN] shares the same column names and comments.
type AuditFields struct {
	CreatedAt time.Time `gorm:"column:created_at;not null;comment:创建时间" json:"created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null;comment:更新时间" json:"updated_at"`
}
