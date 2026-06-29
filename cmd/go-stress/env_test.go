/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\cmd\go-stress\env_test.go
 * @Description: 测试 env.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package main

import (
	"flag"
	"hash/fnv"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestApplyEnvDefaults 未显式指定的参数由环境变量兜底
func TestApplyEnvDefaults(t *testing.T) {
	useFreshMainFlags(t)
	envs := map[string]string{
		"GO_STRESS_MODE":                 "master",
		"GO_STRESS_MASTER_ADDR":          "m:9090",
		"GO_STRESS_SLAVE_ID":             "s-1",
		"GO_STRESS_SLAVE_IP":             "10.0.0.2",
		"GO_STRESS_SLAVE_ADVERTISE_PORT": "19090",
		"GO_STRESS_GRPC_PORT":            "9091",
		"GO_STRESS_HTTP_PORT":            "8081",
		"GO_STRESS_REALTIME_PORT":        "8089",
		"GO_STRESS_RECORD_PORT":          "0",
		"GO_STRESS_RECORD_BIND":          "0.0.0.0",
		"GO_STRESS_REGION":               "cn",
		"GO_STRESS_MCP_PORT":             "7000",
		"GO_STRESS_MCP_BIND":             "0.0.0.0",
		"GO_STRESS_RUNS_DIR":             "/data/runs",
		"GO_STRESS_MASTER_SECRET":        "sec",
	}
	for k, v := range envs {
		t.Setenv(k, v)
	}
	applyEnvDefaults()

	assert.Equal(t, ExportRunModeMaster, mode)
	assert.True(t, envModeApplied)
	assert.Equal(t, "m:9090", masterAddr)
	assert.Equal(t, "s-1", slaveID)
	assert.Equal(t, "10.0.0.2", slaveIP)
	assert.Equal(t, 19090, advertisePort)
	assert.Equal(t, 9091, grpcPort)
	assert.Equal(t, 8081, httpPort)
	assert.Equal(t, 8089, realtimePort)
	assert.Equal(t, 0, recordPort, "显式 0 也应生效")
	assert.Equal(t, "0.0.0.0", recordBind)
	assert.Equal(t, "cn", region)
	assert.Equal(t, 7000, mcpPort)
	assert.Equal(t, "0.0.0.0", mcpBind)
	assert.Equal(t, "/data/runs", runsDir)
	assert.Equal(t, "sec", masterSecret)
}

// TestApplyEnvDefaultsFlagWins 命令行显式指定时环境变量不覆盖；非法值被忽略
func TestApplyEnvDefaultsFlagWins(t *testing.T) {
	useFreshMainFlags(t)
	require.NoError(t, flag.CommandLine.Parse([]string{"-mode", "slave", "-grpc-port", "1234", "-region", "us"}))
	t.Setenv("GO_STRESS_MODE", "master")
	t.Setenv("GO_STRESS_GRPC_PORT", "9999")
	t.Setenv("GO_STRESS_REGION", "cn")
	t.Setenv("GO_STRESS_HTTP_PORT", "abc")
	applyEnvDefaults()

	assert.Equal(t, ExportRunModeSlave, mode)
	assert.False(t, envModeApplied)
	assert.Equal(t, 1234, grpcPort)
	assert.Equal(t, "us", region)
	assert.Equal(t, 8080, httpPort, "非法整数保持默认")
}

// TestApplyEnvDefaultsMode 只接受白名单内的运行模式
func TestApplyEnvDefaultsMode(t *testing.T) {
	cases := []struct {
		env     string
		want    types.RunMode
		applied bool
	}{
		{"slave", ExportRunModeSlave, true},
		{"control", ExportRunModeControl, true},
		{"cli", ExportRunModeStandaloneCLI, true},
		{"file", ExportRunModeStandaloneFile, true},
		{"chat", ExportRunModeChat, true},
		{"MASTER", ExportRunModeStandaloneCLI, false},
		{"", ExportRunModeStandaloneCLI, false},
	}
	for _, c := range cases {
		t.Run(c.env, func(t *testing.T) {
			useFreshMainFlags(t)
			t.Setenv("GO_STRESS_MODE", c.env)
			applyEnvDefaults()
			assert.Equal(t, c.want, mode)
			assert.Equal(t, c.applied, envModeApplied)
		})
	}
}

// TestEnvInt 未设置或非法返回 nil
func TestEnvInt(t *testing.T) {
	const key = "GO_STRESS_TEST_ENV_INT"
	t.Setenv(key, "")
	assert.Nil(t, envInt(key))
	t.Setenv(key, "x1")
	assert.Nil(t, envInt(key))
	t.Setenv(key, " 5")
	assert.Nil(t, envInt(key), "不做去空白")
	t.Setenv(key, "-3")
	require.NotNil(t, envInt(key))
	assert.Equal(t, -3, *envInt(key))
}

// TestEnvIntOr 非法回落默认值
func TestEnvIntOr(t *testing.T) {
	const key = "GO_STRESS_TEST_ENV_INT_OR"
	t.Setenv(key, "")
	assert.Equal(t, 5, envIntOr(key, 5))
	t.Setenv(key, "1.5")
	assert.Equal(t, 5, envIntOr(key, 5))
	t.Setenv(key, "0")
	assert.Equal(t, 0, envIntOr(key, 5))
}

// TestEnvBoolOr 只识别固定写法，其余回落默认值
func TestEnvBoolOr(t *testing.T) {
	const key = "GO_STRESS_TEST_ENV_BOOL"
	cases := []struct {
		v    string
		def  bool
		want bool
	}{
		{"true", false, true}, {"1", false, true}, {"yes", false, true}, {"TRUE", false, true}, {"True", false, true},
		{"false", true, false}, {"0", true, false}, {"no", true, false}, {"FALSE", true, false}, {"False", true, false},
		{"", true, true}, {"", false, false}, {"on", false, false}, {"YES", true, true}, {"tRUE", false, false},
	}
	for _, c := range cases {
		t.Setenv(key, c.v)
		assert.Equal(t, c.want, envBoolOr(key, c.def), "值 %q 默认 %v", c.v, c.def)
	}
}

// TestResolveMasterWorkerID 显式值优先，越界改用 POD_NAME 派生，都没有返回 0
func TestResolveMasterWorkerID(t *testing.T) {
	podHash := func(name string) int {
		h := fnv.New32a()
		_, _ = h.Write([]byte(name))
		return int(h.Sum32() % 32)
	}
	cases := []struct {
		name, workerID, pod string
		want                int
	}{
		{"显式下界", "0", "pod-a", 0},
		{"显式上界", "31", "pod-a", 31},
		{"越界走 POD_NAME", "32", "go-stress-master-1", podHash("go-stress-master-1")},
		{"负数走 POD_NAME", "-1", "pod-b", podHash("pod-b")},
		{"非法整数走 POD_NAME", "x", "pod-c", podHash("pod-c")},
		{"越界且无 POD_NAME", "99", "", 0},
		{"都未设置", "", "", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("GO_STRESS_WORKER_ID", c.workerID)
			t.Setenv("POD_NAME", c.pod)
			got := resolveMasterWorkerID()
			assert.Equal(t, c.want, got)
			assert.GreaterOrEqual(t, got, 0)
			assert.LessOrEqual(t, got, 31)
		})
	}
	// 同名 Pod 派生结果稳定
	t.Setenv("GO_STRESS_WORKER_ID", "")
	t.Setenv("POD_NAME", "stable")
	assert.Equal(t, resolveMasterWorkerID(), resolveMasterWorkerID())
}

