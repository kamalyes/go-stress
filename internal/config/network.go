/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-26 00:00:00
 * @FilePath: \go-stress\internal\config\network.go
 * @Description: HTTP 连接的出口地址与网络环境模拟（源 IP 轮转、带宽与往返时延）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/pkg/statistics"
)

// NetworkConfig HTTP 连接的出口与网络环境
//
// 源 IP 对应 LoadRunner 的 IP Spoofing、JMeter 的 Source address：被测服务按客户端 IP
// 限流或做负载均衡时，单个出口 IP 测不出真实分布；带宽与时延对应 LoadRunner 的网速模拟、
// JMeter 的 cps，用来看弱网用户的真实体验
//
// [EN] Source IP rotation and per-connection bandwidth / RTT emulation for HTTP.
type NetworkConfig struct {
	// SourceIPs 出口 IP 列表，每条新建连接按顺序轮流绑定一个（长连接下约等于每个虚拟用户一个）
	//
	// 分布式下每个节点只取自己网卡上有的地址，一份列表可以覆盖多台机器；一个都没有时报错
	SourceIPs []string `json:"source_ips,omitempty" yaml:"source_ips,omitempty"`

	// Profile 预设网络档位：2g / 3g-slow / 3g / 4g / lte，下面三项留空时按档位取值
	Profile string `json:"profile,omitempty" yaml:"profile,omitempty"`

	// DownloadKbps 每条连接的下行带宽（千比特每秒），0 表示不限
	DownloadKbps int `json:"download_kbps,omitempty" yaml:"download_kbps,omitempty"`

	// UploadKbps 每条连接的上行带宽（千比特每秒），0 表示不限
	UploadKbps int `json:"upload_kbps,omitempty" yaml:"upload_kbps,omitempty"`

	// Latency 附加的往返时延：建连多等一个往返，每次发完请求到读到响应至少隔这么久
	Latency time.Duration `json:"latency,omitempty" yaml:"latency,omitempty"`
}

// networkProfile 预设档位的带宽与往返时延
type networkProfile struct {
	down, up int
	latency  time.Duration
}

// networkProfiles 取自 WebPageTest 公开的连接档位，便于和前端性能数据对照
var networkProfiles = map[string]networkProfile{
	"2g":      {down: 280, up: 256, latency: 800 * time.Millisecond},
	"3g-slow": {down: 400, up: 400, latency: 400 * time.Millisecond},
	"3g":      {down: 1600, up: 768, latency: 300 * time.Millisecond},
	"4g":      {down: 9000, up: 9000, latency: 170 * time.Millisecond},
	"lte":     {down: 12000, up: 12000, latency: 70 * time.Millisecond},
}

// NetworkProfileNames 预设档位名，按带宽从低到高
func NetworkProfileNames() []string {
	return []string{"2g", "3g-slow", "3g", "4g", "lte"}
}

// Shaped 是否限制了带宽或附加了时延
func (n *NetworkConfig) Shaped() bool {
	return n != nil && (n.DownloadKbps > 0 || n.UploadKbps > 0 || n.Latency > 0)
}

// ApplyNetwork 校验 http.network 并把预设档位展开成具体数值
func (c *Config) ApplyNetwork() error {
	if c.HTTP == nil || c.HTTP.Network == nil {
		return nil
	}
	n := c.HTTP.Network
	if n.Profile != "" {
		profile, ok := networkProfiles[strings.ToLower(strings.TrimSpace(n.Profile))]
		if !ok {
			return fmt.Errorf("http.network.profile %q 不认识，可选：%s", n.Profile, strings.Join(NetworkProfileNames(), " / "))
		}
		n.Profile = strings.ToLower(strings.TrimSpace(n.Profile))
		if n.DownloadKbps == 0 {
			n.DownloadKbps = profile.down
		}
		if n.UploadKbps == 0 {
			n.UploadKbps = profile.up
		}
		if n.Latency == 0 {
			n.Latency = profile.latency
		}
	}
	if n.DownloadKbps < 0 || n.UploadKbps < 0 {
		return fmt.Errorf("http.network 的带宽不能为负数")
	}
	if n.Latency < 0 {
		return fmt.Errorf("http.network.latency 不能为负数")
	}
	ips := make([]string, 0, len(n.SourceIPs))
	for _, raw := range n.SourceIPs {
		ip := strings.TrimSpace(raw)
		if ip == "" {
			continue
		}
		if net.ParseIP(ip) == nil {
			return fmt.Errorf("http.network.source_ips 里的 %q 不是合法 IP", raw)
		}
		ips = append(ips, ip)
	}
	n.SourceIPs = ips
	return nil
}

// NetworkInfo 报告里展示的网络环境摘要；没配源 IP 也没限速时为空
func (c *Config) NetworkInfo() *statistics.NetworkInfo {
	if c == nil || c.HTTP == nil || c.HTTP.Network == nil {
		return nil
	}
	n := c.HTTP.Network
	if !n.Shaped() && len(n.SourceIPs) == 0 {
		return nil
	}
	return &statistics.NetworkInfo{
		Profile:      n.Profile,
		DownloadKbps: n.DownloadKbps,
		UploadKbps:   n.UploadKbps,
		LatencyMs:    float64(n.Latency) / float64(time.Millisecond),
		SourceIPs:    len(n.SourceIPs),
	}
}
