/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\server\service\apidef\convert.go
 * @Description: 接口定义领域模型与 proto 之间的显式类型转换（枚举逐项映射，不做反射桥接）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package apidef

import (
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	coreapidef "github.com/kamalyes/go-stress/internal/core/apidef"
	coreflow "github.com/kamalyes/go-stress/internal/core/flow"
	"google.golang.org/protobuf/types/known/structpb"
)

// apiDefToPB 接口定义转协议
//
// [EN] Converts an API definition into its proto message.
func apiDefToPB(def *coreapidef.APIDefinition) *consolepb.ApiDefinition {
	if def == nil {
		return nil
	}
	out := &consolepb.ApiDefinition{
		Id:             def.ID,
		Name:           def.Name,
		FolderId:       def.FolderID,
		Module:         def.Module,
		Status:         apiDefStatusToPB(def.Status),
		Protocol:       protocolToPB(def.Protocol),
		Method:         def.Method,
		Host:           def.Host,
		Path:           def.Path,
		Description:    def.Description,
		Tags:           append([]string(nil), def.Tags...),
		Headers:        defKVsToPB(def.Headers),
		Query:          defKVsToPB(def.Query),
		Rest:           defKVsToPB(def.Rest),
		BodyType:       apiDefBodyTypeToPB(def.BodyType),
		Body:           def.Body,
		AuthType:       apiDefAuthTypeToPB(def.AuthType),
		Auth:           defAuthToPB(def.Auth),
		Verify:         verifyConfigsToPB(def.Verify),
		Extractors:     extractorConfigsToPB(def.Extractors),
		ThinkTime:      coreflow.ThinkTimeFromConfig(def.ThinkTime),
		PreProcessors:  coreflow.ProcessorsFromConfig(def.PreProcessors),
		PostProcessors: coreflow.ProcessorsFromConfig(def.PostProcessors),
		Script:         coreflow.ScriptFromConfig(def.Script),
		ResponseStatus: int32(def.ResponseStatus),
		ResponseBody:   def.ResponseBody,
		Version:        int32(def.Version),
		CreatedAt:      timeToPB(def.CreatedAt),
		UpdatedAt:      timeToPB(def.UpdatedAt),
	}
	return out
}

// apiDefsToPB 接口定义列表转协议
//
// [EN] Converts a slice of API definitions into proto messages.
func apiDefsToPB(defs []*coreapidef.APIDefinition) []*consolepb.ApiDefinition {
	out := make([]*consolepb.ApiDefinition, 0, len(defs))
	for _, def := range defs {
		out = append(out, apiDefToPB(def))
	}
	return out
}

// apiDefInputFromCreatePB 新建请求转领域入参
//
// [EN] Converts a create request into a domain input.
func apiDefInputFromCreatePB(req *consolepb.CreateApiDefRequest) coreapidef.APIDefInput {
	return coreapidef.APIDefInput{
		Name:           req.GetName(),
		FolderID:       req.GetFolderId(),
		Module:         req.GetModule(),
		Status:         apiDefStatusFromPB(req.GetStatus()),
		Method:         req.GetMethod(),
		Host:           req.GetHost(),
		Path:           req.GetPath(),
		Description:    req.GetDescription(),
		Tags:           append([]string(nil), req.GetTags()...),
		Headers:        defKVsFromPB(req.GetHeaders()),
		Query:          defKVsFromPB(req.GetQuery()),
		Rest:           defKVsFromPB(req.GetRest()),
		BodyType:       apiDefBodyTypeFromPB(req.GetBodyType()),
		Body:           req.GetBody(),
		AuthType:       apiDefAuthTypeFromPB(req.GetAuthType()),
		Auth:           defAuthFromPB(req.GetAuth()),
		Verify:         verifyConfigsFromPB(req.GetVerify()),
		Extractors:     extractorConfigsFromPB(req.GetExtractors()),
		ThinkTime:      coreflow.ThinkTimeToConfig(req.GetThinkTime()),
		PreProcessors:  coreflow.ProcessorsToConfig(req.GetPreProcessors()),
		PostProcessors: coreflow.ProcessorsToConfig(req.GetPostProcessors()),
		Script:         coreflow.ScriptToConfig(req.GetScript()),
		ResponseStatus: int(req.GetResponseStatus()),
		ResponseBody:   req.GetResponseBody(),
	}
}

