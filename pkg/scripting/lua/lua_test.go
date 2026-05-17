/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\lua\lua_test.go
 * @Description: Lua 脚本引擎测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package lua

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/scripting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestSession(t *testing.T, statics map[string]string) scripting.Session {
	t.Helper()
	s := Engine{}.NewSession(scripting.SessionOptions{
		Logger:  logger.NewEmptyLogger(),
		Statics: statics,
	})
	t.Cleanup(s.Close)
	return s
}

func mustCompile(t *testing.T, source string) scripting.Program {
	t.Helper()
	program, err := Engine{}.Compile("test", source)
	require.NoError(t, err)
	return program
}

// TestRequestHookRewritesRequest 请求钩子能改写请求并把结果写回变量表
func TestRequestHookRewritesRequest(t *testing.T) {
	program := mustCompile(t, `
local ts = tostring(timestamp())
req.method = "POST"
req.headers["X-Timestamp"] = ts
req.headers["X-Sign"] = hmacSHA256(vars.secret, ts .. req.body)
req.body = req.body .. "&ts=" .. ts
vars.ts = ts
`)

	vars := map[string]string{"secret": "s3cr3t"}
	req := &scripting.Request{Method: "GET", URL: "http://example.com/a", Body: "a=1"}

	require.NoError(t, newTestSession(t, nil).Run(context.Background(), program, time.Second, vars, req, nil))

	assert.Equal(t, "POST", req.Method)
	assert.Contains(t, req.Body, "&ts=")
	assert.Equal(t, vars["ts"], req.Headers["X-Timestamp"])

	want := hmac.New(sha256.New, []byte("s3cr3t"))
	want.Write([]byte(vars["ts"] + "a=1"))
	assert.Equal(t, hex.EncodeToString(want.Sum(nil)), req.Headers["X-Sign"],
		"签名必须基于变量替换后的真实请求体计算")
}

// TestVarsCanBeDeleted 脚本里把变量置 nil 等价于删除
func TestVarsCanBeDeleted(t *testing.T) {
	program := mustCompile(t, `vars.drop = nil; vars.keep = "v2"`)

	vars := map[string]string{"drop": "x", "keep": "v1"}
	require.NoError(t, newTestSession(t, nil).Run(context.Background(), program, time.Second,
		vars, &scripting.Request{}, &scripting.Response{StatusCode: 200}))

	_, exists := vars["drop"]
	assert.False(t, exists)
	assert.Equal(t, "v2", vars["keep"])
}

// TestResponseHookReadsResponse 响应钩子能读到状态码与响应体
func TestResponseHookReadsResponse(t *testing.T) {
	program := mustCompile(t, `
vars.code = tostring(resp.status)
vars.name = jsonPath(resp.body, "$.data.name")
vars.missing = jsonPath(resp.body, "$.nope") or "none"
`)

	vars := map[string]string{}
	resp := &scripting.Response{StatusCode: 201, Body: `{"data":{"name":"alice"}}`}
	require.NoError(t, newTestSession(t, nil).Run(context.Background(), program, time.Second,
		vars, &scripting.Request{}, resp))

	assert.Equal(t, "201", vars["code"])
	assert.Equal(t, "alice", vars["name"])
	assert.Equal(t, "none", vars["missing"])
}

// TestStaticVarsSeededIntoVars 配置里的静态变量在 vars 里直接可读
func TestStaticVarsSeededIntoVars(t *testing.T) {
	program := mustCompile(t, `
req.headers["X-Sign"] = hmacSHA256(vars.secret, req.body)
vars.request_count = "1"
`)

	vars := map[string]string{}
	req := &scripting.Request{Method: "POST", URL: "http://example.com/a", Body: "a=1"}
	require.NoError(t, newTestSession(t, map[string]string{"secret": "k"}).
		Run(context.Background(), program, time.Second, vars, req, nil))
	assert.NotEmpty(t, req.Headers["X-Sign"])
	assert.Equal(t, "1", vars["request_count"])

	// 未改动的静态变量不写进变量表：避免每请求复制一份配置
	_, exists := vars["secret"]
	assert.False(t, exists)
}

// TestLuaErrorFailsHook 脚本内 error() 必须变成 Go 错误，请求据此记失败
func TestLuaErrorFailsHook(t *testing.T) {
	program := mustCompile(t, `error("boom")`)

	err := newTestSession(t, nil).Run(context.Background(), program, time.Second,
		map[string]string{}, &scripting.Request{}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "boom")
}

// TestTimeoutInterruptsScript 死循环脚本必须被超时打断
func TestTimeoutInterruptsScript(t *testing.T) {
	program := mustCompile(t, `while true do end`)

	start := time.Now()
	err := newTestSession(t, nil).Run(context.Background(), program, 50*time.Millisecond,
		map[string]string{}, &scripting.Request{}, nil)
	require.Error(t, err)
	assert.Less(t, time.Since(start), 5*time.Second, "超时必须真的中断 VM")
}

// TestSandboxBlocksDangerousLibs os/io/加载代码的入口一律不可用
func TestSandboxBlocksDangerousLibs(t *testing.T) {
	session := newTestSession(t, nil)

	for name, script := range map[string]string{
		"os":       `os.time()`,
		"io":       `io.open("/etc/passwd")`,
		"dofile":   `dofile("/tmp/x.lua")`,
		"require":  `require("os")`,
		"loadfile": `loadfile("/tmp/x.lua")`,
	} {
		program := mustCompile(t, script)
		err := session.Run(context.Background(), program, time.Second, map[string]string{}, &scripting.Request{}, nil)
		assert.Error(t, err, "%s 必须被沙箱拦住", name)
	}
}

// TestTemplateFunctionsAligned 模板里的函数在 Lua 里同名可用
func TestTemplateFunctionsAligned(t *testing.T) {
	program := mustCompile(t, `
local n = randomInt(1, 10)
vars.in_range = tostring(n >= 1 and n <= 10)
vars.name = randomString(8)
vars.upper = upper("abc")
vars.path = join(split("a,b,c", ","), "-")
vars.fmt = dateFormat(now(), "2006-01-02")
vars.choice = ternary(true, "yes", "no")
vars.b64 = base64Decode(base64("hello"))
`)

	vars := map[string]string{}
	session := Engine{}.NewSession(scripting.SessionOptions{Logger: logger.NewEmptyLogger()})
	t.Cleanup(session.Close)

	require.NoError(t, session.Run(context.Background(), program, time.Second, vars, &scripting.Request{}, nil))
	assert.Equal(t, "true", vars["in_range"])
	assert.Len(t, vars["name"], 8)
	assert.Equal(t, "ABC", vars["upper"])
	assert.Equal(t, "a-b-c", vars["path"])
	assert.Regexp(t, `^\d{4}-\d{2}-\d{2}$`, vars["fmt"])
	assert.Equal(t, "yes", vars["choice"])
	assert.Equal(t, "hello", vars["b64"])
}
