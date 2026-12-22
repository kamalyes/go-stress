# go-stress 文档索引

文档按用途分四类：**架构与设计**、**使用手册**、**运维与部署**、**结构图**；改代码时同步改对应文档，所有图只用 Mermaid 写在 Markdown 里，不另存图片

## 架构与设计

先看这些能建立整体认知，再进具体功能

| 文档 | 内容 |
|---|---|
| [整体架构](architecture/overview.md) | `cli` / `file` / `master` / `slave` / `control` / `chat` 六种运行模式、系统上下文、模块分层、一次压测的数据流与关键边界 |
| [AI 助手模块架构](architecture/assistant.md) | 助手的分层与文件职责、请求生命周期、上下文组装、SSE 协议、会话/记忆/技能、失败边界、扩展点 |
| [工具循环与子 agent](architecture/assistant-agents.md) | `task` 协议、四个内置角色、Runner 并发与超时、两种派发方式、过程回传、并发保序、排错 |
| [MCP](architecture/mcp.md) | 工具清单、HTTP/stdio 启动方式、安全边界；助手与 MCP 共用同一套工具 |
| [分布式模式](architecture/distributed.md) | Master/Slave 职责、任务 API、节点调度、鉴权与数据一致性、控制台能力 |
| [存储适配器](architecture/storage.md) | memory / sqlite / badger 的取舍与切换 |
| [pkg 对外 SDK 边界](architecture/pkg-sdk.md) | 公开 API 包清单、内部实现范围与依赖约束 |
| [链路追踪](architecture/tracing.md) | 每请求 trace-id、与被压服务日志对齐、响应头回捞 |
| [脚本引擎实现](../pkg/scripting/README.md) | 引擎接口与注册表、四个引擎实现、中断机制、模板函数桥、扩展新引擎 |
| [Go 脚本中断方案](architecture/scripting-go-abort.md) | 问题根因、方案取舍、检查点与 Goexit 设计、阻塞原语拒绝、测试验收 |
| [接口定义](swagger/control.swagger.yaml) | 控制面与业务接口的 OpenAPI 定义，另见 [business.swagger.yaml](swagger/business.swagger.yaml) |

## 使用手册

面向「要把压测跑起来」的人

| 文档 | 内容 |
|---|---|
| [快速开始](guides/getting-started.md) | 安装、第一个压测、读懂报告 |
| [命令行参考](guides/cli.md) | 全部参数、默认值、常用组合 |
| [配置文件](guides/config.md) | YAML / JSON 全部字段与取值 |
| [负载形态](guides/load-profile.md) | 定速、思考时间、渐进启动、CSV 数据驱动 |
| [高并发与线程模型](guides/concurrency-model.md) | Goroutine 与 netpoller 如何支撑单机高并发、4C8G/8C16G 容量与内存模型、热路径与统计的无锁设计、与 JMeter 线程模型对比及压测机容量调优 |
| [脚本钩子](guides/scripting.md) | Go / JS / Lua 引擎与 Python 外部运行器、内置函数、沙箱与超时 |
| [变量函数](guides/variables.md) | 80 个内置模板函数 |
| [JMeter 互转](guides/jmeter.md) | `.jmx` 与配置双向转换、元素映射、有损项 |
| [流量录制](guides/recording.md) | 代理配置、CA 信任、Docker 场景注意、录制失效排查 |
| [压测计划](guides/plans.md) | 用例按阶段编排、手动 / 间隔触发、阶段覆盖、失败策略与排障 |
| [压测最佳实践](guides/playbook.md) | 容量换算、场景矩阵、SLO、结果判读、Kafka/ClickHouse 明细 |
| [AI 助手使用手册](guides/assistant.md) | 控制台与终端会话、模型配置、常用命令、长期记忆 |

## 运维与部署

面向「要长期跑、要排障」的人

| 文档 | 内容 |
|---|---|
| [Kubernetes 部署指南](../DEPLOY.md) | Helm / Kustomize 部署、生产 values、令牌与密钥、可观测、故障排查 |
| [集群搭建](operations/cluster-setup.md) | 拓扑、部署方式索引（Compose / 多进程 / 裸机 / Helm / Kustomize / WorkerPool）、运行时序、验收清单与 CSV 分片 |
| [存储与报告](operations/reports.md) | 报告产物、JUnit 门禁、指标口径、Prometheus / Grafana |

## 结构图

| 文档 | 内容 |
|---|---|
| [助手结构图](uml/assistant.md) | 模块分层、包依赖、Web 会话时序、工具循环状态机、子 agent 并行、授权挂起、前端组件与事件流 |
| [UML 索引](uml/README.md) | 图清单与维护约定 |

## 按角色读

| 我是谁 | 建议顺序 |
|---|---|
| 第一次用 | [快速开始](guides/getting-started.md) → [配置文件](guides/config.md) → [压测最佳实践](guides/playbook.md) |
| 要改 AI 助手 | [整体架构](architecture/overview.md) → [助手模块架构](architecture/assistant.md) → [助手结构图](uml/assistant.md) → [工具循环与子 agent](architecture/assistant-agents.md) |
| 要接 MCP 客户端 | [MCP](architecture/mcp.md) → [助手模块架构](architecture/assistant.md) 第 2 节（工具层接口） |
| 要搭集群 | [分布式模式](architecture/distributed.md) → [集群搭建](operations/cluster-setup.md) → [存储与报告](operations/reports.md) |
| 要编排多轮压测 | [压测计划](guides/plans.md) → [配置文件](guides/config.md)（阶段覆盖的字段） |

## 维护约定

1. **文档跟着代码走**：改了行为就改文档，过期描述比没有更糟
2. **图源只放 Mermaid**：结构、时序、状态机都写在 Markdown 里，评审时能一起看 diff
3. **一篇一个主题**：架构文档讲「为什么这样设计」，手册讲「怎么用」，不要把两者混在一起
4. **路径与常量写清楚**：新增环境变量、上限、目录要同步进对应表格
