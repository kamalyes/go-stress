# 集群搭建手册

本手册聚焦集群拓扑、运行时序、验收清单与 CSV 分片
部署命令与清单配置统一收敛到 [Kubernetes 部署指南](../../DEPLOY.md)，这里只给索引与最小启动方式

相关文档：

- 分布式角色、API、调度与鉴权：[分布式压测专题](../architecture/distributed.md)
- 报告产物、指标与排障：[存储与报告](reports.md)
- 日志与指标存储模式：[存储架构](../architecture/storage.md)

## 架构拓扑

```mermaid
flowchart LR
  User[浏览器 / curl] -->|HTTP 8080 / SSE| Svc[Service go-stress-master<br/>8080 / 9090]
  User -.->|HTTP 8280 可选| Control[go-stress-control<br/>/distributed/ + SSE 代理]
  Control -->|gRPC 9090| Svc
  Svc --> Master[Master 主副本<br/>GO_STRESS_LEADER_ELECT=true]
  Svc -.-> Standby[Master 备副本<br/>探针 8081 /livez /readyz]
  Master -->|Master→Slave gRPC 派发| Slave[Slave 1..N<br/>gRPC 9090]
  Slave -->|HTTP/gRPC 发压| Target[被测服务]
  Slave -->|反向 gRPC 注册 / 心跳 / 统计| Svc
  Master --> PVC[(PVC runs/)]
```

| 组件 | 副本 | 端口 | 说明 |
| --- | --- | --- | --- |
| Master | K8s 默认 2（1 主 1 备） | gRPC 9090、HTTP 8080、探针 8081 | 仅主副本运行业务；备副本只回 `/livez`，`/readyz` 返回 503 |
| Slave | K8s 默认 3，按 CPU 扩缩 | gRPC 9090（节点间可用不同端口）、实时报告 8088 起 | 单进程同一时刻只执行一个任务；同机多实例用不同 `-grpc-port` |
| Control 边缘 | 可选 | HTTP 8280 | 无状态代理，不碰 DB；当前 Helm 清单未包含，需要时用同一镜像单独部署 |
| 观测 | 可选 | 抓取 8080 `/metrics` | [deploy/observability](../../deploy/observability) 提供 Prometheus 规则与 Grafana 看板 |
| 产物卷 | 1 个 PVC | — | 默认 20Gi、`ReadWriteOnce`；多副本 Master 共享需注意卷模式 |

拓扑约束：

- Slave 的 gRPC 端口必须能从 Master 反向访问；容器映射端口不是 9090 时，Slave 需设置 `GO_STRESS_SLAVE_ADVERTISE_PORT`
- 跨机或 NAT 场景需显式 `GO_STRESS_SLAVE_IP`，否则默认自动探测私网 IP
- Master 与 Slave 的 `GO_STRESS_CONN_KEY` 必须一致，否则下发连接型任务解密失败
- 所有 Master 副本使用同一 Lease 名（`GO_STRESS_LEASE_NAME`，默认 `go-stress-master`）

## 部署方式索引

| 场景 | 方式 | 入口 | 说明 |
| --- | --- | --- | --- |
| 本机 Docker Compose | `docker-compose.yml` | [deploy/README.md](../../deploy/README.md)、[Kubernetes 部署指南](../../DEPLOY.md) | `GO_STRESS_IMAGE=ghcr.io/kamalyes/go-stress:local docker compose up -d --scale slave=8`，控制台 `http://localhost:8080/distributed/` |
| 本机多进程脚本 | PowerShell | [test-distributed.ps1](../../test-distributed.ps1) | 1 Master（8080/9090）+ 3 Slave（9091~9093，实时 8088~8090）；被测服务可用 [testserver](../../internal/testutil/testserver) |
| 裸机 / 多机二进制 | 二进制 + 可选脚本 | [Kubernetes 部署指南](../../DEPLOY.md)、[deploy/README.md](../../deploy/README.md) | `install.sh` 安装 Release 二进制；跨机接入用 `deploy/join-slave.sh`、`deploy/join-slaves.sh`、`deploy/local-slaves.sh` |
| Kubernetes（推荐） | Helm | [Kubernetes 部署指南](../../DEPLOY.md)（清单在 [deploy/helm](../../deploy/helm)） | 主备 Master、HPA、PVC、RBAC、Secret、ServiceMonitor 全部在 chart 内 |
| Kubernetes（Kustomize） | base + overlays | [Kubernetes 部署指南](../../DEPLOY.md)（清单在 [deploy/k8s/base](../../deploy/k8s/base)） | [local](../../deploy/k8s/overlays/local) 最小可跑；[prod](../../deploy/k8s/overlays/prod) 含 HPA 与 ServiceMonitor |
| 压测节点池 CRD（可选） | `deploy/workerpool.yaml` | [deploy/README.md](../../deploy/README.md) | 用 WorkerPool 按需扩缩 Slave，非必需 |

