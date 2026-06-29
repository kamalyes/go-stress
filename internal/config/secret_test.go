/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:20:00
 * @FilePath: \go-stress\config\secret_test.go
 * @Description: 连接信息加解密测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSealAndOpenSecret(t *testing.T) {
	key := ConnectionKey()

	sealed, err := SealSecret(key, "p@ssw0rd")
	require.NoError(t, err)
	require.True(t, IsSealed(sealed))
	require.NotContains(t, sealed, "p@ssw0rd", "密文里不能出现明文")

	opened, err := OpenSecret(key, sealed)
	require.NoError(t, err)
	assert.Equal(t, "p@ssw0rd", opened)

	// 重复加密不叠加
	again, err := SealSecret(key, sealed)
	require.NoError(t, err)
	assert.Equal(t, sealed, again)

	// 明文原样返回：同一个字段可能本来就没加密
	plain, err := OpenSecret(key, "plain-value")
	require.NoError(t, err)
	assert.Equal(t, "plain-value", plain)

	// 换口令必须解不开
	otherKey := ConnectionKeyFrom("another-secret")
	_, err = OpenSecret(otherKey, sealed)
	require.Error(t, err)
	assert.Contains(t, err.Error(), EnvConnectionKey)
}

func TestSealConnFields(t *testing.T) {
	key := ConnectionKey()

	t.Run("密码与DSN都加密", func(t *testing.T) {
		conn := ConnConfig{
			Type:     "redis",
			Addr:     "127.0.0.1:6379",
			Password: "redis-secret",
			DSN:      "root:pwd@tcp(127.0.0.1:3306)/shop",
		}
		require.NoError(t, SealConnFields(&conn, key))
		assert.True(t, IsSealed(conn.Password))
		assert.True(t, IsSealed(conn.DSN))
		assert.Equal(t, "127.0.0.1:6379", conn.Addr, "地址不是秘密，保持可读")

		require.NoError(t, OpenConnFields(&conn, key))
		assert.Equal(t, "redis-secret", conn.Password)
		assert.Equal(t, "root:pwd@tcp(127.0.0.1:3306)/shop", conn.DSN)
	})

	t.Run("环境变量占位符不加密", func(t *testing.T) {
		conn := ConnConfig{Type: "redis", Addr: "127.0.0.1:6379", Password: "${REDIS_PASSWORD}"}
		require.NoError(t, SealConnFields(&conn, key))
		assert.Equal(t, "${REDIS_PASSWORD}", conn.Password, "占位符本身不含秘密，留给目标机器注入")
	})
}

func TestSealConfigConnections(t *testing.T) {
	key := ConnectionKey()
	cfg := DefaultConfig()
	cfg.Connections = map[string]ConnConfig{
		"cache": {Type: "redis", Addr: "127.0.0.1:6379", Password: "pw"},
		"db":    {Type: "sql", DSN: "root:pwd@tcp(127.0.0.1:3306)/shop"},
	}
	require.True(t, !HasSealedConnections(cfg))

	require.NoError(t, SealConfigConnections(cfg, key))
	assert.True(t, HasSealedConnections(cfg))

	require.NoError(t, OpenConfigConnections(cfg, key))
	assert.False(t, HasSealedConnections(cfg))
	assert.Equal(t, "pw", cfg.Connections["cache"].Password)
}

// TestLoaderDecryptsSealedConnections 任务配置带到单机跑时，Loader 要先解密
func TestLoaderDecryptsSealedConnections(t *testing.T) {
	sealed, err := SealSecret(ConnectionKey(), "pw")
	require.NoError(t, err)

	template := `
protocol: http
url: http://localhost:3000
concurrency: 1
requests: 1
connections:
  cache:
    type: redis
    addr: 127.0.0.1:6379
    password: "%s"
`

	t.Run("密钥一致时可解密", func(t *testing.T) {
		cfg, err := NewLoader().LoadFromBytes([]byte(fmt.Sprintf(template, sealed)), "yaml")
		require.NoError(t, err)
		assert.Equal(t, "pw", cfg.Connections["cache"].Password)
	})

	t.Run("密钥不一致时报错并指明环境变量", func(t *testing.T) {
		t.Setenv(EnvConnectionKey, "another-secret")
		_, err := NewLoader().LoadFromBytes([]byte(fmt.Sprintf(template, sealed)), "yaml")
		require.Error(t, err)
		assert.Contains(t, err.Error(), EnvConnectionKey)
	})
}
