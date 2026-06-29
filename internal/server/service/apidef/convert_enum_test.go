/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\server\service\apidef\convert_enum_test.go
 * @Description: 测试 convert_enum.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package apidef

import (
	"math"
	"testing"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	coreapidef "github.com/kamalyes/go-stress/internal/core/apidef"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"
)

// TestAPIDefStatusEnum 状态双向映射；未知值落 UNSPECIFIED / 空串
func TestAPIDefStatusEnum(t *testing.T) {
	cases := map[string]consolepb.ApiDefStatus{
		coreapidef.DefStatusUnderway:   consolepb.ApiDefStatus_API_DEF_STATUS_UNDERWAY,
		coreapidef.DefStatusCompleted:  consolepb.ApiDefStatus_API_DEF_STATUS_COMPLETED,
		coreapidef.DefStatusDeprecated: consolepb.ApiDefStatus_API_DEF_STATUS_DEPRECATED,
	}
	for literal, enum := range cases {
		assert.Equal(t, enum, apiDefStatusToPB(literal))
		assert.Equal(t, literal, apiDefStatusFromPB(enum))
	}
	assert.Equal(t, consolepb.ApiDefStatus_API_DEF_STATUS_UNSPECIFIED, apiDefStatusToPB("Completed"))
	assert.Equal(t, consolepb.ApiDefStatus_API_DEF_STATUS_UNSPECIFIED, apiDefStatusToPB(""))
	assert.Empty(t, apiDefStatusFromPB(consolepb.ApiDefStatus_API_DEF_STATUS_UNSPECIFIED))
	assert.Empty(t, apiDefStatusFromPB(consolepb.ApiDefStatus(999)))
}

// TestProtocolToPB 协议字面量映射，大小写敏感
func TestProtocolToPB(t *testing.T) {
	cases := map[string]proto.Protocol{
		"http":      proto.Protocol_PROTOCOL_HTTP,
		"grpc":      proto.Protocol_PROTOCOL_GRPC,
		"websocket": proto.Protocol_PROTOCOL_WEBSOCKET,
		"HTTP":      proto.Protocol_PROTOCOL_UNSPECIFIED,
		"":          proto.Protocol_PROTOCOL_UNSPECIFIED,
	}
	for in, want := range cases {
		assert.Equal(t, want, protocolToPB(in), "输入 %q", in)
	}
}

// TestAPIDefBodyTypeEnum 请求体类型双向映射
func TestAPIDefBodyTypeEnum(t *testing.T) {
	cases := map[string]consolepb.ApiDefBodyType{
		"none":                  consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_NONE,
		"json":                  consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_JSON,
		"xml":                   consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_XML,
		"raw":                   consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_RAW,
		"form-data":             consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_FORM_DATA,
		"x-www-form-urlencoded": consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_X_WWW_FORM_URLENCODED,
	}
	for literal, enum := range cases {
		assert.Equal(t, enum, apiDefBodyTypeToPB(literal))
		assert.Equal(t, literal, apiDefBodyTypeFromPB(enum))
	}
	assert.Equal(t, consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_UNSPECIFIED, apiDefBodyTypeToPB("form"))
	assert.Empty(t, apiDefBodyTypeFromPB(consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_UNSPECIFIED))
}

// TestAPIDefAuthTypeEnum 认证类型双向映射
func TestAPIDefAuthTypeEnum(t *testing.T) {
	cases := map[string]consolepb.ApiDefAuthType{
		"none":   consolepb.ApiDefAuthType_API_DEF_AUTH_TYPE_NONE,
		"bearer": consolepb.ApiDefAuthType_API_DEF_AUTH_TYPE_BEARER,
		"basic":  consolepb.ApiDefAuthType_API_DEF_AUTH_TYPE_BASIC,
		"apikey": consolepb.ApiDefAuthType_API_DEF_AUTH_TYPE_APIKEY,
	}
	for literal, enum := range cases {
		assert.Equal(t, enum, apiDefAuthTypeToPB(literal))
		assert.Equal(t, literal, apiDefAuthTypeFromPB(enum))
	}
	assert.Equal(t, consolepb.ApiDefAuthType_API_DEF_AUTH_TYPE_UNSPECIFIED, apiDefAuthTypeToPB("oauth2"))
	assert.Empty(t, apiDefAuthTypeFromPB(consolepb.ApiDefAuthType_API_DEF_AUTH_TYPE_UNSPECIFIED))
}

