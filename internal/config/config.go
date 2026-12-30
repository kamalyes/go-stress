/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-11-20 12:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2025-12-30 13:57:15
 * @FilePath: \go-stress\config\config.go
 * @Description: 配置管理模块
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */

package config

import (
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/model"
)

// Config 压测配置
type Config struct {
	// 基础配置
	Protocol    ProtocolType  `json:"protocol" yaml:"protocol"`       // 协议类型
	Concurrency uint64        `json:"concurrency" yaml:"concurrency"` // 并发数
	Requests    uint64        `json:"requests" yaml:"requests"`       // 每个并发的请求数
	Duration    time.Duration `json:"duration" yaml:"duration"`       // 压测持续时间(优先级高于requests)
	Timeout     time.Duration `json:"timeout" yaml:"timeout"`         // 单个请求超时

	// 请求配置（作为公共配置，可被APIs覆盖）
	Host    string            `json:"host,omitempty" yaml:"host,omitempty"` // 公共Host（如：https://api.example.com）
	URL     string            `json:"url,omitempty" yaml:"url,omitempty"`   // 完整URL（向后兼容，优先级低于Host+Path）
	Method  string            `json:"method,omitempty" yaml:"method,omitempty"`
	Headers map[string]string `json:"headers,omitempty" yaml:"headers,omitempty"`
	Body    string            `json:"body,omitempty" yaml:"body,omitempty"`
	Topic   string            `json:"topic,omitempty" yaml:"topic,omitempty"`     // Kafka / MQTT 目标 topic（单接口模式）
	Key     string            `json:"key,omitempty" yaml:"key,omitempty"`         // Kafka 分区键模板（单接口模式）
	Command string            `json:"command,omitempty" yaml:"command,omitempty"` // Redis 命令（单接口模式，如 "SET k v EX 60"）
	Args    []string          `json:"args,omitempty" yaml:"args,omitempty"`       // Redis 追加参数（单接口模式）

	// 多API配置（如果定义了APIs，则URL等字段作为公共配置）
	APIs []APIConfig `json:"apis,omitempty" yaml:"apis,omitempty"`
	// PrependAPIs 在继承合并后放到 APIs 最前面，和业务步骤共用同一条依赖链。
	// [EN] Prefix the effective API list after inheritance, preserving per-worker execution.
	PrependAPIs []APIConfig `json:"prepend_apis,omitempty" yaml:"prepend_apis,omitempty"`

	// 思考时间（全局默认，可被单个 API 覆盖）
	ThinkTime *ThinkTimeConfig `json:"think_time,omitempty" yaml:"think_time,omitempty"`

	// CSV 数据驱动参数源（每条请求序列取走一行，变量以 {{.列名}} 引用）
	CSVData *CSVDataConfig `json:"csv_data,omitempty" yaml:"csv_data,omitempty"`

	// 变量配置
	Variables map[string]any `json:"variables,omitempty" yaml:"variables,omitempty"` // 静态变量
	// Functions 自定义模板函数：函数名 → 参数与函数体，模板里可直接 {{函数名 参数...}} 调用
	Functions map[string]CustomFunctionConfig `json:"functions,omitempty" yaml:"functions,omitempty"`
	// 动态变量解析器（运行时注入，不序列化）
	VarResolver *VariableResolver `json:"-" yaml:"-"`

	// Environment 默认选用的环境名；命令行 -env 优先于此处
	Environment string `json:"environment,omitempty" yaml:"environment,omitempty"`
	// Environments 环境层：同一份用例在不同部署间只差 host / 公共头 / 变量 / 凭证
	//
	// 用例里不写死地址与凭证，换环境只换选中的名字，见 config.ApplyEnvironment
	Environments map[string]EnvironmentConfig `json:"environments,omitempty" yaml:"environments,omitempty"`

	// HTTP 特定配置
	HTTP *HTTPConfig `json:"http,omitempty" yaml:"http,omitempty"`

	// 出口治理：代理池轮询、跳板与出口回执
	//
	// [EN] Egress policy: proxy pool, jump host and egress receipts.
	Egress *model.EgressConfig `json:"egress,omitempty" yaml:"egress,omitempty"`

	// gRPC 特定配置
	GRPC *GRPCConfig `json:"grpc,omitempty" yaml:"grpc,omitempty"`

	// WebSocket 特定配置
	WebSocket *WebSocketConfig `json:"websocket,omitempty" yaml:"websocket,omitempty"`

	// Kafka 特定配置（生产者灌压）
	Kafka *KafkaConfig `json:"kafka,omitempty" yaml:"kafka,omitempty"`

	// Redis 特定配置（命令压测）
	Redis *RedisConfig `json:"redis,omitempty" yaml:"redis,omitempty"`

	// MQTT 特定配置（设备发布压测）
	MQTT *MQTTConfig `json:"mqtt,omitempty" yaml:"mqtt,omitempty"`

	// 原生 Socket 配置（TCP / TLS / UDP 载荷与分帧），目标地址写在 url
	Socket *SocketConfig `json:"socket,omitempty" yaml:"socket,omitempty"`

	// 高级配置
	Advanced *AdvancedConfig `json:"advanced,omitempty" yaml:"advanced,omitempty"`

	// Chaos 混沌注入：在客户端侧按概率制造延迟与失败，验证下游服务的容错与降级
	//
	// 与「熔断/重试」不同，这里不改请求本身，只在发压侧模拟故障；报告里的失败
	// 与延迟因此包含注入部分，用于观察 SLO 在故障注入下是否仍然达标
	Chaos *ChaosConfig `json:"chaos,omitempty" yaml:"chaos,omitempty"`

	// 验证配置
	Verify *VerifyConfig `json:"verify,omitempty" yaml:"verify,omitempty"`

	// Thresholds 达标线（SLO 门禁），键为指标名，值为表达式列表
	//
	// 例：http_req_duration: ["p(95)<300", "p(99)<800"]、http_req_failed: ["rate<0.001"]
	// 全部表达式通过才算通过；未通过时进程以 99 退出，供 CI 直接卡门禁
	// 指标口径见 statistics/thresholds.go
	Thresholds map[string][]string `json:"thresholds,omitempty" yaml:"thresholds,omitempty"`

	// ApdexT Apdex 满意阈值 T：≤T 为满意，(T, 4T] 为容忍，>4T 与失败为挫败；默认 500ms
	//
	// 报告给出 Apdex 分数，thresholds 里可写 apdex: ["score>0.9"]
	ApdexT time.Duration `json:"apdex_t,omitempty" yaml:"apdex_t,omitempty"`

	// AbortOnFail 阈值熔断：运行中每秒用累计口径评估 thresholds，任一未通过即中止压测
	//
	// 压线上或共享环境时的保险丝：错误率已经飙升还按计划压完，等于主动制造事故
	// 例：abort_on_fail: {enabled: true, delay: 15s, min_requests: 200}
	AbortOnFail *AbortOnFailConfig `json:"abort_on_fail,omitempty" yaml:"abort_on_fail,omitempty"`

	// Breakpoint 破坏点测试：配合 ramp_up / stages 持续加压，按秒级窗口判定服务撑不住时自动停止，
	// 报告给出撑不住时的并发与 QPS，以及此前最后一个健康负载
	//
	// 例：breakpoint: {enabled: true, p95: 800ms, error_rate: 0.05, sustain: 3s}
	Breakpoint *BreakpointConfig `json:"breakpoint,omitempty" yaml:"breakpoint,omitempty"`

	// Scenarios 多场景：一份配置里同时跑几种流量形态，各自独立控制并发、速率与起止时间
	//
	// 例：浏览接口固定 200 QPS 全程跑，下单接口第 30 秒起按阶段从 10 爬到 100 QPS；
	// 配置后顶层并发取各场景之和、时长取最晚结束的场景，速率与爬升只写在各场景里
	Scenarios []ScenarioConfig `json:"scenarios,omitempty" yaml:"scenarios,omitempty"`

	// Outputs 结果投递：把窗口与明细写到 Kafka，避免海量压测只留在本机
	//
	// 本地报告负责聚合结论，Kafka 负责可追溯的明细；两者互补，不互相替代
	Outputs []OutputConfig `json:"outputs,omitempty" yaml:"outputs,omitempty"`

	// Notify 压测结束通知：钉钉 / 企业微信机器人 webhook
	//
	// 与 Outputs 互补：Outputs 投递可追溯的数据流，Notify 只推一条结果摘要，
	// 用于 CI 或群里第一时间知道「这轮过没过」；on=failure 时只在未通过时发
	Notify *NotifyConfig `json:"notify,omitempty" yaml:"notify,omitempty"`

	// Monitor 被测服务监控：压测结束后按压测时段从 Prometheus 拉取指标，与吞吐、延迟对齐展示
	Monitor *MonitorConfig `json:"monitor,omitempty" yaml:"monitor,omitempty"`

	// Storage 存储模式：memory | sqlite | badger，留空取 memory
	//
	// 此前存储模式只能由 -storage 指定，配置文件里无从表达，于是「用一份 yaml
	// 固定一整套压测参数」做不到，示例配置里那个 storage 段一直是写了也不生效的
	// 命令行显式给出 -storage 时覆盖此项
	Storage StorageMode `json:"storage,omitempty" yaml:"storage,omitempty"`

	// 运行模式标识（用于报告展示）
	RunMode RunMode `json:"run_mode,omitempty" yaml:"run_mode,omitempty"`

	// Connections 数据源连接（SQL / Redis / Kafka），供前后置处理器按名引用
	Connections map[string]ConnConfig `json:"connections,omitempty" yaml:"connections,omitempty"`

	// PreProcessors 全局前置处理器：每条请求发出前执行（查库/查缓存/查消息）
	//
	// 与 JMeter 的「前置处理器」一致：结果写入变量表，供 URL/请求头/请求体里的
	// {{变量}} 直接引用，无需在脚本里手工赋值
	PreProcessors []ProcessorConfig `json:"pre_processors,omitempty" yaml:"pre_processors,omitempty"`

	// PostProcessors 全局后置处理器：每条请求（含提取器）结束后执行（写库/回写缓存/发消息）
	PostProcessors []ProcessorConfig `json:"post_processors,omitempty" yaml:"post_processors,omitempty"`

	// Script 全局脚本钩子：按请求内容动态计算（签名/加密/改写请求）
	//
	// 与处理器不同，脚本拿得到本次请求的完整内容，适合必须「算出来」而不是「查出来」的值
	Script *ScriptConfig `json:"script,omitempty" yaml:"script,omitempty"`

	// Token 令牌续期：长跑时访问令牌会过期，命中触发状态码后重跑令牌链并重放
	//
	// 与 Script 配合：脚本负责「算出」签名与密文，Token 负责「续上」会话，
	// 二者都不需要把凭据写进配置
	Token *TokenConfig `json:"token,omitempty" yaml:"token,omitempty"`

	// Hook 收尾钩子：压测结束后执行一次，用来清理这一轮造出来的测试数据
	//
	// 压测写路径最大的副作用是留下脏数据（待支付订单、pending 资源位、临时联系人）
	// 把清理写成配置而不是让人跑完手动收拾，才能让「造数据 + 真消费」的混合场景
	// 反复跑；失败只告警，不影响本轮性能结论
	Hook *HookConfig `json:"hook,omitempty" yaml:"hook,omitempty"`

	// Setup 准备阶段：主压测开始前按序跑一遍的 API（造数据、预热缓存、准备依赖对象等）
	//
	// 与 Hook 对称：Setup 在前造、Hook 在后清。产物经共享变量表交给全部 Worker，
	// 于是「先造 1000 个对象，再让并发去读写」这种真实链路只写一份配置
	Setup *SetupConfig `json:"setup,omitempty" yaml:"setup,omitempty"`

	// Flow 积木编排扩展：只承载 apis 无法表达的图结构（控制块、动作块与显式边）
	//
	// 现有用例不写这一段，行为完全不变；画布保存后用它与 apis 一起还原同一张流程图
	Flow *FlowDocument `json:"flow,omitempty" yaml:"flow,omitempty"`

	logger logger.ILogger `json:"-" yaml:"-"` // 日志记录器（运行时注入，不序列化）
}

