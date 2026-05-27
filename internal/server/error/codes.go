/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\error\codes.go
 * @Description: 业务错误码：声明即登记，一个码带 gRPC 状态、中文文案与参数占位
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package bizerr

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// 用法与 linmi 的 go-rpc-gateway/errors 同形，这里是本仓的极简实现：
//
//	// internal/server/error/codes.go 声明（一个码一行）
//	var CaseNotFound = Define("error.case_not_found", codes.NotFound, "用例不存在")
//	var PlanInvalidCron = Define("error.plan_invalid_cron", codes.InvalidArgument, "cron 表达式无效：{{expr}}", "expr")
//
//	// service 里返回
//	return nil, bizerr.CaseNotFound.Err()
//	return nil, bizerr.PlanInvalidCron.Err(bizerr.Args{"expr": req.GetCron()})
//
//	// 调用方判断
//	if bizerr.CaseNotFound.Is(err) { ... }   // 或 errors.Is(err, bizerr.CaseNotFound)
//
// Error 实现 GRPCStatus()，grpc-gateway 直接按 gRPC code 映射 HTTP 状态，并把文案写进 JSON 的 message 字段。

// Args 文案占位参数：键对应 Define 时声明的参数名
type Args map[string]any

// Code 一个业务错误码：声明一次、全局复用
type Code struct {
	key    string
	grpc   codes.Code
	msg    string
	params []string
}

// Error 携带上下文的业务错误实例
type Error struct {
	code  *Code
	msg   string
	args  Args
	cause error
}

var (
	registryMu sync.RWMutex
	registry   []*Code
	index      = make(map[string]*Code)
)

// Define 声明并登记一个业务错误码
//
// 空 key、不以 error. 开头、空文案、重复 key 都在启动时 panic：错误码重复比启动失败更难查。
// [EN] Declares and registers a business error code; malformed or duplicate keys panic at startup.
func Define(key string, grpcCode codes.Code, message string, params ...string) *Code {
	if key == "" || !strings.HasPrefix(key, "error.") {
		panic(fmt.Sprintf("bizerr: 错误码 key 必须以 error. 开头: %q", key))
	}
	if message == "" {
		panic(fmt.Sprintf("bizerr: 错误码 %s 缺少文案", key))
	}
	if grpcCode == codes.OK {
		panic(fmt.Sprintf("bizerr: 错误码 %s 必须带非 OK 的 gRPC code", key))
	}

	c := &Code{key: key, grpc: grpcCode, msg: message, params: append([]string(nil), params...)}

	registryMu.Lock()
	defer registryMu.Unlock()
	if _, exists := index[key]; exists {
		panic(fmt.Sprintf("bizerr: 错误码重复定义: %s", key))
	}
	index[key] = c
	registry = append(registry, c)
	return c
}

// Key 错误码标识，如 error.case_not_found
func (c *Code) Key() string { return c.key }

// GRPCCode 对应的 gRPC 状态码
func (c *Code) GRPCCode() codes.Code { return c.grpc }

// Message 按参数渲染文案；未提供的占位符原样保留，避免吞掉配置遗漏
func (c *Code) Message(args ...Args) string {
	msg := c.msg
	if len(args) == 0 || len(args[0]) == 0 {
		return msg
	}
	for key, value := range args[0] {
		msg = strings.ReplaceAll(msg, "{{"+key+"}}", fmt.Sprint(value))
	}
	return msg
}

// Err 构造业务错误
func (c *Code) Err(args ...Args) error {
	e := &Error{code: c, msg: c.Message(args...)}
	if len(args) > 0 {
		e.args = args[0]
	}
	return e
}

// Wrap 构造带底层原因的业务错误：原错误走 Unwrap 保留，errors.Is/As 可继续向下找
func (c *Code) Wrap(cause error, args ...Args) error {
	e := &Error{code: c, msg: c.Message(args...), cause: cause}
	if len(args) > 0 {
		e.args = args[0]
	}
	return e
}

// Error 实现 error 接口：Code 本身可当作目标值传给 errors.Is(err, bizerr.Xxx)
func (c *Code) Error() string { return c.key }

