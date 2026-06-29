/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\flow_test.go
 * @Description: 积木流程核心行为测试：YAML 双向无损、全控制块编译语义、校验与单节点编译
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"testing"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"google.golang.org/protobuf/proto"
	"gopkg.in/yaml.v3"
)

func parseRawConfig(t *testing.T, data []byte) *config.Config {
	t.Helper()
	cfg := &config.Config{}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		t.Fatalf("解析配置失败: %v", err)
	}
	return cfg
}

// assertConfigEqual 语义比较两份配置：经 yaml 规范化后比较，nil 与空集合等价
func assertConfigEqual(t *testing.T, want, got *config.Config, rendered []byte) {
	t.Helper()
	wantYAML, err := yaml.Marshal(want)
	if err != nil {
		t.Fatalf("序列化期望配置失败: %v", err)
	}
	gotYAML, err := yaml.Marshal(got)
	if err != nil {
		t.Fatalf("序列化实际配置失败: %v", err)
	}
	if string(wantYAML) != string(gotYAML) {
		t.Fatalf("往返后配置不一致\nwant:\n%s\ngot:\n%s\nyaml:\n%s", wantYAML, gotYAML, rendered)
	}
}

func mustParse(t *testing.T, raw string) *consolepb.Flow {
	t.Helper()
	flow, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse 失败: %v", err)
	}
	return flow
}

func mustRender(t *testing.T, flow *consolepb.Flow) []byte {
	t.Helper()
	out, err := Render(flow)
	if err != nil {
		t.Fatalf("Render 失败: %v", err)
	}
	return out
}

const richCaseYAML = `
protocol: http
host: http://127.0.0.1:8080
concurrency: 10
requests: 50
duration: 30s
timeout: 5s
method: POST
headers:
  X-Common: common
body: '{"common":true}'
think_time:
  type: constant
  delay: 100ms
variables:
  username: alice
  retries: 3
  enabled: true
environment: dev
environments:
  dev:
    host: http://dev.local
    headers:
      X-Env: dev
    variables:
      tenant: dev-1
    secrets:
      password: secret.dev.password
http:
  http2: true
  keepalive: false
  follow_redirects: false
  max_conns_per_host: 32
  idle_conn_timeout: 45s
advanced:
  enable_retry: true
  max_retries: 2
  retry_interval: 250ms
  target_qps: 50
  max_concurrency: 40
verify:
  type: status
  expect: 200
thresholds:
  http_req_duration: [p(95)<500, p(99)<1000]
  server{metric=cpu}: [max<4]
abort_on_fail:
  enabled: true
  delay: 15s
  min_requests: 300
breakpoint:
  enabled: true
  p95: 800ms
  error_rate: 0.05
  sustain: 4s
  delay: 12s
apdex_t: 300ms
monitor:
  prometheus: http://prom.local:9090
  headers:
    Authorization: Bearer x
  metrics:
    - name: cpu
      query: sum(rate(process_cpu_seconds_total[30s]))
      unit: cores
outputs:
  - type: kafka
    brokers: [127.0.0.1:9092]
    topic: stress
    sample_rate: 0.5
notify:
  kind: dingtalk
  url: http://notify.local/hook
  on: failure
  timeout: 3s
pre_processors:
  - name: load-user
    type: sql
    connection: main
    query: SELECT id FROM users LIMIT 1
    output_variables: [user_id]
post_processors:
  - name: emit
    type: kafka
    connection: mq
    topic: events
    value: '{"ok":true}'
script:
  engine: lua
  timeout: 2s
  request: "console.log('req')"
token:
  apis: [login]
  trigger_status: [401]
  max_refresh: 2
connections:
  main:
    type: sql
    driver: postgres
    dsn: postgres://user:pass@localhost/db
    max_open_conns: 10
hook:
  timeout: 10s
  apis:
    - name: cleanup
      path: /cleanup
      method: DELETE
      depends_on: []
setup:
  timeout: 10s
  rounds: 2
  continue_on_error: true
  apis:
    - name: seed
      path: /seed
      method: POST
apis:
  - name: login
    path: /login
    method: POST
    repeat: 2
    once: false
    condition: '{{.need_login}}'
    think_time:
      type: uniform
      delay: 50ms
      range: 100ms
    headers:
      X-Api: login
    body: '{"username":"{{.username}}"}'
    verify:
      - type: status
        expect: 200
      - type: jsonpath
        jsonpath: $.data.token
        operator: ne
        expect: ""
    extractors:
      - name: token
        type: jsonpath
        jsonpath: $.data.token
        transforms:
          - function: trim
            args: [" "]
          - template: 'Bearer {{.value}}'
        default: none
  - name: query
    path: /query
    depends_on: [login]
  - name: cleanup-api
    path: /cleanup-api
    depends_on: [login, query]
`

// TestParseRenderRichCaseYAML 覆盖各类配置字段的往返无损
func TestParseRenderRichCaseYAML(t *testing.T) {
	originalCfg := parseRawConfig(t, []byte(richCaseYAML))
	flow := mustParse(t, richCaseYAML)
	if len(flow.GetNodes()) != 3 {
		t.Fatalf("请求节点数 = %d, want 3", len(flow.GetNodes()))
	}
	if len(flow.GetEdges()) != 3 {
		t.Fatalf("依赖边数 = %d, want 3", len(flow.GetEdges()))
	}
	first := flow.GetNodes()[0]
	if first.GetCondition() != "{{.need_login}}" {
		t.Fatalf("节点条件丢失: %q", first.GetCondition())
	}
	if first.GetThinkTime().GetType() != "uniform" || durOf(first.GetThinkTime().GetRange()) != 100*time.Millisecond {
		t.Fatalf("思考时间丢失: %+v", first.GetThinkTime())
	}
	httpCfg := flow.GetSettings().GetHttp()
	if httpCfg == nil || httpCfg.Keepalive == nil || *httpCfg.Keepalive || httpCfg.FollowRedirects == nil || *httpCfg.FollowRedirects {
		t.Fatalf("http 显式 false 未保留: %+v", httpCfg)
	}

	rendered := mustRender(t, flow)
	renderedCfg := parseRawConfig(t, rendered)
	assertConfigEqual(t, originalCfg, renderedCfg, rendered)
	flow2, err := Parse(rendered)
	if err != nil {
		t.Fatalf("二次 Parse 失败: %v", err)
	}
	if !proto.Equal(flow, flow2) {
		t.Fatalf("富配置往返后 Flow 不一致")
	}
}
