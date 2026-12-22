/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 10:00:00
 * @FilePath: \go-stress\distributed\slave\slave.go
 * @Description: Slave 节点实现
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package slave

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-logger"
	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/pkg/executor"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/storage"
	"github.com/kamalyes/go-toolbox/pkg/netx"
	"github.com/kamalyes/go-toolbox/pkg/osx"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/proto"
)

// masterLostAbortThreshold 心跳连续失败多少个周期后判定 Master 失联
// 3×5s=15s，与默认 Lease 有效期对齐：主备切换在 Lease 过期后完成，
// 任务不会长时间脱离控制面裸跑
const masterLostAbortThreshold = 3

// Slave Slave 节点 - 使用 syncx 模块重构
type Slave struct {
	config       *common.SlaveConfig
	info         *pb.SlaveInfo
	collector    *statistics.Collector // 持久化 Collector，用于查询历史数据
	statsBuffer  *StatsBuffer
	monitor      *ResourceMonitor
	grpcServer   *grpc.Server
	masterClient pb.MasterServiceClient
	masterConn   *grpc.ClientConn
	logger       logger.ILogger
	// running Slave 生命周期标志（Start/Stop 幂等保护）
	running *syncx.Bool // 使用 syncx.Bool
	// cancelFunc Slave 自身生命周期的取消函数（由 Start 设置，Stop 调用）
	cancelFunc context.CancelFunc
	// taskMu 保护任务生命周期字段：currentTaskID / info.State / taskCancel
	// ExecuteTask 是 gRPC 并发入口，心跳协程也会读 currentTaskID，
	// 原先裸读写存在 check-then-act 竞态：两个并发派发可同时通过
	// "已在执行任务" 检查，导致状态互相覆盖
	taskMu syncx.Locker
	// currentTaskID 当前执行中的任务 ID（空串表示空闲）
	currentTaskID string
	// taskCancel 当前任务的取消函数
	// ⚠️ 与 cancelFunc 严格分离：旧实现在 ExecuteTask 里复用 cancelFunc
	// 字段，Stop 时误杀的是任务 context，Slave 生命周期 context 反而泄漏
	taskCancel    context.CancelFunc
	heartbeatTask *syncx.PeriodicTaskManager // 使用 syncx.PeriodicTask 管理心跳
	// heartbeatFails 心跳连续失败计数（Master 失联检测）
	heartbeatFails atomic.Int32
}

// NewSlave 创建 Slave 实例
func NewSlave(config *common.SlaveConfig, log logger.ILogger) (*Slave, error) {
	if config == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}

	// 获取主机信息
	hostname := osx.SafeGetHostName()
	localIP, err := netx.GetPrivateIP()
	if err != nil {
		localIP = "127.0.0.1"
	}
	// 显式指定的注册 IP 优先：多网卡 / NAT / 本机防火墙场景下自动探测值可能不可达
	if config.AdvertiseIP != "" {
		localIP = config.AdvertiseIP
	}

	// 注册端口默认等于监听端口；容器做了端口映射时由 AdvertisePort 指向映射后的端口
	advertisePort := config.GRPCPort
	if config.AdvertisePort > 0 {
		advertisePort = config.AdvertisePort
	}

	info := &pb.SlaveInfo{
		Id:           config.SlaveID,
		Hostname:     hostname,
		Ip:           localIP,
		GrpcPort:     advertisePort,
		RealtimePort: int32(config.RealtimePort), // 实时报告服务器端口
		CpuCores:     int32(runtime.NumCPU()),
		Memory:       getMemorySize(),
		Version:      "1.0.0",
		Region:       config.Region,
		Labels:       config.Labels,
		State:        pb.AgentState_AGENT_STATE_IDLE,
	}

	slave := &Slave{
		config:        config,
		info:          info,
		collector:     statistics.NewCollector(storage.NewMemoryStorage(config.SlaveID, log), log), // 使用内存存储
		statsBuffer:   NewStatsBuffer(config.SlaveID, config.ReportBuffer, log),
		monitor:       NewResourceMonitor(log, 5*time.Second),
		logger:        log,
		running:       syncx.NewBool(false),
		taskMu:        syncx.NewLock(),
		heartbeatTask: syncx.NewPeriodicTaskManager(),
	}

	return slave, nil
}

