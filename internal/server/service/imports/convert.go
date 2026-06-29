/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\server\service\imports\convert.go
 * @Description: 导入与工具箱领域类型与 proto 之间的显式转换（枚举逐项映射，不做反射桥接）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package imports

import (
	"fmt"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/protocol"
	"google.golang.org/protobuf/types/known/structpb"
)

// functionDocsToPB 函数手册转协议
//
// [EN] Converts built-in function docs into proto messages.
func functionDocsToPB(docs []config.FunctionDoc) []*consolepb.FunctionDoc {
	out := make([]*consolepb.FunctionDoc, 0, len(docs))
	for _, doc := range docs {
		out = append(out, &consolepb.FunctionDoc{
			Name:    doc.Name,
			Args:    doc.Args,
			Snippet: doc.Snippet,
			Summary: doc.Summary,
			Group:   doc.Group,
			Scope:   functionScopeToPB(doc.Scope),
			GoName:  doc.GoName,
		})
	}
	return out
}

// harAnalysisToPB HAR 分析结果转协议
//
// [EN] Converts a HAR analysis result into proto.
func harAnalysisToPB(analysis *config.HARAnalysis) *consolepb.HarAnalyzeResponse {
	if analysis == nil {
		return &consolepb.HarAnalyzeResponse{}
	}
	steps := make([]*consolepb.HarStep, 0, len(analysis.Steps))
	for _, step := range analysis.Steps {
		steps = append(steps, &consolepb.HarStep{
			Index:  int32(step.Index),
			Name:   step.Name,
			Method: step.Method,
			Url:    step.URL,
			Status: int32(step.Status),
		})
	}
	variables := make([]*consolepb.HarVariableCandidate, 0, len(analysis.Variables))
	for _, item := range analysis.Variables {
		variables = append(variables, &consolepb.HarVariableCandidate{
			StepIndex:     int32(item.StepIndex),
			StepName:      item.StepName,
			Name:          item.Name,
			Source:        harValueSourceToPB(item.Source),
			Jsonpath:      item.JSONPath,
			Header:        item.Header,
			LeftBoundary:  item.LeftBoundary,
			RightBoundary: item.RightBoundary,
			ValuePreview:  item.ValuePreview,
			Occurrences:   harOccurrencesToPB(item.Occurrences),
		})
	}
	return &consolepb.HarAnalyzeResponse{Steps: steps, Variables: variables}
}

// harOccurrencesToPB HAR 变量出现位置转协议
//
// [EN] Converts HAR variable occurrences into proto messages.
func harOccurrencesToPB(items []config.HAROccurrence) []*consolepb.HarOccurrence {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.HarOccurrence, 0, len(items))
	for _, item := range items {
		out = append(out, &consolepb.HarOccurrence{
			StepIndex: int32(item.StepIndex),
			StepName:  item.StepName,
			Location:  harLocationToPB(item.Location),
			Field:     item.Field,
			Preview:   item.Preview,
		})
	}
	return out
}

// harVariableChoicesFromPB 协议变量配置转领域
//
// [EN] Converts proto variable choices into config values.
func harVariableChoicesFromPB(items []*consolepb.HarVariableChoice) []config.HARVariableChoice {
	if len(items) == 0 {
		return nil
	}
	out := make([]config.HARVariableChoice, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		choice := config.HARVariableChoice{
			StepIndex:     int(item.GetStepIndex()),
			Name:          item.GetName(),
			Source:        harValueSourceFromPB(item.GetSource()),
			JSONPath:      item.GetJsonpath(),
			Header:        item.GetHeader(),
			LeftBoundary:  item.GetLeftBoundary(),
			RightBoundary: item.GetRightBoundary(),
			Default:       item.GetDefault(),
		}
		if occurrences := item.GetOccurrences(); len(occurrences) > 0 {
			choice.Occurrences = make([]config.HAROccurrenceChoice, 0, len(occurrences))
			for _, occurrence := range occurrences {
				if occurrence == nil {
					continue
				}
				choice.Occurrences = append(choice.Occurrences, config.HAROccurrenceChoice{
					StepIndex:    int(occurrence.GetStepIndex()),
					Location:     harLocationFromPB(occurrence.GetLocation()),
					Field:        occurrence.GetField(),
					RefStepIndex: int(occurrence.GetRefStepIndex()),
					RefName:      occurrence.GetRefName(),
				})
			}
		}
		out = append(out, choice)
	}
	return out
}

