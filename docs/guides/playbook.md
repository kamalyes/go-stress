# 压测最佳实践（通用全流程）

这份文档回答一个问题：**要按 10 倍容量做一轮能服众的压测，从目标换算到结论落地，每一步该怎么做**

适用于 HTTP / gRPC / WebSocket 服务，不绑定具体业务所有命令都可直接复制，示例中的地址、账号换成你自己的

---

## 1. 先算清楚要压什么

### 1.1 业务量换算成压测量

不要上来就问「压多少 QPS」先把业务指标翻译成 AC/服务侧的请求量：

| 业务指标 | 换算 | 注意 |
|:---------|:-----|:-----|
| 在线用户 200 万 | 登录/刷新是主要写请求 | 在线 ≠ QPS，要除以令牌有效期 |
| 访问令牌 15 分钟 | 刷新 QPS = 在线数 ÷ 900 | 200 万 → 约 2,222/s |
| 登录峰值 200 万人在 30 分钟 | 登录 QPS = 200 万 ÷ 1800 | 约 1,111/s；10 分钟则 3,333/s |
| 消息 5 万条/秒 | 只有回调鉴权才算到 AC | 业务服务本地验签就不进 AC |
| 管理后台 100 并发 | 列表/导出单独压 | 不要和登录混在一起 |

**先确认哪些请求真的会打到你的服务**很多「10 倍容量」里的数字属于消息域、连接域，不属于鉴权/业务 API；把它们混进 QPS 会把容量估大一个数量级

### 1.2 并发不是 QPS

```
在途并发 ≈ QPS × 平均延迟
```

例：目标 2,000 QPS、平均延迟 50ms，至少需要 `2000 × 0.05 = 100` 个在途并发；给 100 并发却想打 2,000 QPS，只会把延迟堆到 1 秒

定速压测时并发是「容纳在途请求的水位」，不是压力本身**容量规划用开环（`-qps` / `stages`），模拟真实用户才用闭环（并发 + 思考时间）**

### 1.3 压测节点要几个

先量单节点，再算节点数，不要拍脑袋：

```bash
# 本机单进程能打多少（回环服务，代表工具与机器上限）
go-stress capacity -c 100 -duration 10s -qps 200000
```

```
节点数 = 目标 QPS ÷ (单节点实测 QPS × 0.7)
```

0.7 是安全水位：压测机 CPU/网卡到 70% 后，延迟开始抖动，结果不再可信

| 目标 QPS | 单节点实测 | 按 70% 水位 | 建议节点 |
|---:|---:|---:|---:|
| 5,000 | 4,000 | 2,800 | 2 |
| 20,000 | 4,000 | 2,800 | 8 |
| 100,000 | 4,000 | 2,800 | 36 |

单节点实测因协议、请求大小、TLS 差异很大，务必用自己的场景量

---

## 2. 场景矩阵：一轮完整的压测不止「打一把」

| # | 场景 | 目的 | 负载模型 | 建议时长 | 通过标准 |
|:-:|:-----|:-----|:---------|:---------|:---------|
| 1 | 冒烟 | 脚本/数据/断言正确 | 10 并发 × 100 请求 | 1 分钟 | 成功率 100%，断言全过 |
| 2 | 基线 | 当前版本能力 | 固定 QPS 或全速 | 10 分钟 | 记录 P95/P99/QPS |
| 3 | 容量爬坡 | 找拐点 | `stages` 逐步升速 | 20-30 分钟 | 找到延迟突增前的最大 QPS |
| 4 | 峰值 | 验证尖峰 | 目标峰值 × 1.2 | 10 分钟 | SLO 内无错误 |
| 5 | 长稳 | 泄漏/抖动 | 70% 峰值 | 2-8 小时 | 延迟不随时间上升，内存平稳 |
| 6 | 故障 | 降级/恢复 | 峰值 + 注入故障 | 30 分钟 | 错误可控，恢复后 5 分钟内追平 |
| 7 | 回归 | 版本对比 | 与基线相同 | 10 分钟 | P95/P99 不劣化超过阈值 |

