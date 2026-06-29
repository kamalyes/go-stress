/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\config\output_url.go
 * @Description: 命令行 -out 简写解析：kafka:// influxdb:// otel://
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ParseOutputURL 解析命令行 -out 的简写形式
//
//	kafka://broker1:9092,broker2:9092/go-stress?detail=failed&sample=0.01
//	kafka://user:pass@broker:9092/go-stress?sasl=plain&tls=true
//	influxdb://user:pass@127.0.0.1:8086/k6?detail=none            （v1，tls=true 走 https）
//	influxdb://127.0.0.1:8086/bucket?org=ops&token=xxx             （v2）
//	otel://collector:4318?flush=5s&header.Authorization=Bearer%20xxx  （OTLP/HTTP，tls=true 走 https）
func ParseOutputURL(raw string) (*OutputConfig, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("解析 -out 失败: %w", err)
	}
	switch u.Scheme {
	case OutputTypeInfluxDB:
		return parseInfluxDBOutputURL(u)
	case OutputTypeOTel:
		return parseOTelOutputURL(u)
	case OutputTypeKafka:
	default:
		return nil, fmt.Errorf("-out 只支持 kafka:// influxdb:// otel://，收到 %q", u.Scheme)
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

// parseInfluxDBOutputURL 解析 influxdb:// 简写；明细默认不写（每条请求一个点会把时序库写爆），需要时加 detail=failed
func parseInfluxDBOutputURL(u *url.URL) (*OutputConfig, error) {
	if u.Host == "" {
		return nil, fmt.Errorf("-out 缺少 InfluxDB 地址，形如 influxdb://host:8086/db")
	}
	database := strings.Trim(u.Path, "/")
	if database == "" {
		return nil, fmt.Errorf("-out 缺少库名，形如 influxdb://host:8086/db")
	}
	q := u.Query()
	scheme := "http"
	if v := q.Get("tls"); v == "true" || v == "1" {
		scheme = "https"
	}
	cfg := &OutputConfig{
		Type:     OutputTypeInfluxDB,
		URL:      scheme + "://" + u.Host,
		Database: database,
		Org:      q.Get("org"),
		Token:    q.Get("token"),
		Detail:   "none",
	}
	if u.User != nil {
		cfg.Username = u.User.Username()
		cfg.Password, _ = u.User.Password()
	}
	if v := q.Get("detail"); v != "" {
		cfg.Detail = v
	}
	if v := q.Get("sample"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			cfg.SampleRate = f
			if cfg.Detail == "none" {
				cfg.Detail = "sample"
			}
		}
	}
	if v := q.Get("flush"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return nil, fmt.Errorf("-out 的 flush 不是合法时长: %q", v)
		}
		cfg.FlushInterval = d
	}
	if v := q.Get("queue"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.QueueSize = n
		}
	}
	if v := q.Get("insecure"); v == "true" || v == "1" {
		cfg.InsecureSkipVerify = true
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// parseOTelOutputURL 解析 otel:// 简写：路径原样保留（默认 /v1/metrics），header.<名称>=值 作为导出请求头
func parseOTelOutputURL(u *url.URL) (*OutputConfig, error) {
	if u.Host == "" {
		return nil, fmt.Errorf("-out 缺少 Collector 地址，形如 otel://collector:4318")
	}
	q := u.Query()
	scheme := "http"
	if v := q.Get("tls"); v == "true" || v == "1" {
		scheme = "https"
	}
	cfg := &OutputConfig{Type: OutputTypeOTel, URL: scheme + "://" + u.Host + u.Path, Detail: "none"}
	for key, values := range q {
		if name, ok := strings.CutPrefix(key, "header."); ok && name != "" && len(values) > 0 {
			if cfg.Headers == nil {
				cfg.Headers = map[string]string{}
			}
			cfg.Headers[name] = values[0]
		}
	}
	if v := q.Get("detail"); v != "" {
		cfg.Detail = v
	}
	if v := q.Get("flush"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return nil, fmt.Errorf("-out 的 flush 不是合法时长: %q", v)
		}
		cfg.FlushInterval = d
	}
	if v := q.Get("insecure"); v == "true" || v == "1" {
		cfg.InsecureSkipVerify = true
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}
