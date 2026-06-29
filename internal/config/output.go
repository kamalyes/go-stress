/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\config\output.go
 * @Description: 压测结果投递配置（Kafka / InfluxDB / OpenTelemetry）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// 结果投递类型
const (
	OutputTypeKafka    = "kafka"
	OutputTypeInfluxDB = "influxdb"
	OutputTypeOTel     = "otel"
)

// OutputConfig 结果投递配置
//
// 压测机本地只保留聚合报告；海量明细与窗口数据投递到 Kafka，由下游落 ClickHouse，
// 这样「本地打爆」时结果仍然完整、可查明细、可做跨 run 分析；
// 也可以按行协议写入 InfluxDB（v1 / v2）或 VictoriaMetrics，压测进行中直接在 Grafana 看实时大盘；
// 或按 OTLP 推给 OpenTelemetry Collector，再由 Collector 转到 Prometheus / Datadog / 云厂商监控
type OutputConfig struct {
	Type     string   `json:"type" yaml:"type"`                           // kafka | influxdb | otel
	Brokers  []string `json:"brokers,omitempty" yaml:"brokers,omitempty"` // Kafka broker 列表
	Topic    string   `json:"topic,omitempty" yaml:"topic,omitempty"`     // Kafka 目标 Topic
	ClientID string   `json:"client_id,omitempty" yaml:"client_id,omitempty"`

	// InfluxDB：URL 为服务地址（如 http://127.0.0.1:8086）；配了 token 走 v2 写入接口（bucket + org），
	// 否则走 v1 /write（database + 可选 username/password）；VictoriaMetrics 两种接口都认
	// OTel：URL 为 OTLP/HTTP 地址（如 http://collector:4318），没写路径时补 /v1/metrics
	URL           string        `json:"url,omitempty" yaml:"url,omitempty"`
	Database      string        `json:"database,omitempty" yaml:"database,omitempty"`             // v1 库名，或 v2 的 bucket
	Org           string        `json:"org,omitempty" yaml:"org,omitempty"`                       // v2 组织
	Token         string        `json:"token,omitempty" yaml:"token,omitempty"`                   // v2 令牌，支持 ${ENV}
	FlushInterval time.Duration `json:"flush_interval,omitempty" yaml:"flush_interval,omitempty"` // 写入间隔：InfluxDB 默认 1s，OTel 默认 5s
	// Headers OTel 导出时附带的请求头（如鉴权 Authorization），值支持 ${ENV}
	Headers map[string]string `json:"headers,omitempty" yaml:"headers,omitempty"`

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
	case OutputTypeKafka:
		if len(o.Brokers) == 0 {
			return fmt.Errorf("outputs.brokers 不能为空")
		}
		if o.Topic == "" {
			return fmt.Errorf("outputs.topic 不能为空")
		}
	case OutputTypeInfluxDB:
		if err := o.validateInfluxDB(); err != nil {
			return err
		}
	case OutputTypeOTel:
		if err := validateHTTPURL(o.URL, "http://collector:4318"); err != nil {
			return err
		}
		if o.FlushInterval < 0 {
			return fmt.Errorf("outputs.flush_interval 不能为负数")
		}
	default:
		return fmt.Errorf("不支持的输出类型 %q（支持: kafka、influxdb、otel）", o.Type)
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

// validateHTTPURL 校验 http(s) 地址；${ENV} 运行时才展开，这里放行
func validateHTTPURL(raw, example string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("outputs.url 不能为空（如 %s）", example)
	}
	if strings.Contains(raw, "${") {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("outputs.url 应形如 %s，实际 %q", example, raw)
	}
	return nil
}

// validateInfluxDB 校验 InfluxDB 投递：地址、库与鉴权方式
func (o *OutputConfig) validateInfluxDB() error {
	if err := validateHTTPURL(o.URL, "http://host:8086"); err != nil {
		return err
	}
	if strings.TrimSpace(o.Database) == "" {
		return fmt.Errorf("outputs.database 不能为空（v1 填库名，v2 填 bucket）")
	}
	if strings.TrimSpace(o.Token) != "" && strings.TrimSpace(o.Org) == "" {
		return fmt.Errorf("配置了 outputs.token（InfluxDB v2）时 outputs.org 不能为空")
	}
	if o.FlushInterval < 0 {
		return fmt.Errorf("outputs.flush_interval 不能为负数")
	}
	return nil
}
