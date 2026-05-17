/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:10:00
 * @FilePath: \go-stress\verify\jsoncompare_test.go
 * @Description: JSON 结构对比断言的单元测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package verify

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kamalyes/go-stress/internal/config"
)

// decodeAny 把 JSON 文本解析成通用值
func decodeAny(t *testing.T, raw string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("解析 JSON 失败: %v", err)
	}
	return v
}

func TestCompareJSONStrict(t *testing.T) {
	cases := []struct {
		name     string
		expected string
		actual   string
		wantDiff []string // 期望消息里包含的片段
	}{
		{
			name:     "完全一致",
			expected: `{"code":0,"data":{"list":[1,2],"name":"a"}}`,
			actual:   `{"code":0,"data":{"list":[1,2],"name":"a"}}`,
		},
		{
			name:     "整型与浮点同值",
			expected: `{"code":1}`,
			actual:   `{"code":1.0}`,
		},
		{
			name:     "字段缺失",
			expected: `{"code":0,"data":{"name":"a"}}`,
			actual:   `{"code":0,"data":{}}`,
			wantDiff: []string{"$.data.name", "不存在"},
		},
		{
			name:     "多出字段",
			expected: `{"code":0}`,
			actual:   `{"code":0,"extra":true}`,
			wantDiff: []string{"$.extra", "多出"},
		},
		{
			name:     "值不一致",
			expected: `{"code":0}`,
			actual:   `{"code":7}`,
			wantDiff: []string{"$.code", "期望 0", "实际 7"},
		},
		{
			name:     "数组长度不一致",
			expected: `{"list":[1,2]}`,
			actual:   `{"list":[1]}`,
			wantDiff: []string{"$.list", "数组长度", "$.list[1]"},
		},
		{
			name:     "类型不一致",
			expected: `{"data":{"a":1}}`,
			actual:   `{"data":[1]}`,
			wantDiff: []string{"$.data", "期望 object"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var diffs []string
			compareJSON(decodeAny(t, tc.expected), decodeAny(t, tc.actual), true, "$", &diffs)

			if len(tc.wantDiff) == 0 {
				if len(diffs) != 0 {
					t.Fatalf("期望无差异，实际: %v", diffs)
				}
				return
			}
			msg := formatJSONDiffs(diffs)
			for _, want := range tc.wantDiff {
				if !strings.Contains(msg, want) {
					t.Fatalf("差异消息缺少 %q: %s", want, msg)
				}
			}
		})
	}
}

func TestCompareJSONSubset(t *testing.T) {
	// 期望只声明关键字段：响应多出的字段不应算差异
	var diffs []string
	compareJSON(
		decodeAny(t, `{"code":0,"data":{"name":"a"}}`),
		decodeAny(t, `{"code":0,"data":{"name":"a","extra":1},"trace":"x"}`),
		false, "$", &diffs,
	)
	if len(diffs) != 0 {
		t.Fatalf("子集模式不应报多出字段: %v", diffs)
	}

	// 但期望里声明的字段必须存在且相等
	diffs = nil
	compareJSON(
		decodeAny(t, `{"code":0,"data":{"name":"a"}}`),
		decodeAny(t, `{"code":0,"data":{}}`),
		false, "$", &diffs,
	)
	if len(diffs) == 0 || !strings.Contains(formatJSONDiffs(diffs), "$.data.name") {
		t.Fatalf("子集模式应报出缺失字段: %v", diffs)
	}
}

func verifierFor(t *testing.T, verifyType VerifyType, expect any) *HTTPVerifier {
	t.Helper()
	return NewHTTPVerifier(&config.VerifyConfig{Type: verifyType, Expect: expect})
}

func TestVerifyJSONEqual(t *testing.T) {
	v := verifierFor(t, VerifyTypeJSONEqual, `{"code":0}`)

	ok, err := v.Verify(&Response{StatusCode: 200, Body: []byte(`{"code":0}`)})
	if !ok || err != nil {
		t.Fatalf("结构一致应通过: ok=%v err=%v", ok, err)
	}

	ok, err = v.Verify(&Response{StatusCode: 200, Body: []byte(`{"code":1}`)})
	if ok || err == nil || !strings.Contains(err.Error(), "$.code") {
		t.Fatalf("值不一致应失败且带路径: ok=%v err=%v", ok, err)
	}
}

func TestVerifyJSONSubsetAcceptsExtraFields(t *testing.T) {
	// 结构化 expect（YAML 场景）同样支持
	v := verifierFor(t, VerifyTypeJSONSubset, map[string]any{
		"code": 0,
		"data": map[string]any{"name": "a"},
	})

	ok, err := v.Verify(&Response{
		StatusCode: 200,
		Body:       []byte(`{"code":0,"data":{"name":"a","extra":1},"trace":"x"}`),
	})
	if !ok || err != nil {
		t.Fatalf("子集匹配应通过: ok=%v err=%v", ok, err)
	}
}

func TestVerifyJSONStructureRejectsInvalidExpect(t *testing.T) {
	v := verifierFor(t, VerifyTypeJSONEqual, `{not json}`)
	ok, err := v.Verify(&Response{StatusCode: 200, Body: []byte(`{"code":0}`)})
	if ok || err == nil || !strings.Contains(err.Error(), "expect") {
		t.Fatalf("非法 expect 应失败并说明原因: ok=%v err=%v", ok, err)
	}
}

func TestVerifyJSONStructureRejectsNonJSONBody(t *testing.T) {
	v := verifierFor(t, VerifyTypeJSONEqual, `{"code":0}`)
	ok, err := v.Verify(&Response{StatusCode: 200, Body: []byte(`oops`)})
	if ok || err == nil || !strings.Contains(err.Error(), "合法 JSON") {
		t.Fatalf("非 JSON 响应应失败: ok=%v err=%v", ok, err)
	}
}
