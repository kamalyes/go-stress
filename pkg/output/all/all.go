/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\output\all\all.go
 * @Description: 引入内置输出适配器，触发各自 init 注册
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package all

import (
	// 内置适配器：新增适配器时在这里补一行 blank import
	_ "github.com/kamalyes/go-stress/pkg/output/influxdb"
	_ "github.com/kamalyes/go-stress/pkg/output/kafka"
	_ "github.com/kamalyes/go-stress/pkg/output/otlp"
)
