# UML 索引

结构图统一放在 `docs/uml/`，图源只用 Mermaid，直接写在 Markdown 里：评审时能看 diff，不用维护图片附件

| 图 | 所在文档 | 内容 |
|---|---|---|
| 模块分层 | [助手结构图](assistant.md#1-模块分层) | 调用方、接口层、编排层、能力层的边界 |
| 包依赖 | [助手结构图](assistant.md#2-包依赖) | `internal/assistant` → `internal/assistant/agent` / `internal/assistant/llm` / `internal/mcp` 的单向依赖 |
| Web 会话时序 | [助手结构图](assistant.md#3-web-一轮会话时序) | 从 POST 到 `done` 再到落盘的完整往返 |
| 工具循环状态机 | [助手结构图](assistant.md#4-工具循环状态机) | 直出、正常、触顶、报错四条出口 |
| 子 agent 并行时序 | [助手结构图](assistant.md#5-子-agent-并行时序) | 同一轮两个 `task` 并发与事件归属 |
| 授权挂起时序 | [助手结构图](assistant.md#6-授权挂起时序) | 工具等待用户裁决与超时 |
| 前端组件与事件流 | [助手结构图](assistant.md#7-前端组件与事件流) | SSE → `applyEvent` → 卡片渲染 |
| 运行时序 | [集群搭建](../operations/cluster-setup.md) | Master/Slave 部署、K8s Lease 选主与扩缩容时序 |
| 系统上下文 | [整体架构](../architecture/overview.md#2-系统上下文) | 控制面、执行面、存储与模型的关系 |
| 压测数据流 | [整体架构](../architecture/overview.md#4-一次压测的数据流) | 配置下发、发压、上报、报告的时序 |

## 约定

- 节点名用英文 ID + 中文标签，例如 `A["浏览器"]`，避免特殊字符破坏渲染
- 时序图里只画跨进程/跨层的关键调用，细枝末节写在正文表格里
- 改了事件名、角色名、接口路径，同步改图与 [助手模块架构](../architecture/assistant.md) 的事件表
