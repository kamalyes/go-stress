# pkg/ 对外 SDK 边界

`pkg/` 是本仓对外可嵌入的引擎与公共库：外部程序只依赖 `pkg/` 就能复用压测执行、统计、协议、断言、脚本、快照与存储能力，不需要感知控制台的业务域；控制台自身的业务规则一律放在 `internal/core`，不进入 `pkg/`

## 公开 API（可被外部依赖）

| 包 | 定位 | 主要入口 |
|---|---|---|
| `pkg/executor` | 压测执行内核：调度、并发、依赖、提取、断言、处理器、混沌与钩子 | `RunTask`、`RunOptions`、`NewExecutor`、`NewScheduler`、`NewScriptRunner` |
| `pkg/types` | 引擎公共类型：协议、断言、提取器、运行与存储模式 | `ProtocolType`、`VerifyType`、`ExtractorType`、`RunMode`、`StorageMode` |
| `pkg/verify` | 断言注册表与内置 HTTP 断言实现 | `Register`、`Get`、`NewHTTPVerifier` |
| `pkg/protocol` | HTTP / WebSocket / gRPC / Kafka / Redis / MQTT / TCP / UDP 协议实现 | `NewHTTPClient`、`NewGRPCClient`、`ProbeGRPC` 等客户端构造 |
| `pkg/scripting` | 多引擎脚本运行时、模板函数与中断机制 | `Engine` / `Session` 注册表、`TemplateFuncList`、`GoContext`、`AbortScript` |
| `pkg/statistics` | 实时统计、直方图、阈值、报告生成与导出 | `NewCollector`、`NewReportBuilder`、`NewReportExporter`、`EvaluateThresholds` |
| `pkg/snapshot` | 用例文件快照、恢复与差异对比 | `NewStore`、`Save`、`Diff`、`Restore` |
| `pkg/storage` | 内存 / SQLite / Badger 明细存储适配 | `NewStorageFactory`、`Interface`、`StorageConfig` |
| `pkg/output` | 结果输出到 Kafka 等外部通道 | `Open`、`Sink`、`Fanout`、`Register` |
| `pkg/logger` | 轻量日志封装 | `New`、`Default`、`Flush` |
| `pkg/pbmo` | 结构体与 protobuf 消息的同名字段转换 | `Register`、`ToPB`、`FromPB` |
| `pkg/persist` | GORM 通用仓储、条件构造与事务上下文 | `Repository`、`Cond`、`WithTx` |

## 内部实现（不属于对外承诺）

- `internal/core/**`：领域规则（`apidef`、`audit`、`datasource`、`egress`、`environment`、`flow`、`graph`、`notify`、`plan`、`regression`、`report`、`requirement`、`resilience`、`run`、`secret`、`testcase`、`update`）；新业务逻辑只能加在这里
- `internal/server/**`：RPC 适配、错误映射与参数校验，不放入 `pkg/`
- `internal/model/**`、`internal/repository/**`：控制台持久化模型与仓储实现，不面向外部复用
- `internal/distributed/**`、`internal/app/**`：调度进程（`common` / `control` / `master` / `slave`）与装配逻辑（`server` / `worker` / `control`）
- `internal/assistant/**`、`internal/mcp/**`、`internal/chat/**`、`internal/terminal/**`：助手编排、工具注册、终端会话与 TUI

## 约束

1. `pkg/` 不得依赖 `internal/server`、`internal/distributed`、`internal/app`、`internal/assistant`、`internal/mcp`、`internal/chat`；目前允许复用 `internal/config`、`internal/core/egress`、`internal/model` 与 `internal/infra/{notify,redis}` 这类共享基础包；该约束由 [boundary_test.go](../../internal/server/service/boundary_test.go) 与 [.golangci.yml](../../.golangci.yml) 的 `sdk` depguard 规则双重守卫
2. 新增业务逻辑只进 `internal/core`，不往 `pkg/` 加领域代码；`pkg/` 只收可独立复用的引擎能力
3. `pkg/` 的导出类型保持向后兼容：删改导出字段或签名视为破坏性变更，需要同步更新本说明
4. 新增 `pkg/` 对 `internal/` 的依赖需同步更新 boundary 测试与 depguard 白名单，避免共享层边界继续扩大
