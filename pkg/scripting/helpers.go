/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\helpers.go
 * @Description: 脚本专用函数（模板函数之外，签名场景必需的少量补充）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package scripting

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/oliveagle/jsonpath"
)

// HMACSHA256 返回十六进制小写 HMAC-SHA256
//
// 模板里没有 HMAC（Go 模板函数表只放了 md5/sha1/sha256），
// 而动态签名几乎都用 HMAC，因此作为脚本专用函数提供
func HMACSHA256(key, data string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(data))
	return hex.EncodeToString(mac.Sum(nil))
}

// JSONPath 按路径取 JSON 字段
//
// 取不到返回 (nil, nil)：脚本里用空值判断即可，不必区分「路径不存在」与「值为 null」
func JSONPath(body, path string) (any, error) {
	var data any
	if err := json.Unmarshal([]byte(body), &data); err != nil {
		return nil, err
	}
	value, err := jsonpath.JsonPathLookup(data, path)
	if err != nil {
		return nil, nil
	}
	return value, nil
}
