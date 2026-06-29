/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\cli_api_test.go
 * @Description: 终端会话出口单测：显式角色分发与角色清单
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunSessionWithOptionsUnknownRole(t *testing.T) {
	service := newTestService()
	events := make([]Event, 0, 2)
	err := service.RunSessionWithOptions(context.Background(),
		[]Turn{{Role: "user", Content: "看看代码"}}, "", "nope", func(event Event) {
			events = append(events, event)
		})
	require.NoError(t, err)
	require.NotEmpty(t, events)
	assert.Equal(t, "error", events[0].Type)
	assert.Contains(t, events[0].Message, "未知角色")
}

func TestAgentsExposeBuiltinRoles(t *testing.T) {
	service := newTestService()
	roles := service.Agents()
	require.NotEmpty(t, roles)
	role, ok := service.FindAgent("explore")
	require.True(t, ok)
	assert.Equal(t, "explore", role.Name)
	assert.NotEmpty(t, role.SystemPrompt)
}
