package assistant

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kamalyes/go-stress/internal/assistant/session"
)

// task_plan 的长入参必须完整落盘，否则会话回看时 JSON 被截断，任务面板无法恢复背景/前置/步骤
func TestCollectToolRecordKeepsLongTaskPlanArgs(t *testing.T) {
	items := make([]map[string]string, 0, 8)
	for index := 0; index < 8; index++ {
		items = append(items, map[string]string{
			"text":   strings.Repeat("步骤描述", 12),
			"status": "todo",
		})
	}
	payload, err := json.Marshal(map[string]any{
		"title":         "完整计划",
		"background":    strings.Repeat("背景说明", 30),
		"prerequisites": []string{strings.Repeat("前置条件", 20)},
		"items":         items,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(payload) <= maxSavedArgsRunes {
		t.Fatalf("测试入参应超过普通上限: %d", len(payload))
	}

	records := make([]session.ToolRecord, 0, 1)
	pending := map[string]string{}
	ok := true
	collectToolRecord(&records, pending, Event{Type: "tool_start", ID: "call-1", Name: "task_plan", Arguments: string(payload)})
	collectToolRecord(&records, pending, Event{Type: "tool_end", ID: "call-1", Name: "task_plan", OK: &ok, Content: `{"ok":true}`})
	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}
	if records[0].Arguments != string(payload) {
		t.Fatalf("task_plan args should be kept intact: got len %d want %d", len(records[0].Arguments), len(payload))
	}
	if !json.Valid([]byte(records[0].Arguments)) {
		t.Fatalf("saved task_plan args must stay valid JSON")
	}
}

// 其它大入参仍按普通上限截断，避免会话文件被 HAR 等内容撑大
func TestCollectToolRecordTruncatesOtherLongArgs(t *testing.T) {
	records := make([]session.ToolRecord, 0, 1)
	pending := map[string]string{}
	ok := true
	longArgs := `{"har":"` + strings.Repeat("x", maxSavedArgsRunes*3) + `"}`
	collectToolRecord(&records, pending, Event{Type: "tool_start", ID: "call-2", Name: "stress_har_analyze", Arguments: longArgs})
	collectToolRecord(&records, pending, Event{Type: "tool_end", ID: "call-2", Name: "stress_har_analyze", OK: &ok, Content: "done"})
	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}
	if len([]rune(records[0].Arguments)) >= len(longArgs) {
		t.Fatalf("non-plan args should be truncated")
	}
}
