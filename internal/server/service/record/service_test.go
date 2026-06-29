/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\record\service_test.go
 * @Description: 录制领域服务测试：未启用时的失败语义与录制结果读取
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package record

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 端口为 0 表示不启用录制：状态如实回不可用，所有操作都以 ErrUnavailable 失败
func TestServiceUnavailableWhenPortMissing(t *testing.T) {
	service := New(Settings{}, logger.NewEmptyLogger())

	assert.False(t, service.Snapshot().Available)
	assert.ErrorIs(t, service.Enable(), ErrUnavailable)
	assert.ErrorIs(t, service.Disable(), ErrUnavailable)
	assert.ErrorIs(t, service.Clear(), ErrUnavailable)
	assert.ErrorIs(t, service.Delete(1), ErrUnavailable)
	_, err := service.Entry(1)
	assert.ErrorIs(t, err, ErrUnavailable)
	_, err = service.HAR()
	assert.ErrorIs(t, err, ErrUnavailable)
	_, err = service.CACert()
	assert.ErrorIs(t, err, ErrUnavailable)
}

// 录制到的请求可以按序号读取、删除；删掉后同一序号按「不存在」失败
func TestServiceRecordLifecycle(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	service := New(Settings{Bind: "127.0.0.1", Port: port, CADir: t.TempDir()}, logger.NewEmptyLogger())
	require.True(t, service.Snapshot().Available)
	t.Cleanup(func() { _ = service.Close(t.Context()) })
	require.NoError(t, service.Enable())

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"ok":true}`)
	}))
	t.Cleanup(target.Close)

	proxyURL, err := url.Parse("http://" + service.Snapshot().Addr)
	require.NoError(t, err)
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	resp, err := client.Get(target.URL + "/api/ping")
	require.NoError(t, err)
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	snapshot := service.Snapshot()
	require.True(t, snapshot.Enabled)
	require.Equal(t, 1, snapshot.Entries)
	require.Len(t, snapshot.Recent, 1)

	entry, err := service.Entry(snapshot.Recent[0].Seq)
	require.NoError(t, err)
	assert.Equal(t, "GET", entry.Method)
	assert.Contains(t, entry.URL, "/api/ping")

	har, err := service.HAR()
	require.NoError(t, err)
	assert.Contains(t, string(har), "/api/ping")

	require.NoError(t, service.Delete(entry.Seq))
	_, err = service.Entry(entry.Seq)
	assert.ErrorIs(t, err, ErrEntryNotFound)
	assert.Equal(t, 0, service.Snapshot().Entries)
}
