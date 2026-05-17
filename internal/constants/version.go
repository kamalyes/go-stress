/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\constants\version.go
 * @Description: 构建版本注入：报告 manifest 与工具信息共用同一份版本
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package constants

// buildVersion 由启动器注入，写入报告 manifest
//
// [EN] Build version injected at startup and written into report manifests.
var buildVersion = "devel"

// SetBuildVersion 注入构建版本
//
// [EN] Sets the build version.
func SetBuildVersion(v string) {
	if v != "" {
		buildVersion = v
	}
}

// BuildVersion 返回当前构建版本
//
// [EN] Returns the current build version.
func BuildVersion() string {
	return buildVersion
}
