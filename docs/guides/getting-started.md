# 快速开始

目标：**不装 Go、不克隆仓库**，5 分钟内跑完第一轮压测并看到报告

读完你会掌握三件事：怎么装、怎么发一轮压、怎么判断结果好不好进阶用法再看对应专题文档

---

## 0. 30 秒版

已经装好了 go-stress 的话，直接：

```bash
go-stress plan -url https://httpbin.org/get -c 10 -n 100   # 先预检，不发压
go-stress -url https://httpbin.org/get -c 10 -n 100 -no-wait
```

第二条命令跑完会在 `stress-report/<时间戳>/` 生成 HTML 报告：

```bash
# macOS
open "stress-report/$(ls -t stress-report | head -1)/index.html"
# Linux
xdg-open "stress-report/$(ls -t stress-report | head -1)/index.html"
# Windows（PowerShell）
start "stress-report\$(Get-ChildItem stress-report | Sort-Object Name -Descending | Select-Object -First 1)\index.html"
```

> `httpbin.org` 是公共演示服务，可能限流换成你自己的健康检查接口即可，后面所有示例同理

---

## 1. 安装（三选一）

### 方式 A：一键脚本（推荐，本机直接压）

macOS / Linux，无需 Go 环境：

```bash
curl -fsSL https://github.com/kamalyes/go-stress/releases/latest/download/install.sh | sh
go-stress version
```

装到指定目录或指定版本：

```bash
curl -fsSL https://github.com/kamalyes/go-stress/releases/latest/download/install.sh | INSTALL_DIR=~/bin sh
curl -fsSL https://github.com/kamalyes/go-stress/releases/latest/download/install.sh | VERSION=v2.0.2 sh
```

