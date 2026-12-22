# 存储适配器

go-stress 的存储只负责**请求明细**：聚合指标（QPS、P95 等）始终由 `pkg/statistics` 在内存里算，与存储模式无关；选存储只影响「事后能不能翻明细、能不能 SQL 查询」

## 🚀 先选模式

| 模式 | 性能 | 持久化 | 需要 cgo | 适用 |
|:-----|:-----|:-------|:---------|:-----|
| `memory`（默认） | 最快 | ❌ | 否 | 短时压测、只看聚合指标 |
| `sqlite` | 快（异步批量写） | ✅ | **是** | 单机、需要 SQL 查明细 |
| `badger` | 很快（LSM-Tree） | ✅ | 否 | 大数据量、无 cgo 环境 |

```bash
# 默认：内存，零配置
go-stress -url https://api.example.com -c 100 -n 10000

# 持久化到 SQLite（需要 CGO 构建）
go-stress -config smoke.yaml -storage sqlite

# 持久化到 BadgerDB（纯 Go，容器镜像可直接用）
go-stress -config smoke.yaml -storage badger
```

配置文件里也可以写：

```yaml
storage: badger      # memory | sqlite | badger
```

命令行显式给出 `-storage` 时覆盖配置文件

## 📁 文件落在哪

存储路径由执行器按报告目录推导，**没有单独的路径参数**：

```
stress-report/<时间戳>/
├── index.html
├── report.json        # 指标与明细，HTML 同目录加载
├── report.css / report.js / report_actions.js
├── report.md / report.docx / report.pdf   # 交付级报告（生成失败不阻断）
├── junit.xml          # 配置 thresholds 时
├── details.db         # -storage sqlite
└── badger/            # -storage badger
```

报告前缀用 `-report-prefix` 改：

```bash
go-stress -config smoke.yaml -storage badger -report-prefix perf/20260501
```

## 🧠 三种实现的行为

| 模式 | 实现要点 |
|---|---|
| Memory | 分类切片尾部追加，均摊 O(1)；查询「最新在前」由读侧倒着分页；每个分类切片默认上限 2 万条（`GO_STRESS_MAX_DETAILS` 可调，0 表示不限），超限丢弃最旧的一半；进程退出即丢 |
| SQLite | WAL 模式；异步通道缓冲 10000 条，每 100 条或 1 秒批量提交；`CGO_ENABLED=0` 构建下是桩实现，选择 `sqlite` 会在启动阶段明确报错并提示改用 badger 或 CGO 构建 |
| BadgerDB | LSM-Tree，纯 Go，无 cgo；异步通道缓冲 10000 条，每批 500 条或每秒刷新，队列打满时退化为同步写；按键前缀扫描，不支持 SQL |

## 🧩 Go 调用

存储工厂在 `pkg/storage`，不在 `statistics`；`Interface` 提供 `Write` / `Query` / `Count` / `Close` / `GetNodeID`，查询支持 `StatusFilter` 与 `nodeID` / `taskID` 过滤：

```go
import (
    "github.com/kamalyes/go-stress/pkg/logger"
    "github.com/kamalyes/go-stress/pkg/storage"
)

factory := storage.NewStorageFactory(logger.Default)
store, err := factory.CreateStorage(&storage.StorageConfig{
    Type:   storage.StorageModeBadger,
    NodeID: "node-1",
    Path:   "stress-report/1793643781/badger",
})
if err != nil {
    return err
}
defer store.Close()
```

`StorageConfig.Params` 目前没有对外生效的批处理参数；批量大小、缓冲与刷新间隔是内置值

## ✅ 最佳实践

1. **默认用 memory**：聚合指标已经足够做结论，明细只是排查用
2. **需要事后查明细再用 sqlite / badger**：两者都会把报告目录变成持久化数据
3. **容器里用 badger**：镜像默认 `CGO_ENABLED=0`，sqlite 不可用
4. **长稳压测记得清理报告目录**：明细文件会随请求数增长，用 cron 或对象存储归档
