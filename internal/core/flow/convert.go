/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\convert.go
 * @Description: 流程 IR 与 config 结构之间的显式类型转换：无反射、无桥接
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/structpb"
)

// parsePresence 记录 YAML 里显式写出的字段：区分「没写走默认」与「显式写 false」
//
// [EN] Records fields explicitly present in YAML to distinguish "unset uses default" from "explicit false".
type parsePresence struct {
	httpKeepAlive       bool
	httpFollowRedirects bool
}

func durOrNil(d time.Duration) *durationpb.Duration {
	if d == 0 {
		return nil
	}
	return durationpb.New(d)
}

func durOf(d *durationpb.Duration) time.Duration {
	if d == nil {
		return 0
	}
	return d.AsDuration()
}

func copyStringMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func copyBoolPtr(v *bool) *bool {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

// normalizeValue 把 YAML 解码出的任意值归一化为 structpb 可接受的形态
//
// [EN] Normalizes YAML-decoded arbitrary values into forms accepted by structpb.
func normalizeValue(v any) any {
	switch val := v.(type) {
	case nil:
		return nil
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			out[k] = normalizeValue(item)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			out[fmt.Sprint(k)] = normalizeValue(item)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = normalizeValue(item)
		}
		return out
	case time.Duration:
		return val.String()
	default:
		return v
	}
}

func toValue(v any) *structpb.Value {
	if v == nil {
		return nil
	}
	pv, err := structpb.NewValue(normalizeValue(v))
	if err != nil {
		return structpb.NewStringValue(fmt.Sprint(v))
	}
	return pv
}

func fromValue(v *structpb.Value) any {
	if v == nil || v.GetKind() == nil {
		return nil
	}
	switch kind := v.GetKind().(type) {
	case *structpb.Value_NullValue:
		return nil
	case *structpb.Value_BoolValue:
		return kind.BoolValue
	case *structpb.Value_NumberValue:
		n := kind.NumberValue
		if math.Trunc(n) == n && n >= math.MinInt64 && n <= math.MaxInt64 {
			return int64(n)
		}
		return n
	case *structpb.Value_StringValue:
		return kind.StringValue
	case *structpb.Value_ListValue:
		items := kind.ListValue.GetValues()
		out := make([]any, 0, len(items))
		for _, item := range items {
			out = append(out, fromValue(item))
		}
		return out
	case *structpb.Value_StructValue:
		fields := kind.StructValue.GetFields()
		out := make(map[string]any, len(fields))
		for key, item := range fields {
			out[key] = fromValue(item)
		}
		return out
	default:
		return nil
	}
}

func valueMapFromStruct(s *structpb.Struct) map[string]any {
	if s == nil {
		return nil
	}
	out := make(map[string]any, len(s.GetFields()))
	for key, item := range s.GetFields() {
		out[key] = fromValue(item)
	}
	return out
}

func structFromValueMap(m map[string]any) *structpb.Struct {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]*structpb.Value, len(m))
	for key, item := range m {
		out[key] = toValue(item)
	}
	return &structpb.Struct{Fields: out}
}

func variablesFromMap(m map[string]any) []*consolepb.FlowVariable {
	if len(m) == 0 {
		return nil
	}
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]*consolepb.FlowVariable, 0, len(names))
	for _, name := range names {
		out = append(out, &consolepb.FlowVariable{Name: name, Value: toValue(m[name])})
	}
	return out
}

func mapFromVariables(vars []*consolepb.FlowVariable) (map[string]any, error) {
	if len(vars) == 0 {
		return nil, nil
	}
	out := make(map[string]any, len(vars))
	for _, item := range vars {
		name := strings.TrimSpace(item.GetName())
		if name == "" {
			return nil, fmt.Errorf("变量名不能为空")
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("变量 %s 重复定义", name)
		}
		out[name] = fromValue(item.GetValue())
	}
	return out, nil
}

// ThinkTimeFromConfig / ThinkTimeToConfig 等导出给接口定义等服务复用，
// 避免在别处重新写一份思考时间 / 处理器 / 脚本配置的协议转换。

func requestFromAPI(api config.APIConfig) *consolepb.FlowRequestConfig {
	return &consolepb.FlowRequestConfig{
		Host:              api.Host,
		Path:              api.Path,
		Url:               api.URL,
		Method:            api.Method,
		Headers:           copyStringMap(api.Headers),
		Body:              api.Body,
		Weight:            int32(api.Weight),
		Repeat:            int32(api.Repeat),
		Verify:            verifiesFromConfig(api.Verify),
		Extractors:        extractorsFromConfig(api.Extractors),
		PreProcessors:     processorsFromConfig(api.PreProcessors),
		PostProcessors:    processorsFromConfig(api.PostProcessors),
		Script:            scriptFromConfig(api.Script),
		Ref:               api.Ref,
		RefVersion:        int32(api.RefVersion),
		Once:              api.Once,
		Topic:             api.Topic,
		Key:               api.Key,
		Command:           api.Command,
		Args:              append([]string(nil), api.Args...),
		Rendezvous:        rendezvousFromConfig(api.Rendezvous),
		EmbeddedResources: resourcesFromConfig(api.EmbeddedResources),
		Tags:              append([]string(nil), api.Tags...),
	}
}

