# 命令行参数参考

全局共 **75 个**参数（含 tui/watch/notify 参数），按用途分组；`snapshot` 与 `eval` 使用独立参数解析，不占全局数量

> 默认值均取自源码，`-` 表示默认为空

## 🧭 子命令

| 子命令 | 作用 | 说明 |
|:-------|:-----|:-----|
| `go-stress plan` | 预检 | 解析配置、校验目标连通性、估算节点数，**不发压** |
| `go-stress capacity` | 容量自测 | 对进程内回环服务打一轮，测出本机单进程吞吐 |
| `go-stress chat` / `go-stress ai` | AI 会话 | 终端式 AI 助手，等价于 `-mode chat` |
| `go-stress snapshot` | 配置快照 | 配置目录的保存、对比与回滚（`save` / `list` / `diff` / `restore`） |
| `go-stress eval` | 助手评测 | `list` / `run` / `compare` 三个动作 |
| `go-stress tui` | 终端监控 | 连接 Master，查看节点/任务/队列实时状态 |
| `go-stress watch` | 事件监听 | 订阅 Master SSE 事件流 |
| `go-stress models` | 模型目录 | 打印 Master 的模型目录与角色路由（`GET /api/v1/assistant/model-catalog`） |
| `go-stress notify` | 通知中心 | 查看通知（`-notify-read-all` 先全部标记已读） |
| `go-stress help` | 帮助 | 精简用法说明（裸跑且未配置模型时也会显示） |
| `go-stress variables` / `vars` | 变量帮助 | 列出全部内置变量函数 |
| `go-stress examples` / `demo` | 示例 | 常用命令示例 |
| `go-stress version` | 版本 | 输出构建版本；`-v` / `--version` 当前会被 flag 解析拦截，请用 `version` |

`plan` 与 `capacity` 复用下表的全局 flag；子命令名需写在最前面：

```bash
# 预检：配置能否跑、目标通不通、需要几个 Slave
go-stress plan -config internal/testutil/testserver/examples/test-detail.yaml

# 容量自测：50 并发打 3 秒，再按目标 QPS 反推节点数
go-stress capacity -c 50 -duration 3s -qps 100000
```

`plan` 发现配置错误或目标不可达时以退出码 1 结束；`capacity` 只做本机测量，不访问外部目标

### eval 子命令参数

