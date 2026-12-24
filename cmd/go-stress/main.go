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
	"context"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"strconv"
	"strings"
	"time"

	gologger "github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/app/control"
	appserver "github.com/kamalyes/go-stress/internal/app/server"
	"github.com/kamalyes/go-stress/internal/app/worker"
	"github.com/kamalyes/go-stress/internal/assistant"
	"github.com/kamalyes/go-stress/internal/chat"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/infra/notify"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/kamalyes/go-stress/pkg/logger"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"gopkg.in/yaml.v3"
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
	flag.Var(&outputURLs, "out", "结果投递，可多次使用，如 kafka://broker:9092/topic?detail=failed")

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

// applyEnvDefaults 用环境变量兜底命令行参数
//
// 容器化部署（K8s Deployment / StressSlavePool CRD）通过 env 注入配置而非改写镜像
// 启动命令优先级：命令行 > 环境变量 > 默认值，因此只在 flag 未被显式指定
// （flagExplicitlySet）时才用 env 覆盖，本地命令行行为完全不受影响
func applyEnvDefaults() {
	// 运行模式：单镜像多角色（master/slave 共用一个镜像）的关键开关
	if v := os.Getenv("GO_STRESS_MODE"); v != "" && !flagExplicitlySet("mode") {
		switch types.RunMode(v) {
		case ExportRunModeMaster, ExportRunModeSlave, ExportRunModeStandaloneCLI, ExportRunModeStandaloneFile, ExportRunModeChat:
			_ = mode.Set(v)
			envModeApplied = true
		default:
			fmt.Fprintf(os.Stderr, "⚠️  忽略无效的 GO_STRESS_MODE=%q（支持: master/slave/cli/file/chat）\n", v)
		}
	}

	if v := os.Getenv("GO_STRESS_MASTER_ADDR"); v != "" && !flagExplicitlySet("master") {
		masterAddr = v
	}
	if v := os.Getenv("GO_STRESS_SLAVE_ID"); v != "" && !flagExplicitlySet("slave-id") {
		slaveID = v
	}
	if v := os.Getenv("GO_STRESS_SLAVE_IP"); v != "" && !flagExplicitlySet("slave-ip") {
		slaveIP = v
	}
	if v := envInt("GO_STRESS_SLAVE_ADVERTISE_PORT"); v != nil && !flagExplicitlySet("advertise-port") {
		advertisePort = *v
	}
	if v := envInt("GO_STRESS_GRPC_PORT"); v != nil && !flagExplicitlySet("grpc-port") {
		grpcPort = *v
	}
	if v := envInt("GO_STRESS_HTTP_PORT"); v != nil && !flagExplicitlySet("http-port") {
		httpPort = *v
	}
	if v := envInt("GO_STRESS_REALTIME_PORT"); v != nil && !flagExplicitlySet("realtime-port") {
		realtimePort = *v
	}
	// 录制代理：容器内默认监听回环，compose 需要显式改成 0.0.0.0 才能被宿主机访问
	if v := envInt("GO_STRESS_RECORD_PORT"); v != nil && !flagExplicitlySet("record-port") {
		recordPort = *v
	}
	if v := os.Getenv("GO_STRESS_RECORD_BIND"); v != "" && !flagExplicitlySet("record-bind") {
		recordBind = v
	}
	if v := os.Getenv("GO_STRESS_REGION"); v != "" && !flagExplicitlySet("region") {
		region = v
	}
	if v := envInt("GO_STRESS_MCP_PORT"); v != nil && !flagExplicitlySet("mcp-port") {
		mcpPort = *v
	}
	if v := os.Getenv("GO_STRESS_MCP_BIND"); v != "" && !flagExplicitlySet("mcp-bind") {
		mcpBind = v
	}
	if v := os.Getenv("GO_STRESS_RUNS_DIR"); v != "" && !flagExplicitlySet("runs-dir") {
		runsDir = v
	}
	// ,env=GO_STRESS_MASTER_SECRET
	// ↑ deploy-pipeline 密钥扫描标记：值经 K8s Secret 注入，主代码只读环境变量
	if v := os.Getenv("GO_STRESS_MASTER_SECRET"); v != "" && !flagExplicitlySet("master-secret") {
		masterSecret = v
	}
}

// envInt 读取整型环境变量，未设置或解析失败返回 nil
func envInt(key string) *int {
	v := os.Getenv(key)
	if v == "" {
		return nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		fmt.Fprintf(os.Stderr, "⚠️  忽略无效的环境变量 %s=%q: %v\n", key, v, err)
		return nil
	}
	return &n
}

// envIntOr 读取整型环境变量，未设置或非法时返回 def
func envIntOr(key string, def int) int {
	if v := envInt(key); v != nil {
		return *v
	}
	return def
}

// envBoolOr 读取布尔环境变量，未设置或非法时返回 def
func envBoolOr(key string, def bool) bool {
	switch os.Getenv(key) {
	case "true", "1", "yes", "TRUE", "True":
		return true
	case "false", "0", "no", "FALSE", "False":
		return false
	}
	return def
}

