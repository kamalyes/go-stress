/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-03-12 20:38:12
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-03-12 21:05:36
 * @FilePath: \go-stress\internal\config\jmeter_export_writer.go
 * @Description: JMX 导出的 XML 写入器与变量、地址转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"bytes"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// goStressVarPattern 匹配 go-stress 的 {{.name}} 变量引用
var goStressVarPattern = regexp.MustCompile(`\{\{\s*\.([A-Za-z_][A-Za-z0-9_]*)\s*\}\}`)

// goStressFuncRules go-stress 动态变量函数 → JMeter 内置函数
//
// 是 jmeter.go 里 jmeterFuncRules 的逆向，只收录同样语义等价的那几项；
// go-stress 独有的函数（randomEmail 等）没有对应物，原样保留并在报告里说明
var goStressFuncRules = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`\{\{\s*randomInt\s+([+-]?\d+)\s+([+-]?\d+)\s*\}\}`), "${__Random($1,$2)}"},
	{regexp.MustCompile(`\{\{\s*randomString\s+(\d+)\s*\}\}`), "${__RandomString($1)}"},
	{regexp.MustCompile(`\{\{\s*uuid\s*\}\}`), "${__UUID()}"},
	{regexp.MustCompile(`\{\{\s*seq\s*\}\}`), "${__counter(FALSE)}"},
	{regexp.MustCompile(`\{\{\s*unix\s*\}\}`), "${__time(/1000)}"},
	{regexp.MustCompile(`\{\{\s*timestamp\s*\}\}`), "${__time()}"},
}

// toJMeterVars 把 go-stress 的模板语法改写回 JMeter 语法
func toJMeterVars(s string) string {
	if s == "" {
		return s
	}
	for _, r := range goStressFuncRules {
		s = r.re.ReplaceAllString(s, r.repl)
	}
	return goStressVarPattern.ReplaceAllString(s, "${$1}")
}

// splitURLForJMX 把地址拆成 JMeter 采样器需要的四个字段
//
// 按字符串切分而不走 url.Parse 再取 EscapedPath：后者会把路径重新做一遍
// 百分号编码，而 go-stress 的地址里常含模板变量 ——
// /objects/{{.id}} 会变成 /objects/%7B%7B.id%7D%7D，JMeter 拿到的就是一个
// 字面的编码串而非变量引用，请求直接打到错误的路径上345 份真实脚本的
// 语料里，27 份的地址因此被改写过，另有 1 份的中文路径被整段编码
//
// 逐字切分则路径原样保留：已经编码的 %20 保持编码，未编码的变量保持原样，
// 两者都不被改动
//
// 解析不出主机时退回「全部塞进 path」：导入侧的 samplerURL 认得 path 本身
// 就是完整 URL 的写法，这条退路仍能还原出同一个地址
func splitURLForJMX(rawURL, hostField, pathField string) (scheme, host, port, path string) {
	if rawURL == "" && hostField != "" {
		rawURL = strings.TrimRight(hostField, "/") + pathField
	}
	if rawURL == "" {
		return "", "", "", pathField
	}

	rest := rawURL
	if i := strings.Index(rest, "://"); i >= 0 {
		scheme = strings.ToLower(rest[:i])
		rest = rest[i+3:]
	}
	if scheme != "http" && scheme != "https" {
		// 不是 HTTP 地址就不拆，整串交给 path
		return "", "", "", rawURL
	}

	// 主机部分截止于首个 / ? 或 #
	authority := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		authority, path = rest[:i], rest[i:]
	}
	if authority == "" {
		return "", "", "", rawURL
	}

	// 去掉 user:pass@：JMeter 的采样器没有这两个字段
	if i := strings.LastIndex(authority, "@"); i >= 0 {
		authority = authority[i+1:]
	}

	host, port = splitHostPort(authority)
	if host == "" {
		return "", "", "", rawURL
	}
	return scheme, host, port, path
}

