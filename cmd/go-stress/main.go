/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-25 11:57:55
 * @FilePath: \go-stress\main.go
 * @Description: 压测工具主入口
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant"
	"github.com/kamalyes/go-stress/internal/chat"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/logger"
	"github.com/kamalyes/go-stress/pkg/types"
)

// exitThresholdFailed 达标线未通过时的进程退出码
//
// 取 99 与 k6 约定一致：CI 里「压测没跑起来」和「跑完但没达标」是两类问题，
// 用工号区分开，流水线才能给出不同的处置方式
const exitThresholdFailed = 99

// exitCode 由各模式在正常 return 前设置，main 末尾统一退出
var exitCode int

// 性能分析输出路径（空串表示不采样）
var (
	cpuProfilePath string
	memProfilePath string
)

// startProfiling 按需启动 CPU / 堆采样，返回收尾函数
//
// 收尾必须显式调用而不是 defer：main 末尾用 os.Exit 带退出码结束，
// 那会跳过 defer，profile 文件就成了空壳
func startProfiling() func() {
	var cpuFile *os.File
	if cpuProfilePath != "" {
		file, err := os.Create(cpuProfilePath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "⚠️  无法创建 CPU profile 文件: %v\n", err)
		} else if err := pprof.StartCPUProfile(file); err != nil {
			fmt.Fprintf(os.Stderr, "⚠️  启动 CPU profile 失败: %v\n", err)
			_ = file.Close()
		} else {
			cpuFile = file
		}
	}

	return func() {
		if cpuFile != nil {
			pprof.StopCPUProfile()
			_ = cpuFile.Close()
		}
		if memProfilePath == "" {
			return
		}
		file, err := os.Create(memProfilePath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "⚠️  无法创建堆 profile 文件: %v\n", err)
			return
		}
		defer file.Close()
		// 先 GC 再采样：否则大量待回收对象会被算进 inuse_space，看着像内存泄漏
		runtime.GC()
		if err := pprof.WriteHeapProfile(file); err != nil {
			fmt.Fprintf(os.Stderr, "⚠️  写入堆 profile 失败: %v\n", err)
		}
	}
}

// subcommand plan / capacity：这两个子命令自带 flag，需要在解析前把子命令挪走
var subcommand string

// envModeApplied GO_STRESS_MODE 是否成功覆盖了运行模式
//
// 容器里没有命令行参数，只靠环境变量切角色；若无条件把「无参数」当成看帮助，
// 镜像启动后会直接打印用法并退出，master/slave 永远起不来
var envModeApplied bool

// 导出常量 - 存储模式
const (
	ExportStorageModeMemory = types.StorageModeMemory
	ExportStorageModeSQLite = types.StorageModeSQLite
	ExportStorageModeBadger = types.StorageModeBadger
)

// 导出常量 - 运行模式
const (
	ExportRunModeStandaloneCLI  = types.RunModeStandaloneCLI
	ExportRunModeStandaloneFile = types.RunModeStandaloneFile
	ExportRunModeMaster         = types.RunModeMaster
	ExportRunModeSlave          = types.RunModeSlave
	ExportRunModeControl        = types.RunModeControl
	ExportRunModeChat           = types.RunModeChat
)

// 导出常量 - 协议类型
const (
	ExportProtocolHTTP      = types.ProtocolHTTP
	ExportProtocolGRPC      = types.ProtocolGRPC
	ExportProtocolWebSocket = types.ProtocolWebSocket
)

