# 存储与报告

本页说明单机与分布式的报告产物、指标口径、诊断字段、基线与多轮对比、达标线与结果投递
调度与任务 API 见 [分布式压测专题](../architecture/distributed.md)，存储实现见 [存储架构](../architecture/storage.md)

## 产物地图

| 场景 | 目录 | 入口 | 主要产物 |
| --- | --- | --- | --- |
| 单机 / CI | `<report-prefix>/<unix秒>/`，默认 `stress-report/<unix秒>/` | `index.html` 加载 `report.json` | `report.json`、`report.css`、`report.js`、`report_actions.js`、`report.md`、`report.docx`、`report.pdf`、`junit.xml`（配置 thresholds 时） |
| 分布式 | `<ARTIFACT_DIR>/<run_id>/`，默认 `runs/<run_id>/` | `/runs/<run_id>/index.html` 加载 `report.json` | `report.json`、`manifest.json`、`report.md`、`report.docx`、`report.pdf`、`junit.xml`、`report.css`、`report.js`、`report_actions.js` |
| 交付级导出 | 分布式 run 目录 | `GET /api/v1/report/export`（Markdown / docx / pdf / both） | 按格式返回内容，或写入 `report.md`、`report.docx`、`report.pdf` 并返回下载地址 |

- 单机明细存储也在 `<report-prefix>/<时间戳>/` 下：`details.db`（sqlite）或 `badger/`（badger），时间戳目录按开始压测时刻创建，可能与报告目录不同
- 单机与分布式的入口 JSON 统一为 `report.json`，页面由 `report.js` 加载；需由静态服务或同目录打开，单独拷贝 `index.html` 会因缺少 JSON/JS 空白
- 单机常用参数：`-no-wait` 结束即退（CI）、`-no-report` 不落报告、`-report-prefix` 改前缀、`-storage memory|sqlite|badger`、`-baseline` 基线、`-realtime-port` 实时端口（默认 8088）

```bash
go-stress -config smoke.yaml -no-wait
go-stress -config smoke.yaml -storage badger -report-prefix perf/20260501
```

## 指标口径

字段定义在 `pkg/statistics/report.go`：

| 分组 | 字段与说明 |
| --- | --- |
| 请求计数 | `total_requests`、`success_requests`、`failed_requests`、`skipped_requests` |
| 成功率 | `success_rate`，百分比 0-100 |
| 延迟 | `total_time`、`min_latency`、`max_latency`、`avg_latency`、`p50/p90/p95/p99_latency` |
| 速率 | `qps`，累计请求数 / 总耗时 |
| 维度 | `status_codes`、`errors`（原始错误）、`error_groups`（归一化错误）、`api_stats`、`timeseries`、`hook` |
| 诊断与判定 | `failure_samples`、`thresholds`、`goal`、`baseline` |
| 元信息 | `run_id`、`protocol`、`concurrency`、`total_reqs`、`run_mode` |

延迟分位使用定长 HDR 风格直方图（`pkg/statistics/histogram.go`）：34 个数量级 × 256 子桶，恒定约 70KB、热路径无锁；相对误差 ≤ 1/128 ≈ 0.78%，取桶上界不低报；1 微秒以下精确，超大值归入最大桶而非丢弃

分布式合并口径（`internal/distributed/master/aggregator.go`）：

| 指标 | 合并规则 |
| --- | --- |
| 请求数、状态码、错误计数 | 各 Slave、各窗口求和 |
| 平均延迟、API 平均延迟 | 按各自请求数加权平均 |
| 最大延迟、P50/P90/P95/P99（整体与接口级） | 各窗口上报延迟直方图桶（整体 `latency_buckets`、接口级 `latency_histogram` 稀疏桶），跨窗口、跨 Slave 逐桶累加后按合并分布重算（与单机同一套 HDR 分桶，误差 ≤ 0.78%）；缺少直方图时退回取各 Slave / 各窗口最大值 |
| QPS | 用累计请求数重新除以总耗时，不做简单相加 |

