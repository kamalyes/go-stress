/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_migrate.go
 * @Description: 建库迁移：分层 schema、明细表、维度事实表与应用视图
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"fmt"

	"github.com/kamalyes/go-stress/internal/model"
)

// migrate 启动时对齐表结构
//
// 控制台是单进程写入，AutoMigrate 足够应付「加字段 / 加索引」这类演进；
// 视图用 CREATE OR REPLACE，改定义后重启即生效，不需要单独的数据迁移脚本
func (db *DB) migrate() error {
	for _, schema := range []string{model.SchemaOps, model.SchemaDW, model.SchemaADS} {
		if err := db.Exec("CREATE SCHEMA IF NOT EXISTS " + schema).Error; err != nil {
			return fmt.Errorf("创建 schema %s 失败: %w", schema, err)
		}
	}

	// 表清单只在 model.Models() 维护一份，新增模型不会漏迁移
	// [EN] The table list lives in model.Models() only, so a new model cannot be missed here
	if err := db.AutoMigrate(model.Models()...); err != nil {
		return fmt.Errorf("迁移表结构失败: %w", err)
	}

	// 标签列早期版本建成了 jsonb，驱动写入数组时会报 record 类型错误；
	// 统一改成 text（内容仍是 JSON），已存在的库在启动时自动纠正
	if err := db.ensureTextColumn(model.SchemaOps, "cases", "tags"); err != nil {
		return err
	}

	// 阶段与用例的顺序是计划语义的一部分，唯一索引顺手挡住重复写入
	indexes := []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS uk_plan_stage_seq ON ops.plan_stages (plan_id, seq)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uk_plan_stage_case_seq ON ops.plan_stage_cases (stage_id, seq)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uk_plan_run_task ON ops.plan_runs (plan_id, task_id)`,
		`CREATE INDEX IF NOT EXISTS idx_plan_runs_created ON ops.plan_runs (plan_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_fact_run_plan_started ON dw.fact_run (plan_id, started_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_fact_run_minute_bucket ON dw.fact_run_minute (bucket DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_cases_folder ON ops.cases (folder_id)`,
		`CREATE INDEX IF NOT EXISTS idx_cases_updated ON ops.cases (updated_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_runs_started ON ops.runs (COALESCE(started_at, created_at) DESC)`,
	}
	for _, stmt := range indexes {
		if err := db.Exec(stmt).Error; err != nil {
			return fmt.Errorf("创建索引失败: %w", err)
		}
	}

	if err := db.createViews(); err != nil {
		return err
	}
	return nil
}

// ensureTextColumn 把一列的历史类型纠正为 text
//
// 只在当前类型不是 text 时执行一次 ALTER：小表一次重写即可，
// 避免每次启动都因为类型比较而与 AutoMigrate 打架
func (db *DB) ensureTextColumn(schema, table, column string) error {
	var current string
	err := db.Raw(
		`SELECT data_type FROM information_schema.columns
		  WHERE table_schema = ? AND table_name = ? AND column_name = ?`,
		schema, table, column,
	).Scan(&current).Error
	if err != nil {
		return fmt.Errorf("查询列类型失败: %w", err)
	}
	if current == "" || current == "text" {
		return nil
	}
	stmt := fmt.Sprintf(
		`ALTER TABLE %s.%s ALTER COLUMN %s TYPE text USING %s::text`,
		schema, table, column, column,
	)
	if err := db.Exec(stmt).Error; err != nil {
		return fmt.Errorf("纠正列 %s.%s.%s 类型失败: %w", schema, table, column, err)
	}
	db.logger.InfoKV("列类型已纠正为 text", "table", schema+"."+table, "column", column, "from", current)
	return nil
}

// createViews 应用层视图：控制台的概览与趋势直接读视图，不碰明细表
func (db *DB) createViews() error {
	views := []string{
		// 计划概览：目录路径、最近一次运行、近 30 天成功率，KPI 卡与列表页共用
		`CREATE OR REPLACE VIEW ads.plan_overview AS
		 SELECT p.id AS plan_id,
		        p.name,
		        p.folder_id,
		        COALESCE(f.path, '') AS folder_path,
		        p.enabled,
		        p.trigger_mode,
		        p.running,
		        p.last_error,
		        p.last_run_at,
		        (SELECT count(*) FROM ops.plan_stages s WHERE s.plan_id = p.id) AS stage_count,
		        (SELECT count(*) FROM ops.plan_stage_cases c WHERE c.plan_id = p.id) AS case_count,
		        COALESCE(stats.runs, 0) AS runs_30d,
		        COALESCE(stats.failed_runs, 0) AS failed_runs_30d,
		        COALESCE(stats.avg_qps, 0) AS avg_qps_30d
		   FROM ops.plans p
		   LEFT JOIN ops.folders f ON f.id = p.folder_id
		   LEFT JOIN (
		        SELECT plan_id,
		               count(*) AS runs,
		               count(*) FILTER (WHERE state <> 'completed') AS failed_runs,
		               avg(qps) AS avg_qps
		          FROM dw.fact_run
		         WHERE started_at >= now() - interval '30 days'
		         GROUP BY plan_id
		   ) stats ON stats.plan_id = p.id`,
		// 目录概览：每层目录下的计划数与子目录数，左侧树一次查询拿到全部计数
		`CREATE OR REPLACE VIEW ads.folder_overview AS
		 SELECT f.id,
		        f.parent_id,
		        f.name,
		        f.path,
		        f.level,
		        f.sort,
		        (SELECT count(*) FROM ops.plans p WHERE p.folder_id = f.id) AS plan_count,
		        (SELECT count(*) FROM ops.folders c WHERE c.parent_id = f.id) AS child_count
		   FROM ops.folders f`,
	}
	for _, stmt := range views {
		if err := db.Exec(stmt).Error; err != nil {
			return fmt.Errorf("创建应用视图失败: %w", err)
		}
	}
	return nil
}
