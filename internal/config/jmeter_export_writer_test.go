/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-03-12 21:12:08
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-03-12 21:38:55
 * @FilePath: \go-stress\internal\config\jmeter_export_writer_test.go
 * @Description: 测试 jmeter_export_writer.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRoundTripSamplerURL 地址的四个字段拆开再拼回必须是同一个 URL
func TestRoundTripSamplerURL(t *testing.T) {
	cases := []struct {
		raw  string
		want string // 导入侧刻意不把默认端口写进 URL，这里给出归一后的期望
	}{
		{"https://api.example.com:8443/v1/login?from=jmx", "https://api.example.com:8443/v1/login?from=jmx"},
		{"http://127.0.0.1:3210/v1/items", "http://127.0.0.1:3210/v1/items"},
		{"https://api.example.com/v1/plain", "https://api.example.com/v1/plain"},
		{"http://api.example.com/", "http://api.example.com/"},
		// 默认端口被省略，地址语义不变
		{"http://api.example.com:80/default-port", "http://api.example.com/default-port"},
		{"https://api.example.com:443/default-port", "https://api.example.com/default-port"},
		// 多级路径与带编码的查询串
		{"https://api.example.com/a/b/c?q=1&r=2", "https://api.example.com/a/b/c?q=1&r=2"},
	}
	for _, tc := range cases {
		cfg := baseCfg()
		cfg.CSVData = nil
		cfg.APIs = []APIConfig{{Name: "x", URL: tc.raw, Method: "GET"}}

		back, _, _ := roundTrip(t, cfg)
		require.Len(t, back.APIs, 1, "原始地址 %s", tc.raw)
		assert.Equal(t, tc.want, back.APIs[0].URL, "原始地址 %s", tc.raw)
		assert.Equal(t, "GET", back.APIs[0].Method)
	}
}
