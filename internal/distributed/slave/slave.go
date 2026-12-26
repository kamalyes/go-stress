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
	"errors"
	"fmt"
	"math"
	"net"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/kamalyes/go-logger"
	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/pkg/executor"
	"github.com/kamalyes/go-stress/pkg/protocol"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/storage"
	"github.com/kamalyes/go-toolbox/pkg/netx"
	"github.com/kamalyes/go-toolbox/pkg/osx"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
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
	taskCancel context.CancelFunc
	// taskDone 当前任务协程结束（含最后一次统计刷新）时关闭；StopTask 据此等收尾
	taskDone      chan struct{}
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

	// 先占住 gRPC 端口再注册：注册成功后 Master 随时会回调本节点，端口没起来就是一个
	// 「已注册但不可达」的僵尸节点；此前先注册后监听，端口冲突时会留下这种节点后退出
	lis, err := s.listenWithRetry(ctx)
	if err != nil {
		rollback()
		return fmt.Errorf("failed to start gRPC server: %w", err)
	}
	rollbackAll := func() {
		_ = lis.Close()
		rollback()
	}

	// 连接到 Master
	if err := s.connectToMaster(); err != nil {
		rollbackAll()
		return fmt.Errorf("failed to connect to master: %w", err)
	}

	// 注册到 Master：Master 暂时不可达时退避重试，而不是让进程直接退出
	if err := s.registerWithRetry(ctx); err != nil {
		rollbackAll()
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

	// 启动 gRPC 服务器（端口已在注册前占住）
	s.startGRPCServer(lis)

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
// registerRetryMax 启动注册的最长退避间隔
const registerRetryMax = 10 * time.Second

// registerWithRetry 启动时注册，Master 暂时不可达就按指数退避一直重试
//
// 此前注册失败即返回错误、进程以 FATAL 退出：Slave 与 Master 同时拉起（脚本、
// compose、宿主机重启）时 Slave 往往先起，于是全部掉线，只能人工逐个重启
// 只对「连不上」类错误重试；鉴权失败、被拒绝这类明确答复照常失败，免得掩盖配置错误
//
// [EN] Registers at startup, retrying with backoff while the master is unreachable.
func (s *Slave) registerWithRetry(ctx context.Context) error {
	backoff := time.Second
	for attempt := 1; ; attempt++ {
		err := s.register()
		if err == nil || !isMasterUnreachable(err) {
			return err
		}
		s.logger.WarnKV("Master 暂不可达，稍后重试注册",
			"slave_id", s.info.Id, "attempt", attempt, "retry_in", backoff, "error", err)
		select {
		case <-ctx.Done():
			return err
		case <-time.After(backoff):
		}
		if backoff *= 2; backoff > registerRetryMax {
			backoff = registerRetryMax
		}
	}
}

// isMasterUnreachable 判断注册失败是否属于「Master 暂时连不上」
func isMasterUnreachable(err error) bool {
	switch status.Code(errors.Unwrap(err)) {
	case codes.Unavailable, codes.DeadlineExceeded:
		return true
	}
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded:
		return true
	}
	return false
}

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

// listenRetryMax 端口被占用时的最长退避间隔；listenRetryWindow 为总等待上限
var (
	listenRetryFirst  = time.Second
	listenRetryMax    = 10 * time.Second
	listenRetryWindow = 2 * time.Minute
)

// listenFunc 便于测试替换
var listenFunc = func(addr string) (net.Listener, error) { return net.Listen("tcp", addr) }

// listenWithRetry 监听 gRPC 端口，端口被占用时退避重试
//
// 机器的临时端口范围（ip_local_port_range）常常覆盖 Slave 端口段：压测期间大量出站
// 连接会随机占走某个 Slave 的端口，重启时 bind 失败、进程直接退出。这类占用随连接
// 关闭就会释放，所以等待重试即可；超过 listenRetryWindow 仍失败才放弃
// 只对 EADDRINUSE 重试，权限不足等错误立即返回
//
// [EN] Listens on the gRPC port, retrying with backoff while the address is in use.
func (s *Slave) listenWithRetry(ctx context.Context) (net.Listener, error) {
	addr := fmt.Sprintf(":%d", s.config.GRPCPort)
	deadline := time.Now().Add(listenRetryWindow)
	backoff := listenRetryFirst
	for attempt := 1; ; attempt++ {
		lis, err := listenFunc(addr)
		if err == nil {
			return lis, nil
		}
		if !errors.Is(err, syscall.EADDRINUSE) || time.Now().Add(backoff).After(deadline) {
			return nil, fmt.Errorf("failed to listen: %w", err)
		}
		s.logger.WarnKV("gRPC 端口被占用，稍后重试监听",
			"slave_id", s.info.Id, "port", s.config.GRPCPort, "attempt", attempt, "retry_in", backoff)
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("failed to listen: %w", err)
		case <-time.After(backoff):
		}
		if backoff *= 2; backoff > listenRetryMax {
			backoff = listenRetryMax
		}
	}
}

// startGRPCServer 在已占住的端口上启动 gRPC 服务器
func (s *Slave) startGRPCServer(lis net.Listener) {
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
}

