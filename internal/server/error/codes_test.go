/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\error\codes_test.go
 * @Description: 错误码表完整性与行为测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package bizerr

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestDefinedCodesAreValid(t *testing.T) {
	seen := make(map[string]struct{})
	for _, c := range Defined() {
		if _, dup := seen[c.Key()]; dup {
			t.Fatalf("错误码重复: %s", c.Key())
		}
		seen[c.Key()] = struct{}{}
		if !strings.HasPrefix(c.Key(), "error.") {
			t.Errorf("错误码 %s 缺少 error. 前缀", c.Key())
		}
		if c.Message() == "" {
			t.Errorf("错误码 %s 缺少文案", c.Key())
		}
		if c.GRPCCode() == codes.OK {
			t.Errorf("错误码 %s 的 gRPC code 不能是 OK", c.Key())
		}
	}
	if len(seen) == 0 {
		t.Fatal("至少应声明通用错误码")
	}
}

func TestDefineRejectsMalformed(t *testing.T) {
	cases := []struct {
		name string
		fn   func()
	}{
		{"空 key", func() { Define("", codes.InvalidArgument, "x") }},
		{"缺前缀", func() { Define("bad_key", codes.InvalidArgument, "x") }},
		{"空文案", func() { Define("error.empty_msg", codes.InvalidArgument, "") }},
		{"OK 状态", func() { Define("error.ok_state", codes.OK, "x") }},
		{"重复 key", func() { Define(NotFound.Key(), codes.Internal, "重复定义") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatalf("期望 panic，实际没有")
				}
			}()
			tc.fn()
		})
	}
}

func TestArgsAndGRPCStatus(t *testing.T) {
	code := Define("error.test_invalid_cron", codes.InvalidArgument, "cron 表达式无效：{{expr}}", "expr")

	err := code.Err(Args{"expr": "*/"})
	if !code.Is(err) {
		t.Fatalf("errors.Is 同码应为 true: %v", err)
	}
	if !errors.Is(err, code) {
		t.Fatalf("errors.Is(err, code) 应为 true: %v", err)
	}
	if got := err.Error(); got != "cron 表达式无效：*/" {
		t.Fatalf("文案渲染错误: %q", got)
	}

	st, ok := status.FromError(err)
	if !ok {
		t.Fatal("status.FromError 应识别业务错误")
	}
	if st.Code() != codes.InvalidArgument || st.Message() != err.Error() {
		t.Fatalf("gRPC 状态不对: code=%v msg=%q", st.Code(), st.Message())
	}
}

func TestMissingPlaceholderKept(t *testing.T) {
	code := Define("error.test_missing_param", codes.InvalidArgument, "缺少参数：{{name}}", "name")
	if got := code.Message(); got != "缺少参数：{{name}}" {
		t.Fatalf("未提供的占位符应保留: %q", got)
	}
}

// TestControlCodes 控制面错误码表：gRPC 状态与文案渲染
func TestControlCodes(t *testing.T) {
	cases := []struct {
		name     string
		code     *Code
		grpcCode codes.Code
		args     Args
		want     string
	}{
		{"节点不存在", SlaveNotFound, codes.NotFound, Args{"id": "s1"}, "slave s1 not found"},
		{"节点忙", SlaveBusy, codes.FailedPrecondition, Args{"count": 2}, "节点仍有 2 个任务在运行，强制下线会中断它们；确认请加 force=true"},
		{"任务不存在", TaskNotFound, codes.NotFound, Args{"id": "t1"}, "task t1 not found"},
		{"任务状态冲突", TaskStateConflict, codes.FailedPrecondition, Args{"state": "RUNNING"}, "task is already RUNNING, cannot start"},
		{"任务不可重试", TaskNotRetryable, codes.FailedPrecondition, Args{"message": "task is not retryable"}, "task is not retryable"},
		{"任务启动失败", TaskStartFailed, codes.Internal, Args{"error": "boom"}, "failed to start task: boom"},
		{"任务停止失败", TaskStopFailed, codes.Internal, Args{"error": "boom"}, "failed to stop task: boom"},
		{"暂无统计", TaskNoStats, codes.FailedPrecondition, Args{"state": "RUNNING"}, "暂无统计数据：任务可能尚未上报或刚开始执行（state=RUNNING）"},
		{"运行不存在", RunNotFound, codes.NotFound, Args{"id": "r1"}, "run r1 not found"},
		{"目录不可用", CatalogUnavailable, codes.FailedPrecondition, nil, "未配置 PostgreSQL，目录树不可用"},
		{"凭证不可用", SecretStoreUnavailable, codes.FailedPrecondition, nil, "凭证库不可用"},
		{"通知不可用", NotifyStoreUnavailable, codes.FailedPrecondition, nil, "通知配置不可用"},
		{"渠道不存在", NotifyChannelNotFound, codes.NotFound, Args{"id": "c1"}, "渠道 c1 不存在"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.code.GRPCCode() != tc.grpcCode {
				t.Fatalf("gRPC code 不符: got=%v want=%v", tc.code.GRPCCode(), tc.grpcCode)
			}
			if got := tc.code.Message(tc.args); got != tc.want {
				t.Fatalf("文案渲染不符: got=%q want=%q", got, tc.want)
			}
			if !tc.code.Is(tc.code.Err(tc.args)) {
				t.Fatal("错误实例应能被自身错误码识别")
			}
		})
	}
}

func TestWrapAndUnwrap(t *testing.T) {
	cause := errors.New("connection refused")
	err := DatabaseOperationFailed.Wrap(cause)

	if !errors.Is(err, cause) {
		t.Fatal("Wrap 后应能 errors.Is 到底层原因")
	}
	if !DatabaseOperationFailed.Is(err) {
		t.Fatal("Wrap 后应能识别业务错误码")
	}
	if Reason(err) != DatabaseOperationFailed.Key() {
		t.Fatalf("Reason 不对: %q", Reason(err))
	}

	wrapped := fmt.Errorf("查询用例: %w", err)
	e, ok := FromError(wrapped)
	if !ok || e.Code() != DatabaseOperationFailed {
		t.Fatalf("FromError 应能从链上取到业务错误: %+v", e)
	}
	if Reason(errors.New("普通错误")) != "" {
		t.Fatal("非业务错误的 Reason 应为空串")
	}
}
