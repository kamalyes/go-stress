# 分布式压测专题

本文只描述分布式运行时：角色、运行模式、任务 API、节点调度、鉴权与数据一致性
集群搭建与部署清单不在此重复：

| 需求 | 入口 |
| --- | --- |
| 集群拓扑、运行时序、验收清单、CSV 分片 | [集群搭建手册](../operations/cluster-setup.md) |
| Helm / Kustomize / 本机与裸机部署 | [Kubernetes 部署指南](../../DEPLOY.md) |
| 报告产物、指标、基线对比、Kafka 投递 | [存储与报告](../operations/reports.md) |
| 明细存储模式与查询 | [存储架构](storage.md) |
| 完整 HTTP API | [control.swagger.yaml](../swagger/control.swagger.yaml)、[business.swagger.yaml](../swagger/business.swagger.yaml) |

## 架构与代码位置

```text
浏览器 / go-stress-control（HTTP + SSE）
              │ gRPC 一元代理 / 流
              ▼
Master（控制面 API + 调度 + 聚合 + 报告）
   ▲ 反向 gRPC：注册 / 心跳 / 统计上报 / 结果回调
   │
Slave × N ──► 被测服务
```

| 组件 | 代码位置 | 职责 | 默认端口 |
| --- | --- | --- | --- |
| Master | `internal/distributed/master`，装配 `internal/app/server`、`internal/server` | 任务队列、节点池、分片调度、统计聚合、Run 记录与报告、K8s Lease 选主 | gRPC 9090，HTTP 8080，探针 8081 |
| Slave | `internal/distributed/slave`、`internal/app/worker` | 注册到 Master、执行单任务、按秒回传统计、断线积压补报 | gRPC 9090，实时报告 8088 起 |
| Control 边缘 | `internal/app/control`、`internal/distributed/control`、`cmd/go-stress-control` | HTTP/SSE 边缘代理与静态控制台，无状态、不碰 DB | 8280 |
| 控制面服务 | `internal/server/service/{control,report,...}` | 任务/节点/用例/计划/数据源/凭证/报告接口实现 | 挂在 Master HTTP |
| 数据层 | `internal/repository`、`internal/model`、`internal/core/run` | PostgreSQL 或本地文件/内存，报告产物落 `runs/` | — |
| 公共定义 | `internal/distributed/common`、`pkg/types/runtime.go` | 配置、Token、选点策略、任务/运行模式类型 | — |

部署拓扑、主备切换时序与验收步骤见 [集群搭建手册](../operations/cluster-setup.md)，镜像与清单见 [Kubernetes 部署指南](../../DEPLOY.md)

## 运行模式

运行模式定义在 `pkg/types/runtime.go`

| 模式 | 启动方式 | 行为 |
| --- | --- | --- |
| `master` | `go-stress -mode master` 或 `GO_STRESS_MODE=master` | 启动 gRPC 调度端、HTTP 控制台；`-http-port 0` 可关闭管理面；`-record-port` 默认 8899 仅监听回环 |
| `slave` | `go-stress -mode slave -master host:9090` 或 `GO_STRESS_MODE=slave` | 必须先配置 `-master` / `GO_STRESS_MASTER_ADDR`；单进程同一时刻只执行一个任务 |
| `control` | `go-stress -mode control` 或独立二进制 `go-stress-control` | HTTP/SSE 边缘，把一元接口代理到 Master，并提供 `/distributed/` 静态控制台 |
| `cli` / `file` | 默认独立模式（`-mode cli` / `-mode file`） | 单机压测，CLI 参数或配置文件驱动，输出本地报告 |
| `chat` | `go-stress -mode chat` 或 `go-stress chat` | 交互式 AI 会话，不是压测调度模式 |

说明：

- `GO_STRESS_MODE` 环境变量目前只识别 `master/slave/cli/file/chat`；control 请用 `-mode control` 或 `go-stress-control`
- `go-stress -mode control`：`GO_STRESS_CONTROL_MASTER_ADDR` 缺省回退 `127.0.0.1:<grpc-port>`，监听 `-http-port`（默认 8080）
- `cmd/go-stress-control`：读取 `GO_STRESS_CONTROL_MASTER_ADDR`（默认 `127.0.0.1:19090`）与 `GO_STRESS_HTTP_PORT`（0 或未设为 8280）
- control 只代理 `ControlService` 与 `RecordService` 一元路由，另外手写 `/api/v1/stream` SSE 与静态页；任务状态、统计、数据库全部留在 Master

