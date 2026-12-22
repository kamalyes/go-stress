/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\debug.go
 * @Description: 单接口调试：先发一次真实请求看通不通，再决定要不要对它压测
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/executor"
	"github.com/kamalyes/go-stress/pkg/scripting"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/kamalyes/go-stress/pkg/verify"
	"gopkg.in/yaml.v3"
)

const (
	// caseDebugDefaultTimeout 调试请求的默认超时：人工点一次按钮，等十秒足够
	caseDebugDefaultTimeout = 10 * time.Second
	// caseDebugMaxTimeout 调试请求的超时上限，避免一次误填把连接挂住
	caseDebugMaxTimeout = 60 * time.Second
	// caseDebugMaxBody 回显的响应体上限，超出部分只给字节数
	caseDebugMaxBody = 8 << 10
)

// DebugConfig 复用单接口调试引擎：给定 typed 配置与接口直接发一次真实请求（积木单步试跑）
//
// [EN] Reuses the single-API debug engine: sends one real request for the given typed config and API
// [EN] (used by building-block single-node debugging).
func DebugConfig(ctx context.Context, cfg *config.Config, api *config.APIConfig, req *consolepb.DebugCaseRequest, secrets SecretApplier) *consolepb.CaseDebugResult {
	if cfg == nil {
		cfg = &config.Config{}
	}
	if secrets != nil {
		secrets.Apply(cfg)
	}
	return executeCaseDebug(ctx, api, cfg, req)
}

// Debug 用用例里的单个接口发一次真实请求
//
// [EN] Sends a single real request for one API of the case.
func (s *Store) Debug(ctx context.Context, req *consolepb.DebugCaseRequest, secrets SecretApplier) (*consolepb.CaseDebugResult, error) {
	entry, err := s.EntryPath(req.GetCaseId())
	if err != nil {
		return nil, err
	}

	loader := config.NewLoader().WithLogger(s.logger)
	// 调试页选了环境就按该环境重新加载：host / 公共头 / 变量都要在合并 API 之前落定
	if env := strings.TrimSpace(req.GetEnvironment()); env != "" {
		loader = loader.WithEnvironment(env)
	}
	cfg, err := loader.LoadFromFile(entry)
	if err != nil {
		return nil, fmt.Errorf("用例解析失败: %w", err)
	}
	if cfg.Protocol != "" && cfg.Protocol != config.ProtocolHTTP {
		return nil, fmt.Errorf("接口调试暂只支持 HTTP，当前协议 %s", cfg.Protocol)
	}

	// 与下发任务同一口径注入凭证：调试和压测用到的是同一份实际值
	if secrets != nil {
		secrets.Apply(cfg)
	}

	api, err := pickDebugAPI(cfg, req.GetApiName(), int(req.GetApiIndex()))
	if err != nil {
		return nil, err
	}

	result := executeCaseDebug(ctx, api, cfg, req)
	s.logger.InfoKV("接口调试完成", "case_id", req.GetCaseId(), "api", result.GetApi(),
		"url", result.GetUrl(), "status", result.GetStatus(), "elapsed_ms", result.GetElapsedMs(), "error", result.GetError())
	return result, nil
}

// pickDebugAPI 从用例里挑出要调试的接口
//
// 优先按名称匹配，其次按序号；用例没有 apis 段时返回 nil，
// 表示直接调试顶层配置（单接口用例就是这样写的）。
//
// [EN] Picks the API to debug by name first and index second. Returns nil when the case has no
// [EN] apis section, meaning the top-level configuration is debugged directly.
func pickDebugAPI(cfg *config.Config, name string, index int) (*config.APIConfig, error) {
	if len(cfg.APIs) == 0 {
		if strings.TrimSpace(name) != "" {
			return nil, fmt.Errorf("用例没有 apis 段，不存在接口 %s", name)
		}
		return nil, nil
	}
	name = strings.TrimSpace(name)
	if name != "" {
		for i := range cfg.APIs {
			if cfg.APIs[i].Name == name {
				return &cfg.APIs[i], nil
			}
		}
		return nil, fmt.Errorf("用例里没有名为 %s 的接口", name)
	}
	if index < 0 || index >= len(cfg.APIs) {
		return nil, fmt.Errorf("接口序号 %d 超出范围（共 %d 个接口）", index, len(cfg.APIs))
	}
	return &cfg.APIs[index], nil
}