// GetLogger 获取日志器（访问私有字段的方法）
func (c *Config) GetLogger() logger.ILogger {
	return c.logger
}

// SetLogger 设置日志器
func (c *Config) SetLogger(log logger.ILogger) {
	c.logger = log
}

// APIConfig 单个API配置（可继承公共配置）
type APIConfig struct {
	Name       string            `json:"name,omitempty" yaml:"name,omitempty"`             // API名称（可选）
	Tags       []string          `json:"tags,omitempty" yaml:"tags,omitempty"`             // Swagger 标签，导入接口定义时用于自动归类目录
	Host       string            `json:"host,omitempty" yaml:"host,omitempty"`             // Host（可选，继承自公共配置）
	Path       string            `json:"path,omitempty" yaml:"path,omitempty"`             // Path（如：/api/users）
	URL        string            `json:"url,omitempty" yaml:"url,omitempty"`               // 完整URL（可选，优先级高于Host+Path）
	Method     string            `json:"method,omitempty" yaml:"method,omitempty"`         // 可选，继承自公共配置
	Headers    map[string]string `json:"headers,omitempty" yaml:"headers,omitempty"`       // 可选，与公共配置合并
	Body       string            `json:"body,omitempty" yaml:"body,omitempty"`             // 可选，继承自公共配置
	Topic      string            `json:"topic,omitempty" yaml:"topic,omitempty"`           // Kafka / MQTT 目标 topic（可选，继承自公共配置）
	Key        string            `json:"key,omitempty" yaml:"key,omitempty"`               // Kafka 分区键模板（可选，继承自公共配置）
	Command    string            `json:"command,omitempty" yaml:"command,omitempty"`       // Redis 命令（可选，继承自公共配置）
	Args       []string          `json:"args,omitempty" yaml:"args,omitempty"`             // Redis 追加参数（可选，继承自公共配置）
	Weight     int               `json:"weight,omitempty" yaml:"weight,omitempty"`         // 权重（用于负载分配，默认1）
	Repeat     int               `json:"repeat,omitempty" yaml:"repeat,omitempty"`         // 重复执行次数（默认1）
	Verify     []VerifyConfig    `json:"verify,omitempty" yaml:"verify,omitempty"`         // 可选，覆盖公共验证配置，支持多个验证规则
	DependsOn  []string          `json:"depends_on,omitempty" yaml:"depends_on,omitempty"` // 依赖的API名称列表
	Extractors []ExtractorConfig `json:"extractors,omitempty" yaml:"extractors,omitempty"` // 响应数据提取器

	// Rendezvous 发出本接口前的集合点：攒齐一批虚拟用户再同时放行
	Rendezvous *RendezvousConfig `json:"rendezvous,omitempty" yaml:"rendezvous,omitempty"`

	// EmbeddedResources 页面请求成功后拉取 HTML 引用的图片、样式与脚本，未配置时不拉
	EmbeddedResources *EmbeddedResourcesConfig `json:"embedded_resources,omitempty" yaml:"embedded_resources,omitempty"`

	// ThinkTime 本 API 执行后的思考时间，覆盖全局配置
	// JMeter 的 Timer 既可挂在测试计划下也可挂在单个采样器下，故两级都要有
	ThinkTime *ThinkTimeConfig `json:"think_time,omitempty" yaml:"think_time,omitempty"`

	// PreProcessors / PostProcessors 本 API 专属的前置/后置处理器
	//
	// 与顶层同名配置叠加执行（顶层在前），语义对应 JMeter 里挂在单个采样器下的
	// 前置/后置处理器：只对这一条请求生效
	PreProcessors  []ProcessorConfig `json:"pre_processors,omitempty" yaml:"pre_processors,omitempty"`
	PostProcessors []ProcessorConfig `json:"post_processors,omitempty" yaml:"post_processors,omitempty"`

	// Script 本 API 专属的脚本钩子，按字段覆盖顶层同名配置
	Script *ScriptConfig `json:"script,omitempty" yaml:"script,omitempty"`

	// Ref / RefVersion 接口定义引用：本接口来自哪个「定义」，以及生成时的定义版本
	//
	// 引擎执行时不读这两个字段，它们是定义层的同步标记：定义更新后版本号变大，
	// 用例里 ref_version 小于当前版本就会在列表与预览里提示「定义有更新」，
	// 对应 MeterSphere v3「API 变更 → 用例同步更新」的联动
	Ref        string `json:"ref,omitempty" yaml:"ref,omitempty"`
	RefVersion int    `json:"ref_version,omitempty" yaml:"ref_version,omitempty"`

	// Once 仅一次控制器：整轮压测里只执行一次（对应 MeterSphere 的「仅一次控制器」）
	//
	// 用于登录、取令牌这类「一个虚拟用户只需做一次」的准备步骤
	Once bool `json:"once,omitempty" yaml:"once,omitempty"`

	// Condition 条件控制器：模板渲染后为真才执行本步骤
	//
	// 空串、false、0、no、off、null 视为不执行，其余值都执行。写法与请求体一致，
	// 例如 "{{.need_check}}"，因此可以直接用上一步提取出来的变量做开关
	Condition string `json:"condition,omitempty" yaml:"condition,omitempty"`
}

