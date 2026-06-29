/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\core\flow\convert_settings_test.go
 * @Description: 测试 convert_settings.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"testing"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// fullSettingsConfig 覆盖 settings 转换涉及的全部字段（APIs / Variables 由流程节点承载，不在此列）
func fullSettingsConfig() *config.Config {
	recycle := false
	keepAlive := true
	return &config.Config{
		Protocol: config.ProtocolHTTP, Concurrency: 8, Requests: 100, Duration: time.Minute, Timeout: 3 * time.Second,
		Host: "http://h", URL: "http://h/x", Method: "GET", Headers: map[string]string{"A": "1"}, Body: "b",
		Topic: "t", Key: "k", Command: "PING", Args: []string{"x"},
		ThinkTime: &config.ThinkTimeConfig{Type: config.ThinkTimeConstant, Delay: time.Second},
		CSVData: &config.CSVDataConfig{Path: "d.csv", Variables: []string{"u", "p"}, Delimiter: ";", Recycle: &recycle,
			IgnoreFirstLine: true, Sharing: config.CSVSharing("thread"), ShardIndex: 1, ShardCount: 3, BindRow: true, RotateRows: 2},
		Environment: "dev",
		Environments: map[string]config.EnvironmentConfig{"dev": {Host: "http://dev", Headers: map[string]string{"E": "1"},
			Variables: map[string]any{"n": int64(1), "s": "x"}, Secrets: map[string]string{"tok": "s"}}},
		HTTP:      &config.HTTPConfig{HTTP2: true, KeepAlive: keepAlive, MaxConnsPerHost: 5},
		GRPC:      &config.GRPCConfig{Service: "svc", Method: "M"},
		WebSocket: &config.WebSocketConfig{PingInterval: time.Second},
		Kafka:     &config.KafkaConfig{Brokers: []string{"b"}, Topic: "t"},
		Redis:     &config.RedisConfig{Addr: "r:6379", DB: 1},
		MQTT:      &config.MQTTConfig{Broker: "tcp://m", QoS: 1},
		Socket:    &config.SocketConfig{Encoding: "text"},
		Advanced: &config.AdvancedConfig{EnableBreaker: true, MaxFailures: 5, ResetTimeout: time.Second, EnableRetry: true,
			MaxRetries: 2, RetryInterval: time.Second, RampUp: 10 * time.Second, RealtimePort: 8088, DisableRealtime: true,
			TargetQPS: 100, MaxConcurrency: 50, DisableTraceHeader: true, RequestIDHeader: "X-Req", TraceCaptureHeaders: []string{"X-T"},
			Stages: []config.Stage{{Duration: time.Second, TargetQPS: 10, Mode: config.StageModeStep}}},
		AbortOnFail: &config.AbortOnFailConfig{Enabled: true, Delay: time.Second, MinRequests: 10},
		Breakpoint:  &config.BreakpointConfig{Enabled: true, P95: time.Second, ErrorRate: 0.1, Sustain: time.Second, Delay: time.Second},
		Scenarios:   []config.ScenarioConfig{{Name: "s", APIs: []string{"a"}, Concurrency: 2}},
		ApdexT:      500 * time.Millisecond,
		Monitor: &config.MonitorConfig{Prometheus: "http://prom", Headers: map[string]string{"Auth": "x"},
			Metrics: []config.MonitorMetric{{Name: "cpu", Query: "up", Unit: "%"}}},
		Chaos:      &config.ChaosConfig{Enabled: true, Latency: time.Millisecond, Jitter: time.Millisecond, ErrorRate: 0.1, DropRate: 0.2, ErrorMessage: "boom"},
		Verify:     &config.VerifyConfig{Type: config.VerifyTypeStatusCode, Expect: int64(200)},
		Thresholds: map[string][]string{"p95": {"<500ms"}},
		Outputs: []config.OutputConfig{{Type: "kafka", Brokers: []string{"b"}, Topic: "o", ClientID: "c", Detail: "all",
			SampleRate: 0.5, MaxBodyBytes: 100, QueueSize: 10, TLS: true, InsecureSkipVerify: true, SASLMechanism: "PLAIN",
			Username: "u", Password: "p", URL: "http://i", Database: "db", Org: "o", Token: "t", FlushInterval: time.Second,
			Headers: map[string]string{"H": "1"}}},
		Notify:  &config.NotifyConfig{Kind: "wecom", URL: "http://n", On: "failure", Timeout: time.Second},
		Storage: config.StorageMode("memory"),
		RunMode: config.RunMode("distributed"),
		Connections: map[string]config.ConnConfig{"db": {Type: "sql", Driver: "mysql", DSN: "dsn", MaxOpenConns: 2, MaxIdleConns: 1,
			ConnMaxLifetime: time.Minute, Addr: "a", Username: "u", Password: "p", DB: 1, TLS: true, Brokers: []string{"b"},
			ClientID: "c", SASLMechanism: "PLAIN"}},
		PreProcessors:  []config.ProcessorConfig{{Name: "pre", Connection: "db", Query: "select 1"}},
		PostProcessors: []config.ProcessorConfig{{Name: "post", Command: "DEL"}},
		Script:         &config.ScriptConfig{Engine: "js", Exec: &config.ExecScriptConfig{Command: []string{"sh"}, Env: map[string]string{"A": "1"}}},
		Token:          &config.TokenConfig{APIs: []string{"login"}, TriggerStatus: []int{401, 403}, MaxRefresh: 3},
		Hook:           &config.HookConfig{Timeout: time.Second, APIs: []config.APIConfig{{Name: "h", URL: "http://h"}}},
		Setup: &config.SetupConfig{Timeout: time.Second, Rounds: 2, ContinueOnError: true,
			APIs: []config.APIConfig{{Name: "s", URL: "http://s"}}},
		Functions: map[string]config.CustomFunctionConfig{
			"dbl":  {Params: []string{"x"}, Template: "{{.x}}{{.x}}", Description: "重复"},
			"sign": {Lang: "exec", Code: "print(1)", Timeout: "2s", Command: []string{"python3", "r.py"}},
		},
		Egress: &model.EgressConfig{Mode: "proxy", Proxies: []string{"http://p:1", "socks5://p:2"}, Strategy: "random",
			SSHJump: &model.EgressSSHJump{Host: "j", Port: 22, User: "u", KeyPath: "/k"}, RequireReceipt: true},
	}
}