### 关键参数与默认值

| 参数 / 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `-grpc-port` / `GO_STRESS_GRPC_PORT` | 9090 | Master 与 Slave 的 gRPC 端口 |
| `-http-port` / `GO_STRESS_HTTP_PORT` | 8080 | Master 管理面与控制台端口 |
| `-master` / `GO_STRESS_MASTER_ADDR` | 空 | Slave 必填，指向 Master gRPC |
| `-slave-id` / `GO_STRESS_SLAVE_ID` | 自动（POD_NAME → hostname） | 节点唯一标识 |
| `-slave-ip` / `GO_STRESS_SLAVE_IP` | 自动探测内网 IP | 跨机 / NAT / 多网卡建议显式指定 |
| `-advertise-port` / `GO_STRESS_SLAVE_ADVERTISE_PORT` | 0（同 `-grpc-port`） | 容器端口映射后告知 Master 的回连端口 |
| `-region` | `default` | 地域标签，用于 `slave_region` 选点 |
| `-workers-per-slave` | 100 | 每个 Slave 承担的 worker 数 |
| `-min-slave-count` | 1 | 最少调度节点数 |
| `-heartbeat-interval` / `-heartbeat-timeout` / `-max-failures` | 5s / 15s / 3 | 心跳与失联判定 |
| `-token-expiration` / `-token-issuer` | 24h / `go-stress-master` | 注册 Token 参数 |
| `-master-secret` | `go-stress-secret-key` | 注册 Token 签名密钥 |
| `GO_STRESS_MAX_CONCURRENCY` | 5 | 节点容量上限，参与负载与 OVERLOADED 判定 |
| `GO_STRESS_ABORT_ON_MASTER_LOST` | false（Helm 默认 true） | 心跳失联超阈值后是否中止当前任务 |
| `-realtime-port` / `GO_STRESS_REALTIME_PORT` | 0 → 配置值 → 8088 | 单机与 Slave 实时报告端口，自动递增寻找可用端口 |
| `GO_STRESS_ARTIFACT_DIR` | `runs` | 报告产物、控制台资产根目录 |
| `GO_STRESS_REPORT_RETENTION` | 168h（7 天） | 报告产物与聚合数据保留期 |

Slave 关键环境变量：`GO_STRESS_MODE`、`GO_STRESS_MASTER_ADDR`、`GO_STRESS_SLAVE_ID`、`GO_STRESS_SLAVE_IP`、`GO_STRESS_SLAVE_ADVERTISE_PORT`、`GO_STRESS_GRPC_PORT`、`GO_STRESS_REALTIME_PORT`、`GO_STRESS_MAX_CONCURRENCY`、`GO_STRESS_ABORT_ON_MASTER_LOST`、`GO_STRESS_CONN_KEY`

## 工作流程

1. `POST /api/v1/tasks` 把配置解析后入队为 `pending`，仅创建不启动
2. `POST /api/v1/tasks/{id}/start` 计算所需节点数、过滤/选择 Slave、按均分生成子任务
3. Master 通过 Master→Slave gRPC 派发 `ExecuteTask`，任务进入 `running`
4. Slave 执行 `executor.RunTask`（内存存储、不生成报告），按秒把统计写入缓冲并 `ReportStats` 上报
5. Master `collector` 按 5 秒窗口聚合，任务终态后延迟 8 秒生成终态报告
6. Slave 随任务在 `GO_STRESS_OUTPUT` 或任务配置 `outputs` 开启时投递明细，Master 只投窗口聚合
7. 任务结束或停止后写入 Run 记录与 `runs/<run_id>/` 产物，供报告与对比使用

### 任务状态

| 状态 | 说明 | 可转移 |
| --- | --- | --- |
| `pending` | 已入队，尚未分发 | `start` → `running`；停止 → `stopped` |
| `running` | 已分发到 Slave 执行 | 完成 → `completed`；异常/节点全失联 → `failed`；停止 → `stopped` |
| `completed` | 正常完成 | 终态，可 `retry` 生成新任务 |
| `failed` | 执行失败或全部节点故障 | 终态，可 `retry` 生成新任务 |
| `stopped` | 被手动停止 | 终态，可 `retry` 生成新任务 |

约束：