func requestToAPI(name string, req *consolepb.FlowRequestConfig, condition string, thinkTime *consolepb.FlowThinkTimeConfig, deps []string) config.APIConfig {
	api := config.APIConfig{
		Name:      name,
		DependsOn: append([]string(nil), deps...),
		ThinkTime: thinkTimeToConfig(thinkTime),
		Condition: condition,
	}
	if req == nil {
		return api
	}
	api.Host = req.GetHost()
	api.Path = req.GetPath()
	api.URL = req.GetUrl()
	api.Method = req.GetMethod()
	api.Headers = copyStringMap(req.GetHeaders())
	api.Body = req.GetBody()
	api.Weight = int(req.GetWeight())
	api.Repeat = int(req.GetRepeat())
	api.Verify = verifiesToConfig(req.GetVerify())
	api.Extractors = extractorsToConfig(req.GetExtractors())
	api.PreProcessors = processorsToConfig(req.GetPreProcessors())
	api.PostProcessors = processorsToConfig(req.GetPostProcessors())
	api.Script = scriptToConfig(req.GetScript())
	api.Ref = req.GetRef()
	api.RefVersion = int(req.GetRefVersion())
	api.Once = req.GetOnce()
	api.Topic = req.GetTopic()
	api.Key = req.GetKey()
	api.Command = req.GetCommand()
	api.Args = append([]string(nil), req.GetArgs()...)
	api.Rendezvous = rendezvousToConfig(req.GetRendezvous())
	api.EmbeddedResources = resourcesToConfig(req.GetEmbeddedResources())
	api.Tags = append([]string(nil), req.GetTags()...)
	return api
}

func apiConfigFromConfig(api config.APIConfig) *consolepb.FlowAPIConfig {
	return &consolepb.FlowAPIConfig{
		Name:      api.Name,
		Request:   requestFromAPI(api),
		DependsOn: append([]string(nil), api.DependsOn...),
		ThinkTime: thinkTimeFromConfig(api.ThinkTime),
		Condition: api.Condition,
	}
}

func apiConfigToConfig(api *consolepb.FlowAPIConfig) config.APIConfig {
	if api == nil {
		return config.APIConfig{}
	}
	return requestToAPI(api.GetName(), api.GetRequest(), api.GetCondition(), api.GetThinkTime(), api.GetDependsOn())
}

// isRequestType 是否为请求类节点
func isRequestType(t consolepb.FlowNodeType) bool {
	return t == consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST ||
		t == consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST ||
		t == consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION ||
		t == consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST ||
		t == consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND ||
		t == consolepb.FlowNodeType_FLOW_NODE_TYPE_MQTT_PUBLISH ||
		t == consolepb.FlowNodeType_FLOW_NODE_TYPE_SOCKET_REQUEST
}

// nodeTypeForProtocol 按协议选择请求节点类型
func nodeTypeForProtocol(protocol string) consolepb.FlowNodeType {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "grpc":
		return consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST
	case "websocket", "ws":
		return consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION
	case "kafka":
		return consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST
	case "redis":
		return consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND
	case "mqtt":
		return consolepb.FlowNodeType_FLOW_NODE_TYPE_MQTT_PUBLISH
	case "socket":
		return consolepb.FlowNodeType_FLOW_NODE_TYPE_SOCKET_REQUEST
	default:
		return consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST
	}
}

var shortNodeTypes = map[consolepb.FlowNodeType]string{
	consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST:   "HTTP_REQUEST",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST:   "GRPC_REQUEST",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION:     "WS_SESSION",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST:  "KAFKA_REQUEST",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND:  "REDIS_COMMAND",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_MQTT_PUBLISH:   "MQTT_PUBLISH",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_SOCKET_REQUEST: "SOCKET_REQUEST",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_WAIT:           "WAIT",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_SCRIPT:         "SCRIPT",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_EXTRACT:        "EXTRACT",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_ASSERT:         "ASSERT",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_SET_VARIABLE:   "SET_VARIABLE",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP:           "LOOP",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_BRANCH:         "BRANCH",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_PARALLEL:       "PARALLEL",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_ONCE:           "ONCE",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW:        "SUBFLOW",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_CHAOS_INJECT:   "CHAOS_INJECT",
}

func nodeTypeShort(t consolepb.FlowNodeType) string {
	if name, ok := shortNodeTypes[t]; ok {
		return name
	}
	return strings.TrimPrefix(t.String(), "FLOW_NODE_TYPE_")
}

func nodeTypeFromShort(raw string) consolepb.FlowNodeType {
	key := strings.ToUpper(strings.TrimSpace(raw))
	key = strings.TrimPrefix(key, "FLOW_NODE_TYPE_")
	for t, name := range shortNodeTypes {
		if name == key {
			return t
		}
	}
	return consolepb.FlowNodeType_FLOW_NODE_TYPE_UNSPECIFIED
}
