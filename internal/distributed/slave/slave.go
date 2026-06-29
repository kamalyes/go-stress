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
	"fmt"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-logger"
	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/storage"
	"github.com/kamalyes/go-toolbox/pkg/netx"
	"github.com/kamalyes/go-toolbox/pkg/osx"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
	"github.com/shirou/gopsutil/v4/mem"
	"google.golang.org/grpc"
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
