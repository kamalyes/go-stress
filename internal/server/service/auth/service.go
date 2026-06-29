/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\server\service\auth\service.go
 * @Description: 单令牌鉴权 RPC：校验请求、登录换取 HttpOnly Cookie 与退出
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package auth

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	coreaudit "github.com/kamalyes/go-stress/internal/core/audit"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/internal/server/service/common"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

// Settings 鉴权 RPC 服务构造参数
//
// [EN] Dependencies of the auth RPC service.
type Settings struct {
	Token  string
	Audit  *coreaudit.AuditLog
	Logger logger.ILogger
}

// Service 单令牌鉴权 RPC 服务
//
// [EN] Single-token auth RPC service.
type Service struct {
	consolepb.UnimplementedAuthServiceServer

	token  string
	audit  *coreaudit.AuditLog
	logger logger.ILogger
}

// New 创建鉴权 RPC 服务
//
// [EN] Creates the auth RPC service.
func New(settings Settings) *Service {
	log := settings.Logger
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	return &Service{
		token:  strings.TrimSpace(settings.Token),
		audit:  settings.Audit,
		logger: log,
	}
}

// AuthVerify 校验当前请求是否已通过鉴权
//
// [EN] Verifies whether the current request is authenticated.
func (s *Service) AuthVerify(ctx context.Context, _ *consolepb.AuthVerifyRequest) (*consolepb.AuthVerifyResponse, error) {
	if s.token == "" {
		return &consolepb.AuthVerifyResponse{Ok: true, AuthRequired: false}, nil
	}
	if !s.tokenValid(metadataValue(ctx, common.MetadataAuthToken)) {
		return nil, common.Unauthorized("unauthorized")
	}
	return &consolepb.AuthVerifyResponse{Ok: true, AuthRequired: true}, nil
}

// AuthLogin 用访问令牌换取 HttpOnly Cookie
//
// [EN] Exchanges an access token for an HttpOnly session cookie.
func (s *Service) AuthLogin(ctx context.Context, req *consolepb.AuthLoginRequest) (*consolepb.AuthLoginResponse, error) {
	if s.token == "" {
		return &consolepb.AuthLoginResponse{Ok: true, AuthRequired: false}, nil
	}
	token := strings.TrimSpace(req.GetToken())
	if !s.tokenValid(token) {
		s.recordAudit(ctx, false, "invalid token", "anonymous", "auth.login", "auth/login")
		return nil, common.Unauthorized("令牌无效")
	}
	s.writeCookie(ctx, token, int(common.TokenCookieMaxAge/time.Second))
	s.recordAudit(ctx, true, "login", "token", "auth.login", "auth/login")
	return &consolepb.AuthLoginResponse{Ok: true, AuthRequired: true}, nil
}

// AuthLogout 清除登录 Cookie
//
// [EN] Clears the login cookie.
func (s *Service) AuthLogout(ctx context.Context, _ *consolepb.AuthLogoutRequest) (*consolepb.AuthLogoutResponse, error) {
	s.writeCookie(ctx, "", -1)
	s.recordAudit(ctx, true, "logout", "token", "auth.logout", "auth/logout")
	return &consolepb.AuthLogoutResponse{Ok: true}, nil
}

// tokenValid 常量时间比较令牌
//
// [EN] Constant-time token comparison.
func (s *Service) tokenValid(provided string) bool {
	if s.token == "" {
		return true
	}
	provided = strings.TrimSpace(provided)
	if provided == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(s.token)) == 1
}

// writeCookie 通过响应头元数据写入登录 Cookie
//
// [EN] Writes the login cookie through response header metadata.
func (s *Service) writeCookie(ctx context.Context, value string, maxAge int) {
	cookie := &http.Cookie{
		Name:     common.TokenCookieName,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   metadataValue(ctx, common.MetadataTLS) == "1",
		MaxAge:   maxAge,
	}
	if err := grpc.SetHeader(ctx, metadata.Pairs("set-cookie", cookie.String())); err != nil {
		s.logger.WarnKV("写入登录 Cookie 失败", "error", err)
	}
}

// recordAudit 记录一次鉴权操作
//
// [EN] Records one auth operation in the audit log.
func (s *Service) recordAudit(ctx context.Context, allowed bool, reason, actor, action, target string) {
	if s.audit == nil {
		return
	}
	s.audit.Add(model.AuditEntry{
		Time:    time.Now(),
		Actor:   actor,
		Action:  action,
		Target:  target,
		Remote:  metadataValue(ctx, common.MetadataRemoteAddr),
		Allowed: allowed,
		Reason:  reason,
	})
}

// metadataValue 取请求元数据中的第一个值
//
// [EN] Returns the first value of an incoming metadata key.
func metadataValue(ctx context.Context, key string) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	values := md.Get(key)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}
