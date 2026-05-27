/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:30:00
 * @FilePath: \go-stress\assistant\skill\store.go
 * @Description: 技能注册表：内置技能 + 目录下 YAML 自定义技能，按 mtime 热加载
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package skill

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// dirName 自定义技能目录名，与 llm.json 同放在 ~/.go-stress/ 下
const dirName = "skills"

// maxInstructionsRunes 单个技能的规则长度上限，防止误把整份文档塞进来烧 token
const maxInstructionsRunes = 4000

// namePattern 技能名只允许小写字母、数字与连字符：它同时是斜杠命令
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// LoadError 一条加载失败的记录；前端在面板里提示，不让整表失效
type LoadError struct {
	File  string `json:"file"`
	Error string `json:"error"`
}

// Registry 技能注册表
//
// 目录内容按「文件名 + 修改时间」判定是否变化：只有真正改动才重新解析，
// 每次读列表都 stat 一遍目录，代价可以忽略
type Registry struct {
	dir string

	mu sync.Mutex
	// signature 目录指纹；loaded 单独标记，因为「目录不存在」的指纹也是空串，
	// 只看指纹会误判成「已加载且无变化」，导致内置技能一次都读不到
	signature string
	loaded    bool
	cached    []Skill
	errors    []LoadError
}

// defaultDir 自定义技能目录：GO_STRESS_SKILLS_DIR 可覆盖
func defaultDir() string {
	if dir := strings.TrimSpace(os.Getenv("GO_STRESS_SKILLS_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return dirName
	}
	return filepath.Join(home, ".go-stress", dirName)
}

// DefaultDir 对外暴露默认技能目录：MCP 的自建技能工具要往这里写
func DefaultDir() string { return defaultDir() }

// NewRegistry 创建注册表；dir 为空时用默认目录
func NewRegistry(dir string) *Registry {
	if strings.TrimSpace(dir) == "" {
		dir = defaultDir()
	}
	return &Registry{dir: dir}
}

// Dir 自定义技能目录
func (r *Registry) Dir() string { return r.dir }

// List 返回合并后的技能：同名 YAML 覆盖内置
func (r *Registry) List() ([]Skill, []LoadError) {
	r.mu.Lock()
	defer r.mu.Unlock()

	signature := r.dirSignatureLocked()
	if !r.loaded || signature != r.signature {
		r.reloadLocked()
		r.signature = signature
		r.loaded = true
	}
	return r.cached, r.errors
}

// Find 按名称查找，含自定义技能
func (r *Registry) Find(name string) (Skill, bool) {
	skills, _ := r.List()
	name = normalizeName(name)
	if name == "" {
		return Skill{}, false
	}
	for _, item := range skills {
		if item.Name == name {
			return item, true
		}
	}
	return Skill{}, false
}

// dirSignatureLocked 目录指纹：文件名 + mtime 的组合，任一变化即重载
func (r *Registry) dirSignatureLocked() string {
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, entry := range entries {
		if entry.IsDir() || !isYAML(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		fmt.Fprintf(&b, "%s:%d;", entry.Name(), info.ModTime().UnixNano())
	}
	return b.String()
}

// reloadLocked 重建缓存
func (r *Registry) reloadLocked() {
	merged := make(map[string]Skill, len(builtinSkills))
	order := make([]string, 0, len(builtinSkills))
	for _, item := range builtinSkills {
		merged[item.Name] = item
		order = append(order, item.Name)
	}

	entries, err := os.ReadDir(r.dir)
	if err != nil {
		// 目录不存在是正常情况：只用内置技能
		r.cached = toSlice(merged, order)
		r.errors = nil
		return
	}

	var loadErrors []LoadError
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !isYAML(entry.Name()) {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)

	for _, name := range names {
		path := filepath.Join(r.dir, name)
		item, err := loadFile(path)
		if err != nil {
			loadErrors = append(loadErrors, LoadError{File: name, Error: err.Error()})
			continue
		}
		if _, exists := merged[item.Name]; !exists {
			order = append(order, item.Name)
		}
		merged[item.Name] = item
	}

	r.cached = toSlice(merged, order)
	r.errors = loadErrors
}

// loadFile 解析并校验单个技能文件
func loadFile(path string) (Skill, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Skill{}, fmt.Errorf("读取失败: %w", err)
	}

	var item Skill
	if err := yaml.Unmarshal(data, &item); err != nil {
		return Skill{}, fmt.Errorf("YAML 解析失败: %w", err)
	}
	return normalizeSkill(item)
}

// normalizeSkill 统一校验与规整，落盘与加载走同一套规则
func normalizeSkill(item Skill) (Skill, error) {
	item.Name = normalizeName(item.Name)
	if !namePattern.MatchString(item.Name) {
		return Skill{}, fmt.Errorf("技能名需为小写字母/数字/连字符: %q", item.Name)
	}
	item.Title = strings.TrimSpace(item.Title)
	if item.Title == "" {
		item.Title = item.Name
	}
	item.Description = strings.TrimSpace(item.Description)
	item.instructions = strings.TrimSpace(item.instructions)
	if item.instructions == "" {
		return Skill{}, fmt.Errorf("instructions 不能为空")
	}
	if runes := []rune(item.instructions); len(runes) > maxInstructionsRunes {
		item.instructions = string(runes[:maxInstructionsRunes]) + "…"
	}
	return item, nil
}

// Save 校验后把技能写入目录；同名文件已存在时需要 overwrite
//
// 助手自己沉淀技能走这里：先校验名字与规则，再原子落盘，
// 注册表按 mtime 热加载，下一轮对话就能自动命中
func Save(dir string, item Skill, overwrite bool) (string, error) {
	if strings.TrimSpace(dir) == "" {
		dir = defaultDir()
	}
	normalized, err := normalizeSkill(item)
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建技能目录失败: %w", err)
	}
	path := filepath.Join(dir, normalized.Name+".yaml")
	if _, statErr := os.Stat(path); statErr == nil && !overwrite {
		return path, fmt.Errorf("技能 %s 已存在，确认覆盖请传 overwrite=true", normalized.Name)
	}

	data, err := yaml.Marshal(normalized)
	if err != nil {
		return "", fmt.Errorf("序列化技能失败: %w", err)
	}
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o644); err != nil {
		return "", fmt.Errorf("写入技能失败: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return "", fmt.Errorf("保存技能失败: %w", err)
	}
	return path, nil
}

