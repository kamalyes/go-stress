# 分布式压测

使用 Master/Slave 架构实现大规模分布式压测

## 架构概述

```
        Master (主节点)
            │
  ┌─────────┼─────────┐
  │         │         │
Slave 1  Slave 2  Slave 3
(肉鸡1)  (肉鸡2)  (肉鸡3)
```

### 角色说明

- **Master**：分发配置、统一调度、收集统计、生成报告
- **Slave**：执行压测、上报统计、接收控制

### 适用场景

- 超大规模压测（单机 QPS 不足）
- 分布式环境模拟（不同地域、网络）
- 多目标并发压测
- 长时间稳定性测试

## 快速开始

### 0. 最快路径：一条命令起集群（推荐）

```bash
curl -fsSL https://github.com/kamalyes/go-stress/releases/latest/download/docker-compose.yml -o docker-compose.yml
docker compose up -d --scale slave=8
```

打开 <http://localhost:8080> 创建并启动任务跑完在任务详情拿 `runs/<run_id>/index.html` 链接分享；`/metrics` 可直接被 Prometheus 抓取扩缩容只改 `--scale` 的数字

下面的手动步骤适合裸机多机，或想理解 Master/Slave 各自在做什么

### 控制台开发与外观

- 生产：`web/dist` 已随仓库提交，Go 二进制内嵌并在 `/distributed/` 托管，无需 Node
- 开发：`cd web && pnpm install && pnpm dev`（默认 `3100`，`/api` 代理到 `127.0.0.1:8080`）
- 构建：`cd web && pnpm build` 后重新 `go build`
- 外观：顶栏「外观」可配置明暗模式、侧边栏样式、布局、主色与全局字号；配置存于 localStorage，报告页（`/realtime` 与 `runs/<id>/index.html`）读取同一份配置
- 报告页模板：`statistics/report_html.go` / `report_css.go` / `report.js`，与控制台共用同一套设计令牌

### 1. 启动 Master 节点

```bash
go-stress -mode master -grpc-port 9090 -http-port 8080
```

**参数说明**：
- `-mode master`：Master 模式
- `-grpc-port`：gRPC 端口（Slave 连接）
- `-http-port`：HTTP 管理端口（控制台 / API / 报告）

> Master 不读取 `-config`：任务通过 HTTP API 或控制台提交，配置随任务下发

### 2. 启动 Slave 节点

在多台机器上启动：

```bash
# 机器 1
go-stress -mode slave \
  -master 192.168.1.100:9090 \
  -region beijing \
  -slave-id slave-bj-01 \
  -realtime-port 8088

# 机器 2
go-stress -mode slave \
  -master 192.168.1.100:9090 \
  -region shanghai \
  -slave-id slave-sh-01 \
  -realtime-port 8089

# 机器 3
go-stress -mode slave \
  -master 192.168.1.100:9090 \
  -region guangzhou \
  -slave-id slave-gz-01 \
  -realtime-port 8090
```

**参数说明**：
- `-mode slave`：Slave 模式
- `-master`：Master 地址（IP:端口）
- `-region`：区域标签（可选）
- `-slave-id`：节点 ID（可选，自动生成）
- `-realtime-port`：实时报告端口（可选，未配置时在 `8088~8187` 中自动选空闲端口）

### 3. 查看状态

访问 Master 管理界面：

```
http://master-ip:8080
```

## 工作流程

### 任务创建和执行流程

1. **Slave 注册**：Slave 连接 Master 并注册
2. **创建任务**：通过 Web 界面或 API 创建任务（状态：pending）
3. **启动任务**：手动启动任务，可选择指定 Slave 节点或区域
4. **任务分配**：Master 将任务分发给选定的 Slave
5. **执行压测**：所有 Slave 并行执行压测
6. **实时上报**：Slave 定期向 Master 上报统计
7. **汇总报告**：Master 汇总所有 Slave 的数据并生成报告

### 任务状态

- **pending**：待执行（已创建但未启动）
- **running**：运行中（正在执行）
- **completed**：已完成（执行成功）
- **failed**：失败（执行出错）
- **stopped**：已停止（用户主动停止或取消）

### Slave 选择策略

启动任务时可选择 3 种 Slave 分配策略：

#### 1. 全部节点（默认）

使用所有可用的 Slave 节点

```bash
curl -X POST http://master:8080/api/v1/tasks/{task_id}/start
```

Web 界面：选择"使用所有可用 Slave" → 点击"启动任务"

#### 2. 指定节点

手动选择特定的 Slave 节点

```bash
curl -X POST http://master:8080/api/v1/tasks/{task_id}/start \
  -H "Content-Type: application/json" \
  -d '{"slave_ids": ["slave-bj-01", "slave-sh-01"]}'
```

Web 界面：选择"指定 Slave 节点" → 勾选 Slave → 点击"启动任务"

#### 3. 按区域选择

使用指定区域的所有 Slave 节点

```bash
curl -X POST http://master:8080/api/v1/tasks/{task_id}/start \
  -H "Content-Type: application/json" \
  -d '{"slave_region": "beijing"}'
```

Web 界面：选择"按区域选择" → 选择区域 → 点击"启动任务"

### 任务重试

对于完成、失败或停止的任务，可以一键重试：

```bash
# API 方式
curl -X POST http://master:8080/api/v1/tasks/{task_id}/retry

# 响应
{
  "message": "Task retry submitted successfully",
  "new_task_id": "538393102122094592",
  "original_task_id": "538392929836863488",
  "state": "pending"
}
```