// Start 启动 Slave 服务
func (s *Slave) Start(ctx context.Context) error {
	if !s.running.CAS(false, true) {
		return fmt.Errorf("slave is already running")
	}

	// 创建可取消的上下文
	ctx, cancel := context.WithCancel(ctx)
	s.cancelFunc = cancel

	// rollback CAS 失败时回滚 running 标志，否则一次启动失败后
	// Slave 实例永远无法再次 Start（旧实现遗留的坑）
	rollback := func() {
		cancel()
		s.running.Store(false)
	}

	// 连接到 Master
	if err := s.connectToMaster(); err != nil {
		rollback()
		return fmt.Errorf("failed to connect to master: %w", err)
	}

	// 注册到 Master
	if err := s.register(); err != nil {
		rollback()
		return fmt.Errorf("failed to register to master: %w", err)
	}

	// 启动心跳 - 使用 syncx.PeriodicTask
	s.startHeartbeat(ctx)

	// 启动统计上报
	s.statsBuffer.SetMasterClient(s.masterClient)
	go s.statsBuffer.Start(ctx)

	// 启动资源监控
	if s.config.ResourceMonitor && s.monitor != nil {
		go s.monitor.Start(ctx)
	}

	// 启动 gRPC 服务器
	if err := s.startGRPCServer(); err != nil {
		rollback()
		return fmt.Errorf("failed to start gRPC server: %w", err)
	}

	s.logger.InfoContextKV(ctx, "Slave started successfully",
		"slave_id", s.info.Id,
		"master_addr", s.config.MasterAddr)

	return nil
}

// Stop 停止 Slave 服务
func (s *Slave) Stop() error {
	if !s.running.CAS(true, false) {
		return fmt.Errorf("slave is not running")
	}

	s.logger.InfoMsg("Stopping slave...")

	// 注销
	s.unregister()

	// 停止组件
	if s.cancelFunc != nil {
		s.cancelFunc()
	}

	// 中止当前执行中的任务（Slave 下线不应让任务裸跑到自然结束）
	s.taskMu.Lock()
	taskCancel := s.taskCancel
	s.taskMu.Unlock()
	if taskCancel != nil {
		taskCancel()
	}

	// 停止 gRPC 服务器
	if s.grpcServer != nil {
		s.grpcServer.GracefulStop()
	}

	// 关闭到 Master 的连接：grpc.NewClient 起的连接与后台协程不随进程逻辑
	// 结束而释放，反复 Start/Stop（测试、内嵌调用）会一直累积
	if s.masterConn != nil {
		if err := s.masterConn.Close(); err != nil {
			s.logger.WarnKV("Failed to close master connection", "error", err)
		}
		s.masterConn = nil
	}

	// Executor 通过 context 取消机制自动停止，无需手动干预
	s.logger.InfoMsg("Slave stopped")
	return nil
}

// connectToMaster 连接到 Master
func (s *Slave) connectToMaster() error {
	s.logger.InfoKV("Connecting to master", "addr", s.config.MasterAddr)

	// 创建 gRPC 连接
	conn, err := grpc.NewClient(
		s.config.MasterAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
	)
	if err != nil {
		return fmt.Errorf("failed to create master client: %w", err)
	}

	s.masterConn = conn
	s.masterClient = pb.NewMasterServiceClient(conn)

	s.logger.InfoKV("Connected to master", "addr", s.config.MasterAddr)
	return nil
}

// register 注册到 Master
func (s *Slave) register() error {
	s.logger.InfoKV("Registering to master", "slave_id", s.info.Id)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 构建注册请求
	req := &pb.RegisterSlaveRequest{
		SlaveId:  s.info.Id,
		Hostname: s.info.Hostname,
		Ip:       s.info.Ip,
		GrpcPort: int32(s.info.GrpcPort),
		CpuCores: int32(s.info.CpuCores),
		Memory:   s.info.Memory,
		Version:  s.info.Version,
		Region:   s.info.Region,
		Labels:   s.info.Labels,
	}

	// 调用 Master 的 RegisterSlave RPC
	resp, err := s.masterClient.RegisterSlave(ctx, req)
	if err != nil {
		return fmt.Errorf("failed to register: %w", err)
	}

	if !resp.Success {
		return fmt.Errorf("registration rejected: %s", resp.Message)
	}

	// 不打印 token：它是 Master 签发的 HMAC 凭证，日志往往被收集、
	// 转发、长期留存，把凭证写进日志等于把「谁能连 Master」摊开
	s.logger.InfoKV("Registered successfully",
		"slave_id", s.info.Id,
		"heartbeat_interval", resp.HeartbeatInterval)

	return nil
}

