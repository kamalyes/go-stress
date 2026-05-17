/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\plan\legacy.go
 * @Description: 计划历史资产迁移：首次接入 PostgreSQL 时把旧版 plans/*.json 搬进库
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"github.com/kamalyes/go-logger"
	repo "github.com/kamalyes/go-stress/internal/repository"
)

// ImportLegacyPlans 把旧版 plans/*.json 一次性搬进 PostgreSQL
//
// 只在库里一条计划都没有时执行：升级后第一次启动自动完成迁移，
// 之后重启不会再碰文件，也不会把用户后来删掉的计划又导回来
//
// [EN] Imports legacy file-backed plans into PostgreSQL once, only when the database is empty.
func ImportLegacyPlans(store *PlanStore, dir string, log logger.ILogger) {
	if store == nil || dir == "" {
		return
	}
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	if len(store.List()) > 0 {
		return
	}
	plans, err := repo.NewFilePlanRepository(dir, log).Load()
	if err != nil || len(plans) == 0 {
		return
	}

	imported := 0
	for _, p := range plans {
		if p == nil || p.ID == "" {
			continue
		}
		if err := store.normalize(p); err != nil {
			log.WarnKV("旧计划不满足当前校验，已跳过", "plan_id", p.ID, "error", err)
			continue
		}
		if err := store.save(p); err != nil {
			log.WarnKV("旧计划导入失败", "plan_id", p.ID, "error", err)
			continue
		}
		imported++
	}
	if imported > 0 {
		log.InfoKV("旧计划已导入 PostgreSQL", "count", imported, "dir", dir)
	}
}