**Web 界面**：在任务列表点击"🔁 重试"按钮

**重试特性**：
- 保留原任务配置（协议、URL、并发数等）
- 自动记录重试元数据（`retry_from`、`retry_reason`）
- 支持多次重试，保持完整审计跟踪

## 任务分配策略

### 均匀分配（默认）

```yaml
concurrency: 1000
requests: 100000
```

如果有 4 个 Slave：
- 每个 Slave：250 并发，25000 请求

## 任务配置怎么下发

Master **不读取压测配置文件**：它接收「任务配置」，分片后随任务下发给 Slave配置来源有两种——控制台粘贴 YAML，或 API 提交

```yaml
protocol: http
url: https://api.example.com/users
concurrency: 1000        # 总并发，会均摊到选定的 Slave
requests: 100          # 每个并发的请求数
duration: 1m            # 与 requests 二选一，优先按时长
timeout: 10s

thresholds:
  http_req_duration: ["p(95)<300"]
  http_req_failed: ["rate<0.001"]

advanced:
  ramp_up: 60s
```

```bash
# 创建任务（不立即执行）
curl -X POST http://master:8080/api/v1/tasks \
  -H 'Content-Type: application/json' \
  -d '{"config_file":"protocol: http\nurl: https://api.example.com/users\nconcurrency: 100\nrequests: 1000"}'

# 启动；不带参数表示使用全部空闲 Slave
curl -X POST http://master:8080/api/v1/tasks/<task_id>/start
```

> `concurrency` 是总并发1000 并发、4 个 Slave 时每个 Slave 承担 250 并发，不是每个 1000

### 连接信息怎么下发（加密）

任务配置里带 `connections`（前后置处理器引用的数据源）时，Master 在**序列化下发之前**就把 `password` 与 `dsn` 加密：

- 算法 AES-256-GCM，密文形如 `enc:v1:<base64>`；同一字段重复加密不会叠加
- Slave 收到后用同一把密钥解开再交给执行器；密钥不一致会**直接报错**，不会拿着密文去连库
- 任务在 Master 侧的 `config_data` 也是密文，控制台任务详情看到的就是 `enc:v1:...`
- 密钥来自 `GO_STRESS_CONN_KEY`，**Master 与全部 Slave 必须一致**；未配置时使用内置口令并打警告

```bash
# Master
GO_STRESS_CONN_KEY=$(cat /run/secrets/conn-key) ./gs -mode master ...
# Slave（同一个值）
GO_STRESS_CONN_KEY=$(cat /run/secrets/conn-key) ./gs -mode slave ...
```

> 写成 `${ENV}` 的密码不会被加密：它本身不含秘密，由执行任务的机器用环境变量注入

### 公共数据源

控制台「数据源」页把 SQL / Redis / Kafka 连接集中存在 Master（`<ARTIFACT_DIR>/datasources.json`，文件权限 0600，密码与 DSN 加密落盘），保存前可一键试连新建压测时点「从公共数据源装配」，勾选后连接参数拷进任务配置——任务与数据源库之间没有运行时依赖，数据源改名或删除都不影响已创建的任务

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/datasources` | 列出公共数据源（返回明文，供控制台编辑与试连） |
| POST | `/api/v1/datasources` | 新增或按名称覆盖 |
| GET / DELETE | `/api/v1/datasources/{name}` | 查看 / 删除 |
| POST | `/api/v1/datasources/test` | 试连：SQL 执行 `SELECT 1`、Redis `PING`、Kafka 拉取元数据 |

### 用例库

用例库把「本地仓库里的压测配置」搬到 Master，配置上传一次即可反复预检与试跑，Master 重启不丢：

```text
<ARTIFACT_DIR>/cases/<case_id>/meta.json        用例元数据（名称、目录、标签、入口文件）
<ARTIFACT_DIR>/cases/_workspaces/<ws_id>/...    用例文件树（保留 zip / 仓库内的相对路径）
```

- **zip 上传**：整个仓库打包即可，包内多份配置会各建一个用例；`script.file: ../../scripts/sign.go` 这类相对引用在工作区里仍然成立，加载配置时脚本会被内联进任务，Slave 不需要脚本文件
- **Git 导入**：浅克隆（`--depth 1`）后按同一套规则识别配置，仅支持 https / ssh / `git@` 地址
- **从运行记录导入**：把任务里的 `config_data` 原样落成 JSON 用例，适合「跑过一轮、想固定下来」
- **识别规则**：扩展名为 yaml / yml / json 且包含 `protocol`、`apis`、`host`、`url`、`concurrency` 中至少两个字段，其余文件跳过并在导入结果里说明原因
- **预检**：与下发共用 `config.LoadFromFile`，额外提示配置里引用但 Master 进程缺失的环境变量
- **提交与历史**：一次提交同时保存内容、元数据与提交说明，生成一个完整快照（`cases/<id>/revisions/` + `revisions.json`）；可查看任意两个版本之间的统一 diff，也可回滚——回滚本身是一次新提交，历史保持线性可追溯
- **预览**：把配置解析成「将要跑什么」——接口顺序、依赖、权重、脚本引擎、变量、数据源连接、门禁，并给出最近一次试跑的报告链接

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET / POST | `/api/v1/cases` | 列出 / 新建用例 |
| GET / PUT / DELETE | `/api/v1/cases/{id}` | 详情（含内容）/ 保存 / 删除 |
| POST | `/api/v1/cases/{id}/commit` | 提交：`message` + 内容与元数据，生成版本 |
| GET | `/api/v1/cases/{id}/revisions` | 版本列表 |
| GET | `/api/v1/cases/{id}/diff?from=&to=` | 统一 diff；`to=0` 表示与当前工作副本比较 |
| POST | `/api/v1/cases/{id}/revert` | 回滚到指定版本（生成新版本，不覆盖历史） |
| POST | `/api/v1/cases/{id}/validate` | 预检：协议、目标、并发、接口数、脚本与缺失环境变量 |
| GET | `/api/v1/cases/{id}/preview` | 结构化预览 + 最近报告链接 |
| POST | `/api/v1/cases/{id}/run` | 用用例建任务，可覆盖并发 / 时长并选择立即启动 |
| POST | `/api/v1/cases/import` | multipart 上传 zip（字段 `file`，可选 `folder` / `tags`） |
| POST | `/api/v1/cases/import-git` | JSON：`url` / `ref` / `folder` / `tags` |
| POST | `/api/v1/cases/from-run` | JSON：`task_id` / `name` |

```bash
# 上传一个仓库快照
curl -F 'file=@linmi-stress.zip' -F 'folder=对话服务' \
  http://master:8080/api/v1/cases/import