// resolveMasterWorkerID 解析 Master 的 Snowflake WorkerID（取值范围 0-31）
//
// 多 Master 部署时固定 workerID=1 会产生重复的任务 ID派生顺序：
//   - GO_STRESS_WORKER_ID 显式指定（ Helm/Deployment 静态分配时用）
//   - 否则从 POD_NAME 派生（K8s 副本名稳定且全局唯一，deploy-pipeline 模板已注入）
//   - 都没有则返回 0，由 NewMaster 兜底为 1（保持单机行为不变）
func resolveMasterWorkerID() int {
	if v := envInt("GO_STRESS_WORKER_ID"); v != nil {
		if *v >= 0 && *v <= 31 {
			return *v
		}
		fmt.Fprintf(os.Stderr, "⚠️  GO_STRESS_WORKER_ID=%d 超出 [0,31]，改用 POD_NAME 派生\n", *v)
	}
	if podName := os.Getenv("POD_NAME"); podName != "" {
		// fnv-1a 32位哈希折叠到 [0,31]，与 SnowflakeMaxWorkerID 对齐
		h := fnv.New32a()
		_, _ = h.Write([]byte(podName))
		return int(h.Sum32() % 32)
	}
	return 0
}

// flagExplicitlySet 判断某个命令行标志是否被用户显式指定过
//
// -c / -n / -timeout 都有非零默认值（1 / 1 / 30s），无法靠「值 > 0」区分
// 「用户要求并发 1」与「用户没提并发」而 -jmx / -curl / -config 自带这些参数，
// 把默认值当覆盖会把脚本里的并发 50 悄悄改成 1，压测结果完全不是脚本描述的那回事
// flag.Visit 只遍历显式设置过的标志，正是用来做这个区分的
func flagExplicitlySet(name string) bool {
	found := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}

// overrideConcurrency 返回用于覆盖文件配置的并发数，未显式指定时返回 0
func overrideConcurrency() uint64 {
	if flagExplicitlySet("c") {
		return concurrency
	}
	return 0
}

// overrideRequests 返回用于覆盖文件配置的请求数，未显式指定时返回 0
func overrideRequests() uint64 {
	if flagExplicitlySet("n") {
		return requests
	}
	return 0
}

// overrideStorage 返回用于覆盖文件配置的存储模式，未显式指定时返回空串
func overrideStorage() types.StorageMode {
	if flagExplicitlySet("storage") {
		return storageMode
	}
	return ""
}

// overrideDuration 返回用于覆盖文件配置的压测时长，未显式指定时返回 0
func overrideDuration() time.Duration {
	if flagExplicitlySet("duration") {
		return duration
	}
	return 0
}

// overrideTimeout 返回用于覆盖文件配置的超时，未显式指定时返回 0
func overrideTimeout() time.Duration {
	if flagExplicitlySet("timeout") {
		return timeout
	}
	return 0
}

// dumpJMeterPlan 把 .jmx 转换为 go-stress 原生 YAML 写到 jmxDump
//
// 导出的价值不只是省去手写：它让转换结果可读、可审、可改、可纳入版本管理
// 排查「为什么 JMeter 和 go-stress 的数字不一样」时，第一步就是看这份 YAML
func dumpJMeterPlan() error {
	if jmxFile == "" {
		return fmt.Errorf("-jmx-dump 需要同时用 -jmx 指定源脚本")
	}

	cfg, report, err := config.LoadJMeterPlan(jmxFile, jmxLossy)
	// 报告先打，无论转换成功与否
	if report != nil {
		fmt.Println()
		fmt.Print(report)
	}
	if err != nil {
		return err
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("序列化配置失败: %w", err)
	}

	header := fmt.Sprintf("# 由 go-stress 从 JMeter 脚本转换而来: %s\n"+
		"# 转换是有损的，务必对照上面的转换报告确认差异后再用于压测\n", jmxFile)
	if err := os.WriteFile(jmxDump, append([]byte(header), data...), 0o644); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", jmxDump, err)
	}

	fmt.Printf("\n✅ 已导出 go-stress 配置: %s\n", jmxDump)
	return nil
}

// exportJMeterPlan 把当前配置导出为 JMeter .jmx 脚本
//
// 与 -jmx-dump 互为反向：那边是 JMeter → go-stress，这边是 go-stress → JMeter
// 两个方向都是有损的，且丢失的内容不同，故都要把转换报告打出来
//
// 配置来源与压测时完全一致（-config / -curl / -jmx / 命令行参数），
// 这样「导出的脚本」与「真正会发的压力」出自同一份配置，不会各走各的
func exportJMeterPlan() error {
	cfg, err := resolveExportConfig()
	if err != nil {
		return err
	}

	data, report, err := config.ExportJMeterPlan(cfg)
	// 报告先打，无论导出成功与否
	if report != nil {
		fmt.Println()
		fmt.Print(report)
	}
	if err != nil {
		return err
	}
	if report != nil && report.HasFatal() && !jmxLossy {
		return fmt.Errorf("有 %d 处配置在 JMeter 里没有等价物且会改变施加的负载，"+
			"导出的脚本跑出来的不是同一个压力模型；"+
			"确认可接受差异后加 -jmx-allow-lossy 继续", len(report.FatalDrops()))
	}

	if err := os.WriteFile(jmxExport, data, 0o644); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", jmxExport, err)
	}

	fmt.Printf("\n✅ 已导出 JMeter 脚本: %s\n", jmxExport)
	return nil
}

