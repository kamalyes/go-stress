/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\agent\roles_store.go
 * @Description: 可配置多 Agent 角色存储：内置角色可改可复制不可删，自定义角色落盘热生效
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// roleNamePattern 角色名只允许小写字母、数字与连字符，模型通过 task(role=...) 引用
var roleNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// maxRoleTimeoutSeconds 单次子任务超时上限，防止角色配置把请求挂死
const maxRoleTimeoutSeconds = 600

// defaultRolesPath 角色配置文件路径：GO_STRESS_AGENT_ROLES 可覆盖
//
// [EN] Role file path; overridable via GO_STRESS_AGENT_ROLES.
func defaultRolesPath() string {
	if path := strings.TrimSpace(os.Getenv("GO_STRESS_AGENT_ROLES")); path != "" {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "agent-roles.json"
	}
	return filepath.Join(home, ".go-stress", "agent-roles.json")
}

// DefaultRolesPath 对外暴露默认角色配置路径：服务装配时按落盘开关决定是否启用
func DefaultRolesPath() string { return defaultRolesPath() }

// RoleStore 角色存储：内置角色兜底 + 落盘自定义/覆盖项
//
// [EN] Role store with builtin defaults plus persisted custom roles and overrides.
type RoleStore struct {
	path string

	mu      sync.RWMutex
	roles   map[string]Role
	order   []string
	builtin map[string]bool
}

// NewRoleStore 创建角色存储并载入已有配置；path 为空时只驻留内存
//
// 初始化与升级都在这里完成：首次启动把内置角色完整落盘，老配置缺少新内置角色时自动补齐，
// 已存在的内置角色以用户修改后的为准，不会被默认值覆盖
//
// [EN] Creates a role store and loads persisted roles; an empty path keeps it in memory.
// [EN] First start seeds builtin roles to disk; upgrades add missing builtins without overwriting edits.
func NewRoleStore(path string) *RoleStore {
	store := &RoleStore{
		path:    strings.TrimSpace(path),
		roles:   make(map[string]Role, len(defaultRoles)),
		builtin: make(map[string]bool, len(defaultRoles)),
	}
	store.resetBuiltinLocked()
	if store.path == "" {
		return store
	}
	_ = store.reload()
	// 初始化 / 迁移：补齐缺失的内置角色并把完整清单写回磁盘
	store.seedBuiltin()
	return store
}

// seedBuiltin 确保内置角色全部存在并落盘：新增内置角色或首次初始化都会走到这里
func (s *RoleStore) seedBuiltin() {
	if s.path == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, role := range defaultRoles {
		if _, exists := s.roles[role.Name]; exists {
			continue
		}
		role.Builtin = true
		s.order = append(s.order, role.Name)
		s.roles[role.Name] = role
		changed = true
	}
	if !changed {
		if _, err := os.Stat(s.path); err == nil {
			return
		}
		changed = true
	}
	if changed {
		_ = s.persistLocked()
	}
}

// resetBuiltinLocked 装入内置角色并标记为不可删除
func (s *RoleStore) resetBuiltinLocked() {
	for _, role := range defaultRoles {
		role.Builtin = true
		if _, exists := s.roles[role.Name]; !exists {
			s.order = append(s.order, role.Name)
		}
		s.roles[role.Name] = role
		s.builtin[role.Name] = true
	}
}