// ExtractorConfig 数据提取器配置
type ExtractorConfig struct {
	Name          string            `json:"name" yaml:"name"`                                         // 提取变量的名称
	Source        ExtractorSource   `json:"source,omitempty" yaml:"source,omitempty"`                 // 提取源：response(默认) | request
	Type          ExtractorType     `json:"type,omitempty" yaml:"type,omitempty"`                     // JSONPATH(默认), REGEX, BOUNDARY, HEADER, EXPRESSION, CSS
	JSONPath      string            `json:"jsonpath,omitempty" yaml:"jsonpath,omitempty"`             // JSONPath表达式（如：$.data.token）
	Regex         string            `json:"regex,omitempty" yaml:"regex,omitempty"`                   // 正则表达式
	LeftBoundary  string            `json:"left_boundary,omitempty" yaml:"left_boundary,omitempty"`   // BOUNDARY 左边界，空串表示从正文开头
	RightBoundary string            `json:"right_boundary,omitempty" yaml:"right_boundary,omitempty"` // BOUNDARY 右边界，空串表示到正文结尾
	MatchNumber   int               `json:"match_number,omitempty" yaml:"match_number,omitempty"`     // REGEX / BOUNDARY / CSS 第几次匹配，0 表示默认第 1 次
	Selector      string            `json:"selector,omitempty" yaml:"selector,omitempty"`             // CSS 选择器（如：input[name=csrf_token]）
	Attribute     string            `json:"attribute,omitempty" yaml:"attribute,omitempty"`           // CSS 取的属性名，留空取元素文本
	Header        string            `json:"header,omitempty" yaml:"header,omitempty"`                 // 响应头名称
	Expression    string            `json:"expression,omitempty" yaml:"expression,omitempty"`         // 表达式（如：{{.first_name}} {{.last_name}}）
	Transforms    []TransformConfig `json:"transforms,omitempty" yaml:"transforms,omitempty"`         // 数据转换管道
	Default       string            `json:"default,omitempty" yaml:"default,omitempty"`               // 默认值（提取失败时使用）
}

