/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\config\helpers_test.go
 * @Description: 测试夹具路径常量与拼接助手：夹具随 testserver 迁入 internal/testutil
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import "path/filepath"

// testServerDir 测试夹具根目录，相对 internal/config 包
//
// [EN] Test fixture root relative to the internal/config package.
const testServerDir = "../testutil/testserver"

// fixturePath 拼接 testserver 下的夹具路径，避免各测试散落相对路径
//
// [EN] Joins a fixture path under testserver so tests do not repeat relative paths.
func fixturePath(elem ...string) string {
	return filepath.Join(append([]string{testServerDir}, elem...)...)
}
