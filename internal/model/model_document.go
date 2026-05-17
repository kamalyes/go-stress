/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\model\model_document.go
 * @Description: 配置文档模型（ops.documents）：凭证、通知、公共数据源各存一行
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import "time"

// DocumentModel 配置文档（ops.documents）
//
// 凭证、通知、公共数据源都是「整份读写」的小 JSON，拆表不会带来查询收益，
// 反而让加密字段的迁移变复杂；这里按命名空间各存一行
type DocumentModel struct {
	Namespace string    `gorm:"column:namespace;type:text;primaryKey;comment:命名空间（secrets/notify/datasources/api_defs）" json:"namespace"`
	Payload   string    `gorm:"column:payload;type:text;not null;comment:文档正文（JSON）" json:"payload"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null;comment:更新时间" json:"updated_at"`
}

// TableName 指定表名 | [EN] Table name
func (DocumentModel) TableName() string { return SchemaOps + ".documents" }

// TableComment 指定表注释 | [EN] Table comment
func (DocumentModel) TableComment() string { return "配置文档（整份读写的 JSON）" }