// ExtractorSource 提取源
type ExtractorSource string

const (
	ExtractorSourceResponse ExtractorSource = "response" // 从响应提取（默认）
	ExtractorSourceRequest  ExtractorSource = "request"  // 从请求提取
)

// TransformConfig 数据转换配置（复用 VariableResolver 的函数系统）
type TransformConfig struct {
	Function string        `json:"function" yaml:"function"`                     // 函数名（如：trim, upper, md5, date "2006-01-02"）
	Args     []interface{} `json:"args,omitempty" yaml:"args,omitempty"`         // 函数参数（可选）
	Template string        `json:"template,omitempty" yaml:"template,omitempty"` // 模板表达式（如：{{upper .value}}，用于复杂转换）
}

// HTTPConfig HTTP协议配置
const (
	// DefaultMaxConnsPerHost 每个 host 的默认最大连接数
	DefaultMaxConnsPerHost = 100
	// DefaultIdleConnTimeout 空闲连接的默认存活时间
	DefaultIdleConnTimeout = 60 * time.Second
)

type HTTPConfig struct {
	HTTP2           bool `json:"http2" yaml:"http2"`                           // 是否使用HTTP/2
	KeepAlive       bool `json:"keepalive" yaml:"keepalive"`                   // 是否保持连接
	FollowRedirects bool `json:"follow_redirects" yaml:"follow_redirects"`     // 是否跟随重定向
	MaxConnsPerHost int  `json:"max_conns_per_host" yaml:"max_conns_per_host"` // 每个host的最大连接数

	// MaxIdleConns 每个 host 保留的空闲连接数，留空取 MaxConnsPerHost
	//
	// 必须与并发上限同量级：标准库默认每 host 只留 2 条，压测时连接刚归还就被
	// 关掉，长连接等于白设单独开出此项是为了能在「复用连接」与「限制常驻
	// 连接数」之间自行取舍
	MaxIdleConns int `json:"max_idle_conns,omitempty" yaml:"max_idle_conns,omitempty"`

	// IdleConnTimeout 空闲连接的存活时间，留空取 DefaultIdleConnTimeout
	IdleConnTimeout time.Duration `json:"idle_conn_timeout,omitempty" yaml:"idle_conn_timeout,omitempty"`

	// Network 出口 IP 轮转与网络环境模拟，见 NetworkConfig
	Network *NetworkConfig `json:"network,omitempty" yaml:"network,omitempty"`

	// TLS HTTPS 的证书校验与客户端证书：跳过校验（自签证书环境）、信任私有 CA、双向认证
	//
	// 是否走 HTTPS 由地址的 https:// 决定，enabled 对 HTTP 不起作用；证书路径在各节点本机上读取
	TLS *TLSConfig `json:"tls,omitempty" yaml:"tls,omitempty"`

	// Cache 每个虚拟用户的私有 HTTP 缓存，见 HTTPCacheConfig；不配不缓存
	Cache *HTTPCacheConfig `json:"cache,omitempty" yaml:"cache,omitempty"`
}

