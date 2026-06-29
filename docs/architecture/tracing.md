# 链路追踪

每个请求携带一个 W3C trace 标识，压测报告里的失败请求可以直接拿 trace-id 去被压服务日志和链路系统里搜，不再靠时间戳猜

## 🚀 默认行为

**默认开启**，无需配置：

```bash
go-stress -url https://api.example.com -c 10 -n 100
```

每个请求会：

1. 生成 W3C trace-context 标识
2. 以 `traceparent` 与 `X-Request-Id` 两个请求头发往被压服务
3. 写入 `ctx`，使 go-stress 自身日志带上 `trace_id`
4. 记入请求结果，落入存储与报告 JSON 的 `trace_id` 字段
5. 从响应头回捞服务端自己的追踪 ID，记入 `server_trace_id` / `server_trace_header`

请求头形如：

```
traceparent:  00-6af1f5def8f7a2d50000000000000001-be4b5bd56dc0024f-01
              │  └─ trace-id（32 位十六进制）──────┘ └─ span-id ──┘ └─ flags
              └─ version
X-Request-Id: 6af1f5def8f7a2d50000000000000001
              └─ 与 traceparent 里的 trace-id 同值
```

两个头一起带：`traceparent` 给接了 OTel SDK 或框架链路中间件的服务，`X-Request-Id` 给网关、Nginx 与各框架访问日志；取同一个值，对方记哪个头都能用同一字符串反查

## 📥 回捞服务端的追踪 ID

很多服务不接 W3C 链路，而是自己生成 ID 从响应头回带；默认按以下顺序取第一个命中，**匹配不区分大小写**：

| 优先级 | 响应头 | 常见来源 |
|:------|:-------|:---------|
| 1 | `X-Trace-Id` | 自建服务 / 自建网关 |
| 2 | `X-Request-Id` | Nginx、Kong、各框架中间件 |
| 3 | `X-Correlation-Id` | .NET / Spring 生态 |
| 4 | `Trace-Id` | 省略 `X-` 前缀的变体 |
| 5 | `Request-Id` | 同上 |
| 6 | `X-Amzn-Trace-Id` | AWS ALB / API Gateway |
| 7 | `X-Cloud-Trace-Context` | GCP Load Balancer |
| 8 | `X-B3-TraceId` | Zipkin / 旧版 Istio |
| 9 | `traceparent` | 对端原样回带（信息量最低，排末位） |

捞到的值落在请求结果的两个字段上：

| 字段 | 含义 |
|:-----|:-----|
| `server_trace_id` | 捞到的 ID 本身 |
| `server_trace_header` | 它实际来自哪个响应头（保留原始大小写） |

HTML 报告的状态码样本列表里展示 `server_trace_id`（对端没回带时退回 `trace_id`），可直接复制去对方日志系统查

### 自定义要捞哪些字段

```bash
# 只捞这两个，顺序即优先级
go-stress -url https://api.example.com -trace-capture "x-biz-trace,x-trace-id"

# 关掉回捞
go-stress -url https://api.example.com -trace-capture -
```

```yaml
advanced:
  # 顺序即优先级；留空取上表默认列表，填 ["-"] 表示不捞
  trace_capture_headers:
    - X-Biz-Trace
    - X-Trace-Id
```

### 自定义请求 ID 头名

```bash
# 换一个头名
go-stress -url https://api.example.com -request-id-header X-Biz-Request-Id

# 不带这个头（traceparent 仍然带）
go-stress -url https://api.example.com -request-id-header -
```

```yaml
advanced:
  # 留空取默认的 X-Request-Id，填 "-" 表示不带
  request_id_header: X-Biz-Request-Id
```

## 🔍 在哪能看到 trace-id