// applyDistributedConcurrency 将 Master 均分后的 WorkerCount 写回任务配置的总并发，
// 并把 target_qps 与各阶段速率按同一份额缩放
// 仅当 WorkerCount 为正数时覆盖，未切分或异常值保持原配置不变
//
// 速率必须随并发一起切分：Master 下发的 ConfigData 是整份任务配置，target_qps / stages
// 写的是全局到达率；若只切并发不切速率，每个 Slave 都按全局速率发压，实际速率被放大为
// 全局速率 × 节点数（20 个 Slave 跑 target_qps=100 实际是 2000 QPS）
// 份额取 WorkerCount / 原始总并发，与平均、权重两种分片策略都一致
//
// [EN] applyDistributedConcurrency writes the per-node WorkerCount split by Master back to
// the task config concurrency and scales target_qps and stage rates by the same share.
// It only overrides when WorkerCount > 0; otherwise the original config stays untouched.
// Rates are global in the shipped config; without scaling every Slave would push the full
// rate and the real rate would become rate × node count.
func applyDistributedConcurrency(cfg *config.Config, workerCount int32) {
	if cfg == nil || workerCount <= 0 {
		return
	}
	total := cfg.Concurrency
	cfg.Concurrency = uint64(workerCount)
	// 并发上限按并发同比例分给各节点，至少保留本节点的起始并发
	if cfg.Advanced != nil && cfg.Advanced.MaxConcurrency > 0 && total > 0 {
		cfg.Advanced.MaxConcurrency = max(uint64(workerCount), cfg.Advanced.MaxConcurrency*uint64(workerCount)/total)
	}

	// 原始总并发缺失或不大于本节点份额时无从推算比例（单节点或旧 Master），速率保持不变
	if total == 0 || uint64(workerCount) >= total {
		return
	}
	share := float64(workerCount) / float64(total)
	cfg.APIs = scaleRendezvous(cfg.APIs, share)
	if cfg.Advanced != nil {
		cfg.Advanced.TargetQPS *= share
		cfg.Advanced.Stages = scaleStages(cfg.Advanced.Stages, share)
	}
	// 多场景：每个场景的并发与速率按同一份额缩放，场景之间的比例在各节点上保持一致；
	// 各场景并发取整后之和才是本节点实际起的 worker 数
	if len(cfg.Scenarios) > 0 {
		scenarios := make([]config.ScenarioConfig, len(cfg.Scenarios))
		var sum uint64
		for i, sc := range cfg.Scenarios {
			sc.Concurrency = max(1, uint64(math.Round(float64(sc.Concurrency)*share)))
			sc.TargetQPS *= share
			sc.Stages = scaleStages(sc.Stages, share)
			scenarios[i] = sc
			sum += sc.Concurrency
		}
		cfg.Scenarios = scenarios
		cfg.Concurrency = sum
	}
}

// scaleRendezvous 集合点每批人数按并发份额分到本节点（至少 1 人）
//
// 与并发用同一种取整：人数不超过并发的配置，缩放后在每个节点上依然不超过
// 接口切片与集合点配置都拷贝一份再改，它们可能与调用方共享
func scaleRendezvous(apis []config.APIConfig, share float64) []config.APIConfig {
	out := apis
	for i, api := range apis {
		if api.Rendezvous == nil {
			continue
		}
		if &out[0] == &apis[0] {
			out = append([]config.APIConfig(nil), apis...)
		}
		r := *api.Rendezvous
		r.Size = max(1, int(math.Round(float64(r.Size)*share)))
		out[i].Rendezvous = &r
	}
	return out
}

// scaleStages 按份额缩放各阶段速率；拷贝一份再改，Stages 可能与调用方共享底层数组
func scaleStages(stages []config.Stage, share float64) []config.Stage {
	if len(stages) == 0 {
		return stages
	}
	out := make([]config.Stage, len(stages))
	for i, s := range stages {
		s.TargetQPS *= share
		out[i] = s
	}
	return out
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
	done := make(chan struct{})
	s.taskDone = done
	s.taskMu.Unlock()

	// 设置 StatsBuffer 的任务 ID 与 Apdex 阈值（窗口聚合时逐条归类）
	s.statsBuffer.SetTaskID(taskConfig.TaskId)
	s.statsBuffer.SetApdexThreshold(cfg.ApdexT)
	// 发压记账：先清掉上一个任务的限流器，执行器建好新的限流器后再接回来
	s.collector.SetPacingSource(nil, 0, false)
	s.statsBuffer.SetPacingSource(s.collector.PacingSums)
	s.collector.SetRendezvousSource(nil)
	s.statsBuffer.SetRendezvousSource(s.collector.RendezvousSums)
	s.collector.SetCacheSource(nil)
	s.statsBuffer.SetCacheSource(s.collector.CacheSums)
	s.statsBuffer.SetWorkersSource(s.collector.ActiveWorkers)
	s.statsBuffer.SetNetSource(protocol.NetBytes)
	s.statsBuffer.SetTxnSource(s.collector.TxnSums)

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
			// 最后一次统计刷新之后才算结束：StopTask 在等这个信号
			defer close(done)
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

// stopFlushTimeout StopTask 等任务协程完成最后一次统计刷新的上限
//
// 取消后 Worker 很快退出，正常几百毫秒内结束；上限只防执行器卡死时 Stop RPC 跟着卡住
var stopFlushTimeout = 10 * time.Second

// StopTask 停止任务
func (s *Slave) StopTask(taskID string) error {
	s.taskMu.Lock()
	current := s.currentTaskID
	var taskCancel context.CancelFunc
	var taskDone chan struct{}
	if current == taskID {
		taskCancel = s.taskCancel
		taskDone = s.taskDone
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

	// 等任务协程收尾：它会带着本任务 ID 做最后一次刷新。若在这之前就清空任务 ID，
	// 最后不到一秒内已完成的请求会因「无归属任务」被丢弃（实测熔断时丢了近两成）
	if taskDone != nil {
		select {
		case <-taskDone:
		case <-time.After(stopFlushTimeout):
			s.logger.WarnKV("等待任务收尾超时，末尾统计可能不完整", "task_id", taskID, "timeout", stopFlushTimeout)
		}
	}

	s.statsBuffer.ClearTaskID(taskID)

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
