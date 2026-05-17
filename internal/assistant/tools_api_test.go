/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:10:00
 * @FilePath: \go-stress\assistant\tools_api_test.go
 * @Description: 单条工具取消的接口测试：路径校验、未知 ID、命中取消
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCancelToolHandlerRejectsBadRequest(t *testing.T) {
	service := approvalService(t)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/assistant/tools/x/cancel", nil)
	service.HandleCancelTool(recorder, request)
	assert.Equal(t, http.StatusMethodNotAllowed, recorder.Code)

	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "/api/v1/assistant/tools//cancel", nil)
	service.HandleCancelTool(recorder, request)
	assert.Equal(t, http.StatusBadRequest, recorder.Code)

	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "/api/v1/assistant/tools/call_9/cancel", nil)
	service.HandleCancelTool(recorder, request)
	assert.Equal(t, http.StatusNotFound, recorder.Code)
}

func TestCancelToolStopsRegisteredCall(t *testing.T) {
	service := approvalService(t)

	ctx, cancel := context.WithCancel(context.Background())
	service.toolCancelMu.Lock()
	service.toolCancels["call_1"] = cancel
	service.toolCancelMu.Unlock()

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/assistant/tools/call_1/cancel", nil)
	service.HandleCancelTool(recorder, request)

	assert.Equal(t, http.StatusOK, recorder.Code)
	// 取消函数已执行：挂在它下面的 command ctx 会被打断
	require.Error(t, ctx.Err())
}
