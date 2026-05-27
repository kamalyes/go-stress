/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\modelcatalog\catalog_test.go
 * @Description: 模型目录测试：默认加载、别名解析、角色回退顺序、覆盖合并、循环检测与校验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package modelcatalog

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// loadDefaultCatalog 在隔离的用户目录与环境变量下加载内置目录
func loadDefaultCatalog(t *testing.T) *Catalog {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv(overrideEnvKey, "")
	catalog, err := Load("")
	require.NoError(t, err)
	return catalog
}

func TestLoadDefaultCatalog(t *testing.T) {
	catalog := loadDefaultCatalog(t)
	require.NoError(t, catalog.Validate())

	assert.Equal(t, "1.0.0", catalog.Version)
	assert.Len(t, catalog.Providers, 4)
	assert.GreaterOrEqual(t, len(catalog.Models), 6)

	providerIDs := make(map[string]bool, len(catalog.Providers))
	for _, provider := range catalog.Providers {
		providerIDs[provider.ID] = true
		assert.NotEmpty(t, provider.Name)
		assert.NotEmpty(t, provider.BaseURL)
		assert.NotEmpty(t, provider.Protocol)
	}
	assert.True(t, providerIDs["openai-compatible"])
	assert.True(t, providerIDs["anthropic"])
	assert.True(t, providerIDs["deepseek"])
	assert.True(t, providerIDs["ollama"])

	for _, name := range []string{"main", "summarize", "plan", "eval"} {
		role, ok := catalog.Roles[name]
		require.True(t, ok, "缺少角色 %s", name)
		assert.NotEmpty(t, role.Model)
		candidates, err := catalog.Resolve(name)
		require.NoError(t, err)
		assert.NotEmpty(t, candidates)
	}
}

func TestResolveAliasChain(t *testing.T) {
	catalog := loadDefaultCatalog(t)

	// plan 的主模型 smart -> default -> gpt-4.1，备用 claude / deepseek
	candidates, err := catalog.Resolve("plan")
	require.NoError(t, err)
	require.Len(t, candidates, 3)

	assert.Equal(t, "gpt-4.1", candidates[0].Model.ID)
	assert.Equal(t, "smart", candidates[0].Alias)
	assert.Equal(t, "plan", candidates[0].Role)
	assert.Equal(t, "openai-compatible", candidates[0].Provider.ID)
	assert.Equal(t, "https://api.openai.com/v1", candidates[0].Provider.BaseURL)
	assert.NotEmpty(t, candidates[0].Model.DisplayName)

	assert.Equal(t, "claude-sonnet-4-5", candidates[1].Model.ID)
	assert.Equal(t, "claude", candidates[1].Alias)
	assert.Equal(t, "anthropic", candidates[1].Provider.ID)

	assert.Equal(t, "deepseek-chat", candidates[2].Model.ID)
	assert.Equal(t, "deepseek", candidates[2].Alias)
	assert.Equal(t, "deepseek", candidates[2].Provider.ID)

	// 大小写与空白容错
	upper, err := catalog.Resolve(" PLAN ")
	require.NoError(t, err)
	require.Len(t, upper, 3)
	assert.Equal(t, "gpt-4.1", upper[0].Model.ID)
}

func TestResolveRoleFallbackOrdering(t *testing.T) {
	catalog := loadDefaultCatalog(t)

	// 空角色回退到 main：default -> claude -> deepseek
	candidates, err := catalog.Resolve("")
	require.NoError(t, err)
	require.Len(t, candidates, 3)
	assert.Equal(t, "main", candidates[0].Role)
	assert.Equal(t, []string{"gpt-4.1", "claude-sonnet-4-5", "deepseek-chat"}, modelIDs(candidates))
	require.NotNil(t, candidates[0].Temperature)
	assert.InDelta(t, 0.7, *candidates[0].Temperature, 0.0001)

	summarize, err := catalog.Resolve("summarize")
	require.NoError(t, err)
	assert.Equal(t, []string{"gpt-4.1-mini", "qwen2.5:7b"}, modelIDs(summarize))
	assert.Equal(t, "ollama", summarize[1].Provider.ID)

	eval, err := catalog.Resolve("eval")
	require.NoError(t, err)
	assert.Equal(t, []string{"deepseek-chat", "gpt-4.1-mini"}, modelIDs(eval))
}

func TestResolveDirectModelWithoutAlias(t *testing.T) {
	catalog := &Catalog{
		Version:   "test",
		Providers: []Provider{{ID: "p", Name: "P", BaseURL: "http://localhost", Protocol: "openai"}},
		Models:    []Model{{ID: "m1", Provider: "p", DisplayName: "M1"}},
		Roles: map[string]Role{
			"main": {Name: "Main", Model: "m1"},
		},
	}
	candidates, err := catalog.Resolve("main")
	require.NoError(t, err)
	require.Len(t, candidates, 1)
	assert.Equal(t, "m1", candidates[0].Model.ID)
	assert.Empty(t, candidates[0].Alias)
	assert.Equal(t, "p", candidates[0].Provider.ID)
}

