# 压测计划（Plan）

一轮完整的容量验证往往不是「一份配置跑一次」：先小并发冒烟，再全量压，最后收尾验证；有时还要每天固定跑一遍压测计划把多个用例按**阶段**串成流水线，手动触发或按间隔自动触发，不必守着一份份点「试跑」

> 计划属于分布式 Master 的能力：定义与运行状态落在 `<ARTIFACT_DIR>/plans/<plan_id>.json`，控制台入口是侧栏「压测」分组下的**压测计划**（`/plans`）

---

## 🧩 概念

| 概念 | 说明 |
|:-----|:-----|
| **计划（Plan）** | 一份 JSON：名称、启用状态、触发方式、若干阶段 |
| **阶段（Stage）** | 一组用例 ID，阶段内**串行**执行；可覆盖并发 / 时长 / 请求数 |
| **触发（Trigger）** | `manual` 只在控制台手动触发；`interval` 由 Master 调度器按 `interval_seconds` 到点触发 |
| **运行状态** | `running`、`current_stage`、`current_case`、`last_run_at`、`last_run_ids`、`last_error` |

关键取舍：**计划只存用例 ID，不复制用例内容**用例提交新版本后，下一次运行自动用上新配置，不会出现「计划里留着旧副本」的漂移

---

## 🖥️ 控制台用法

1. 进入 **压测计划 → 新建计划**（宽弹窗，左侧选已有用例、右侧是执行顺序）
2. 每个阶段：
   - 从「可选用例」勾选，勾选顺序即执行顺序，可上移 / 下移 / 移出
   - 覆盖项留空 ⇒ 沿用用例自身配置；`请求数` 优先于 `时长`，两者都空则按用例配置跑
   - `用例失败后继续下一阶段` 对应 `continue_on_error`
   - `阶段结束等待` 对应 `pause_seconds`，用于等系统回到稳态再继续
3. 触发方式选 `手动` 或 `间隔`（最小 10 秒）；勾选「保存后立即运行」可省一次点击
4. 列表里直接**运行 / 停止 / 编辑 / 删除**：
   - 运行中会显示当前阶段与当前用例，列表在运行期间自动加快刷新
   - 「最近运行」可点进任务详情，看当次报告
   - 运行中的计划不能删除，需要先停止

触发方式为 `interval` 但 `enabled=false` 时，计划不会自动跑，仍然可以手动触发——`enabled` 只约束定时调度

---

## 📄 定义字段

```json
{
  "name": "夜间回归",
  "description": "每天一次：冒烟 → 全量 → 收尾",
  "enabled": true,
  "trigger": { "mode": "interval", "interval_seconds": 86400 },
  "stages": [
    {
      "name": "冒烟",
      "cases": ["case_xxx"],
      "concurrency": 5,
      "duration_seconds": 30,
      "continue_on_error": false,
      "pause_seconds": 10
    },
    {
      "name": "全量",
      "cases": ["case_xxx", "case_yyy"],
      "requests": 200000,
      "pause_seconds": 0
    }
  ]
}
```

### 计划

| 字段 | 类型 | 说明 |
|:-----|:-----|:-----|
| `name` | string | 必填，计划名称 |
| `description` | string | 说明，列表里作为副标题展示 |
| `enabled` | bool | 是否参与定时调度；手动触发不受影响 |
| `trigger` | object | 触发方式，见下表 |
| `stages` | array | 至少 1 个，最多 50 个 |
| `created_at` / `updated_at` / `last_run_at` | time | 由服务端维护 |
| `last_run_ids` | string[] | 最近 20 个任务 ID，只保留最近的一批 |
| `running` / `current_stage` / `current_case` / `last_error` | — | 运行状态，由服务端维护，保存定义时不接受外部写入 |

### 触发方式

| 字段 | 取值 | 说明 |
|:-----|:-----|:-----|
| `mode` | `manual` / `interval` | 留空按 `manual` 处理 |
| `interval_seconds` | int | `interval` 模式必填，最小 10 秒 |

调度按 `last_run_at` 计算下一次到点时间（从未跑过时以创建时间为起点），因此 Master 重启不会漏跑，也不会因为进程生命周期重置而连跑

### 阶段

| 字段 | 类型 | 说明 |
|:-----|:-----|:-----|
| `name` | string | 留空自动补成「阶段 N」 |
| `cases` | string[] | 必填，用例 ID 列表，按声明顺序执行；重复项自动去重 |
| `concurrency` | uint64 | 覆盖用例并发，留空沿用用例 |
| `duration_seconds` | int | 覆盖用例时长，留空沿用用例 |
| `requests` | uint64 | 覆盖请求数，**优先于时长** |
| `continue_on_error` | bool | 用例失败后是否继续；默认 `false`，即失败立即中止整个计划 |
| `pause_seconds` | int | 阶段结束后等待多久进入下一阶段 |

保存时会校验：引用的用例必须存在、阶段不能为空、时长与等待不能为负、阶段数不超过 50

---

## 🔌 HTTP 接口

| 方法 | 路径 | 说明 |
|:-----|:-----|:-----|
| GET | `/api/v1/plans` | 列出全部计划，附带 `base_dir` |
| POST | `/api/v1/plans` | 新建计划 |
| GET | `/api/v1/plans/{id}` | 详情，`runs` 字段带最近任务的状态与报告地址 |
| PUT | `/api/v1/plans/{id}` | 保存定义（不动运行状态字段） |
| DELETE | `/api/v1/plans/{id}` | 删除；运行中返回 400，需先停止 |
| POST | `/api/v1/plans/{id}/run` | 手动触发一次，异步执行、立即返回 202 |
| POST | `/api/v1/plans/{id}/stop` | 停止正在运行的实例，会一并停掉在跑的任务 |

```bash
# 新建
curl -X POST http://master:8080/api/v1/plans \
  -H 'Content-Type: application/json' \
  -d @plan.json

# 触发与查看
curl -X POST http://master:8080/api/v1/plans/<plan_id>/run
curl http://master:8080/api/v1/plans/<plan_id>

# 停止
curl -X POST http://master:8080/api/v1/plans/<plan_id>/stop
```

计划运行时会给任务打上元信息，便于在任务详情里追溯来源：

```
case_id / case_name / plan_id / plan_name / plan_stage
```

---

## ⚠️ 边界与排障

| 现象 | 原因与处理 |
|:-----|:-----------|
| 触发返回「计划正在运行中」 | 同一计划同时只允许一个实例；先等结束或调用 stop |
| 计划跑一半就停了，`last_error` 有值 | 阶段默认失败即中止；确认是数据问题后可开 `continue_on_error`，或修复用例后重跑 |
| 定时计划到点没跑 | 检查 `enabled`、`interval_seconds`（最小 10 秒）以及 Master 是否在线 |
| 计划列表显示「上次失败」 | 悬停/查看 `last_error`；它是最后一次失败原因，重新运行成功后会被清空 |
| Master 重启后看不到「运行中」 | 重启时会把残留的运行状态归零：进程已退出，不可能还有实例在跑 |
| 删除计划提示失败 | 运行中的计划需要先停止 |

计划不替代用例库：用例仍然是唯一的内容载体，计划负责**顺序、覆盖与节奏**凭证与连接信息照旧由用例引用（`{{env "X"}}` 或 `connections`），在构建任务时由 Master 注入

---

## 相关文档

- [分布式压测](../architecture/distributed.md) — Master/Slave 职责、任务下发、用例库与凭证库
- [配置文件详解](config.md) — 用例自身的字段（计划覆盖的就是这些字段）
- [存储与报告](../operations/reports.md) — 计划里每次运行产出的报告与对比
