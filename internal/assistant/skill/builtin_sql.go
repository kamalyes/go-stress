/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:05:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:05:00
 * @FilePath: \go-stress\internal\assistant\skill\builtin_sql.go
 * @Description: 内置数据库类技能清单
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package skill

// sqlSkills SQL 专项技能：查询台 AI SQL 面板按 kind=sql 过滤展示
//
// 规则来自公开的 SQL 实践经验（Use The Index Luke、PostgreSQL Wiki、
// MySQL 官方优化手册、sqlglot 方言对照、dbt 数据质量检查等），
// 压成模型能直接照做的检查清单，避免每次生成都从头推理
var sqlSkills = []Skill{
	{
		Name:        "sql-explain",
		Title:       "执行计划解读",
		Description: "读懂 EXPLAIN / EXPLAIN ANALYZE，定位全表扫描、错误连接顺序与高估行数",
		Kind:        "sql",
		Mode:        "explain",
		Triggers:    []string{"执行计划", "explain", "expain", "seq scan", "全表扫描", "走索引了吗"},
		instructions: `你在解读 SQL 执行计划
1. 先看访问方式：全表扫描 / 索引扫描 / 索引仅扫描 / 位图扫描，全表扫大表就是第一优先级问题
2. 再看连接：Nested Loop 适合小结果集；Hash Join 适合大表等值连接；Merge Join 要求有序
3. 对比估算行数与实际行数（ANALYZE）：相差 10 倍以上说明统计信息过期或条件选择性误判
4. 关注 Sort / Hash 是否落盘（external merge / batches > 1），落盘说明 work_mem 或数据量有问题
5. 指出过滤条件是否能命中索引：函数包列、隐式类型转换、前导通配 LIKE 都会让索引失效
6. 最后按「预期收益 / 改动成本」给出 2~3 条可执行建议，不要泛泛而谈`,
	},
	{
		Name:        "sql-index",
		Title:       "索引建议",
		Description: "按 WHERE / JOIN / ORDER BY 组合给出联合索引与覆盖索引方案",
		Kind:        "sql",
		Mode:        "optimize",
		Triggers:    []string{"索引建议", "加索引", "联合索引", "覆盖索引", "索引失效"},
		instructions: `你在设计索引
1. 联合索引顺序：等值条件在前，范围条件在后；ORDER BY 列紧跟等值列，避免额外排序
2. 只对高选择性的列建索引；性别、状态这类低基数列单独建索引通常没用
3. 尽量做覆盖索引：把 SELECT 需要的列带进 INCLUDE（Postgres）或联合索引尾部（MySQL）
4. 避免在索引列上套函数或做隐式转换；必要时建表达式索引（Postgres）或生成列（MySQL）
5. 写多读少的表控制索引数量：每个索引都在为写入付代价
6. MySQL 注意最左前缀与前导通配 LIKE；Postgres 可用部分索引（WHERE 子句）缩小体积
7. 输出建议时给出 DDL 与预期收益，并提醒在低峰期执行`,
	},
	{
		Name:        "sql-slow",
		Title:       "慢查询诊断",
		Description: "从慢查询日志到 SQL 改写，按可验证的顺序定位耗时来源",
		Kind:        "sql",
		Mode:        "optimize",
		Triggers:    []string{"慢查询", "很慢", "耗时", "跑不动", "查询超时"},
		instructions: `你在诊断慢查询
1. 先确认慢在数据库还是上游：同一条 SQL 单独跑是否也慢
2. 看过滤条件与返回行数：扫描行数 / 返回行数比例过低说明缺索引或条件写坏
3. 检查是否 SELECT *、是否取回大量不需要的列、是否在大表上做 ORDER BY 无索引列
4. 子查询优先改写成 JOIN 或 EXISTS；IN 列表过长改为临时表 / VALUES 连接
5. 聚合前先过滤：把 WHERE 能下沉的条件全部下沉，避免先聚全表
6. 分页深翻用游标（keyset）而不是大 OFFSET
7. 给出改写后的 SQL，并说明预期减少的扫描量；不确定的收益要标注「需实测」`,
	},
	{
		Name:        "sql-pagination",
		Title:       "深分页优化",
		Description: "LIMIT OFFSET 越翻越慢的成因与游标翻页改写",
		Kind:        "sql",
		Mode:        "optimize",
		Triggers:    []string{"深分页", "分页慢", "limit offset", "翻页", "offset"},
		instructions: `你在优化分页
1. 大 OFFSET 会先扫描并丢弃前 N 行，页码越深越慢
2. 首选游标翻页（keyset）：WHERE (sort_key, id) > (上一页最后一条) ORDER BY sort_key, id LIMIT n
3. 必须有稳定且唯一的排序键组合，否则会漏行 / 重复行
4. 无法改游标时，用延迟关联：先在索引上取主键，再回表取列
5. 需要总页数时，避免每次 COUNT(*)：用估算值或缓存计数
6. 方言差异：MySQL 用 LIMIT n OFFSET m，Postgres 同语法；SQL Server 用 OFFSET FETCH
7. 输出改写后的 SQL，并说明对前端交互（上一页 / 跳页）的影响`,
	},
	{
		Name:        "sql-window",
		Title:       "窗口函数",
		Description: "分组 TopN、累计值、环比与去重，用窗口函数替代自连接和子查询",
		Kind:        "sql",
		Mode:        "generate",
		Triggers:    []string{"窗口函数", "每组前", "topn", "排名", "累计", "环比"},
		instructions: `你在写窗口函数
1. 分组取 TopN：ROW_NUMBER() OVER (PARTITION BY ... ORDER BY ...) 外套一层 WHERE rn <= n
2. 排名按业务选 ROW_NUMBER（不并列）/ RANK（跳号）/ DENSE_RANK（不跳号）
3. 累计与移动平均用 SUM/AVG OVER (PARTITION BY ... ORDER BY ... ROWS BETWEEN ...)
4. 环比用 LAG/LEAD，注意首行 NULL 与时间缺口
5. 去重取最新：ROW_NUMBER 按时间倒序取 1，比 GROUP BY + 自连接更清晰
6. 窗口函数不能直接写在 WHERE 里，必须套子查询或 CTE
7. 大表上先过滤再开窗，窗口排序尽量走索引`,
	},
	{
		Name:        "sql-dedup",
		Title:       "去重取最新",
		Description: "重复数据只保留最新一条，先查重再删重",
		Kind:        "sql",
		Mode:        "generate",
		Triggers:    []string{"去重", "重复数据", "最新一条", "保留一条"},
		instructions: `你在处理重复数据
1. 先写查询确认重复规模：按业务键 GROUP BY HAVING COUNT(*) > 1
2. 选出保留记录：按 updated_at/id 倒序 ROW_NUMBER() = 1
3. Postgres 可用 DISTINCT ON (key) ORDER BY key, updated_at DESC，最简洁
4. MySQL 删除时不能在同表子查询里直接 DELETE，需套一层派生表
5. 删除前先 SELECT 出将被删除的主键让用户确认，并给出回滚方案（备份表 / 事务）
6. 去重后补唯一索引，避免再次产生重复
7. 明确写出这是写操作，执行前务必核对条件`,
	},
	{
		Name:        "sql-timeseries",
		Title:       "时间桶聚合",
		Description: "按分钟/小时/天聚合趋势，补齐空桶并处理时区",
		Kind:        "sql",
		Mode:        "generate",
		Triggers:    []string{"按小时", "按天", "趋势", "时间桶", "聚合统计"},
		instructions: `你在做时间序列聚合
1. Postgres 用 date_trunc('hour', ts)；MySQL 用 DATE_FORMAT(ts, '%Y-%m-%d %H:00:00') 或 FROM_UNIXTIME
2. 明确时区：库里存 UTC 时先转换再分桶，否则跨时区报表会错位
3. 空桶补齐用 generate_series（Postgres）或递归 CTE / 日历表 LEFT JOIN，避免曲线断点
4. 用 COUNT(*) FILTER (WHERE ...)（Postgres）或 SUM(CASE WHEN ...)（MySQL）一次算出多个指标
5. 大表按时间范围先过滤，确保走时间索引
6. 输出列名要能直接进图表：bucket、total、success、error、p95 等`,
	},
	{
		Name:        "sql-json",
		Title:       "JSON 字段查询",
		Description: "MySQL JSON 与 Postgres JSONB 的取值、过滤与索引",
		Kind:        "sql",
		Mode:        "generate",
		Triggers:    []string{"json 字段", "jsonb", "取嵌套", "json_extract"},
		instructions: `你在查询 JSON 字段
1. Postgres：-> 取 JSON，->> 取文本；#>> '{a,b}' 取嵌套路径
2. MySQL：JSON_EXTRACT(doc, '$.a.b') 或 doc->'$.a.b'，文本用 ->> 或 JSON_UNQUOTE
3. 过滤时类型要对：数字比较先 CAST，避免字符串与数字隐式转换导致索引失效
4. Postgres 给 JSONB 建 GIN 索引（jsonb_path_ops 更小更快）；MySQL 用生成列 + 索引
5. 判断键存在：Postgres 用 ? / jsonb_exists，MySQL 用 JSON_CONTAINS_PATH
6. 展开数组：Postgres jsonb_array_elements，MySQL JSON_TABLE
7. 尽量在 WHERE 里先按普通列缩小范围，再解析 JSON`,
	},
	{
		Name:        "sql-batch-update",
		Title:       "批量更新",
		Description: "用 JOIN / FROM / CASE 一次更新多行，避免循环逐条写",
		Kind:        "sql",
		Mode:        "optimize",
		Triggers:    []string{"批量更新", "update 多行", "逐条更新", "批量写入"},
		instructions: `你在改写批量更新
1. 禁止应用层循环发 N 条 UPDATE；改为一条语句或分批（每批 500~2000 行）
2. Postgres 用 UPDATE ... SET ... FROM (VALUES ...) AS v(id, val) WHERE t.id = v.id
3. MySQL 用 UPDATE t JOIN (SELECT ...) v ON t.id = v.id SET ...
4. 同列多值用 CASE WHEN，但值很多时 JOIN 派生表更清晰
5. 更新前先 SELECT 预览影响行数；必要时在事务里执行并确认
6. 大表分批按主键区间推进，避免长事务与锁等待
7. 说明是否触发触发器、是否影响 updated_at 自动更新`,
	},
	{
		Name:        "sql-safe-write",
		Title:       "安全写操作",
		Description: "UPDATE / DELETE / DDL 前先预览、限范围、留退路",
		Kind:        "sql",
		Mode:        "generate",
		Triggers:    []string{"删除数据", "清空", "update 全部", "危险操作", "回滚"},
		instructions: `你在生成写操作 SQL
1. 先给只读预览：把 UPDATE/DELETE 的条件改成 SELECT COUNT(*) 与样本行
2. 明确影响范围：预计影响多少行，超过阈值提醒分批
3. DELETE / UPDATE 必须带 WHERE；确实要全表时用 TRUNCATE 并说明不可回滚
4. 建议在事务中执行，并给出回滚语句或备份表方案
5. DDL 在 MySQL 可能锁表，Postgres 大表加列注意默认值与重写
6. 输出时把风险写在说明第一句，不要藏在最后
7. 不生成 DROP DATABASE / DROP SCHEMA 这类不可逆语句，除非用户明确要求并二次确认`,
	},
	{
		Name:        "sql-quality",
		Title:       "数据质量体检",
		Description: "空值率、重复率、枚举越界、时间倒挂等一次性体检 SQL",
		Kind:        "sql",
		Mode:        "generate",
		Triggers:    []string{"数据质量", "空值率", "重复率", "脏数据", "体检"},
		instructions: `你在做数据质量体检
1. 输出一组可独立执行的检查 SQL：总行数、主键重复、关键列空值率、枚举值分布
2. 数值列看越界与异常分位（负数、超大值）；时间列看 created_at > updated_at 倒挂
3. 字符串列看首尾空格、大小写不一致、长度超限
4. 关联完整性：子表孤儿行（LEFT JOIN 后父表主键为 NULL）
5. 每条检查给出一行结论列，方便直接汇总成报表
6. 只读查询，不改数据；发现问题再单独给修复 SQL`,
	},
	{
		Name:        "sql-reconcile",
		Title:       "对账差异",
		Description: "两表 / 两库按业务键对账，找出缺失、金额不一致与重复",
		Kind:        "sql",
		Mode:        "generate",
		Triggers:    []string{"对账", "差异", "两边数据", "金额不一致"},
		instructions: `你在写对账 SQL
1. 先确认业务键与比较口径（金额单位、时间范围、状态过滤）
2. 用 FULL OUTER JOIN（Postgres）或 LEFT JOIN + UNION ALL（MySQL）找单边缺失
3. 金额比较用整数最小单位或 CAST 后比较，避免浮点误差
4. 分组汇总后再比：SUM(amount) GROUP BY biz_key，避免逐行笛卡尔
5. 输出差异分类：仅左有 / 仅右有 / 金额不同 / 数量不同
6. 大表先按时间分区裁剪，再对账
7. 结论给差异条数与金额合计，便于业务直接核对`,
	},
	{
		Name:        "sql-dialect",
		Title:       "方言转换",
		Description: "MySQL 与 PostgreSQL 之间的分页、函数、类型与标识符转换",
		Kind:        "sql",
		Mode:        "optimize",
		Triggers:    []string{"方言", "mysql 转 postgres", "postgres 转 mysql", "语法不兼容"},
		instructions: `你在做 SQL 方言转换
1. 标识符：MySQL 反引号，Postgres 双引号且默认小写；转换时保留大小写语义
2. 分页：LIMIT/OFFSET 两边一致；SQL Server 需 ROW_NUMBER 或 OFFSET FETCH
3. 字符串拼接：MySQL CONCAT，Postgres ||，注意 NULL 传播
4. 日期函数：NOW() / CURRENT_TIMESTAMP 通用；date_trunc vs DATE_FORMAT 需改写
5. 类型：MySQL DATETIME ↔ Postgres timestamp；TINYINT(1) ↔ boolean；AUTO_INCREMENT ↔ GENERATED/SERIAL
6. upsert：MySQL ON DUPLICATE KEY UPDATE，Postgres ON CONFLICT ... DO UPDATE
7. 转换后逐条标注改动点，提示需要在目标库实测`,
	},
	{
		Name:        "sql-text-search",
		Title:       "文本搜索",
		Description: "LIKE 模糊查询的索引替代方案与全文检索选型",
		Kind:        "sql",
		Mode:        "optimize",
		Triggers:    []string{"模糊查询", "like", "全文检索", "搜索慢"},
		instructions: `你在优化文本搜索
1. 前导通配 LIKE '%x' 无法走 B-Tree 索引；后缀匹配 'x%' 可以
2. 等值 / 前缀搜索优先普通索引，必要时用表达式索引 LOWER(col)
3. 中文分词检索用 Postgres 的 pg_trgm / zhparser，MySQL 用 ngram 全文索引
4. 全文索引查询改写：Postgres to_tsvector @@ plainto_tsquery；MySQL MATCH ... AGAINST
5. 搜索条件不要对列套函数；大小写不敏感用 citext 或表达式索引
6. 结果排序用相关性（ts_rank / MATCH 分数），不要只按 id
7. 给出索引 DDL 与查询改写，说明需要回填历史数据时如何建索引`,
	},
	{
		Name:        "sql-recursive",
		Title:       "递归层级",
		Description: "组织树、分类树、依赖链的递归 CTE 写法与防环",
		Kind:        "sql",
		Mode:        "generate",
		Triggers:    []string{"递归", "层级", "树形", "父子", "依赖链"},
		instructions: `你在写递归 CTE
1. Postgres / MySQL 8 都用 WITH RECURSIVE；MySQL 5.7 不支持，需要应用层或临时表
2. 结构：锚点查询（根节点）UNION ALL 递归部分 JOIN 上一层
3. 防环：累计路径数组（Postgres path || id）或深度上限 depth < 10
4. 输出层级字段 level，便于排序展示
5. 注意 JOIN 方向与索引：parent_id 要有索引
6. 结果可能重复，按业务需要 DISTINCT 或按路径去重
7. 说明数据量上限，超深树建议物化路径或闭包表`,
	},
	{
		Name:        "sql-percentile",
		Title:       "分位数与长尾",
		Description: "p50/p95/p99 计算与长尾来源拆解",
		Kind:        "sql",
		Mode:        "generate",
		Triggers:    []string{"分位数", "百分位", "中位数", "percentile"},
		instructions: `你在计算分位数
1. Postgres 用 percentile_cont(0.95) WITHIN GROUP (ORDER BY latency)；离散值用 percentile_disc
2. MySQL 8 用窗口函数 + 行号近似，或 PERCENT_RANK() 取阈值
3. 同时给样本数与平均值，避免小样本分位数失真
4. 长尾拆解：按接口 / 状态码 / 时间段分组再算 p99，定位集中来源
5. 排除异常样本要有明确规则（超时、负值），不要偷偷过滤
6. 输出 p50 / p95 / p99 / max 与样本数，便于直接对比基线`,
	},
	{
		Name:        "sql-lock",
		Title:       "锁等待排查",
		Description: "查看阻塞会话、锁类型与等待链，给出解除建议",
		Kind:        "sql",
		Mode:        "generate",
		Triggers:    []string{"锁等待", "阻塞", "deadlock", "死锁", "锁表"},
		instructions: `你在排查锁等待
1. Postgres：pg_stat_activity + pg_locks 找 waiting 与 blocking pid，pg_blocking_pids(pid) 直接给阻塞者
2. MySQL：information_schema.innodb_trx、data_locks、data_lock_waits 拼等待链
3. 先看阻塞事务在做什么 SQL、持锁多久、是否 idle in transaction
4. 死锁看数据库日志里的两个事务与加锁顺序，通常是更新顺序不一致
5. 处理建议：终止长事务 / 统一加锁顺序 / 缩短事务 / 降隔离级别评估
6. 只生成只读诊断 SQL；KILL 语句单独列出并标注高风险`,
	},
	{
		Name:        "sql-bloat",
		Title:       "表膨胀与统计",
		Description: "表/索引膨胀、统计信息陈旧与 vacuum 状态检查",
		Kind:        "sql",
		Mode:        "generate",
		Triggers:    []string{"表膨胀", "vacuum", "统计信息", "analyze", "bloat"},
		instructions: `你在检查表健康度
1. Postgres：pg_stat_user_tables 看 n_dead_tup、last_vacuum、last_autovacuum、last_analyze
2. 膨胀估算可用 pgstattuple 扩展，或对比表大小与有效行数
3. 统计信息陈旧会让执行计划误判，先 ANALYZE 再看计划
4. 索引膨胀单独看 pg_stat_user_indexes 与索引大小
5. MySQL 看 information_schema.tables 的 data_free 与统计更新时间
6. 输出诊断 SQL + 建议动作（ANALYZE / VACUUM / 重建索引），说明执行窗口
7. 不改数据，只给检查与建议`,
	},
	{
		Name:        "sql-migration",
		Title:       "迁移脚本",
		Description: "建表 / 加列 / 改类型 / 回滚脚本，兼顾锁表与兼容",
		Kind:        "sql",
		Mode:        "generate",
		Triggers:    []string{"迁移脚本", "建表", "alter table", "加字段", "回滚脚本"},
		instructions: `你在写数据库迁移
1. 同时给出 up 与 down（回滚）脚本，down 要真的能回滚
2. 加列：Postgres 带常量默认值在 11+ 不重写表；MySQL 8 注意 INSTANT/INPLACE 支持范围
3. 改类型 / 加约束前先查不满足的数据量，必要时分步：加列 → 回填 → 切换 → 删旧列
4. 大表建索引用 CONCURRENTLY（Postgres）或 ONLINE（MySQL），并说明失败残留处理
5. 外键与唯一约束先在影子表/低峰验证，避免长时间锁表
6. 每一步之间给出验证 SQL（行数、约束校验）
7. 标注执行顺序与预计锁级别，提醒备份`,
	},
}