// resolveExportConfig 取要导出的配置
//
// 复用压测时那套来源判定，而不是另起一套：导出与压测读同一份配置，
// 才谈得上「导出的脚本等价于这次压测」
func resolveExportConfig() (*config.Config, error) {
	switch {
	case jmxFile != "":
		cfg, report, err := config.LoadJMeterPlan(jmxFile, jmxLossy)
		if report != nil {
			fmt.Println()
			fmt.Print(report)
		}
		if err != nil {
			return nil, err
		}
		return cfg, nil
	case configFile != "":
		return config.NewLoader().WithLogger(logger.Default).LoadFromFile(configFile)
	case curlFile != "":
		data, err := os.ReadFile(curlFile)
		if err != nil {
			return nil, fmt.Errorf("读取 curl 文件失败: %w", err)
		}
		return config.NewCurlParser(string(data), logger.Default)
	case harFile != "":
		data, err := os.ReadFile(harFile)
		if err != nil {
			return nil, fmt.Errorf("读取 HAR 文件失败: %w", err)
		}
		return config.ParseHAR(data, logger.Default)
	default:
		if url == "" {
			return nil, fmt.Errorf("-jmx-export 需要配置来源：用 -config / -curl / -har / -jmx 指定，或至少给出 -url")
		}
		return buildConfigFromFlags(), nil
	}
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

// printBanner 打印启动banner
// 用 fmt 而非 logger：banner 是程序界面不是日志事件，走异步日志队列会被推到
// 后续 fmt 输出之后（顺序错乱），还会套上时间戳与 [INFO] 前缀
func printBanner() {
	fmt.Print(`
╔══════════════════════════════════════════════════════════╗
║                                                          ║
║     ⚡ Go Stress Testing Tool ⚡                        ║
║                                                          ║
║     🚀 高性能压测工具                                    ║
║     🔧 支持 HTTP / gRPC / WebSocket                      ║
║     ⚙️  基于 go-toolbox 工具库                           ║
║                                                          ║
╚══════════════════════════════════════════════════════════╝
`)
}

// printVersion 打印版本信息
func printVersion() {
	fmt.Printf("go-stress %s\n", buildVersion())
	fmt.Println("高性能 HTTP/gRPC/WebSocket 压测工具")
	fmt.Println("https://github.com/kamalyes/go-stress")
}

// version 可由 -ldflags "-X main.version=v1.2.3" 注入，留空则取构建信息
var version string

// buildVersion 返回当前二进制的版本描述
//
// 原先硬编码为 1.0.0，于是无论从哪个提交构建、用 go install 装的是哪个版本，
// 报出来的都是同一个号 —— 对使用者排查「我装的到底是哪一版」毫无帮助
//
// 取值顺序：ldflags 注入 > 模块版本（go install 会填成 tag 或伪版本）> VCS 修订号
func buildVersion() string {
	if version != "" {
		return version
	}

	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}

	v := info.Main.Version
	// 本地 go build 得到的是 "(devel)"，此时补上 VCS 信息才有区分度
	if v == "" || v == "(devel)" {
		v = "devel"
		var revision, modified string
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				revision = s.Value
			case "vcs.modified":
				modified = s.Value
			}
		}
		if revision != "" {
			if len(revision) > 12 {
				revision = revision[:12]
			}
			v += "+" + revision
			if modified == "true" {
				v += "-dirty"
			}
		}
	}
	return v
}

// printSimpleUsage 打印简化的使用说明
func printSimpleUsage() {
	printHeader("使用方法:")
	flag.Usage()

	fmt.Println("\n常用子命令:")
	fmt.Println("  go-stress               - 直接进入 AI 会话（模型已配置时；否则显示本帮助）")
	fmt.Println("  go-stress help          - 显示完整帮助信息")
	fmt.Println("  go-stress plan          - 预检：解析配置、校验目标连通性（不发压）")
	fmt.Println("  go-stress capacity      - 容量自测：测出本机单进程吞吐")
	fmt.Println("  go-stress chat          - 交互式 AI 会话：写用例、试跑、分析报告")
	fmt.Println("  go-stress chat -fake    - 用假模型跑一遍会话（无需 API Key，看终端效果）")
	fmt.Println("  go-stress tui           - 终端仪表盘：任务 / 计划 / 节点 / 通知 / 模型")
	fmt.Println("  go-stress watch         - 终端流式订阅 SSE，断线按 Last-Event-ID 续传")
	fmt.Println("  go-stress models        - 查看模型目录、Provider 与角色回退链")
	fmt.Println("  go-stress notify        - 查看通知中心（-notify-read-all 先全部标记已读）")
	fmt.Println("  go-stress variables     - 显示所有可用变量函数")
	fmt.Println("  go-stress examples      - 显示详细使用示例")
	fmt.Println("  go-stress version       - 显示版本信息")

	fmt.Println("\n快速开始:")
	fmt.Println("  # HTTP压测")
	fmt.Println("  go-stress -url https://example.com -c 10 -n 100")
	fmt.Println("")
	fmt.Println("  # 使用配置文件")
	fmt.Println("  go-stress -config config.yaml")
	fmt.Println("")
	fmt.Println("  # Master模式（等待Slave连接，通过Web界面提交任务）")
	fmt.Println("  go-stress -mode master -http-port 8080 -grpc-port 9090")
	fmt.Println("")
	fmt.Println("  # Slave模式（连接到Master）")
	fmt.Println("  go-stress -mode slave -master master-ip:9090 -grpc-port 9091 -region default")

	fmt.Println("\n💡 提示: 使用 'go-stress variables' 查看所有参数化变量")
	fmt.Println("💡 提示: 使用 'go-stress examples' 查看详细示例")
}

