/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 20:40:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 20:40:00
 * @FilePath: \go-stress\internal\mcp\browser\tools_script_test.go
 * @Description: 测试 tools_script.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBrowserElementExpression(t *testing.T) {
	expression, err := browserElementExpression(3, "")
	require.NoError(t, err)
	assert.Contains(t, expression, `data-gs-ref="3"`)

	expression, err = browserElementExpression(0, `a[href="/x"]`)
	require.NoError(t, err)
	assert.Equal(t, `document.querySelector("a[href=\"/x\"]")`, expression)

	_, err = browserElementExpression(0, "")
	assert.Error(t, err, "既没有 ref 也没有 selector 时必须报错")
}

func TestBrowserSnapshotTemplateRenders(t *testing.T) {
	rendered := fmt.Sprintf(browserSnapshotTemplate, 12, 800)
	assert.Contains(t, rendered, "const maxElements = 12;")
	assert.Contains(t, rendered, "const maxText = 800;")
	assert.NotContains(t, rendered, "%!d", "模板占位符数量必须匹配")
}