// GRPCConfig gRPC协议配置
type GRPCConfig struct {
	UseReflection bool              `json:"use_reflection" yaml:"use_reflection"` // 是否使用反射
	Service       string            `json:"service" yaml:"service"`               // 服务名
	Method        string            `json:"method" yaml:"method"`                 // 方法名
	ProtoFile     string            `json:"proto_file" yaml:"proto_file"`         // proto文件路径
	Metadata      map[string]string `json:"metadata" yaml:"metadata"`             // gRPC metadata
	TLS           *TLSConfig        `json:"tls,omitempty" yaml:"tls,omitempty"`   // TLS配置

	// Codec 请求/响应编解码方式：json（默认，protojson）| binary（base64 的 protobuf 线格式）
	//
	// 消息类型在运行时由反射或 proto 文件动态解析，两种方式都支持；
	// 需要验证「上游只认二进制帧」或带不可读字段时选 binary
	Codec string `json:"codec,omitempty" yaml:"codec,omitempty"`

	// Stream 流式调用参数；方法本身是流式时生效，一元方法忽略此项
	Stream *GRPCStreamConfig `json:"stream,omitempty" yaml:"stream,omitempty"`
}

// GRPCStreamConfig 流式调用配置
//
// 流式方向由方法描述符决定（客户端流 / 服务端流 / 双向流），这里只控制
// 每条流发多少条消息、间隔多久，以及最多保留多少条响应参与校验
type GRPCStreamConfig struct {
	Messages int           `json:"messages,omitempty" yaml:"messages,omitempty"` // 消息条数：客户端流为发送数，服务端流为最多保留的响应数，默认 1
	Interval time.Duration `json:"interval,omitempty" yaml:"interval,omitempty"` // 相邻消息的发送间隔，默认 0
}

