# 存储与报告

压测结果有两种落法：**单机本地报告**与**分布式 Master 报告产物**；两者最终都能进 Prometheus / Grafana本文按「压完在哪里找、每个字段怎么读」组织

---

## 🗂️ 产物地图

| 场景 | 目录 | 入口文件 | 额外产物 |
|:-----|:-----|:---------|:---------|
| 单机（`-config` / `-url`） | `stress-report/<时间戳>/` | `index.html` | `index.json`、`junit.xml`（有 thresholds 时） |
| 分布式（Master） | `runs/<run_id>/` | `index.html` | `report.json`、`manifest.json`、`junit.xml` |
| CI | 同上 | `junit.xml` 交给 CI 展示 | 退出码 `99` 表示未达标 |

目录前缀可用 `-report-prefix` 改；分布式产物根目录由 `GO_STRESS_ARTIFACT_DIR` 指定（默认 `runs`）

---

## 📄 单机报告

```bash
go-stress -config smoke.yaml -no-wait
```

```
stress-report/1793643781/
├── index.html      # 打开这个看图表
├── index.json      # 指标与请求明细
├── report.css
├── report.js
├── report_actions.js
└── junit.xml       # 配置了 thresholds 才有
```

`index.html` 会自动加载同目录的 `index.json`；直接双击打开即可，不需要起服务报告包含：

- 基础统计：总请求 / 成功 / 失败 / 跳过 / 成功率
- 延迟：最小、最大、平均、P50 / P90 / P95 / P99
- QPS 与传输数据量
- 状态码分布、错误信息 Top N、归一化错误分组、最近 20 条失败样本
- 按 API 聚合的汇总表（多接口场景）
- 秒级时序曲线（本次压测的 QPS 与延迟走势）
- 请求明细（默认抽样最近 2000 条，全量可用存储模式查询）

### 指标口径

| 指标 | 口径 |
|:-----|:-----|
| 总请求 / 成功 / 失败 / 跳过 | 精确计数，原子累加 |
| 最小 / 最大 / 平均耗时 | 精确值 |
| P50 / P90 / P95 / P99 | 分桶直方图，相对误差 ≤ 0.78%，取桶上界因此不会低报 |
| QPS | 总请求数 ÷ 总耗时 |
| 秒级时序 | 每秒对直方图差分采样，超长压测自动合并窗口，内存恒定 |

延迟分布用定长直方图而非逐条记录：内存约 70KB 与请求数无关，记录一次只是一条原子自增

---

## 🔎 失败诊断与基线对比

报告不只回答「失败率多少」，还要能回答「失败长什么样」以及「这次是不是比上次差」这三块内容都在 `report.json` 里，HTML 报告与终端摘要同步展示

### 失败样本 `failure_samples`

失败请求会留存最近 **20 条**（环形缓冲，只保留最新的），每条包含：

| 字段 | 说明 |
|:-----|:-----|
| `method` / `url` | 失败请求本身 |
| `status_code` / `duration` | 状态码与耗时 |
| `error_msg` | 可读错误消息（不保留底层 error 对象与调用栈） |
| `body` / `response_body` | 请求与响应报文，各自裁剪到 512 字节 |

样本是给「看一眼就能定位」用的：几十万条失败里翻不出规律，最近二十条通常足够看到状态码、错误措辞与返回体的样子需要完整明细时仍走存储（`sqlite` / `badger`）或 Kafka 明细投递

### 错误分组 `error_groups`

原始 `errors` 按**完整消息**计数，于是 `connect to 10.0.0.1:80: timeout` 与 `connect to 10.0.0.2:81: timeout` 会被当成两条不同错误，一百台机器就是一百行报告会把消息里的易变部分归一化后再聚合：

- UUID、长十六进制串 → `<id>`
- 整数与浮点（含 `timeout after 3s`、`12ms` 这类写法里的数字）→ `<num>`
- 连续空白 → 单个空格

分组结果保留 `pattern`、命中次数 `count` 与组内出现最多的一条原始消息 `example`，最多展示 20 组。归一化只抹掉「每次都不同」的部分，保留错误类型与措辞——过度合并比不聚合更误导

