/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\executor\output_test.go
 * @Description: 结果投递端到端：不满一秒的压测也要有最后窗口，明细条数与报告一致
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRunTaskOutputMatchesReport 短压测投到 InfluxDB：最后一个窗口的累计数、明细行数都等于报告
func TestRunTaskOutputMatchesReport(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	var mu sync.Mutex
	var lines []string
	influx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		for _, l := range strings.Split(string(body), "\n") {
			if l != "" {
				lines = append(lines, l)
			}
		}
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer influx.Close()

	const concurrency, perWorker = 8, 50
	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		OutputURLs:  []string{"influxdb://" + strings.TrimPrefix(influx.URL, "http://") + "/db?detail=all&flush=50ms"},
		ConfigFunc: func() *config.Config {
			cfg := config.DefaultConfig()
			cfg.URL = target.URL
			cfg.Concurrency = concurrency
			cfg.Requests = perWorker
			cfg.Timeout = 3 * time.Second
			cfg.Advanced.DisableRealtime = true
			return cfg
		},
	})
	require.NoError(t, result.Error)
	require.NotNil(t, result.Report)
	total := result.Report.TotalRequests
	require.Equal(t, uint64(concurrency*perWorker), total)
	require.Less(t, result.Report.TotalTime, time.Second, "用例本意是不满一秒的压测")

	mu.Lock()
	defer mu.Unlock()
	totalField := regexp.MustCompile(`\btotal=(\d+)i`)
	var lastWindow uint64
	windows, requests := 0, 0
	stamps := map[string]bool{}
	for _, l := range lines {
		switch {
		case strings.HasPrefix(l, "go_stress_window,"):
			windows++
			m := totalField.FindStringSubmatch(l)
			require.Len(t, m, 2, l)
			lastWindow, _ = strconv.ParseUint(m[1], 10, 64)
		case strings.HasPrefix(l, "go_stress_request,"):
			requests++
			stamps[l[strings.LastIndexByte(l, ' ')+1:]] = true
		}
	}
	assert.GreaterOrEqual(t, windows, 1, "停止时补发最后一个窗口")
	assert.Equal(t, total, lastWindow, "最后窗口的累计数等于报告总数")
	assert.Equal(t, int(total), requests, "明细一条不少")
	assert.Len(t, stamps, requests, "明细时间戳互不相同，InfluxDB 不会合并")
}
