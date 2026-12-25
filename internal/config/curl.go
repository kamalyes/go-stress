/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 12:52:19
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2025-12-31 15:15:55
 * @FilePath: \go-stress\config\curl.go
 * @Description:
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/kamalyes/go-logger"
)

// CurlStyle curl命令风格
type CurlStyle int

const (
	// StyleUnix Unix/Bash风格 (使用 \ 作为续行符和单引号)
	StyleUnix CurlStyle = iota
	// StyleWindowsCmd Windows cmd风格 (使用 ^ 作为转义符)
	StyleWindowsCmd
)

// 预编译的正则表达式
var (
	urlPatterns = []*regexp.Regexp{
		regexp.MustCompile(`curl\s+'([^']+)'`),
		regexp.MustCompile(`curl\s+"([^"]+)"`),
		regexp.MustCompile(`curl\s+([^\s-][^\s]+)`),
		regexp.MustCompile(`--url\s+'([^']+)'`),
		regexp.MustCompile(`--url\s+"([^"]+)"`),
		regexp.MustCompile(`--url\s+([^\s-][^\s]+)`),
	}

	headerPatterns = []*regexp.Regexp{
		regexp.MustCompile(`-H\s+'([^']+)'`),
		regexp.MustCompile(`-H\s+"([^"]+)"`),
		regexp.MustCompile(`--header\s+'([^']+)'`),
		regexp.MustCompile(`--header\s+"([^"]+)"`),
	}

	methodPatterns = []*regexp.Regexp{
		regexp.MustCompile(`-X\s+'([^']+)'`),
		regexp.MustCompile(`-X\s+"([^"]+)"`),
		regexp.MustCompile(`-X\s+([A-Z]+)`),
		regexp.MustCompile(`--request\s+'([^']+)'`),
		regexp.MustCompile(`--request\s+"([^"]+)"`),
		regexp.MustCompile(`--request\s+([A-Z]+)`),
	}
)

// Windows cmd 转义序列（顺序很重要！）
var windowsEscapes = []struct {
	from, to string
}{
	{`^\^"`, `\"`}, // 组合转义必须最先处理
	{`^"`, `"`},
	{`^^`, `^`},
	{`^{`, `{`},
	{`^}`, `}`},
	{`^[`, `[`},
	{`^]`, `]`},
	{`^:`, `:`},
	{`^,`, `,`},
	{`^ `, ` `},
}

// CurlParser curl命令解析器
type CurlParser struct {
	raw   string
	style CurlStyle

	logger logger.ILogger
}

// NewCurlParser 创建 curl 命令解析器并解析返回配置
func NewCurlParser(curlCmd string, log logger.ILogger) (*Config, error) {
	style := detectCurlStyle(curlCmd)
	parser := &CurlParser{
		raw:    curlCmd,
		style:  style,
		logger: log,
	}

	parser.logger.Debug("检测到curl风格: %v", parser.style)

	config, err := parser.parse()
	if err != nil {
		return nil, err
	}

	// 🔥 创建变量解析器但不提前解析，让变量在每次请求时动态生成
	config.VarResolver = NewVariableResolver()

	return config, nil
}

// detectCurlStyle 检测curl命令风格
// 策略：统计 ^ 和 \ 的出现频率，Windows cmd 风格会有大量 ^ 转义
func detectCurlStyle(cmd string) CurlStyle {
	backslashCount := strings.Count(cmd, "\\")
	caretCount := strings.Count(cmd, "^")

	// 日志由调用方处理

	// Windows cmd 风格特征：^ 数量 > \ 数量的 2 倍
	if caretCount > backslashCount*2 {
		return StyleWindowsCmd
	}

	return StyleUnix
}

