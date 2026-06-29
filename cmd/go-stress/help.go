/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-25 11:57:55
 * @FilePath: \go-stress\help.go
 * @Description: 横幅、版本、用法与示例帮助输出
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package main

import (
	"flag"
	"fmt"
	"runtime/debug"

	"github.com/kamalyes/go-stress/internal/config"
)

// printBanner 打印启动banner
// 用 fmt 而非 logger：banner 是程序界面不是日志事件，走异步日志队列会被推到
// 后续 fmt 输出之后（顺序错乱），还会套上时间戳与 [INFO] 前缀
func printBanner() {
	fmt.Print(`
╔══════════════════════════════════════════════════════════╗
║                                                          ║
║     ⚡ Go Stress Testing Tool ⚡                        ║
║                                                          ║
║     🚀 高性能压测工具                                    ║
║     🔧 支持 HTTP / gRPC / WebSocket                      ║
║     ⚙️  基于 go-toolbox 工具库                           ║
║                                                          ║
╚══════════════════════════════════════════════════════════╝
`)
}

// printVersion 打印版本信息
func printVersion() {
	fmt.Printf("go-stress %s\n", buildVersion())
	fmt.Println("高性能 HTTP/gRPC/WebSocket 压测工具")
	fmt.Println("https://github.com/kamalyes/go-stress")
}

// version 可由 -ldflags "-X main.version=v1.2.3" 注入，留空则取构建信息
var version string

// buildVersion 返回当前二进制的版本描述
//
// 原先硬编码为 1.0.0，于是无论从哪个提交构建、用 go install 装的是哪个版本，
// 报出来的都是同一个号 —— 对使用者排查「我装的到底是哪一版」毫无帮助
//
// 取值顺序：ldflags 注入 > 模块版本（go install 会填成 tag 或伪版本）> VCS 修订号
func buildVersion() string {
	if version != "" {
		return version
	}

	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}

	v := info.Main.Version
	// 本地 go build 得到的是 "(devel)"，此时补上 VCS 信息才有区分度
	if v == "" || v == "(devel)" {
		v = "devel"
		var revision, modified string
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				revision = s.Value
			case "vcs.modified":
				modified = s.Value
			}
		}
		if revision != "" {
			if len(revision) > 12 {
				revision = revision[:12]
			}
			v += "+" + revision
			if modified == "true" {
				v += "-dirty"
			}
		}
	}
	return v
}

// printSimpleUsage 打印简化的使用说明
func printSimpleUsage() {
	printHeader("使用方法:")
	flag.Usage()

	fmt.Println("\n常用子命令:")
	fmt.Println("  go-stress               - 直接进入 AI 会话（模型已配置时；否则显示本帮助）")
	fmt.Println("  go-stress help          - 显示完整帮助信息")
	fmt.Println("  go-stress plan          - 预检：解析配置、校验目标连通性（不发压）")
	fmt.Println("  go-stress capacity      - 容量自测：测出本机单进程吞吐")
	fmt.Println("  go-stress chat          - 交互式 AI 会话：写用例、试跑、分析报告")
	fmt.Println("  go-stress chat -fake    - 用假模型跑一遍会话（无需 API Key，看终端效果）")
	fmt.Println("  go-stress tui           - 终端仪表盘：任务 / 计划 / 节点 / 通知 / 模型")
	fmt.Println("  go-stress watch         - 终端流式订阅 SSE，断线按 Last-Event-ID 续传")
	fmt.Println("  go-stress models        - 查看模型目录、Provider 与角色回退链")
	fmt.Println("  go-stress notify        - 查看通知中心（-notify-read-all 先全部标记已读）")
	fmt.Println("  go-stress variables     - 显示所有可用变量函数")
	fmt.Println("  go-stress examples      - 显示详细使用示例")
	fmt.Println("  go-stress version       - 显示版本信息")

	fmt.Println("\n快速开始:")
	fmt.Println("  # HTTP压测")
	fmt.Println("  go-stress -url https://example.com -c 10 -n 100")
	fmt.Println("")
	fmt.Println("  # 使用配置文件")
	fmt.Println("  go-stress -config config.yaml")
	fmt.Println("")
	fmt.Println("  # Master模式（等待Slave连接，通过Web界面提交任务）")
	fmt.Println("  go-stress -mode master -http-port 8080 -grpc-port 9090")
	fmt.Println("")
	fmt.Println("  # Slave模式（连接到Master）")
	fmt.Println("  go-stress -mode slave -master master-ip:9090 -grpc-port 9091 -region default")

	fmt.Println("\n💡 提示: 使用 'go-stress variables' 查看所有参数化变量")
	fmt.Println("💡 提示: 使用 'go-stress examples' 查看详细示例")
}