// TestSettingsRoundTrip 全局设置 config → proto → config 往返一致
func TestSettingsRoundTrip(t *testing.T) {
	in := fullSettingsConfig()
	back := settingsToConfig(settingsFromConfig(in, parsePresence{httpKeepAlive: true}))
	assert.Equal(t, in, back)

	assert.Nil(t, settingsFromConfig(nil, parsePresence{}))
	assert.Equal(t, &config.Config{}, settingsToConfig(nil))
}

// TestSettingsFunctionsEgressParseRender 自定义函数与出口配置经 Parse→Render 保留
func TestSettingsFunctionsEgressParseRender(t *testing.T) {
	src := `protocol: http
url: http://x
concurrency: 1
requests: 1
functions:
  dbl:
    params: [x]
    template: "{{.x}}{{.x}}"
egress:
  mode: proxy
  proxies: ["http://p:1"]
`
	flow, err := Parse([]byte(src))
	require.NoError(t, err)
	assert.Equal(t, consolepb.EgressMode_EGRESS_MODE_PROXY, flow.GetSettings().GetEgress().GetMode())
	out, err := Render(flow)
	require.NoError(t, err)

	cfg := &config.Config{}
	require.NoError(t, yaml.Unmarshal(out, cfg))
	assert.Equal(t, map[string]config.CustomFunctionConfig{"dbl": {Params: []string{"x"}, Template: "{{.x}}{{.x}}"}}, cfg.Functions)
	assert.Equal(t, &model.EgressConfig{Mode: "proxy", Proxies: []string{"http://p:1"}}, cfg.Egress)
}

// TestSettingsFromConfigFieldMapping 抽查枚举与列表字段的落点
func TestSettingsFromConfigFieldMapping(t *testing.T) {
	s := settingsFromConfig(fullSettingsConfig(), parsePresence{})
	assert.Equal(t, "http", s.GetProtocol())
	assert.Equal(t, "memory", s.GetStorage())
	assert.Equal(t, "distributed", s.GetRunMode())
	assert.Equal(t, []string{"<500ms"}, s.GetThresholds()["p95"].GetValues())
	assert.Equal(t, []int32{401, 403}, s.GetToken().GetTriggerStatus())
	assert.Nil(t, s.GetHttp().Keepalive, "未显式写出的 keepalive 不落 proto")
}