// jmxDropsToPB JMeter 丢失项转协议
//
// [EN] Converts JMeter drop reports into proto messages.
func jmxDropsToPB(drops []config.JMXDrop) []*consolepb.JmeterDrop {
	out := make([]*consolepb.JmeterDrop, 0, len(drops))
	for _, drop := range drops {
		out = append(out, &consolepb.JmeterDrop{
			Element:  drop.Element,
			Name:     drop.Name,
			Reason:   drop.Reason,
			Severity: jmxDropSeverityToPB(drop.Severity),
		})
	}
	return out
}

// grpcProbeResultToPB gRPC 探测结果转协议
//
// [EN] Converts a gRPC probe result into proto.
func grpcProbeResultToPB(result *protocol.GRPCProbeResult) *consolepb.GrpcProbeResponse {
	if result == nil {
		return &consolepb.GrpcProbeResponse{}
	}
	services := make([]*consolepb.GrpcServiceInfo, 0, len(result.Services))
	for _, service := range result.Services {
		methods := make([]*consolepb.GrpcMethodInfo, 0, len(service.Methods))
		for _, method := range service.Methods {
			methods = append(methods, &consolepb.GrpcMethodInfo{
				Name:            method.Name,
				FullName:        method.FullName,
				Input:           method.Input,
				Output:          method.Output,
				ClientStreaming: method.ClientStreaming,
				ServerStreaming: method.ServerStreaming,
			})
		}
		services = append(services, &consolepb.GrpcServiceInfo{Name: service.Name, Methods: methods})
	}
	return &consolepb.GrpcProbeResponse{
		Target:              result.Target,
		Reachable:           result.Reachable,
		TcpLatencyMs:        float64(result.TCPLatencyMS),
		Reflection:          result.Reflection,
		ReflectionLatencyMs: float64(result.ReflectionLatencyMS),
		Services:            services,
		Error:               result.Error,
		Hint:                result.Hint,
	}
}

// swaggerAnalysisToPB Swagger 分析结果转协议
//
// [EN] Converts a Swagger analysis result into proto.
func swaggerAnalysisToPB(analysis *config.SwaggerAnalysis) *consolepb.SwaggerAnalysis {
	if analysis == nil {
		return &consolepb.SwaggerAnalysis{}
	}
	operations := make([]*consolepb.SwaggerOperation, 0, len(analysis.Operations))
	for _, operation := range analysis.Operations {
		parameters := make([]*consolepb.SwaggerParamInfo, 0, len(operation.Parameters))
		for _, param := range operation.Parameters {
			parameters = append(parameters, &consolepb.SwaggerParamInfo{
				Name:     param.Name,
				In:       swaggerParamLocationToPB(param.In),
				Required: param.Required,
				Type:     param.Type,
				Example:  anyToValue(param.Example),
				Default:  anyToValue(param.Default),
			})
		}
		operations = append(operations, &consolepb.SwaggerOperation{
			Index:      int32(operation.Index),
			Method:     operation.Method,
			Path:       operation.Path,
			Name:       operation.Name,
			Summary:    operation.Summary,
			Tags:       append([]string(nil), operation.Tags...),
			Parameters: parameters,
			HasBody:    operation.HasBody,
		})
	}
	return &consolepb.SwaggerAnalysis{
		Title:      analysis.Title,
		Version:    analysis.Version,
		BaseUrl:    analysis.BaseURL,
		Operations: operations,
		Variables:  stringMapToStruct(analysis.Variables),
		Skipped:    append([]string(nil), analysis.Skipped...),
	}
}

// intsFrom32 int32 切片转 int 切片
//
// [EN] Converts a slice of int32 into int.
func intsFrom32(values []int32) []int {
	if len(values) == 0 {
		return nil
	}
	out := make([]int, 0, len(values))
	for _, value := range values {
		out = append(out, int(value))
	}
	return out
}