// TestFlagExplicitlySet 只认显式设置过的参数，即使值与默认值相同
func TestFlagExplicitlySet(t *testing.T) {
	useFreshMainFlags(t)
	require.NoError(t, flag.CommandLine.Parse([]string{"-c", "1"}))
	assert.True(t, flagExplicitlySet("c"))
	assert.False(t, flagExplicitlySet("n"))
	assert.False(t, flagExplicitlySet("not-exist"))
}

// TestOverrides 未显式指定返回零值，显式指定返回参数值
func TestOverrides(t *testing.T) {
	useFreshMainFlags(t)
	assert.Zero(t, overrideConcurrency())
	assert.Zero(t, overrideRequests())
	assert.Empty(t, overrideStorage())
	assert.Zero(t, overrideDuration())
	assert.Zero(t, overrideTimeout())

	require.NoError(t, flag.CommandLine.Parse([]string{"-c", "1", "-n", "20", "-storage", "badger", "-duration", "1m", "-timeout", "30s"}))
	assert.EqualValues(t, 1, overrideConcurrency())
	assert.EqualValues(t, 20, overrideRequests())
	assert.Equal(t, ExportStorageModeBadger, overrideStorage())
	assert.Equal(t, time.Minute, overrideDuration())
	assert.Equal(t, 30*time.Second, overrideTimeout(), "与默认值相同也视为显式覆盖")
}

// TestEnvStrOr 空值回落默认
func TestEnvStrOr(t *testing.T) {
	const key = "GO_STRESS_TEST_ENV_STR"
	t.Setenv(key, "")
	assert.Equal(t, "d", envStrOr(key, "d"))
	t.Setenv(key, " v ")
	assert.Equal(t, " v ", envStrOr(key, "d"))
}

// TestEnvDurationOr 合法正时长生效，非法或非正回落默认
func TestEnvDurationOr(t *testing.T) {
	const key = "GO_STRESS_TEST_ENV_DURATION"
	def := 7 * 24 * time.Hour
	cases := map[string]time.Duration{
		"":    def,
		"72h": 72 * time.Hour,
		"30m": 30 * time.Minute,
		"0s":  def,
		"-1h": def,
		"3":   def,
		"abc": def,
	}
	for v, want := range cases {
		t.Setenv(key, v)
		assert.Equal(t, want, envDurationOr(key, def), "值 %q", v)
	}
}

// TestSplitList 逗号拆分、去空白、丢空项
func TestSplitList(t *testing.T) {
	cases := map[string][]string{
		"":              {},
		" , ,":          {},
		"a":             {"a"},
		" a , b ,, c ":  {"a", "b", "c"},
		"http://x:1,y":  {"http://x:1", "y"},
		"a b, c\td  ,e": {"a b", "c\td", "e"},
	}
	for in, want := range cases {
		got := splitList(in)
		assert.NotNil(t, got)
		assert.Equal(t, want, got, "输入 %q", in)
	}
}
