/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\modelcatalog\catalog.go
 * @Description: 模型目录与角色路由：内置供应商/模型/别名/角色配置，支持用户覆盖与解析校验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package modelcatalog

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// 默认角色名：空角色按 main 解析
//
// [EN] Default role name; an empty role resolves as main.
const RoleMain = "main"

// 覆盖文件相关的环境变量与默认相对路径
//
// [EN] Environment variable and default relative path for the override file.
const (
	overrideEnvKey      = "GO_STRESS_MODEL_CATALOG"
	defaultOverrideDir  = ".go-stress"
	defaultOverrideFile = "models.json"
)

// defaultCatalogJSON 内置默认目录，编译时嵌入二进制
//
// [EN] Embedded default catalog bundled into the binary.
//
//go:embed catalog.json
var defaultCatalogJSON []byte

// Catalog 完整模型目录：供应商、模型、别名与角色配置
//
// [EN] Full model catalog: providers, models, aliases and role routing.
type Catalog struct {
	Version   string            `json:"version"`
	Providers []Provider        `json:"providers"`
	Models    []Model           `json:"models"`
	Aliases   map[string]string `json:"aliases"`
	Roles     map[string]Role   `json:"roles"`
}

// Provider 一个模型供应商的接入信息
//
// [EN] Connection metadata for one model provider.
type Provider struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	BaseURL  string   `json:"base_url"`
	Protocol string   `json:"protocol"`
	EnvKeys  []string `json:"env_keys"`
}

// Model 一个可选模型的元数据
//
// [EN] Metadata of one selectable model.
type Model struct {
	ID              string   `json:"id"`
	Provider        string   `json:"provider"`
	DisplayName     string   `json:"display_name"`
	ContextWindow   int      `json:"context_window"`
	MaxOutput       int      `json:"max_output"`
	InputPricePerM  float64  `json:"input_price_per_m"`
	OutputPricePerM float64  `json:"output_price_per_m"`
	Capabilities    []string `json:"capabilities"`
	Tags            []string `json:"tags"`
}

// Role 一个用途角色绑定的主模型与故障转移顺序
//
// [EN] A usage role bound to a primary model and ordered fallbacks.
type Role struct {
	Name        string   `json:"name"`
	Model       string   `json:"model"`
	Fallbacks   []string `json:"fallbacks"`
	Temperature *float64 `json:"temperature,omitempty"`
	Description string   `json:"description"`
}

// ResolvedModel 角色解析后的候选模型，带供应商与模型完整信息
//
// [EN] A resolved role candidate carrying full model and provider details.
type ResolvedModel struct {
	Role        string   `json:"role,omitempty"`
	Alias       string   `json:"alias,omitempty"`
	Model       Model    `json:"model"`
	Provider    Provider `json:"provider"`
	Temperature *float64 `json:"temperature,omitempty"`
	Description string   `json:"description,omitempty"`
}

// Load 加载内置目录并合并用户覆盖文件；覆盖文件不存在时静默忽略
//
// overridePath 为空时按 GO_STRESS_MODEL_CATALOG、~/.go-stress/models.json 顺序查找。
// 覆盖规则：providers / models 按 ID 替换或追加，aliases / roles 按条目替换。
//
// [EN] Loads the embedded catalog and merges an optional user override; a missing
// [EN] override is ignored. Overrides replace providers/models by ID and aliases/roles by entry.
func Load(overridePath string) (*Catalog, error) {
	var catalog Catalog
	if err := json.Unmarshal(defaultCatalogJSON, &catalog); err != nil {
		return nil, fmt.Errorf("解析内置模型目录失败: %w", err)
	}
	if catalog.Aliases == nil {
		catalog.Aliases = map[string]string{}
	}
	if catalog.Roles == nil {
		catalog.Roles = map[string]Role{}
	}

	path, err := resolveOverridePath(overridePath)
	if err != nil {
		return nil, err
	}
	if path == "" {
		return &catalog, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &catalog, nil
		}
		return nil, fmt.Errorf("读取模型目录覆盖文件 %s 失败: %w", path, err)
	}
	if strings.TrimSpace(string(data)) == "" {
		return &catalog, nil
	}
	var override Catalog
	if err := json.Unmarshal(data, &override); err != nil {
		return nil, fmt.Errorf("解析模型目录覆盖文件 %s 失败: %w", path, err)
	}
	catalog.merge(&override)
	return &catalog, nil
}

// resolveOverridePath 决定覆盖文件路径：显式参数优先，其次环境变量，最后用户目录
//
// [EN] Resolves the override path: explicit argument, then env var, then user home.
func resolveOverridePath(overridePath string) (string, error) {
	if path := strings.TrimSpace(overridePath); path != "" {
		return path, nil
	}
	if path := strings.TrimSpace(os.Getenv(overrideEnvKey)); path != "" {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", nil
	}
	return filepath.Join(home, defaultOverrideDir, defaultOverrideFile), nil
}