// ChaosConfig 混沌注入配置
//
// 全部概率按「每条请求独立掷骰」计算：0 表示不注入，1 表示全量注入
type ChaosConfig struct {
	Enabled bool `json:"enabled" yaml:"enabled"` // 总开关

	// Latency / Jitter 请求前注入的延迟：基准值 + [-jitter, +jitter] 的均匀抖动
	Latency time.Duration `json:"latency,omitempty" yaml:"latency,omitempty"`
	Jitter  time.Duration `json:"jitter,omitempty" yaml:"jitter,omitempty"`

	// ErrorRate 注入错误响应的概率：HTTP 返回 500，gRPC 返回内部错误
	ErrorRate float64 `json:"error_rate,omitempty" yaml:"error_rate,omitempty"`

	// DropRate 注入连接中断的概率：不产生响应，直接以传输错误计
	DropRate float64 `json:"drop_rate,omitempty" yaml:"drop_rate,omitempty"`

	// ErrorMessage 注入错误的文案，留空取内置文案
	ErrorMessage string `json:"error_message,omitempty" yaml:"error_message,omitempty"`
}

// HasEffect 是否配置了任何实际注入项
func (c *ChaosConfig) HasEffect() bool {
	if c == nil || !c.Enabled {
		return false
	}
	return c.Latency > 0 || c.Jitter > 0 || c.ErrorRate > 0 || c.DropRate > 0
}

// WebSocketConfig WebSocket协议配置
type WebSocketConfig struct {
	PingInterval time.Duration `json:"ping_interval" yaml:"ping_interval"` // ping间隔
	PingTimeout  time.Duration `json:"ping_timeout" yaml:"ping_timeout"`   // ping超时
}

// TLSConfig TLS配置
type TLSConfig struct {
	Enabled            bool   `json:"enabled" yaml:"enabled"`
	CertFile           string `json:"cert_file" yaml:"cert_file"`
	KeyFile            string `json:"key_file" yaml:"key_file"`
	CAFile             string `json:"ca_file" yaml:"ca_file"`
	InsecureSkipVerify bool   `json:"insecure_skip_verify" yaml:"insecure_skip_verify"`
}

// AdvancedConfig 高级配置
type AdvancedConfig struct {
	EnableBreaker bool          `json:"enable_breaker" yaml:"enable_breaker"` // 启用熔断器
	MaxFailures   int32         `json:"max_failures" yaml:"max_failures"`     // 熔断器最大失败次数
	ResetTimeout  time.Duration `json:"reset_timeout" yaml:"reset_timeout"`   // 熔断器重置超时

	EnableRetry   bool          `json:"enable_retry" yaml:"enable_retry"`     // 启用重试
	MaxRetries    int           `json:"max_retries" yaml:"max_retries"`       // 最大重试次数
	RetryInterval time.Duration `json:"retry_interval" yaml:"retry_interval"` // 重试间隔

	RampUp       time.Duration `json:"ramp_up" yaml:"ramp_up"`             // 渐进式启动时间
	RealtimePort int           `json:"realtime_port" yaml:"realtime_port"` // 实时报告服务器端口（默认8088）

	// Stages 分阶段负载：按 duration 依次推进到各自的 target_qps
	//
	// 与 target_qps 的区别是「到达率随时间变化」，用于容量爬坡与拐点定位；
	// 给出后总时长取各阶段之和，且优先级高于 duration
	Stages []Stage `json:"stages,omitempty" yaml:"stages,omitempty"`

	// DisableRealtime 关闭实时报告服务器
	//
	// 取反向命名使省略即为启用，保持原有行为此前该服务器总是启动且无从关闭，
	// 示例配置里的 realtime.enabled 写了也不生效；CI 与批量跑场景并不需要它占端口
	DisableRealtime bool `json:"disable_realtime,omitempty" yaml:"disable_realtime,omitempty"`

	// TargetQPS 目标速率（每秒请求数），0 表示不限速按全速发压
	//
	// 定速压测与全速压测回答的是不同问题：全速测的是系统上限，定速测的是
	// 「在给定到达率下延迟与错误率如何」后者才是容量规划与 SLO 验证要的
	TargetQPS float64 `json:"target_qps,omitempty" yaml:"target_qps,omitempty"`

	// MaxConcurrency 定速压测允许自动扩到的并发上限，0 表示不自动扩
	//
	// 定速压测的并发是「发得出目标速率」的手段而非目标本身：并发给少了，请求排队晚发，
	// 测得的延迟偏乐观；给多了又白占压测机资源给出上限后从 concurrency 起步，
	// 发现迟发或少发就逐步加 worker，直到跟上目标速率或到达上限
	// 只在定速（target_qps 或 stages）且按时长压测时生效
	MaxConcurrency uint64 `json:"max_concurrency,omitempty" yaml:"max_concurrency,omitempty"`

	// DisableTraceHeader 关闭 traceparent 请求头的注入
	//
	// 取反向命名，使配置省略时即为"启用"：trace 头是定位问题的主要线索，默认该开
	// 需要逐字节复现原始请求（如签名校验把全部头纳入计算）时才关掉
	DisableTraceHeader bool `json:"disable_trace_header,omitempty" yaml:"disable_trace_header,omitempty"`

	// RequestIDHeader 随请求一并带上的请求 ID 头名，留空取默认的 X-Request-Id
	//
	// traceparent 只有接了链路中间件的服务才认；而网关、Nginx、各家框架的
	// 访问日志几乎都会原样记录 X-Request-Id 这类头，两个一起带上，
	// 对端无论是哪种形态都能把日志和这里的某一次请求对上
	//
	// 填 "-" 表示不带
	RequestIDHeader string `json:"request_id_header,omitempty" yaml:"request_id_header,omitempty"`

	// TraceCaptureHeaders 从响应头里回捞的追踪字段，按序命中第一个为准
	//
	// 很多服务自己生成链路 ID 再从响应头回带（x-trace-id、x-request-id、
	// x-amzn-trace-id 等）捞回来存进结果，报告里一眼就能拿着服务端自己的
	// ID 去对方日志系统里查，不必再靠时间戳猜
	//
	// 匹配不区分大小写；留空取内置默认列表，填 "-" 表示不捞
	TraceCaptureHeaders []string `json:"trace_capture_headers,omitempty" yaml:"trace_capture_headers,omitempty"`
}

