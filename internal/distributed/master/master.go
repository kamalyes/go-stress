/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 10:00:00
 * @FilePath: \go-stress\distributed\master\master.go
 * @Description: Master 主控制器
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	pb "github.com/kamalyes/go-stress/apis"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	controlpb "github.com/kamalyes/go-stress/apis/control"
	configpkg "github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/constants"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/pkg/output"
	_ "github.com/kamalyes/go-stress/pkg/output/all"
	"github.com/kamalyes/go-toolbox/pkg/idgen"
	"github.com/kamalyes/go-toolbox/pkg/mathx"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
)

// MasterStats Master 统计信息（导出结构体）
// Master 只负责分发任务，不维护任务完成/失败状态
type MasterStats struct {
	Running      bool      `json:"running"`       // Master 是否运行中
	SlaveCount   int       `json:"slave_count"`   // Slave 数量
	TaskPending  int       `json:"task_pending"`  // 待执行任务数（来自 TaskQueue）
	TaskRunning  int       `json:"task_running"`  // 运行中任务数（来自 TaskQueue）
	TaskStopped  int       `json:"task_stopped"`  // 已停止任务数（来自 TaskQueue）
	TaskComplete int       `json:"task_complete"` // 已完成任务数（来自 Slave 报告）
	TaskFailed   int       `json:"task_failed"`   // 失败任务数（来自 Slave 报告）
	Timestamp    time.Time `json:"timestamp"`     // 统计时间戳
}

// Master Master 节点主控制器
type Master struct {
	config    *common.MasterConfig
	slavePool *SlavePool
	taskQueue *TaskQueue
	collector *StatsCollector
	// runRecorder 运行记录端口：由装配层注入运行记录领域实现，master 不持有业务存储
	// [EN] Run record port injected by the assembly layer; master owns no business storage
	runRecorder RunRecorder
	// secretApplier 凭证注入端口：由装配层注入凭证领域实现
	// [EN] Secret injection port injected by the assembly layer
	secretApplier SecretApplier
	connKey       []byte // 连接信息加解密密钥（落盘与下发共用）
	outputSink    output.Sink
	grpcServer    *grpc.Server
	// controlService 控制面 RPC 实现，由装配层注入；master 自己不实现任何控制面接口
	// [EN] The control-plane RPC implementation injected by the assembly layer; master implements none itself
	controlService controlpb.ControlServiceServer
	// recordService 录制 RPC 实现，由装配层注入，供 control 边缘统一代理
	// [EN] The recording RPC implementation injected by the assembly layer for the control edge to proxy
	recordService consolepb.RecordServiceServer
	slaveClients  *syncx.Map[string, *slaveConn] // slave_id -> 连接（带拨号地址，地址变化时重建）
	abortJudge    AbortJudge                     // 阈值熔断判定（未注入时不巡检）
	idGenerator   *idgen.SnowflakeGenerator      // ID 生成器
	logger        logger.ILogger
	running       *syncx.Bool // 使用 syncx.Bool
	cancelFunc    context.CancelFunc
	// completionMu 保护多节点任务的完成等待登记：先上报的 Slave 不能代表整个任务结束
	// [EN] Guards multi-slave completion tracking so the first reporting slave cannot end the task alone.
	completionMu sync.Mutex
	completions  map[string]*taskCompletion
}

