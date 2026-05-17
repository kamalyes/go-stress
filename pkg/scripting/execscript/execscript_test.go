/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\execscript\execscript_test.go
 * @Description: 外部进程脚本插件引擎测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package execscript

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/scripting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runnerPath runner 相对包目录的路径：go test 的工作目录就是本包目录
const runnerPath = "python/runner.py"

// newTestSession 创建带 python3 runner 的运行态（没有 python3 直接跳过）
func newTestSession(t *testing.T, statics map[string]string) *Session {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("未找到 python3，跳过 exec 插件测试")
	}
	session := NewSession(scripting.SessionOptions{
		Logger:  logger.NewEmptyLogger(),
		Statics: statics,
		Command: []string{"python3", runnerPath},
	})
	t.Cleanup(session.Close)
	return session
}

// mustCompile 编译脚本（只做非空校验，语法错误留到执行时由 runner 报）
func mustCompile(t *testing.T, source string) scripting.Program {
	t.Helper()
	program, err := Engine{}.Compile("test", source)
	require.NoError(t, err)
	return program
}

// TestRequestHookSignsRequest 请求钩子能用 hmac 算签名并写请求头、写变量
func TestRequestHookSignsRequest(t *testing.T) {
	// secret 来自配置级静态变量：脚本里直接 vars["secret"] 可读
	session := newTestSession(t, map[string]string{"secret": "s3cr3t"})
	program := mustCompile(t, `
ts = str(timestamp())
req["method"] = "POST"
req["headers"]["X-Timestamp"] = ts
req["headers"]["X-Sign"] = hmacSHA256(vars["secret"], ts + req["body"])
req["body"] = req["body"] + "&ts=" + ts
vars["ts"] = ts
log("signed", ts)
`)

	// Headers 故意留空：runner 负责把 None 规范成空 dict，脚本才敢直接写 header
	vars := map[string]string{}
	req := &scripting.Request{Method: "GET", URL: "http://example.com/a", Body: "a=1"}

	require.NoError(t, session.Run(context.Background(), program, 10*time.Second, vars, req, nil))

	assert.Equal(t, "POST", req.Method)
	assert.Contains(t, req.Body, "&ts=")
	assert.Equal(t, vars["ts"], req.Headers["X-Timestamp"])

	want := hmac.New(sha256.New, []byte("s3cr3t"))
	want.Write([]byte(vars["ts"] + "a=1"))
	assert.Equal(t, hex.EncodeToString(want.Sum(nil)), req.Headers["X-Sign"],
		"签名必须基于变量替换后的真实请求体计算")

	// 未改动的静态变量不写进变量表：避免每请求复制一份配置
	_, exists := vars["secret"]
	assert.False(t, exists)
}

// TestResponseHookReadsResponse 响应钩子能读状态码与 jsonPath 取值
func TestResponseHookReadsResponse(t *testing.T) {
	session := newTestSession(t, nil)
	program := mustCompile(t, `
vars["code"] = str(resp["status"])
vars["name"] = jsonPath(resp["body"], "$.data.name")
vars["first"] = jsonPath(resp["body"], "$.data.items.0.id")
vars["missing"] = jsonPath(resp["body"], "$.nope") or "none"
`)

	vars := map[string]string{}
	resp := &scripting.Response{
		StatusCode: 201,
		Body:       `{"data":{"name":"alice","items":[{"id":7}]}}`,
	}
	require.NoError(t, session.Run(context.Background(), program, 10*time.Second,
		vars, &scripting.Request{}, resp))

	assert.Equal(t, "201", vars["code"])
	assert.Equal(t, "alice", vars["name"])
	assert.Equal(t, "7", vars["first"])
	assert.Equal(t, "none", vars["missing"])
}