Windows：从 [Releases](https://github.com/kamalyes/go-stress/releases) 下载 `go-stress-windows-amd64.exe`，或已有 Go 时 `go install github.com/kamalyes/go-stress/cmd/go-stress@latest`

### 方式 B：Docker（不改本机环境，适合团队共用一套）

```bash
curl -fsSL https://github.com/kamalyes/go-stress/releases/latest/download/docker-compose.yml -o docker-compose.yml
docker compose up -d --scale slave=8
```

然后打开 <http://localhost:8080>，在页面上创建并启动任务

- Master：8080（控制台 / API / 报告）、9090（Slave 注册）
- Slave：默认 3 个，`--scale slave=8` 即扩到 8 个，不需要改配置
- 报告产物落在容器卷 `runs` 里，重启不丢

> 如果 `ghcr.io` 镜像拉不下来（未发布或没有权限），在仓库目录本地构建后用环境变量覆盖：
>
> ```bash
> docker build -f deploy/Dockerfile -t ghcr.io/kamalyes/go-stress:local .
> GO_STRESS_IMAGE=ghcr.io/kamalyes/go-stress:local docker compose up -d --scale slave=8
> ```

### 方式 C：源码或预编译二进制

需要 Go 1.27+：

```bash
git clone https://github.com/kamalyes/go-stress.git
cd go-stress
go build -o go-stress ./cmd/go-stress   # 或 make build-web，产物在 bin/go-stress
```

预编译二进制覆盖 linux / darwin / windows / freebsd / openbsd / netbsd 与多种架构，见 Releases

> `-storage sqlite` 需要 CGO；容器镜像默认 `CGO_ENABLED=0`，要用 SQLite 请选 `badger`（纯 Go）或自行以 CGO 构建

---

## 2. 第一次压测

### 2.1 先预检：不花一分钱找出配错

```bash
go-stress plan -url https://httpbin.org/get -c 10 -n 100
```

输出会告诉你：协议、目标、并发、预计请求数、达标线、建议 Slave 数，以及**目标是否连得上**配置写错或目标不通时以退出码 1 结束，不会白跑一轮

### 2.2 发压

```bash
# 10 并发，每个并发 100 个请求，共 1000 个
go-stress -url https://httpbin.org/get -c 10 -n 100 -no-wait
```

常用变体：

```bash
# 按时长压 30 秒
go-stress -url https://httpbin.org/get -c 50 -duration 30s -no-wait

# 定速 500 QPS（测「固定到达率下延迟如何」）
go-stress -url https://httpbin.org/get -c 100 -duration 1m -qps 500 -no-wait

# POST JSON
go-stress -url https://httpbin.org/post -method POST \
  -H "Content-Type: application/json" -data '{"hello":"world"}' \
  -c 10 -n 100 -no-wait
```

`-c` 是并发，`-n` 是**每个并发**的请求数，总数 = `c × n`

### 2.3 读懂结果

默认报告目录结构：

```
stress-report/<时间戳>/
├── index.html      # 打开这个看图表
├── report.json     # 原始指标与明细
├── report.css / report.js / report_actions.js
└── junit.xml       # 只有配置了 thresholds 才有
```

先看四个数：

| 指标 | 怎么看 |
|:-----|:-------|
| **成功率** | 先看它低于 99% 时直接看 `errors`，多数是 DNS / 端口 / 鉴权问题，不是性能问题 |
| **QPS** | 总请求数 ÷ 总耗时定速压测时若明显低于 `-qps`，先怀疑**并发不够**或**压测机打满** |
| **P95 / P99** | 大多数用户与长尾用户的体感P99 是 P50 的数倍，通常意味着 GC、锁竞争或慢查询 |
| **状态码分布** | 502/503 增多往往是被测服务过载，429 则是限流生效 |

压测过程中浏览器打开 <http://localhost:8088> 可以看实时曲线；按 Ctrl+C 结束CI 或脚本场景加 `-no-wait`，跑完即退出

---

## 3. 把一次压测固化成 YAML（推荐）

命令行适合试水，团队协作应该把场景写进版本管理新建 `smoke.yaml`：

```yaml
protocol: http
url: https://httpbin.org/get
concurrency: 20
duration: 30s

# 达标线：不满足时进程以 99 退出，CI 可直接卡门禁
thresholds:
  http_req_duration: ["p(95)<500", "p(99)<1000"]
  http_req_failed: ["rate<0.01"]

# 可选：分阶段爬坡，看系统从哪个速率开始劣化
advanced:
  stages:
    - { duration: 1m, target_qps: 100 }
    - { duration: 2m, target_qps: 500 }
```

运行：

```bash
go-stress plan -config smoke.yaml      # 先预检
go-stress -config smoke.yaml -no-wait
echo $?                                # 0 通过 / 99 未达标 / 1 执行失败
```

远程拿现成示例（需要本地靶机配合，见下一节）：

```bash
curl -fsSL https://github.com/kamalyes/go-stress/releases/latest/download/examples.tar.gz | tar -xz test-detail.yaml
```

### 本地靶机：不依赖任何外部服务

```bash
git clone --depth 1 https://github.com/kamalyes/go-stress.git
cd go-stress
go run ./internal/testutil/testserver                                      # 终端 1，监听 :3000
go run ./cmd/go-stress -config internal/testutil/testserver/examples/websocket-quick.yaml -no-wait   # 终端 2
```

测试资产在 `internal/testutil/testserver/`：`examples/` 是可直接运行的配置（HTTP、WebSocket、验证器、curl 导入与商城链路），`data/` 是 CSV 样本，`fixtures/` 是单测夹具，`mock/shop/` 是模拟商城（`go run ./internal/testutil/testserver/mock/shop`，默认 `:3901`）

---

## 4. 分布式：一台不够就加机器

单机打满网卡或 CPU 之前，压力就先到顶了分布式只需要一个 Master + N 个 Slave，**同一份场景**：

```bash
# 最快：compose 一键起 Master + 8 个 Slave
curl -fsSL https://github.com/kamalyes/go-stress/releases/latest/download/docker-compose.yml -o docker-compose.yml
docker compose up -d --scale slave=8
```

然后浏览 <http://localhost:8080>：

1. 创建任务：粘贴上面的 `smoke.yaml`，或上传文件；
2. 点「启动」，可选全部节点 / 指定节点 / 按区域；
3. 跑完在任务详情里拿报告链接：`http://localhost:8080/runs/<run_id>/index.html`，直接发群里

扩容只改一个数字：

```bash
docker compose up -d --scale slave=20
```

生产集群用 Kustomize 或 Helm，两者都基于标准 Deployment，不依赖 operator：

```bash
# Kustomize（kubectl 内置，远程 overlay）
kubectl apply -k "github.com/kamalyes/go-stress//deploy/k8s/overlays/prod?ref=v2.0.2"

# Helm（远程 chart，自定义 values）
CHART_URL="https://github.com/kamalyes/go-stress/releases/download/v2.0.2/go-stress-2.0.2.tgz"
helm upgrade --install stress "$CHART_URL" -n stress --create-namespace \
  --set fullnameOverride=go-stress \
  --set image.tag=v2.0.2 --set slave.replicas=10
```

完整部署、主备切换、节点选择见 [Kubernetes 部署指南](../../DEPLOY.md)、[分布式模式](../architecture/distributed.md) 与 [集群搭建](../operations/cluster-setup.md)

---

## 5. 接进 CI：让流水线自己判断过没过

```yaml
# .github/workflows/perf.yml
- name: Run performance gate
  run: |
    go-stress -config smoke.yaml -no-wait
```

- 达标 → 退出码 `0`
- 未达标 → 退出码 `99`，报告目录里有 `junit.xml`，可直接被 CI 展示为失败用例
- 执行失败（配置错误、目标不可达）→ 退出码 `1`

报告与 JUnit 默认都在 `stress-report/<时间戳>/`；需要固定位置时用 `-report-prefix`

---

## 6. 常见问题

**端口 8088 被占用，实时页打不开**
上一个压测进程还在驻留先 Ctrl+C 退出，或给不同任务设置不同的 `advanced.realtime_port`检查占用：`lsof -nP -iTCP:8088 -sTCP:LISTEN`

**成功率 0%，但延迟看起来正常**
先看报告里的 `errors``lookup ... no such host` 是 DNS，`connection refused` 是端口/防火墙，`401/403` 是鉴权0% 成功率九成是环境问题

**设了 `-qps 500`，实际只有 300**
定速是开环：并发要足以容纳在途请求，`并发 ≥ 目标 QPS × 预期延迟`500 QPS × 200ms 至少需要 100 并发；还可看 `/metrics` 里 `go_stress_run_qps` 与 `go_stress_run_expected_qps` 的缺口

**选了 `-storage sqlite` 启动就报错**
当前二进制是 `CGO_ENABLED=0` 构建的改用 `-storage badger`，或自行以 CGO 构建

**报告里没有 JUnit**
没配置 `thresholds` 就不会生成；这是门禁结论的载体，不是必产物

---

## 7. 最佳实践清单

1. **先 plan 再发压**：配置错误在预检阶段暴露，比跑完再看报告便宜
2. **固定到达率优先**：容量规划与 SLO 验证用 `-qps` / `stages`；只有模拟真实用户时才用「并发 + 思考时间」
3. **数据要打散**：同一账号打一万次，缓存、唯一索引、限流全会把结果带偏，用 `csv_data`
4. **达标线写进配置**：`thresholds` + 退出码 99，性能回归才能被流水线拦住
5. **压测机与被测机分离**：压测机 CPU / 网卡先打满时，测到的是自己，看 `/metrics` 的 `go_stress_run_expected_qps` 与 `go_stress_run_qps` 缺口
6. **大流量记得投递明细**：单机几十万请求以上，用 `-out kafka://...` 把窗口与失败明细送到 Kafka，跑完仍可查任意请求
7. **分布式先小后大**：先用 1~2 个 Slave 验证脚本，再按目标 QPS 扩节点，避免一上来就全量打

---

## 下一步

- [配置继承与快照](config.md) — 公共基线抽取、`extends` 合并规则、`go-stress snapshot` 留档与回滚
- [用例库与凭证库](../architecture/distributed.md) — 控制台上传用例、提交历史与 diff、凭证集中配置
- [压测最佳实践](playbook.md) — 容量换算、场景矩阵、SLO、Kafka/ClickHouse 明细（推荐先读）
- [命令行参考](cli.md) — 75 个参数与常用组合
- [配置文件](config.md) — 全部字段、达标线、分阶段负载
- [负载形态](load-profile.md) — 开环/闭环、思考时间、CSV 数据驱动
- [存储与报告](../operations/reports.md) — 报告产物、指标口径、Prometheus
- [变量和参数化](variables.md) — 80 个内置模板函数
- [分布式压测](../architecture/distributed.md) — Master/Slave、报告、鉴权
- [集群搭建](../operations/cluster-setup.md) — 本机 / 裸机 / K8s
