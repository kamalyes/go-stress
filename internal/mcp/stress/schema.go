/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 21:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 21:30:00
 * @FilePath: \go-stress\mcp\schema.go
 * @Description: 提供给 AI 的配置参考与示例（MCP 工具直接返回）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

// configSchemaDoc 配置字段速查
//
// 这份内容的读者是模型：字段名、枚举、写法都要与 config/ 下的结构体一致，
// 否则生成的用例会在校验阶段就被拒掉改动配置结构时请同步维护这里
const configSchemaDoc = `# go-stress 配置参考

写用例前先读这里配置支持 YAML / JSON，未知字段会被拒绝（启动即报错），
因此字段名必须精确

## 0. 三条规则

1. 顶层字段是默认值；apis[] 里同名字段会覆盖顶层
2. 变量有三种写法：
   - 内置函数：{{randomUUID}}、{{timestamp}}、{{randomInt 1 1000}}（函数名不带点）
   - 静态变量 / CSV 列：{{.name}}
   - 上游接口提取：{{.步骤名.变量名}}（步骤名是 apis[].name）
3. 先小负载验证：concurrency=1、requests=1 跑通断言与变量渲染，再放大并发
4. 写用例优先用 stress_quick_config 拼步骤（自动补状态码断言、校验依赖链与字段），
   需要脚本钩子 / 数据源处理器 / 通知等复杂能力时再在此基础上补段落

## 1. 顶层字段

| 字段 | 类型 | 说明 |
|------|------|------|
| protocol | string | http（默认）/ grpc / websocket / kafka / redis |
| concurrency | uint | 并发数，默认 1 |
| requests | uint | 每个并发的请求数；同时给 duration 时 duration 优先 |
| duration | duration | 压测时长，如 30s / 5m；给出后 requests 置 0 |
| timeout | duration | 单请求超时，默认 30s |
| host | string | 公共 host，如 https://api.example.com |
| url / path / method | string | 单接口模式的目标、路径与方法 |
| headers | map[string]string | 公共请求头 |
| body | string | 公共请求体 |
| apis | []APIConfig | 多接口 / 步骤链；留空为单接口模式 |
| variables | map[string]any | 静态变量，模板里写 {{.key}} |
| think_time | ThinkTime | 全局思考时间 |
| csv_data | CSVData | CSV 数据驱动 |
| http / grpc / websocket / kafka / redis | object | 协议专属配置 |
| advanced | Advanced | 熔断、重试、渐进、定速、阶段 |
| verify | VerifyConfig | 单接口断言：单个对象（不是列表）；多接口/多条断言写在 apis[].verify 列表 |
| thresholds | map[string][]string | 达标线，如 http_req_duration: ["p(95)<300"] |
| abort_on_fail | AbortOnFail | 阈值熔断：运行中达标线不过就提前停止（enabled / delay 预热 / min_requests 最少样本） |
| scenarios | []ScenarioConfig | 多场景：几组接口同时跑、各自独立控速（name / apis 接口名 / concurrency / target_qps 或 stages / ramp_up / start_time / duration） |
| apis[].embedded_resources | {concurrency, max, all_hosts, include, exclude} | 页面请求成功后像浏览器一样拉取 HTML 引用的图片、样式、脚本；默认并发 6、每页最多 100、只拉同主机 |
| apis[].rendezvous | {size, timeout} | 集合点：每到齐 size 个虚拟用户同时放行一批（秒杀、整点抢购的瞬时尖峰），等 timeout（默认 10s）凑不齐就先放行；size 不能超过并发，不能与定速同用 |
| http.network | {source_ips, profile, download_kbps, upload_kbps, latency} | 出口 IP 轮转与弱网模拟（仅 HTTP）：source_ips 每条新建连接轮流绑定一个本机地址；profile 取 2g / 3g-slow / 3g / 4g / lte，或直接填每条连接的上下行带宽（kbps）与附加往返时延 |
| http.cache | {always_revalidate, clear_each_iteration, max_entries} | 每个虚拟用户一份浏览器式 HTTP 缓存（仅 HTTP 的 GET 200）：新鲜期内直接复用不发请求，过期后发条件请求，304 沿用缓存内容；默认每用户 500 条 |
| http.tls | {insecure_skip_verify, ca_file, cert_file, key_file} | HTTPS 证书：自签证书环境开 insecure_skip_verify；私有 CA 填 ca_file；服务端要求双向认证（mTLS）时填 cert_file / key_file。路径在各执行节点本机读取；curl 导入会把 -k / --cacert / --cert / --key 转成这里的配置 |
| breakpoint | BreakpointConfig | 破坏点测试：配合 ramp_up / stages 持续加压，窗口 P95 或错误率连续越线就自动停止并报告崩在多大负载（enabled / p95 / error_rate / sustain / delay） |
| apdex_t | duration | Apdex 满意阈值 T，默认 500ms；报告给出 Apdex 得分 |
| outputs | []OutputConfig | 结果投递：type: kafka、brokers: [...]、topic: ...；不支持把 kafka:// 简写直接写进配置（简写只用于命令行 -out） |
| notify | object | 结束通知：kind=dingtalk/wecom、url、on=always/failure |
| monitor | MonitorConfig | 被测服务监控：prometheus 地址 + metrics[{name, query, unit}]，压测后拉取并与延迟做相关分析 |
| storage | string | memory（默认）/ sqlite / badger |
| connections | map[string]ConnConfig | SQL / Redis / Kafka 连接，供处理器按名引用 |
| pre_processors / post_processors | []Processor | 全局前置 / 后置处理器 |
| setup | Setup | 准备阶段：主压测前按序跑一遍造数链，提取到的变量交给全部并发 |
| hook | Hook | 收尾清理：主压测结束后跑一遍清理链 |
| environment | string | 默认选中的环境名；命令行 -env 优先 |
| environments | map[string]Environment | 环境层：host / headers / variables / secrets，换环境只换名字 |

## 2. apis[]（多接口与步骤链）

| 字段 | 类型 | 说明 |
|------|------|------|
| name | string | 唯一名称，依赖与变量都用它定位；建议只用字母、数字、下划线 |
| host / path / url | string | url 优先；否则 host + path |
| method | string | GET / POST / PUT / DELETE / PATCH 等 |
| headers | map[string]string | 与顶层 headers 合并，本接口优先；Kafka 协议下作为消息记录头 |
| body | string | 本接口请求体（Kafka 协议下是消息值） |
| topic | string | Kafka 目标 topic（可选，继承顶层 topic / kafka.topic） |
| key | string | Kafka 分区键模板（可选，继承顶层 key / kafka.key，支持变量与函数） |
| command | string | Redis 命令（可选，继承顶层 command，支持整行命令与变量函数） |
| args | []string | Redis 追加参数（可选，逐项渲染并拼在命令后，保留参数内空格） |
| weight | int | 负载权重，默认 1 |
| repeat | int | 本步骤重复次数，默认 1 |
| depends_on | []string | 依赖的上游步骤 name；上游失败则本步骤跳过 |
| extractors | []Extractor | 从本步骤响应提取变量，给下游用 |
| verify | []VerifyConfig | 本步骤断言列表（可多条） |
| think_time | ThinkTime | 本步骤执行后的思考时间，覆盖全局 |
| pre_processors / post_processors | []Processor | 本接口专属处理器 |
| once | bool | 整轮压测只执行一次（登录 / 取令牌这类准备步骤） |
| condition | string | 模板渲染后为真才执行本步骤，如 "{{.need_check}}" |
| tags | []string | 接口标签（Swagger 导入归类目录用） |

步骤链语义：按 depends_on 拓扑排序执行；每一步提取的变量 key 是「步骤名.变量名」，
下游用 {{.步骤名.变量名}} 引用

## 3. verify[] 断言

| type | 说明 | 关键字段 |
|------|------|----------|
| STATUS_CODE | HTTP 状态码 | expect=200 |
| JSONPATH | 取 JSON 字段比较 | jsonpath=$.data.id、expect、operator |
| JSON_EQUAL | 响应与该 JSON 完全一致（键集合、数组长度、值） | expect（对象或 JSON 字符串） |
| JSON_SUBSET | 只校验 expect 里出现的字段，允许响应多字段 | expect |
| JSON_SCHEMA | JSON Schema 校验 | expect 为 schema |
| JSON_VALID | 响应是合法 JSON | - |
| CONTAINS / REGEX | 文本包含 / 正则匹配 | expect |
| HEADER | 校验响应头 | jsonpath=头名、expect=期望值 |
| RESPONSE_TIME | 响应时间（毫秒） | expect=300 |
| RESPONSE_SIZE | 响应字节数 | expect=1024 |
| EMAIL / IP / URL / UUID / BASE64 | 格式校验 | expect 可省略 |
| LENGTH / PREFIX / SUFFIX / EMPTY / NOT_EMPTY | 字符串校验 | expect |

CUSTOM 目前只有类型常量、没有注册验证器实现，配置加载时会被直接拒绝；
可用的断言类型以 stress_capabilities 返回的 verify_types 为准

公共字段：
- operator：= != > < >= <=（或 eq / ne / gt / gte / lt / lte）、contains / not_contains /
  has_prefix / has_suffix / empty / not_empty / regex
- continue_on_failure：true 时该条失败不阻断后续步骤
- description：报告里显示的说明

## 4. extractors[] 提取器

| type | 说明 | 关键字段 |
|------|------|----------|
| jsonpath（默认） | 从 JSON 响应取值 | jsonpath=$.data.token |
| regex | 正则第 1 组 | regex="token=([^&]+)"、match_number |
| boundary | 字面左右边界 | left_boundary、right_boundary、match_number |
| css | HTML 里按 CSS 选择器取元素的属性或文本（表单 CSRF、meta 令牌、链接） | selector="input[name=csrf_token]"、attribute=value（留空取文本）、match_number |
| header | 响应头 | header=X-Token |
| expression | 模板表达式 | expression="{{.a}}-{{.b}}" |

公共字段：name（变量名）、source（response 默认 / request）、default（提取失败兜底）、
transforms（转换管道：function + args，或 template）

css 的选择器支持标签、*、#id、.class、[attr] 与 [attr=v]（还有 ^= $= *= ~=，值可加引号）、
空格（后代）与 >（子代）组合、逗号分组；不支持伪类与 + ~ 组合，取第几个用 match_number。
命中按文档顺序编号，命中数不足或元素缺少该属性算提取失败，有 default 时用 default

~~~yaml
extractors:
  - name: csrf
    type: css
    selector: form#login input[name=csrf_token]
    attribute: value
~~~

## 5. think_time 思考时间

~~~yaml
think_time:
  type: constant      # constant（默认）/ uniform / gaussian
  delay: 200ms        # 基础延迟
  range: 100ms        # uniform：实际 = delay + [0, range)
  deviation: 50ms     # gaussian：delay + N(0, deviation)
~~~

## 6. csv_data 数据驱动

~~~yaml
csv_data:
  path: testserver/data/users.csv
  variables: [username, password]   # 留空取首行表头
  delimiter: ","
  recycle: true                     # 用尽后回到首行，默认 true
  ignore_first_line: true
  sharing: all                      # all（默认，全部并发共享游标）/ worker（每个并发独立游标）
  bind_row: false                   # 一轮跑通后把当前行绑定给该并发，后续轮次复用
  rotate_rows: 0                    # 入口 API 失败最多换几行重试；0 表示不换
~~~

每个请求序列取一行，变量用 {{.username}} 引用；整条依赖链共用同一行

## 7. advanced

| 字段 | 类型 | 说明 |
|------|------|------|
| enable_breaker / max_failures / reset_timeout | bool / int / duration | 熔断 |
| enable_retry / max_retries / retry_interval | bool / int / duration | 重试 |
| ramp_up | duration | 渐进启动时间 |
| target_qps | float | 定速发压；0 表示全速 |
| max_concurrency | int | 定速时自动加并发的上限：发现迟发/少发就从 concurrency 起逐步加 worker；需按 duration 压测 |
| stages | []{duration, target_qps} | 分阶段爬坡，时长取各阶段之和 |
| realtime_port | int | 实时报告端口，默认 8088 |
| disable_realtime | bool | 关闭实时报告服务（CI / 试跑建议 true） |
| disable_trace_header | bool | 不注入 traceparent |
| request_id_header | string | 请求 ID 头名，填 "-" 表示不带 |
| trace_capture_headers | []string | 从响应头回捞追踪 ID |

## 7.5 准备阶段与收尾清理

~~~yaml
setup:                            # 主压测前跑一遍造数链
  timeout: 60s
  rounds: 0                       # 0 = 有 csv_data 时按数据行数，否则 1 轮
  continue_on_error: false        # 默认失败即中断
  apis:
    - name: create
      path: /v1/objects
      method: POST
      extractors:
        - name: obj_id
          type: jsonpath
          jsonpath: $.id

hook:                             # 主压测后跑一遍清理链
  timeout: 30s
  apis:
    - name: cleanup
      path: /v1/objects/{{.create.obj_id}}
      method: DELETE
~~~

准备阶段提取的变量会写进共享变量表，主压测用 {{.create.obj_id}} 直接引用；两者都独立统计，不影响主报告

## 7.6 协议专属配置

HTTP：

~~~yaml
http:
  http2: false
  keepalive: true
  follow_redirects: true
  max_conns_per_host: 100
  max_idle_conns: 100        # 留空取 max_conns_per_host
  idle_conn_timeout: 60s
~~~

gRPC：

~~~yaml
protocol: grpc
url: 127.0.0.1:50051        # host:port，不要带 http://
grpc:
  use_reflection: true       # true 时可不写 proto_file
  service: demo.Greeter
  method: SayHello
  proto_file: proto/demo.proto   # 未开反射时用它动态解析消息类型
  codec: json                # json（默认，protojson）| binary（base64 的 protobuf 线格式）
  stream:                    # 方法本身是流式时才生效，方向由 proto 定义决定
    messages: 10             # 客户端流：发送条数；服务端流：最多保留的响应条数
    interval: 100ms          # 相邻消息间隔
  metadata:
    authorization: "Bearer {{env \"TOKEN\"}}"
  tls:
    enabled: true
    cert_file: client.pem
    key_file: client-key.pem
    ca_file: ca.pem
    insecure_skip_verify: false
~~~

写 gRPC 配置前先调 stress_grpc_probe（传入 target）确认 TCP 可达与反射可用，
返回里直接附带可粘贴的 grpc_block；服务未开反射时改用 proto_file 提供消息定义，
一元与流式（客户端流 / 服务端流 / 双向流）都支持，流式响应统一回写成 JSON 数组

WebSocket：

~~~yaml
websocket:
  ping_interval: 30s
  ping_timeout: 10s
~~~

Kafka（生产者灌压）：

~~~yaml
protocol: kafka
concurrency: 100
duration: 60s
topic: stream.facts.direct     # 单接口目标 topic（也可写 kafka.topic）
key: "{{.account_id}}|{{.chat_ref}}"  # 分区键模板，同 key 稳定落同一分区
body: '{"id":"{{randomUUID}}","text":"hello"}'
headers:
  X-Trace: "{{randomUUID}}"    # 转成 Kafka Record Header
kafka:
  brokers: [127.0.0.1:9092]
  client_id: go-stress
  codec: raw                   # raw（默认，原样字节）/ protobuf（JSON 请求体转 protobuf 二进制）
  proto_file: proto/demo.proto # codec=protobuf 时必填
  message_type: demo.Event     # codec=protobuf 时必填，支持全名或短名
  compression: none            # none / gzip / snappy / lz4 / zstd
  acks: all                    # all（默认）/ leader / none
  idempotent: true             # 默认开启；acks 非 all 时必须显式关闭
  linger: 0s                   # 攒批等待
  batch_bytes: 0               # 单批字节上限，0 取默认值
  max_buffered_records: 0      # 在途未确认消息上限
  partitioner: hash            # hash（默认）/ round_robin / least_bytes
  hot_key_ratio: 0             # 热点倾斜比例（0-1），如 0.2 表示 20% 流量打热点键
  hot_keys: []                 # 热点分区键集合，按轮转均匀命中
  allowed_topics: []           # 非空时只允许发往这些 topic
  dry_run: false               # 只编码校验不真正发送
  sasl_mechanism: plain        # 可选 plain / scram-sha-256 / scram-sha-512
  username: ""
  password: ""
  tls:
    enabled: false
    ca_file: ""
    cert_file: ""
    key_file: ""
    insecure_skip_verify: false
~~~

阶梯控速用 advanced.stages，每档可设 mode: step（整段保持目标速率）或 linear（默认线性爬坡）；
热点倾斜用 kafka.hot_key_ratio + kafka.hot_keys；高速突灌不配 target_qps / stages 即全速发送

Redis（命令压测）：

~~~yaml
protocol: redis
concurrency: 50
duration: 60s
command: "SET session:{{randomInt 1 100000}} {{randomUUID}} EX 60"  # 整行命令，支持引号包裹
args: []                                 # 追加参数（逐项渲染，保留参数内空格）
redis:
  addr: 127.0.0.1:6379      # host:port，支持 ${ENV}
  username: ""              # ACL 用户名（可选）
  password: "${REDIS_PASSWORD}"  # 支持 ${ENV}
  db: 0                     # 库序号
  client_name: go-stress
  pool_size: 200            # 连接池上限，0 取默认值
  min_idle_conns: 20
  dial_timeout: 2s
  read_timeout: 2s
  write_timeout: 2s
  max_retries: 0            # 0 取默认值
  dry_run: false            # 只解析命令与禁用命令校验，不真正连接执行
  tls:
    enabled: false
    ca_file: ""
    cert_file: ""
    key_file: ""
    insecure_skip_verify: false
~~~

- Redis 没有 HTTP 状态码：默认的 STATUS_CODE=200 断言在加载时自动清掉
- 成功响应的 Headers 带 X-Redis-Command / X-Redis-Type，响应体是结果文本（数组/映射转 JSON，键不存在为空）
- 管理类命令（FLUSHALL / FLUSHDB / SHUTDOWN / DEBUG / CONFIG 等）在压测侧强制拦截
- 多接口模式可在 apis[].command / apis[].args 覆盖，配合 weight 混合读/写/计数

Kafka 明细投递（可选）：

~~~yaml
outputs:
  - type: kafka
    brokers: [127.0.0.1:9092]
    topic: stress-detail
    detail: failed          # none / failed / sample / all
    sample_rate: 0.1        # detail=sample 时生效
    queue_size: 10000
~~~

storage 可选：memory（默认）/ sqlite / badger

## 7.7 chaos 混沌注入

在压测侧按概率制造延迟与失败，验证下游容错与降级；概率按每条请求独立计算

~~~yaml
chaos:
  enabled: true
  latency: 50ms        # 每条请求前注入的固定延迟
  jitter: 20ms         # 在 ±抖动 范围内均匀随机
  error_rate: 0.05     # 5% 请求直接返回 500 并计为失败
  drop_rate: 0.01      # 1% 请求直接断开，按传输错误计
  error_message: "chaos: 注入错误响应"
~~~

启用后至少要有 latency / jitter / error_rate / drop_rate 之一大于 0，
否则校验阶段会直接报错混沌注入位于重试与熔断之后（最贴近客户端），
因此重试与熔断能真实感知故障

## 7.8 环境层

同一份用例在不同部署间只差地址、公共头、变量与凭证；用例里只写选中的环境名

~~~yaml
environment: staging            # 默认环境；命令行 -env 优先
environments:
  staging:
    host: https://staging.example.com
    headers:
      X-Tenant: acme
    variables:
      region: cn-east-1
    secrets:
      api_key: ${STAGING_API_KEY}   # 加载时从进程环境展开，不写进用例库
  prod:
    host: https://api.example.com
~~~

环境优先覆盖配置级同名字段，未写的键保持原值；环境在合并 apis 之前生效，
因此 API 的 URL 按选中环境的 host 拼装环境名写错时启动即报错并列出可用环境

## 8. thresholds 达标线

可用指标：
- http_req_duration：子指标 p50 / p90 / p95 / p99 / avg / min / max（毫秒）
- http_req_failed：rate（0-1）/ count
- http_req_success、checks、http_reqs
- qps
- apdex：子指标 score（0-1，需报告有 Apdex，T 由 apdex_t 决定）
- 按接口：http_req_duration{api=login}: ["p(95)<300"]
- 被测服务：server{metric=<monitor.metrics 的 name>}，子指标 avg / min / max / corr_p95 / corr_qps / knee_change；
  例 server{metric=cpu}: ["max<4"]（CPU 峰值不超过 4 核）、["corr_p95<0.7"]（CPU 不应随延迟同涨）
  需要配置 monitor；数据在压测结束后才拉取，所以不参与 abort_on_fail 熔断

表达式：p(95)<300、rate<0.001、count<5、qps>500、score>0.9；全部通过才算达标

### 阈值熔断 abort_on_fail

达标线默认只在结束时判定；开启熔断后运行中每秒判定一次，过了预热期且样本足够仍不达标就立即停止，
省掉在已经出问题的系统上继续施压。分布式由 Master 用全部节点的汇总数据判定并停止整个任务。

~~~yaml
thresholds:
  http_req_failed: ["rate<0.01"]
  http_req_duration: ["p(95)<500"]
abort_on_fail:
  enabled: true
  delay: 10s          # 预热期，默认 10s，期间不判定
  min_requests: 100   # 最少样本数，默认 100
apdex_t: 300ms        # 可选：Apdex 满意阈值
~~~

报告里会有 aborted（熔断原因、触发秒数、当时请求数），页面结论显示「已熔断」，进程退出码 99。

### 多场景 scenarios

一份配置里同时跑几种流量形态，各自独立控制并发、速率与起止时间（类似 k6 的 scenarios）。
每个场景按接口名挑自己的接口，同一接口只能属于一个场景，依赖链必须在同一个场景里。
顶层并发自动取各场景之和、时长取最晚结束的场景；速率与爬升只写在场景里，advanced 里不要再写。
分布式按节点份额缩放每个场景的并发与速率。

~~~yaml
duration: 2m
apis:
  - {name: browse, path: /items}
  - {name: search, path: /search}
  - {name: order, path: /orders, method: POST}
scenarios:
  - name: 浏览
    apis: [browse, search]
    concurrency: 50
    target_qps: 300          # 全程 300 QPS
  - name: 下单
    apis: [order]
    concurrency: 20
    start_time: 30s          # 第 30 秒才开始
    stages:                  # 速率逐级爬升，时长取阶段之和
      - {duration: 30s, target_qps: 20}
      - {duration: 60s, target_qps: 100}
~~~

报告里有 scenarios：每个场景的实际 QPS（场景请求数 ÷ 场景实际施压秒数）、固定速率的达成率 achieved、
请求数、失败率、最慢接口与其 P95；达成率低于 90% 说明该场景并发不够或接口变慢。

### 破坏点测试 breakpoint

想知道「服务最多扛多少」：配合 ramp_up（并发爬升）或 stages（速率爬升）一直加压，
按秒级窗口判定，窗口 P95 或错误率连续 sustain 时长越线、或有并发却没有请求完成，就自动停止。
用窗口口径而不是累计口径：前半程的健康流量会把累计 P95 稀释，等累计值越线服务早崩了。
分布式由 Master 用全部节点汇总的时序判定并停止整个任务。

~~~yaml
concurrency: 400
duration: 10m
advanced:
  ramp_up: 5m          # 5 分钟内并发从 0 爬到 400；或用 stages 逐级提高 target_qps
breakpoint:
  enabled: true
  p95: 800ms           # 窗口 P95 上限，不配不看延迟
  error_rate: 0.05     # 窗口错误率上限；p95 与 error_rate 都不配时按 5%
  sustain: 3s          # 连续越线多久才算撑不住，默认 3s
  delay: 10s           # 起压后多久开始判定，默认 10s
~~~

报告里有 breakpoint：at（撑不住的第一个窗口：第几秒、并发、QPS、P95、错误率）、
last_good（此前最后健康负载）、peak_good（全程最高健康吞吐）、stopped（是否提前停止）；
页面结论显示「已到破坏点」，趋势图上画红线。容量规划以 last_good 为上限并留余量。
破坏点测试本来就要压到崩，不要同时开 abort_on_fail，否则会被熔断抢先停下。

### 集合点 rendezvous

类似 LoadRunner 的 Rendezvous、JMeter 的 Synchronizing Timer：虚拟用户在接口前排队，到齐一批同时放行。
集合等待不计入请求耗时；分布式下每批人数按并发份额分到各节点，各节点各自集合（节点之间不同步）。

~~~yaml
concurrency: 200
duration: 2m
apis:
  - name: seckill
    path: /api/seckill
    method: POST
    rendezvous: {size: 200, timeout: 5s}   # 每到齐 200 人同时抢
~~~

报告里有 rendezvous：每个接口的放行批数 batches、到齐率 full_rate、超时批数 timed_out、平均/最长集合时长；
weak=true（到齐率 < 90%）说明多数批次没凑齐，尖峰没压到配置人数。尖峰下的延迟看该接口的 api_stats。

### 页面内嵌资源 embedded_resources

类似 JMeter 的 Retrieve All Embedded Resources、Gatling 的 inferHtmlResources：只压 HTML 文档会严重低估
真实用户打开页面的请求数与带宽。页面响应是 HTML 且状态码 < 400 时，解析 img、script、link（stylesheet / icon /
preload）、iframe、video、audio、source、input[type=image]、body background，按 <base href> 解析相对地址后去重下载。
下载期间该虚拟用户不发下一个请求（页面加载完才算打开）；请求头沿用页面请求的（Cookie、鉴权），另带 Referer。

~~~yaml
apis:
  - name: home
    path: /
    embedded_resources:
      concurrency: 6          # 同时下载数，默认 6
      max: 100                # 每页最多，默认 100
      all_hosts: false        # 默认只拉同主机，true 时连 CDN、统计脚本一起拉
      exclude: "analytics|ads" # 正则，匹配的不拉；include 反之
~~~

每个资源单独记一条请求，报告里归在「接口名 [resources]」一行，计入总请求数与 QPS；资源 4xx/5xx 记失败，
页面本身的那一行只算 HTML 文档。定速（target_qps）只约束页面请求，资源请求在此之外。

### HTTP 缓存 http.cache

类似 JMeter 的 HTTP Cache Manager、LoadRunner 的「模拟浏览器缓存」。不配时每轮迭代都全量重拉，
回访用户的请求数与带宽会被高估。配了之后每个虚拟用户各持一份私有缓存（同浏览器）：

- 只缓存 GET 的 200 响应；Cache-Control: no-store、Vary: * 不缓存，其它 Vary 头按请求头取值区分
- 新鲜期（Cache-Control max-age 扣掉 Age，或 Expires 按服务端 Date 折算）内直接复用：不发请求、不记请求、不跑断言，
  提取器照常从缓存内容取值，页面的内嵌资源照常逐个判断。不按 Last-Modified 推算启发式新鲜期
- 过期或 no-cache 时带 If-None-Match / If-Modified-Since 发条件请求；304 时提取、断言、钩子用缓存内容，
  报告里仍记真实的 304 与字节数

~~~yaml
http:
  cache:
    always_revalidate: false     # true：新鲜期内也发条件请求
    clear_each_iteration: false  # true：每轮清空，每轮都按首次访问
    max_entries: 500             # 每个虚拟用户最多缓存几条，超出淘汰最久未用的
~~~

报告「HTTP 缓存」一节按接口列出实际请求、直接复用、条件请求、304，复用率 = 直接复用 ÷（直接复用 + 实际请求）；
请求数与 QPS 只算实际发出的。要用内容的接口（有提取器、断言或内嵌资源）响应体超过 256KB 时不缓存。

### 出口 IP 与网络环境 http.network

源 IP 类似 LoadRunner 的 IP Spoofing、JMeter 的 Source address：被测服务按客户端 IP 限流或做负载均衡时，
单个出口测不出真实分布。每条新建连接按顺序轮流绑定一个地址，长连接下约等于每个虚拟用户一个出口；
分布式下各节点只用自己网卡上有的地址，一份列表可以覆盖多台机器，一个都没有时任务直接报错。

带宽与时延类似 LoadRunner 的网速模拟、JMeter 的 cps，用来看弱网用户的真实体验。限速按每条连接算；
附加时延是往返时延：建连多等一个往返，每次发完请求到读到响应至少隔这么久。
预设档位取自 WebPageTest：2g 280/256kbps 800ms、3g-slow 400/400kbps 400ms、3g 1600/768kbps 300ms、
4g 9000/9000kbps 170ms、lte 12000/12000kbps 70ms；手填的项优先于档位。

~~~yaml
protocol: http
concurrency: 50
duration: 2m
http:
  network:
    source_ips: [10.0.0.11, 10.0.0.12, 10.0.0.13]   # 新建连接轮流用一个
    profile: 3g                                      # 或 download_kbps / upload_kbps / latency 自填
~~~

报告 execution.network 记下了档位、带宽、时延与出口 IP 数，页面执行环境里显示「网络」「出口 IP」，
结论注明「延迟含网络模拟」。开了限速或时延时延迟代表弱网用户体验，判断服务端能力要另跑一次不开的对照。

### HTTPS 证书 http.tls

是否走 HTTPS 由地址的 https:// 决定（enabled 对 HTTP 不起作用）。压测环境用自签证书时开 insecure_skip_verify；
内部服务用私有 CA 时填 ca_file 做正常校验；网关要求双向认证时再填客户端证书与私钥。证书在建客户端时加载，
文件读不到会直接报错，不会带着错误配置跑起来；开 http2 也照常协商 HTTP/2。

~~~yaml
protocol: http
url: https://gateway.internal/api/orders
http:
  http2: true
  tls:
    ca_file: /etc/stress/ca.pem
    cert_file: /etc/stress/client.pem
    key_file: /etc/stress/client.key
~~~

### 协调遗漏校正（定速时自动生效）

配了 target_qps / stages 时，前面的请求慢了，后面的请求会被推迟发出；实测延迟从实际发出时刻算，
漏掉了这段排队（coordinated omission）。报告的 pacing 里另给按计划发出时刻计的
intended_p50_ms / intended_p90_ms / intended_p95_ms / intended_p99_ms（口径同 wrk2、Gatling），
hidden_p99_ms 是校正后 P99 比实测多出的部分；omission=true（多出 ≥10% 且 ≥5ms）时应以校正后的延迟下结论，
并按 insufficient 的建议加并发或加节点复跑。

### Apdex

满意 = 成功且耗时 ≤ T；可容忍 = 成功且 T < 耗时 ≤ 4T；不满意 = 失败或更慢。
得分 = (满意 + 可容忍 / 2) / 总数；≥0.94 优秀，≥0.85 良好，≥0.70 一般，≥0.50 较差，更低不可接受。

### 被测服务指标 monitor

压测结束后按压测时段向 Prometheus（或 VictoriaMetrics、Thanos 等兼容实现）拉取指标，与吞吐、延迟画在同一时间轴上，
算出每个指标与每秒 P95、QPS 的相关度和拐点前后的变化；与 P95 相关度 ≥ 0.7 的指标会被点名为「嫌疑指标」。
单机与分布式都支持（分布式由 Master 拉取）；查询失败只记在该指标上，不影响报告。

~~~yaml
monitor:
  prometheus: http://prometheus:9090
  headers:                       # 可选：鉴权
    Authorization: Bearer xxx
  metrics:                       # 最多 12 条；返回多条序列时按时间相加
    - name: 订单服务 CPU
      query: sum(rate(process_cpu_seconds_total{job="order"}[30s]))
      unit: cores
    - name: 订单服务内存
      query: sum(process_resident_memory_bytes{job="order"}) / 1024 / 1024
      unit: MB
    - name: 数据库连接
      query: sum(pg_stat_activity_count{datname="order"})
~~~

报告还会自动给出：knee（性能拐点：P95 飙升或错误率上升的起点与拐点前承载的 QPS）、
generator（压测机 CPU/内存；过载时结论显示「压测机过载」，延迟偏高不可信）。

## 9. notify 通知

~~~yaml
notify:
  kind: dingtalk     # dingtalk（默认）/ wecom
  url: https://oapi.dingtalk.com/robot/send?access_token=xxx
  on: failure        # always（默认）/ failure
  timeout: 5s

# 旁路明细投递：配置里写结构化对象（kafka:// 简写只用于命令行 -out）
outputs:
  - type: kafka
    brokers: ["127.0.0.1:9092"]
    topic: go-stress-events
    detail: failed   # none / failed / sample / all
~~~

## 10. connections 与处理器

~~~yaml
connections:
  main_db:
    type: sql
    driver: mysql
    dsn: "user:pass@tcp(127.0.0.1:3306)/demo"
  cache:
    type: redis
    addr: 127.0.0.1:6379
    db: 0

pre_processors:
  - type: sql
    connection: main_db
    query: "SELECT id, name FROM users WHERE id = {{randomInt 1 100}} LIMIT 1"
    output_variables: [id, name]

post_processors:
  - type: kafka
    connection: kafka_cluster
    mode: produce
    topic: stress-result
    value: '{"user":"{{.name}}","status":{{.response_status}}}'
~~~

处理器字段：name、type（sql/redis/kafka）、enabled、connection、timeout、on_error（continue/stop）、
output、output_variables、max_rows；sql 用 query；redis 用 command + args；kafka 用 mode/topic/key/value/read_count
处理器结果写进变量表，后续请求可直接用 {{.变量名}} 引用

## 11. 脚本钩子（script）

动态签名、按响应内容派生变量用脚本：处理器负责取数/写数，脚本负责算值

~~~yaml
variables:
  app_secret: "{{env \"APP_SECRET\"}}"   # 变量值里也能写函数，加载期解析

script:
  engine: lua            # lua（默认）/ js / go / exec
  timeout: 50ms          # 单个钩子上限，默认 100ms
  request: |
    local ts = tostring(timestamp())
    req.headers["X-Timestamp"] = ts
    req.headers["X-Sign"] = hmacSHA256(vars.app_secret, req.method .. "\n" .. req.url .. "\n" .. req.body .. "\n" .. ts)
    vars.last_ts = ts
  response: |
    vars.last_status = tostring(resp.status)
~~~

- 作用域：顶层 script 对所有 API 生效；apis[].script 按字段覆盖，API 显式换 engine 时不回退顶层源码
- 上下文：vars（读写）；req.method/url/headers/body（请求钩子读写，响应钩子只读）；
  resp.status/headers/body/duration_ms（仅响应钩子，只读）
- 执行时机：变量替换 → request 钩子 → 发请求 → 提取器 → response 钩子 → 断言 → 后置处理器
- 函数：与模板同名同集合（模板的 var 除外）；Go 引擎用导出名；脚本专用 log / hmacSHA256 / jsonPath
- engine=exec 时必须配 script.exec.command（如 ["python3", ".../runner.py"]），env 支持 ${ENV}
- 引擎选择、各引擎示例用 stress_script_guide 查，不要凭记忆编语法

## 12. 变量与函数

- 函数写法：{{randomUUID}}、{{timestamp}}、{{env "TOKEN"}}、{{randomString 8}}
- 静态变量：variables: {tenant: acme} → {{.tenant}}；变量值里可写函数，加载期解析
- 提取变量：apis[].extractors[].name=token → 下游 {{.步骤名.token}}
- response_body / response_status：后置处理器里可用的本次响应信息

函数在所有能写模板的位置都可用，不只是 URL / 请求头 / 请求体：
- variables 的值、gRPC metadata（加载期解析一次）
- 处理器字段：query、args、topic、key、value
- 提取器 expression（如 {{upper .token}}）
- 断言 expect，含 JSON_SUBSET 的嵌套对象（如 expect: {trace: "{{.trace_id}}"})
- 脚本钩子 script.request / script.response

完整函数清单由 stress_config_schema 动态追加，避免与代码注册表脱节

## 13. MCP 工具速查

- 参考：stress_config_schema（字段与函数）、stress_capabilities（能力与限制）、stress_examples（可改示例）
- 快速写用例：stress_quick_config（步骤化拼装 → 真实 Loader 校验 → 直接产出 YAML/JSON）
- 脚本：stress_script_guide（引擎、上下文、示例、函数，可按 engine/group 过滤）
- 校验与规范化：stress_validate_config、stress_normalize_config
- 体检与试跑：stress_plan（worker/请求量/缺口）、stress_run（小负载实跑）
- 参数化验证：stress_template_render（变量与函数渲染）、stress_csv_inspect（CSV 列与预览）
- 来源转换：stress_parse_curl、stress_import_jmeter、stress_export_jmeter、stress_import_swagger
- 录制回放：stress_har_analyze、stress_har_build_config
- gRPC 探测：stress_grpc_probe（连通性 + 反射服务/方法）
`

// configExamples 可直接改用的示例
const configExamples = `# go-stress 示例配置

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
`
