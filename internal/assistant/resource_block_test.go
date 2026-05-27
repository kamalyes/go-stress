/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\resource_block_test.go
 * @Description: 资源库召回注入测试：自然语言命中与来源引用
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/assistant/resource"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
)

func TestResourceBlockInjectsCitations(t *testing.T) {
	service := New(Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	service.resources = resource.NewStore("")

	block := service.resourceBlock("登录 token 依赖链 模板")
	assert.Contains(t, block, "[资源:templates/login-chain.yaml]")
	assert.Contains(t, block, "压测资源库")

	assert.Empty(t, service.resourceBlock(""))
	assert.Empty(t, service.resourceBlock("zzzz qqqq wwww"))
}