// TestScriptFunctionsAlignWithTemplate 脚本函数与 config 的 {{函数}} 同名同语义
func TestScriptFunctionsAlignWithTemplate(t *testing.T) {
	session := newTestSession(t, nil)
	program := mustCompile(t, `
vars["rand"] = str(randomInt(1, 10))
vars["upper"] = upper("go-stress")
vars["today"] = dateFormat(now(), "2006-01-02")
vars["joined"] = join(split("a,b,c", ","), "-")
vars["hash"] = md5("abc")
vars["round"] = str(round(2.5))
vars["div"] = str(div(7, 2))
`)

	vars := map[string]string{}
	require.NoError(t, session.Run(context.Background(), program, 10*time.Second,
		vars, &scripting.Request{}, nil))

	value, err := strconv.Atoi(vars["rand"])
	require.NoError(t, err)
	assert.GreaterOrEqual(t, value, 1)
	assert.Less(t, value, 10, "randomInt 与 random.RandInt 一致，上限不含")
	assert.Equal(t, "GO-STRESS", vars["upper"])
	assert.Equal(t, time.Now().Format("2006-01-02"), vars["today"], "Go 布局要能直接写")
	assert.Equal(t, "a-b-c", vars["joined"])
	assert.Equal(t, "900150983cd24fb0d6963f7d28e17f72", vars["hash"])
	assert.Equal(t, "3", vars["round"], "四舍五入远离 0，不是银行家舍入")
	assert.Equal(t, "3", vars["div"], "整数除向 0 截断")
}

// TestScriptHelpersCoverGoSemantics dateAdd 与编解码沿用 Go 侧语义
func TestScriptHelpersCoverGoSemantics(t *testing.T) {
	session := newTestSession(t, nil)
	program := mustCompile(t, `
vars["later"] = dateFormat(dateAdd("1h30m"), "2006-01-02 15:04:05")
vars["b64"] = base64("hi")
vars["decoded"] = base64Decode("aGk=")
vars["bad"] = "[" + base64Decode("!!!") + "]"
vars["num"] = str(toInt("42x"))
`)

	vars := map[string]string{}
	require.NoError(t, session.Run(context.Background(), program, 10*time.Second,
		vars, &scripting.Request{}, nil))

	later, err := time.ParseInLocation("2006-01-02 15:04:05", vars["later"], time.Local)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().Add(90*time.Minute), later, 2*time.Second)
	assert.Equal(t, "aGk=", vars["b64"])
	assert.Equal(t, "hi", vars["decoded"])
	assert.Equal(t, "[]", vars["bad"], "解码失败给空串")
	assert.Equal(t, "0", vars["num"], "解析失败给 0")
}

// TestScriptErrorKeepsProcessAlive 脚本抛异常只让本条钩子失败，下一次调用仍可用
func TestScriptErrorKeepsProcessAlive(t *testing.T) {
	session := newTestSession(t, nil)

	err := session.Run(context.Background(), mustCompile(t, `raise RuntimeError("boom")`),
		10*time.Second, map[string]string{}, &scripting.Request{}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "boom")

	vars := map[string]string{}
	require.NoError(t, session.Run(context.Background(), mustCompile(t, `vars["ok"] = "1"`),
		10*time.Second, vars, &scripting.Request{}, nil), "单条脚本失败不能带走整个插件进程")
	assert.Equal(t, "1", vars["ok"])
}

// TestTimeoutKillsAndRestarts 超时必须杀掉卡住的进程，并且下一次调用自动重启
func TestTimeoutKillsAndRestarts(t *testing.T) {
	session := newTestSession(t, nil)
	program := mustCompile(t, "import time\ntime.sleep(2)")

	start := time.Now()
	err := session.Run(context.Background(), program, 50*time.Millisecond,
		map[string]string{}, &scripting.Request{}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "超时")
	assert.Less(t, time.Since(start), 5*time.Second, "超时必须真的打断阻塞的读写")

	vars := map[string]string{}
	require.NoError(t, session.Run(context.Background(), mustCompile(t, `vars["alive"] = "yes"`),
		10*time.Second, vars, &scripting.Request{}, nil), "超时后应自动重启插件进程")
	assert.Equal(t, "yes", vars["alive"])
}

