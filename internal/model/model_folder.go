/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\model\model_folder.go
 * @Description: 目录树模型（ops.folders）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

// FolderModel 目录节点（ops.folders）
//
// 邻接表负责父子增删改，物化路径 path 负责一次查询取整棵子树；
// 目录是纯展示层结构，用例与计划都只引用 folder_id，不复制路径
type FolderModel struct {
	ID          string  `gorm:"column:id;type:text;primaryKey;comment:目录ID" json:"id"`
	ParentID    *string `gorm:"column:parent_id;type:text;index;comment:父目录ID（空为根）" json:"parent_id"`
	Name        string  `gorm:"column:name;type:text;not null;comment:目录名称" json:"name"`
	Path        string  `gorm:"column:path;type:text;not null;uniqueIndex;comment:物化路径" json:"path"`
	Level       int     `gorm:"column:level;not null;default:1;comment:目录层级" json:"level"`
	Sort        int     `gorm:"column:sort;not null;default:0;comment:同级排序" json:"sort"`
	System      bool    `gorm:"column:system;not null;default:false;comment:是否系统内置" json:"system"`
	AuditFields `gorm:"embedded"`
}

// TableName 指定表名 | [EN] Table name
func (FolderModel) TableName() string { return SchemaOps + ".folders" }

// TableComment 指定表注释 | [EN] Table comment
func (FolderModel) TableComment() string { return "目录树" }