Slave 每秒上报必须携带完整延迟维度（avg / min / max / P50 / P90 / P95 / P99）与 `latency_buckets` 直方图桶，Master 在 `ReportStats` 入口逐字段转换后再聚合，任一字段缺失都会让报告对应分位恒为 0；聚合快照会剥离直方图桶，接口响应只保留计算后的分位值

## 失败诊断

| 字段 | 规则 |
| --- | --- |
| `error_groups` | UUID 与 ≥12 位十六进制串替换为 `<id>`、数字替换为 `<n>`、连续空白合并；按命中数取前 20 组，保留 `pattern`、`count`、`example` |
| `errors` | 原始错误消息计数，保留完整信息不归一化 |
| `failure_samples` | 环形缓冲保留最近 20 条失败样本；`body`、`response_body` 各截断 512 字节；`curl` 基于未截断原始请求生成 |

排查顺序：先用 `error_groups` 判断问题类别，再用 `failure_samples.curl` 复现；全量明细查存储或 Kafka 下游

## 基线对比与多轮对比

单机基线：

```bash
go-stress -config smoke.yaml -baseline runs/prev/report.json -no-wait
```

- 只读取 `report.json` 汇总口径，不碰明细
- 对比成功率、QPS、平均耗时、P50、P90、P95、P99；变化绝对值小于 1% 视为持平
- 成功率与 QPS 越大越好，延迟越小越好，超过容差且变差才标记 `regressed: true`
- 基线请求数与本次请求数差距过大时结论需打折看，记录在 `baseline_requests` / `current_requests`

分布式多轮对比：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/report-compare?run_ids=<a>&run_ids=<b>` | 重复 `run_ids` 传 2 个及以上 |
| POST | `/api/v1/report-compare` | Body `{"runs":[{"run_id":"a","label":"基线","version":"v1","environment":"prod"},{"run_id":"b","label":"本次"}]}` |

- 读取每个 run 目录的 `report.json`，少于 2 个 run 返回 400，run 不存在或过期返回 404，返回结构化对比与 Markdown
- 旧接口 `/api/v1/runs/{run_id}/compare` 已不存在，统一使用 `/api/v1/report-compare`

## 达标线与 JUnit

```yaml
thresholds:
  http_req_duration: ["p(95)<500"]
  http_req_failed: ["rate<0.01"]
