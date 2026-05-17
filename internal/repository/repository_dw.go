/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\distributed\master\pg\dw.go
 * @Description: 维度事实层写入：一次运行结束后落事实、刷维度与日汇总
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/pkg/persist"
)

// DWStore 维度与事实层仓库
type DWStore struct {
	db     *DB
	slaves *persist.Repository[model.DimSlaveModel]
	facts  *persist.Repository[model.FactRunModel]
}

// NewDWStore 创建维度事实层仓库
func NewDWStore(db *DB) *DWStore {
	return &DWStore{
		db:     db,
		slaves: persist.NewRepository[model.DimSlaveModel](db.DB),
		facts:  persist.NewRepository[model.FactRunModel](db.DB),
	}
}

// SyncDimCase 从明细层刷新用例维度
//
// 维度不在 Go 侧拼字段，而是直接由 ops.cases join ops.folders 生成：
// 目录改名后下一次运行自动带上新路径，不需要额外的维表同步任务
//
// [EN] Refreshes the case dimension directly from ops tables via a single upsert statement.
func (s *DWStore) SyncDimCase(ctx context.Context, caseID string) error {
	if caseID == "" {
		return nil
	}
	stmt := `INSERT INTO dw.dim_case (case_id, name, folder_path, entry, updated_at)
	         SELECT c.id, c.name, COALESCE(f.path, ''), c.entry, now()
	           FROM ops.cases c
	           LEFT JOIN ops.folders f ON f.id = c.folder_id
	          WHERE c.id = ?
	         ON CONFLICT (case_id) DO UPDATE
	            SET name = EXCLUDED.name,
	                folder_path = EXCLUDED.folder_path,
	                entry = EXCLUDED.entry,
	                updated_at = EXCLUDED.updated_at`
	if err := persist.Conn(ctx, s.db.DB).Exec(stmt, caseID).Error; err != nil {
		return fmt.Errorf("刷新用例维度失败: %w", err)
	}
	return nil
}

// SyncDimPlan 从明细层刷新计划维度
//
// [EN] Refreshes the plan dimension directly from ops tables via a single upsert statement.
func (s *DWStore) SyncDimPlan(ctx context.Context, planID string) error {
	if planID == "" {
		return nil
	}
	stmt := `INSERT INTO dw.dim_plan (plan_id, name, folder_path, updated_at)
	         SELECT p.id, p.name, COALESCE(f.path, ''), now()
	           FROM ops.plans p
	           LEFT JOIN ops.folders f ON f.id = p.folder_id
	          WHERE p.id = ?
	         ON CONFLICT (plan_id) DO UPDATE
	            SET name = EXCLUDED.name,
	                folder_path = EXCLUDED.folder_path,
	                updated_at = EXCLUDED.updated_at`
	if err := persist.Conn(ctx, s.db.DB).Exec(stmt, planID).Error; err != nil {
		return fmt.Errorf("刷新计划维度失败: %w", err)
	}
	return nil
}

// UpsertDimSlave 写入节点维度（心跳里能拿到的静态信息）
//
// [EN] Upserts a slave dimension row with static info reported by heartbeats.
func (s *DWStore) UpsertDimSlave(ctx context.Context, row model.DimSlaveModel) error {
	row.UpdatedAt = time.Now()
	_, err := s.slaves.Upsert(ctx, &row, persist.UpsertOptions{
		Target: []string{"slave_id"},
		Updates: persist.UpdateColumns(
			"hostname", "ip", "region", "cpu_cores", "memory", "version", "updated_at",
		),
	})
	if err != nil {
		return fmt.Errorf("写入节点维度失败: %w", err)
	}
	return nil
}

// AppendFactRun 写入一条运行事实
//
// 报告可能因为晚到的统计重复生成，事实按 run_id 覆盖写：
// 一次运行永远只有一行事实，重跑 ETL 不会把总量翻倍
//
// [EN] Upserts one run fact keyed by run_id so a replayed ETL never doubles totals.
func (s *DWStore) AppendFactRun(ctx context.Context, row model.FactRunModel) error {
	if row.RunID == "" {
		return fmt.Errorf("运行 ID 为空")
	}
	row.IngestedAt = time.Now()
	_, err := s.facts.Upsert(ctx, &row, persist.UpsertOptions{
		Target: []string{"run_id"},
		Updates: persist.UpdateColumns(
			"plan_id", "case_id", "protocol", "target", "state",
			"total_requests", "success_requests", "failed_requests",
			"qps", "avg_latency", "p95_latency", "p99_latency",
			"slave_count", "started_at", "completed_at", "ingested_at",
		),
	})
	if err != nil {
		return fmt.Errorf("写入运行事实失败: %w", err)
	}
	return nil
}

// RefreshAggPlanDaily 重算某个计划某一天的汇总
//
// 只重算受影响那一天：日汇总是从事实表推导出来的，
// 重算范围越小，越不容易在压测高峰时和写事实抢锁
func (s *DWStore) RefreshAggPlanDaily(ctx context.Context, planID string, day time.Time) error {
	if planID == "" {
		return nil
	}
	date := day.Format("2006-01-02")
	stmt := `INSERT INTO dw.agg_plan_daily
	             (stat_date, plan_id, runs, failed_runs, total_requests, failed_requests, avg_qps, avg_latency, max_p99)
	         SELECT ?::date, ?::text,
	                count(*)::bigint,
	                (count(*) FILTER (WHERE state <> 'completed'))::bigint,
	                COALESCE(sum(total_requests), 0)::bigint,
	                COALESCE(sum(failed_requests), 0)::bigint,
	                COALESCE(avg(qps), 0),
	                COALESCE(avg(avg_latency), 0),
	                COALESCE(max(p99_latency), 0)
	           FROM dw.fact_run
	          WHERE plan_id = ? AND COALESCE(started_at, completed_at, ingested_at)::date = ?::date
	         ON CONFLICT (stat_date, plan_id) DO UPDATE
	            SET runs = EXCLUDED.runs,
	                failed_runs = EXCLUDED.failed_runs,
	                total_requests = EXCLUDED.total_requests,
	                failed_requests = EXCLUDED.failed_requests,
	                avg_qps = EXCLUDED.avg_qps,
	                avg_latency = EXCLUDED.avg_latency,
	                max_p99 = EXCLUDED.max_p99`
	if err := persist.Conn(ctx, s.db.DB).Exec(stmt, date, planID, planID, date).Error; err != nil {
		return fmt.Errorf("刷新计划日汇总失败: %w", err)
	}
	return nil
}
