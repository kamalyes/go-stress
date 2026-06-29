/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\app\bootstrap\pbmo.go
 * @Description: Model 与 PB 的转换器注册：启动时一次装好字段配对计划
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	consolepb "github.com/kamalyes/go-stress/apis/console"
	recorder "github.com/kamalyes/go-stress/internal/infra/record"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/pkg/pbmo"
)

// registerConverters 在接请求之前注册全部转换器：新增 Model ↔ PB 转换时这里要同步加一行，
// 契约测试在 pbmo_test.go
//
// [EN] Registers every converter before serving. A new Model ↔ PB pair needs a line here and a
// [EN] contract test in pbmo_test.go.
func registerConverters() {
	pbmo.Register[recorder.Entry, consolepb.RecordEntry]()
	pbmo.Register[recorder.EntryView, consolepb.RecordEntryView]()
	pbmo.Register[model.Case, consolepb.CaseItem]()
	pbmo.Register[model.CaseRevision, consolepb.CaseRevision]()
	pbmo.Register[model.CaseValidation, consolepb.CaseValidation]()
	pbmo.Register[model.SwaggerSchedule, consolepb.SwaggerSchedule]()
}