// Is 判断错误链上是否有本错误码，配合 errors.Is(err, bizerr.Code) 使用
func (c *Code) Is(err error) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.code.key == c.key
	}
	return false
}

// Is 支持 errors.Is(err, bizerr.Xxx)：target 是 *Code 时按错误码比较
func (e *Error) Is(target error) bool {
	if c, ok := target.(*Code); ok {
		return e.code.key == c.key
	}
	return false
}

// Error 实现 error 接口，返回已渲染的中文文案
func (e *Error) Error() string { return e.msg }

// Unwrap 暴露底层原因
func (e *Error) Unwrap() error { return e.cause }

// Code 取回错误码声明
func (e *Error) Code() *Code { return e.code }

// Args 取回占位参数
func (e *Error) Args() Args { return e.args }

// GRPCStatus 实现 GRPCStatus()，让 grpc / grpc-gateway 直接拿到状态码与文案
func (e *Error) GRPCStatus() *status.Status {
	return status.New(e.code.grpc, e.msg)
}

// FromError 从错误链里取第一个业务错误
func FromError(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// Reason 取错误链上的错误码标识；不是业务错误返回空串
func Reason(err error) string {
	e, ok := FromError(err)
	if !ok {
		return ""
	}
	return e.code.key
}

// Defined 按声明顺序返回全部错误码（副本），测试与文档生成用
func Defined() []*Code {
	registryMu.RLock()
	defer registryMu.RUnlock()
	return append([]*Code(nil), registry...)
}

// 通用错误码：各域专属码在对应域小节追加，通用场景直接用这一组
var (
	InvalidArgument         = Define("error.invalid_argument", codes.InvalidArgument, "无效的参数")
	ValidationFailed        = Define("error.validation_failed", codes.InvalidArgument, "数据校验失败")
	Unauthenticated         = Define("error.unauthenticated", codes.Unauthenticated, "未认证")
	PermissionDenied        = Define("error.permission_denied", codes.PermissionDenied, "权限不足")
	NotFound                = Define("error.not_found", codes.NotFound, "资源未找到")
	AlreadyExists           = Define("error.already_exists", codes.AlreadyExists, "资源已存在")
	FailedPrecondition      = Define("error.failed_precondition", codes.FailedPrecondition, "当前状态不允许该操作")
	Unimplemented           = Define("error.unimplemented", codes.Unimplemented, "不支持的操作")
	InternalError           = Define("error.internal", codes.Internal, "内部错误")
	DatabaseOperationFailed = Define("error.database_operation_failed", codes.Internal, "数据库操作失败")
	Unavailable             = Define("error.unavailable", codes.Unavailable, "服务暂不可用")
	DeadlineExceeded        = Define("error.deadline_exceeded", codes.DeadlineExceeded, "操作超时")
)

//===========================  用例 | case  ==========================//

var (
	CaseNotFound         = Define("error.case_not_found", codes.NotFound, "用例不存在: {{id}}", "id")
	CaseInvalid          = Define("error.case_invalid", codes.InvalidArgument, "{{message}}", "message")
	CaseRunNotFound      = Define("error.case_run_not_found", codes.NotFound, "运行记录不存在（Master 重启后内存任务会清空）")
	CaseScheduleNotFound = Define("error.case_schedule_not_found", codes.NotFound, "定时导入任务不存在")
)

//===========================  积木流程 | flow  ==========================//

var (
	FlowUnavailable     = Define("error.flow_unavailable", codes.Unavailable, "积木流程服务暂不可用")
	FlowInvalid         = Define("error.flow_invalid", codes.InvalidArgument, "流程无效：{{message}}", "message")
	FlowCompileFailed   = Define("error.flow_compile_failed", codes.InvalidArgument, "流程编译失败：{{message}}", "message")
	FlowRenderFailed    = Define("error.flow_render_failed", codes.InvalidArgument, "流程渲染失败：{{message}}", "message")
	FlowNodeNotDebugged = Define("error.flow_node_not_debuggable", codes.InvalidArgument, "节点 {{id}} 暂不支持单步试跑：目前仅支持 HTTP 请求节点", "id")
)

//===========================  控制台业务 | console  ==========================//

var (
	ConsoleArgument     = Define("error.console_argument", codes.InvalidArgument, "{{message}}", "message")
	ConsoleNotFound     = Define("error.console_not_found", codes.NotFound, "{{message}}", "message")
	ConsoleInternal     = Define("error.console_internal", codes.Internal, "{{message}}", "message")
	ConsoleUnauthorized = Define("error.console_unauthorized", codes.Unauthenticated, "{{message}}", "message")
)

//===========================  控制面 | control  ==========================//

var (
	SlaveNotFound        = Define("error.control_slave_not_found", codes.NotFound, "slave {{id}} not found", "id")
	SlaveBusy            = Define("error.control_slave_busy", codes.FailedPrecondition, "节点仍有 {{count}} 个任务在运行，强制下线会中断它们；确认请加 force=true", "count")
	TaskNotFound         = Define("error.control_task_not_found", codes.NotFound, "task {{id}} not found", "id")
	TaskStateConflict    = Define("error.control_task_state_conflict", codes.FailedPrecondition, "task is already {{state}}, cannot start", "state")
	TaskNotRetryable     = Define("error.control_task_not_retryable", codes.FailedPrecondition, "{{message}}", "message")
	TaskStartFailed      = Define("error.control_task_start_failed", codes.Internal, "failed to start task: {{error}}", "error")
	TaskStopFailed       = Define("error.control_task_stop_failed", codes.Internal, "failed to stop task: {{error}}", "error")
	TaskNoStats          = Define("error.control_task_no_stats", codes.FailedPrecondition, "暂无统计数据：任务可能尚未上报或刚开始执行（state={{state}}）", "state")
	RunNotFound          = Define("error.control_run_not_found", codes.NotFound, "run {{id}} not found", "id")
	RunStoreUnavailable  = Define("error.control_run_store_unavailable", codes.Internal, "运行记录存储不可用")
	ReportGenerateFailed = Define("error.control_report_generate_failed", codes.Internal, "生成报告失败: {{message}}", "message")
)

//===========================  目录 / 凭证 / 通知 | catalog  ==========================//

var (
	CatalogUnavailable     = Define("error.catalog_unavailable", codes.FailedPrecondition, "未配置 PostgreSQL，目录树不可用")
	CatalogInvalid         = Define("error.catalog_invalid", codes.InvalidArgument, "{{message}}", "message")
	CatalogInternal        = Define("error.catalog_internal", codes.Internal, "{{message}}", "message")
	SecretStoreUnavailable = Define("error.secret_store_unavailable", codes.FailedPrecondition, "凭证库不可用")
	SecretInvalid          = Define("error.secret_invalid", codes.InvalidArgument, "{{message}}", "message")
	SecretNotFound         = Define("error.secret_not_found", codes.NotFound, "{{message}}", "message")
	EnvironmentUnavailable = Define("error.environment_unavailable", codes.FailedPrecondition, "环境配置不可用")
	EnvironmentInvalid     = Define("error.environment_invalid", codes.InvalidArgument, "{{message}}", "message")
	EnvironmentNotFound    = Define("error.environment_not_found", codes.NotFound, "{{message}}", "message")
	NotifyStoreUnavailable = Define("error.notify_store_unavailable", codes.FailedPrecondition, "通知配置不可用")
	NotifyInvalid          = Define("error.notify_invalid", codes.InvalidArgument, "{{message}}", "message")
	NotifyChannelNotFound  = Define("error.notify_channel_not_found", codes.NotFound, "渠道 {{id}} 不存在", "id")
	NotifyChannelRequired  = Define("error.notify_channel_required", codes.InvalidArgument, "请选择已保存的渠道，或填写 webhook 地址")
)

//===========================  流量录制 | record  ==========================//

var (
	RecordUnavailable     = Define("error.record_unavailable", codes.Unavailable, "录制代理未启用：Master 启动时需指定 -record-port（如 8899）")
	RecordEntryNotFound   = Define("error.record_entry_not_found", codes.NotFound, "该录制记录已不存在（可能已被删除或清空）")
	RecordSeqInvalid      = Define("error.record_seq_invalid", codes.InvalidArgument, "缺少有效的 seq 参数")
	RecordCertUnavailable = Define("error.record_cert_unavailable", codes.FailedPrecondition, "根证书尚未生成")
)
