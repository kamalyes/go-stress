/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\core\report\ingest.go
 * @Description: 运行结束后的入库作业：明细层的任务结果加工成维度与事实
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package report

import (
	"context"
	"time"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/model"
	repo "github.com/kamalyes/go-stress/internal/repository"
)

// opTimeout 单次写库的上限：入仓慢不能拖住运行记录的落盘
const opTimeout = 8 * time.Second

// Ingest 运行结果入仓
//
// 只做「一次运行一行事实」的加工：任务终态落 dw.fact_run，顺手刷新用例/计划维度
// 与当天日汇总。全量重算留给离线任务，控制台这条链路必须快且幂等
type Ingest struct {
	dw     *repo.DWStore
	logger logger.ILogger
}

// NewIngest 创建入仓作业；未配置数据库时返回 nil，调用方按 nil 跳过
func NewIngest(db *repo.DB, log logger.ILogger) *Ingest {
	if db == nil {
		return nil
	}
	return &Ingest{dw: repo.NewDWStore(db), logger: log}
}

// Ingest 把一次运行的结果写进维度事实层
//
// 失败只告警：报表缺一行事实可以补跑，压测结果本身不能因为写库失败而丢
func (e *Ingest) Ingest(task *proto.Task, stats *proto.AggregatedStats, rec *proto.RunRecord) {
	if e == nil || task == nil || stats == nil || rec == nil || task.Id == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()

	fact := model.FactRunFromRun(task, stats, rec)
	caseID, planID := fact.CaseID, fact.PlanID

	if err := e.dw.SyncDimCase(ctx, caseID); err != nil {
		e.logger.WarnKV("刷新用例维度失败", "case_id", caseID, "error", err)
	}
	if err := e.dw.SyncDimPlan(ctx, planID); err != nil {
		e.logger.WarnKV("刷新计划维度失败", "plan_id", planID, "error", err)
	}

	if err := e.dw.AppendFactRun(ctx, fact); err != nil {
		e.logger.WarnKV("写入运行事实失败", "task_id", task.Id, "error", err)
		return
	}

	if planID != "" {
		day := model.ProtoTimeToTime(rec.GetStartedAt())
		if day.IsZero() {
			day = model.ProtoTimeToTime(rec.GetCompletedAt())
		}
		if day.IsZero() {
			day = time.Now()
		}
		if err := e.dw.RefreshAggPlanDaily(ctx, planID, day); err != nil {
			e.logger.WarnKV("刷新计划日汇总失败", "plan_id", planID, "error", err)
		}
	}
}
