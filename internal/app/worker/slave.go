/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-25 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-25 16:30:00
 * @FilePath: \go-stress\bootstrap\slave.go
 * @Description: Slave 模式启动器
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package worker

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/internal/distributed/slave"
	"github.com/kamalyes/go-toolbox/pkg/random"
)

// SlaveOptions Slave 启动选项
type SlaveOptions struct {
	SlaveID        string
	MasterAddr     string
	GRPCPort       int
	RealtimePort   int    // 实时报告服务器端口（0表示禁用，默认自动分配）
	AdvertiseIP    string // 注册到 Master 的 IP；留空按环境变量/自动探测
	AdvertisePort  int    // 注册到 Master 的 gRPC 端口；0 表示与 GRPCPort 一致
	Region         string
	MaxConcurrency int
	CanReuse       bool
	Logger         logger.ILogger

	// AbortOnMasterLost Master 失联超过阈值（3 个心跳周期）时中止当前任务
	AbortOnMasterLost bool
}

// RunSlave 运行 Slave 节点
func RunSlave(opts SlaveOptions) error {
	opts.Logger.Info("🤖 启动 Slave 节点...")

	// 连接密钥必须与 Master 一致，否则下发的密文一概解不开；
	// 启动时就提示，比等任务下发后报「解密失败」更早暴露问题
	if !config.ConnectionSecretFromEnv() {
		opts.Logger.Warn("⚠️  未设置 GO_STRESS_CONN_KEY，将使用内置口令解密连接信息；若 Master 另设了口令，任务会执行失败")
	}

	if opts.MasterAddr == "" {
		return fmt.Errorf("运行 slave 模式必须指定 master 地址")
	}

	// 自动生成 Slave ID
	//
	// K8s 部署时优先用 POD_NAME（deploy-pipeline 模板已注入）：时间戳 ID 在
	// Pod 重建后会变，Master 侧会残留已下线的旧 Slave 条目；而 Pod 名在
	// 副本生命周期内稳定，重连能顶掉旧条目
	// 容器编排（docker compose --scale）没有 POD_NAME，但 HOSTNAME 是容器 ID
	// 前缀，同样稳定且唯一；都没有时才退回秒级时间戳
	if opts.SlaveID == "" {
		switch {
		case os.Getenv("POD_NAME") != "":
			opts.SlaveID = fmt.Sprintf("slave-%s-%s", opts.Region, os.Getenv("POD_NAME"))
		default:
			if hostname, err := os.Hostname(); err == nil && hostname != "" {
				opts.SlaveID = fmt.Sprintf("slave-%s-%s", opts.Region, hostname)
			} else {
				opts.SlaveID = fmt.Sprintf("slave-%s-%d", opts.Region, time.Now().Unix())
			}
		}
		opts.Logger.InfoKV("📝 自动生成 Slave ID", "slave_id", opts.SlaveID)
	}

	// 设置默认值
	if opts.MaxConcurrency <= 0 {
		opts.MaxConcurrency = 5
	}

	// 如果未指定实时报告端口，则自动分配一个可用端口
	if opts.RealtimePort == 0 {
		// 构建端口候选列表（8088-8187，支持100个slave）
		ports := make([]int, 100)
		for i := 0; i < 100; i++ {
			ports[i] = 8088 + i
		}
		if port, err := random.GenerateAvailablePort(ports...); err == nil {
			opts.RealtimePort = port
			opts.Logger.InfoKV("自动分配实时报告端口", "port", port)
		} else {
			opts.Logger.WarnKV("无法分配实时报告端口，将禁用实时报告功能", "error", err)
			opts.RealtimePort = 0 // 禁用实时报告
		}
	}

	// 注册 IP：命令行/Options 优先，其次环境变量，最后由 NewSlave 自动探测私网 IP
	advertiseIP := opts.AdvertiseIP
	if advertiseIP == "" {
		advertiseIP = os.Getenv("GO_STRESS_SLAVE_IP")
	}

	slaveCfg := &common.SlaveConfig{
		SlaveID:           opts.SlaveID,
		MasterAddr:        opts.MasterAddr,
		GRPCPort:          int32(opts.GRPCPort),
		AdvertisePort:     int32(opts.AdvertisePort),
		RealtimePort:      opts.RealtimePort,
		Region:            opts.Region,
		AdvertiseIP:       advertiseIP,
		Labels:            map[string]string{"region": opts.Region},
		MaxConcurrency:    opts.MaxConcurrency,
		CanReuse:          opts.CanReuse,
		ReportBuffer:      1000,
		ReportInterval:    5 * time.Second,
		ResourceMonitor:   true,
		AbortOnMasterLost: opts.AbortOnMasterLost,
	}

	s, err := slave.NewSlave(slaveCfg, opts.Logger)
	if err != nil {
		return fmt.Errorf("创建 Slave 失败: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 监听信号
	watchStopSignal(opts.Logger, func() {
		// 先注销再取消上下文：ctx.Done() 一触发主流程就会 return，
		// 进程可能在 Unregister RPC 完成前退出，Master 侧留下幽灵节点
		s.Stop()
		cancel()
	})

	if err := s.Start(ctx); err != nil {
		return fmt.Errorf("启动 Slave 失败: %w", err)
	}

	opts.Logger.Info("✅ Slave 节点运行中...")
	opts.Logger.InfoKV("   Slave ID", "id", opts.SlaveID)
	opts.Logger.InfoKV("   Master 地址", "addr", opts.MasterAddr)
	opts.Logger.InfoKV("   gRPC 端口", "port", opts.GRPCPort)
	if advertiseIP != "" || opts.AdvertisePort > 0 {
		port := opts.GRPCPort
		if opts.AdvertisePort > 0 {
			port = opts.AdvertisePort
		}
		addr := advertiseIP
		if addr == "" {
			addr = "自动探测"
		}
		opts.Logger.InfoKV("   注册到 Master 的地址", "addr", fmt.Sprintf("%s:%d", addr, port))
	}
	if opts.RealtimePort > 0 {
		opts.Logger.InfoKV("   实时报告端口", "realtime_port", opts.RealtimePort)
	}
	opts.Logger.InfoKV("   区域", "region", opts.Region)
	opts.Logger.InfoKV("   最大并发", "max_concurrency", opts.MaxConcurrency)

	// 等待退出
	<-ctx.Done()
	opts.Logger.Info("👋 Slave 节点已停止")
	return nil
}
