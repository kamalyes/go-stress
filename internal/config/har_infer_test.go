/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 15:40:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 15:40:00
 * @FilePath: \go-stress\config\har_infer_test.go
 * @Description: HAR 步骤间变量推断的单元测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseHARInfersJSONToken(t *testing.T) {
	const raw = `{"log":{"entries":[
	  {
	    "_resourceType":"xhr",
	    "request":{"method":"POST","url":"https://api.example.com/api/login","headers":[],
	               "postData":{"text":"{\"user\":\"a\"}"}},
	    "response":{"status":200,"headers":[],
	                "content":{"mimeType":"application/json","text":"{\"data\":{\"access_token\":\"tok-abc12345\"}}"}}
	  },
	  {
	    "_resourceType":"xhr",
	    "request":{"method":"GET","url":"https://api.example.com/api/orders?token=tok-abc12345",
	               "headers":[{"name":"Authorization","value":"Bearer tok-abc12345"}]},
	    "response":{"status":200,"headers":[],"content":{"mimeType":"application/json","text":"{}"}}
	  }
	]}}`

	cfg, err := ParseHAR([]byte(raw), logger.NewEmptyLogger())
	require.NoError(t, err)
	require.Len(t, cfg.APIs, 2)

	login := cfg.APIs[0]
	require.Len(t, login.Extractors, 1)
	ext := login.Extractors[0]
	assert.Equal(t, "access_token", ext.Name)
	assert.Equal(t, ExtractorTypeJSONPath, ext.Type)
	assert.Equal(t, "$.data.access_token", ext.JSONPath)

	// 后续请求里的字面量换成占位符，取值依赖第一步的提取结果
	orders := cfg.APIs[1]
	assert.Contains(t, orders.URL, "token={{.step01_POST_api_login.access_token}}")
	assert.Equal(t, "Bearer {{.step01_POST_api_login.access_token}}", orders.Headers["Authorization"])
}

func TestParseHARInfersResponseHeader(t *testing.T) {
	const raw = `{"log":{"entries":[
	  {
	    "_resourceType":"xhr",
	    "request":{"method":"GET","url":"https://api.example.com/auth","headers":[]},
	    "response":{"status":200,
	                "headers":[{"name":"X-Session-Id","value":"sess-9f8e7d6c"}],
	                "content":{"mimeType":"application/json","text":"{}"}}
	  },
	  {
	    "_resourceType":"xhr",
	    "request":{"method":"GET","url":"https://api.example.com/me",
	               "headers":[{"name":"X-Session-Id","value":"sess-9f8e7d6c"}]},
	    "response":{"status":200,"headers":[],"content":{"mimeType":"application/json","text":"{}"}}
	  }
	]}}`

	cfg, err := ParseHAR([]byte(raw), nil)
	require.NoError(t, err)

	require.Len(t, cfg.APIs[0].Extractors, 1)
	ext := cfg.APIs[0].Extractors[0]
	assert.Equal(t, ExtractorTypeHeader, ext.Type)
	assert.Equal(t, "X-Session-Id", ext.Header)
	assert.Equal(t, "x_session_id", ext.Name)
	assert.Equal(t, "{{.step01_GET_auth.x_session_id}}", cfg.APIs[1].Headers["X-Session-Id"])
}

func TestParseHARInfersBase64Body(t *testing.T) {
	body := base64.StdEncoding.EncodeToString([]byte(`{"token":"b64-token-9988"}`))
	raw := `{"log":{"entries":[
	  {
	    "_resourceType":"xhr",
	    "request":{"method":"POST","url":"https://api.example.com/login","headers":[]},
	    "response":{"status":200,"headers":[],
	                "content":{"mimeType":"application/json","encoding":"base64","text":"` + body + `"}}
	  },
	  {
	    "_resourceType":"xhr",
	    "request":{"method":"GET","url":"https://api.example.com/list?t=b64-token-9988","headers":[]},
	    "response":{"status":200,"headers":[],"content":{"mimeType":"application/json","text":"{}"}}
	  }
	]}}`

	cfg, err := ParseHAR([]byte(raw), nil)
	require.NoError(t, err)
	require.Len(t, cfg.APIs[0].Extractors, 1)
	assert.Equal(t, "$.token", cfg.APIs[0].Extractors[0].JSONPath)
	assert.Contains(t, cfg.APIs[1].URL, "{{.step01_POST_login.token}}")
}

