/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\app\server\console_middleware.go
 * @Description: 控制台 HTTP 中间件：请求体上限、CORS、日志与管理 API 鉴权
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/internal/server/service"
)

// maxAPIRequestBody API 请求体上限
//
// 管理面接口全部是 JSON 小报文，任务配置里可能带较大的请求体，留 16MB 足够
// [EN] Default API request body cap; keeps oversized POSTs from exhausting memory.
const maxAPIRequestBody = 16 << 20

// bodyLimitMiddleware 限制 API 请求体大小
//
// [EN] Caps API request body size, with a larger cap for case archive and Swagger imports.
func (hs *consoleServer) bodyLimitMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && strings.HasPrefix(r.URL.Path, "/api/") {
			limit := int64(maxAPIRequestBody)
			// 用例库要收 zip 包与 Swagger 文档，16MB 装不下一个带脚本的仓库快照
			if r.URL.Path == "/api/v1/cases/import" || r.URL.Path == "/api/v1/cases/import-swagger" {
				limit = service.CaseMaxUploadBytes + (8 << 20)
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		next.ServeHTTP(w, r)
	})
}

// requireMethod 校验请求方法；不匹配时写 405 并返回 false
//
// [EN] Validates the HTTP method, replying 405 and returning false on mismatch.
func (hs *consoleServer) requireMethod(w http.ResponseWriter, r *http.Request, methods ...string) bool {
	for _, method := range methods {
		if r.Method == method {
			return true
		}
	}
	http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	return false
}

// corsMiddleware 跨域响应头与预检处理
//
// [EN] CORS headers and preflight handling.
func (hs *consoleServer) corsMiddleware(next http.Handler) http.Handler {
	origins := hs.master.Config().CORSOrigins
	allowAll := len(origins) == 0
	allowed := make(map[string]bool, len(origins))
	for _, o := range origins {
		if o == "*" {
			allowAll = true
		}
		allowed[o] = true
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		switch {
		case allowAll:
			w.Header().Set("Access-Control-Allow-Origin", "*")
		case origin != "" && allowed[origin]:
			// 白名单模式：只回显被允许的来源，并声明响应随 Origin 变化
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Token")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// logMiddleware 请求日志
//
// [EN] Logs HTTP requests with duration.
func (hs *consoleServer) logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		hs.logger.DebugKV("HTTP request",
			"method", r.Method,
			"path", r.URL.Path,
			"duration", time.Since(start))
	})
}

// authMiddleware 管理 API 鉴权
//
// 配置了令牌时：
//   - 严格模式：所有管理接口（含只读）都要求令牌
//   - 默认模式：只读接口与同源浏览器操作放行，跨域/机器写操作必须带令牌
//
// [EN] Management API authentication with strict and same-origin-friendly modes.
func (hs *consoleServer) authMiddleware(next http.Handler) http.Handler {
	cfg := hs.master.Config()
	token := strings.TrimSpace(cfg.APIToken)
	if token == "" {
		return next
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		// 探针、指标、报告产物保持可匿名访问：Prometheus 与分享链接都不便携带令牌
		if path == "/healthz" || path == "/metrics" || strings.HasPrefix(path, "/runs/") {
			next.ServeHTTP(w, r)
			return
		}

		provided := extractToken(r)
		valid := subtle.ConstantTimeCompare([]byte(provided), []byte(token)) == 1

		if !cfg.APIStrict {
			readOnly := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
			sameOrigin := isSameOrigin(r)
			if readOnly || sameOrigin {
				next.ServeHTTP(w, r)
				if !readOnly {
					hs.recordAudit(r, true, "same-origin", "browser")
				}
				return
			}
		}

		if valid {
			next.ServeHTTP(w, r)
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				hs.recordAudit(r, true, "", "token")
			}
			return
		}

		hs.recordAudit(r, false, "invalid or missing token", "anonymous")
		hs.writeJSON(w, http.StatusUnauthorized, map[string]interface{}{
			"error": "unauthorized",
			"hint":  "请在请求头带上 Authorization: Bearer <token> 或 X-API-Token",
		})
	})
}

// extractToken 从请求头取令牌
//
// [EN] Extracts the API token from request headers.
func extractToken(r *http.Request) string {
	if v := r.Header.Get("Authorization"); v != "" {
		if strings.HasPrefix(strings.ToLower(v), "bearer ") {
			return strings.TrimSpace(v[7:])
		}
		return strings.TrimSpace(v)
	}
	return strings.TrimSpace(r.Header.Get("X-API-Token"))
}

// isSameOrigin 浏览器同源请求判定
//
// 同源 fetch 会带 Origin，且与 Host 一致；curl 默认不带 Origin，
// 因此不会被误判为同源写入
// [EN] Reports whether a browser request is same-origin; curl without Origin is not considered so.
func isSameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	return strings.TrimSuffix(strings.TrimPrefix(origin, "http://"), "/") == r.Host ||
		strings.TrimSuffix(strings.TrimPrefix(origin, "https://"), "/") == r.Host
}

// recordAudit 记录一次管理操作
//
// [EN] Records one management operation in the master audit log.
func (hs *consoleServer) recordAudit(r *http.Request, allowed bool, reason, actor string) {
	hs.audit.Add(model.AuditEntry{
		Time:    time.Now(),
		Actor:   actor,
		Action:  r.Method + " " + r.URL.Path,
		Target:  strings.TrimPrefix(r.URL.Path, "/api/v1/"),
		Remote:  r.RemoteAddr,
		Allowed: allowed,
		Reason:  reason,
	})
}

// writeJSON 输出 JSON 响应
//
// [EN] Writes a JSON response.
func (hs *consoleServer) writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		hs.logger.ErrorKV("Failed to encode JSON", "error", err)
	}
}
