/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\distributed\master\api_defs.go
 * @Description: 接口定义层：对齐 MeterSphere v3 的「定义 → 用例」双层结构
 *
 * 定义单独保存（方法/路径/请求参数/认证），用例通过 apis[].ref 引用定义；
 * 定义更新后版本号自增，引用它的用例会被标出「定义有更新」并支持差异对比与同步。
 * 存储复用 documentStore：接了 PostgreSQL 落 ops.documents，单机模式落 JSON 文件。
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package apidef

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	repo "github.com/kamalyes/go-stress/internal/repository"
	"gopkg.in/yaml.v3"
)

// 定义状态：对齐 v3 的接口状态（进行中 / 完成 / 废弃），前端按中文标签展示
const (
	DefStatusUnderway   = "underway"
	DefStatusCompleted  = "completed"
	DefStatusDeprecated = "deprecated"
)

// DefKV 定义里的有序键值行（请求头 / Query / REST 变量共用一个结构）
//
// 定义是给人编辑的表单，顺序有意义；比 map 多一个描述位，展示与导入导出都按行来
type DefKV struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	Description string `json:"description,omitempty"`
}

// APIDefinition 接口定义：一个接口的「长什么样」，不掺任何压测编排信息
type APIDefinition struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	FolderID    string   `json:"folder_id,omitempty"` // 所属目录 ID，空串表示未分组
	Module      string   `json:"module,omitempty"`    // 所属模块（自由文本，对齐 v3 的模块概念）
	Status      string   `json:"status"`              // underway / completed / deprecated
	Protocol    string   `json:"protocol"`            // 目前接口定义只支持 http
	Method      string   `json:"method"`
	Host        string   `json:"host,omitempty"` // 基础地址（可选）：相对路径拼在它后面，对齐压测目标
	Path        string   `json:"path"`           // 路径或完整 URL，REST 占位符用 {id} / {{id}}
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Headers     []DefKV  `json:"headers,omitempty"`
	Query       []DefKV  `json:"query,omitempty"`
	Rest        []DefKV  `json:"rest,omitempty"` // REST 变量的默认值
	BodyType    string   `json:"body_type,omitempty"`
	Body        string   `json:"body,omitempty"`
	AuthType    string   `json:"auth_type,omitempty"` // none / bearer / basic / apikey
	Auth        DefAuth  `json:"auth,omitempty"`
	// Verify / Extractors 随定义一起维护：生成用例时带给用例，之后用例可自行调整
	Verify     []config.VerifyConfig    `json:"verify,omitempty"`
	Extractors []config.ExtractorConfig `json:"extractors,omitempty"`
	// 请求级增强能力：与新建压测任务一一对应，生成用例时直接带给 API
	ThinkTime      *config.ThinkTimeConfig  `json:"think_time,omitempty"`
	PreProcessors  []config.ProcessorConfig `json:"pre_processors,omitempty"`
	PostProcessors []config.ProcessorConfig `json:"post_processors,omitempty"`
	Script         *config.ScriptConfig     `json:"script,omitempty"`
	// 响应定义：v3 新建接口时可选填，主要用于接口文档与后续 Mock
	ResponseStatus int    `json:"response_status,omitempty"`
	ResponseBody   string `json:"response_body,omitempty"`
	// Version 定义版本：每次保存自增，用例以 ref_version 判断是否落后
	Version   int       `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// DefAuth 认证配置：各类型只填对应字段
type DefAuth struct {
	BearerToken string `json:"bearer_token,omitempty"`
	Username    string `json:"username,omitempty"`
	Password    string `json:"password,omitempty"`
	APIKeyName  string `json:"api_key_name,omitempty"`
	APIKeyValue string `json:"api_key_value,omitempty"`
}

// APIDefInput 新建 / 更新定义的入参
type APIDefInput struct {
	Name           string                   `json:"name"`
	FolderID       string                   `json:"folder_id"`
	Module         string                   `json:"module"`
	Status         string                   `json:"status"`
	Method         string                   `json:"method"`
	Host           string                   `json:"host"`
	Path           string                   `json:"path"`
	Description    string                   `json:"description"`
	Tags           []string                 `json:"tags"`
	Headers        []DefKV                  `json:"headers"`
	Query          []DefKV                  `json:"query"`
	Rest           []DefKV                  `json:"rest"`
	BodyType       string                   `json:"body_type"`
	Body           string                   `json:"body"`
	AuthType       string                   `json:"auth_type"`
	Auth           DefAuth                  `json:"auth"`
	Verify         []config.VerifyConfig    `json:"verify"`
	Extractors     []config.ExtractorConfig `json:"extractors"`
	ThinkTime      *config.ThinkTimeConfig  `json:"think_time,omitempty"`
	PreProcessors  []config.ProcessorConfig `json:"pre_processors,omitempty"`
	PostProcessors []config.ProcessorConfig `json:"post_processors,omitempty"`
	Script         *config.ScriptConfig     `json:"script,omitempty"`
	ResponseStatus int                      `json:"response_status"`
	ResponseBody   string                   `json:"response_body"`
}

// DefReference 定义被哪些用例引用（含同步状态）
type DefReference struct {
	CaseID     string `json:"case_id"`
	CaseName   string `json:"case_name"`
	APIName    string `json:"api_name"`
	RefVersion int    `json:"ref_version"`
	DefVersion int    `json:"def_version"`
	Stale      bool   `json:"stale"`
}

// APIDefStore 接口定义存储：整份 JSON 文档持久化（ops.documents 或本地文件）
type APIDefStore struct {
	mu     sync.RWMutex
	docs   repo.Document
	logger logger.ILogger
	items  map[string]*APIDefinition
}

// NewAPIDefStore 创建定义存储
func NewAPIDefStore(docs repo.Document, log logger.ILogger) *APIDefStore {
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	store := &APIDefStore{
		docs:   docs,
		logger: log,
		items:  make(map[string]*APIDefinition),
	}
	store.load()
	return store
}

// load 启动时载入定义
func (s *APIDefStore) load() {
	if s.docs == nil {
		return
	}
	data, err := s.docs.Load(context.Background())
	if err != nil {
		s.logger.WarnKV("读取接口定义失败", "location", s.docs.Location(), "error", err)
		return
	}
	if data == "" {
		return
	}
	var items map[string]*APIDefinition
	if err := json.Unmarshal([]byte(data), &items); err != nil {
		s.logger.WarnKV("接口定义内容损坏", "location", s.docs.Location(), "error", err)
		return
	}
	for id, def := range items {
		if def == nil || id == "" {
			continue
		}
		s.items[id] = def
	}
	s.logger.InfoKV("接口定义已载入", "location", s.docs.Location(), "count", len(s.items))
}

// persistLocked 落盘（调用方持锁）
func (s *APIDefStore) persistLocked() error {
	if s.docs == nil {
		return fmt.Errorf("定义存储未初始化")
	}
	data, err := json.Marshal(s.items)
	if err != nil {
		return err
	}
	return s.docs.Save(context.Background(), string(data))
}

// List 全部定义，按模块与名称排序
func (s *APIDefStore) List() []*APIDefinition {
	s.mu.RLock()
	out := make([]*APIDefinition, 0, len(s.items))
	for _, def := range s.items {
		cp := *def
		out = append(out, &cp)
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Module != out[j].Module {
			return out[i].Module < out[j].Module
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Get 查询单个定义
func (s *APIDefStore) Get(id string) (*APIDefinition, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	def, ok := s.items[id]
	if !ok {
		return nil, false
	}
	cp := *def
	return &cp, true
}

// Create 新建定义（初始版本号 1）
func (s *APIDefStore) Create(in APIDefInput) (*APIDefinition, error) {
	if err := validateDefInput(&in); err != nil {
		return nil, err
	}
	now := time.Now()
	def := &APIDefinition{
		ID:             newEntityID("def"),
		Name:           strings.TrimSpace(in.Name),
		FolderID:       strings.TrimSpace(in.FolderID),
		Module:         strings.TrimSpace(in.Module),
		Status:         normalizeDefStatus(in.Status),
		Protocol:       "http",
		Method:         strings.ToUpper(strings.TrimSpace(in.Method)),
		Host:           strings.TrimRight(strings.TrimSpace(in.Host), "/"),
		Path:           strings.TrimSpace(in.Path),
		Description:    strings.TrimSpace(in.Description),
		Tags:           normalizeTags(in.Tags),
		Headers:        cleanDefKV(in.Headers),
		Query:          cleanDefKV(in.Query),
		Rest:           cleanDefKV(in.Rest),
		BodyType:       normalizeDefBodyType(in.BodyType),
		Body:           strings.TrimSpace(in.Body),
		AuthType:       normalizeDefAuthType(in.AuthType),
		Auth:           in.Auth,
		Verify:         in.Verify,
		Extractors:     in.Extractors,
		ThinkTime:      in.ThinkTime,
		PreProcessors:  in.PreProcessors,
		PostProcessors: in.PostProcessors,
		Script:         in.Script,
		ResponseStatus: in.ResponseStatus,
		ResponseBody:   strings.TrimSpace(in.ResponseBody),
		Version:        1,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items[def.ID] = def
	if err := s.persistLocked(); err != nil {
		delete(s.items, def.ID)
		return nil, err
	}
	return def, nil
}

// Update 更新定义：版本号自增，引用旧版本的用例据此提示同步
func (s *APIDefStore) Update(id string, in APIDefInput) (*APIDefinition, error) {
	if err := validateDefInput(&in); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	def, ok := s.items[id]
	if !ok {
		return nil, fmt.Errorf("接口定义不存在: %s", id)
	}
	def.Name = strings.TrimSpace(in.Name)
	def.FolderID = strings.TrimSpace(in.FolderID)
	def.Module = strings.TrimSpace(in.Module)
	def.Status = normalizeDefStatus(in.Status)
	def.Method = strings.ToUpper(strings.TrimSpace(in.Method))
	def.Host = strings.TrimRight(strings.TrimSpace(in.Host), "/")
	def.Path = strings.TrimSpace(in.Path)
	def.Description = strings.TrimSpace(in.Description)
	def.Tags = normalizeTags(in.Tags)
	def.Headers = cleanDefKV(in.Headers)
	def.Query = cleanDefKV(in.Query)
	def.Rest = cleanDefKV(in.Rest)
	def.BodyType = normalizeDefBodyType(in.BodyType)
	def.Body = strings.TrimSpace(in.Body)
	def.AuthType = normalizeDefAuthType(in.AuthType)
	def.Auth = in.Auth
	def.Verify = in.Verify
	def.Extractors = in.Extractors
	def.ThinkTime = in.ThinkTime
	def.PreProcessors = in.PreProcessors
	def.PostProcessors = in.PostProcessors
	def.Script = in.Script
	def.ResponseStatus = in.ResponseStatus
	def.ResponseBody = strings.TrimSpace(in.ResponseBody)
	def.Version++
	def.UpdatedAt = time.Now()
	if err := s.persistLocked(); err != nil {
		return nil, err
	}
	cp := *def
	return &cp, nil
}

// Delete 删除定义；引用它的用例不会被删，但 ref 会失效（预览里显示「定义已删除」）
func (s *APIDefStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items[id]; !ok {
		return fmt.Errorf("接口定义不存在: %s", id)
	}
	delete(s.items, id)
	return s.persistLocked()
}

// validateDefInput 校验入参的必填项
func validateDefInput(in *APIDefInput) error {
	if strings.TrimSpace(in.Name) == "" {
		return fmt.Errorf("接口名称不能为空")
	}
	if strings.TrimSpace(in.Method) == "" {
		return fmt.Errorf("请求方法不能为空")
	}
	if strings.TrimSpace(in.Path) == "" {
		return fmt.Errorf("接口地址不能为空")
	}
	return nil
}

// normalizeDefStatus 定义状态只接受三种取值，其余归为进行中
func normalizeDefStatus(raw string) string {
	switch strings.TrimSpace(raw) {
	case DefStatusCompleted, DefStatusDeprecated:
		return strings.TrimSpace(raw)
	default:
		return DefStatusUnderway
	}
}

// normalizeDefBodyType 请求体类型与调试页的枚举对齐，非法值归为 none
func normalizeDefBodyType(raw string) string {
	switch strings.TrimSpace(raw) {
	case "json", "xml", "raw", "form-data", "x-www-form-urlencoded":
		return strings.TrimSpace(raw)
	default:
		return "none"
	}
}

// normalizeDefAuthType 认证类型与调试页的枚举对齐，非法值归为 none
func normalizeDefAuthType(raw string) string {
	switch strings.TrimSpace(raw) {
	case "bearer", "basic", "apikey":
		return strings.TrimSpace(raw)
	default:
		return "none"
	}
}

// cleanDefKV 去掉空行并修剪空白
func cleanDefKV(rows []DefKV) []DefKV {
	if len(rows) == 0 {
		return nil
	}
	out := make([]DefKV, 0, len(rows))
	for _, row := range rows {
		if strings.TrimSpace(row.Key) == "" {
			continue
		}
		out = append(out, DefKV{
			Key:         strings.TrimSpace(row.Key),
			Value:       row.Value,
			Description: strings.TrimSpace(row.Description),
		})
	}
	return out
}

// ToAPIConfig 把定义展开成用例里的一个接口
//
// REST 变量替换进路径、Query 拼到地址后面、认证转成请求头——与调试页发送前
// 做的组装一致；Verify / Extractors 原样带给用例，用例可再自行调整
//
// [EN] Expands a definition into one API of a case config: REST variables fill the path, query rows are
// [EN] appended and auth becomes headers, matching what the debug page assembles before sending.
func (def *APIDefinition) ToAPIConfig() config.APIConfig {
	target := def.Path
	for _, row := range def.Rest {
		if strings.TrimSpace(row.Value) == "" {
			continue
		}
		target = strings.ReplaceAll(target, "{{"+row.Key+"}}", row.Value)
		target = strings.ReplaceAll(target, "{"+row.Key+"}", row.Value)
	}
	if query := encodeDefQuery(def.Query); query != "" {
		if strings.Contains(target, "?") {
			target += "&" + query
		} else {
			target += "?" + query
		}
	}

	headers := make(map[string]string, len(def.Headers)+1)
	for _, row := range def.Headers {
		if strings.TrimSpace(row.Key) != "" {
			headers[row.Key] = row.Value
		}
	}
	switch def.AuthType {
	case "bearer":
		if def.Auth.BearerToken != "" {
			headers["Authorization"] = "Bearer " + def.Auth.BearerToken
		}
	case "basic":
		if def.Auth.Username != "" || def.Auth.Password != "" {
			headers["Authorization"] = "Basic " + basicAuthHeader(def.Auth.Username, def.Auth.Password)
		}
	case "apikey":
		if def.Auth.APIKeyName != "" && def.Auth.APIKeyValue != "" {
			headers[def.Auth.APIKeyName] = def.Auth.APIKeyValue
		}
	}

	host := strings.TrimRight(strings.TrimSpace(def.Host), "/")
	api := config.APIConfig{
		Name:           def.Name,
		Host:           host,
		Method:         def.Method,
		URL:            target,
		Headers:        headers,
		Verify:         def.Verify,
		Extractors:     def.Extractors,
		ThinkTime:      def.ThinkTime,
		PreProcessors:  def.PreProcessors,
		PostProcessors: def.PostProcessors,
		Script:         def.Script,
		Ref:            def.ID,
		RefVersion:     def.Version,
	}
	// 配了基础地址且路径是相对路径：拼成完整 URL，避免引擎只拿相对路径发不出去
	if host != "" && target != "" && !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
		api.URL = host + "/" + strings.TrimLeft(target, "/")
	}
	if def.BodyType != "none" && def.Body != "" {
		if def.BodyType == "x-www-form-urlencoded" {
			headers["Content-Type"] = "application/x-www-form-urlencoded"
		}
		api.Body = def.Body
	}
	return api
}

// encodeDefQuery 把 Query 行拼成查询串
func encodeDefQuery(rows []DefKV) string {
	params := make(url.Values)
	for _, row := range rows {
		if strings.TrimSpace(row.Key) == "" {
			continue
		}
		params.Add(row.Key, row.Value)
	}
	return params.Encode()
}

// DefToCaseContent 把定义生成为一份完整用例正文（单接口压测配置）
func DefToCaseContent(def *APIDefinition, format string) (string, error) {
	cfg := config.Config{
		Protocol: config.ProtocolHTTP,
		// 生成的用例要能直接通过校验并试跑：给一组保守默认值，用户可自行改大
		Concurrency: 10,
		Requests:    100,
		APIs:        []config.APIConfig{def.ToAPIConfig()},
	}
	if format == "json" {
		data, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return "", err
		}
		return string(data), nil
	}
	text, err := yaml.Marshal(cfg)
	if err != nil {
		return "", err
	}
	return string(text), nil
}

// basicAuthHeader 生成 Basic 认证头
func basicAuthHeader(user, pass string) string {
	return base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
}