// unregister 从 Master 注销
func (s *Slave) unregister() error {
	s.logger.InfoKV("Unregistering from master", "slave_id", s.info.Id)

	if s.masterClient == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req := &pb.UnregisterSlaveRequest{
		SlaveId: s.info.Id,
		Reason:  "shutdown",
	}

	resp, err := s.masterClient.UnregisterSlave(ctx, req)
	if err != nil {
		s.logger.WarnKV("Failed to unregister", "error", err)
		return err
	}

	if resp.Success {
		s.logger.InfoKV("Unregistered successfully", "slave_id", s.info.Id)
	}

	// 关闭连接
	if s.masterConn != nil {
		s.masterConn.Close()
		// 置空避免 Stop 里再关一次：重复 Close 会返回 ErrClientConnClosing，
		// 每次正常退出都多一条无意义的告警
		s.masterConn = nil
		s.masterClient = nil
	}

	return nil
}

// startHeartbeat 启动心跳 - 使用 syncx.PeriodicTask
func (s *Slave) startHeartbeat(ctx context.Context) {
	task := syncx.NewPeriodicTask("heartbeat", 5*time.Second, func(taskCtx context.Context) error {
		return s.sendHeartbeat()
	}).SetOnError(func(name string, err error) {
		s.logger.WarnContextKV(ctx, "Heartbeat error", "error", err)
	})

	s.heartbeatTask.AddTask(task)
	s.heartbeatTask.Start()
}

