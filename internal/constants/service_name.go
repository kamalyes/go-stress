/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\constants\service_name.go
 * @Description: 服务名与进程角色常量：日志、选主与默认配置统一引用
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package constants

// 进程与服务名
//
// [EN] Process and service names shared by logging, leader election and defaults.
const (
	ServiceNameMaster  = "go-stress-master"
	ServiceNameControl = "go-stress-control"
	ServiceNameWorker  = "go-stress-worker"
	ServiceNameServer  = "go-stress-server"
)

// 默认配置
//
// [EN] Default configuration values.
const (
	// DefaultTokenIssuer 默认令牌签发者 | [EN] default token issuer
	DefaultTokenIssuer = "go-stress-master"
	// DefaultTokenSecret 默认令牌密钥 | [EN] default token secret
	DefaultTokenSecret = "go-stress-master-default-secret-key"
	// DefaultLeaseName 默认选主 Lease 名 | [EN] default leader-election lease name
	DefaultLeaseName = "go-stress-master"
	// DefaultArtifactDir 默认报告产物目录 | [EN] default artifact directory
	DefaultArtifactDir = "runs"
)

// 环境变量与固定名字
//
// [EN] Environment variables and fixed names.
const (
	EnvConnKey        = "GO_STRESS_CONN_KEY"
	EnvDatabaseURL    = "GO_STRESS_DATABASE_URL"
	EnvLeaderElect    = "GO_STRESS_LEADER_ELECT"
	EnvLeaseName      = "GO_STRESS_LEASE_NAME"
	EnvControlMaster  = "GO_STRESS_CONTROL_MASTER_ADDR"
	EnvSlaveIP        = "GO_STRESS_SLAVE_IP"
	EnvMode           = "GO_STRESS_MODE"
	EnvArtifactDir    = "GO_STRESS_ARTIFACT_DIR"
	EnvRecordCADir    = "GO_STRESS_RECORD_CA_DIR"
	EnvPodName        = "POD_NAME"
	EnvHostname       = "HOSTNAME"
	DocumentNamespace = "ops"
)