// functionScopeToPB 函数作用域字面量转枚举
//
// [EN] Maps the function scope literal onto its proto enum.
func functionScopeToPB(scope string) consolepb.FunctionScope {
	switch scope {
	case config.FunctionScopeTemplate:
		return consolepb.FunctionScope_FUNCTION_SCOPE_TEMPLATE
	case config.FunctionScopeScript:
		return consolepb.FunctionScope_FUNCTION_SCOPE_SCRIPT
	default:
		return consolepb.FunctionScope_FUNCTION_SCOPE_UNSPECIFIED
	}
}

// harValueSourceToPB HAR 变量来源字面量转枚举
//
// [EN] Maps the HAR value source literal onto its proto enum.
func harValueSourceToPB(source string) consolepb.HarValueSource {
	switch source {
	case "jsonpath":
		return consolepb.HarValueSource_HAR_VALUE_SOURCE_JSONPATH
	case "header":
		return consolepb.HarValueSource_HAR_VALUE_SOURCE_HEADER
	case "boundary":
		return consolepb.HarValueSource_HAR_VALUE_SOURCE_BOUNDARY
	default:
		return consolepb.HarValueSource_HAR_VALUE_SOURCE_UNSPECIFIED
	}
}

// harValueSourceFromPB HAR 变量来源枚举转字面量
//
// [EN] Maps the proto HAR value source enum back to its literal.
func harValueSourceFromPB(source consolepb.HarValueSource) string {
	switch source {
	case consolepb.HarValueSource_HAR_VALUE_SOURCE_JSONPATH:
		return "jsonpath"
	case consolepb.HarValueSource_HAR_VALUE_SOURCE_HEADER:
		return "header"
	case consolepb.HarValueSource_HAR_VALUE_SOURCE_BOUNDARY:
		return "boundary"
	default:
		return ""
	}
}

// harLocationToPB HAR 注入位置字面量转枚举
//
// [EN] Maps the HAR location literal onto its proto enum.
func harLocationToPB(location string) consolepb.HarLocation {
	switch location {
	case "url":
		return consolepb.HarLocation_HAR_LOCATION_URL
	case "header":
		return consolepb.HarLocation_HAR_LOCATION_HEADER
	case "body":
		return consolepb.HarLocation_HAR_LOCATION_BODY
	default:
		return consolepb.HarLocation_HAR_LOCATION_UNSPECIFIED
	}
}

// harLocationFromPB HAR 注入位置枚举转字面量
//
// [EN] Maps the proto HAR location enum back to its literal.
func harLocationFromPB(location consolepb.HarLocation) string {
	switch location {
	case consolepb.HarLocation_HAR_LOCATION_URL:
		return "url"
	case consolepb.HarLocation_HAR_LOCATION_HEADER:
		return "header"
	case consolepb.HarLocation_HAR_LOCATION_BODY:
		return "body"
	default:
		return ""
	}
}

// jmxDropSeverityToPB JMeter 丢失严重程度转枚举
//
// [EN] Maps the JMeter drop severity onto its proto enum.
func jmxDropSeverityToPB(severity config.JMXDropSeverity) consolepb.JmxDropSeverity {
	switch severity {
	case config.JMXDropInfo:
		return consolepb.JmxDropSeverity_JMX_DROP_SEVERITY_INFO
	case config.JMXDropWarn:
		return consolepb.JmxDropSeverity_JMX_DROP_SEVERITY_WARN
	case config.JMXDropFatal:
		return consolepb.JmxDropSeverity_JMX_DROP_SEVERITY_FATAL
	default:
		return consolepb.JmxDropSeverity_JMX_DROP_SEVERITY_UNSPECIFIED
	}
}

// swaggerParamLocationToPB Swagger 参数位置字面量转枚举
//
// [EN] Maps the Swagger parameter location literal onto its proto enum.
func swaggerParamLocationToPB(location string) consolepb.SwaggerParamLocation {
	switch location {
	case "query":
		return consolepb.SwaggerParamLocation_SWAGGER_PARAM_LOCATION_QUERY
	case "header":
		return consolepb.SwaggerParamLocation_SWAGGER_PARAM_LOCATION_HEADER
	case "path":
		return consolepb.SwaggerParamLocation_SWAGGER_PARAM_LOCATION_PATH
	case "cookie":
		return consolepb.SwaggerParamLocation_SWAGGER_PARAM_LOCATION_COOKIE
	case "formData":
		return consolepb.SwaggerParamLocation_SWAGGER_PARAM_LOCATION_FORM_DATA
	case "body":
		return consolepb.SwaggerParamLocation_SWAGGER_PARAM_LOCATION_BODY
	default:
		return consolepb.SwaggerParamLocation_SWAGGER_PARAM_LOCATION_UNSPECIFIED
	}
}