// sendHeartbeat 发送心跳
func (s *Slave) sendHeartbeat() error {
	if s.masterClient == nil {
		return fmt.Errorf("master client is nil")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	status := s.getStatus()

	// 获取资源使用情况
	var cpuUsage, memUsage float64
	var runningWorkers int64
	if s.monitor != nil {
		if usage, err := s.monitor.GetResourceUsage(); err == nil {
			cpuUsage = usage.CpuPercent
			memUsage = usage.MemoryPercent
			runningWorkers = int64(usage.ActiveTasks)
		}
	}

	// 构建心跳请求
	req := &pb.HeartbeatRequest{
		SlaveId:   s.info.Id,
		Timestamp: time.Now().Unix(),
		Status: &pb.GetStatusResponse{
			SlaveId:        s.info.Id,
			State:          status.State,
			CurrentTaskId:  status.CurrentTaskId,
			CpuUsage:       cpuUsage,
			MemoryUsage:    memUsage,
			RunningWorkers: runningWorkers,
			TotalRequests:  status.TotalRequests,
			Timestamp:      time.Now().Unix(),
		},
	}

	// 调用 Master 的 Heartbeat RPC
	resp, err := s.masterClient.Heartbeat(ctx, req)
	if err != nil {
		// 网络错误，可能 Master 正在重启，继续等待重连
		s.logger.DebugKV("Heartbeat failed, will retry", "error", err)
		s.onHeartbeatFailure()
		return nil // 返回 nil 让 PeriodicTask 继续执行
	}

	if !resp.Ok {
		// Master 不认识这个 Slave（可能重启了），尝试重新注册
		s.logger.InfoKV("Heartbeat rejected, attempting re-registration", "message", resp.Message)
		if err := s.register(); err != nil {
			s.logger.WarnKV("Re-registration failed", "error", err)
			s.onHeartbeatFailure()
			return nil // 返回 nil 继续重试
		}
		s.heartbeatFails.Store(0)
		s.logger.InfoKV("Re-registered successfully", "slave_id", s.info.Id)
		// 重连成功（主备切换完成/Master 恢复）后立即补报
		// 断线期间积压的统计数据，不用等下一个周期
		syncx.Go().OnError(func(err error) {
			s.logger.WarnKV("Backlog resend after re-registration failed", "error", err)
		}).Exec(func() {
			// Flush 的错误同样要留痕：积压数据补报失败意味着这段时间的统计永久缺失
			if err := s.statsBuffer.Flush(); err != nil {
				s.logger.WarnKV("Backlog flush after re-registration failed", "error", err)
			}
		})
		return nil
	}

	s.heartbeatFails.Store(0)
	s.logger.DebugKV("Heartbeat sent",
		"slave_id", s.info.Id,
		"state", status.State)
	return nil
}

// onHeartbeatFailure 心跳失败计数，连续超过阈值且开启 AbortOnMasterLost 时中止当前任务
//
// 主备切换窗口内，旧主派发的任务会成为新主不认识的"孤儿"（无法停止、
// 状态无法归档）；开启此开关让任务跟随 Master 存亡——失联超过 3 个
// 心跳周期（15s）即中止，等重连后由新主重新调度
func (s *Slave) onHeartbeatFailure() {
	fails := s.heartbeatFails.Add(1)
	if !s.config.AbortOnMasterLost || fails < masterLostAbortThreshold {
		return
	}
	s.taskMu.Lock()
	taskID := s.currentTaskID
	s.taskMu.Unlock()
	if taskID == "" {
		return
	}
	s.logger.WarnKV("Master lost beyond threshold, aborting current task",
		"task_id", taskID,
		"heartbeat_failures", fails)
	if err := s.StopTask(taskID); err != nil {
		s.logger.WarnKV("Failed to abort task on master loss", "task_id", taskID, "error", err)
	}
}

// startGRPCServer 启动 gRPC 服务器
func (s *Slave) startGRPCServer() error {
	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", s.config.GRPCPort))
	if err != nil {
		return fmt.Errorf("failed to listen: %w", err)
	}

	s.grpcServer = grpc.NewServer(grpc.StatsHandler(otelgrpc.NewServerHandler()))

	// 注册服务
	slaveService := NewSlaveServiceServer(s, s.logger)
	pb.RegisterSlaveServiceServer(s.grpcServer, slaveService)

	go func() {
		s.logger.InfoKV("Slave gRPC server listening", "port", s.config.GRPCPort)
		if err := s.grpcServer.Serve(lis); err != nil {
			s.logger.ErrorKV("gRPC server error", "error", err)
		}
	}()

	return nil
}

// applyDistributedConcurrency 将 Master 均分后的 WorkerCount 写回任务配置的总并发
// 仅当 WorkerCount 为正数时覆盖，未切分或异常值保持原配置不变
// [EN] applyDistributedConcurrency writes the per-node WorkerCount split by Master back to
// the task config concurrency. It only overrides when WorkerCount > 0; otherwise the
// original config stays untouched.
func applyDistributedConcurrency(cfg *config.Config, workerCount int32) {
	if cfg == nil || workerCount <= 0 {
		return
	}
	cfg.Concurrency = uint64(workerCount)
}

// ExecuteTask 执行任务 - 直接调用 executor.RunTask
func (s *Slave) ExecuteTask(taskConfig *pb.SubTask) error {
	// 先解析任务配置再占用 Slave 状态：旧实现在解析失败时已经把
	// State 置为 Running、currentTaskID 写入，却直接返回错误 ——
	// Slave 从此卡死在 "执行中"，拒绝一切后续任务直到重启
	var cfg config.Config
	if err := json.Unmarshal(taskConfig.Config, &cfg); err != nil {
		return fmt.Errorf("failed to parse task config: %w", err)
	}

	// 分布式模式下 WorkerCount 是 Master 按节点均分后的并发数，必须覆盖原始配置里的总并发
	// 否则每个 Slave 都会按总并发起 worker，实际并发被放大为 总并发 × 节点数
	// [EN] In distributed mode WorkerCount is the per-node concurrency split by Master and must
	// override the original total concurrency; otherwise every Slave spawns total concurrency
	// workers and the real concurrency becomes total × node count.
	applyDistributedConcurrency(&cfg, taskConfig.WorkerCount)

	// Master 下发时把连接密码/DSN 加密了，这里用同一把密钥解开再交给执行器
	//
	// 密钥不一致时直接失败而不是带着密文去连库：后者只会得到一堆
	// 「认证失败」，完全看不出根因在密钥上
	if err := config.OpenConfigConnections(&cfg, config.ConnectionKey()); err != nil {
		return fmt.Errorf("failed to decrypt connection secrets（请确认 Slave 的 %s 与 Master 一致）: %w",
			config.EnvConnectionKey, err)
	}

	// 🔥 重新创建变量解析器（分布式模式下序列化后需要重建）
	cfg.VarResolver = config.NewVariableResolver()

	// 自定义函数先于静态变量注册：变量值里也可以调用自定义函数
	if len(cfg.Functions) > 0 {
		if err := cfg.VarResolver.SetFunctions(cfg.Functions); err != nil {
			return fmt.Errorf("自定义函数配置错误: %w", err)
		}
	}

	// 🔥 将配置中的静态变量添加到解析器中
	cfg.VarResolver.SetVariables(cfg.Variables)

	// 设置实时报告端口（使用 Slave 配置的端口）
	if cfg.Advanced == nil {
		cfg.Advanced = &config.AdvancedConfig{}
	}
	cfg.Advanced.RealtimePort = s.config.RealtimePort

	// 加锁做 check-then-act：并发派发 / StopTask / 心跳失联中止
	// 都会触碰这些字段
	s.taskMu.Lock()
	if !s.running.Load() {
		s.taskMu.Unlock()
		return fmt.Errorf("slave is shutting down, reject task %s", taskConfig.TaskId)
	}
	if s.currentTaskID != "" {
		busy := s.currentTaskID
		s.taskMu.Unlock()
		return fmt.Errorf("slave is already executing task: %s", busy)
	}

	s.currentTaskID = taskConfig.TaskId
	s.info.State = pb.AgentState_AGENT_STATE_RUNNING

	// 任务独立的可取消 context，与 Slave 生命周期的 cancelFunc 分离
	ctx, cancel := context.WithCancel(context.Background())
	s.taskCancel = cancel
	s.taskMu.Unlock()

	// 设置 StatsBuffer 的任务 ID
	s.statsBuffer.SetTaskID(taskConfig.TaskId)

	s.logger.InfoKV("Executing task",
		"task_id", taskConfig.TaskId,
		"workers", taskConfig.WorkerCount)

	// 设置外部上报器 - 传递 Add 方法作为回调
	s.collector.SetExternalReporter(s.statsBuffer.Add)

	// finishTask 清理任务态：仅当仍在执行该任务时生效，
	// 避免与 StopTask 竞态误清后续任务
	finishTask := func(state pb.AgentState) {
		s.taskMu.Lock()
		if s.currentTaskID == taskConfig.TaskId {
			s.currentTaskID = ""
			s.taskCancel = nil
			s.info.State = state
		}
		s.taskMu.Unlock()
	}

	// 使用 syncx.GoExecutor 在后台运行任务
	syncx.Go().
		OnError(func(err error) {
			if err != nil {
				s.logger.ErrorKV("Task execution failed", "error", err)
			}
			finishTask(pb.AgentState_AGENT_STATE_ERROR)
		}).
		OnPanic(func(r interface{}) {
			s.logger.ErrorKV("Task execution panicked", "panic", r)
			finishTask(pb.AgentState_AGENT_STATE_ERROR)
		}).
		ExecWithContext(func(execCtx context.Context) error {
			// 🔥 直接调用 executor.RunTask
			result := executor.RunTask(executor.RunOptions{
				ConfigFunc:        func() *config.Config { return &cfg },
				Logger:            s.logger,
				StorageMode:       executor.StorageModeMemory, // Slave 使用内存模式
				IsDistributed:     true,                       // 分布式模式
				TaskID:            taskConfig.TaskId,          // 结果投递用任务 ID 归并
				ExternalContext:   ctx,                        // 可取消的 context
				ExternalCollector: s.collector,                // 使用 Slave 的 Collector
				NoReport:          true,                       // 不生成报告文件
				NoPrint:           true,                       // 不打印报告
				NoWait:            true,                       // 不等待退出
			})

			// 任务结束后检查是否仍是当前任务：
			// - 正常完成 → 上报 Master 并清理
			// - 已被 StopTask/心跳失联中止 → 跳过上报（Master 侧已归档），
			//   只刷数据，避免在新主上产生 "孤儿完成" 告警
			s.taskMu.Lock()
			stillActive := s.currentTaskID == taskConfig.TaskId
			s.taskMu.Unlock()

			success := result.Error == nil
			if stillActive {
				s.reportTaskCompletion(taskConfig.TaskId, success, result.Error)
				finishTask(pb.AgentState_AGENT_STATE_IDLE)
			}

			// 最后刷新一次统计数据
			if flushErr := s.statsBuffer.Flush(); flushErr != nil {
				s.logger.WarnKV("Failed to flush final stats", "error", flushErr)
			}

			// 关闭统计流
			if closeErr := s.statsBuffer.CloseStream(); closeErr != nil {
				s.logger.WarnKV("Failed to close stats stream", "error", closeErr)
			}

			s.logger.InfoKV("Task execution completed", "task_id", taskConfig.TaskId, "success", success)
			return result.Error
		})

	return nil
}

// StopTask 停止任务
func (s *Slave) StopTask(taskID string) error {
	s.taskMu.Lock()
	current := s.currentTaskID
	var taskCancel context.CancelFunc
	if current == taskID {
		taskCancel = s.taskCancel
		// 先清理任务态再取消 context，避免任务协程的完成回调
		// 与本函数竞态重复清理/误报完成
		s.currentTaskID = ""
		s.taskCancel = nil
		s.info.State = pb.AgentState_AGENT_STATE_IDLE
	}
	s.taskMu.Unlock()

	if current != taskID {
		if current == "" {
			return fmt.Errorf("no task is running")
		}
		return fmt.Errorf("task %s is not running (current: %s)", taskID, current)
	}

	s.logger.InfoKV("Stopping task", "task_id", taskID)

	// 调用任务自己的取消函数停止 Executor
	if taskCancel != nil {
		taskCancel()
	}

	s.statsBuffer.SetTaskID("")

	// 关闭统计流
	if err := s.statsBuffer.CloseStream(); err != nil {
		s.logger.WarnKV("Failed to close stats stream", "error", err)
	}

	return nil
}

// reportTaskCompletion 向 Master 报告任务完成
func (s *Slave) reportTaskCompletion(taskID string, success bool, taskErr error) {
	if s.masterClient == nil {
		s.logger.WarnKV("Master client is nil, cannot report task completion", "task_id", taskID)
		return
	}

	errorMsg := ""
	if taskErr != nil {
		errorMsg = taskErr.Error()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req := &pb.ReportTaskCompletionRequest{
		SlaveId:      s.info.Id,
		TaskId:       taskID,
		Success:      success,
		ErrorMessage: errorMsg,
		CompletedAt:  time.Now().UnixMilli(),
	}

	s.logger.InfoKV("Reporting task completion to Master",
		"task_id", taskID,
		"success", success,
		"error", errorMsg)

	resp, err := s.masterClient.ReportTaskCompletion(ctx, req)
	if err != nil {
		s.logger.ErrorKV("Failed to report task completion", "task_id", taskID, "error", err)
		return
	}

	if !resp.Acknowledged {
		s.logger.WarnKV("Master did not acknowledge task completion",
			"task_id", taskID,
			"message", resp.Message)
	} else {
		s.logger.InfoKV("Task completion acknowledged by Master", "task_id", taskID)
	}
}

// getStatus 获取 Slave 状态
func (s *Slave) getStatus() *pb.SlaveInfo {
	// 整份拷贝必须在锁内完成：State 由任务协程（ExecuteTask/StopTask/完成回调）
	// 并发写入，锁外 `status := *s.info` 会读到写了一半的结构，
	// 而随后的 `s.info.State` 再读一次也改变不了这一点
	s.taskMu.Lock()
	// pb 消息内含 protoimpl 状态与互斥量，按值拷贝会连锁一起复制，
	// 这里用 proto.Clone 做一次深拷贝再读出
	status := proto.Clone(s.info).(*pb.SlaveInfo)
	status.CurrentTaskId = s.currentTaskID
	s.taskMu.Unlock()

	// 获取实时的 CPU 使用情况
	if cpuPercents, err := cpu.Percent(0, false); err == nil && len(cpuPercents) > 0 {
		status.ResourceUsage = &pb.ResourceUsage{
			CpuPercent: cpuPercents[0],
		}
	}

	// 获取实时的内存使用情况
	if v, err := mem.VirtualMemory(); err == nil {
		if status.ResourceUsage == nil {
			status.ResourceUsage = &pb.ResourceUsage{}
		}
		status.ResourceUsage.MemoryPercent = v.UsedPercent
		status.ResourceUsage.MemoryUsed = int64(v.Used)
	}

	return status
}

// GetCollector 获取 Slave 的持久化 Collector（用于查询详情）
//
// 返回具体类型而不是 interface{}：后者在 collector 为 nil 时仍不是 nil 接口，
// 调用方写 `if x == nil` 永远不成立，类型断言「成功」后拿到的是 nil 指针
func (s *Slave) GetCollector() *statistics.Collector {
	return s.collector
}

// getMemorySize 获取系统总内存大小（字节）
func getMemorySize() int64 {
	v, err := mem.VirtualMemory()
	if err != nil {
		// 如果获取失败，返回默认值 8GB
		return 8 * 1024 * 1024 * 1024
	}
	return int64(v.Total)
}
