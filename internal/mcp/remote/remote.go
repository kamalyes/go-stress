/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\mcp\remote\remote.go
 * @Description: 远程 MCP 客户端管理：登记远程 Server、发现工具并带超时与鉴权调用
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package remote

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// namePattern 远程服务名：同时作为工具名前缀，必须小写连字符
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// 默认超时与上限
const (
	defaultTimeoutSeconds = 15
	maxTimeoutSeconds     = 120
	maxResponseBytes      = 8 << 20
)

// Tool 远程 MCP 工具定义
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"input_schema,omitempty"`
	ReadOnly    bool           `json:"read_only,omitempty"`
}

// Server 一个远程 MCP Server 配置
type Server struct {
	Name           string `json:"name"`
	URL            string `json:"url"`
	Transport      string `json:"transport,omitempty"` // http（Streamable HTTP，默认）
	Token          string `json:"token,omitempty"`     // 只写不读：接口返回视图时不带原值
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
	Enabled        bool   `json:"enabled"`
	Tools          []Tool `json:"tools,omitempty"`
	LastError      string `json:"last_error,omitempty"`
	LastSyncAt     string `json:"last_sync_at,omitempty"`
}

// View 对外视图：密钥只暴露是否已配置
type View struct {
	Name           string `json:"name"`
	URL            string `json:"url"`
	Transport      string `json:"transport,omitempty"`
	HasToken       bool   `json:"has_token"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	Enabled        bool   `json:"enabled"`
	Tools          []Tool `json:"tools,omitempty"`
	LastError      string `json:"last_error,omitempty"`
	LastSyncAt     string `json:"last_sync_at,omitempty"`
}

// View 生成对外视图
func (s Server) View() View {
	timeout := s.TimeoutSeconds
	if timeout <= 0 {
		timeout = defaultTimeoutSeconds
	}
	return View{
		Name:           s.Name,
		URL:            s.URL,
		Transport:      s.Transport,
		HasToken:       strings.TrimSpace(s.Token) != "",
		TimeoutSeconds: timeout,
		Enabled:        s.Enabled,
		Tools:          s.Tools,
		LastError:      s.LastError,
		LastSyncAt:     s.LastSyncAt,
	}
}

// DefaultPath 远程 MCP 配置文件路径：GO_STRESS_MCP_REMOTE_CONFIG 可覆盖
func DefaultPath() string {
	if path := strings.TrimSpace(os.Getenv("GO_STRESS_MCP_REMOTE_CONFIG")); path != "" {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "mcp-remote.json"
	}
	return filepath.Join(home, ".go-stress", "mcp-remote.json")
}

// Store 远程 MCP 配置存储
type Store struct {
	path string

	mu      sync.RWMutex
	servers map[string]Server
	order   []string
}

// NewStore 创建存储并载入配置；path 为空时只驻留内存
func NewStore(path string) *Store {
	store := &Store{path: strings.TrimSpace(path), servers: map[string]Server{}}
	store.reload()
	return store
}

// reload 从磁盘载入配置；文件不存在视为空
func (s *Store) reload() {
	if s.path == "" {
		return
	}
	data, err := os.ReadFile(s.path)
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return
	}
	var list []Server
	if json.Unmarshal(data, &list) != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, server := range list {
		server.Name = strings.ToLower(strings.TrimSpace(server.Name))
		if server.Name == "" {
			continue
		}
		if _, exists := s.servers[server.Name]; !exists {
			s.order = append(s.order, server.Name)
		}
		s.servers[server.Name] = server
	}
}

// persistLocked 落盘
func (s *Store) persistLocked() error {
	if s.path == "" {
		return nil
	}
	list := make([]Server, 0, len(s.order))
	for _, name := range s.order {
		list = append(list, s.servers[name])
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("创建远程 MCP 配置目录失败: %w", err)
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化远程 MCP 配置失败: %w", err)
	}
	temp := s.path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return fmt.Errorf("写入远程 MCP 配置失败: %w", err)
	}
	if err := os.Rename(temp, s.path); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("保存远程 MCP 配置失败: %w", err)
	}
	return nil
}

