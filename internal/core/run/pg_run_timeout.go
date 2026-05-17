/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\run\pg_run_timeout.go
 * @Description: 运行记录数据库操作超时约定
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package run

import "time"

// pgOpTimeout 单次数据库操作的超时
//
// [EN] Timeout of a single database operation.
const pgOpTimeout = 8 * time.Second
