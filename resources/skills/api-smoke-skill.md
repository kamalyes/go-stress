# 单接口冒烟压测

适用：首次接入一个 HTTP 接口，需要先确认可用再做负载放大。

1. 用 `stress_quick_config` 生成最小配置，只保留一个步骤与状态码断言
2. 用 `stress_validate_config` 校验字段与断言类型
3. 用 `stress_run` 以 `concurrency=1、requests=1` 试跑，确认返回 200 与业务字段
4. 确认无误后按目标 QPS 放大并发与时长，并补上达标线：
   - 核心读接口：`p(95)<300`、`p(99)<800`、`rate<0.001`
   - 写接口：`p(95)<500`
5. 未达成目标时用 `stress_report_analyze` 做归因，按「成功率 → 状态码 → 错误 TopN → 长尾」顺序排查