// apiDefInputFromUpdatePB 更新请求转领域入参
//
// [EN] Converts an update request into a domain input.
func apiDefInputFromUpdatePB(req *consolepb.UpdateApiDefRequest) coreapidef.APIDefInput {
	return coreapidef.APIDefInput{
		Name:           req.GetName(),
		FolderID:       req.GetFolderId(),
		Module:         req.GetModule(),
		Status:         apiDefStatusFromPB(req.GetStatus()),
		Method:         req.GetMethod(),
		Host:           req.GetHost(),
		Path:           req.GetPath(),
		Description:    req.GetDescription(),
		Tags:           append([]string(nil), req.GetTags()...),
		Headers:        defKVsFromPB(req.GetHeaders()),
		Query:          defKVsFromPB(req.GetQuery()),
		Rest:           defKVsFromPB(req.GetRest()),
		BodyType:       apiDefBodyTypeFromPB(req.GetBodyType()),
		Body:           req.GetBody(),
		AuthType:       apiDefAuthTypeFromPB(req.GetAuthType()),
		Auth:           defAuthFromPB(req.GetAuth()),
		Verify:         verifyConfigsFromPB(req.GetVerify()),
		Extractors:     extractorConfigsFromPB(req.GetExtractors()),
		ThinkTime:      coreflow.ThinkTimeToConfig(req.GetThinkTime()),
		PreProcessors:  coreflow.ProcessorsToConfig(req.GetPreProcessors()),
		PostProcessors: coreflow.ProcessorsToConfig(req.GetPostProcessors()),
		Script:         coreflow.ScriptToConfig(req.GetScript()),
		ResponseStatus: int(req.GetResponseStatus()),
		ResponseBody:   req.GetResponseBody(),
	}
}

// defRefsToPB 定义引用列表转协议
//
// [EN] Converts definition references into proto messages.
func defRefsToPB(refs []coreapidef.DefReference) []*consolepb.ApiDefReference {
	out := make([]*consolepb.ApiDefReference, 0, len(refs))
	for _, ref := range refs {
		out = append(out, &consolepb.ApiDefReference{
			CaseId:     ref.CaseID,
			CaseName:   ref.CaseName,
			ApiName:    ref.APIName,
			RefVersion: int32(ref.RefVersion),
			DefVersion: int32(ref.DefVersion),
			Stale:      ref.Stale,
		})
	}
	return out
}

// defKVsToPB 键值行列表转协议
//
// [EN] Converts key-value rows into proto messages.
func defKVsToPB(items []coreapidef.DefKV) []*consolepb.ApiDefKV {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.ApiDefKV, 0, len(items))
	for _, item := range items {
		out = append(out, &consolepb.ApiDefKV{
			Key:         item.Key,
			Value:       item.Value,
			Description: item.Description,
		})
	}
	return out
}

// defKVsFromPB 键值行列表转领域
//
// [EN] Converts proto key-value rows into domain rows.
func defKVsFromPB(items []*consolepb.ApiDefKV) []coreapidef.DefKV {
	if len(items) == 0 {
		return nil
	}
	out := make([]coreapidef.DefKV, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		out = append(out, coreapidef.DefKV{
			Key:         item.GetKey(),
			Value:       item.GetValue(),
			Description: item.GetDescription(),
		})
	}
	return out
}

// defAuthToPB 认证配置转协议
//
// [EN] Converts definition auth settings into proto.
func defAuthToPB(auth coreapidef.DefAuth) *consolepb.ApiDefAuth {
	return &consolepb.ApiDefAuth{
		BearerToken: auth.BearerToken,
		Username:    auth.Username,
		Password:    auth.Password,
		ApiKeyName:  auth.APIKeyName,
		ApiKeyValue: auth.APIKeyValue,
	}
}

// defAuthFromPB 认证配置转领域
//
// [EN] Converts proto auth settings into the domain struct.
func defAuthFromPB(auth *consolepb.ApiDefAuth) coreapidef.DefAuth {
	if auth == nil {
		return coreapidef.DefAuth{}
	}
	return coreapidef.DefAuth{
		BearerToken: auth.GetBearerToken(),
		Username:    auth.GetUsername(),
		Password:    auth.GetPassword(),
		APIKeyName:  auth.GetApiKeyName(),
		APIKeyValue: auth.GetApiKeyValue(),
	}
}

