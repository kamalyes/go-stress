/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\audit\pg_timeout.go
 * @Description: 审计数据库操作超时约定
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package audit

import "time"

// pgOpTimeout 单次数据库操作的超时：控制台请求不能因为慢查询一直挂着
//
// [EN] Timeout of a single database operation so console requests never hang on slow queries.
const pgOpTimeout = 8 * time.Second
