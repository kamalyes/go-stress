/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\config\functions.go
 * @Description: 内置函数注册表：实现、说明、分组写在同一条里
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/kamalyes/go-toolbox/pkg/convert"
	"github.com/kamalyes/go-toolbox/pkg/mathx"
	"github.com/kamalyes/go-toolbox/pkg/netx"
	"github.com/kamalyes/go-toolbox/pkg/osx"
	"github.com/kamalyes/go-toolbox/pkg/random"
	"github.com/kamalyes/go-toolbox/pkg/stringx"
)

// 函数作用域
const (
	// FunctionScopeTemplate 模板里可用；脚本里同名可用（var 除外，脚本直接读写 vars 表）
	FunctionScopeTemplate = "template"
	// FunctionScopeScript 只有脚本里有，模板注册表中没有对应实现
	FunctionScopeScript = "script"
)

// 函数分组（顺序即展示顺序）
const (
	FunctionGroupRandom   = "随机数据"
	FunctionGroupTime     = "时间"
	FunctionGroupString   = "字符串"
	FunctionGroupEncoding = "编码与加密"
	FunctionGroupNumber   = "数值"
	FunctionGroupEnv      = "环境与工具"
	FunctionGroupScript   = "脚本专用"
)

// FunctionDoc 一个内置函数的说明（由 builtinFunc 派生，不单独维护）
type FunctionDoc struct {
	// Name 与 funcMap 的键一致
	Name string `json:"name"`
	// Args 参数说明，空串表示无参
	Args string `json:"args"`
	// Snippet 示例调用，用于生成可直接粘贴的片段
	Snippet string `json:"snippet"`
	// Summary 中文用途说明
	Summary string `json:"summary"`
	// Group 分组
	Group string `json:"group"`
	// Scope template / script
	Scope string `json:"scope"`
	// GoName Go 引擎里的调用形式，只有脚本专用函数需要
	GoName string `json:"go_name,omitempty"`
}

// builtinFunc 内置函数：实现与说明写在一起
//
// 新增或修改函数只改这一条：模板 funcMap、前端补全、函数手册、脚本引擎的
// 同名能力全部由它派生，不再有「实现了但文档漏了」的第二张表
type builtinFunc struct {
	name  string
	group string
	// args 参数说明，空串表示无参
	args string
	// snippet 示例调用，前端补全直接插入
	snippet string
	// summary 中文用途说明
	summary string
	// scope 留空即 template
	scope string
	// goName 仅脚本专用函数需要，如 c.Log(msg)
	goName string
	// fn 无状态实现
	fn any
	// bind 需要读写 resolver 内部状态（seq / var）时的实现
	bind func(*VariableResolver) any
}

// doc 转成对外说明；scope 留空按模板函数处理
func (f builtinFunc) doc() FunctionDoc {
	scope := f.scope
	if scope == "" {
		scope = FunctionScopeTemplate
	}
	return FunctionDoc{
		Name:    f.name,
		Args:    f.args,
		Snippet: f.snippet,
		Summary: f.summary,
		Group:   f.group,
		Scope:   scope,
		GoName:  f.goName,
	}
}

// FunctionCatalog 返回全部内置函数说明
//
// 顺序即展示顺序：模板函数按分组排列，脚本专用函数排在最后
func FunctionCatalog() []FunctionDoc {
	specs := builtinFunctions()
	docs := make([]FunctionDoc, 0, len(specs))
	for _, spec := range specs {
		docs = append(docs, spec.doc())
	}
	return docs
}

