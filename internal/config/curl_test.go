/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 12:52:19
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2025-12-31 15:58:30
 * @FilePath: \go-stress\config\curl_test.go
 * @Description:
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package config

import (
	"os"
	"testing"

	"github.com/kamalyes/go-stress/pkg/logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewCurlParser(t *testing.T) {
	curlCmd := `curl 'http://localhost:8081/v1/messages/send' \
  -H 'Accept: application/json' \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer token123' \
  --data-raw '{"content":"test-message","priority":1}' \
  --insecure`

	cfg, err := NewCurlParser(curlCmd, logger.New())
	assert.NoError(t, err, "解析curl命令失败")

	// 验证URL
	assert.Equal(t, "http://localhost:8081/v1/messages/send", cfg.URL, "URL解析错误")

	// 验证方法
	assert.Equal(t, "POST", cfg.Method, "方法解析错误")

	// 验证协议
	assert.Equal(t, "http", cfg.Protocol.String(), "协议解析错误")

	// 验证请求头
	assert.NotEmpty(t, cfg.Headers, "请求头解析失败")
	assert.Equal(t, "application/json", cfg.Headers["Content-Type"], "Content-Type解析错误")
	assert.Equal(t, "Bearer token123", cfg.Headers["Authorization"], "Authorization解析错误")

	// 验证请求体
	assert.NotEmpty(t, cfg.Body, "请求体解析失败")

	t.Logf("解析成功！")
	t.Logf("URL: %s", cfg.URL)
	t.Logf("方法: %s", cfg.Method)
	t.Logf("请求头数量: %d", len(cfg.Headers))
	t.Logf("请求体: %s", cfg.Body)
}

func TestParseCurlFile(t *testing.T) {
	// 测试解析curl文件
	data, err := os.ReadFile(fixturePath("examples", "example.curl.txt"))
	assert.NoError(t, err, "读取curl文件失败")

	cfg, err := NewCurlParser(string(data), logger.New())
	assert.NoError(t, err, "解析curl文件失败")
	assert.NotEmpty(t, cfg.URL, "URL解析失败")
	assert.NotEmpty(t, cfg.Method, "方法解析失败")

	t.Logf("文件解析成功！")
	t.Logf("URL: %s", cfg.URL)
	t.Logf("方法: %s", cfg.Method)
	t.Logf("请求头数量: %d", len(cfg.Headers))
}

func TestParseCurlWithDoubleQuotes(t *testing.T) {
	curlCmd := `curl "http://example.com/api" -H "Content-Type: application/json" -X POST --data "{\"key\":\"value\"}"`

	cfg, err := NewCurlParser(curlCmd, logger.New())
	assert.NoError(t, err, "解析curl命令失败")
	assert.Equal(t, "http://example.com/api", cfg.URL, "URL解析错误")
	assert.Equal(t, "POST", cfg.Method, "方法解析错误")

	t.Logf("双引号格式解析成功！")
}

func TestParseCurlGET(t *testing.T) {
	curlCmd := `curl 'https://api.example.com/users/123' -H 'Accept: application/json'`

	cfg, err := NewCurlParser(curlCmd, logger.New())
	assert.NoError(t, err, "解析curl命令失败")
	assert.Equal(t, "GET", cfg.Method, "GET方法解析错误")
	assert.Empty(t, cfg.Body, "GET请求不应该有body")

	t.Logf("GET请求解析成功！")
}

// TestParseCurlUnixStyle 测试 Unix/Bash 风格的 curl（使用 \ 续行符和单引号）
func TestParseCurlUnixStyle(t *testing.T) {
	curlCmd := `curl 'http://localhost:8081/v1/messages/send' \
  -H 'Accept: application/json' \
  -H 'Accept-Language: zh-CN,zh;q=0.9' \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer eyJhbGciOiJSUzI1NiIsImtpZCI6ImFjY2Vzc19jb250cm9sIiwidHlwIjoiSldUIn0' \
  -H 'X-Nonce: hm089tg6v3inewqv1klurr' \
  -H 'X-Session-ID: 08884d6d8d9fffa5456a359f67b48843' \
  -H 'X-Signature: L/CzPEa4a9BV8Sme9Jj8qVpYXb7496xiWeRFTnhfkqk=' \
  -H 'X-Timestamp: 1767160549' \
  --data-raw '{"session_id":"08884d6d8d9fffa5456a359f67b48843","sender_id":"1991706697093091328","content":"👤 测试内容","priority":2}' \
  --insecure`

	cfg, err := NewCurlParser(curlCmd, logger.New())
	assert.NoError(t, err, "解析Unix风格curl命令失败")

	// 验证URL
	assert.Equal(t, "http://localhost:8081/v1/messages/send", cfg.URL, "URL解析错误")

	// 验证方法
	assert.Equal(t, "POST", cfg.Method, "方法解析错误")

	// 验证请求头
	assert.Equal(t, "application/json", cfg.Headers["Content-Type"], "Content-Type解析错误")
	assert.Equal(t, "08884d6d8d9fffa5456a359f67b48843", cfg.Headers["X-Session-ID"], "X-Session-ID解析错误")

	// 验证Body包含emoji
	assert.NotEmpty(t, cfg.Body, "Body解析失败")
	assert.Contains(t, cfg.Body, "👤", "Body中应该包含emoji字符")

	t.Logf("Unix风格curl解析成功！")
	t.Logf("Body: %s", cfg.Body)
}