// verifyConfigsToPB 断言规则转协议
//
// [EN] Converts verification rules into proto messages.
func verifyConfigsToPB(items []config.VerifyConfig) []*consolepb.ApiDefVerify {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.ApiDefVerify, 0, len(items))
	for _, item := range items {
		out = append(out, &consolepb.ApiDefVerify{
			Type:              verifyTypeToPB(string(item.Type)),
			Jsonpath:          item.JSONPath,
			Custom:            item.Custom,
			Operator:          string(item.Operator),
			Expect:            anyToValue(item.Expect),
			Regex:             item.Regex,
			Description:       item.Description,
			ContinueOnFailure: item.ContinueOnFailure,
		})
	}
	return out
}

// verifyConfigsFromPB 断言规则转领域
//
// [EN] Converts proto verification rules into config values.
func verifyConfigsFromPB(items []*consolepb.ApiDefVerify) []config.VerifyConfig {
	if len(items) == 0 {
		return nil
	}
	out := make([]config.VerifyConfig, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		out = append(out, config.VerifyConfig{
			Type:              config.VerifyType(verifyTypeFromPB(item.GetType())),
			JSONPath:          item.GetJsonpath(),
			Custom:            item.GetCustom(),
			Operator:          config.ExpectOperator(item.GetOperator()),
			Expect:            valueToAny(item.GetExpect()),
			Regex:             item.GetRegex(),
			Description:       item.GetDescription(),
			ContinueOnFailure: item.GetContinueOnFailure(),
		})
	}
	return out
}

// extractorConfigsToPB 提取器配置转协议
//
// [EN] Converts extractor configs into proto messages.
func extractorConfigsToPB(items []config.ExtractorConfig) []*consolepb.ApiDefExtractor {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.ApiDefExtractor, 0, len(items))
	for _, item := range items {
		out = append(out, &consolepb.ApiDefExtractor{
			Name:          item.Name,
			Source:        extractorSourceToPB(string(item.Source)),
			Type:          extractorTypeToPB(string(item.Type)),
			Jsonpath:      item.JSONPath,
			Regex:         item.Regex,
			LeftBoundary:  item.LeftBoundary,
			RightBoundary: item.RightBoundary,
			MatchNumber:   int32(item.MatchNumber),
			Header:        item.Header,
			Expression:    item.Expression,
			Selector:      item.Selector,
			Attribute:     item.Attribute,
			Transforms:    transformsToPB(item.Transforms),
			Default:       item.Default,
		})
	}
	return out
}

// extractorConfigsFromPB 提取器配置转领域
//
// [EN] Converts proto extractors into config values.
func extractorConfigsFromPB(items []*consolepb.ApiDefExtractor) []config.ExtractorConfig {
	if len(items) == 0 {
		return nil
	}
	out := make([]config.ExtractorConfig, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		out = append(out, config.ExtractorConfig{
			Name:          item.GetName(),
			Source:        config.ExtractorSource(extractorSourceFromPB(item.GetSource())),
			Type:          config.ExtractorType(extractorTypeFromPB(item.GetType())),
			JSONPath:      item.GetJsonpath(),
			Regex:         item.GetRegex(),
			LeftBoundary:  item.GetLeftBoundary(),
			RightBoundary: item.GetRightBoundary(),
			MatchNumber:   int(item.GetMatchNumber()),
			Header:        item.GetHeader(),
			Expression:    item.GetExpression(),
			Selector:      item.GetSelector(),
			Attribute:     item.GetAttribute(),
			Transforms:    transformsFromPB(item.GetTransforms()),
			Default:       item.GetDefault(),
		})
	}
	return out
}

// transformsToPB 转换管道转协议
//
// [EN] Converts transform pipeline steps into proto messages.
func transformsToPB(items []config.TransformConfig) []*consolepb.ApiDefTransform {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.ApiDefTransform, 0, len(items))
	for _, item := range items {
		args := make([]*structpb.Value, 0, len(item.Args))
		for _, arg := range item.Args {
			args = append(args, anyToValue(arg))
		}
		out = append(out, &consolepb.ApiDefTransform{
			Function: item.Function,
			Args:     args,
			Template: item.Template,
		})
	}
	return out
}

// transformsFromPB 转换管道转领域
//
// [EN] Converts proto transform steps into config values.
func transformsFromPB(items []*consolepb.ApiDefTransform) []config.TransformConfig {
	if len(items) == 0 {
		return nil
	}
	out := make([]config.TransformConfig, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		args := make([]any, 0, len(item.GetArgs()))
		for _, arg := range item.GetArgs() {
			args = append(args, valueToAny(arg))
		}
		out = append(out, config.TransformConfig{
			Function: item.GetFunction(),
			Args:     args,
			Template: item.GetTemplate(),
		})
	}
	return out
}
