/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\app\server\auth_token_test.go
 * @Description: 单令牌鉴权单测：校验、登录换 Cookie、Cookie 访问与退出
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/internal/distributed/master"
	"github.com/kamalyes/go-stress/internal/server/service"
	"github.com/kamalyes/go-stress/pkg/logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newAuthTestConsole 构造带指定令牌配置的控制台
func newAuthTestConsole(t *testing.T, token string, strict bool) *consoleServer {
	t.Helper()
	log := logger.New()
	m, err := master.NewMaster(&common.MasterConfig{
		ArtifactDir: t.TempDir(), APIToken: token, APIStrict: strict,
	}, log)
	require.NoError(t, err)
	store := coretestcase.NewStore(t.TempDir(), log)
	svc := service.New(service.Deps{Logger: log, Cases: store, APIToken: token})
	console, err := newConsole(m, 0, log, svc, nil, nil, t.TempDir(), nil, nil)
	require.NoError(t, err)
	return console
}

// TestAuthVerifyWithoutToken 未配置令牌时校验接口返回 auth_required=false 且接口放行
func TestAuthVerifyWithoutToken(t *testing.T) {
	console := newAuthTestConsole(t, "", false)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/verify", nil)
	rec := httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"auth_required":false`)

	req = httptest.NewRequest(http.MethodGet, "/api/v1/cases", nil)
	rec = httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
}

// TestAuthTokenLoginCookieFlow 令牌登录写 Cookie，随后 Cookie 可访问受保护接口，退出后失效
func TestAuthTokenLoginCookieFlow(t *testing.T) {
	console := newAuthTestConsole(t, "s3cret-token", true)

	// 未带令牌：严格模式下直接 401
	req := httptest.NewRequest(http.MethodGet, "/api/v1/cases", nil)
	rec := httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	// verify 未登录返回 401
	req = httptest.NewRequest(http.MethodGet, "/api/v1/auth/verify", nil)
	rec = httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Body.String(), `"message":"unauthorized"`)

	// 错误令牌登录失败
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"token":"wrong"}`))
	rec = httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	// 正确令牌登录成功并写 HttpOnly Cookie
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"token":"s3cret-token"}`))
	rec = httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	cookies := rec.Result().Cookies()
	require.NotEmpty(t, cookies)
	var sessionCookie *http.Cookie
	for _, cookie := range cookies {
		if cookie.Name == tokenCookieName {
			sessionCookie = cookie
		}
	}
	require.NotNil(t, sessionCookie)
	assert.True(t, sessionCookie.HttpOnly)
	assert.Equal(t, "s3cret-token", sessionCookie.Value)

	// 携带 Cookie 访问受保护接口
	req = httptest.NewRequest(http.MethodGet, "/api/v1/cases", nil)
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	// verify 带 Cookie 返回通过
	req = httptest.NewRequest(http.MethodGet, "/api/v1/auth/verify", nil)
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	// Header 令牌同样可用
	req = httptest.NewRequest(http.MethodGet, "/api/v1/cases", nil)
	req.Header.Set("Authorization", "Bearer s3cret-token")
	rec = httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	// 退出清除 Cookie
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	rec = httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	cleared := rec.Result().Cookies()
	require.NotEmpty(t, cleared)
	assert.Less(t, cleared[0].MaxAge, 0)

	// 方法不支持
	req = httptest.NewRequest(http.MethodGet, "/api/v1/auth/login", nil)
	rec = httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)

	req = httptest.NewRequest(http.MethodGet, "/api/v1/auth/logout", nil)
	rec = httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
}

// TestAuthDefaultModeSameOrigin 默认模式：同源读放行，跨域写需令牌
func TestAuthDefaultModeSameOrigin(t *testing.T) {
	console := newAuthTestConsole(t, "s3cret-token", false)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/cases", nil)
	rec := httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	req = httptest.NewRequest(http.MethodPost, "/api/v1/cases", strings.NewReader(`{}`))
	rec = httptest.NewRecorder()
	console.server.Handler.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}