**先冒烟，再基线，最后才爬坡**脚本没跑通就上量，得到的只是一堆无法解释的数字

---

## 3. 负载模型怎么选

| 场景 | 用什么 | 为什么 |
|:-----|:-------|:-------|
| 容量规划、SLO 验证 | `-qps` / `advanced.target_qps` | 开环：系统变慢压力不变，才能测出固定到达率下的延迟 |
| 找拐点 | `advanced.stages` | 到达率随时间线性上升，拐点直接出现在曲线上 |
| 模拟真实用户 | `-c` + `think_time` | 闭环：用户思考期间不发请求，压力随响应速度变化 |
| 数据打散 | `csv_data` | 同一账号会把缓存、唯一索引、限流全部带偏 |
| 多接口业务 | `apis` + `depends_on` + `weight` | 按真实比例混合，而不是只压一个接口 |

推荐起手式：

```yaml
protocol: http
url: https://api.example.com/health
concurrency: 200          # 水位，不是 QPS
duration: 10m

advanced:
  stages:
    - { duration: 2m, target_qps: 500 }
    - { duration: 5m, target_qps: 2000 }
    - { duration: 3m, target_qps: 5000 }

thresholds:
  http_req_duration: ["p(95)<300", "p(99)<800"]
  http_req_failed: ["rate<0.001"]
```

---

## 4. 数据准备：压测结果偏不偏，八成看数据

1. **账号/租户数量 ≥ 并发 × 循环次数**：一万次请求打同一个账号，缓存命中率和限流会让结果完全失真
2. **按真实比例准备数据**：冷热数据、大小租户、不同权限角色的比例要接近生产
3. **唯一键用 `{{seq}}` 兜底**：高并发下纯随机会碰撞；`seq + 时间戳 + 随机` 才稳
4. **敏感信息走环境变量**：`{{env "TOKEN"}}`，不要写进 YAML
5. **CSV 用 `sharing: all`**：并发共享一个游标，各请求取不同行；要每个虚拟用户重复同一批数据才用 `worker`
6. **先 `-c 1 -n 1` 验证渲染结果**：变量、提取、依赖链都对，再上量

```yaml
csv_data:
  path: users.csv
  sharing: all
  recycle: true

url: "https://api.example.com/profile?user={{.username}}"
```

---

## 5. 执行流程（命令级）

```bash
# 0. 预检：目标连通性、配置、需要几个节点（不发压）
go-stress plan -config bench.yaml

# 1. 冒烟：10 并发 × 100 请求，确认成功率与断言
go-stress -config bench.yaml -c 10 -n 100 -no-wait

# 2. 基线：按目标负载跑 10 分钟，留报告
go-stress -config bench.yaml -no-wait -report-prefix baseline

# 3. 爬坡：用 stages 找拐点
go-stress -config ramp.yaml -no-wait -report-prefix ramp

# 4. 长稳：70% 峰值跑 2-8 小时
go-stress -config soak.yaml -no-wait -report-prefix soak

# 5. 分布式：单机不够时扩 Slave
docker compose up -d --scale slave=20
```

每一步都保留报告目录（单机与分布式均包含 `report.json`，分布式额外有 `manifest.json`）；没有留档的压测，等于没做

---

## 6. 指标：四层一起看，缺一层就会误判

### 6.1 客户端（go-stress 报告）

| 指标 | 口径 | 用途 |
|:-----|:-----|:-----|
| 成功率 | 成功 / 总数 | 第一优先级，低于 99% 先查环境 |
| QPS | 总请求 / 总耗时 | 实际到达率 |
| P50/P95/P99 | 直方图 | 大多数用户 + 长尾 |
| 状态码分布 | 2xx/4xx/5xx | 429 是限流，502/503 是过载 |
| 断言失败 | 验证器结果 | 业务正确性，不只看 HTTP 200 |

### 6.2 生成器（压测机）

