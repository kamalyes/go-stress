/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\server\service\apidef\convert_enum.go
 * @Description: 接口定义枚举值与协议的互转
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package apidef

import (
	"fmt"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	coreapidef "github.com/kamalyes/go-stress/internal/core/apidef"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// apiDefStatusToPB 状态字面量转枚举
//
// [EN] Maps the status literal onto its proto enum.
func apiDefStatusToPB(status string) consolepb.ApiDefStatus {
	switch status {
	case coreapidef.DefStatusUnderway:
		return consolepb.ApiDefStatus_API_DEF_STATUS_UNDERWAY
	case coreapidef.DefStatusCompleted:
		return consolepb.ApiDefStatus_API_DEF_STATUS_COMPLETED
	case coreapidef.DefStatusDeprecated:
		return consolepb.ApiDefStatus_API_DEF_STATUS_DEPRECATED
	default:
		return consolepb.ApiDefStatus_API_DEF_STATUS_UNSPECIFIED
	}
}

// apiDefStatusFromPB 状态枚举转字面量
//
// [EN] Maps the proto status enum back to its literal.
func apiDefStatusFromPB(status consolepb.ApiDefStatus) string {
	switch status {
	case consolepb.ApiDefStatus_API_DEF_STATUS_UNDERWAY:
		return coreapidef.DefStatusUnderway
	case consolepb.ApiDefStatus_API_DEF_STATUS_COMPLETED:
		return coreapidef.DefStatusCompleted
	case consolepb.ApiDefStatus_API_DEF_STATUS_DEPRECATED:
		return coreapidef.DefStatusDeprecated
	default:
		return ""
	}
}

// protocolToPB 协议字面量转枚举
//
// [EN] Maps the protocol literal onto its proto enum.
func protocolToPB(protocol string) proto.Protocol {
	switch protocol {
	case "http":
		return proto.Protocol_PROTOCOL_HTTP
	case "grpc":
		return proto.Protocol_PROTOCOL_GRPC
	case "websocket":
		return proto.Protocol_PROTOCOL_WEBSOCKET
	default:
		return proto.Protocol_PROTOCOL_UNSPECIFIED
	}
}

// apiDefBodyTypeToPB 请求体类型字面量转枚举
//
// [EN] Maps the body type literal onto its proto enum.
func apiDefBodyTypeToPB(bodyType string) consolepb.ApiDefBodyType {
	switch bodyType {
	case "none":
		return consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_NONE
	case "json":
		return consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_JSON
	case "xml":
		return consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_XML
	case "raw":
		return consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_RAW
	case "form-data":
		return consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_FORM_DATA
	case "x-www-form-urlencoded":
		return consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_X_WWW_FORM_URLENCODED
	default:
		return consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_UNSPECIFIED
	}
}

// apiDefBodyTypeFromPB 请求体类型枚举转字面量
//
// [EN] Maps the proto body type enum back to its literal.
func apiDefBodyTypeFromPB(bodyType consolepb.ApiDefBodyType) string {
	switch bodyType {
	case consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_NONE:
		return "none"
	case consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_JSON:
		return "json"
	case consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_XML:
		return "xml"
	case consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_RAW:
		return "raw"
	case consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_FORM_DATA:
		return "form-data"
	case consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_X_WWW_FORM_URLENCODED:
		return "x-www-form-urlencoded"
	default:
		return ""
	}
}

// apiDefAuthTypeToPB 认证类型字面量转枚举
//
// [EN] Maps the auth type literal onto its proto enum.
func apiDefAuthTypeToPB(authType string) consolepb.ApiDefAuthType {
	switch authType {
	case "none":
		return consolepb.ApiDefAuthType_API_DEF_AUTH_TYPE_NONE
	case "bearer":
		return consolepb.ApiDefAuthType_API_DEF_AUTH_TYPE_BEARER
	case "basic":
		return consolepb.ApiDefAuthType_API_DEF_AUTH_TYPE_BASIC
	case "apikey":
		return consolepb.ApiDefAuthType_API_DEF_AUTH_TYPE_APIKEY
	default:
		return consolepb.ApiDefAuthType_API_DEF_AUTH_TYPE_UNSPECIFIED
	}
}

// apiDefAuthTypeFromPB 认证类型枚举转字面量
//
// [EN] Maps the proto auth type enum back to its literal.
func apiDefAuthTypeFromPB(authType consolepb.ApiDefAuthType) string {
	switch authType {
	case consolepb.ApiDefAuthType_API_DEF_AUTH_TYPE_NONE:
		return "none"
	case consolepb.ApiDefAuthType_API_DEF_AUTH_TYPE_BEARER:
		return "bearer"
	case consolepb.ApiDefAuthType_API_DEF_AUTH_TYPE_BASIC:
		return "basic"
	case consolepb.ApiDefAuthType_API_DEF_AUTH_TYPE_APIKEY:
		return "apikey"
	default:
		return ""
	}
}

// verifyTypeToPB 断言类型字面量转枚举
//
// [EN] Maps the verification type literal onto its proto enum.
func verifyTypeToPB(verifyType string) consolepb.ApiDefVerifyType {
	switch verifyType {
	case "STATUS_CODE":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_STATUS_CODE
	case "JSONPATH":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_JSONPATH
	case "CONTAINS":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_CONTAINS
	case "REGEX":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_REGEX
	case "JSON_SCHEMA":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_JSON_SCHEMA
	case "JSON_VALID":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_JSON_VALID
	case "JSON_EQUAL":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_JSON_EQUAL
	case "JSON_SUBSET":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_JSON_SUBSET
	case "HEADER":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_HEADER
	case "RESPONSE_TIME":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_RESPONSE_TIME
	case "RESPONSE_SIZE":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_RESPONSE_SIZE
	case "EMAIL":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_EMAIL
	case "IP":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_IP
	case "URL":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_URL
	case "UUID":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_UUID
	case "BASE64":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_BASE64
	case "LENGTH":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_LENGTH
	case "PREFIX":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_PREFIX
	case "SUFFIX":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_SUFFIX
	case "EMPTY":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_EMPTY
	case "NOT_EMPTY":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_NOT_EMPTY
	case "CUSTOM":
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_CUSTOM
	default:
		return consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_UNSPECIFIED
	}
}

// verifyTypeFromPB 断言类型枚举转字面量
//
// [EN] Maps the proto verification enum back to its literal.
func verifyTypeFromPB(verifyType consolepb.ApiDefVerifyType) string {
	switch verifyType {
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_STATUS_CODE:
		return "STATUS_CODE"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_JSONPATH:
		return "JSONPATH"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_CONTAINS:
		return "CONTAINS"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_REGEX:
		return "REGEX"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_JSON_SCHEMA:
		return "JSON_SCHEMA"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_JSON_VALID:
		return "JSON_VALID"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_JSON_EQUAL:
		return "JSON_EQUAL"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_JSON_SUBSET:
		return "JSON_SUBSET"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_HEADER:
		return "HEADER"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_RESPONSE_TIME:
		return "RESPONSE_TIME"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_RESPONSE_SIZE:
		return "RESPONSE_SIZE"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_EMAIL:
		return "EMAIL"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_IP:
		return "IP"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_URL:
		return "URL"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_UUID:
		return "UUID"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_BASE64:
		return "BASE64"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_LENGTH:
		return "LENGTH"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_PREFIX:
		return "PREFIX"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_SUFFIX:
		return "SUFFIX"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_EMPTY:
		return "EMPTY"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_NOT_EMPTY:
		return "NOT_EMPTY"
	case consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_CUSTOM:
		return "CUSTOM"
	default:
		return ""
	}
}

// extractorSourceToPB 提取源字面量转枚举
//
// [EN] Maps the extractor source literal onto its proto enum.
func extractorSourceToPB(source string) consolepb.ApiDefExtractorSource {
	switch source {
	case "request":
		return consolepb.ApiDefExtractorSource_API_DEF_EXTRACTOR_SOURCE_REQUEST
	case "response":
		return consolepb.ApiDefExtractorSource_API_DEF_EXTRACTOR_SOURCE_RESPONSE
	default:
		return consolepb.ApiDefExtractorSource_API_DEF_EXTRACTOR_SOURCE_UNSPECIFIED
	}
}

// extractorSourceFromPB 提取源枚举转字面量
//
// [EN] Maps the proto extractor source enum back to its literal.
func extractorSourceFromPB(source consolepb.ApiDefExtractorSource) string {
	switch source {
	case consolepb.ApiDefExtractorSource_API_DEF_EXTRACTOR_SOURCE_REQUEST:
		return "request"
	case consolepb.ApiDefExtractorSource_API_DEF_EXTRACTOR_SOURCE_RESPONSE:
		return "response"
	default:
		return ""
	}
}

// extractorTypeToPB 提取方式字面量转枚举
//
// [EN] Maps the extractor type literal onto its proto enum.
func extractorTypeToPB(extractorType string) consolepb.ApiDefExtractorType {
	switch extractorType {
	case "JSONPATH":
		return consolepb.ApiDefExtractorType_API_DEF_EXTRACTOR_TYPE_JSONPATH
	case "REGEX":
		return consolepb.ApiDefExtractorType_API_DEF_EXTRACTOR_TYPE_REGEX
	case "BOUNDARY":
		return consolepb.ApiDefExtractorType_API_DEF_EXTRACTOR_TYPE_BOUNDARY
	case "HEADER":
		return consolepb.ApiDefExtractorType_API_DEF_EXTRACTOR_TYPE_HEADER
	case "EXPRESSION":
		return consolepb.ApiDefExtractorType_API_DEF_EXTRACTOR_TYPE_EXPRESSION
	case "CSS":
		return consolepb.ApiDefExtractorType_API_DEF_EXTRACTOR_TYPE_CSS
	default:
		return consolepb.ApiDefExtractorType_API_DEF_EXTRACTOR_TYPE_UNSPECIFIED
	}
}

// extractorTypeFromPB 提取方式枚举转字面量
//
// [EN] Maps the proto extractor type enum back to its literal.
func extractorTypeFromPB(extractorType consolepb.ApiDefExtractorType) string {
	switch extractorType {
	case consolepb.ApiDefExtractorType_API_DEF_EXTRACTOR_TYPE_JSONPATH:
		return "JSONPATH"
	case consolepb.ApiDefExtractorType_API_DEF_EXTRACTOR_TYPE_REGEX:
		return "REGEX"
	case consolepb.ApiDefExtractorType_API_DEF_EXTRACTOR_TYPE_BOUNDARY:
		return "BOUNDARY"
	case consolepb.ApiDefExtractorType_API_DEF_EXTRACTOR_TYPE_HEADER:
		return "HEADER"
	case consolepb.ApiDefExtractorType_API_DEF_EXTRACTOR_TYPE_EXPRESSION:
		return "EXPRESSION"
	case consolepb.ApiDefExtractorType_API_DEF_EXTRACTOR_TYPE_CSS:
		return "CSS"
	default:
		return ""
	}
}

// anyToValue 任意 JSON 值转 proto Value；转换失败退化为字符串，保证配置可回显
//
// [EN] Converts a JSON-compatible value into a proto Value, falling back to a string value.
func anyToValue(value any) *structpb.Value {
	if value == nil {
		return nil
	}
	pbValue, err := structpb.NewValue(value)
	if err != nil {
		return structpb.NewStringValue(fmt.Sprint(value))
	}
	return pbValue
}

// valueToAny proto Value 转任意 JSON 值
//
// [EN] Converts a proto Value back into a JSON-compatible value.
func valueToAny(value *structpb.Value) any {
	if value == nil {
		return nil
	}
	return value.AsInterface()
}

// timeToPB 时间转 proto 时间戳；零值返回 nil 以便省略
//
// [EN] Converts a time into a proto timestamp; zero values are omitted.
func timeToPB(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}