```

- 支持指标：`http_req_duration`（p50/p90/p95/p99/avg/min/max，毫秒）、`http_req_failed` / `http_req_success` / `checks`（rate，0-1）、`http_reqs`（count/rate）、`qps`（rate）
- `thresholds[]` 逐条记录 `metric`、`condition`、`actual`、`passed`；非法表达式按未通过返回，不静默忽略
- `goal.status` 为 `met` / `unmet` / `skipped`，未配置 thresholds 时为 `skipped`
- 退出码：全部达标 0，未达标 99，执行失败 1；配置 thresholds 时才生成 `junit.xml`

```bash
go-stress -config test.yaml -no-wait
echo $?   # 0 通过；99 未达标；1 执行失败
```

## 分布式报告

- 任务终态（`completed` / `failed` / `stopped`）后延迟 8 秒生成报告，等待最后的统计窗口；打开页面或调用报告接口触发 `EnsureFinalized`，5 秒节流内复用产物
- 无统计数据时报告接口返回 `FailedPrecondition`（HTTP 400），页面提示「暂无统计数据」
- `manifest.json` 包含：`run_id`、`spec_hash`、`binary_version`、`protocol`、`target`、`concurrency`、`slaves`、`state`、`started_at`、`completed_at`、`generated_at`、`goal`

| 接口 | 用途 |
| --- | --- |
| `GET /api/v1/tasks/{task_id}/report` | 摘要与产物地址：`report_url`、`generated_at`、`summary`、`artifacts{html,json,junit,manifest}` |
| `GET /api/v1/runs` / `GET /api/v1/runs/{run_id}` | 运行历史与单轮详情 |
| `GET /runs/<run_id>/<file>` | 匿名访问静态产物与报告页 |
| `GET /api/v1/report/export` | 导出 Markdown / docx / pdf 交付级报告 |
| `GET\|POST /api/v1/report-compare` | 多轮对比 |

- 产物始终落 `GO_STRESS_ARTIFACT_DIR/<run_id>/`；Run 记录配置 `GO_STRESS_DATABASE_URL` 时落 PostgreSQL，否则仅 Master 内存
- `GO_STRESS_REPORT_RETENTION` 默认 168h（7 天），每 30 分钟清理过期 Run 记录、产物目录与聚合数据

## Prometheus 指标

Master 分布式指标（HTTP 8080 `/metrics`）：

| 指标 | 类型 | 标签 | 说明 |
| --- | --- | --- | --- |
| `go_stress_slaves_total` | gauge | `state=AGENT_STATE_IDLE\|RUNNING\|OFFLINE\|ERROR` | 按状态统计节点数，BUSY 归入 RUNNING |
| `go_stress_slave_heartbeat_age_seconds` | gauge | `slave_id`、`region` | 距上次心跳秒数 |
| `go_stress_tasks_total` | gauge | `state=pending\|running\|completed\|failed\|stopped` | 任务队列各状态数量 |
| `go_stress_run_requests_total` / `run_success_total` / `run_failed_total` | counter | `run_id` | 单 run 累计请求、成功、失败 |
| `go_stress_run_qps` | gauge | `run_id` | 平均到达率 |
| `go_stress_run_latency_seconds` | gauge | `run_id`、`quantile=0.5\|0.9\|0.95\|0.99` | 延迟分位，单位秒 |
| `go_stress_run_info` | gauge | `run_id`、`state`、`protocol`、`target`、`spec_hash`，恒为 1 | 元信息，供 Grafana join |
| `go_stress_run_expected_qps` | gauge | `run_id` | 配置的目标速率 |
| `go_stress_output_produced_total` / `failed_total` / `dropped_total` | counter | `sink` | 投递成功 / 失败 / 队列满丢弃 |

- 运行时指标（未采集时省略）：MCP `go_stress_mcp_up/tools/mcp_tool_calls_total/mcp_tool_call_duration_seconds`、模型 `go_stress_llm_calls_total/llm_call_duration_seconds/llm_tokens_total`、助手 `go_stress_assistant_tool_calls_total/assistant_approvals_total`、知识检索 `go_stress_knowledge_retrieval_total/hits_total`、控制面 `go_stress_control_http_requests_total/control_http_request_duration_seconds`，定义在 `internal/constants/metrics.go`
- JSON 运行时快照：`GET /api/v1/observability/runtime?window=5m|15m|30m|60m`，默认 15m

单机实时报告指标（默认 `:8088/metrics`，由 `-realtime-port` / `advanced.realtime_port` 指定，`advanced.disable_realtime` 可关闭）：

| 指标 | 类型 | 标签 |
| --- | --- | --- |
| `go_stress_requests_total` / `success_total` / `failed_total` | counter | — |
| `go_stress_qps` / `go_stress_success_rate` | gauge | — |
| `go_stress_latency_seconds` | gauge | `quantile=0.5\|0.9\|0.95\|0.99`，单位秒 |
| `go_stress_threshold_passed` | gauge | `metric`、`condition`，1 通过 / 0 未通过，仅配置 thresholds 时输出 |

- 告警规则：[deploy/observability/prometheus-rules.yaml](../../deploy/observability/prometheus-rules.yaml)，覆盖到达率不足、无在线 Slave、心跳过期、错误率、达标线失败、MCP/LLM/审批/知识检索与控制面 5xx/延迟
- 看板：[deploy/observability/grafana-dashboard.json](../../deploy/observability/grafana-dashboard.json)，接入方式见 [Kubernetes 部署指南](../../DEPLOY.md#62-告警与看板)

## Kafka 投递

当前唯一内置适配器是 Kafka（`pkg/output/kafka`），ClickHouse 是下游消费端示例

| 配置字段 | 默认 | 说明 |
| --- | --- | --- |
| `outputs[].type` | 必填 | 目前仅 `kafka` |
| `brokers` / `topic` / `client_id` | — / — / 空 | Broker 列表、Topic、客户端 ID |
| `detail` | `failed` | `none` 只投窗口、`failed` 只投失败与跳过、`sample` 抽样、`all` 全量 |
| `sample_rate` | — | `detail=sample` 时生效，0-1 |
| `max_body_bytes` | 4096 | 明细中请求/响应体截断长度 |
| `queue_size` | — | 在途消息上限，满则丢弃并计数，不阻塞发压 |
| `tls` / `insecure_skip_verify` / `sasl_mechanism` / `username` / `password` | 关 / false / 空 / 空 / 空 | TLS 与 SASL（目前 plain） |

- 单机：`-out kafka://broker1:9092,broker2:9092/topic?detail=failed`（可重复）或 `outputs[]`；分布式：Master 通过 `GO_STRESS_OUTPUT` 只投窗口，明细由各 Slave 按任务配置 `outputs` 投递
- 统一信封 `schema=go_stress.v1`，`type` 为 `run_started`、`run_finished`、`window`、`request`，带 `run_id`、`node_id`、`source`、`time`、`data`
- 多输出包成 Fanout，单个适配器失败不影响其他适配器；消息格式与下游示例见 [压测最佳实践](../guides/playbook.md)
- 扩展适配器：在 `pkg/output/<name>/` 实现 `output.Sink`（`Name`/`Emit`/`ShouldDetail`/`Close`/`Stats`），`init()` 中 `output.Register`，在 `pkg/output/all/all.go` 加 blank import，并在 `internal/config/output.go` 放开类型校验；接口见 `pkg/output/output.go`