// reload 从磁盘载入自定义角色与覆盖项；文件不存在视为无覆盖
//
// [EN] Reloads persisted roles; a missing file means no overrides.
func (s *RoleStore) reload() error {
	if s.path == "" {
		return nil
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("读取角色配置失败: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	var stored []Role
	if err := json.Unmarshal(data, &stored); err != nil {
		return fmt.Errorf("解析角色配置失败: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, role := range stored {
		role.Name = strings.ToLower(strings.TrimSpace(role.Name))
		if role.Name == "" {
			continue
		}
		// 内置角色只能被覆盖字段，Builtin 标记始终以注册表为准
		role.Builtin = s.builtin[role.Name]
		if _, exists := s.roles[role.Name]; !exists {
			s.order = append(s.order, role.Name)
		}
		s.roles[role.Name] = role
	}
	return nil
}

// persistLocked 写入磁盘；调用方需持写锁
func (s *RoleStore) persistLocked() error {
	if s.path == "" {
		return nil
	}
	list := make([]Role, 0, len(s.order))
	for _, name := range s.order {
		list = append(list, s.roles[name])
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("创建角色配置目录失败: %w", err)
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化角色配置失败: %w", err)
	}
	temp := s.path + ".tmp"
	if err := os.WriteFile(temp, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("写入角色配置失败: %w", err)
	}
	if err := os.Rename(temp, s.path); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("保存角色配置失败: %w", err)
	}
	return nil
}

// validateRole 校验角色字段并补齐默认值
//
// [EN] Validates a role and fills defaults.
func validateRole(role *Role) error {
	role.Name = strings.ToLower(strings.TrimSpace(role.Name))
	if !roleNamePattern.MatchString(role.Name) {
		return fmt.Errorf("角色名只允许小写字母、数字与连字符，长度 1-32")
	}
	role.Title = strings.TrimSpace(role.Title)
	if role.Title == "" {
		role.Title = role.Name
	}
	role.Description = strings.TrimSpace(role.Description)
	role.SystemPrompt = strings.TrimSpace(role.SystemPrompt)
	if role.SystemPrompt == "" {
		return fmt.Errorf("角色系统提示词不能为空")
	}
	if role.MaxSteps < 0 || role.MaxSteps > 64 {
		return fmt.Errorf("最大步数范围 0-64")
	}
	if role.TimeoutSeconds < 0 || role.TimeoutSeconds > maxRoleTimeoutSeconds {
		return fmt.Errorf("超时范围 0-%d 秒", maxRoleTimeoutSeconds)
	}
	if role.TokenBudget < 0 {
		return fmt.Errorf("token 预算不能为负数")
	}
	role.Tools = normalizeNames(role.Tools)
	role.Skills = normalizeNames(role.Skills)
	role.Model = strings.ToLower(strings.TrimSpace(role.Model))
	return nil
}

// normalizeNames 去空白、去重并保持顺序
func normalizeNames(names []string) []string {
	out := make([]string, 0, len(names))
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// List 按注册顺序返回全部角色
//
// [EN] Returns all roles in registration order.
func (s *RoleStore) List() []Role {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Role, 0, len(s.order))
	for _, name := range s.order {
		out = append(out, s.roles[name])
	}
	return out
}

// Get 按名字取角色
func (s *RoleStore) Get(name string) (Role, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	role, ok := s.roles[strings.ToLower(strings.TrimSpace(name))]
	return role, ok
}

// Names 按注册顺序返回角色名
func (s *RoleStore) Names() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]string(nil), s.order...)
}

// Builtin 判断是否为内置角色
func (s *RoleStore) Builtin(name string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.builtin[strings.ToLower(strings.TrimSpace(name))]
}

// Upsert 新增或更新角色；内置角色允许修改但不可改名为新角色
//
// [EN] Creates or updates a role; builtin roles can be edited but not renamed.
func (s *RoleStore) Upsert(role Role) (Role, error) {
	if err := validateRole(&role); err != nil {
		return Role{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	role.Builtin = s.builtin[role.Name]
	if _, exists := s.roles[role.Name]; !exists {
		s.order = append(s.order, role.Name)
	}
	s.roles[role.Name] = role
	if err := s.persistLocked(); err != nil {
		return Role{}, err
	}
	return role, nil
}

// Copy 从已有角色复制出一个新角色；目标名已存在时拒绝，避免误覆盖
//
// [EN] Copies an existing role into a new custom role; refuses to overwrite.
func (s *RoleStore) Copy(source, target string) (Role, error) {
	source = strings.ToLower(strings.TrimSpace(source))
	target = strings.ToLower(strings.TrimSpace(target))
	if target == "" {
		target = source + "-copy"
	}
	s.mu.RLock()
	base, ok := s.roles[source]
	_, exists := s.roles[target]
	s.mu.RUnlock()
	if !ok {
		return Role{}, fmt.Errorf("角色不存在: %s", source)
	}
	if exists {
		return Role{}, fmt.Errorf("目标角色已存在: %s", target)
	}
	cloned := base
	cloned.Name = target
	if strings.TrimSpace(cloned.Title) != "" {
		cloned.Title = base.Title + " 副本"
	}
	cloned.Builtin = false
	return s.Upsert(cloned)
}

// Delete 删除自定义角色；内置角色不可删除
//
// [EN] Deletes a custom role; builtin roles cannot be deleted.
func (s *RoleStore) Delete(name string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.builtin[name] {
		return fmt.Errorf("内置角色不可删除，可复制后修改副本")
	}
	if _, ok := s.roles[name]; !ok {
		return fmt.Errorf("角色不存在: %s", name)
	}
	delete(s.roles, name)
	kept := make([]string, 0, len(s.order))
	for _, item := range s.order {
		if item != name {
			kept = append(kept, item)
		}
	}
	s.order = kept
	return s.persistLocked()
}

// RolesPath 返回角色配置路径（测试与诊断使用）
func (s *RoleStore) RolesPath() string { return s.path }
