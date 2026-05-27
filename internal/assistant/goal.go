/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\internal\assistant\goal.go
 * @Description: 从压测工具结果中提取目标闸门状态，写入会话并随 SSE 下发
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"strings"

	"github.com/kamalyes/go-stress/internal/assistant/session"
)

// goalToolNames 会返回目标闸门状态的工具：试跑与目标检查
//
// [EN] Tools whose results carry a goal verdict: trial runs and goal checks.
var goalToolNames = map[string]bool{
	"stress_run":        true,
	"stress_goal_check": true,
}

// goalFromToolContent 解析工具结果里的目标闸门
//
// 只读取 JSON 里的 goal 对象；解析失败或没有 goal 字段都返回 nil，
// 不影响工具本身的返回展示
//
// [EN] Extracts the goal object from a tool result; returns nil when absent or malformed.
func goalFromToolContent(content string) *session.Goal {
	content = strings.TrimSpace(content)
	if content == "" || !strings.HasPrefix(content, "{") {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(content), &payload); err != nil {
		return nil
	}
	rawGoal, ok := payload["goal"].(map[string]any)
	if !ok {
		return nil
	}
	status, _ := rawGoal["status"].(string)
	if status == "" {
		return nil
	}
	goal := &session.Goal{
		Status:  status,
		Summary: stringValue(rawGoal["summary"]),
		RunID:   stringValue(payload["run_id"]),
	}
	if rawCriteria, ok := rawGoal["criteria"].([]any); ok {
		for _, item := range rawCriteria {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			goal.Criteria = append(goal.Criteria, session.GoalCriterion{
				Metric:    stringValue(entry["metric"]),
				Condition: stringValue(entry["condition"]),
				Actual:    floatValue(entry["actual"]),
				Passed:    boolValue(entry["passed"]),
			})
		}
	}
	return goal
}

// stringValue 取字符串字段；非字符串返回空串
//
// [EN] Returns a string field or an empty string.
func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

// floatValue 取数值字段；非数值返回 0
//
// [EN] Returns a numeric field or zero.
func floatValue(value any) float64 {
	if number, ok := value.(float64); ok {
		return number
	}
	return 0
}

// boolValue 取布尔字段；非布尔返回 false
//
// [EN] Returns a boolean field or false.
func boolValue(value any) bool {
	if flag, ok := value.(bool); ok {
		return flag
	}
	return false
}
