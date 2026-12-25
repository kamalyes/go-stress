package config

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/kamalyes/go-stress/pkg/statistics"
)

// maxMonitorMetrics 一次最多关联的指标条数：每条都要单独查一次 Prometheus，太多会拖慢报告生成
const maxMonitorMetrics = 12

// MonitorConfig 被测服务监控
//
// 压测结束后按压测时段向 Prometheus 拉取这些指标，和吞吐、延迟画在同一时间轴上，
// 并算出每个指标与 P95 的相关度、拐点前后的变化，回答「延迟涨的时候服务端哪里也在涨」
type MonitorConfig struct {
	// Prometheus 查询地址，如 http://prometheus:9090（兼容 VictoriaMetrics、Thanos 等同一 HTTP API 的实现）
	Prometheus string `json:"prometheus" yaml:"prometheus"`
	// Headers 查询时附带的请求头，如鉴权 Authorization
	Headers map[string]string `json:"headers,omitempty" yaml:"headers,omitempty"`
	// Metrics 要关联的指标；每条一个 PromQL，返回多条序列时按时间相加
	Metrics []MonitorMetric `json:"metrics" yaml:"metrics"`
}

// MonitorMetric 一条被测服务指标
type MonitorMetric struct {
	Name  string `json:"name" yaml:"name"`                     // 展示名，如「订单服务 CPU」
	Query string `json:"query" yaml:"query"`                   // PromQL，如 sum(rate(process_cpu_seconds_total{job="order"}[30s]))
	Unit  string `json:"unit,omitempty" yaml:"unit,omitempty"` // 单位，仅用于展示，如 cores、MB、%
}

// Validate 校验必填项
func (m *MonitorConfig) Validate() error {
	if m == nil {
		return nil
	}
	u, err := url.Parse(strings.TrimSpace(m.Prometheus))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("monitor.prometheus 必须是 http(s) 地址，如 http://prometheus:9090")
	}
	if len(m.Metrics) == 0 {
		return fmt.Errorf("monitor.metrics 至少配置一条指标")
	}
	if len(m.Metrics) > maxMonitorMetrics {
		return fmt.Errorf("monitor.metrics 最多 %d 条", maxMonitorMetrics)
	}
	for i, metric := range m.Metrics {
		if strings.TrimSpace(metric.Name) == "" {
			return fmt.Errorf("monitor.metrics[%d].name 不能为空", i)
		}
		if strings.TrimSpace(metric.Query) == "" {
			return fmt.Errorf("monitor.metrics[%d].query 不能为空", i)
		}
	}
	return nil
}

// Source 转成报告层的指标来源
func (m *MonitorConfig) Source() statistics.TargetMetricSource {
	src := statistics.TargetMetricSource{URL: strings.TrimSpace(m.Prometheus), Headers: m.Headers}
	for _, metric := range m.Metrics {
		src.Metrics = append(src.Metrics, statistics.TargetMetricQuery{Name: metric.Name, Query: metric.Query, Unit: metric.Unit})
	}
	return src
}

// validateServerThresholds server{metric=xxx} 达标线必须对应 monitor.metrics 里的某个 name
//
// 写错名字或忘了配 monitor 时，压完才发现这条达标线永远判红，这里在启动时就报出
func (c *Config) validateServerThresholds() error {
	for key := range c.Thresholds {
		k := strings.TrimSpace(key)
		open, end := strings.Index(k, "{"), strings.LastIndex(k, "}")
		if open < 0 || end < open || strings.TrimSpace(k[:open]) != "server" {
			continue
		}
		label, value, _ := strings.Cut(k[open+1:end], "=")
		if strings.TrimSpace(label) != "metric" {
			continue // 写法错误交给达标线求值报出
		}
		name := strings.Trim(strings.TrimSpace(value), `"'`)
		if c.Monitor == nil {
			return fmt.Errorf("达标线 %s 需要先配置 monitor", key)
		}
		found := false
		for _, m := range c.Monitor.Metrics {
			if m.Name == name {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("达标线 %s 引用的指标 %s 不在 monitor.metrics 里", key, name)
		}
	}
	return nil
}
