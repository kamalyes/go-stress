/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\mcp\remote_tools.go
 * @Description: 远程 MCP 工具同步与接口：工具发现后以 remote__<server>__<tool> 注册，带超时与审批
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package mcp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/mcp/core"
	"github.com/kamalyes/go-stress/internal/mcp/remote"
)

// remoteToolPrefix 远程工具统一前缀
const remoteToolPrefix = "remote__"

// RemoteStore 返回远程 MCP 配置存储
func (s *Server) RemoteStore() *remote.Store {
	if s.remoteStore == nil {
		s.remoteStore = remote.NewStore(remote.DefaultPath())
	}
	return s.remoteStore
}

// SetRemoteStore 注入远程 MCP 配置存储（测试与自定义路径用）
func (s *Server) SetRemoteStore(store *remote.Store) { s.remoteStore = store }

// remoteToolName 远程工具注册名
func remoteToolName(serverName, toolName string) string {
	return remoteToolPrefix + serverName + "__" + toolName
}

// ReloadRemoteTools 重新发现并注册全部启用的远程 MCP 工具
//
// 单个远程服务不可用时只记录 LastError，不影响本地工具与其它远程服务
//
// [EN] Re-discovers and registers tools from all enabled remote MCP servers.
func (s *Server) ReloadRemoteTools(ctx context.Context) {
	store := s.RemoteStore()
	// 先摘掉旧的远程工具，避免禁用或删除后残留
	for _, name := range s.reg.Names() {
		if strings.HasPrefix(name, remoteToolPrefix) {
			s.reg.Remove(name)
		}
	}
	for _, server := range store.List() {
		if !server.Enabled {
			continue
		}
		syncCtx, cancel := context.WithTimeout(ctx, time.Duration(serverTimeoutSeconds(server))*time.Second)
		tools, err := remote.Discover(syncCtx, server)
		cancel()
		store.SetTools(server.Name, tools, err)
		if err != nil {
			s.log.WarnKV("远程 MCP 工具发现失败", "server", server.Name, "error", err)
			continue
		}
		for _, tool := range tools {
			serverCopy := server
			toolCopy := tool
			description := toolCopy.Description
			annotations := map[string]any{
				"title":           toolCopy.Name,
				"readOnlyHint":    toolCopy.ReadOnly,
				"destructiveHint": !toolCopy.ReadOnly,
				"idempotentHint":  toolCopy.ReadOnly,
				"openWorldHint":   true,
			}
			if toolCopy.ReadOnly {
				description = "[远程只读] " + description
			}
			s.reg.Add(&core.Tool{
				Name:        remoteToolName(serverCopy.Name, toolCopy.Name),
				Title:       toolCopy.Name,
				Description: description,
				InputSchema: toolCopy.InputSchema,
				Annotations: annotations,
				Call: func(callCtx context.Context, args json.RawMessage) (any, error) {
					text, isErr, callErr := remote.Call(callCtx, serverCopy, toolCopy.Name, args)
					if callErr != nil {
						return nil, callErr
					}
					if isErr {
						return nil, &remoteToolError{message: text}
					}
					return text, nil
				},
			})
		}
	}
}

// remoteToolError 远程工具自身报错：让模型能看到原文
type remoteToolError struct{ message string }

// Error 实现 error 接口
func (e *remoteToolError) Error() string { return e.message }

// serverTimeoutSeconds 服务超时秒数，0 时按默认 15 秒
func serverTimeoutSeconds(server remote.Server) int {
	if server.TimeoutSeconds > 0 {
		return server.TimeoutSeconds
	}
	return 15
}

// HandleRemoteMCP GET 列表 / POST 新增或更新 / DELETE 删除远程 MCP 服务
func (s *Server) HandleRemoteMCP(w http.ResponseWriter, r *http.Request) {
	store := s.RemoteStore()
	switch r.Method {
	case http.MethodGet:
		servers := store.List()
		views := make([]remote.View, 0, len(servers))
		for _, server := range servers {
			views = append(views, server.View())
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"servers": views})
	case http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
			return
		}
		var input struct {
			remote.Server
			Enabled *bool `json:"enabled"`
		}
		if err := json.Unmarshal(body, &input); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败: " + err.Error()})
			return
		}
		if input.Enabled != nil {
			input.Server.Enabled = *input.Enabled
		}
		if err := ValidateRemoteEndpoint(input.Server.URL); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		saved, err := store.Upsert(input.Server)
		if err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		s.ReloadRemoteTools(r.Context())
		latest, _ := store.Get(saved.Name)
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "server": latest.View()})
	case http.MethodDelete:
		name := strings.TrimSpace(r.URL.Query().Get("name"))
		if name == "" {
			body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			var input struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(body, &input) == nil {
				name = strings.TrimSpace(input.Name)
			}
		}
		if err := store.Delete(name); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		s.ReloadRemoteTools(r.Context())
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET / POST / DELETE"})
	}
}

// HandleRemoteMCPTest POST /api/v1/mcp/remote/test：测试连接并返回发现的工具
//
// 支持传 name（用已保存配置）或直接传 url/token 测新配置
func (s *Server) HandleRemoteMCPTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 POST"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
		return
	}
	var input struct {
		Name           string `json:"name"`
		URL            string `json:"url"`
		Token          string `json:"token"`
		TimeoutSeconds int    `json:"timeout_seconds"`
	}
	if err := json.Unmarshal(body, &input); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败: " + err.Error()})
		return
	}
	server := remote.Server{
		Name:           input.Name,
		URL:            strings.TrimSpace(input.URL),
		Token:          input.Token,
		TimeoutSeconds: input.TimeoutSeconds,
	}
	if server.URL == "" {
		stored, ok := s.RemoteStore().Get(input.Name)
		if !ok {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "远程服务不存在: " + input.Name})
			return
		}
		server = stored
	}
	if err := ValidateRemoteEndpoint(server.URL); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	started := time.Now()
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(serverTimeoutSeconds(server))*time.Second)
	defer cancel()
	tools, err := remote.Discover(ctx, server)
	if err != nil {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"ok":         false,
			"error":      err.Error(),
			"latency_ms": time.Since(started).Milliseconds(),
		})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"tools":      tools,
		"count":      len(tools),
		"latency_ms": time.Since(started).Milliseconds(),
	})
}