# 提交一次修改并查看历史
curl -X POST http://master:8080/api/v1/cases/<case_id>/commit \
  -H 'Content-Type: application/json' \
  -d '{"message":"并发调到 40","content":"..."}'
curl http://master:8080/api/v1/cases/<case_id>/revisions
curl 'http://master:8080/api/v1/cases/<case_id>/diff?from=1&to=2'

# 预检并直接起一轮
curl -X POST http://master:8080/api/v1/cases/<case_id>/validate
curl -X POST http://master:8080/api/v1/cases/<case_id>/run \
  -H 'Content-Type: application/json' \
  -d '{"concurrency":20,"duration_seconds":60,"start":true}'
```


### 自动快照

用例库的每次写操作（新建 / 提交 / 导入 / 删除 / 回滚）之前，Master 会自动给整库留一份快照，不需要手动执行命令：

- 存储：`<ARTIFACT_DIR>/case-snapshots/`，与 `cases/` 并列，备份一个卷即可一起带走
- 去重：文件路径 + SHA-256 完全一致时跳过，连续保存不会堆出一串相同副本
- 保留：最近 20 份，超出自动清理
- 回滚：`POST /api/v1/cases/snapshots/{id}/restore`；回滚前会先把当前状态存成安全快照，误回滚还能退回来
- 控制台：用例库页面右上角「快照」，左侧列表、右侧行级 diff，可直接回滚

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/cases/snapshots` | 快照列表（按时间倒序） |
| GET | `/api/v1/cases/snapshots/{id}/diff` | 与当前用例库的差异 |
| POST | `/api/v1/cases/snapshots/{id}/restore` | 整库回滚到该快照 |

还没上传到用例库的本地配置目录，可以用 CLI 手动留底：

```bash
go-stress snapshot save -dir configs -note "抽公共基线前"
go-stress snapshot diff <id>
go-stress snapshot restore <id> -yes
```

linmi-stress 已把它封装成 `make snapshot` / `make snapshots` / `make snapshot-diff id=…` / `make snapshot-restore id=…`。

### 压测计划

计划把多个用例按阶段串成一条流水线，解决「一轮压测要按顺序跑好几份配置」的问题——不需要人工守着一份份点「试跑」：

```text
<ARTIFACT_DIR>/plans/<plan_id>.json    计划定义与最近运行状态
```

- **阶段**：每个阶段包含一组用例 ID，阶段内串行、阶段间按 `pause_seconds` 等待；`concurrency` / `duration_seconds` / `requests` 是这一阶段的覆盖值，留空则沿用用例自身配置（`requests` 优先于时长）
- **失败处理**：阶段默认遇到失败即中止整个计划；`continue_on_error: true` 时跳过失败用例继续下面的用例与阶段，失败原因写入 `last_error`
- **触发方式**：`manual` 只在控制台手动触发；`interval` 由 Master 调度器按 `interval_seconds` 到点触发（最小 10 秒），同一计划同时只允许一个实例运行
- **状态**：`running` / `current_stage` / `current_case` 实时更新，控制台据此展示进度；`last_run_ids` 保留最近 20 个任务，详情接口会带上每个任务的报告链接
- **引用而非复制**：阶段只存用例 ID，用例提交新版本后计划自动用上新配置，不会出现「计划里留着旧副本」
- **控制台**：侧栏「压测计划」页（`/plans`）可视化编辑阶段、手动触发与停止，运行中显示当前阶段与用例，最近运行可直接跳进任务详情；字段、边界与排障见 [压测计划指南](../guides/plans.md)

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET / POST | `/api/v1/plans` | 列出 / 新建计划 |
| GET / PUT / DELETE | `/api/v1/plans/{id}` | 详情（含最近运行）/ 保存 / 删除（运行中需先停止） |
| POST | `/api/v1/plans/{id}/run` | 手动触发一次（不受 `enabled` 限制） |
| POST | `/api/v1/plans/{id}/stop` | 停止正在运行的实例，会一并停掉在跑的任务 |