// printVariablesHelp 打印变量功能帮助
func printVariablesHelp() {
	resolver := config.NewVariableResolver()

	printHeader("变量功能说明:")
	fmt.Println("  支持在 URL、请求体、请求头中使用变量，使用 {{variable}} 或 {{function}} 语法")
	fmt.Println("")

	printHeader("基本用法:")
	printVariableExamples(resolver)

	printHeader("所有可用变量函数:")
	printAvailableFunctions(resolver)

	fmt.Println("\n💡 详细文档: docs/guides/variables.md")
}

// printExamplesHelp 打印示例帮助
func printExamplesHelp() {
	printHeader("基本示例:")
	printExamples()

	printHeader("配置文件示例 (config.yaml):")
	printConfigExample()

	fmt.Println("\n更多示例:")
	fmt.Println("  # 使用变量")
	fmt.Println("  go-stress -url 'https://api.example.com/user/{{seq}}' -c 10 -n 100")
	fmt.Println("")
	fmt.Println("  # 自定义请求头")
	fmt.Println("  go-stress -url https://api.example.com -H 'Authorization: Bearer token' -H 'X-Request-ID: {{randomUUID}}'")
	fmt.Println("")
	fmt.Println("  # 内存限制")
	fmt.Println("  go-stress -config config.yaml -max-memory 1GB")
	fmt.Println("")
	fmt.Println("  # 持久化存储")
	fmt.Println("  go-stress -config config.yaml -storage sqlite")
	fmt.Println("")
	fmt.Println("  # 分布式压测 (Master)")
	fmt.Println("  go-stress -mode master -http-port 8080 -grpc-port 9090 -config config.yaml")
	fmt.Println("")
	fmt.Println("  # 分布式压测 (Slave)")
	fmt.Println("  go-stress -mode slave -master localhost:9090 -region us-west")

	fmt.Println("\n💡 完整文档:")
	fmt.Println("  - 快速开始: docs/guides/getting-started.md")
	fmt.Println("  - 配置文件: docs/guides/config.md")
	fmt.Println("  - 命令参考: docs/guides/cli.md")
	fmt.Println("  - 分布式模式: docs/architecture/distributed.md")
	fmt.Println("  - 变量函数: docs/guides/variables.md")
}

func printHeader(title string) {
	fmt.Println("\n" + title)
}

func printExamples() {
	examples := []string{
		"# 简单HTTP压测",
		"go-stress -url https://example.com -c 10 -n 100",
		"",
		"# POST请求",
		"go-stress -url https://api.example.com/users -method POST -data '{\"name\":\"test\"}' -H \"Content-Type: application/json\" -c 5 -n 50",
		"",
		"# 使用配置文件",
		"go-stress -config config.yaml",
		"",
		"# 使用curl文件",
		"go-stress -curl requests.txt -c 10 -n 100",
		"",
		"# 自定义报告前缀",
		"go-stress -url https://example.com -c 10 -n 100 -report-prefix my-test",
		"",
		"# gRPC压测",
		"go-stress -protocol grpc -url localhost:50051 -grpc-reflection -grpc-service myservice -grpc-method MyMethod -c 5 -n 50",
		"",
		"# WebSocket压测",
		"go-stress -protocol websocket -url ws://localhost:8080/ws -body '{\"action\":\"ping\"}' -c 10 -n 100",
		"",
		"# 实时监控",
		"运行后自动打开浏览器查看实时报告（默认端口: 8088，可通过配置文件的 realtime_port 修改）",
		"测试完成后生成静态HTML报告: stress-report/<时间戳>/index.html",
	}
	for _, example := range examples {
		fmt.Println(example)
	}
}

func printVariableExamples(resolver *config.VariableResolver) {
	seqExample, _ := resolver.Resolve("{{seq}}")
	unixExample, _ := resolver.Resolve("{{unix}}")

	fmt.Println("  支持在 URL、请求体、请求头中使用变量，使用 {{variable}} 或 {{function}} 语法")
	fmt.Println("  go-stress -url 'https://api.example.com/user/{{seq}}' -c 10 -n 100")
	fmt.Printf("    实际示例: https://api.example.com/user/%s\n", seqExample)
	fmt.Println("  go-stress -data '{\"timestamp\": {{unix}}, \"id\": {{seq}}}' ...")
	fmt.Printf("    实际示例: {\"timestamp\": %s, \"id\": %s}\n", unixExample, seqExample)

	printRandomExamples(resolver)
	printEnvironmentExamples(resolver)
}

