/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\config\socket.go
 * @Description: TCP / UDP 原生 Socket 协议配置：载荷编码、响应分帧与连接策略
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Socket 载荷编码
const (
	SocketEncodingText   = "text"
	SocketEncodingHex    = "hex"
	SocketEncodingBase64 = "base64"
)

// SocketConfig 原生 Socket 协议配置（对标 JMeter TCP Sampler / LoadRunner Windows Sockets）
//
// 目标写在 url：tcp://host:port、tls://host:port、udp://host:port；本段只管载荷与分帧，可整段省略。
// 请求体按 encoding 解码成字节发送；响应按分帧规则读完后再按同一编码转回文本，断言与提取直接作用在这段文本上
type SocketConfig struct {
	Encoding string `json:"encoding,omitempty" yaml:"encoding,omitempty"` // text（默认）/ hex / base64

	// 响应分帧：四选一，都不写时 TCP 读到第一段数据即返回、UDP 读一个数据报
	Delimiter    string `json:"delimiter,omitempty" yaml:"delimiter,omitempty"`         // 读到分隔符为止（按 encoding 解码，如 "\n" 或 hex "0d0a"），响应体不含分隔符
	LengthPrefix int    `json:"length_prefix,omitempty" yaml:"length_prefix,omitempty"` // 1 / 2 / 4 字节大端长度头：发送时自动加头，读取时按头取整帧
	ReadBytes    int    `json:"read_bytes,omitempty" yaml:"read_bytes,omitempty"`       // 固定读取字节数
	NoResponse   bool   `json:"no_response,omitempty" yaml:"no_response,omitempty"`     // 只发不收，耗时为写出耗时

	// ShortConnection 每个请求新建连接（短连接），耗时含建连；默认每个并发用户复用一条长连接
	ShortConnection bool          `json:"short_connection,omitempty" yaml:"short_connection,omitempty"`
	ConnectTimeout  time.Duration `json:"connect_timeout,omitempty" yaml:"connect_timeout,omitempty"`     // 建连超时，0 取 5s
	MaxResponseSize int           `json:"max_response_size,omitempty" yaml:"max_response_size,omitempty"` // 单个响应上限字节数，0 取 1MiB，防止分帧写错时无限读
	TLS             *TLSConfig    `json:"tls,omitempty" yaml:"tls,omitempty"`                             // tls:// 地址的证书配置
}

// ParseSocketURL 解析 socket 目标地址，返回网络类型（tcp / udp）、host:port 与是否加密
func ParseSocketURL(raw string) (network, addr string, secure bool, err error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.Port() == "" {
		return "", "", false, fmt.Errorf("socket 地址应形如 tcp://host:port、tls://host:port 或 udp://host:port，实际 %q", raw)
	}
	switch strings.ToLower(u.Scheme) {
	case "tcp":
		return "tcp", u.Host, false, nil
	case "tls":
		return "tcp", u.Host, true, nil
	case "udp":
		return "udp", u.Host, false, nil
	}
	return "", "", false, fmt.Errorf("socket 地址只支持 tcp:// tls:// udp://，实际 %q", raw)
}

// Validate 校验分帧与编码设置
func (c *SocketConfig) Validate() error {
	if c == nil {
		return nil
	}
	switch c.EncodingOrDefault() {
	case SocketEncodingText, SocketEncodingHex, SocketEncodingBase64:
	default:
		return fmt.Errorf("socket.encoding 只支持 text / hex / base64，实际 %q", c.Encoding)
	}
	framing := 0
	for _, set := range []bool{c.Delimiter != "", c.LengthPrefix != 0, c.ReadBytes != 0, c.NoResponse} {
		if set {
			framing++
		}
	}
	if framing > 1 {
		return fmt.Errorf("socket 的 delimiter / length_prefix / read_bytes / no_response 只能选一个")
	}
	switch c.LengthPrefix {
	case 0, 1, 2, 4:
	default:
		return fmt.Errorf("socket.length_prefix 只支持 1 / 2 / 4，实际 %d", c.LengthPrefix)
	}
	if c.ReadBytes < 0 || c.MaxResponseSize < 0 || c.ConnectTimeout < 0 {
		return fmt.Errorf("socket.read_bytes / max_response_size / connect_timeout 不能为负数")
	}
	if c.Delimiter != "" {
		d, err := c.Decode(c.Delimiter)
		if err != nil {
			return fmt.Errorf("socket.delimiter 按 %s 解码失败: %w", c.EncodingOrDefault(), err)
		}
		if len(d) == 0 {
			return fmt.Errorf("socket.delimiter 解码后为空")
		}
	}
	return nil
}

// ValidateFor 结合网络类型校验：UDP 一个数据报就是一条完整响应，不需要也不支持流式分帧
func (c *SocketConfig) ValidateFor(network string) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if network == "udp" && c != nil && (c.Delimiter != "" || c.ReadBytes != 0 || c.ShortConnection) {
		return fmt.Errorf("udp 一个数据报即一条响应，不支持 delimiter / read_bytes / short_connection")
	}
	return nil
}

// EncodingOrDefault 编码，未写时为 text
func (c *SocketConfig) EncodingOrDefault() string {
	if c == nil || c.Encoding == "" {
		return SocketEncodingText
	}
	return strings.ToLower(c.Encoding)
}

// Decode 把配置里的文本按编码转成字节；hex 允许空格分隔，便于照抄抓包结果
func (c *SocketConfig) Decode(s string) ([]byte, error) {
	switch c.EncodingOrDefault() {
	case SocketEncodingHex:
		return hex.DecodeString(strings.Join(strings.Fields(s), ""))
	case SocketEncodingBase64:
		return base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	default:
		return []byte(s), nil
	}
}

// Encode 把收到的字节按编码转成文本，供断言、提取与报告展示
func (c *SocketConfig) Encode(b []byte) string {
	switch c.EncodingOrDefault() {
	case SocketEncodingHex:
		return hex.EncodeToString(b)
	case SocketEncodingBase64:
		return base64.StdEncoding.EncodeToString(b)
	default:
		return string(b)
	}
}

// validateSocketTargets 校验 socket 协议下顶层与各接口的地址，以及分帧设置与网络类型是否匹配
func validateSocketTargets(cfg *Config) error {
	urls := []string{cfg.URL}
	for _, api := range cfg.APIs {
		urls = append(urls, api.URL)
	}
	for _, raw := range urls {
		if strings.TrimSpace(raw) == "" || strings.Contains(raw, "{{") || strings.Contains(raw, "${") {
			continue // 空值由 URL 必填校验负责；模板与环境变量到运行期再解析
		}
		network, _, _, err := ParseSocketURL(raw)
		if err != nil {
			return err
		}
		if err := cfg.Socket.ValidateFor(network); err != nil {
			return err
		}
	}
	return cfg.Socket.Validate()
}
