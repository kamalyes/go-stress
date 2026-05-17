/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\cmd\go-stress-control\main.go
 * @Description: control 边缘入口：HTTP / SSE / 静态控制台，状态全部在 master
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package main

import (
	"os"
	"strconv"

	"github.com/kamalyes/go-stress/internal/app/control"
	"github.com/kamalyes/go-stress/pkg/logger"
)

func main() {
	opts := control.Options{
		MasterAddr: envOr("GO_STRESS_CONTROL_MASTER_ADDR", "127.0.0.1:19090"),
		HTTPPort:   envIntOr("GO_STRESS_HTTP_PORT", 0),
		Logger:     logger.Default,
	}

	if err := control.Run(opts); err != nil {
		logger.Default.Fatalf("❌ control 退出: %v", err)
	}
}

// envOr 读取字符串环境变量，未设置时返回默认值
// [EN] Reads a string env var, falling back to the default when it is empty
func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// envIntOr 读取整数环境变量，非法或未设置时返回默认值
// [EN] Reads an int env var, falling back to the default when missing or invalid
func envIntOr(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil {
			return parsed
		}
	}
	return def
}
