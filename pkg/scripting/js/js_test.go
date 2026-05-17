/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\js\js_test.go
 * @Description: JS 脚本引擎测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package js

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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
var ts = String(timestamp());
req.method = "POST";
req.url = req.url + "?ts=" + ts;
req.headers["X-Timestamp"] = ts;
req.headers["X-Sign"] = hmacSHA256(vars.secret, ts + req.body);
req.body = req.body + "&ts=" + ts;
vars.ts = ts;
`)

	vars := map[string]string{"secret": "s3cr3t"}
	// Headers 为 nil：脚本直接写 req.headers 必须能自然生效
	req := &scripting.Request{Method: "GET", URL: "http://example.com/a", Body: "a=1"}

	require.NoError(t, newTestSession(t, nil).Run(context.Background(), program, time.Second, vars, req, nil))

	assert.Equal(t, "POST", req.Method)
	assert.Contains(t, req.Body, "&ts=")
	assert.Contains(t, req.URL, "?ts=")
	assert.Equal(t, vars["ts"], req.Headers["X-Timestamp"])

	want := hmac.New(sha256.New, []byte("s3cr3t"))
	want.Write([]byte(vars["ts"] + "a=1"))
	assert.Equal(t, hex.EncodeToString(want.Sum(nil)), req.Headers["X-Sign"],
		"签名必须基于变量替换后的真实请求体计算")
}

// TestVarsCanBeDeleted 脚本里 delete 与置 undefined/null 等价于删除
func TestVarsCanBeDeleted(t *testing.T) {
	program := mustCompile(t, `delete vars.drop; vars.undef = undefined; vars.nul = null; vars.keep = "v2";`)

	vars := map[string]string{"drop": "x", "undef": "x", "nul": "x", "keep": "v1"}
	require.NoError(t, newTestSession(t, nil).Run(context.Background(), program, time.Second,
		vars, &scripting.Request{}, &scripting.Response{StatusCode: 200}))

	for _, key := range []string{"drop", "undef", "nul"} {
		_, exists := vars[key]
		assert.False(t, exists, "%s 必须被删除", key)
	}
	assert.Equal(t, "v2", vars["keep"])
}

// TestResponseHookReadsResponse 响应钩子能读到状态码、响应体与 JSON 路径
func TestResponseHookReadsResponse(t *testing.T) {
	program := mustCompile(t, `
vars.code = resp.status;
vars.name = jsonPath(resp.body, "$.data.name");
vars.first = jsonPath(resp.body, "$").data.tags[0];
vars.missing = jsonPath(resp.body, "$.nope");
`)

	vars := map[string]string{}
	resp := &scripting.Response{StatusCode: 201, Body: `{"data":{"name":"alice","tags":["t1","t2"]}}`}
	require.NoError(t, newTestSession(t, nil).Run(context.Background(), program, time.Second,
		vars, &scripting.Request{}, resp))

	assert.Equal(t, "201", vars["code"])
	assert.Equal(t, "alice", vars["name"])
	assert.Equal(t, "t1", vars["first"], "jsonPath 返回的对象/数组必须是 JS 原生值")
	_, exists := vars["missing"]
	assert.False(t, exists, "jsonPath 取不到时返回 null，写回时按删除处理")
}

// TestStaticVarsSeededIntoVars 配置里的静态变量在 vars 里直接可读
func TestStaticVarsSeededIntoVars(t *testing.T) {
	program := mustCompile(t, `
req.headers["X-Sign"] = hmacSHA256(vars.secret, req.body);
vars.request_count = "1";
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

// TestJSErrorFailsHook 脚本内 throw 必须变成 Go 错误，请求据此记失败
func TestJSErrorFailsHook(t *testing.T) {
	program := mustCompile(t, `throw new Error("boom")`)

	err := newTestSession(t, nil).Run(context.Background(), program, time.Second,
		map[string]string{}, &scripting.Request{}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "boom")
	assert.Contains(t, err.Error(), "test", "错误里要带脚本作用域名")
}

// TestTimeoutInterruptsScript 死循环脚本必须被超时打断
func TestTimeoutInterruptsScript(t *testing.T) {
	program := mustCompile(t, `while (true) {}`)

	start := time.Now()
	err := newTestSession(t, nil).Run(context.Background(), program, 50*time.Millisecond,
		map[string]string{}, &scripting.Request{}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "超时")
	assert.Less(t, time.Since(start), 5*time.Second, "超时必须真的中断 VM")
}

// TestRequireIsUnavailable 沙箱里没有 require，脚本必须自然报错
func TestRequireIsUnavailable(t *testing.T) {
	program := mustCompile(t, `require("fs")`)

	err := newTestSession(t, nil).Run(context.Background(), program, time.Second,
		map[string]string{}, &scripting.Request{}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "require")
}

// TestHookCanRunRepeatedly 同一个编译产物在同一运行态上可重复执行
func TestHookCanRunRepeatedly(t *testing.T) {
	program := mustCompile(t, `vars.count = (vars.count || 0) + 1;`)

	session := newTestSession(t, nil)
	for i := 1; i <= 2; i++ {
		vars := map[string]string{}
		require.NoError(t, session.Run(context.Background(), program, time.Second,
			vars, &scripting.Request{}, nil))
		assert.Equal(t, "1", vars["count"], "每次执行都从传入的变量表重建 vars")
	}
}

// TestSameProgramRunsRepeatedly 同一份脚本在同一 Worker 上必须能反复执行
//
// 顶层 let/const 若直接跑在 Runtime 全局词法环境里，第二次会报 already declared；
// Compile 阶段的 IIFE 包装就是为此
func TestSameProgramRunsRepeatedly(t *testing.T) {
	program := mustCompile(t, `
const ts = String(timestamp());
let seq = Number(vars.seq || "0") + 1;
vars.seq = String(seq);
vars.last = ts;
`)

	session := newTestSession(t, nil)
	vars := map[string]string{}
	for i := 1; i <= 3; i++ {
		require.NoError(t, session.Run(context.Background(), program, time.Second,
			vars, &scripting.Request{}, nil))
		assert.Equal(t, fmt.Sprint(i), vars["seq"])
	}
}

// TestTemplateFunctionsAligned 模板里的函数在 JS 里同名可用
func TestTemplateFunctionsAligned(t *testing.T) {
	program := mustCompile(t, `
const n = randomInt(1, 10);
vars.inRange = String(n >= 1 && n <= 10);
vars.name = randomString(8);
vars.upper = upper("abc");
vars.path = join(split("a,b,c", ","), "-");
vars.fmt = dateFormat(now(), "2006-01-02");
vars.choice = ternary(true, "yes", "no");
vars.b64 = base64Decode(base64("hello"));
`)

	vars := map[string]string{}
	session := Engine{}.NewSession(scripting.SessionOptions{Logger: logger.NewEmptyLogger()})
	t.Cleanup(session.Close)

	require.NoError(t, session.Run(context.Background(), program, time.Second, vars, &scripting.Request{}, nil))
	assert.Equal(t, "true", vars["inRange"])
	assert.Len(t, vars["name"], 8)
	assert.Equal(t, "ABC", vars["upper"])
	assert.Equal(t, "a-b-c", vars["path"])
	assert.Regexp(t, `^\d{4}-\d{2}-\d{2}$`, vars["fmt"])
	assert.Equal(t, "yes", vars["choice"])
	assert.Equal(t, "hello", vars["b64"])
}
