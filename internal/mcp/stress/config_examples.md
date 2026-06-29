# go-stress 示例配置

## 示例 1：单接口 + 断言 + 达标线 + 通知

~~~yaml
protocol: http
url: https://api.example.com/api/users?page=1
method: GET
concurrency: 20
requests: 50
timeout: 10s
headers:
  Accept: application/json
verify:
  type: JSON_SUBSET
  expect:
    code: 0
thresholds:
  http_req_duration: ["p(95)<300", "p(99)<800"]
  http_req_failed: ["rate<0.001"]
notify:
  kind: dingtalk
  url: https://oapi.dingtalk.com/robot/send?access_token=xxx
  on: failure
~~~

## 示例 2：登录 → 查列表（依赖链 + 提取器 + 变量）

~~~yaml
protocol: http
concurrency: 10
requests: 20
timeout: 10s
apis:
  - name: login
    url: https://api.example.com/api/login
    method: POST
    headers:
      Content-Type: application/json
    body: |
      {"user":"{{.username}}","pass":"{{.password}}"}
    extractors:
      - name: token
        type: jsonpath
        jsonpath: $.data.access_token
    verify:
      - type: STATUS_CODE
        expect: 200
      - type: JSONPATH
        jsonpath: $.code
        expect: 0
  - name: orders
    url: https://api.example.com/api/orders
    method: GET
    depends_on: [login]
    headers:
      Authorization: "Bearer {{.login.token}}"
    verify:
      - type: STATUS_CODE
        expect: 200
      - type: JSON_SUBSET
        expect:
          code: 0
variables:
  username: demo
  password: "{{env \"DEMO_PASSWORD\"}}"
~~~

## 示例 3：CSV 参数化 + 思考时间 + 定速

~~~yaml
protocol: http
url: https://api.example.com/api/orders
method: POST
concurrency: 8
duration: 2m
headers:
  Content-Type: application/json
body: |
  {"sku":"{{.sku}}","qty":{{randomInt 1 3}},"request_id":"{{randomUUID}}"}
csv_data:
  path: testserver/data/skus.csv
  variables: [sku]
think_time:
  type: uniform
  delay: 300ms
  range: 200ms
advanced:
  target_qps: 100
  ramp_up: 10s
thresholds:
  http_req_duration: ["p(95)<500"]
  http_req_failed: ["rate<0.01"]
~~~

## 示例 4：试跑前的最小检查

1. stress_validate_config 校验字段与格式
2. stress_run 用 concurrency=1、requests=1 跑一遍，确认变量渲染与断言
3. 断言稳定后，再按目标并发 / 时长放大

## 示例 5：gRPC 反射压测 + 混沌注入

先用 stress_grpc_probe 探测 service/method，再按返回的 grpc_block 填进配置：

~~~yaml
protocol: grpc
url: 127.0.0.1:50051
concurrency: 20
duration: 30s
timeout: 5s
body: '{"name":"demo"}'
grpc:
  use_reflection: true
  service: helloworld.Greeter
  method: SayHello
  metadata:
    authorization: "Bearer {{env \"TOKEN\"}}"
chaos:
  enabled: true
  latency: 30ms
  jitter: 10ms
  error_rate: 0.02
thresholds:
  http_req_duration: ["p(95)<300"]
  http_req_failed: ["rate<0.05"]
~~~

## 示例 6：Swagger 导入后跑一轮

1. stress_import_swagger 传 source（文档 URL 或原文），拿到 yaml 与接口摘要
2. stress_validate_config 校验生成的配置
3. stress_run 以 concurrency=1、requests=1 试跑，确认基地址与鉴权头

## 示例 7：动态签名（脚本钩子）

~~~yaml
protocol: http
url: https://api.example.com/api/orders
method: POST
concurrency: 10
duration: 30s
headers:
  Content-Type: application/json
body: '{"sku":"{{randomString 8}}","ts":{{timestamp}}}'
variables:
  app_secret: "{{env \"APP_SECRET\"}}"
script:
  engine: lua
  timeout: 50ms
  request: |
    local ts = tostring(timestamp())
    req.headers["X-Timestamp"] = ts
    req.headers["X-Sign"] = hmacSHA256(vars.app_secret, req.method .. "\n" .. req.url .. "\n" .. req.body .. "\n" .. ts)
  response: |
    vars.last_status = tostring(resp.status)
verify:
  type: STATUS_CODE
  expect: 200
thresholds:
  http_req_duration: ["p(95)<300"]
~~~

换 JS / Go / Python 只改 engine 与脚本体，vars / req / resp 语义完全一致；
各引擎写法用 stress_script_guide 查

## 示例 8：Kafka 阶梯灌压（IN-01 / IN-02）

~~~yaml
protocol: kafka
concurrency: 50
duration: 2m
topic: stream.facts.direct
key: "{{.account_id}}|{{.chat_ref}}"
body: '{"platform":"PLATFORM_WHATSAPP","account_id":"{{.account_id}}","chat_ref":"{{.chat_ref}}"}'
csv_data:
  path: data/contacts.csv
  variables: [account_id, chat_ref]
advanced:
  stages:
    - duration: 30s
      target_qps: 200
      mode: step
    - duration: 30s
      target_qps: 500
      mode: step
    - duration: 30s
      target_qps: 1000
      mode: step
    - duration: 30s
      target_qps: 2000
      mode: step
kafka:
  brokers: [127.0.0.1:9092]
  acks: all
  idempotent: true
  hot_key_ratio: 0.2
  hot_keys: ["hot-1", "hot-2", "hot-3", "hot-4", "hot-5", "hot-6", "hot-7", "hot-8", "hot-9", "hot-10"]
~~~

## 示例 9：Redis 命令压测

~~~yaml
protocol: redis
concurrency: 50
duration: 60s
command: "SET session:{{randomInt 1 100000}} {{randomUUID}} EX 60"
redis:
  addr: 127.0.0.1:6379
  db: 0
  pool_size: 200
  min_idle_conns: 20
  dial_timeout: 2s
  read_timeout: 2s
  write_timeout: 2s
~~~