// List 返回全部远程服务（含密钥，仅内部使用）
func (s *Store) List() []Server {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Server, 0, len(s.order))
	for _, name := range s.order {
		out = append(out, s.servers[name])
	}
	return out
}

// Get 按名字取服务
func (s *Store) Get(name string) (Server, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	server, ok := s.servers[strings.ToLower(strings.TrimSpace(name))]
	return server, ok
}

// Upsert 校验并保存服务配置；空 token 表示保留原密钥
func (s *Store) Upsert(server Server) (Server, error) {
	server.Name = strings.ToLower(strings.TrimSpace(server.Name))
	if !namePattern.MatchString(server.Name) {
		return Server{}, fmt.Errorf("服务名只允许小写字母、数字与连字符，长度 1-32")
	}
	server.URL = strings.TrimSpace(server.URL)
	parsed, err := url.Parse(server.URL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return Server{}, fmt.Errorf("URL 必须是 http/https 地址")
	}
	transport := strings.ToLower(strings.TrimSpace(server.Transport))
	if transport == "" {
		transport = "http"
	}
	if transport != "http" && transport != "sse" {
		return Server{}, fmt.Errorf("传输方式只支持 http 或 sse")
	}
	server.Transport = transport
	if server.TimeoutSeconds < 0 || server.TimeoutSeconds > maxTimeoutSeconds {
		return Server{}, fmt.Errorf("超时范围 1-%d 秒", maxTimeoutSeconds)
	}
	if server.TimeoutSeconds == 0 {
		server.TimeoutSeconds = defaultTimeoutSeconds
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.servers[server.Name]; ok {
		// 密钥只写不读：未传新值沿用旧密钥
		if strings.TrimSpace(server.Token) == "" {
			server.Token = existing.Token
		}
		server.Tools = existing.Tools
		server.LastError = existing.LastError
		server.LastSyncAt = existing.LastSyncAt
	} else {
		s.order = append(s.order, server.Name)
	}
	s.servers[server.Name] = server
	if err := s.persistLocked(); err != nil {
		return Server{}, err
	}
	return server, nil
}

// Delete 删除服务配置
func (s *Store) Delete(name string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.servers[name]; !ok {
		return fmt.Errorf("远程服务不存在: %s", name)
	}
	delete(s.servers, name)
	kept := make([]string, 0, len(s.order))
	for _, item := range s.order {
		if item != name {
			kept = append(kept, item)
		}
	}
	s.order = kept
	return s.persistLocked()
}

// SetTools 更新服务发现的工具清单与同步状态
func (s *Store) SetTools(name string, tools []Tool, syncErr error) {
	name = strings.ToLower(strings.TrimSpace(name))
	s.mu.Lock()
	defer s.mu.Unlock()
	server, ok := s.servers[name]
	if !ok {
		return
	}
	server.LastSyncAt = time.Now().Format(time.RFC3339)
	if syncErr != nil {
		server.LastError = syncErr.Error()
		server.Tools = nil
	} else {
		server.LastError = ""
		server.Tools = tools
	}
	s.servers[name] = server
	_ = s.persistLocked()
}

// SetEnabled 启停服务
func (s *Store) SetEnabled(name string, enabled bool) error {
	name = strings.ToLower(strings.TrimSpace(name))
	s.mu.Lock()
	defer s.mu.Unlock()
	server, ok := s.servers[name]
	if !ok {
		return fmt.Errorf("远程服务不存在: %s", name)
	}
	server.Enabled = enabled
	s.servers[name] = server
	return s.persistLocked()
}

// rpcClient 远程 MCP JSON-RPC 客户端
type rpcClient struct {
	server Server
	http   *http.Client
	seq    int
}

// newClient 按服务超时构造客户端
func newClient(server Server) *rpcClient {
	timeout := server.TimeoutSeconds
	if timeout <= 0 {
		timeout = defaultTimeoutSeconds
	}
	return &rpcClient{
		server: server,
		http:   &http.Client{Timeout: time.Duration(timeout) * time.Second},
	}
}

// rpcCall 发送一条 JSON-RPC 请求并解析响应；兼容普通 JSON 与 SSE data 行
func (c *rpcClient) rpcCall(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.seq++
	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      c.seq,
		"method":  method,
	}
	if params != nil {
		payload["params"] = params
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.server.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token := strings.TrimSpace(c.server.Token); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接远程 MCP 失败: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("读取远程 MCP 响应失败: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("远程 MCP 返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &envelope); err == nil && (len(envelope.Result) > 0 || envelope.Error != nil) {
		if envelope.Error != nil {
			return nil, fmt.Errorf("远程 MCP 错误 %d: %s", envelope.Error.Code, envelope.Error.Message)
		}
		return envelope.Result, nil
	}
	// SSE 响应：逐行找 data: 里的 JSON-RPC 结果
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 64*1024), maxResponseBytes)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if !strings.HasPrefix(line, "{") {
			continue
		}
		if json.Unmarshal([]byte(line), &envelope) == nil {
			if envelope.Error != nil {
				return nil, fmt.Errorf("远程 MCP 错误 %d: %s", envelope.Error.Code, envelope.Error.Message)
			}
			if len(envelope.Result) > 0 {
				return envelope.Result, nil
			}
		}
	}
	return nil, fmt.Errorf("远程 MCP 响应无法解析")
}