// TestSettingsSubConfigsNil 子配置 nil 往返保持 nil 或零值
func TestSettingsSubConfigsNil(t *testing.T) {
	assert.Nil(t, chaosFromConfig(nil))
	assert.Nil(t, chaosToConfig(nil))
	assert.Nil(t, advancedFromConfig(nil))
	assert.Nil(t, advancedToConfig(nil))
	assert.Nil(t, csvFromConfig(nil))
	assert.Nil(t, csvToConfig(nil))
	assert.Nil(t, notifyFromConfig(nil))
	assert.Nil(t, notifyToConfig(nil))
	assert.Nil(t, tokenFromConfig(nil))
	assert.Nil(t, tokenToConfig(nil))
	assert.Nil(t, resourcesFromConfig(nil))
	assert.Nil(t, resourcesToConfig(nil))
	assert.Nil(t, rendezvousFromConfig(nil))
	assert.Nil(t, abortFromConfig(nil))
	assert.Nil(t, abortToConfig(nil))
	assert.Nil(t, monitorFromConfig(nil))
	assert.Nil(t, breakpointFromConfig(nil))
	assert.Nil(t, breakpointToConfig(nil))
	assert.Nil(t, stagesFromConfig(nil))
	assert.Nil(t, stagesToConfig(nil))
	assert.Nil(t, scenariosFromConfig(nil))
	assert.Nil(t, environmentsFromConfig(nil))
	assert.Nil(t, environmentsToConfig(nil))
	assert.Nil(t, outputsFromConfig(nil))
	assert.Nil(t, outputsToConfig(nil))
	assert.Nil(t, connectionsFromConfig(nil))
	assert.Nil(t, connectionsToConfig(nil))
	assert.Equal(t, config.EnvironmentConfig{}, environmentToConfig(nil))
	assert.Equal(t, config.OutputConfig{}, outputToConfig(nil))
	assert.Equal(t, config.ConnConfig{}, connectionToConfig(nil))
}

// TestMonitorToConfigEmpty 地址与指标都为空视为未配置
func TestMonitorToConfigEmpty(t *testing.T) {
	assert.Nil(t, monitorToConfig(nil))
	assert.Nil(t, monitorToConfig(&consolepb.FlowMonitorConfig{Headers: map[string]string{"A": "1"}}))
	onlyMetric := monitorToConfig(&consolepb.FlowMonitorConfig{Metrics: []*consolepb.FlowMonitorMetric{{Name: "qps", Query: "q"}}})
	require.NotNil(t, onlyMetric)
	assert.Equal(t, []config.MonitorMetric{{Name: "qps", Query: "q"}}, onlyMetric.Metrics)
}

// TestRendezvousToConfigSize 集合人数非正视为未配置
func TestRendezvousToConfigSize(t *testing.T) {
	assert.Nil(t, rendezvousToConfig(nil))
	assert.Nil(t, rendezvousToConfig(&consolepb.FlowRendezvousConfig{Size: 0}))
	assert.Nil(t, rendezvousToConfig(&consolepb.FlowRendezvousConfig{Size: -1}))
	assert.Equal(t, &config.RendezvousConfig{Size: 2}, rendezvousToConfig(&consolepb.FlowRendezvousConfig{Size: 2}))
}

// TestTokenAndConnectionsRoundTrip 令牌刷新与连接池映射往返一致
func TestTokenAndConnectionsRoundTrip(t *testing.T) {
	tok := &config.TokenConfig{APIs: []string{"login"}, TriggerStatus: []int{401}, MaxRefresh: 1}
	assert.Equal(t, tok, tokenToConfig(tokenFromConfig(tok)))

	conns := map[string]config.ConnConfig{"r": {Type: "redis", Addr: "a", DB: 3}}
	assert.Equal(t, conns, connectionsToConfig(connectionsFromConfig(conns)))
}
