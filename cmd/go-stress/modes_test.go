/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\cmd\go-stress\modes_test.go
 * @Description: 测试 modes.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package main

import (
	"flag"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRunStandaloneMode 单机压测：达标时退出码为 0，未达标时置为 99 而不是直接退出进程
//
// 其余模式（MCP / chat / master / control / slave）都会常驻服务或在失败时 Fatalf 退出进程，单测不覆盖
func TestRunStandaloneMode(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)

	cases := []struct {
		name      string
		threshold string
		wantExit  int
	}{
		{"达标", `["count>0"]`, 0},
		{"未达标", `["count>1000"]`, exitThresholdFailed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			useFreshMainFlags(t)
			hits.Store(0)
			cfgPath := writeExportFixture(t, "run.yaml", "protocol: http\n"+
				"url: "+srv.URL+"/ping\n"+
				"method: GET\n"+
				"concurrency: 1\n"+
				"requests: 2\n"+
				"advanced:\n  disable_realtime: true\n"+
				"thresholds:\n  http_reqs: "+c.threshold+"\n")
			// -c 显式指定后覆盖文件里的并发
			require.NoError(t, flag.CommandLine.Parse([]string{
				"-config", cfgPath, "-c", "2", "-no-report", "-no-print", "-no-wait",
			}))

			runStandaloneMode()
			assert.Equal(t, c.wantExit, exitCode)
			assert.EqualValues(t, 4, hits.Load(), "并发 2 × 每并发 2 次")
		})
	}
}
