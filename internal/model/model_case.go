/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\model\model_case.go
 * @Description: 用例与用例版本模型（ops.cases / ops.case_revisions）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import (
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Case 用例元数据（文件存储与内存共用的领域模型）
type Case struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Folder      string    `json:"folder"`
	FolderID    string    `json:"folder_id,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
	Description string    `json:"description,omitempty"`
	Source      string    `json:"source"` // manual / zip / git / run
	Format      string    `json:"format"` // yaml / json
	Workspace   string    `json:"workspace"`
	Entry       string    `json:"entry"` // 相对工作区目录的入口文件
	Size        int64     `json:"size"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	LastTaskID  string    `json:"last_task_id,omitempty"`
	LastRunAt   time.Time `json:"last_run_at,omitempty"`

	Level             string `json:"level,omitempty"`
	ReviewStatus      string `json:"review_status,omitempty"`
	LastExecuteResult string `json:"last_execute_result,omitempty"`
	Prerequisite      string `json:"prerequisite,omitempty"`
	EditType          string `json:"edit_type,omitempty"`
	Owner             string `json:"owner,omitempty"`
	// TestType 测试类型：api / functional / performance / integration
	TestType string `json:"test_type,omitempty"`
	// Priority 优先级：P0-P3
	Priority string `json:"priority,omitempty"`
	// Suite 所属套件：按业务域或测试类型归类
	Suite string `json:"suite,omitempty"`

	Content string `json:"-"`
}

