/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\model\model_audit.go
 * @Description: 管理操作审计模型（ops.audit_log）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import "time"

// AuditLogModel 审计记录（ops.audit_log）
//
// 只追加不修改：审计的价值在于「当时发生了什么」，
// 控制台的环形缓冲只负责当前会话，回溯靠这张表
type AuditLogModel struct {
	ID      uint64    `gorm:"column:id;primaryKey;autoIncrement;comment:主键ID" json:"id"`
	Time    time.Time `gorm:"column:occurred_at;not null;index;comment:操作发生时间" json:"time"`
	Actor   string    `gorm:"column:actor;type:text;comment:操作人" json:"actor"`
	Action  string    `gorm:"column:action;type:text;comment:动作标识" json:"action"`
	Target  string    `gorm:"column:target;type:text;comment:操作对象" json:"target"`
	Remote  string    `gorm:"column:remote;type:text;comment:来源地址" json:"remote"`
	Allowed bool      `gorm:"column:allowed;not null;default:false;comment:是否放行" json:"allowed"`
	Reason  string    `gorm:"column:reason;type:text;comment:放行或拒绝原因" json:"reason"`
}

// AuditEntry 一条管理操作记录（内存与控制台共用）
type AuditEntry struct {
	Time    time.Time `json:"time"`
	Actor   string    `json:"actor"`   // 令牌名或匿名
	Action  string    `json:"action"`  // POST /api/v1/tasks/{id}/start 之类
	Target  string    `json:"target"`  // 任务 ID / Run ID
	Remote  string    `json:"remote"`  // 来源地址
	Allowed bool      `json:"allowed"` // 是否被鉴权放行
	Reason  string    `json:"reason,omitempty"`
}

// ToModel 审计记录转数据库行
func (e AuditEntry) ToModel() *AuditLogModel {
	return &AuditLogModel{
		Time:    e.Time,
		Actor:   e.Actor,
		Action:  e.Action,
		Target:  e.Target,
		Remote:  e.Remote,
		Allowed: e.Allowed,
		Reason:  e.Reason,
	}
}

// ToEntry 数据库行转审计记录
func (m *AuditLogModel) ToEntry() AuditEntry {
	if m == nil {
		return AuditEntry{}
	}
	return AuditEntry{
		Time:    m.Time,
		Actor:   m.Actor,
		Action:  m.Action,
		Target:  m.Target,
		Remote:  m.Remote,
		Allowed: m.Allowed,
		Reason:  m.Reason,
	}
}

// TableName 指定表名 | [EN] Table name
func (AuditLogModel) TableName() string { return SchemaOps + ".audit_log" }

// TableComment 指定表注释 | [EN] Table comment
func (AuditLogModel) TableComment() string { return "管理操作审计日志" }
