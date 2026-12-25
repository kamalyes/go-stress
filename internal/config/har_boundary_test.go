package config

import (
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParseHARBoundaryHiddenField 服务端渲染的登录页：隐藏域里的 CSRF token 随表单提交带回
func TestParseHARBoundaryHiddenField(t *testing.T) {
	const raw = `{"log":{"entries":[
	  {
	    "_resourceType":"document",
	    "request":{"method":"GET","url":"https://shop.example.com/login","headers":[]},
	    "response":{"status":200,"headers":[],
	                "content":{"mimeType":"text/html","text":"<form method=\"post\"><input type=\"hidden\" name=\"csrf_token\" value=\"Xk9fA2bQ7zLm\"><input name=\"user\"></form>"}}
	  },
	  {
	    "_resourceType":"document",
	    "request":{"method":"POST","url":"https://shop.example.com/login","headers":[{"name":"Content-Type","value":"application/x-www-form-urlencoded"}],
	               "postData":{"text":"user=alice&csrf_token=Xk9fA2bQ7zLm"}},
	    "response":{"status":302,"headers":[],"content":{"mimeType":"text/html","text":""}}
	  }
	]}}`

	cfg, err := ParseHAR([]byte(raw), logger.NewEmptyLogger())
	require.NoError(t, err)
	require.Len(t, cfg.APIs, 2)

	require.Len(t, cfg.APIs[0].Extractors, 1)
	ext := cfg.APIs[0].Extractors[0]
	assert.Equal(t, ExtractorTypeBoundary, ext.Type)
	assert.Equal(t, "csrf_token", ext.Name)
	assert.Equal(t, `"`, ext.RightBoundary)
	assert.Contains(t, ext.LeftBoundary, `value="`)
	assert.Contains(t, cfg.APIs[1].Body, "csrf_token={{.step01_GET_login.csrf_token}}")
}

// TestParseHARBoundaryInlineScript 页面脚本里内嵌的 token，后续接口放在请求头里带回
func TestParseHARBoundaryInlineScript(t *testing.T) {
	const raw = `{"log":{"entries":[
	  {
	    "_resourceType":"document",
	    "request":{"method":"GET","url":"https://app.example.com/","headers":[]},
	    "response":{"status":200,"headers":[],
	                "content":{"mimeType":"text/html","text":"<script>window.__CFG__ = {apiKey: 'k-77aa91f0c3', theme: 'dark'};</script>"}}
	  },
	  {
	    "_resourceType":"xhr",
	    "request":{"method":"GET","url":"https://app.example.com/api/me","headers":[{"name":"X-Api-Key","value":"k-77aa91f0c3"}]},
	    "response":{"status":200,"headers":[],"content":{"mimeType":"application/json","text":"{}"}}
	  }
	]}}`

	cfg, err := ParseHAR([]byte(raw), logger.NewEmptyLogger())
	require.NoError(t, err)
	require.Len(t, cfg.APIs[0].Extractors, 1)
	ext := cfg.APIs[0].Extractors[0]
	assert.Equal(t, ExtractorTypeBoundary, ext.Type)
	assert.Equal(t, "apikey", ext.Name)
	assert.Equal(t, "k-77aa91f0c3", harBoundaryReplay(`<script>window.__CFG__ = {apiKey: 'k-77aa91f0c3', theme: 'dark'};</script>`, ext.LeftBoundary, ext.RightBoundary))
	assert.Equal(t, "{{.step01_GET_root.apikey}}", cfg.APIs[1].Headers["X-Api-Key"])
}

func TestHarBoundaryFor(t *testing.T) {
	body := `first="tok-1234"; b="xtok-1234z"; c="tok-1234"`
	left, right, ok := harBoundaryFor(body, "tok-1234")
	require.True(t, ok)
	assert.Equal(t, "tok-1234", harBoundaryReplay(body, left, right))

	_, _, ok = harBoundaryFor(`id=abcd1234efgh`, "abcd1234") // 后面紧跟字母：只是更长串的一部分
	assert.False(t, ok)
	_, _, ok = harBoundaryFor(`x"tok-9999"`, "tok-9999") // 左边不足 6 个字符
	assert.False(t, ok)
}

// TestHARWizardBoundary 向导：分析给出边界候选，用户确认后按同一对边界生成提取器
func TestHARWizardBoundary(t *testing.T) {
	const raw = `{"log":{"entries":[
	  {"_resourceType":"document","request":{"method":"GET","url":"https://shop.example.com/login","headers":[]},
	   "response":{"status":200,"headers":[],"content":{"mimeType":"text/html","text":"<input type=\"hidden\" name=\"csrf_token\" value=\"Xk9fA2bQ7zLm\">"}}},
	  {"_resourceType":"document","request":{"method":"POST","url":"https://shop.example.com/login","headers":[],
	   "postData":{"text":"csrf_token=Xk9fA2bQ7zLm"}},"response":{"status":302,"headers":[],"content":{"text":""}}}
	]}}`
	analysis, err := AnalyzeHAR([]byte(raw), nil, logger.NewEmptyLogger())
	require.NoError(t, err)
	require.Len(t, analysis.Variables, 1)
	cand := analysis.Variables[0]
	assert.Equal(t, "boundary", cand.Source)
	require.NotEmpty(t, cand.LeftBoundary)

	choice := HARVariableChoice{
		StepIndex: 1, Name: "csrf", Source: cand.Source,
		LeftBoundary: cand.LeftBoundary, RightBoundary: cand.RightBoundary,
	}
	for _, occ := range cand.Occurrences {
		choice.Occurrences = append(choice.Occurrences, HAROccurrenceChoice{StepIndex: occ.StepIndex, Location: occ.Location, Field: occ.Field})
	}
	cfg, err := BuildHARConfig([]byte(raw), nil, []HARVariableChoice{choice})
	require.NoError(t, err)
	require.Len(t, cfg.APIs[0].Extractors, 1)
	assert.Equal(t, ExtractorTypeBoundary, cfg.APIs[0].Extractors[0].Type)
	assert.Contains(t, cfg.APIs[1].Body, "{{.step01_GET_login.csrf}}")
}