func TestLoadOverrideMerge(t *testing.T) {
	dir := t.TempDir()
	overridePath := filepath.Join(dir, "models.json")
	override := `{
  "version": "2.0.0",
  "providers": [
    {
      "id": "deepseek",
      "name": "DeepSeek 自定义",
      "base_url": "https://proxy.example/v1",
      "protocol": "openai",
      "env_keys": ["CUSTOM_DEEPSEEK_KEY"]
    },
    {
      "id": "moonshot",
      "name": "Moonshot",
      "base_url": "https://api.moonshot.cn/v1",
      "protocol": "openai",
      "env_keys": ["MOONSHOT_API_KEY"]
    }
  ],
  "models": [
    {
      "id": "deepseek-chat",
      "provider": "deepseek",
      "display_name": "DeepSeek Chat 定制版",
      "context_window": 64000,
      "max_output": 4096,
      "input_price_per_m": 0.1,
      "output_price_per_m": 0.2,
      "capabilities": ["chat"],
      "tags": ["custom"]
    },
    {
      "id": "kimi-k2",
      "provider": "moonshot",
      "display_name": "Kimi K2",
      "context_window": 128000,
      "max_output": 8192,
      "capabilities": ["chat"],
      "tags": ["custom"]
    }
  ],
  "aliases": {
    "fast": "deepseek-chat",
    "kimi": "kimi-k2"
  },
  "roles": {
    "eval": {
      "name": "结果评估",
      "model": "kimi",
      "fallbacks": ["fast"],
      "temperature": 0.1,
      "description": "使用自定义模型评估"
    }
  }
}`
	require.NoError(t, os.WriteFile(overridePath, []byte(override), 0o600))

	catalog, err := Load(overridePath)
	require.NoError(t, err)
	require.NoError(t, catalog.Validate())

	assert.Equal(t, "2.0.0", catalog.Version)
	// 覆盖的供应商/模型被替换，未提及的保留
	assert.Len(t, catalog.Providers, 5)
	assert.Len(t, catalog.Models, 8)
	deepseek := findProvider(catalog, "deepseek")
	require.NotNil(t, deepseek)
	assert.Equal(t, "DeepSeek 自定义", deepseek.Name)
	assert.Equal(t, "https://proxy.example/v1", deepseek.BaseURL)
	assert.Equal(t, []string{"CUSTOM_DEEPSEEK_KEY"}, deepseek.EnvKeys)
	assert.NotNil(t, findProvider(catalog, "ollama"))

	chat := findModel(catalog, "deepseek-chat")
	require.NotNil(t, chat)
	assert.Equal(t, "DeepSeek Chat 定制版", chat.DisplayName)
	assert.Equal(t, 64000, chat.ContextWindow)
	assert.NotNil(t, findModel(catalog, "gpt-4.1"))
	require.NotNil(t, findModel(catalog, "kimi-k2"))

	// 别名按条目替换，未提及的保留
	assert.Equal(t, "deepseek-chat", catalog.Aliases["fast"])
	assert.Equal(t, "gpt-4.1", catalog.Aliases["default"])
	assert.Equal(t, "kimi-k2", catalog.Aliases["kimi"])

	// 角色按条目替换，未提及的保留
	require.Contains(t, catalog.Roles, "main")
	eval, err := catalog.Resolve("eval")
	require.NoError(t, err)
	require.Len(t, eval, 2)
	assert.Equal(t, []string{"kimi-k2", "deepseek-chat"}, modelIDs(eval))
	require.NotNil(t, eval[0].Temperature)
	assert.InDelta(t, 0.1, *eval[0].Temperature, 0.0001)

	main, err := catalog.Resolve("main")
	require.NoError(t, err)
	assert.Equal(t, []string{"gpt-4.1", "claude-sonnet-4-5", "deepseek-chat"}, modelIDs(main))
}

func TestLoadOverrideFromEnvAndMissingIgnored(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	overridePath := filepath.Join(t.TempDir(), "custom-catalog.json")
	require.NoError(t, os.WriteFile(overridePath, []byte(`{"version":"env-1.0"}`), 0o600))
	t.Setenv(overrideEnvKey, overridePath)

	catalog, err := Load("")
	require.NoError(t, err)
	assert.Equal(t, "env-1.0", catalog.Version)

	// 覆盖文件不存在时忽略，继续使用内置目录
	t.Setenv(overrideEnvKey, "")
	missing, err := Load(filepath.Join(t.TempDir(), "not-exists.json"))
	require.NoError(t, err)
	assert.Equal(t, "1.0.0", missing.Version)

	// 空覆盖文件同样视为无覆盖
	emptyPath := filepath.Join(t.TempDir(), "empty.json")
	require.NoError(t, os.WriteFile(emptyPath, []byte("  \n"), 0o600))
	empty, err := Load(emptyPath)
	require.NoError(t, err)
	assert.Equal(t, "1.0.0", empty.Version)
}

func TestLoadInvalidOverrideReturnsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"version":`), 0o600))
	_, err := Load(path)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "解析模型目录覆盖文件")
}

func TestResolveCycleAndUnknownRole(t *testing.T) {
	catalog := &Catalog{
		Version:   "test",
		Providers: []Provider{{ID: "p", Name: "P"}},
		Models:    []Model{{ID: "m", Provider: "p"}},
		Aliases: map[string]string{
			"a":    "b",
			"b":    "a",
			"self": "self",
			"bad":  "missing",
		},
		Roles: map[string]Role{
			"main":   {Name: "Main", Model: "m"},
			"cycle":  {Name: "Cycle", Model: "a"},
			"self":   {Name: "Self", Model: "self"},
			"broken": {Name: "Broken", Model: "bad"},
		},
	}

	main, err := catalog.Resolve("main")
	require.NoError(t, err)
	require.Len(t, main, 1)
	assert.Equal(t, "m", main[0].Model.ID)

	_, err = catalog.Resolve("cycle")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "别名循环")

	_, err = catalog.Resolve("self")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "别名循环")

	_, err = catalog.Resolve("broken")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "不存在")

	_, err = catalog.Resolve("unknown-role")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "未知角色")

	// 未知模型给出明确错误
	catalog.Roles["missing-model"] = Role{Name: "Missing", Model: "nope"}
	_, err = catalog.Resolve("missing-model")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "未知模型或别名")
}

func TestValidateDetectsProblems(t *testing.T) {
	valid := &Catalog{
		Version:   "test",
		Providers: []Provider{{ID: "p", Name: "P"}},
		Models:    []Model{{ID: "m", Provider: "p"}},
		Aliases:   map[string]string{"alias": "m"},
		Roles:     map[string]Role{"main": {Name: "Main", Model: "alias", Fallbacks: []string{"m"}}},
	}
	require.NoError(t, valid.Validate())

	t.Run("重复供应商 ID", func(t *testing.T) {
		catalog := cloneCatalog(valid)
		catalog.Providers = append(catalog.Providers, Provider{ID: "p", Name: "P2"})
		err := catalog.Validate()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "重复的供应商")
	})

	t.Run("重复模型 ID", func(t *testing.T) {
		catalog := cloneCatalog(valid)
		catalog.Models = append(catalog.Models, Model{ID: "m", Provider: "p"})
		err := catalog.Validate()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "重复的模型")
	})

	t.Run("角色模型不存在", func(t *testing.T) {
		catalog := cloneCatalog(valid)
		catalog.Roles["main"] = Role{Name: "Main", Model: "nope"}
		err := catalog.Validate()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "主模型无效")
	})

	t.Run("角色备用模型不存在", func(t *testing.T) {
		catalog := cloneCatalog(valid)
		catalog.Roles["main"] = Role{Name: "Main", Model: "m", Fallbacks: []string{"nope"}}
		err := catalog.Validate()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "备用模型无效")
	})

	t.Run("别名指向不存在目标", func(t *testing.T) {
		catalog := cloneCatalog(valid)
		catalog.Aliases["dangling"] = "nope"
		err := catalog.Validate()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "指向不存在")
	})

	t.Run("别名循环", func(t *testing.T) {
		catalog := cloneCatalog(valid)
		catalog.Aliases["a"] = "b"
		catalog.Aliases["b"] = "a"
		err := catalog.Validate()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "别名循环")
	})
}

func cloneCatalog(source *Catalog) *Catalog {
	clone := &Catalog{
		Version:   source.Version,
		Providers: append([]Provider(nil), source.Providers...),
		Models:    append([]Model(nil), source.Models...),
		Aliases:   make(map[string]string, len(source.Aliases)),
		Roles:     make(map[string]Role, len(source.Roles)),
	}
	for key, value := range source.Aliases {
		clone.Aliases[key] = value
	}
	for key, value := range source.Roles {
		clone.Roles[key] = value
	}
	return clone
}

func modelIDs(candidates []ResolvedModel) []string {
	ids := make([]string, 0, len(candidates))
	for _, item := range candidates {
		ids = append(ids, item.Model.ID)
	}
	return ids
}

func findProvider(catalog *Catalog, id string) *Provider {
	for i := range catalog.Providers {
		if catalog.Providers[i].ID == id {
			return &catalog.Providers[i]
		}
	}
	return nil
}

func findModel(catalog *Catalog, id string) *Model {
	for i := range catalog.Models {
		if catalog.Models[i].ID == id {
			return &catalog.Models[i]
		}
	}
	return nil
}
