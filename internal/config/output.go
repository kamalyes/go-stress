/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\config\output.go
 * @Description: 压测结果投递配置（Kafka）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// OutputConfig 结果投递配置
//
// 压测机本地只保留聚合报告；海量明细与窗口数据投递到 Kafka，由下游落 ClickHouse，
// 这样「本地打爆」时结果仍然完整、可查明细、可做跨 run 分析
type OutputConfig struct {
	Type     string   `json:"type" yaml:"type"`       // 目前支持 kafka
	Brokers  []string `json:"brokers" yaml:"brokers"` // Kafka broker 列表
	Topic    string   `json:"topic" yaml:"topic"`     // 目标 Topic
	ClientID string   `json:"client_id,omitempty" yaml:"client_id,omitempty"`

	// Detail 明细投递策略：none（只投窗口）| failed（只投失败与跳过）| sample（按比例抽样）| all
	Detail string `json:"detail,omitempty" yaml:"detail,omitempty"`
	// SampleRate sample 模式下的抽样比例，0-1
	SampleRate float64 `json:"sample_rate,omitempty" yaml:"sample_rate,omitempty"`
	// MaxBodyBytes 明细里请求/响应体的截断长度，默认 4096
	MaxBodyBytes int `json:"max_body_bytes,omitempty" yaml:"max_body_bytes,omitempty"`

	// QueueSize 在途消息上限：满了直接丢弃并计数，不阻塞发压
	QueueSize int `json:"queue_size,omitempty" yaml:"queue_size,omitempty"`

	// TLS / SASL 认证
	TLS                bool   `json:"tls,omitempty" yaml:"tls,omitempty"`
	InsecureSkipVerify bool   `json:"insecure_skip_verify,omitempty" yaml:"insecure_skip_verify,omitempty"`
	SASLMechanism      string `json:"sasl_mechanism,omitempty" yaml:"sasl_mechanism,omitempty"` // plain
	Username           string `json:"username,omitempty" yaml:"username,omitempty"`
	Password           string `json:"password,omitempty" yaml:"password,omitempty"`
}

// Validate 校验必填项与取值范围
func (o *OutputConfig) Validate() error {
	if o == nil {
		return fmt.Errorf("输出配置为空")
	}
	switch strings.ToLower(o.Type) {
	case "kafka":
	default:
		return fmt.Errorf("不支持的输出类型 %q（支持: kafka）", o.Type)
	}
	if len(o.Brokers) == 0 {
		return fmt.Errorf("outputs.brokers 不能为空")
	}
	if o.Topic == "" {
		return fmt.Errorf("outputs.topic 不能为空")
	}
	switch strings.ToLower(o.Detail) {
	case "", "none", "failed", "sample", "all":
	default:
		return fmt.Errorf("outputs.detail 只能是 none/failed/sample/all")
	}
	if o.SampleRate < 0 || o.SampleRate > 1 {
		return fmt.Errorf("outputs.sample_rate 必须在 0-1 之间")
	}
	return nil
}

// ParseOutputURL 解析命令行 -out 的简写形式
//
//	kafka://broker1:9092,broker2:9092/go-stress?detail=failed&sample=0.01
//	kafka://user:pass@broker:9092/go-stress?sasl=plain&tls=true
func ParseOutputURL(raw string) (*OutputConfig, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("解析 -out 失败: %w", err)
	}
	if u.Scheme != "kafka" {
		return nil, fmt.Errorf("-out 目前只支持 kafka://，收到 %q", u.Scheme)
	}
	host := u.Host
	if host == "" {
		return nil, fmt.Errorf("-out 缺少 broker 地址")
	}
	topic := strings.Trim(u.Path, "/")
	if topic == "" {
		return nil, fmt.Errorf("-out 缺少 topic，形如 kafka://broker/topic")
	}

	cfg := &OutputConfig{
		Type:    "kafka",
		Brokers: strings.Split(host, ","),
		Topic:   topic,
		Detail:  "failed",
	}
	if u.User != nil {
		cfg.Username = u.User.Username()
		cfg.Password, _ = u.User.Password()
	}

	q := u.Query()
	if v := q.Get("detail"); v != "" {
		cfg.Detail = v
	}
	if v := q.Get("sample"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			cfg.SampleRate = f
			if cfg.Detail == "failed" {
				cfg.Detail = "sample"
			}
		}
	}
	if v := q.Get("max_body"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.MaxBodyBytes = n
		}
	}
	if v := q.Get("queue"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.QueueSize = n
		}
	}
	if v := q.Get("tls"); v == "true" || v == "1" {
		cfg.TLS = true
	}
	if v := q.Get("insecure"); v == "true" || v == "1" {
		cfg.InsecureSkipVerify = true
	}
	if v := q.Get("sasl"); v != "" {
		cfg.SASLMechanism = v
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}