// builtinFunctions 内置函数注册表
//
// 这是唯一真源：{{函数}} 模板、Lua / JS / Go / exec 脚本、前端补全与手册
// 都从这里取，改一个函数只需改表格里的一行
func builtinFunctions() []builtinFunc {
	return []builtinFunc{
		// ===== 随机数据 =====
		{name: "randomInt", group: FunctionGroupRandom, args: "min max", snippet: "randomInt 1 100", summary: "指定区间的随机整数",
			fn: func(min, max int) int { return random.RandInt(min, max) }},
		{name: "randomFloat", group: FunctionGroupRandom, args: "min max", snippet: "randomFloat 0 1", summary: "指定区间的随机浮点数",
			fn: func(min, max float64) float64 { return random.RandFloat(min, max) }},
		{name: "randomString", group: FunctionGroupRandom, args: "length", snippet: "randomString 12", summary: "随机字母数字串（大小写 + 数字）",
			fn: func(length int) string {
				return random.RandString(length, random.LOWERCASE|random.CAPITAL|random.NUMBER)
			}},
		{name: "randomAlpha", group: FunctionGroupRandom, args: "length", snippet: "randomAlpha 8", summary: "随机纯字母串",
			fn: func(length int) string { return random.RandString(length, random.LOWERCASE|random.CAPITAL) }},
		{name: "randomNumber", group: FunctionGroupRandom, args: "length", snippet: "randomNumber 6", summary: "随机纯数字串",
			fn: func(length int) string { return random.RandString(length, random.NUMBER) }},
		{name: "randomUUID", group: FunctionGroupRandom, snippet: "randomUUID", summary: "随机 UUID v4",
			fn: func() string { return random.UUID() }},
		{name: "uuid", group: FunctionGroupRandom, snippet: "uuid", summary: "randomUUID 的别名",
			fn: func() string { return random.UUID() }},
		{name: "randomBool", group: FunctionGroupRandom, snippet: "randomBool", summary: "随机 true / false",
			fn: func() bool { return random.FRandBool() }},
		{name: "randomEmail", group: FunctionGroupRandom, snippet: "randomEmail", summary: "随机邮箱地址",
			fn: func() string {
				return fmt.Sprintf("user_%s@example.com", random.RandString(8, random.LOWERCASE|random.NUMBER))
			}},
		{name: "randomPhone", group: FunctionGroupRandom, snippet: "randomPhone", summary: "随机手机号（1 开头 11 位）",
			fn: func() string { return fmt.Sprintf("1%s", random.RandString(10, random.NUMBER)) }},
		{name: "randomIP", group: FunctionGroupRandom, snippet: "randomIP", summary: "随机 IPv4 地址",
			fn: func() string {
				return fmt.Sprintf("%d.%d.%d.%d",
					random.RandInt(1, 255),
					random.RandInt(0, 255),
					random.RandInt(0, 255),
					random.RandInt(1, 255))
			}},
		{name: "randomMAC", group: FunctionGroupRandom, snippet: "randomMAC", summary: "随机 MAC 地址",
			fn: func() string {
				mac := make([]byte, 6)
				for i := range mac {
					mac[i] = byte(random.RandInt(0, 255))
				}
				return fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x",
					mac[0], mac[1], mac[2], mac[3], mac[4], mac[5])
			}},
		{name: "randomUserAgent", group: FunctionGroupRandom, snippet: "randomUserAgent", summary: "随机浏览器 User-Agent",
			fn: func() string { return randomUserAgents[random.RandInt(0, len(randomUserAgents)-1)] }},
		{name: "randomName", group: FunctionGroupRandom, snippet: "randomName", summary: "随机英文姓名",
			fn: func() string {
				return randomFirstNames[random.RandInt(0, len(randomFirstNames)-1)] +
					randomLastNames[random.RandInt(0, len(randomLastNames)-1)]
			}},
		{name: "randomCity", group: FunctionGroupRandom, snippet: "randomCity", summary: "随机城市名",
			fn: func() string { return randomCities[random.RandInt(0, len(randomCities)-1)] }},
		{name: "randomCountry", group: FunctionGroupRandom, snippet: "randomCountry", summary: "随机国家名",
			fn: func() string { return randomCountries[random.RandInt(0, len(randomCountries)-1)] }},
		{name: "randomColor", group: FunctionGroupRandom, snippet: "randomColor", summary: "随机颜色名",
			fn: func() string { return randomColors[random.RandInt(0, len(randomColors)-1)] }},
		{name: "randomHexColor", group: FunctionGroupRandom, snippet: "randomHexColor", summary: "随机十六进制颜色值",
			fn: func() string {
				return fmt.Sprintf("#%02x%02x%02x", random.RandInt(0, 255), random.RandInt(0, 255), random.RandInt(0, 255))
			}},
		{name: "randomDate", group: FunctionGroupRandom, snippet: "randomDate", summary: "随机日期",
			fn: func() string {
				// 随机生成最近一年内的日期
				days := random.RandInt(0, 365)
				return time.Now().AddDate(0, 0, -days).Format("2006-01-02")
			}},
		{name: "randomTime", group: FunctionGroupRandom, snippet: "randomTime", summary: "随机时间",
			fn: func() string {
				hour := random.RandInt(0, 23)
				minute := random.RandInt(0, 59)
				second := random.RandInt(0, 59)
				return fmt.Sprintf("%02d:%02d:%02d", hour, minute, second)
			}},
		{name: "randomDateTime", group: FunctionGroupRandom, snippet: "randomDateTime", summary: "随机日期时间",
			fn: func() string {
				days := random.RandInt(0, 365)
				hour := random.RandInt(0, 23)
				minute := random.RandInt(0, 59)
				second := random.RandInt(0, 59)
				t := time.Now().AddDate(0, 0, -days)
				return time.Date(t.Year(), t.Month(), t.Day(), hour, minute, second, 0, time.Local).Format("2006-01-02 15:04:05")
			}},
		{name: "randomPrice", group: FunctionGroupRandom, args: "min max", snippet: "randomPrice 1 999", summary: "随机价格（两位小数）",
			fn: func(min, max int) string {
				price := random.RandInt(min*100, max*100)
				return fmt.Sprintf("%.2f", float64(price)/100)
			}},
		{name: "randomIDCard", group: FunctionGroupRandom, snippet: "randomIDCard", summary: "随机身份证号",
			fn: func() string {
				// 简化的18位身份证号生成
				area := fmt.Sprintf("%06d", random.RandInt(110000, 659000))
				birth := time.Now().AddDate(-random.RandInt(18, 60), 0, -random.RandInt(0, 365)).Format("20060102")
				seq := fmt.Sprintf("%03d", random.RandInt(0, 999))
				return area + birth + seq + "X"
			}},

		// ===== 时间 =====
		{name: "now", group: FunctionGroupTime, snippet: "now", summary: "当前时间对象，通常配合 dateFormat 使用",
			fn: func() time.Time { return time.Now() }},
		{name: "unix", group: FunctionGroupTime, snippet: "unix", summary: "当前秒级时间戳",
			fn: func() int64 { return time.Now().Unix() }},
		{name: "unixTime", group: FunctionGroupTime, snippet: "unixTime", summary: "unix 的别名",
			fn: func() int64 { return time.Now().Unix() }},
		{name: "unixNano", group: FunctionGroupTime, snippet: "unixNano", summary: "当前纳秒级时间戳",
			fn: func() int64 { return time.Now().UnixNano() }},
		{name: "timestamp", group: FunctionGroupTime, snippet: "timestamp", summary: "当前毫秒级时间戳",
			fn: func() int64 { return time.Now().UnixMilli() }},
		{name: "date", group: FunctionGroupTime, args: "format", snippet: `date "2006-01-02 15:04:05"`, summary: "按 Go 布局格式化当前时间",
			fn: func(format string) string { return time.Now().Format(format) }},
		// dateAdd 返回错误而不是静默忽略：时长写错时原先得到的是「当前时间」，
		// 模板照样渲染出一个看不出问题的时间戳，排查时只能靠猜
		{name: "dateAdd", group: FunctionGroupTime, args: "duration", snippet: `dateAdd "24h"`, summary: "当前时间加一个时长，返回时间对象",
			fn: func(duration string) (time.Time, error) {
				d, err := time.ParseDuration(duration)
				if err != nil {
					return time.Time{}, fmt.Errorf("dateAdd 时长 %q 不合法: %w", duration, err)
				}
				return time.Now().Add(d), nil
			}},
		{name: "dateFormat", group: FunctionGroupTime, args: "time format", snippet: `dateFormat (dateAdd "24h") "2006-01-02"`, summary: "格式化指定时间，常与 dateAdd 组合",
			fn: func(t time.Time, format string) string { return t.Format(format) }},

		// ===== 字符串 =====
		{name: "upper", group: FunctionGroupString, args: "s", snippet: `upper "abc"`, summary: "转大写",
			fn: func(s string) string { return stringx.ToUpper(s) }},
		{name: "lower", group: FunctionGroupString, args: "s", snippet: `lower "ABC"`, summary: "转小写",
			fn: func(s string) string { return stringx.ToLower(s) }},
		{name: "title", group: FunctionGroupString, args: "s", snippet: `title "hello world"`, summary: "单词首字母大写",
			fn: func(s string) string { return stringx.ToTitle(s) }},
		{name: "trim", group: FunctionGroupString, args: "s", snippet: `trim "  x  "`, summary: "去掉首尾空白",
			fn: func(s string) string { return strings.TrimSpace(s) }},
		{name: "trimPrefix", group: FunctionGroupString, args: "s prefix", snippet: `trimPrefix "v1.0" "v"`, summary: "去掉指定前缀",
			fn: func(s, prefix string) string { return strings.TrimPrefix(s, prefix) }},
		{name: "trimSuffix", group: FunctionGroupString, args: "s suffix", snippet: `trimSuffix "a.json" ".json"`, summary: "去掉指定后缀",
			fn: func(s, suffix string) string { return strings.TrimSuffix(s, suffix) }},
		{name: "substr", group: FunctionGroupString, args: "s start length", snippet: `substr "abcdef" 0 3`, summary: "按位置截取子串",
			fn: func(s string, start, length int) string { return stringx.SubString(s, start, length) }},
		{name: "replace", group: FunctionGroupString, args: "s old new", snippet: `replace "a-b" "-" "_"`, summary: "字符串替换",
			fn: func(s, old, new string) string { return strings.ReplaceAll(s, old, new) }},
		{name: "split", group: FunctionGroupString, args: "s sep", snippet: `split "a,b" ","`, summary: "按分隔符切分成数组",
			fn: func(s, sep string) []string { return strings.Split(s, sep) }},
		{name: "join", group: FunctionGroupString, args: "arr sep", snippet: `join (split "a,b" ",") "|"`, summary: "把数组按分隔符拼接",
			fn: func(arr []string, sep string) string { return strings.Join(arr, sep) }},
		{name: "contains", group: FunctionGroupString, args: "s substr", snippet: `contains "abc" "b"`, summary: "是否包含子串，返回布尔值",
			fn: func(s, substr string) bool { return strings.Contains(s, substr) }},
		{name: "hasPrefix", group: FunctionGroupString, args: "s prefix", snippet: `hasPrefix "abc" "a"`, summary: "是否以指定前缀开头",
			fn: func(s, prefix string) bool { return strings.HasPrefix(s, prefix) }},
		{name: "hasSuffix", group: FunctionGroupString, args: "s suffix", snippet: `hasSuffix "abc" "c"`, summary: "是否以指定后缀结尾",
			fn: func(s, suffix string) bool { return strings.HasSuffix(s, suffix) }},
		{name: "repeat", group: FunctionGroupString, args: "s count", snippet: `repeat "ab" 3`, summary: "重复字符串",
			fn: func(s string, count int) string { return strings.Repeat(s, count) }},
		{name: "reverse", group: FunctionGroupString, args: "s", snippet: `reverse "abc"`, summary: "反转字符串",
			fn: func(s string) string { return stringx.Reverse(s) }},

		// ===== 编码与加密 =====
		{name: "md5", group: FunctionGroupEncoding, args: "s", snippet: `md5 "abc"`, summary: "MD5 哈希（十六进制小写）",
			fn: func(s string) string {
				h := md5.Sum([]byte(s))
				return hex.EncodeToString(h[:])
			}},
		{name: "sha1", group: FunctionGroupEncoding, args: "s", snippet: `sha1 "abc"`, summary: "SHA1 哈希（十六进制小写）",
			fn: func(s string) string {
				h := sha1.Sum([]byte(s))
				return hex.EncodeToString(h[:])
			}},
		{name: "sha256", group: FunctionGroupEncoding, args: "s", snippet: `sha256 "abc"`, summary: "SHA256 哈希（十六进制小写）",
			fn: func(s string) string {
				h := sha256.Sum256([]byte(s))
				return hex.EncodeToString(h[:])
			}},
		{name: "base64", group: FunctionGroupEncoding, args: "s", snippet: `base64 "abc"`, summary: "Base64 编码",
			fn: func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }},
		{name: "base64Decode", group: FunctionGroupEncoding, args: "s", snippet: `base64Decode "YWJj"`, summary: "Base64 解码",
			fn: func(s string) string {
				b, _ := base64.StdEncoding.DecodeString(s)
				return string(b)
			}},
		{name: "rsaOAEPEncrypt", group: FunctionGroupEncoding, args: "publicKeyPEM plaintext",
			snippet: `rsaOAEPEncrypt .public_key_pem .password`,
			summary: "RSA-OAEP(SHA-256) 加密后输出 Base64，用于登录/注册/支付要素等需要临时公钥加密的场景",
			fn:      RSAOAEPEncrypt},
		// 网关签名几乎都是 Base64(HMAC-SHA256(secret, 原文))，先 hex 再 base64 绕一圈
		// 既啰嗦又容易写错，这里直接给到位
		{name: "hmacSHA256Base64", group: FunctionGroupEncoding, args: "key data",
			snippet: `hmacSHA256Base64 "secret" "payload"`,
			summary: "HMAC-SHA256 后取标准 Base64（接口签名 / X-Signature 常用写法）",
			fn:      HMACSHA256Base64},
		{name: "urlEncode", group: FunctionGroupEncoding, args: "s", snippet: `urlEncode "中文 值"`, summary: "URL 编码",
			fn: func(s string) string { return url.QueryEscape(s) }},
		{name: "urlDecode", group: FunctionGroupEncoding, args: "s", snippet: `urlDecode "%E4%B8%AD"`, summary: "URL 解码",
			fn: func(s string) string {
				decoded, _ := url.QueryUnescape(s)
				return decoded
			}},
		{name: "hexEncode", group: FunctionGroupEncoding, args: "s", snippet: `hexEncode "abc"`, summary: "十六进制编码",
			fn: func(s string) string { return hex.EncodeToString([]byte(s)) }},
		{name: "hexDecode", group: FunctionGroupEncoding, args: "s", snippet: `hexDecode "616263"`, summary: "十六进制解码",
			fn: func(s string) string {
				b, _ := hex.DecodeString(s)
				return string(b)
			}},

		// ===== 数值 =====
		{name: "add", group: FunctionGroupNumber, args: "a b", snippet: "add 1 2", summary: "整数相加",
			fn: func(a, b int) int { return a + b }},
		{name: "sub", group: FunctionGroupNumber, args: "a b", snippet: "sub 5 2", summary: "整数相减",
			fn: func(a, b int) int { return a - b }},
		{name: "mul", group: FunctionGroupNumber, args: "a b", snippet: "mul 2 3", summary: "整数相乘",
			fn: func(a, b int) int { return a * b }},
		{name: "div", group: FunctionGroupNumber, args: "a b", snippet: "div 6 2", summary: "整数相除",
			fn: func(a, b int) int {
				if b == 0 {
					return 0
				}
				return a / b
			}},
		{name: "mod", group: FunctionGroupNumber, args: "a b", snippet: "mod 7 3", summary: "取余",
			fn: func(a, b int) int {
				if b == 0 {
					return 0
				}
				return a % b
			}},
		{name: "max", group: FunctionGroupNumber, args: "a b", snippet: "max 1 2", summary: "取较大值",
			fn: func(a, b int) int { return mathx.Max(a, b) }},
		{name: "min", group: FunctionGroupNumber, args: "a b", snippet: "min 1 2", summary: "取较小值",
			fn: func(a, b int) int { return mathx.Min(a, b) }},
		{name: "abs", group: FunctionGroupNumber, args: "n", snippet: "abs -5", summary: "绝对值",
			fn: func(n int) int { return mathx.Abs(n) }},
		{name: "pow", group: FunctionGroupNumber, args: "x y", snippet: "pow 2 10", summary: "幂运算",
			fn: func(x, y float64) float64 { return math.Pow(x, y) }},
		{name: "sqrt", group: FunctionGroupNumber, args: "x", snippet: "sqrt 16", summary: "平方根",
			fn: func(x float64) float64 { return math.Sqrt(x) }},
		{name: "ceil", group: FunctionGroupNumber, args: "x", snippet: "ceil 1.2", summary: "向上取整",
			fn: func(x float64) float64 { return math.Ceil(x) }},
		{name: "floor", group: FunctionGroupNumber, args: "x", snippet: "floor 1.8", summary: "向下取整",
			fn: func(x float64) float64 { return math.Floor(x) }},
		{name: "round", group: FunctionGroupNumber, args: "x", snippet: "round 1.5", summary: "四舍五入",
			fn: func(x float64) float64 { return math.Round(x) }},

		// ===== 环境与工具 =====
		{name: "env", group: FunctionGroupEnv, args: "key", snippet: `env "HOME"`, summary: "读取环境变量",
			fn: func(key string) string { return os.Getenv(key) }},
		{name: "seq", group: FunctionGroupEnv, snippet: "seq", summary: "自增序列号，全部并发共享",
			bind: func(v *VariableResolver) any {
				return func() uint64 { return v.sequence.Add(1) }
			}},
		{name: "localIP", group: FunctionGroupEnv, snippet: "localIP", summary: "本机内网 IP",
			fn: func() string {
				ip, err := netx.GetPrivateIP()
				if err != nil {
					return "127.0.0.1"
				}
				return ip
			}},
		{name: "hostname", group: FunctionGroupEnv, snippet: "hostname", summary: "本机主机名",
			fn: func() string { return osx.SafeGetHostName() }},
		{name: "ternary", group: FunctionGroupEnv, args: "cond a b", snippet: `ternary (contains "abc" "b") "yes" "no"`, summary: "条件表达式取其一",
			fn: func(condition bool, trueVal, falseVal any) any {
				if condition {
					return trueVal
				}
				return falseVal
			}},
		{name: "default", group: FunctionGroupEnv, args: "value fallback", snippet: `default "" "fallback"`, summary: "值空时取默认值",
			fn: func(value, defaultValue any) any {
				if value == nil || value == "" {
					return defaultValue
				}
				return value
			}},
		{name: "toString", group: FunctionGroupEnv, args: "v", snippet: "toString 123", summary: "转成字符串",
			fn: func(v any) string { return fmt.Sprintf("%v", v) }},
		{name: "toInt", group: FunctionGroupEnv, args: "s", snippet: `toInt "42"`, summary: "转成整数",
			fn: func(s string) int {
				result, _ := convert.MustIntT[int](s, nil)
				return result
			}},
		{name: "toFloat", group: FunctionGroupEnv, args: "s", snippet: `toFloat "1.5"`, summary: "转成浮点数",
			fn: func(s string) float64 {
				result, _ := convert.MustIntT[float64](s, nil)
				return result
			}},
		{name: "var", group: FunctionGroupEnv, args: "key", snippet: `var "token"`, summary: "按名称取一个变量值",
			bind: func(v *VariableResolver) any {
				return func(key string) any {
					if val, ok := v.variables[key]; ok {
						return val
					}
					return ""
				}
			}},

		// ===== 脚本专用（模板里没有，只有脚本运行时提供） =====
		{name: "log", group: FunctionGroupScript, scope: FunctionScopeScript, args: "msg", snippet: `log "debug"`, summary: "写一条脚本日志", goName: "c.Log(msg)"},
		{name: "hmacSHA256", group: FunctionGroupScript, scope: FunctionScopeScript, args: "key data", snippet: `hmacSHA256 "k" "v"`, summary: "HMAC-SHA256 签名，十六进制小写", goName: "rt.HMACSHA256"},
		{name: "jsonPath", group: FunctionGroupScript, scope: FunctionScopeScript, args: "body path", snippet: `jsonPath body "$.data.id"`, summary: "按 JSONPath 取响应字段", goName: "rt.JSONPath"},
	}
}

