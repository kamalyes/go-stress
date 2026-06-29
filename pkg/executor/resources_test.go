/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 02:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 02:20:00
 * @FilePath: \go-stress\executor\resources_test.go
 * @Description: 内嵌资源发现测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"testing"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
)

const resourcePage = `<!DOCTYPE html><html><head>
<link rel="stylesheet" href="/css/app.css">
<link rel="icon" href="favicon.ico">
<link rel="canonical" href="/canonical">
<link rel="preload" href="/font.woff2" as="font">
<script src="/js/app.js"></script>
<script>inline()</script>
</head><body background="/bg.png">
<img src="img/a.png"><img src="img/a.png#dup"><img src="data:image/png;base64,AAAA">
<img src="https://cdn.example.net/lib.js">
<a href="/not-a-resource">link</a>
<input type="image" src="/btn.png"><input type="text" src="/no.png">
<video src="/v.mp4" poster="/poster.jpg"></video>
<iframe src="//shop.test/frame.html"></iframe>
<img src="javascript:void(0)"><img src="">
</body></html>`

func TestDiscoverResources(t *testing.T) {
	cfg := &config.EmbeddedResourcesConfig{Max: 100}
	got := discoverResources([]byte(resourcePage), "http://shop.test/p/index.html", cfg)
	assert.Equal(t, []string{
		"http://shop.test/css/app.css",
		"http://shop.test/p/favicon.ico",
		"http://shop.test/font.woff2",
		"http://shop.test/js/app.js",
		"http://shop.test/bg.png",
		"http://shop.test/p/img/a.png",
		"http://shop.test/btn.png",
		"http://shop.test/v.mp4",
		"http://shop.test/poster.jpg",
		"http://shop.test/frame.html",
	}, got)

	all := discoverResources([]byte(resourcePage), "http://shop.test/p/index.html", &config.EmbeddedResourcesConfig{Max: 100, AllHosts: true})
	assert.Contains(t, all, "https://cdn.example.net/lib.js")

	filtered := discoverResources([]byte(resourcePage), "http://shop.test/", &config.EmbeddedResourcesConfig{
		Max: 100, Include: `\.(css|js|png)$`, Exclude: `bg\.png`})
	assert.Equal(t, []string{"http://shop.test/css/app.css", "http://shop.test/js/app.js",
		"http://shop.test/img/a.png", "http://shop.test/btn.png"}, filtered)

	capped := discoverResources([]byte(resourcePage), "http://shop.test/", &config.EmbeddedResourcesConfig{Max: 2})
	assert.Len(t, capped, 2)
}

func TestDiscoverResourcesBaseHref(t *testing.T) {
	page := `<html><head><base href="https://static.shop.test/v2/"></head><body><img src="a.png"></body></html>`
	got := discoverResources([]byte(page), "https://static.shop.test/index.html", &config.EmbeddedResourcesConfig{Max: 10})
	assert.Equal(t, []string{"https://static.shop.test/v2/a.png"}, got)
}

func TestIsHTMLResponse(t *testing.T) {
	assert.True(t, isHTMLResponse(&Response{Headers: map[string]string{"Content-Type": "text/html; charset=utf-8"}}))
	assert.False(t, isHTMLResponse(&Response{Headers: map[string]string{"content-type": "application/json"}, Body: []byte("<x>")}))
	assert.True(t, isHTMLResponse(&Response{Body: []byte("  <!DOCTYPE html>")}))
	assert.False(t, isHTMLResponse(&Response{Body: []byte(`{"a":1}`)}))
}

func TestResourceHeaders(t *testing.T) {
	h := resourceHeaders(map[string]string{"Cookie": "s=1", "Content-Type": "application/json", "accept": "application/json",
		"If-None-Match": `"page"`, "If-Modified-Since": "Sat, 26 Dec 2026 00:00:00 GMT"}, "http://a/")
	assert.Equal(t, map[string]string{"Cookie": "s=1", "Referer": "http://a/", "Accept": "*/*"}, h)
}
