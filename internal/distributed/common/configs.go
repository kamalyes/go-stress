/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-24 00:02:15
 * @FilePath: \go-stress\distributed\common\configs.go
 * @Description: 配置结构体定义
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package common

import (
	"time"
)

// DistributedConfig 分布式配置
type DistributedConfig struct {
	MasterAddr     string         `json:"master_addr" yaml:"master_addr"`
	SlaveCount     int            `json:"slave_count" yaml:"slave_count"`
	SlaveSelector  SelectStrategy `json:"slave_selector" yaml:"slave_selector"`
	TaskSplitter   SplitStrategy  `json:"task_splitter" yaml:"task_splitter"`
	SlaveFilter    *SlaveFilter   `json:"slave_filter" yaml:"slave_filter"` // Slave 筛选条件
	EnableTLS      bool           `json:"enable_tls" yaml:"enable_tls"`
	CertFile       string         `json:"cert_file" yaml:"cert_file"`
	KeyFile        string         `json:"key_file" yaml:"key_file"`
	ReportInterval int            `json:"report_interval" yaml:"report_interval"`
	BufferSize     int            `json:"buffer_size" yaml:"buffer_size"`
}

// MasterConfig Master 配置
type MasterConfig struct {
	GRPCPort          int           `json:"grpc_port" yaml:"grpc_port"`
	HTTPPort          int           `json:"http_port" yaml:"http_port"`
	HeartbeatInterval time.Duration `json:"heartbeat_interval" yaml:"heartbeat_interval"`
	HeartbeatTimeout  time.Duration `json:"heartbeat_timeout" yaml:"heartbeat_timeout"`
	MaxFailures       int           `json:"max_failures" yaml:"max_failures"`
	SlaveFilter       *SlaveFilter  `json:"slave_filter" yaml:"slave_filter"` // Slave 筛选条件
	EnableTLS         bool          `json:"enable_tls" yaml:"enable_tls"`
	CertFile          string        `json:"cert_file" yaml:"cert_file"`
	KeyFile           string        `json:"key_file" yaml:"key_file"`
	Secret            string        `json:"secret" yaml:"secret"`                     // Token 签名密钥
	TokenExpiration   time.Duration `json:"token_expiration" yaml:"token_expiration"` // Token 过期时间
	TokenIssuer       string        `json:"token_issuer" yaml:"token_issuer"`         // Token 签发人

	// Slave 数量计算配置
	WorkersPerSlave int `json:"workers_per_slave" yaml:"workers_per_slave"` // 每个 Slave 承担的 Worker 数量,默认 100
	MinSlaveCount   int `json:"min_slave_count" yaml:"min_slave_count"`     // 最小 Slave 数量,默认 1

	// Snowflake WorkerID（0-31）
	// 多 Master 部署时各副本须不同，否则会生成重复的任务 ID；0 表示未设置，
	// 由 NewMaster 兜底为 1（保持单机行为不变）
	WorkerID int `json:"worker_id" yaml:"worker_id"`

	// ArtifactDir 报告产物根目录，为空表示只保留内存记录
	ArtifactDir string `json:"artifact_dir" yaml:"artifact_dir"`

	// DatabaseURL 控制台 PostgreSQL 连接串（如 postgres://user:pass@host:5432/db?sslmode=disable）
	//
	// 配置后目录、计划等资产落库；为空则退回本地 JSON 文件，方便单机试跑
	DatabaseURL string `json:"database_url" yaml:"database_url"`

	// ReportRetention 报告产物保留期，默认 7 天
	ReportRetention time.Duration `json:"report_retention" yaml:"report_retention"`

	// APIToken 管理 API 令牌；为空表示不鉴权（仅限隔离网络）
	APIToken string `json:"api_token" yaml:"api_token"`

	// APIStrict 为 true 时所有管理接口（含只读）都要求令牌
	//
	// 默认只保护写操作：浏览器控制台同源访问无需额外配置即可用，
	// 而 curl/CI 这类机器调用必须带令牌才能创建或停止任务
	APIStrict bool `json:"api_strict" yaml:"api_strict"`

	// CORSOrigins 允许的跨域来源，为空时取 ["*"]（保持原有行为）
	CORSOrigins []string `json:"cors_origins" yaml:"cors_origins"`

	// OutputURL 结果投递地址（kafka:// influxdb:// otel://），为空表示不投递
	//
	// Master 侧只投窗口聚合与运行事件；明细由各 Slave 按任务配置自行投递
	OutputURL string `json:"output_url" yaml:"output_url"`

	// RecordPort 流量录制代理端口，0 表示不启用
	//
	// 代理会解密 HTTPS（本地 CA），只应监听回环或受控网段
	RecordPort int `json:"record_port" yaml:"record_port"`

	// RecordBind 录制代理监听地址，默认 127.0.0.1
	RecordBind string `json:"record_bind" yaml:"record_bind"`
}

// SlaveConfig Slave 配置
type SlaveConfig struct {
	SlaveID      string `json:"slave_id" yaml:"slave_id"`
	MasterAddr   string `json:"master_addr" yaml:"master_addr"`
	GRPCPort     int32  `json:"grpc_port" yaml:"grpc_port"`
	RealtimePort int    `json:"realtime_port" yaml:"realtime_port"` // 实时报告服务器端口（0表示禁用）
	Region       string `json:"region" yaml:"region"`
	// AdvertiseIP 注册到 Master 的 IP；留空自动探测私网 IP
	//
	// 多网卡、NAT、本机防火墙只放行回环时，自动探测出的 LAN IP 可能不可达，
	// 用 GO_STRESS_SLAVE_IP 显式指定（如 127.0.0.1 或宿主机映射地址）
	AdvertiseIP string `json:"advertise_ip" yaml:"advertise_ip"`
	// AdvertisePort 注册到 Master 的 gRPC 端口；0 表示与监听端口一致
	//
	// 容器里监听 9090、宿主机映射成 19090 时，Master 必须拨号 19090；
	// 只改 -grpc-port 会连监听一起改掉，因此需要单独一个对外端口
	AdvertisePort   int32             `json:"advertise_port" yaml:"advertise_port"`
	Labels          map[string]string `json:"labels" yaml:"labels"`
	MaxConcurrency  int               `json:"max_concurrency" yaml:"max_concurrency"` // 最大并发任务数
	CanReuse        bool              `json:"can_reuse" yaml:"can_reuse"`             // 是否允许复用
	EnableTLS       bool              `json:"enable_tls" yaml:"enable_tls"`
	CertFile        string            `json:"cert_file" yaml:"cert_file"`
	ReportBuffer    int               `json:"report_buffer" yaml:"report_buffer"`
	ReportInterval  time.Duration     `json:"report_interval" yaml:"report_interval"`
	ResourceMonitor bool              `json:"resource_monitor" yaml:"resource_monitor"` // 是否启用资源监控
	// AbortOnMasterLost Master 失联超过阈值（3 个心跳周期）时是否中止当前任务
	// 主备切换窗口内旧任务会沦为"孤儿"（新主不认识、无法停止、报告残缺），
	// 开启后任务跟随 Master 存亡；默认关闭，任务跑完但报告可能残缺
	AbortOnMasterLost bool `json:"abort_on_master_lost" yaml:"abort_on_master_lost"`
}