var (
	// 基础参数
	configFile  string
	curlFile    string
	jmxFile     string // JMeter .jmx 脚本路径
	harFile     string // 浏览器 HAR 录制文件路径
	jmxDump     string // 把转换结果导出为 go-stress 原生 YAML 的路径
	jmxLossy    bool   // 允许 .jmx 中存在会改变负载的丢失项
	jmxExport   string // 把当前配置导出为 JMeter .jmx 脚本的路径
	environment string // 选中的环境名（覆盖配置文件里的 environment）
	protocol    string
	concurrency uint64
	requests    uint64
	url         string
	method      string
	timeout     time.Duration

	// HTTP参数
	http2     bool
	keepalive bool

	// gRPC参数
	grpcReflection bool
	grpcService    string
	grpcMethod     string

	// 其他
	body    string
	headers arrayFlags
	// 结果投递（Kafka 等），可多次指定
	outputURLs arrayFlags

	// 日志配置
	logLevel logger.LogLevelFlag
	logFile  string
	quiet    bool
	verbose  bool

	// 报告配置
	reportPrefix string            // 报告文件名前缀
	baselinePath string            // 基线报告路径（上一轮 report.json），非空时输出对比
	storageMode  types.StorageMode // 存储模式 (memory/db)
	noReport     bool              // 不生成报告文件
	noPrint      bool              // 不打印报告表格
	noWait       bool              // 压测结束即退出

	// 链路追踪
	noTraceHeader   bool   // 不注入 traceparent 请求头
	requestIDHeader string // 随请求带上的请求 ID 头名
	traceCapture    string // 从响应头回捞追踪 ID 的字段（逗号分隔）

	// 定速压测
	targetQPS float64 // 目标速率（每秒请求数），0 表示不限速

	duration time.Duration // 压测持续时间，给出后优先于 -n

	// 内存限制
	maxMemory string // 内存使用阈值

	// 分布式参数
	mode          types.RunMode // 运行模式: standalone/master/slave
	masterAddr    string        // Master 地址 (Slave 模式使用)
	slaveID       string        // Slave ID (Slave 模式使用)
	slaveIP       string        // 注册到 Master 的 IP (Slave 模式使用)
	advertisePort int           // 注册到 Master 的 gRPC 端口，0 表示同 grpcPort
	grpcPort      int           // gRPC 端口
	httpPort      int           // HTTP 端口 (Master 模式使用)
	realtimePort  int           // 实时报告端口 (Slave 模式使用)
	region        string        // 节点区域标签
	recordPort    int           // 录制代理端口 (Master 模式使用，0 表示关闭)
	recordBind    string        // 录制代理监听地址
	mcpPort       int           // MCP HTTP 服务端口，0 表示关闭
	mcpBind       string        // MCP HTTP 服务监听地址
	mcpStdio      bool          // 以 stdio 传输提供 MCP（外部 AI 客户端直接拉起进程）
	runsDir       string        // 报告产物根目录（MCP 读报告用）
	chatFake      bool          // AI 会话使用进程内假模型（演示/自测用）
	chatWorkDir   string        // AI 会话可读写与执行命令的目录（默认当前目录）

	// Slave 数量计算配置 (Master 模式)
	workersPerSlave int // 每个 Slave 承担的 Worker 数量
	minSlaveCount   int // 最小需要的 Slave 数量

	// Master 配置 (Master 模式)
	heartbeatInterval time.Duration // 心跳间隔
	heartbeatTimeout  time.Duration // 心跳超时
	maxFailures       int           // 最大失败次数
	tokenExpiration   time.Duration // Token 过期时间
	tokenIssuer       string        // Token 签发者
	masterSecret      string        // Master 密钥
)

// arrayFlags 数组flag
type arrayFlags []string

func (a *arrayFlags) String() string {
	return fmt.Sprintf("%v", *a)
}

func (a *arrayFlags) Set(value string) error {
	*a = append(*a, value)
	return nil
}

func init() {
	registerFlags()
}

