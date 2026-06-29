/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\parse_render_test.go
 * @Description: 测试 parse_render.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"google.golang.org/protobuf/proto"
)

// TestParseRenderExistingCaseYAML 现有用例 YAML → Flow → YAML 无损往返
func TestParseRenderExistingCaseYAML(t *testing.T) {
	files, err := filepath.Glob("../../testutil/testserver/examples/*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("未找到示例用例: %v", err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("读取用例失败: %v", err)
			}
			originalCfg := parseRawConfig(t, data)
			flow, err := Parse(data)
			if err != nil {
				t.Fatalf("Parse 失败: %v", err)
			}
			if len(flow.GetNodes()) == 0 {
				t.Fatalf("现有用例应至少还原出一个请求节点")
			}
			for _, node := range flow.GetNodes() {
				if !isRequestType(node.GetType()) {
					t.Fatalf("现有用例不应出现非请求节点: %v", node.GetType())
				}
			}
			rendered := mustRender(t, flow)
			if strings.Contains(string(rendered), "\nflow:") {
				t.Fatalf("现有用例渲染不应多出 flow 扩展段:\n%s", rendered)
			}
			renderedCfg := parseRawConfig(t, rendered)
			assertConfigEqual(t, originalCfg, renderedCfg, rendered)
			flow2, err := Parse(rendered)
			if err != nil {
				t.Fatalf("二次 Parse 失败: %v", err)
			}
			if !proto.Equal(flow, flow2) {
				t.Fatalf("往返后 Flow 不一致\nflow1=%v\nflow2=%v", flow, flow2)
			}
			renderedAgain := mustRender(t, flow2)
			if string(rendered) != string(renderedAgain) {
				t.Fatalf("渲染结果不幂等\nfirst:\n%s\nsecond:\n%s", rendered, renderedAgain)
			}
		})
	}
}

// TestParseRenderControlBlocksYAML 控制块 YAML 往返：渲染幂等且节点不丢失
func TestParseRenderControlBlocksYAML(t *testing.T) {
	raw := `
protocol: http
host: http://example.com
concurrency: 1
requests: 10
apis:
  - name: login
    path: /login
  - name: query
    path: /query
    depends_on: [login]
flow:
  nodes:
    - id: loop1
      type: LOOP
      name: 循环3次
      depends_on: [login]
      loop:
        times: 3
    - id: wait1
      type: WAIT
      depends_on: [loop1]
      wait:
        duration: 250ms
    - id: branch1
      type: BRANCH
      depends_on: [wait1]
      branch:
        condition: '{{.flag}}'
    - id: extract1
      type: EXTRACT
      depends_on: [query]
      extract:
        name: token
        type: jsonpath
        jsonpath: $.token
    - id: assert1
      type: ASSERT
      depends_on: [extract1]
      assert:
        rules:
          - type: status
            expect: 200
    - id: set1
      type: SET_VARIABLE
      depends_on: [assert1]
      set_variable:
        tenant: dev
  edges:
    - from: login
      to: loop1
    - from: loop1
      to: wait1
    - from: wait1
      to: branch1
    - from: branch1
      to: query
    - from: query
      to: extract1
    - from: extract1
      to: assert1
    - from: assert1
      to: set1
`
	flow := mustParse(t, raw)
	if len(flow.GetNodes()) != 8 {
		t.Fatalf("节点数 = %d, want 8", len(flow.GetNodes()))
	}
	if issues := Validate(flow); len(issues) != 0 {
		t.Fatalf("流程应通过校验: %v", issuesError(issues))
	}
	firstRender := mustRender(t, flow)
	flow2, err := Parse(firstRender)
	if err != nil {
		t.Fatalf("二次 Parse 失败: %v\n%s", err, firstRender)
	}
	secondRender := mustRender(t, flow2)
	if string(firstRender) != string(secondRender) {
		t.Fatalf("控制块渲染不幂等\nfirst:\n%s\nsecond:\n%s", firstRender, secondRender)
	}
	// 控制块与条件边都应在往返后保留
	foundLoop, foundBranch := false, false
	for _, node := range flow2.GetNodes() {
		switch node.GetType() {
		case consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP:
			foundLoop = node.GetLoop().GetTimes() == 3
		case consolepb.FlowNodeType_FLOW_NODE_TYPE_BRANCH:
			foundBranch = node.GetBranch().GetCondition() == "{{.flag}}"
		}
	}
	if !foundLoop || !foundBranch {
		t.Fatalf("控制块往返丢失 loop=%v branch=%v\n%s", foundLoop, foundBranch, firstRender)
	}
}

