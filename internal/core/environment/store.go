/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\environment\store.go
 * @Description: 全局环境配置：集中维护各部署的 host / 公共头 / 变量 / 凭证映射
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package environment

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	repo "github.com/kamalyes/go-stress/internal/repository"
)

const environmentsFileName = "environments.json"

// DefaultFileName 环境配置默认文件名，装配层拼路径时共用
const DefaultFileName = environmentsFileName

// Environment 一个可复用的全局环境（对应 MeterSphere 的环境管理）
//
// host / headers / variables 与 config.EnvironmentConfig 一一对应；
// secrets 存「变量名 → 凭证库键」，构建任务时再替换成凭证的实际值，
// 列表里不会出现密钥明文
type Environment struct {
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Host        string            `json:"host,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Variables   map[string]string `json:"variables,omitempty"`
	Secrets     map[string]string `json:"secrets,omitempty"`
	UpdatedAt   time.Time         `json:"updated_at"`
}

// Store 全局环境配置存储
type Store struct {
	docs   repo.Document
	logger logger.ILogger

	mu    sync.RWMutex
	items map[string]Environment
}

// NewStore 创建文件存储的环境配置（单机与单测用）
func NewStore(baseDir string, log logger.ILogger) *Store {
	path := ""
	if baseDir != "" {
		path = filepath.Join(baseDir, environmentsFileName)
	}
	return NewDocumentStore(repo.NewFileDocument(path), log)
}

// NewDocumentStore 由具体存储实现构造环境配置（装配层按是否配置数据库选择文档实现）
func NewDocumentStore(docs repo.Document, log logger.ILogger) *Store {
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	store := &Store{
		docs:   docs,
		logger: log,
		items:  make(map[string]Environment),
	}
	store.load()
	return store
}

// load 读取已保存的环境配置
func (s *Store) load() {
	data, err := s.docs.Load(context.Background())
	if err != nil {
		s.logger.WarnKV("读取环境配置失败", "location", s.docs.Location(), "error", err)
		return
	}
	if data == "" {
		return
	}
	var items map[string]Environment
	if err := json.Unmarshal([]byte(data), &items); err != nil {
		s.logger.WarnKV("环境配置内容损坏", "location", s.docs.Location(), "error", err)
		return
	}
	for name, item := range items {
		if item.Name == "" {
			item.Name = name
		}
		s.items[name] = item
	}
}

// List 返回环境配置清单（按名称排序）
func (s *Store) List() []Environment {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]Environment, 0, len(s.items))
	for _, item := range s.items {
		out = append(out, cloneEnvironment(item))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Get 读取单个环境配置
func (s *Store) Get(name string) (Environment, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.items[strings.TrimSpace(name)]
	if !ok {
		return Environment{}, false
	}
	return cloneEnvironment(item), true
}

// Save 新增或覆盖环境配置
func (s *Store) Save(input Environment) (*Environment, error) {
	name, err := normalizeName(input.Name)
	if err != nil {
		return nil, err
	}
	host := strings.TrimSpace(input.Host)
	if host != "" && !strings.HasPrefix(host, "http://") && !strings.HasPrefix(host, "https://") &&
		!strings.HasPrefix(host, "{{") {
		return nil, fmt.Errorf("基础地址需以 http:// 或 https:// 开头")
	}
	if len(host) > 0 {
		host = strings.TrimRight(host, "/")
	}

	next := Environment{
		Name:        name,
		Description: strings.TrimSpace(input.Description),
		Host:        host,
		Headers:     normalizePairs(input.Headers),
		Variables:   normalizePairs(input.Variables),
		Secrets:     normalizePairs(input.Secrets),
		UpdatedAt:   time.Now(),
	}

	s.mu.Lock()
	s.items[name] = next
	err = s.persistLocked()
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	out := cloneEnvironment(next)
	return &out, nil
}

// Delete 删除环境配置
func (s *Store) Delete(name string) error {
	name = strings.TrimSpace(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items[name]; !ok {
		return fmt.Errorf("环境不存在: %s", name)
	}
	delete(s.items, name)
	return s.persistLocked()
}

// Environment 提供 config 加载器按名称取全局环境（实现 config.EnvironmentProvider）
//
// 凭证映射不放进 Secrets（那是 ${ENV} 进程环境语义），而是转成 {{env "KEY"}}：
// 由 Master 构建任务时从凭证库取值，Slave 与进程环境都不需要感知明文
func (s *Store) Environment(name string) (config.EnvironmentConfig, bool) {
	if s == nil {
		return config.EnvironmentConfig{}, false
	}
	item, ok := s.Get(name)
	if !ok {
		return config.EnvironmentConfig{}, false
	}
	out := config.EnvironmentConfig{
		Host:    item.Host,
		Headers: item.Headers,
	}
	if len(item.Variables) > 0 || len(item.Secrets) > 0 {
		out.Variables = make(map[string]any, len(item.Variables)+len(item.Secrets))
		for key, value := range item.Variables {
			out.Variables[key] = value
		}
		for key, ref := range item.Secrets {
			ref = strings.TrimSpace(ref)
			if ref == "" {
				continue
			}
			if strings.HasPrefix(ref, "${") {
				if out.Secrets == nil {
					out.Secrets = make(map[string]string)
				}
				out.Secrets[key] = ref
				continue
			}
			out.Variables[key] = fmt.Sprintf(`{{env %q}}`, ref)
		}
	}
	return out, true
}

// EnvironmentNames 已定义的全局环境名（排序后返回）
func (s *Store) EnvironmentNames() []string {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	names := make([]string, 0, len(s.items))
	for name := range s.items {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// persistLocked 覆盖保存；调用方需持有写锁
func (s *Store) persistLocked() error {
	data, err := json.MarshalIndent(s.items, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化环境配置失败: %w", err)
	}
	if err := s.docs.Save(context.Background(), string(data)); err != nil {
		return fmt.Errorf("保存环境配置失败: %w", err)
	}
	return nil
}

// normalizeName 校验环境名：非空、不含路径分隔符与控制字符
func normalizeName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("环境名称不能为空")
	}
	if len([]rune(name)) > 64 {
		return "", fmt.Errorf("环境名称不能超过 64 个字符")
	}
	for _, r := range name {
		if r == '/' || r == '\\' || unicode.IsControl(r) {
			return "", fmt.Errorf("环境名称不能包含 / \\ 或控制字符")
		}
	}
	return name, nil
}

// normalizePairs 清理键值映射：去掉空键与首尾空白
func normalizePairs(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]string, len(src))
	for key, value := range src {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		out[key] = value
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// cloneEnvironment 深拷贝，避免调用方改动影响存储内部状态
func cloneEnvironment(item Environment) Environment {
	out := item
	out.Headers = cloneMap(item.Headers)
	out.Variables = cloneMap(item.Variables)
	out.Secrets = cloneMap(item.Secrets)
	return out
}

func cloneMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]string, len(src))
	for key, value := range src {
		out[key] = value
	}
	return out
}
