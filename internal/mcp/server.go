/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 21:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 21:00:00
 * @FilePath: \go-stress\mcp\server.go
 * @Description: MCP（Model Context Protocol）HTTP 服务：让 AI 读写配置、生成用例
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/infra/metrics"
	"github.com/kamalyes/go-stress/internal/mcp/browser"
	"github.com/kamalyes/go-stress/internal/mcp/core"
	"github.com/kamalyes/go-stress/internal/mcp/discovery"
	"github.com/kamalyes/go-stress/internal/mcp/fsx"
	"github.com/kamalyes/go-stress/internal/mcp/ops"
	"github.com/kamalyes/go-stress/internal/mcp/remote"
	"github.com/kamalyes/go-stress/internal/mcp/stress"
)

const (
	// ProtocolVersion 默认协商版本（2025-03-26 的 Streamable HTTP）
	ProtocolVersion = "2025-03-26"
	// maxRequestBody 单个 JSON-RPC 请求上限，HAR 可能要几 MB
	maxRequestBody = 32 << 20
)

// jsonrpc 错误码
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternalError  = -32603
)

// rpcRequest JSON-RPC 2.0 请求
type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// rpcResponse JSON-RPC 2.0 响应
type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcErrorBody   `json:"error,omitempty"`
}

type rpcErrorBody struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Tool 一个 MCP 工具（工具定义在 core 包里，这里保留别名方便外部引用）
type Tool = core.Tool

// Server MCP 服务：只做 JSON-RPC 协议与传输，工具由各能力子包注册
type Server struct {
	log     logger.ILogger
	version string
	// reg 工具注册表与工作目录边界（mcp/core）
	reg *core.Registry
	// browserRT 浏览器模块（CDP、推流、光标、授权都在 mcp/browser 包里）
	browserRT *browser.Runtime

	// toolApprover 高风险工具（写文件/执行命令/启动压测等）的人工授权回调
	toolApproverMu sync.Mutex
	toolApprover   Approver
	// toolGrants 本进程内已放行的高风险工具；允许一次后同类操作不再反复弹卡
	toolGrants map[string]bool
	// remoteStore 远程 MCP 服务配置与工具发现状态（按需惰性初始化）
	remoteStore *remote.Store
}

// NewServer 创建 MCP 服务
func NewServer(log logger.ILogger, version string) *Server {
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	if version == "" {
		version = "devel"
	}
	s := &Server{
		log:     log,
		version: version,
		reg:     core.NewRegistry(version, "", core.DefaultRunsDir),
	}
	s.registerAll()
	s.enableBrowser()
	metrics.DefaultRegistry().SetMCPHealth(true, true, s.reg.Count(), "")
	return s
}

// registerAll 按能力域装配全部工具
func (s *Server) registerAll() {
	stress.Register(s.reg)
	fsx.Register(s.reg)
	discovery.Register(s.reg)
	ops.Register(s.reg)
}

// addTool 注册单个工具（浏览器模块通过回调注册）
func (s *Server) addTool(tool *core.Tool) {
	s.reg.Add(tool)
}

// SetWorkDir 指定文件与命令工具的活动目录（-workdir）
func (s *Server) SetWorkDir(dir string) { s.reg.SetWorkDir(dir) }

// WorkDir 返回文件与命令工具的活动目录
func (s *Server) WorkDir() string { return s.reg.WorkDir() }

// SetRunsDir 指定报告产物根目录（Master 用配置里的 artifact 目录，MCP 模式用 -runs-dir）
func (s *Server) SetRunsDir(dir string) { s.reg.SetRunsDir(dir) }

// RunsDir 返回报告产物根目录
func (s *Server) RunsDir() string { return s.reg.RunsDir() }

// ToolSpec 工具对外定义（Web 助手据此生成 function 定义）
type ToolSpec struct {
	Name        string
	Title       string
	Description string
	InputSchema map[string]any
	// Annotations MCP 工具注解：只读/破坏性/幂等/外部网络，规范化客户端与模型对工具的识别
	Annotations map[string]any
}