### 基线对比 `baseline`

```bash
go-stress -config bench.yaml -no-wait -baseline runs/prev/report.json
```

- 只读基线 `report.json` 的汇总口径（成功率 / QPS / 平均与各分位延迟 / 总耗时），不碰明细
- 每项给出基线值、本次值、差值与百分比；变化小于 **1%** 视为持平，只有明确变差才标 `regressed`
- 同时记录两侧请求数：两边量级差太多时，结论要打折看
- 分布式侧对应 `GET /api/v1/runs/{run_id}/compare?baseline=<run_id>`

---

## 🧪 达标线与 JUnit

```yaml
thresholds:
  http_req_duration: ["p(95)<300"]
  http_req_failed: ["rate<0.001"]
```

- 全部通过 → 退出码 `0`
- 任一条未通过 → 退出码 `99`，并生成 `junit.xml`
- 表达式非法或指标名写错 → 按未通过处理，不会被静默忽略

`junit.xml` 是标准 JUnit 格式，GitHub Actions / GitLab / Jenkins 都能直接展示为测试用例失败

---

## ☁️ 分布式报告

任务结束（完成 / 失败 / 停止）后，Master 等最后一个统计窗口到齐再生成产物：

```
runs/<run_id>/
├── index.html      # 报告页，可直接分享
├── report.json     # 汇总指标
├── manifest.json   # 配置指纹、版本、Slave 列表、时间范围
└── junit.xml       # 配置了 thresholds 才有
```

| 接口 | 用途 |
|:-----|:-----|
| `GET /api/v1/tasks/{id}/report` | 生成/返回摘要与产物地址 |
| `GET /runs/{run_id}/index.html` | 报告页面（可发链接） |
| `GET /api/v1/runs` | Run 历史 |
| `GET /api/v1/runs/{run_id}` | 单个 Run 详情 |
| `GET /api/v1/runs/{run_id}/compare?baseline=<id>` | 与基线对比 QPS / P95 / P99 / 成功率 |

`manifest.json` 记录 `spec_hash`、构建版本与 Slave 列表：两次结果对不上时，先确认配置和版本是否一致

产物默认保留 7 天，可用 `GO_STRESS_REPORT_RETENTION=72h` 调整；到期由 Master 自动清理

---

## 📈 Prometheus 指标

### 分布式（Master）

`GET /metrics`，按 run 维度输出：

| 指标 | 说明 |
|:-----|:-----|
| `go_stress_slaves_total{state}` | 各状态节点数 |
| `go_stress_slave_heartbeat_age_seconds{slave_id,region}` | 心跳延迟，>15s 可判定失联 |
| `go_stress_tasks_total{state}` | 任务数 |
| `go_stress_run_requests_total{run_id}` | 累计请求 |
| `go_stress_run_success_total` / `_failed_total` | 成功 / 失败 |
| `go_stress_run_qps{run_id}` | 实际到达率 |
| `go_stress_run_expected_qps{run_id}` | 配置的目标速率 |
| `go_stress_run_latency_seconds{run_id,quantile}` | P50 / P90 / P95 / P99（秒） |
| `go_stress_run_info{run_id,state,protocol,target,spec_hash}` | 元信息，恒为 1 |

### 单机（实时报告服务）

单机进程在实时报告端口（默认 8088）上同样提供 `/metrics`：

| 指标 | 说明 |
|:-----|:-----|
| `go_stress_requests_total` / `_success_total` / `_failed_total` | 请求计数 |
| `go_stress_qps` | 平均到达率 |
| `go_stress_success_rate` | 成功率（百分比） |
| `go_stress_latency_seconds{quantile}` | 延迟分位（秒） |
| `go_stress_threshold_passed{metric,condition}` | 达标线 1/0 |

### 接 Grafana

```bash
# 告警规则
kubectl apply -f https://github.com/kamalyes/go-stress/releases/latest/download/prometheus-rules.yaml

# 看板：Grafana → Dashboards → Import → 上传 JSON
curl -fsSL https://github.com/kamalyes/go-stress/releases/latest/download/grafana-dashboard.json -o go-stress-dashboard.json
```