```bash
# 建一个「先小并发、再全量」的定时计划
curl -X POST http://master:8080/api/v1/plans \
  -H 'Content-Type: application/json' \
  -d '{
        "name": "夜间回归",
        "enabled": true,
        "trigger": {"mode": "interval", "interval_seconds": 86400},
        "stages": [
          {"name": "冒烟", "cases": ["<case_id_1>"], "concurrency": 5, "duration_seconds": 30},
          {"name": "全量", "cases": ["<case_id_1>", "<case_id_2>"], "pause_seconds": 10}
        ]
      }'

curl -X POST http://master:8080/api/v1/plans/<plan_id>/run
curl http://master:8080/api/v1/plans/<plan_id>
```

### 凭证库

用例里的账号、密码、访问令牌不必写进 YAML，也不必逐台给 Slave 配环境变量：控制台「凭证库」页面维护一次，Master 在**构建任务时**把引用替换成实际值

```yaml
headers:
  Authorization: 'Bearer {{env "DEMO_TOKEN"}}'   # 或 {{.Env.DEMO_TOKEN}}

connections:
  db:
    password: '{{env "DB_PASSWORD"}}'            # 连接密码同样适用（随后按既有流程加密下发）
```

- 值用 AES-GCM 加密后写入 `<ARTIFACT_DIR>/cases/secrets.json`（权限 0600），密钥与连接信息共用 `GO_STRESS_CONN_KEY`
- 列表接口只回传名称、说明与更新时间，**不回传明文**；控制台只能覆盖或删除
- 预检与预览会把缺失变量拆成两类：`provided_env`（凭证库已提供）与 `missing_env`（真正缺失），缺失时控制台可直接弹出配置框
- 替换发生在加密连接信息之前，所以 `connections.password` 引用凭证时会先取值再加密，Slave 侧不会看到明文
- 更换 `GO_STRESS_CONN_KEY` 后旧凭证解不开，需要重新填写

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/secrets` | 凭证清单（不含明文） |
| PUT | `/api/v1/secrets/{key}` | 新增或覆盖：`{"value":"...","description":"..."}` |
| DELETE | `/api/v1/secrets/{key}` | 删除凭证 |

```bash
curl -X PUT http://master:8080/api/v1/secrets/DEMO_TOKEN \
  -H 'Content-Type: application/json' \
  -d '{"value":"s3cret","description":"演示环境令牌"}'
```

## 监控和管理

### Master Web 界面

访问 `http://master:8080` 查看：

**控制台页面**（左侧导航按「压测 / 用例 / AI / 配置 / 监控」分组）：

| 页面 | 用途 |
|:-----|:-----|
| 总览 | 集群吞吐、节点资源与任务动态，实时通道推送 |
| 任务 | 创建、启动、重试与跟踪单次任务 |
| 压测计划 | 用例按阶段编排，手动 / 间隔触发，运行中可见当前阶段与用例 |
| 节点 | Slave 状态、系统资源与实时报告入口 |
| 运行历史 | 每次运行的指标摘要与终态报告产物 |
| 用例库 | 用例的编辑、预检、试跑、版本对比与整库快照 |
| 新建压测 / 各类导入 | 表单或配置模式建任务，JMeter / HAR / Swagger 导入，流量录制 |
| 数据源 / 凭证库 | 公共连接与 `{{env "X"}}` 取值维护，构建任务时装配 |

**任务管理**：
1. 创建任务：提交配置文件或 JSON 配置
2. 查看任务列表：所有任务的状态和进度
3. 启动任务：点击"启动"按钮开始执行
4. 查看详情：点击任务 ID 查看详细信息和 Slave 分配情况
5. 任务重试：失败/完成任务可一键重试

**节点管理**：
- 查看所有 Slave 节点的状态、区域、资源使用情况
- 点击 Slave ID 查看详细信息（CPU、内存、任务历史）
- 自动刷新机制（3/5/10/30秒间隔可配置）

**实时报告**：
- 点击任务列表中的"📊 实时报告"按钮
- 支持跨 Slave 数据查询（通过 `realtime_url` 参数）
- 实时显示 QPS、成功率、延迟等指标
- 支持按节点/任务过滤请求详情
- **与单机报告是同一份前端**：Swagger 风格的 API 汇总、点状态码下钻到真实请求、
  追踪 ID 与逐条断言的 expect/actual，在这里一样可用，见 [报告与存储](../operations/reports.md)

> 分布式侧的 per-API 聚合是 Slave 按上报窗口算好、经 gRPC 的 `StatsData.api_stats`
> 送到 Master 再跨节点归并的 —— 合并口径:计数相加，平均耗时按请求数加权，
> 百分位取各窗口/各节点的较大者（宁可保守也不低报），QPS 按「累计请求数 / 实际耗时」重算

> 实时模式下的下钻只能看到**当前页**的明细（默认 20 条）—— 命中的请求可能在其他页，
> 到下方「请求明细」翻页或切换状态筛选后再点一次;静态报告没有这个限制

**节点列表**：
```
┌──────────────┬──────────┬────────┬─────────┬────────┐
│ Slave ID     │ Region   │ Status │ QPS     │ Errors │
├──────────────┼──────────┼────────┼─────────┼────────┤
│ slave-bj-01  │ beijing  │ running│ 1250.32 │ 5      │
│ slave-sh-01  │ shanghai │ running│ 1180.45 │ 3      │
│ slave-gz-01  │ guangzhou│ running│ 1200.18 │ 2      │
└──────────────┴──────────┴────────┴─────────┴────────┘
```

