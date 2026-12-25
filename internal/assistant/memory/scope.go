/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 05:00:00
 * @FilePath: \go-stress\internal\assistant\memory\scope.go
 * @Description: 作用域自我学习：内置通用作用域 + 按文案/环境/项目自动归类，不让用户手选
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package memory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ScopeAuto 写入时可传 auto（或留空）：由存储按文案与已学词自动归类
const ScopeAuto Scope = "auto"

// scopeHintsFileName 学到的项目/环境词清单，与记忆同目录，重启后仍有效
const scopeHintsFileName = "scope_hints.json"

// ScopeInfo 作用域说明：内置通用四类，供接口与前端展示，不是让用户手动挑
type ScopeInfo struct {
	Name        Scope  `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Builtin     bool   `json:"builtin"`
}

// BuiltinScopes 内置通用作用域：global 是兜底，其余由系统按文案自动判定
func BuiltinScopes() []ScopeInfo {
	return []ScopeInfo{
		{Name: ScopeGlobal, Title: "通用", Description: "跨项目、跨环境都成立的约定与事实（默认兜底）", Builtin: true},
		{Name: ScopeProject, Title: "项目", Description: "只对当前项目/仓库成立的做法、路径与约定", Builtin: true},
		{Name: ScopeEnv, Title: "环境", Description: "只对某个环境成立的信息，如 local-100、预发、生产", Builtin: true},
		{Name: ScopeSession, Title: "会话", Description: "只在当前这轮会话里成立的临时上下文", Builtin: true},
	}
}

// ScopeHints 学到的项目名与环境名：自我学习的结果落盘复用
type ScopeHints struct {
	Projects []string `json:"projects,omitempty"`
	Envs     []string `json:"envs,omitempty"`
}

// builtinSessionMarkers 指向当前对话上下文的说法
var builtinSessionMarkers = []string{
	"本次会话", "当前会话", "这个会话", "这次会话", "本会话", "上一轮", "刚才", "这轮对话",
}

// builtinEnvMarkers 指向具体部署/运行环境的说法
var builtinEnvMarkers = []string{
	"local-100", "192.168.", "10.0.", "预发", "生产环境", "生产库", "线上环境", "测试环境",
	"staging", "uat", "sandbox", "dev 环境", "开发环境",
}

// builtinProjectMarkers 未学到具体项目名时，按这些指代词归到 project
var builtinProjectMarkers = []string{
	"本项目", "这个项目", "当前项目", "当前仓库", "这个仓库", "本仓库", "本工程", "这个仓库里",
}

// LearnProject 学习一个项目名（目录名/仓库名）：后续文案里出现它就会被归到 project 作用域
func (s *Store) LearnProject(name string) {
	name = normalizeHint(name)
	if name == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if s.scopeProjects == nil {
		s.scopeProjects = map[string]bool{}
	}
	if s.scopeProjects[name] {
		return
	}
	s.scopeProjects[name] = true
	s.scopeDirty = true
	if err := s.saveScopeHintsLocked(); err != nil {
		s.loadErr = err.Error()
	}
}

// LearnEnv 学习一个环境名（如 local-100、staging-a）
func (s *Store) LearnEnv(name string) {
	name = normalizeHint(name)
	if name == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if s.scopeEnvs == nil {
		s.scopeEnvs = map[string]bool{}
	}
	if s.scopeEnvs[name] {
		return
	}
	s.scopeEnvs[name] = true
	s.scopeDirty = true
	if err := s.saveScopeHintsLocked(); err != nil {
		s.loadErr = err.Error()
	}
}

// normalizeHint 学习词统一小写去空白，过短或过长的不收
func normalizeHint(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if len([]rune(name)) < 2 || len([]rune(name)) > 40 {
		return ""
	}
	return name
}

// LearnedScopeHints 返回已学到的项目/环境词，供接口展示「它自己学了什么」
func (s *Store) LearnedScopeHints() ScopeHints {
	s.mu.RLock()
	if s.loaded {
		hints := ScopeHints{
			Projects: sortedKeys(s.scopeProjects),
			Envs:     sortedKeys(s.scopeEnvs),
		}
		s.mu.RUnlock()
		return hints
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	return ScopeHints{
		Projects: sortedKeys(s.scopeProjects),
		Envs:     sortedKeys(s.scopeEnvs),
	}
}

// InferScope 按文案自动判定作用域：显式标记优先于关键词命中，都不命中落 global
func (s *Store) InferScope(text string) Scope {
	s.mu.RLock()
	if s.loaded {
		scope := s.inferScopeLocked(text)
		s.mu.RUnlock()
		return scope
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	return s.inferScopeLocked(text)
}

// inferScopeLocked 自动归类核心逻辑（调用方需持有读锁或写锁）
//
// 顺序：会话指代 → 环境（内置词 + 学到的环境词）→ 项目（学到的项目名 + 指代词）→ 通用
func (s *Store) inferScopeLocked(text string) Scope {
	lower := strings.ToLower(text)
	if lower == "" {
		return ScopeGlobal
	}
	for _, marker := range builtinSessionMarkers {
		if strings.Contains(lower, marker) {
			return ScopeSession
		}
	}
	for _, marker := range builtinEnvMarkers {
		if strings.Contains(lower, marker) {
			return ScopeEnv
		}
	}
	for env := range s.scopeEnvs {
		if containsHint(lower, env) {
			return ScopeEnv
		}
	}
	for project := range s.scopeProjects {
		if containsHint(lower, project) {
			return ScopeProject
		}
	}
	for _, marker := range builtinProjectMarkers {
		if strings.Contains(lower, marker) {
			return ScopeProject
		}
	}
	return ScopeGlobal
}

// containsHint 轻量词匹配：短词边界不敏感，长词直接包含；避免 "go" 命中 "google" 这类误伤
func containsHint(lower, hint string) bool {
	if hint == "" {
		return false
	}
	if len([]rune(hint)) >= 4 {
		return strings.Contains(lower, hint)
	}
	// 短词按非字母数字边界匹配
	index := 0
	for {
		pos := strings.Index(lower[index:], hint)
		if pos < 0 {
			return false
		}
		start := index + pos
		end := start + len(hint)
		leftOK := start == 0 || !isAlnum(lower[start-1])
		rightOK := end >= len(lower) || !isAlnum(lower[end])
		if leftOK && rightOK {
			return true
		}
		index = start + 1
	}
}

func isAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

// resolveScopeLocked 决定一条记忆最终作用域：用户显式指定优先，否则自动学习归类
func (s *Store) resolveScopeLocked(explicit Scope, text string) Scope {
	normalized := Scope(strings.ToLower(strings.TrimSpace(string(explicit))))
	if normalized != "" && normalized != ScopeAuto {
		return normalizeScope(normalized)
	}
	return s.inferScopeLocked(text)
}

// loadScopeHintsLocked 读取学到的作用域词；缺失或损坏按空集处理，不影响记忆加载
func (s *Store) loadScopeHintsLocked() {
	data, err := os.ReadFile(filepath.Join(s.dir, scopeHintsFileName))
	if err != nil {
		return
	}
	var hints ScopeHints
	if err := json.Unmarshal(data, &hints); err != nil {
		return
	}
	s.scopeProjects = make(map[string]bool, len(hints.Projects))
	for _, item := range hints.Projects {
		if normalized := normalizeHint(item); normalized != "" {
			s.scopeProjects[normalized] = true
		}
	}
	s.scopeEnvs = make(map[string]bool, len(hints.Envs))
	for _, item := range hints.Envs {
		if normalized := normalizeHint(item); normalized != "" {
			s.scopeEnvs[normalized] = true
		}
	}
}

// saveScopeHintsLocked 落盘学到的作用域词
func (s *Store) saveScopeHintsLocked() error {
	hints := ScopeHints{
		Projects: sortedKeys(s.scopeProjects),
		Envs:     sortedKeys(s.scopeEnvs),
	}
	data, err := json.MarshalIndent(hints, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	if err := writeAtomicFile(filepath.Join(s.dir, scopeHintsFileName), data); err != nil {
		return err
	}
	s.scopeDirty = false
	return nil
}

func sortedKeys(set map[string]bool) []string {
	if len(set) == 0 {
		return nil
	}
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
