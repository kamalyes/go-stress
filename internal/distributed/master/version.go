/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\distributed\master\version.go
 * @Description: 构建版本注入（委托 internal/constants 统一保存）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import "github.com/kamalyes/go-stress/internal/constants"

// SetBuildVersion 注入构建版本
//
// [EN] Sets the build version via the shared constants package.
func SetBuildVersion(v string) {
	constants.SetBuildVersion(v)
}

// BuildVersion 返回当前构建版本
//
// [EN] Returns the current build version from the shared constants package.
func BuildVersion() string {
	return constants.BuildVersion()
}