| 指标 | 在哪看 | 阈值 |
|:-----|:-------|:-----|
| CPU / 内存 / 网卡 | 主机监控 | < 70% |
| 期望 vs 实际 QPS | `/metrics` 的 `go_stress_run_expected_qps` / `go_stress_run_qps` | 缺口 < 5% |
| 投递丢弃 | Master `/metrics` 的 `go_stress_output_dropped_total` | 持续增长说明下游或队列不够 |

**生成器先饱和时，测到的是压测机，不是被测系统** 看到 P99 飙升但服务端 CPU 很低，先怀疑这里

### 6.3 服务端

- CPU、内存、GC 暂停、线程池/协程数
- 接口级 P95/P99、错误率、超时
- 数据库：连接池等待、慢查询、锁等待、WAL/fsync
- 缓存：命中率、RT、连接数
- 消息：生产/消费延迟、积压

### 6.4 中间件

| 组件 | 关键指标 |
|:-----|:---------|
| PostgreSQL | `pg_stat_activity`、`WaitCount/WaitDuration`、慢查询、分区扫描数 |
| PgBouncer | `cl_waiting`、`maxwait`、`sv_active` |
| Redis | 命令延迟、pub/sub 积压、内存 |
| Kafka | 生产延迟、ISR、分区倾斜、消费 lag |
| ClickHouse | 写入批次、parts 数、查询 P99 |

### 6.5 SLO 模板

| 指标 | 目标 | 来源 |
|:-----|:-----|:-----|
| 核心接口 P99 | < 300ms | 客户端报告 |
| 刷新/鉴权 P99 | < 50ms | 客户端报告 |
| 错误率 | < 0.1% | 客户端报告 |
| 生成器 CPU | < 70% | 主机监控 |
| 期望/实际 QPS | > 95% | `/metrics` 的 `go_stress_run_expected_qps` / `go_stress_run_qps` |
| 投递丢弃 | 0（或可解释） | `/metrics` |

---

## 7. 结果怎么判读

### 7.1 顺序

1. **成功率**：先看错误分类，`lookup`/`connection refused` 是环境问题，不是性能问题
2. **QPS 是否达到目标**：没达到先看生成器与并发水位
3. **P95/P99**：P99 是 P50 的 3 倍以上，通常有长尾（GC、锁、慢 SQL、重试）
4. **拐点**：爬坡曲线里延迟突增的点就是容量上限，不要拿峰值 QPS 当容量
5. **对比**：与基线比，而不是与「感觉」比

### 7.2 典型误判

| 现象 | 错误结论 | 正确做法 |
|:-----|:---------|:---------|
| P99 飙升、服务端 CPU 低 | 系统不行 | 先看压测机 CPU/网卡与 expected vs achieved |
| 成功率 100%、QPS 上不去 | 系统上限到了 | 并发不够或每一轮都在等数据库；看延迟构成 |
| 平均延迟正常 | 没问题 | 看 P99 与错误率，平均值会掩盖长尾 |
| 短跑 1 分钟很好 | 容量足够 | 长稳看内存/连接/延迟是否随时间上升 |
| 压测机与目标同机 | 数据可信 | 分离部署，否则 CPU/网络互相抢 |

### 7.3 生成器饱和的三个信号

1. `go_stress_run_expected_qps` / `go_stress_run_qps` 持续小于 0.95；
2. 压测机 CPU > 85% 或网卡打满；
3. 客户端延迟与并发线性上升，但服务端 QPS 不涨

出现任一信号，先加 Slave 或降目标，再谈系统结论

---

## 8. 大规模结果：本地打爆后怎么看？

单机跑几千万请求时，内存里的明细与本地文件都不可靠把结果投递到 Kafka，下游落 ClickHouse，才能「跑完还能查明细」

### 8.1 开启投递

```bash
go-stress -config bench.yaml -no-wait \
  -out 'kafka://kafka-1:9092,kafka-2:9092/go-stress-events?detail=failed'
```

或写进配置：