// Specs 按注册顺序返回全部工具定义
func (s *Server) Specs() []ToolSpec {
	names := s.reg.Names()
	out := make([]ToolSpec, 0, len(names))
	for _, name := range names {
		tool, ok := s.reg.Get(name)
		if !ok {
			continue
		}
		out = append(out, ToolSpec{
			Name:        tool.Name,
			Title:       toolTitle(tool),
			Description: tool.Description,
			InputSchema: tool.InputSchema,
			Annotations: toolAnnotations(tool),
		})
	}
	return out
}

// CallTool 以文本形式执行工具，供 Web 助手复用 MCP 能力
//
// 第二个返回值表示工具自身报错（模型可据此调整），第三个返回值是调用层错误（工具不存在等）
func (s *Server) CallTool(ctx context.Context, name string, args json.RawMessage) (out string, isErr bool, err error) {
	started := time.Now()
	defer func() {
		var metricErr error
		if err != nil {
			metricErr = err
		} else if isErr {
			metricErr = fmt.Errorf("工具执行返回错误")
		}
		metrics.DefaultRegistry().RecordMCPCall(name, time.Since(started), metricErr)
	}()
	tool, ok := s.reg.Get(name)
	if !ok {
		return "", false, fmt.Errorf("未知工具: %s", name)
	}
	if err := s.ensureToolAllowed(ctx, name, args); err != nil {
		return err.Error(), true, nil
	}
	callOut, callErr := tool.Call(ctx, args)
	if callErr != nil {
		return callErr.Error(), true, nil
	}
	text, err := renderResult(callOut)
	if err != nil {
		return "结果序列化失败: " + err.Error(), true, nil
	}
	return text, false, nil
}

// ensureToolAllowed 高风险工具执行前请求人工授权
//
// 没挂授权回调（终端 / MCP 直连）时保持原行为；Web 控制台在手动审批模式下弹卡片，
// 卡片带上真正要执行的命令 / 目标文件与危险提示，用户允许后记住授信范围：
// 整个工具（默认）或某类命令前缀（用户点了「同类都允许」）
func (s *Server) ensureToolAllowed(ctx context.Context, name string, args json.RawMessage) error {
	if !sensitiveTool(name) {
		return nil
	}
	detail := describeToolAction(name, args)
	grantKey := name
	if detail.RuleKey != "" {
		grantKey = name + "|" + detail.RuleKey
	}

	s.toolApproverMu.Lock()
	granted := s.toolGrants[name] || (grantKey != name && s.toolGrants[grantKey])
	approver := s.toolApprover
	s.toolApproverMu.Unlock()
	if granted || approver == nil {
		return nil
	}

	decision := approver(ctx, ApprovalRequest{
		Kind:      browser.ApprovalKindTool,
		Tool:      name,
		Reason:    detail.Reason,
		Command:   detail.Command,
		Path:      detail.Path,
		Warnings:  detail.Warnings,
		RuleKey:   detail.RuleKey,
		RuleLabel: detail.RuleLabel,
	})
	if !decision.Allowed {
		// 用户写了拒绝理由就原样回给模型：让它换个做法，而不是反复重试同一条命令
		if strings.TrimSpace(decision.Message) != "" {
			return fmt.Errorf("用户拒绝执行 %s：%s", name, strings.TrimSpace(decision.Message))
		}
		return fmt.Errorf("用户未授权执行 %s", name)
	}

	s.toolApproverMu.Lock()
	if s.toolGrants == nil {
		s.toolGrants = make(map[string]bool)
	}
	if decision.Rule != "" {
		// 只放行这一类（例如 git status 开头），其余命令继续逐次确认
		s.toolGrants[name+"|"+decision.Rule] = true
	} else {
		s.toolGrants[name] = true
	}
	s.toolApproverMu.Unlock()
	return nil
}

