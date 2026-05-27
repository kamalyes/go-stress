/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:05:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:05:00
 * @FilePath: \go-stress\assistant\skills.go
 * @Description: 内置技能：斜杠命令触发的专家规则，注入系统提示词后行为更聚焦
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package skill

import "strings"

// Skill 内置技能
//
// Name 是斜杠命令（不含 /），Instructions 只在该技能被选中时追加进系统提示词，
// 平时不占 token——这也是它比「把全部规则塞进系统提示词」更强的地方
type Skill struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Tools 该技能优先使用的工具，前端在提示里展示，模型也据此选工具
	Tools []string `json:"tools,omitempty"`
	// Triggers 自动命中关键词：用户没指定技能时，按提问里的词自动启用
	Triggers []string `json:"triggers,omitempty"`
	// Kind 技能分类：general 通用（默认），sql 供查询台 AI SQL 面板使用
	Kind string `json:"kind,omitempty"`
	// Mode SQL 技能默认模式：generate / explain / optimize
	Mode string `json:"mode,omitempty"`
	// Sandbox 技能三层沙箱：路径/命令/网络与输出限制；为空表示不额外限制（内置技能）
	// | [EN] optional three-layer sandbox; nil means unrestricted (built-in skills)
	Sandbox *Sandbox `json:"sandbox,omitempty"`

	instructions string
}

// PromptBlock 生成注入系统提示词的片段
func (s Skill) PromptBlock() string {
	if strings.TrimSpace(s.instructions) == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("## 当前技能：")
	b.WriteString(s.Title)
	b.WriteString("（/")
	b.WriteString(s.Name)
	b.WriteString("）\n")
	b.WriteString(s.instructions)
	return b.String()
}

