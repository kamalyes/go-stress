/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-20 00:00:00
 * @FilePath: \go-stress\config\environment.go
 * @Description: 环境层：同一份用例在不同部署之间只差地址、公共头、变量与凭证
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// EnvironmentProvider 全局环境提供者（控制台维护的环境配置）
//
// 配置里没有声明的环境名可以回退到全局环境，这样同一份用例换环境
// 只需要改 environment 字段，不必在每个用例里重复维护环境段
type EnvironmentProvider interface {
	Environment(name string) (EnvironmentConfig, bool)
	EnvironmentNames() []string
}

var (
	environmentProviderMu sync.RWMutex
	environmentProvider   EnvironmentProvider
)

// SetEnvironmentProvider 注入全局环境提供者；传 nil 取消注册（测试清理用）
func SetEnvironmentProvider(provider EnvironmentProvider) {
	environmentProviderMu.Lock()
	environmentProvider = provider
	environmentProviderMu.Unlock()
}

func currentEnvironmentProvider() EnvironmentProvider {
	environmentProviderMu.RLock()
	provider := environmentProvider
	environmentProviderMu.RUnlock()
	return provider
}

// EnvironmentConfig 一个环境的差异层
//
// 刻意只保留四个通用维度，不出现任何具体业务概念：
//   - host：目标地址
//   - headers：公共请求头（租户标识、路由标签、灰度标记等）
//   - variables：普通变量，进变量表供 {{.name}} 引用
//   - secrets：凭证类变量，值通常是 ${ENV_VAR}，加载时才从进程环境展开
//
// 用例本身不写死环境差异，换环境只换选中的名字；
// 命令行 -env 优先于配置里声明的默认 environment
type EnvironmentConfig struct {
	Host      string            `json:"host,omitempty" yaml:"host,omitempty"`
	Headers   map[string]string `json:"headers,omitempty" yaml:"headers,omitempty"`
	Variables map[string]any    `json:"variables,omitempty" yaml:"variables,omitempty"`
	Secrets   map[string]string `json:"secrets,omitempty" yaml:"secrets,omitempty"`
}

// ApplyEnvironment 把选定环境叠加到配置上
//
// 覆盖方向统一为「环境优先」：同一个键在配置级与环境里都写了，说明环境更具体，
// 以环境为准；环境没写的键保持配置级取值
func ApplyEnvironment(cfg *Config, name string) error {
	if cfg == nil || name == "" {
		return nil
	}
	env, ok := cfg.Environments[name]
	if !ok {
		if provider := currentEnvironmentProvider(); provider != nil {
			env, ok = provider.Environment(name)
		}
	}
	if !ok {
		names := cfg.EnvironmentNames()
		if provider := currentEnvironmentProvider(); provider != nil {
			names = append(names, provider.EnvironmentNames()...)
		}
		if len(names) == 0 {
			return fmt.Errorf("选择了环境 %q，但配置里没有 environments 段", name)
		}
		sort.Strings(names)
		return fmt.Errorf("环境 %q 不存在（可用: %s）", name, strings.Join(names, ", "))
	}

	if env.Host != "" {
		// 去掉结尾斜杠：host 与 path 直接拼接，留着会拼出 //v1/xxx
		host := strings.TrimRight(env.Host, "/")
		cfg.Host = host
		// 单接口 url 模式不会走 host+path 合并，这里同步把 origin 换成环境地址，
		// 保留原 path / query（可能含模板）
		if cfg.URL != "" && strings.Contains(cfg.URL, "://") {
			rest := cfg.URL[strings.Index(cfg.URL, "://")+3:]
			if cut := strings.IndexAny(rest, "/?#"); cut >= 0 {
				cfg.URL = host + rest[cut:]
			} else {
				cfg.URL = host
			}
		}
	}
	if len(env.Headers) > 0 {
		if cfg.Headers == nil {
			cfg.Headers = make(map[string]string, len(env.Headers))
		}
		for key, value := range env.Headers {
			cfg.Headers[key] = value
		}
	}
	if len(env.Variables) > 0 || len(env.Secrets) > 0 {
		if cfg.Variables == nil {
			cfg.Variables = make(map[string]any, len(env.Variables)+len(env.Secrets))
		}
		for key, value := range env.Variables {
			cfg.Variables[key] = value
		}
		for key, value := range env.Secrets {
			// 密钥只在加载时展开：Config 本身仍保持 ${ENV_VAR} 原样，
			// 任务配置被序列化下发时不会把展开后的值带出去
			expanded, err := ExpandEnv(value)
			if err != nil {
				return fmt.Errorf("环境 %q 的 secrets.%s: %w", name, key, err)
			}
			cfg.Variables[key] = expanded
		}
	}
	return nil
}

// EnvironmentNames 已定义的环境名（排序后返回，供报错与提示使用）
func (c *Config) EnvironmentNames() []string {
	if c == nil || len(c.Environments) == 0 {
		return nil
	}
	names := make([]string, 0, len(c.Environments))
	for name := range c.Environments {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