// parse 解析curl命令
func (p *CurlParser) parse() (*Config, error) {
	// 根据风格选择不同的规范化策略
	var normalized string
	if p.style == StyleWindowsCmd {
		normalized = p.normalizeWindowsCommand()
	} else {
		normalized = p.normalizeUnixCommand()
	}

	config := &Config{
		Protocol: "http",
		Method:   "GET",
		Headers:  make(map[string]string),
	}

	// 解析URL
	if err := p.parseURL(normalized, config); err != nil {
		return nil, err
	}

	// 解析请求头
	p.parseHeaders(normalized, config)

	// 解析请求方法
	p.parseMethod(normalized, config)

	// 解析请求体
	p.parseBody(normalized, config)

	// 解析证书参数：-k / --cacert / --cert / --key
	p.parseTLSOptions(normalized, config)

	// 解析其他参数
	p.parseOtherOptions(config)

	return config, nil
}

// normalizeUnixCommand 规范化 Unix/Bash 风格命令（\ 续行符）
func (p *CurlParser) normalizeUnixCommand() string {
	return p.joinContinuationLines(p.raw, "\\")
}

// normalizeWindowsCommand 规范化 Windows cmd 风格命令（^ 转义符）
func (p *CurlParser) normalizeWindowsCommand() string {
	result := p.joinContinuationLines(p.raw, "^")

	// 按顺序应用转义映射（顺序很重要：先处理组合转义）
	for _, esc := range windowsEscapes {
		result = strings.ReplaceAll(result, esc.from, esc.to)
	}

	return result
}

// joinContinuationLines 合并多行续行符命令为单行
func (p *CurlParser) joinContinuationLines(raw, continuationChar string) string {
	lines := strings.Split(raw, "\n")
	var result strings.Builder

	for i, line := range lines {
		line = strings.TrimSpace(line)
		line = strings.TrimSuffix(line, continuationChar)
		result.WriteString(line)
		if i < len(lines)-1 {
			result.WriteString(" ")
		}
	}

	return result.String()
}

// firstSubmatch 返回第一个命中模式的第一个捕获组
//
// URL 与方法都靠「按预编译模式列表依次尝试」，取值逻辑只留一份
func firstSubmatch(cmd string, patterns []*regexp.Regexp) (string, bool) {
	for _, pattern := range patterns {
		if matches := pattern.FindStringSubmatch(cmd); len(matches) > 1 {
			return matches[1], true
		}
	}
	return "", false
}

// parseURL 解析URL
//
// 先按「URL 紧跟 curl / --url」的常规写法匹配；不中再退回逐词扫描
// 手写命令里 URL 常常排在若干 flag 之后（curl -X POST 'http://...' -H ...），
// 只认常规写法会让这类命令直接报「未找到URL」
func (p *CurlParser) parseURL(cmd string, config *Config) error {
	if raw, ok := firstSubmatch(cmd, urlPatterns); ok {
		config.URL = strings.TrimSpace(raw)
		return nil
	}
	if raw, ok := findBareURL(cmd); ok {
		config.URL = raw
		return nil
	}
	return fmt.Errorf("未找到URL")
}

// curlValueFlags 取值不是 URL 的 flag：它们的下一个词是请求头/请求体/代理等
var curlValueFlags = map[string]bool{
	"-H": true, "--header": true,
	"-d": true, "--data": true, "--data-raw": true, "--data-binary": true, "--data-urlencode": true,
	"-F": true, "--form": true,
	"-o": true, "--output": true,
	"-A": true, "--user-agent": true,
	"-e": true, "--referer": true,
	"-b": true, "--cookie": true,
	"-u": true, "--user": true,
	"-x": true, "--proxy": true,
}

// findBareURL 从整条命令里找出第一个像 URL 的词
//
// 只认带协议的词（http/https/ws/wss），并把「取值型 flag」的下一个词排除在外 ——
// 否则 -H 'Referer: https://x' 里的地址会被误当成目标地址
func findBareURL(cmd string) (string, bool) {
	skipNext := false
	for _, token := range splitCurlTokens(cmd) {
		if skipNext {
			skipNext = false
			continue
		}
		if curlValueFlags[token] {
			skipNext = true
			continue
		}
		if strings.HasPrefix(token, "-") {
			continue
		}
		lower := strings.ToLower(token)
		switch {
		case strings.HasPrefix(lower, "http://"),
			strings.HasPrefix(lower, "https://"),
			strings.HasPrefix(lower, "ws://"),
			strings.HasPrefix(lower, "wss://"):
			return token, true
		}
	}
	return "", false
}

