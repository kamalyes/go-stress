/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 21:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 21:10:00
 * @FilePath: \go-stress\assistant\approval.go
 * @Description: 人工授权：工具挂起等待用户在控制台点允许，超时自动拒绝
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/infra/metrics"
	"github.com/kamalyes/go-stress/internal/mcp"
)

const (
	// approvalTimeout 授权等待上限：超时按拒绝处理，避免整轮会话被挂死
	approvalTimeout = 120 * time.Second
	// maxApprovalBody 裁决请求体上限
	maxApprovalBody = 4 << 10
	// approvalPathPrefix 裁决接口路径前缀
	approvalPathPrefix = "/approvals/"

	// ApprovalModeManual 手动审批：白名单外操作逐次弹卡片
	ApprovalModeManual = "manual"
	// ApprovalModeAuto 自动审批：白名单外直接放行并记录审计
	ApprovalModeAuto = "auto"
	// ApprovalModeFull 完全访问：不经审批直接执行
	ApprovalModeFull = "full"
	// ApprovalModeCustom 自定义：不弹卡片，只按配置文件白名单放行
	ApprovalModeCustom = "custom"
)

// normalizeApprovalMode 校验审批模式，未知值返回 false
func normalizeApprovalMode(mode string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ApprovalModeManual:
		return ApprovalModeManual, true
	case ApprovalModeAuto:
		return ApprovalModeAuto, true
	case ApprovalModeFull:
		return ApprovalModeFull, true
	case ApprovalModeCustom:
		return ApprovalModeCustom, true
	}
	return "", false
}

// ApprovalMode 当前审批模式；未配置时按手动审批
func (s *Service) ApprovalMode() string {
	s.mu.RLock()
	mode := s.settings.ApprovalMode
	s.mu.RUnlock()
	if normalized, ok := normalizeApprovalMode(mode); ok {
		return normalized
	}
	return ApprovalModeManual
}