- `start` 仅接受 `pending` 任务，非 pending 返回 `FailedPrecondition`（HTTP 400）
- `retry` 仅接受 `completed/failed/stopped`，复制配置生成一条新的 `pending` 任务（带 `retry_from`、`retry_reason` 元数据），不会自动启动
- 停止 `running` 任务会并发通知已分配的 Slave 并取消队列状态；`pending` 直接取消
- 停止后的任务若已有统计数据，仍会生成终态报告

## 任务 API

控制面 API 由 proto 注解生成（`apis/control/control.pb.gw.go`），Master 与 control 路由一致

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/healthz` | 健康检查 |
| GET | `/api/v1/slaves` | 节点列表与状态汇总 |
| GET | `/api/v1/slaves/{slave_id}` | 节点详情 |
| GET | `/api/v1/slaves/{slave_id}/history` | 节点资源采样历史 |
| POST | `/api/v1/slaves/{slave_id}/drain` | 驱逐：不再参与调度，已有任务继续 |
| POST | `/api/v1/slaves/{slave_id}/undrain` | 取消驱逐 |
| DELETE | `/api/v1/slaves/{slave_id}?force=true` | 移除节点，运行中任务必须带 `force=true` |
| POST | `/api/v1/slaves/{slave_id}/restore` | 恢复离线/异常节点 |
| GET | `/api/v1/tasks` | 任务列表与各状态计数 |
| POST | `/api/v1/tasks` | 创建任务，Body 字段 `config_file` 支持 YAML/JSON 字符串或 Master 本地文件路径 |
| GET | `/api/v1/tasks/{task_id}` | 任务详情 |
| GET | `/api/v1/tasks/{task_id}/report` | 报告摘要与产物地址，无统计数据返回 `FailedPrecondition` |
| POST | `/api/v1/tasks/{task_id}/start` | 启动，Body 可选 `slave_ids`、`slave_region` |
| POST | `/api/v1/tasks/{task_id}/retry` | 重试终态任务，返回 `original_task_id`、`new_task_id`、`state=pending` |
| DELETE | `/api/v1/tasks/{task_id}` | 停止任务（pending 或 running） |
| GET | `/api/v1/runs` | 运行历史 |
| GET | `/api/v1/runs/{run_id}` | 单轮运行详情 |
| GET | `/api/v1/stream` | SSE 实时帧，`scope=report` / `events` / 整帧快照 |
| GET | `/api/realtime/stats` | 聚合实时统计，与 SSE 共用同一份取数 |
| GET | `/api/v1/observability/runtime` | 进程内运行时指标 JSON，支持 `window=5m/15m/30m/60m` |
| GET | `/api/v1/audit` | 管理操作审计，支持 `limit`、`action`、`allowed` 过滤 |
| GET | `/api/v1/report/export` | 交付级报告导出，支持 Markdown / docx / pdf |
| GET / POST | `/api/v1/report-compare` | 多轮报告对比，至少 2 个 run；GET 重复 `run_ids`，POST Body `{"runs":[{"run_id":"...","label":"..."}]}` |

其他控制面资源：目录 `/api/v1/folders`、凭证 `/api/v1/secrets`、环境 `/api/v1/environments`、通知 `/api/v1/notify`，以及用例、计划、公共数据源等业务接口，完整字段见 [control.swagger.yaml](../swagger/control.swagger.yaml) 与 [business.swagger.yaml](../swagger/business.swagger.yaml)

### 创建与启动示例

```bash
# 创建：只入队，不启动
curl -X POST http://master:8080/api/v1/tasks \
  -H 'Content-Type: application/json' \
  -d '{"config_file":"protocol: http\nurl: http://target:3000/api\nconcurrency: 20\nrequests: 2000"}'

# 启动：不指定选点参数走默认策略
curl -X POST http://master:8080/api/v1/tasks/<task_id>/start -d '{}'

# 指定节点或地域（仅匹配 IDLE 且未驱逐的节点）
curl -X POST http://master:8080/api/v1/tasks/<task_id>/start \
  -H 'Content-Type: application/json' \
  -d '{"slave_region":"gz"}'