看板包含：期望 vs 实际 QPS、P95/P99、错误率、节点状态、心跳延迟、任务数告警回答的是「这轮数据可不可信」：到达率不足、节点失联、失败率过高、达标线未通过

**先看 `expected_qps` 与 `qps` 的缺口**：缺口大说明压力没打上去，先扩 Slave 或提高并发，而不是下结论说系统扛不住

---

## 📤 结果投递到 Kafka（海量明细）

本地报告负责「这一轮的结论」，Kafka 负责「可追溯的明细」单机跑几千万请求时，内存与本地文件都受限制；把窗口与明细投到 Kafka，下游落 ClickHouse，跑完仍能按 run / API / trace 查任意请求

```bash
go-stress -config bench.yaml -no-wait \
  -out 'kafka://kafka-1:9092/go-stress-events?detail=failed'
```

| 内容 | 说明 |
|:-----|:-----|
| `window` | 每秒聚合：总量/成功率/P50-P99/状态码 |
| `request` | 明细：URL、状态码、耗时、错误、trace、截断后的请求/响应体 |
| `run_started` / `run_finished` | 运行元信息与达标线结论 |

默认只投失败明细（`detail=failed`），量可控；需要全量或抽样时改为 `all` / `sample`队列满会丢弃并计数，不阻塞发压，指标见 `go_stress_output_dropped_total`

完整 schema、ClickHouse 建表与查询示例见 [压测最佳实践](../guides/playbook.md#8-大规模结果本地打爆后怎么看)

### 扩展：新增输出适配器

输出层是适配器结构：核心只定义接口与注册表，Kafka 只是其中一个实现新增 ClickHouse / 文件 / HTTP 适配器时，实现 `output.Sink` 并在 `init` 注册即可，不需要改执行器：

```go
type Sink interface {
    Name() string
    Emit(ctx context.Context, rec output.Record) error
    ShouldDetail(r *statistics.RequestResult) bool
    Close(ctx context.Context) error
    Stats() output.Stats
}
```

```go
// output/clickhouse/clickhouse.go
func init() {
    output.Register("clickhouse", func(cfg config.OutputConfig, log logger.ILogger) (output.Sink, error) {
        return New(cfg, log)
    })
}
```

最后在 `output/all/all.go` 补一行 blank import，让适配器被编译进来配置里写 `outputs: [{type: clickhouse, ...}]` 即可生效；多个适配器会自动组成 Fanout，单个失败不影响其他

## 💾 存储模式

| 模式 | 速度 | 内存 | 持久化 | 需要 cgo | 适用 |
|:-----|:-----|:-----|:-------|:---------|:-----|
| `memory`（默认） | 最快 | 上限 10 万条明细 | ❌ | 否 | 短时压测、只看聚合指标 |
| `sqlite` | 快（异步批量写） | 固定 | ✅ | **是** | 需要事后 SQL 分析明细 |
| `badger` | 很快（LSM） | 固定 | ✅ | 否 | 大数据量、无 cgo 环境 |

```bash
go-stress -config smoke.yaml -storage badger
```

`CGO_ENABLED=0`（容器默认）下 `sqlite` 是桩实现，选择它会在启动时明确报错；改用 `badger` 或自行以 CGO 构建详见 [存储适配器](../architecture/storage.md)

---

## ✅ 最佳实践

1. **报告跟着场景走**：把 `stress-report/` / `runs/` 归档到制品库，别只留在压测机磁盘上
2. **达标线写进配置**，让退出码和 JUnit 成为唯一结论来源，避免“人眼看报告”
3. **长稳压测抓 `/metrics`**，短时压测看 HTML 报告；两者口径一致
4. **生产设置保留期**（`GO_STRESS_REPORT_RETENTION`），并定期清理历史产物
5. **对比而不是绝对值**：用 `/api/v1/runs/{id}/compare` 对比基线与本次，性能回归更容易被发现
