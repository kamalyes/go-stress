/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-20 00:00:00
 * @FilePath: \go-stress\config\token.go
 * @Description: 令牌续期配置（长跑时访问令牌过期后自动续上）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import "fmt"

// DefaultTokenTriggerStatus 默认视为「令牌已失效」的状态码
const DefaultTokenTriggerStatus = 401

// TokenConfig 令牌续期配置
//
// 访问令牌有有效期，压测跑久了会中途过期：此后的请求全部 401，
// 报告里失败率飙红，但原因既不是服务变慢也不是服务不稳定，而是会话没续上
// 续期链就是这条「续上」的路径：命中触发状态码时按序重跑链上的 API
// （登录，或用 refresh_token 换新令牌），提取出的新令牌写回变量表后，
// 重放当前请求，压测继续往下跑
type TokenConfig struct {
	// APIs 续期链：按序执行的 API 名，必须与 apis[].name 一致
	APIs []string `json:"apis" yaml:"apis"`

	// TriggerStatus 触发续期的状态码，留空取 401
	TriggerStatus []int `json:"trigger_status,omitempty" yaml:"trigger_status,omitempty"`

	// MaxRefresh 单条请求最多续期重放次数，留空或 <=0 取 1
	//
	// 必须有上限：续期本身失败时（密钥过期、账号被锁），没有上限就是
	// 「401 → 重登录 → 仍 401」的死循环，流量翻几倍还测不出任何结论
	MaxRefresh int `json:"max_refresh,omitempty" yaml:"max_refresh,omitempty"`
}

// Enabled 是否启用续期
func (t *TokenConfig) Enabled() bool {
	return t != nil && len(t.APIs) > 0
}

// MaxRefreshOrDefault 实际生效的续期重放上限
func (t *TokenConfig) MaxRefreshOrDefault() int {
	if t == nil || t.MaxRefresh <= 0 {
		return 1
	}
	return t.MaxRefresh
}

// Triggered 该状态码是否表示令牌已失效
func (t *TokenConfig) Triggered(status int) bool {
	if t == nil {
		return false
	}
	if len(t.TriggerStatus) == 0 {
		return status == DefaultTokenTriggerStatus
	}
	for _, code := range t.TriggerStatus {
		if code == status {
			return true
		}
	}
	return false
}

// IsChainAPI 该 API 是否属于续期链
//
// 续期链自己返回 401 时不能再触发续期：否则就是链在调用自己
func (t *TokenConfig) IsChainAPI(name string) bool {
	if t == nil {
		return false
	}
	for _, apiName := range t.APIs {
		if apiName == name {
			return true
		}
	}
	return false
}

// Validate 校验续期配置
//
// 链上的名字写错是最典型的坑：配置能加载、压测能跑，只是令牌过期后
// 「续期」这一步每次都在找一个不存在的 API，失败原因淹没在 401 里
func (t *TokenConfig) Validate(apis []APIConfig) error {
	if t == nil {
		return nil
	}
	if len(t.APIs) == 0 {
		return fmt.Errorf("token.apis 不能为空：写清令牌失效后要重跑哪条链（如登录、刷新令牌）")
	}
	if t.MaxRefresh < 0 {
		return fmt.Errorf("token.max_refresh 不能为负数: %d", t.MaxRefresh)
	}

	known := make(map[string]bool, len(apis))
	for i := range apis {
		if apis[i].Name != "" {
			known[apis[i].Name] = true
		}
	}

	seen := make(map[string]bool, len(t.APIs))
	for i, name := range t.APIs {
		if name == "" {
			return fmt.Errorf("token.apis[%d] 不能为空", i+1)
		}
		if seen[name] {
			return fmt.Errorf("token.apis 里的 [%s] 重复", name)
		}
		seen[name] = true
		if !known[name] {
			return fmt.Errorf("token.apis 引用了不存在的 API [%s]：请检查 apis[].name 是否拼错", name)
		}
	}

	for _, code := range t.TriggerStatus {
		if code < 100 || code > 599 {
			return fmt.Errorf("token.trigger_status 含非法状态码: %d", code)
		}
	}
	return nil
}
