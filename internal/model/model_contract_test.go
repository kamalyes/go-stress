/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\model\model_contract_test.go
 * @Description: 模型契约测试：领域模型到 proto 的字段映射与计划克隆语义
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import (
	"testing"
	"time"
)

// TestCaseToItemContract 用例列表项与列表解析字段的映射
func TestCaseToItemContract(t *testing.T) {
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	c := &Case{
		ID:         "case-1",
		Name:       "登录",
		Folder:     "默认",
		FolderID:   "folder-1",
		Tags:       []string{"smoke"},
		Source:     "manual",
		Format:     "yaml",
		Workspace:  "ws-1",
		Entry:      "config.yaml",
		Size:       128,
		CreatedAt:  now,
		UpdatedAt:  now,
		LastTaskID: "task-1",
		LastRunAt:  now,
		Level:      "P1",
		Owner:      "kamalyes",
	}
	item := c.ToItem(&ListItem{Protocol: "http", Method: "GET", Path: "/login", APICount: 2, StaleDefs: 1})
	if item.GetId() != c.ID || item.GetTags()[0] != "smoke" || item.GetSize() != 128 {
		t.Fatalf("用例基础字段映射错误: %+v", item)
	}
	if item.GetProtocol() != "http" || item.GetApiCount() != 2 || item.GetStaleDefs() != 1 {
		t.Fatalf("列表解析字段未合并: %+v", item)
	}
	if item.GetCreatedAt().AsTime() != now || item.GetLastRunAt().AsTime() != now {
		t.Fatalf("时间字段映射错误: %+v", item)
	}
	if (*Case)(nil).ToItem(nil) != nil {
		t.Fatal("空用例应返回 nil")
	}

	rev := (&CaseRevision{Seq: 2, Message: "回滚", CreatedAt: now, Size: 64, RevertOf: 1}).ToPB()
	if rev.GetSeq() != 2 || rev.GetRevertOf() != 1 || rev.GetSize() != 64 {
		t.Fatalf("版本映射错误: %+v", rev)
	}
	if (*CaseRevision)(nil).ToPB() != nil {
		t.Fatal("空版本应返回 nil")
	}
}

// TestCaseValidationToPBContract 预检结果字段映射
func TestCaseValidationToPBContract(t *testing.T) {
	v := &CaseValidation{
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
	out := v.ToPB()
	if !out.GetOk() || out.GetProtocol() != "http" || out.GetConcurrency() != 10 || out.GetRequests() != 100 {
		t.Fatalf("预检字段映射错误: %+v", out)
	}
	if out.GetApiCount() != 2 || out.GetVariableCount() != 4 || len(out.GetMissingEnv()) != 1 {
		t.Fatalf("预检扩展字段映射错误: %+v", out)
	}
	if (*CaseValidation)(nil).ToPB() != nil {
		t.Fatal("空预检应返回 nil")
	}
}

// TestCasePreviewToPBContract 用例预览嵌套结构映射
func TestCasePreviewToPBContract(t *testing.T) {
	preview := &CasePreview{
		Name:       "登录",
		Validation: CaseValidation{OK: true},
		APIs: []CasePreviewAPI{{
			Name:       "login",
			Method:     "POST",
			URL:        "http://localhost/login",
			Headers:    map[string]string{"X-Token": "1"},
			DependsOn:  []string{"init"},
			Verify:     []CasePreviewVerify{{Type: "STATUS_CODE", Expect: "200"}},
			Extractors: []CasePreviewExtractor{{Name: "token", Type: "JSONPATH", JSONPath: "$.token"}},
			Processors: &CasePreviewProcessors{Pre: []CasePreviewProcessor{{Type: "script", Statement: "log(1)"}}},
		}},
		Thresholds: map[string][]string{"api": {"p99 < 1000"}},
	}
	out := preview.ToPB()
	if out.GetName() != "登录" || len(out.GetApis()) != 1 {
		t.Fatalf("预览映射错误: %+v", out)
	}
	api := out.GetApis()[0]
	if api.GetUrl() != "http://localhost/login" || len(api.GetVerify()) != 1 || len(api.GetExtractors()) != 1 {
		t.Fatalf("预览接口映射错误: %+v", api)
	}
	if api.GetProcessors().GetPre()[0].GetStatement() != "log(1)" {
		t.Fatalf("预览处理器映射错误: %+v", api.GetProcessors())
	}
	if len(out.GetThresholds()["api"].GetValues()) != 1 {
		t.Fatalf("预览阈值映射错误: %+v", out.GetThresholds())
	}
	if (*CasePreview)(nil).ToPB() != nil {
		t.Fatal("空预览应返回 nil")
	}
}

// TestSwaggerScheduleToPBContract 定时导入任务字段映射
func TestSwaggerScheduleToPBContract(t *testing.T) {
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	s := &SwaggerSchedule{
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
	out := s.ToPB()
	if out.GetId() != s.ID || out.GetSourceUrl() != s.SourceURL || out.GetCaseId() != s.CaseID {
		t.Fatalf("定时任务字段映射错误: %+v", out)
	}
	if out.GetIntervalMinutes() != 30 || out.GetCreatedAt().AsTime() != now {
		t.Fatalf("定时任务扩展字段映射错误: %+v", out)
	}
	if (*SwaggerSchedule)(nil).ToPB() != nil {
		t.Fatal("空定时任务应返回 nil")
	}
}

// TestPlanCloneDeepCopy 计划克隆深拷贝切片，避免调用方改到内部状态
func TestPlanCloneDeepCopy(t *testing.T) {
	orig := &Plan{
		ID:         "plan-1",
		Stages:     []PlanStage{{Name: "一", Cases: []string{"case-1"}}},
		LastRunIDs: []string{"task-1"},
	}
	cp := orig.Clone()
	cp.Stages[0].Cases[0] = "case-2"
	cp.LastRunIDs[0] = "task-2"
	if orig.Stages[0].Cases[0] != "case-1" || orig.LastRunIDs[0] != "task-1" {
		t.Fatalf("克隆应深拷贝切片: %+v", orig)
	}
	if (*Plan)(nil).Clone() != nil {
		t.Fatal("空计划应返回 nil")
	}
}
