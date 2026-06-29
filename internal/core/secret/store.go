/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 00:00:00
 * @FilePath: \go-stress\distributed\master\secrets.go
 * @Description: 凭证库：在控制台维护用例引用的账号 / 令牌，加密落盘
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package secret

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	repo "github.com/kamalyes/go-stress/internal/repository"
)

const secretsFileName = "secrets.json"

// DefaultFileName 凭证库默认文件名，装配层拼路径时共用
//
// [EN] Default secret store file name shared by the assembly layer.
const DefaultFileName = secretsFileName

// secretKeyPattern 凭证名只允许环境变量风格，保证 {{env "X"}} / {{.Env.X}} 都能引用
var secretKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// envNamespacePattern 模板里的 Env 命名空间写法：{{.Env.TOKEN}}
var envNamespacePattern = regexp.MustCompile(`\{\{\s*\.Env\.([A-Za-z_][A-Za-z0-9_]*)\s*\}\}`)

// SecretMeta 凭证元数据（列表接口只回传这些，不回传明文）
type SecretMeta struct {
	Key         string    `json:"key"`
	Description string    `json:"description,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
	HasValue    bool      `json:"has_value"`
}

// secretRecord 落盘结构：值始终是密文
type secretRecord struct {
	Value       string    `json:"value"`
	Description string    `json:"description,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// SecretStore 凭证存储
//
// 与公共数据源同一个思路：密钥来自 GO_STRESS_CONN_KEY，值始终以密文保存；
// 列表接口不回传明文，控制台只负责写入与覆盖，避免凭证在页面上反复出现
type SecretStore struct {
	docs   repo.Document
	key    []byte
	logger logger.ILogger

	mu    sync.RWMutex
	items map[string]secretRecord
}

// NewSecretStore 创建文件存储的凭证库（单机与单测用）
func NewSecretStore(baseDir string, key []byte, log logger.ILogger) *SecretStore {
	path := ""
	if baseDir != "" {
		path = filepath.Join(baseDir, secretsFileName)
	}
	return newSecretStore(repo.NewFileDocument(path), key, log)
}

// NewDocumentStore 由具体存储实现构造凭证库（装配层按是否配置数据库选择文档实现）
//
// [EN] Builds the secret store from a document implementation chosen by the assembly layer.
func NewDocumentStore(docs repo.Document, key []byte, log logger.ILogger) *SecretStore {
	return newSecretStore(docs, key, log)
}

// newSecretStore 由具体存储实现构造凭证库
func newSecretStore(docs repo.Document, key []byte, log logger.ILogger) *SecretStore {
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	store := &SecretStore{
		docs:   docs,
		key:    key,
		logger: log,
		items:  make(map[string]secretRecord),
	}
	store.load()
	return store
}

// load 读取已保存的凭证
func (s *SecretStore) load() {
	data, err := s.docs.Load(context.Background())
	if err != nil {
		s.logger.WarnKV("读取凭证库失败", "location", s.docs.Location(), "error", err)
		return
	}
	if data == "" {
		return
	}
	var items map[string]secretRecord
	if err := json.Unmarshal([]byte(data), &items); err != nil {
		s.logger.WarnKV("凭证库内容损坏", "location", s.docs.Location(), "error", err)
		return
	}
	s.items = items
}

// List 返回凭证清单（按名称排序，不含明文）
func (s *SecretStore) List() []SecretMeta {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]SecretMeta, 0, len(s.items))
	for name, record := range s.items {
		out = append(out, SecretMeta{
			Key:         name,
			Description: record.Description,
			UpdatedAt:   record.UpdatedAt,
			HasValue:    record.Value != "",
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// Has 凭证是否存在
func (s *SecretStore) Has(name string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.items[name]
	return ok
}

// Set 写入或覆盖凭证
func (s *SecretStore) Set(name, value, description string) (*SecretMeta, error) {
	name = strings.TrimSpace(name)
	if !secretKeyPattern.MatchString(name) {
		return nil, fmt.Errorf("凭证名不合法：仅支持字母、数字与下划线，且不能以数字开头")
	}
	if strings.TrimSpace(value) == "" {
		return nil, fmt.Errorf("凭证值不能为空")
	}
	if len(s.key) == 0 {
		return nil, fmt.Errorf("缺少加密密钥，无法保存凭证")
	}

	sealed, err := config.SealSecret(s.key, value)
	if err != nil {
		return nil, fmt.Errorf("加密凭证失败: %w", err)
	}

	s.mu.Lock()
	s.items[name] = secretRecord{
		Value:       sealed,
		Description: strings.TrimSpace(description),
		UpdatedAt:   time.Now(),
	}
	err = s.persistLocked()
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return &SecretMeta{Key: name, Description: strings.TrimSpace(description), UpdatedAt: time.Now(), HasValue: true}, nil
}

// Delete 删除凭证
func (s *SecretStore) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items[name]; !ok {
		return fmt.Errorf("凭证不存在: %s", name)
	}
	delete(s.items, name)
	return s.persistLocked()
}

// Values 解密全部凭证，供构建任务时注入
func (s *SecretStore) Values() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make(map[string]string, len(s.items))
	for name, record := range s.items {
		if record.Value == "" {
			continue
		}
		if !config.IsSealed(record.Value) {
			// 兼容手工写入的明文文件：下次写入时会自动转成密文
			out[name] = record.Value
			continue
		}
		value, err := config.OpenSecret(s.key, record.Value)
		if err != nil {
			s.logger.WarnKV("凭证解密失败，已跳过", "key", name, "error", err)
			continue
		}
		out[name] = value
	}
	return out
}

// Apply 把凭证套进配置，返回实际替换过的凭证名
//
// 调用方只需给配置：解密、替换与「哪些用上了」的统计都在凭证库里完成，
// HTTP 试跑与控制面 RPC 因此共用同一套注入规则
//
// [EN] Injects secrets into a config and reports which ones were used, so the debug page and the
// [EN] control-plane RPC share one injection rule.
func (s *SecretStore) Apply(cfg *config.Config) []string {
	if s == nil {
		return nil
	}
	return applySecrets(cfg, s.Values())
}

// applySecrets 把配置里的环境变量引用替换成凭证库里的实际值
//
// 为什么在 Master 侧替换而不是让 Slave 读环境变量：凭证只应存在 Master 一处，
// Slave 是横向扩容出来的执行节点，逐台同步环境变量既容易漏配，也会把密钥
// 散布到每台机器上；替换发生在 buildTask 序列化之前，任务配置里就是一次性的
// 实际值（连接信息仍按既有流程加密）
func applySecrets(cfg *config.Config, values map[string]string) []string {
	if cfg == nil || len(values) == 0 {
		return nil
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return nil
	}

	// 先解成通用结构再逐字符串替换：直接在 JSON 字节上做正则会被 \" 转义挡住，
	// 这里只关心「配置里的字符串值」，与 JSON 语法细节无关
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}

	applied := make(map[string]struct{})
	raw = replaceSecretStrings(raw, values, applied)
	if len(applied) == 0 {
		return nil
	}

	data, err = json.Marshal(raw)
	if err != nil {
		return nil
	}
	var out config.Config
	if err := json.Unmarshal(data, &out); err != nil {
		return nil
	}
	*cfg = out

	keys := make([]string, 0, len(applied))
	for name := range applied {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	return keys
}

// replaceSecretStrings 递归替换任意嵌套结构里的凭证模板
func replaceSecretStrings(node any, values map[string]string, applied map[string]struct{}) any {
	switch typed := node.(type) {
	case string:
		return replaceSecretTemplates(typed, values, applied)
	case []any:
		for index := range typed {
			typed[index] = replaceSecretStrings(typed[index], values, applied)
		}
		return typed
	case map[string]any:
		for key := range typed {
			typed[key] = replaceSecretStrings(typed[key], values, applied)
		}
		return typed
	default:
		return node
	}
}

// replaceSecretTemplates 替换字符串里的 {{env "X"}} 与 {{.Env.X}}
func replaceSecretTemplates(text string, values map[string]string, applied map[string]struct{}) string {
	if !strings.Contains(text, "{{") {
		return text
	}
	for _, pattern := range []*regexp.Regexp{envRefPattern, envNamespacePattern} {
		text = pattern.ReplaceAllStringFunc(text, func(match string) string {
			sub := pattern.FindStringSubmatch(match)
			if len(sub) < 2 {
				return match
			}
			value, ok := values[sub[1]]
			if !ok {
				return match
			}
			applied[sub[1]] = struct{}{}
			return value
		})
	}
	return text
}

// persistLocked 覆盖保存；调用方需持有写锁
func (s *SecretStore) persistLocked() error {
	data, err := json.MarshalIndent(s.items, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化凭证失败: %w", err)
	}
	if err := s.docs.Save(context.Background(), string(data)); err != nil {
		return fmt.Errorf("保存凭证失败: %w", err)
	}
	return nil
}
