/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 12:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 12:00:00
 * @FilePath: \go-stress\internal\config\verify_normalize_test.go
 * @Description: 断言类型归一化测试：大小写写法统一、未实现类型启动前拦下
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoaderNormalizesVerifyTypes(t *testing.T) {
	text := `
host: http://127.0.0.1:1
concurrency: 1
requests: 1
verify:
  type: status_code
  operator: "=="
  expect: 201
apis:
  - name: req
    path: /x
    verify:
      - type: jsonpath
        jsonpath: $.code
        expect: 0
      - type: header
        jsonpath: X-Trace
        operator: hasPrefix
        expect: "trace-"
`
	cfg, err := NewLoader().LoadFromBytes([]byte(text), "yaml")
	require.NoError(t, err)
	require.NotNil(t, cfg.Verify)
	assert.Equal(t, VerifyTypeStatusCode, cfg.Verify.Type)
	assert.Equal(t, ExpectOperator("="), cfg.Verify.Operator)
	require.Len(t, cfg.APIs, 1)
	require.Len(t, cfg.APIs[0].Verify, 2)
	assert.Equal(t, VerifyTypeJSONPath, cfg.APIs[0].Verify[0].Type)
	assert.Equal(t, ExpectOperator("has_prefix"), cfg.APIs[0].Verify[1].Operator)
}

func TestLoaderRejectsUnsupportedVerifyOperator(t *testing.T) {
	text := `
url: http://127.0.0.1:1/x
concurrency: 1
requests: 1
apis:
  - name: req
    path: /x
    verify:
      - type: JSONPATH
        jsonpath: $.code
        operator: like
        expect: 0
`
	_, err := NewLoader().LoadFromBytes([]byte(text), "yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "operator")
	assert.Contains(t, err.Error(), "has_prefix")
}

func TestLoaderRejectsUnsupportedVerifyType(t *testing.T) {
	text := `
url: http://127.0.0.1:1/x
concurrency: 1
requests: 1
apis:
  - name: req
    path: /x
    verify:
      - type: CUSTOM
        custom: mine
`
	_, err := NewLoader().LoadFromBytes([]byte(text), "yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "不支持")
	assert.Contains(t, err.Error(), "STATUS_CODE")
}