# 停止 / 重试 / 查看报告
curl -X DELETE http://master:8080/api/v1/tasks/<task_id>
curl -X POST http://master:8080/api/v1/tasks/<task_id>/retry -d '{}'
curl http://master:8080/api/v1/tasks/<task_id>/report
```

返回的关键字段：

| 接口 | 关键返回 |
| --- | --- |
| 创建 | `task_id`、`message` |
| 启动 | `message=Task started` |
| 重试 | `original_task_id`、`new_task_id`、`state`、`message` |
| 停止 | `message=Task stopped` |
| 报告 | `task_id`、`state`、`report_url`、`generated_at`、`summary`、`artifacts{html,json,junit,manifest}` |

常见错误：

| gRPC 状态 | HTTP | 场景 |
| --- | --- | --- |
| `InvalidArgument` | 400 | 配置无法解析、参数缺失 |
| `FailedPrecondition` | 400 | 任务非 pending 不能启动、非终态不能重试、暂无统计数据 |
| `NotFound` | 404 | 任务 / Run / Slave 不存在 |
| `Unauthenticated` | 401 | 令牌缺失或错误 |
| `Internal` | 500 | 启动/停止/生成报告失败 |

## 节点调度

### 所需节点数与分片

- `required = max(TotalWorkers / WorkersPerSlave, MinSlaveCount)`，整数除法向下取整，并以 `slavePool.Count()` 封顶
- 默认选择器 `LeastLoadedSelector`：在 `IDLE` 且未驱逐节点中按 `CurrentLoad` 升序取前 N 个
- `GetHealthy()` 排除 `OFFLINE`、`ERROR` 与 `Draining` 节点；被驱逐节点即使手工指定也不会被分配
- 默认分片器 `EqualSplitter`：`totalWorkers / slaveCount` 均分，余数分给排在前面的 Slave，workerCount 为 0 的分片跳过
- 显式传 `slave_ids` 或 `slave_region` 时，只接受状态为 `IDLE` 且未被驱逐的节点；无匹配直接报错
- 选点与占位在 `SlavePool.ReserveIdle` 中原子完成：节点被选中后立即登记任务并置为 `BUSY`，并发启动的任务（含并行计划的多个阶段）不会撞到同一个空闲节点；派发前失败会归还预占
- 单 Slave 进程同一时刻只执行一个任务，重复派发返回 `slave is already executing task`；扩容靠增加 Slave 实例
- Slave 执行子任务时用 Master 均分下发的 `WorkerCount` 覆盖配置里的 `concurrency`（仅 `WorkerCount > 0` 时覆盖），每个节点只按自己的分片并发发压，避免总并发被放大为「总并发 × 节点数」
- `GO_STRESS_MAX_CONCURRENCY` 参与节点负载 `computeLoad(CPU%, ActiveTasks/maxConcurrency)` 与 `OVERLOADED` 判定

### 节点生命周期与故障处理

| 机制 | 行为 |
| --- | --- |
| 注册 | Slave 通过反向 gRPC 注册，Master 返回注册结果与心跳间隔（5s） |
| 心跳 | Slave 每 5s 上报，Master 更新 `LastHeartbeat` 并清零失败计数 |
| 失联检测 | Master 每 5s 检查，超过 `heartbeat-timeout`（15s）计一次失败，连续 `max-failures`（3）次标记 `ERROR`，实测约 30s |
| 故障闭环 | `failover.go` 检查受影响的运行中任务：全部已分配节点失败则任务 `failed`；仍有健康节点则降级继续；不会自动重调度 |
| 驱逐 | `drain` 只影响后续调度，运行中任务与心跳继续；`evict` 可带 `force` 立即移除；`restore` 让 `OFFLINE/ERROR` 节点恢复为 `IDLE` |
| Master 失联 | Slave 心跳连续失败超过阈值后按 `GO_STRESS_ABORT_ON_MASTER_LOST` 决定是否中止当前任务，默认不中止（保持与旧版本行为一致） |

### 主备与选主

- K8s 下 Master 默认双副本，`GO_STRESS_LEADER_ELECT=true` 时通过 K8s Lease 选主，仅主副本运行业务
- 选主参数由 `go-kube-runtime` 提供：Lease 15s、续约 5s、抢主重试 2s、连续续约失败上限 2 次
- 选主前先启动独立探针端口 `GO_STRESS_PROBE_PORT`（Helm 默认 8081）：`/livez` 恒 200，`/readyz` 仅主副本 200，备副本 503
- Lease 名由 `GO_STRESS_LEASE_NAME` 覆盖，默认 `go-stress-master`
- Master 的 Snowflake `WorkerID` 从 `GO_STRESS_WORKER_ID` 或 `POD_NAME` 派生，避免多副本 ID 冲突
- 旧 Master 丢失主身份会停止服务并由 K8s 重新拉起；内存任务态不跨副本继承，旧任务记录与产物留在磁盘/PG，需人工重跑

## 鉴权与安全

### 管理面鉴权

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `GO_STRESS_API_TOKEN` | 空 | 空表示不鉴权；配置后启用管理 API 鉴权 |
| `GO_STRESS_API_STRICT` | false | 默认模式下只读请求与同源浏览器写入放行；true 时所有管理接口都要求令牌 |
| `GO_STRESS_CORS_ORIGINS` | 空（`*`） | 逗号分隔的来源白名单 |
| `GO_STRESS_MASTER_SECRET` | `go-stress-secret-key` | 签发/校验 Slave 注册 Token 的 HMAC 密钥，生产必须覆盖 |
| `GO_STRESS_CONN_KEY` | 内置口令 | 连接信息与凭证加密密钥（AES-256-GCM，前缀 `enc:v1`），Master 与 Slave 必须一致 |
| `GO_STRESS_DATABASE_URL` | 空 | 可选 PostgreSQL，用于控制台元数据与 Run 记录持久化 |

鉴权行为：

- 令牌可放在 `Authorization: Bearer <token>`、`X-API-Token` 或登录后 Cookie `gs_token`
- 匿名可访问：`/healthz`、`/metrics`、`/runs/*`（报告分享链接）、`/api/v1/auth/{login,verify,logout}`
- 默认模式：GET/HEAD/OPTIONS 放行；浏览器同源写入（带匹配 `Origin`）放行并记审计；跨域/脚本写入必须带令牌
- 审计：每次管理写操作与鉴权失败写入审计环，`GET /api/v1/audit` 查询，动作归为 auth/config/case/plan/secret/approval/update
- 请求体上限 16MB；用例导入 `/api/v1/cases/import*` 单独放宽

### 连接与凭证

- 任务下发到 Slave 前，配置里的连接密码 / DSN 用 `GO_STRESS_CONN_KEY` 加密；Slave 用同一密钥解密，密钥不一致会直接失败并提示检查环境变量
- 凭证库 `secrets.json` 只存密文，列表接口不回显明文；模板中 `{{env "X"}}` 等引用在保存前解析并封存，运行期只按引用解封
- 公共数据源 `datasources.json` 同样加密保存，测试连接由控制台发起；任务执行时复制进任务配置，不依赖数据源文件在线
- 未配置 `GO_STRESS_CONN_KEY` 时使用内置口令并打印告警，只适合本地演示

### 控制台存储

无 PostgreSQL 时数据落在 `GO_STRESS_ARTIFACT_DIR`：

| 资产 | 路径 |
| --- | --- |
| 用例、文件夹、接口定义、凭证、环境 | `<ARTIFACT_DIR>/cases/`（`folders.json`、`api-defs.json`、`secrets.json`、`environments.json`） |
| 用例自动快照 | `<ARTIFACT_DIR>/case-snapshots/`，保留最近 20 份 |
| 压测计划 | `<ARTIFACT_DIR>/plans/` |
| 公共数据源、通知配置 | `<ARTIFACT_DIR>/datasources.json`、`notify.json` |
| 运行记录与报告产物 | `<ARTIFACT_DIR>/runs/<run_id>/`；未配置 DB 时运行记录仅在内存，产物仍在磁盘 |

配置 `GO_STRESS_DATABASE_URL` 后，控制台元数据与 Run 记录落 PostgreSQL（文档表 + Run 表），报告产物仍落共享卷 `ARTIFACT_DIR`
K8s 下 Master 多副本共享同一 PVC；`ReadWriteOnce` 场景需保证只有一个 Master 实际写产物（选主已满足）

## 数据一致性与报告

| 数据 | 存放位置 | 一致性与丢失边界 |
| --- | --- | --- |
| Slave 注册表、任务队列、任务状态机 | Master 内存 | Master 重启/切主后清空，旧任务无法查询，需要重跑 |
| 实时统计 | Master 聚合器内存 | 保留期到期后按周期清理（30 分钟扫描一次） |
| 统计上报 | Slave `StatsBuffer` → Master | Slave 上报完整延迟字段（avg / min / max / P50 / P90 / P95 / P99），Master 逐字段转换后聚合；缓冲上限 1024 批，满了丢最旧并告警；重连成功按序重放积压再重新注册 |
| 终态报告与交付物 | `runs/<run_id>/` | 任务终态延迟 8s 生成；打开报告页会触发 `EnsureFinalized`，5s 节流内复用已有产物 |
| Run 记录 | PG（配置 DATABASE_URL）或 Master 内存 | 有 PG 可跨重启查询；无 PG 仅当前 Master 进程可见 |
| 控制台资产（用例/计划/数据源/凭证/环境） | PG 或 `ARTIFACT_DIR` 文件 | 文件模式下依赖共享卷；PG 模式下由数据库保证一致性 |

报告产物：

| 文件 | 说明 |
| --- | --- |
| `index.html` | 静态报告入口，读取 `report.json` |
| `report.json` | 结构化报告，含指标、错误分组、失败采样、达标线、目标闸门、基线对比 |
| `manifest.json` | 运行清单：`run_id`、`spec_hash`、`binary_version`、协议/目标、并发、Slave 列表、状态、起止与生成时间、目标结果 |
| `junit.xml` | 配置了 thresholds 时生成，供 CI 读取 |
| `report.md` / `report.docx` / `report.pdf` | 交付级报告，可经 `/api/v1/report/export` 重新生成 |
| `report.css` / `report.js` / `report_actions.js` | 静态资源 |

聚合口径与指标说明见 [存储与报告](../operations/reports.md)

### 控制台扩展能力

| 能力 | 入口 | 指南 |
| --- | --- | --- |
| 用例库、标签、导入导出、自动快照 | 控制台用例页 / `/api/v1/cases*` | [压测计划](../guides/plans.md) |
| 压测计划、定时触发（interval 最小 10s） | 控制台计划页 / `/api/v1/plans*` | [压测计划](../guides/plans.md) |
| 公共数据源、测试连接 | 控制台数据源页 / `/api/v1/datasources*` | [配置文件详解](../guides/config.md) |
| 凭证库、环境、通知渠道 | 控制台对应页面 / `/api/v1/{secrets,environments,notify}*` | [变量和参数化](../guides/variables.md) |
| 流量录制、JMeter 互转 | Master 录制代理（默认 8899 回环） | [流量录制](../guides/recording.md)、[JMeter 互转](../guides/jmeter.md) |
| AI 助手、MCP | `/mcp` 或 `go-stress chat` | [AI 助手](../guides/assistant.md)、[MCP](../architecture/mcp.md) |

## 排障

| 现象 | 排查方向 |
| --- | --- |
| Slave 注册失败 | 检查 `-master` / `GO_STRESS_MASTER_ADDR` 与 9090 防火墙；跨机需设 `-slave-ip` 与 `-advertise-port`；开 `-log-level debug` 看 gRPC 建连日志 |
| 创建成功但启动失败 | 确认任务为 `pending`；确认存在健康节点且未被 `drain`；指定 `slave_ids`/`slave_region` 时节点必须为 `IDLE` |
| 只用到一个 Slave | `required = max(TotalWorkers / WorkersPerSlave, MinSlaveCount)` 向下取整；并发小于 `-workers-per-slave` 时只会取 1 个节点 |
| 任务卡在 running | 查节点心跳与健康状态；节点失联约 30s 后进入故障闭环；必要时 `DELETE /api/v1/tasks/{id}` 停止并看日志 `Failed to stop task on slave` |
| 报告无数据 / 400 | 任务尚未上报统计，`GET report` 返回 `FailedPrecondition`；等首个统计窗口或检查 Slave 上报日志 |
| Slave 解密失败 | Master 与 Slave 的 `GO_STRESS_CONN_KEY` 不一致，或凭证保存时使用了旧密钥 |
| 切主后任务消失 | Master 状态在内存，旧任务与实时统计不继承；用 `GET /api/v1/runs` 查历史产物，需要时 `retry` 或重新创建；确认 `GO_STRESS_ABORT_ON_MASTER_LOST` 与 Helm `slave.abortOnMasterLost` 一致 |
| 400/401 | 400 多为状态冲突或参数非法；401 检查 `GO_STRESS_API_TOKEN` 与令牌传递方式，严格模式需带令牌 |
| 报告对比 404 | 确认 run 产物在保留期内且磁盘可读；至少提供 2 个存在的 `run_id` |
| 产物磁盘增长 | `GO_STRESS_REPORT_RETENTION` 默认 168h，清理每 30 分钟扫描；多副本需共享 PVC |

更多部署层故障（PVC、选主探针、HPA、Kafka 投递）见 [Kubernetes 部署指南](../../DEPLOY.md) 与 [存储与报告](../operations/reports.md#排障)
