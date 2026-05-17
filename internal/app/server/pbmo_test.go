/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\app\server\pbmo_test.go
 * @Description: 模型契约测试：注册的 Model ↔ PB 转换器字段一一对应且可回转
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"testing"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/pkg/pbmo"
)

// TestRegisterConverters 注册的模型配对都能双向转换
func TestRegisterConverters(t *testing.T) {
	registerConverters()

	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	c := &model.Case{
		ID:          "case-1",
		Name:        "登录用例",
		Folder:      "默认",
		FolderID:    "folder-1",
		Tags:        []string{"smoke", "login"},
		Description: "desc",
		Source:      "manual",
		Format:      "yaml",
		Workspace:   "ws-1",
		Entry:       "config.yaml",
		Size:        128,
		CreatedAt:   now,
		UpdatedAt:   now,
		LastTaskID:  "task-1",
		LastRunAt:   now,
		Level:       "P1",
		EditType:    "text",
		Owner:       "kamalyes",
		Content:     "should not be copied",
	}
	item, err := pbmo.ToPB[model.Case, consolepb.CaseItem](c)
	if err != nil {
		t.Fatalf("Case → CaseItem 转换失败: %v", err)
	}
	if item.GetId() != c.ID || item.GetFolderId() != c.FolderID || item.GetLastTaskId() != c.LastTaskID {
		t.Fatalf("Case 字段映射不完整: %+v", item)
	}
	if len(item.GetTags()) != 2 || item.GetSize() != 128 {
		t.Fatalf("Case 标签/大小映射错误: %+v", item)
	}
	if item.GetCreatedAt().AsTime() != now {
		t.Fatalf("Case 时间映射错误: %v", item.GetCreatedAt())
	}
	back, err := pbmo.FromPB[consolepb.CaseItem, model.Case](item)
	if err != nil {
		t.Fatalf("CaseItem → Case 转换失败: %v", err)
	}
	if back.ID != c.ID || back.Level != c.Level || back.Owner != c.Owner {
		t.Fatalf("Case 回转字段不一致: %+v", back)
	}

	rev := &model.CaseRevision{Seq: 3, Message: "回滚", CreatedAt: now, Size: 64, RevertOf: 2}
	revPB, err := pbmo.ToPB[model.CaseRevision, consolepb.CaseRevision](rev)
	if err != nil {
		t.Fatalf("CaseRevision 转换失败: %v", err)
	}
	if revPB.GetSeq() != 3 || revPB.GetRevertOf() != 2 || revPB.GetSize() != 64 {
		t.Fatalf("CaseRevision 字段映射错误: %+v", revPB)
	}

	validation := &model.CaseValidation{
		OK:              true,
		Protocol:        "http",
		Target:          "http://localhost:8080",
		Concurrency:     10,
		DurationSeconds: 30,
		Requests:        100,
		APICount:        2,
		HasScript:       true,
		ScriptEngine:    "goja",
		VariableCount:   4,
		MissingEnv:      []string{"TOKEN"},
		ProvidedEnv:     []string{"USER"},
	}
	validationPB, err := pbmo.ToPB[model.CaseValidation, consolepb.CaseValidation](validation)
	if err != nil {
		t.Fatalf("CaseValidation 转换失败: %v", err)
	}
	validationBack, err := pbmo.FromPB[consolepb.CaseValidation, model.CaseValidation](validationPB)
	if err != nil {
		t.Fatalf("CaseValidation 回转失败: %v", err)
	}
	if validationBack.Concurrency != 10 || validationBack.APICount != 2 || len(validationBack.MissingEnv) != 1 {
		t.Fatalf("CaseValidation 回转字段不一致: %+v", validationBack)
	}

	schedule := &model.SwaggerSchedule{
		ID:              "sched-1",
		Name:            "每日导入",
		SourceURL:       "https://example.com/swagger.json",
		BaseURL:         "https://example.com",
		Filter:          "/api/",
		CaseID:          "case-1",
		IntervalMinutes: 30,
		Enabled:         true,
		LastRunAt:       now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	schedulePB, err := pbmo.ToPB[model.SwaggerSchedule, consolepb.SwaggerSchedule](schedule)
	if err != nil {
		t.Fatalf("SwaggerSchedule 转换失败: %v", err)
	}
	if schedulePB.GetSourceUrl() != schedule.SourceURL || schedulePB.GetIntervalMinutes() != 30 {
		t.Fatalf("SwaggerSchedule 字段映射错误: %+v", schedulePB)
	}
}