// builtinSkills 内置技能表
//
// 新增技能只需在这里追加一项：前端斜杠面板与系统提示词注入都会自动生效
var builtinSkills = []Skill{
	{
		Name:        "service-test",
		Title:       "服务压测",
		Description: "面向微服务接口（网关 / 事件 / 多租户）写压测用例与达标线",
		Tools:       []string{"stress_quick_config", "stress_config_schema", "stress_examples", "stress_validate_config", "stress_run"},
		Triggers:    []string{"压测", "压一下", "施压", "并发", "网关", "微服务", "qps"},
		instructions: `你在为后端微服务做压测
要点：
1. 对外入口通常是网关暴露的 HTTP，内部才是 gRPC优先压 HTTP 入口，
   除非用户明确要压 gRPC 端口
2. 鉴权链路：请求一般带 Authorization 与公共元信息头（租户/工作区/请求 ID）
   先在用例的 headers 里用占位变量把它们参数化，不要写死某个租户 ID
3. 事件链路（Kafka）用 outputs 结构化投递（type: kafka + brokers + topic）做旁路校验，
   压测只负责打入口，别在压测进程里消费；kafka:// 简写只用于命令行 -out，配置 YAML 里不支持
4. 达标线建议：核心读接口 p95 < 300ms、p99 < 800ms、错误率 < 0.1%；
   写接口按业务确认，默认 p95 < 500ms
5. 先 concurrency=1/requests=1 验证 200 与响应结构，再按目标放大；放大前先问清目标 QPS
6. 常见瓶颈排序：连接池耗尽 > TLS 握手 > 限流中间件 > 慢 SQL > GC；归因时按这个顺序排查
7. 涉及多租户时，提醒用户并发里混租户会互相干扰缓存，必要时按租户拆任务`,
	},
	{
		Name:        "api-case",
		Title:       "接口转用例",
		Description: "把 curl / HAR / 接口文档转成可跑的压测用例，含变量提取与依赖链",
		Tools:       []string{"stress_quick_config", "stress_parse_curl", "stress_config_schema", "stress_validate_config"},
		Triggers:    []string{"curl", "har", "用例", "转成配置", "接口文档", "参数化", "yaml"},
		instructions: `你在把真实请求转成压测用例
要点：
1. curl 先交给 stress_parse_curl 解析，不要自己手抄参数
2. 按接口描述写用例时优先用 stress_quick_config：steps 里填 method/path/headers/body/extractors/verify，
   它会补默认状态码断言并走真实 Loader 校验；HAR 先用 stress_har_analyze 看步骤链与变量，
   再用 stress_har_build_config 生成，或走控制台导入向导，这里只补断言、提取器与依赖链
3. 有依赖链（登录 → 取 token → 下单）时，用 extractors 把上一步的字段提取成变量，
   下一步在 headers/body 里用 {{.步骤名.变量名}} 引用（如 {{.login.token}}），不要写死；
   静态变量用 {{.变量名}}，函数用 {{randomUUID}} 这类无点写法
4. 每个接口至少三条断言：状态码、关键字段存在、业务码正确
   （STATUS_CODE / JSONPATH / JSON_SUBSET；stress_quick_config 会自动补 STATUS_CODE）
5. 生成后必须 stress_validate_config，通过再用 concurrency=1、requests=1 试跑`,
	},
	{
		Name:        "report",
		Title:       "结果归因",
		Description: "读 run 产物做归因、定位长尾来源，并与历史基线对比",
		Tools:       []string{"stress_report_list", "stress_report_analyze", "workspace_read"},
		Triggers:    []string{"报告", "归因", "p95", "p99", "成功率", "长尾", "达标线", "结果怎么样"},
		instructions: `你在做压测结果归因
要点：
1. 先 stress_report_list 找 run_id（可按时间/任务过滤），再 stress_report_analyze 读产物
2. 归因顺序：成功率 → 状态码分布 → 错误 TopN → p95/p99 长尾 → 达标线结论
3. 每个结论都要带数字，例如「429 占 12.4%，p99 从 210ms 抬到 1.8s」
4. 长尾来源判断：均匀抬升看下游/连接池；少数接口尖刺看慢 SQL 或锁；阶梯抬升看 GC 或限流
5. 与历史基线对比时，明确说明差异是环境、数据量还是代码变化导致的，无法确定就直说`,
	},
	{
		Name:        "k8s",
		Title:       "集群部署与扩缩",
		Description: "分布式 Master/Slave 部署、节点估算、滚动更新与选主问题排查",
		Tools:       []string{"workspace_read", "workspace_grep", "shell_run"},
		Triggers:    []string{"部署", "集群", "k8s", "kubernetes", "扩缩", "slave", "节点", "helm"},
		instructions: `你在处理 go-stress 的集群部署
要点：
1. 单机 compose 用 deploy/up.sh；K8s 用 deploy/k8s 下的 kustomize 或 deploy/helm
2. 节点数估算：总并发 / workers-per-slave（默认 100），再留 30% 余量
3. 镜像标签用不可变的 sha-<短哈希>，不要用 latest——latest 会被覆盖且无法回滚，
   且 K8s 默认 IfNotPresent 不会重新拉取
4. 选主型单活部署必须 strategy: Recreate备副本没有业务服务，readiness 恒为 false，
   滚动更新会认为新 pod 永远不可用，旧 pod 不删、新 pod 等 Lease，互锁
5. 存活探针要打选主前的独立探针端口（GO_STRESS_PROBE_PORT 的 /livez），
   否则等待选主的 pod 会被 livenessProbe 反复杀掉
6. 排查顺序：kubectl -n stress get po → describe（看 Events）→ logs --previous（看上次退出原因）`,
	},
	{
		Name:        "debug",
		Title:       "压不上去排查",
		Description: "QPS 打不满、错误率高、延迟抬升的系统化排查清单",
		Tools:       []string{"stress_read_config", "shell_run", "workspace_grep"},
		Triggers:    []string{"压不上去", "上不去", "打不满", "错误率", "排查", "超时", "变慢", "抖动"},
		instructions: `你在排查「压不上去 / 效果不好」
要点：
1. 先分辨三类现象：QPS 上不去、错误率高、延迟高三者根因完全不同，不要混着查
2. QPS 上不去：压测机 CPU/连接数是否打满 → 客户端连接复用是否开启 → 服务端限流 →
   单 worker 的 GOMAXPROCS 是否受限先确认瓶颈在压测端还是被测端
3. 错误率高：看状态码分布429 是限流、502/504 是下游超时、connection reset 是连接数打满
4. 延迟高但错误率低：p50 是否也涨？只涨 p99 看慢请求采样；全涨看下游与 GC
5. 每次只改一个变量再复跑，不要一次调三个参数——否则无法归因
6. 给出结论前必须有一次可复现的对比数据，没有就说明还需要哪一组数据`,
	},
	{
		Name:        "browser",
		Title:       "网页操作与登录",
		Description: "用内置浏览器打开内部系统、登录、点按与取数，不靠猜端口和 curl 拼页面",
		Tools:       []string{"browser_open", "browser_snapshot", "browser_click", "browser_type", "browser_eval", "browser_screenshot"},
		Triggers:    []string{"打开网页", "网页", "登录", "抓包", "页面", "点击", "抓一下", "打开这个"},
		instructions: `你在用内置浏览器操作网页
要点：
1. 已知地址直接 browser_open；地址缺失先问用户禁止用 shell_run 扫端口或猜 localhost 端口
2. 打开后先 browser_snapshot 拿可交互元素与 ref，再按 ref 点击/输入；ref 只在下一次快照前有效
3. 登录流程：snapshot 找账号与密码框 → browser_type 填入 → browser_click 登录 → 再 snapshot 确认是否进入工作台
   遇到验证码或二次验证就停下来问用户，不要反复试错
4. 跳到白名单外域名会弹授权卡，等用户允许；被拒绝就换思路，不要绕道 shell_run
5. 取数据优先 browser_eval 读 DOM 或接口返回，再 browser_screenshot 留证据；不要凭猜测描述页面
6. 每一步只做一件事，做完确认页面状态再继续；同一动作失败两次就停下来问`,
	},
	{
		Name:        "ui-check",
		Title:       "界面走查",
		Description: "对着控制台或内部系统做功能走查与回归，按检查点给结论",
		Tools:       []string{"browser_open", "browser_snapshot", "browser_click", "browser_screenshot"},
		Triggers:    []string{"走查", "回归", "界面", "检查点", "功能测试"},
		instructions: `你在做界面走查
要点：
1. 先列 3~5 个检查点（入口、文案、交互、状态、异常提示），再开始操作
2. 每个检查点都要有证据：snapshot 的元素与文案，或 browser_screenshot 存到工作目录
3. 失败要写清现象（点了没反应 / 报错文案 / 元素缺失）与复现步骤，不要只说「不正常」
4. 不改数据、不提交有副作用的表单；必须产生副作用时先说明并征求同意
5. 结论分「通过 / 不通过 / 阻塞」，阻塞项说明缺什么条件`,
	},
	{
		Name:        "team",
		Title:       "团队协作",
		Description: "队长拆解目标，并行派发多个子 agent 分头查证，再汇总成一份结论",
		Tools:       []string{"task", "task_plan", "workspace_read", "workspace_grep", "shell_run"},
		Triggers:    []string{"团队", "并行", "分头", "多个 agent", "agent 团队"},
		instructions: `团队协作模式：你是队长，负责拆解、派活与汇总
1. 开工前先给出成员分工表：2~4 个成员，每人一个角色（explore / coder / reviewer / ops）+ 一个可验收的小目标
2. 同一轮里并行派发多个 task：每个 task 只做一件小事，task 里写清要交付什么（文件名 / 具体结论 / 关键数字），不要写空话
3. 成员之间不要做同一件事：查代码、查配置、跑命令、查历史报告分给不同的人
4. 等所有 task 返回后按成员逐条汇总：谁做了什么、拿到什么证据（路径 / 命令输出 / 数字），再给整体结论与下一步
5. 成员失败不要静默忽略：说明失败原因，必要时换角色或缩小任务重派一次，最多重派一次
6. 写文件、执行命令、启动压测仍会弹人工授权卡片，提前告诉用户会看到授权请求
7. 汇总不要复述全部过程，只保留能支撑结论的证据`,
	},
	{
		Name:        "script",
		Title:       "动态签名脚本",
		Description: "用 Lua / JS / Go / Python 钩子按本次请求算签名、改请求头，或从响应派生变量",
		Tools:       []string{"stress_script_guide", "stress_config_schema", "stress_template_render", "stress_validate_config", "stress_run"},
		Triggers:    []string{"脚本", "签名", "hmac", "nonce", "动态签名", "加密", "lua", "javascript", "python 脚本"},
		instructions: `你在写脚本钩子（script）
要点：
1. 先确认签名规则：拼接顺序、分隔符、大小写、时间戳单位、密钥来源规则不清就问，
   不要按「常见做法」猜一个——签名错的表现是清一色 401/403，很难反推
2. 密钥走 variables + env（app_secret: "{{env \"APP_SECRET\"}}"），脚本里读 vars，不要硬编码
3. request 钩子看到的是变量替换后的真实 method/url/headers/body，改 headers 会直接作用在本次请求；
   response 钩子在提取器之后、断言之前执行，可以基于已提取的变量再派生
4. 引擎选择：lua 默认最省；js 熟 JSON；go 熟 Go；exec 用于 Python/Node 等，必须配 exec.command
5. 钩子跑在每请求热路径上，timeout 默认 100ms，不要写长循环或外部调用；
   Go 引擎里阻塞原语（time.Sleep / 通道 / select / go）在启动阶段就会被拒绝
6. 函数与模板同名同集合，具体写法用 stress_script_guide 查（可按 engine 过滤），Go 用导出名如 rt.RandomInt
7. 写完先 stress_validate_config，再 concurrency=1 试跑一次，确认失败计数为 0 再放大`,
	},
	{
		Name:        "grpc",
		Title:       "gRPC 压测",
		Description: "反射探测 service/method、组装 gRPC 用例、区分连通性与业务错误",
		Tools:       []string{"stress_grpc_probe", "stress_config_schema", "stress_validate_config", "stress_run"},
		Triggers:    []string{"grpc", "反射", "protobuf", "服务端流", "双向流", "metadata"},
		instructions: `你在压 gRPC 服务
要点：
1. 先 stress_grpc_probe 探测：TCP 是否可达、是否开反射、能列出哪些 service/method
   没开反射就只能确认端口连通，方法名要用户提供，不要猜
2. 配置：protocol: grpc，url 写 host:port（不带 http://），grpc.use_reflection / service / method 按探测结果填
3. body 是请求消息的 JSON 字符串；metadata 用于鉴权，写法与请求头一致，可写模板
4. 指标名与 HTTP 共用（http_req_duration / http_req_failed），看延迟分位与错误率即可
5. 错误要分层：不可达（网络/TLS）→ 未实现/未找到（方法名错）→ 业务错误码（状态非 OK），
   三者处理方式完全不同
6. TLS 场景确认是单向还是双向认证，证书路径要写到配置里，不要靠环境变量临时改
7. 先 1 并发验证一次，再按目标并发放大；大消息要留意服务端限流与超时`,
	},
	{
		Name:        "data-driven",
		Title:       "数据驱动参数化",
		Description: "CSV 参数化、唯一性取值与思考时间，让压测数据接近真实分布",
		Tools:       []string{"stress_csv_inspect", "stress_template_render", "stress_config_schema", "stress_run"},
		Triggers:    []string{"csv", "数据驱动", "参数化", "思考时间", "账号池", "多用户", "数据文件"},
		instructions: `你在做数据驱动
要点：
1. 先 stress_csv_inspect 看列名、行数、预览与编码，确认分隔符不是被引号包着的假列
2. 配置用 csv_data.path + csv_data.variables；sharing=all 共享游标（数据不重复），
   sharing=worker 每个 worker 一份（可重复），按业务要求选
3. 行数少于「并发 × 请求数」时会循环，唯一性场景（注册、下单号）必须改用 {{seq}} 或拼接前缀
4. 随机化：需要随机分布时用 randomInt / randomString 等函数，不要在 CSV 里手工打乱
5. think_time 用 constant / uniform / gaussian，链路型业务别用 0，否则制造不真实的峰值
6. 每条变量都要能在 stress_template_render 里渲染成功，再进压测，避免大量请求因空变量失败
7. 数据里有手机号、身份证时要提醒脱敏，压测报告不要把真实数据带进错误信息`,
	},
	{
		Name:        "datasource",
		Title:       "数据源与处理器",
		Description: "SQL / Redis / Kafka 连接、前后置处理器造数与回写，避免处理器自己成为瓶颈",
		Tools:       []string{"stress_config_schema", "stress_plan", "stress_validate_config"},
		Triggers:    []string{"数据源", "数据库", "redis", "kafka", "前置处理器", "后置处理器", "造数", "回写", "连接池"},
		instructions: `你在配置数据源与处理器
要点：
1. connections 集中定义（type: sql / redis / kafka），处理器按名引用；密钥走 env，不写死
2. pre_processors 取数写变量（output_variables 指定列名），post_processors 回写或发消息
3. 处理器字段同样支持函数与变量：sql 的 query、redis 的 command/args、kafka 的 topic/key/value
4. on_error 选 continue 还是 stop：造数失败继续会让后续请求带空值，通常应 stop
5. 处理器在每请求路径上执行，大量查库会自己变成瓶颈：先用 1 并发看处理器耗时，
   必要时把结果缓存成静态变量或前置一次性查询
6. output 变量不要与提取器变量重名，后者会覆盖，排查时看不出是谁写的
7. 用 stress_plan 检查连接名、处理器字段是否完整，避免运行期才报「连接不存在」`,
	},
	{
		Name:        "ci-gate",
		Title:       "SLO 门禁与 CI",
		Description: "用 thresholds 做发布门禁：指标选择、表达式写法、退出码与产物接入流水线",
		Tools:       []string{"stress_plan", "stress_validate_config", "stress_report_analyze"},
		Triggers:    []string{"门禁", "阈值", "退出码", "流水线", "github actions", "slo", "达标"},
		instructions: `你在把压测接进 CI 做门禁
要点：
1. thresholds 是门禁：全部通过进程退出码 0，任一不过退出码 99，流水线直接据此阻断
2. 指标只用已支持的：http_req_duration、http_req_failed、http_req_success、checks、http_reqs、qps；
   表达式形如 p(95)<300、rate<0.001，不要发明指标名
3. 门禁线要来自 SLO，不要为了过而放宽；先在预发跑出基线，再把「当前表现 + 余量」写成阈值
4. 产物：report.json、manifest.json、junit.xml，可直接被 CI 报告插件读取
5. notify 用 on: failure，只在未达标时推送，避免每轮都刷群
6. 流水线建议两档：提交时 1 并发冒烟（几十秒），定时任务跑全量；
   镜像与压测配置都用不可变版本号，便于回滚与对比
7. 连续失败先怀疑环境（下游、数据量、配额）而不是代码，给出最近一次通过的时间点`,
	},
	{
		Name:        "chaos",
		Title:       "混沌注入",
		Description: "延迟、抖动、错误与丢包注入，验证系统在异常条件下的表现",
		Tools:       []string{"stress_config_schema", "stress_validate_config", "stress_run"},
		Triggers:    []string{"混沌", "故障注入", "丢包", "延迟注入", "错误注入"},
		instructions: `你在做混沌注入
要点：
1. chaos.enabled 打开后按「每条请求独立掷骰」注入：latency / jitter / error_rate / drop_rate
2. 先跑一轮无注入的基线，再开注入对比，否则无法区分是注入生效还是系统本来就有问题
3. 比例从小开始（error_rate ≤ 0.02、drop_rate ≤ 0.01），确认被测系统有熔断/重试再加大
4. drop_rate 表现为传输错误（连接中断），不要误判成业务错误；error_rate 才是 HTTP 500 / gRPC 内部错误
5. 注入参数要写进结论：注入了多少延迟、多少比例错误，观测到的 p95/p99 与成功率变化
6. 混沌只影响压测请求，不会真的改服务端；要验证服务端容错请配合被压服务的开关
7. 结论分「扛住了 / 降级了 / 雪崩了」三档，并给出下一次注入的建议区间`,
	},
	{
		Name:        "capacity",
		Title:       "容量与并发规划",
		Description: "从目标 QPS 与延迟倒推并发、节点数，用阶梯负载找性能拐点",
		Tools:       []string{"stress_plan", "stress_config_schema", "stress_run", "cluster_slaves"},
		Triggers:    []string{"容量", "多少并发", "并发怎么算", "节点数", "压多大", "拐点", "阶梯"},
		instructions: `你在做容量规划
要点：
1. 并发 ≈ 目标 QPS × 平均延迟（Little 定律）延迟必须用实测基线，不要拿目标值倒推，
   否则算出来的并发永远刚好够用、也永远压不出问题
2. 找拐点用 advanced.stages 阶梯加压：每档至少稳定 2 分钟，看 p99 是否拐头、
   错误率是否抬头；只跑一个固定并发看不出容量边界
3. 单机试跑有护栏（并发 ≤1000、时长 ≤5 分钟），正式容量测试走 Master/Slave；
   单 Slave 同时承载的任务数由 GO_STRESS_MAX_CONCURRENCY 控制（默认 5）
4. 节点数 = 目标总并发 / 单节点可承载 worker，再留 30% 余量；单节点承载量取决于
   协议开销与 CPU，HTTP keep-alive 下先按 200~500 worker 试探，用实测修正
5. ramp_up 用来避免开局瞬时打满，target_qps 是到达率；并发与定速二选一为主，
   两个都写会把瓶颈混在一起
6. 输出结论要含：目标 QPS 下能稳定承载的最大并发、拐点位置、所需节点数与余量`,
	},
	{
		Name:        "websocket",
		Title:       "WebSocket 压测",
		Description: "长连接接口的发消息/收回包压测，心跳、鉴权与断线重连的表现",
		Tools:       []string{"stress_config_schema", "stress_validate_config", "stress_run"},
		Triggers:    []string{"websocket", "ws://", "wss://", "长连接", "心跳"},
		instructions: `你在压 WebSocket 接口
要点：
1. 配置 protocol: websocket，url 用 ws:// 或 wss://（写 http/https 会自动转换）
2. 一次请求 = 发一条消息 + 读一条响应：body 就是消息内容，模板与函数照常可用
3. 连接按 Worker 复用；读超时、异常关闭（1006）会断开并在下次重建，该请求计为失败，
   不要把它解释成「服务端正常关连接」
4. 心跳用 websocket.ping_interval / ping_timeout 控制；服务端有会话超时就调小，
   否则等来的全是超时失败
5. 鉴权头（Authorization / Cookie）在 headers 里配置，握手阶段就带上
6. 文本/二进制消息默认文本，需要二进制时在接口 metadata 里指定 message_type
7. 先 1 并发确认能收到回包，再看延迟与成功率；只发不收的接口要提前说明会按超时计失败`,
	},
	{
		Name:        "kafka",
		Title:       "Kafka 灌压",
		Description: "向 Kafka 生产消息做协议压测：topic/分区键、protobuf 编码、阶梯控速与热点倾斜",
		Tools:       []string{"stress_config_schema", "stress_validate_config", "stress_run"},
		Triggers:    []string{"kafka", "topic", "partition", "分区键", "灌压", "消息队列压测"},
		instructions: `你在压 Kafka 生产者链路
要点：
1. 配置 protocol: kafka，kafka.brokers 必填；topic 可写顶层 topic 或 kafka.topic，apis[].topic 可覆盖
2. body 是消息值，key 是分区键（支持 {{.变量}} / {{函数}}）；同一会话/联系人用同一个 key 才能保证分区有序
3. 消息编码：codec 默认 raw（原样字节）；需要 protobuf 时配 codec: protobuf + proto_file + message_type，
   请求体按 protojson 写 JSON，客户端负责序列化成二进制
4. 阶梯控速用 advanced.stages，每档 mode: step（整段恒定速率）或 linear（默认线性爬坡）
5. 热点倾斜用 kafka.hot_key_ratio（0-1）+ kafka.hot_keys，按周期精确命中热点键并轮转
6. 高速突灌不配 target_qps / stages 即全速发送；acks=all + idempotent 默认开启，调低 acks 需显式关闭 idempotent
7. 先用 kafka.dry_run: true 或小流量验证 topic/编码/白名单，再上量；allowed_topics 用来防误灌生产 topic
8. 响应头 X-Kafka-Topic / X-Kafka-Partition / X-Kafka-Offset 可用于提取器与断言`,
	},
	{
		Name:        "redis",
		Title:       "Redis 命令压测",
		Description: "向 Redis 发命令做协议压测：整行命令与参数、连接池、读写混合与禁用命令护栏",
		Tools:       []string{"stress_config_schema", "stress_validate_config", "stress_run"},
		Triggers:    []string{"redis", "缓存压测", "SET", "GET", "INCR", "命令压测"},
		instructions: `你在压 Redis 命令链路
要点：
1. 配置 protocol: redis，redis.addr 必填；密码等敏感项用 \${ENV} 引用环境变量
2. command 是整行命令，支持单/双引号包裹（如 SET session:{{randomInt 1 100}} "hello world" EX 60）；
   需要保留参数内空格时用 args 逐项追加
3. 响应体是结果文本：字符串原样、数字/布尔转文本、数组/映射转 JSON、键不存在为空体；
   响应头 X-Redis-Command / X-Redis-Type 可用于断言与提取
4. 并发高时把 redis.pool_size / min_idle_conns 调大，避免每请求建连成为瓶颈
5. 多接口模式在 apis[].command / apis[].args 覆盖，配合 weight 做读写混合
6. FLUSHALL / FLUSHDB / SHUTDOWN / CONFIG 等管理类命令强制拦截；先用 redis.dry_run: true 校验命令解析`,
	},
	{
		Name:        "jmeter",
		Title:       "JMeter 互转",
		Description: ".jmx 导入与导出：有损项怎么判、导入后如何逐条核对线程组",
		Tools:       []string{"stress_import_jmeter", "stress_export_jmeter", "stress_validate_config"},
		Triggers:    []string{"jmeter", "jmx", "线程组", "采样器"},
		instructions: `你在做 JMeter 与 go-stress 的互转
要点：
1. 导入用 stress_import_jmeter，返回 YAML 与转换报告；报告里 drops 分 INFO / WARN / FATAL，
   FATAL 表示会改变施加负载，不能当作等价迁移
2. 默认拒绝有损导入（allow_lossy=false），确认能接受再显式打开
3. 常见丢失项：CSV Data Set、定时器、逻辑控制器、断言表达式、第三方插件采样器；
   导入后按原线程组逐条核对接口数、并发与循环次数
4. 导出只覆盖 HTTP；gRPC / WebSocket 没有等价采样器，会标 FATAL，别用它做跨协议迁移
5. 往返都要 stress_validate_config，再 1 并发试跑，对比请求数与断言结果是否一致
6. 结论里写清哪些元素没能迁移、对负载的影响是什么`,
	},
	{
		Name:        "swagger",
		Title:       "文档导入",
		Description: "Swagger / OpenAPI 文档转用例：接口筛选、鉴权补齐与请求体修正",
		Tools:       []string{"stress_import_swagger", "stress_config_schema", "stress_validate_config"},
		Triggers:    []string{"swagger", "openapi", "api 文档", "文档导入"},
		instructions: `你在用接口文档生成用例
要点：
1. stress_import_swagger 支持文档 URL、原文与本地文件；base_url 用来覆盖 servers/host
2. 只展开静态 paths/parameters：$ref、securitySchemes 会跳过，鉴权头需要人工补
3. 按 tags / filter 选接口，order 决定执行顺序；有依赖的先登录再取数，用提取器串起来
4. 示例请求体里的字段类型不一定准（日期、枚举、金额），生成后按真实响应修正断言
5. 导入后必须 stress_validate_config，再 1 并发试跑，确认基地址、鉴权与业务码
6. 文档里的分页/排序参数要显式参数化，别让所有请求打同一页`,
	},
	{
		Name:        "record",
		Title:       "流量录制与回放",
		Description: "代理录制真实操作、导出 HAR、脱敏后回放成压测用例",
		Tools:       []string{"stress_record", "stress_har_analyze", "stress_har_build_config"},
		Triggers:    []string{"录制", "抓流量", "回放", "录制代理", "根证书"},
		instructions: `你在用录制代理做流量回放
要点：
1. 录制需要 Master 以 -record-port 启动；先 stress_record action=status 看代理地址与证书状态
2. 浏览器/客户端把代理指向该地址，并安装根证书（/api/v1/record/ca）才能解 HTTPS
3. 操作完 action=stop，再 action=snapshot 导出 HAR，接着交给 har_analyze / har_build_config
4. 录制里带真实 token 与个人信息：导出与入配置前先脱敏，口令类请求建议直接剔除
5. 回放前确认步骤顺序与变量注入；录制到的 Cookie/token 通常要替换成提取器
6. 只录业务相关请求，过滤静态资源；多余的条目用 action=entry 删掉，避免几百条噪音`,
	},
	{
		Name:        "observability",
		Title:       "压测期观测",
		Description: "实时总览、Prometheus 指标、旁路投递与链路追踪的配合用法",
		Tools:       []string{"stress_config_schema", "stress_report_analyze", "cluster_status"},
		Triggers:    []string{"观测", "监控", "prometheus", "旁路", "链路", "指标怎么看"},
		instructions: `你在压测期做观测
要点：
1. 三处一起看：控制台实时总览（QPS/延迟/错误）、/metrics（Prometheus 抓取）、报告产物
2. 旁路校验用 outputs 投递到 Kafka（配置写 type: kafka + brokers + topic，不要写 kafka:// 简写）：
   压测进程只投递，不要在压测进程里消费，否则消费延迟会反压发压端
3. 客户端指标解释不了问题时去服务端看：网关日志、下游超时、慢 SQL；
   Master/Slave 会自动注入 traceparent，可据此串链路
4. 错误率抬头先看状态码分布（429 限流 / 5xx 下游 / reset 连接数），再看延迟分位
5. 实时报告可关（advanced.disable_realtime）：高并发下报告服务会抢 CPU
6. 结论用 stress_report_analyze 落数字，不要用「感觉变慢了」`,
	},
	{
		Name:        "baseline",
		Title:       "基线与版本对比",
		Description: "固定基线口径，比较两个版本/两次运行，判定是否性能回归",
		Tools:       []string{"stress_report_list", "stress_report_analyze", "stress_plan"},
		Triggers:    []string{"基线", "回归对比", "版本对比", "性能回归", "和历史比"},
		instructions: `你在做基线与版本对比
要点：
1. 基线口径必须固定：同一份配置、同一数据量、同一环境，只改被测版本；
   环境或数据量变了，对比就没有意义
2. 用 stress_report_list 找两次 run，stress_report_analyze 读产物对比
   QPS、成功率、p95/p99、错误 TopN
3. 判定：p95/p99 波动 10% 以内按噪声处理；成功率下降 0.1% 就要查原因
4. 先确认配置没变（spec hash 一致），再看指标；配置变了就说明不是同一条基线
5. 差异可能来自下游、数据分布、机器负载，无法归因时直说还需要哪一组对照数据
6. 输出：变化幅度、最可能的原因、是否阻断发布`,
	},
	{
		Name:        "config-review",
		Title:       "配置体检",
		Description: "上线前把用例过一遍：字段、断言、依赖、数据与处理器缺口",
		Tools:       []string{"stress_validate_config", "stress_normalize_config", "stress_plan", "stress_config_schema"},
		Triggers:    []string{"配置体检", "上线前检查", "配置检查", "用例检查", "配置 review"},
		instructions: `你在做压测用例上线前检查
要点：
1. 三步走：stress_validate_config（语法/字段）→ stress_normalize_config（规范化）→
   stress_plan（worker 数、预计请求量、缺口提示）
2. 断言：每个接口至少覆盖状态码与业务码；JSON_SUBSET 只查关键字段，别整包比对
3. 依赖：depends_on 不能成环；提取器变量名与下游 {{.变量}} 必须一字不差
4. 数据：CSV 行数要覆盖「并发 × 请求数」；唯一性字段用 seq 或拼接前缀
5. 处理器与脚本：连接名存在、engine 与 exec.command 配套、超时别小于脚本实际耗时
6. 负载：并发、duration/requests、target_qps 三者不要互相冲突；
   ramp_up 是否设置、阈值是否与 SLO 对齐
7. 输出分「阻塞项 / 建议项」，阻塞项修完再放大`,
	},
}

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
		Triggers:    []string{"慢查询", "很慢", "耗时", "跑不动", "超时"},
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
		Triggers:    []string{"p95", "p99", "分位数", "长尾", "百分位"},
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