// toolActionDetail 授权卡片要展示的细节：命令、目标文件与危险提示
type toolActionDetail struct {
	Reason    string
	Command   string
	Path      string
	Warnings  []string
	RuleKey   string
	RuleLabel string
}

// describeToolAction 从工具入参里抽出用户真正需要看的东西
//
// 只挑高风险工具的已知字段，解析失败就当没有，绝不因为展示失败挡住执行
func describeToolAction(name string, args json.RawMessage) toolActionDetail {
	detail := toolActionDetail{Reason: "高风险操作，需要你确认后才会执行"}
	if len(args) == 0 {
		return detail
	}
	var input struct {
		Command string `json:"command"`
		Path    string `json:"path"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return detail
	}
	command := strings.TrimSpace(input.Command)
	if command != "" {
		detail.Command = command
		detail.Warnings = dangerousCommandWarnings(command)
		detail.Reason = "要在本机执行一条命令"
		if prefix := commandPrefix(command); prefix != "" {
			detail.RuleKey = prefix
			detail.RuleLabel = prefix + " 开头的命令"
		}
	}
	if path := strings.TrimSpace(input.Path); path != "" {
		detail.Path = path
		detail.Reason = "要改动工作目录里的文件"
	}
	return detail
}

// dangerousCommandWarnings 粗筛危险命令，只做提示不做拦截
func dangerousCommandWarnings(command string) []string {
	lower := strings.ToLower(command)
	checks := []struct {
		pattern string
		warning string
	}{
		{"rm -rf", "递归强制删除"},
		{"rm -fr", "递归强制删除"},
		{"mkfs", "格式化磁盘"},
		{"dd if=", "直接写块设备"},
		{"> /dev/sd", "覆写块设备"},
		{"chmod 777", "把权限放给所有人"},
		{"chown -r", "递归改属主"},
		{"sudo ", "以 root 身份执行"},
		{"curl", "从网络拉取内容"},
		{"| sh", "把下载内容直接交给 shell"},
		{"|sh", "把下载内容直接交给 shell"},
		{"git push --force", "强推覆盖远端历史"},
		{"git reset --hard", "丢弃本地未提交改动"},
		{"shutdown", "关机"},
		{"reboot", "重启机器"},
		{":(){", "fork 炸弹"},
	}
	seen := make(map[string]bool, 4)
	warnings := make([]string, 0, 4)
	for _, check := range checks {
		if strings.Contains(lower, check.pattern) && !seen[check.warning] {
			seen[check.warning] = true
			warnings = append(warnings, check.warning)
		}
	}
	return warnings
}

// commandPrefix 取命令的授信前缀：常见工具带子命令，其余只取第一个词
func commandPrefix(command string) string {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return ""
	}
	// 跳过前置的环境变量赋值：FOO=1 go test
	index := 0
	for index < len(fields) && strings.Contains(fields[index], "=") && !strings.HasPrefix(fields[index], "-") {
		index++
	}
	if index >= len(fields) {
		return ""
	}
	head := fields[index]
	// 管道、重定向这类开头没有授信意义，不做「同类都允许」
	if strings.ContainsAny(head, "|&;<>") {
		return ""
	}
	withSub := map[string]bool{
		"git": true, "go": true, "npm": true, "pnpm": true, "yarn": true,
		"docker": true, "kubectl": true, "helm": true, "cargo": true,
		"make": true, "systemctl": true, "brew": true, "python": true, "python3": true,
	}
	if withSub[head] && index+1 < len(fields) {
		next := fields[index+1]
		if !strings.HasPrefix(next, "-") && !strings.ContainsAny(next, "|&;<>") {
			return head + " " + next
		}
	}
	return head
}

// sensitiveTool 有副作用的工具：写文件、执行命令、启动压测、任意 JS 与远程工具
func sensitiveTool(name string) bool {
	// 远程 MCP 工具行为不可预知，一律走人工审批（审批策略可显式放行）
	if strings.HasPrefix(name, remoteToolPrefix) {
		return true
	}
	switch name {
	case "shell_run", "workspace_write", "workspace_edit",
		"stress_run", "stress_import_run", "stress_record", "browser_eval":
		return true
	}
	return false
}

// Handler 返回 http.Handler（处理 POST /mcp 的 Streamable HTTP 请求）
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(s.handle)
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Accept, Mcp-Session-Id")
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Cache-Control", "no-store")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST, OPTIONS")
		http.Error(w, "MCP Streamable HTTP 端点只接受 POST（JSON-RPC 2.0）", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBody))
	if err != nil {
		s.writeRPCError(w, nil, codeInvalidRequest, "读取请求体失败: "+err.Error())
		return
	}

	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		s.writeRPCError(w, nil, codeParseError, "请求体为空")
		return
	}

	// 批量请求：逐条处理，通知不产生响应
	if trimmed[0] == '[' {
		var batch []json.RawMessage
		if err := json.Unmarshal(trimmed, &batch); err != nil {
			s.writeRPCError(w, nil, codeParseError, "JSON-RPC 批量请求解析失败: "+err.Error())
			return
		}
		responses := make([]*rpcResponse, 0, len(batch))
		for _, raw := range batch {
			if resp := s.process(r.Context(), raw); resp != nil {
				responses = append(responses, resp)
			}
		}
		if len(responses) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		s.writeJSON(w, http.StatusOK, responses)
		return
	}

	resp := s.process(r.Context(), trimmed)
	if resp == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	s.writeJSON(w, http.StatusOK, resp)
}

// process 处理单条 JSON-RPC 消息；通知返回 nil
func (s *Server) process(ctx context.Context, raw json.RawMessage) *rpcResponse {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return errorResponse(nil, codeParseError, "JSON-RPC 解析失败: "+err.Error())
	}

	id := bytes.TrimSpace(req.ID)
	notification := len(id) == 0 || string(id) == "null"
	if notification {
		// 通知不产生响应（initialized / cancelled 等）
		return nil
	}
	if strings.TrimSpace(req.Method) == "" {
		return errorResponse(req.ID, codeInvalidRequest, "缺少 method")
	}

	result, rpcErr := s.dispatch(ctx, &req)
	if rpcErr != nil {
		return errorResponse(req.ID, rpcErr.Code, rpcErr.Message)
	}
	return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result}
}

func (s *Server) dispatch(ctx context.Context, req *rpcRequest) (any, *rpcErrorBody) {
	switch req.Method {
	case "initialize":
		return s.initialize(req.Params), nil

	case "ping":
		return map[string]any{}, nil

	case "tools/list":
		names := s.reg.Names()
		tools := make([]map[string]any, 0, len(names))
		for _, name := range names {
			tool, ok := s.reg.Get(name)
			if !ok {
				continue
			}
			item := map[string]any{
				"name":        tool.Name,
				"description": tool.Description,
				"inputSchema": tool.InputSchema,
				"annotations": toolAnnotations(tool),
			}
			if title := toolTitle(tool); title != "" {
				item["title"] = title
			}
			tools = append(tools, item)
		}
		return map[string]any{"tools": tools}, nil

	case "tools/call":
		return s.callTool(ctx, req.Params)

	case "resources/list":
		return s.listResources(), nil

	case "resources/templates/list":
		return map[string]any{"resourceTemplates": []any{}}, nil

	case "resources/read":
		return s.readResource(req.Params)

	case "prompts/list":
		return s.listPrompts(), nil

	case "prompts/get":
		return s.getPrompt(req.Params)

	default:
		return nil, &rpcErrorBody{Code: codeMethodNotFound, Message: "不支持的方法: " + req.Method}
	}
}

// initialize 协商协议版本并声明 tools 能力
func (s *Server) initialize(params json.RawMessage) map[string]any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)

	version := ProtocolVersion
	switch p.ProtocolVersion {
	case "2024-11-05", "2025-03-26", "2025-06-18":
		version = p.ProtocolVersion
	}

	return map[string]any{
		"protocolVersion": version,
		"capabilities": map[string]any{
			"tools":     map[string]any{"listChanged": false},
			"resources": map[string]any{"subscribe": false, "listChanged": false},
			"prompts":   map[string]any{"listChanged": false},
		},
		"serverInfo": map[string]any{
			"name":    "go-stress",
			"version": s.version,
		},
		"instructions": "你是接入 go-stress 的压测 Agent，按 Claude Code 式工作流推进：背景 → 前置条件 → 编号步骤 → 每步验证。" +
			"1) 多步任务先把用户原话交给 workflow_match 识别最匹配的标准工作流（看 recommended.confidence 与 matched_keywords），再用 workflow_get 读取完整背景、前置条件、步骤、通过条件与 plan_template；不确定时用 workflow_list 浏览；" +
			"2) 开工前用 task_plan 提交 title / background / prerequisites / 编号步骤（status=todo），每推进一步整表更新 todo/doing/done；" +
			"3) 默认闭环：stress_config_schema / stress_examples → stress_quick_config → stress_validate_config → " +
			"stress_run（先 concurrency=1、requests=1 小流量）→ cluster_run（按需放大）→ stress_report_analyze / stress_goal_check；" +
			"4) 不凭记忆编字段，未校验不试跑；同一操作失败两次就停下换方案或问用户；用户说先别跑时只产出校验配置，不调用任何 *_run 工具；" +
			"5) 工具清单里的 annotations 标明了 readOnlyHint / destructiveHint / openWorldHint：写操作与外部发压要先讲清影响，只读探测优先",
	}
}

// callTool 执行工具；工具自身失败写在 result.isError，不占用 JSON-RPC 错误
func (s *Server) callTool(ctx context.Context, params json.RawMessage) (any, *rpcErrorBody) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &rpcErrorBody{Code: codeInvalidParams, Message: "tools/call 参数解析失败: " + err.Error()}
	}

	tool, ok := s.reg.Get(p.Name)
	if !ok {
		return nil, &rpcErrorBody{Code: codeInvalidParams, Message: "未知工具: " + p.Name}
	}

	if err := s.ensureToolAllowed(ctx, p.Name, p.Arguments); err != nil {
		return toolResult(err.Error(), true), nil
	}

	out, err := tool.Call(ctx, p.Arguments)
	if err != nil {
		return toolResult(err.Error(), true), nil
	}
	text, err := renderResult(out)
	if err != nil {
		return toolResult("结果序列化失败: "+err.Error(), true), nil
	}
	return toolResult(text, false), nil
}

// renderResult 工具结果统一转成文本（字符串原样，其余缩进 JSON）
func renderResult(value any) (string, error) {
	if value == nil {
		return "", nil
	}
	if text, ok := value.(string); ok {
		return text, nil
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func toolResult(text string, isError bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isError,
	}
}

func errorResponse(id json.RawMessage, code int, message string) *rpcResponse {
	return &rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &rpcErrorBody{Code: code, Message: message},
	}
}

func (s *Server) writeRPCError(w http.ResponseWriter, id json.RawMessage, code int, message string) {
	if id == nil {
		var raw json.RawMessage
		id = raw
	}
	s.writeJSON(w, http.StatusOK, errorResponse(id, code, message))
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		s.log.WarnKV("MCP 响应写出失败", "error", err)
	}
}

// Serve 启动 HTTP 监听并阻塞
func (s *Server) Serve(bind string, port int) error {
	addr := fmt.Sprintf("%s:%d", bind, port)
	server := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		// 不设 WriteTimeout：stress_run 可能跑满几分钟
	}
	s.log.InfoKV("🧠 MCP HTTP 服务已启动", "url", "http://"+addr+"/mcp", "tools", s.reg.Count())
	return server.ListenAndServe()
}