**汇总报告**：
```
Total Requests : 100000
Total Success  : 99850 (99.85%)
Total Failed   : 150 (0.15%)
Total Duration : 32.5s
Total QPS      : 3076.92

By Region:
  beijing    : 33500 requests, QPS: 1030.77
  shanghai   : 33200 requests, QPS: 1021.54
  guangzhou  : 33300 requests, QPS: 1024.62
```

### API 接口

#### 1. 创建任务

**请求**：
```bash
curl -X POST http://master:8080/api/v1/tasks \
  -H "Content-Type: application/json" \
  -d '{
    "config_file": "{\"protocol\":\"http\",\"url\":\"https://api.example.com\",\"concurrency\":100,\"requests\":1000}"
  }'
```

**响应**：
```json
{
  "task_id": "task-123456",
  "message": "Task created successfully, use /api/v1/tasks/{id}/start to start execution"
}
```

#### 2. 启动任务

**请求**（默认分配）：
```bash
curl -X POST http://master:8080/api/v1/tasks/task-123456/start
```

**请求**（指定 Slave）：
```bash
curl -X POST http://master:8080/api/v1/tasks/task-123456/start \
  -H "Content-Type: application/json" \
  -d '{
    "slave_ids": ["slave-1", "slave-2"]
  }'
```

**请求**（指定区域）：
```bash
curl -X POST http://master:8080/api/v1/tasks/task-123456/start \
  -H "Content-Type: application/json" \
  -d '{
    "slave_region": "beijing"
  }'
```

**响应**：
```json
{
  "task_id": "task-123456",
  "message": "Task started successfully",
  "state": "running"
}
```

#### 3. 查询任务详情

```bash
curl http://master:8080/api/v1/tasks/task-123456
```

#### 4. 获取 Slave 请求详情

```bash
curl "http://master:8080/api/details?slave_id=slave-1&status=all&offset=0&limit=100"
```

## 📦 报告产物、指标与鉴权

### 终态报告

任务结束（完成 / 失败 / 停止）后，Master 等待最后一个统计窗口到齐再生成静态报告，产物目录按 run 划分：

```
runs/<run_id>/
├── index.html      # 报告页（自动加载同目录 report.json）
├── report.json     # 指标数据
├── junit.xml       # 配置了 thresholds 时才有
└── manifest.json   # 配置指纹、版本、Slave 列表、时间范围
```

| 接口 | 作用 |
|:-----|:-----|
| `GET /api/v1/tasks/{id}/report` | 生成/返回本轮报告摘要与产物地址 |
| `GET /runs/{run_id}/index.html` | 报告页面，可直接分享 |
| `GET /api/v1/runs` | Run 历史列表 |
| `GET /api/v1/runs/{run_id}` | 单个 Run 详情 |
| `GET /api/v1/runs/{run_id}/compare?baseline={id}` | 与基线 Run 对比 QPS / P95 / P99 / 成功率 |

`report_url` 是相对路径，拼上 Master 地址即可发给他人；`manifest.json` 让两次结果对不上时能先确认配置与版本是否一致

### Prometheus 指标

Master 暴露 `/metrics`，按 run 维度输出：

| 指标 | 说明 |
|:-----|:-----|
| `go_stress_slaves_total{state}` | 各状态节点数 |
| `go_stress_slave_heartbeat_age_seconds{slave_id,region}` | 心跳延迟 |
| `go_stress_tasks_total{state}` | 任务数 |
| `go_stress_run_requests_total{run_id}` / `_success_` / `_failed_` | 请求计数 |
| `go_stress_run_qps{run_id}` | 实际到达率 |
| `go_stress_run_expected_qps{run_id}` | 配置的目标速率 |
| `go_stress_run_latency_seconds{run_id,quantile}` | P50/P90/P95/P99 |
| `go_stress_run_info{run_id,state,protocol,target,spec_hash}` | 元信息，恒为 1 |

`expected_qps` 与 `go_stress_run_qps` 的缺口就是「压力没打上去」；看板与告警见 `deploy/observability/`

单机模式在实时报告服务器上同样提供 `/metrics`，指标口径一致

### 访问控制

| 环境变量 | 作用 |
|:---------|:-----|
| `GO_STRESS_API_TOKEN` | 管理 API 令牌；留空表示不鉴权 |
| `GO_STRESS_API_STRICT` | `true` 时只读接口也要求令牌；默认只管控写操作 |
| `GO_STRESS_CORS_ORIGINS` | 允许的跨域来源，逗号分隔；留空表示 `*` |
| `GO_STRESS_ARTIFACT_DIR` | 报告产物根目录，默认 `runs` |
| `GO_STRESS_REPORT_RETENTION` | 产物保留期，默认 `168h` |
| `GO_STRESS_OUTPUT` | 结果投递地址（如 `kafka://broker/topic`），Master 投窗口聚合 |

默认策略下浏览器控制台同源操作无需令牌，`curl`/CI 这类机器写操作必须带 `Authorization: Bearer <token>` 或 `X-API-Token`；`/healthz`、`/metrics`、`/runs/` 保持匿名可读

管理操作（创建 / 启动 / 停止 / 重试）会记入审计缓冲，`GET /api/v1/audit` 可查最近记录

## 故障处理

### Slave 故障

- Master 通过心跳检测 Slave 健康状态
- Slave 掉线不影响其他 Slave
- 故障节点的任务可选择重新分配

### Master 故障

- Master 的任务状态保存在内存中，进程重启后不会恢复旧任务（控制面可丢）
- Slave 自动重连并在被新 Master 拒绝心跳后重新注册；断线期间缓存的统计批次会补报，数据面不丢
- K8s 部署时用双副本 + Lease 选主做主备接管，见下文「K8s 多副本部署」

