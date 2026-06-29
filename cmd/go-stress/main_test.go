/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\cmd\go-stress\main_test.go
 * @Description: 测试 main.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package main

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/logger"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// useFreshMainFlags 换一个干净的全局 FlagSet 并把包级 flag 变量重置为默认值，测试结束后还原
func useFreshMainFlags(t *testing.T) {
	t.Helper()
	reset := func() {
		flag.CommandLine = flag.NewFlagSet("go-stress-test", flag.ContinueOnError)
		registerFlags()
		headers = nil
		outputURLs = nil
		logLevel = logger.LogLevelFlag{}
		envModeApplied = false
		exitCode = 0
	}
	old := flag.CommandLine
	reset()
	t.Cleanup(func() {
		reset()
		flag.CommandLine = old
	})
}

// TestRegisterFlagsDefaults 注册后的默认值
func TestRegisterFlagsDefaults(t *testing.T) {
	useFreshMainFlags(t)
	assert.Equal(t, ExportStorageModeMemory, storageMode)
	assert.Equal(t, ExportRunModeStandaloneCLI, mode)
	assert.EqualValues(t, 1, concurrency)
	assert.EqualValues(t, 1, requests)
	assert.Equal(t, "GET", method)
	assert.Equal(t, 30*time.Second, timeout)
	assert.True(t, keepalive)
	assert.Equal(t, 9090, grpcPort)
	assert.Equal(t, 8080, httpPort)
	assert.Equal(t, 8899, recordPort)
	assert.Equal(t, "127.0.0.1", recordBind)
	assert.Equal(t, "runs", runsDir)
	assert.Equal(t, "default", region)
	assert.Equal(t, "go-stress-master", tokenIssuer)

	for _, name := range []string{"config", "curl", "jmx", "har", "c", "n", "url", "H", "out", "mode", "storage", "cpuprofile", "memprofile", "master-secret"} {
		assert.NotNil(t, flag.Lookup(name), "缺少参数 -%s", name)
	}

	// 解析能写回包级变量
	require.NoError(t, flag.CommandLine.Parse([]string{"-c", "7", "-mode", "slave", "-H", "A: 1", "-H", "B: 2", "-storage", "sqlite"}))
	assert.EqualValues(t, 7, concurrency)
	assert.Equal(t, ExportRunModeSlave, mode)
	assert.Equal(t, arrayFlags{"A: 1", "B: 2"}, headers)
	assert.Equal(t, types.StorageMode("sqlite"), storageMode)
}

// TestArrayFlags Set 追加、String 输出切片格式
func TestArrayFlags(t *testing.T) {
	var a arrayFlags
	assert.Equal(t, "[]", a.String())
	require.NoError(t, a.Set("x"))
	require.NoError(t, a.Set("y z"))
	assert.Equal(t, arrayFlags{"x", "y z"}, a)
	assert.Equal(t, "[x y z]", a.String())
}

// TestParseHeader 按第一个冒号切分，值去掉前导空格
func TestParseHeader(t *testing.T) {
	cases := []struct {
		in   string
		want map[string]string
	}{
		{"Content-Type: application/json", map[string]string{"Content-Type": "application/json"}},
		{"X-A:1", map[string]string{"X-A": "1"}},
		{"Url: http://a:8080", map[string]string{"Url": "http://a:8080"}},
		{"X-Empty:   ", map[string]string{"X-Empty": ""}},
		{"X-Tab:\tv ", map[string]string{"X-Tab": "\tv "}}, // 只去空格，制表符与尾部保留
		{"NoColon", map[string]string{}},
		{"", map[string]string{}},
	}
	for _, c := range cases {
		got := map[string]string{}
		parseHeader(c.in, got)
		assert.Equal(t, c.want, got, "输入 %q", c.in)
	}
}