func printRandomExamples(resolver *config.VariableResolver) {
	randomStr, _ := resolver.Resolve("{{randomString 8}}")
	randomInt, _ := resolver.Resolve("{{randomInt 18 60}}")
	randomUUID, _ := resolver.Resolve("{{randomUUID}}")

	fmt.Println("  # 随机值")
	fmt.Println("  go-stress -data '{\"username\": \"user_{{randomString 8}}\", \"age\": {{randomInt 18 60}}}' ...")
	fmt.Printf("    实际示例: {\"username\": \"user_%s\", \"age\": %s}\n", randomStr, randomInt)
	fmt.Println("  go-stress -H 'X-Request-ID: {{randomUUID}}' ...")
	fmt.Printf("    实际示例: X-Request-ID: %s\n", randomUUID)
}

func printEnvironmentExamples(resolver *config.VariableResolver) {
	hostname, _ := resolver.Resolve("{{hostname}}")
	dateExample, _ := resolver.Resolve("{{date \"2006-01-02 15:04:05\"}}")

	fmt.Println("  # 环境变量和其他")
	fmt.Println("  go-stress -H 'X-Hostname: {{hostname}}' ...")
	fmt.Printf("    实际示例: X-Hostname: %s\n", hostname)
	fmt.Println("  go-stress -data '{\"date\": \"{{date \"2006-01-02 15:04:05\"}}\"}' ...")
	fmt.Printf("    实际示例: {\"date\": \"%s\"}\n", dateExample)
}