// CaseRevision 用例版本
type CaseRevision struct {
	Seq       int       `json:"seq"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
	Size      int64     `json:"size"`
	RevertOf  int       `json:"revert_of,omitempty"`
}

// ListItem 列表项：用例元数据 + 列表页需要的轻量解析结果
type ListItem struct {
	Case      *Case
	Protocol  string
	Method    string
	Path      string
	APICount  int
	StaleDefs int
}

// ListCasesToPB 用例列表响应转协议
func ListCasesToPB(items []ListItem, baseDir, storage string) *consolepb.ListCasesResponse {
	out := make([]*consolepb.CaseItem, 0, len(items))
	for i := range items {
		out = append(out, items[i].Case.ToItem(&items[i]))
	}
	return &consolepb.ListCasesResponse{
		Cases:   out,
		Total:   int32(len(out)),
		BaseDir: baseDir,
		Storage: storage,
	}
}

// CaseRevisionsToPB 用例版本列表转协议
func CaseRevisionsToPB(revisions []CaseRevision) []*consolepb.CaseRevision {
	out := make([]*consolepb.CaseRevision, 0, len(revisions))
	for i := range revisions {
		out = append(out, revisions[i].ToPB())
	}
	return out
}

// CaseValidation 用例预检结果
type CaseValidation struct {
	OK              bool     `json:"ok"`
	Error           string   `json:"error,omitempty"`
	Protocol        string   `json:"protocol,omitempty"`
	Target          string   `json:"target,omitempty"`
	Concurrency     uint64   `json:"concurrency,omitempty"`
	DurationSeconds int64    `json:"duration_seconds,omitempty"`
	Requests        uint64   `json:"requests,omitempty"`
	APICount        int      `json:"api_count,omitempty"`
	HasScript       bool     `json:"has_script,omitempty"`
	ScriptEngine    string   `json:"script_engine,omitempty"`
	VariableCount   int      `json:"variable_count,omitempty"`
	MissingEnv      []string `json:"missing_env,omitempty"`
	ProvidedEnv     []string `json:"provided_env,omitempty"`
}

// ToPB 预检结果转协议
func (v *CaseValidation) ToPB() *consolepb.CaseValidation {
	if v == nil {
		return nil
	}
	return &consolepb.CaseValidation{
		Ok:              v.OK,
		Error:           v.Error,
		Protocol:        v.Protocol,
		Target:          v.Target,
		Concurrency:     clampUint32FromUint64(v.Concurrency),
		DurationSeconds: clampInt32(v.DurationSeconds),
		Requests:        clampUint32FromUint64(v.Requests),
		ApiCount:        int32(v.APICount),
		HasScript:       v.HasScript,
		ScriptEngine:    v.ScriptEngine,
		VariableCount:   int32(v.VariableCount),
		MissingEnv:      append([]string(nil), v.MissingEnv...),
		ProvidedEnv:     append([]string(nil), v.ProvidedEnv...),
	}
}

// ToItem 用例元数据转协议；item 非空时合并列表解析字段
func (c *Case) ToItem(item *ListItem) *consolepb.CaseItem {
	if c == nil {
		return nil
	}
	out := &consolepb.CaseItem{
		Id:                c.ID,
		Name:              c.Name,
		Folder:            c.Folder,
		FolderId:          c.FolderID,
		Tags:              append([]string(nil), c.Tags...),
		Description:       c.Description,
		Source:            c.Source,
		Format:            c.Format,
		Workspace:         c.Workspace,
		Entry:             c.Entry,
		Size:              clampUint32(c.Size),
		CreatedAt:         timeToPB(c.CreatedAt),
		UpdatedAt:         timeToPB(c.UpdatedAt),
		LastTaskId:        c.LastTaskID,
		LastRunAt:         timeToPB(c.LastRunAt),
		Level:             c.Level,
		ReviewStatus:      c.ReviewStatus,
		LastExecuteResult: c.LastExecuteResult,
		Prerequisite:      c.Prerequisite,
		EditType:          c.EditType,
		Owner:             c.Owner,
	}
	if item != nil {
		out.Protocol = item.Protocol
		out.Method = item.Method
		out.Path = item.Path
		out.ApiCount = int32(item.APICount)
		out.StaleDefs = int32(item.StaleDefs)
	}
	return out
}

// ToPB 版本记录转协议
func (r *CaseRevision) ToPB() *consolepb.CaseRevision {
	if r == nil {
		return nil
	}
	return &consolepb.CaseRevision{
		Seq:       int32(r.Seq),
		Message:   r.Message,
		CreatedAt: timeToPB(r.CreatedAt),
		Size:      clampUint32(r.Size),
		RevertOf:  int32(r.RevertOf),
	}
}

// timeToPB 时间转 proto 时间戳；零值返回 nil 以便省略
func timeToPB(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

// clampUint32 int64 转 uint32，截断到合法范围
func clampUint32(v int64) uint32 {
	if v < 0 {
		return 0
	}
	if v > int64(^uint32(0)) {
		return ^uint32(0)
	}
	return uint32(v)
}

// clampUint32FromUint64 uint64 转 uint32，截断到合法范围
func clampUint32FromUint64(v uint64) uint32 {
	if v > uint64(^uint32(0)) {
		return ^uint32(0)
	}
	return uint32(v)
}

// clampInt32 int64 转 int32，截断到合法范围
func clampInt32(v int64) int32 {
	switch {
	case v > int64(^uint32(0)>>1):
		return int32(^uint32(0) >> 1)
	case v < -int64(^uint32(0)>>1)-1:
		return -int32(^uint32(0)>>1) - 1
	default:
		return int32(v)
	}
}

// CaseModel 用例（ops.cases）
//
// 元数据与配置正文同表：用例正文通常只有几 KB，分表反而多一次往返；
// workspace 只记工作区 ID，导入包里的脚本仍留在磁盘上按相对路径引用
type CaseModel struct {
	ID          string     `gorm:"column:id;type:text;primaryKey;comment:用例ID" json:"id"`
	Name        string     `gorm:"column:name;type:text;not null;comment:用例名称" json:"name"`
	Folder      string     `gorm:"column:folder;type:text;comment:所属目录路径" json:"folder"`
	FolderID    string     `gorm:"column:folder_id;type:text;index;comment:所属目录ID" json:"folder_id"`
	TagsText    string     `gorm:"column:tags;type:text;comment:标签（逗号分隔）" json:"-"`
	Description string     `gorm:"column:description;type:text;comment:用例描述" json:"description"`
	Source      string     `gorm:"column:source;type:text;comment:来源（手工/导入）" json:"source"`
	Format      string     `gorm:"column:format;type:text;comment:导入格式" json:"format"`
	Workspace   string     `gorm:"column:workspace;type:text;comment:导入工作区ID" json:"workspace"`
	Entry       string     `gorm:"column:entry;type:text;comment:入口脚本路径" json:"entry"`
	Size        int64      `gorm:"column:size;not null;default:0;comment:配置正文大小（字节）" json:"size"`
	Content     string     `gorm:"column:content;type:text;comment:用例配置正文" json:"-"`
	LastTaskID  string     `gorm:"column:last_task_id;type:text;comment:最近运行的任务ID" json:"last_task_id"`
	LastRunAt   *time.Time `gorm:"column:last_run_at;comment:最近运行时间" json:"last_run_at"`
	// 功能用例属性：等级、评审状态、最近执行结果、前置操作、编辑模式与维护人
	Level             string `gorm:"column:level;type:text;comment:用例等级" json:"level"`
	ReviewStatus      string `gorm:"column:review_status;type:text;comment:评审状态" json:"review_status"`
	LastExecuteResult string `gorm:"column:last_execute_result;type:text;comment:最近执行结果" json:"last_execute_result"`
	Prerequisite      string `gorm:"column:prerequisite;type:text;comment:前置操作" json:"prerequisite"`
	EditType          string `gorm:"column:edit_type;type:text;comment:编辑模式" json:"edit_type"`
	Owner             string `gorm:"column:owner;type:text;comment:维护人" json:"owner"`
	// 用例资产属性：测试类型、优先级与所属套件
	TestType    string `gorm:"column:test_type;type:text;comment:测试类型（api/functional/performance/integration）" json:"test_type"`
	Priority    string `gorm:"column:priority;type:text;comment:优先级（P0-P3）" json:"priority"`
	Suite       string `gorm:"column:suite;type:text;comment:所属套件" json:"suite"`
	AuditFields `gorm:"embedded"`
}

// TableName 指定表名 | [EN] Table name
func (CaseModel) TableName() string { return SchemaOps + ".cases" }

// TableComment 指定表注释 | [EN] Table comment
func (CaseModel) TableComment() string { return "用例库" }

// ToModel 用例领域模型转数据库行
func (c *Case) ToModel() *CaseModel {
	if c == nil {
		return nil
	}
	row := &CaseModel{
		ID:                c.ID,
		Name:              c.Name,
		Folder:            c.Folder,
		FolderID:          c.FolderID,
		TagsText:          encodeStringList(c.Tags),
		Description:       c.Description,
		Source:            c.Source,
		Format:            c.Format,
		Workspace:         c.Workspace,
		Entry:             c.Entry,
		Size:              c.Size,
		Content:           c.Content,
		LastTaskID:        c.LastTaskID,
		Level:             c.Level,
		ReviewStatus:      c.ReviewStatus,
		LastExecuteResult: c.LastExecuteResult,
		Prerequisite:      c.Prerequisite,
		EditType:          c.EditType,
		Owner:             c.Owner,
		TestType:          c.TestType,
		Priority:          c.Priority,
		Suite:             c.Suite,
		AuditFields:       AuditFields{CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt},
	}
	if !c.LastRunAt.IsZero() {
		lastRunAt := c.LastRunAt
		row.LastRunAt = &lastRunAt
	}
	return row
}

// ToCase 数据库行转用例领域模型
func (m *CaseModel) ToCase() *Case {
	if m == nil {
		return nil
	}
	c := &Case{
		ID:                m.ID,
		Name:              m.Name,
		Folder:            m.Folder,
		FolderID:          m.FolderID,
		Tags:              decodeStringList(m.TagsText),
		Description:       m.Description,
		Source:            m.Source,
		Format:            m.Format,
		Workspace:         m.Workspace,
		Entry:             m.Entry,
		Size:              m.Size,
		Content:           m.Content,
		LastTaskID:        m.LastTaskID,
		Level:             m.Level,
		ReviewStatus:      m.ReviewStatus,
		LastExecuteResult: m.LastExecuteResult,
		Prerequisite:      m.Prerequisite,
		EditType:          m.EditType,
		Owner:             m.Owner,
		TestType:          m.TestType,
		Priority:          m.Priority,
		Suite:             m.Suite,
		CreatedAt:         m.CreatedAt,
		UpdatedAt:         m.UpdatedAt,
	}
	if m.LastRunAt != nil {
		c.LastRunAt = *m.LastRunAt
	}
	return c
}

// CaseRevisionModel 用例版本（ops.case_revisions）
//
// 每个版本存一份完整正文：用例配置几百行，全量存读起来比反向补丁简单，
// 也避免某一份补丁坏掉后整条历史都不可回滚
type CaseRevisionModel struct {
	CaseID    string    `gorm:"column:case_id;type:text;primaryKey;comment:用例ID" json:"case_id"`
	Seq       int       `gorm:"column:seq;primaryKey;comment:版本序号" json:"seq"`
	Message   string    `gorm:"column:message;type:text;comment:版本说明" json:"message"`
	Content   string    `gorm:"column:content;type:text;comment:版本完整正文" json:"-"`
	Size      int64     `gorm:"column:size;not null;default:0;comment:正文大小（字节）" json:"size"`
	RevertOf  int       `gorm:"column:revert_of;not null;default:0;comment:回滚来源版本号" json:"revert_of"`
	CreatedAt time.Time `gorm:"column:created_at;not null;comment:创建时间" json:"created_at"`
}

// TableName 指定表名 | [EN] Table name
func (CaseRevisionModel) TableName() string { return SchemaOps + ".case_revisions" }

// TableComment 指定表注释 | [EN] Table comment
func (CaseRevisionModel) TableComment() string { return "用例版本历史" }

// ToModel 用例版本转数据库行
func (r CaseRevision) ToModel(caseID, content string) *CaseRevisionModel {
	return &CaseRevisionModel{
		CaseID:    caseID,
		Seq:       r.Seq,
		Message:   r.Message,
		Content:   content,
		Size:      r.Size,
		RevertOf:  r.RevertOf,
		CreatedAt: r.CreatedAt,
	}
}

// ToRevision 数据库行转用例版本
func (m *CaseRevisionModel) ToRevision() CaseRevision {
	if m == nil {
		return CaseRevision{}
	}
	return CaseRevision{
		Seq:       m.Seq,
		Message:   m.Message,
		CreatedAt: m.CreatedAt,
		Size:      m.Size,
		RevertOf:  m.RevertOf,
	}
}
