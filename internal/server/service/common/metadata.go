/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\server\service\common\metadata.go
 * @Description: 控制台网关注入的请求元数据键与登录 Cookie 约定
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package common

import "time"

// 网关从 HTTP 请求注入到 gRPC 元数据的键：鉴权、审计与 Cookie 属性需要原始请求信息
//
// [EN] Metadata keys injected by the gateway from the HTTP request; auth, audit and cookie
// [EN] attributes need the original request details.
const (
	MetadataAuthToken     = "x-gs-auth-token"
	MetadataRequestMethod = "x-gs-request-method"
	MetadataRequestPath   = "x-gs-request-path"
	MetadataRemoteAddr    = "x-gs-remote-addr"
	MetadataTLS           = "x-gs-tls"
)

// TokenCookieName 登录后写入的会话 Cookie 名
//
// [EN] Name of the session cookie written after login.
const TokenCookieName = "gs_token"

// TokenCookieMaxAge 登录 Cookie 有效期
//
// [EN] Lifetime of the login cookie.
const TokenCookieMaxAge = 7 * 24 * time.Hour