// executeCaseDebug 按「接口 > 公共配置 > 入参覆盖」的优先级组装并发送请求
//
// [EN] Assembles and sends one request with API > common config > override precedence.
func executeCaseDebug(ctx context.Context, api *config.APIConfig, cfg *config.Config, req *consolepb.DebugCaseRequest) *consolepb.CaseDebugResult {
	method := FirstNonEmpty(req.GetMethod(), debugAPIMethod(api), cfg.Method, http.MethodGet)
	targetURL := FirstNonEmpty(req.GetUrl(), debugAPIURL(api, cfg))
	if targetURL != "" && !strings.Contains(targetURL, "://") {
		targetURL = "http://" + targetURL
	}

	headers := make(map[string]string, len(cfg.Headers)+len(debugAPIHeaders(api))+len(req.GetHeaders()))
	for key, value := range cfg.Headers {
		headers[key] = value
	}
	for key, value := range debugAPIHeaders(api) {
		headers[key] = value
	}
	for key, value := range req.GetHeaders() {
		headers[key] = value
	}

	body := req.GetBody()
	if body == "" && api != nil {
		body = api.Body
	}
	if body == "" {
		body = cfg.Body
	}

	result := &consolepb.CaseDebugResult{Method: strings.ToUpper(method), Url: targetURL, Environment: req.GetEnvironment()}
	if api != nil {
		result.Api = api.Name
	}

	// 前置/后置处理器：只有调用方显式打开才执行
	var (
		procRunner *executor.ProcessorRunner
		procVars   map[string]string
		replacer   *executor.VariableReplacer
	)
	if req.GetRunProcessors() && cfg != nil {
		procRunner = executor.NewProcessorRunner(cfg, logger.NewEmptyLogger())
		defer func() { _ = procRunner.Close() }()
		result.ProcessorsRun = true

		procVars = debugVariables(cfg)
		resolver := cfg.VarResolver
		if resolver == nil {
			resolver = config.NewVariableResolver()
			if err := resolver.SetFunctions(cfg.Functions); err != nil {
				result.Error = err.Error()
				return result
			}
			resolver.SetVariables(cfg.Variables)
		}
		replacer = executor.NewVariableReplacer(resolver, procVars, logger.NewEmptyLogger())

		if err := procRunner.Run(ctx, config.ProcessorPhasePre, api, procVars, replacer); err != nil {
			// 与压测一致：前置按 stop 策略失败时请求根本不发，结果里给出原因
			result.ProcessorError = err.Error()
			result.Variables = procVars
			return result
		}
		targetURL = replacer.ReplaceString(targetURL)
		for key, value := range headers {
			headers[key] = replacer.ReplaceString(value)
		}
		body = replacer.ReplaceString(body)
		result.Url = targetURL
	}

	// 脚本钩子：lua / js / go / exec 四类引擎，调试时按需真实执行
	var (
		scriptSession  scripting.Session
		scriptReqHook  scripting.Program
		scriptRespHook scripting.Program
		scriptTimeout  time.Duration
	)
	if req.GetRunScripts() && cfg != nil {
		log := logger.NewEmptyLogger()
		runner, scriptErr := executor.NewScriptRunner(cfg, log)
		if scriptErr != nil {
			result.ScriptError = scriptErr.Error()
		} else if hooks, hookErr := runner.HooksFor(api); hookErr != nil {
			result.ScriptError = hookErr.Error()
		} else if hooks != nil && (hooks.Request != nil || hooks.Response != nil) {
			scriptSession = hooks.Engine.NewSession(scripting.SessionOptions{
				Logger:  log,
				Statics: runner.Statics(),
				Command: hooks.Command,
				Env:     hooks.Env,
			})
			defer scriptSession.Close()
			scriptReqHook, scriptRespHook, scriptTimeout = hooks.Request, hooks.Response, hooks.Timeout
			result.ScriptsRun = true
			result.ScriptEngine = hooks.Engine.Name()
			// 脚本读写的是同一张变量表：前置处理器没开时也要给它一份初始值
			if procVars == nil {
				procVars = debugVariables(cfg)
			}
		}
	}

	if scriptSession != nil && scriptReqHook != nil {
		scriptReq := scripting.Request{Method: strings.ToUpper(method), URL: targetURL, Headers: headers, Body: body}
		if runErr := scriptSession.Run(ctx, scriptReqHook, scriptTimeout, procVars, &scriptReq, nil); runErr != nil {
			result.ScriptError = runErr.Error()
			result.Variables = procVars
			return result
		}
		// 脚本改写后的内容直接作用在本次请求上，也要回显
		method, targetURL, headers, body = scriptReq.Method, scriptReq.URL, scriptReq.Headers, scriptReq.Body
		result.Method, result.Url = strings.ToUpper(method), targetURL
	}

	result.RequestHeaders = headers
	result.RequestBody = body

	timeout := caseDebugDefaultTimeout
	if req.GetTimeoutSeconds() > 0 {
		timeout = time.Duration(req.GetTimeoutSeconds()) * time.Second
	}
	if timeout > caseDebugMaxTimeout {
		timeout = caseDebugMaxTimeout
	}

	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, result.Method, targetURL, reader)
	if err != nil {
		result.Error = fmt.Sprintf("构造请求失败: %v", err)
		return result
	}
	for key, value := range headers {
		httpReq.Header.Set(key, value)
	}

	client := newDebugClient(timeout, debugFollowRedirects(cfg, req), debugInsecureSkipVerify(req))
	started := time.Now()
	resp, err := client.Do(httpReq)
	result.ElapsedMs = clampInt32(time.Since(started).Milliseconds())
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer resp.Body.Close()

	result.Status = int32(resp.StatusCode)
	result.Headers = flattenHeaders(resp.Header)
	result.SetCookies = append([]string(nil), resp.Header.Values("Set-Cookie")...)

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, caseDebugMaxBody+1))
	result.BodyBytes = clampInt32(int64(len(raw)))
	if len(raw) > caseDebugMaxBody {
		raw = raw[:caseDebugMaxBody]
		result.BodyTruncated = true
	}
	result.Body = string(raw)

	// 断言在拿到响应后就地校验：调试页据此判断这次请求到底算不算通过
	result.Assertions = evaluateCaseAssertions(
		debugVerifyRules(api, cfg), resp.StatusCode, resp.Header, raw, time.Duration(result.ElapsedMs)*time.Millisecond)
	// 提取器同样就地跑一遍：只读响应算值，不写变量表，也不影响下一次请求
	result.Extractors = evaluateCaseExtractors(api, headers, body, resp.StatusCode, resp.Header, raw)

	// 响应钩子：拿到响应与提取结果后再跑，脚本里能读到 response_body / status
	if scriptSession != nil && scriptRespHook != nil {
		scriptResp := &scripting.Response{
			StatusCode: resp.StatusCode,
			Headers:    flattenHeaders(resp.Header),
			Body:       string(raw),
			Duration:   time.Duration(result.ElapsedMs) * time.Millisecond,
		}
		if runErr := scriptSession.Run(ctx, scriptRespHook, scriptTimeout, procVars, nil, scriptResp); runErr != nil {
			result.ScriptError = runErr.Error()
		}
	}

	// 后置处理器：把这次响应按配置写回库/缓存/消息队列
	if procRunner != nil && procRunner.HasPhase(config.ProcessorPhasePost) {
		restore := procRunner.SeedResponse(procVars, &types.Response{
			StatusCode: resp.StatusCode,
			Headers:    flattenHeaders(resp.Header),
			Body:       raw,
		})
		if procErr := procRunner.Run(ctx, config.ProcessorPhasePost, api, procVars, replacer); procErr != nil {
			result.ProcessorError = procErr.Error()
		}
		restore()
	}
	if procVars != nil {
		result.Variables = procVars
	}
	return result
}

