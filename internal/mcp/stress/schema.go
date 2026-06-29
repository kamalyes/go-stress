/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 21:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 21:30:00
 * @FilePath: \go-stress\mcp\schema.go
 * @Description: 提供给 AI 的配置参考与示例（MCP 工具直接返回）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import _ "embed"

// configSchemaDoc 配置字段速查
//
// 这份内容的读者是模型：字段名、枚举、写法都要与 config/ 下的结构体一致，
// 否则生成的用例会在校验阶段就被拒掉改动配置结构时请同步维护这里
//
//go:embed config_schema.md
var configSchemaDoc string

// configExamples 可直接改用的示例
//
//go:embed config_examples.md
var configExamples string