// anyToValue 任意 JSON 值转 proto Value；转换失败退化为字符串
//
// [EN] Converts a JSON-compatible value into a proto Value, falling back to a string.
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

// postmanAnalysisToPB Postman 解析结果转协议
//
// [EN] Converts a Postman analysis result into proto.
func postmanAnalysisToPB(analysis *config.PostmanAnalysis) *consolepb.PostmanAnalysis {
	if analysis == nil {
		return &consolepb.PostmanAnalysis{}
	}
	requests := make([]*consolepb.PostmanRequestInfo, 0, len(analysis.Requests))
	for _, request := range analysis.Requests {
		headers := make([]*consolepb.PostmanParamInfo, 0, len(request.Headers))
		for _, param := range request.Headers {
			headers = append(headers, postmanParamInfoToPB(param))
		}
		query := make([]*consolepb.PostmanParamInfo, 0, len(request.Query))
		for _, param := range request.Query {
			query = append(query, postmanParamInfoToPB(param))
		}
		requests = append(requests, &consolepb.PostmanRequestInfo{
			Index:    int32(request.Index),
			Name:     request.Name,
			Folder:   request.Folder,
			Method:   request.Method,
			Url:      request.URL,
			Path:     request.Path,
			Summary:  request.Summary,
			Headers:  headers,
			Query:    query,
			HasBody:  request.HasBody,
			BodyMode: postmanBodyModeToPB(request.BodyMode),
		})
	}
	return &consolepb.PostmanAnalysis{
		Title:       analysis.Title,
		Description: analysis.Description,
		BaseUrl:     analysis.BaseURL,
		Requests:    requests,
		Variables:   stringMapToStruct(analysis.Variables),
		Skipped:     append([]string(nil), analysis.Skipped...),
		Warnings:    append([]string(nil), analysis.Warnings...),
	}
}

// postmanParamInfoToPB Postman 参数摘要转协议
//
// [EN] Converts a Postman parameter summary into proto.
func postmanParamInfoToPB(param config.PostmanParamInfo) *consolepb.PostmanParamInfo {
	return &consolepb.PostmanParamInfo{
		Name:     param.Name,
		In:       swaggerParamLocationToPB(param.In),
		Required: param.Required,
		Type:     param.Type,
		Example:  anyToValue(param.Example),
		Default:  anyToValue(param.Default),
	}
}

// postmanBodyModeToPB Postman 请求体模式字面量转枚举
//
// [EN] Maps the Postman body mode literal onto its proto enum.
func postmanBodyModeToPB(mode string) consolepb.PostmanBodyMode {
	switch mode {
	case "raw":
		return consolepb.PostmanBodyMode_POSTMAN_BODY_MODE_RAW
	case "urlencoded":
		return consolepb.PostmanBodyMode_POSTMAN_BODY_MODE_URLENCODED
	case "formdata":
		return consolepb.PostmanBodyMode_POSTMAN_BODY_MODE_FORM_DATA
	case "graphql":
		return consolepb.PostmanBodyMode_POSTMAN_BODY_MODE_GRAPHQL
	case "file":
		return consolepb.PostmanBodyMode_POSTMAN_BODY_MODE_FILE
	case "none":
		return consolepb.PostmanBodyMode_POSTMAN_BODY_MODE_NONE
	default:
		return consolepb.PostmanBodyMode_POSTMAN_BODY_MODE_UNSPECIFIED
	}
}

// stringMapToStruct 字符串键映射转 proto 结构；空映射返回 nil
//
// [EN] Converts a string-keyed map into a proto struct; empty maps become nil.
func stringMapToStruct(values map[string]any) *structpb.Struct {
	if len(values) == 0 {
		return nil
	}
	fields := make(map[string]*structpb.Value, len(values))
	for key, value := range values {
		fields[key] = anyToValue(value)
	}
	return &structpb.Struct{Fields: fields}
}
