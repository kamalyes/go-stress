/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\output\influxdb\sink_test.go
 * @Description: InfluxDB 输出适配器测试：行协议编码、v1/v2 鉴权、关闭时排空与写入失败计数
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package influxdb

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/output"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeInflux 记录每次写入的路径、鉴权头与行
type fakeInflux struct {
	mu     sync.Mutex
	paths  []string
	auths  []string
	lines  []string
	status int
}

func (f *fakeInflux) handler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.paths = append(f.paths, r.URL.RequestURI())
	f.auths = append(f.auths, r.Header.Get("Authorization"))
	for _, line := range strings.Split(string(body), "\n") {
		if line != "" {
			f.lines = append(f.lines, line)
		}
	}
	status := f.status
	f.mu.Unlock()
	if status == 0 {
		status = http.StatusNoContent
	}
	w.WriteHeader(status)
}

func (f *fakeInflux) snapshot() ([]string, []string, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.paths...), append([]string(nil), f.auths...), append([]string(nil), f.lines...)
}

func startFake(t *testing.T) (*fakeInflux, string) {
	t.Helper()
	f := &fakeInflux{}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	return f, srv.URL
}

func record(kind string, data any) output.Record {
	return output.Record{
		Type: kind, RunID: "run 1", NodeID: "node-a", Source: "standalone",
		Time: time.UnixMilli(1_700_000_000_123), Data: data,
	}
}

// TestWriteV1AndDrainOnClose v1 走 /write?db=，带 basic auth；Close 时队列里的点全部写完
func TestWriteV1AndDrainOnClose(t *testing.T) {
	fake, base := startFake(t)
	sink, err := New(config.OutputConfig{
		Type: "influxdb", URL: base, Database: "k6", Username: "u", Password: "p", FlushInterval: time.Hour,
	}, logger.NewEmptyLogger())
	require.NoError(t, err)
	for i := 0; i < 120; i++ {
		require.NoError(t, sink.Emit(context.Background(), record(output.TypeWindow, output.WindowRecord{Total: int64(i)})))
	}
	require.NoError(t, sink.Close(context.Background()))

	paths, auths, lines := fake.snapshot()
	require.NotEmpty(t, paths)
	assert.Equal(t, "/write?db=k6&precision=ns", paths[0])
	assert.True(t, strings.HasPrefix(auths[0], "Basic "))
	assert.Len(t, lines, 120, "flush_interval 很长时 Close 也要把剩下的写完")
	assert.Equal(t, output.Stats{Produced: 120}, sink.Stats())

	// 关闭后再投递直接忽略
	require.NoError(t, sink.Emit(context.Background(), record(output.TypeWindow, output.WindowRecord{})))
	_, _, lines = fake.snapshot()
	assert.Len(t, lines, 120)
}

// TestWriteV2Token 配了 token 走 /api/v2/write，带 org / bucket 与 Token 头
func TestWriteV2Token(t *testing.T) {
	fake, base := startFake(t)
	sink, err := New(config.OutputConfig{
		Type: "influxdb", URL: base + "/", Database: "stress", Org: "ops", Token: "t0k", FlushInterval: 20 * time.Millisecond,
	}, logger.NewEmptyLogger())
	require.NoError(t, err)
	require.NoError(t, sink.Emit(context.Background(), record(output.TypeRunStarted, output.RunRecord{Protocol: "mqtt"})))
	require.Eventually(t, func() bool { _, _, l := fake.snapshot(); return len(l) == 1 }, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, sink.Close(context.Background()))
	paths, auths, _ := fake.snapshot()
	assert.Equal(t, "/api/v2/write?bucket=stress&org=ops&precision=ns", paths[0])
	assert.Equal(t, "Token t0k", auths[0])
}

// TestDetailPolicy 默认不写明细；detail=failed 只写失败
func TestDetailPolicy(t *testing.T) {
	fake, base := startFake(t)
	quiet, err := New(config.OutputConfig{Type: "influxdb", URL: base, Database: "db"}, logger.NewEmptyLogger())
	require.NoError(t, err)
	require.NoError(t, quiet.Emit(context.Background(), record(output.TypeRequest, output.DetailRecord{Success: false})))
	require.NoError(t, quiet.Close(context.Background()))
	_, _, lines := fake.snapshot()
	assert.Empty(t, lines, "默认不写明细")

	failedOnly, err := New(config.OutputConfig{Type: "influxdb", URL: base, Database: "db", Detail: "failed"}, logger.NewEmptyLogger())
	require.NoError(t, err)
	require.NoError(t, failedOnly.Emit(context.Background(), record(output.TypeRequest, output.DetailRecord{Success: true})))
	require.NoError(t, failedOnly.Emit(context.Background(), record(output.TypeRequest, output.DetailRecord{Success: false, StatusCode: 502})))
	require.NoError(t, failedOnly.Close(context.Background()))
	_, _, lines = fake.snapshot()
	require.Len(t, lines, 1)
	assert.Contains(t, lines[0], "status=502")
}