// TestMigrateLegacyAddsFlowSection 旧用例迁移：补出 flow 段且解析语义不变、迁移幂等
func TestMigrateLegacyAddsFlowSection(t *testing.T) {
	legacy := []byte(`protocol: http
host: http://example.com
concurrency: 2
requests: 5
apis:
  - name: login
    path: /login
  - name: query
    path: /query
    depends_on: [login]
`)
	before, err := Parse(legacy)
	if err != nil {
		t.Fatalf("Parse 失败: %v", err)
	}
	migrated, changed, err := MigrateLegacy(legacy)
	if err != nil || !changed {
		t.Fatalf("旧用例应被迁移: changed=%v err=%v", changed, err)
	}
	if !strings.Contains(string(migrated), "\nflow:") || !strings.Contains(string(migrated), "layout: apis") {
		t.Fatalf("迁移结果缺少 flow 段:\n%s", migrated)
	}
	after, err := Parse(migrated)
	if err != nil {
		t.Fatalf("迁移结果解析失败: %v", err)
	}
	if !proto.Equal(before, after) {
		t.Fatalf("迁移前后流程 IR 不一致\nbefore=%v\nafter=%v\n%s", before, after, migrated)
	}
	if _, changed, err := MigrateLegacy(migrated); err != nil || changed {
		t.Fatalf("已迁移用例不应重复迁移: changed=%v err=%v", changed, err)
	}
}