// TestCloseIsIdempotent Close 可以重复调用且不 panic
func TestCloseIsIdempotent(t *testing.T) {
	session := newTestSession(t, nil)
	require.NoError(t, session.Run(context.Background(), mustCompile(t, `vars["x"] = "1"`),
		10*time.Second, map[string]string{}, &scripting.Request{}, nil))

	assert.NotPanics(t, func() {
		session.Close()
		session.Close()
	})
}

// TestMissingCommandReturnsError 没配启动命令时必须给出可读错误
func TestMissingCommandReturnsError(t *testing.T) {
	session := NewSession(scripting.SessionOptions{Logger: logger.NewEmptyLogger()})
	t.Cleanup(session.Close)

	err := session.Run(context.Background(), mustCompile(t, `vars["x"] = "1"`),
		time.Second, map[string]string{}, &scripting.Request{}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "command")
}

// TestWireEncoding 请求行编码与响应行解码的纯单元测试
func TestWireEncoding(t *testing.T) {
	program := &Program{scope: "test", source: `vars["a"] = "1"`}

	// 请求阶段：resp 必须写成 null，vars 是静态变量 + 调用方变量合并后的表
	line, err := encodeRequestLine(newWireRequest(program,
		map[string]string{"s": "1"}, map[string]string{"v": "2", "s": "override"},
		&scripting.Request{Method: "GET", URL: "http://x", Headers: map[string]string{"A": "b"}, Body: "c"},
		nil, scripting.PhaseRequest))
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(string(line), "\n"), "请求行必须补换行")
	assert.Equal(t, 1, strings.Count(string(line), "\n"), "一条请求只能占一行")

	var request wireRequest
	require.NoError(t, json.Unmarshal(line, &request))
	assert.Equal(t, "request", request.Phase)
	assert.Equal(t, `vars["a"] = "1"`, request.Source)
	assert.Equal(t, map[string]string{"s": "override", "v": "2"}, map[string]string(request.Vars))
	require.NotNil(t, request.Req)
	assert.Equal(t, "GET", request.Req.Method)
	assert.Equal(t, map[string]string{"A": "b"}, map[string]string(request.Req.Headers))
	assert.Nil(t, request.Resp)

	// 响应阶段：带上 resp 与毫秒耗时
	line, err = encodeRequestLine(newWireRequest(program, nil, nil,
		&scripting.Request{Method: "GET"},
		&scripting.Response{StatusCode: 200, Body: "{}", Duration: 1230 * time.Microsecond},
		scripting.PhaseResponse))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(line, &request))
	assert.Equal(t, "response", request.Phase)
	require.NotNil(t, request.Resp)
	assert.Equal(t, 200, request.Resp.Status)
	assert.InDelta(t, 1.23, request.Resp.DurationMS, 1e-9)

	// 响应行：数字/布尔值要能被宽松解码成字符串，空表与缺失语义不同
	reply, err := decodeReply([]byte(`{"vars":{"count":1,"ok":true},"req":{"method":"POST","headers":{"X-Num":2}},"logs":["l"],"error":""}`))
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"count": "1", "ok": "true"}, map[string]string(reply.Vars))
	require.NotNil(t, reply.Req)
	assert.Equal(t, map[string]string{"X-Num": "2"}, map[string]string(reply.Req.Headers))
	assert.Equal(t, []string{"l"}, reply.Logs)

	reply, err = decodeReply([]byte(`{"vars":{},"error":"boom"}`))
	require.NoError(t, err)
	assert.NotNil(t, reply.Vars, "空对象表示脚本清空了变量表")
	assert.Equal(t, "boom", reply.Error)

	_, err = decodeReply([]byte(`not json`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "非法 JSON")
}

