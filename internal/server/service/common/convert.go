/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\server\service\common\convert.go
 * @Description: 多个业务服务共用的枚举与时间显式转换（领域字面量 <-> proto 枚举）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package common

import (
	"strings"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// TimeOrNil 零值时间返回 nil，避免输出 1970 年时间戳
//
// [EN] Returns nil for zero time to avoid emitting a 1970 timestamp.
func TimeOrNil(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

// TimeFromPB proto 时间转领域时间；nil 返回零值
//
// [EN] Converts a proto timestamp into domain time; nil yields the zero value.
func TimeFromPB(ts *timestamppb.Timestamp) time.Time {
	if ts == nil {
		return time.Time{}
	}
	return ts.AsTime()
}

// PriorityFromString 领域优先级字面量转 proto 枚举
//
// [EN] Converts a domain priority literal into its proto enum.
func PriorityFromString(value string) consolepb.PriorityLevel {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "P0":
		return consolepb.PriorityLevel_PRIORITY_LEVEL_P0
	case "P1":
		return consolepb.PriorityLevel_PRIORITY_LEVEL_P1
	case "P2":
		return consolepb.PriorityLevel_PRIORITY_LEVEL_P2
	case "P3":
		return consolepb.PriorityLevel_PRIORITY_LEVEL_P3
	default:
		return consolepb.PriorityLevel_PRIORITY_LEVEL_UNSPECIFIED
	}
}

// PriorityToString proto 优先级枚举转领域字面量
//
// [EN] Converts a proto priority enum into the domain literal.
func PriorityToString(value consolepb.PriorityLevel) string {
	switch value {
	case consolepb.PriorityLevel_PRIORITY_LEVEL_P0:
		return "P0"
	case consolepb.PriorityLevel_PRIORITY_LEVEL_P1:
		return "P1"
	case consolepb.PriorityLevel_PRIORITY_LEVEL_P2:
		return "P2"
	case consolepb.PriorityLevel_PRIORITY_LEVEL_P3:
		return "P3"
	default:
		return ""
	}
}

// TestTypeFromString 领域测试类型字面量转 proto 枚举
//
// [EN] Converts a domain test type literal into its proto enum.
func TestTypeFromString(value string) consolepb.CaseTestType {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "api":
		return consolepb.CaseTestType_CASE_TEST_TYPE_API
	case "functional":
		return consolepb.CaseTestType_CASE_TEST_TYPE_FUNCTIONAL
	case "performance":
		return consolepb.CaseTestType_CASE_TEST_TYPE_PERFORMANCE
	case "integration":
		return consolepb.CaseTestType_CASE_TEST_TYPE_INTEGRATION
	default:
		return consolepb.CaseTestType_CASE_TEST_TYPE_UNSPECIFIED
	}
}

// TestTypeToString proto 测试类型枚举转领域字面量
//
// [EN] Converts a proto test type enum into the domain literal.
func TestTypeToString(value consolepb.CaseTestType) string {
	switch value {
	case consolepb.CaseTestType_CASE_TEST_TYPE_API:
		return "api"
	case consolepb.CaseTestType_CASE_TEST_TYPE_FUNCTIONAL:
		return "functional"
	case consolepb.CaseTestType_CASE_TEST_TYPE_PERFORMANCE:
		return "performance"
	case consolepb.CaseTestType_CASE_TEST_TYPE_INTEGRATION:
		return "integration"
	default:
		return ""
	}
}

// ReviewStatusFromString 领域评审状态字面量转 proto 枚举
//
// [EN] Converts a domain review status literal into its proto enum.
func ReviewStatusFromString(value string) consolepb.ReviewStatus {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "draft":
		return consolepb.ReviewStatus_REVIEW_STATUS_DRAFT
	case "pending":
		return consolepb.ReviewStatus_REVIEW_STATUS_PENDING
	case "approved":
		return consolepb.ReviewStatus_REVIEW_STATUS_APPROVED
	case "rejected":
		return consolepb.ReviewStatus_REVIEW_STATUS_REJECTED
	default:
		return consolepb.ReviewStatus_REVIEW_STATUS_UNSPECIFIED
	}
}

// ReviewStatusToString proto 评审状态枚举转领域字面量
//
// [EN] Converts a proto review status enum into the domain literal.
func ReviewStatusToString(value consolepb.ReviewStatus) string {
	switch value {
	case consolepb.ReviewStatus_REVIEW_STATUS_DRAFT:
		return "draft"
	case consolepb.ReviewStatus_REVIEW_STATUS_PENDING:
		return "pending"
	case consolepb.ReviewStatus_REVIEW_STATUS_APPROVED:
		return "approved"
	case consolepb.ReviewStatus_REVIEW_STATUS_REJECTED:
		return "rejected"
	default:
		return ""
	}
}