// 分阶段负载的速率曲线模式
const (
	StageModeLinear = "linear" // 默认：从上一阶段目标线性推进到本阶段目标
	StageModeStep   = "step"   // 阶梯：整段保持本阶段目标速率，到点直接切到下一档
)

// Stage 分阶段负载中的一个阶段：在该时长内把到达率推进到 TargetQPS
//
// 相邻阶段之间按线性插值，用于「慢慢加压看拐点」——固定 target_qps 只能回答
// 「某个速率下表现如何」，回答不了「从哪个速率开始劣化」
// Mode=step 时整段保持 TargetQPS，用于阶梯控速（如 200 → 500 → 1000 → 2000）
type Stage struct {
	Duration  time.Duration `json:"duration" yaml:"duration"`
	TargetQPS float64       `json:"target_qps" yaml:"target_qps"`
	Mode      string        `json:"mode,omitempty" yaml:"mode,omitempty"`
}

// StagesDuration 返回全部有效阶段时长之和，未配置有效阶段时为 0
//
// 只累计 duration 与 target_qps 都大于 0 的阶段，与执行器限速器和校验口径保持一致，
// 避免无效阶段把总时长撑大
//
// [EN] Sums durations of valid stages only, matching the rate limiter and validation rules.
func (a *AdvancedConfig) StagesDuration() time.Duration {
	if a == nil {
		return 0
	}
	var total time.Duration
	for _, s := range a.Stages {
		if s.Duration > 0 && s.TargetQPS > 0 {
			total += s.Duration
		}
	}
	return total
}

// StagesPeakQPS 返回各有效阶段的最高目标速率，用于报告与容量规划展示
//
// [EN] Returns the peak target QPS across valid stages only.
func (a *AdvancedConfig) StagesPeakQPS() float64 {
	if a == nil {
		return 0
	}
	var peak float64
	for _, s := range a.Stages {
		if s.Duration > 0 && s.TargetQPS > peak {
			peak = s.TargetQPS
		}
	}
	return peak
}

// PacingTarget 定速目标：分阶段时取峰值速率，与执行器「阶段优先于固定速率」的口径一致
func (c *Config) PacingTarget() (qps float64, staged bool) {
	if c == nil || c.Advanced == nil {
		return 0, false
	}
	if peak := c.Advanced.StagesPeakQPS(); peak > 0 {
		return peak, true
	}
	return c.Advanced.TargetQPS, false
}