// Match 按触发词在全部技能（含自定义）里挑一个最匹配的
func (r *Registry) Match(input string) (Skill, bool) {
	skills, _ := r.List()
	return matchSkills(skills, input)
}

// YAML 里用 instructions 字段映射到未导出的规则正文
func (s *Skill) UnmarshalYAML(node *yaml.Node) error {
	var raw struct {
		Name         string   `yaml:"name"`
		Title        string   `yaml:"title"`
		Description  string   `yaml:"description"`
		Tools        []string `yaml:"tools"`
		Triggers     []string `yaml:"triggers"`
		Kind         string   `yaml:"kind"`
		Mode         string   `yaml:"mode"`
		Instructions string   `yaml:"instructions"`
		Sandbox      *Sandbox `yaml:"sandbox"`
	}
	if err := node.Decode(&raw); err != nil {
		return err
	}
	s.Name = raw.Name
	s.Title = raw.Title
	s.Description = raw.Description
	s.Tools = raw.Tools
	s.Triggers = raw.Triggers
	s.Kind = raw.Kind
	s.Mode = raw.Mode
	s.instructions = raw.Instructions
	s.Sandbox = raw.Sandbox
	return nil
}

// MarshalYAML 导出成同结构 YAML，自建技能靠它落盘
func (s Skill) MarshalYAML() (any, error) {
	return struct {
		Name         string   `yaml:"name"`
		Title        string   `yaml:"title"`
		Description  string   `yaml:"description"`
		Tools        []string `yaml:"tools,omitempty"`
		Triggers     []string `yaml:"triggers,omitempty"`
		Kind         string   `yaml:"kind,omitempty"`
		Mode         string   `yaml:"mode,omitempty"`
		Instructions string   `yaml:"instructions"`
		Sandbox      *Sandbox `yaml:"sandbox,omitempty"`
	}{
		Name:         s.Name,
		Title:        s.Title,
		Description:  s.Description,
		Tools:        s.Tools,
		Triggers:     s.Triggers,
		Kind:         s.Kind,
		Mode:         s.Mode,
		Instructions: s.instructions,
		Sandbox:      s.Sandbox,
	}, nil
}

func toSlice(merged map[string]Skill, order []string) []Skill {
	out := make([]Skill, 0, len(order))
	for _, name := range order {
		if item, ok := merged[name]; ok {
			out = append(out, item)
		}
	}
	return out
}

func isYAML(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml")
}

func normalizeName(name string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "/")))
}
