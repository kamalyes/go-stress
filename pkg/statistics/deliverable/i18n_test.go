/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\i18n_test.go
 * @Description: 测试 deliverable_i18n.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

import (
	"reflect"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestStringsForLanguageAliases 语言别名、大小写与空白归一，未知语言回落简体
func TestStringsForLanguageAliases(t *testing.T) {
	tests := []struct {
		in        string
		wantLang  string
		wantTitle string
	}{
		{"en", LangEn, "Load Test Report"},
		{"EN-US", LangEn, "Load Test Report"},
		{" en-gb ", LangEn, "Load Test Report"},
		{"zh-TW", LangZhTW, "壓測交付報告"},
		{"zh-Hant", LangZhTW, "壓測交付報告"},
		{"zh-hk", LangZhTW, "壓測交付報告"},
		{"zh-CN", LangZhCN, "压测交付报告"},
		{"", LangZhCN, "压测交付报告"},
		{"ja", LangZhCN, "压测交付报告"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			lang, s := stringsFor(tt.in)
			assert.Equal(t, tt.wantLang, lang)
			assert.Equal(t, tt.wantTitle, s.Title)
		})
	}
}

// fmtVerb 匹配格式化占位符（含字面量 %%，避免误拆）
var fmtVerb = regexp.MustCompile(`%[-+ #0]*[0-9]*(\.[0-9]+)?[a-zA-Z%]`)

// TestStringsForFormatVerbsConsistent 各语言同一文案的占位符序列一致，避免 fmt 错位
func TestStringsForFormatVerbsConsistent(t *testing.T) {
	_, base := stringsFor(LangZhCN)
	bv := reflect.ValueOf(base)
	for _, lang := range []string{LangZhTW, LangEn} {
		_, other := stringsFor(lang)
		ov := reflect.ValueOf(other)
		for i := 0; i < bv.NumField(); i++ {
			if bv.Field(i).Kind() != reflect.String {
				continue
			}
			name := bv.Type().Field(i).Name
			want := verbKinds(bv.Field(i).String())
			got := verbKinds(ov.Field(i).String())
			assert.Equal(t, want, got, "%s 的 %s 占位符与简体不一致", lang, name)
		}
	}
}

// verbKinds 取占位符的动词字母序列，忽略宽度、精度与字面量 %%
func verbKinds(s string) []string {
	var out []string
	for _, m := range fmtVerb.FindAllString(s, -1) {
		if m == "%%" {
			continue
		}
		out = append(out, m[len(m)-1:])
	}
	return out
}

// TestStringsForFixedLineKeys 结论速览、证据、附录等固定行按语言取值，标点随语言走
func TestStringsForFixedLineKeys(t *testing.T) {
	_, cn := stringsFor(LangZhCN)
	_, tw := stringsFor(LangZhTW)
	_, en := stringsFor(LangEn)
	assert.Equal(t, []string{"结论速览", "結論速覽", "Key Takeaways"}, []string{cn.NarrativeSection, tw.NarrativeSection, en.NarrativeSection})
	assert.Equal(t, []string{"目录", "目錄", "Contents"}, []string{cn.TOCHeading, tw.TOCHeading, en.TOCHeading})
	assert.Equal(t, []string{"：", "：", ": "}, []string{cn.Colon, tw.Colon, en.Colon})
	assert.Equal(t, []string{"；", "；", "; "}, []string{cn.FieldSep, tw.FieldSep, en.FieldSep})
	assert.Equal(t, "狀態碼：%d；耗時：%s；trace_id：%s", tw.EvidenceLine)
	assert.Equal(t, "Status %d; duration %s; trace_id %s", en.EvidenceLine)
}
