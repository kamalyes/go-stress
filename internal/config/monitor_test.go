package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMonitorConfigValidate(t *testing.T) {
	var nilCfg *MonitorConfig
	assert.NoError(t, nilCfg.Validate())

	ok := &MonitorConfig{Prometheus: "http://prom:9090", Metrics: []MonitorMetric{{Name: "CPU", Query: "up"}}}
	assert.NoError(t, ok.Validate())
	src := ok.Source()
	assert.Equal(t, "http://prom:9090", src.URL)
	assert.Equal(t, "up", src.Metrics[0].Query)

	assert.ErrorContains(t, (&MonitorConfig{Prometheus: "prom:9090", Metrics: ok.Metrics}).Validate(), "http(s)")
	assert.ErrorContains(t, (&MonitorConfig{Prometheus: "http://prom:9090"}).Validate(), "至少配置一条")
	assert.ErrorContains(t, (&MonitorConfig{Prometheus: "http://prom:9090", Metrics: []MonitorMetric{{Name: "CPU"}}}).Validate(), "query 不能为空")
	assert.ErrorContains(t, (&MonitorConfig{Prometheus: "http://prom:9090", Metrics: []MonitorMetric{{Query: "up"}}}).Validate(), "name 不能为空")
}

func TestServerThresholdNeedsMonitor(t *testing.T) {
	base := "protocol: http\nurl: http://127.0.0.1/\nconcurrency: 1\nrequests: 1\nthresholds:\n  server{metric=cpu}: [\"max<4\"]\n"
	_, err := NewLoader().LoadFromBytes([]byte(base), "yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "需要先配置 monitor")

	mon := "monitor:\n  prometheus: http://127.0.0.1:9090\n  metrics:\n    - name: mem\n      query: up\n"
	_, err = NewLoader().LoadFromBytes([]byte(base+mon), "yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "不在 monitor.metrics 里")

	_, err = NewLoader().LoadFromBytes([]byte(base+strings.Replace(mon, "name: mem", "name: cpu", 1)), "yaml")
	require.NoError(t, err)

	spaced := strings.Replace(base, "server{metric=cpu}", "\"server{metric=订单 CPU}\"", 1)
	_, err = NewLoader().LoadFromBytes([]byte(spaced+strings.Replace(mon, "name: mem", "name: 订单 CPU", 1)), "yaml")
	require.NoError(t, err, "名字里带空格")
}