// printVariablesHelp 打印变量功能帮助
func printVariablesHelp() {
	resolver := config.NewVariableResolver()

	printHeader("变量功能说明:")
	fmt.Println("  支持在 URL、请求体、请求头中使用变量，使用 {{variable}} 或 {{function}} 语法")
	fmt.Println("")

	printHeader("基本用法:")
	printVariableExamples(resolver)

	printHeader("所有可用变量函数:")
	printAvailableFunctions(resolver)

	fmt.Println("\n💡 详细文档: docs/guides/variables.md")
}

// printExamplesHelp 打印示例帮助
func printExamplesHelp() {
	printHeader("基本示例:")
	printExamples()

	printHeader("配置文件示例 (config.yaml):")
	printConfigExample()

	fmt.Println("\n更多示例:")
	fmt.Println("  # 使用变量")
	fmt.Println("  go-stress -url 'https://api.example.com/user/{{seq}}' -c 10 -n 100")
	fmt.Println("")
	fmt.Println("  # 自定义请求头")
	fmt.Println("  go-stress -url https://api.example.com -H 'Authorization: Bearer token' -H 'X-Request-ID: {{randomUUID}}'")
	fmt.Println("")
	fmt.Println("  # 内存限制")
	fmt.Println("  go-stress -config config.yaml -max-memory 1GB")
	fmt.Println("")
	fmt.Println("  # 持久化存储")
	fmt.Println("  go-stress -config config.yaml -storage sqlite")
	fmt.Println("")
	fmt.Println("  # 分布式压测 (Master)")
	fmt.Println("  go-stress -mode master -http-port 8080 -grpc-port 9090 -config config.yaml")
	fmt.Println("")
	fmt.Println("  # 分布式压测 (Slave)")
	fmt.Println("  go-stress -mode slave -master localhost:9090 -region us-west")

	fmt.Println("\n💡 完整文档:")
	fmt.Println("  - 快速开始: docs/guides/getting-started.md")
	fmt.Println("  - 配置文件: docs/guides/config.md")
	fmt.Println("  - 命令参考: docs/guides/cli.md")
	fmt.Println("  - 分布式模式: docs/architecture/distributed.md")
	fmt.Println("  - 变量函数: docs/guides/variables.md")
}

func printHeader(title string) {
	fmt.Println("\n" + title)
}

func printExamples() {
	examples := []string{
		"# 简单HTTP压测",
		"go-stress -url https://example.com -c 10 -n 100",
		"",
		"# POST请求",
		"go-stress -url https://api.example.com/users -method POST -data '{\"name\":\"test\"}' -H \"Content-Type: application/json\" -c 5 -n 50",
		"",
		"# 使用配置文件",
		"go-stress -config config.yaml",
		"",
		"# 使用curl文件",
		"go-stress -curl requests.txt -c 10 -n 100",
		"",
		"# 自定义报告前缀",
		"go-stress -url https://example.com -c 10 -n 100 -report-prefix my-test",
		"",
		"# gRPC压测",
		"go-stress -protocol grpc -url localhost:50051 -grpc-reflection -grpc-service myservice -grpc-method MyMethod -c 5 -n 50",
		"",
		"# WebSocket压测",
		"go-stress -protocol websocket -url ws://localhost:8080/ws -body '{\"action\":\"ping\"}' -c 10 -n 100",
		"",
		"# 实时监控",
		"运行后自动打开浏览器查看实时报告（默认端口: 8088，可通过配置文件的 realtime_port 修改）",
		"测试完成后生成静态HTML报告: stress-report/<时间戳>/index.html",
	}
	for _, example := range examples {
		fmt.Println(example)
	}
}

func printVariableExamples(resolver *config.VariableResolver) {
	seqExample, _ := resolver.Resolve("{{seq}}")
	unixExample, _ := resolver.Resolve("{{unix}}")

	fmt.Println("  支持在 URL、请求体、请求头中使用变量，使用 {{variable}} 或 {{function}} 语法")
	fmt.Println("  go-stress -url 'https://api.example.com/user/{{seq}}' -c 10 -n 100")
	fmt.Printf("    实际示例: https://api.example.com/user/%s\n", seqExample)
	fmt.Println("  go-stress -data '{\"timestamp\": {{unix}}, \"id\": {{seq}}}' ...")
	fmt.Printf("    实际示例: {\"timestamp\": %s, \"id\": %s}\n", unixExample, seqExample)

	printRandomExamples(resolver)
	printEnvironmentExamples(resolver)
}