// TestParseCurlWindowsStyle 测试 Windows cmd 风格的 curl（使用 ^ 转义符）
func TestParseCurlWindowsStyle(t *testing.T) {
	curlCmd := `curl ^"http://localhost:8081/v1/messages/send^" ^
  -H ^"Accept: application/json^" ^
  -H ^"Content-Type: application/json^" ^
  -H ^"Authorization: Bearer token123^" ^
  -H ^"X-Session-ID: 08884d6d8d9fffa5456a359f67b48843^" ^
  --data-raw ^"^{^\^"session_id^\^":^\^"08884d6d8d9fffa5456a359f67b48843^\^",^\^"sender_id^\^":^\^"1991706697093091328^\^",^\^"content^\^":^\^"测试内容^\^",^\^"priority^\^":2^}^" ^
  --insecure`

	cfg, err := NewCurlParser(curlCmd, logger.New())
	assert.NoError(t, err, "解析Windows风格curl命令失败")

	// 验证URL
	assert.Equal(t, "http://localhost:8081/v1/messages/send", cfg.URL, "URL解析错误")

	// 验证方法
	assert.Equal(t, "POST", cfg.Method, "方法解析错误")

	// 验证请求头
	assert.Equal(t, "application/json", cfg.Headers["Content-Type"], "Content-Type解析错误")
	assert.Equal(t, "Bearer token123", cfg.Headers["Authorization"], "Authorization解析错误")

	// 验证Body
	assert.NotEmpty(t, cfg.Body, "Body解析失败")
	assert.Contains(t, cfg.Body, "session_id", "Body应该包含session_id字段")

	t.Logf("Windows风格curl解析成功！")
	t.Logf("Body: %s", cfg.Body)
}

// TestCurlURLDetectionVariants 各种常见写法的 URL 都能识别出来
//
// 此前只认「URL 紧跟 curl」与 --url 两种写法，手写命令里 URL 排在 flag 之后
// （curl -X POST 'http://...' -H ...）会直接报「未找到URL」
func TestCurlURLDetectionVariants(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		want string
	}{
		{
			name: "URL 紧跟 curl",
			cmd:  `curl 'https://api.example.com/users?page=1' -H 'Accept: application/json'`,
			want: "https://api.example.com/users?page=1",
		},
		{
			name: "flag 在前（POST）",
			cmd:  `curl -X POST 'http://127.0.0.1:3000/api/login' -H 'Content-Type: application/json' -d '{"a":1}'`,
			want: "http://127.0.0.1:3000/api/login",
		},
		{
			name: "--url 写法",
			cmd:  `curl --url 'http://127.0.0.1:3000/api/health' -H 'X-A: 1'`,
			want: "http://127.0.0.1:3000/api/health",
		},
		{
			name: "webSocket 地址",
			cmd:  `curl -X GET 'ws://127.0.0.1:3000/ws/echo'`,
			want: "ws://127.0.0.1:3000/ws/echo",
		},
		{
			name: "Referer 里的地址不得被当成目标",
			cmd:  `curl -H 'Referer: https://other.example.com/page' 'http://target.example.com/api'`,
			want: "http://target.example.com/api",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, err := NewCurlParser(c.cmd, logger.New())
			if !assert.NoError(t, err) {
				return
			}
			assert.Equal(t, c.want, cfg.URL)
		})
	}
}

// TestCurlTLSOptions 证书参数转成 http.tls，其余 HTTP 设置保持默认（长连接不被关掉）
func TestCurlTLSOptions(t *testing.T) {
	cfg, err := NewCurlParser(`curl -k --cacert /etc/ca.pem --cert=/etc/client.pem --key /etc/client.key https://api.example.com/v1/ping`, logger.New())
	require.NoError(t, err)
	require.NotNil(t, cfg.HTTP)
	require.NotNil(t, cfg.HTTP.TLS)
	assert.Equal(t, TLSConfig{InsecureSkipVerify: true, CAFile: "/etc/ca.pem", CertFile: "/etc/client.pem", KeyFile: "/etc/client.key"}, *cfg.HTTP.TLS)
	assert.True(t, cfg.HTTP.KeepAlive)
	assert.Equal(t, "https://api.example.com/v1/ping", cfg.URL)

	plain, err := NewCurlParser(`curl https://api.example.com/v1/ping`, logger.New())
	require.NoError(t, err)
	assert.True(t, plain.HTTP == nil || plain.HTTP.TLS == nil, "没有证书参数时不生成 http.tls")
}
