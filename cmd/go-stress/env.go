/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-25 11:57:55
 * @FilePath: \go-stress\env.go
 * @Description: 环境变量默认值与命令行覆盖项
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package main

import (
	"flag"
	"fmt"
	"hash/fnv"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/pkg/types"
)

// applyEnvDefaults 用环境变量兜底命令行参数
//
// 容器化部署（K8s Deployment / StressSlavePool CRD）通过 env 注入配置而非改写镜像
// 启动命令优先级：命令行 > 环境变量 > 默认值，因此只在 flag 未被显式指定
// （flagExplicitlySet）时才用 env 覆盖，本地命令行行为完全不受影响
func applyEnvDefaults() {
	// 运行模式：单镜像多角色（master/slave 共用一个镜像）的关键开关
	if v := os.Getenv("GO_STRESS_MODE"); v != "" && !flagExplicitlySet("mode") {
		switch types.RunMode(v) {
		case ExportRunModeMaster, ExportRunModeSlave, ExportRunModeControl, ExportRunModeStandaloneCLI, ExportRunModeStandaloneFile, ExportRunModeChat:
			_ = mode.Set(v)
			envModeApplied = true
		default:
			fmt.Fprintf(os.Stderr, "⚠️  忽略无效的 GO_STRESS_MODE=%q（支持: master/slave/control/cli/file/chat）\n", v)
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

// envStrOr 读取字符串环境变量，未设置时返回默认值
func envStrOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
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
