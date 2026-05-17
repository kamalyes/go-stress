# 配置文件详解

支持 YAML 和 JSON 格式配置文件

## 🚀 三分钟写出一份能用的配置

把下面这份存成 `smoke.yaml`，只改 `url` 就能跑：

```yaml
protocol: http
url: https://httpbin.org/get
concurrency: 20
duration: 30s

thresholds:
  http_req_duration: ["p(95)<500"]
  http_req_failed: ["rate<0.01"]
```

```bash
go-stress plan -config smoke.yaml      # 先预检，不发压
go-stress -config smoke.yaml -no-wait
```

**实际校验只强制目标**：`url`，或多接口的 `host` + `apis[].path``concurrency` / `requests` 不写时取默认值 `1`；`requests` 与 `duration` 二选一，同时给出时以 `duration` 为准其余字段全部可省略

建议顺序：最小配置跑通 → 加 `thresholds` 固化达标线 → 再加 CSV、依赖链、阶段负载一次加太多，出问题时很难判断是哪一项导致的

## 结果投递（Kafka）

海量压测的明细不适合只留在本机：把窗口与明细投到 Kafka，下游落 ClickHouse 后可查任意请求

```yaml
outputs:
  - type: kafka
    brokers: ["kafka-1:9092", "kafka-2:9092"]
    topic: go-stress-events
    client_id: go-stress
    detail: failed        # none | failed | sample | all
    sample_rate: 0.01     # detail=sample 时生效
    max_body_bytes: 2048  # 请求/响应体截断长度
    queue_size: 16384     # 在途消息上限，满了丢弃并计数
```

| 字段 | 默认 | 说明 |
|:-----|:-----|:-----|
| `type` | 必填 | 目前支持 `kafka` |
| `brokers` | 必填 | broker 列表 |
| `topic` | 必填 | 目标 Topic |
| `detail` | `failed` | 明细策略：`none` 只投窗口；`failed` 投失败+跳过；`sample` 按比例；`all` 全量 |
| `sample_rate` | 0 | `detail=sample` 时的比例，0-1 |
| `max_body_bytes` | 4096 | 明细里请求/响应体的截断长度 |
| `queue_size` | 16384 | 在途消息上限，满了直接丢弃，不阻塞发压 |
| `tls` / `insecure_skip_verify` | false | TLS 连接 |
| `sasl_mechanism` / `username` / `password` | - | 目前支持 `plain` |

命令行简写（可多次指定）：

```bash
go-stress -config bench.yaml -no-wait \
  -out 'kafka://user:pass@broker:9092/topic?detail=failed'
```