func printAvailableFunctions(resolver *config.VariableResolver) {
	// 生成示例
	seqExample, _ := resolver.Resolve("{{seq}}")
	unixExample, _ := resolver.Resolve("{{unix}}")
	unixNano, _ := resolver.Resolve("{{unixNano}}")
	timestamp, _ := resolver.Resolve("{{timestamp}}")
	dateEx, _ := resolver.Resolve("{{date \"2006-01-02\"}}")

	randomInt, _ := resolver.Resolve("{{randomInt 1 100}}")
	randomFloat, _ := resolver.Resolve("{{randomFloat 0.0 1.0}}")
	randomStr, _ := resolver.Resolve("{{randomString 10}}")
	randomAlpha, _ := resolver.Resolve("{{randomAlpha 8}}")
	randomNum, _ := resolver.Resolve("{{randomNumber 6}}")
	uuidEx, _ := resolver.Resolve("{{randomUUID}}")

	emailEx, _ := resolver.Resolve("{{randomEmail}}")
	phoneEx, _ := resolver.Resolve("{{randomPhone}}")
	ipEx, _ := resolver.Resolve("{{randomIP}}")
	macEx, _ := resolver.Resolve("{{randomMAC}}")

	nameEx, _ := resolver.Resolve("{{randomName}}")
	cityEx, _ := resolver.Resolve("{{randomCity}}")
	countryEx, _ := resolver.Resolve("{{randomCountry}}")
	dateRandEx, _ := resolver.Resolve("{{randomDate}}")
	timeEx, _ := resolver.Resolve("{{randomTime}}")
	priceEx, _ := resolver.Resolve("{{randomPrice 10 100}}")

	hostname, _ := resolver.Resolve("{{hostname}}")
	localIP, _ := resolver.Resolve("{{localIP}}")

	md5Ex, _ := resolver.Resolve("{{md5 \"test\"}}")
	sha1Ex, _ := resolver.Resolve("{{sha1 \"test\"}}")
	sha256Ex, _ := resolver.Resolve("{{sha256 \"test\"}}")

	base64Ex, _ := resolver.Resolve("{{base64 \"hello\"}}")
	urlEncodeEx, _ := resolver.Resolve("{{urlEncode \"a b c\"}}")

	upperEx, _ := resolver.Resolve("{{upper \"hello\"}}")
	lowerEx, _ := resolver.Resolve("{{lower \"HELLO\"}}")
	trimEx, _ := resolver.Resolve("{{trim \" hi \"}}")
	replaceEx, _ := resolver.Resolve("{{replace \"hello\" \"l\" \"L\"}}")
	substrEx, _ := resolver.Resolve("{{substr \"hello\" 0 2}}")

	addEx, _ := resolver.Resolve("{{add 1 2}}")
	subMathEx, _ := resolver.Resolve("{{sub 5 2}}")
	mulEx, _ := resolver.Resolve("{{mul 3 4}}")
	divEx, _ := resolver.Resolve("{{div 10 2}}")
	maxEx, _ := resolver.Resolve("{{max 5 10}}")
	minEx, _ := resolver.Resolve("{{min 5 10}}")

	printEx, _ := resolver.Resolve("{{print \"a\" \"b\" \"c\"}}")
	combineEx, _ := resolver.Resolve("{{md5 (print (seq) (unix))}}")

	base64DecEx, _ := resolver.Resolve("{{base64Decode \"aGVsbG8=\"}}")
	urlDecEx, _ := resolver.Resolve("{{urlDecode \"a+b+c\"}}")
	hexEncEx, _ := resolver.Resolve("{{hexEncode \"hello\"}}")
	hexDecEx, _ := resolver.Resolve("{{hexDecode \"68656c6c6f\"}}")
	idCardEx, _ := resolver.Resolve("{{randomIDCard}}")
	boolEx, _ := resolver.Resolve("{{randomBool}}")

	fmt.Println("  环境变量 & 主机:")
	fmt.Println("    {{env \"VAR_NAME\"}}           - 获取环境变量")
	fmt.Printf("    {{hostname}}                  - 主机名 (示例: %s)\n", hostname)
	fmt.Printf("    {{localIP}}                   - 本机IP (示例: %s)\n", localIP)

	fmt.Println("\n  序列 & 时间:")
	fmt.Printf("    {{seq}}                       - 自增序列号 (示例: %s)\n", seqExample)
	fmt.Printf("    {{unix}}                      - Unix时间戳/秒 (示例: %s)\n", unixExample)
	fmt.Printf("    {{unixNano}}                  - Unix纳秒时间戳 (示例: %s)\n", unixNano)
	fmt.Printf("    {{timestamp}}                 - Unix毫秒时间戳 (示例: %s)\n", timestamp)
	fmt.Printf("    {{date \"2006-01-02\"}}         - 格式化日期 (示例: %s)\n", dateEx)

	fmt.Println("\n  随机-基础:")
	fmt.Printf("    {{randomInt 1 100}}           - 随机整数 (示例: %s)\n", randomInt)
	fmt.Printf("    {{randomFloat 0.0 1.0}}       - 随机浮点数 (示例: %s)\n", randomFloat)
	fmt.Printf("    {{randomString 10}}           - 随机字符串 (示例: %s)\n", randomStr)
	fmt.Printf("    {{randomAlpha 8}}             - 随机字母 (示例: %s)\n", randomAlpha)
	fmt.Printf("    {{randomNumber 6}}            - 随机数字 (示例: %s)\n", randomNum)
	fmt.Printf("    {{randomUUID}}                - UUID (示例: %s)\n", uuidEx)
	fmt.Printf("    {{randomBool}}                - 随机布尔值 (示例: %s)\n", boolEx)

	fmt.Println("\n  随机-格式化:")
	fmt.Printf("    {{randomEmail}}               - 随机邮箱 (示例: %s)\n", emailEx)
	fmt.Printf("    {{randomPhone}}               - 随机手机号 (示例: %s)\n", phoneEx)
	fmt.Printf("    {{randomIP}}                  - 随机IP地址 (示例: %s)\n", ipEx)
	fmt.Printf("    {{randomMAC}}                 - 随机MAC地址 (示例: %s)\n", macEx)

	fmt.Println("\n  随机-业务场景:")
	fmt.Printf("    {{randomName}}                - 随机姓名 (示例: %s)\n", nameEx)
	fmt.Printf("    {{randomCity}}                - 随机城市 (示例: %s)\n", cityEx)
	fmt.Printf("    {{randomCountry}}             - 随机国家 (示例: %s)\n", countryEx)
	fmt.Printf("    {{randomDate}}                - 随机日期 (示例: %s)\n", dateRandEx)
	fmt.Printf("    {{randomTime}}                - 随机时间 (示例: %s)\n", timeEx)
	fmt.Printf("    {{randomPrice 10 100}}        - 随机价格 (示例: %s)\n", priceEx)
	fmt.Printf("    {{randomIDCard}}              - 随机身份证号 (示例: %s)\n", idCardEx)

	fmt.Println("\n  加密/哈希:")
	fmt.Printf("    {{md5 \"text\"}}               - MD5 (示例: %s)\n", md5Ex)
	fmt.Printf("    {{sha1 \"text\"}}              - SHA1 (示例: %s...)\n", sha1Ex[:16])
	fmt.Printf("    {{sha256 \"text\"}}            - SHA256 (示例: %s...)\n", sha256Ex[:16])

	fmt.Println("\n  编码/解码:")
	fmt.Printf("    {{base64 \"hello\"}}           - Base64编码 (示例: %s)\n", base64Ex)
	fmt.Printf("    {{base64Decode \"aGVsbG8=\"}}  - Base64解码 (示例: %s)\n", base64DecEx)
	fmt.Printf("    {{urlEncode \"a b c\"}}        - URL编码 (示例: %s)\n", urlEncodeEx)
	fmt.Printf("    {{urlDecode \"a+b+c\"}}        - URL解码 (示例: %s)\n", urlDecEx)
	fmt.Printf("    {{hexEncode \"hello\"}}        - 十六进制编码 (示例: %s)\n", hexEncEx)
	fmt.Printf("    {{hexDecode \"68656c6c6f\"}}   - 十六进制解码 (示例: %s)\n", hexDecEx)

	fmt.Println("\n  字符串操作:")
	fmt.Printf("    {{upper \"hello\"}}            - 转大写 (示例: %s)\n", upperEx)
	fmt.Printf("    {{lower \"HELLO\"}}            - 转小写 (示例: %s)\n", lowerEx)
	fmt.Printf("    {{trim \" hi \"}}              - 去除空格 (示例: %s)\n", trimEx)
	fmt.Printf("    {{replace \"hello\" \"l\" \"L\"}} - 字符串替换 (示例: %s)\n", replaceEx)
	fmt.Printf("    {{substr \"hello\" 0 2}}       - 截取子串 (示例: %s)\n", substrEx)

	fmt.Println("\n  数学运算:")
	fmt.Printf("    {{add 1 2}}                   - 加法 (示例: %s)\n", addEx)
	fmt.Printf("    {{sub 5 2}}                   - 减法 (示例: %s)\n", subMathEx)
	fmt.Printf("    {{mul 3 4}}                   - 乘法 (示例: %s)\n", mulEx)
	fmt.Printf("    {{div 10 2}}                  - 除法 (示例: %s)\n", divEx)
	fmt.Printf("    {{max 5 10}}                  - 最大值 (示例: %s)\n", maxEx)
	fmt.Printf("    {{min 5 10}}                  - 最小值 (示例: %s)\n", minEx)

	fmt.Println("\n  组合函数:")
	fmt.Printf("    {{print \"a\" \"b\" \"c\"}}       - 拼接字符串 (示例: %s)\n", printEx)
	fmt.Printf("    {{md5 (print (seq) (unix))}}  - 组合使用 (示例: %s)\n", combineEx)

	fmt.Println("\n  💡 更多函数请参考文档: docs/guides/variables.md")
}

