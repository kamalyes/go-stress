# 压测计划（Plan）

计划把多个用例按**阶段**串成流水线，支持手动与定时触发、失败重试、阶段覆盖、目标闸门与运行趋势，适合冒烟 → 全量 → 收尾这类固定流程

- 存储：配置了 PostgreSQL 时落 `ops.plans` / `ops.plan_stages` / `ops.plan_stage_cases` / `ops.plan_runs`；未接数据库时落 `<ARTIFACT_DIR>/plans/<plan_id>.json`
- 入口：控制台 `/plans`，或下方 HTTP 接口

## 🧩 概念与执行模型

| 概念 | 说明 |
|:-----|:-----|
| **计划（Plan）** | 名称、启用状态、环境、执行方式、节点范围、阶段、触发与重试、目标闸门 |
| **阶段（Stage）** | 一组用例 ID，阶段内**按顺序串行**执行；可覆盖并发 / 时长 / 请求数，可配置失败继续与阶段间等待 |
| **用例引用** | 只存 `case_id`，不复制用例内容；用例更新后下次运行自动生效 |
| **执行方式** | `sequential`（默认，阶段串行）/ `parallel`（阶段并行；任一阶段失败且不允许继续时取消其余阶段） |
| **运行状态** | `running`、`current_stage`、`current_case`、`last_run_at`、`next_run_at`、`last_run_ids`、`last_error`、`stage_progress`、`consecutive_failures`、`paused_reason` |

同一计划同时只允许一个实例运行；运行中的计划不能删除，需要先停止

## 📄 定义字段

```json
{
  "name": "夜间回归",
  "description": "冒烟 → 全量 → 收尾",
  "enabled": true,
  "environment": "staging",
  "execution_mode": "sequential",
  "slave_ids": [],
  "slave_region": "",
  "trigger": {
    "mode": "cron",
    "cron": "0 2 * * *",
    "retry": { "max_retries": 2, "retry_interval_seconds": 30, "backoff": true }
  },
  "goal": {
    "description": "SLO 达标",
    "criteria": { "http_req_duration": ["p(95)<300"], "http_req_failed": ["rate<0.001"] }
  },
  "stages": [
    {
      "name": "冒烟",
      "cases": ["case_xxx"],
      "concurrency": 5,
      "duration_seconds": 30,
      "continue_on_error": false,
      "pause_seconds": 10
    },
    { "name": "全量", "cases": ["case_xxx", "case_yyy"], "requests": 200000 }
  ]
}
```

### 计划

| 字段 | 类型 | 说明 |
|:-----|:-----|:-----|
| `name` | string | 必填 |
| `description` | string | 说明 |
| `folder_id` | string | 所属目录 ID，空串表示未分组；目录不存在时保存报错 |
| `enabled` | bool | 是否参与定时调度；`false` 仍可手动触发 |
| `environment` | string | 执行时套用的环境名 |
| `execution_mode` | string | `sequential`（默认）/ `parallel`（兼容别名 `serial`） |
| `slave_ids` | string[] | 指定执行节点；非空时优先于 `slave_region` 并清空区域 |
| `slave_region` | string | 指定执行区域 |
| `stages` | array | 1–50 个阶段 |
| `trigger` | object | 触发与重试策略 |
| `goal` | object | 目标闸门：`description`、`criteria`（指标 → 达标表达式列表）与最近判定 `status` / `summary` / `evaluated_at`；空标准视为未配置 |
| `created_at` / `updated_at` | time | 服务端维护 |
| `last_run_at` / `next_run_at` | time | 最近运行与下次计划触发时间 |
| `last_run_ids` | string[] | 最近 20 个任务 ID |
| `running` / `current_stage` / `current_case` / `last_error` / `stage_progress` / `consecutive_failures` / `paused_reason` | — | 运行状态，由服务端维护，保存定义时不接受外部写入 |

### 触发方式（`trigger.mode`）

| mode | 必填字段 | 行为 |
|:-----|:---------|:-----|
| `manual`（默认） | - | 仅手动触发 |
| `interval` | `interval_seconds` ≥ 10 | 按上次运行时间 + 间隔触发 |
| `cron` | `cron` 5 段表达式（分 时 日 月 周） | 支持 `*`、数值、`a-b`、`/步长`、逗号列表；日与周同时限定时按「或」语义 |
| `once` | `run_at` | 到点执行一次，已触发后不再触发 |
| `hourly` | - | 每个整点触发 |
| `daily` | 可选 `run_at`（时分，默认 00:00） | 每天固定时刻触发 |
| `weekly` | 可选 `run_at`（时分，默认 00:00） | 每周一固定时刻触发 |

调度按 `last_run_at` 计算下次触发（从未跑过以 `created_at` 为起点），Master 重启不漏跑；停用只约束自动调度，手动触发始终可用

### 失败重试与自动暂停

