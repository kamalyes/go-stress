/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:30:00
 * @FilePath: \go-stress\config\har.go
 * @Description: 浏览器 HAR 录制导入（第三个配置来源，与 curl / .jmx 并列）
 *
 *               HAR 回放的是「步骤流」：按录制顺序生成 step01 → step02 → ...，
 *               每步依赖上一步，整条链按序执行
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/kamalyes/go-logger"
)

// harFile HAR 文件的顶层结构（只声明用得到的字段）
//
// HAR 由浏览器 DevTools「Export HAR」产生，字段极多；这里只取请求回放需要的
// url/method/headers/body，其余（时间、缓存、cookie 细节）对压测没有意义
type harFile struct {
	Log struct {
		Entries []harEntry `json:"entries"`
	} `json:"log"`
}

// harEntry 一条录制记录
type harEntry struct {
	// ResourceType 浏览器标注的资源类型（fetch / xhr / document / script / image...）
	// 第三方工具导出的 HAR 可能没有该字段，此时按「请求」处理
	ResourceType string      `json:"_resourceType"`
	Request      harRequest  `json:"request"`
	Response     harResponse `json:"response"`
}

// harRequest 录制的请求
type harRequest struct {
	Method   string        `json:"method"`
	URL      string        `json:"url"`
	Headers  []harNamePair `json:"headers"`
	PostData *harPostData  `json:"postData"`
}

// harResponse 录制的响应
//
// 状态码作为断言期望，Headers / Content 供「步骤间变量推断」使用：
// 登录响应里的 token 往往在正文（JSON）或响应头里，后续步骤再带出去
type harResponse struct {
	Status  int           `json:"status"`
	Headers []harNamePair `json:"headers"`
	Content *harContent   `json:"content"`
}

// harContent 响应正文；二进制资源由浏览器以 base64 存放
type harContent struct {
	MimeType string `json:"mimeType"`
	Text     string `json:"text"`
	Encoding string `json:"encoding"`
}

// harNamePair HAR 里的 name/value 对
type harNamePair struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// harPostData 请求体；表单被拆成 params 时 text 可能为空
type harPostData struct {
	Text   string        `json:"text"`
	Params []harNamePair `json:"params"`
}

// harSkipHeaders 回放时不带的请求头
//
// 伪头（:authority 等）只在 HTTP/2 线路上有意义，由客户端自己生成；
// Host / Content-Length 由 Go 依据实际请求重新计算，照抄录制值反而会引发
// 「声明的长度与实际不一致」这类服务端错误
var harSkipHeaders = map[string]bool{
	"host":            true,
	"content-length":  true,
	"connection":      true,
	"accept-encoding": true, // 传输层自动协商压缩
}

// ParseHAR 把浏览器导出的 .har 转成 go-stress 配置
//
// 录制下来的不是「一组彼此独立的接口」，而是「一次操作从第一步到最后一步的
// 步骤流」：先登录拿 token、再带 token 查列表、最后提交表单因此这里严格
// 保留 entries 的文件顺序，逐步生成 step01、step02……，并让每一步依赖上一步
// （DependsOn = 上一步的名字），执行时整条链按序回放；上一步失败则后续步骤跳过，
// 避免用失效的登录态继续打后续接口，把失败放大成一串无意义的 401/500
//
// 只导入 fetch / xhr 两类请求：一个页面加载会连带 document、script、image 等
// 几十条记录，把它们一起当成压测目标，跑出来的并不是用户想压的那个流程
// 同名请求也不去重——用户连点两次同一按钮，回放时就该发两次
//
// 导入后还会做一次「变量推断」：如果某一步的响应正文（JSON）或响应头里出现了
// 后面请求原样携带的值，就在该步上加提取器，并把后续请求里的字面量换成
// {{.步骤名.变量名}} 占位符，例如先登录拿 token、后续请求带 Authorization
// 推断规则与边界见 har_infer.go
//
// [EN] Converts a browser HAR export into a go-stress config. Entries keep their recorded order and are chained as
// step01 → step02 → ..., each depending on the previous one, so a recorded flow is replayed as a flow. Duplicate
// requests are kept (they were recorded twice), and only fetch/xhr entries are imported. Values echoed from one
// step's response into later requests are turned into extractor + {{step.var}} placeholders.
func ParseHAR(data []byte, log logger.ILogger) (*Config, error) {
	if log == nil {
		log = logger.NewEmptyLogger()
	}

	steps, entries, err := parseHARSteps(data)
	if err != nil {
		return nil, err
	}

	// 从响应中反推步骤间传递的变量，并把后续请求的字面量换成占位符
	inferred := harInferVariables(steps, log)
	cfg := harConfigFromSteps(steps)

	log.InfoKV("📄 HAR 导入完成（按录制顺序串联为步骤链）",
		"steps", len(cfg.APIs),
		"entries", entries,
		"inferred_vars", inferred)
	return cfg, nil
}

