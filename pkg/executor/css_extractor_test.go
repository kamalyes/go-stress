/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 12:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 12:20:00
 * @FilePath: \go-stress\executor\css_extractor_test.go
 * @Description: CSS 选择器解析与 HTML 提取测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"testing"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const cssTestPage = `<!DOCTYPE html>
<html><head>
<meta name="csrf-token" content="meta-abc">
<title>  登录 页面 </title>
</head><body>
<form id="login" class="auth form-main" action="/login">
  <input type="hidden" name="csrf_token" value="tok-123">
  <input type="text" name="user" value="">
  <div class="row"><span class="price">12.50</span></div>
</form>
<ul id="items">
  <li data-id="a1"><a href="/item/1">第一项</a></li>
  <li data-id="b2"><a href="/item/2">第二项</a></li>
  <li data-id="c3"><a href='/item/3'>第三项</a></li>
</ul>
<a href="/outside">外部</a>
</body></html>`

func TestCSSExtractor(t *testing.T) {
	for _, tc := range []struct {
		name, selector, attr string
		match                int
		want                 string
		fail                 bool
	}{
		{"hidden input value", `input[name=csrf_token]`, "value", 0, "tok-123", false},
		{"quoted attribute value", `input[name="csrf_token"]`, "value", 1, "tok-123", false},
		{"meta content", `meta[name='csrf-token']`, "content", 0, "meta-abc", false},
		{"text collapses whitespace", `title`, "", 0, "登录 页面", false},
		{"id and descendant", `#login .price`, "", 0, "12.50", false},
		{"multiple classes", `form.auth.form-main span`, "", 0, "12.50", false},
		{"child combinator", `ul#items > li > a`, "href", 2, "/item/2", false},
		{"child excludes deeper", `ul > a`, "href", 0, "", true},
		{"document order", `a`, "href", 4, "/outside", false},
		{"prefix match", `li[data-id^=b]`, "data-id", 0, "b2", false},
		{"suffix match", `li[data-id$="3"]`, "data-id", 0, "c3", false},
		{"contains match", `a[href*=item]`, "href", 3, "/item/3", false},
		{"word match", `form[class~=auth]`, "action", 0, "/login", false},
		{"attribute presence", `li[data-id] a`, "", 1, "第一项", false},
		{"comma group in document order", `span.price, title`, "", 1, "登录 页面", false},
		{"universal", `*[type=text]`, "name", 0, "user", false},
		{"empty attribute value is kept", `input[name=user]`, "value", 0, "", false},
		{"not enough matches", `input[type=hidden]`, "value", 2, "", true},
		{"missing attribute", `input[name=csrf_token]`, "data-x", 0, "", true},
		{"no match", `select`, "", 0, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ex, err := NewCSSExtractor(tc.selector, tc.attr, "", tc.match)
			require.NoError(t, err)
			value, err := ex.Extract(&ExtractorContext{Response: &types.Response{Body: []byte(cssTestPage)}})
			if tc.fail {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, value)
		})
	}
}

func TestCSSSelectorInvalid(t *testing.T) {
	for _, sel := range []string{"", "  ", "a:first-child", "li + li", "li ~ li", "[name=", "a >", "> a", "a,,b", "div[", "#", "."} {
		_, err := NewCSSExtractor(sel, "", "", 0)
		assert.Error(t, err, "selector %q", sel)
	}
	_, err := NewCSSExtractor("a", "", "", -1)
	assert.Error(t, err)
}

func TestCSSExtractorFromConfig(t *testing.T) {
	ex, err := createExtractor(config.ExtractorConfig{Name: "csrf", Type: types.ExtractorTypeCSS,
		Selector: "input[name=csrf_token]", Attribute: "value"})
	require.NoError(t, err)
	value, err := ex.Extract(&ExtractorContext{Response: &types.Response{Body: []byte(cssTestPage)}})
	require.NoError(t, err)
	assert.Equal(t, "tok-123", value)
}