// TestMessagingProtocolNodes Kafka / Redis / MQTT 用例还原成对应协议积木并可无损往返与编译
func TestMessagingProtocolNodes(t *testing.T) {
	cases := []struct {
		name     string
		content  string
		wantType consolepb.FlowNodeType
		check    func(t *testing.T, flow *consolepb.Flow, cfg *config.Config)
	}{
		{
			name: "kafka_single",
			content: `protocol: kafka
concurrency: 2
duration: 5s
topic: stream.facts.direct
key: "a-{{randomInt 1 10}}"
body: '{"x":1}'
kafka:
  brokers: ["127.0.0.1:9092"]
  acks: all
  idempotent: true
`,
			wantType: consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST,
			check: func(t *testing.T, flow *consolepb.Flow, cfg *config.Config) {
				if cfg.Protocol != config.ProtocolKafka {
					t.Fatalf("协议应为 kafka，实际 %s", cfg.Protocol)
				}
				if cfg.Kafka == nil || len(cfg.Kafka.Brokers) != 1 || cfg.Kafka.Brokers[0] != "127.0.0.1:9092" {
					t.Fatalf("Kafka 连接配置丢失: %+v", cfg.Kafka)
				}
				if cfg.Topic != "stream.facts.direct" {
					t.Fatalf("顶层 topic 丢失: %q", cfg.Topic)
				}
				if len(cfg.APIs) != 1 || cfg.APIs[0].Topic != "stream.facts.direct" || cfg.APIs[0].Key == "" {
					t.Fatalf("Kafka 请求节点字段丢失: %+v", cfg.APIs)
				}
			},
		},
		{
			name: "kafka_apis",
			content: `protocol: kafka
concurrency: 2
duration: 5s
kafka:
  brokers: ["127.0.0.1:9092"]
apis:
  - name: direct_message
    topic: stream.facts.direct
    key: "a"
    body: '{"x":1}'
`,
			wantType: consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST,
			check: func(t *testing.T, flow *consolepb.Flow, cfg *config.Config) {
				if len(cfg.APIs) != 1 || cfg.APIs[0].Topic != "stream.facts.direct" || cfg.APIs[0].Key != "a" {
					t.Fatalf("Kafka API 字段丢失: %+v", cfg.APIs)
				}
			},
		},
		{
			name: "redis_single",
			content: `protocol: redis
concurrency: 2
duration: 5s
command: "SET k v EX 60"
args: ["extra"]
redis:
  addr: 127.0.0.1:6379
  pool_size: 200
`,
			wantType: consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND,
			check: func(t *testing.T, flow *consolepb.Flow, cfg *config.Config) {
				if cfg.Protocol != config.ProtocolRedis {
					t.Fatalf("协议应为 redis，实际 %s", cfg.Protocol)
				}
				if cfg.Redis == nil || cfg.Redis.Addr != "127.0.0.1:6379" || cfg.Redis.PoolSize != 200 {
					t.Fatalf("Redis 连接配置丢失: %+v", cfg.Redis)
				}
				if len(cfg.APIs) != 1 || cfg.APIs[0].Command != "SET k v EX 60" || len(cfg.APIs[0].Args) != 1 {
					t.Fatalf("Redis 命令字段丢失: %+v", cfg.APIs)
				}
			},
		},
		{
			name: "redis_apis",
			content: `protocol: redis
concurrency: 2
requests: 1
redis:
  addr: 127.0.0.1:6379
apis:
  - name: set_key
    command: SET k v
    args: ["x"]
`,
			wantType: consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND,
			check: func(t *testing.T, flow *consolepb.Flow, cfg *config.Config) {
				if len(cfg.APIs) != 1 || cfg.APIs[0].Command != "SET k v" || len(cfg.APIs[0].Args) != 1 {
					t.Fatalf("Redis API 字段丢失: %+v", cfg.APIs)
				}
			},
		},
		{
			name: "mqtt_single",
			content: `protocol: mqtt
concurrency: 2
duration: 5s
topic: "devices/{{randomInt 1 10}}/telemetry"
body: '{"temp":21.5}'
mqtt:
  broker: tcp://127.0.0.1:1883
  username: device
  qos: 1
  keep_alive: 20s
  allowed_topics: ["devices/1/telemetry"]
`,
			wantType: consolepb.FlowNodeType_FLOW_NODE_TYPE_MQTT_PUBLISH,
			check: func(t *testing.T, flow *consolepb.Flow, cfg *config.Config) {
				if cfg.Protocol != config.ProtocolMQTT {
					t.Fatalf("协议应为 mqtt，实际 %s", cfg.Protocol)
				}
				m := cfg.MQTT
				if m == nil || m.Broker != "tcp://127.0.0.1:1883" || m.QoS != 1 || m.KeepAlive != 20*time.Second || len(m.AllowedTopics) != 1 {
					t.Fatalf("MQTT 连接配置丢失: %+v", m)
				}
				if len(cfg.APIs) != 1 || cfg.APIs[0].Topic != "devices/{{randomInt 1 10}}/telemetry" || cfg.APIs[0].Body == "" {
					t.Fatalf("MQTT 发布节点字段丢失: %+v", cfg.APIs)
				}
			},
		},
		{
			name: "mqtt_apis",
			content: `protocol: mqtt
concurrency: 2
requests: 1
mqtt:
  broker: ssl://broker.example:8883
  qos: 2
  retain: true
apis:
  - name: telemetry
    topic: devices/telemetry
    body: '{"t":1}'
  - name: event
    topic: devices/event
    body: '{"e":1}'
`,
			wantType: consolepb.FlowNodeType_FLOW_NODE_TYPE_MQTT_PUBLISH,
			check: func(t *testing.T, flow *consolepb.Flow, cfg *config.Config) {
				if len(cfg.APIs) != 2 || cfg.APIs[1].Topic != "devices/event" {
					t.Fatalf("MQTT API 字段丢失: %+v", cfg.APIs)
				}
				if cfg.MQTT == nil || cfg.MQTT.QoS != 2 || !cfg.MQTT.Retain {
					t.Fatalf("MQTT QoS/retain 丢失: %+v", cfg.MQTT)
				}
			},
		},
		{
			name: "socket_apis",
			content: `protocol: socket
concurrency: 2
duration: 5s
url: tcp://127.0.0.1:9000
socket:
  encoding: hex
  length_prefix: 2
  short_connection: true
  connect_timeout: 3s
  max_response_size: 4096
apis:
  - name: login
    body: "01 02"
  - name: heartbeat
    url: tls://127.0.0.1:9001
    body: "ff"
`,
			wantType: consolepb.FlowNodeType_FLOW_NODE_TYPE_SOCKET_REQUEST,
			check: func(t *testing.T, flow *consolepb.Flow, cfg *config.Config) {
				if cfg.Protocol != config.ProtocolSocket {
					t.Fatalf("协议应为 socket，实际 %s", cfg.Protocol)
				}
				s := cfg.Socket
				if s == nil || s.Encoding != "hex" || s.LengthPrefix != 2 || !s.ShortConnection || s.ConnectTimeout != 3*time.Second || s.MaxResponseSize != 4096 {
					t.Fatalf("Socket 配置丢失: %+v", s)
				}
				if len(cfg.APIs) != 2 || cfg.APIs[0].Body != "01 02" || cfg.APIs[1].URL != "tls://127.0.0.1:9001" {
					t.Fatalf("Socket 请求节点字段丢失: %+v", cfg.APIs)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			originalCfg := parseRawConfig(t, []byte(tc.content))
			flow, err := Parse([]byte(tc.content))
			if err != nil {
				t.Fatalf("Parse 失败: %v", err)
			}
			if len(flow.GetNodes()) == 0 {
				t.Fatalf("没有解析出请求节点")
			}
			for _, node := range flow.GetNodes() {
				if node.GetType() != tc.wantType {
					t.Fatalf("节点类型不符: %+v", flow.GetNodes())
				}
			}
			rendered := mustRender(t, flow)
			assertConfigEqual(t, originalCfg, parseRawConfig(t, rendered), rendered)
			flow2, err := Parse(rendered)
			if err != nil {
				t.Fatalf("二次 Parse 失败: %v", err)
			}
			if !proto.Equal(flow, flow2) {
				t.Fatalf("往返后 Flow 不一致\nflow1=%v\nflow2=%v", flow, flow2)
			}
			cfg, err := Compile(flow)
			if err != nil {
				t.Fatalf("Compile 失败: %v", err)
			}
			tc.check(t, flow, cfg)
		})
	}
}

// TestMigrateLegacyKafkaRedis Kafka/Redis 用例迁移后语义不变且幂等
func TestMigrateLegacyKafkaRedis(t *testing.T) {
	content := `protocol: kafka
concurrency: 2
duration: 5s
topic: stream.facts.direct
key: "a"
body: '{"x":1}'
kafka:
  brokers: ["127.0.0.1:9092"]
`
	before, err := Parse([]byte(content))
	if err != nil {
		t.Fatalf("Parse 失败: %v", err)
	}
	migrated, changed, err := MigrateLegacy([]byte(content))
	if err != nil || !changed {
		t.Fatalf("Kafka 用例应被迁移: changed=%v err=%v", changed, err)
	}
	after, err := Parse(migrated)
	if err != nil {
		t.Fatalf("迁移结果解析失败: %v", err)
	}
	if !proto.Equal(before, after) {
		t.Fatalf("迁移前后流程 IR 不一致\nbefore=%v\nafter=%v\n%s", before, after, migrated)
	}
	if _, changed, err := MigrateLegacy(migrated); err != nil || changed {
		t.Fatalf("已迁移用例不应重复迁移: changed=%v err=%v", changed, err)
	}
}