func TestParseHARInfersOnlyEarliestSource(t *testing.T) {
	// 同一个 token 第一步、第二步响应都有，第三步才使用：只应从第一步提取一次
	const raw = `{"log":{"entries":[
	  {
	    "_resourceType":"xhr",
	    "request":{"method":"POST","url":"https://api.example.com/login","headers":[]},
	    "response":{"status":200,"headers":[],
	                "content":{"mimeType":"application/json","text":"{\"token\":\"shared-token-1\"}"}}
	  },
	  {
	    "_resourceType":"xhr",
	    "request":{"method":"GET","url":"https://api.example.com/profile","headers":[]},
	    "response":{"status":200,"headers":[],
	                "content":{"mimeType":"application/json","text":"{\"token\":\"shared-token-1\"}"}}
	  },
	  {
	    "_resourceType":"xhr",
	    "request":{"method":"GET","url":"https://api.example.com/list?token=shared-token-1","headers":[]},
	    "response":{"status":200,"headers":[],"content":{"mimeType":"application/json","text":"{}"}}
	  }
	]}}`

	cfg, err := ParseHAR([]byte(raw), nil)
	require.NoError(t, err)

	assert.Len(t, cfg.APIs[0].Extractors, 1, "最早出现该值的步骤应负责提取")
	assert.Empty(t, cfg.APIs[1].Extractors, "后续步骤不应重复提取同一个值")
	assert.Contains(t, cfg.APIs[2].URL, "{{.step01_POST_login.token}}")
}

func TestParseHARInfersUniqueNames(t *testing.T) {
	// 两个 token 字段都参与传递，名字必须区分开
	const raw = `{"log":{"entries":[
	  {
	    "_resourceType":"xhr",
	    "request":{"method":"POST","url":"https://api.example.com/login","headers":[]},
	    "response":{"status":200,"headers":[],
	                "content":{"mimeType":"application/json",
	                           "text":"{\"a\":{\"token\":\"alpha-token-1\"},\"b\":{\"token\":\"beta-token-22\"}}"}}
	  },
	  {
	    "_resourceType":"xhr",
	    "request":{"method":"GET","url":"https://api.example.com/a?token=alpha-token-1","headers":[]},
	    "response":{"status":200,"headers":[],"content":{"mimeType":"application/json","text":"{}"}}
	  },
	  {
	    "_resourceType":"xhr",
	    "request":{"method":"GET","url":"https://api.example.com/b?token=beta-token-22","headers":[]},
	    "response":{"status":200,"headers":[],"content":{"mimeType":"application/json","text":"{}"}}
	  }
	]}}`

	cfg, err := ParseHAR([]byte(raw), nil)
	require.NoError(t, err)
	require.Len(t, cfg.APIs[0].Extractors, 2)

	names := []string{cfg.APIs[0].Extractors[0].Name, cfg.APIs[0].Extractors[1].Name}
	assert.ElementsMatch(t, []string{"token", "token_2"}, names)
}

func TestParseHARIgnoresNoisyValues(t *testing.T) {
	// 纯数字、常见字面量、含空格的值都不该被推断成变量
	const raw = `{"log":{"entries":[
	  {
	    "_resourceType":"xhr",
	    "request":{"method":"GET","url":"https://api.example.com/config","headers":[]},
	    "response":{"status":200,"headers":[],
	                "content":{"mimeType":"application/json",
	                           "text":"{\"code\":10086,\"msg\":\"success\",\"cover\":\"https://cdn.example.com/a b.png\"}"}}
	  },
	  {
	    "_resourceType":"xhr",
	    "request":{"method":"GET",
	               "url":"https://api.example.com/detail?code=10086&msg=success&cover=https://cdn.example.com/a b.png",
	               "headers":[]},
	    "response":{"status":200,"headers":[],"content":{"mimeType":"application/json","text":"{}"}}
	  }
	]}}`

	cfg, err := ParseHAR([]byte(raw), nil)
	require.NoError(t, err)
	assert.Empty(t, cfg.APIs[0].Extractors)
	assert.NotContains(t, cfg.APIs[1].URL, "{{.")
}

func TestHarReplaceOutsideVars(t *testing.T) {
	// 已经生成的占位符内部不应被再次替换，否则占位符会被改成无法解析的串
	text := "{{.step01_GET_a.token}}"
	got, changed := harReplaceOutsideVars(text, "step01", "X")
	assert.False(t, changed)
	assert.Equal(t, text, got)

	// 占位符之外的部分照常替换
	text = "prefix-tok-1234 {{.step01_GET_a.token}}"
	got, changed = harReplaceOutsideVars(text, "tok-1234", "{{.t}}")
	assert.True(t, changed)
	assert.Equal(t, "prefix-{{.t}} {{.step01_GET_a.token}}", got)
}

func TestHarURLSlug(t *testing.T) {
	assert.Equal(t, "api_v1_users", harURLSlug("https://api.example.com/api/v1/users?page=1"))
	assert.Equal(t, "root", harURLSlug("https://api.example.com/"))
	assert.Equal(t, "root", harURLSlug("/"))
}

func TestHarStepNameHasNoSpaces(t *testing.T) {
	name := harStepName(2, "POST", "https://api.example.com/api/login?from=web")
	assert.Equal(t, "step02_POST_api_login", name)
	assert.NotContains(t, name, " ")
	assert.False(t, strings.ContainsAny(name, "/?&"))
}