分钟级窗口用于画曲线，失败明细用于定位；两者都写入同一个 Topic，靠消息里的 `type` 区分完整 schema、ClickHouse 建表与查询示例见 [压测最佳实践](playbook.md#8-大规模结果本地打爆后怎么看)

## 结束通知

压测结束后向钉钉 / 企业微信机器人推一条结果摘要：

```yaml
notify:
  kind: dingtalk        # dingtalk（默认）| wecom
  url: "https://oapi.dingtalk.com/robot/send?access_token=xxx"
  on: failure           # always（默认，每轮都发）| failure（仅未达标/失败时发）
  timeout: 5s           # 留空取内置默认值
```

`notify` 只推一条摘要，与 `outputs` 的可追溯数据流互补；MCP 的 `stress_run` 试跑会忽略该配置

## 基础配置

```yaml
# 协议和并发
protocol: http          # http, grpc, websocket, kafka, redis
concurrency: 100        # 并发数
requests: 10000         # 每个并发的请求数
duration: 5m            # 持续时间（与requests二选一，优先使用duration）
timeout: 10s            # 单个请求超时

# 目标配置
url: https://api.example.com/users
method: POST
headers:
  Content-Type: application/json
  Authorization: Bearer {{env "API_TOKEN"}}
body: |
  {
    "username": "user_{{randomString 8}}",
    "timestamp": {{unix}}
  }
```

## 配置继承（extends）

同一个服务的多份用例往往只有并发、请求数不同，把公共部分抽成基线文件：

```yaml
# configs/_base.yaml
protocol: http
host: https://api.example.com
timeout: 10s
headers:
  Authorization: "Bearer {{.login.access_token}}"
script:
  engine: go
  file: ../scripts/sign.go
```

```yaml
# configs/hot.yaml
extends: ../_base.yaml   # 也可以写成列表，依次合并，靠后的优先
concurrency: 200
duration: 60s
```

合并规则：

- 标量由子配置直接覆盖；`apis` / `variables` / `connections` 等集合按名字合并，只写想改的字段即可
- 基线路径相对**当前文件所在目录**解析，多级继承逐层生效
- 脚本 `file` 在合并前就按各自文件所在目录读成源码，基线在深层目录、用例在子目录时也不会解析错；`file` 原值保留，报告与预览里仍能看出来源
- 循环引用、基线不存在、`extends` 与自身同名、基线里的未知字段都会在启动时报错，不会静默忽略（注意：配置了 `extends` 时顶层 `host` 等字段不再驱动地址，而是由合并后的结果决定）

## 环境层（environments）

同一份用例要在测试 / 预发 / 生产之间切换时，不必复制三份配置：把差异收敛到环境层，用例里只写选中的环境名

```yaml
environment: staging          # 默认环境；命令行 -env 优先
environments:
  staging:
    host: https://staging.api.example.com
    headers:
      X-Tenant: acme
    variables:
      region: cn-east-1
    secrets:
      api_key: ${STAGING_API_KEY}   # 加载时从进程环境展开，不写进用例库
  prod:
    host: https://api.example.com
    headers:
      X-Tenant: acme
```

- 覆盖方向：环境优先，环境没写的键保持配置级取值；`host` 会自动去掉结尾斜杠，避免拼出 `//v1`
- 四个维度都是通用概念：目标地址、公共请求头、普通变量、凭证；具体变量名由用例自己定义，框架不假定任何业务字段
- `secrets` 的值支持 `${ENV_VAR}`，加载时展开；引用了未定义变量直接报错，而不是带着空凭证发请求
- 环境在合并 `apis` 之前生效，API 的 URL 会按选中环境的 host 拼装
- 环境名写错时启动即报错，并列出所有可用环境名

## 压测时长

```yaml
duration: 5m               # 持续时长，给出后优先于 requests
```

给出 `duration` 后 `requests` 会被置零，由时长决定何时停止 — 两者并存时以时长为准，这与字段语义一致

## 达标线（SLO 门禁）

```yaml
thresholds:
  http_req_duration: ["p(95)<300", "p(99)<800"]
  http_req_failed: ["rate<0.001"]
  qps: ["rate>500"]
```

| 指标 | 可用子指标 | 单位 |
|:-----|:-----------|:-----|
| `http_req_duration` | `p(50)` / `p(90)` / `p(95)` / `p(99)` / `avg` / `min` / `max` | 毫秒 |
| `http_req_failed` | `rate` | 比值 0-1 |
| `http_req_success` / `checks` | `rate` | 比值 0-1 |
| `http_reqs` | `count` / `rate` | 个 / 每秒 |
| `qps` | `rate` | 每秒 |

全部表达式通过才算通过；有任一条未通过时进程以退出码 `99` 结束（与 k6 约定一致），并在报告目录额外生成 `junit.xml`，CI 可直接读取标红

```bash
go-stress -config test.yaml -no-wait
echo $?   # 0 通过；99 未达标；1 执行失败
```

## 分阶段负载（爬坡）

```yaml
advanced:
  stages:
    - { duration: 2m, target_qps: 100 }   # 从 0 线性爬到 100
    - { duration: 5m, target_qps: 1000 }  # 继续爬到 1000
    - { duration: 1m, target_qps: 0 }     # 回落
```

阶段内按累计时间线性插值出当前目标速率，阶段结束即进入下一段；总时长取各阶段之和，给出 `-duration` 时以命令行时长截断

`stages` 与 `target_qps` 同时存在时以阶段为准 — 固定速率回答不了「从哪个速率开始劣化」，阶段模式才能看出拐点

每档可用 `mode` 选择曲线：`linear`（默认，线性爬坡）或 `step`（整段保持目标速率，到点直接切下一档）：

```yaml
advanced:
  stages:
    - { duration: 30s, target_qps: 200, mode: step }
    - { duration: 30s, target_qps: 500, mode: step }
    - { duration: 30s, target_qps: 1000, mode: step }
    - { duration: 30s, target_qps: 2000, mode: step }
```

> `run_mode` 是运行时写入的内部字段（用于报告展示 standalone / master / slave），不需要手工配置

## 存储模式

```yaml
storage: sqlite              # memory（默认）| sqlite | badger
```

显式给出 `-storage` 时覆盖此项；各模式的取舍见 [存储适配器](../architecture/storage.md)

> `sqlite` 依赖 cgo：`CGO_ENABLED=0` 静态构建（容器化默认姿势）下为桩实现，选择 `sqlite` 会在启动时明确报错——改用 `badger`（纯 Go），或以 CGO 构建换取 SQLite 可用

### 内存明细的保留上限

`memory` 模式默认保留最近 **100000 条**明细，超限时丢弃最旧的一半，并在日志里提示一次；聚合指标（QPS、成功率、延迟分位）来自独立计数器，不受裁剪影响明细里的请求/响应体默认截断到 **256KB**（`Size` 仍记录真实体积）两个上限都可用环境变量调整：

```bash
GO_STRESS_MAX_DETAILS=200000    # 明细条数上限，0 表示不限制
GO_STRESS_MAX_DETAIL_BODY=65536 # 单条明细 body 上限（字节），0 表示不截断
```

> 长时间高并发压测建议按机器内存调小这两个值，或改用 `badger` / `sqlite` + Kafka 明细投递

## HTTP 配置

```yaml
http:
  http2: true                # 启用 HTTP/2 协商
  keepalive: true            # 使用长连接，默认 true
  follow_redirects: true     # 跟随重定向，默认 true
  max_conns_per_host: 100    # 每个 host 的最大连接数，默认 100
  max_idle_conns: 100        # 每个 host 保留的空闲连接数，留空取 max_conns_per_host
  idle_conn_timeout: 60s     # 空闲连接存活时间，留空取 60s
```

| 字段 | 类型 | 默认 | 说明 |
|:-----|:-----|:-----|:-----|
| `http2` | bool | `false` | 启用 HTTP/2 协商 |
| `keepalive` | bool | `true` | 关闭后每个请求各用一条新连接，用于测量建连开销 |
| `follow_redirects` | bool | `true` | 关闭后原样返回 3xx，便于测量这一跳本身 |
| `max_conns_per_host` | int | `100` | 每个 host 的连接上限 |
| `max_idle_conns` | int | 同 `max_conns_per_host` | 空闲连接池大小 |
| `idle_conn_timeout` | duration | `60s` | 空闲连接存活时间 |

`max_idle_conns` 必须与并发上限同量级：标准库默认每 host 只留 2 条空闲连接，压测时连接刚归还就被关掉，长连接等于白设 — 故留空时自动跟随 `max_conns_per_host`

单请求超时由顶层 `timeout` 控制，不在此处

## gRPC 配置

```yaml
grpc:
  use_reflection: true       # 使用 gRPC 反射
  service: pb.UserService    # 服务名
  method: GetUser            # 方法名
  proto_file: user.proto     # proto 文件路径（不使用反射时）
  codec: json                # json（默认）| binary（base64 的 protobuf 线格式）
  stream:                    # 方法本身是流式时才生效
    messages: 10             # 客户端流：发送条数；服务端流：最多保留的响应条数
    interval: 100ms          # 相邻消息间隔
  metadata:
    key: value

  # TLS（可选）
  tls:
    enabled: true                 # 启用 TLS，默认 false
    insecure_skip_verify: false   # 跳过证书校验，仅用于自签环境
    ca_file: ca.pem               # CA 证书，校验服务端时使用
    cert_file: client.pem         # 客户端证书，双向认证时使用
    key_file: client.key          # 客户端私钥，与 cert_file 配对
```

| 字段 | 类型 | 默认 | 说明 |
|:-----|:-----|:-----|:-----|
| `use_reflection` | bool | `false` | 通过服务端反射获取方法定义 |
| `service` | string | - | 服务名，如 `pb.UserService`；写短名 `UserService` 也可 |
| `method` | string | - | 方法名 |
| `proto_file` | string | - | proto 文件路径，不使用反射时需要；同目录 `import` 可直接解析 |
| `codec` | string | `json` | `json` 用 protojson 收发；`binary` 请求体是 base64 的 protobuf 线格式，响应也回写成 base64 |
| `stream.messages` | int | `1` | 流式消息条数：客户端流为发送条数，服务端流为最多保留的响应条数 |
| `stream.interval` | duration | `0` | 相邻消息的发送间隔 |
| `metadata` | map | - | 随请求发送的 gRPC metadata |
| `tls.enabled` | bool | `false` | 启用 TLS |
| `tls.insecure_skip_verify` | bool | `false` | 跳过证书校验 |
| `tls.ca_file` | string | - | CA 证书路径，给出后用它校验服务端 |
| `tls.cert_file` | string | - | 客户端证书路径 |
| `tls.key_file` | string | - | 客户端私钥路径 |

`cert_file` 与 `key_file` 需同时给出才会加载客户端证书

消息类型在运行时动态解析：开反射时从服务端取，未开反射时用 `proto_file` 在本地编译，两条路径都产出同样的描述符，因此**不需要 protoc 生成代码**。一元方法与流式方法共用同一套编解码：

- **流式方向自动识别**：方法在 proto 里是 `stream` 入参/出参时自动走流式，配置里不必声明方向
- **响应结构**：流式响应统一回写成 JSON 数组（元素按到达顺序），空流返回 `[]`；响应头里带 `x-grpc-messages` 表示保留的消息条数
- **请求体的三种写法**：单个 JSON 对象（按 `messages` 重复发送）、JSON 数组（逐元素发送，条数受 `messages` 上限约束）、`codec: binary` 时的一整段 base64（重复发送）
- **收发并行**：双向流先起接收协程再发送，避免服务端「边收边回」时双方互相等待

```yaml
# 双向流：每次发 5 帧，帧间隔 50ms
protocol: grpc
url: 127.0.0.1:50051
grpc:
  use_reflection: true
  service: chat.ChatService
  method: Chat
  stream:
    messages: 5
    interval: 50ms
body: '{"text":"ping"}'
```

## WebSocket 配置

```yaml
websocket:
  ping_interval: 30s         # ping 间隔
  ping_timeout: 10s          # ping 超时
```

WebSocket 的握手超时与读写截止时间取自顶层 `timeout`

## Kafka 配置（生产者灌压）

`protocol: kafka` 时每条请求是一条 Kafka 消息：`body` 是消息值、`key` 是分区键（支持变量与函数）、`headers` 转成记录头，目标由 `topic` 指定（顶层或 `apis[].topic`）

```yaml
protocol: kafka
concurrency: 100
duration: 60s
timeout: 10s
topic: stream.facts.direct
key: "{{.account_id}}|{{.chat_ref}}"
body: '{"id":"{{randomUUID}}","text":"hello"}'
headers:
  X-Trace: "{{randomUUID}}"

kafka:
  brokers: [127.0.0.1:9092]
  client_id: go-stress
  codec: raw                  # raw（默认，原样字节）/ protobuf（JSON 请求体转 protobuf 二进制）
  proto_file: proto/demo.proto # codec=protobuf 时必填
  message_type: demo.Event     # codec=protobuf 时必填，支持全名或短名
  compression: none           # none（默认）/ gzip / snappy / lz4 / zstd
  acks: all                   # all（默认）/ leader / none
  idempotent: true            # 默认开启；acks 非 all 时必须显式关闭
  linger: 0s                  # 攒批等待
  batch_bytes: 0              # 单批字节上限，0 取客户端默认值
  max_buffered_records: 0     # 在途未确认消息上限，0 取客户端默认值
  partitioner: hash           # hash（默认）/ round_robin / least_bytes
  hot_key_ratio: 0.2          # 热点倾斜比例（0-1），按周期精确命中热点键
  hot_keys: ["hot-1", "hot-2", "hot-3", "hot-4", "hot-5", "hot-6", "hot-7", "hot-8", "hot-9", "hot-10"]
  allowed_topics: [stream.facts.direct]  # 非空时只允许发往这些 topic
  dry_run: false              # 只编码校验不真正连接与发送
  sasl_mechanism: plain       # 可选 plain / scram-sha-256 / scram-sha-512
  username: ""
  password: ""
  tls:
    enabled: false
    ca_file: ""
    cert_file: ""
    key_file: ""
    insecure_skip_verify: false
```

| 字段 | 类型 | 默认 | 说明 |
|:-----|:-----|:-----|:-----|
| `brokers` | []string | 必填 | broker 列表 |
| `client_id` | string | `go-stress` | 客户端标识 |
| `codec` | string | `raw` | `raw` / `json`（raw 别名）/ `protobuf` |
| `proto_file` / `message_type` | string | - | `codec=protobuf` 时的 proto 定义与消息名 |
| `compression` | string | `none` | 压缩算法 |
| `acks` | string | `all` | 写入确认级别 |
| `idempotent` | bool | `true` | 幂等生产者，`acks` 非 `all` 时必须关闭 |
| `linger` / `batch_bytes` / `max_buffered_records` | duration / int / int | 客户端默认 | 攒批与缓冲参数 |
| `partitioner` | string | `hash` | `hash` 按 key 哈希（同 key 稳定落同一分区）、`round_robin`、`least_bytes` |
| `hot_key_ratio` | float | `0` | 热点倾斜比例（0-1），配置 `hot_keys` 时生效 |
| `hot_keys` | []string | - | 热点分区键集合，按轮转均匀命中 |
| `allowed_topics` | []string | 空 | 非空时只允许发往白名单内 topic |
| `dry_run` | bool | `false` | 只编码校验不真正发送 |
| `sasl_mechanism` | string | - | `plain` / `scram-sha-256` / `scram-sha-512` |
| `tls` | object | - | 复用 `TLSConfig`：`enabled` / `ca_file` / `cert_file` / `key_file` / `insecure_skip_verify` |

- Kafka 没有 HTTP 状态码：默认的 `STATUS_CODE=200` 断言在加载时自动清掉
- 成功响应的 `Headers` 带 `X-Kafka-Topic` / `X-Kafka-Partition` / `X-Kafka-Offset`，可用于提取器与断言
- 所有 Worker 共享同一个生产者连接，按配置实例引用计数释放

## Redis 配置（命令压测）

`protocol: redis` 时每条请求执行一条 Redis 命令：`command` 是整行命令（支持引号包裹），`args` 是逐项渲染的追加参数（保留参数内空格），目标由 `redis.addr` 指定

```yaml
protocol: redis
concurrency: 50
duration: 60s
timeout: 5s
command: "SET session:{{randomInt 1 100000}} {{randomUUID}} EX 60"
args: []

redis:
  addr: 127.0.0.1:6379
  username: ""
  password: "${REDIS_PASSWORD}"
  db: 0
  client_name: go-stress
  pool_size: 200
  min_idle_conns: 20
  dial_timeout: 2s
  read_timeout: 2s
  write_timeout: 2s
  max_retries: 0
  dry_run: false
  tls:
    enabled: false
    ca_file: ""
    cert_file: ""
    key_file: ""
    insecure_skip_verify: false
```

| 字段 | 类型 | 默认 | 说明 |
|:-----|:-----|:-----|:-----|
| `addr` | string | 必填 | host:port，支持 `${ENV}` |
| `username` / `password` | string | - | ACL 凭据，支持 `${ENV}` |
| `db` | int | `0` | 库序号 |
| `client_name` | string | - | 客户端名称 |
| `pool_size` | int | 客户端默认 | 连接池上限 |
| `min_idle_conns` | int | 客户端默认 | 最小空闲连接 |
| `dial_timeout` / `read_timeout` / `write_timeout` | duration | 客户端默认 | 连接与读写超时 |
| `max_retries` | int | 客户端默认 | 失败重试次数 |
| `dry_run` | bool | `false` | 只解析命令与禁用命令校验，不真正连接执行 |
| `tls` | object | - | 复用 `TLSConfig` |

- 多接口模式可在 `apis[].command` / `apis[].args` 覆盖，配合 `weight` 混合读/写/计数
- Redis 没有 HTTP 状态码：默认的 `STATUS_CODE=200` 断言在加载时自动清掉
- 成功响应的 `Headers` 带 `X-Redis-Command` / `X-Redis-Type`；响应体是结果文本：字符串原样、数字/布尔转文本、数组/映射转 JSON、键不存在为空
- `FLUSHALL` / `FLUSHDB` / `SHUTDOWN` / `DEBUG` / `CONFIG` 等管理类命令在压测侧强制拦截
- 所有 Worker 共享同一个连接池，按配置实例引用计数释放

## 高级配置

```yaml
advanced:
  # 熔断器
  enable_breaker: true       # 启用熔断
  max_failures: 50           # 最大失败次数
  reset_timeout: 30s         # 熔断器重置超时
  
  # 重试
  enable_retry: true         # 启用重试
  max_retries: 3             # 最大重试次数
  retry_interval: 1s         # 重试间隔
  
  # 渐进启动
  ramp_up: 60s               # 渐进启动时间

  # 定速压测
  target_qps: 500            # 目标速率（请求/秒），0 或省略表示全速

  # 实时报告
  realtime_port: 8088        # 实时报告服务器端口，默认 8088
  disable_realtime: false    # 关闭实时报告服务器，默认 false

  # 链路追踪
  disable_trace_header: false     # 不注入 traceparent 与 X-Request-Id，默认 false
  request_id_header: X-Request-Id # 请求 ID 头名，留空取默认，填 "-" 表示不带
  trace_capture_headers:          # 从响应头回捞追踪 ID 的字段，顺序即优先级
    - X-Trace-Id                  # 留空取内置默认列表，填 ["-"] 表示不捞
    - X-Request-Id
```

| 字段 | 类型 | 默认 | 说明 |
|:-----|:-----|:-----|:-----|
| `enable_breaker` | bool | `false` | 启用熔断器 |
| `max_failures` | int32 | `5` | 熔断器的最大失败次数 |
| `reset_timeout` | duration | `30s` | 熔断器重置超时 |
| `enable_retry` | bool | `false` | 启用失败重试，只针对传输层失败，不针对验证失败 |
| `max_retries` | int | `3` | 最大重试次数 |
| `retry_interval` | duration | `1s` | 重试间隔 |
| `ramp_up` | duration | `0` | 在该时长内把并发线性拉起 |
| `target_qps` | float64 | `0` | 目标速率，见 [负载形态](load-profile.md) |
| `realtime_port` | int | `8088` | 实时报告服务器端口 |
| `disable_realtime` | bool | `false` | 关闭实时报告服务器，CI 场景不需要它占端口 |
| `disable_trace_header` | bool | `false` | 不注入 `traceparent` 与 `X-Request-Id`，见 [链路追踪](../architecture/tracing.md) |
| `request_id_header` | string | `X-Request-Id` | 请求 ID 头名，填 `-` 表示不带 |
| `trace_capture_headers` | []string | 见 [链路追踪](../architecture/tracing.md) | 从响应头回捞追踪 ID 的字段，不区分大小写，顺序即优先级，填 `["-"]` 表示不捞 |

> 字段名是 `max_retries` 不是 `max_retry` — 配置文件开启了未知字段检查，写错会在启动时直接报错

## 思考时间

```yaml
think_time:
  type: gaussian             # constant（默认）| uniform | gaussian
  delay: 1s                  # 基础延迟
  range: 500ms               # uniform 的随机区间上界
  deviation: 300ms           # gaussian 的标准差
```

也可在单个 API 下声明以覆盖全局，完整说明见 [负载形态](load-profile.md)

## CSV 数据源

```yaml
csv_data:
  path: users.csv            # 相对路径按配置文件所在目录解析
  variables: [user, pass]    # 留空则取首行表头
  delimiter: ","             # 默认逗号
  recycle: true              # 用尽后回到首行，默认 true
  ignore_first_line: false   # 显式给了 variables 时是否仍跳过首行
  sharing: all               # all（默认）| worker
  bind_row: true             # 一轮序列跑完后把当前行绑定给该并发，默认 false
  rotate_rows: 3             # 序列入口 API 失败时最多换几行重试，默认 0 不换
```

列名即变量名，用 `{{.列名}}` 引用，完整说明见 [负载形态](load-profile.md)

`bind_row` 与 `rotate_rows` 用来表达「一组参数代表一个虚拟用户」的场景：绑定后该并发始终复用同一行，不再逐轮消耗新行；而序列入口 API（依赖链上第一个 API）失败通常说明这一行参数本身不可用，此时按 `rotate_rows` 换下一行重跑整条序列，比让后续 API 全部被连带跳过更有意义。两者默认关闭，此时行为与 JMeter 的 CSVDataSet 完全一致

多个 Slave 共用同一份数据文件时，按实例切分，避免每台都从第一行取同一行参数：

```yaml
csv_data:
  path: accounts.csv
  shard_index: 0   # 本实例取第几片，从 0 开始
  shard_count: 3   # 切成几片；0 与 1 都表示不切
```

也可以用环境变量 `GO_STRESS_CSV_SHARD_INDEX` / `GO_STRESS_CSV_SHARD_COUNT` 覆盖（环境变量优先），适合容器里按 Pod 序号注入。分片数超过数据行数会在加载时直接报错，而不是让部分 Slave 静默拿到空数据。

## 验证配置

```yaml
# 单个验证
verify:
  type: status_code          # 验证类型
  operator: eq               # 操作符
  expect: 200                # 期望值
  description: "检查状态码"
```

支持的验证类型（共 21 种，与运行时注册表一致；大小写不敏感，加载时会归一化成标准大写值，未识别的类型如 `CUSTOM` 会在加载阶段直接报错）：

- `status_code` - HTTP 状态码
- `jsonpath` - JSON 路径
- `contains` - 包含字符串
- `regex` - 正则表达式
- `json_valid` - JSON 格式验证
- `json_schema` - JSON Schema 校验
- `json_equal` - 响应 JSON 与 `expect` 完全一致
- `json_subset` - 只校验 `expect` 中出现的字段
- `header` - 响应头
- `response_time` - 响应耗时（毫秒）
- `response_size` - 响应大小（字节）
- `email` / `ip` / `url` / `uuid` / `base64` - 格式校验
- `length` / `prefix` / `suffix` / `empty` / `not_empty` - 字符串校验

操作符：

- `eq`, `ne`, `gt`, `gte`, `lt`, `lte`, `=`, `!=`, `>`, `>=`, `<`, `<=`
- `contains`, `not_contains`, `has_prefix`, `has_suffix`, `empty`, `not_empty`, `regex`

### 验证配置的全部字段

| 字段 | 类型 | 说明 |
|:-----|:-----|:-----|
| `type` | string | 验证类型，如 `STATUS_CODE` / `JSONPATH` / `CONTAINS` |
| `jsonpath` | string | JSONPath 表达式，仅 `JSONPATH` 型使用 |
| `operator` | string | 比较操作符：`eq` / `ne` / `gt` / `gte` / `lt` / `lte`（或符号 `=/!=/>/>=/</<=`）/ `contains` / `not_contains` / `has_prefix` / `has_suffix` / `empty` / `not_empty` / `regex` |
| `expect` | any | 期望值，所有类型共用此字段（`JSON_SCHEMA` 型在此给出 schema 对象） |
| `regex` | bool | 以正则匹配，等价于 `operator: regex` |
| `custom` | string | 仅 `CUSTOM` 型使用；当前没有注册实现，写了会在加载阶段被拒绝 |
| `description` | string | 验证描述，出现在报告中 |
| `continue_on_failure` | bool | 验证失败时不阻断后续依赖的 API |

单个 API 声明了自己的 `verify` 时，不再继承顶层的公共验证配置；未声明时沿用顶层配置（`DefaultConfig` 给出的默认是 `STATUS_CODE = 200`）

### 验证结果如何影响统计

| 行为 | 说明 |
|:-----|:-----|
| **任一条验证未通过** | 该请求计入**失败**，成功率随之下降 |
| **全部规则都会执行** | 不在首个失败处中断，因此报告明细里每条规则都有自己的结论 |
| `continue_on_failure` | **只决定是否阻断依赖本 API 的后续请求**，不影响这条请求算不算失败 |
| 验证失败与重试/熔断 | 验证失败**不触发**重试与熔断 |

最后一条是刻意的：因断言不通过而重试会多发请求，报告里的请求总数就不再是你要求的那个数重试与熔断只针对传输层失败（连接被拒、超时等）

每条规则的实际值记在请求明细的 `verifications` 里；而错误表按「未通过的规则类型」聚合，不含响应内容 —— 否则每个不同的响应各占一行，错误表会随请求数无界增长

## 多 API 配置

```yaml
protocol: http
concurrency: 50
requests: 1000
host: https://api.example.com

apis:
  # API 1: 登录
  - name: login
    path: /auth/login
    method: POST
    body: '{"username":"test","password":"123456"}'
    extractors:
      - name: token
        type: jsonpath
        jsonpath: "$.data.token"
    verify:
      - type: jsonpath
        jsonpath: "$.code"
        operator: eq
        expect: 0

  # API 2: 获取用户信息（依赖login）
  - name: get_profile
    path: /user/profile
    method: GET
    depends_on: [login]
    headers:
      Authorization: "Bearer {{token}}"
    verify:
      - type: status_code
        expect: 200

  # API 3: 更新信息（依赖get_profile）
  - name: update_profile
    path: /user/profile
    method: PUT
    depends_on: [get_profile]
    headers:
      Authorization: "Bearer {{token}}"
    body: |
      {
        "nickname": "{{randomString 10}}",
        "updated_at": {{timestamp}}
      }
```

### API 配置选项

```yaml
apis:
  - name: api_name           # API 名称
    path: /api/path          # 路径
    url: https://...         # 完整 URL（优先级高于host+path）
    method: POST             # HTTP 方法
    headers:                 # 请求头（与全局合并）
      Custom-Header: value
    body: "request body"     # 请求体
    weight: 1                # 权重（默认1）
    repeat: 1                # 重复次数（默认1）
    depends_on: [api1]       # 依赖的 API
    extractors:              # 数据提取器
      - name: var_name
        type: jsonpath
        jsonpath: "$.path"
    verify:                  # 验证规则（支持多个）
      - type: status_code
        expect: 200
```

## 数据提取器

支持从HTTP请求和响应中提取数据、应用转换，并存储为变量供后续使用

### 基础提取

#### 从响应提取（默认）

```yaml
extractors:
  - name: token
    source: response  # response(默认) | request
    type: JSONPATH    # JSONPATH(默认) | REGEX | BOUNDARY | HEADER | EXPRESSION
    jsonpath: $.data.token
    default: ""
```

#### 从请求提取

```yaml
extractors:
  - name: session_id
    source: request
    type: JSONPATH
    jsonpath: $.session_id
```

### 提取器类型

#### JSONPath 提取

```yaml
extractors:
  - name: user_id
    type: JSONPATH
    jsonpath: "$.data.id"
    default: "0"
  
  # 从请求提取
  - name: request_session
    source: request
    type: JSONPATH
    jsonpath: "$.session_id"
```

#### 正则表达式提取

```yaml
extractors:
  - name: session_id
    type: REGEX
    regex: 'session=([a-f0-9]+)'
    source: response  # 可从request或response提取
    match_number: 2   # 第 2 次匹配的第一个捕获组；省略或 0 表示第 1 次
```

#### 左右边界提取

按字面字符串定位边界，不需要转义正则特殊字符；支持跨行正文

```yaml
extractors:
  - name: token
    type: BOUNDARY
    left_boundary: '<token>'
    right_boundary: '</token>'
    match_number: 2
    source: response
    default: NOT_FOUND
```

正文 `<token>first</token><token>second</token>` 会提取出 `second`
`source` 可以选 request 或 response；左边界为空表示从正文开头取，右边界为空表示取到正文结尾，两者为空时取整段正文
任一边界为空时只有一组结果，指定第 2 次及以后会按提取失败处理，使用已配置的 default
`REGEX` / `BOUNDARY` 的 match_number 省略或为 0 时取第 1 次，正整数指定第 N 次，负数不支持
提取结果仍可通过 transforms 转换，并通过 `{{.接口名.变量名}}` 供依赖接口引用

#### 响应头提取

```yaml
extractors:
  - name: csrf_token
    type: HEADER
    header: X-CSRF-Token
    source: response
  
  # 从请求头提取
  - name: auth_token
    source: request
    type: HEADER
    header: Authorization
```

Header 名称忽略大小写，如 `x-request-id` 与 `X-Request-ID` 等价
source 为 request 时只读取请求；请求不存在不会回退到响应中取值

#### 表达式提取（组合变量）

```yaml
extractors:
  - name: full_name
    type: EXPRESSION
    expression: "{{.first_name}} {{.last_name}}"
```

### 数据转换

提取后可应用转换管道处理数据：

#### 字符串转换

```yaml
extractors:
  # 单个转换
  - name: username
    jsonpath: $.username
    transforms:
      - function: trim      # 去除空格
  
  # 链式转换
  - name: email
    jsonpath: $.email
    transforms:
      - function: trim
      - function: lower     # 转小写
  
  # 转大写
  - name: status
    jsonpath: $.status
    transforms:
      - function: upper
```

#### 加密和编码

```yaml
extractors:
  # MD5加密
  - name: password_hash
    jsonpath: $.password
    transforms:
      - function: md5
  
  # SHA256
  - name: secure_hash
    jsonpath: $.data
    transforms:
      - function: sha256
  
  # Base64编码
  - name: encoded_data
    jsonpath: $.raw_data
    transforms:
      - function: base64
```

#### 模板转换

```yaml
extractors:
  # 简单模板
  - name: formatted_id
    jsonpath: $.id
    transforms:
      - template: "USER_{{.value}}"
  
  # 带参数的模板
  - name: prefixed_name
    jsonpath: $.name
    transforms:
      - template: "{{.arg0}}_{{.value}}_{{.arg1}}"
        args: ["PREFIX", "SUFFIX"]
```

#### 复杂转换链

```yaml
extractors:
  - name: processed_email
    jsonpath: $.user.email
    transforms:
      - function: trim       # 1. 去空格
      - function: lower      # 2. 转小写
      - function: md5        # 3. MD5加密
```

### 支持的转换函数

#### 字符串处理

- `upper` - 转大写
- `lower` - 转小写
- `trim` - 去除空格
- `title` - 首字母大写
- `trimPrefix` - 去除前缀
- `trimSuffix` - 去除后缀
- `replace` - 替换字符串
- `reverse` - 反转字符串

#### 加密哈希

- `md5` - MD5哈希
- `sha1` - SHA1哈希
- `sha256` - SHA256哈希

#### 编码解码

- `base64` - Base64编码
- `base64Decode` - Base64解码
- `urlEncode` - URL编码
- `urlDecode` - URL解码
- `hexEncode` - 十六进制编码
- `hexDecode` - 十六进制解码

### 完整示例

```yaml
apis:
  - name: login
    path: /api/login
    method: POST
    body: |
      {
        "username": "{{.username}}",
        "password": "{{.password}}"
      }
    
    extractors:
      # 提取并转换用户名
      - name: normalized_username
        source: request
        jsonpath: $.username
        transforms:
          - function: trim
          - function: lower
      
      # 提取token
      - name: access_token
        source: response
        jsonpath: $.data.token
      
      # 提取并加密session
      - name: session_hash
        source: response
        jsonpath: $.data.session_id
        transforms:
          - function: md5
      
      # 组合多个字段
      - name: user_info
        type: EXPRESSION
        expression: "{{.user_id}}_{{.username}}"
```

## 前后置处理器与数据源

一句话：**请求前查数据、请求后写数据**语义对齐 JMeter 的前置/后置处理器——前置取到的值直接变成变量，供 URL、请求头、请求体里的 `{{.变量}}` 引用；后置可把本次响应写回库、缓存或消息队列

三类数据源开箱即用：**SQL（MySQL / PostgreSQL）**、**Redis**、**Kafka**连接集中写在 `connections` 段，处理器按名字引用

### 先定义连接

```yaml
connections:
  shop_db:
    type: sql
    driver: mysql                  # mysql / postgres，留空按 DSN 前缀推断
    dsn: "mysql://root:${MYSQL_PASSWORD}@127.0.0.1:3306/shop"
  cache:
    type: redis
    addr: 127.0.0.1:6379
    password: "${REDIS_PASSWORD}"
    db: 0
  mq:
    type: kafka
    brokers: ["127.0.0.1:9092"]
```

| 字段 | 适用类型 | 说明 |
| --- | --- | --- |
| `type` | 全部 | `sql` / `redis` / `kafka` |
| `driver` | SQL | `mysql`（默认）、`postgres`；留空按 DSN 前缀推断 |
| `dsn` | SQL | 支持 `mysql://user:pass@host:3306/db` 简写，也接受驱动原生 DSN |
| `addr` / `password` / `db` / `username` / `tls` | Redis | 单实例连接参数 |
| `brokers` / `client_id` / `sasl_mechanism` | Kafka | broker 列表与认证方式（`plain`） |
| `max_open_conns` / `max_idle_conns` | SQL | 连接池上限，默认 4 / 2 |
| `conn_max_lifetime` | SQL | 单条连接最长存活时间，留空使用驱动默认值 |

> 密码类字段建议写成 `${ENV}`：占位符不会落进配置、也不会被加密，由目标机器用环境变量注入

### 前置处理器：请求前取数

```yaml
pre_processors:
  - name: 取用户
    type: sql
    connection: shop_db
    query: "SELECT id, name FROM users WHERE id = {{randomInt 1 10000}} LIMIT 1"
    output_variables: [id, name]     # 列名 → 同名变量，取第一行
    output: user                     # 整行 / 全部行的 JSON
    timeout: 3s
    on_error: stop                   # 取不到就不发请求，按失败计

  - name: 取缓存
    type: redis
    connection: cache
    command: GET
    args: ["token:{{.id}}"]
    output: token
    on_error: continue               # 默认：记告警继续发压
```

### 后置处理器：响应后写数据

```yaml
post_processors:
  - name: 回写缓存
    type: redis
    connection: cache
    command: SETEX
    args: ["user:{{.id}}", "60", "{{.response_body}}"]

  - name: 投递结果
    type: kafka
    connection: mq
    topic: stress-result
    key: "{{.id}}"
    value: '{"id":"{{.id}}","status":{{.response_status}}}'
```

后置处理器额外注入两个变量：`{{.response_body}}`（响应体原文）与 `{{.response_status}}`（状态码）

### 处理器字段

| 字段 | 说明 |
| --- | --- |
| `type` | `sql` / `redis` / `kafka`，必须与连接的 `type` 一致 |
| `connection` | 引用 `connections` 里的键 |
| `enabled` | 留空为启用；`false` 时保留配置但不执行 |
| `timeout` | 单次执行超时，默认 `3s` |
| `on_error` | `continue`（默认，记告警继续） / `stop`（终止本次请求并按失败计） |
| `output` | 结果写入的变量名：SQL 为 JSON，Redis 为命令返回值，Kafka 为消息内容 |
| `output_variables` | SQL 专用，列名列表，按列取值写同名变量（只取第一行） |
| `max_rows` | SQL 最多取回的行数，默认 1，负数不限 |
| `query` | SQL 语句，支持模板 |
| `command` / `args` | Redis 命令与参数（每项一个元素），支持模板 |
| `mode` | Kafka `produce`（默认） / `consume` |
| `topic` / `key` / `value` / `read_count` | Kafka 主题、消息键、消息体、取消息条数 |

补充说明：

- **模板规则**：变量写 `{{.token}}`（带点），函数写 `{{randomInt 1 100}}`（带参数），与 [变量文档](variables.md) 完全一致
- **Redis 命令**：允许常见读写命令；`FLUSHALL`、`CONFIG`、`SHUTDOWN` 这类管理命令会被拒绝执行
- **SQL 只执行一条语句**，不支持分号拼接多条
- **作用域**：顶层 `pre_processors` / `post_processors` 对所有请求生效；写在某个 `apis[i]` 下只对该 API 生效，且顶层先执行
- **并发与连接**：全部 Worker 共享一份连接池，处理器与压测请求在同一条协程链路上顺序执行

### 加密与密钥

- 配置里的 `password` / `dsn` 在**分布式下发前**由 Master 加密（AES-256-GCM，密文带 `enc:v1:` 前缀），Slave 用同一把密钥解开后连库；网络上不出现明文
- Master 的**公共数据源**（控制台「数据源」页）落盘时同样加密，`runs/datasources.json` 里只有密文
- 密钥来自环境变量 `GO_STRESS_CONN_KEY`，**Master 与 Slave 必须一致**；未设置时使用内置口令（仅防明文，生产请显式注入）
- 单机执行时如果配置里带密文，Loader 会用同一个环境变量解密；缺密钥会直接报错，不会带着密文去连库

### 控制台里的装配方式

Master 控制台的「数据源」页集中维护公共连接（支持保存前试连），新建压测时在「数据源连接」区块点「从公共数据源装配」，勾选后连接参数会拷进本次任务，任务内仍可单独修改

## 脚本钩子（动态签名）

变量替换之后、请求发出之前，可以跑一段脚本改写请求；响应提取之后再跑一段处理变量最典型的用法是**动态签名**：签名必须覆盖实际请求体，静态变量替换做不到

```yaml
variables:
  app_secret: "demo-secret"

script:
  engine: lua                    # lua（默认）/ js / go / exec（Python 等外部进程）
  timeout: 50ms
  request: |
    local ts = tostring(timestamp())
    req.headers["X-Timestamp"] = ts
    req.headers["X-Sign"] = hmacSHA256(vars.app_secret, req.method .. "\n" .. req.url .. "\n" .. req.body .. "\n" .. ts)
  response: |
    vars.last_status = tostring(resp.status)
```

- 顶层 `script` 对所有 API 生效；`apis[i].script` 按字段覆盖顶层（没写的字段继续用顶层）
- 内置 Lua / JS / Go 引擎均为纯 Go 实现，默认构建仍是 `CGO_ENABLED=0` 静态二进制；Python 走 `engine: exec` 外部进程插件
- 脚本失败：`request` 钩子失败则请求不发出并按失败计；`response` 钩子失败则该请求记为失败
- 脚本内置函数与 `{{函数}}` 模板完全对齐（79 个同名函数，另有 `log` / `hmacSHA256` / `jsonPath`）

#### 公共脚本：script.file

几十份配置共用一段签名逻辑时，不必复制：把源码放到独立文件，配置里写 `file` 引用即可
路径相对**配置文件所在目录**解析，`engine` 写什么就按什么语法编译，因此 lua / js / go 都能引用
（同一份文件也可以被不同引擎的配置引用，只要内容是对应语法）：

```yaml
script:
  engine: go
  timeout: 200ms
  file: ../../scripts/ac-sign.go   # 相对本 YAML 的目录
```

- `file` 在加载阶段读成 `request` 源码；`response_file` 同理
- 走 `extends` 继承时，每一层都在合并前按**各自文件所在目录**读成源码，`file` 原值保留，报告与预览里仍能看出来源文件
- 同时写了 `request` 时以内联为准，方便临时覆盖公共脚本
- 文件不存在、为空或路径写错都在启动阶段报错，`go-stress plan` 预检同样会失败
- `engine: exec` 的入口仍由 `exec.command` 指定，`file` 只用于内联式引擎

#### 收尾清理：hook

写路径压测一定会留下数据：待支付订单、pending 的资源位、临时联系人把清理写成配置，
压测结束自动跑一遍，混合场景才能反复跑：

```yaml
hook:
  timeout: 20s
  apis:
    - name: newest_orders
      path: /v1/orders?page_request.page=1&page_request.size=20
      method: GET
      extractors:
        - name: order_no
          type: jsonpath
          jsonpath: $.list[0].order_no
    - name: cancel_newest
      path: /v1/orders/{{.newest_orders.order_no}}/cancel
      method: POST
      depends_on: [newest_orders]
      body: '{}'
```

- 清理链写法与顶层 `apis` 完全一致：继承公共 Host/Headers/Body/`verify` 与 `script`，同样支持 `file`、依赖、提取器、断言
- 清理同样受校验：公共 `verify` 与 API 级断言都生效，断言不过与请求失败一样计为失败
- 执行时机：主压测结束后（正常结束、按时长结束、出错返回、用户中断都会执行一次）
- 执行方式：独立执行器、内存存储、单并发、单轮，不混入主报告统计与达标线；`timeout` 默认 30s
- 结果进报告：`report.hook` 给出 `status`（passed/failed/error）、`requests`、`failed`、`duration`、`apis`、`error`，控制台额外打印一张「收尾清理」表
- 不改变压测结论：清理失败只告警并标红，不触发阈值与通知
- `duration` 到点或 Ctrl+C 后主 `ctx` 已取消，清理请求会脱离该取消信号继续发出

各引擎写法、内置函数、exec 插件协议与示例见 **[脚本钩子](scripting.md)**

#### 准备阶段：setup

写路径压测的前置条件往往是「先有一批对象」：没有前置数据，主压测跑出来的 404 与性能无关。
`setup` 把这件事写成配置，与 `hook` 正好一头一尾：

```yaml
setup:
  timeout: 60s                 # 准备阶段总超时，默认 60s
  rounds: 0                    # 跑几轮序列；留空取「有 CSV 时=数据行数，否则 1」
  continue_on_error: false     # 准备失败是否继续主压测，默认 false
  apis:
    - name: create
      path: /v1/objects
      method: POST
      body: '{"owner":"{{.username}}"}'
      extractors:
        - name: obj_id
          type: jsonpath
          jsonpath: $.id

apis:
  - name: read
    path: /v1/objects/{{.create.obj_id}}
    method: GET
```

- 写法与顶层 `apis` 完全一致：继承公共 Host/Headers/Body/`verify`/`script`，支持 `depends_on`、提取器、断言
- 产物交接：提取到的变量（如 `create.obj_id`）在阶段结束后写进共享变量表，主压测各并发的 `{{.create.obj_id}}` 直接可用
- 批量造数：配置 `csv_data` 时每轮序列取一行参数，`rounds` 留空即按数据行数跑；准备阶段取走的行主压测不会重复取
- 独立统计：准备阶段的请求与失败单独打印，不混入主报告与达标线 —— 准备耗时混进性能结论就再也解释不清
- 失败策略：默认中断（前置数据没造出来，后面结果解释不了），置 `continue_on_error: true` 则只告警继续

#### 令牌续期：token

访问令牌有有效期压测跑十分钟以上，后半段就会出现「前面全是 200、后面全是 401」——
不是服务变慢，而是会话过期了`token` 把「过期后怎么续上」写成配置：

```yaml
token:
  apis: [login]               # 续期链：按序重跑的 API 名（刷新流程就写 [refresh]）
  trigger_status: [401]       # 视为令牌失效的状态码，留空即 [401]
  max_refresh: 1              # 单条请求最多续期重放次数，留空即 1

apis:
  - name: login
    path: /api/login
    method: POST
    extractors:
      - name: access_token
        type: jsonpath
        jsonpath: $.access_token
  - name: profile
    path: /api/profile
    method: GET
    depends_on: [login]
    headers:
      Authorization: "Bearer {{.login.access_token}}"
```

- 触发后先按序重跑 `token.apis`，再用新令牌**重放当前请求**：重放成功则这条请求按成功记录，失败率不再替会话寿命背锅
- `-c 500` 同时 401 时只有第一个 Worker 真的去换令牌，其余等它结束复用同一份结果并经共享变量表广播：`refresh_token` 一次性的服务上，各自刷新会互相作废，刚续上的请求立刻又 401
- 续期链支持刷新流程：把 `refresh` 写进 `apis` 即可（`apis: [refresh]`），新令牌由提取器写回变量表
- 续期请求是真实流量，照常计入统计与 API 汇总；`report.token_refreshes` 单独记「续了几次」，控制台在有续期时多打一行「令牌续期」
- 有上限：`max_refresh` 防止「401 → 重登录 → 仍 401」的死循环；续期链自身返回 401 时不再触发续期
- 名字必须与 `apis[].name` 对上，写错在加载阶段就报错，`go-stress plan` 也会打印续期配置

#### 主动保活：script.on_tick

`token` 是「过期之后才补救」更省事的是**过期之前就换好**：`script.on_tick` 让脚本按固定
间隔在后台跑一遍，把新会话写进共享变量表，业务请求照常从这里取值：

```yaml
variables:
  base_url: "http://127.0.0.1:8080"

script:
  engine: lua
  timeout: 3s            # 保活脚本要发真实请求，别用签名的 100ms
  tick: 30s              # 每 30 秒执行一次；首轮在压测开始前同步执行
  on_tick: |
    local status, body, err = http("POST", vars.base_url .. "/api/login",
      {["Content-Type"] = "application/json"}, '{"user":"loadtest"}')
    if err ~= nil then error(err) end
    if status ~= 200 then error("登录失败: " .. tostring(status)) end
    vars["session.token"] = jsonPath(body, "$.access_token")

apis:
  - name: profile
    path: /api/profile
    headers:
      Authorization: "Bearer {{.session.token}}"
```

- 全局只跑一个保活任务：`-c 1000` 不会变成 1000 个 Worker 各登录一次
- 写回的值进跨 Worker 共享变量表，每轮请求自动同步，模板里直接 `{{.session.token}}`
- 首轮同步执行：会话没备好就不开压，开头不会出现一片 401；之后失败按指数退避重试
- 统计与压测结论分开：`report.script_ticks` / `report.script_tick_failures` 记录执行与失败次数，控制台仅在有值时多打一行「后台保活」
- 与 `token` 可以同时开：保活负责提前换新，`token` 仍是兜底；`tick` / `on_tick` 只允许写在顶层 `script` 下

各引擎的写法与 `http` 能力见 **[脚本钩子](scripting.md#后台保活ontick)**

## 完整示例

### 示例 1：基础 HTTP 压测

```yaml
protocol: http
concurrency: 100
requests: 10000
timeout: 10s

url: https://api.example.com/api
method: GET

http:
  http2: true
  keepalive: true

advanced:
  ramp_up: 30s
  realtime_port: 8088
```

### 示例 2：带验证的 POST 请求

```yaml
protocol: http
concurrency: 50
requests: 5000
timeout: 15s

url: https://api.example.com/users
method: POST
headers:
  Content-Type: application/json
body: |
  {
    "username": "user_{{randomString 8}}",
    "email": "{{randomEmail}}",
    "timestamp": {{unix}}
  }

# 顶层 verify 只接受单条规则；需要多条规则时写到 apis[].verify
verify:
  type: status_code
  expect: 201

advanced:
  enable_breaker: true
  max_failures: 100
  enable_retry: true
  max_retries: 3
```

### 示例 3：完整业务流程

```yaml
protocol: http
concurrency: 50
requests: 1000
host: https://api.example.com

headers:
  User-Agent: go-stress/1.0

apis:
  - name: login
    path: /auth/login
    method: POST
    body: '{"username":"test","password":"123456"}'
    extractors:
      - name: access_token
        type: jsonpath
        jsonpath: "$.data.access_token"
      - name: user_id
        type: jsonpath
        jsonpath: "$.data.user_id"
    verify:
      - type: status_code
        expect: 200
      - type: jsonpath
        jsonpath: "$.code"
        operator: eq
        expect: 0

  - name: get_user_info
    path: /users/{{user_id}}
    method: GET
    depends_on: [login]
    headers:
      Authorization: "Bearer {{access_token}}"
    verify:
      - type: status_code
        expect: 200

  - name: update_user
    path: /users/{{user_id}}
    method: PUT
    depends_on: [get_user_info]
    headers:
      Authorization: "Bearer {{access_token}}"
    body: |
      {
        "nickname": "User_{{randomString 6}}",
        "updated_at": "{{date \"2006-01-02 15:04:05\"}}"
      }

advanced:
  enable_breaker: true
  max_failures: 50
  enable_retry: true
  max_retries: 3
  ramp_up: 30s
  realtime_port: 8088
```

## 相关文档

- [命令行参考](cli.md) - 命令行参数
- [变量和参数化](variables.md) - 80 个模板函数详解
- [快速开始](getting-started.md) - 基础使用