// TestVerifyTypeEnum 断言类型全部可往返，且每个枚举值都被映射到
func TestVerifyTypeEnum(t *testing.T) {
	literals := []string{
		"STATUS_CODE", "JSONPATH", "CONTAINS", "REGEX", "JSON_SCHEMA", "JSON_VALID", "JSON_EQUAL",
		"JSON_SUBSET", "HEADER", "RESPONSE_TIME", "RESPONSE_SIZE", "EMAIL", "IP", "URL", "UUID",
		"BASE64", "LENGTH", "PREFIX", "SUFFIX", "EMPTY", "NOT_EMPTY", "CUSTOM",
	}
	seen := map[consolepb.ApiDefVerifyType]bool{}
	for _, literal := range literals {
		enum := verifyTypeToPB(literal)
		require.NotEqual(t, consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_UNSPECIFIED, enum, literal)
		assert.Equal(t, "API_DEF_VERIFY_TYPE_"+literal, enum.String())
		assert.Equal(t, literal, verifyTypeFromPB(enum))
		assert.False(t, seen[enum], "枚举重复: %s", literal)
		seen[enum] = true
	}
	// 协议里的非 UNSPECIFIED 枚举都应被覆盖
	assert.Len(t, seen, len(consolepb.ApiDefVerifyType_name)-1)
	assert.Equal(t, consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_UNSPECIFIED, verifyTypeToPB("status_code"))
	assert.Empty(t, verifyTypeFromPB(consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_UNSPECIFIED))
}

// TestExtractorSourceEnum 提取源双向映射
func TestExtractorSourceEnum(t *testing.T) {
	cases := map[string]consolepb.ApiDefExtractorSource{
		"request":  consolepb.ApiDefExtractorSource_API_DEF_EXTRACTOR_SOURCE_REQUEST,
		"response": consolepb.ApiDefExtractorSource_API_DEF_EXTRACTOR_SOURCE_RESPONSE,
	}
	for literal, enum := range cases {
		assert.Equal(t, enum, extractorSourceToPB(literal))
		assert.Equal(t, literal, extractorSourceFromPB(enum))
	}
	assert.Equal(t, consolepb.ApiDefExtractorSource_API_DEF_EXTRACTOR_SOURCE_UNSPECIFIED, extractorSourceToPB(""))
	assert.Empty(t, extractorSourceFromPB(consolepb.ApiDefExtractorSource_API_DEF_EXTRACTOR_SOURCE_UNSPECIFIED))
}

// TestExtractorTypeEnum 提取方式全部可往返且覆盖所有枚举
func TestExtractorTypeEnum(t *testing.T) {
	literals := []string{"JSONPATH", "REGEX", "BOUNDARY", "HEADER", "EXPRESSION", "CSS"}
	for _, literal := range literals {
		enum := extractorTypeToPB(literal)
		assert.Equal(t, "API_DEF_EXTRACTOR_TYPE_"+literal, enum.String())
		assert.Equal(t, literal, extractorTypeFromPB(enum))
	}
	assert.Len(t, consolepb.ApiDefExtractorType_name, len(literals)+1)
	assert.Equal(t, consolepb.ApiDefExtractorType_API_DEF_EXTRACTOR_TYPE_UNSPECIFIED, extractorTypeToPB("jsonpath"))
	assert.Empty(t, extractorTypeFromPB(consolepb.ApiDefExtractorType_API_DEF_EXTRACTOR_TYPE_UNSPECIFIED))
}

// TestAnyToValue JSON 值直接转换，不可转换的值退化为字符串
func TestAnyToValue(t *testing.T) {
	assert.Nil(t, anyToValue(nil))
	assert.Equal(t, "x", anyToValue("x").GetStringValue())
	assert.InDelta(t, 3, anyToValue(3).GetNumberValue(), 0)
	assert.True(t, anyToValue(true).GetBoolValue())
	assert.Equal(t, []any{"a", float64(1)}, anyToValue([]any{"a", 1}).AsInterface())
	assert.Equal(t, map[string]any{"k": "v"}, anyToValue(map[string]any{"k": "v"}).AsInterface())

	// structpb 不支持的类型回落为 fmt.Sprint
	type custom struct{ A int }
	assert.Equal(t, "{5}", anyToValue(custom{A: 5}).GetStringValue())
	assert.Equal(t, "[1 2]", anyToValue([]int{1, 2}).GetStringValue())
	// 非法 UTF-8 字符串 structpb 拒绝，同样回落为字符串
	assert.Equal(t, "\xff", anyToValue(string([]byte{0xff})).GetStringValue())
}

// TestValueToAny nil 返回 nil，其余还原为 Go 值
func TestValueToAny(t *testing.T) {
	assert.Nil(t, valueToAny(nil))
	assert.Nil(t, valueToAny(structpb.NewNullValue()))
	assert.InDelta(t, 1.5, valueToAny(structpb.NewNumberValue(1.5)), 0)
	assert.Equal(t, "s", valueToAny(structpb.NewStringValue("s")))
	// 非有限数按 JSON 约定还原为字符串
	assert.Equal(t, "Infinity", valueToAny(structpb.NewNumberValue(math.Inf(1))))
	assert.Equal(t, "NaN", valueToAny(structpb.NewNumberValue(math.NaN())))
}

// TestTimeToPB 零值省略，非零保留到纳秒
func TestTimeToPB(t *testing.T) {
	assert.Nil(t, timeToPB(time.Time{}))
	at := time.Date(2026, 12, 26, 18, 0, 0, 123, time.FixedZone("CST", 8*3600))
	ts := timeToPB(at)
	require.NotNil(t, ts)
	assert.True(t, ts.AsTime().Equal(at))
	assert.EqualValues(t, 123, ts.GetNanos())
}
