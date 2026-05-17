/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-20 00:00:00
 * @FilePath: \go-stress\config\token_test.go
 * @Description: 令牌续期配置：默认值、触发判定与链路校验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTokenTriggeredDefaultsTo401(t *testing.T) {
	token := &TokenConfig{APIs: []string{"login"}}
	assert.True(t, token.Triggered(401))
	assert.False(t, token.Triggered(200))
	assert.False(t, token.Triggered(403), "默认只认 401，403 是权限问题而不是会话过期")

	custom := &TokenConfig{APIs: []string{"login"}, TriggerStatus: []int{401, 403}}
	assert.True(t, custom.Triggered(403))
}

func TestTokenMaxRefreshDefaultAndZeroMeansOne(t *testing.T) {
	assert.Equal(t, 1, (&TokenConfig{}).MaxRefreshOrDefault())
	assert.Equal(t, 3, (&TokenConfig{MaxRefresh: 3}).MaxRefreshOrDefault())
	// 0 与负数都回落到 1：配了续期却没有额度等于没配，容易被误读成「关掉了」
	assert.Equal(t, 1, (&TokenConfig{MaxRefresh: -1}).MaxRefreshOrDefault())
}

func TestTokenValidateRejectsUnknownAPI(t *testing.T) {
	apis := []APIConfig{{Name: "login"}, {Name: "me"}}
	err := (&TokenConfig{APIs: []string{"login", "refresh"}}).Validate(apis)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "refresh", "错误信息要点名写错的那个 API")
}

func TestTokenValidateRejectsEmptyAndDuplicate(t *testing.T) {
	apis := []APIConfig{{Name: "login"}}
	require.Error(t, (&TokenConfig{}).Validate(apis))
	require.Error(t, (&TokenConfig{APIs: []string{"login", "login"}}).Validate(apis))
	require.Error(t, (&TokenConfig{APIs: []string{""}}).Validate(apis))
	require.NoError(t, (&TokenConfig{APIs: []string{"login"}}).Validate(apis))
}

func TestTokenValidateRejectsIllegalStatus(t *testing.T) {
	apis := []APIConfig{{Name: "login"}}
	err := (&TokenConfig{APIs: []string{"login"}, TriggerStatus: []int{99}}).Validate(apis)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "99")
}

func TestTokenNilSafe(t *testing.T) {
	var token *TokenConfig
	assert.False(t, token.Enabled())
	assert.False(t, token.Triggered(401))
	assert.False(t, token.IsChainAPI("login"))
	assert.NoError(t, token.Validate(nil))
}