## 存储模式

| 模式 | 参数 | 落盘位置 | 要点 |
| --- | --- | --- | --- |
| memory | `-storage memory`（默认） | 不落盘 | 明细默认保留最近 2 万条（`GO_STRESS_MAX_DETAILS` 可调），超限裁剪旧数据，进程退出即失 |
| sqlite | `-storage sqlite` | `<report-prefix>/<时间戳>/details.db` | 需要 CGO；`CGO_ENABLED=0` 时使用桩实现并提示改用 badger |
| badger | `-storage badger` | `<report-prefix>/<时间戳>/badger/` | 纯 Go LSM-Tree，适合海量明细与静态构建 |

更多存储行为见 [存储架构](../architecture/storage.md)

## 排障

| 现象 | 排查方向 |
| --- | --- |
| 报告页空白或无图表 | 从同目录或 `/runs/<run_id>/index.html` 打开，确认 `report.json` 与 `report.js` 可访问 |
| 报告接口 400 | 任务尚无统计数据，`FailedPrecondition`；等首个统计窗口后再查 |
| 报告对比 404 | `run_id` 不存在或产物已过保留期；对比至少需要 2 个有效 run |
| 单机退出码 99 | thresholds 存在未通过项，查看 `junit.xml` 与 `report.json` 的 `goal` / `thresholds`；未配置 thresholds 不会生成 `junit.xml` |
| sqlite 启动报错 | 当前为 `CGO_ENABLED=0` 构建，改用 `-storage badger` 或用 CGO 重新构建 |
| 明细数量变少 | memory 模式达到明细上限被裁剪，或文件过期被清理；长期保留请用 Kafka 投递 |
| Kafka 投递被丢弃 | Broker 不可达或 `queue_size` 过小，查看 `go_stress_output_dropped_total` 与日志 |
| 分布式报告延迟出现 | 终态报告延迟 8 秒生成，打开页面触发重生成且有 5 秒节流，属正常现象 |
| 磁盘持续增长 | `GO_STRESS_REPORT_RETENTION` 默认 168h，清理每 30 分钟一次；检查 PVC 容量与是否多副本写入 |

## 相关文档

- [分布式压测专题](../architecture/distributed.md)
- [集群搭建手册](cluster-setup.md)
- [存储架构](../architecture/storage.md)
- [配置文件详解](../guides/config.md)
- [命令行参数](../guides/cli.md)
- [压测最佳实践](../guides/playbook.md)
- [Kubernetes 部署指南](../../DEPLOY.md)