// debugVariables 调试用的初始变量表：用例声明的静态变量先落进去
//
// [EN] Builds the initial debug variable table from static case variables.
func debugVariables(cfg *config.Config) map[string]string {
	if cfg == nil || len(cfg.Variables) == 0 {
		return map[string]string{}
	}
	vars := make(map[string]string, len(cfg.Variables))
	for key, value := range cfg.Variables {
		vars[key] = fmt.Sprintf("%v", value)
	}
	return vars
}

// newDebugClient 按调试参数构造客户端
//
// [EN] Builds the HTTP client used for debugging.
func newDebugClient(timeout time.Duration, followRedirects, insecureSkipVerify bool) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if insecureSkipVerify {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	client := &http.Client{Timeout: timeout, Transport: transport}
	if !followRedirects {
		client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	return client
}

// debugFollowRedirects 解析是否跟随重定向：入参优先，其次用例配置
//
// [EN] Resolves whether to follow redirects, preferring the override over the case configuration.
func debugFollowRedirects(cfg *config.Config, req *consolepb.DebugCaseRequest) bool {
	if req.FollowRedirects != nil {
		return req.GetFollowRedirects()
	}
	if cfg != nil && cfg.HTTP != nil {
		return cfg.HTTP.FollowRedirects
	}
	return true
}

// debugInsecureSkipVerify 解析是否跳过证书校验：只有显式打开才跳过
//
// [EN] Resolves whether to skip TLS verification; only an explicit true enables it.
func debugInsecureSkipVerify(req *consolepb.DebugCaseRequest) bool {
	return req.InsecureSkipVerify != nil && req.GetInsecureSkipVerify()
}

// debugVerifyRules 取生效的断言规则：接口级覆盖公共级，与任务执行口径一致
//
// [EN] Returns effective verification rules: API-level overrides common-level.
func debugVerifyRules(api *config.APIConfig, cfg *config.Config) []config.VerifyConfig {
	if api != nil && len(api.Verify) > 0 {
		return api.Verify
	}
	if cfg != nil && cfg.Verify != nil {
		return []config.VerifyConfig{*cfg.Verify}
	}
	return nil
}

// evaluateCaseAssertions 用与压测同一套验证器校验响应
//
// [EN] Evaluates response assertions with the same verifier used by load runs.
func evaluateCaseAssertions(
	rules []config.VerifyConfig,
	status int,
	headers http.Header,
	body []byte,
	elapsed time.Duration,
) []*consolepb.CaseDebugAssertion {
	if len(rules) == 0 {
		return nil
	}
	out := make([]*consolepb.CaseDebugAssertion, 0, len(rules))
	for i := range rules {
		rule := rules[i]
		target := &verify.Response{
			StatusCode: status,
			Headers:    flattenHeaders(headers),
			Body:       body,
			Duration:   elapsed,
		}
		ok, err := verify.NewHTTPVerifier(&rule).Verify(target)

		item := &consolepb.CaseDebugAssertion{
			Type:        string(rule.Type),
			Jsonpath:    rule.JSONPath,
			Description: rule.Description,
			Operator:    string(rule.Operator),
			Expect:      FormatAssertValue(rule.Expect),
			Ok:          ok,
		}
		if err != nil {
			item.Error = err.Error()
		}
		if len(target.Verifications) > 0 {
			last := target.Verifications[len(target.Verifications)-1]
			if item.Expect == "" {
				item.Expect = last.Expect
			}
			item.Actual = last.Actual
			item.Message = last.Message
			if item.Description == "" {
				item.Description = last.Description
			}
			if item.Operator == "" {
				item.Operator = last.Operator
			}
		}
		out = append(out, item)
	}
	return out
}

// evaluateCaseExtractors 用与压测同一套提取器算一遍变量值
//
// [EN] Evaluates response extractors with the same extractor manager used by load runs.
func evaluateCaseExtractors(
	api *config.APIConfig,
	reqHeaders map[string]string,
	reqBody string,
	status int,
	respHeaders http.Header,
	body []byte,
) []*consolepb.CaseDebugExtractor {
	if api == nil || len(api.Extractors) == 0 {
		return nil
	}
	manager, err := executor.NewExtractorManager(api.Extractors, logger.NewEmptyLogger())
	if err != nil {
		return []*consolepb.CaseDebugExtractor{{Error: err.Error()}}
	}

	// 提取器自己声明的默认值：取不到时按配置兜底，与任务执行口径一致
	defaults := make(map[string]string, len(api.Extractors))
	for _, item := range api.Extractors {
		if item.Default != "" {
			defaults[item.Name] = item.Default
		}
	}

	ctx := &executor.ExtractorContext{
		Request: &types.Request{Body: reqBody, Headers: reqHeaders},
		Response: &types.Response{
			StatusCode: status,
			Headers:    flattenHeaders(respHeaders),
			Body:       body,
		},
		Variables: map[string]string{},
	}
	values := manager.ExtractAll(ctx, defaults)

	out := make([]*consolepb.CaseDebugExtractor, 0, len(api.Extractors))
	for _, item := range api.Extractors {
		result := &consolepb.CaseDebugExtractor{
			Name:     item.Name,
			Type:     string(item.Type),
			Jsonpath: item.JSONPath,
		}
		if value, ok := values[item.Name]; ok {
			result.Value = value
		} else {
			result.Error = "未取到值：检查表达式或响应结构"
		}
		out = append(out, result)
	}
	return out
}

// debugAPIMethod / debugAPIHeaders / debugAPIURL 兼容 api 为空（单接口用例）
//
// [EN] Helpers tolerant of a nil API (single-endpoint cases).
func debugAPIMethod(api *config.APIConfig) string {
	if api == nil {
		return ""
	}
	return api.Method
}

func debugAPIHeaders(api *config.APIConfig) map[string]string {
	if api == nil {
		return nil
	}
	return api.Headers
}

func debugAPIURL(api *config.APIConfig, cfg *config.Config) string {
	if api == nil {
		return cfg.URL
	}
	if api.URL != "" {
		return api.URL
	}
	host := api.Host
	if host == "" {
		host = cfg.Host
	}
	return strings.TrimRight(host, "/") + "/" + strings.TrimLeft(api.Path, "/")
}

// debugCaseDoc 生成用例时的最小配置结构：只写跑得起来必需的字段
//
// [EN] Minimal case document written when saving a debugged request.
type debugCaseDoc struct {
	Protocol    string            `yaml:"protocol"`
	Host        string            `yaml:"host,omitempty"`
	Concurrency uint64            `yaml:"concurrency"`
	Requests    uint64            `yaml:"requests"`
	Timeout     string            `yaml:"timeout,omitempty"`
	Headers     map[string]string `yaml:"headers,omitempty"`
	APIs        []debugCaseAPI    `yaml:"apis"`
}

type debugCaseAPI struct {
	Name    string            `yaml:"name,omitempty"`
	Method  string            `yaml:"method"`
	Path    string            `yaml:"path,omitempty"`
	URL     string            `yaml:"url,omitempty"`
	Headers map[string]string `yaml:"headers,omitempty"`
	Body    string            `yaml:"body,omitempty"`
}

// SaveDebugCase 用调试参数生成一份新用例
//
// [EN] Creates a new case from debug parameters.
func (s *Store) SaveDebugCase(req *consolepb.SaveCaseFromDebugRequest) (*consolepb.SaveCaseFromDebugResponse, error) {
	target := strings.TrimSpace(req.GetUrl())
	if target == "" {
		return nil, fmt.Errorf("缺少接口地址，无法保存")
	}

	method := strings.ToUpper(strings.TrimSpace(req.GetMethod()))
	if method == "" {
		method = http.MethodGet
	}
	concurrency := req.GetConcurrency()
	if concurrency == 0 {
		concurrency = 10
	}
	requests := req.GetRequests()
	if requests == 0 {
		requests = 100
	}
	timeout := req.GetTimeoutSeconds()
	if timeout <= 0 {
		timeout = int32(caseDebugDefaultTimeout / time.Second)
	}

	host, path := splitDebugTarget(target)
	api := debugCaseAPI{
		Name:    strings.TrimSpace(req.GetApiName()),
		Method:  method,
		Headers: req.GetHeaders(),
		Body:    req.GetBody(),
	}
	// 能拆出 host 时只写 path：换环境只换 host 即可；拆不出来才退回完整 url
	if host != "" {
		api.Path = path
	} else {
		api.URL = target
	}
	doc := debugCaseDoc{
		Protocol:    "http",
		Host:        host,
		Concurrency: uint64(concurrency),
		Requests:    uint64(requests),
		Timeout:     fmt.Sprintf("%ds", timeout),
		APIs:        []debugCaseAPI{api},
	}
	data, err := yaml.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("生成用例失败: %w", err)
	}

	name := strings.TrimSpace(req.GetName())
	if name == "" {
		name = "调试用例"
	}
	created, err := s.Create(&consolepb.CreateCaseRequest{
		Name:     name,
		FolderId: req.GetFolderId(),
		Content:  string(data),
		Filename: "case.yaml",
	})
	if err != nil {
		return nil, err
	}
	s.logger.InfoKV("调试请求已保存为用例", "source_case", req.GetCaseId(),
		"case_id", created.GetCase().GetId(), "name", created.GetCase().GetName())
	return &consolepb.SaveCaseFromDebugResponse{Case: created.GetCase()}, nil
}

// splitDebugTarget 把完整地址拆成 host + path：换环境时只换 host 就够
//
// [EN] Splits a full URL into host and path so switching environments only changes the host.
func splitDebugTarget(target string) (string, string) {
	parsed, err := url.Parse(target)
	if err != nil || parsed.Host == "" {
		return "", target
	}
	host := parsed.Scheme + "://" + parsed.Host
	path := parsed.Path
	if parsed.RawQuery != "" {
		path += "?" + parsed.RawQuery
	}
	if path == "" {
		path = "/"
	}
	return host, path
}

// flattenHeaders 把多值响应头拍平成一行，便于前端逐行展示
//
// [EN] Flattens multi-value headers into comma-joined single lines.
func flattenHeaders(header http.Header) map[string]string {
	if len(header) == 0 {
		return nil
	}
	out := make(map[string]string, len(header))
	keys := make([]string, 0, len(header))
	for key := range header {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		out[key] = strings.Join(header[key], ", ")
	}
	return out
}