// HMACSHA256Base64 返回标准 Base64 的 HMAC-SHA256
//
// 网关签名通常写成 Base64(HMAC-SHA256(secret, 原文))；模板里用
// base64(hexDecode(hmacSHA256(...))) 也能得到同样结果，但两步拼接容易漏写，
// 因此直接提供一步到位的写法
// [EN] Returns standard Base64 of HMAC-SHA256, the usual gateway signature form.
func HMACSHA256Base64(key, data string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(data))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// RSAOAEPEncrypt 用 PEM 公钥做 RSA-OAEP(SHA-256) 加密，输出标准 Base64 密文
//
// 登录、注册、改密、支付要素这类字段要求前端先用临时公钥加密：
// 服务端用 rsa.DecryptOAEP(sha256.New(), ...) 解密，因此这里必须同参数，
// label 传 nil 与服务端保持一致公钥同时兼容 PKIX（PUBLIC KEY）与
// PKCS#1（RSA PUBLIC KEY）两种 PEM 块，避免不同语言生成的公钥不能用
// [EN] Encrypts with RSA-OAEP(SHA-256) using a PEM public key and returns standard Base64.
// The server decrypts via rsa.DecryptOAEP(sha256.New(), ...) with a nil label, so this side must match.
// Both PKIX (PUBLIC KEY) and PKCS#1 (RSA PUBLIC KEY) PEM blocks are accepted.
func RSAOAEPEncrypt(publicKeyPEM, plaintext string) (string, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(publicKeyPEM)))
	if block == nil {
		return "", errors.New("公钥不是合法的 PEM")
	}

	var publicKey *rsa.PublicKey
	switch block.Type {
	case "RSA PUBLIC KEY":
		parsed, err := x509.ParsePKCS1PublicKey(block.Bytes)
		if err != nil {
			return "", fmt.Errorf("解析 PKCS#1 公钥失败: %w", err)
		}
		publicKey = parsed
	default:
		parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return "", fmt.Errorf("解析 PKIX 公钥失败: %w", err)
		}
		key, ok := parsed.(*rsa.PublicKey)
		if !ok {
			return "", errors.New("公钥不是 RSA 类型")
		}
		publicKey = key
	}

	ciphertext, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, publicKey, []byte(plaintext), nil)
	if err != nil {
		return "", fmt.Errorf("RSA-OAEP 加密失败: %w", err)
	}
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}