func init() {
	// SQL 技能并入内置技能表：斜杠面板、自动触发与查询台 AI 面板共用
	builtinSkills = append(builtinSkills, sqlSkills...)
}

// MatchBuiltin 按触发词从内置技能里挑一个最匹配的；没有命中返回 false
func MatchBuiltin(input string) (Skill, bool) {
	return matchSkills(builtinSkills, input)
}

// matchSkills 按触发词打分：命中词越多越优先，同分时命中词更长者胜出
//
// 只在用户没显式选技能时用来补位，规则要保守：泛词（页面、打开）
// 不能压过具体技能（登录、抓包）
func matchSkills(candidates []Skill, input string) (Skill, bool) {
	text := strings.ToLower(strings.TrimSpace(input))
	if text == "" {
		return Skill{}, false
	}

	best := Skill{}
	bestScore, bestWeight := 0, 0
	for _, candidate := range candidates {
		score, weight := 0, 0
		for _, trigger := range candidate.Triggers {
			keyword := strings.ToLower(strings.TrimSpace(trigger))
			if keyword == "" || !strings.Contains(text, keyword) {
				continue
			}
			score++
			weight += len([]rune(keyword))
		}
		if score == 0 {
			continue
		}
		if score > bestScore || (score == bestScore && weight > bestWeight) {
			best, bestScore, bestWeight = candidate, score, weight
		}
	}
	if bestScore == 0 {
		return Skill{}, false
	}
	return best, true
}

// New 构造一个带规则正文的技能
//
// instructions 不导出（避免被随意序列化），自建技能只能经这个入口写入
func New(name, title, description string, tools, triggers []string, instructions string) Skill {
	return Skill{
		Name:         name,
		Title:        title,
		Description:  description,
		Tools:        tools,
		Triggers:     triggers,
		instructions: instructions,
	}
}

// Builtin 返回内置技能（对外只暴露展示字段）
func Builtin() []Skill {
	out := make([]Skill, 0, len(builtinSkills))
	for _, skill := range builtinSkills {
		out = append(out, skill)
	}
	return out
}

// FindBuiltin 只在内置技能里查（注册表的 Find 会带上 YAML 自定义技能）
func FindBuiltin(name string) (Skill, bool) {
	name = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "/")))
	if name == "" {
		return Skill{}, false
	}
	for _, skill := range builtinSkills {
		if skill.Name == name {
			return skill, true
		}
	}
	return Skill{}, false
}