// registerFlags 注册本程序的全部命令行参数
//
// 单独成函数是为了能在 main 里换一个干净的 FlagSet 后重新注册：
// 依赖库会在自己的 init 里往全局 FlagSet 塞参数（如 -quickchecks），
// 那些参数与压测无关，却会混进 -h 让人误以为可以传
func registerFlags() {
	// 设置默认值
	storageMode = ExportStorageModeMemory
	mode = ExportRunModeStandaloneCLI

	// 基础参数
	flag.StringVar(&configFile, "config", "", "配置文件路径 (yaml/json)")
	flag.StringVar(&environment, "env", "", "选中的环境名（覆盖配置文件里的 environment，见 environments 段）")
	flag.StringVar(&curlFile, "curl", "", "curl命令文件路径")
	flag.StringVar(&jmxFile, "jmx", "", "JMeter 脚本路径 (.jmx)")
	flag.StringVar(&harFile, "har", "", "浏览器 HAR 录制文件路径（按录制顺序回放为步骤链，并自动推断步骤间变量注入）")
	flag.StringVar(&jmxDump, "jmx-dump", "", "把 .jmx 转换为 go-stress 原生 YAML 并写入该路径（只转换不压测）")
	flag.BoolVar(&jmxLossy, "jmx-allow-lossy", false, "即使 .jmx 中存在会改变施加负载的元素也继续导入")
	flag.StringVar(&jmxExport, "jmx-export", "", "把当前配置导出为 JMeter 脚本 (.jmx) 并写入该路径（只转换不压测）")
	flag.StringVar(&protocol, "protocol", "http", "协议类型 (http/grpc/websocket/kafka/redis)")
	flag.Uint64Var(&concurrency, "c", 1, "并发数")
	flag.Uint64Var(&requests, "n", 1, "每个并发的请求数")
	flag.StringVar(&url, "url", "", "目标URL")
	flag.StringVar(&method, "method", "GET", "请求方法")
	flag.DurationVar(&timeout, "timeout", 30*time.Second, "请求超时时间")

	// HTTP参数
	flag.BoolVar(&http2, "http2", false, "使用HTTP/2")
	// 默认 true：长连接本就是此前的实际行为，而该标志此前并未真正生效
	// 需要测量建连开销时显式 -keepalive=false
	flag.BoolVar(&keepalive, "keepalive", true, "使用长连接（-keepalive=false 可关闭以测量建连开销）")

	// gRPC参数
	flag.BoolVar(&grpcReflection, "grpc-reflection", false, "使用gRPC反射")
	flag.StringVar(&grpcService, "grpc-service", "", "gRPC服务名")
	flag.StringVar(&grpcMethod, "grpc-method", "", "gRPC方法名")

	// 其他
	flag.StringVar(&body, "data", "", "请求体数据")
	flag.Var(&headers, "H", "请求头 (可多次使用)")
	flag.Var(&outputURLs, "out", "结果投递，可多次使用：kafka://broker:9092/topic、influxdb://host:8086/db、otel://collector:4318")

	// 日志配置
	flag.Var(&logLevel, "log-level", "日志级别 (debug/info/warn/error)")
	flag.StringVar(&logFile, "log-file", "", "日志文件路径")
	flag.BoolVar(&quiet, "quiet", false, "静默模式（仅错误）")
	flag.BoolVar(&verbose, "verbose", false, "详细模式（包含调试信息）")

	// 报告配置
	flag.StringVar(&reportPrefix, "report-prefix", "stress-report", "报告文件名前缀")
	flag.StringVar(&baselinePath, "baseline", "", "基线报告路径（上一轮导出的 report.json），给出后输出本次与基线的对比表")
	flag.Var(&storageMode, "storage", "存储模式 (memory:内存 | sqlite:SQLite数据库 | badger:BadgerDB高性能存储)")
	flag.BoolVar(&noReport, "no-report", false, "不生成报告文件")

	// 性能分析：压测端自身的开销属于「测不准」的一部分，能出 profile 才定位得到
	flag.StringVar(&cpuProfilePath, "cpuprofile", "", "把 CPU profile 写入该文件（压测结束后落盘）")
	flag.StringVar(&memProfilePath, "memprofile", "", "把堆 profile 写入该文件（压测结束后落盘）")
	flag.BoolVar(&noPrint, "no-print", false, "不在终端打印报告表格")
	flag.BoolVar(&noWait, "no-wait", false, "压测结束即退出，不驻留实时报告服务器（CI/脚本场景）")
	flag.BoolVar(&noTraceHeader, "no-trace-header", false, "不注入 traceparent 请求头（默认注入，便于与被压服务的链路对齐）")
	flag.StringVar(&requestIDHeader, "request-id-header", "", "随请求带上的请求 ID 头名（默认 X-Request-Id，填 - 表示不带）")
	flag.StringVar(&traceCapture, "trace-capture", "", "从响应头回捞追踪 ID 的字段，逗号分隔，不区分大小写（默认 x-trace-id,x-request-id 等，填 - 表示不捞）")

	// 内存限制
	flag.StringVar(&maxMemory, "max-memory", "", "内存使用阈值，超过后自动停止测试 (如: 1GB, 512MB, 2048KB)")

	// 定速压测
	flag.Float64Var(&targetQPS, "qps", 0, "目标速率（每秒请求数），0 表示全速发压；定速用于测「给定到达率下延迟如何」")
	flag.DurationVar(&duration, "duration", 0, "压测持续时间（如 30s / 5m），给出后优先于 -n")

	// 分布式参数
	flag.Var(&mode, "mode", "运行模式 (standalone/master/slave/chat)")
	flag.StringVar(&masterAddr, "master", "", "Master节点地址 (Slave模式必需, 如: localhost:9090)")
	flag.StringVar(&slaveID, "slave-id", "", "Slave节点ID (可选,不指定则自动生成)")
	flag.StringVar(&slaveIP, "slave-ip", "", "注册到 Master 的 IP（NAT/多网卡/跨机接入时显式指定，默认自动探测私网 IP）")
	flag.IntVar(&advertisePort, "advertise-port", 0, "注册到 Master 的 gRPC 端口（容器映射到宿主机非 9090 时使用，0 表示同 -grpc-port）")
	flag.IntVar(&grpcPort, "grpc-port", 9090, "gRPC服务端口")
	flag.IntVar(&httpPort, "http-port", 8080, "HTTP服务端口 (Master模式)")
	flag.IntVar(&realtimePort, "realtime-port", 0, "实时报告服务器端口（0 表示取配置文件，未配置时为 8088）")
	flag.StringVar(&region, "region", "default", "节点区域标签")
	flag.IntVar(&recordPort, "record-port", 8899, "流量录制代理端口 (Master 模式，0 表示关闭)")
	flag.StringVar(&recordBind, "record-bind", "127.0.0.1", "录制代理监听地址（会解密 HTTPS，默认仅回环）")
	flag.IntVar(&mcpPort, "mcp-port", 0, "MCP HTTP 服务端口（0 关闭）；AI 通过 http://host:port/mcp 接入")
	flag.StringVar(&mcpBind, "mcp-bind", "127.0.0.1", "MCP HTTP 服务监听地址（无鉴权，默认仅回环）")
	flag.BoolVar(&mcpStdio, "mcp-stdio", false, "以 stdio 传输提供 MCP，供 Claude Code / Cursor / Claude Desktop 直接拉起")
	flag.StringVar(&runsDir, "runs-dir", "runs", "报告产物根目录；MCP 的报告分析工具从这里读 report.json")
	flag.BoolVar(&chatFake, "fake", false, "AI 会话使用进程内假模型（无需 API Key，用于演示与自测终端效果）")
	flag.StringVar(&chatWorkDir, "workdir", "", "AI 会话的文件读写与命令执行目录（默认当前目录，所有路径限制在其内）")

	// Slave 数量计算配置 (Master 模式)
	flag.IntVar(&workersPerSlave, "workers-per-slave", 100, "每个 Slave 承担的 Worker 数量 (默认100)")
	flag.IntVar(&minSlaveCount, "min-slave-count", 1, "最小需要的 Slave 数量 (默认1)")

	// Master 配置 (Master 模式)
	flag.DurationVar(&heartbeatInterval, "heartbeat-interval", 5*time.Second, "心跳间隔 (默认5s)")
	flag.DurationVar(&heartbeatTimeout, "heartbeat-timeout", 15*time.Second, "心跳超时 (默认15s)")
	flag.IntVar(&maxFailures, "max-failures", 3, "最大失败次数 (默认3)")
	flag.DurationVar(&tokenExpiration, "token-expiration", 24*time.Hour, "Token过期时间 (默认24h)")
	flag.StringVar(&tokenIssuer, "token-issuer", "go-stress-master", "Token签发者")
	flag.StringVar(&masterSecret, "master-secret", "go-stress-secret-key", "Master密钥")
}