```yaml
outputs:
  - type: kafka
    brokers: ["kafka-1:9092", "kafka-2:9092"]
    topic: go-stress-events
    detail: failed        # none | failed | sample | all
    sample_rate: 0.01     # detail=sample 时生效
    max_body_bytes: 2048
    queue_size: 16384
```

**明细策略**：

| 策略 | 投什么 | 适用 |
|:-----|:-------|:-----|
| `none` | 只投每秒窗口 | 只看吞吐/延迟曲线 |
| `failed` | 失败 + 跳过 | 默认，排查最有用且量可控 |
| `sample` | 按比例抽样全部 | 需要成功样本做分布分析 |
| `all` | 全量明细 | 短时深挖；高 QPS 下体积巨大，慎用 |

队列满时丢弃并计数，不阻塞发压；Master `/metrics` 的 `go_stress_output_dropped_total` 持续增长说明队列或下游不够

### 8.2 消息格式

统一信封：

```json
{
  "schema": "go_stress.v1",
  "type": "request",
  "run_id": "538393102122094592",
  "node_id": "slave-3",
  "source": "slave",
  "time": "2026-05-16T10:15:01.234+08:00",
  "data": { "api_name": "login", "status_code": 500, "duration_ms": 123.4, "...": "..." }
}
```

`type`：`run_started` / `window` / `run_finished` / `request`

### 8.3 ClickHouse 建表（示例）

```sql
CREATE TABLE IF NOT EXISTS go_stress_request
(
    schema LowCardinality(String),
    run_id String,
    node_id String,
    source LowCardinality(String),
    time DateTime64(3),
    id String,
    task_id String,
    api_name String,
    method LowCardinality(String),
    url String,
    status_code UInt16,
    success UInt8,
    skipped UInt8,
    error String,
    duration_ms Float64,
    size Float64,
    trace_id String,
    server_trace_id String,
    request_body String,
    response_body String
)
ENGINE = MergeTree
PARTITION BY toYYYYMM(time)
ORDER BY (run_id, time, id)
TTL toDateTime(time) + INTERVAL 90 DAY;

CREATE TABLE IF NOT EXISTS go_stress_window
(
    schema LowCardinality(String),
    run_id String,
    node_id String,
    source LowCardinality(String),
    time DateTime64(3),
    task_id String,
    slave_id String,
    total Int64,
    success Int64,
    failed Int64,
    qps Float64,
    p50_ms Float64,
    p90_ms Float64,
    p95_ms Float64,
    p99_ms Float64,
    status_codes String,
    error_types String
)
ENGINE = MergeTree
PARTITION BY toYYYYMM(time)
ORDER BY (run_id, time, node_id)
TTL toDateTime(time) + INTERVAL 180 DAY;
```

Kafka 接入可用 ClickHouse 的 Kafka 引擎表 + 物化视图，把 `data` 拆列；也可以由消费者写入字段名与上面的 `data` 一一对应即可

### 8.4 常用查询

```sql
-- 按接口看 P95/P99 与错误率
SELECT
    api_name,
    quantile(0.95)(duration_ms) AS p95,
    quantile(0.99)(duration_ms) AS p99,
    countIf(success = 0) / count() AS err_rate
FROM go_stress_request
WHERE run_id = '538393102122094592'
GROUP BY api_name
ORDER BY p95 DESC;

-- 慢请求定位到 trace
SELECT time, api_name, duration_ms, status_code, trace_id, server_trace_id
FROM go_stress_request
WHERE run_id = '...' AND duration_ms > 800
ORDER BY duration_ms DESC
LIMIT 50;

-- 每秒实际到达率
SELECT toStartOfSecond(time) AS t, sum(total) AS qps
FROM go_stress_window
WHERE run_id = '...'
GROUP BY t
ORDER BY t;
```

有了明细，报告里的「P99 800ms」就能落到具体 URL、状态码、trace_id 和响应体，而不是一个数字

### 本机开销：变量解析与内存明细

压测端的 CPU 与内存也会成为瓶颈，两个可调项：

