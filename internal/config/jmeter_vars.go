/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-02-10 17:03:36
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-02-10 17:18:05
 * @FilePath: \go-stress\internal\config\jmeter_vars.go
 * @Description: JMeter 变量与函数到模板语法的转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"regexp"
	"strconv"
	"strings"
)

// jmxVarPattern JMeter 的变量引用 ${name}
// 排除 ${__func(...)} 形式的函数调用：那是 JMeter 的内置函数，不是变量
var jmxVarPattern = regexp.MustCompile(`\$\{([A-Za-z0-9_\-.]+)\}`)

// jmxFuncPattern JMeter 的内置函数调用 ${__xxx(...)}
var jmxFuncPattern = regexp.MustCompile(`\$\{__[A-Za-z0-9_]+\s*\(`)

// convertVars 把 JMeter 的 ${name} 改写为 go-stress 的 {{.name}}
func convertVars(s string) string {
	if s == "" {
		return s
	}
	return jmxVarPattern.ReplaceAllString(s, "{{.$1}}")
}

// applyArguments 把 Arguments 元件登记为全局变量
//
// 测试计划级与分组级的 Arguments 走同一段登记逻辑：合并到 cfg.Variables 并报告条数，
// 两处各写一遍时，「已存在则复用 map」这类细节很容易只改一处
func (c *jmxConverter) applyArguments(node *jmxNode, cfg *Config) {
	vars := c.readArguments(node)
	if len(vars) == 0 {
		return
	}
	if cfg.Variables == nil {
		cfg.Variables = make(map[string]any, len(vars))
	}
	for k, v := range vars {
		cfg.Variables[k] = c.convertText(v)
	}
	c.report.addMapped("用户定义变量 %d 项 → variables", len(vars))
}

// hasJMeterFunc 判断文本里是否含 JMeter 内置函数调用
func hasJMeterFunc(s string) bool {
	return jmxFuncPattern.MatchString(s)
}

// jmeterFuncRules JMeter 内置函数 → go-stress 动态变量函数的映射
//
// 只收录语义等价项：
//   - __time() 返回毫秒级时间戳，与 {{timestamp}} 一致；/1000 得到秒级，对应 {{unix}}
//   - 其余格式串（如 yyyy/MM/dd）没有对应物，不翻译、保留原文交由使用者处理
var jmeterFuncRules = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`\$\{__Random\(\s*([+-]?\d+)\s*,\s*([+-]?\d+)\s*(?:,[^()]*)?\)\}`), "{{randomInt $1 $2}}"},
	{regexp.MustCompile(`\$\{__RandomString\(\s*(\d+)\s*(?:,[^()]*)?\)\}`), "{{randomString $1}}"},
	{regexp.MustCompile(`\$\{__UUID\(\s*\)\}`), "{{uuid}}"},
	{regexp.MustCompile(`\$\{__counter\(\s*(?:TRUE|FALSE|true|false)?\s*(?:,[^()]*)?\)\}`), "{{seq}}"},
	{regexp.MustCompile(`\$\{__time\(\s*/1000\s*(?:,[^()]*)?\)\}`), "{{unix}}"},
	{regexp.MustCompile(`\$\{__time\(\s*(?:/1)?\s*(?:,[^()]*)?\)\}`), "{{timestamp}}"},
}

// translateJMeterFuncs 把 JMeter 的内置函数改写为 go-stress 的动态变量函数
func translateJMeterFuncs(s string) string {
	for _, r := range jmeterFuncRules {
		s = r.re.ReplaceAllString(s, r.repl)
	}
	return s
}

// convertText 把 JMeter 的参数化语法整体改写为 go-stress 模板：
// 先替换 CounterConfig/RandomVariableConfig 定义的变量引用，再翻译内置函数，
// 最后处理普通变量JMeter 里这类引用每次求值都取新值，与动态变量函数语义一致
func (c *jmxConverter) convertText(s string) string {
	if s == "" {
		return s
	}
	if len(c.paramVars) > 0 {
		s = jmxVarPattern.ReplaceAllStringFunc(s, func(m string) string {
			name := strings.TrimSuffix(strings.TrimPrefix(m, "${"), "}")
			if repl, ok := c.paramVars[name]; ok {
				return repl
			}
			return m
		})
	}
	s = translateJMeterFuncs(s)
	return convertVars(s)
}

// registerParamVar 把 CounterConfig/RandomVariableConfig 注册为动态变量
//
// 之后所有 ${var} 引用都会替换为对应的模板函数，等价于 JMeter 每次求值取新值的行为
func (c *jmxConverter) registerParamVar(n *jmxNode) {
	switch n.tag() {
	case "CounterConfig":
		// JMeter 把变量名存在 CounterConfig.name；个别老脚本直接用 name
		name := n.propString("CounterConfig.name", n.propString("name", ""))
		if name == "" {
			c.report.drop(JMXDropWarn, n.tag(), n.label(), "计数器没有变量名，无法映射到内置 seq")
			return
		}
		if c.paramVars == nil {
			c.paramVars = make(map[string]string)
		}
		c.paramVars[name] = "{{seq}}"
		c.report.addMapped("计数器「%s」→ 内置变量函数 {{seq}}", name)

	case "RandomVariableConfig":
		name := n.propString("variableName", "")
		minv := n.propString("minimumValue", "")
		maxv := n.propString("maximumValue", "")
		if name == "" || !isPlainInt(minv) || !isPlainInt(maxv) {
			c.report.drop(JMXDropWarn, n.tag(), n.label(),
				"随机变量的变量名或上下限不是纯数字，无法映射到内置 randomInt")
			return
		}
		if c.paramVars == nil {
			c.paramVars = make(map[string]string)
		}
		c.paramVars[name] = "{{randomInt " + minv + " " + maxv + "}}"
		c.report.addMapped("随机变量「%s」→ 内置变量函数 {{randomInt %s %s}}", name, minv, maxv)
	}
}

// isPlainInt 判断字符串能否直接作为 randomInt 的参数
func isPlainInt(s string) bool {
	_, err := strconv.Atoi(strings.TrimSpace(s))
	return err == nil
}