### 最小启动命令

裸机单 Master（日常本地验证）：

```bash
go-stress -mode master -grpc-port 9090 -http-port 8080
```

Slave（每台机器一条，注意唯一端口与 ID）：

```bash
GO_STRESS_MODE=slave GO_STRESS_MASTER_ADDR=master-host:9090 \
GO_STRESS_SLAVE_ID=slave-1 GO_STRESS_GRPC_PORT=9090 \
GO_STRESS_SLAVE_IP=192.168.1.21 GO_STRESS_REALTIME_PORT=8088 \
go-stress
```

同机快速演练（Windows / PowerShell）：

```powershell
.\test-distributed.ps1
```

测试靶机：

```bash
go run ./internal/testutil/testserver
```

更多参数（HPA、PVC、values 字段、Kustomize 镜像替换、多机 SSH 接入、容器端口映射）直接看 [Kubernetes 部署指南](../../DEPLOY.md) 与 [deploy/README.md](../../deploy/README.md)

### 主机防火墙端口

| 端口 | 所在节点 | 方向 | 用途 |
| --- | --- | --- | --- |
| 9090 | Master | 入站 | Slave 注册/心跳/统计上报、control gRPC 代理 |
| 8080 | Master | 入站（可选） | 控制台、管理 API、`/metrics` |
| 8081 | Master | 集群内探针 | 选主探针 `/livez`、`/readyz` |
| 9090 或 advertise 端口 | 每个 Slave | 来自 Master 的入站 | Master 反向连接派发任务、停止任务 |
| 8088+ | Slave | 入站（可选） | 单任务实时报告页 |
| 8280 | Control 边缘 | 入站（可选） | 控制台与 API 代理、SSE |

### Helm 默认值速览

完整字段契约见 [deploy/helm/values.yaml](../../deploy/helm/values.yaml) 与 `values.schema.json`，部署步骤见 [Kubernetes 部署指南](../../DEPLOY.md)

| 字段 | 默认 | 说明 |
| --- | --- | --- |
| `master.replicas` | 2 | 主备副本，配合 `leaderElect: true` |
| `master.probePort` | 8081 | 选主前独立探针端口 |
| `master.apiToken` / `apiStrict` | 空 / false | 管理面鉴权参数，可用 `existingSecret` |
| `master.persistence.size` / `retention` | 20Gi / 168h | PVC 与报告产物保留期 |
| `slave.replicas` / `maxConcurrency` | 3 / 5 | 节点数与节点容量判定 |
| `slave.abortOnMasterLost` | true | Master 失联超时后中止任务（代码默认 false，chart 打开） |
| `service.httpPort` / `grpcPort` | 8080 / 9090 | Service 端口 |
| `autoscaling` | 关闭，3~20，CPU 70% | 按 CPU 自动扩缩 Slave |
| `metrics.serviceMonitor.enabled` | false | 开启后生成 ServiceMonitor |

## 运行到时序

以下时序按当前实现整理，引用路径均为源码中的真实位置

### 1. 注册与心跳

```mermaid
sequenceDiagram
  participant S as Slave internal/distributed/slave/slave.go
  participant M as Master internal/distributed/master/service.go + pool.go
  S->>S: 创建 Slave，生成 SlaveID / 探测 IP
  S->>M: RegisterSlave（id/ip/grpc_port/region/labels）
  M->>M: SlavePool.Register，状态 IDLE，写入 LastHeartbeat
  M-->>S: success + token + heartbeat_interval=5s
  S->>S: 启动心跳（每 5s）、统计上报协程、gRPC 服务
  loop 每 5s
    S->>M: Heartbeat（CPU/内存/活跃任务数/状态）
    M->>M: UpdateHeartbeat 清零失败计数 + 更新运行态
    M-->>S: OK
  end
  S->>S: 启动任务时 gRPC 开始对外提供任务派发与停止
```

### 2. 任务启动、分片与统计上报

