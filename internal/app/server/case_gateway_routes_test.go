/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\app\server\case_gateway_routes_test.go
 * @Description: 控制台路由注册测试：用例核心接口直接走生成的网关路由
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/internal/distributed/master"
	"github.com/kamalyes/go-stress/internal/server/service"
	"github.com/kamalyes/go-stress/pkg/logger"
	"github.com/stretchr/testify/require"
)

// TestNewRegistersCaseGatewayRoutes 注册用例网关路由不 panic，且核心接口与静态路径都能命中
func TestNewRegistersCaseGatewayRoutes(t *testing.T) {
	log := logger.New()
	m, err := master.NewMaster(&common.MasterConfig{ArtifactDir: t.TempDir()}, log)
	require.NoError(t, err)

	store := coretestcase.NewStore(t.TempDir(), log)
	svc := service.New(service.Deps{Logger: log, Cases: store})
	console, err := newConsole(m, 0, log, svc, nil, nil, t.TempDir(), nil, nil)
	require.NoError(t, err)
	require.NotNil(t, console.server)

	// 用例列表：网关响应
	req := httptest.NewRequest(http.MethodGet, "/api/v1/cases", nil)
	rec := httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"cases"`)

	// 静态路径与 {case_id} 通配由 grpc-gateway 自身匹配，不应互相覆盖
	req = httptest.NewRequest(http.MethodGet, "/api/v1/cases/snapshots", nil)
	rec = httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.True(t, strings.Contains(rec.Body.String(), `"snapshots"`), "body=%s", rec.Body.String())
}