| 字段 | 范围 | 说明 |
|:-----|:-----|:-----|
| `trigger.retry.max_retries` | 0–5 | 失败后最多重试次数，默认 0 |
| `trigger.retry.retry_interval_seconds` | 0–300 | 重试基础间隔，留空取 30s |
| `trigger.retry.backoff` | bool | 开启后间隔逐次翻倍，封顶 300s |

- 只有最终失败才累计 `consecutive_failures`；成功后清零 `consecutive_failures` 与 `paused_reason`
- 非 `manual` 计划连续失败达到 3 次自动置 `enabled=false` 并写入 `paused_reason`
- 用户停止不计入连续失败

### 阶段（`stages[]`）

| 字段 | 类型 | 说明 |
|:-----|:-----|:-----|
| `name` | string | 留空自动补成「阶段 N」 |
| `cases` | string[] | 必填，用例 ID 按声明顺序执行；自动去重、忽略空值 |
| `concurrency` | uint64 | 覆盖用例并发，留空沿用用例 |
| `requests` | uint64 | 覆盖请求数，**优先于时长**；给出后会清零时长 |
| `duration_seconds` | int | 覆盖用例时长，留空沿用用例 |
| `continue_on_error` | bool | 用例失败后是否继续；默认 `false`，失败立即中止当前阶段/计划 |
| `pause_seconds` | int | 阶段结束后等待时间，再进入下一阶段 |

保存时校验：用例必须存在、阶段非空且 ≤50、时长与等待非负、cron/run_at/retry 合法、目标表达式合法

### 目标闸门

- `goal.criteria` 复用 [达标线](config.md#达标线slo-门禁) 的「指标 → 表达式列表」语法，保存时即校验
- 执行时并入每个用例的 `thresholds`，用例达标结果向上汇聚
- 执行器最终未失败且未被停止时 `goal.status=met`；任一阶段中止或计划被停止时 `unmet`，`summary` 记录原因
- 每次计划结束会向通知中心写入成功 / 停止 / 失败记录

## 🔌 HTTP 接口

| 方法 | 路径 | 说明 |
|:-----|:-----|:-----|
| GET | `/api/v1/plans` | 列表，附带 `base_dir` 与 `database` 标记 |
| POST | `/api/v1/plans` | 新建 |
| GET | `/api/v1/plans/{id}` | 详情，`runs` 带最近任务状态与报告地址 |
| PUT | `/api/v1/plans/{id}` | 保存定义（不动运行状态字段） |
| DELETE | `/api/v1/plans/{id}` | 删除；运行中需先停止 |
| POST | `/api/v1/plans/{id}/run` | 手动触发，异步执行 |
| POST | `/api/v1/plans/{id}/stop` | 停止运行中的实例及其任务 |
| GET | `/api/v1/plans/trend?plan_id=&limit=` | 最近运行趋势，默认 `limit=20`，读取各任务 `report.json` 汇总成功率 / QPS / P95 / P99 / top_errors |

```bash
curl -X POST http://master:8080/api/v1/plans -H 'Content-Type: application/json' -d @plan.json
curl -X POST http://master:8080/api/v1/plans/<plan_id>/run
curl http://master:8080/api/v1/plans/<plan_id>
curl 'http://master:8080/api/v1/plans/trend?plan_id=<plan_id>&limit=10'
curl -X POST http://master:8080/api/v1/plans/<plan_id>/stop
```

任务会带上来源元信息，便于在任务详情追溯：`case_id` / `case_name` / `plan_id` / `plan_name` / `plan_stage`

## ⚠️ 边界与排障

| 现象 | 原因与处理 |
|:-----|:-----------|
| 触发返回「计划正在运行中」 | 同一计划只允许一个实例，等待结束或调用 stop |
| 计划跑一半停止且 `last_error` 有值 | 阶段默认失败即中止；确认可接受后给阶段开 `continue_on_error`，或修复用例后重跑 |
| 定时计划到点没跑 | 检查 `enabled`、触发字段范围以及 Master 是否在线 |
| 计划被自动暂停 | `consecutive_failures` 达到 3 且 `paused_reason` 有说明；修复后重新启用 |
| 目标状态一直不是 `met` | 检查 `goal.criteria` 是否写错指标或表达式、是否被手工停止 |
| Master 重启后显示未运行 | 启动时会把残留运行状态归零，等待重新触发即可 |
| 删除计划失败 | 运行中的计划需先停止 |

计划不替代用例库：凭证与连接仍由用例引用（`{{env "X"}}` 或 `connections`），构建任务时注入

## 相关文档

- [分布式压测](../architecture/distributed.md) — Master/Slave 职责、任务下发、用例库与凭证库
- [配置文件详解](config.md) — 用例自身字段与达标线语法
- [存储与报告](../operations/reports.md) — 每次运行产出的报告与对比