func printRandomExamples(resolver *config.VariableResolver) {
	randomStr, _ := resolver.Resolve("{{randomString 8}}")
	randomInt, _ := resolver.Resolve("{{randomInt 18 60}}")
	randomUUID, _ := resolver.Resolve("{{randomUUID}}")

	fmt.Println("  # 随机值")
	fmt.Println("  go-stress -data '{\"username\": \"user_{{randomString 8}}\", \"age\": {{randomInt 18 60}}}' ...")
	fmt.Printf("    实际示例: {\"username\": \"user_%s\", \"age\": %s}\n", randomStr, randomInt)
	fmt.Println("  go-stress -H 'X-Request-ID: {{randomUUID}}' ...")
	fmt.Printf("    实际示例: X-Request-ID: %s\n", randomUUID)
}

func printEnvironmentExamples(resolver *config.VariableResolver) {
	hostname, _ := resolver.Resolve("{{hostname}}")
	dateExample, _ := resolver.Resolve("{{date \"2006-01-02 15:04:05\"}}")

	fmt.Println("  # 环境变量和其他")
	fmt.Println("  go-stress -H 'X-Hostname: {{hostname}}' ...")
	fmt.Printf("    实际示例: X-Hostname: %s\n", hostname)
	fmt.Println("  go-stress -data '{\"date\": \"{{date \"2006-01-02 15:04:05\"}}\"}' ...")
	fmt.Printf("    实际示例: {\"date\": \"%s\"}\n", dateExample)
}