// NewMaster 创建 Master 实例
func NewMaster(config *common.MasterConfig, log logger.ILogger) (*Master, error) {
	if config == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}

	// 使用 mathx 工具函数对配置做兜底处理
	config.HeartbeatInterval = mathx.IfEmpty(config.HeartbeatInterval, 5*time.Second)
	config.HeartbeatTimeout = mathx.IfEmpty(config.HeartbeatTimeout, 15*time.Second)
	config.MaxFailures = mathx.IfNotZero(config.MaxFailures, 3)
	config.Secret = mathx.IfEmpty(config.Secret, "go-stress-secret-key")
	config.TokenExpiration = mathx.IfEmpty(config.TokenExpiration, 24*time.Hour)
	config.TokenIssuer = mathx.IfEmpty(config.TokenIssuer, constants.DefaultTokenIssuer)
	config.WorkersPerSlave = mathx.IfNotZero(config.WorkersPerSlave, 100)
	config.MinSlaveCount = mathx.IfNotZero(config.MinSlaveCount, 1)

	// WorkerID 0 视为未设置兜底为 1（旧版固定值），保持单机部署行为不变；
	// 多 Master 部署时各副本通过该字段区分，避免 Snowflake ID 冲突
	if config.WorkerID == 0 {
		config.WorkerID = 1
	}

	// 报告产物默认落当前工作目录下的 runs/：压缩包里自带报告是「压完能发链接」
	// 的前提，容器里由 GO_STRESS_ARTIFACT_DIR 指到挂载卷
	if config.ArtifactDir == "" {
		config.ArtifactDir = constants.DefaultArtifactDir
	}

	// 创建 Slave 选择器
	selector := GetSelector(common.SelectStrategyLeastLoaded, nil)

	// 创建任务分片器
	splitter := GetSplitter(common.SplitStrategyEqual)

	// 连接信息加密密钥：公共数据源落盘、任务配置下发都以它为密钥
	//
	// 未显式配置时用内置口令，只防明文与顺手 grep；生产环境用
	// GO_STRESS_CONN_KEY 注入，且 Master 与 Slave 必须配置同一个值
	connKey := configpkg.ConnectionKey()
	if !configpkg.ConnectionSecretFromEnv() {
		log.Warn("⚠️  未设置 GO_STRESS_CONN_KEY，连接信息将使用内置口令加密；生产环境请通过环境变量注入（Master 与 Slave 需一致）")
	}

	// 业务存储、数据库与仓储由装配层创建并注入窄端口；master 只负责调度与 gRPC
	// [EN] Business stores, database and repositories are created and injected by the assembly layer;
	// [EN] master owns scheduling and gRPC only.
	master := &Master{
		config:       config,
		connKey:      connKey,
		slavePool:    NewSlavePool(selector, config.HeartbeatInterval, config.HeartbeatTimeout, config.MaxFailures, log),
		taskQueue:    NewTaskQueue(splitter, log),
		collector:    NewStatsCollector(1000, log),
		slaveClients: syncx.NewMap[string, *slaveConn](),
		idGenerator:  idgen.NewSnowflakeGenerator(int64(config.WorkerID), 1),
		running:      syncx.NewBool(false),
		logger:       log,
	}

	// Slave 故障回调：对受影响的运行中任务做失败闭环（详见 failover.go）
	master.slavePool.SetOnSlaveFailure(master.handleSlaveFailure)

	// 结果投递：Master 只投窗口聚合；明细由各 Slave 按任务配置自行投递
	if config.OutputURL != "" {
		oc, err := configpkg.ParseOutputURL(config.OutputURL)
		if err != nil {
			log.WarnKV("忽略无效的结果投递地址", "output", config.OutputURL, "error", err)
		} else if sink, err := output.Open([]configpkg.OutputConfig{*oc}, log); err != nil {
			log.WarnKV("结果投递初始化失败，压测继续", "error", err)
		} else {
			master.outputSink = sink
			// 窗口取聚合后的节点累计值，与单机窗口同一口径
			master.collector.onCumulative = func(st *pb.SlaveStats) {
				_ = output.EmitWindow(context.Background(), sink, st.TaskId, st.SlaveId,
					"master", output.WindowFromSlaveStats(st))
			}
			log.InfoKV("📤 Master 结果投递已启用", "sink", sink.Name())
		}
	}

	return master, nil
}

// Start 启动 Master 服务
func (m *Master) Start(ctx context.Context) error {
	if !m.running.CAS(false, true) {
		return fmt.Errorf("master is already running")
	}

	// 创建可取消的上下文
	ctx, cancel := context.WithCancel(ctx)
	m.cancelFunc = cancel

	// rollback 启动失败时回滚 running 标志，否则一次失败后
	// Master 实例永远无法再次 Start
	rollback := func() {
		cancel()
		m.running.Store(false)
	}

	// 启动各个组件
	go m.slavePool.StartHealthCheck(ctx)
	go m.collector.Start(ctx)
	go m.taskQueue.StartCleaner(ctx, 10*time.Minute, 1*time.Hour)
	go m.startRunCleanup(ctx)
	go m.startAbortWatch(ctx)

	// 启动 gRPC 服务器
	if err := m.startGRPCServer(); err != nil {
		rollback()
		return fmt.Errorf("failed to start gRPC server: %w", err)
	}

	// HTTP 管理端由装配层启动：master 只管调度与 gRPC，传输层在 internal/app/server
	// [EN] The HTTP console is started by the assembly layer; master owns scheduling and gRPC only.

	m.logger.InfoKV("Master started successfully",
		"grpc_port", m.config.GRPCPort,
		"http_port", m.config.HTTPPort)

	return nil
}

