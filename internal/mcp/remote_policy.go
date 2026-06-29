/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\mcp\remote_policy.go
 * @Description: 远程 MCP 端点安全策略：协议与凭据限制、云元数据/链路本地拦截、主机白名单
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package mcp

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
)

// allowedRemoteHostsEnv 远程 MCP 主机白名单环境变量（逗号分隔，命中主机或其子域）
const allowedRemoteHostsEnv = "GO_STRESS_MCP_ALLOWED_HOSTS"

// blockedRemoteHosts 云元数据等敏感主机：即便配了白名单也必须拒绝
var blockedRemoteHosts = map[string]struct{}{
	"169.254.169.254":          {},
	"metadata.google.internal": {},
	"fd00:ec2::254":            {},
}

// ValidateRemoteEndpoint 校验远程 MCP 端点是否符合安全策略
//
// 只允许 http/https、拒绝 URL 内嵌凭据、拦截云元数据与链路本地地址，
// 并在 GO_STRESS_MCP_ALLOWED_HOSTS 设置时要求主机命中白名单或其子域
//
// [EN] Validates a remote MCP endpoint: http/https only, no embedded credentials,
// blocks cloud metadata and link-local hosts, and enforces the optional host allowlist env.
func ValidateRemoteEndpoint(raw string) error {
	endpoint := strings.TrimSpace(raw)
	if endpoint == "" {
		return fmt.Errorf("远程 MCP URL 不能为空")
	}
	if strings.ContainsAny(endpoint, "\r\n\x00") {
		return fmt.Errorf("远程 MCP URL 包含非法控制字符")
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return fmt.Errorf("远程 MCP URL 解析失败: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("远程 MCP URL 只支持 http/https 协议")
	}
	if parsed.User != nil {
		return fmt.Errorf("远程 MCP URL 不允许包含凭据")
	}
	host := normalizeRemoteHost(parsed.Hostname())
	if host == "" {
		return fmt.Errorf("远程 MCP URL 缺少主机名")
	}
	return checkRemoteHostPolicy(host)
}

// checkRemoteHostPolicy 主机级策略：敏感地址始终拦截，白名单仅在其设置时生效
func checkRemoteHostPolicy(host string) error {
	if _, blocked := blockedRemoteHosts[host]; blocked || isLinkLocalHost(host) {
		return fmt.Errorf("远程 MCP 目标地址被策略拒绝（云元数据或链路本地地址）: %s", host)
	}
	allowed := allowedRemoteHosts()
	if len(allowed) == 0 {
		return nil
	}
	for _, item := range allowed {
		if host == item || strings.HasSuffix(host, "."+item) {
			return nil
		}
	}
	return fmt.Errorf("远程 MCP 目标主机不在 %s 白名单内: %s", allowedRemoteHostsEnv, host)
}

// allowedRemoteHosts 解析白名单环境变量
func allowedRemoteHosts() []string {
	raw := strings.TrimSpace(os.Getenv(allowedRemoteHostsEnv))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	hosts := make([]string, 0, len(parts))
	for _, part := range parts {
		if host := normalizeRemoteHost(part); host != "" {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

// normalizeRemoteHost 统一主机名格式：小写、去端口/方括号/末尾点，IP 归一化为标准写法
func normalizeRemoteHost(host string) string {
	host = strings.TrimSpace(strings.ToLower(host))
	host = strings.Trim(host, "[]")
	host = strings.TrimSuffix(host, ".")
	if host == "" {
		return ""
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	return host
}

// isLinkLocalHost 判断是否为 IPv4/IPv6 链路本地地址
func isLinkLocalHost(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
}
