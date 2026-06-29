/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:20:10
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:20:10
 * @FilePath: \go-stress\pkg\statistics\failure_samples_test.go
 * @Description: 失败样本截断测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

// TestTruncateBytesKeepsShort 未超限原样返回
func TestTruncateBytesKeepsShort(t *testing.T) {
	assert.Equal(t, "abc", truncateBytes("abc", 3))
	assert.Equal(t, "", truncateBytes("", 8))
}

// TestTruncateBytesASCII 纯 ASCII 按字节上限截断并加省略号
func TestTruncateBytesASCII(t *testing.T) {
	assert.Equal(t, "abcd...", truncateBytes("abcdefgh", 4))
}

// TestTruncateBytesRuneBoundary 截断点落在汉字中间时退到字符边界，结果仍是合法 UTF-8
func TestTruncateBytesRuneBoundary(t *testing.T) {
	body := `{"items":[{"name":"商品-1"},{"name":"商品-2"}]}`
	for limit := 1; limit < len(body); limit++ {
		got := truncateBytes(body, limit)
		assert.True(t, utf8.ValidString(got), "limit=%d got=%q", limit, got)
		assert.LessOrEqual(t, len(strings.TrimSuffix(got, "...")), limit)
		assert.True(t, strings.HasPrefix(body, strings.TrimSuffix(got, "...")))
	}
}

// TestTruncateBytesBinary 非 UTF-8 报文仍按字节保留原始前缀
func TestTruncateBytesBinary(t *testing.T) {
	body := string([]byte{0xff, 0xfe, 0x00, 0x01, 0x02, 0x03})
	assert.Equal(t, string([]byte{0xff, 0xfe, 0x00})+"...", truncateBytes(body, 3))
}
