# MCP（AI 接入）

go-stress 内置一个 MCP（Model Context Protocol）服务，支持 Streamable HTTP 与 stdio 两种传输，让 AI 客户端直接读写压测配置：
先查字段与示例，再校验、试跑，最后把稳定的用例放大并发

## 启动

```bash
# 启动后默认只监听 127.0.0.1:8099
go-stress -mcp-port 8099

# 容器里要让宿主机访问，必须绑到 0.0.0.0（服务无鉴权，注意网络隔离）
go-stress -mcp-port 8099 -mcp-bind 0.0.0.0

# 以 stdio 传输接入 Claude Code / Cursor / Claude Desktop（由客户端直接拉起进程）
go-stress -mcp-stdio
```

| 参数 | 环境变量 | 默认值 | 说明 |
|:-----|:---------|:-------|:-----|
| `-mcp-port` | `GO_STRESS_MCP_PORT` | `0`（关闭） | MCP HTTP 端口 |
| `-mcp-bind` | `GO_STRESS_MCP_BIND` | `127.0.0.1` | 监听地址 |
| `-mcp-stdio` | - | `false` | 以 stdio 传输提供 MCP；stdout 只输出协议数据，日志走 stderr |
| `-runs-dir` | `GO_STRESS_RUNS_DIR` | `runs` | 报告产物根目录，报告分析工具从这里读 `report.json` |
| `-workdir` | - | 当前目录 | 文件读写与命令执行的工作目录，所有路径限制在其内 |

MCP 端点：`http://<host>:<port>/mcp`（Streamable HTTP，JSON-RPC 2.0）

## 客户端配置

在支持 HTTP MCP 的客户端（Trae / Claude Desktop 等）里新增一个服务器，类型选 HTTP / Streamable HTTP：

```json
{
  "mcpServers": {
    "go-stress": {
      "type": "http",
      "url": "http://127.0.0.1:8099/mcp"
    }
  }
}
```

## 工具

| 工具 | 作用 |
|:-----|:-----|
| `stress_quick_config` | 用精简步骤快速拼出合法配置：自动补状态码断言、校验依赖链，经真实 Loader 校验后返回规范化 YAML/JSON |
| `stress_config_schema` | 完整配置字段速查 + 当前可用模板函数清单 |
| `stress_capabilities` | 当前支持的能力清单：协议、断言/提取器类型、达标线指标、配置来源与已知限制 |
| `stress_examples` | 可直接改用的示例：单接口 / 依赖链 / CSV + 定速 |
| `stress_validate_config` | 校验 YAML/JSON（支持内联或文件路径），返回摘要或具体错误 |
| `stress_normalize_config` | 输出规范化后的 YAML / JSON 与摘要 |
| `stress_plan` | 开跑前体检：worker 数、预计请求量、所需节点，并指出断言/达标线/变量/依赖缺口 |
| `stress_run` | 本机试跑并返回 QPS、成功率、P50/P95/P99、达标线 |
| `stress_template_render` | 验证变量与函数渲染（含 `{{.步骤.变量}}`） |
| `stress_csv_inspect` | 读取 CSV，返回列名、行数与预览 |
| `stress_parse_curl` | curl 命令（或文件）转配置 |
| `stress_import_jmeter` | 导入 .jmx：YAML + 转换报告 |
| `stress_export_jmeter` | 导出 .jmx：脚本文本 + 转换报告 |
| `stress_har_analyze` | HAR 步骤链分析：可注入变量与出现位置 |
| `stress_har_build_config` | 按顺序与变量配置生成 YAML |
| `stress_report_list` | 列出历史运行（`runs/<run_id>/`）：目标、并发、成功率、QPS、延迟分位、是否达标 |
| `stress_report_analyze` | 读 `report.json` / `manifest.json` / `junit.xml`：指标、状态码分布、错误 TopN、最慢接口、达标线与归因建议 |
| `stress_save_config` | 校验后把配置写入文件（仅限当前工作目录内；已存在需 `overwrite`） |
| `stress_read_config` | 读取并解析工作目录内的压测脚本（YAML/JSON），返回原文、结构化摘要与文件信息 |
| `workspace_read` | 读取工作目录内的文本文件（支持 offset/limit 分段读） |
| `workspace_write` | 在工作目录内创建或整文件覆盖写入（已存在需 `overwrite=true`） |
| `workspace_edit` | 在工作目录内做精确字符串替换，返回 diff |
| `workspace_list` | 列出工作目录内的文件与子目录（不递归） |
| `shell_run` | 在工作目录内执行命令，返回退出码、stdout、stderr 与耗时（超时上限 5 分钟，破坏性命令会被拒绝） |

配置、HAR、curl、CSV 等工具同时接受内联文本与 `path`（文件路径），与 CLI 的用法一一对应

推荐调用顺序：

1. 按接口描述写用例：先用 `stress_quick_config` 用 steps 拼装，自动补状态码断言并校验依赖链
2. 需要脚本钩子 / 数据源处理器 / 通知等复杂能力时查 `stress_config_schema` / `stress_examples` 补充字段，再用 `stress_validate_config` 校验
3. `stress_plan` 体检用例缺口（断言、达标线、未定义变量、未使用提取器等）
4. `stress_run` 用 `concurrency=1, requests=1` 试跑，确认变量渲染与断言
5. 断言稳定后再放大并发 / 时长，或交给分布式集群执行
6. 想复盘已有运行：`stress_report_list` 找 `run_id` → `stress_report_analyze` 读产物做归因
7. 要留档时用 `stress_save_config` 写到 `cases/*.yaml`（只能写当前工作目录内）

Web 控制台的「AI 助手」页用的是同一套工具（见 [AI 助手使用手册](../guides/assistant.md)），无需重复配置

## 安全边界

- MCP 服务**没有鉴权**，默认只监听回环；绑到 `0.0.0.0` 前请确认网络隔离
- `workspace_*` 与 `shell_run` 的文件读写和执行范围都限制在 `-workdir`（默认当前目录）内，越界路径会被拒绝；破坏性命令（如 `rm -rf /`）直接拒绝
- `stress_run` 会真实发压，内置护栏：并发 ≤ 1000、时长 ≤ 5m、请求数 ≤ 2,000,000
- 试跑会忽略 `notify` 与 `outputs`，不会发群消息、不会写 Kafka
- 试跑强制关闭实时报告服务，不占端口、不生成报告文件

## 手工验证

```bash
curl -s http://127.0.0.1:8099/mcp \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
```
