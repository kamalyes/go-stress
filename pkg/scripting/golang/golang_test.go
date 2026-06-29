/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\golang\golang_test.go
 * @Description: Go 脚本引擎测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package golang

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"runtime"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/scripting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestSession(t *testing.T) scripting.Session {
	t.Helper()
	session := Engine{}.NewSession(scripting.SessionOptions{Logger: logger.NewEmptyLogger()})
	t.Cleanup(session.Close)
	return session
}

func mustCompile(t *testing.T, source string) scripting.Program {
	t.Helper()
	program, err := Engine{}.Compile("test.go", source)
	require.NoError(t, err)
	return program
}

// TestCompileRejectsSyntaxError 语法错误必须在编译阶段报出，带上作用域名
func TestCompileRejectsSyntaxError(t *testing.T) {
	_, err := Engine{}.Compile("bad.go", "package script\n\nfunc Request(c *rt.GoContext) error {\n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bad.go")
	assert.Contains(t, err.Error(), "语法错误")
}

// TestRequestHookRewritesRequest 请求钩子能改写请求头、并能把值写进变量表
func TestRequestHookRewritesRequest(t *testing.T) {
	program := mustCompile(t, `
package script

import (
	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	c.SetHeader("X-Sign", rt.HMACSHA256(c.Get("secret"), c.Req.Body))
	c.Req.Headers["X-Debug"] = "1"
	c.Set("phase", string(c.Phase))
	return nil
}
`)

	vars := map[string]string{"secret": "s3cr3t"}
	req := &scripting.Request{Method: "POST", URL: "http://example.com/a", Body: "a=1"}

	require.NoError(t, newTestSession(t).Run(context.Background(), program, time.Second, vars, req, nil))

	want := hmac.New(sha256.New, []byte("s3cr3t"))
	want.Write([]byte("a=1"))
	assert.Equal(t, hex.EncodeToString(want.Sum(nil)), req.Headers["X-Sign"])
	assert.Equal(t, "1", req.Headers["X-Debug"])
	assert.Equal(t, "request", vars["phase"])
}

// TestResponseHookReadsResponse 响应钩子能读到状态码与响应体
func TestResponseHookReadsResponse(t *testing.T) {
	program := mustCompile(t, `
package script

import (
	"strconv"
	"strings"

	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Response(c *rt.GoContext) error {
	c.Set("code", strconv.Itoa(c.Resp.StatusCode))
	c.Set("body", strings.TrimSpace(c.Resp.Body))
	return nil
}
`)

	vars := map[string]string{}
	resp := &scripting.Response{StatusCode: 201, Body: " {\"ok\":true}\n"}

	require.NoError(t, newTestSession(t).Run(context.Background(), program, time.Second,
		vars, &scripting.Request{}, resp))

	assert.Equal(t, "201", vars["code"])
	assert.Equal(t, `{"ok":true}`, vars["body"])
}

// TestOnlyRequestHookSkipsResponse 只实现 Request 时，响应阶段什么都不做
func TestOnlyRequestHookSkipsResponse(t *testing.T) {
	program := mustCompile(t, `
package script

import (
	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	c.Set("mark", "1")
	return nil
}
`)

	session := newTestSession(t)
	reqVars := map[string]string{}
	require.NoError(t, session.Run(context.Background(), program, time.Second, reqVars, &scripting.Request{}, nil))
	assert.Equal(t, "1", reqVars["mark"])

	respVars := map[string]string{}
	require.NoError(t, session.Run(context.Background(), program, time.Second, respVars,
		&scripting.Request{}, &scripting.Response{StatusCode: 200}))
	assert.Empty(t, respVars, "没有 Response 函数时响应阶段不应产生任何副作用")
}

