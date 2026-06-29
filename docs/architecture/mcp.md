# MCP（AI 接入）

go-stress 内置 MCP（Model Context Protocol）服务，支持 Streamable HTTP 与 stdio，让 AI 客户端直接读写压测配置、试跑、分析报告

## 启动

```bash
# HTTP 端点 http://127.0.0.1:8099/mcp（默认只监听回环）
go-stress -mcp-port 8099

# 容器内需对外访问时显式绑定，服务无鉴权注意网络隔离
go-stress -mcp-port 8099 -mcp-bind 0.0.0.0

# stdio 传输（Claude Code / Cursor / Claude Desktop 直接拉起进程）
go-stress -mcp-stdio
```

| 参数 | 环境变量 | 默认值 | 说明 |
|:-----|:---------|:-------|:-----|
| `-mcp-port` | `GO_STRESS_MCP_PORT` | `0`（关闭） | MCP HTTP 端口 |
| `-mcp-bind` | `GO_STRESS_MCP_BIND` | `127.0.0.1` | 监听地址 |
| `-mcp-stdio` | - | `false` | stdio 传输，stdout 只输出协议数据，日志走 stderr |
| `-runs-dir` | `GO_STRESS_RUNS_DIR` | `runs` | 报告产物目录，报告分析工具从这里读 `report.json` |
| `-workdir` | - | 当前目录 | 文件读写与命令执行工作目录，所有路径限制在其内 |

HTTP 客户端配置示例：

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

按能力域注册（`internal/mcp/{stress,fsx,discovery,ops,browser}`）

| 分组 | 工具 |
|:-----|:-----|
| 配置与生成 | `stress_quick_config` `stress_config_schema` `stress_capabilities` `stress_about` `stress_examples` `stress_validate_config` `stress_normalize_config` `stress_template_render` `stress_script_guide` |
| 导入导出 | `stress_parse_curl` `stress_import_jmeter` `stress_export_jmeter` `stress_har_analyze` `stress_har_build_config` `stress_csv_inspect` `stress_import_run` `stress_import_swagger` `stress_grpc_probe` `stress_record` |
| 预检与试跑 | `stress_plan` `stress_run` `stress_goal_check` `task_plan` `testcase_draft` |
| 报告分析 | `stress_report_list` `stress_report_analyze` |
| 配置与资源 | `stress_save_config` `stress_read_config` `stress_resource_read` `stress_resource_search` |
| 集群 | `cluster_slaves` `cluster_run` `cluster_status` `cluster_stop` `cluster_tasks` `cluster_retry` |
| 工作区 | `workspace_read` `workspace_write` `workspace_edit` `workspace_list` `workspace_grep` `shell_run` |
| 技能与生态 | `skill_list` `skill_create` `skill_import` `ecosystem_search` |
| 运维排查 | `ops_system_metrics` `ops_process_top` `ops_dns_lookup` `ops_net_probe` `ops_log_tail` `ops_k8s_overview` `ops_k8s_resources` `ops_k8s_describe` `ops_k8s_events` `ops_k8s_logs` |
| 其它 | `pet_remind` `requirement_list` `requirement_review` |
| 浏览器（可选） | `browser_open` `browser_snapshot` `browser_click` `browser_type` `browser_eval` `browser_screenshot` `browser_close`，需 `GO_STRESS_BROWSER_ENABLED=true` |

配置、HAR、curl、CSV 等工具同时接受内联文本与 `path`，与 CLI 用法一致

推荐顺序：

1. 用 `stress_quick_config` 拼配置，或用 `stress_config_schema` / `stress_examples` / `stress_resource_search` 查字段与模板
2. `stress_validate_config` 校验，再用 `stress_plan` 体检断言、达标线、变量与依赖缺口
3. `stress_run` 小流量试跑（`concurrency=1, requests=1`）确认链路与断言
4. 断言稳定后放大并发 / 时长，或交给分布式集群执行
5. 复盘：`stress_report_list` 找 `run_id` → `stress_report_analyze` 做归因

Web 控制台的「AI 助手」与终端 `chat` 使用同一套工具（见 [AI 助手使用手册](../guides/assistant.md)）

## 安全边界

- MCP 服务**没有鉴权**，默认只监听回环；绑定 `0.0.0.0` 前确认网络隔离
- `workspace_*` 与 `shell_run` 限制在 `-workdir` 内，越界路径与破坏性命令会被拒绝；`shell_run` 超时上限 5 分钟
- `stress_run` 内置护栏：并发 ≤ 1000、时长 ≤ 5m、请求数 ≤ 2,000,000
- 试跑忽略 `notify` 与 `outputs`，强制关闭实时报告服务，不占端口、不写报告文件
- 浏览器默认关闭且默认只允许回环地址，域名授权与审计见 [AI 助手使用手册](../guides/assistant.md)

## 手工验证

```bash
curl -s http://127.0.0.1:8099/mcp \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
```
