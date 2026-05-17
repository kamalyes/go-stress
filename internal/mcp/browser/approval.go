/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 21:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 21:10:00
 * @FilePath: \go-stress\mcp\approval.go
 * @Description: 人工授权：敏感动作先问用户，批准后才放行，并可选写入永久白名单
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 授权相关的环境变量与常量
const (
	// BrowserAllowFileEnv 永久放行的白名单文件；off/none/false/0 表示不落盘
	BrowserAllowFileEnv = "GO_STRESS_BROWSER_ALLOW_FILE"
	// ApprovalKindBrowserHost 浏览器域名授权
	ApprovalKindBrowserHost = "browser_host"
	// ApprovalKindTool 高风险工具授权（写文件、执行命令、启动压测等）
	ApprovalKindTool = "tool"
	// ApprovalScopeSession 只在本次进程内放行
	ApprovalScopeSession = "session"
	// ApprovalScopeAlways 写入永久白名单
	ApprovalScopeAlways = "always"
)

// ApprovalRequest 一次需要用户确认的敏感动作
type ApprovalRequest struct {
	// Kind 动作类型：browser_host 域名访问 / tool 高风险工具
	Kind string `json:"kind"`
	// Host 目标主机（域名）
	Host string `json:"host,omitempty"`
	// Tool 触发这次请求的工具名
	Tool string `json:"tool,omitempty"`
	// Reason 给用户看的理由
	Reason string `json:"reason,omitempty"`
	// Command 将要执行的命令：卡片上直接展开给用户看，别只报工具名
	Command string `json:"command,omitempty"`
	// Path 将要写入 / 修改的文件
	Path string `json:"path,omitempty"`
	// Warnings 危险操作提示（rm -rf、curl | sh 等），前端标红
	Warnings []string `json:"warnings,omitempty"`
	// RuleKey 可被「同类都允许」的授信键，例如命令前缀
	RuleKey string `json:"rule_key,omitempty"`
	// RuleLabel 授信键的可读文案，例如「git status 开头的命令」
	RuleLabel string `json:"rule_label,omitempty"`
}

// ApprovalDecision 用户裁决
type ApprovalDecision struct {
	// Allowed 是否放行
	Allowed bool
	// Scope session（进程内放行）或 always（写入永久白名单）
	Scope string
	// Message 用户拒绝时给模型的一句话，让它换个做法而不是卡死
	Message string
	// Rule 允许时授信的规则键：传了它只放行同类命令，不再整个工具放开
	Rule string
}

// Approver 授权回调：实现方负责把请求推给用户并阻塞等待裁决
//
// 返回 Allowed=false 表示用户拒绝或等待超时，调用方必须中止动作
type Approver func(ctx context.Context, request ApprovalRequest) ApprovalDecision

// SetApprover 挂载授权回调；未挂载时敏感动作直接拒绝并提示配置方式
func (r *Runtime) SetApprover(approver Approver) {
	r.approverMu.Lock()
	r.approver = approver
	r.approverMu.Unlock()
}

// browserHostAllowed 判断主机是否可访问：配置文件 + 本进程内已授权 + 永久白名单
func (r *Runtime) browserHostAllowed(host string) bool {
	normalized := normalizeBrowserHost(host)
	if normalized == "" {
		return false
	}
	r.cfgMu.RLock()
	defer r.cfgMu.RUnlock()
	return r.cfg.hostAllowed(normalized) || r.grants[normalized]
}

// browserEnsureHost 主机未授权时走人工授权，返回 nil 表示可以继续
func (r *Runtime) browserEnsureHost(ctx context.Context, tool, host string) error {
	if r.browserHostAllowed(host) {
		return nil
	}

	r.approverMu.Lock()
	approver := r.approver
	r.approverMu.Unlock()

	if approver == nil {
		return fmt.Errorf("域名 %s 不在白名单内：用 %s 追加（逗号分隔，支持 *.example.com，* 表示放开全部）；"+
			"在 Web 控制台里可以逐次授权", host, BrowserAllowEnv)
	}

	decision := approver(ctx, ApprovalRequest{
		Kind:   ApprovalKindBrowserHost,
		Host:   normalizeBrowserHost(host),
		Tool:   tool,
		Reason: "浏览器要访问白名单外域名",
	})
	if !decision.Allowed {
		r.auditBrowser(tool+":approval", host, false, "用户拒绝或超时", 0)
		return fmt.Errorf("用户未授权访问 %s，本次浏览器操作已取消", host)
	}

	scope := decision.Scope
	if scope != ApprovalScopeAlways {
		scope = ApprovalScopeSession
	}
	r.auditBrowser(tool+":approval", host, true, "scope="+scope, 0)
	if err := r.grantBrowserHost(host, scope == ApprovalScopeAlways); err != nil {
		// 落盘失败不影响本次放行，但要留痕
		r.log.WarnKV("写入浏览器白名单失败", "host", host, "error", err)
	}
	return nil
}

// grantBrowserHost 放行主机：session 只记在内存，always 追加到白名单文件
func (r *Runtime) grantBrowserHost(host string, forever bool) error {
	normalized := normalizeBrowserHost(host)
	if normalized == "" {
		return errors.New("主机名为空")
	}

	r.cfgMu.Lock()
	if r.grants == nil {
		r.grants = make(map[string]bool, 4)
	}
	r.grants[normalized] = true
	allowFile := r.cfg.AllowFile
	r.cfgMu.Unlock()

	if !forever || allowFile == "" {
		return nil
	}
	return appendBrowserAllowFile(allowFile, normalized)
}

// loadBrowserAllowFile 读取永久白名单；文件不存在视为没有
func loadBrowserAllowFile(path string) ([]string, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("读取浏览器白名单失败: %w", err)
	}

	var payload struct {
		Hosts []string `json:"hosts"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("解析浏览器白名单失败: %w", err)
	}

	hosts := make([]string, 0, len(payload.Hosts))
	for _, host := range payload.Hosts {
		if normalized := normalizeBrowserHost(host); normalized != "" {
			hosts = append(hosts, normalized)
		}
	}
	return hosts, nil
}

// appendBrowserAllowFile 把主机追加进永久白名单（去重后整体重写）
func appendBrowserAllowFile(path, host string) error {
	hosts, err := loadBrowserAllowFile(path)
	if err != nil {
		return err
	}
	for _, existing := range hosts {
		if existing == host {
			return nil
		}
	}
	hosts = append(hosts, host)

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建白名单目录失败: %w", err)
	}
	payload, err := json.MarshalIndent(map[string]any{"hosts": hosts}, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化浏览器白名单失败: %w", err)
	}
	if err := os.WriteFile(path, append(payload, '\n'), 0o600); err != nil {
		return fmt.Errorf("写入浏览器白名单失败: %w", err)
	}
	return nil
}

// browserAllowFileFromEnv 永久白名单文件路径；off/none/false/0 关闭
func browserAllowFileFromEnv() string {
	raw := strings.TrimSpace(os.Getenv(BrowserAllowFileEnv))
	switch strings.ToLower(raw) {
	case "off", "none", "false", "0":
		return ""
	}
	if raw == "" {
		return filepath.Join(goStressHomeDir(), "browser-allow.json")
	}
	if abs, err := filepath.Abs(raw); err == nil {
		return abs
	}
	return raw
}
