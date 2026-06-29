/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-20 00:00:00
 * @FilePath: \go-stress\config\environment_test.go
 * @Description: 环境层叠加测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"regexp"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestApplyEnvironmentOverridesConfig 环境优先覆盖 host / 公共头 / 变量，未写的键保持原值
func TestApplyEnvironmentOverridesConfig(t *testing.T) {
	t.Setenv("GS_TEST_ENV_KEY", "secret-value")

	cfg := &Config{
		Host:      "http://base",
		Headers:   map[string]string{"X-Common": "1", "X-Tenant": "old"},
		Variables: map[string]any{"region": "old"},
		Environments: map[string]EnvironmentConfig{
			"staging": {
				Host:      "https://staging.example.com/",
				Headers:   map[string]string{"X-Tenant": "staging"},
				Variables: map[string]any{"region": "staging", "zone": "a"},
				Secrets:   map[string]string{"api_key": "${GS_TEST_ENV_KEY}"},
			},
		},
	}

	require.NoError(t, ApplyEnvironment(cfg, "staging"))

	assert.Equal(t, "https://staging.example.com", cfg.Host, "结尾斜杠要去掉，避免拼出 //v1")
	assert.Equal(t, "1", cfg.Headers["X-Common"], "环境没写的公共头保留")
	assert.Equal(t, "staging", cfg.Headers["X-Tenant"], "环境写了就覆盖")
	assert.Equal(t, "staging", cfg.Variables["region"])
	assert.Equal(t, "a", cfg.Variables["zone"])
	assert.Equal(t, "secret-value", cfg.Variables["api_key"], "凭证在加载时从进程环境展开")
}

// TestApplyEnvironmentUnknownName 环境名写错要报出可用列表
func TestApplyEnvironmentUnknownName(t *testing.T) {
	cfg := &Config{Environments: map[string]EnvironmentConfig{
		"staging": {Host: "http://staging"},
		"prod":    {Host: "http://prod"},
	}}

	err := ApplyEnvironment(cfg, "state")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "可用: prod, staging")
}

// TestApplyEnvironmentMissingSecret 凭证引用的环境变量未定义时明确报错
func TestApplyEnvironmentMissingSecret(t *testing.T) {
	cfg := &Config{Environments: map[string]EnvironmentConfig{
		"prod": {Secrets: map[string]string{"api_key": "${GS_TEST_UNDEFINED_KEY}"}},
	}}

	err := ApplyEnvironment(cfg, "prod")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "secrets.api_key")
	assert.Contains(t, err.Error(), "GS_TEST_UNDEFINED_KEY")
}

// TestApplyEnvironmentWithoutEnvironments 选了环境却没定义环境段
func TestApplyEnvironmentWithoutEnvironments(t *testing.T) {
	err := ApplyEnvironment(&Config{}, "prod")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "没有 environments")
}

type testEnvironmentProvider struct {
	envs map[string]EnvironmentConfig
}

func (p testEnvironmentProvider) Environment(name string) (EnvironmentConfig, bool) {
	env, ok := p.envs[name]
	return env, ok
}

