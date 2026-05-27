/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\model\model_egress.go
 * @Description: 出口治理领域模型：出口策略、SSH 跳板与出口回执
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import "time"

// EgressSSHJump SSH 跳板配置（预留字段：真正建隧道由外部 ssh 完成，这里只做校验与回执标注）
//
// [EN] SSH jump host configuration.
type EgressSSHJump struct {
	Host    string `json:"host" yaml:"host"`
	Port    int    `json:"port,omitempty" yaml:"port,omitempty"`
	User    string `json:"user" yaml:"user"`
	KeyPath string `json:"key_path,omitempty" yaml:"key_path,omitempty"`
}

// EgressConfig 出口治理配置
//
// Proxies 为代理池（http:// 或 socks5://），Strategy 控制轮询或随机；
// RequireReceipt 开启后未记录到出口回执的请求视为配置错误
//
// [EN] Egress policy: proxy pool, selection strategy, optional SSH jump and receipt requirement.
type EgressConfig struct {
	Mode           string         `json:"mode,omitempty" yaml:"mode,omitempty"`         // direct / proxy
	Proxies        []string       `json:"proxies,omitempty" yaml:"proxies,omitempty"`   // 代理池
	Strategy       string         `json:"strategy,omitempty" yaml:"strategy,omitempty"` // round_robin / random
	SSHJump        *EgressSSHJump `json:"ssh_jump,omitempty" yaml:"ssh_jump,omitempty"` // 跳板配置
	RequireReceipt bool           `json:"require_receipt,omitempty" yaml:"require_receipt,omitempty"`
}

// EgressReceipt 出口回执：记录一次请求实际使用的出口
//
// [EN] Receipt recording the egress actually used by one request.
type EgressReceipt struct {
	ID      string    `json:"id"`
	TaskID  string    `json:"task_id,omitempty"`
	Target  string    `json:"target"`
	Mode    string    `json:"mode"`
	Proxy   string    `json:"proxy,omitempty"`
	Jump    string    `json:"jump,omitempty"`
	At      time.Time `json:"at"`
	Success bool      `json:"success"`
}