func main() {
	// `go-stress plan -config x.yaml` 里的 flag 属于子命令，flag.Parse 遇到
	// 第一个非 flag 参数就会停下；先把子命令从参数列表里摘出去再解析
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "plan", "capacity", "chat", "ai", "snapshot", "eval", "tui", "watch", "models", "notify":
			subcommand = os.Args[1]
			os.Args = append([]string{os.Args[0]}, os.Args[2:]...)
		}
	}

	// 依赖库在 init 里注册的参数（如 -quickchecks）与压测无关，
	// 重建 FlagSet 后重新注册本项目参数，-h 里就只剩真正可用的那些
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	registerFlags()
	registerTuiFlags()
	registerRemoteFlags()

	flag.Parse()

	// 容器/K8s 部署通过环境变量注入配置（对应 deploy-pipeline 的 EXTRA_ENV_BLOCK）
	applyEnvDefaults()

	// stdio 模式下 stdout 是 MCP 协议通道，任何 banner/日志都不能混进去，
	// 因此必须在 initLogger 与 run 之前接管
	if mcpStdio {
		serveMCPStdio()
		return
	}

	// 初始化日志器
	initLogger()

	// 日志默认走 go-logger 的异步批量输出器，队列中的条目不刷写就会随进程消失
	// 退出路径因此一律走 run 的 return，不再用 os.Exit 直接终止；
	// 需要带退出码时在 return 之后统一刷写再退出
	stopProfiling := startProfiling()
	run()
	logger.Flush()
	// 显式收尾：下面的 os.Exit 会跳过 defer
	stopProfiling()

	if exitCode != 0 {
		os.Exit(exitCode)
	}
}

