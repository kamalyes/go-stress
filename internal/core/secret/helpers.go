/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\secret\helpers.go
 * @Description: 凭证域内部模板匹配辅助
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package secret

import "regexp"

// envRefPattern 配置里的环境变量引用模板
//
// [EN] Template pattern for environment-variable references in configs.
var envRefPattern = regexp.MustCompile(`\{\{\s*env\s+"([A-Za-z0-9_]+)"\s*\}\}`)