```mermaid
sequenceDiagram
  participant U as 用户 / 控制台
  participant M as Master master.go + queue.go + splitter.go
  participant S1 as Slave A
  participant S2 as Slave B
  participant T as 被测服务
  U->>M: POST /api/v1/tasks（创建，状态 pending）
  U->>M: POST /api/v1/tasks/{id}/start
  M->>M: 计算 required=max(workers/workers-per-slave,min-slave-count)
  M->>M: 过滤健康节点 + LeastLoadedSelector 选取
  M->>M: EqualSplitter 均分生成子任务（余数给前面的节点）
  M->>S1: ExecuteTask(workerCount=A)
  M->>S2: ExecuteTask(workerCount=B)
  S1->>T: 用 WorkerCount=A 覆盖并发后发压
  S2->>T: 用 WorkerCount=B 覆盖并发后发压
  loop 每 1s 上报，Master 按 5s 窗口聚合
    S1->>M: ReportStats（累计指标 + 完整延迟分位 + API 统计）
    S2->>M: ReportStats
  end
  S1-->>M: ReportTaskCompletion(success=true)
  M->>M: 首个完成通知推进 completed，其余重复通知忽略
  M->>M: 延迟 8s 生成 runs/{task_id}/ 报告产物（internal/core/run/run.go）
```

### 3. 统计断线补报

```mermaid
sequenceDiagram
  participant S as Slave stats_buffer.go
  participant M as Master service.go
  S->>M: ReportStats 窗口批次
  M-->>S: 失败（Master 故障 / 主备切换 / 网络抖动）
  S->>S: 批次进入 backlog（FIFO，上限 1024，溢出丢最旧并告警）
  S->>M: 心跳继续，Master 恢复后重新注册
  S->>M: flushBacklog 按序重放
  S->>S: 日志 Stats backlog resent to master
  S->>M: 恢复正常按秒上报
```

### 4. 节点故障与任务降级

```mermaid
sequenceDiagram
  participant S as Slave
  participant H as Master health.go + pool.go
  participant F as Master failover.go
  participant Q as Master queue.go
  S--)H: 心跳中断
  loop 每 5s 检查，超过 heartbeat-timeout 15s 计一次失败
    H->>H: failureCount+1
  end
  H->>H: 连续 3 次失败（约 30s）标记 ERROR
  H->>F: notifySlaveFailure(slaveID)
  F->>Q: 检查该节点上运行中任务
  alt 已分配节点全部失败
    F->>Q: MoveToFailed（任务 failed）
  else 仍有健康节点
    F->>Q: 降级保留，任务继续运行（不自动重调度）
  end
```

### 5. Master 主备切换

```mermaid
sequenceDiagram
  participant K as K8s Lease
  participant A as Master 主副本
  participant B as Master 备副本
  participant S as Slave
  Note over A,B: GO_STRESS_LEADER_ELECT=true，Lease 15s，续约 5s，重试 2s
  B->>K: 抢主失败，等待（探针 /livez 200，/readyz 503）
  A->>K: 持续续约（连续失败上限 2 次）
  A--xA: 进程退出 / 续约失败
  K-->>B: Lease 过期（最长 15s）
  B->>K: 抢主成功
  B->>B: 启动 gRPC + HTTP 业务，/readyz 200
  Note over B: 新 Master 内存态为空，旧任务与实时聚合不继承
  S->>B: 重新注册，心跳恢复
  opt GO_STRESS_ABORT_ON_MASTER_LOST=true
    S->>S: 心跳失败超阈值，中止当前任务
  end
```

切换后的数据边界：

| 数据 | 切主后 |
| --- | --- |
| 任务队列、节点池、实时聚合 | 新 Master 内存为空，旧任务查询不到 |
| 报告产物 | 留在 PVC / 共享磁盘，可在 `/runs/<run_id>/` 与 `/api/v1/runs` 查询（PG 模式） |
| 控制台资产与凭证 | PG 或共享卷中保留 |
| 运行中的 Slave 任务 | 默认继续跑成孤儿任务；开启 `abortOnMasterLost` 后失联超时即中止 |

## 多节点共享 CSV 数据

分布式 CSV 按「每片取不重叠的行」切分，分片参数由每个 Slave 自己读取

| 配置项 | 环境变量 | 说明 |
| --- | --- | --- |
| `csv_data.shard_index` | `GO_STRESS_CSV_SHARD_INDEX` | 本实例取第几片，从 0 开始 |
| `csv_data.shard_count` | `GO_STRESS_CSV_SHARD_COUNT` | 切成几片，0 与 1 都表示不切 |

规则：

