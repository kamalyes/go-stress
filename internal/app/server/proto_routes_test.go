/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\app\server\proto_routes_test.go
 * @Description: 业务 RPC 网关路由单测：覆盖枚举传参、文件响应头、CSV 与报告导出对比
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	coreplan "github.com/kamalyes/go-stress/internal/core/plan"
	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/internal/distributed/master"
	"github.com/kamalyes/go-stress/internal/server/service"
	"github.com/kamalyes/go-stress/pkg/logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newProtoTestConsole(t *testing.T) (*consoleServer, *coretestcase.Store, string) {
	t.Helper()
	t.Setenv("GO_STRESS_REQUIREMENT_DIR", t.TempDir())
	t.Setenv("GO_STRESS_REGRESSION_DIR", t.TempDir())
	t.Setenv("GO_STRESS_CHECKPOINT_DIR", t.TempDir())
	t.Setenv("GO_STRESS_UPDATE_RECORDS", filepath.Join(t.TempDir(), "update-records.json"))

	log := logger.New()
	m, err := master.NewMaster(&common.MasterConfig{ArtifactDir: t.TempDir()}, log)
	require.NoError(t, err)
	caseStore := coretestcase.NewStore(t.TempDir(), log)
	planStore := coreplan.NewPlanStore(filepath.Join(t.TempDir(), "plans"), caseStore, log)
	runsDir := t.TempDir()
	svc := service.New(service.Deps{
		Logger:  log,
		Cases:   caseStore,
		Plans:   planStore,
		RunsDir: runsDir,
	})
	console, err := newConsole(m, 0, log, svc, nil, nil, runsDir, nil, nil)
	require.NoError(t, err)
	return console, caseStore, runsDir
}

func doJSON(console *consoleServer, method, path, body string) *httptest.ResponseRecorder {
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	return rec
}

func writeRunReport(t *testing.T, runsDir, runID string, total, failed uint64, qps float64) {
	t.Helper()
	dir := filepath.Join(runsDir, runID)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	rate := 100.0
	if total > 0 {
		rate = float64(total-failed) / float64(total) * 100
	}
	data, err := json.Marshal(map[string]any{
		"total_requests":   total,
		"success_requests": total - failed,
		"failed_requests":  failed,
		"success_rate":     rate,
		"qps":              qps,
		"p95_latency":      int64(50 * time.Millisecond),
		"p99_latency":      int64(80 * time.Millisecond),
		"errors":           map[string]uint64{"boom": 2},
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "report.json"), data, 0o644))
}

