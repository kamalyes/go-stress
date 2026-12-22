/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-23 00:00:00
 * @FilePath: \go-stress\pkg\scripting\function\function.go
 * @Description: 脚本自定义函数运行时：把配置里的 js/lua/go/python/exec 函数体跑成模板函数
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package function

import (
	"context"
	"fmt"
	"strings"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/scripting"
	_ "github.com/kamalyes/go-stress/pkg/scripting/all" // 注册全部内置脚本引擎
	"github.com/kamalyes/go-stress/pkg/scripting/execscript"
)

func init() {
	config.RegisterScriptFunctionRunner(run)
}

// run 执行一次脚本自定义函数
//
// 约定：参数与静态变量都放在 vars 里（按名字读取），返回值写入 vars.__result；
// JS / Lua 额外支持直接 return，结果会转成字符串写入 vars.__result。
func run(ctx context.Context, req config.ScriptFunctionRequest) (config.ScriptFunctionResult, error) {
	lang := strings.ToLower(strings.TrimSpace(req.Lang))
	command := append([]string(nil), req.Command...)
	engineName := lang
	switch lang {
	case config.CustomFuncLangPython:
		engineName = "exec"
		if len(command) == 0 {
			pythonCmd, err := execscript.PythonRunnerCommand()
			if err != nil {
				return config.ScriptFunctionResult{}, err
			}
			command = pythonCmd
		}
	case config.CustomFuncLangExec:
		if len(command) == 0 {
			return config.ScriptFunctionResult{}, fmt.Errorf("exec 语言需要填写启动命令")
		}
	}

	engine, err := scripting.MustLookup(engineName)
	if err != nil {
		return config.ScriptFunctionResult{}, err
	}
	source := wrapSource(engineName, req.Code)
	program, err := engine.Compile("custom-function", source)
	if err != nil {
		return config.ScriptFunctionResult{}, fmt.Errorf("编译失败: %w", err)
	}

	session := engine.NewSession(scripting.SessionOptions{
		Logger:  logger.NewEmptyLogger(),
		Command: command,
	})
	defer session.Close()

	vars := make(map[string]string, len(req.Vars)+1)
	for key, val := range req.Vars {
		vars[key] = val
	}
	if err := session.Run(ctx, program, req.Timeout, vars, &scripting.Request{Method: "FUNCTION"}, nil); err != nil {
		return config.ScriptFunctionResult{Vars: vars}, err
	}
	return config.ScriptFunctionResult{Vars: vars}, nil
}

// wrapSource 让 JS / Lua 支持直接 return 返回结果；同时保留 vars.__result 写法
func wrapSource(engineName, code string) string {
	switch engineName {
	case "js":
		return "var __fn = function() {\n" + code + "\n};\n" +
			"var __ret = __fn();\n" +
			"if (__ret !== undefined && __ret !== null) {\n" +
			"  vars.__result = typeof __ret === 'string' ? __ret : JSON.stringify(__ret);\n" +
			"}"
	case "lua":
		return "local __fn = function()\n" + code + "\nend\n" +
			"local __ret = __fn()\n" +
			"if __ret ~= nil then vars.__result = tostring(__ret) end"
	default:
		return code
	}
}
