/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\record\service_record_test.go
 * @Description: RecordService RPC 与网关路由测试：错误码映射、状态形状、单条详情/删除、HAR 与根证书
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package record

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/infra/gateway"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testSettings 取一个空闲端口用于录制代理
func testSettings(t *testing.T) Settings {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return Settings{Bind: "127.0.0.1", Port: port, CADir: t.TempDir()}
}

// TestRecordRPCUnavailable 代理未启用时的 RPC 语义：状态如实回不可用，操作返回 RecordUnavailable
func TestRecordRPCUnavailable(t *testing.T) {
	service := New(Settings{}, logger.NewEmptyLogger())

	status, err := service.RecordStatus(context.Background(), &consolepb.RecordStatusRequest{})
	require.NoError(t, err)
	assert.False(t, status.GetStatus().GetAvailable())
	assert.Equal(t, RecordCAURL, status.GetStatus().GetCaUrl())

	_, err = service.RecordStart(context.Background(), &consolepb.RecordStartRequest{})
	assert.True(t, errors.Is(err, bizerr.RecordUnavailable), "期望 RecordUnavailable，实际 %v", err)

	_, err = service.RecordEntry(context.Background(), &consolepb.RecordEntryRequest{})
	assert.True(t, errors.Is(err, bizerr.RecordSeqInvalid), "期望 RecordSeqInvalid，实际 %v", err)

	_, err = service.RecordEntry(context.Background(), &consolepb.RecordEntryRequest{Seq: 1})
	assert.True(t, errors.Is(err, bizerr.RecordUnavailable), "期望 RecordUnavailable，实际 %v", err)

	_, err = service.RecordCA(context.Background(), &consolepb.RecordCARequest{})
	assert.True(t, errors.Is(err, bizerr.RecordUnavailable), "期望 RecordUnavailable，实际 %v", err)
}

// TestRecordServiceGatewayHTTP 走生成的路由与 protojson 序列化：状态、开关、单条详情/删除、HAR 与证书
func TestRecordServiceGatewayHTTP(t *testing.T) {
	service := New(testSettings(t), logger.NewEmptyLogger())
	require.True(t, service.Snapshot().Available)
	t.Cleanup(func() { _ = service.Close(context.Background()) })

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"path":%q}`, r.URL.Path)
	}))
	t.Cleanup(target.Close)

	gatewayMux := gateway.NewMux(true)
	require.NoError(t, consolepb.RegisterRecordServiceHandlerServer(context.Background(), gatewayMux, service))
	server := httptest.NewServer(gatewayMux)
	t.Cleanup(server.Close)

	getJSON := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		var reader io.Reader
		if body != nil {
			raw, err := json.Marshal(body)
			require.NoError(t, err)
			reader = bytes.NewReader(raw)
		}
		req, err := http.NewRequest(method, server.URL+path, reader)
		require.NoError(t, err)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		var out map[string]any
		require.NoError(t, json.Unmarshal(raw, &out))
		return resp.StatusCode, out
	}

	// 开启录制
	code, body := getJSON(http.MethodPost, "/api/v1/record/start", map[string]any{})
	require.Equal(t, http.StatusOK, code)
	statusObj := body["status"].(map[string]any)
	assert.Equal(t, true, statusObj["available"])
	assert.Equal(t, true, statusObj["enabled"])
	assert.NotContains(t, statusObj, "error")

	// 通过录制代理发一条请求
	proxyURL, err := url.Parse("http://" + service.Snapshot().Addr)
	require.NoError(t, err)
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	resp, err := client.Get(target.URL + "/api/ping")
	require.NoError(t, err)
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	// 状态里能看到 1 条与最近记录
	code, body = getJSON(http.MethodGet, "/api/v1/record/status", nil)
	require.Equal(t, http.StatusOK, code)
	statusObj = body["status"].(map[string]any)
	assert.Equal(t, float64(1), statusObj["entries"])
	recent := statusObj["recent"].([]any)
	require.Len(t, recent, 1)
	require.Equal(t, float64(1), recent[0].(map[string]any)["seq"])

	// 单条详情：含完整报文
	code, body = getJSON(http.MethodGet, "/api/v1/record/entry?seq=1", nil)
	require.Equal(t, http.StatusOK, code)
	entryObj := body["entry"].(map[string]any)
	assert.Equal(t, "GET", entryObj["method"])
	assert.Contains(t, entryObj["url"], "/api/ping")
	assert.Contains(t, entryObj["response_body"], `"path"`)
	assert.NotEmpty(t, entryObj["request_headers"])

	// HAR 导出
	code, body = getJSON(http.MethodGet, "/api/v1/record/snapshot", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body["har"], "/api/ping")

	// 根证书
	code, body = getJSON(http.MethodGet, "/api/v1/record/ca", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body["pem"], "BEGIN CERTIFICATE")
	assert.Equal(t, RecordCAFilename, body["filename"])

	// 删除后详情 404，状态条目归零
	code, body = getJSON(http.MethodDelete, "/api/v1/record/entry?seq=1", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, float64(0), body["status"].(map[string]any)["entries"])

	code, body = getJSON(http.MethodGet, "/api/v1/record/entry?seq=1", nil)
	assert.Equal(t, http.StatusNotFound, code)
	assert.Equal(t, "该录制记录已不存在（可能已被删除或清空）", body["message"])

	// 无效 seq
	code, body = getJSON(http.MethodGet, "/api/v1/record/entry", nil)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Equal(t, "缺少有效的 seq 参数", body["message"])

	// 停止录制
	code, _ = getJSON(http.MethodPost, "/api/v1/record/stop", map[string]any{})
	require.Equal(t, http.StatusOK, code)
}
