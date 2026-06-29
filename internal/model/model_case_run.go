/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\model\model_case_run.go
 * @Description: 用例执行历史模型到协议消息的转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import (
	"strings"

	proto "github.com/kamalyes/go-stress/apis"
	consolepb "github.com/kamalyes/go-stress/apis/console"
)

// CaseRunRecordsToPB 运行记录列表转用例执行历史
func CaseRunRecordsToPB(records []*proto.RunRecord) []*consolepb.CaseRunRecord {
	out := make([]*consolepb.CaseRunRecord, 0, len(records))
	for _, rec := range records {
		out = append(out, CaseRunRecordToPB(rec))
	}
	return out
}

// CaseRunRecordToPB 运行记录转用例执行历史
func CaseRunRecordToPB(rec *proto.RunRecord) *consolepb.CaseRunRecord {
	if rec == nil {
		return nil
	}
	item := &consolepb.CaseRunRecord{
		TaskId:      rec.TaskId,
		State:       strings.TrimPrefix(rec.State.String(), "TASK_STATE_"),
		Protocol:    rec.Protocol,
		Target:      rec.Target,
		Concurrency: rec.Concurrency,
		CreatedAt:   rec.CreatedAt,
		StartedAt:   rec.StartedAt,
		CompletedAt: rec.CompletedAt,
		ReportUrl:   rec.ReportUrl,
	}
	if rec.Summary != nil {
		item.Summary = &consolepb.CaseRunSummary{
			TotalRequests: clampUint32(rec.Summary.TotalRequests),
			SuccessRate:   rec.Summary.SuccessRate,
			Qps:           rec.Summary.Qps,
			P95Ms:         rec.Summary.P95Ms,
			Passed:        rec.Summary.Passed,
		}
	}
	return item
}