func (p testEnvironmentProvider) EnvironmentNames() []string {
	names := make([]string, 0, len(p.envs))
	for name := range p.envs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// TestLoaderFallsBackToGlobalEnvironment 配置没声明环境时可回退全局环境
func TestLoaderFallsBackToGlobalEnvironment(t *testing.T) {
	SetEnvironmentProvider(testEnvironmentProvider{envs: map[string]EnvironmentConfig{
		"staging": {
			Host:      "https://global-staging.example.com",
			Headers:   map[string]string{"X-Tenant": "global"},
			Variables: map[string]any{"region": "global"},
		},
	}})
	t.Cleanup(func() { SetEnvironmentProvider(nil) })

	yaml := `
environment: staging
host: http://local-base
apis:
  - name: ping
    path: /v1/ping
concurrency: 1
requests: 1
`
	cfg, err := NewLoader().LoadFromBytes([]byte(yaml), "yaml")
	require.NoError(t, err)
	assert.Equal(t, "https://global-staging.example.com", cfg.Host)
	assert.Equal(t, "https://global-staging.example.com/v1/ping", cfg.APIs[0].URL)
	assert.Equal(t, "global", cfg.APIs[0].Headers["X-Tenant"])
	assert.Equal(t, "global", cfg.Variables["region"])
}

// TestGlobalEnvironmentVariablesSupportFunctions 环境变量值支持模板函数，加载时按环境求值
func TestGlobalEnvironmentVariablesSupportFunctions(t *testing.T) {
	SetEnvironmentProvider(testEnvironmentProvider{envs: map[string]EnvironmentConfig{
		"staging": {
			Host: "https://staging.example.com",
			Variables: map[string]any{
				"trace_id": `{{randomInt 1000 9999}}`,
				"tenant":   `{{randomString 6}}`,
			},
		},
	}})
	t.Cleanup(func() { SetEnvironmentProvider(nil) })

	yaml := `
environment: staging
url: https://ignored.example.com/v1/ping?trace={{.trace_id}}&tenant={{.tenant}}
concurrency: 1
requests: 1
`
	cfg, err := NewLoader().LoadFromBytes([]byte(yaml), "yaml")
	require.NoError(t, err)
	assert.Equal(t, "https://staging.example.com/v1/ping?trace={{.trace_id}}&tenant={{.tenant}}", cfg.URL)
	resolved, err := cfg.VarResolver.Resolve(cfg.URL)
	require.NoError(t, err)
	assert.Regexp(t, regexp.MustCompile(`^https://staging\.example\.com/v1/ping\?trace=\d{4}&tenant=[A-Za-z0-9]{6}$`), resolved,
		"环境变量里的函数应在解析时求值，并可用于请求地址")
	staticVars := cfg.VarResolver.StaticVariables()
	assert.Regexp(t, regexp.MustCompile(`^\d{4}$`), staticVars["trace_id"])
	assert.Regexp(t, regexp.MustCompile(`^[A-Za-z0-9]{6}$`), staticVars["tenant"])
}

// TestLocalEnvironmentOverridesGlobal 配置内声明的同名环境优先于全局环境
func TestLocalEnvironmentOverridesGlobal(t *testing.T) {
	SetEnvironmentProvider(testEnvironmentProvider{envs: map[string]EnvironmentConfig{
		"staging": {Host: "http://global.example.com"},
	}})
	t.Cleanup(func() { SetEnvironmentProvider(nil) })

	yaml := `
environment: staging
environments:
  staging:
    host: http://local.example.com
apis:
  - name: ping
    path: /ping
concurrency: 1
requests: 1
`
	cfg, err := NewLoader().LoadFromBytes([]byte(yaml), "yaml")
	require.NoError(t, err)
	assert.Equal(t, "http://local.example.com", cfg.Host)
}

// TestLoaderAppliesSelectedEnvironment 命令行环境名覆盖配置默认值，并参与 API URL 合并
func TestLoaderAppliesSelectedEnvironment(t *testing.T) {
	yaml := `
environment: prod
environments:
  prod:
    host: http://prod.internal
  staging:
    host: http://staging.internal
    headers:
      X-Tenant: staging
apis:
  - name: ping
    path: /v1/ping
concurrency: 1
requests: 1
`
	cfg, err := NewLoader().WithEnvironment("staging").LoadFromBytes([]byte(yaml), "yaml")
	require.NoError(t, err)

	assert.Equal(t, "http://staging.internal", cfg.Host)
	assert.Equal(t, "http://staging.internal/v1/ping", cfg.APIs[0].URL, "API URL 按选中的环境拼装")
	assert.Equal(t, "staging", cfg.APIs[0].Headers["X-Tenant"], "公共头跟随环境合并进 API")
}