// TestStdlibWhitelistUsable 脚本里能正常使用白名单内的标准库
func TestStdlibWhitelistUsable(t *testing.T) {
	program := mustCompile(t, `
package script

import (
	"fmt"
	"sort"
	"strings"

	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	items := []string{"b", "a"}
	sort.Strings(items)
	c.Set("upper", strings.ToUpper(c.Req.Method))
	c.Set("items", strings.Join(items, ","))
	c.Set("msg", fmt.Sprintf("%s-%d", rt.MD5("x"), 7))
	return nil
}
`)

	vars := map[string]string{}
	req := &scripting.Request{Method: "get", URL: "http://example.com/a"}
	require.NoError(t, newTestSession(t).Run(context.Background(), program, time.Second, vars, req, nil))

	assert.Equal(t, "GET", vars["upper"])
	assert.Equal(t, "a,b", vars["items"])
	assert.Equal(t, "9dd4e461268c8034f5c8564e155c67a6-7", vars["msg"])
}

// TestMultipleScriptsShareOneSession 一个 Worker 可能同时挂多个 Go 脚本（全局 + API 级），
// 同 Session 里各脚本的解释器互不干扰
func TestMultipleScriptsShareOneSession(t *testing.T) {
	first := mustCompile(t, `
package script

import (
	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	c.Set("who", "first")
	return nil
}
`)
	second := mustCompile(t, `
package script

import (
	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Response(c *rt.GoContext) error {
	c.Set("who", "second")
	return nil
}
`)

	session := newTestSession(t)

	firstVars := map[string]string{}
	require.NoError(t, session.Run(context.Background(), first, time.Second,
		firstVars, &scripting.Request{}, nil))
	assert.Equal(t, "first", firstVars["who"])

	secondVars := map[string]string{}
	require.NoError(t, session.Run(context.Background(), second, time.Second,
		secondVars, &scripting.Request{}, &scripting.Response{StatusCode: 200}))
	assert.Equal(t, "second", secondVars["who"])
}

// TestImportOutsideWhitelistRejected 白名单外的标准库不能 import，且错误会被缓存
func TestImportOutsideWhitelistRejected(t *testing.T) {
	program := mustCompile(t, `
package script

import (
	"os"

	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	c.Set("home", os.Getenv("HOME"))
	return nil
}
`)

	session := newTestSession(t)
	for i := 0; i < 2; i++ {
		err := session.Run(context.Background(), program, time.Second,
			map[string]string{}, &scripting.Request{}, nil)
		require.Error(t, err, "os 不在白名单内，必须解释失败")
		assert.Contains(t, err.Error(), "求值失败")
	}
}

// TestCompileRejectsBlockingPrimitives 阻塞原语必须在启动阶段拒绝
//
// 检查点只在代码继续执行时才有机会命中：Sleep / 通道 / select / go 会把协程
// 停在半路，超时后无法回收，因此与其运行期留下失控协程，不如编译期直接报错
func TestCompileRejectsBlockingPrimitives(t *testing.T) {
	cases := map[string]string{
		"sleep": `
package script

import (
	"time"

	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	time.Sleep(time.Second)
	return nil
}
`,
		"chan": `
package script

import (
	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	ch := make(chan int)
	_ = ch
	return nil
}
`,
		"select": `
package script

import (
	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	select {}
}
`,
		"go": `
package script

import (
	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	go func() {}()
	return nil
}
`,
		"tick": `
package script

import (
	"time"

	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	_ = time.Tick(time.Second)
	return nil
}
`,
	}

	for name, source := range cases {
		_, err := Engine{}.Compile(name+".go", source)
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "不满足可中断约束", name)
	}
}

// TestRecoverCannotSwallowAbort 脚本里的 recover 不能吞掉中断
//
// 中断走 runtime.Goexit 而不是 panic：recover 拿到 nil，协程照样退出
func TestRecoverCannotSwallowAbort(t *testing.T) {
	program := mustCompile(t, `
package script

import (
	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	defer func() {
		_ = recover()
	}()
	for {
		c.Set("spin", "1")
	}
}
`)

	before := runtime.NumGoroutine()
	start := time.Now()
	err := newTestSession(t).Run(context.Background(), program, 50*time.Millisecond,
		map[string]string{}, &scripting.Request{}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "超时")
	assert.Less(t, time.Since(start), time.Second, "recover 不能延后中断")
	assertGoroutinesBack(t, before)
}