## 自动化测试脚本

为了方便快速搭建本地分布式测试环境，提供了 PowerShell 自动化脚本

### test-distributed.ps1

自动启动 1 个 Master + N 个 Slave 节点（默认 3 个）

```powershell
# 一键启动分布式环境
.\test-distributed.ps1
```

**脚本功能**：
1. 清理旧进程
2. 构建项目（`go build`）
3. 启动 Master 节点（gRPC:9090, HTTP:8080）
4. 批量启动 Slave 节点：
   - `slave-1` (gRPC:9091, Realtime:8088, Region:zone-a)
   - `slave-2` (gRPC:9092, Realtime:8089, Region:zone-b)
   - `slave-3` (gRPC:9093, Realtime:8090, Region:zone-c)
5. 自动打开浏览器（http://localhost:8080）

**配置参数**：
```powershell
$SLAVE_COUNT = 3          # Slave 数量（可修改）
$SLAVE_BASE_PORT = 9091  # Slave gRPC 起始端口
$ZONES = @("zone-a", "zone-b", "zone-c", "zone-d", "zone-e")  # 区域列表
```

**使用场景**：
- 本地开发测试
- CI/CD 集成测试
- 快速演示分布式功能

### test-websocket.ps1

自动启动 WebSocket 测试服务器并运行压测

```powershell
# WebSocket 压测一键测试
.\test-websocket.ps1
```

**脚本功能**：
1. 清理旧进程
2. 构建项目
3. 启动 WebSocket 测试服务器（端口 3000）
4. 提示选择测试场景：
   - 1: 快速测试 (5并发 20请求)
   - 2: 标准测试 (10并发 100请求)
   - 3: 回声测试 (20并发 500请求)
   - 4: 聊天室测试 (50并发 1000请求)
5. 运行压测并生成报告

## 实战示例

### 示例 1：Web 界面操作流程

1. 启动分布式集群：
```bash
# 启动 Master
go-stress -mode master -grpc-port 9090 -http-port 8080

# 启动多个 Slave
go-stress -mode slave -master localhost:9090 -slave-id slave-1 -region zone-a
go-stress -mode slave -master localhost:9090 -slave-id slave-2 -region zone-b
```

2. 访问管理界面：`http://localhost:8080`

3. 创建任务：
   - 点击"创建任务"
   - 上传配置文件或粘贴 JSON 配置
   - 提交后任务状态为"待执行"

4. 启动任务：
   - 在任务列表中点击任务 ID
   - 查看可用的 Slave 节点
   - 点击"启动任务"按钮
   - 任务开始执行，状态变为"运行中"

5. 查看实时数据：
   - 实时 QPS、成功率
   - 各 Slave 的执行情况
   - 请求详情列表

### 示例 2：跨地域压测

模拟全球用户访问：

```bash
# Master（中心机房）
go-stress -mode master -grpc-port 9090 -http-port 8080

# Slave（美国）
go-stress -mode slave -master master:9090 -region us-west -slave-id us-slave-1

# Slave（欧洲）
go-stress -mode slave -master master:9090 -region eu-west -slave-id eu-slave-1

# Slave（亚洲）
go-stress -mode slave -master master:9090 -region ap-east -slave-id ap-slave-1
```

**创建任务**：
```bash
curl -X POST http://master:8080/api/v1/tasks \
  -H "Content-Type: application/json" \
  -d '{
    "config_file": "{\"protocol\":\"http\",\"url\":\"https://api.example.com\",\"concurrency\":300,\"requests\":10000}"
  }'
```

**指定区域启动**（只在亚洲节点执行）：
```bash
curl -X POST http://master:8080/api/v1/tasks/{task_id}/start \
  -H "Content-Type: application/json" \
  -d '{"slave_region": "ap-east"}'
```

### 示例 3：大规模容量测试

10 台机器，每台 500 并发，总计 5000 并发：

```bash
# Master
go-stress -mode master -grpc-port 9090 -http-port 8080

# 10 个 Slave
for i in {1..10}; do
  ssh slave-$i "go-stress -mode slave -master master:9090 -slave-id slave-$i"
done
```

**创建任务**：
```bash
curl -X POST http://master:8080/api/v1/tasks \
  -H "Content-Type: application/json" \
  -d '{
    "config_file": "{\"protocol\":\"http\",\"url\":\"https://api.example.com\",\"concurrency\":5000,\"requests\":5000000,\"advanced\":{\"ramp_up\":\"120s\"}}"
  }'
```

**启动任务**（使用所有 Slave）：
```bash
curl -X POST http://master:8080/api/v1/tasks/{task_id}/start
```

### 示例 4：渐进式压测

分阶段增加压力：

1. **第一阶段**：创建任务，启动 2 个 Slave
```bash
curl -X POST http://master:8080/api/v1/tasks/{task_id}/start \
  -d '{"slave_ids": ["slave-1", "slave-2"]}'
```

2. **第二阶段**：创建新任务，启动 5 个 Slave
```bash
curl -X POST http://master:8080/api/v1/tasks/{task_id}/start \
  -d '{"slave_ids": ["slave-1", "slave-2", "slave-3", "slave-4", "slave-5"]}'
```

3. **第三阶段**：创建新任务，启动所有 Slave
```bash
curl -X POST http://master:8080/api/v1/tasks/{task_id}/start
```

## 故障排查

### Slave 无法连接 Master