// splitCurlTokens 按空白切词，但保留引号内的整体（并去掉引号本身）
//
// 不用 strings.Fields：它会把 -H 'Content-Type: application/json' 拆成多个词，
// 于是「哪个词是 flag 的取值」就无从判断
func splitCurlTokens(s string) []string {
	var (
		out   []string
		buf   strings.Builder
		quote byte
	)
	flush := func() {
		if buf.Len() > 0 {
			out = append(out, buf.String())
			buf.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				buf.WriteByte(c)
			}
		case c == '\'' || c == '"':
			quote = c
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			flush()
		default:
			buf.WriteByte(c)
		}
	}
	flush()
	return out
}

// parseHeaders 解析请求头
func (p *CurlParser) parseHeaders(cmd string, config *Config) {
	for _, pattern := range headerPatterns {
		matches := pattern.FindAllStringSubmatch(cmd, -1)
		for _, match := range matches {
			if len(match) > 1 {
				if key, value, ok := parseHeaderKeyValue(match[1]); ok {
					config.Headers[key] = value
				}
			}
		}
	}
}

// parseHeaderKeyValue 解析 "Key: Value" 格式的请求头
func parseHeaderKeyValue(header string) (key, value string, ok bool) {
	parts := strings.SplitN(header, ":", 2)
	if len(parts) == 2 {
		return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), true
	}
	return "", "", false
}

// parseMethod 解析请求方法
func (p *CurlParser) parseMethod(cmd string, config *Config) {
	if method, ok := firstSubmatch(cmd, methodPatterns); ok {
		config.Method = strings.ToUpper(strings.TrimSpace(method))
		return
	}

	// 如果有 --data 相关参数，默认为 POST
	if strings.Contains(cmd, "--data") || strings.Contains(cmd, "--data-raw") || strings.Contains(cmd, "--data-binary") {
		config.Method = "POST"
	}
}

// parseBody 解析请求体
func (p *CurlParser) parseBody(cmd string, config *Config) {
	// 查找 --data-raw, --data, -d 参数位置
	dataKeywords := []string{"--data-raw", "--data", "-d"}
	var dataIdx int = -1

	for _, keyword := range dataKeywords {
		if idx := strings.Index(cmd, keyword); idx != -1 {
			dataIdx = idx
			break
		}
	}

	if dataIdx == -1 {
		return
	}

	// 从data参数位置提取引号内容
	remaining := cmd[dataIdx:]
	if body, ok := p.extractQuotedContent(remaining); ok {
		p.logger.Debug("提取body成功 (前200字符): %s", truncateString(body, 200))
		config.Body = formatJSONIfPossible(body)
	}
}

// extractQuotedContent 提取引号内的内容（自动检测单引号或双引号）
func (p *CurlParser) extractQuotedContent(s string) (string, bool) {
	singleIdx := strings.Index(s, "'")
	doubleIdx := strings.Index(s, "\"")

	// 根据最先出现的引号类型决定提取方式
	if singleIdx != -1 && (doubleIdx == -1 || singleIdx < doubleIdx) {
		// Unix 风格：单引号，内容不转义
		return extractUntil(s[singleIdx+1:], '\''), true
	} else if doubleIdx != -1 {
		// Windows 风格：双引号，需要处理转义
		body := extractEscapedUntil(s[doubleIdx+1:], '"')
		return unescapeJSON(body), true
	}

	return "", false
}

// extractUntil 提取字符串直到遇到指定字符（不处理转义）
func extractUntil(s string, delimiter rune) string {
	var result strings.Builder
	for _, ch := range s {
		if ch == delimiter {
			return result.String()
		}
		result.WriteRune(ch)
	}
	return result.String()
}

