/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 15:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 15:10:00
 * @FilePath: \go-stress\config\notify.go
 * @Description: 压测结束通知配置
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import "github.com/kamalyes/go-stress/internal/infra/notify"

// NotifyConfig 通知配置
//
// 直接复用 notify.Options：字段标签、校验规则与发送逻辑只维护一份，
// 配置文件里的 kind/url/on/timeout 与 notify 包看到的完全是同一套结构
//
// [EN] Reuses notify.Options so tags, validation and sending logic live in one place.
type NotifyConfig = notify.Options
