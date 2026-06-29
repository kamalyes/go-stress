/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\server\service\apidef\convert_test.go
 * @Description: 测试 convert.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package apidef

import (
	"testing"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	coreapidef "github.com/kamalyes/go-stress/internal/core/apidef"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sampleAPIDef 构造字段齐全的接口定义；数值用 float64 以便与 structpb 往返相等
func sampleAPIDef() *coreapidef.APIDefinition {
	return &coreapidef.APIDefinition{
		ID:          "def-1",
		Name:        "登录",
		FolderID:    "folder-1",
		Module:      "auth",
		Status:      coreapidef.DefStatusCompleted,
		Protocol:    "http",
		Method:      "POST",
		Host:        "https://example.test",
		Path:        "/login/{id}",
		Description: "登录接口",
		Tags:        []string{"a", "b"},
		Headers:     []coreapidef.DefKV{{Key: "X-A", Value: "1", Description: "头"}},
		Query:       []coreapidef.DefKV{{Key: "q", Value: "v"}},
		Rest:        []coreapidef.DefKV{{Key: "id", Value: "7"}},
		BodyType:    "json",
		Body:        `{"u":"x"}`,
		AuthType:    "bearer",
		Auth:        coreapidef.DefAuth{BearerToken: "tok", Username: "u", Password: "p", APIKeyName: "k", APIKeyValue: "kv"},
		Verify: []config.VerifyConfig{{
			Type:              "STATUS_CODE",
			Operator:          "eq",
			Expect:            float64(200),
			Description:       "状态码",
			ContinueOnFailure: true,
		}, {
			Type:     "JSONPATH",
			JSONPath: "$.code",
			Custom:   "c",
			Expect:   "ok",
			Regex:    true,
		}},
		Extractors: []config.ExtractorConfig{{
			Name:          "token",
			Source:        "response",
			Type:          "BOUNDARY",
			JSONPath:      "$.t",
			Regex:         "r",
			LeftBoundary:  "<",
			RightBoundary: ">",
			MatchNumber:   2,
			Header:        "H",
			Expression:    "{{.x}}",
			Selector:      "input",
			Attribute:     "value",
			Transforms:    []config.TransformConfig{{Function: "trim", Args: []any{"x", float64(2)}, Template: "{{.v}}"}},
			Default:       "d",
		}},
		ThinkTime:      &config.ThinkTimeConfig{Type: config.ThinkTimeConstant, Delay: 100 * time.Millisecond},
		ResponseStatus: 201,
		ResponseBody:   `{"ok":true}`,
		Version:        3,
		CreatedAt:      time.Date(2026, 1, 2, 3, 5, 6, 0, time.UTC),
		UpdatedAt:      time.Date(2026, 1, 3, 3, 5, 6, 0, time.UTC),
	}
}

// expectedInput 由定义推导出期望的领域入参
func expectedInput(def *coreapidef.APIDefinition) coreapidef.APIDefInput {
	return coreapidef.APIDefInput{
		Name: def.Name, FolderID: def.FolderID, Module: def.Module, Status: def.Status,
		Method: def.Method, Host: def.Host, Path: def.Path, Description: def.Description,
		Tags: def.Tags, Headers: def.Headers, Query: def.Query, Rest: def.Rest,
		BodyType: def.BodyType, Body: def.Body, AuthType: def.AuthType, Auth: def.Auth,
		Verify: def.Verify, Extractors: def.Extractors, ThinkTime: def.ThinkTime,
		ResponseStatus: def.ResponseStatus, ResponseBody: def.ResponseBody,
	}
}

// TestAPIDefToPB 字段逐项映射，枚举与时间正确转换
func TestAPIDefToPB(t *testing.T) {
	assert.Nil(t, apiDefToPB(nil))

	def := sampleAPIDef()
	pb := apiDefToPB(def)
	require.NotNil(t, pb)
	assert.Equal(t, "def-1", pb.GetId())
	assert.Equal(t, "folder-1", pb.GetFolderId())
	assert.Equal(t, consolepb.ApiDefStatus_API_DEF_STATUS_COMPLETED, pb.GetStatus())
	assert.Equal(t, proto.Protocol_PROTOCOL_HTTP, pb.GetProtocol())
	assert.Equal(t, consolepb.ApiDefBodyType_API_DEF_BODY_TYPE_JSON, pb.GetBodyType())
	assert.Equal(t, consolepb.ApiDefAuthType_API_DEF_AUTH_TYPE_BEARER, pb.GetAuthType())
	assert.Equal(t, "kv", pb.GetAuth().GetApiKeyValue())
	assert.EqualValues(t, 201, pb.GetResponseStatus())
	assert.EqualValues(t, 3, pb.GetVersion())
	assert.True(t, pb.GetCreatedAt().AsTime().Equal(def.CreatedAt))
	assert.True(t, pb.GetUpdatedAt().AsTime().Equal(def.UpdatedAt))
	require.Len(t, pb.GetHeaders(), 1)
	assert.Equal(t, "头", pb.GetHeaders()[0].GetDescription())
	require.Len(t, pb.GetVerify(), 2)
	assert.Equal(t, consolepb.ApiDefVerifyType_API_DEF_VERIFY_TYPE_STATUS_CODE, pb.GetVerify()[0].GetType())
	assert.InDelta(t, 200, pb.GetVerify()[0].GetExpect().GetNumberValue(), 0)
	require.Len(t, pb.GetExtractors(), 1)
	assert.Equal(t, consolepb.ApiDefExtractorType_API_DEF_EXTRACTOR_TYPE_BOUNDARY, pb.GetExtractors()[0].GetType())
	assert.EqualValues(t, 2, pb.GetExtractors()[0].GetMatchNumber())
	assert.NotNil(t, pb.GetThinkTime())
	assert.Nil(t, pb.GetScript())

	// 标签是拷贝：改协议侧不影响领域侧
	pb.Tags[0] = "changed"
	assert.Equal(t, "a", def.Tags[0])

	// 零值时间省略
	empty := apiDefToPB(&coreapidef.APIDefinition{})
	assert.Nil(t, empty.GetCreatedAt())
	assert.Nil(t, empty.GetHeaders())
	assert.NotNil(t, empty.GetAuth(), "认证始终下发空对象")
}

// TestAPIDefsToPB 列表逐个转换，空列表返回非 nil 空切片
func TestAPIDefsToPB(t *testing.T) {
	out := apiDefsToPB(nil)
	assert.NotNil(t, out)
	assert.Empty(t, out)

	out = apiDefsToPB([]*coreapidef.APIDefinition{{ID: "a"}, nil, {ID: "b"}})
	require.Len(t, out, 3)
	assert.Equal(t, "a", out[0].GetId())
	assert.Nil(t, out[1])
	assert.Equal(t, "b", out[2].GetId())
}

// TestAPIDefInputFromCreatePB 定义 → 协议 → 新建请求 → 入参，与定义一致
func TestAPIDefInputFromCreatePB(t *testing.T) {
	def := sampleAPIDef()
	pb := apiDefToPB(def)
	req := &consolepb.CreateApiDefRequest{
		Name: pb.Name, FolderId: pb.FolderId, Module: pb.Module, Status: pb.Status,
		Method: pb.Method, Host: pb.Host, Path: pb.Path, Description: pb.Description,
		Tags: pb.Tags, Headers: pb.Headers, Query: pb.Query, Rest: pb.Rest,
		BodyType: pb.BodyType, Body: pb.Body, AuthType: pb.AuthType, Auth: pb.Auth,
		Verify: pb.Verify, Extractors: pb.Extractors, ThinkTime: pb.ThinkTime,
		ResponseStatus: pb.ResponseStatus, ResponseBody: pb.ResponseBody,
	}
	assert.Equal(t, expectedInput(def), apiDefInputFromCreatePB(req))

	// nil 请求得到零值入参
	assert.Equal(t, coreapidef.APIDefInput{}, apiDefInputFromCreatePB(nil))
}

// TestAPIDefInputFromUpdatePB 更新请求与新建请求映射一致
func TestAPIDefInputFromUpdatePB(t *testing.T) {
	def := sampleAPIDef()
	pb := apiDefToPB(def)
	req := &consolepb.UpdateApiDefRequest{
		Id:   "ignored",
		Name: pb.Name, FolderId: pb.FolderId, Module: pb.Module, Status: pb.Status,
		Method: pb.Method, Host: pb.Host, Path: pb.Path, Description: pb.Description,
		Tags: pb.Tags, Headers: pb.Headers, Query: pb.Query, Rest: pb.Rest,
		BodyType: pb.BodyType, Body: pb.Body, AuthType: pb.AuthType, Auth: pb.Auth,
		Verify: pb.Verify, Extractors: pb.Extractors, ThinkTime: pb.ThinkTime,
		ResponseStatus: pb.ResponseStatus, ResponseBody: pb.ResponseBody,
	}
	assert.Equal(t, expectedInput(def), apiDefInputFromUpdatePB(req))
	assert.Equal(t, coreapidef.APIDefInput{}, apiDefInputFromUpdatePB(nil))
}

// TestDefRefsToPB 引用字段逐项映射
func TestDefRefsToPB(t *testing.T) {
	assert.Empty(t, defRefsToPB(nil))
	out := defRefsToPB([]coreapidef.DefReference{{CaseID: "c", CaseName: "n", APIName: "a", RefVersion: 1, DefVersion: 2, Stale: true}})
	require.Len(t, out, 1)
	assert.Equal(t, "c", out[0].GetCaseId())
	assert.Equal(t, "n", out[0].GetCaseName())
	assert.Equal(t, "a", out[0].GetApiName())
	assert.EqualValues(t, 1, out[0].GetRefVersion())
	assert.EqualValues(t, 2, out[0].GetDefVersion())
	assert.True(t, out[0].GetStale())
}

// TestDefKVsRoundTrip 空列表为 nil；协议侧 nil 行被跳过
func TestDefKVsRoundTrip(t *testing.T) {
	assert.Nil(t, defKVsToPB(nil))
	assert.Nil(t, defKVsFromPB(nil))

	items := []coreapidef.DefKV{{Key: "a", Value: "1", Description: "d"}, {Key: "b"}}
	pb := defKVsToPB(items)
	require.Len(t, pb, 2)
	assert.Equal(t, items, defKVsFromPB(append(pb, nil)))
	assert.Empty(t, defKVsFromPB([]*consolepb.ApiDefKV{nil}))
}

// TestDefAuthRoundTrip 认证往返一致；nil 协议得到零值
func TestDefAuthRoundTrip(t *testing.T) {
	auth := coreapidef.DefAuth{BearerToken: "t", Username: "u", Password: "p", APIKeyName: "n", APIKeyValue: "v"}
	assert.Equal(t, auth, defAuthFromPB(defAuthToPB(auth)))
	assert.Equal(t, coreapidef.DefAuth{}, defAuthFromPB(nil))
}

// TestVerifyConfigsRoundTrip 断言规则往返；未知类型丢失为空串；nil 行跳过
func TestVerifyConfigsRoundTrip(t *testing.T) {
	assert.Nil(t, verifyConfigsToPB(nil))
	assert.Nil(t, verifyConfigsFromPB(nil))

	items := sampleAPIDef().Verify
	pb := verifyConfigsToPB(items)
	assert.Equal(t, items, verifyConfigsFromPB(append(pb, nil)))

	unknown := verifyConfigsFromPB(verifyConfigsToPB([]config.VerifyConfig{{Type: "nope"}}))
	require.Len(t, unknown, 1)
	assert.Equal(t, config.VerifyType(""), unknown[0].Type)
	assert.Nil(t, unknown[0].Expect)
}

// TestExtractorConfigsRoundTrip 提取器往返；nil 行跳过
func TestExtractorConfigsRoundTrip(t *testing.T) {
	assert.Nil(t, extractorConfigsToPB(nil))
	assert.Nil(t, extractorConfigsFromPB(nil))

	items := sampleAPIDef().Extractors
	assert.Equal(t, items, extractorConfigsFromPB(append(extractorConfigsToPB(items), nil)))
}

// TestTransformsRoundTrip 转换管道往返；无参数时得到空切片而非 nil
func TestTransformsRoundTrip(t *testing.T) {
	assert.Nil(t, transformsToPB(nil))
	assert.Nil(t, transformsFromPB(nil))

	items := []config.TransformConfig{{Function: "date", Args: []any{"2006-01-02", true}}}
	assert.Equal(t, items, transformsFromPB(transformsToPB(items)))

	noArgs := transformsFromPB([]*consolepb.ApiDefTransform{nil, {Function: "trim"}})
	require.Len(t, noArgs, 1)
	assert.Equal(t, "trim", noArgs[0].Function)
	assert.NotNil(t, noArgs[0].Args)
	assert.Empty(t, noArgs[0].Args)

	// 参数里的 nil 值转成协议 nil 再还原为 nil
	pb := transformsToPB([]config.TransformConfig{{Function: "f", Args: []any{nil}}})
	require.Len(t, pb[0].GetArgs(), 1)
	assert.Nil(t, pb[0].GetArgs()[0])
	assert.Equal(t, []any{nil}, transformsFromPB(pb)[0].Args)
}