// TestInfiniteLoopInterrupted 纯 for{} 死循环必须被中断检查点终止
//
// 这是此前最大的洞：yaegi 无法从外部打断解释执行，
// 现在超时会置位信号，脚本在下一次检查点 runtime.Goexit 退出
func TestInfiniteLoopInterrupted(t *testing.T) {
	program := mustCompile(t, `
package script

import (
	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	for {
		c.Set("spinning", "1")
	}
}
`)

	before := runtime.NumGoroutine()
	start := time.Now()
	err := newTestSession(t).Run(context.Background(), program, 50*time.Millisecond,
		map[string]string{}, &scripting.Request{}, nil)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "超时")
	assert.Less(t, time.Since(start), time.Second, "死循环必须被立即中断，而不是等它自然结束")
	assertGoroutinesBack(t, before)
}

// TestInfiniteRecursionInterrupted 无限递归同样在函数入口检查点被终止
func TestInfiniteRecursionInterrupted(t *testing.T) {
	program := mustCompile(t, `
package script

import (
	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	return dive(c, 0)
}

func dive(c *rt.GoContext, n int) error {
	return dive(c, n+1)
}
`)

	err := newTestSession(t).Run(context.Background(), program, 50*time.Millisecond,
		map[string]string{}, &scripting.Request{}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "超时")
}

// TestScriptRecoversAfterInterrupt 被中断后同一个 Session 仍可继续执行正常脚本
func TestScriptRecoversAfterInterrupt(t *testing.T) {
	session := newTestSession(t)

	spin := mustCompile(t, `
package script

import (
	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	for {
	}
}
`)
	require.Error(t, session.Run(context.Background(), spin, 30*time.Millisecond,
		map[string]string{}, &scripting.Request{}, nil))

	ok := mustCompile(t, `
package script

import (
	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	c.Set("ok", "1")
	return nil
}
`)
	vars := map[string]string{}
	require.NoError(t, session.Run(context.Background(), ok, time.Second, vars, &scripting.Request{}, nil))
	assert.Equal(t, "1", vars["ok"])
}

// TestBoundedLoopStillWorks 检查点注入不能改变有界循环的结果
func TestBoundedLoopStillWorks(t *testing.T) {
	program := mustCompile(t, `
package script

import (
	"strconv"

	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	sum := 0
	for i := 0; i < 10; i++ {
		if i%2 == 0 {
			continue
		}
		sum += i
	}
	c.Set("sum", strconv.Itoa(sum))
	return nil
}
`)

	vars := map[string]string{}
	require.NoError(t, newTestSession(t).Run(context.Background(), program, time.Second,
		vars, &scripting.Request{}, nil))
	assert.Equal(t, "25", vars["sum"])
}

// TestCompileRejectsBlankImport 用 _ 导入 scripting 包时无法注入检查点，必须启动时报错
func TestCompileRejectsBlankImport(t *testing.T) {
	_, err := Engine{}.Compile("blank.go", `
package script

import (
	_ "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c interface{}) error { return nil }
`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "不满足可中断约束")
}

// assertGoroutinesBack 等待协程数回落到基线上方 2 个以内
func assertGoroutinesBack(t *testing.T, before int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= before+2 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("失控协程未退出：前 %d 后 %d", before, runtime.NumGoroutine())
}

// TestTemplateFunctionsAligned 模板函数以 Go 导出名暴露给脚本
func TestTemplateFunctionsAligned(t *testing.T) {
	program := mustCompile(t, `
package script

import (
	"fmt"

	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	n := rt.RandomInt(1, 10)
	c.Set("in_range", fmt.Sprint(n >= 1 && n <= 10))
	c.Set("name", rt.RandomString(8))
	c.Set("upper", rt.Upper("abc"))
	c.Set("path", rt.Join(rt.Split("a,b,c", ","), "-"))
	c.Set("fmt", rt.DateFormat(rt.Now(), "2006-01-02"))
	c.Set("b64", rt.Base64Decode(rt.Base64("hello")))
	return nil
}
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
	assert.Equal(t, "hello", vars["b64"])
}
