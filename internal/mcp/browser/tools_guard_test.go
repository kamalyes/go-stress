/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 20:40:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 20:40:00
 * @FilePath: \go-stress\internal\mcp\browser\tools_guard_test.go
 * @Description: 测试 tools_guard.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBrowserAddressAllowed(t *testing.T) {
	runtime, _ := testRuntime(t, true)
	runtime.cfg = Config{AllowHosts: []string{"example.com"}}
	runtime.grants = map[string]bool{}

	for _, raw := range []string{
		"https://example.com/a?b=1",
		"http://127.0.0.1:19070/healthz",
	} {
		parsed, err := browserParseAddress(raw)
		require.NoError(t, err, "raw=%s", raw)
		assert.True(t, runtime.browserHostAllowed(parsed.Host), "raw=%s", raw)
	}

	for _, raw := range []string{
		"https://evil.com",
		"http://10.0.0.8:8080",
	} {
		parsed, err := browserParseAddress(raw)
		require.NoError(t, err, "raw=%s", raw)
		assert.False(t, runtime.browserHostAllowed(parsed.Host), "raw=%s", raw)
	}

	for _, raw := range []string{
		"file:///etc/passwd",
		"javascript:alert(1)",
		"chrome://settings",
		"",
	} {
		_, err := browserParseAddress(raw)
		assert.Error(t, err, "raw=%s", raw)
	}
}
