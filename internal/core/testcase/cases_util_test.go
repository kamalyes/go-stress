/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\core\testcase\cases_util_test.go
 * @Description: 测试 cases_util.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"regexp"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

// TestNewCaseID 前缀 + 16 位十六进制且不重复
func TestNewCaseID(t *testing.T) {
	id := newCaseID("case")
	assert.Regexp(t, regexp.MustCompile(`^case_[0-9a-f]{16}$`), id)
	assert.NotEqual(t, id, newCaseID("case"))
}

// TestCaseFormat 扩展名优先，其次按首字符判断
func TestCaseFormat(t *testing.T) {
	cases := []struct {
		filename, content, want string
	}{
		{"a.JSON", "protocol: http", "json"},
		{"a.yml", `{"a":1}`, "yaml"},
		{"a.yaml", "", "yaml"},
		{"", "  {\"a\":1}", "json"},
		{"a.txt", "protocol: http", "yaml"},
		{"", "", "yaml"},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, caseFormat(tc.filename, tc.content), "%s|%s", tc.filename, tc.content)
	}
}

// TestDefaultEntryName json 用 config.json，其余用默认入口
func TestDefaultEntryName(t *testing.T) {
	assert.Equal(t, "config.json", defaultEntryName("json"))
	assert.Equal(t, "config.yaml", defaultEntryName("yaml"))
	assert.Equal(t, "config.yaml", defaultEntryName(""))
}

// TestNameFromFilename 去目录与扩展名，空名兜底
func TestNameFromFilename(t *testing.T) {
	cases := map[string]string{
		"dir/login.yaml": "login",
		" order.json ":   "order",
		"noext":          "noext",
		"":               "未命名用例",
		"/":              "未命名用例",
		".yaml":          "未命名用例",
		"a.b.yaml":       "a.b",
	}
	for in, want := range cases {
		assert.Equal(t, want, nameFromFilename(in), in)
	}
}

// TestNormalizeAndJoinCaseFolder 统一斜杠、去首尾斜杠，空段跳过
func TestNormalizeAndJoinCaseFolder(t *testing.T) {
	assert.Equal(t, "a/b", normalizeCaseFolder(` \a\b\ `))
	assert.Equal(t, "", normalizeCaseFolder("///"))
	assert.Equal(t, "a/b/c", joinCaseFolder("/a/b/", "c/"))
	assert.Equal(t, "c", joinCaseFolder("", "c"))
	assert.Equal(t, "a", joinCaseFolder("a", " / "))
	assert.Equal(t, "", joinCaseFolder("", ""))
}

// TestNormalizeCaseLevel 只接受 P0~P3，大小写与空白不敏感
func TestNormalizeCaseLevel(t *testing.T) {
	cases := map[string]string{"p0": "P0", " P3 ": "P3", "P4": "", "": "", "high": ""}
	for in, want := range cases {
		assert.Equal(t, want, normalizeCaseLevel(in), in)
	}
}

// TestFirstNonEmptyText 返回去空白后的第一个非空值
func TestFirstNonEmptyText(t *testing.T) {
	assert.Equal(t, "b", firstNonEmptyText(" ", " b ", "c"))
	assert.Equal(t, "", firstNonEmptyText())
}

// TestNormalizeCaseTags 去空白、去重、保序
func TestNormalizeCaseTags(t *testing.T) {
	assert.Nil(t, normalizeCaseTags(nil))
	assert.Equal(t, []string{"冒烟", "回归"}, normalizeCaseTags([]string{" 冒烟", "", "回归", "冒烟 ", "  "}))
	assert.Equal(t, []string{}, normalizeCaseTags([]string{" "}))
}

// TestMissingEnvRefs 只列出未设置的环境变量，去重并排序
func TestMissingEnvRefs(t *testing.T) {
	t.Setenv("GS_TEST_PRESENT", "1")
	content := `token: {{ env "GS_TEST_ZZZ_MISSING" }}
host: {{env "GS_TEST_PRESENT"}}
again: {{ env "GS_TEST_ZZZ_MISSING" }}
other: {{ env "GS_TEST_AAA_MISSING" }}
plain: {{ .env }}`
	assert.Equal(t, []string{"GS_TEST_AAA_MISSING", "GS_TEST_ZZZ_MISSING"}, missingEnvRefs(content))
	assert.Nil(t, missingEnvRefs("protocol: http"))
	assert.Nil(t, missingEnvRefs(`x: {{ env "GS_TEST_PRESENT" }}`))
}

// TestShortTaskID 超过 8 位截断
func TestShortTaskID(t *testing.T) {
	assert.Equal(t, "abc", shortTaskID("abc"))
	assert.Equal(t, "12345678", shortTaskID("12345678"))
	assert.Equal(t, "12345678", shortTaskID("123456789abc"))
}

// TestSortedKeys 键按字典序返回
func TestSortedKeys(t *testing.T) {
	assert.Equal(t, []string{"a", "b", "c"}, sortedKeys(map[string]int{"c": 3, "a": 1, "b": 2}))
	assert.Equal(t, []string{}, sortedKeys(map[string]bool{}))
}

// TestTruncateText 去空白后按字符截断并加省略号
func TestTruncateText(t *testing.T) {
	assert.Equal(t, "abc", truncateText("  abc  ", 3))
	assert.Equal(t, "ab…", truncateText("abcdef", 2))
	assert.Equal(t, "", truncateText("   ", 0))
}

// TestTruncateTextMultibyte 多字节字符不被切断，结果始终是合法 UTF-8
func TestTruncateTextMultibyte(t *testing.T) {
	got := truncateText("中文错误", 3)
	assert.Equal(t, "中文错…", got)
	assert.True(t, utf8.ValidString(got))
	assert.Equal(t, "中文错误", truncateText("中文错误", 4))
	assert.Equal(t, "a中…", truncateText("a中b", 2))
}