// merge 把覆盖目录合并进当前目录
//
// [EN] Merges an override catalog into the receiver.
func (c *Catalog) merge(override *Catalog) {
	if override == nil {
		return
	}
	if strings.TrimSpace(override.Version) != "" {
		c.Version = override.Version
	}
	c.Providers = mergeProviders(c.Providers, override.Providers)
	c.Models = mergeModels(c.Models, override.Models)
	if c.Aliases == nil {
		c.Aliases = map[string]string{}
	}
	for key, value := range override.Aliases {
		c.Aliases[key] = value
	}
	if c.Roles == nil {
		c.Roles = map[string]Role{}
	}
	for key, value := range override.Roles {
		c.Roles[key] = value
	}
}

// mergeProviders 按 ID 替换已有供应商，未知 ID 追加到末尾
//
// [EN] Replaces providers by ID and appends unknown IDs.
func mergeProviders(base, override []Provider) []Provider {
	if len(override) == 0 {
		return base
	}
	index := make(map[string]int, len(base))
	for i, item := range base {
		index[item.ID] = i
	}
	for _, item := range override {
		if pos, ok := index[item.ID]; ok {
			base[pos] = item
			continue
		}
		index[item.ID] = len(base)
		base = append(base, item)
	}
	return base
}

// mergeModels 按 ID 替换已有模型，未知 ID 追加到末尾
//
// [EN] Replaces models by ID and appends unknown IDs.
func mergeModels(base, override []Model) []Model {
	if len(override) == 0 {
		return base
	}
	index := make(map[string]int, len(base))
	for i, item := range base {
		index[item.ID] = i
	}
	for _, item := range override {
		if pos, ok := index[item.ID]; ok {
			base[pos] = item
			continue
		}
		index[item.ID] = len(base)
		base = append(base, item)
	}
	return base
}

// Resolve 按角色解析出有序候选模型：主模型在前，备用模型依次在后
//
// role 为空时按 main 解析；候选可以是模型 ID 或别名，别名链支持多级跳转并检测循环。
//
// [EN] Resolves a role into ordered candidate models (primary first, then fallbacks).
// [EN] Empty role falls back to main; candidates may be model IDs or aliases with cycle detection.
func (c *Catalog) Resolve(role string) ([]ResolvedModel, error) {
	if c == nil {
		return nil, errors.New("模型目录为空")
	}
	key := strings.ToLower(strings.TrimSpace(role))
	if key == "" {
		key = RoleMain
	}
	roleDef, ok := c.lookupRole(key)
	if !ok {
		return nil, fmt.Errorf("未知角色 %q", key)
	}

	models := c.modelIndex()
	providers := c.providerIndex()
	candidates := make([]string, 0, 1+len(roleDef.Fallbacks))
	candidates = append(candidates, roleDef.Model)
	candidates = append(candidates, roleDef.Fallbacks...)

	resolved := make([]ResolvedModel, 0, len(candidates))
	for _, candidate := range candidates {
		modelID, err := c.resolveModelName(candidate)
		if err != nil {
			return nil, fmt.Errorf("角色 %q 的模型 %q 无法解析: %w", key, candidate, err)
		}
		model, ok := models[modelID]
		if !ok {
			return nil, fmt.Errorf("角色 %q 的模型 %q 不存在", key, modelID)
		}
		item := ResolvedModel{
			Role:        key,
			Model:       model,
			Provider:    providers[model.Provider],
			Temperature: roleDef.Temperature,
			Description: roleDef.Description,
		}
		if alias := strings.TrimSpace(candidate); alias != "" && alias != modelID {
			item.Alias = alias
		}
		resolved = append(resolved, item)
	}
	return resolved, nil
}

// lookupRole 查找角色定义：先精确匹配，再忽略大小写兜底
//
// [EN] Looks up a role definition by exact key first, then case-insensitively.
func (c *Catalog) lookupRole(key string) (Role, bool) {
	if role, ok := c.Roles[key]; ok {
		return role, true
	}
	for name, role := range c.Roles {
		if strings.EqualFold(name, key) {
			return role, true
		}
	}
	return Role{}, false
}

// resolveModelName 把模型 ID 或别名解析为真实模型 ID
//
// [EN] Resolves a model ID or alias chain to the concrete model ID.
func (c *Catalog) resolveModelName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("模型名不能为空")
	}
	models := c.modelIndex()
	if _, ok := models[name]; ok {
		return name, nil
	}
	if _, ok := c.Aliases[name]; !ok {
		return "", fmt.Errorf("未知模型或别名 %q", name)
	}

	path := []string{name}
	seen := map[string]bool{name: true}
	current := name
	for {
		target := strings.TrimSpace(c.Aliases[current])
		if target == "" {
			return "", fmt.Errorf("别名 %q 目标为空", current)
		}
		if _, ok := models[target]; ok {
			return target, nil
		}
		if _, ok := c.Aliases[target]; !ok {
			return "", fmt.Errorf("别名 %q 指向不存在的模型或别名 %q", current, target)
		}
		if seen[target] {
			return "", fmt.Errorf("别名循环: %s", strings.Join(append(path, target), " -> "))
		}
		seen[target] = true
		path = append(path, target)
		current = target
	}
}