// TestApplyVarsAndRequest 变量表与请求写回的语义单测
func TestApplyVarsAndRequest(t *testing.T) {
	statics := map[string]string{"secret": "k"}
	vars := map[string]string{"drop": "x", "keep": "v1"}

	// 先清空再回填；原样返回的静态变量跳过
	applyVars(stringMap{"keep": "v2", "add": "a", "secret": "k"}, vars, statics)
	assert.Equal(t, map[string]string{"keep": "v2", "add": "a"}, vars)

	// vars 缺失表示脚本没动变量表
	applyVars(nil, vars, statics)
	assert.Equal(t, map[string]string{"keep": "v2", "add": "a"}, vars)

	// 空表表示脚本清空了变量表
	applyVars(stringMap{}, vars, statics)
	assert.Empty(t, vars)

	req := &scripting.Request{Method: "GET", URL: "http://a", Body: "old", Headers: map[string]string{"Old": "1"}}
	applyRequest(&wireRequestSpec{Method: "POST", URL: "http://b", Body: "new",
		Headers: stringMap{"X": "1"}}, req)
	assert.Equal(t, "POST", req.Method)
	assert.Equal(t, "http://b", req.URL)
	assert.Equal(t, "new", req.Body)
	assert.Equal(t, map[string]string{"X": "1"}, req.Headers)

	// headers 缺失时保留原表：脚本没碰请求头不该被清空
	applyRequest(&wireRequestSpec{Method: "PUT"}, req)
	assert.Equal(t, map[string]string{"X": "1"}, req.Headers)
}

// TestCompileRejectsEmptySource 空脚本在启动阶段就该被拦住
func TestCompileRejectsEmptySource(t *testing.T) {
	_, err := Engine{}.Compile("test", "   ")
	require.Error(t, err)

	program, err := Engine{}.Compile("test", `vars["a"] = "1"`)
	require.NoError(t, err)
	assert.Equal(t, `vars["a"] = "1"`, program.Source())
	assert.Equal(t, "exec", Engine{}.Name())
}

// TestRSAOAEPEncryptParity exec 插件的 rsaOAEPEncrypt 必须与服务端同一套参数
//
// 登录密码由前端用临时公钥加密、服务端用 rsa.DecryptOAEP(sha256.New()) 解开，
// 这里用同样的解密调用验证 python runner 的纯标准库实现
func TestRSAOAEPEncryptParity(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	publicKeyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))

	session := newTestSession(t, map[string]string{"public_key_pem": publicKeyPEM})
	program := mustCompile(t, `req["headers"]["X-Cipher"] = rsaOAEPEncrypt(vars["public_key_pem"], "pass-中文")`)

	req := &scripting.Request{Method: "POST", URL: "http://example.com/login", Body: "{}"}
	require.NoError(t, session.Run(context.Background(), program, 10*time.Second, map[string]string{}, req, nil))

	raw, err := base64.StdEncoding.DecodeString(req.Headers["X-Cipher"])
	require.NoError(t, err, "runner 必须输出标准 Base64")
	decrypted, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, key, raw, nil)
	require.NoError(t, err)
	assert.Equal(t, "pass-中文", string(decrypted))
}

// TestHMACSHA256Base64Parity exec 插件的 hmacSHA256Base64 必须与模板同口径
func TestHMACSHA256Base64Parity(t *testing.T) {
	session := newTestSession(t, map[string]string{"secret": "Jefe"})
	program := mustCompile(t, `req["headers"]["X-Signature"] = hmacSHA256Base64(vars["secret"], "what do ya want for nothing?")`)

	req := &scripting.Request{Method: "GET", URL: "http://example.com/a", Headers: map[string]string{}}
	require.NoError(t, session.Run(context.Background(), program, 10*time.Second, map[string]string{}, req, nil))
	assert.Equal(t, "W9zBRr9gdU5qBCQmCJV1x1oAPwidJzmDnexYuWTsOEM=", req.Headers["X-Signature"])
}