// TestBuildConfigFromFlags 命令行参数映射到配置，按协议生成子配置
func TestBuildConfigFromFlags(t *testing.T) {
	useFreshMainFlags(t)
	require.NoError(t, flag.CommandLine.Parse([]string{
		"-url", "http://127.0.0.1:1/x", "-method", "POST", "-c", "3", "-n", "9",
		"-timeout", "2s", "-data", "{}", "-H", "A: 1", "-H", "bad", "-http2",
		"-qps", "12.5", "-no-trace-header", "-request-id-header", "X-Rid", "-trace-capture", " a, ,b ",
	}))

	cfg := buildConfigFromFlags()
	assert.Equal(t, types.ProtocolType("http"), cfg.Protocol)
	assert.Equal(t, "http://127.0.0.1:1/x", cfg.URL)
	assert.Equal(t, "POST", cfg.Method)
	assert.EqualValues(t, 3, cfg.Concurrency)
	assert.EqualValues(t, 9, cfg.Requests)
	assert.Equal(t, 2*time.Second, cfg.Timeout)
	assert.Equal(t, "{}", cfg.Body)
	assert.Equal(t, map[string]string{"A": "1"}, cfg.Headers)
	require.NotNil(t, cfg.HTTP)
	assert.Equal(t, config.HTTPConfig{HTTP2: true, KeepAlive: true, FollowRedirects: true, MaxConnsPerHost: 100}, *cfg.HTTP)
	assert.Equal(t, config.DefaultConfig().GRPC, cfg.GRPC, "非 gRPC 协议沿用默认 gRPC 配置")
	require.NotNil(t, cfg.Advanced)
	assert.True(t, cfg.Advanced.DisableTraceHeader)
	assert.InDelta(t, 12.5, cfg.Advanced.TargetQPS, 0)
	assert.Equal(t, "X-Rid", cfg.Advanced.RequestIDHeader)
	assert.Equal(t, []string{"a", "b"}, cfg.Advanced.TraceCaptureHeaders)
	assert.Zero(t, cfg.Duration)
}

// TestBuildConfigFromFlagsGRPCAndDuration gRPC 子配置；给出时长时清空请求数
func TestBuildConfigFromFlagsGRPCAndDuration(t *testing.T) {
	useFreshMainFlags(t)
	require.NoError(t, flag.CommandLine.Parse([]string{
		"-protocol", "grpc", "-grpc-reflection", "-grpc-service", "svc", "-grpc-method", "M",
		"-n", "50", "-duration", "30s",
	}))

	cfg := buildConfigFromFlags()
	assert.Equal(t, config.DefaultConfig().HTTP, cfg.HTTP, "非 HTTP 协议沿用默认 HTTP 配置")
	require.NotNil(t, cfg.GRPC)
	assert.True(t, cfg.GRPC.UseReflection)
	assert.Equal(t, "svc", cfg.GRPC.Service)
	assert.Equal(t, "M", cfg.GRPC.Method)
	assert.NotNil(t, cfg.GRPC.Metadata)
	assert.Equal(t, 30*time.Second, cfg.Duration)
	assert.Zero(t, cfg.Requests, "按时长压测时请求数清零")
	assert.Empty(t, cfg.Headers)
	assert.Empty(t, cfg.Advanced.TraceCaptureHeaders, "未给 -trace-capture 时保持默认")
}

// TestInitLogger 级别优先级 verbose > quiet > log-level
func TestInitLogger(t *testing.T) {
	old := logger.Default
	t.Cleanup(func() { logger.SetDefault(old) })

	cases := []struct {
		name  string
		args  []string
		level logger.LogLevel
	}{
		{"verbose 优先", []string{"-verbose", "-quiet", "-log-level", "warn"}, logger.DEBUG},
		{"quiet 次之", []string{"-quiet", "-log-level", "debug"}, logger.ERROR},
		{"log-level", []string{"-log-level", "warn"}, logger.WARN},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			useFreshMainFlags(t)
			require.NoError(t, flag.CommandLine.Parse(c.args))
			initLogger()
			require.NotSame(t, old, logger.Default)
			assert.Equal(t, c.level, logger.Default.GetLevel())
		})
	}

}

// TestStartProfiling 给出路径时落盘 CPU 与堆 profile；不给时什么都不写
func TestStartProfiling(t *testing.T) {
	useFreshMainFlags(t)
	dir := t.TempDir()

	stop := startProfiling()
	stop()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries)

	cpuProfilePath = filepath.Join(dir, "cpu.out")
	memProfilePath = filepath.Join(dir, "mem.out")
	stop = startProfiling()
	stop()
	for _, p := range []string{cpuProfilePath, memProfilePath} {
		info, err := os.Stat(p)
		require.NoError(t, err)
		assert.Positive(t, info.Size(), p)
	}

	// 路径不可创建时只告警不 panic
	cpuProfilePath = filepath.Join(dir, "missing", "cpu.out")
	memProfilePath = filepath.Join(dir, "missing", "mem.out")
	assert.NotPanics(t, func() { startProfiling()() })
}

// TestExportConstants 导出常量与 types 包保持一致
func TestExportConstants(t *testing.T) {
	assert.Equal(t, 99, exitThresholdFailed)
	assert.Equal(t, types.RunModeMaster, ExportRunModeMaster)
	assert.Equal(t, types.ProtocolGRPC, ExportProtocolGRPC)
	assert.Equal(t, types.StorageModeBadger, ExportStorageModeBadger)
}
