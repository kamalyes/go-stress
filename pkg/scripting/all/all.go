/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\all\all.go
 * @Description: 注册全部内置脚本引擎
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */

// Package all 以副作用导入的方式注册所有内置脚本引擎
//
// 引擎通过 init 注册到 scripting 注册表；核心包不反向依赖任何引擎，
// 需要哪几种引擎就导入哪几个包（本包是「全部内置」的便捷入口）
package all

import (
	_ "github.com/kamalyes/go-stress/pkg/scripting/execscript" // exec 插件引擎（Python 等外部进程）
	_ "github.com/kamalyes/go-stress/pkg/scripting/golang"     // Go 解释执行（yaegi）
	_ "github.com/kamalyes/go-stress/pkg/scripting/js"         // JavaScript（goja）
	_ "github.com/kamalyes/go-stress/pkg/scripting/lua"        // Lua（gopher-lua）
)
