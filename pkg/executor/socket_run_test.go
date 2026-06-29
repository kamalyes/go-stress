/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\executor\socket_run_test.go
 * @Description: Socket 协议端到端：从 YAML 加载到报告，请求数与服务端逐条对账，每个并发用户一条连接
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"bufio"
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRunTaskSocketCountsMatchServer 每个并发一条连接，服务端收到的行数等于报告成功数；断言作用在响应文本上
func TestRunTaskSocketCountsMatchServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	var mu sync.Mutex
	perConn := map[int]int{}
	seq := 0
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			seq++
			id := seq
			mu.Unlock()
			go func() {
				defer conn.Close()
				r := bufio.NewReader(conn)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					mu.Lock()
					perConn[id]++
					mu.Unlock()
					reply := "OK " + line
					if strings.HasPrefix(line, "bad") {
						reply = "ERR " + line
					}
					_, _ = conn.Write([]byte(reply))
				}
			}()
		}
	}()

	const concurrency, perWorker = 6, 20
	yaml := `protocol: socket
url: tcp://` + ln.Addr().String() + `
body: "order-{{.WorkerID}}\n"
concurrency: 6
requests: 20
timeout: 2s
socket:
  delimiter: "\n"
verify:
  type: CONTAINS
  expect: "OK "
advanced:
  disable_realtime: true
`
	cfg, err := config.NewLoader().LoadFromBytes([]byte(yaml), "yaml")
	require.NoError(t, err)
	result := RunTask(RunOptions{
		Logger: logger.NewEmptyLogger(), StorageMode: StorageModeMemory,
		NoReport: true, NoPrint: true, NoWait: true,
		ConfigFunc: func() *config.Config { return cfg },
	})
	require.NoError(t, result.Error)
	require.NotNil(t, result.Report)
	assert.Equal(t, uint64(concurrency*perWorker), result.Report.SuccessRequests)
	assert.Zero(t, result.Report.FailedRequests)

	mu.Lock()
	defer mu.Unlock()
	assert.Len(t, perConn, concurrency, "每个并发用户一条连接")
	total := 0
	for _, n := range perConn {
		total += n
	}
	assert.Equal(t, concurrency*perWorker, total, "服务端收到的条数与报告一致")
	mu.Unlock()

	// 反例：期望值对不上时断言判失败，证明断言确实作用在响应文本上
	bad, err := config.NewLoader().LoadFromBytes([]byte(strings.Replace(yaml, `expect: "OK "`, `expect: "NOPE"`, 1)), "yaml")
	require.NoError(t, err)
	bad.Concurrency, bad.Requests = 1, 3
	badResult := RunTask(RunOptions{
		Logger: logger.NewEmptyLogger(), StorageMode: StorageModeMemory,
		NoReport: true, NoPrint: true, NoWait: true,
		ConfigFunc: func() *config.Config { return bad },
	})
	require.NotNil(t, badResult.Report)
	assert.Equal(t, uint64(3), badResult.Report.FailedRequests)
	mu.Lock()
}

// TestSocketConfigLoad YAML 里的地址与分帧在加载时就校验
func TestSocketConfigLoad(t *testing.T) {
	for name, tc := range map[string]struct{ yaml, err string }{
		"http 地址":    {"protocol: socket\nurl: http://127.0.0.1:1\n", "tcp:// tls:// udp://"},
		"缺端口":        {"protocol: socket\nurl: tcp://127.0.0.1\n", "host:port"},
		"udp 不能用分隔符": {"protocol: socket\nurl: udp://127.0.0.1:1\nsocket:\n  delimiter: \"\\n\"\n", "udp"},
		"分帧互斥":       {"protocol: socket\nurl: tcp://127.0.0.1:1\nsocket:\n  delimiter: \"\\n\"\n  read_bytes: 4\n", "只能选一个"},
	} {
		_, err := config.NewLoader().LoadFromBytes([]byte(tc.yaml), "yaml")
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), tc.err, name)
	}
	cfg, err := config.NewLoader().LoadFromBytes([]byte("protocol: socket\nurl: udp://127.0.0.1:9\n"), "yaml")
	require.NoError(t, err)
	assert.Equal(t, config.ProtocolSocket, cfg.Protocol)
}