// Stop 停止 Master 服务
func (m *Master) Stop() error {
	if !m.running.CAS(true, false) {
		return fmt.Errorf("master is not running")
	}

	m.logger.Info("Stopping master...")

	// 停止所有组件
	if m.cancelFunc != nil {
		m.cancelFunc()
	}

	// 停止 gRPC 服务器
	if m.grpcServer != nil {
		m.grpcServer.GracefulStop()
	}

	// 排空结果投递，避免关停时丢掉最后的窗口
	if m.outputSink != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := m.outputSink.Close(closeCtx); err != nil {
			m.logger.WarnKV("排空结果投递失败", "error", err)
		}
		cancel()
	}

	m.logger.Info("Master stopped")
	return nil
}

// SetControlService 注入控制面 RPC 实现
//
// 实现在 internal/control，master 只负责把它注册到 gRPC 服务器；
// 这样控制面业务与分布式调度互不依赖，也不会再把两套代码混在一个包里。
//
// [EN] Injects the control-plane RPC implementation. The implementation lives in internal/control and
// [EN] master only registers it, so the control plane and distributed scheduling no longer mix.
func (m *Master) SetControlService(service controlpb.ControlServiceServer) {
	m.controlService = service
}

// SetRecordService 注入录制 RPC 实现
//
// master 只负责把实现注册到 gRPC 服务器，录制代理本身与领域规则都在装配层注入的服务里。
//
// [EN] Injects the recording RPC implementation; master only registers it on the gRPC server.
func (m *Master) SetRecordService(service consolepb.RecordServiceServer) {
	m.recordService = service
}

// startGRPCServer 启动 gRPC 服务器
func (m *Master) startGRPCServer() error {
	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", m.config.GRPCPort))
	if err != nil {
		return fmt.Errorf("failed to listen: %w", err)
	}

	// 创建 gRPC 服务器
	m.grpcServer = grpc.NewServer(grpc.StatsHandler(otelgrpc.NewServerHandler()))

	// 注册服务
	masterService := NewMasterServiceServer(m, m.logger)
	pb.RegisterMasterServiceServer(m.grpcServer, masterService)

	// control 边缘的调用入口：HTTP/SSE 全部由 control 承担，master 只回 RPC
	// [EN] The entry control calls: HTTP/SSE live in control, master only answers RPC
	if m.controlService != nil {
		controlpb.RegisterControlServiceServer(m.grpcServer, m.controlService)
	}
	if m.recordService != nil {
		consolepb.RegisterRecordServiceServer(m.grpcServer, m.recordService)
	}

	// 启动服务器
	go func() {
		m.logger.InfoKV("gRPC server listening", "port", m.config.GRPCPort)
		if err := m.grpcServer.Serve(lis); err != nil {
			m.logger.ErrorKV("gRPC server error", "error", err)
		}
	}()

	return nil
}

// GetSlavePool 获取 Slave 池
func (m *Master) GetSlavePool() *SlavePool {
	return m.slavePool
}

// GetTaskQueue 获取任务队列
func (m *Master) GetTaskQueue() *TaskQueue {
	return m.taskQueue
}

// FailCompletedTask 汇总达标线未通过时把已完成任务改判失败
func (m *Master) FailCompletedTask(taskID, reason string) (*pb.Task, bool) {
	return m.taskQueue.FailCompleted(taskID, reason)
}

// GetCollector 获取统计收集器
func (m *Master) GetCollector() *StatsCollector {
	return m.collector
}

// OutputSink 返回结果投递适配器，未启用时为 nil
func (m *Master) OutputSink() output.Sink {
	return m.outputSink
}

// ConnKey 返回连接信息加解密密钥
func (m *Master) ConnKey() []byte {
	return m.connKey
}

// Config 返回 Master 配置（HTTP 层用于鉴权 / CORS 判定）
func (m *Master) Config() *common.MasterConfig {
	return m.config
}

// GetStats 获取系统状态
// 任务队列状态（Pending/Running/Stopped）来自 TaskQueue
// 任务完成/失败状态来自 StatsCollector（Slave 报告）
func (m *Master) GetStats() *MasterStats {
	queueStats := m.taskQueue.Stats()
	collectorStats := m.collector.GetStats() // 获取收集器的统计信息

	return &MasterStats{
		Running:      m.running.Load(),
		SlaveCount:   m.slavePool.Count(),
		TaskPending:  queueStats.Pending,
		TaskRunning:  queueStats.Running,
		TaskStopped:  queueStats.Stopped,
		TaskComplete: collectorStats.Complete, // 从收集器获取完成数
		TaskFailed:   collectorStats.Failed,   // 从收集器获取失败数
		Timestamp:    time.Now(),
	}
}