// ApprovalPrompt 授权卡片内容（SSE 下发）
type ApprovalPrompt struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	Host           string `json:"host,omitempty"`
	Tool           string `json:"tool,omitempty"`
	Reason         string `json:"reason,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	// Command 将要执行的命令：卡片上原样展开，别让用户盲批
	Command string `json:"command,omitempty"`
	// Path 将要写入 / 修改的文件
	Path string `json:"path,omitempty"`
	// Warnings 危险操作提示（rm -rf、curl | sh 等）
	Warnings []string `json:"warnings,omitempty"`
	// RuleKey / RuleLabel 「同类都允许」的授信键与文案
	RuleKey   string `json:"rule_key,omitempty"`
	RuleLabel string `json:"rule_label,omitempty"`
}

// approvalWaiter 一次挂起的授权请求
type approvalWaiter struct {
	ch chan mcp.ApprovalDecision
	// prompt/sessionID/createdAt 供 Agent Hub 展示「谁在等批、等了多久」
	prompt    *ApprovalPrompt
	sessionID string
	createdAt time.Time
}

// emitContextKey 把本轮 emit 塞进 context，让工具调用能把卡片推给前端
type emitContextKey struct{}

// withEmit 绑定本轮事件回调
func withEmit(ctx context.Context, emit func(Event)) context.Context {
	if emit == nil {
		return ctx
	}
	return context.WithValue(ctx, emitContextKey{}, emit)
}

// emitFromContext 取本轮事件回调；没有回调说明是非交互场景
func emitFromContext(ctx context.Context) (func(Event), bool) {
	emit, ok := ctx.Value(emitContextKey{}).(func(Event))
	return emit, ok
}

// EnableApprovals 挂载人工授权回调
//
// 只在 Web 控制台调用：终端会话没有授权入口，挂起只会白等 120 秒
func (s *Service) EnableApprovals() {
	if s.tools == nil {
		return
	}
	s.tools.SetApprover(s.approveTool)
}

// approveTool 实现 mcp.Approver：先过可执行门禁，再按规则化策略与审批模式裁决
func (s *Service) approveTool(ctx context.Context, request mcp.ApprovalRequest) mcp.ApprovalDecision {
	// 可执行门禁优先于策略与审批模式：用户没明确要求的 push / 强推 / 删 CI 一律拦截
	if blocked := evaluateGate(ctx, request); blocked != nil {
		s.log.WarnKV("内置门禁拦截", "gate", blocked.Gate, "tool", request.Tool, "command", request.Command)
		s.auditApproval(request, false, blocked.Message)
		metrics.DefaultRegistry().RecordApproval("auto_deny")
		return mcp.ApprovalDecision{Allowed: false, Message: blocked.Message}
	}

	// 规则化策略优先于审批模式：命中的策略就是最终结论，不再弹卡片
	if s.policies != nil {
		action, matched := s.policies.Evaluate(request)
		switch action {
		case PolicyActionAllow:
			reason := "策略放行: " + policyLabel(matched)
			s.log.InfoKV("审批策略放行", "policy", policyLabel(matched),
				"host", request.Host, "tool", request.Tool)
			s.auditApproval(request, true, reason)
			metrics.DefaultRegistry().RecordApproval("auto_allow")
			return mcp.ApprovalDecision{Allowed: true, Scope: mcp.ApprovalScopeSession, Message: reason}
		case PolicyActionDeny:
			reason := "策略拒绝: " + policyLabel(matched)
			s.log.WarnKV("审批策略拒绝", "policy", policyLabel(matched),
				"host", request.Host, "tool", request.Tool)
			s.auditApproval(request, false, reason)
			metrics.DefaultRegistry().RecordApproval("auto_deny")
			return mcp.ApprovalDecision{Allowed: false, Message: reason}
		}
	}

	switch s.ApprovalMode() {
	case ApprovalModeAuto, ApprovalModeFull:
		// 两种模式当前行为一致：都自动放行区别留到接入更多敏感动作时按风险分级，
		// 现在只记录审计，便于回溯「哪些域名是在免审批下被访问的」
		s.log.InfoKV("审批模式自动放行", "mode", s.ApprovalMode(),
			"host", request.Host, "tool", request.Tool, "reason", request.Reason)
		s.auditApproval(request, true, "审批模式自动放行: "+s.ApprovalMode())
		metrics.DefaultRegistry().RecordApproval("auto_allow")
		return mcp.ApprovalDecision{Allowed: true, Scope: mcp.ApprovalScopeSession}
	case ApprovalModeCustom:
		// 不弹卡片：只允许配置文件与永久白名单，走到这里说明未被配置放行
		s.log.WarnKV("自定义审批模式仅允许配置白名单内的域名",
			"host", request.Host, "tool", request.Tool)
		s.auditApproval(request, false, "自定义审批模式未命中白名单")
		metrics.DefaultRegistry().RecordApproval("auto_deny")
		return mcp.ApprovalDecision{}
	}

	// 定时任务无人值守：工具类直接放行并留痕，浏览器域名仍维持拒绝，避免后台乱访问站点
	if isAutomationRun(ctx) {
		if request.Kind == mcp.ApprovalKindTool {
			s.auditApproval(request, true, "定时任务自动放行")
			metrics.DefaultRegistry().RecordApproval("auto_allow")
			return mcp.ApprovalDecision{Allowed: true, Scope: mcp.ApprovalScopeSession}
		}
		s.auditApproval(request, false, "定时任务不访问浏览器域名")
		metrics.DefaultRegistry().RecordApproval("auto_deny")
		return mcp.ApprovalDecision{}
	}

	emit, ok := emitFromContext(ctx)
	if !ok {
		// 没有前端可交互：浏览器域名维持拒绝并提示配置方式；
		// 高风险工具（终端 REPL 场景）直接放行，否则终端里不能用 shell / 文件工具
		if request.Kind == mcp.ApprovalKindTool {
			metrics.DefaultRegistry().RecordApproval("auto_allow")
			return mcp.ApprovalDecision{Allowed: true, Scope: mcp.ApprovalScopeSession}
		}
		metrics.DefaultRegistry().RecordApproval("deny")
		return mcp.ApprovalDecision{}
	}

	s.approvalSeq.Add(1)
	id := fmt.Sprintf("ap-%d", s.approvalSeq.Load())
	prompt := &ApprovalPrompt{
		ID:             id,
		Kind:           request.Kind,
		Host:           request.Host,
		Tool:           request.Tool,
		Reason:         request.Reason,
		Command:        request.Command,
		Path:           request.Path,
		Warnings:       request.Warnings,
		RuleKey:        request.RuleKey,
		RuleLabel:      request.RuleLabel,
		TimeoutSeconds: int(approvalTimeout / time.Second),
	}
	waiter := &approvalWaiter{
		ch:     make(chan mcp.ApprovalDecision, 1),
		prompt: prompt,
		// 会话 ID 由 run 放进 context：Hub 据此把授权挂回对应会话
		sessionID: sessionIDFromContext(ctx),
		createdAt: time.Now(),
	}

	s.approvalMu.Lock()
	if s.approvals == nil {
		s.approvals = make(map[string]*approvalWaiter, 2)
	}
	s.approvals[id] = waiter
	s.approvalMu.Unlock()
	defer s.clearApproval(id)

	emit(Event{Type: "approval", Approval: prompt})

	var decision mcp.ApprovalDecision
	timer := time.NewTimer(approvalTimeout)
	defer timer.Stop()

	answered := false
	select {
	case decision = <-waiter.ch:
		answered = true
	case <-timer.C:
		s.log.WarnKV("等待授权超时，按拒绝处理", "host", request.Host, "tool", request.Tool)
	case <-ctx.Done():
	}

	allowed := decision.Allowed
	result := Event{Type: "approval_result", Approval: prompt, OK: &allowed, Scope: decision.Scope}
	if !answered {
		result.Message = "等待超时，已拒绝"
	} else if !allowed {
		result.Message = strings.TrimSpace(decision.Message)
		if result.Message == "" {
			result.Message = "已拒绝"
		}
	} else if decision.Rule != "" {
		result.Message = "已允许同类操作"
	}
	emit(result)
	s.auditApproval(request, allowed, result.Message)
	switch {
	case !answered:
		metrics.DefaultRegistry().RecordApproval("timeout")
	case allowed:
		metrics.DefaultRegistry().RecordApproval("allow")
	default:
		metrics.DefaultRegistry().RecordApproval("deny")
	}
	return decision
}

// policyLabel 策略展示标签：优先名称，其次 ID
//
// [EN] Returns a policy label preferring its name, falling back to its ID.
func policyLabel(policy *ApprovalPolicy) string {
	if policy == nil {
		return "未命中"
	}
	if strings.TrimSpace(policy.Name) != "" {
		return policy.Name
	}
	return policy.ID
}

// clearApproval 清理挂起记录；重复调用安全
func (s *Service) clearApproval(id string) {
	s.approvalMu.Lock()
	delete(s.approvals, id)
	s.approvalMu.Unlock()
}

// HandleApproval POST /api/v1/assistant/approvals/{id}：用户裁决
func (s *Service) HandleApproval(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 POST"})
		return
	}

	id := approvalIDFromPath(r.URL.Path)
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少授权 ID"})
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxApprovalBody))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
		return
	}
	var input struct {
		Decision string `json:"decision"`
		Scope    string `json:"scope"`
		// Message 拒绝时给模型的一句话：会原样回传，让它换个做法
		Message string `json:"message"`
		// Rule 允许时只授信这一类操作（例如命令前缀），留空表示整个工具放行
		Rule string `json:"rule"`
	}
	if len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &input); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败: " + err.Error()})
			return
		}
	}

	decision := strings.ToLower(strings.TrimSpace(input.Decision))
	allowed := decision == "allow" || decision == "approve" || decision == "yes" || decision == "true"
	scope := strings.TrimSpace(input.Scope)

	if !s.ResolveApproval(id, allowed, scope, input.Message, input.Rule) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "授权请求不存在或已过期"})
		return
	}

	if !allowed {
		scope = ""
	} else if scope != mcp.ApprovalScopeAlways {
		scope = mcp.ApprovalScopeSession
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "allowed": allowed, "scope": scope})
}

// ResolveApproval 提交一次裁决：HTTP 与终端共用，返回 false 表示请求不存在或已过期
//
// message 只在拒绝时有意义（回传给模型）；rule 只在允许时有意义（只授信这一类操作）
func (s *Service) ResolveApproval(id string, allowed bool, scope, message, rule string) bool {
	if !allowed {
		scope = ""
		rule = ""
	} else if scope != mcp.ApprovalScopeAlways {
		scope = mcp.ApprovalScopeSession
	}

	s.approvalMu.Lock()
	waiter, ok := s.approvals[id]
	delete(s.approvals, id)
	s.approvalMu.Unlock()
	if !ok {
		return false
	}

	// 非阻塞写入：等待方可能刚好超时退出
	select {
	case waiter.ch <- mcp.ApprovalDecision{Allowed: allowed, Scope: scope, Message: message, Rule: rule}:
	default:
	}
	return true
}

// approvalIDFromPath 从 /api/v1/assistant/approvals/{id} 取出 id
func approvalIDFromPath(path string) string {
	idx := strings.LastIndex(path, approvalPathPrefix)
	if idx < 0 {
		return ""
	}
	return strings.Trim(strings.TrimSpace(path[idx+len(approvalPathPrefix):]), "/")
}

// HandleApprovalMode GET 读取审批模式，POST 切换并落盘
//
// 单独开一个轻量接口，避免为了切模式走保存模型设置那条会触发连通性验证的链路
func (s *Service) HandleApprovalMode(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"mode": s.ApprovalMode()})
	case http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(r.Body, maxApprovalBody))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
			return
		}
		var input struct {
			Mode string `json:"mode"`
		}
		if err := json.Unmarshal(body, &input); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败: " + err.Error()})
			return
		}
		mode, ok := normalizeApprovalMode(input.Mode)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error": "审批模式只支持 manual / auto / full / custom",
			})
			return
		}
		if err := s.setApprovalMode(mode); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.log.InfoKV("工具审批模式已切换", "mode", mode)
		writeJSON(w, http.StatusOK, map[string]any{"mode": mode})
	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET / POST"})
	}
}

// setApprovalMode 热更新并落盘；落盘失败时回滚，避免「界面切了、重启又回去」
func (s *Service) setApprovalMode(mode string) error {
	s.mu.Lock()
	previous := s.settings.ApprovalMode
	s.settings.ApprovalMode = mode
	s.mu.Unlock()

	path := s.settingsPath()
	if path == "" {
		return nil
	}
	stored, _, err := loadStored(path)
	if err != nil {
		s.rollbackApprovalMode(previous)
		return err
	}
	stored.ApprovalMode = mode
	stored.UpdatedAt = s.now()
	if err := saveStored(path, stored); err != nil {
		s.rollbackApprovalMode(previous)
		return err
	}
	return nil
}

func (s *Service) rollbackApprovalMode(previous string) {
	s.mu.Lock()
	s.settings.ApprovalMode = previous
	s.mu.Unlock()
}