// extractEscapedUntil 提取字符串直到遇到未转义的指定字符（处理转义）
func extractEscapedUntil(s string, delimiter rune) string {
	var result strings.Builder
	escaped := false

	for _, ch := range s {
		if escaped {
			result.WriteRune(ch)
			escaped = false
			continue
		}

		if ch == '\\' {
			result.WriteRune(ch)
			escaped = true
			continue
		}

		if ch == delimiter {
			return result.String()
		}

		result.WriteRune(ch)
	}
	return result.String()
}

// unescapeJSON 处理 JSON 字符串中的转义序列
func unescapeJSON(s string) string {
	var result strings.Builder
	escaped := false

	for _, ch := range s {
		if escaped {
			switch ch {
			case 'n':
				result.WriteRune('\n')
			case 't':
				result.WriteRune('\t')
			case 'r':
				result.WriteRune('\r')
			case '\\':
				result.WriteRune('\\')
			case '"':
				result.WriteRune('"')
			case '/':
				result.WriteRune('/')
			case 'b':
				result.WriteRune('\b')
			case 'f':
				result.WriteRune('\f')
			default:
				result.WriteRune('\\')
				result.WriteRune(ch)
			}
			escaped = false
			continue
		}

		if ch == '\\' {
			escaped = true
			continue
		}

		result.WriteRune(ch)
	}
	return result.String()
}

// formatJSONIfPossible 尝试格式化为美化的 JSON，失败则返回原字符串
func formatJSONIfPossible(body string) string {
	var jsonObj interface{}
	if err := json.Unmarshal([]byte(body), &jsonObj); err == nil {
		if formatted, err := json.MarshalIndent(jsonObj, "", "  "); err == nil {
			return string(formatted)
		}
	}
	return body
}

// truncateString 截断字符串到指定长度
func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

// parseTLSOptions 把 curl 的证书参数转成 http.tls：-k 跳过校验、--cacert 私有 CA、--cert / --key 客户端证书
//
// 只在出现这些参数时才设置 HTTP 配置，其余字段沿用默认值，免得导入后长连接被意外关掉
func (p *CurlParser) parseTLSOptions(cmd string, config *Config) {
	var tlsCfg TLSConfig
	found := false
	tokens := splitCurlTokens(cmd)
	value := func(i int, tok, long string) (string, int) {
		if v, ok := strings.CutPrefix(tok, long+"="); ok {
			return v, i
		}
		if i+1 < len(tokens) {
			return tokens[i+1], i + 1
		}
		return "", i
	}
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch {
		case tok == "-k" || tok == "--insecure":
			tlsCfg.InsecureSkipVerify, found = true, true
		case tok == "--cacert" || strings.HasPrefix(tok, "--cacert="):
			tlsCfg.CAFile, i = value(i, tok, "--cacert")
			found = true
		case tok == "--cert" || tok == "-E" || strings.HasPrefix(tok, "--cert="):
			tlsCfg.CertFile, i = value(i, tok, "--cert")
			found = true
		case tok == "--key" || strings.HasPrefix(tok, "--key="):
			tlsCfg.KeyFile, i = value(i, tok, "--key")
			found = true
		}
	}
	if !found {
		return
	}
	if config.HTTP == nil {
		config.HTTP = DefaultConfig().HTTP
	}
	config.HTTP.TLS = &tlsCfg
}

// parseOtherOptions 解析其他选项
//
// --compressed 由传输层决定，在 curl 解析阶段没有对应字段
func (p *CurlParser) parseOtherOptions(config *Config) {
	// 解析URL中的协议类型
	if config.URL != "" &&
		(strings.HasPrefix(config.URL, "ws://") || strings.HasPrefix(config.URL, "wss://")) {
		config.Protocol = "websocket"
	}
}

// GetURLHost 从URL中提取主机名
func GetURLHost(urlStr string) string {
	u, err := url.Parse(urlStr)
	if err != nil {
		return ""
	}
	return u.Host
}

// GetURLPath 从URL中提取路径
func GetURLPath(urlStr string) string {
	u, err := url.Parse(urlStr)
	if err != nil {
		return ""
	}
	return u.Path
}