// TestRejectedWriteCountsFailed 服务端拒绝时按行计失败，不影响调用方
func TestRejectedWriteCountsFailed(t *testing.T) {
	fake, base := startFake(t)
	fake.status = http.StatusUnauthorized
	sink, err := New(config.OutputConfig{Type: "influxdb", URL: base, Database: "db"}, logger.NewEmptyLogger())
	require.NoError(t, err)
	require.NoError(t, sink.Emit(context.Background(), record(output.TypeWindow, output.WindowRecord{StatusCodes: map[int]int64{200: 1}})))
	require.NoError(t, sink.Close(context.Background()))
	assert.Equal(t, output.Stats{Failed: 2}, sink.Stats())
}

// TestQueueFullDrops 队列满了直接丢弃计数，Emit 从不阻塞
func TestQueueFullDrops(t *testing.T) {
	block := make(chan struct{})
	writing := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case writing <- struct{}{}:
		default:
		}
		<-block
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	defer close(block)
	sink, err := New(config.OutputConfig{
		Type: "influxdb", URL: srv.URL, Database: "db", QueueSize: 5, FlushInterval: 10 * time.Millisecond,
	}, logger.NewEmptyLogger())
	require.NoError(t, err)
	// 先让一次写入卡在服务端：后台协程被占住，队列才会真的满
	require.NoError(t, sink.Emit(context.Background(), record(output.TypeWindow, output.WindowRecord{})))
	select {
	case <-writing:
	case <-time.After(2 * time.Second):
		t.Fatal("没有发起写入")
	}
	start := time.Now()
	for i := 0; i < 50; i++ {
		require.NoError(t, sink.Emit(context.Background(), record(output.TypeWindow, output.WindowRecord{})))
	}
	assert.Less(t, time.Since(start), time.Second, "Emit 不能被写入阻塞")
	assert.Greater(t, sink.Stats().Dropped, int64(0))
}

func TestOutputConfigValidateInfluxDB(t *testing.T) {
	cases := []struct {
		name string
		cfg  config.OutputConfig
		want string
	}{
		{"缺地址", config.OutputConfig{Type: "influxdb", Database: "db"}, "outputs.url"},
		{"地址协议头错", config.OutputConfig{Type: "influxdb", URL: "tcp://h:8086", Database: "db"}, "http://host:8086"},
		{"缺库", config.OutputConfig{Type: "influxdb", URL: "http://h:8086"}, "outputs.database"},
		{"v2 缺 org", config.OutputConfig{Type: "influxdb", URL: "http://h:8086", Database: "b", Token: "t"}, "outputs.org"},
		{"v1 合法", config.OutputConfig{Type: "influxdb", URL: "http://h:8086", Database: "db"}, ""},
		{"环境变量地址放行", config.OutputConfig{Type: "influxdb", URL: "${INFLUX_URL}", Database: "db"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if tc.want == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestParseInfluxDBOutputURL(t *testing.T) {
	cfg, err := config.ParseOutputURL("influxdb://u:p@127.0.0.1:8086/k6?flush=2s")
	require.NoError(t, err)
	assert.Equal(t, "http://127.0.0.1:8086", cfg.URL)
	assert.Equal(t, "k6", cfg.Database)
	assert.Equal(t, "u", cfg.Username)
	assert.Equal(t, "p", cfg.Password)
	assert.Equal(t, 2*time.Second, cfg.FlushInterval)
	assert.Equal(t, "none", cfg.Detail)

	cfg, err = config.ParseOutputURL("influxdb://influx.example:8086/bucket?org=ops&token=abc&tls=true&detail=failed")
	require.NoError(t, err)
	assert.Equal(t, "https://influx.example:8086", cfg.URL)
	assert.Equal(t, "ops", cfg.Org)
	assert.Equal(t, "abc", cfg.Token)
	assert.Equal(t, "failed", cfg.Detail)

	_, err = config.ParseOutputURL("influxdb://127.0.0.1:8086/")
	require.Error(t, err)
	_, err = config.ParseOutputURL("influxdb://127.0.0.1:8086/b?token=abc")
	require.Error(t, err, "v2 必须带 org")
}

// TestDetailTimestampsUnique 同一时刻的并发请求分到互不相同的时间戳，InfluxDB 不会把它们合并成一个点
func TestDetailTimestampsUnique(t *testing.T) {
	s := &Sink{}
	at := time.UnixMilli(1_700_000_000_000)
	seen := sync.Map{}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 1000 {
				ts := s.uniqueNanos(at)
				_, dup := seen.LoadOrStore(ts, true)
				assert.False(t, dup, "时间戳重复: %d", ts)
				assert.GreaterOrEqual(t, ts, at.UnixNano())
			}
		}()
	}
	wg.Wait()
	assert.Equal(t, at.UnixNano()+7999, s.lastNanos.Load(), "顺延量等于同一时刻的条数")
	later := at.Add(time.Second)
	assert.Equal(t, later.UnixNano(), s.uniqueNanos(later), "时间往后走时用原值")
}