func printConfigExample() {
	fmt.Println("protocol: http")
	fmt.Println("url: https://api.example.com/users")
	fmt.Println("method: POST")
	fmt.Println("concurrency: 10")
	fmt.Println("requests: 100")
	fmt.Println("headers:")
	fmt.Println("  Content-Type: application/json")
	fmt.Println("  X-Request-ID: \"{{randomUUID}}\"")
	fmt.Println("  X-Trace-ID: \"{{md5 (print (seq) (timestamp))}}\"")
	fmt.Println("  Authorization: \"Bearer {{env \"API_TOKEN\"}}\"")
	fmt.Println("body: |")
	fmt.Println("  {")
	fmt.Println("    \"id\": {{seq}},")
	fmt.Println("    \"username\": \"user_{{randomString 8}}\",")
	fmt.Println("    \"email\": \"{{randomEmail}}\",")
	fmt.Println("    \"phone\": \"{{randomPhone}}\",")
	fmt.Println("    \"timestamp\": {{timestamp}},")
	fmt.Println("    \"client_ip\": \"{{randomIP}}\",")
	fmt.Println("    \"token\": \"{{base64 (randomString 16)}}\"")
	fmt.Println("  }")
}

// runMCPMode 启动 MCP HTTP 服务
//
// 与压测模式互斥：MCP 是一个常驻服务，由 AI 客户端按需调用工具，
// 不在启动时加载或执行任何配置
func runMCPMode() {
	server := mcp.NewServer(logger.Default, buildVersion())
	server.SetRunsDir(runsDir)
	server.SetWorkDir(chatWorkDir)
	logger.Default.InfoKV("🧠 MCP 模式", "addr", fmt.Sprintf("%s:%d", mcpBind, mcpPort),
		"runs_dir", runsDir, "work_dir", server.WorkDir())
	if err := server.Serve(mcpBind, mcpPort); err != nil {
		logger.Default.Fatalf("❌ MCP 服务失败: %v", err)
	}
}

// serveMCPStdio 以 stdio 传输提供 MCP
//
// 外部 AI 客户端（Claude Code / Cursor / Claude Desktop）把本进程当作子进程拉起，
// 通过标准输入输出调用工具；日志一律写 stderr，避免污染协议流
func serveMCPStdio() {
	server := mcp.NewServer(gologger.NewEmptyLogger(), buildVersion())
	server.SetRunsDir(runsDir)
	server.SetWorkDir(chatWorkDir)
	if err := server.ServeStdio(context.Background(), os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "❌ MCP stdio 服务失败:", err)
		os.Exit(1)
	}
}

// runChatMode 交互式 AI 会话
//
// 终端里直接写用例、试跑、读报告；模型配置与 MCP / Web 助手共用同一份
// （环境变量或 Web 面板保存的文件），不必为 CLI 单独配一遍
func runChatMode() {
	opts := chat.Options{
		Version:  buildVersion(),
		RunsDir:  runsDir,
		Settings: assistant.SettingsFromEnv(),
		Fake:     chatFake,
		WorkDir:  chatWorkDir,
	}
	if err := chat.Run(opts); err != nil {
		logger.Default.Fatalf("❌ %v", err)
	}
}

// runMasterMode 运行 Master 模式
func runMasterMode() {
	// 通知中心默认落盘到 ~/.go-stress/notifications.json，可用 GO_STRESS_NOTIFY_FILE 覆盖
	notifyPath := os.Getenv("GO_STRESS_NOTIFY_FILE")
	if notifyPath == "" {
		if home, err := os.UserHomeDir(); err == nil {
			notifyPath = filepath.Join(home, ".go-stress", "notifications.json")
		}
	}
	if notifyPath != "" {
		if err := notify.EnablePersistence(notifyPath); err != nil {
			logger.Default.Errorf("❌ 启用通知持久化失败: %v", err)
		}
	}
	// 判断是否有任务配置
	opts := appserver.MasterOptions{
		GRPCPort:          grpcPort,
		HTTPPort:          httpPort,
		Logger:            logger.Default,
		WorkersPerSlave:   workersPerSlave,
		MinSlaveCount:     minSlaveCount,
		HeartbeatInterval: heartbeatInterval,
		HeartbeatTimeout:  heartbeatTimeout,
		MaxFailures:       maxFailures,
		TokenExpiration:   tokenExpiration,
		TokenIssuer:       tokenIssuer,
		Secret:            masterSecret,
		// 多副本部署时按 Pod 派生，避免各副本生成重复的 Snowflake ID
		WorkerID: resolveMasterWorkerID(),

		// 报告产物与访问控制（容器部署经 env 注入）
		ArtifactDir:     envStrOr("GO_STRESS_ARTIFACT_DIR", "runs"),
		DatabaseURL:     os.Getenv("GO_STRESS_DATABASE_URL"),
		ReportRetention: envDurationOr("GO_STRESS_REPORT_RETENTION", 7*24*time.Hour),
		APIToken:        os.Getenv("GO_STRESS_API_TOKEN"),
		APIStrict:       envBoolOr("GO_STRESS_API_STRICT", false),
		CORSOrigins:     splitList(os.Getenv("GO_STRESS_CORS_ORIGINS")),
		OutputURL:       os.Getenv("GO_STRESS_OUTPUT"),
		RecordPort:      recordPort,
		RecordBind:      recordBind,
		Version:         buildVersion(),
	}

	if err := appserver.RunMaster(opts); err != nil {
		logger.Default.Fatalf("❌ 运行 Master 失败: %v", err)
	}
}