// run 执行主流程，正常结束时 return，以保证 main 中的日志刷写得以执行
func run() {
	// 预检与容量自测：只读动作，不进入压测主流程
	switch subcommand {
	case "plan":
		printBanner()
		runPlan()
		return
	case "capacity":
		printBanner()
		runCapacity()
		return
	case "snapshot":
		// 配置快照：批量改配置前留底，改坏了可 diff / restore
		runSnapshot()
		return
	case "eval":
		// 助手评测集：跑分、落盘与模型/提示词/工具变更前后的 A/B 对比
		runEval()
		return
	case "chat", "ai":
		runChatMode()
		return
	case "tui":
		runTUI()
		return
	case "watch":
		runWatch()
		return
	case "models":
		runModelsCLI()
		return
	case "notify":
		runNotifyCLI()
		return
	}

	// -fake 只对 AI 会话有意义：显式给出即视为「进 chat 看效果」
	if chatFake {
		runChatMode()
		return
	}

	// 处理子命令
	if len(os.Args) >= 2 {
		switch os.Args[1] {
		case "help", "-h", "--help":
			printBanner()
			printSimpleUsage()
			return
		case "variables", "vars", "-vars":
			printBanner()
			printVariablesHelp()
			return
		case "examples", "demo", "-demo":
			printBanner()
			printExamplesHelp()
			return
		case "version", "-v", "--version":
			printVersion()
			return
		}
	}

	// 如果没有任何参数，进入 AI 会话或显示简化帮助；环境变量已指定角色时继续启动
	if len(os.Args) == 1 && !envModeApplied {
		// 裸跑 go-stress：模型已配置就直接进 AI 会话（Claude Code 式入口）；
		// 没配则回落到用法说明，而不是把用户丢进一个只会报「未配置模型」的 REPL
		if chat.Configured(assistant.EffectiveSettings()) {
			runChatMode()
			return
		}
		printBanner()
		printSimpleUsage()
		return
	}

	// 打印banner
	printBanner()

	// -jmx-dump 只做转换不压测：导出是一次性的配置迁移动作，
	// 与真正发压混在一条命令里容易误触
	if jmxDump != "" {
		if err := dumpJMeterPlan(); err != nil {
			logger.Default.Fatalf("❌ 转换 JMeter 脚本失败: %v", err)
		}
		return
	}

	// -jmx-export 反方向：把 go-stress 配置导出成 .jmx，同样只转换不压测
	if jmxExport != "" {
		if err := exportJMeterPlan(); err != nil {
			logger.Default.Fatalf("❌ 导出 JMeter 脚本失败: %v", err)
		}
		return
	}

	// MCP 服务：给 AI 客户端提供配置 schema、校验、试跑、HAR 分析等工具
	if mcpPort > 0 {
		runMCPMode()
		return
	}

	// 根据运行模式选择执行路径
	switch mode {
	case ExportRunModeMaster:
		runMasterMode()
	case ExportRunModeSlave:
		runSlaveMode()
	case ExportRunModeControl:
		runControlMode()
	case ExportRunModeChat:
		runChatMode()
	default:
		runStandaloneMode()
	}
}

