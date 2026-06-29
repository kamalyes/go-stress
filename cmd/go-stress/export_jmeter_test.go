/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\cmd\go-stress\export_jmeter_test.go
 * @Description: 测试 export_jmeter.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// 仓库内的 JMeter 夹具
const (
	jmxFixtureSimple = "../../internal/testutil/testserver/fixtures/simple.jmx"
	jmxFixtureLossy  = "../../internal/testutil/testserver/fixtures/lossy.jmx"
)

// writeExportFixture 在临时目录写入文件并返回路径
func writeExportFixture(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

// TestDumpJMeterPlan .jmx 转换为带头注释的 YAML，且可重新解析
func TestDumpJMeterPlan(t *testing.T) {
	useFreshMainFlags(t)
	jmxFile = jmxFixtureSimple
	jmxDump = filepath.Join(t.TempDir(), "out.yaml")

	out := captureMainStdout(t, func() { require.NoError(t, dumpJMeterPlan()) })
	assert.Contains(t, out, "已导出 go-stress 配置")

	data, err := os.ReadFile(jmxDump)
	require.NoError(t, err)
	text := string(data)
	assert.True(t, strings.HasPrefix(text, "# 由 go-stress 从 JMeter 脚本转换而来: "+jmxFixtureSimple+"\n"))
	var cfg config.Config
	require.NoError(t, yaml.Unmarshal(data, &cfg))
	assert.EqualValues(t, 50, cfg.Concurrency, "线程数映射为并发")
}

// TestDumpJMeterPlanErrors 未指定源、源不存在、有损未放行、目标不可写
func TestDumpJMeterPlanErrors(t *testing.T) {
	useFreshMainFlags(t)
	err := dumpJMeterPlan()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "-jmx-dump 需要同时用 -jmx 指定源脚本")

	jmxFile = filepath.Join(t.TempDir(), "missing.jmx")
	jmxDump = filepath.Join(t.TempDir(), "out.yaml")
	captureMainStdout(t, func() { assert.Error(t, dumpJMeterPlan()) })
	assert.NoFileExists(t, jmxDump)

	jmxFile = jmxFixtureLossy
	captureMainStdout(t, func() { assert.Error(t, dumpJMeterPlan(), "有损脚本默认拒绝") })
	assert.NoFileExists(t, jmxDump)

	jmxFile = jmxFixtureSimple
	jmxDump = filepath.Join(t.TempDir(), "no", "such", "out.yaml")
	captureMainStdout(t, func() {
		err := dumpJMeterPlan()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "写入 "+jmxDump+" 失败")
	})
}

// TestExportJMeterPlan 由命令行参数导出 .jmx
func TestExportJMeterPlan(t *testing.T) {
	useFreshMainFlags(t)
	url = "http://127.0.0.1:1/api"
	method = "POST"
	jmxExport = filepath.Join(t.TempDir(), "plan.jmx")

	out := captureMainStdout(t, func() { require.NoError(t, exportJMeterPlan()) })
	assert.Contains(t, out, "已导出 JMeter 脚本")
	data, err := os.ReadFile(jmxExport)
	require.NoError(t, err)
	assert.Contains(t, string(data), "jmeterTestPlan")
	assert.Contains(t, string(data), "/api")
}

// TestExportJMeterPlanFatal 有致命丢失时需 -jmx-allow-lossy 才导出
func TestExportJMeterPlanFatal(t *testing.T) {
	useFreshMainFlags(t)
	protocol = "websocket"
	url = "ws://127.0.0.1:1/ws"
	jmxExport = filepath.Join(t.TempDir(), "plan.jmx")

	captureMainStdout(t, func() {
		err := exportJMeterPlan()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "-jmx-allow-lossy")
	})
	assert.NoFileExists(t, jmxExport)

	jmxLossy = true
	captureMainStdout(t, func() { require.NoError(t, exportJMeterPlan()) })
	assert.FileExists(t, jmxExport)
}