`go-stress eval [list|run|compare]` 使用独立参数集：

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-dir` | string | `~/.go-stress/evals` | 评测结果目录 |
| `-model` | string | 读 `GO_STRESS_LLM_MODEL` | 模型名 |
| `-base-url` | string | 读 `GO_STRESS_LLM_BASE_URL` | 模型端点 |
| `-api-key` | string | 读 `GO_STRESS_LLM_API_KEY` | 模型密钥 |
| `-category` | string | - | 只跑指定分类或场景 ID |
| `-out` | string | - | 对比/评测报告写入路径 |
| `-baseline` | string | - | 基线评测 ID，`latest` 表示最近一次 |
| `-candidate` | string | - | 候选评测 ID（`compare` 用） |
| `-prompt-version` | string | 场景指纹 | 提示词版本标识 |
| `-timeout` | duration | `90s` | 单场景超时 |

## 📋 配置来源

一次运行只采用一个配置来源，优先级为 `-jmx` > `-config` > `-curl` > `-har` > 命令行参数：

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-jmx` | string | - | JMeter 脚本路径（.jmx），见 [JMeter 互转](jmeter.md) |
| `-config` | string | - | 配置文件路径（yaml/json），见 [配置文件](config.md) |
| `-curl` | string | - | curl 命令文件路径 |
| `-har` | string | - | 浏览器 HAR 录制文件，按录制顺序回放并自动推断步骤间变量 |
| `-env` | string | - | 选中的环境名，覆盖配置文件里的 `environment`，见 [环境层](config.md#环境层environments) |
| 命令行参数 | - | - | 以上都未给出时，由 `-url` 等参数直接构建 |

`-c` / `-n` / `-timeout` / `-duration` / `-storage` / `-realtime-port` **只在命令行显式写出时**才覆盖文件里的同名配置（`flag.Visit` 判断是否显式指定，避免默认值静默盖掉 YAML）

## 🎯 请求参数

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-protocol` | string | `http` | 协议：`http` / `grpc` / `websocket` / `kafka` / `redis` |
| `-url` | string | - | 目标 URL |
| `-method` | string | `GET` | 请求方法 |
| `-H` | string | - | 请求头，可重复多次，形如 `-H "Content-Type: application/json"` |
| `-data` | string | - | 请求体数据 |
| `-timeout` | duration | `30s` | 单个请求超时 |

> `-data` 是请求体参数，**没有** `-body` 这个参数

## ⚡ 压力参数

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-c` | uint64 | `1` | 并发数 |
| `-n` | uint64 | `1` | 每个并发的请求数，总请求数 = `c × n` |
| `-duration` | duration | `0` | 压测持续时间（如 `30s` / `5m`），给出后优先于 `-n` |
| `-qps` | float64 | `0` | 目标速率（请求/秒），`0` 表示全速发压 |

`-qps` 把全部并发的发压速率约束到给定值，用于回答「在固定到达率下延迟与错误率如何」 — 不限速时施加的压力取决于被测系统的响应速度，系统一慢压力自己就降下来，固定负载下的表现无从测出

更多负载形态（思考时间、渐进启动、数据驱动）见 [负载形态](load-profile.md)

## 🔌 HTTP 参数

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-http2` | bool | `false` | 启用 HTTP/2 协商 |
| `-keepalive` | bool | `true` | 使用长连接，`-keepalive=false` 关闭以测量建连开销 |

关掉长连接后每个请求各用一条新连接：实测 100 个请求从 4 条连接变为 99 条

## 🔗 gRPC 参数

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-grpc-reflection` | bool | `false` | 通过服务端反射获取方法定义 |
| `-grpc-service` | string | - | gRPC 服务名 |
| `-grpc-method` | string | - | gRPC 方法名 |

gRPC 的 TLS 配置只能在配置文件里给出，见 [配置文件 · gRPC](config.md#grpc-配置)

## 🔍 链路追踪

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-no-trace-header` | bool | `false` | 不注入 `traceparent` 与 `X-Request-Id` 请求头 |
| `-request-id-header` | string | 空（生效 `X-Request-Id`） | 请求 ID 头名，填 `-` 表示不带 |
| `-trace-capture` | string | 空（生效内置列表） | 从响应头回捞追踪 ID 的字段，逗号分隔，填 `-` 表示不捞 |

默认每个请求都带 W3C `traceparent` 与 `X-Request-Id`（两者同值），并从响应头按 `X-Trace-Id → X-Request-Id → X-Correlation-Id → Trace-Id → Request-Id → X-Amzn-Trace-Id → X-Cloud-Trace-Context → X-B3-TraceId → traceparent` 顺序取第一个命中（不区分大小写）

```bash
# 只捞自家那两个字段，顺序即优先级
go-stress -url https://api.example.com -trace-capture "x-biz-trace,x-trace-id"
```

捞到的值写入结果的 `server_trace_id` 与 `server_trace_header`，完整说明见 [链路追踪](../architecture/tracing.md)

## 🗃️ 配置快照

批量改配置之前先留一份存档，改坏了可以逐行对比、整批回滚：

```bash
go-stress snapshot save -dir configs -note "抽公共基线前"   # 保存当前目录
go-stress snapshot list -dir configs                        # 列出历史快照
go-stress snapshot diff <id>                                # 与当前目录逐行对比
go-stress snapshot restore <id> -yes                        # 恢复（仅覆盖快照内文件）
go-stress snapshot restore <id> -prune -yes                 # 额外删除快照中不存在的文件
```

| 参数 | 默认 | 说明 |
|------|------|------|
| `-dir` | `.` | 要快照 / 对比的配置目录 |
| `-note` | 空 | 快照说明，`list` 中展示 |
| `-store` | `<GO_STRESS_ARTIFACT_DIR>/snapshots`（未设置时 `./runs/snapshots`） | 快照仓库目录 |
| `-prune` | `false` | `restore` 时删除快照中不存在的文件 |
| `-yes` | `false` | 跳过确认提示 |

`restore` 前会自动为当前状态再打一份快照，因此回滚本身也能回滚；超过 4MB 的文件、`secrets.json` 与 `.git`/`runs`/`snapshots` 等产物目录会跳过并在输出中列出

分布式控制台的用例库复用同一套快照：每次写操作前自动留档，保留最近 20 份，页面右上角「快照」可查看 diff 并整库回滚

## 💾 存储与报告

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-storage` | string | `memory` | 存储模式：`memory` / `sqlite` / `badger` |
| `-report-prefix` | string | `stress-report` | 报告目录名前缀 |
| `-no-report` | bool | `false` | 不生成报告文件 |
| `-no-print` | bool | `false` | 不在终端打印报告表格 |
| `-no-wait` | bool | `false` | 压测结束即退出，不驻留实时报告服务器 |
| `-max-memory` | string | - | 内存阈值，超过即自动停止，形如 `1GB` / `512MB` / `2048KB` |
| `-out` | string | - | 结果投递地址，可多次使用：`kafka://broker:9092/topic`、`influxdb://host:8086/db`、`otel://collector:4318` |
| `-baseline` | string | - | 基线报告路径（上一轮导出的 `report.json`），给出后输出对比表 |

### 结果投递

海量压测只靠本地报告不够：内存与磁盘都受单机限制；`-out` 把「每秒窗口 + 按策略抽样的明细」投递到 Kafka，下游可落 ClickHouse 做明细查询与跨 run 分析

```bash
# 只投失败明细（默认策略，量可控）
go-stress -config bench.yaml -no-wait \
  -out 'kafka://kafka-1:9092,kafka-2:9092/go-stress-events?detail=failed'

# 全部明细（短时深挖，慎用）
go-stress -config bench.yaml -no-wait \
  -out 'kafka://kafka-1:9092/go-stress-events?detail=all'

# 1% 抽样
go-stress -config bench.yaml -no-wait \
  -out 'kafka://kafka-1:9092/go-stress-events?detail=sample&sample=0.01'

# 实时曲线进 InfluxDB / OTel Collector，Grafana 直接看
go-stress -config bench.yaml -no-wait \
  -out 'influxdb://influxdb:8086/go_stress' \
  -out 'otel://otel-collector:4318'
```

也可以写进配置文件的 `outputs`，字段见 [配置文件](config.md#结果投递)投递队列满时丢弃并计数，不阻塞发压；分布式模式下 `go_stress_output_dropped_total` 可在 Master 的 `/metrics` 查看

默认行为是压测结束后**保持进程运行**以便查看实时报告，CI 与脚本场景需要加 `-no-wait`

### 报告里的诊断信息

报告除了汇总指标，还会带上三样可以直接回答「为什么失败 / 比上次如何」的信息：

| 字段 | 内容 | 什么时候出现 |
|:-----|:-----|:-------------|
| `error_groups` | 错误消息按归一化模式聚合（数字、ID 抹成占位符） | 存在失败且归一化真的合并出了更少的类目 |
| `failure_samples` | 最近 20 条失败请求样本（状态码、错误、报文片段已裁剪） | 存在失败 |
| `baseline` | 与基线报告的逐项对比（成功率 / QPS / 平均与各分位延迟） | 指定 `-baseline` 时 |

```bash
# 上一轮报告作为基线：本次与它逐项对比，变化超过 1% 才判定变好/变差
go-stress -config bench.yaml -no-wait -baseline runs/prev/report.json
```

基线只读取汇总口径，不加载明细；请求数相差过大时（如时长不同）对比结论需要打折看，表头会同时打印两轮的请求数

存储模式的取舍见 [存储适配器](../architecture/storage.md)

## 🧩 JMeter 互转

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-jmx` | string | - | JMeter 脚本路径 |
| `-jmx-dump` | string | - | 把脚本转换为 go-stress 原生 YAML 写入该路径，**只转换不压测** |
| `-jmx-export` | string | - | 把当前配置导出为 JMeter 脚本写入该路径，**只转换不压测** |
| `-jmx-allow-lossy` | bool | `false` | 导入 `.jmx` 时即使存在会改变施加负载的元素也继续转换（仅导入方向） |

导入时默认遇到会改变负载模型的元素（限速定时器、逻辑控制器、脚本处理器等）即报错退出并逐条列明原因

导出时的配置来源与压测完全一致（`-jmx` > `-config` > `-curl` > `-har` > 命令行参数）：

```bash
go-stress -config plan.yaml -jmx-export plan.jmx   # 从 YAML
go-stress -curl req.txt     -jmx-export plan.jmx   # 从 curl
go-stress -har rec.har      -jmx-export plan.jmx   # 从 HAR
go-stress -url https://x -c 50 -n 100 -jmx-export plan.jmx   # 从命令行参数
```

两个方向的丢失项不同（各自有对方没有的能力），完整对照表见 [JMeter 互转](jmeter.md)

## 🌐 分布式参数

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-mode` | string | `cli` | 运行模式：`cli`（单机）/ `file` / `master` / `slave` / `control` / `chat`；`chat` 也可直接 `go-stress chat` |
| `-master` | string | - | Master 地址，Slave 模式必需，形如 `localhost:9090` |
| `-slave-id` | string | - | Slave 节点 ID，留空则自动生成 |
| `-slave-ip` | string | - | 注册到 Master 的 IP；NAT / 多网卡 / 跨机接入时显式指定，留空自动探测私网 IP |
| `-advertise-port` | int | `0` | 注册到 Master 的 gRPC 端口；容器映射到宿主机非 9090 时使用，`0` 表示同 `-grpc-port` |
| `-region` | string | `default` | 节点区域标签，供按区域选择节点使用 |
| `-grpc-port` | int | `9090` | gRPC 服务端口 |
| `-http-port` | int | `8080` | HTTP 管理端口，Master 模式使用 |
| `-realtime-port` | int | `0` | 实时报告端口；`0` 表示取配置文件，单机默认 `8088`，Slave 未配置时在 `8088~8187` 中自动选空闲端口 |

### 节点调度

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-workers-per-slave` | int | `100` | 每个 Slave 承担的 Worker 数量 |
| `-min-slave-count` | int | `1` | 启动任务所需的最小 Slave 数量 |
| `-max-failures` | int | `3` | 判定节点不健康的最大连续失败次数 |
| `-heartbeat-interval` | duration | `5s` | 心跳间隔 |
| `-heartbeat-timeout` | duration | `15s` | 心跳超时 |

### 认证

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-master-secret` | string | `go-stress-secret-key` | Master 密钥，生产环境务必修改 |
| `-token-issuer` | string | `go-stress-master` | Token 签发者 |
| `-token-expiration` | duration | `24h` | Token 有效期 |

完整说明见 [分布式模式](../architecture/distributed.md)

## 🎥 流量录制（Master）

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-record-port` | int | `8899` | 录制代理端口，`0` 关闭；浏览器 HTTP/HTTPS 代理指向该端口 |
| `-record-bind` | string | `127.0.0.1` | 录制代理监听地址；会解密 HTTPS，默认只监听回环 |

录制代理用本地 CA 做 HTTPS 中间人，CA 默认落在 `~/.go-stress/record-ca/`（`GO_STRESS_RECORD_CA_DIR` 可覆盖），首次使用需在浏览器/系统信任该证书录制结果一键导出 HAR，直接进入导入向导

完整流程、浏览器代理配置与失效排查见 [流量录制](recording.md)

## 🧠 MCP（AI 接入）

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-mcp-port` | int | `0` | MCP HTTP 端口，`0` 关闭；端点为 `/mcp`（Streamable HTTP） |
| `-mcp-bind` | string | `127.0.0.1` | MCP 监听地址；服务无鉴权，默认只监听回环 |
| `-mcp-stdio` | bool | `false` | 以 stdio 传输提供 MCP，供 Claude Code / Cursor / Claude Desktop 直接拉起；stdout 只走协议数据 |
| `-runs-dir` | string | `runs` | 报告产物根目录；报告分析工具从这里读 `report.json` |

工具覆盖配置 schema / 示例 / 校验 / 试跑 / curl 解析 / HAR 分析 / 报告归因，详见 [MCP](../architecture/mcp.md)
Master 自带的 Web 助手使用同一套工具，模型配置见 [ASSISTANT](assistant.md)

## 📝 日志参数

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-log-level` | string | `debug`（flag 零值） | 日志级别：`debug` / `info` / `warn` / `error` |
| `-log-file` | string | - | 日志文件路径，给出后按 100MB 滚动、保留 5 个历史文件 |
| `-verbose` | bool | `false` | 等价于 `-log-level debug` 并打开调用者信息 |
| `-quiet` | bool | `false` | 等价于 `-log-level error` |

优先级：`-verbose` > `-quiet` > `-log-level`；着色按输出目标自动判定（`NO_COLOR`、`TERM=dumb`、非终端时关闭）

## 🖥️ 终端监控与通知

`tui` / `watch` / `models` / `notify` 复用下列参数，默认访问 `http://127.0.0.1:8080`；令牌也可用 `GO_STRESS_API_TOKEN` 注入：

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-tui-url` | string | `http://127.0.0.1:8080` | Master 控制台地址（`tui` / `models` / `notify`） |
| `-tui-token` | string | -（读 `GO_STRESS_API_TOKEN`） | 访问令牌 |
| `-tui-interval` | duration | `2s` | TUI 刷新间隔 |
| `-watch-url` | string | `http://127.0.0.1:8080` | Master 控制台地址（`watch`） |
| `-watch-token` | string | -（读 `GO_STRESS_API_TOKEN`） | 访问令牌 |
| `-watch-scope` | string | - | 事件范围（如 `report` / `all`） |
| `-watch-task` | string | - | 只订阅指定任务事件 |
| `-watch-slave` | string | - | 只订阅指定节点事件 |
| `-watch-since` | string | - | 从指定事件序号续传（`Last-Event-ID`） |
| `-notify-read-all` | bool | `false` | 查看通知前先将全部通知标记为已读 |

```bash
go-stress tui -tui-url http://master:8080
go-stress watch -watch-url http://master:8080 -watch-scope report
go-stress models -tui-url http://master:8080
go-stress notify -notify-read-all
```

## 🧠 AI 会话

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-fake` | bool | `false` | AI 会话使用进程内假模型，无需 API Key，用于演示与自测终端效果 |
| `-workdir` | string | - | AI 会话（以及 MCP 文件/命令工具）的可读写目录，默认当前目录，所有路径限制在其内 |

## 🔬 性能分析

| 参数 | 类型 | 默认值 | 说明 |
|:-----|:-----|:-------|:-----|
| `-cpuprofile` | string | - | 把 CPU profile 写入该文件，压测结束后落盘 |
| `-memprofile` | string | - | 把堆 profile 写入该文件，压测结束后落盘 |

压测端自身开销也属于「测不准」的一部分，先出 profile 才能定位是工具还是被测系统到顶

## 💡 常用组合

```bash
# 最简压测
go-stress -url https://api.example.com -c 10 -n 100

# 先预检：配置、目标连通性、需要几个节点（不发压）
go-stress plan -config plan.yaml

# CI 场景：不驻留、不写报告文件、只报错误
go-stress -config plan.yaml -no-wait -no-report -quiet

# 定速压测：固定 500 请求/秒
go-stress -url https://api.example.com -c 50 -n 1000 -qps 500

# 按时长压测：持续 5 分钟，定速 200 请求/秒
go-stress -url https://api.example.com -c 30 -duration 5m -qps 200

# 测量建连开销：关掉长连接
go-stress -url https://api.example.com -c 20 -n 500 -keepalive=false

# 持久化到 BadgerDB，便于事后按节点/任务查询
go-stress -config plan.yaml -storage badger

# 导入 JMeter 脚本并导出为原生配置
go-stress -jmx plan.jmx -jmx-dump plan.yaml

# 容量自测：本机 50 并发能打多少，再按目标 QPS 反推节点数
go-stress capacity -c 50 -duration 3s -qps 100000

# 分布式：Master 起控制面，Slave 在别的机器注册
go-stress -mode master -http-port 8080 -grpc-port 9090
go-stress -mode slave  -master master-host:9090 -region beijing
```

### 推荐顺序

1. `plan` 预检（几秒，零成本）
2. 小流量跑一轮（`-c 10 -n 100`），确认成功率与数据结构
3. 用 `thresholds` 固化达标线，再进 CI
4. 单机打满后再上分布式，按目标 QPS 扩 Slave