// parseHARSteps 解析 HAR 并按录制顺序构建步骤链（不做变量推断）
//
// 导入与「控制台分析接口」共用这一段：两边对「哪些请求算一步、步骤怎么命名、
// 依赖怎么串」的口径必须一致，否则页面上看到的步骤和真正跑出来的不是一回事
func parseHARSteps(data []byte) ([]harStep, int, error) {
	var har harFile
	if err := json.Unmarshal(data, &har); err != nil {
		return nil, 0, fmt.Errorf("解析 HAR 失败: %w", err)
	}
	if len(har.Log.Entries) == 0 {
		return nil, 0, fmt.Errorf("HAR 中没有 entries，文件可能为空或不是 HAR 格式")
	}

	// 按 entries 顺序串联成步骤链：不去重、不排序，录制到几次就回放几次
	steps := make([]harStep, 0, len(har.Log.Entries))
	for i := range har.Log.Entries {
		entry := &har.Log.Entries[i]
		if !harEntryIsRequest(entry) {
			continue
		}

		api := harBuildAPI(entry)
		// 步骤名唯一且可安全用作变量前缀（依赖关系和 {{.步骤.变量}} 都靠名字定位）
		api.Name = harStepName(len(steps)+1, api.Method, api.URL)
		// 首步无依赖，后续每一步依赖上一步，形成单链
		if len(steps) > 0 {
			api.DependsOn = []string{steps[len(steps)-1].api.Name}
		}

		steps = append(steps, harStep{api: *api, entry: entry})
	}

	if len(steps) == 0 {
		return nil, 0, fmt.Errorf("HAR 中没有可导入的 fetch/xhr 请求")
	}
	return steps, len(har.Log.Entries), nil
}

// harConfigFromSteps 把步骤链装配成完整配置
func harConfigFromSteps(steps []harStep) *Config {
	cfg := DefaultConfig()
	cfg.Protocol = ProtocolHTTP
	// 不继承默认的「状态码 200」顶层断言：录制里可能是 401/302，
	// 逐条按录制到的状态码断言才符合回放语义
	cfg.Verify = nil

	cfg.APIs = make([]APIConfig, len(steps))
	for i := range steps {
		cfg.APIs[i] = steps[i].api
	}
	cfg.URL = cfg.APIs[0].URL
	return cfg
}

// harStep 导入过程中的一个步骤：API 配置 + 原始录制（响应正文/头用于变量推断）
type harStep struct {
	api   APIConfig
	entry *harEntry
}

// harEntryIsRequest 判断一条记录是否为需要导入的接口请求
func harEntryIsRequest(entry *harEntry) bool {
	if entry == nil || entry.Request.URL == "" {
		return false
	}
	// 有 resourceType 时只认 fetch/xhr/document；没有则交给后续的 scheme 判断
	// document 是页面跳转与表单提交：服务端渲染的登录、下单流程全靠它，
	// 页面里的隐藏域（CSRF token 等）也要从它的响应里关联；脚本、样式、图片等静态资源不导入
	rt := strings.ToLower(strings.TrimSpace(entry.ResourceType))
	if rt != "" && rt != "fetch" && rt != "xhr" && rt != "document" {
		return false
	}

	u, err := url.Parse(entry.Request.URL)
	if err != nil {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

// harBuildAPI 把一条录制记录转成 API 配置
func harBuildAPI(entry *harEntry) *APIConfig {
	req := entry.Request
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = "GET"
	}

	headers := make(map[string]string, len(req.Headers))
	for _, h := range req.Headers {
		name := strings.TrimSpace(h.Name)
		if name == "" || strings.HasPrefix(name, ":") {
			continue
		}
		if harSkipHeaders[strings.ToLower(name)] {
			continue
		}
		headers[name] = h.Value
	}

	api := &APIConfig{
		URL:     req.URL,
		Method:  method,
		Headers: headers,
		Body:    harRequestBody(req.PostData),
		Weight:  1,
	}

	// 用录制到的状态码做断言：录制 401 的接口在压测时也应期望 401
	if entry.Response.Status > 0 {
		api.Verify = []VerifyConfig{{
			Type:   VerifyTypeStatusCode,
			Expect: entry.Response.Status,
		}}
	}

	return api
}

// harRequestBody 取请求体：优先 text，其次把表单 params 编码成 query string
func harRequestBody(post *harPostData) string {
	if post == nil {
		return ""
	}
	if post.Text != "" {
		return post.Text
	}
	if len(post.Params) == 0 {
		return ""
	}

	values := url.Values{}
	for _, p := range post.Params {
		if p.Name == "" {
			continue
		}
		values.Add(p.Name, p.Value)
	}
	return values.Encode()
}

// harStepName 生成步骤名，例如 step01_GET_users
//
// 名字既出现在报告里，也作为提取变量的前缀（变量 key 是「步骤名.变量名」），
// 因此不能带空格、斜杠和问号：占位符 {{.step01 GET /users.token}} 既难读，
// 又容易被模板解析当成表达式处理
func harStepName(index int, method, rawURL string) string {
	return fmt.Sprintf("step%02d_%s_%s", index, method, harURLSlug(rawURL))
}

// harURLSlug 把 URL 路径压成标识符片段：/api/v1/users?page=1 → api_v1_users
func harURLSlug(rawURL string) string {
	u, err := url.Parse(rawURL)
	path := rawURL
	if err == nil && u.Path != "" {
		path = u.Path
	}

	var b strings.Builder
	prevUnderscore := false
	for _, r := range path {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevUnderscore = false
		default:
			if !prevUnderscore && b.Len() > 0 {
				b.WriteByte('_')
				prevUnderscore = true
			}
		}
		if b.Len() >= 40 {
			break
		}
	}

	slug := strings.Trim(b.String(), "_")
	if slug == "" {
		return "root"
	}
	return slug
}
