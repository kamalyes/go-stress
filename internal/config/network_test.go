/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-26 00:00:00
 * @FilePath: \go-stress\internal\config\network_test.go
 * @Description: http.network 校验与档位展开测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestApplyNetworkProfile 档位只填留空的项，手填的值优先
func TestApplyNetworkProfile(t *testing.T) {
	cfg := &Config{HTTP: &HTTPConfig{Network: &NetworkConfig{Profile: " 3G ", UploadKbps: 500}}}
	require.NoError(t, cfg.ApplyNetwork())
	n := cfg.HTTP.Network
	assert.Equal(t, "3g", n.Profile)
	assert.Equal(t, 1600, n.DownloadKbps)
	assert.Equal(t, 500, n.UploadKbps)
	assert.Equal(t, 300*time.Millisecond, n.Latency)

	info := cfg.NetworkInfo()
	require.NotNil(t, info)
	assert.Equal(t, 300.0, info.LatencyMs)
}

// TestApplyNetworkRejects 非法档位、负数和非法 IP 都要报错
func TestApplyNetworkRejects(t *testing.T) {
	for _, n := range []*NetworkConfig{
		{Profile: "5g"},
		{DownloadKbps: -1},
		{Latency: -time.Second},
		{SourceIPs: []string{"10.0.0.300"}},
	} {
		cfg := &Config{HTTP: &HTTPConfig{Network: n}}
		assert.Error(t, cfg.ApplyNetwork(), "%+v", n)
	}
}

// TestNetworkInfoEmpty 没配或只有空 IP 时报告不出现网络环境
func TestNetworkInfoEmpty(t *testing.T) {
	assert.Nil(t, (&Config{}).NetworkInfo())
	cfg := &Config{HTTP: &HTTPConfig{Network: &NetworkConfig{SourceIPs: []string{" ", ""}}}}
	require.NoError(t, cfg.ApplyNetwork())
	assert.Nil(t, cfg.NetworkInfo())

	cfg = &Config{HTTP: &HTTPConfig{Network: &NetworkConfig{SourceIPs: []string{"127.0.0.1", "::1"}}}}
	require.NoError(t, cfg.ApplyNetwork())
	assert.Equal(t, 2, cfg.NetworkInfo().SourceIPs)
}