func TestProtoGatewayCaseAssetsAndRequirement(t *testing.T) {
	console, caseStore, _ := newProtoTestConsole(t)

	created, err := caseStore.Create(&consolepb.CreateCaseRequest{
		Name:     "登录用例",
		Content:  "apis: []\n",
		Filename: "config.yaml",
	})
	require.NoError(t, err)
	caseID := created.GetCase().GetId()

	// 更新资产：枚举按 proto 名称传参并原样返回
	rec := doJSON(console, http.MethodPost, "/api/v1/case-assets", `{
		"case_id":"`+caseID+`",
		"test_type":"CASE_TEST_TYPE_API",
		"priority":"PRIORITY_LEVEL_P0",
		"suite":"smoke",
		"review_status":"REVIEW_STATUS_APPROVED",
		"owner":"alice"
	}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"test_type":"CASE_TEST_TYPE_API"`)
	assert.Contains(t, rec.Body.String(), `"priority":"PRIORITY_LEVEL_P0"`)

	rec = doJSON(console, http.MethodGet, "/api/v1/case-assets?suite=smoke&priority=PRIORITY_LEVEL_P0", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var assets struct {
		Cases []map[string]any `json:"cases"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &assets))
	require.Len(t, assets.Cases, 1)

	// CSV 导出返回文件体与下载头
	rec = doJSON(console, http.MethodGet, "/api/v1/case-assets/export?suite=smoke", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Header().Get("Content-Type"), "text/csv")
	assert.Contains(t, rec.Header().Get("Content-Disposition"), "case-assets-smoke.csv")
	assert.Contains(t, rec.Body.String(), "登录用例")

	// CSV 导入沿用领域字面量列
	rec = doJSON(console, http.MethodPost, "/api/v1/case-assets/import",
		`{"csv":"id,name,description,test_type,priority,suite,review_status,owner,tags\n,csv case,desc,api,P1,suite,draft,bob,tag1|tag2"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var imported struct {
		Imported []string `json:"imported"`
		Errors   []string `json:"errors"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &imported))
	assert.Len(t, imported.Imported, 1)

	// 需求评审：创建、列表、转换与删除
	rec = doJSON(console, http.MethodPost, "/api/v1/requirements",
		`{"title":"下单接口","requirement":"GET /api/order 下单接口需要校验参数、处理异常与边界值，并考虑性能与安全"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var reviewResp struct {
		Review struct {
			ID         string           `json:"id"`
			TotalScore int              `json:"total_score"`
			Grade      string           `json:"grade"`
			Dimensions []map[string]any `json:"dimensions"`
			Drafts     []map[string]any `json:"drafts"`
		} `json:"review"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &reviewResp))
	require.NotEmpty(t, reviewResp.Review.ID)
	assert.Contains(t, rec.Body.String(), `"key":"REQUIREMENT_DIMENSION_KEY_CLARITY"`)
	assert.Contains(t, rec.Body.String(), `"priority":"PRIORITY_LEVEL_`)
	assert.NotEmpty(t, reviewResp.Review.Drafts)

	rec = doJSON(console, http.MethodGet, "/api/v1/requirements", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), reviewResp.Review.ID)

	rec = doJSON(console, http.MethodPost, "/api/v1/requirements/"+reviewResp.Review.ID+"/convert", `{}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var convertResp struct {
		Created []map[string]any `json:"created"`
		Review  map[string]any   `json:"review"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &convertResp))
	assert.NotEmpty(t, convertResp.Created)
	assert.Equal(t, "REQUIREMENT_STATUS_CONVERTED", convertResp.Review["status"])

	rec = doJSON(console, http.MethodDelete, "/api/v1/requirements/"+reviewResp.Review.ID, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

func TestProtoGatewayReportExportAndCompare(t *testing.T) {
	console, _, runsDir := newProtoTestConsole(t)
	writeRunReport(t, runsDir, "run-1", 100, 0, 20)
	writeRunReport(t, runsDir, "run-2", 100, 2, 15)

	rec := doJSON(console, http.MethodGet,
		"/api/v1/report/export?run_id=run-1&format=REPORT_EXPORT_FORMAT_MD&lang=REPORT_LANGUAGE_ZH_CN", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Header().Get("Content-Type"), "text/markdown")
	assert.Contains(t, rec.Header().Get("Content-Disposition"), "report-run-1.md")
	assert.Contains(t, rec.Body.String(), "压测交付报告")

	rec = doJSON(console, http.MethodGet,
		"/api/v1/report/export?run_id=run-1&format=REPORT_EXPORT_FORMAT_DOCX&lang=REPORT_LANGUAGE_ZH_CN", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Header().Get("Content-Type"), "wordprocessingml")
	assert.Contains(t, rec.Header().Get("Content-Disposition"), "report-run-1.docx")
	assert.NotEmpty(t, rec.Body.Bytes())

	rec = doJSON(console, http.MethodGet,
		"/api/v1/report/export?run_id=run-1&format=REPORT_EXPORT_FORMAT_PDF&lang=REPORT_LANGUAGE_ZH_CN", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Header().Get("Content-Type"), "application/pdf")
	assert.Contains(t, rec.Header().Get("Content-Disposition"), "report-run-1.pdf")
	assert.True(t, strings.HasPrefix(rec.Body.String(), "%PDF-1.4"))

	rec = doJSON(console, http.MethodGet,
		"/api/v1/report/export?run_id=run-1&format=REPORT_EXPORT_FORMAT_BOTH", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Header().Get("Content-Type"), "application/json")
	assert.Contains(t, rec.Body.String(), "/runs/run-1/report.md")
	assert.Contains(t, rec.Body.String(), "/runs/run-1/report.docx")
	assert.Contains(t, rec.Body.String(), "/runs/run-1/report.pdf")

	rec = doJSON(console, http.MethodPost, "/api/v1/report-compare",
		`{"runs":[{"run_id":"run-1","label":"基线"},{"run_id":"run-2","label":"候选"}]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"run_id":"run-1"`)
	assert.Contains(t, rec.Body.String(), `"markdown"`)
}

func TestProtoGatewayRegressionEgressGraphResilienceAndTrend(t *testing.T) {
	console, _, runsDir := newProtoTestConsole(t)
	writeRunReport(t, runsDir, "run-1", 10, 2, 5)

	rec := doJSON(console, http.MethodPost, "/api/v1/regressions", `{"run_id":"run-1"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"levels"`)

	rec = doJSON(console, http.MethodGet, "/api/v1/regressions", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"specs"`)

	rec = doJSON(console, http.MethodPost, "/api/v1/egress/validate",
		`{"mode":"EGRESS_MODE_PROXY","proxies":["http://127.0.0.1:7890"],"strategy":"EGRESS_STRATEGY_ROUND_ROBIN"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"ok":true`)

	rec = doJSON(console, http.MethodPost, "/api/v1/egress/validate", `{"mode":"EGRESS_MODE_PROXY"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"ok":false`)
	assert.Contains(t, rec.Body.String(), "代理")

	rec = doJSON(console, http.MethodGet, "/api/v1/egress/receipts", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"receipts"`)

	rec = doJSON(console, http.MethodGet, "/api/v1/graph", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"summary"`)

	rec = doJSON(console, http.MethodPost, "/api/v1/resilience/checkpoints",
		`{"task_id":"t1","plan_id":"p1","total_requests":100,"completed_requests":10,"elapsed_ms":1000,"phase":"RESILIENCE_PHASE_RUNNING","attempts":0}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"phase":"RESILIENCE_PHASE_RUNNING"`)

	rec = doJSON(console, http.MethodGet, "/api/v1/resilience/checkpoints", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"task_id":"t1"`)

	rec = doJSON(console, http.MethodPost, "/api/v1/resilience/validate",
		`{"resume_on_restart":true,"max_attempts":3,"max_error_rate":0.2}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"ok":true`)

	rec = doJSON(console, http.MethodPost, "/api/v1/resilience/decide",
		`{"policy":{"resume_on_restart":true},"checkpoint":{"task_id":"t1","phase":"RESILIENCE_PHASE_PAUSED"}}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"resume":true`)

	rec = doJSON(console, http.MethodDelete, "/api/v1/resilience/checkpoints/t1", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// 静态路径 /plans/trend 优先于 /plans/{id}：缺计划时提示的是 plan_id 而不是 trend
	rec = doJSON(console, http.MethodGet, "/api/v1/plans/trend?plan_id=missing", "")
	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "计划不存在: missing")

	rec = doJSON(console, http.MethodGet, "/api/v1/update/records", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"records"`)
}