- 环境变量优先于配置文件；`shard_index` 必须在 `[0, shard_count)`，越界、非整数或分片数大于数据行数均在加载时直接报错
- 取数按 `行号 = shard_index + k * shard_count` 跨步读取，各片数据天然不重叠
- `recycle: true`（默认）时在**本片**数据内回绕，不会串到别片
- 当前实现**不会**在 Master 分片时自动改写 `shard_index`，必须由每个 Slave 进程通过环境变量或配置显式注入，否则多个 Slave 会从第 0 行重复取数
- 同一份 CSV 文件需存在于每个 Slave，路径建议使用相同挂载路径；K8s 下用 StatefulSet 序号或按副本注入环境变量，Deployment 本身没有稳定序号

示例（3 个 Slave 共用同一份配置与 CSV）：

```bash
# Slave 0
GO_STRESS_CSV_SHARD_COUNT=3 GO_STRESS_CSV_SHARD_INDEX=0 go-stress -mode slave -master master:9090
# Slave 1
GO_STRESS_CSV_SHARD_COUNT=3 GO_STRESS_CSV_SHARD_INDEX=1 go-stress -mode slave -master master:9090
# Slave 2
GO_STRESS_CSV_SHARD_COUNT=3 GO_STRESS_CSV_SHARD_INDEX=2 go-stress -mode slave -master master:9090
```

CSV 配置字段与变量规则见 [配置文件详解](../guides/config.md)

## 验收清单

| 项 | 操作 | 预期 |
| --- | --- | --- |
| 节点注册 | `GET /api/v1/slaves` | 所有 Slave 为 `IDLE`，心跳时延秒级；`/healthz` 200 |
| 探针与选主 | K8s 查看两个 Master Pod | 主副本 `/readyz` 200、备副本 503；两者 `/livez` 200；备副本日志出现 `🎉 当选 Leader，开始运行业务` 后转为业务服务 |
| 任务与分片 | 创建并启动并发 300 的任务（默认 `workers-per-slave=100`） | 分配到 3 个 Slave，各下发 `WorkerCount=100` 并覆盖原配置并发；`GET /api/v1/tasks/{id}` 状态流转 `pending → running → completed` |
| 少节点兜底 | 并发 50 启动 | 仅 1 个 Slave 执行，`required=max(0,1)=1` |
| 节点故障 | 压测中停掉一个 Slave（多节点任务） | 约 30s 后该节点 `ERROR`，日志 `Slave marked as unhealthy`；任务降级继续；单节点任务则 `failed` |
| 驱逐与恢复 | `drain` 节点后再启动任务 | 新任务不再分配到该节点；`restore` 后可重新被调度 |
| 统计补报 | 断开 Slave→Master 网络数秒后恢复 | 日志 `Queued for resend` 与 `Stats backlog resent to master`；任务总量不丢；积压超过 1024 批出现 `backlog overflow` 告警 |
| Master 切换 | 删除主副本 Pod | 备副本约 15~20s 内当选；新任务可正常调度；旧任务只保留在报告产物/Run 记录；确认 `abortOnMasterLost` 行为符合预期 |
| 报告产物 | 任务结束后查看 `/runs/<run_id>/` | 存在 `index.html`、`report.json`、`manifest.json`；配置 thresholds 时有 `junit.xml` 与 `report.md`/`report.docx`/`report.pdf` |
| 报告对比 | `GET /api/v1/report-compare?run_ids=<a>&run_ids=<b>` | 返回对比结果与 Markdown，至少 2 个 run |
| 鉴权 | 配置 `GO_STRESS_API_TOKEN` 后访问 | 未带令牌写操作 401；`/healthz`、`/runs/*` 匿名可读；审计接口可查到拒绝记录 |
| 持久化 | 配置 `GO_STRESS_DATABASE_URL`，重启 Master | 运行历史仍在；产物目录与 PG 记录一致 |
| CSV 分片 | 3 个 Slave 分别注入 0/1/2 | 各片行数符合 `ceil((total-index)/shard_count)`，请求参数无重复、无遗漏 |
| 清理 | 等保留期或手动构造过期产物 | 每 30 分钟清理一次，超过 `GO_STRESS_REPORT_RETENTION` 的产物与聚合数据被删除 |

## 相关文档

- [Kubernetes 部署指南](../../DEPLOY.md)
- [分布式压测专题](../architecture/distributed.md)
- [存储与报告](reports.md)
- [配置与变量](../guides/config.md)
- [命令行参数](../guides/cli.md)
- [部署脚本说明](../../deploy/README.md)