- **变量模板解析**：同一段模板只解析一次并缓存（单条 ≤8KB，上限 2048 条）把变化部分交给变量或函数，例如 `{"id":"{{randomInt 1 100}}","ts":{{unix}}}`；若整段请求体每请求都不同，缓存无效、退化为每次解析
- **内存明细上限**：`memory` 模式默认保留最近 10 万条，明细响应体默认截断到 256KB，超限丢最旧并在日志提示一次用 `GO_STRESS_MAX_DETAILS`（0 不限）与 `GO_STRESS_MAX_DETAIL_BODY`（0 不截断）按机器内存调整；聚合指标不受影响

同机同场景实测（100 并发 × 800 请求，本地 testserver）：变量解析优化前后 QPS 约 3.5 万 → 7.8 万，平均延迟 2.10ms → 1.18ms

---

## 9. 门禁与报告

```yaml
thresholds:
  http_req_duration: ["p(95)<300", "p(99)<800"]
  http_req_failed: ["rate<0.001"]
```

- 通过 → 退出码 `0`
- 未通过 → 退出码 `99` + `junit.xml`，CI 直接标红
- 执行失败 → 退出码 `1`

报告产物：

```
stress-report/<时间戳>/     # 单机：index.html + report.json + junit.xml
runs/<run_id>/              # 分布式：index.html + report.json + manifest.json + junit.xml
```

把 `junit.xml` 交给 CI，把 `index.html` 交给需要查看的人，把 `report.json` 归档做跨版本对比

---

## 10. 十个常见误区

1. 把并发数当 QPS：并发是水位，QPS 是结果
2. 不预检直接上量：目标不通，压出来的全是错误
3. 一万次请求同一个账号：缓存/限流把结论带偏
4. 只看平均值：P99 才是用户投诉的来源
5. 只压一个接口：真实流量是混合的
6. 压测机与被测机同机：CPU/网络互相抢，数据不可信
7. 短跑外推容量：内存泄漏、连接堆积、GC 恶化都看不出来
8. 生成器打满还下结论：先看 expected vs achieved
9. 不做基线对比：没有基线，「快/慢」都是感觉
10. 不归档报告：下次回归时没有参照物

---

## 11. 一页检查清单

**发压前**

- [ ] 目标、QPS、延迟 SLO、错误率阈值都写下来了
- [ ] `go-stress plan` 通过，目标连通
- [ ] 数据量 ≥ 并发 × 循环，账号/租户已打散
- [ ] 压测机与被测机分离，压测机 CPU/网卡有余量
- [ ] 报告目录、Kafka/CH 链路已就绪

**发压中**

- [ ] `go_stress_run_expected_qps` 与 `go_stress_run_qps` 缺口 < 5%
- [ ] 压测机 CPU < 70%
- [ ] 错误率与状态码分布正常
- [ ] 服务端与中间件指标同步观察

**结束后**

- [ ] 成功率、QPS、P95/P99 与 SLO 对照
- [ ] 错误分类有结论
- [ ] 与基线对比，给出「变好/变差/持平」
- [ ] 报告与 manifest 归档，JUnit 进 CI
- [ ] 容量结论写成「在 X QPS 下 P99 < Y」，而不是「大概能扛」

---

## 12. 复现模板

```bash
# 冒烟
go-stress -config bench.yaml -c 10 -n 100 -no-wait

# 基线（10 分钟）
go-stress -config bench.yaml -no-wait -report-prefix baseline

# 爬坡（找拐点）
go-stress -config ramp.yaml -no-wait -report-prefix ramp

# 长稳（2 小时）+ Kafka 明细
go-stress -config soak.yaml -no-wait -report-prefix soak \
  -out 'kafka://kafka-1:9092/go-stress-events?detail=failed'

# 分布式（20 个 Slave）
docker compose up -d --scale slave=20
```

相关文档：

- [快速开始](getting-started.md)
- [负载形态](load-profile.md)
- [存储与报告](../operations/reports.md)
- [分布式模式](../architecture/distributed.md)
- [配置文件](config.md)