func printAvailableFunctions(resolver *config.VariableResolver) {
	// 生成示例
	seqExample, _ := resolver.Resolve("{{seq}}")
	unixExample, _ := resolver.Resolve("{{unix}}")
	unixNano, _ := resolver.Resolve("{{unixNano}}")
	timestamp, _ := resolver.Resolve("{{timestamp}}")
	dateEx, _ := resolver.Resolve("{{date \"2006-01-02\"}}")

	randomInt, _ := resolver.Resolve("{{randomInt 1 100}}")
	randomFloat, _ := resolver.Resolve("{{randomFloat 0.0 1.0}}")
	randomStr, _ := resolver.Resolve("{{randomString 10}}")
	randomAlpha, _ := resolver.Resolve("{{randomAlpha 8}}")
	randomNum, _ := resolver.Resolve("{{randomNumber 6}}")
	uuidEx, _ := resolver.Resolve("{{randomUUID}}")

	emailEx, _ := resolver.Resolve("{{randomEmail}}")
	phoneEx, _ := resolver.Resolve("{{randomPhone}}")
	ipEx, _ := resolver.Resolve("{{randomIP}}")
	macEx, _ := resolver.Resolve("{{randomMAC}}")

	nameEx, _ := resolver.Resolve("{{randomName}}")
	cityEx, _ := resolver.Resolve("{{randomCity}}")
	countryEx, _ := resolver.Resolve("{{randomCountry}}")
	dateRandEx, _ := resolver.Resolve("{{randomDate}}")
	timeEx, _ := resolver.Resolve("{{randomTime}}")
	priceEx, _ := resolver.Resolve("{{randomPrice 10 100}}")

	hostname, _ := resolver.Resolve("{{hostname}}")
	localIP, _ := resolver.Resolve("{{localIP}}")

	md5Ex, _ := resolver.Resolve("{{md5 \"test\"}}")
	sha1Ex, sha1Err := resolver.Resolve("{{sha1 \"test\"}}")
	sha256Ex, sha256Err := resolver.Resolve("{{sha256 \"test\"}}")

	base64Ex, _ := resolver.Resolve("{{base64 \"hello\"}}")
	urlEncodeEx, _ := resolver.Resolve("{{urlEncode \"a b c\"}}")

	upperEx, _ := resolver.Resolve("{{upper \"hello\"}}")
	lowerEx, _ := resolver.Resolve("{{lower \"HELLO\"}}")
	trimEx, _ := resolver.Resolve("{{trim \" hi \"}}")
	replaceEx, _ := resolver.Resolve("{{replace \"hello\" \"l\" \"L\"}}")
	substrEx, _ := resolver.Resolve("{{substr \"hello\" 0 2}}")

	addEx, _ := resolver.Resolve("{{add 1 2}}")
	subMathEx, _ := resolver.Resolve("{{sub 5 2}}")
	mulEx, _ := resolver.Resolve("{{mul 3 4}}")
	divEx, _ := resolver.Resolve("{{div 10 2}}")
	maxEx, _ := resolver.Resolve("{{max 5 10}}")
	minEx, _ := resolver.Resolve("{{min 5 10}}")

	printEx, _ := resolver.Resolve("{{print \"a\" \"b\" \"c\"}}")
	combineEx, _ := resolver.Resolve("{{md5 (print (seq) (unix))}}")

	base64DecEx, _ := resolver.Resolve("{{base64Decode \"aGVsbG8=\"}}")
	urlDecEx, _ := resolver.Resolve("{{urlDecode \"a+b+c\"}}")
	hexEncEx, _ := resolver.Resolve("{{hexEncode \"hello\"}}")
	hexDecEx, _ := resolver.Resolve("{{hexDecode \"68656c6c6f\"}}")
	idCardEx, _ := resolver.Resolve("{{randomIDCard}}")
	boolEx, _ := resolver.Resolve("{{randomBool}}")

	fmt.Println("  环境变量 & 主机:")
	fmt.Println("    {{env \"VAR_NAME\"}}           - 获取环境变量")
	fmt.Printf("    {{hostname}}                  - 主机名 (示例: %s)\n", hostname)
	fmt.Printf("    {{localIP}}                   - 本机IP (示例: %s)\n", localIP)

	fmt.Println("\n  序列 & 时间:")
	fmt.Printf("    {{seq}}                       - 自增序列号 (示例: %s)\n", seqExample)
	fmt.Printf("    {{unix}}                      - Unix时间戳/秒 (示例: %s)\n", unixExample)
	fmt.Printf("    {{unixNano}}                  - Unix纳秒时间戳 (示例: %s)\n", unixNano)
	fmt.Printf("    {{timestamp}}                 - Unix毫秒时间戳 (示例: %s)\n", timestamp)
	fmt.Printf("    {{date \"2006-01-02\"}}         - 格式化日期 (示例: %s)\n", dateEx)

	fmt.Println("\n  随机-基础:")
	fmt.Printf("    {{randomInt 1 100}}           - 随机整数 (示例: %s)\n", randomInt)
	fmt.Printf("    {{randomFloat 0.0 1.0}}       - 随机浮点数 (示例: %s)\n", randomFloat)
	fmt.Printf("    {{randomString 10}}           - 随机字符串 (示例: %s)\n", randomStr)
	fmt.Printf("    {{randomAlpha 8}}             - 随机字母 (示例: %s)\n", randomAlpha)
	fmt.Printf("    {{randomNumber 6}}            - 随机数字 (示例: %s)\n", randomNum)
	fmt.Printf("    {{randomUUID}}                - UUID (示例: %s)\n", uuidEx)
	fmt.Printf("    {{randomBool}}                - 随机布尔值 (示例: %s)\n", boolEx)

	fmt.Println("\n  随机-格式化:")
	fmt.Printf("    {{randomEmail}}               - 随机邮箱 (示例: %s)\n", emailEx)
	fmt.Printf("    {{randomPhone}}               - 随机手机号 (示例: %s)\n", phoneEx)
	fmt.Printf("    {{randomIP}}                  - 随机IP地址 (示例: %s)\n", ipEx)
	fmt.Printf("    {{randomMAC}}                 - 随机MAC地址 (示例: %s)\n", macEx)

	fmt.Println("\n  随机-业务场景:")
	fmt.Printf("    {{randomName}}                - 随机姓名 (示例: %s)\n", nameEx)
	fmt.Printf("    {{randomCity}}                - 随机城市 (示例: %s)\n", cityEx)
	fmt.Printf("    {{randomCountry}}             - 随机国家 (示例: %s)\n", countryEx)
	fmt.Printf("    {{randomDate}}                - 随机日期 (示例: %s)\n", dateRandEx)
	fmt.Printf("    {{randomTime}}                - 随机时间 (示例: %s)\n", timeEx)
	fmt.Printf("    {{randomPrice 10 100}}        - 随机价格 (示例: %s)\n", priceEx)
	fmt.Printf("    {{randomIDCard}}              - 随机身份证号 (示例: %s)\n", idCardEx)

	fmt.Println("\n  加密/哈希:")
	fmt.Printf("    {{md5 \"text\"}}               - MD5 (示例: %s)\n", md5Ex)
	fmt.Print(hashExampleLine("    {{sha1 \"text\"}}              - SHA1", sha1Ex, sha1Err))
	fmt.Print(hashExampleLine("    {{sha256 \"text\"}}            - SHA256", sha256Ex, sha256Err))

	fmt.Println("\n  编码/解码:")
	fmt.Printf("    {{base64 \"hello\"}}           - Base64编码 (示例: %s)\n", base64Ex)
	fmt.Printf("    {{base64Decode \"aGVsbG8=\"}}  - Base64解码 (示例: %s)\n", base64DecEx)
	fmt.Printf("    {{urlEncode \"a b c\"}}        - URL编码 (示例: %s)\n", urlEncodeEx)
	fmt.Printf("    {{urlDecode \"a+b+c\"}}        - URL解码 (示例: %s)\n", urlDecEx)
	fmt.Printf("    {{hexEncode \"hello\"}}        - 十六进制编码 (示例: %s)\n", hexEncEx)
	fmt.Printf("    {{hexDecode \"68656c6c6f\"}}   - 十六进制解码 (示例: %s)\n", hexDecEx)

	fmt.Println("\n  字符串操作:")
	fmt.Printf("    {{upper \"hello\"}}            - 转大写 (示例: %s)\n", upperEx)
	fmt.Printf("    {{lower \"HELLO\"}}            - 转小写 (示例: %s)\n", lowerEx)
	fmt.Printf("    {{trim \" hi \"}}              - 去除空格 (示例: %s)\n", trimEx)
	fmt.Printf("    {{replace \"hello\" \"l\" \"L\"}} - 字符串替换 (示例: %s)\n", replaceEx)
	fmt.Printf("    {{substr \"hello\" 0 2}}       - 截取子串 (示例: %s)\n", substrEx)

	fmt.Println("\n  数学运算:")
	fmt.Printf("    {{add 1 2}}                   - 加法 (示例: %s)\n", addEx)
	fmt.Printf("    {{sub 5 2}}                   - 减法 (示例: %s)\n", subMathEx)
	fmt.Printf("    {{mul 3 4}}                   - 乘法 (示例: %s)\n", mulEx)
	fmt.Printf("    {{div 10 2}}                  - 除法 (示例: %s)\n", divEx)
	fmt.Printf("    {{max 5 10}}                  - 最大值 (示例: %s)\n", maxEx)
	fmt.Printf("    {{min 5 10}}                  - 最小值 (示例: %s)\n", minEx)

	fmt.Println("\n  组合函数:")
	fmt.Printf("    {{print \"a\" \"b\" \"c\"}}       - 拼接字符串 (示例: %s)\n", printEx)
	fmt.Printf("    {{md5 (print (seq) (unix))}}  - 组合使用 (示例: %s)\n", combineEx)

	fmt.Println("\n  💡 更多函数请参考文档: docs/guides/variables.md")
}