| 位置 | 字段 | 说明 |
|:-----|:-----|:-----|
| 被压服务 | `traceparent` / `X-Request-Id` 请求头 | 服务端据此接上自己的链路或记进访问日志 |
| 报告 JSON | `trace_id`、`server_trace_id`、`server_trace_header` | 单机 `stress-report/<时间戳>/report.json`、分布式 `runs/<run_id>/report.json` 的请求明细 |
| HTML 报告 | 状态码样本行 | 展示服务端 ID，无则退回 `trace_id` |
| SQLite 存储 | `trace_id`、`server_trace_id`、`server_trace_header` 列 | `-storage sqlite` 时可用 SQL 查询 |
| BadgerDB 存储 | 同上三个字段 | `-storage badger` 时随结果 JSON 一并保存 |
| go-stress 日志 | `trace_id` | 走 `*Context*` 系列日志方法的条目自动带上 |

SQL 查询示例：

```sql
-- 找出最慢的 10 条请求及其 trace-id
SELECT trace_id, url, status_code, duration
FROM request_details
ORDER BY duration DESC
LIMIT 10;

-- 失败请求配上服务端自己的 ID，拿去对方日志系统里逐条查
SELECT server_trace_header, server_trace_id, status_code, error
FROM request_details
WHERE success = 0 AND server_trace_id != ''
ORDER BY timestamp DESC
LIMIT 20;
```

> `server_trace_id` / `server_trace_header` 等三列对旧库由 `ALTER TABLE` 补出，历史行为 `NULL`

## 🔧 关闭注入

`traceparent` 与 `X-Request-Id` 是发往被压服务的真实请求头，需要逐字节复现原始请求时（例如签名校验覆盖全部请求头）可以关掉：

```bash
go-stress -url https://api.example.com -no-trace-header
```

```yaml
advanced:
  disable_trace_header: true
```

- `disable_trace_header` 同时管住 `traceparent` 与 `X-Request-Id`
- 关闭后仍会生成 trace-id 并记入结果与日志，只是不往外发；响应头回捞不受影响
- 只想关掉其中一个时用 `-request-id-header -` 或 `-trace-capture -`

## ⚙️ 实现细节

### 标识如何生成

每个 Worker 独占一个生成器，全程无锁、无原子操作：

- **trace-id** = Worker 创建时一次性随机（`crypto/rand`）的 8 字节前缀 + 8 字节自增序号
- **span-id** = 前缀与序号的 splitmix64 混淆值，避免与 trace-id 尾部逐位相同
- **flags** 固定 `01`，表示已采样

前缀保证跨 Worker 与跨次压测不撞，序号保证同一 Worker 内唯一；不逐请求调 `crypto/rand`，压测端自身不成为被测系统的瓶颈

### 回捞如何做到不拖慢压测

回捞走在每个请求的收尾路径上，未命中是常态；先过一道 O(1) 预筛：构造时把候选字段名的**长度**与**首字母**各压成位集，匹配时两次位测试排除 `Content-Type`、`Date`、`Server` 这类响应头；外层遍历响应头并记住当前最优候选下标，保证按配置顺序取最高优先级

候选名超过 63 字节或首字符不是 ASCII 字母时编不进位集，整体退回逐一比对，避免漏掉用户配置的字段

### 为什么不直接上报 OTel

`traceparent` 注入后，被压服务已会把自己的 span 报到它自己的采集端，且共享同一个 trace-id，排查目标已经达成；压测端按每请求一个 span 上报会在高 QPS 下与被测对象争抢资源、污染测量结果

go-stress 只当 trace 的**发起者**，不做生产者；`go.mod` 里的 `go.opentelemetry.io/otel*` 条目均经 `go-logger` 与 gRPC 间接引入，go-stress 自身零 OTel 代码

## 🔗 与分布式模式

分布式模式下每个 Slave 的 Worker 各自生成标识，前缀随机因此跨节点不会相撞；请求结果同时带 `node_id` 与 `task_id`，与 `trace_id` 配合定位「哪个节点、哪个任务、哪一次调用」：

```sql
SELECT node_id, task_id, trace_id, duration
FROM request_details
WHERE success = 0
ORDER BY duration DESC;
```
