/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\resources\embed.go
 * @Description: 内置压测资源库：skills / templates / payloads / diagnostics 随二进制一起发布
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package resources

import "embed"

// FS 内置资源文件系统：元数据以 _meta.yaml 开头，必须用 all: 前缀才会被打包
//
// [EN] Embedded resource filesystem; all: is required because metadata files start with underscore.
//
//go:embed all:skills all:templates all:payloads all:diagnostics
var FS embed.FS