// ResolveModel 解析单个模型 ID 或别名，返回对应 Provider 与模型信息
//
// [EN] Resolves a single model ID or alias into its provider and model details.
func (c *Catalog) ResolveModel(name string) (ResolvedModel, error) {
	if c == nil {
		return ResolvedModel{}, errors.New("模型目录为空")
	}
	modelID, err := c.resolveModelName(name)
	if err != nil {
		return ResolvedModel{}, err
	}
	model, ok := c.modelIndex()[modelID]
	if !ok {
		return ResolvedModel{}, fmt.Errorf("模型 %q 不存在", modelID)
	}
	item := ResolvedModel{
		Model:    model,
		Provider: c.providerIndex()[model.Provider],
	}
	if alias := strings.TrimSpace(name); alias != "" && alias != modelID {
		item.Alias = alias
	}
	return item, nil
}

// Validate 校验目录完整性：ID 唯一、角色模型存在、别名可达且无循环
//
// [EN] Validates unique IDs, resolvable role models, and alias targets without cycles.
func (c *Catalog) Validate() error {
	if c == nil {
		return errors.New("模型目录为空")
	}
	providerIDs := make(map[string]bool, len(c.Providers))
	for _, provider := range c.Providers {
		id := strings.TrimSpace(provider.ID)
		if id == "" {
			return errors.New("供应商 ID 不能为空")
		}
		if providerIDs[id] {
			return fmt.Errorf("重复的供应商 ID %q", id)
		}
		providerIDs[id] = true
	}
	modelIDs := make(map[string]bool, len(c.Models))
	for _, model := range c.Models {
		id := strings.TrimSpace(model.ID)
		if id == "" {
			return errors.New("模型 ID 不能为空")
		}
		if modelIDs[id] {
			return fmt.Errorf("重复的模型 ID %q", id)
		}
		modelIDs[id] = true
	}
	if err := c.validateAliases(modelIDs); err != nil {
		return err
	}
	for key, role := range c.Roles {
		if strings.TrimSpace(role.Model) == "" {
			return fmt.Errorf("角色 %q 未配置模型", key)
		}
		if _, err := c.resolveModelName(role.Model); err != nil {
			return fmt.Errorf("角色 %q 的主模型无效: %w", key, err)
		}
		for _, fallback := range role.Fallbacks {
			if _, err := c.resolveModelName(fallback); err != nil {
				return fmt.Errorf("角色 %q 的备用模型无效: %w", key, err)
			}
		}
	}
	return nil
}

// validateAliases 校验每个别名最终指向真实模型且不存在循环
//
// [EN] Validates that every alias eventually reaches a real model without cycles.
func (c *Catalog) validateAliases(modelIDs map[string]bool) error {
	for name, rawTarget := range c.Aliases {
		if strings.TrimSpace(name) == "" {
			return errors.New("别名不能为空")
		}
		target := strings.TrimSpace(rawTarget)
		if target == "" {
			return fmt.Errorf("别名 %q 目标为空", name)
		}
		path := []string{name}
		seen := map[string]bool{name: true}
		for {
			if modelIDs[target] {
				break
			}
			if _, ok := c.Aliases[target]; !ok {
				return fmt.Errorf("别名 %q 指向不存在的模型或别名 %q", name, target)
			}
			if seen[target] {
				return fmt.Errorf("别名循环: %s", strings.Join(append(path, target), " -> "))
			}
			seen[target] = true
			path = append(path, target)
			target = strings.TrimSpace(c.Aliases[target])
			if target == "" {
				return fmt.Errorf("别名 %q 目标为空", path[len(path)-1])
			}
		}
	}
	return nil
}

// modelIndex 构建模型 ID 到模型定义的索引
//
// [EN] Builds the model lookup index by ID.
func (c *Catalog) modelIndex() map[string]Model {
	index := make(map[string]Model, len(c.Models))
	for _, model := range c.Models {
		index[model.ID] = model
	}
	return index
}

// providerIndex 构建供应商 ID 到供应商定义的索引
//
// [EN] Builds the provider lookup index by ID.
func (c *Catalog) providerIndex() map[string]Provider {
	index := make(map[string]Provider, len(c.Providers))
	for _, provider := range c.Providers {
		index[provider.ID] = provider
	}
	return index
}