// buildConfigFromFlags 从命令行参数构建配置
func buildConfigFromFlags() *config.Config {
	cfg := config.DefaultConfig()

	cfg.Protocol = types.ProtocolType(protocol)
	cfg.Concurrency = concurrency
	cfg.Requests = requests
	cfg.URL = url
	cfg.Method = method
	cfg.Timeout = timeout
	cfg.Body = body
	// 按时长压测时清空请求数：两者并存时以时长为准，Worker 据 reqCount==0 判断
	if duration > 0 {
		cfg.Duration = duration
		cfg.Requests = 0
	}

	// DefaultConfig 已给出 Advanced，此处只覆盖本函数负责的几项
	if cfg.Advanced == nil {
		cfg.Advanced = &config.AdvancedConfig{}
	}
	cfg.Advanced.DisableTraceHeader = noTraceHeader
	cfg.Advanced.TargetQPS = targetQPS
	cfg.Advanced.RequestIDHeader = requestIDHeader
	if traceCapture != "" {
		cfg.Advanced.TraceCaptureHeaders = splitList(traceCapture)
	}

	// 解析Headers
	cfg.Headers = make(map[string]string)
	for _, h := range headers {
		parseHeader(h, cfg.Headers)
	}

	// HTTP配置
	if cfg.Protocol == ExportProtocolHTTP {
		cfg.HTTP = &config.HTTPConfig{
			HTTP2:           http2,
			KeepAlive:       keepalive,
			FollowRedirects: true,
			MaxConnsPerHost: 100,
		}
	}

	// gRPC配置
	if cfg.Protocol == ExportProtocolGRPC {
		cfg.GRPC = &config.GRPCConfig{
			UseReflection: grpcReflection,
			Service:       grpcService,
			Method:        grpcMethod,
			Metadata:      make(map[string]string),
		}
	}

	return cfg
}

// initLogger 初始化日志器
func initLogger() {
	log := logger.New()

	// 优先级：verbose > quiet > logLevel
	switch {
	case verbose:
		log = log.WithLevel(logger.DEBUG).WithShowCaller(true)
	case quiet:
		log = log.WithLevel(logger.ERROR)
	default:
		log = log.WithLevel(logLevel.Level)
	}

	// 配置输出：着色由 go-logger 按输出目标自动判定，落盘时无需再手动关闭
	if logFile != "" {
		log = log.WithOutput(logger.NewRotateWriter(logFile, 0, 0))
	}
	logger.SetDefault(log)
}

// parseHeader 解析请求头字符串
func parseHeader(header string, headers map[string]string) {
	for i := 0; i < len(header); i++ {
		if header[i] == ':' {
			key := header[:i]
			value := header[i+1:]
			// 去除前后空格
			for len(value) > 0 && value[0] == ' ' {
				value = value[1:]
			}
			headers[key] = value
			return
		}
	}
}
