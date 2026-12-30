<div align="center">

# ⚡ go-stress

**HTTP / gRPC / WebSocket / Kafka / Redis 一体化压测引擎 — 单条命令起步，单机到 K8s 集群同一套心智**

[![Go Version](https://img.shields.io/github/go-mod/go-version/kamalyes/go-stress?style=flat-square&logo=go)](https://github.com/kamalyes/go-stress)
[![GoDoc](https://pkg.go.dev/badge/github.com/kamalyes/go-stress.svg)](https://pkg.go.dev/github.com/kamalyes/go-stress)
[![Go Report Card](https://goreportcard.com/badge/github.com/kamalyes/go-stress?style=flat-square)](https://goreportcard.com/report/github.com/kamalyes/go-stress)
[![Release](https://img.shields.io/github/v/release/kamalyes/go-stress?style=flat-square&logo=github&display_name=tag&sort=semver)](https://github.com/kamalyes/go-stress/releases)
[![Actions](https://github.com/kamalyes/go-stress/actions/workflows/test.yml/badge.svg)](https://github.com/kamalyes/go-stress/actions/workflows/test.yml)
[![License](https://img.shields.io/github/license/kamalyes/go-stress?style=flat-square)](https://github.com/kamalyes/go-stress/blob/master/LICENSE)
[![Stars](https://img.shields.io/github/stars/kamalyes/go-stress?style=flat-square&logo=github)](https://github.com/kamalyes/go-stress/stargazers)

</div>

![go-stress 分布式压测：一条命令起步，压满整个集群](docs/images/hero.png)

> 导入接口 → 编排链路 → 35 节点分布式发压 → 实时大盘 → 报告里自动标出拐点、发压不足与达标闸门，全程一套引擎

## 🖥️ 界面预览

![压测总览](docs/images/home.png)

*压测总览：35 个节点聚合的实时吞吐、成功率、P95 与在线节点，每 2 秒刷新*

![实时吞吐](docs/images/demo-live.gif)

*35 节点阶梯加压打下单五步链路：吞吐从 150 一路爬到 1.8 万 QPS，曲线逐秒连续*

![界面巡览](docs/images/demo-tour.gif)

### 用例与接口

| 用例库 | 接口库 |
| --- | --- |
| ![用例库](docs/images/cases.png) | ![接口库](docs/images/definitions.png) |
| 按目录管理用例，Swagger / Postman / HAR / JMeter 导入，登录 → 下单的依赖链一目了然 | 接口按模块与状态维护，一键生成用例，引用关系可追溯 |

### 计划与执行

| 压测计划 | 执行节点 |
| --- | --- |
| ![压测计划](docs/images/plan.png) | ![执行节点](docs/images/nodes.png) |
| 多阶段串行编排，阶段进度、目标闸门与运行历史在同一页 | 35 个节点的状态、CPU、内存与运行任务，支持驱逐与下线 |

| 任务详情 | 快速压测 |
| --- | --- |
| ![任务详情](docs/images/task.png) | ![快速压测](docs/images/quick.png) |
| 每个节点的失败数与错误类型，点进去直达失败明细 | 选协议、填地址、挑负载档位，三步起压；阶梯、尖峰、浸泡与破坏点模板开箱即用 |

### 报告

| 性能报告 | 深色主题 |
| --- | --- |
| ![性能报告](docs/images/report.png) | ![深色报告](docs/images/report-dark.png) |
| 达标闸门、发压不足、拐点与漂移自动诊断，结论直接写在最上面 | 报告与控制台共用一套主题，离线 HTML 选同目录 JSON 即可回放 |

| 压测记录 | 深色控制台 |
| --- | --- |
| ![压测记录](docs/images/runs.png) | ![深色控制台](docs/images/home-dark.png) |
| 历次运行的 QPS、成功率与 P95 并排，勾选两次即可对比 | 默认浅色，另有深色主题，右上角一键切换 |

### AI 与可观测

| Agent 角色 | 运行时可观测 |
| --- | --- |
| ![Agent 角色](docs/images/agents.png) | ![运行时可观测](docs/images/obs.png) |
| 探索、编码、评审、运维四类角色，工具白名单与步数上限可配 | MCP 工具、模型调用与控制面 HTTP 的调用量与 P95 趋势 |

> 总览、节点、计划、任务与报告来自 35 节点集群打演示靶机（模拟电商接口）的实测，用例库、接口库等列表页来自本地演示环境；节点地址与主机名已替换为演示值

## 🏗️ 架构

一句话：**入口（CLI / Web / AI）→ 运行模式（单机 / Master / Slave / Control）→ 压测引擎 → 协议客户端 → 统计存储 → 产物与观测**同一套引擎贯穿单机 CLI 与 K8s 集群，AI 助手、MCP、流量录制与浏览器操作都复用这条主链路

### 总体分层

```mermaid
graph TB
    subgraph ENTRY["① 交互入口"]
        CLI["CLI 参数 / 子命令<br/>plan · capacity · chat"]
        CONF["配置文件<br/>YAML · JSON · curl · .jmx"]
        HAR["HAR 导入 / 流量录制"]
        WEB["Web 控制台<br/>Vite + React"]
        TUI["终端 AI 会话<br/>go-stress chat"]
        EXTAI["外部 AI 客户端<br/>Claude Code · Cursor"]
    end

    subgraph AI["② AI 能力层"]
        ASSIST["AI 助手<br/>SSE 流式 · 工具循环"]
        TOOLS["MCP 工具集<br/>stress · workspace · ops · discovery"]
        BROWSER["浏览器 CDP<br/>实时画面 · 操作光标 · 域名授权"]
        CTX["记忆 · 技能 · 子 agent"]
    end

    subgraph MODE["③ 运行模式 internal/app"]
        SA["Standalone 单机"]
        MA["Master<br/>任务分片 · 结果聚合 · Lease 选主"]
        SL["Slave<br/>执行 · 上报"]
        CT["Control 边缘<br/>HTTP/SSE 代理 · 无状态"]
    end

    subgraph ENGINE["④ 压测引擎 executor"]
        PLAN["配置解析<br/>依赖链 · 变量替换"]
        SCH["Scheduler + RateLimiter<br/>定速 / 爬坡 / 思考时间"]
        POOL["Worker 池 · 连接池"]
        MW["中间件<br/>熔断 / 重试 / 前后置处理器 / 脚本引擎"]
        EXT["提取器 · 响应验证"]
    end

    subgraph PROTO["⑤ 协议客户端 protocol"]
        HTTP["HTTP/1.1 · HTTP/2"]
        GRPC["gRPC（含反射）"]
        WS["WebSocket"]
        KAFKA["Kafka 生产者"]
        REDIS["Redis 命令"]
    end

    subgraph DATA["⑥ 统计与存储"]
        COL["Collector<br/>延迟直方图 · 秒级时序"]
        STORE["memory · sqlite · badger"]
        OUT["输出适配器<br/>Kafka 窗口 / 明细"]
    end

    subgraph RESULT["⑦ 产物与观测"]
        RUNS["runs/{run_id}<br/>HTML · JSON · JUnit · manifest"]
        RT["实时报告 /api/v1/stream"]
        METRIC["Prometheus /metrics"]
        NOTIFY["通知<br/>钉钉 / 企业微信"]
    end

    subgraph DEPLOY["⑧ 部署"]
        DOCKER["Docker / compose"]
        HELM["Helm / Kustomize"]
        K8S["K8s · Lease 选主"]
    end

    CLI --> SA
    CONF --> SA
    HAR --> SA
    WEB --> MA
    WEB -.-> CT
    CT -.->|代理 RPC / SSE| MA
    TUI --> ASSIST
    EXTAI -->|stdio / HTTP| TOOLS
    WEB --> ASSIST
    ASSIST --> TOOLS
    ASSIST --> BROWSER
    ASSIST --> CTX
    TOOLS -->|stress_run 本机试跑| PLAN
    TOOLS -->|读写配置 / 分析报告| RUNS
    MA -->|gRPC 下发任务| SL
    SA --> PLAN
    SL --> PLAN
    PLAN --> SCH --> POOL --> MW --> EXT
    EXT --> HTTP
    EXT --> GRPC
    EXT --> WS
    HTTP --> TARGET["被压目标"]
    GRPC --> TARGET
    WS --> TARGET
    POOL --> COL
    COL --> STORE
    COL --> OUT
    COL --> RT
    COL --> RUNS
    MA --> COL
    MA --> RUNS
    MA --> METRIC
    RUNS --> NOTIFY
    DOCKER --> SA
    HELM --> MA
    HELM --> SL
    K8S --> MA
    K8S --> SL

    style ASSIST fill:#fff4e1
    style PLAN fill:#e1f5ff
    style COL fill:#fff4e1
    style RUNS fill:#e8f5e9
```

### 🤖 AI 辅助闭环

AI 助手把「写用例 → 试跑 → 读报告 → 归因」串成一条闭环；Web 控制台、终端 `chat` 与外部 MCP 客户端共用同一套工具与模型配置：

```mermaid
graph LR
    U["用户需求<br/>自然语言 · HAR · curl"] --> A["AI 助手<br/>SSE 流式 · 工具循环"]
    A -->|function calling| T["MCP 工具集"]
    T --> W["写配置 · 规范化 · 校验"]
    T --> R["stress_run 试跑<br/>并发≤1000 · 时长≤5m"]
    T --> P["读报告<br/>runs/{run_id}"]
    W --> C["go-stress 配置"]
    C --> R
    R --> P
    P --> A
    A --> U
    A -.-> M["记忆 · 技能<br/>子 agent（≤3）"]
    A -.-> B["浏览器 CDP<br/>实时画面 · 操作光标"]
```

### 🔄 一次压测请求的生命周期

```mermaid
sequenceDiagram
    autonumber
    participant S as Scheduler 调度
    participant L as RateLimiter 定速
    participant W as Worker 池
    participant M as 中间件链 熔断→重试→验证
    participant P as 协议客户端 HTTP/gRPC/WS
    participant T as 被压目标
    participant H as 延迟直方图

    S->>L: 等待下一个令牌（-qps 定速）
    L-->>W: 放行一个执行槽
    W->>W: 思考时间 think_time + CSV 取数
    W->>M: 发起请求（变量已参数化）
    M->>P: 熔断通过，交给协议客户端
    P->>T: HTTP/1.1 · HTTP/2 · gRPC · WebSocket
    T-->>P: 响应
    P-->>M: 耗时 / 状态码 / 响应体
    M->>M: 验证器断言 状态码/JSONPath/Schema
    M-->>W: 结果（可重试失败再走一轮）
    W->>H: 原子自增对应延迟桶
    H-->>H: P50/P90/P95/P99 实时可查
```

## ✨ 核心能力

- **多协议**: HTTP/1.1、HTTP/2、gRPC（反射探测或 proto 动态解析、一元与流式调用、json / binary 编解码）、WebSocket、Kafka 生产者（topic / 分区键 / 热点倾斜 / protobuf 编码 / 阶梯控速）、Redis 命令（整行命令与参数 / 连接池 / 读写混合 / 禁用命令护栏）
- **负载形态**: 按请求数或按时长（`-duration`）、定速压测（`-qps`）、思考时间（constant / uniform / gaussian）、渐进启动
- **数据驱动**: CSV 数据源，全局共享或每并发独立取数，支持回绕；`bind_row` 把一行绑定给同一并发，`rotate_rows` 在序列入口失败时换行重试
- **参数化**: 80 个内置变量函数，覆盖随机值、时间戳、哈希、编解码、字符串处理
- **脚本钩子**: 请求前按真实请求体做动态签名、响应后改写变量；内置 Lua / JS / Go 引擎，Python 等语言经外部进程插件接入（保持 CGO=0）；脚本侧提供 79 个与模板同名的函数（不含 `var`）及 `log` / `hmacSHA256` / `jsonPath`
- **依赖链**: API 之间声明 `depends_on`，自动按序执行并在上游失败时跳过下游
- **响应提取**: JSONPath / 正则 / 左右边界 / 响应头 / 表达式；正则和边界支持第 N 次匹配，提取结果可用于后续请求
- **响应验证**: 状态码、JSONPath、包含、正则、JSON Schema、响应时间、响应大小等 20 余种
- **达标线门禁**: `thresholds` 声明 p95 / 失败率 / QPS 目标，未通过时以退出码 `99` 结束并输出 `junit.xml`
- **预检与容量**: `go-stress plan` 干跑校验目标连通性与节点数，`go-stress capacity` 实测单节点吞吐
- **JMeter 兼容**: 导入 `.jmx` 脚本，逐项转换并给出有损项清单
- **链路追踪**: 每请求携带 W3C `traceparent`，压测结果可与被压服务日志对齐
- **三种存储**: 内存（最快）、SQLite（SQL 查询）、BadgerDB（高写入、纯 Go）
- **分布式**: Master/Slave 架构，支持区域选择、节点过滤、任务重试，可一键部署到 K8s
- **配置继承**: `extends` 多级继承公共基线，脚本文件按各自所在目录内联，循环引用与未知字段启动即报错
- **配置快照**: `go-stress snapshot save/list/diff/restore` 留档与回滚；控制台用例库每次写操作前自动快照，可整库 diff 与回滚
- **用例库**: 控制台以 zip 包 / Git 仓库 / 单文件 YAML / 运行记录 / Swagger·OpenAPI 文档（文件、URL、定时同步）导入用例，支持提交历史、版本 diff、预检与试跑
- **接口调试**: 按接口发一次真实请求，支持服务端 / 本地执行、cURL 导入、请求头与 Query 批量添加与编码开关、请求体行号编辑与 JSON 树展开、随重定向与证书校验开关，并回显用例里 `verify` 断言的通过情况
- **引用与历史**: 用例详情直接看到被哪些计划的哪个阶段引用，以及按用例过滤的执行历史（状态、成功率、P95 与报告入口）
- **压测计划**: 用例按阶段串成流水线，阶段内串行、阶段间可等待；支持手动与间隔触发、阶段级并发/时长/请求数覆盖、失败继续策略
- **准备阶段**: `setup` 在主压测前按序跑一遍造数 / 预热链，提取结果写入共享变量供各并发复用，单独统计且不计入压测报告
- **混沌注入**: `chaos` 按概率注入延迟、抖动、错误响应与连接中断，验证下游服务的容错与降级
- **出口治理**: `egress` 支持 HTTP 代理池（轮询 / 随机，`http` / `https` / `socks5`）、SSH 跳板策略校验与出口回执查询
- **积木编排**: 控制台积木画布与 YAML 共享流程 IR，支持 `WAIT` / `LOOP` / `BRANCH` / `PARALLEL` / `SUBFLOW` / `CHAOS_INJECT` 等控制块，提供校验、编译与单步试跑
- **环境层**: `environments` 把 host、公共头、变量与凭证分层，同一份用例换 `-env` 即可跨环境，不必为每套部署复制配置
- **凭证库**: 页面集中配置 `{{env "X"}}` 的取值，AES-GCM 加密落盘，试跑时由 Master 注入，Slave 无需环境变量
- **结果即产物**: 分布式任务结束生成 `runs/<run_id>/`（HTML + JSON + JUnit + manifest），支持 Run 历史与两次对比
- **报告诊断**: 失败样本留存最近 20 条（含裁剪后的请求/响应报文）、按归一化消息聚合的错误分组、`-baseline` 与上一轮逐项对比
- **海量明细**: `-out kafka://...` 把每秒窗口与按策略抽样的请求明细投递到 Kafka，下游落 ClickHouse 可查任意请求
- **实时曲线**: `-out influxdb://...` / `-out otel://...` 把 QPS、分位数、错误率推到 InfluxDB 或 OTel Collector，Grafana 直接出图
- **可观测**: Master 与单机实时服务均暴露 Prometheus `/metrics`，附 Grafana 看板与告警规则
- **中间件**: 熔断、重试、验证可插拔

## 🚀 快速开始

目标：**不装 Go、不克隆仓库**，先把第一份报告跑出来

### 本机 CLI

```bash
# macOS / Linux 一键安装（预编译二进制，无依赖）
curl -fsSL https://github.com/kamalyes/go-stress/releases/latest/download/install.sh | sh

# 先预检：目标通不通、需要多少节点（不发压）
go-stress plan -url https://httpbin.org/get -c 10 -n 100

# 发压：10 并发 × 每并发 100 请求
go-stress -url https://httpbin.org/get -c 10 -n 100 -no-wait

# 打开报告
open "stress-report/$(ls -t stress-report | head -1)/index.html"
```

> `httpbin.org` 只是公共演示目标，换成你自己的健康检查接口即可

### 团队环境：Docker 一条命令

```bash
curl -fsSL https://github.com/kamalyes/go-stress/releases/latest/download/docker-compose.yml -o docker-compose.yml
docker compose up -d --scale slave=8
```

打开 <http://localhost:8080> 创建任务；跑完在任务详情拿 `runs/<run_id>/index.html` 链接，直接分享Slave 扩缩只改 `--scale` 的数字

> 镜像由 GitHub Actions（`.github/workflows/docker.yml`）在合入 master 或打 tag 时构建并推送到 `ghcr.io/kamalyes/go-stress`；首次发布后需要在 GitHub Packages 里把包可见性设为 public，外部机器才能直接 `docker pull`
>
> 每次构建同时产出 `latest` 与不可变的 `sha-<短哈希>`；测试环境建议钉后者，`latest` 会被下次构建覆盖且无法回滚，标签规则与更新命令见 [deploy/README.md](deploy/README.md#镜像标签与版本号)

### 本地靶机（需要仓库）

```bash
git clone --depth 1 https://github.com/kamalyes/go-stress.git && cd go-stress
go run ./internal/testutil/testserver        # 终端 1，HTTP + WebSocket 靶机
```

另一个终端：

```bash
go-stress -url http://localhost:3000/api/health -c 10 -n 100      # 最简
go-stress -url http://localhost:3000/api/health -c 50 -qps 500 -duration 30s   # 定速
go-stress -config internal/testutil/testserver/examples/test-detail.yaml -no-wait            # YAML 场景
go-stress -config internal/testutil/testserver/examples/websocket-quick.yaml -no-wait        # WebSocket
go-stress capacity -c 50 -duration 3s -qps 100000                 # 容量自测
```

### 四条最佳实践

1. **先 `plan` 再发压**：配置错误在预检阶段暴露，比跑完再看报告便宜
2. **容量规划用定速**：`-qps` / `stages` 是开环，能回答「固定到达率下延迟如何」；只有模拟真实用户才用「并发 + 思考时间」
3. **达标线写进配置**：`thresholds` 不通过时退出码 `99` 并产出 JUnit，CI 才能拦住性能回归
4. **压测机与被测机分离**：先看 `/metrics` 里期望 QPS 与实际 QPS 的缺口，再判断是不是系统扛不住

> 压测结束默认保留实时报告服务器供查看 — 脚本与 CI 场景记得加 `-no-wait`

<details>
<summary>环境要求与其他安装方式</summary>

| 项 | 要求 | 说明 |
|:---|:-----|:-----|
| **Go** | 1.27+ | 仅源码安装需要；预编译二进制无任何依赖 |
| **CGO** | 仅 `-storage sqlite` 需要 | `memory` 与 `badger` 是纯 Go 实现，`CGO_ENABLED=0` 下可用 |

**一键脚本的可选参数**

```bash
# 装指定版本
curl -fsSL .../install.sh | VERSION=v2.0.2 sh

# 装到指定目录（默认 /usr/local/bin，不可写时回落 ~/.local/bin）
curl -fsSL .../install.sh | INSTALL_DIR=~/bin sh
```

脚本会按 `uname` 选择对应产物，校验下载内容确实是二进制后才安装，失败时给出具体原因（HTTP 404 / 网络不通 / 目录不可写），不会静默装上一个跑不起来的文件

**go install**

```bash
go install github.com/kamalyes/go-stress/cmd/go-stress@latest
```

`@latest` 只认 semver 标签，发版后若遇 `unknown revision`，是公共代理缓存了旧的版本列表，指定确切版本或直连即可：

```bash
GOPROXY=direct go install github.com/kamalyes/go-stress/cmd/go-stress@v2.0.2
```

**源码构建**

```bash
git clone https://github.com/kamalyes/go-stress.git
cd go-stress
go build -o go-stress ./cmd/go-stress
```

控制台构建产物（`web/dist`）已随仓库提交，`go build` 直接内嵌，不需要安装 Node；只有改前端时才需要重建：

```bash
cd web && pnpm install && pnpm build
```

**本地调试 Web 控制台**

完整控制台由 Master 提供。运行 `go run ./cmd/go-stress -mode master -record-port 0` 后，访问 [控制台](http://127.0.0.1:8080/distributed/) 或 [用例库](http://127.0.0.1:8080/distributed/cases)。

开发前端时，在另一个终端执行 `cd web && pnpm dev`，打开 [开发页面](http://127.0.0.1:3100/distributed/)。Vite 默认代理到 `http://127.0.0.1:8080`。若 Master 使用其他 HTTP 端口，可用 `VITE_PROXY_TARGET=http://127.0.0.1:8180 pnpm dev` 指定。

独立的 `go-stress-control` 默认监听 8280，仅代理控制面、录制和 SSE。用例、计划、助手和实时报告页面依赖 Master 的 HTTP 服务。

**控制台用例库与接口调试**（`/distributed/cases`）

- **导入**：ZIP、Git、从运行记录、Swagger / OpenAPI（上传 json/yaml、粘贴文档地址，可开定时同步，按间隔重新拉取并覆盖用例正文）
- **调试**：左侧选接口、右侧填参数；支持服务端 / 本地执行、导入 cURL、请求头与 Query 批量添加（`名:值` 逐行）、Query 编码开关、请求体行号编辑与 JSON 树展开
- **断言**：调试会按用例里的 `verify`（或 `apis[].verify`）跑一遍同样的校验，结论与压测任务一致
- **设置**：本次调试可单独控制超时、是否跟随重定向、是否跳过 TLS 证书校验（不写回用例）
- **引用与历史**：预览页列出被哪些计划的哪个阶段引用；历史页按用例给出执行记录（状态、成功率、P95 与报告入口）

**预编译二进制** — 打 `v*.*.*` 标签自动交叉编译发布，覆盖 linux / darwin / windows / freebsd / openbsd / netbsd 与 amd64 / arm64 / 386 / ppc64le / s390x / mips64 / mips64le

</details>

**📖 [完整入门教程 →](docs/guides/getting-started.md)**

## 🎯 场景速览

| 场景 | 一句话理由 | 文档 |
|:-----|:-----------|:-----|
| **定速压测** `-qps` | 不限速时压力随系统响应速度波动，容量规划与 SLO 验证必须固定到达率 | [负载形态](docs/guides/load-profile.md) |
| **思考时间** `think_time` | 闭环负载贴近真实用户行为，与「全速打」的开环负载对同一服务相差一个数量级 | [负载形态](docs/guides/load-profile.md) |
| **CSV 数据驱动** | 一万次请求都打同一账号，服务端的缓存、唯一索引、限流会把结果全面带偏 | [负载形态](docs/guides/load-profile.md) |
| **脚本动态签名** `script` | 签名必须覆盖真实请求体与时间戳，静态变量替换拼不出来；Go / JS / Lua 引擎与 Python 外部运行器 | [脚本钩子](docs/guides/scripting.md) |
| **JMeter 互转** `.jmx` | 存量脚本直接跑或转原生 YAML，也能把配置反向导出为 `.jmx`；两个方向都逐项列明有损项 | [JMeter 互转](docs/guides/jmeter.md) |
| **分布式压测** | 单机打满网卡与 CPU 前，先到调度上限；跨机房按区域调度 Slave | [分布式模式](docs/architecture/distributed.md) |
| **多阶段编排** | 冒烟 → 全量 → 收尾要按顺序跑，还要每天固定跑；阶段覆盖、失败策略与定时触发都写进计划 | [压测计划](docs/guides/plans.md) |

## 📊 指标口径

| 指标 | 口径 |
|:-----|:-----|
| **总请求数 / 成功 / 失败 / 跳过** | 精确计数，原子累加 |
| **最小 / 最大 / 平均耗时** | 精确值 |
| **P50 / P90 / P95 / P99** | 分桶直方图，相对误差不超过 **0.78%**，且取桶上界因此不会低报 |
| **QPS** | 总请求数 ÷ 总耗时 |
| **秒级时序曲线** | 每秒对直方图做差分采样出该秒的 QPS 与延迟百分位；超长压测自动两两合并窗口翻倍，内存恒定 |

延迟分布用定长直方图而非逐条记录：内存恒为约 70KB 与请求数无关，记录一次只是一条原子自增，代价是百分位带上述有界误差 — 这是主流压测工具的通行取舍

报告产物、JUnit 门禁、Prometheus `/metrics` 与 Grafana 看板见 [存储与报告](docs/operations/reports.md)

## ☸️ 容器化与 K8s

单镜像多角色（env 切 master / slave），Master 双副本经 K8s Lease 选主形成主备；Slave 节点池用**标准 Deployment** 管理，不依赖任何 operator仓库提供 Helm 与 Kustomize 两套清单，扩缩容只改副本数：

```mermaid
graph TB
    subgraph CI["CI 流水线 · deploy-pipeline"]
        BB["build-binary<br/>CGO_ENABLED=0"] --> BD["build-docker<br/>推送 ghcr.io"] --> DK["deploy-k8s<br/>渲染模板 · kubeconfig"]
    end

    DK -->|"部署 Master ×2"| M

    subgraph K8S["K8s 集群（k3s / K8s 通用）"]
        DEP["Helm values 或 Kustomize overlay<br/>镜像 / 副本 / 资源 / 令牌"]
        M["Master ×2<br/>K8s Lease 选主 · 主备<br/>8080 HTTP · 9090 gRPC"]
        SL["Slave ×N<br/>标准 Deployment"]
        OBS["/metrics → Prometheus / Grafana"]

        DEP -->|apply| M
        DEP -->|apply| SL
        SL -->|gRPC 注册 / 心跳| M
        M --> OBS
    end

    style M fill:#e1f5ff
    style DEP fill:#e5fff2,stroke:#0fdc78,color:#004d26
```

```bash
# 方式一：Helm —— 远程 chart，values.schema.json 在渲染前校验类型
CHART_URL="https://github.com/kamalyes/go-stress/releases/download/v2.0.2/go-stress-2.0.2.tgz"
helm upgrade --install stress "$CHART_URL" -n stress --create-namespace \
  --set fullnameOverride=go-stress \
  --set image.tag=v2.0.2 --set slave.replicas=10

# 方式二：Kustomize —— 纯 YAML，kubectl 内置，无需额外工具
kubectl apply -k "github.com/kamalyes/go-stress//deploy/k8s/overlays/prod?ref=v2.0.2"

# 方式三：本机 compose —— 最快，扩缩只改一个数字
docker compose -f docker-compose.yml up -d --scale slave=8
```

已有 [go-kube-runtime](https://github.com/kamalyes/go-kube-runtime) 的集群可选用 WorkerPool CRD 管理 Slave（`deploy/workerpool.yaml`），没有该 operator 也不影响上面三条路径

**完整手册**（Helm / Kustomize、生产 values、令牌与密钥、可观测、排障）→ **[Kubernetes 部署指南](DEPLOY.md)**

## 📚 文档导航

文档按用途分四类，索引见 **[docs/README.md](docs/README.md)**

| 文档 | 内容 |
|:-----|:-----|
| [整体架构](docs/architecture/overview.md) | 运行模式、模块分层、一次压测的数据流 |
| [AI 助手架构](docs/architecture/assistant.md) | 助手模块的分层、请求生命周期、SSE 协议、会话与记忆 |
| [工具循环与子 agent](docs/architecture/assistant-agents.md) | 工具循环状态机、task 派发、并发上限、过程可视化 |
| [助手时序图集](docs/uml/assistant.md) | Web/CLI 会话、授权、浏览器推流、并行子 agent 的 Mermaid 图 |
| [快速开始](docs/guides/getting-started.md) | 安装、第一个压测、读懂报告 |
| [压测最佳实践](docs/guides/playbook.md) | 容量换算、场景矩阵、SLO、结果判读、Kafka/ClickHouse 明细 |
| [压测计划](docs/guides/plans.md) | 用例按阶段编排、手动 / 间隔触发、阶段覆盖与失败策略 |
| [命令行参考](docs/guides/cli.md) | 全部 75 个参数、默认值、常用组合 |
| [配置文件](docs/guides/config.md) | YAML / JSON 全部字段与取值 |
| [负载形态](docs/guides/load-profile.md) | 定速、思考时间、渐进启动、CSV 数据驱动 |
| [脚本钩子](docs/guides/scripting.md) | 请求/响应钩子：Go / JS / Lua 引擎与 Python 外部运行器、沙箱与超时 |
| [变量函数](docs/guides/variables.md) | 80 个内置函数：随机值、时间、加密、字符串 |
| [JMeter 互转](docs/guides/jmeter.md) | `.jmx` 与配置双向转换、元素映射表、转换报告 |
| [链路追踪](docs/architecture/tracing.md) | 每请求 trace-id、与被压服务日志对齐 |
| [存储适配器](docs/architecture/storage.md) | memory / sqlite / badger 的取舍 |
| [存储与报告](docs/operations/reports.md) | 报告产物、JUnit、指标口径、Prometheus/Grafana |
| [分布式模式](docs/architecture/distributed.md) | Master/Slave 职责、任务 API、节点调度、鉴权与数据一致性 |
| [集群搭建](docs/operations/cluster-setup.md) | 拓扑、部署方式索引、运行时序、验收清单与 CSV 分片 |
| [MCP](docs/architecture/mcp.md) | AI 客户端接入：工具清单、启动方式、安全边界 |
| [AI 助手使用手册](docs/guides/assistant.md) | 控制台与终端会话、模型配置、常用命令 |

## 📂 项目结构

```
go-stress/
├── cmd/                        CLI 入口
│   ├── go-stress/              main / plan / tui / eval / remote_cli / main_snapshot
│   ├── go-stress-control/      HTTP/SSE 边缘控制台入口
│   └── go-stress-tui/          精简终端入口
├── apis/                       protobuf 生成代码（console / control / stress）
├── pkg/                        公共库与对外 SDK
│   ├── executor/               压测引擎：编排、调度、Worker、限速、思考时间、CSV 取数
│   ├── protocol/               协议客户端：HTTP、gRPC（含反射）、WebSocket、Kafka、Redis
│   ├── scripting/              脚本引擎：Go / JS / Lua 内置引擎与 exec 外部进程
│   ├── verify/ statistics/     响应验证、指标采集与报告
│   ├── storage/ output/        存储适配器与结果投递
│   ├── snapshot/ types/        配置快照、跨包共享类型
│   └── logger/ pbmo/ persist/  日志、模型映射、持久化
├── internal/
│   ├── app/                    运行模式装配（server / worker / control）
│   ├── config/                 配置模型、YAML/JSON、extends、curl/.jmx/HAR 导入、变量解析
│   ├── core/                   plan / run / testcase / flow / notify / egress 等核心域
│   ├── distributed/            Master / Slave / Control / common
│   ├── assistant/              AI 助手：agent / llm / session / memory / skill / eval 等
│   ├── chat/ terminal/         终端 AI 会话与 TUI
│   ├── mcp/                    MCP 服务：stress / fsx / discovery / ops / browser
│   ├── server/ repository/     控制面路由、服务与数据层
│   ├── infra/                  数据库、录制、通知、观测、Redis、Kafka
│   └── testutil/testserver/    本地靶机与示例资产（详见 testserver/README.md）
├── web/                        控制台前端（Vite + React + TS）与内嵌产物 web/dist
├── deploy/                     Dockerfile / compose / Helm / Kustomize / 可观测清单
└── docs/                       全部文档（索引 docs/README.md）
```

## 🤝 贡献

欢迎提交 Issue 和 Pull Request

1. Fork 本仓库
2. 创建特性分支：`git checkout -b feature/amazing-feature`
3. 提交更改：`git commit -m '✨ feat: Add amazing feature'`
4. 推送分支：`git push origin feature/amazing-feature`
5. 开启 Pull Request

提交前请确保 `gofmt -l .` 无输出、`go vet ./...` 与 `go test -race ./...` 通过

改了 `web/src` 记得把 `web/dist` 一起提交（它是 `go:embed` 的编译输入，CI 会校验两者一致）执行一次 `git config core.hooksPath .githooks` 启用仓库自带的 pre-commit 钩子，之后提交前端改动会自动重建并暂存 `web/dist`

<details>
<summary>Git Commit Emoji 规范</summary>

| Emoji | 类型 | 说明 |
|:-----:|------|------|
| ✨ | feat | 新功能 |
| 🐛 | fix | 修复 bug |
| 📝 | docs | 文档更新 |
| ♻️ | refactor | 代码重构 |
| ⚡ | perf | 性能优化 |
| ✅ | test | 测试相关 |
| 🔧 | chore | 配置/构建 |
| 🚀 | deploy | 部署发布 |
| 🔒 | security | 安全修复 |
| 🔥 | remove | 删除代码 |
| 📦 | deps | 依赖变更 |

**示例**: `git commit -m "✨ feat(executor): 新增中间件链支持"`

</details>

## 📄 许可证

[Apache License 2.0](LICENSE)
