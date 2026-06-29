/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 10:00:00
 * @FilePath: \go-stress\internal\distributed\slave\register.go
 * @Description: 节点向 master 的连接、注册、心跳与 gRPC 服务
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package slave

import (
	"context"
	"errors"
	"fmt"
	"net"
	"syscall"
	"time"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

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
