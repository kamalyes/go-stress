/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:30:00
 * @FilePath: \go-stress\executor\builder_test.go
 * @Description: 明细构建与响应体截断测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// withDetailBodyLimit 临时调整明细 body 上限，测试结束后恢复
func withDetailBodyLimit(t *testing.T, limit int) {
	t.Helper()
	previous := detailBodyLimit
	detailBodyLimit = limit
	t.Cleanup(func() { detailBodyLimit = previous })
}

func TestBuildRequestResultKeepsSmallBody(t *testing.T) {
	withDetailBodyLimit(t, 64)

	body := `{"ok":true}`
	result := BuildRequestResult(&Response{StatusCode: 200, Body: []byte(body)}, nil)

	assert.Equal(t, body, result.ResponseBody, "未超限时明细里的响应体必须完整")
	assert.Equal(t, float64(len(body)), result.Size, "Size 记录真实体积，不受截断影响")
}

func TestBuildRequestResultTruncatesLargeBody(t *testing.T) {
	withDetailBodyLimit(t, 64)

	body := strings.Repeat("健", 100) // 每个汉字 3 字节，共 300 字节
	result := BuildRequestResult(&Response{StatusCode: 200, Body: []byte(body)}, nil)

	assert.LessOrEqual(t, len(result.ResponseBody), 64)
	assert.True(t, strings.HasSuffix(result.ResponseBody, truncateMarker), "截断后应带标记")
	assert.NotContains(t, result.ResponseBody, "\ufffd", "不能切出半个汉字")
	assert.Equal(t, float64(len(body)), result.Size)
}

func TestBuildRequestResultUnlimited(t *testing.T) {
	withDetailBodyLimit(t, 0)

	body := strings.Repeat("x", 1024)
	result := BuildRequestResult(&Response{StatusCode: 200, Body: []byte(body)}, nil)

	assert.Equal(t, body, result.ResponseBody, "上限为 0 表示不截断")
}