// TestExportJMeterPlanErrors 无配置来源与目标不可写
func TestExportJMeterPlanErrors(t *testing.T) {
	useFreshMainFlags(t)
	err := exportJMeterPlan()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "-jmx-export 需要配置来源")

	url = "http://127.0.0.1:1/"
	jmxExport = filepath.Join(t.TempDir(), "no", "plan.jmx")
	captureMainStdout(t, func() {
		err := exportJMeterPlan()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "写入 "+jmxExport+" 失败")
	})
}

// TestResolveExportConfig 来源优先级 jmx > config > curl > har > 命令行
func TestResolveExportConfig(t *testing.T) {
	cfgPath := writeExportFixture(t, "c.yaml", "protocol: http\nurl: http://127.0.0.1:1/from-config\nmethod: PUT\nconcurrency: 2\nrequests: 3\n")
	curlPath := writeExportFixture(t, "c.txt", "curl -X DELETE 'http://127.0.0.1:1/from-curl'")
	harPath := writeExportFixture(t, "c.har", `{"log":{"version":"1.2","entries":[{"request":{"method":"GET","url":"http://127.0.0.1:1/from-har","headers":[]},"response":{"status":200}}]}}`)

	t.Run("jmx 优先", func(t *testing.T) {
		useFreshMainFlags(t)
		jmxFile, configFile, url = jmxFixtureSimple, cfgPath, "http://ignored"
		var cfg *config.Config
		captureMainStdout(t, func() {
			var err error
			cfg, err = resolveExportConfig()
			require.NoError(t, err)
		})
		assert.EqualValues(t, 50, cfg.Concurrency)
	})
	t.Run("config 次之", func(t *testing.T) {
		useFreshMainFlags(t)
		configFile, curlFile = cfgPath, curlPath
		cfg, err := resolveExportConfig()
		require.NoError(t, err)
		assert.Equal(t, "http://127.0.0.1:1/from-config", cfg.URL)
		assert.Equal(t, "PUT", cfg.Method)
	})
	t.Run("curl", func(t *testing.T) {
		useFreshMainFlags(t)
		curlFile, harFile = curlPath, harPath
		cfg, err := resolveExportConfig()
		require.NoError(t, err)
		assert.Equal(t, "http://127.0.0.1:1/from-curl", cfg.URL)
		assert.Equal(t, "DELETE", cfg.Method)
	})
	t.Run("har", func(t *testing.T) {
		useFreshMainFlags(t)
		harFile = harPath
		cfg, err := resolveExportConfig()
		require.NoError(t, err)
		assert.Contains(t, cfg.URL+fmtAPIs(cfg), "from-har")
	})
	t.Run("命令行", func(t *testing.T) {
		useFreshMainFlags(t)
		url = "http://127.0.0.1:1/flags"
		cfg, err := resolveExportConfig()
		require.NoError(t, err)
		assert.Equal(t, "http://127.0.0.1:1/flags", cfg.URL)
		assert.Equal(t, "GET", cfg.Method)
	})
	t.Run("文件不存在", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing")
		for _, c := range []struct {
			set  func()
			want string
		}{
			{func() { curlFile = missing }, "读取 curl 文件失败"},
			{func() { harFile = missing }, "读取 HAR 文件失败"},
		} {
			useFreshMainFlags(t)
			c.set()
			_, err := resolveExportConfig()
			require.Error(t, err)
			assert.Contains(t, err.Error(), c.want)
		}
		useFreshMainFlags(t)
		configFile = missing
		_, err := resolveExportConfig()
		assert.Error(t, err)
	})
}

// fmtAPIs 拼出多步骤配置里的全部 URL，便于断言
func fmtAPIs(cfg *config.Config) string {
	var b strings.Builder
	for _, api := range cfg.APIs {
		b.WriteString(api.URL)
		b.WriteString(" ")
	}
	return b.String()
}
