package statistics

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// 历史报告里是旧图标：替换而不是追加，避免一个页面出现两个 icon
func TestWithFaviconReplacesOldIcon(t *testing.T) {
	html := `<html><head><link rel="icon" href="data:image/svg+xml,old"></head><body></body></html>`
	out := WithFavicon(html)

	assert.Contains(t, out, "GS%3C/text")
	assert.NotContains(t, out, "data:image/svg+xml,old")
	assert.Equal(t, 1, strings.Count(out, `rel="icon"`))
}

// 没有 icon 的页面插到 </head> 前
func TestWithFaviconInjectsWhenMissing(t *testing.T) {
	out := WithFavicon("<html><head></head><body></body></html>")

	assert.Contains(t, out, "GS%3C/text")
	assert.True(t, strings.Index(out, `rel="icon"`) < strings.Index(out, "</head>"))
}