```bash
# 检查网络
telnet master-ip 9090

# 检查防火墙
sudo firewall-cmd --list-ports

# 检查 Master 日志
go-stress -mode master -grpc-port 9090 -log-level debug
```

### 任务无法启动

1. **检查任务状态**：确保任务状态为 `pending`
2. **检查 Slave 数量**：至少需要 `min-slave-count` 个 Slave 在线
3. **查看 Master 日志**：检查任务分配是否成功
4. **验证配置**：确保配置文件格式正确

### 查询详情接口返回空数据

**原因**：
- 任务还未执行（状态为 pending）
- Slave 未收到任务分配
- 任务刚开始执行，还没有详情数据

**解决方案**：
1. 确认任务已启动（状态为 running 或 completed）
2. 等待任务执行一段时间后再查询
3. 检查 Slave 日志确认任务是否真正执行
4. 验证 `slave_id` 参数是否正确

### 查看调试日志

**Master 日志**：
```bash
go-stress -mode master -grpc-port 9090 -log-level debug
```

**Slave 日志**：
```bash
go-stress -mode slave -master master:9090 -log-level debug
```

## K8s 多副本部署（主备选主）

Master 以 Deployment 双副本部署时，同一时刻只有主副本对外提供服务：

- `GO_STRESS_LEADER_ELECT=true` 开启选主（须处于 in-cluster 环境，单机 / 裸机运行零感知）
- 选主基于 K8s Lease（coordination.k8s.io/v1），实现来自 [go-kube-runtime](https://github.com/kamalyes/go-kube-runtime)：默认 Lease 名 `go-stress-master`，可用 `GO_STRESS_LEASE_NAME` 覆盖
- 主副本崩溃后备副本自动接管，Slave 经 Service 重新注册，无需人工介入
- 多副本 Snowflake WorkerID 冲突已处理：`GO_STRESS_WORKER_ID` 显式指定（0-31），缺省从 `POD_NAME` 派生

选主所需 RBAC 见 `deploy/rbac-master.yaml`；Slave 节点池与完整部署方案见 [README 容器化章节](../../README.md#️-容器化与-k8s)

**已知限制与缓解**：主备切换瞬间，旧主上运行中的任务会与控制面"失联"缓解手段：① Slave 侧 `GO_STRESS_ABORT_ON_MASTER_LOST=true`（[workerpool.yaml](../../deploy/workerpool.yaml) 默认开启）——心跳连续失败超过 3 个周期（15s）即中止当前任务，止损等新主重连后重新调度；② 新主对完成上报里的陌生 taskID 宽容确认（[queue.go](../../distributed/master/queue.go) 以 `ErrTaskNotFoundInRunning` 哨兵标记），统计经聚合器按 taskID 自动建档，最终报告不再丢失切换窗口的数据仍然残留：旧任务在新主没有状态记录（无法按任务查询/控制），任务状态视角以重新发起为准

## 相关文档

- [快速开始](../guides/getting-started.md) - 基础使用
- [配置文件](../guides/config.md) - 前后置处理器、数据源连接与加密字段说明
- [变量与函数](../guides/variables.md) - `{{.变量}}` / `{{函数 参数}}` 写法与函数表
- [集群搭建](../operations/cluster-setup.md) - 本地/裸机/K8s 搭建步骤、runtime 时序流程图、验收清单
- [命令行参考](../guides/cli.md) - 分布式参数

---

## ☸️ K8s 部署完整手册

容器化基于 [deploy-pipeline](https://github.com/kamalyes/deploy-pipeline) 可复用流水线：打 tag 或推送分支即自动触发「构建二进制（CGO_ENABLED=0）→ 构建镜像（ghcr.io）→ 部署」Slave 节点池用标准 Deployment 管理，仓库同时提供 Helm 与 Kustomize 两套清单

| 组件 | 说明 |
|:-----|:-----|
| **单镜像多角色** | 一个 go-stress 镜像，通过环境变量切换角色（`GO_STRESS_MODE` 等），无需为 master / slave 分别出镜像 |
| **Helm chart** | `deploy/helm`：`values.yaml` 自定义镜像、副本、资源、令牌；`values.schema.json` 在渲染前校验类型 |
| **Kustomize** | `deploy/k8s/overlays/{local,prod}`：纯 YAML，`kubectl apply -k` 直接可用，不需要额外工具 |
| **Master 主备** | Deployment 双副本 + K8s Lease 选主（go-kube-runtime 纯标准库实现，k3s / K8s 行为一致），主机故障备机自动接管，Slave 经 Service 重新注册 |
| **WorkerPool（可选）** | 集群已装 go-kube-runtime 时，可用 CRD 声明式管理 Slave；非必需 |

### 前置：构建与推送镜像

```bash
docker build -f deploy/Dockerfile -t ghcr.io/kamalyes/go-stress:local .
docker push ghcr.io/kamalyes/go-stress:local
```

### 部署清单（`deploy/`）

| 路径 | 作用 |
|:-----|:-----|
| `helm/` | Helm chart：Master 主备、Slave 池、RBAC、HPA、ServiceMonitor；自定义入口是 `values.yaml` |
| `k8s/base/` + `k8s/overlays/` | Kustomize 清单：base 为通用资源，local / prod overlay 覆盖副本、镜像与可选组件 |
| `docker-compose.yml` | 本机一键起 Master + N Slave，`--scale slave=N` 伸缩 |
| `rbac-master.yaml` / `workerpool.yaml` | 可选的 WorkerPool operator 路径（需预先安装 go-kube-runtime） |
| `observability/` | Grafana 看板与 Prometheus 告警规则 |

```bash
# Helm（自定义 values，schema 校验）
helm upgrade --install stress ./deploy/helm -n stress --create-namespace \
  --set image.tag=v1.0.0 --set slave.replicas=10

# Kustomize（纯 YAML，kubectl 内置）
kubectl apply -k deploy/k8s/overlays/prod

# 仓库推送后也可以直接远程拉取清单（ref 用不可变 tag）
REF=v1.0.0
kubectl apply -k "github.com/kamalyes/go-stress//deploy/k8s/overlays/prod?ref=${REF}"

# 可选：WorkerPool operator 路径
export NAMESPACE=stress WORKER_IMAGE=ghcr.io/kamalyes/go-stress:latest
envsubst < deploy/rbac-master.yaml  | kubectl apply -f -
envsubst < deploy/workerpool.yaml   | kubectl apply -f -
```

> `WORKER_IMAGE` 建议钉不可变标签 `sha-<短哈希>` 而不是 `latest`，否则无法回滚到上一版；标签规则见 [deploy/README.md](../../deploy/README.md#镜像标签与版本号)

### 容器化环境变量

命令行显式给参时优先于环境变量，本地 CLI 行为不受影响

| 环境变量 | 作用 |
|:---------|:-----|
| `GO_STRESS_MODE` | 运行角色：`master` / `slave` / `cli` / `file` / `chat`，单镜像多角色的关键开关 |
| `GO_STRESS_MASTER_ADDR` | Slave 注册的 Master 地址（如 `go-stress.stress.svc:9090`） |
| `GO_STRESS_GRPC_PORT` / `GO_STRESS_HTTP_PORT` / `GO_STRESS_REALTIME_PORT` | gRPC / HTTP / 实时报告端口 |
| `GO_STRESS_SLAVE_ID` | Slave 标识，缺省取 `POD_NAME`（副本生命周期内稳定，重连可顶掉旧条目） |
| `GO_STRESS_SLAVE_IP` | 注册到 Master 的 IP；多网卡 / NAT / 本机防火墙只放行回环时显式指定，留空自动探测私网 IP |
| `GO_STRESS_SLAVE_ADVERTISE_PORT` | 注册到 Master 的 gRPC 端口；容器端口映射到宿主机非 9090 时使用，留空与监听端口一致 |
| `GO_STRESS_REGION` | 节点区域标签 |
| `GO_STRESS_MAX_CONCURRENCY` | 单 Slave 承担的并发上限（默认 5） |
| `GO_STRESS_ABORT_ON_MASTER_LOST` | `true` 时 Slave 在 Master 失联超过 3 个心跳周期后中止当前任务（主备切换止损，默认关闭） |
| `GO_STRESS_MASTER_SECRET` | Master 签发 Token 的密钥（经 K8s Secret 注入） |
| `GO_STRESS_API_TOKEN` | 管理 API 令牌，留空不鉴权 |
| `GO_STRESS_API_STRICT` | `true` 时所有管理接口都要求令牌 |
| `GO_STRESS_CORS_ORIGINS` | 允许的跨域来源，逗号分隔，留空为 `*` |
| `GO_STRESS_ARTIFACT_DIR` | 报告产物目录，默认 `runs` |
| `GO_STRESS_REPORT_RETENTION` | 产物保留期，默认 `168h` |
| `GO_STRESS_OUTPUT` | 结果投递地址（如 `kafka://broker/topic`），Master 投窗口聚合 |
| `GO_STRESS_LEADER_ELECT` | `true` 时 Master 经 K8s Lease 选主；默认 Lease 名 `go-stress-master`，可用 `GO_STRESS_LEASE_NAME` 覆盖 |
| `GO_STRESS_WORKER_ID` | Snowflake WorkerID（0-31），缺省从 `POD_NAME` 派生，多副本任务 ID 不冲突 |

### 跨机接入（接入方机器作为 Slave）

Master 会反向拨号 Slave 的 `(IP, gRPC 端口)` 下发任务，因此跨机接入需要同时满足：

- 接入方机器能访问 Master 的 `9090`（gRPC）与 `8080`（控制台）
- Master 能访问接入方机器暴露的端口（默认 `19090`）
- 容器映射端口不是 9090 时，用 `GO_STRESS_SLAVE_ADVERTISE_PORT` 注册映射后的端口

仓库提供了一键脚本与 compose 文件，详见 [deploy/README.md](../../deploy/README.md)：

```bash
MASTER_ADDR=192.168.1.10:9090 ./deploy/join-slave.sh
```

### CI 接入（deploy-pipeline）

仓库变量 `vars.PIPELINE_CONFIG`（Master Deployment 由流水线渲染部署）：

```yaml
service:
  secret_scan_dirs: "."    # 扫 main.go 的 ,env= 标记，为密钥生成 secretKeyRef
ports:
  http: 8080               # Master HTTP
  rpc: 9090                # Master gRPC（Slave 注册用）
env:
  GO_STRESS_MODE: master
  GO_STRESS_LEADER_ELECT: "true"
kube:
  namespace: stress
  replicas: 2              # Master 双副本，配合选主形成主备
```

`secrets.PIPELINE_SECRETS`：

```yaml
kube:
  kubeconfig: |            # 集群 kubeconfig（多行块标量）
    apiVersion: v1
    ...
app:
  GO_STRESS_MASTER_SECRET: <Master 密钥>
```
