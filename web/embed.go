//go:build !slim

/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\web\embed.go
 * @Description: 内嵌控制台前端构建产物（web/dist）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */

package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var distFS embed.FS

// Dist 返回以 dist 为根的前端产物文件系统
//
// 产物由 `cd web && pnpm build` 生成；仓库内保留一份构建结果，
// 这样 go build / 镜像构建无需再装 Node
func Dist() fs.FS {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return nil
	}
	return sub
}