// splitHostPort 拆主机与端口，兼顾 IPv6 的方括号写法
func splitHostPort(authority string) (host, port string) {
	if strings.HasPrefix(authority, "[") {
		// IPv6：[::1]:8080
		if end := strings.Index(authority, "]"); end >= 0 {
			host = authority[:end+1]
			if rest := authority[end+1:]; strings.HasPrefix(rest, ":") {
				port = rest[1:]
			}
			return host, port
		}
		return authority, ""
	}
	if i := strings.LastIndex(authority, ":"); i >= 0 {
		// 冒号后必须全是数字才算端口，否则整串都是主机
		if p := authority[i+1:]; p != "" && isPlainInt(p) {
			return authority[:i], p
		}
	}
	return authority, ""
}

// expectString 把期望值统一成字符串
func expectString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		// 整数值不要写成 200.000000，JMeter 里状态码必须是整数文本
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		return fmt.Sprint(x)
	}
}

// sortedKeys 取 map 的有序键，保证同一配置每次导出的字节完全一致
func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// hashOf 生成 test_strings 子项的 name
//
// JMeter 自己用的是值的 hashCode，这里给一个稳定的等价物即可：
// 导入侧不读这个 name，它只影响脚本在 JMeter 里的显示
func hashOf(s string) string {
	var h int32
	for _, r := range s {
		h = 31*h + r
	}
	return strconv.FormatInt(int64(h), 10)
}

// jmxWriter 按缩进拼出 .jmx 文本
//
// 不用 encoding/xml：JMeter 的元素属性顺序、空元素写法与缩进都有惯例，
// 脚本还经常被人工编辑，逐字控制比迁就编码器的输出更省事
type jmxWriter struct {
	buf    bytes.Buffer
	indent int
}

func (w *jmxWriter) bytes() []byte { return w.buf.Bytes() }

func (w *jmxWriter) pad() {
	for i := 0; i < w.indent; i++ {
		w.buf.WriteString("  ")
	}
}

func (w *jmxWriter) raw(s string) {
	w.pad()
	w.buf.WriteString(s)
	w.buf.WriteByte('\n')
}

// attrs 拼属性对；值为空的属性照写，JMeter 自己也这么存
func attrs(kv []string) string {
	var b strings.Builder
	for i := 0; i+1 < len(kv); i += 2 {
		b.WriteString(` `)
		b.WriteString(kv[i])
		b.WriteString(`="`)
		b.WriteString(escapeXML(kv[i+1]))
		b.WriteString(`"`)
	}
	return b.String()
}

func (w *jmxWriter) open(tag string, kv ...string) {
	w.raw("<" + tag + attrs(kv) + ">")
	w.indent++
}

func (w *jmxWriter) close(tag string) {
	w.indent--
	w.raw("</" + tag + ">")
}

func (w *jmxWriter) selfClose(tag string, kv ...string) {
	w.raw("<" + tag + attrs(kv) + "/>")
}

func (w *jmxWriter) emptyTree() {
	w.selfClose("hashTree")
}

// prop 写一个属性式的 prop 节点
func (w *jmxWriter) prop(kind, name, value string) {
	w.raw("<" + kind + ` name="` + escapeXML(name) + `">` + escapeXML(value) + "</" + kind + ">")
}

// openNested / rawNested / closeNested 写嵌套式 prop（<name>/<value> 子节点）
func (w *jmxWriter) openNested(tag string) {
	w.raw("<" + tag + ">")
	w.indent++
}

func (w *jmxWriter) rawNested(tag, value string) {
	w.raw("<" + tag + ">" + escapeXML(value) + "</" + tag + ">")
}

func (w *jmxWriter) closeNested(tag string) {
	w.indent--
	w.raw("</" + tag + ">")
}

// escapeXML 转义 XML 文本与属性值
//
// 自己写而非用 xml.EscapeText：后者会把换行转成 &#xA;，而 .jmx 里的
// 请求体经常是多行 JSON，转义后在 JMeter 的编辑框里会糊成一行
//
// 但回车必须转义成 &#xD;XML 规范要求解析器把字面的 \r\n 与 \r 一律归一成
// \n，所以原样写出去的回车在再次解析时会静默消失 —— CRLF 的请求体过一遍
// 导出再导入就变成了 LF，报文长度随之改变345 份真实脚本的语料里，
// 84 份的请求体因此变短过
func escapeXML(s string) string {
	if !strings.ContainsAny(s, "&<>\"'\r") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 16)
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&apos;")
		case '\r':
			b.WriteString("&#xd;") // 小写与 JMeter 自己的输出一致，便于比对
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