// VerifyConfig 验证配置
type VerifyConfig struct {
	Type              VerifyType     `json:"type" yaml:"type"`                                                   // 验证类型: status, jsonpath, contains, custom
	JSONPath          string         `json:"jsonpath,omitempty" yaml:"jsonpath,omitempty"`                       // JSON路径表达式（仅type=jsonpath时使用）
	Custom            string         `json:"custom,omitempty" yaml:"custom,omitempty"`                           // 自定义验证器名称（仅type=custom时使用）
	Operator          ExpectOperator `json:"operator,omitempty" yaml:"operator,omitempty"`                       // 比较操作符: eq, ne, gt, gte, lt, lte, contains, regex等
	Expect            interface{}    `json:"expect" yaml:"expect"`                                               // 期望值（通用字段，所有类型都使用此字段）
	Regex             bool           `json:"regex,omitempty" yaml:"regex,omitempty"`                             // 是否使用正则表达式匹配（与operator=regex等效）
	Description       string         `json:"description,omitempty" yaml:"description,omitempty"`                 // 验证描述信息
	ContinueOnFailure bool           `json:"continue_on_failure,omitempty" yaml:"continue_on_failure,omitempty"` // 验证失败时是否继续执行（不阻断后续API）
}

// DefaultConfig 返回默认配置
func DefaultConfig() *Config {
	return &Config{
		Protocol:    ProtocolHTTP,
		Concurrency: 1,
		Requests:    1,
		Timeout:     30 * time.Second,
		Method:      "GET",
		Headers:     make(map[string]string),
		Variables:   make(map[string]any),
		VarResolver: NewVariableResolver(), // 初始化变量解析器
		HTTP: &HTTPConfig{
			HTTP2: false,
			// 默认开长连接：这本就是此前的实际行为（两个预设客户端都复用连接），
			// 只是 KeepAlive 字段没被读到既然现在它真的生效了，默认值必须保持
			// 原有行为，否则所有未显式配置的用户会突然退化成每请求一条新连接
			KeepAlive:       true,
			FollowRedirects: true,
			MaxConnsPerHost: DefaultMaxConnsPerHost,
		},
		GRPC: &GRPCConfig{
			UseReflection: false,
			Metadata:      make(map[string]string),
		},
		WebSocket: &WebSocketConfig{
			PingInterval: 30 * time.Second,
			PingTimeout:  10 * time.Second,
		},
		Advanced: &AdvancedConfig{
			EnableBreaker: false,
			MaxFailures:   5,
			ResetTimeout:  30 * time.Second,
			EnableRetry:   false,
			MaxRetries:    3,
			RetryInterval: 1 * time.Second,
		},
		Verify: &VerifyConfig{
			Type:   VerifyTypeStatusCode,
			Expect: 200,
		},
	}
}

// AbortOnFailConfig 阈值熔断配置
//
// [EN] Abort-on-threshold configuration.
type AbortOnFailConfig struct {
	// Enabled 是否开启 | [EN] whether enabled
	Enabled bool `json:"enabled" yaml:"enabled"`
	// Delay 起压后多久开始判定，默认 10s；预热期内连接建立、缓存冷启动的波动不算数
	// | [EN] warm-up before evaluating, default 10s
	Delay time.Duration `json:"delay,omitempty" yaml:"delay,omitempty"`
	// MinRequests 至少完成多少请求才判定，默认 100；样本太少时分位数不可信
	// | [EN] minimum completed requests before evaluating, default 100
	MinRequests uint64 `json:"min_requests,omitempty" yaml:"min_requests,omitempty"`
}

// BreakpointConfig 破坏点测试配置
//
// [EN] Breakpoint (stress-to-failure) configuration.
type BreakpointConfig struct {
	// Enabled 是否开启 | [EN] whether enabled
	Enabled bool `json:"enabled" yaml:"enabled"`
	// P95 窗口 P95 超过它算撑不住，不配不看延迟 | [EN] per-window p95 limit
	P95 time.Duration `json:"p95,omitempty" yaml:"p95,omitempty"`
	// ErrorRate 窗口错误率超过它算撑不住（0.05 = 5%）；P95 与 ErrorRate 都不配时按 5%
	// | [EN] per-window error-rate limit, default 0.05 when nothing is set
	ErrorRate float64 `json:"error_rate,omitempty" yaml:"error_rate,omitempty"`
	// Sustain 连续撑不住多久才判定，默认 3s | [EN] how long the breach must last, default 3s
	Sustain time.Duration `json:"sustain,omitempty" yaml:"sustain,omitempty"`
	// Delay 起压后多久开始判定，默认 10s | [EN] warm-up before evaluating, default 10s
	Delay time.Duration `json:"delay,omitempty" yaml:"delay,omitempty"`
}

// BreakpointActive 开启了破坏点测试
func (c *Config) BreakpointActive() bool {
	return c != nil && c.Breakpoint != nil && c.Breakpoint.Enabled
}

// AbortActive 配置了达标线且开启熔断
func (c *Config) AbortActive() bool {
	return c != nil && c.AbortOnFail != nil && c.AbortOnFail.Enabled && len(c.Thresholds) > 0
}