// envStrOr 读取字符串环境变量，未设置时返回默认值
func envStrOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// runControlMode 启动 HTTP / SSE 边缘
//
// control 与 master 分成两个进程：master 只回 RPC 并持有状态，control 只管
// 浏览器协议。同一份二进制加 GO_STRESS_MODE=control 就能单独起边缘，
// 也可以直接用 cmd/go-stress-control 那个只含边缘的精简二进制。
//
// [EN] Starts the HTTP / SSE edge. control and master are separate processes: master only answers RPC
// [EN] and owns state while control owns the browser protocols. This binary can run the edge alone with
// [EN] GO_STRESS_MODE=control, or use the smaller cmd/go-stress-control binary.
func runControlMode() {
	masterAddr := os.Getenv("GO_STRESS_CONTROL_MASTER_ADDR")
	if masterAddr == "" {
		masterAddr = fmt.Sprintf("127.0.0.1:%d", grpcPort)
	}

	opts := control.Options{
		MasterAddr: masterAddr,
		HTTPPort:   httpPort,
		Logger:     logger.Default,
	}
	if err := control.Run(opts); err != nil {
		logger.Default.Fatalf("❌ 运行 control 失败: %v", err)
	}
}

// envDurationOr 读取时长环境变量（如 72h / 30m），非法时沿用默认值
func envDurationOr(key string, def time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
		fmt.Fprintf(os.Stderr, "⚠️  忽略无效的环境变量 %s=%q（示例: 72h）\n", key, v)
	}
	return def
}

// runSlaveMode 运行 Slave 模式
func runSlaveMode() {
	opts := worker.SlaveOptions{
		SlaveID:       slaveID,
		MasterAddr:    masterAddr,
		GRPCPort:      grpcPort,
		RealtimePort:  realtimePort,
		AdvertiseIP:   slaveIP,
		AdvertisePort: advertisePort,
		Region:        region,
		// K8s 下由 CRD/Deployment 通过 GO_STRESS_MAX_CONCURRENCY 控制单 Slave 容量
		MaxConcurrency: envIntOr("GO_STRESS_MAX_CONCURRENCY", 5),
		CanReuse:       true,
		// 主备切换窗口内任务会沦为"孤儿"，开启后失联超阈值即中止（详见 docs/architecture/distributed.md）
		AbortOnMasterLost: envBoolOr("GO_STRESS_ABORT_ON_MASTER_LOST", false),
		Logger:            logger.Default,
	}
	if err := worker.RunSlave(opts); err != nil {
		logger.Default.Fatalf("❌ 运行 Slave 失败: %v", err)
	}
}

// runStandaloneMode 运行独立模式
func runStandaloneMode() {
	opts := appserver.StandaloneOptions{
		ConfigFile: configFile,
		CurlFile:   curlFile,
		HARFile:    harFile,
		// 这三项只在用户显式指定时才有值，用于覆盖文件/脚本里的同名配置；
		// 传默认值会把脚本里的并发悄悄改掉，详见 flagExplicitlySet
		Concurrency: overrideConcurrency(),
		Requests:    overrideRequests(),
		Timeout:     overrideTimeout(),
		Duration:    overrideDuration(),
		// 实时报告端口：单机与 Slave 都能用，0 表示取配置文件/默认 8088
		RealtimePort: realtimePort,
		Environment:  environment,
		// 只在显式 -storage 时覆盖配置文件里的 storage，理由同 -c / -n
		StorageMode:  overrideStorage(),
		ReportPrefix: reportPrefix,
		BaselinePath: baselinePath,
		MaxMemory:    maxMemory,
		Logger:       logger.Default,
		ConfigFunc:   buildConfigFromFlags,
		JMXFile:      jmxFile,
		JMXLossy:     jmxLossy,
		NoReport:     noReport,
		NoPrint:      noPrint,
		NoWait:       noWait,
		OutputURLs:   outputURLs,
	}
	if err := appserver.RunStandalone(opts); err != nil {
		// 达标线未通过属于「压测完成但结果不合格」，与执行失败区分退出码
		if errors.Is(err, statistics.ErrThresholdFailed) {
			logger.Default.Errorf("❌ 压测未达标: %v", err)
			exitCode = exitThresholdFailed
			return
		}
		logger.Default.Fatalf("❌ 运行 Standalone 失败: %v", err)
	}
}

// splitList 拆分逗号分隔的命令行取值，去空白并丢弃空项
func splitList(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