// handshake 初始化并协商协议版本
func (c *rpcClient) handshake(ctx context.Context) error {
	_, err := c.rpcCall(ctx, "initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "go-stress", "version": "1.0"},
	})
	if err != nil {
		return err
	}
	// initialized 通知不需要响应，忽略失败
	_, _ = c.rpcCall(ctx, "notifications/initialized", nil)
	return nil
}

// Discover 连接远程服务并发现工具清单
func Discover(ctx context.Context, server Server) ([]Tool, error) {
	client := newClient(server)
	timeout := server.TimeoutSeconds
	if timeout <= 0 {
		timeout = defaultTimeoutSeconds
	}
	discoverCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	if err := client.handshake(discoverCtx); err != nil {
		return nil, err
	}
	result, err := client.rpcCall(discoverCtx, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Tools []struct {
			Name        string         `json:"name"`
			Description string         `json:"description"`
			InputSchema map[string]any `json:"inputSchema"`
			Annotations struct {
				ReadOnlyHint bool `json:"readOnlyHint"`
			} `json:"annotations"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(result, &payload); err != nil {
		return nil, fmt.Errorf("解析远程工具清单失败: %w", err)
	}
	tools := make([]Tool, 0, len(payload.Tools))
	for _, item := range payload.Tools {
		if strings.TrimSpace(item.Name) == "" {
			continue
		}
		tools = append(tools, Tool{
			Name:        item.Name,
			Description: item.Description,
			InputSchema: item.InputSchema,
			ReadOnly:    item.Annotations.ReadOnlyHint,
		})
	}
	return tools, nil
}

// Call 调用远程工具并返回文本结果；超时由服务配置控制
func Call(ctx context.Context, server Server, toolName string, args json.RawMessage) (string, bool, error) {
	client := newClient(server)
	timeout := server.TimeoutSeconds
	if timeout <= 0 {
		timeout = defaultTimeoutSeconds
	}
	callCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	if err := client.handshake(callCtx); err != nil {
		return "", true, err
	}
	var arguments any
	if len(bytes.TrimSpace(args)) > 0 {
		if err := json.Unmarshal(args, &arguments); err != nil {
			return "", true, fmt.Errorf("远程工具参数解析失败: %w", err)
		}
	}
	result, err := client.rpcCall(callCtx, "tools/call", map[string]any{
		"name":      toolName,
		"arguments": arguments,
	})
	if err != nil {
		return "", true, err
	}
	var payload struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(result, &payload); err != nil {
		return string(result), false, nil
	}
	var texts []string
	for _, item := range payload.Content {
		if item.Text != "" {
			texts = append(texts, item.Text)
		}
	}
	return strings.Join(texts, "\n"), payload.IsError, nil
}
