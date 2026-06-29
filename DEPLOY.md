# go-stress Kubernetes 部署指南（Helm / Kustomize）

面向 Kubernetes 的完整部署手册，按「先跑起来 → 理解架构 → 生产配置 → 验证 → 排障」组织

- 只想尽快部署：看 [1. 五分钟快速部署](#1-五分钟快速部署)
- 要上生产：看 [3. 令牌与密钥](#3-令牌与密钥)、[4. 生产 values 模板](#4-生产-values-模板)、[8. 安全清单](#8-安全清单)
- 出问题：看 [7. 故障排查](#7-故障排查)

---

## 1. 五分钟快速部署

### 1.1 前置条件

| 项 | 要求 |
|:---|:-----|
| Kubernetes | 1.24+（提供 `coordination.k8s.io/v1` Lease 即可） |
| Helm | 3.x（Helm 方式）或使用 kubectl 内置 Kustomize |
| 镜像 | 集群能访问 `ghcr.io/kamalyes/go-stress`，或提前推送到私有仓库并配置 `image.pullSecrets` |
| 资源 | 最少 1 个 Master + 1 个 Slave；默认 requests 合计约 0.7 CPU / 0.75Gi |

镜像标签规则：

| 标签 | 生成时机 | 用途 |
|:-----|:---------|:-----|
| `latest` | 默认分支每次构建 | 会被覆盖，无法回滚，不建议生产使用 |
| `sha-<短哈希>` | 每次构建 | 不可变，测试环境与回滚使用 |
| `<版本号>` / `<主>.<次>` | 推送 `v*.*.*` tag | 正式发版 |

```bash
# 确认集群与工具可用
kubectl cluster-info
helm version
```

未安装 helm 时二选一：

```bash
# 安装 helm 3
# macOS
brew install helm
# Linux
curl -fsSL https://raw.githubusercontent.com/helm/helm/main/scripts/get-helm-3 | bash
```

或者不装 helm，直接用 kubectl 内置的 Kustomize 部署，见 [5. Kustomize 部署](#5-kustomize-部署)

### 1.2 一条命令安装

推荐加上 `fullnameOverride=go-stress`，让资源名固定为 `go-stress-master` / `go-stress-slave` / `go-stress-master`（Service），便于脚本与排障；不设置时资源名默认是 `<release>-go-stress-*`

chart 随 Release 附件发布，下面所有命令直接走远程地址，无需克隆仓库：

```bash
# 按实际发布的 Release 版本替换
VERSION=v2.0.2
CHART_URL="https://github.com/kamalyes/go-stress/releases/download/${VERSION}/go-stress-${VERSION#v}.tgz"

helm upgrade --install stress "$CHART_URL" \
  --namespace stress --create-namespace \
  --set fullnameOverride=go-stress \
  --set image.tag=sha-<短哈希> \
  --set slave.replicas=6 \
  --set master.apiToken="$(openssl rand -hex 16)"
```

后续章节的 `helm` 命令都沿用这里的 `CHART_URL` 变量

### 1.3 验证与访问

```bash
# 期望：master 一个 Pod 1/1 Ready（主副本），另一个 0/1 Ready（备副本，属正常现象）
#       slave 全部 Running 且 Ready
kubectl -n stress get pods -o wide

# 主副本选出 Leader、Slave 注册成功
kubectl -n stress logs deploy/go-stress-master --tail=50 | grep -i "leader"
kubectl -n stress logs deploy/go-stress-slave --tail=50 | grep -i "registered"

# 本地端口转发
kubectl -n stress port-forward svc/go-stress-master 8080:8080
```

浏览器打开 `http://localhost:8080/distributed/`，在「节点」页能看到全部 Slave 即部署成功

健康检查与接口验证：

```bash
curl -fsS http://localhost:8080/healthz
curl -s http://localhost:8080/api/v1/slaves
curl -s http://localhost:8080/metrics | head
```

跑一轮冒烟任务（若开启了 `master.apiToken`，请求头需带 `Authorization: Bearer <token>`）：

```bash
TOKEN='<api-token>'

# 创建任务（concurrency=300 时按 workers-per-slave=100 会选 3 个 Slave 参与）
curl -sS -X POST http://localhost:8080/api/v1/tasks \
  -H "Authorization: Bearer ${TOKEN}" \
  -H 'Content-Type: application/json' \
  -d '{"config_file":"protocol: http\nurl: https://httpbin.org/get\nconcurrency: 300\nrequests: 100"}'

# 启动任务
curl -sS -X POST http://localhost:8080/api/v1/tasks/<task_id>/start \
  -H "Authorization: Bearer ${TOKEN}"

# 终态报告
open "http://localhost:8080/runs/<run_id>/index.html"
```

---

## 2. 部署前先理解架构

### 2.1 组件与端口

```mermaid
graph TB
    subgraph K8S["Kubernetes 集群（namespace: stress）"]
        subgraph MASTER["Master Deployment（replicas=2，Lease 选主）"]
            M1["主副本<br/>HTTP 8080 / gRPC 9090 / probe 8081"]
            M2["备副本<br/>仅 probe 8081 存活"]
        end
        LEASE[("Lease<br/>go-stress-master")]
        SVC["Service go-stress-master<br/>8080 / 9090"]
        subgraph SLAVE["Slave Deployment（replicas=N）"]
            S1["Slave Pod<br/>gRPC 9090 / realtime 8088"]
            S2["Slave Pod<br/>gRPC 9090 / realtime 8088"]
        end
        PVC[("PVC go-stress-runs<br/>/var/lib/go-stress/runs")]
        PROM["Prometheus / Grafana"]
    end

    USER["用户浏览器 / API"] -->|port-forward / Ingress| SVC
    SVC --> M1
    M1 -.->|抢主 / 续约| LEASE
    M2 -.->|待命重试| LEASE
    S1 & S2 -->|注册 / 心跳 / 上报| SVC
    S1 & S2 -->|HTTP 压测流量| TARGET["被测目标"]
    M1 --> PVC
    M1 --> PROM
```

| 组件 | 端口 | 说明 |
|:-----|:-----|:-----|
| Master | 8080 | Web 控制台、REST API、报告产物、`/metrics` |
| Master | 9090 | Slave 注册、心跳、任务派发、统计上报的 gRPC 入口 |
| Master | 8081 | 选主期间的探针端口，`/livez` 恒 200、`/readyz` 反映是否 Leader |
| Slave | 9090 | 接收 Master 反向派发的任务 |
| Slave | 8088 | 实时报告端口 |

关键点：

- 单镜像多角色，靠 `GO_STRESS_MODE` 切换，不需要为 Master / Slave 分别构建镜像
- Master 不读取配置文件，压测配置随任务从控制台或 API 下发
- `GO_STRESS_MAX_CONCURRENCY`（默认 5）是单 Slave 同时承接的**任务数**，不是任务内部并发，任务内部并发由任务配置决定

### 2.2 Master 主备

- 默认 `master.replicas=2` + `master.leaderElect=true`，两个副本竞争同一个 Lease（默认 `go-stress-master`）
- 只有抢到 Lease 的副本会监听 8080 / 9090 并通过 readiness；备副本只开 8081 探针端口，所以 `kubectl get pods` 看到一个 `0/1 Ready` 是**正常现象**
- 主副本失联后最长 15s（Lease 有效期）内备副本接管，Slave 经 Service 重新注册，无需人工介入
- Master Deployment 使用 `strategy: Recreate`，滚动更新时先停旧 Pod 再起新 Pod；**不要改成 RollingUpdate**，否则备副本 readiness 恒为 false 会导致更新互锁
- 选主需要 RBAC：Helm 会自动创建 ServiceAccount + Role + RoleBinding（仅授权该 Lease）；关闭 `serviceAccount.create` 时需自行提供等价权限
- 多副本任务 ID 冲突已处理：`GO_STRESS_WORKER_ID` 缺省从 `POD_NAME` 派生

### 2.3 主备切换时的行为

| 层面 | 行为 |
|:-----|:-----|
| 任务状态 | Master 内存保存，切换后旧任务在新主无记录，任务视角以重新发起为准 |
| 统计上报 | Slave 本地缓冲，断线期间不丢，重连后补报，新主按 taskID 自动建档 |
| 任务执行 | `GO_STRESS_ABORT_ON_MASTER_LOST=true`（默认开启）时，Slave 心跳失败 3 个周期（15s）后中止当前任务，避免孤儿任务裸跑 |
| 报告产物 | 落 PVC，切换后仍可访问 |

### 2.4 数据持久化

| 数据 | 位置 | K8s 持久化方式 |
|:-----|:-----|:---------------|
| 报告产物、用例库、压测计划、凭证库、公共数据源、快照 | `/var/lib/go-stress/runs`（`GO_STRESS_ARTIFACT_DIR`） | Helm 默认创建 PVC，Master 挂载 |
| 控制台资产（可选） | 外部 PostgreSQL | 通过 `master.extraEnv` 注入 `GO_STRESS_DATABASE_URL` |
| AI 助手会话 / 记忆 | `/home/stress/.go-stress` | Helm 未挂卷，Pod 重建会丢失；需要保留时自行挂载 |

未配置 `GO_STRESS_DATABASE_URL` 时，控制台目录树、用例、计划、凭证、快照均以本地文件形式存放在 `GO_STRESS_ARTIFACT_DIR` 下，随 Master PVC 一起持久化；接入 PostgreSQL 后这些资产入库，Master 启动时自动迁移表结构

---

## 3. 令牌与密钥

三个密钥作用不同，不要混用：

| 密钥 | 环境变量 | 作用范围 | 说明 |
|:-----|:---------|:---------|:-----|
| API 令牌 | `GO_STRESS_API_TOKEN` | Master | 控制台管理接口鉴权，留空不鉴权；`GO_STRESS_API_STRICT=true` 时只读接口也要求令牌 |
| 注册密钥 | `GO_STRESS_MASTER_SECRET` | Master | Slave 注册 Token 的签发密钥，生产必须替换默认值 |
| 连接口令 | `GO_STRESS_CONN_KEY` | Master + 全部 Slave | 加密连接信息与凭证库的口令，**两端必须一致**，不一致时连接型任务会直接报错 |

API 令牌两种配置方式：

```bash
# 方式 A：直接给值（Helm 会创建 Secret，值会进入 Helm release 存储）
--set master.apiToken="$(openssl rand -hex 16)"

# 方式 B：自建 Secret（推荐生产使用），键名必须是 api-token
kubectl -n stress create secret generic go-stress-api \
  --from-literal=api-token="$(openssl rand -hex 16)" \
  --dry-run=client -o yaml | kubectl apply -f -

helm upgrade --install stress "$CHART_URL" -n stress \
  --set fullnameOverride=go-stress \
  --set master.existingSecret=go-stress-api
```

注册密钥与连接口令通过共享 Secret + `extraEnv` 注入：

```bash
kubectl -n stress create secret generic go-stress-shared \
  --from-literal=master-secret="$(openssl rand -hex 32)" \
  --from-literal=conn-key="$(openssl rand -hex 32)" \
  --dry-run=client -o yaml | kubectl apply -f -
```

令牌校验规则：

- 默认只管控写操作（创建 / 启动 / 停止 / 重试等），浏览器控制台同源操作无需令牌
- `curl` / CI 等机器写操作带 `Authorization: Bearer <token>` 或 `X-API-Token`
- `/healthz`、`/metrics`、`/runs/` 保持匿名可读
- 管理操作会写入审计缓冲，`GET /api/v1/audit` 可查最近记录

---

## 4. 生产 values 模板

保存为 `my-values.yaml`，按实际环境替换镜像标签、副本数与资源：

```yaml
# 固定资源名前缀：Deployment / Service / PVC / Secret 均为 go-stress-*
fullnameOverride: go-stress

image:
  repository: ghcr.io/kamalyes/go-stress
  tag: sha-<短哈希>          # 生产必须使用不可变标签
  pullPolicy: IfNotPresent
  pullSecrets: []            # 私有仓库时填 imagePullSecrets

serviceAccount:
  create: true               # 自动创建 SA 与选主 RBAC

master:
  replicas: 2                # 双副本主备；单副本调试可设 1
  leaderElect: true
  leaseName: go-stress-master
  probePort: 8081
  existingSecret: go-stress-api   # 自建 Secret，键名 api-token
  apiStrict: false                # true 时只读接口也要令牌
  corsOrigins: []                 # 空表示 *
  outputUrl: ""                   # 可选：kafka://broker:9092/topic?detail=failed

  persistence:
    enabled: true
    size: 50Gi
    storageClass: ""              # 留空用集群默认 StorageClass
    accessMode: ReadWriteOnce
    retention: 168h               # 报告产物保留 7 天

  resources:
    requests:
      cpu: 200m
      memory: 256Mi
    limits:
      cpu: "1"
      memory: 1Gi

  extraEnv:
    - name: GO_STRESS_MASTER_SECRET
      valueFrom:
        secretKeyRef:
          name: go-stress-shared
          key: master-secret
    - name: GO_STRESS_CONN_KEY
      valueFrom:
        secretKeyRef:
          name: go-stress-shared
          key: conn-key
    # 可选：接入外部 PostgreSQL，控制台资产入库
    # - name: GO_STRESS_DATABASE_URL
    #   valueFrom:
    #     secretKeyRef:
    #       name: go-stress-shared
    #       key: database-url

slave:
  replicas: 6
  region: default
  maxConcurrency: 5              # 单 Slave 同时承接的任务数
  abortOnMasterLost: true        # 主备切换期间中止孤儿任务
  resources:
    requests:
      cpu: 500m
      memory: 512Mi
    limits:
      cpu: "2"
      memory: 2Gi
  extraEnv:
    - name: GO_STRESS_CONN_KEY
      valueFrom:
        secretKeyRef:
          name: go-stress-shared
          key: conn-key

# 压测节点按 CPU 自动扩缩（Slave 是 CPU 密集型）
autoscaling:
  enabled: false
  minReplicas: 3
  maxReplicas: 20
  targetCPUUtilizationPercentage: 70

metrics:
  scrapeAnnotations: true        # Pod 上打 prometheus.io/* 注解
  serviceMonitor:
    enabled: false               # 集群有 Prometheus Operator 时再开
    interval: 15s
    labels: {}
```

```bash
helm upgrade --install stress "$CHART_URL" \
  --namespace stress --create-namespace \
  -f my-values.yaml
```

### 4.1 values 字段速查

| 字段 | 默认值 | 说明 |
|:-----|:-------|:-----|
| `fullnameOverride` | `""` | 资源名前缀，设为 `go-stress` 时资源名与 Kustomize 清单一致 |
| `image.tag` / `image.pullPolicy` | `latest` / `IfNotPresent` | 换标签后若节点已有同名镜像，需设 `Always` 或使用不可变标签 |
| `master.replicas` | `2` | 双副本主备 |
| `master.leaderElect` | `true` | 开启 Lease 选主 |
| `master.leaseName` | `go-stress-master` | Lease 名，修改后 RBAC `resourceNames` 会随模板同步 |
| `master.probePort` | `8081` | 选主探针端口 |
| `master.apiToken` / `master.existingSecret` | 空 | API 令牌值 / 自建 Secret 名（键名 `api-token`） |
| `master.apiStrict` | `false` | `true` 时只读接口也要求令牌 |
| `master.corsOrigins` | `[]` | 允许的跨域来源，空为 `*` |
| `master.outputUrl` | `""` | Master 结果投递地址 |
| `master.persistence.*` | 开启 / 20Gi / 168h | 报告产物 PVC、存储类、保留期 |
| `master.extraEnv` | `[]` | 追加环境变量，可引用 Secret |
| `master.resources` | 200m/256Mi → 1C/1Gi | Master 资源 |
| `slave.replicas` | `3` | Slave 副本数 |
| `slave.region` | `default` | 节点区域标签，可按区域调度 |
| `slave.maxConcurrency` | `5` | 单节点同时承接任务数 |
| `slave.abortOnMasterLost` | `true` | Master 失联 15s 后中止当前任务 |
| `slave.extraEnv` / `slave.resources` | `[]` / 500m/512Mi → 2C/2Gi | Slave 扩展与资源 |
| `service.type` / `httpPort` / `grpcPort` | `ClusterIP` / 8080 / 9090 | Service 暴露方式与端口 |
| `autoscaling.*` | 关闭 / 3-20 / 70% | Slave HPA |
| `metrics.scrapeAnnotations` | `true` | Prometheus 自动发现注解 |
| `metrics.serviceMonitor.enabled` | `false` | 创建 ServiceMonitor（需 CRD） |
| `securityContext` | 非 root / uid 10001 | 容器安全上下文 |

### 4.2 常用操作

```bash
# 扩容 / 缩容 Slave
kubectl -n stress scale deploy/go-stress-slave --replicas=10

# 升级到新镜像（不可变标签直接换 tag）
helm upgrade stress "$CHART_URL" -n stress \
  -f my-values.yaml --set image.tag=sha-<新短哈希>

# 使用 latest 时必须强制拉取
helm upgrade stress "$CHART_URL" -n stress \
  -f my-values.yaml --set image.tag=latest --set image.pullPolicy=Always

# 回滚
helm history stress -n stress
helm rollback stress <revision> -n stress

# 开启 HPA
helm upgrade stress "$CHART_URL" -n stress \
  -f my-values.yaml --set autoscaling.enabled=true

# 关闭持久化（报告随 Pod 重建丢失，仅调试使用）
helm upgrade stress "$CHART_URL" -n stress \
  -f my-values.yaml --set master.persistence.enabled=false

# 使用已有 PVC
helm upgrade stress "$CHART_URL" -n stress \
  -f my-values.yaml --set master.persistence.existingClaim=my-runs-pvc

# 卸载（PVC 默认保留，需要清理时手动删除）
helm uninstall stress -n stress
kubectl -n stress delete pvc go-stress-runs
```

### 4.3 集群外访问控制台

方式一：改 Service 类型

```bash
helm upgrade stress "$CHART_URL" -n stress \
  -f my-values.yaml --set service.type=NodePort
# 或 LoadBalancer
```

方式二：挂 Ingress（推荐，同时关闭 AI 助手 SSE 的代理缓冲）

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: go-stress
  namespace: stress
  annotations:
    nginx.ingress.kubernetes.io/proxy-buffering: "off"       # AI 助手 SSE 流式输出
    nginx.ingress.kubernetes.io/proxy-read-timeout: "3600"
    nginx.ingress.kubernetes.io/proxy-send-timeout: "3600"
    nginx.ingress.kubernetes.io/proxy-body-size: "512m"     # 用例 zip 上传与大报告
spec:
  ingressClassName: nginx
  rules:
    - host: stress.example.com
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: go-stress-master
                port:
                  number: 8080
```

Slave 与 Master 之间始终走集群内 Service 的 9090，不受外部 Ingress 影响

---

## 5. Kustomize 部署

仓库同时提供 Kustomize 清单，能力与 Helm 等价，适合不想引入 helm 的团队，同样全部走远程地址

| overlay | 内容 |
|:--------|:-----|
| `local` | namespace `stress`，Master 1 副本 + Slave 3 副本，镜像 tag `local` |
| `prod` | namespace `stress`，Master 2 副本 + Slave 5 副本，带 HPA 与 ServiceMonitor |

```bash
# 生产形态（ref 用不可变 tag）
REF=v2.0.2
kubectl apply -k "github.com/kamalyes/go-stress//deploy/k8s/overlays/prod?ref=${REF}"

# 测试 / 本地集群（镜像 tag 为 local，需集群内已有对应镜像，见 5.1）
kubectl apply -k "github.com/kamalyes/go-stress//deploy/k8s/overlays/local?ref=${REF}"
```

### 5.1 测试 overlay 的镜像

`local` overlay 的镜像 tag 固定为 `local`，集群里没有该镜像会 ImagePullBackOff，三选一：

```bash
# 方式 A：从远程仓库拉源码构建并导入集群
git clone --depth 1 https://github.com/kamalyes/go-stress.git
docker build -f go-stress/deploy/Dockerfile -t ghcr.io/kamalyes/go-stress:local go-stress

# kind
kind load docker-image ghcr.io/kamalyes/go-stress:local
# minikube
minikube image load ghcr.io/kamalyes/go-stress:local
# k3s
docker save ghcr.io/kamalyes/go-stress:local | sudo k3s ctr images import -

# 方式 B：推送到自己的仓库后，在自定义 kustomization 里覆盖镜像
docker tag ghcr.io/kamalyes/go-stress:local registry.example.com/go-stress:local
docker push registry.example.com/go-stress:local

# 方式 C：直接用正式发布镜像，跳过 local overlay，使用 5.2 的自定义 kustomization
```

### 5.2 自定义镜像与副本（远程 overlay 作为 base）

不克隆仓库，用一份本地 `kustomization.yaml` 引用远程 overlay 并覆盖镜像标签与副本数：

```bash
mkdir -p go-stress-k8s && cd go-stress-k8s

cat > kustomization.yaml <<'EOF'
resources:
  - github.com/kamalyes/go-stress//deploy/k8s/overlays/prod?ref=v2.0.2
images:
  - name: ghcr.io/kamalyes/go-stress
    newTag: sha-<短哈希>
replicas:
  - name: go-stress-slave
    count: 10
EOF

kubectl apply -k .
```

注意：

- 远程 `prod` overlay 包含 `servicemonitor.yaml`，集群未安装 Prometheus Operator 时会报找不到 CRD，此时改用 Helm 方式并保持 `metrics.serviceMonitor.enabled=false`
- Master 的 API 令牌从名为 `go-stress-api` 的 Secret 读取（`optional: true`），创建方式与 Helm 相同

```bash
kubectl -n stress create secret generic go-stress-api \
  --from-literal=api-token="$(openssl rand -hex 16)" \
  --dry-run=client -o yaml | kubectl apply -f -
```

- 远程清单默认 `GO_STRESS_LEASE_NAME=go-stress-master`；需要改 Lease 名时使用 Helm 的 `master.leaseName`，RBAC 会随模板同步
- 副本数也可 apply 后直接 `kubectl -n stress scale deploy/go-stress-slave --replicas=10` 调整

---

## 6. 可观测

### 6.1 Prometheus

Helm 默认在 Master Pod 上打抓取注解（`metrics.scrapeAnnotations=true`）：

```yaml
prometheus.io/scrape: "true"
prometheus.io/port: "8080"
prometheus.io/path: "/metrics"
```

使用 Prometheus Operator 时开启 ServiceMonitor：

```bash
helm upgrade stress "$CHART_URL" -n stress \
  -f my-values.yaml \
  --set metrics.serviceMonitor.enabled=true \
  --set-json 'metrics.serviceMonitor.labels={release="kube-prometheus-stack"}'
```

指标口径（Master `/metrics`）：

| 指标 | 说明 |
|:-----|:-----|
| `go_stress_slaves_total{state}` | 各状态节点数 |
| `go_stress_slave_heartbeat_age_seconds{slave_id,region}` | 心跳延迟，>15s 可判定失联 |
| `go_stress_tasks_total{state}` | 任务数 |
| `go_stress_run_requests_total{run_id}` / `_success_total` / `_failed_total` | 请求计数 |
| `go_stress_run_qps{run_id}` | 实际到达率 |
| `go_stress_run_expected_qps{run_id}` | 目标速率 |
| `go_stress_run_latency_seconds{run_id,quantile}` | P50 / P90 / P95 / P99 |
| `go_stress_run_info{run_id,state,protocol,target,spec_hash}` | 元信息，恒为 1 |

### 6.2 告警与看板

```bash
# 告警规则（Release 附件直链）
kubectl apply -f https://github.com/kamalyes/go-stress/releases/latest/download/prometheus-rules.yaml

# Grafana 看板：Dashboards → Import → 上传 JSON
curl -fsSL https://github.com/kamalyes/go-stress/releases/latest/download/grafana-dashboard.json -o go-stress-dashboard.json
```

重点告警含义：

| 告警 | 含义 | 先查什么 |
|:-----|:-----|:---------|
| `GoStressAchievedBelowTarget` | 实际 QPS 低于目标 95% | 压测节点是否压满、网络是否打满 |
| `GoStressNoSlavesOnline` | 没有可用 Slave | Slave Deployment、注册链路、Service |
| `GoStressSlaveHeartbeatStale` | 某节点心跳超过 15s | 节点 Pod 状态、网络、OOM |
| `GoStressRunErrorRateHigh` | 失败率超过 1% | 状态码分布、错误分组、断言是否过严 |
| `GoStressThresholdFailed` | 达标线未通过 | 报告门槛项 |

先看 `go_stress_run_expected_qps` 与 `go_stress_run_qps` 的缺口：缺口大说明压力没打上去，优先扩 Slave 或提高并发，而不是直接判定被测系统扛不住

---

## 7. 故障排查

### 7.1 快速定位命令

```bash
kubectl -n stress get pods -o wide
kubectl -n stress get svc,pvc,secret
kubectl -n stress describe pod -l app.kubernetes.io/name=go-stress,app.kubernetes.io/component=master
kubectl -n stress logs deploy/go-stress-master --tail=100
kubectl -n stress logs deploy/go-stress-slave --tail=100
kubectl -n stress get events --sort-by=.lastTimestamp | tail -20
```

### 7.2 常见问题

| 现象 | 原因 | 处理 |
|:-----|:-----|:-----|
| Master 一个 Pod 一直 0/1 Ready | 备副本等待 Lease，不监听 8080，属正常 | 不用处理，看日志确认主副本已当选 Leader |
| 两个 Master 都未 Ready | RBAC 无 Lease 权限 / Lease 名不一致 / 未处于 in-cluster 环境 | 检查 `kubectl auth can-i update leases -n stress --as=system:serviceaccount:stress:go-stress-master`，确认 `leaseName` 与 Role 的 `resourceNames` 一致 |
| 两个 Master 都 Ready 或互相抢占 | 未开启选主或 Lease 过期时间异常 | 确认 `master.leaderElect=true`，检查 `kubectl -n stress get lease go-stress-master -o yaml` |
| Slave 未出现在节点页 | Service / gRPC 不通、Master 未 Ready、注册密钥不一致 | 确认 `GO_STRESS_MASTER_ADDR` 为 `<service>:9090`，Service 有可用 Endpoint，Master 与 Slave 的 `GO_STRESS_MASTER_SECRET` 一致 |
| helm upgrade 卡住不收敛 | 有人把 Master 改成了 RollingUpdate | 恢复 `strategy: Recreate`，删除卡住的旧 Pod |
| 镜像拉取失败（ImagePullBackOff） | 私有仓库缺 `pullSecrets` / 节点架构不匹配 / 本地 overlay tag 未导入 | 配置 `image.pullSecrets`，确认镜像支持 amd64/arm64，本地 overlay 按 5.1 导入镜像 |
| 升级后还是旧版本 | `latest` + `IfNotPresent`，节点复用旧镜像 | 换 `sha-<短哈希>` 或设置 `image.pullPolicy=Always` |
| 任务只用到 1 个 Slave | Master 按 `并发 / workers-per-slave`（默认 100）选节点 | 提高任务并发（如 500 并发约用 5 个节点）或增加 `slave.replicas` |
| SQL / Redis / Kafka 任务在 Slave 上报错 | Master 与 Slave 的 `GO_STRESS_CONN_KEY` 不一致 | 用同一个 Secret 注入到 `master.extraEnv` 与 `slave.extraEnv` |
| 报告 404 或重启后丢失 | `persistence.enabled=false`、PVC 未绑定、保留期到期 | 确认 PVC Bound 且 Master 已挂载 `/var/lib/go-stress/runs`，检查 `retention` |
| 控制台数据（用例 / 计划）重建后丢失 | 同样依赖 PVC 或外部 PostgreSQL | 确认 PVC 保留，或通过 `master.extraEnv` 接入 PostgreSQL |
| AI 助手历史会话重建后丢失 | Helm 未挂载 `/home/stress/.go-stress` | 需要保留时自行挂载 PVC（含会话、记忆、模型设置） |
| apply Kustomize 报找不到 ServiceMonitor | 集群无 Prometheus Operator CRD | 改用 Helm 方式部署，保持 `metrics.serviceMonitor.enabled=false` |
| Master 切换后旧任务查不到 | 任务状态保存在 Master 内存，不迁移 | 重新发起任务；统计与报告不丢，Slave 侧 `abortOnMasterLost` 已止损 |
| 压测到达率不足 | Slave 资源打满 / 网络瓶颈 / HPA 未生效 | 看缺口指标与 Pod CPU/内存，扩 Slave 并检查资源 limits |
| 控制台页面打开但 API 401/403 | 开启了 API 令牌，curl 未带请求头 | 请求加 `Authorization: Bearer <token>`，或确认 `master.existingSecret` 指向正确 Secret |
| AI 助手不流式 / 超时 | Ingress 开启代理缓冲或超时过短 | 按 4.3 配置 `proxy-buffering: off` 与长超时 |

---

## 8. 安全清单

- [ ] 生产必须通过 Secret 注入 `GO_STRESS_API_TOKEN`、`GO_STRESS_MASTER_SECRET`、`GO_STRESS_CONN_KEY`，不要使用默认值
- [ ] 优先使用 `master.existingSecret`，避免令牌值进入 Helm release 存储
- [ ] `GO_STRESS_CONN_KEY` 在 Master 与全部 Slave 保持一致，更换后旧凭证与连接信息需要重新填写
- [ ] gRPC 9090 为明文传输，只在集群内网暴露，不要通过公网 Ingress / NodePort 暴露 9090
- [ ] 对外只暴露 8080（Ingress 或 LoadBalancer），并启用 `master.apiToken`；隔离环境之外开启 `master.apiStrict=true`
- [ ] 不要对公网暴露集群外 Slave 的 gRPC 端口，跨机接入走内网或 VPN
- [ ] 报告产物与凭证依赖 `GO_STRESS_CONN_KEY`，迁移集群时一并迁移 PVC 与该 Secret
- [ ] 定期备份 PVC 或 PostgreSQL，按 `master.persistence.retention` 设置合理保留期

---

## 9. 相关文档

- [deploy/README.md](https://github.com/kamalyes/go-stress/blob/master/deploy/README.md) — 镜像标签规则、批量接入 Slave、跨机接入
- [分布式模式](https://github.com/kamalyes/go-stress/blob/master/docs/architecture/distributed.md) — 分布式模式、任务 API、用例库与计划
- [集群搭建](https://github.com/kamalyes/go-stress/blob/master/docs/operations/cluster-setup.md) — 集群搭建手册、运行时序图、验收清单
- [存储与报告](https://github.com/kamalyes/go-stress/blob/master/docs/operations/reports.md) — 报告产物、指标口径、Prometheus 与 Grafana
- [命令行参考](https://github.com/kamalyes/go-stress/blob/master/docs/guides/cli.md) — 命令行参数全表