func printConfigExample() {
	fmt.Println("protocol: http")
	fmt.Println("url: https://api.example.com/users")
	fmt.Println("method: POST")
	fmt.Println("concurrency: 10")
	fmt.Println("requests: 100")
	fmt.Println("headers:")
	fmt.Println("  Content-Type: application/json")
	fmt.Println("  X-Request-ID: \"{{randomUUID}}\"")
	fmt.Println("  X-Trace-ID: \"{{md5 (print (seq) (timestamp))}}\"")
	fmt.Println("  Authorization: \"Bearer {{env \"API_TOKEN\"}}\"")
	fmt.Println("body: |")
	fmt.Println("  {")
	fmt.Println("    \"id\": {{seq}},")
	fmt.Println("    \"username\": \"user_{{randomString 8}}\",")
	fmt.Println("    \"email\": \"{{randomEmail}}\",")
	fmt.Println("    \"phone\": \"{{randomPhone}}\",")
	fmt.Println("    \"timestamp\": {{timestamp}},")
	fmt.Println("    \"client_ip\": \"{{randomIP}}\",")
	fmt.Println("    \"token\": \"{{base64 (randomString 16)}}\"")
	fmt.Println("  }")
}

// hashExampleLine 哈希示例只显示前 16 位；解析失败或结果过短时不带示例
func hashExampleLine(usage, value string, err error) string {
	const prefix = 16
	if err != nil || len(value) < prefix {
		return usage + "\n"
	}
	return fmt.Sprintf("%s (示例: %s...)\n", usage, value[:prefix])
}
