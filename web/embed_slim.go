//go:build slim

/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\web\embed_slim.go
 * @Description: 终端 slim 构建不内嵌前端产物，仅按需读取磁盘 web/dist，显著减小二进制
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */

package web

import (
	"io/fs"
	"os"
)

// Dist slim 构建不内嵌 dist：磁盘存在 web/dist 时按目录读取，否则返回 nil
//
// [EN] Slim builds embed no dist; serves web/dist from disk when present, otherwise returns nil.
func Dist() fs.FS {
	if info, err := os.Stat("web/dist"); err == nil && info.IsDir() {
		return os.DirFS("web/dist")
	}
	return nil
}
