/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\model\model_run.go
 * @Description: 运行记录模型（ops.runs）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import (
	"encoding/json"
	"strings"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// RunModel 运行记录（ops.runs）
//
// 报告产物仍是文件（大 HTML 与 JUnit 放库里既慢也没人查），
// 这张表只留「能检索的元数据 + 摘要」，重启后历史列表不会凭空消失
type RunModel struct {
	TaskID      string     `gorm:"column:task_id;type:text;primaryKey;comment:任务ID" json:"task_id"`
	State       string     `gorm:"column:state;type:text;not null;comment:运行状态" json:"state"`
	Protocol    string     `gorm:"column:protocol;type:text;comment:协议类型" json:"protocol"`
	Target      string     `gorm:"column:target;type:text;comment:压测目标" json:"target"`
	Concurrency int        `gorm:"column:concurrency;not null;default:0;comment:并发数" json:"concurrency"`
	SpecHash    string     `gorm:"column:spec_hash;type:text;comment:配置摘要" json:"spec_hash"`
	CaseID      string     `gorm:"column:case_id;type:text;index;comment:用例ID" json:"case_id"`
	CaseName    string     `gorm:"column:case_name;type:text;comment:用例名称" json:"case_name"`
	SlavesText  string     `gorm:"column:slaves;type:text;comment:参与节点（逗号分隔）" json:"-"`
	Summary     string     `gorm:"column:summary;type:text;comment:结果摘要" json:"summary"`
	ArtifactDir string     `gorm:"column:artifact_dir;type:text;comment:报告产物目录" json:"artifact_dir"`
	ReportURL   string     `gorm:"column:report_url;type:text;comment:报告访问地址" json:"report_url"`
	CreatedAt   time.Time  `gorm:"column:created_at;not null;comment:创建时间" json:"created_at"`
	StartedAt   *time.Time `gorm:"column:started_at;comment:开始时间" json:"started_at"`
	CompletedAt *time.Time `gorm:"column:completed_at;comment:结束时间" json:"completed_at"`
	GeneratedAt *time.Time `gorm:"column:generated_at;comment:报告生成时间" json:"generated_at"`
}

// TableName 指定表名 | [EN] Table name
func (RunModel) TableName() string { return SchemaOps + ".runs" }

// TableComment 指定表注释 | [EN] Table comment
func (RunModel) TableComment() string { return "运行记录" }

// RunModelFromProto 运行记录协议转数据库模型
func RunModelFromProto(rec *proto.RunRecord) *RunModel {
	if rec == nil {
		return nil
	}
	row := &RunModel{
		TaskID:      rec.TaskId,
		State:       rec.State.String(),
		Protocol:    rec.Protocol,
		Target:      rec.Target,
		Concurrency: int(rec.Concurrency),
		SpecHash:    rec.SpecHash,
		CaseID:      rec.CaseId,
		CaseName:    rec.CaseName,
		SlavesText:  encodeStringList(rec.Slaves),
		ArtifactDir: rec.ArtifactDir,
		ReportURL:   rec.ReportUrl,
		CreatedAt:   ProtoTimeToTime(rec.CreatedAt),
	}
	if rec.Summary != nil {
		if data, err := json.Marshal(rec.Summary); err == nil {
			row.Summary = string(data)
		}
	}
	row.StartedAt = TimePtr(ProtoTimeToTime(rec.StartedAt))
	row.CompletedAt = TimePtr(ProtoTimeToTime(rec.CompletedAt))
	row.GeneratedAt = TimePtr(ProtoTimeToTime(rec.GeneratedAt))
	return row
}

// ToProto 数据库模型转运行记录协议
func (m *RunModel) ToProto() *proto.RunRecord {
	if m == nil {
		return nil
	}
	rec := &proto.RunRecord{
		TaskId:      m.TaskID,
		State:       proto.TaskState(proto.TaskState_value[m.State]),
		Protocol:    m.Protocol,
		Target:      m.Target,
		Concurrency: clampInt32(int64(m.Concurrency)),
		SpecHash:    m.SpecHash,
		CaseId:      m.CaseID,
		CaseName:    m.CaseName,
		Slaves:      decodeStringList(m.SlavesText),
		ArtifactDir: m.ArtifactDir,
		ReportUrl:   m.ReportURL,
		CreatedAt:   timeToPB(m.CreatedAt),
	}
	if m.Summary != "" {
		var summary proto.RunSummary
		if err := json.Unmarshal([]byte(m.Summary), &summary); err == nil {
			rec.Summary = &summary
		}
	}
	if m.StartedAt != nil {
		rec.StartedAt = timeToPB(*m.StartedAt)
	}
	if m.CompletedAt != nil {
		rec.CompletedAt = timeToPB(*m.CompletedAt)
	}
	if m.GeneratedAt != nil {
		rec.GeneratedAt = timeToPB(*m.GeneratedAt)
	}
	return rec
}

// ProtoTimeToTime proto 时间戳还原成 time.Time，nil 视为零值
func ProtoTimeToTime(ts *timestamppb.Timestamp) time.Time {
	if ts == nil {
		return time.Time{}
	}
	return ts.AsTime()
}

// TimePtr 取时间地址；零值返回 nil，让未开始/未结束在库里是 NULL
func TimePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func encodeStringList(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	data, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(data)
}

func decodeStringList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return nil
	}
	var items []string
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil
	}
	return items
}
