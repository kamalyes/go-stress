/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\distributed\master\helpers.go
 * @Description: 通用标识、标签、列表与模板辅助函数
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"crypto/sha256"
	"encoding/hex"
)

// specHash 配置指纹：同样的配置得到同样的哈希，便于跨 run 对齐与复现
func specHash(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:16]
}
